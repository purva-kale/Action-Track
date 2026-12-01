package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// SaveOwnerDecision records (or replaces) a manual owner decision for the
// item identified by key. The key is built by the caller (source file plus
// normalized item text); the store treats it as opaque.
func (d *DB) SaveOwnerDecision(ctx context.Context, key, person string) error {
	if key == "" || person == "" {
		return errors.New("save owner decision: key and person are required")
	}
	_, err := d.sql.ExecContext(ctx,
		`INSERT INTO owner_decisions (key, person) VALUES (?, ?)
		 ON CONFLICT(key) DO UPDATE SET person = excluded.person`, key, person)
	if err != nil {
		return fmt.Errorf("save owner decision: %w", err)
	}
	return nil
}

// OwnerDecision returns the stored decision for key; ok is false when none exists.
func (d *DB) OwnerDecision(ctx context.Context, key string) (person string, ok bool, err error) {
	err = d.sql.QueryRowContext(ctx, `SELECT person FROM owner_decisions WHERE key = ?`, key).Scan(&person)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("read owner decision: %w", err)
	}
	return person, true, nil
}

// OwnerDecisions returns all stored decisions keyed by item key.
func (d *DB) OwnerDecisions(ctx context.Context) (map[string]string, error) {
	rows, err := d.sql.QueryContext(ctx, `SELECT key, person FROM owner_decisions`)
	if err != nil {
		return nil, fmt.Errorf("list owner decisions: %w", err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var k, p string
		if err := rows.Scan(&k, &p); err != nil {
			return nil, fmt.Errorf("scan owner decision: %w", err)
		}
		out[k] = p
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list owner decisions: %w", err)
	}
	return out, nil
}
