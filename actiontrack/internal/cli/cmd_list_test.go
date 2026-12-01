package cli

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"actiontrack/internal/app"
	"actiontrack/internal/people"
	"actiontrack/internal/store"
	"actiontrack/internal/testutil"
)

// lstFixtureDB ingests a temp copy of notes/ into a temp database and returns
// the database path.
func lstFixtureDB(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile("../../testdata/golden/items.json")
	if err != nil {
		t.Fatal(err)
	}
	var g struct {
		People []string `json:"people"`
	}
	if err := json.Unmarshal(raw, &g); err != nil {
		t.Fatal(err)
	}
	reg := &people.Registry{}
	reg.Seed(g.People)

	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "actiontrack.db")
	db, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := app.Ingest(ctx, db, app.IngestRequest{NotesDir: testutil.TempFixtureDir(t), Registry: reg}); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	return dbPath
}

func lstRun(t *testing.T, db string, args ...string) (int, string, string) {
	t.Helper()
	var out, errb bytes.Buffer
	full := append([]string{"--db", db, "--as-of", "2026-10-15"}, args...)
	code := Execute(full, &out, &errb, testEnv(nil))
	return code, out.String(), errb.String()
}

type lstRowJSON struct {
	ID       string   `json:"id"`
	Status   string   `json:"status"`
	Overdue  bool     `json:"overdue"`
	Owners   []string `json:"owners"`
	Due      *string  `json:"due"`
	DueState string   `json:"due_state"`
	DueRaw   string   `json:"due_raw"`
	Flags    []string `json:"flags"`
}

func lstJSON(t *testing.T, db string, args ...string) []lstRowJSON {
	t.Helper()
	code, out, errs := lstRun(t, db, append([]string{"list", "--json"}, args...)...)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errs)
	}
	var rows []lstRowJSON
	if err := json.Unmarshal([]byte(out), &rows); err != nil {
		t.Fatalf("invalid json: %v\n%s", err, out)
	}
	return rows
}

func TestListJSONAndFilters(t *testing.T) {
	db := lstFixtureDB(t)

	all := lstJSON(t, db)
	if len(all) != 96 {
		t.Fatalf("all chains = %d, want 96", len(all))
	}
	var open, done, overdue int
	for _, r := range all {
		switch r.Status {
		case "open":
			open++
		case "done":
			done++
		}
		if r.Overdue {
			overdue++
			if r.Status != "open" || r.Due == nil || *r.Due >= "2026-10-15" {
				t.Errorf("%s wrongly overdue: %+v", r.ID, r)
			}
		}
		if r.Due == nil && r.DueState == "resolved" {
			t.Errorf("%s resolved without a date", r.ID)
		}
	}
	if open+done != len(all) || overdue == 0 {
		t.Fatalf("open %d done %d overdue %d of %d", open, done, overdue, len(all))
	}

	if got := len(lstJSON(t, db, "--status", "open")); got != open {
		t.Errorf("--status open = %d, want %d", got, open)
	}
	if got := len(lstJSON(t, db, "--status", "done")); got != done {
		t.Errorf("--status done = %d, want %d", got, done)
	}
	if got := len(lstJSON(t, db, "--status", "overdue")); got != overdue {
		t.Errorf("--status overdue = %d, want %d", got, overdue)
	}
	// Moving the as-of date back removes overdue items.
	code, out, _ := lstRun(t, db, "--as-of", "2026-09-01", "list", "--status", "overdue", "--json")
	if code != 0 || strings.TrimSpace(out) != "[]" {
		t.Errorf("overdue as of 2026-09-01: code %d out %q, want []", code, out)
	}

	for _, r := range lstJSON(t, db, "--unassigned") {
		if len(r.Owners) != 0 {
			t.Errorf("--unassigned returned owners %v", r.Owners)
		}
	}
	for _, r := range lstJSON(t, db, "--flagged") {
		if len(r.Flags) == 0 {
			t.Errorf("--flagged returned unflagged %s", r.ID)
		}
	}
	for _, r := range lstJSON(t, db, "--due-before", "2026-09-10") {
		if r.Due == nil || *r.Due >= "2026-09-10" {
			t.Errorf("--due-before returned %+v", r)
		}
	}
	owned := lstJSON(t, db, "--owner", "Karan Joshi")
	if len(owned) == 0 {
		t.Fatal("no chains for Karan Joshi")
	}
	for _, r := range owned {
		if !strings.Contains(strings.Join(r.Owners, ","), "Karan Joshi") {
			t.Errorf("--owner returned %v", r.Owners)
		}
	}
	if one := lstJSON(t, db, "--chain", all[0].ID); len(one) != 1 || one[0].ID != all[0].ID {
		t.Errorf("--chain returned %v", one)
	}
}

func TestListUnresolvedDueShowsRawPhrase(t *testing.T) {
	db := lstFixtureDB(t)
	var phrase string
	for _, r := range lstJSON(t, db) {
		if r.DueState == "unresolved" {
			phrase = r.DueRaw
			if r.Due != nil {
				t.Errorf("%s unresolved but has a date", r.ID)
			}
			if r.Overdue {
				t.Errorf("%s unresolved but overdue", r.ID)
			}
		}
	}
	if phrase == "" {
		t.Skip("no unresolved due phrase persisted in this dataset")
	}
	_, table, _ := lstRun(t, db, "list")
	if !strings.Contains(table, "date unresolved: "+phrase) {
		t.Errorf("table does not show %q", "date unresolved: "+phrase)
	}
}

func TestListTable(t *testing.T) {
	db := lstFixtureDB(t)
	code, out, errs := lstRun(t, db, "list", "--status", "overdue")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errs)
	}
	for _, want := range []string{"ID", "STATUS", "OWNER", "DUE", "FLAGS", "ACTION", "SOURCE", "overdue", "item(s)", ".md:"} {
		if !strings.Contains(out, want) {
			t.Errorf("table missing %q:\n%s", want, out)
		}
	}
	_, again, _ := lstRun(t, db, "list", "--status", "overdue")
	if again != out {
		t.Error("table output is not deterministic")
	}
	_, empty, _ := lstRun(t, db, "--as-of", "2026-09-01", "list", "--status", "overdue")
	if strings.TrimSpace(empty) != "No matching action items." {
		t.Errorf("empty table = %q", empty)
	}
	_, flagged, _ := lstRun(t, db, "list", "--flagged")
	if !strings.Contains(flagged, "possible_duplicate") {
		t.Errorf("flags not visible:\n%s", flagged)
	}
}

func TestListCSV(t *testing.T) {
	db := lstFixtureDB(t)
	code, out, errs := lstRun(t, db, "list", "--csv")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errs)
	}
	recs, err := csv.NewReader(strings.NewReader(out)).ReadAll()
	if err != nil {
		t.Fatalf("invalid csv: %v", err)
	}
	if len(recs) != 97 || recs[0][0] != "id" || len(recs[0]) != 10 {
		t.Fatalf("csv rows %d header %v", len(recs), recs[0])
	}
	for _, r := range recs[1:] {
		if len(r) != 10 {
			t.Fatalf("ragged row %v", r)
		}
	}
}

func TestListCSVEscapesFormulas(t *testing.T) {
	for in, want := range map[string]string{"=SUM(A1)": "'=SUM(A1)", "@x": "'@x", "-1": "'-1", "plain": "plain", "": ""} {
		if got := lstCSVSafe(in); got != want {
			t.Errorf("lstCSVSafe(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestListErrors(t *testing.T) {
	db := lstFixtureDB(t)
	tests := []struct {
		name string
		args []string
		code int
		msg  string
	}{
		{"ambiguous first name", []string{"list", "--owner", "Priya"}, ExitFailure, "Priya Nair"},
		{"unknown owner", []string{"list", "--owner", "Nobody Here"}, ExitFailure, "Nobody Here"},
		{"invalid status", []string{"list", "--status", "late"}, ExitUsage, "status"},
		{"bad due date", []string{"list", "--due-before", "tomorrow"}, ExitUsage, "--due-before"},
		{"owner and unassigned", []string{"list", "--owner", "Karan Joshi", "--unassigned"}, ExitUsage, "unassigned"},
		{"json and csv", []string{"list", "--json", "--csv"}, ExitUsage, "--json"},
		{"extra argument", []string{"list", "oops"}, ExitUsage, "oops"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, out, errs := lstRun(t, db, tt.args...)
			if code != tt.code {
				t.Fatalf("exit = %d, want %d (stderr %q)", code, tt.code, errs)
			}
			if out != "" {
				t.Errorf("unexpected stdout %q", out)
			}
			if !strings.Contains(errs, tt.msg) {
				t.Errorf("stderr %q missing %q", errs, tt.msg)
			}
		})
	}
}

func TestListDoesNotModifyNotes(t *testing.T) {
	before, err := testutil.NotesHash(filepath.Join("..", "..", "..", "notes"))
	if err != nil {
		t.Fatal(err)
	}
	db := lstFixtureDB(t)
	lstRun(t, db, "list")
	after, err := testutil.NotesHash(filepath.Join("..", "..", "..", "notes"))
	if err != nil {
		t.Fatal(err)
	}
	if before != after {
		t.Error("notes/ changed")
	}
}
