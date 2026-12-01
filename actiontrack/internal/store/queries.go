package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"sort"

	"actiontrack/internal/model"
)

// Chain returns one chain with its occurrence history (oldest first).
func (d *DB) Chain(ctx context.Context, id string) (model.Chain, error) {
	cs, err := d.loadChains(ctx, id)
	if err != nil {
		return model.Chain{}, err
	}
	if len(cs) == 0 {
		return model.Chain{}, fmt.Errorf("chain %s: %w", id, ErrNotFound)
	}
	return cs[0], nil
}

// Chains returns every chain ordered by ID. Filtering belongs to the list use
// case (TASK-032). A chain with a manual completion reports status done.
func (d *DB) Chains(ctx context.Context) ([]model.Chain, error) {
	return d.loadChains(ctx, "")
}

func (d *DB) loadChains(ctx context.Context, onlyID string) ([]model.Chain, error) {
	q := `SELECT c.id, c.title, c.status, mc.chain_id IS NOT NULL FROM chains c
	      LEFT JOIN manual_completions mc ON mc.chain_id = c.id`
	var args []any
	if onlyID != "" {
		q += ` WHERE c.id = ?`
		args = append(args, onlyID)
	}
	q += ` ORDER BY c.id`
	rows, err := d.sql.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("load chains: %w", err)
	}
	var chains []model.Chain
	idx := map[string]int{}
	for rows.Next() {
		var c model.Chain
		var status string
		var manual bool
		if err := rows.Scan(&c.ID, &c.Title, &status, &manual); err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("load chains: %w", err)
		}
		c.Status = model.Status(status)
		if manual {
			c.Status = model.StatusDone
		}
		idx[c.ID] = len(chains)
		chains = append(chains, c)
	}
	if err := rows.Close(); err != nil {
		return nil, fmt.Errorf("load chains: %w", err)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("load chains: %w", err)
	}
	items, err := d.loadItems(ctx, onlyID)
	if err != nil {
		return nil, err
	}
	for _, it := range items {
		i, ok := idx[it.ChainID]
		if !ok {
			continue
		}
		chains[i].Items = append(chains[i].Items, it)
	}
	for i := range chains {
		deriveChain(&chains[i])
	}
	return chains, nil
}

// deriveChain computes owners and due from the live (not source_removed)
// items: owners are their union, due is the latest resolved due in history
// order.
func deriveChain(c *model.Chain) {
	seen := map[string]bool{}
	for _, it := range c.Items {
		if it.SourceRemoved {
			continue
		}
		for _, o := range it.Owners {
			if !seen[o.Name] {
				seen[o.Name] = true
				c.Owners = append(c.Owners, o)
			}
		}
		if it.Due != nil {
			d := *it.Due
			c.Due = &d
		}
	}
	sort.Slice(c.Owners, func(i, j int) bool { return c.Owners[i].Name < c.Owners[j].Name })
}

func (d *DB) loadItems(ctx context.Context, chainID string) ([]model.Item, error) {
	q := `SELECT i.id, i.key, i.chain_id, i.file, i.line, i.text, i.owner_raw, i.due_raw, i.due,
	             i.due_state, i.done, i.confidence, i.section, i.kind, i.source_removed,
	             m.title, m.date, m.date_unknown, m.attendees
	      FROM items i JOIN meetings m ON m.file = i.file
	      WHERE i.chain_id IS NOT NULL`
	var args []any
	if chainID != "" {
		q += ` AND i.chain_id = ?`
		args = append(args, chainID)
	}
	q += ` ORDER BY i.chain_id, m.date IS NULL, m.date, i.file, i.line`
	rows, err := d.sql.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("load items: %w", err)
	}
	var items []model.Item
	byID := map[string]int{}
	for rows.Next() {
		var it model.Item
		var chain sql.NullString
		var due, mdate model.Date
		var dueState, conf, kind, attendees string
		var done, removed, dateUnknown bool
		if err := rows.Scan(&it.ID, &it.Key, &chain, &it.File, &it.Line, &it.Text, &it.OwnerRaw,
			&it.DueRaw, &due, &dueState, &done, &conf, &it.Section, &kind, &removed,
			&it.Meeting.Title, &mdate, &dateUnknown, &attendees); err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("load items: %w", err)
		}
		it.ChainID = chain.String
		it.DueState, it.Confidence, it.Kind = model.DueState(dueState), model.Confidence(conf), model.Kind(kind)
		it.Status = model.StatusOpen
		if done {
			it.Status = model.StatusDone
		}
		it.SourceRemoved = removed
		if !due.IsZero() {
			it.Due = &due
		}
		it.Meeting.File = it.File
		it.Meeting.DateUnknown = dateUnknown
		if !mdate.IsZero() {
			it.Meeting.Date = &mdate
		}
		if err := json.Unmarshal([]byte(attendees), &it.Meeting.Attendees); err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("load items: attendees of %s: %w", it.File, err)
		}
		byID[it.ID] = len(items)
		items = append(items, it)
	}
	if err := rows.Close(); err != nil {
		return nil, fmt.Errorf("load items: %w", err)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("load items: %w", err)
	}
	if err := d.loadOwners(ctx, items, byID); err != nil {
		return nil, err
	}
	return items, d.loadFlags(ctx, items, byID)
}

func (d *DB) loadOwners(ctx context.Context, items []model.Item, byID map[string]int) error {
	rows, err := d.sql.QueryContext(ctx, `SELECT item_id, person, role FROM item_owners ORDER BY person`)
	if err != nil {
		return fmt.Errorf("load owners: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id, person, role string
		if err := rows.Scan(&id, &person, &role); err != nil {
			return fmt.Errorf("load owners: %w", err)
		}
		i, ok := byID[id]
		if !ok {
			continue
		}
		switch role {
		case "owner":
			items[i].Owners = append(items[i].Owners, model.PersonRef{Name: person})
		case "candidate":
			items[i].Unresolved = append(items[i].Unresolved, person)
		case "helper":
			items[i].Helpers = append(items[i].Helpers, person)
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("load owners: %w", err)
	}
	return nil
}

func (d *DB) loadFlags(ctx context.Context, items []model.Item, byID map[string]int) error {
	rows, err := d.sql.QueryContext(ctx, `SELECT item_id, code, message FROM flags ORDER BY code`)
	if err != nil {
		return fmt.Errorf("load flags: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id, code, msg string
		if err := rows.Scan(&id, &code, &msg); err != nil {
			return fmt.Errorf("load flags: %w", err)
		}
		if i, ok := byID[id]; ok {
			items[i].Flags = append(items[i].Flags, model.Flag{Code: model.FlagCode(code), Message: msg})
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("load flags: %w", err)
	}
	return nil
}
