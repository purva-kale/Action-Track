package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
)

func openTemp(t *testing.T) *DB {
	t.Helper()
	d, err := Open(context.Background(), filepath.Join(t.TempDir(), "s", "a.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	return d
}

func tableExists(t *testing.T, d *DB, name string) bool {
	t.Helper()
	var n int
	err := d.sql.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?`, name).Scan(&n)
	if err != nil {
		t.Fatal(err)
	}
	return n == 1
}

func TestLoadMigrationsOrderedAndContiguous(t *testing.T) {
	ms, err := loadMigrations()
	if err != nil {
		t.Fatal(err)
	}
	if len(ms) == 0 {
		t.Fatal("no migrations embedded")
	}
	for i, m := range ms {
		if m.version != i+1 {
			t.Errorf("migration %d has version %d", i, m.version)
		}
	}
}

func latestVersion(t *testing.T) int {
	t.Helper()
	ms, err := loadMigrations()
	if err != nil {
		t.Fatal(err)
	}
	return ms[len(ms)-1].version
}

func TestMigrateFreshReachesLatest(t *testing.T) {
	ctx := context.Background()
	d := openTemp(t)
	if err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	v, err := d.SchemaVersion(ctx)
	if want := latestVersion(t); err != nil || v != want {
		t.Fatalf("version = %d, err = %v; want %d", v, err, want)
	}
	for _, tbl := range []string{"meetings", "items", "chains", "item_owners", "flags",
		"owner_decisions", "manual_completions", "drafts", "schema_version",
		"meeting_flags", "counters"} {
		if !tableExists(t, d, tbl) {
			t.Errorf("table %s missing", tbl)
		}
	}
}

func TestMigrateTwiceIsNoOp(t *testing.T) {
	ctx := context.Background()
	d := openTemp(t)
	for i := 0; i < 2; i++ {
		if err := d.Migrate(ctx); err != nil {
			t.Fatalf("run %d: %v", i+1, err)
		}
	}
	var rows int
	if err := d.sql.QueryRow(`SELECT COUNT(*) FROM schema_version`).Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if want := latestVersion(t); rows != want {
		t.Errorf("schema_version rows = %d, want %d (one per applied migration)", rows, want)
	}
}

func TestMigrateRefusesNewerVersion(t *testing.T) {
	ctx := context.Background()
	d := openTemp(t)
	if err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := d.sql.Exec(`INSERT INTO schema_version (version) VALUES (99)`); err != nil {
		t.Fatal(err)
	}
	err := d.Migrate(ctx)
	if !errors.Is(err, ErrNewerSchema) {
		t.Fatalf("err = %v, want ErrNewerSchema", err)
	}
}

func TestMigrateFailureRollsBackToPreviousVersion(t *testing.T) {
	ctx := context.Background()
	d := openTemp(t)
	ms, err := loadMigrations()
	if err != nil {
		t.Fatal(err)
	}
	if err := d.migrate(ctx, ms); err != nil {
		t.Fatal(err)
	}
	bad := append(append([]migration{}, ms...), migration{
		version: len(ms) + 1,
		sql:     `CREATE TABLE half_done (x INTEGER); THIS IS NOT SQL;`,
	})
	if err := d.migrate(ctx, bad); err == nil {
		t.Fatal("expected failing migration to return an error")
	}
	v, err := d.SchemaVersion(ctx)
	if err != nil || v != len(ms) {
		t.Fatalf("version = %d, err = %v; want %d (previous version intact)", v, err, len(ms))
	}
	if tableExists(t, d, "half_done") {
		t.Error("partial migration was not rolled back")
	}
}

func TestSchemaEnforcesForeignKeys(t *testing.T) {
	ctx := context.Background()
	d := openTemp(t)
	if err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	_, err := d.sql.Exec(`INSERT INTO items (id, key, file, line, text, due_state, confidence, kind)
		VALUES ('i1', 'k1', 'missing.md', 1, 't', 'missing', 'high', 'checkbox')`)
	if err == nil {
		t.Error("insert referencing unknown meeting should fail")
	}
}
