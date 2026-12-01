package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"actiontrack/internal/model"
)

// ErrNotFound is returned when a chain does not exist.
var ErrNotFound = errors.New("not found")

const chainCounter = "chain"

// ChainInput describes one chain of an ingest run: the items (by identity
// key) that belong to it and the status derived by chain linking.
type ChainInput struct {
	Title      string
	Status     model.Status
	MemberKeys []string
}

// IngestInput is everything one ingest run writes, in a single transaction.
type IngestInput struct {
	// Meetings are the metadata of every ingested file.
	Meetings []model.Meeting
	// Items are all resolved items found in this run. Each needs a Key and
	// must appear in exactly one chain.
	Items  []model.Item
	Chains []ChainInput
	// ScannedFiles lists every file whose items this run fully reflects.
	// Stored items of those files that are absent from Items are marked
	// source_removed (never deleted).
	ScannedFiles []string
}

// IngestResult summarises a PersistIngest call.
type IngestResult struct {
	ItemsInserted int
	ItemsUpdated  int // already stored, rewritten in place
	ItemsRemoved  int // newly marked source_removed
	ChainsCreated int
	// ChainIDs maps item key to its (stable) chain ID.
	ChainIDs map[string]string
}

// PersistIngest writes an ingest run atomically. Items are upserted by key,
// so re-ingesting the same notes leaves identical state. Chain IDs stay
// stable: a chain keeps the lowest existing ID among its members' previous
// chains, and only genuinely new chains receive a new AT-NNNN. Manual
// completions are stored separately and are never touched by an ingest.
func (d *DB) PersistIngest(ctx context.Context, in IngestInput) (IngestResult, error) {
	res := IngestResult{ChainIDs: map[string]string{}}
	tx, err := d.sql.BeginTx(ctx, nil)
	if err != nil {
		return res, fmt.Errorf("persist ingest: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }() // no-op after Commit

	if err := validateInput(in); err != nil {
		return res, fmt.Errorf("persist ingest: %w", err)
	}
	for _, m := range in.Meetings {
		if err := upsertMeeting(ctx, tx, m); err != nil {
			return res, fmt.Errorf("persist ingest: meeting %q: %w", m.File, err)
		}
	}
	prevChain := map[string]string{}
	for _, it := range in.Items {
		prev, existed, err := upsertItem(ctx, tx, it)
		if err != nil {
			return res, fmt.Errorf("persist ingest: item %s:%d: %w", it.File, it.Line, err)
		}
		if existed {
			res.ItemsUpdated++
		} else {
			res.ItemsInserted++
		}
		prevChain[it.Key] = prev
	}
	removed, err := markRemoved(ctx, tx, in)
	if err != nil {
		return res, fmt.Errorf("persist ingest: %w", err)
	}
	res.ItemsRemoved = removed
	if err := assignChains(ctx, tx, in.Chains, prevChain, &res); err != nil {
		return res, fmt.Errorf("persist ingest: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return res, fmt.Errorf("persist ingest: commit: %w", err)
	}
	return res, nil
}

func validateInput(in IngestInput) error {
	keys := map[string]bool{}
	for _, it := range in.Items {
		if it.Key == "" {
			return fmt.Errorf("item %s:%d has no identity key", it.File, it.Line)
		}
		if keys[it.Key] {
			return fmt.Errorf("duplicate item key for %s:%d", it.File, it.Line)
		}
		keys[it.Key] = true
	}
	inChain := map[string]bool{}
	for _, c := range in.Chains {
		for _, k := range c.MemberKeys {
			if !keys[k] {
				return fmt.Errorf("chain member %q is not among the items", k)
			}
			if inChain[k] {
				return fmt.Errorf("item %q is in more than one chain", k)
			}
			inChain[k] = true
		}
	}
	for k := range keys {
		if !inChain[k] {
			return fmt.Errorf("item %q is in no chain", k)
		}
	}
	return nil
}

func dateArg(d *model.Date) any {
	if d == nil || d.IsZero() {
		return nil
	}
	return d.String()
}

func upsertMeeting(ctx context.Context, tx *sql.Tx, m model.Meeting) error {
	att := m.Attendees
	if att == nil {
		att = []string{}
	}
	attJSON, err := json.Marshal(att)
	if err != nil {
		return fmt.Errorf("encode attendees: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO meetings (file, title, date, date_unknown, attendees) VALUES (?, ?, ?, ?, ?)
		 ON CONFLICT(file) DO UPDATE SET title=excluded.title, date=excluded.date,
		   date_unknown=excluded.date_unknown, attendees=excluded.attendees`,
		m.File, m.Title, dateArg(m.Date), boolInt(m.DateUnknown), string(attJSON)); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM meeting_flags WHERE file = ?`, m.File); err != nil {
		return err
	}
	for _, f := range m.Flags {
		if _, err := tx.ExecContext(ctx,
			`INSERT OR IGNORE INTO meeting_flags (file, code, message) VALUES (?, ?, ?)`,
			m.File, string(f.Code), f.Message); err != nil {
			return err
		}
	}
	return nil
}

// upsertItem returns the item's previous chain ID ("" when none) and whether
// it already existed.
func upsertItem(ctx context.Context, tx *sql.Tx, it model.Item) (prevChain string, existed bool, err error) {
	var prev sql.NullString
	switch err := tx.QueryRowContext(ctx, `SELECT chain_id FROM items WHERE key = ?`, it.Key).Scan(&prev); {
	case err == nil:
		existed = true
	case errors.Is(err, sql.ErrNoRows):
	default:
		return "", false, err
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO items (id, key, file, line, text, owner_raw, due_raw, due, due_state,
		                    done, confidence, section, kind, source_removed)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0)
		 ON CONFLICT(key) DO UPDATE SET file=excluded.file, line=excluded.line, text=excluded.text,
		   owner_raw=excluded.owner_raw, due_raw=excluded.due_raw, due=excluded.due,
		   due_state=excluded.due_state, done=excluded.done, confidence=excluded.confidence,
		   section=excluded.section, kind=excluded.kind, source_removed=0`,
		it.Key, it.Key, it.File, it.Line, it.Text, it.OwnerRaw, it.DueRaw, dateArg(it.Due),
		string(it.DueState), boolInt(it.Status == model.StatusDone), string(it.Confidence),
		it.Section, string(it.Kind)); err != nil {
		return "", false, err
	}
	id := it.Key
	if existed {
		if err := tx.QueryRowContext(ctx, `SELECT id FROM items WHERE key = ?`, it.Key).Scan(&id); err != nil {
			return "", false, err
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM item_owners WHERE item_id = ?`, id); err != nil {
		return "", false, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM flags WHERE item_id = ?`, id); err != nil {
		return "", false, err
	}
	for _, o := range it.Owners {
		if err := insertOwner(ctx, tx, id, o.Name, "owner"); err != nil {
			return "", false, err
		}
	}
	for _, c := range it.Unresolved {
		if err := insertOwner(ctx, tx, id, c, "candidate"); err != nil {
			return "", false, err
		}
	}
	for _, h := range it.Helpers {
		if err := insertOwner(ctx, tx, id, h, "helper"); err != nil {
			return "", false, err
		}
	}
	for _, f := range it.Flags {
		if _, err := tx.ExecContext(ctx,
			`INSERT OR IGNORE INTO flags (item_id, code, message) VALUES (?, ?, ?)`,
			id, string(f.Code), f.Message); err != nil {
			return "", false, err
		}
	}
	return prev.String, existed, nil
}

func insertOwner(ctx context.Context, tx *sql.Tx, id, person, role string) error {
	_, err := tx.ExecContext(ctx,
		`INSERT OR IGNORE INTO item_owners (item_id, person, role) VALUES (?, ?, ?)`, id, person, role)
	return err
}

// markRemoved flags stored items of scanned files that this run did not see.
func markRemoved(ctx context.Context, tx *sql.Tx, in IngestInput) (int, error) {
	present := map[string]bool{}
	for _, it := range in.Items {
		present[it.Key] = true
	}
	n := 0
	for _, file := range in.ScannedFiles {
		rows, err := tx.QueryContext(ctx, `SELECT key FROM items WHERE file = ? AND source_removed = 0`, file)
		if err != nil {
			return 0, fmt.Errorf("list items of %q: %w", file, err)
		}
		var gone []string
		for rows.Next() {
			var k string
			if err := rows.Scan(&k); err != nil {
				_ = rows.Close()
				return 0, fmt.Errorf("scan items of %q: %w", file, err)
			}
			if !present[k] {
				gone = append(gone, k)
			}
		}
		if err := rows.Close(); err != nil {
			return 0, fmt.Errorf("close items of %q: %w", file, err)
		}
		if err := rows.Err(); err != nil {
			return 0, fmt.Errorf("list items of %q: %w", file, err)
		}
		for _, k := range gone {
			if _, err := tx.ExecContext(ctx, `UPDATE items SET source_removed = 1 WHERE key = ?`, k); err != nil {
				return 0, fmt.Errorf("mark %q removed: %w", file, err)
			}
			n++
		}
	}
	return n, nil
}

func assignChains(ctx context.Context, tx *sql.Tx, chains []ChainInput, prevChain map[string]string, res *IngestResult) error {
	claimed := map[string]bool{}
	absorbed := map[string][]string{} // surviving chain -> chains merged into it
	for _, c := range chains {
		var prevs []string
		seen := map[string]bool{}
		for _, k := range c.MemberKeys {
			if p := prevChain[k]; p != "" && !seen[p] {
				seen[p] = true
				prevs = append(prevs, p)
			}
		}
		sort.Strings(prevs)
		id := ""
		for _, p := range prevs {
			if !claimed[p] {
				id = p
				break
			}
		}
		if id == "" {
			var err error
			if id, err = nextChainID(ctx, tx); err != nil {
				return err
			}
			res.ChainsCreated++
		}
		claimed[id] = true
		for _, p := range prevs {
			if p != id {
				absorbed[id] = append(absorbed[id], p)
			}
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO chains (id, title, status) VALUES (?, ?, ?)
			 ON CONFLICT(id) DO UPDATE SET title=excluded.title, status=excluded.status`,
			id, c.Title, string(c.Status)); err != nil {
			return fmt.Errorf("write chain %s: %w", id, err)
		}
		for _, k := range c.MemberKeys {
			if _, err := tx.ExecContext(ctx, `UPDATE items SET chain_id = ? WHERE key = ?`, id, k); err != nil {
				return fmt.Errorf("assign chain %s: %w", id, err)
			}
			res.ChainIDs[k] = id
		}
	}
	// A manual completion on a chain that merged into another is carried over.
	for survivor, olds := range absorbed {
		for _, old := range olds {
			if claimed[old] {
				continue
			}
			if _, err := tx.ExecContext(ctx,
				`INSERT OR IGNORE INTO manual_completions (chain_id, completed_at)
				 SELECT ?, completed_at FROM manual_completions WHERE chain_id = ?`, survivor, old); err != nil {
				return fmt.Errorf("carry completion from %s: %w", old, err)
			}
		}
	}
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM chains WHERE id NOT IN (SELECT chain_id FROM items WHERE chain_id IS NOT NULL)`); err != nil {
		return fmt.Errorf("remove empty chains: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM manual_completions WHERE chain_id NOT IN (SELECT id FROM chains)`); err != nil {
		return fmt.Errorf("remove orphan completions: %w", err)
	}
	return nil
}

// nextChainID returns the next AT-NNNN. The counter only grows, so an ID is
// never reused after its chain disappears.
func nextChainID(ctx context.Context, tx *sql.Tx) (string, error) {
	var cur int
	switch err := tx.QueryRowContext(ctx, `SELECT value FROM counters WHERE name = ?`, chainCounter).Scan(&cur); {
	case err == nil:
	case errors.Is(err, sql.ErrNoRows):
		rows, err := tx.QueryContext(ctx, `SELECT id FROM chains`)
		if err != nil {
			return "", fmt.Errorf("seed chain counter: %w", err)
		}
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				_ = rows.Close()
				return "", fmt.Errorf("seed chain counter: %w", err)
			}
			if n, err := strconv.Atoi(strings.TrimPrefix(id, "AT-")); err == nil && n > cur {
				cur = n
			}
		}
		if err := rows.Close(); err != nil {
			return "", fmt.Errorf("seed chain counter: %w", err)
		}
	default:
		return "", fmt.Errorf("read chain counter: %w", err)
	}
	cur++
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO counters (name, value) VALUES (?, ?)
		 ON CONFLICT(name) DO UPDATE SET value = excluded.value`, chainCounter, cur); err != nil {
		return "", fmt.Errorf("write chain counter: %w", err)
	}
	return fmt.Sprintf("AT-%04d", cur), nil
}

// MarkComplete records a manual completion of a chain. It lives in its own
// table, so re-ingesting the notes never undoes it. The first completion
// time is kept if the chain is completed again.
func (d *DB) MarkComplete(ctx context.Context, chainID string, at time.Time) error {
	var n int
	if err := d.sql.QueryRowContext(ctx, `SELECT COUNT(*) FROM chains WHERE id = ?`, chainID).Scan(&n); err != nil {
		return fmt.Errorf("complete %s: %w", chainID, err)
	}
	if n == 0 {
		return fmt.Errorf("complete %s: chain %w", chainID, ErrNotFound)
	}
	if _, err := d.sql.ExecContext(ctx,
		`INSERT INTO manual_completions (chain_id, completed_at) VALUES (?, ?)
		 ON CONFLICT(chain_id) DO NOTHING`, chainID, at.UTC().Format(time.RFC3339)); err != nil {
		return fmt.Errorf("complete %s: %w", chainID, err)
	}
	return nil
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
