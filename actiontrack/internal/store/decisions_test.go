package store

import (
	"context"
	"path/filepath"
	"testing"
)

func migratedDB(t *testing.T) (*DB, string) {
	t.Helper()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "s", "a.db")
	d, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	if err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	return d, path
}

func TestOwnerDecisionsSaveReloadReplace(t *testing.T) {
	ctx := context.Background()
	d, path := migratedDB(t)

	if _, ok, err := d.OwnerDecision(ctx, "k1"); err != nil || ok {
		t.Fatalf("empty lookup = ok %v err %v", ok, err)
	}
	if err := d.SaveOwnerDecision(ctx, "k1", "Priya Nair"); err != nil {
		t.Fatal(err)
	}
	if err := d.SaveOwnerDecision(ctx, "k2", "Rahul Verma"); err != nil {
		t.Fatal(err)
	}
	if err := d.SaveOwnerDecision(ctx, "k1", "Priya Shah"); err != nil { // replace
		t.Fatal(err)
	}
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}

	d2, err := Open(ctx, path) // survives reopen
	if err != nil {
		t.Fatal(err)
	}
	defer d2.Close()
	got, ok, err := d2.OwnerDecision(ctx, "k1")
	if err != nil || !ok || got != "Priya Shah" {
		t.Fatalf("k1 = %q ok %v err %v", got, ok, err)
	}
	all, err := d2.OwnerDecisions(ctx)
	if err != nil || len(all) != 2 || all["k2"] != "Rahul Verma" {
		t.Fatalf("all = %v err %v", all, err)
	}
}

func TestSaveOwnerDecisionRejectsEmpty(t *testing.T) {
	d, _ := migratedDB(t)
	ctx := context.Background()
	if err := d.SaveOwnerDecision(ctx, "", "X"); err == nil {
		t.Error("empty key accepted")
	}
	if err := d.SaveOwnerDecision(ctx, "k", ""); err == nil {
		t.Error("empty person accepted")
	}
}
