package ingest

import (
	"encoding/json"
	"strings"
	"testing"

	"actiontrack/internal/testutil"
)

func TestBuildReportCountsAndRendering(t *testing.T) {
	files := []File{
		{Path: "a.md", Status: StatusOK, Content: []byte("# Meeting: A\nDate: 2026-09-01\n")},
		{Path: "2026-10-03-b.md", Status: StatusOK, Content: []byte("# Meeting: B\nDate: someday\n")},
		{Path: "c.md", Status: StatusSkipped, Reason: ReasonEmpty, Warning: "file is empty"},
		{Path: "d.txt", Status: StatusSkipped, Reason: ReasonNonMD},
		{Path: "e.md", Status: StatusOK, Content: []byte("---\ntitle: X\n")},
	}
	ignored := []IgnoredLine{
		{File: "b.md", Line: 9, Reason: "blockquote"},
		{File: "a.md", Line: 12, Reason: "code_fence"},
		{File: "a.md", Line: 3, Reason: "html_comment"},
	}
	r := BuildReport(files, ignored)

	if r.Seen != 5 || r.Ingested != 3 || len(r.Skipped) != 2 {
		t.Fatalf("counts = %d/%d/%d, want 5/3/2", r.Seen, r.Ingested, len(r.Skipped))
	}
	if r.SkippedByReason["empty"] != 1 || r.SkippedByReason["non_md"] != 1 {
		t.Errorf("SkippedByReason = %v", r.SkippedByReason)
	}
	codes := map[string]bool{}
	for _, w := range r.Warnings {
		codes[w.File+":"+w.Code] = true
	}
	for _, want := range []string{"2026-10-03-b.md:header_date_fallback", "e.md:front_matter", "e.md:date_unknown"} {
		if !codes[want] {
			t.Errorf("missing warning %s; got %v", want, r.Warnings)
		}
	}
	if r.Ignored[0].File != "a.md" || r.Ignored[0].Line != 3 || r.Ignored[2].File != "b.md" {
		t.Errorf("ignored lines not sorted: %v", r.Ignored)
	}
	if r.IgnoredByReason["blockquote"] != 1 {
		t.Errorf("IgnoredByReason = %v", r.IgnoredByReason)
	}

	text := r.Text()
	for _, want := range []string{"seen: 5", "ingested: 3", "skipped: 2", "c.md: empty (file is empty)", "d.txt: non_md", "b.md:9: blockquote"} {
		if !strings.Contains(text, want) {
			t.Errorf("text missing %q:\n%s", want, text)
		}
	}

	raw, err := r.JSON()
	if err != nil {
		t.Fatal(err)
	}
	var back RunReport
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatalf("JSON does not round-trip: %v", err)
	}
	if back.Seen != 5 || len(back.Skipped) != 2 || len(back.Ignored) != 3 {
		t.Errorf("round-tripped report differs: %+v", back)
	}
}

func TestBuildReportEmptyInput(t *testing.T) {
	r := BuildReport(nil, nil)
	if r.Seen != 0 || r.Ingested != 0 {
		t.Errorf("unexpected counts: %+v", r)
	}
	raw, err := r.JSON()
	if err != nil {
		t.Fatal(err)
	}
	// Empty collections must render as [] / {}, not null.
	if strings.Contains(string(raw), "null") {
		t.Errorf("JSON contains null: %s", raw)
	}
	if !strings.Contains(r.Text(), "seen: 0") {
		t.Errorf("text = %q", r.Text())
	}
}

func TestReportForFullDataset(t *testing.T) {
	dir := testutil.TempFixtureDir(t)
	before, err := testutil.NotesHash(dir)
	if err != nil {
		t.Fatal(err)
	}
	files, err := Scan(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	r := BuildReport(files, nil)

	if r.Seen != 36 || r.Ingested != 33 || len(r.Skipped) != 3 {
		t.Fatalf("counts = %d/%d/%d, want 36/33/3", r.Seen, r.Ingested, len(r.Skipped))
	}
	want := map[string]string{
		"2026-09-09-notes-final-v2.md": "empty",
		"scratch.md":                   "binary",
		"2026-09-19-offsite-draft.txt": "non_md",
	}
	for _, s := range r.Skipped {
		if want[s.File] != s.Reason {
			t.Errorf("skipped %s: reason %q, want %q", s.File, s.Reason, want[s.File])
		}
		delete(want, s.File)
	}
	if len(want) != 0 {
		t.Errorf("expected skips not reported: %v", want)
	}
	// untitled.md has no date; the 10-03 note falls back to its filename date.
	codes := map[string]bool{}
	for _, w := range r.Warnings {
		codes[w.File+":"+w.Code] = true
	}
	for _, key := range []string{"untitled.md:date_unknown", "2026-10-03-sales-pipeline.md:header_date_fallback"} {
		if !codes[key] {
			t.Errorf("missing warning %s; got %v", key, r.Warnings)
		}
	}
	text := r.Text()
	for _, f := range []string{"2026-09-09-notes-final-v2.md", "scratch.md", "2026-09-19-offsite-draft.txt"} {
		if !strings.Contains(text, f) {
			t.Errorf("text report missing %s", f)
		}
	}
	after, err := testutil.NotesHash(dir)
	if err != nil {
		t.Fatal(err)
	}
	if before != after {
		t.Error("notes copy changed during report build")
	}
}
