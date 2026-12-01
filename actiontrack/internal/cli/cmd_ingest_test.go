package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"actiontrack/internal/testutil"
)

func ingRun(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var out, errb bytes.Buffer
	env := Env{
		Now:    func() time.Time { return time.Date(2026, 10, 15, 0, 0, 0, 0, time.UTC) },
		Getenv: func(string) string { return "" },
	}
	code := Execute(args, &out, &errb, env)
	return code, out.String(), errb.String()
}

func ingSetup(t *testing.T) (notes, db, ppl string) {
	t.Helper()
	notes = testutil.TempFixtureDir(t)
	tmp := t.TempDir()
	return notes, filepath.Join(tmp, "store", "a.db"), filepath.Join(tmp, "people.yaml")
}

func TestIngestReportsCountsAndIsIdempotent(t *testing.T) {
	notes, db, ppl := ingSetup(t)
	before, err := testutil.NotesHash(notes)
	if err != nil {
		t.Fatal(err)
	}
	args := []string{"--db", db, "--people", ppl, "ingest", notes, "--seed-registry"}

	code, out1, _ := ingRun(t, args...)
	if code != 0 {
		t.Fatalf("exit = %d", code)
	}
	for _, want := range []string{"36", "33", "3"} {
		if !strings.Contains(out1, want) {
			t.Errorf("output missing %q:\n%s", want, out1)
		}
	}
	if !strings.Contains(out1, "Stored: 119 items in 96 chains") {
		t.Errorf("unexpected stored line:\n%s", out1)
	}

	code, out2, _ := ingRun(t, args...)
	if code != 0 {
		t.Fatalf("second exit = %d", code)
	}
	if !strings.Contains(out2, "Stored: 119 items in 96 chains") {
		t.Errorf("second run changed counts:\n%s", out2)
	}
	after, _ := testutil.NotesHash(notes)
	if before != after {
		t.Error("notes were modified")
	}
}

func TestIngestJSONReport(t *testing.T) {
	notes, db, ppl := ingSetup(t)
	code, out, _ := ingRun(t, "--db", db, "--people", ppl, "ingest", notes, "--json")
	if code != 0 {
		t.Fatalf("exit = %d", code)
	}
	if !strings.Contains(out, `"ingested": 33`) {
		t.Errorf("json missing ingested count:\n%s", out)
	}
}

func TestIngestExitCodes(t *testing.T) {
	notes, db, ppl := ingSetup(t)
	base := []string{"--db", db, "--people", ppl}
	tests := []struct {
		name string
		args []string
		want int
	}{
		{"missing folder", append(base, "ingest", filepath.Join(t.TempDir(), "nope")), 1},
		{"no folder arg", append(base, "ingest"), 2},
		{"two folder args", append(base, "ingest", notes, notes), 2},
		{"unknown flag", append(base, "ingest", notes, "--bogus"), 2},
		{"warnings without strict", append(base, "ingest", notes), 0},
		{"warnings with strict", append(base, "--strict", "ingest", notes), 3},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if code, _, _ := ingRun(t, tt.args...); code != tt.want {
				t.Errorf("exit = %d, want %d", code, tt.want)
			}
		})
	}
}

func TestIngestDefaultIsNotRecursive(t *testing.T) {
	notes, db, ppl := ingSetup(t)
	// A sub-folder note must be ignored unless --recursive is given.
	sub := filepath.Join(notes, "sub")
	if err := mkdirWrite(sub, "x.md", "# Meeting: Sub\nDate: 2026-11-01\n\n## Action items\n- [ ] Sam to do a thing\n"); err != nil {
		t.Fatal(err)
	}
	_, out, _ := ingRun(t, "--db", db, "--people", ppl, "ingest", notes)
	if !strings.Contains(out, "33") || strings.Contains(out, "37 ") {
		t.Errorf("default run should see only top-level files:\n%s", out)
	}
	_, out, _ = ingRun(t, "--db", db, "--people", ppl, "ingest", notes, "--recursive")
	if !strings.Contains(out, "37") {
		t.Errorf("recursive run should see 37 files:\n%s", out)
	}
}

func TestSeedRegistryNeverPrintsEmails(t *testing.T) {
	notes, db, ppl := ingSetup(t)
	_, out, errs := ingRun(t, "--db", db, "--people", ppl, "ingest", notes, "--seed-registry")
	if strings.Contains(out+errs, "@") {
		t.Errorf("output contains an address-like string:\n%s%s", out, errs)
	}
}

func mkdirWrite(dir, name, content string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644)
}
