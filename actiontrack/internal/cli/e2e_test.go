package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"actiontrack/internal/people"
	"actiontrack/internal/testutil"

	"gopkg.in/yaml.v3"
)

const e2eAsOf = "2026-10-15"

type e2eRow struct {
	ID       string   `json:"id"`
	Status   string   `json:"status"`
	Overdue  bool     `json:"overdue"`
	Owners   []string `json:"owners"`
	Action   string   `json:"action"`
	Flags    []string `json:"flags"`
	DueState string   `json:"due_state"`
}

type e2ePayload struct {
	Owner   string   `json:"owner"`
	To      string   `json:"to"`
	Subject string   `json:"subject"`
	Body    string   `json:"body"`
	ItemIDs []string `json:"item_ids"`
	Hash    string   `json:"hash"`
}

type e2eEnv struct {
	notes, db, people string
	notesHash         string
}

// e2eNew prepares a temp copy of the notes, a temp database path and a
// registry with example.com addresses. Lena Fischer has no email.
func e2eNew(t *testing.T) *e2eEnv {
	t.Helper()
	g := fuLoadGolden(t)
	reg := &people.Registry{}
	reg.Seed(g.People)
	for i := range reg.People {
		if reg.People[i].Name == "Lena Fischer" {
			continue
		}
		slug := strings.ToLower(strings.ReplaceAll(reg.People[i].Name, " ", "."))
		reg.People[i].Email = slug + "@example.com"
	}
	dir := t.TempDir()
	e := &e2eEnv{
		notes:  testutil.TempFixtureDir(t),
		db:     filepath.Join(dir, "store", "actiontrack.db"),
		people: filepath.Join(dir, "people.yaml"),
	}
	raw, err := yaml.Marshal(struct {
		People []people.Person `yaml:"people"`
	}{reg.People})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(e.people, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if e.notesHash, err = testutil.NotesHash(e.notes); err != nil {
		t.Fatal(err)
	}
	return e
}

func (e *e2eEnv) run(args ...string) (code int, stdout, stderr string) {
	var out, errb bytes.Buffer
	full := append([]string{"--db", e.db, "--people", e.people, "--as-of", e2eAsOf}, args...)
	code = Execute(full, &out, &errb, fuEnv())
	return code, out.String(), errb.String()
}

func (e *e2eEnv) mustRun(t *testing.T, args ...string) string {
	t.Helper()
	code, out, errs := e.run(args...)
	if code != 0 {
		t.Fatalf("%v: exit %d\nstdout: %s\nstderr: %s", args, code, out, errs)
	}
	return out
}

func (e *e2eEnv) rows(t *testing.T, args ...string) []e2eRow {
	t.Helper()
	out := e.mustRun(t, append([]string{"list", "--json"}, args...)...)
	var rows []e2eRow
	if err := json.Unmarshal([]byte(out), &rows); err != nil {
		t.Fatalf("list --json is not a JSON array of rows: %v\n%.300s", err, out)
	}
	return rows
}

func (e *e2eEnv) payload(t *testing.T, owner string) e2ePayload {
	t.Helper()
	var p e2ePayload
	if err := json.Unmarshal([]byte(e.mustRun(t, "followup", "--owner", owner, "--json")), &p); err != nil {
		t.Fatal(err)
	}
	return p
}

func (e *e2eEnv) assertNotesUnchanged(t *testing.T) {
	t.Helper()
	got, err := testutil.NotesHash(e.notes)
	if err != nil {
		t.Fatal(err)
	}
	if got != e.notesHash {
		t.Fatal("notes were modified")
	}
}

func e2eCount(rows []e2eRow, pred func(e2eRow) bool) int {
	n := 0
	for _, r := range rows {
		if pred(r) {
			n++
		}
	}
	return n
}

// e2eGoldenDone counts chains that are done per the golden file: a named
// chain uses its chain status, every other item is its own chain.
func e2eGoldenDone(t *testing.T) (total, done int) {
	t.Helper()
	g := fuLoadGolden(t)
	named := map[string]bool{}
	for _, f := range g.Files {
		for _, it := range f.Items {
			if it.Chain == "" {
				total++
				if it.Status == "done" {
					done++
				}
				continue
			}
			named[it.Chain] = true
		}
	}
	for name := range named {
		total++
		if g.Chains[name].Status == "done" {
			done++
		}
	}
	return total, done
}

func TestE2EFullWorkflow(t *testing.T) {
	e := e2eNew(t)

	// ingest
	out := e.mustRun(t, "ingest", e.notes)
	if !strings.Contains(out, "Stored: 119 items in 96 chains") {
		t.Fatalf("unexpected ingest output:\n%s", out)
	}

	// list: open/overdue/done match golden-derived counts and each other
	all := e.rows(t)
	total, goldenDone := e2eGoldenDone(t)
	if len(all) != total {
		t.Fatalf("chains = %d, golden-derived %d", len(all), total)
	}
	done := e.rows(t, "--status", "done")
	open := e.rows(t, "--status", "open")
	overdue := e.rows(t, "--status", "overdue")
	if len(done) != goldenDone {
		t.Errorf("done chains = %d, golden-derived %d", len(done), goldenDone)
	}
	if len(done)+len(open) < len(all) || len(open) != e2eCount(all, func(r e2eRow) bool { return r.Status != "done" }) {
		t.Errorf("open(%d)+done(%d) inconsistent with %d chains", len(open), len(done), len(all))
	}
	if len(overdue) == 0 || len(overdue) > len(open) {
		t.Errorf("overdue = %d of %d open", len(overdue), len(open))
	}
	for _, r := range overdue {
		if r.Status == "done" {
			t.Errorf("overdue row %s is done", r.ID)
		}
	}

	// resolve: pick a chain with an unresolved owner
	var target e2eRow
	for _, r := range all {
		if len(r.Owners) == 0 && containsFlag(r.Flags, "owner_unresolved") {
			target = r
			break
		}
	}
	if target.ID == "" {
		t.Fatal("no chain with an unresolved owner found")
	}
	e.mustRun(t, "resolve", target.ID, "--owner", "Priya Nair")

	// complete an open chain; completing twice is idempotent
	var toComplete e2eRow
	for _, r := range open {
		if r.ID != target.ID {
			toComplete = r
			break
		}
	}
	e.mustRun(t, "complete", toComplete.ID)
	if again := e.mustRun(t, "complete", toComplete.ID); !strings.Contains(again, "already done") {
		t.Errorf("second complete: %q", again)
	}

	// re-ingest: idempotent, completion and decision preserved
	before := e.rows(t)
	e.mustRun(t, "ingest", e.notes)
	after := e.rows(t)
	if len(after) != len(all) {
		t.Fatalf("re-ingest changed chain count: %d -> %d", len(all), len(after))
	}
	for _, r := range after {
		if r.ID == toComplete.ID && r.Status != "done" {
			t.Errorf("completed chain %s reopened by re-ingest", r.ID)
		}
		if r.ID == target.ID && !containsStr(r.Owners, "Priya Nair") {
			t.Errorf("resolved owner not applied after re-ingest: %v", r.Owners)
		}
	}
	if len(e.rows(t, "--status", "done")) != len(done)+1 {
		t.Errorf("done count after complete+re-ingest != %d", len(done)+1)
	}
	_ = before

	// followup dry run, then record-draft, then followup again
	p := e.payload(t, "Karan Joshi")
	if p.To != "karan.joshi@example.com" || len(p.ItemIDs) == 0 || !strings.HasPrefix(p.Hash, "sha256:") {
		t.Fatalf("unexpected payload: %+v", p)
	}
	dry := e.mustRun(t, "followup", "--owner", "Karan Joshi")
	if !strings.Contains(dry, p.Subject) {
		t.Errorf("dry run lacks subject %q", p.Subject)
	}
	e.mustRun(t, "followup", "--record-draft", "--owner", "Karan Joshi", "--hash", p.Hash, "--draft-id", "draft-e2e-1")
	second := e.mustRun(t, "followup", "--record-draft", "--owner", "Karan Joshi", "--hash", p.Hash, "--draft-id", "draft-e2e-2")
	if !strings.Contains(second, "already recorded as draft-e2e-1") {
		t.Errorf("repeat record-draft output: %q", second)
	}
	if p2 := e.payload(t, "Karan Joshi"); p2.Hash != p.Hash {
		t.Error("payload hash changed without any data change")
	}

	e.assertNotesUnchanged(t)
}

func containsFlag(flags []string, f string) bool { return containsStr(flags, f) }

func containsStr(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func TestE2EErrorPaths(t *testing.T) {
	e := e2eNew(t)
	e.mustRun(t, "ingest", e.notes)

	tests := []struct {
		name string
		args []string
		code int
		want string
	}{
		{"missing folder", []string{"ingest", filepath.Join(t.TempDir(), "nope")}, 1, ""},
		{"ambiguous owner list", []string{"list", "--owner", "Priya"}, 1, "Priya"},
		{"ambiguous owner followup", []string{"followup", "--owner", "Priya"}, 1, "Priya"},
		{"owner without email", []string{"followup", "--owner", "Lena Fischer"}, 1, "Lena Fischer"},
		{"unknown owner", []string{"followup", "--owner", "Nobody Atall"}, 1, ""},
		{"unknown chain", []string{"complete", "AT-9999"}, 1, ""},
		{"invalid status", []string{"list", "--status", "bogus"}, 2, ""},
		{"unknown command", []string{"frobnicate"}, 2, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, stdout, stderr := e.run(tt.args...)
			if code != tt.code {
				t.Fatalf("exit = %d, want %d\nstderr: %s", code, tt.code, stderr)
			}
			if tt.code == 1 && stdout != "" && strings.HasPrefix(tt.name, "ambiguous") {
				t.Errorf("stdout not empty on error: %q", stdout)
			}
			if tt.want != "" && !strings.Contains(stderr, tt.want) {
				t.Errorf("stderr %q lacks %q", stderr, tt.want)
			}
			if strings.Contains(stderr, "@") {
				t.Errorf("error output contains an email address: %q", stderr)
			}
		})
	}
	e.assertNotesUnchanged(t)
}

func TestE2EStrictExitCodes(t *testing.T) {
	e := e2eNew(t)
	// The sample notes always produce warnings (3 skipped files).
	if code, _, _ := e.run("ingest", e.notes); code != 0 {
		t.Errorf("ingest without --strict exit = %d, want 0", code)
	}
	if code, _, _ := e.run("--strict", "ingest", e.notes); code != 3 {
		t.Errorf("ingest with --strict exit = %d, want 3", code)
	}
	// A clean folder has no warnings, so --strict still exits 0.
	clean := t.TempDir()
	src, err := os.ReadFile(filepath.Join(e.notes, "2026-09-01-quote-portal-kickoff.md"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(clean, "2026-09-01-quote-portal-kickoff.md"), src, 0o600); err != nil {
		t.Fatal(err)
	}
	if code, _, errs := e.run("--strict", "ingest", clean); code != 0 {
		t.Errorf("clean ingest with --strict exit = %d, want 0 (%s)", code, errs)
	}
	e.assertNotesUnchanged(t)
}

// TC-NFR-02: identical inputs give byte-identical output.
func TestE2EDeterminism(t *testing.T) {
	a, b := e2eNew(t), e2eNew(t)
	a.mustRun(t, "ingest", a.notes)
	b.mustRun(t, "ingest", b.notes)
	for _, args := range [][]string{
		{"list"}, {"list", "--json"}, {"list", "--csv"}, {"summary"},
		{"followup", "--owner", "Karan Joshi"}, {"followup", "--owner", "Karan Joshi", "--json"},
	} {
		oa, ob := a.mustRun(t, args...), b.mustRun(t, args...)
		if oa != ob {
			t.Errorf("%v: output differs between two fresh runs", args)
		}
		if again := a.mustRun(t, args...); again != oa {
			t.Errorf("%v: output differs between repeat runs", args)
		}
	}
	// Re-ingesting does not change any output.
	before := a.mustRun(t, "list", "--json")
	a.mustRun(t, "ingest", a.notes)
	if after := a.mustRun(t, "list", "--json"); after != before {
		t.Error("list output changed after a repeat ingest")
	}
}

// TC-NFR-01: a full ingest of the 36 sample notes is quick. A timeout is used
// instead of a stopwatch because only cmd/ may read the wall clock.
func TestE2EPerformanceBound(t *testing.T) {
	e := e2eNew(t)
	done := make(chan struct {
		code int
		err  string
	}, 1)
	go func() {
		code, _, errs := e.run("ingest", e.notes)
		done <- struct {
			code int
			err  string
		}{code, errs}
	}()
	select {
	case r := <-done:
		if r.code != 0 {
			t.Fatalf("ingest exit %d: %s", r.code, r.err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("full ingest did not finish within 10s")
	}
}
