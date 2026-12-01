package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func openMigrated(t *testing.T) *DB {
	t.Helper()
	d := openTemp(t)
	if err := d.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	return d
}

var draftTime = time.Date(2026, 10, 15, 9, 30, 0, 0, time.UTC)

func TestRecordDraftStoresAndLooksUp(t *testing.T) {
	ctx := context.Background()
	d := openMigrated(t)

	rec, created, err := d.RecordDraft(ctx, "Karan Joshi", "sha256:aaa", "r-123", draftTime, false)
	if err != nil || !created {
		t.Fatalf("RecordDraft = %+v, %v, %v; want created", rec, created, err)
	}
	got, ok, err := d.DraftByHash(ctx, "sha256:aaa")
	if err != nil || !ok {
		t.Fatalf("DraftByHash ok=%v err=%v", ok, err)
	}
	if got.Owner != "Karan Joshi" || got.DraftID != "r-123" || !got.CreatedAt.Equal(draftTime) {
		t.Errorf("got %+v", got)
	}
	if _, ok, err := d.DraftByHash(ctx, "sha256:missing"); err != nil || ok {
		t.Errorf("missing hash: ok=%v err=%v", ok, err)
	}
}

func TestRecordDraftDuplicateHashReturnsExisting(t *testing.T) {
	ctx := context.Background()
	d := openMigrated(t)
	if _, _, err := d.RecordDraft(ctx, "Karan Joshi", "sha256:aaa", "r-1", draftTime, false); err != nil {
		t.Fatal(err)
	}
	rec, created, err := d.RecordDraft(ctx, "Karan Joshi", "sha256:aaa", "r-2", draftTime.Add(time.Hour), false)
	if err != nil {
		t.Fatal(err)
	}
	if created || rec.DraftID != "r-1" {
		t.Errorf("duplicate: created=%v rec=%+v; want existing r-1", created, rec)
	}
	list, _ := d.DraftsByOwner(ctx, "Karan Joshi")
	if len(list) != 1 || list[0].DraftID != "r-1" {
		t.Errorf("rows = %+v, want exactly the first record", list)
	}
}

func TestRecordDraftForceReplaces(t *testing.T) {
	ctx := context.Background()
	d := openMigrated(t)
	_, _, _ = d.RecordDraft(ctx, "Karan Joshi", "sha256:aaa", "r-1", draftTime, false)
	rec, created, err := d.RecordDraft(ctx, "Karan Joshi", "sha256:aaa", "r-2", draftTime.Add(time.Hour), true)
	if err != nil || !created || rec.DraftID != "r-2" {
		t.Fatalf("force: %+v created=%v err=%v", rec, created, err)
	}
	list, _ := d.DraftsByOwner(ctx, "Karan Joshi")
	if len(list) != 1 || list[0].DraftID != "r-2" {
		t.Errorf("rows = %+v, want one record r-2", list)
	}
}

// TC-EML-11: a changed item set gives a new hash and is allowed.
func TestRecordDraftChangedHashAllowed(t *testing.T) {
	ctx := context.Background()
	d := openMigrated(t)
	_, _, _ = d.RecordDraft(ctx, "Karan Joshi", "sha256:aaa", "r-1", draftTime, false)
	_, created, err := d.RecordDraft(ctx, "Karan Joshi", "sha256:bbb", "r-2", draftTime.Add(time.Hour), false)
	if err != nil || !created {
		t.Fatalf("created=%v err=%v", created, err)
	}
	list, _ := d.DraftsByOwner(ctx, "Karan Joshi")
	if len(list) != 2 || list[0].DraftID != "r-1" || list[1].DraftID != "r-2" {
		t.Errorf("rows = %+v, want r-1 then r-2", list)
	}
}

func TestRecordDraftRefusesMissingFields(t *testing.T) {
	ctx := context.Background()
	d := openMigrated(t)
	tests := []struct{ name, owner, hash, id string }{
		{"no draft id", "Karan Joshi", "sha256:aaa", ""},
		{"blank draft id", "Karan Joshi", "sha256:aaa", "  "},
		{"no owner", "", "sha256:aaa", "r-1"},
		{"no hash", "Karan Joshi", "", "r-1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, created, err := d.RecordDraft(ctx, tt.owner, tt.hash, tt.id, draftTime, false); err == nil || created {
				t.Errorf("created=%v err=%v; want refusal", created, err)
			}
		})
	}
	var n int
	if err := d.sql.QueryRow(`SELECT COUNT(*) FROM drafts`).Scan(&n); err != nil || n != 0 {
		t.Errorf("drafts rows = %d err=%v, want 0", n, err)
	}
}

func TestDraftsByOwnerFiltersOwner(t *testing.T) {
	ctx := context.Background()
	d := openMigrated(t)
	_, _, _ = d.RecordDraft(ctx, "Karan Joshi", "sha256:aaa", "r-1", draftTime, false)
	_, _, _ = d.RecordDraft(ctx, "Meera Iyer", "sha256:ccc", "r-3", draftTime, false)
	list, err := d.DraftsByOwner(ctx, "Meera Iyer")
	if err != nil || len(list) != 1 || list[0].DraftID != "r-3" {
		t.Errorf("list=%+v err=%v", list, err)
	}
	if list, _ := d.DraftsByOwner(ctx, "Nobody"); len(list) != 0 {
		t.Errorf("unknown owner: %+v", list)
	}
}

func TestRecordDraftSurvivesReopen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "s", "a.db")
	d, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if _, _, err := d.RecordDraft(ctx, "Karan Joshi", "sha256:aaa", "r-1", draftTime, false); err != nil {
		t.Fatal(err)
	}
	_ = d.Close()

	d2, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer d2.Close()
	rec, ok, err := d2.DraftByHash(ctx, "sha256:aaa")
	if err != nil || !ok || rec.DraftID != "r-1" {
		t.Errorf("after reopen: %+v ok=%v err=%v", rec, ok, err)
	}
}
