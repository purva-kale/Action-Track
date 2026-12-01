package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// DraftRecord is a Gmail draft this tool created. DraftID is always supplied by
// the caller after the connector confirmed creation; it is never inferred.
type DraftRecord struct {
	Hash      string
	Owner     string
	DraftID   string
	CreatedAt time.Time
}

// RecordDraft stores a confirmed draft. The payload hash already covers the
// recipient, so the hash is the dedup key (FR-9.6). If the hash is already
// recorded and force is false, nothing is written and the existing record is
// returned with created=false. With force, the record is replaced. A record
// without an owner, hash or draft id is refused.
func (d *DB) RecordDraft(ctx context.Context, owner, hash, draftID string, at time.Time, force bool) (rec DraftRecord, created bool, err error) {
	owner, hash, draftID = strings.TrimSpace(owner), strings.TrimSpace(hash), strings.TrimSpace(draftID)
	switch {
	case owner == "":
		return DraftRecord{}, false, errors.New("record draft: empty owner")
	case hash == "":
		return DraftRecord{}, false, errors.New("record draft: empty payload hash")
	case draftID == "":
		return DraftRecord{}, false, errors.New("record draft: empty draft id (a draft is recorded only after the connector confirms it)")
	}

	tx, err := d.sql.BeginTx(ctx, nil)
	if err != nil {
		return DraftRecord{}, false, fmt.Errorf("record draft: begin: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck // no-op after commit

	existing, found, err := draftByHash(ctx, tx, hash)
	if err != nil {
		return DraftRecord{}, false, err
	}
	if found && !force {
		return existing, false, nil
	}

	rec = DraftRecord{Hash: hash, Owner: owner, DraftID: draftID, CreatedAt: at.UTC()}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO drafts(hash, owner, draft_id, created_at) VALUES(?,?,?,?)
		 ON CONFLICT(hash) DO UPDATE SET owner=excluded.owner, draft_id=excluded.draft_id, created_at=excluded.created_at`,
		rec.Hash, rec.Owner, rec.DraftID, rec.CreatedAt.Format(time.RFC3339)); err != nil {
		return DraftRecord{}, false, fmt.Errorf("record draft: insert: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return DraftRecord{}, false, fmt.Errorf("record draft: commit: %w", err)
	}
	return rec, true, nil
}

// DraftByHash returns the record for a payload hash, if any.
func (d *DB) DraftByHash(ctx context.Context, hash string) (DraftRecord, bool, error) {
	return draftByHash(ctx, d.sql, hash)
}

// DraftsByOwner lists an owner's recorded drafts, oldest first.
func (d *DB) DraftsByOwner(ctx context.Context, owner string) ([]DraftRecord, error) {
	rows, err := d.sql.QueryContext(ctx,
		`SELECT hash, owner, draft_id, created_at FROM drafts WHERE owner = ? ORDER BY created_at, hash`, owner)
	if err != nil {
		return nil, fmt.Errorf("list drafts: %w", err)
	}
	defer rows.Close()
	var out []DraftRecord
	for rows.Next() {
		r, err := scanDraft(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list drafts: %w", err)
	}
	return out, nil
}

type rowQuerier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func draftByHash(ctx context.Context, q rowQuerier, hash string) (DraftRecord, bool, error) {
	var (
		r  DraftRecord
		ts string
	)
	err := q.QueryRowContext(ctx,
		`SELECT hash, owner, draft_id, created_at FROM drafts WHERE hash = ?`, hash).
		Scan(&r.Hash, &r.Owner, &r.DraftID, &ts)
	if errors.Is(err, sql.ErrNoRows) {
		return DraftRecord{}, false, nil
	}
	if err != nil {
		return DraftRecord{}, false, fmt.Errorf("read draft: %w", err)
	}
	if r.CreatedAt, err = time.Parse(time.RFC3339, ts); err != nil {
		return DraftRecord{}, false, fmt.Errorf("read draft: bad created_at %q: %w", ts, err)
	}
	return r, true, nil
}

func scanDraft(rows *sql.Rows) (DraftRecord, error) {
	var (
		r  DraftRecord
		ts string
	)
	if err := rows.Scan(&r.Hash, &r.Owner, &r.DraftID, &ts); err != nil {
		return DraftRecord{}, fmt.Errorf("read draft: %w", err)
	}
	t, err := time.Parse(time.RFC3339, ts)
	if err != nil {
		return DraftRecord{}, fmt.Errorf("read draft: bad created_at %q: %w", ts, err)
	}
	r.CreatedAt = t
	return r, nil
}
