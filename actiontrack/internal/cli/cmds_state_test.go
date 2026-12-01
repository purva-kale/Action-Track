package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"actiontrack/internal/app"
	"actiontrack/internal/model"
	"actiontrack/internal/people"
	"actiontrack/internal/store"
	"actiontrack/internal/testutil"
)

// stEnv is a temp notes copy, a temp database already ingested from it and a
// temp people registry seeded from the golden people.
type stEnv struct {
	notes, db, people string
	reg               *people.Registry
	golden            stGolden
}

type stGolden struct {
	People []string `json:"people"`
	Files  map[string]struct {
		Items []stGoldenItem `json:"items"`
	} `json:"files"`
	Chains map[string]struct {
		Owner   string `json:"owner"`
		Status  string `json:"status"`
		Members int    `json:"members"`
		Due     string `json:"due"`
	} `json:"chains"`
}

type stGoldenItem struct {
	Owners     []string `json:"owners"`
	Unassigned bool     `json:"unassigned"`
	Unresolved []string `json:"unresolved"`
	Status     string   `json:"status"`
	Due        string   `json:"due"`
	Chain      string   `json:"chain"`
}

func newStEnv(t *testing.T) *stEnv {
	t.Helper()
	raw, err := os.ReadFile("../../testdata/golden/items.json")
	if err != nil {
		t.Fatal(err)
	}
	e := &stEnv{}
	if err := json.Unmarshal(raw, &e.golden); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	e.notes = testutil.TempFixtureDir(t)
	e.db = filepath.Join(dir, "state", "actiontrack.db")
	e.people = filepath.Join(dir, "people.yaml")
	reg, err := people.LoadRegistry(e.people) // missing file: empty registry bound to the path
	if err != nil {
		t.Fatal(err)
	}
	reg.Seed(e.golden.People)
	if err := reg.Save(); err != nil {
		t.Fatal(err)
	}
	e.reg = reg
	db := e.open(t)
	defer db.Close()
	e.ingest(t, db)
	return e
}

func (e *stEnv) open(t *testing.T) *store.DB {
	t.Helper()
	db, err := store.Open(context.Background(), e.db)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	return db
}

func (e *stEnv) ingest(t *testing.T, db *store.DB) {
	t.Helper()
	if _, err := app.Ingest(context.Background(), db, app.IngestRequest{NotesDir: e.notes, Registry: e.reg}); err != nil {
		t.Fatal(err)
	}
}

func (e *stEnv) run(args ...string) (code int, stdout, stderr string) {
	var out, errb bytes.Buffer
	full := append([]string{"--db", e.db, "--people", e.people, "--as-of", "2026-10-15"}, args...)
	code = Execute(full, &out, &errb, testEnv(nil))
	return code, out.String(), errb.String()
}

func (e *stEnv) rows(t *testing.T) []app.ListRow {
	t.Helper()
	db := e.open(t)
	defer db.Close()
	rows, err := app.List(context.Background(), db, app.ListFilter{}, model.MustDate("2026-10-15"))
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

// expectedSummary derives the summary from the golden file alone: items with a
// golden chain group together, every other item is its own chain.
func (e *stEnv) expectedSummary(t *testing.T) sumResult {
	t.Helper()
	asOf := model.MustDate("2026-10-15")
	type chain struct {
		owners            []string
		unassigned, unres bool
		done              bool
		due               string
	}
	var all []chain
	seen := map[string]bool{}
	for _, f := range e.golden.Files {
		for _, it := range f.Items {
			if it.Chain != "" {
				if seen[it.Chain] {
					continue
				}
				seen[it.Chain] = true
				c := e.golden.Chains[it.Chain]
				due := c.Due
				if c.Members == 1 { // golden lists no due for singleton chains; the item has it
					due = it.Due
				}
				all = append(all, chain{owners: []string{c.Owner}, done: c.Status == "done", due: due})
				continue
			}
			all = append(all, chain{owners: it.Owners, unassigned: it.Unassigned, unres: len(it.Unresolved) > 0,
				done: it.Status == "done", due: it.Due})
		}
	}
	by := map[string]*sumOwner{}
	var want sumResult
	for _, c := range all {
		switch {
		case c.unassigned:
			want.Unassigned++
			continue
		case c.unres:
			want.Unresolved++
			continue
		}
		for _, name := range c.owners {
			o := by[name]
			if o == nil {
				o = &sumOwner{Name: name}
				by[name] = o
			}
			switch {
			case c.done:
				o.Done++
			default:
				o.Open++
				if c.due != "" && model.MustDate(c.due).Before(asOf) {
					o.Overdue++
				}
			}
		}
	}
	for _, o := range by {
		want.Owners = append(want.Owners, *o)
	}
	sort.Slice(want.Owners, func(i, j int) bool { return want.Owners[i].Name < want.Owners[j].Name })
	return want
}

func TestSummaryMatchesGolden(t *testing.T) {
	e := newStEnv(t)
	want := e.expectedSummary(t)
	got := sumCount(e.rows(t))
	if got.Unresolved != want.Unresolved || got.Unassigned != want.Unassigned {
		t.Errorf("unresolved/unassigned = %d/%d, golden %d/%d", got.Unresolved, got.Unassigned, want.Unresolved, want.Unassigned)
	}
	if len(got.Owners) != len(want.Owners) {
		t.Fatalf("owners = %+v, golden %+v", got.Owners, want.Owners)
	}
	for i := range want.Owners {
		if got.Owners[i] != want.Owners[i] {
			t.Errorf("owner row %d = %+v, golden %+v", i, got.Owners[i], want.Owners[i])
		}
	}
}

func TestSummaryCommandOutputIsDeterministic(t *testing.T) {
	e := newStEnv(t)
	code, out1, errs := e.run("summary")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errs)
	}
	_, out2, _ := e.run("summary")
	if out1 != out2 {
		t.Error("summary output differs between runs")
	}
	for _, s := range []string{"Summary as of 2026-10-15", "OWNER", "Priya Nair", "Priya Shah", "Owner unresolved", "Unassigned"} {
		if !strings.Contains(out1, s) {
			t.Errorf("output missing %q:\n%s", s, out1)
		}
	}
	if strings.Contains(out1, "@") {
		t.Error("summary must not print email addresses")
	}
	if code, _, _ := e.run("summary", "extra"); code != ExitUsage {
		t.Errorf("summary with an argument: exit %d, want %d", code, ExitUsage)
	}
}

func (e *stEnv) firstRow(t *testing.T, pred func(app.ListRow) bool) app.ListRow {
	t.Helper()
	for _, r := range e.rows(t) {
		if pred(r) {
			return r
		}
	}
	t.Fatal("no chain matches the predicate")
	return app.ListRow{}
}

func TestCompleteMarksDoneIsIdempotentAndLeavesNotesAlone(t *testing.T) {
	e := newStEnv(t)
	before, err := testutil.NotesHash(e.notes)
	if err != nil {
		t.Fatal(err)
	}
	open := e.firstRow(t, func(r app.ListRow) bool { return r.Status == model.StatusOpen })

	code, out, errs := e.run("complete", open.ChainID)
	if code != 0 || !strings.Contains(out, "Marked "+open.ChainID+" as done") {
		t.Fatalf("exit %d, out %q, err %q", code, out, errs)
	}
	code, out, _ = e.run("complete", open.ChainID)
	if code != 0 || !strings.Contains(out, "already done") {
		t.Errorf("second complete: exit %d, out %q", code, out)
	}
	db := e.open(t)
	defer db.Close()
	c, err := db.Chain(context.Background(), open.ChainID)
	if err != nil || c.Status != model.StatusDone {
		t.Errorf("chain status = %v, err %v; want done", c.Status, err)
	}
	// Re-ingesting must not undo the completion.
	e.ingest(t, db)
	if c, _ := db.Chain(context.Background(), open.ChainID); c.Status != model.StatusDone {
		t.Error("re-ingest reopened a manually completed chain")
	}
	after, err := testutil.NotesHash(e.notes)
	if err != nil || after != before {
		t.Errorf("notes changed (err %v)", err)
	}
}

func TestCompleteErrors(t *testing.T) {
	e := newStEnv(t)
	done := e.firstRow(t, func(r app.ListRow) bool { return r.Status == model.StatusDone })
	tests := []struct {
		name     string
		args     []string
		wantCode int
		wantOut  string
	}{
		{"unknown id", []string{"complete", "AT-9999"}, ExitFailure, ""},
		{"no id", []string{"complete"}, ExitUsage, ""},
		{"two ids", []string{"complete", "AT-0001", "AT-0002"}, ExitUsage, ""},
		{"already done from notes", []string{"complete", done.ChainID}, 0, "already done"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, out, errs := e.run(tt.args...)
			if code != tt.wantCode {
				t.Fatalf("exit %d, want %d (out %q, err %q)", code, tt.wantCode, out, errs)
			}
			if !strings.Contains(out, tt.wantOut) {
				t.Errorf("out %q missing %q", out, tt.wantOut)
			}
		})
	}
}

func TestResolveRecordsDecisionAndNextIngestAppliesIt(t *testing.T) {
	e := newStEnv(t)
	unres := e.firstRow(t, func(r app.ListRow) bool {
		return len(r.Owners) == 0 && sumHasFlag(r, model.FlagOwnerUnresolved)
	})
	code, out, errs := e.run("resolve", unres.ChainID, "--owner", "Priya Shah")
	if code != 0 || !strings.Contains(out, "applies on the next ingest") {
		t.Fatalf("exit %d, out %q, err %q", code, out, errs)
	}
	db := e.open(t)
	defer db.Close()
	e.ingest(t, db)
	rows, err := app.List(context.Background(), db, app.ListFilter{ChainID: unres.ChainID}, model.MustDate("2026-10-15"))
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows %v, err %v", rows, err)
	}
	if got := rows[0].Owners; len(got) != 1 || got[0] != "Priya Shah" {
		t.Errorf("owners after re-ingest = %v, want [Priya Shah]", got)
	}
}

func TestResolveRejections(t *testing.T) {
	e := newStEnv(t)
	unres := e.firstRow(t, func(r app.ListRow) bool {
		return len(r.Owners) == 0 && sumHasFlag(r, model.FlagOwnerUnresolved)
	})
	resolved := e.firstRow(t, func(r app.ListRow) bool { return len(r.Owners) > 0 })
	tests := []struct {
		name     string
		args     []string
		wantCode int
		wantErr  string
	}{
		{"unknown person", []string{"resolve", unres.ChainID, "--owner", "Zed Nobody"}, ExitFailure, "not in the people registry"},
		{"ambiguous first name", []string{"resolve", unres.ChainID, "--owner", "Priya"}, ExitFailure, "Priya Nair, Priya Shah"},
		{"chain without unresolved owner", []string{"resolve", resolved.ChainID, "--owner", "Priya Nair"}, ExitFailure, "no unresolved owner"},
		{"unknown chain", []string{"resolve", "AT-9999", "--owner", "Priya Nair"}, ExitFailure, "unknown chain id"},
		{"missing --owner", []string{"resolve", unres.ChainID}, ExitUsage, "--owner is required"},
		{"missing id", []string{"resolve", "--owner", "Priya Nair"}, ExitUsage, "exactly one chain id"},
	}
	emailLike := regexp.MustCompile(`\S+@\S+`)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, out, errs := e.run(tt.args...)
			if code != tt.wantCode {
				t.Fatalf("exit %d, want %d (out %q, err %q)", code, tt.wantCode, out, errs)
			}
			if !strings.Contains(errs, tt.wantErr) {
				t.Errorf("stderr %q missing %q", errs, tt.wantErr)
			}
			if emailLike.MatchString(errs + out) {
				t.Error("output must never contain an email address")
			}
		})
	}
	// Rejected input stores nothing: the chain is still unresolved.
	db := e.open(t)
	defer db.Close()
	dec, err := db.OwnerDecisions(context.Background())
	if err != nil || len(dec) != 0 {
		t.Errorf("decisions = %v, err %v; want none", dec, err)
	}
}
