// Package store contains the persistence interface and its SQLite
// implementation.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"time"

	"actiontrack/internal/config"
	"actiontrack/internal/model"

	_ "modernc.org/sqlite" // pure-Go SQLite driver (approved, arch D-1)
)

// BusyTimeout is how long a connection waits on a locked database before
// failing with a clear error.
const BusyTimeout = 5 * time.Second

// ErrCorrupt is returned when the file exists but is not a usable SQLite
// database. The file is never overwritten.
var ErrCorrupt = errors.New("store file is not a valid SQLite database")

// Store is the persistence handle (modules.md §6). It grows with later tasks
// (drafts in TASK-040).
type Store interface {
	PersistIngest(ctx context.Context, in IngestInput) (IngestResult, error)
	Chains(ctx context.Context) ([]model.Chain, error)
	Chain(ctx context.Context, id string) (model.Chain, error)
	MarkComplete(ctx context.Context, chainID string, at time.Time) error
	SaveOwnerDecision(ctx context.Context, key, person string) error
	OwnerDecisions(ctx context.Context) (map[string]string, error)
	Close() error
}

// DB is the SQLite-backed Store.
type DB struct {
	sql *sql.DB
}

var _ Store = (*DB)(nil)

// Open creates (0700 dir, 0600 file) or opens the database at path, with
// foreign keys enforced and a busy timeout on every connection.
func Open(ctx context.Context, path string) (*DB, error) {
	if path == "" {
		return nil, errors.New("open store: empty path")
	}
	if err := config.PrepareStoreDir(path); err != nil {
		return nil, fmt.Errorf("open store: %w", err)
	}
	if _, err := os.Stat(path); err != nil {
		return nil, fmt.Errorf("open store: %w", err)
	}

	q := url.Values{}
	q.Add("_pragma", "foreign_keys(1)")
	q.Add("_pragma", fmt.Sprintf("busy_timeout(%d)", BusyTimeout.Milliseconds()))
	dsn := (&url.URL{Scheme: "file", Opaque: url.PathEscape(path), RawQuery: q.Encode()}).String()

	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open store %q: %w", path, err)
	}
	// quick_check reads the file header and pages, so garbage fails here
	// rather than on the first real query.
	var res string
	if err := db.QueryRowContext(ctx, "PRAGMA quick_check").Scan(&res); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("open store %q: %w: %v", path, ErrCorrupt, err)
	}
	if res != "ok" {
		_ = db.Close()
		return nil, fmt.Errorf("open store %q: %w: %s", path, ErrCorrupt, res)
	}
	return &DB{sql: db}, nil
}

// Close releases the database handle.
func (d *DB) Close() error {
	if err := d.sql.Close(); err != nil {
		return fmt.Errorf("close store: %w", err)
	}
	return nil
}
