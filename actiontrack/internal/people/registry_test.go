package people

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
)

func writeFile(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "people.yaml")
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLoadRegistry(t *testing.T) {
	tests := []struct {
		name    string
		yaml    string
		wantErr string // substring; "" means success
	}{
		{"valid", "people:\n  - name: Priya Nair\n    aliases: [Priya N.]\n    email: priya.nair@example.com\n", ""},
		{"empty file", "", ""},
		{"no email ok", "people:\n  - name: Sam Okafor\n", ""},
		{"invalid yaml", "people: [\n", "parse registry"},
		{"unknown field", "people:\n  - name: A B\n    phone: 1\n", "parse registry"},
		{"empty name", "people:\n  - name: ''\n", "empty name"},
		{"duplicate names", "people:\n  - name: Sam Okafor\n  - name: sam okafor\n", "duplicate name"},
		{"alias collision", "people:\n  - name: Priya Nair\n    aliases: [Priya]\n  - name: Priya Shah\n    aliases: [priya]\n", "claimed by both"},
		{"alias equals other name", "people:\n  - name: Sam Okafor\n  - name: Meera Iyer\n    aliases: [Sam Okafor]\n", "is the name of"},
		{"bad email", "people:\n  - name: Sam Okafor\n    email: not-an-email\n", "invalid email syntax"},
		{"display-name email rejected", "people:\n  - name: Sam Okafor\n    email: 'Sam <sam@example.com>'\n", "invalid email syntax"},
		{"duplicate email", "people:\n  - name: A One\n    email: x@example.com\n  - name: B Two\n    email: X@example.com\n", "same email"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := LoadRegistry(writeFile(t, tt.yaml))
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("error = %v, want containing %q", err, tt.wantErr)
			}
		})
	}
}

func TestErrorsDoNotLeakEmails(t *testing.T) {
	y := "people:\n  - name: A One\n    email: secret1@example.com\n  - name: B Two\n    email: secret1@example.com\n"
	_, err := LoadRegistry(writeFile(t, y))
	if err == nil || strings.Contains(err.Error(), "secret1@example.com") {
		t.Fatalf("error missing or leaks email: %v", err)
	}
	_, err = LoadRegistry(writeFile(t, "people:\n  - name: A One\n    email: bad@@example.com\n"))
	if err == nil || strings.Contains(err.Error(), "bad@@example.com") {
		t.Fatalf("error missing or leaks email: %v", err)
	}
}

func TestLoadMissingFileIsEmpty(t *testing.T) {
	r, err := LoadRegistry(filepath.Join(t.TempDir(), "people.yaml"))
	if err != nil || len(r.People) != 0 {
		t.Fatalf("got %v, %v", r, err)
	}
}

func TestSeedPreservesExistingEntries(t *testing.T) {
	p := writeFile(t, "people:\n  - name: Priya Nair\n    aliases: [Priya N.]\n    email: priya.nair@example.com\n")
	r, err := LoadRegistry(p)
	if err != nil {
		t.Fatal(err)
	}
	added := r.Seed([]string{"priya nair", "Priya N.", " Sam Okafor ", "Sam Okafor", ""})
	if !reflect.DeepEqual(added, []string{"Sam Okafor"}) {
		t.Fatalf("added = %v", added)
	}
	if r.People[0].Email != "priya.nair@example.com" || len(r.People) != 2 {
		t.Fatalf("existing entry changed: %+v", r.People)
	}
	if again := r.Seed([]string{"Sam Okafor", "Priya Nair"}); len(again) != 0 {
		t.Fatalf("re-seed added %v", again)
	}
}

func TestSaveRoundTripAndPermissions(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "sub", "people.yaml")
	r := &Registry{path: p}
	r.Seed([]string{"Anita Desai"})
	r.People[0].Email = "anita@example.com"
	r.People[0].Aliases = []string{"@anita"}
	if err := r.Save(); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm() != 0o600 {
		t.Errorf("file mode = %o, want 600", st.Mode().Perm())
	}
	got, err := LoadRegistry(p)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.People, r.People) {
		t.Errorf("round trip: got %+v want %+v", got.People, r.People)
	}
	left, _ := filepath.Glob(filepath.Join(dir, "sub", ".people-*"))
	if len(left) != 0 {
		t.Errorf("temp files left: %v", left)
	}
}

func TestSaveTightensExistingLoosePermissions(t *testing.T) {
	p := writeFile(t, "people: []\n")
	if err := os.Chmod(p, 0o644); err != nil {
		t.Fatal(err)
	}
	r, _ := LoadRegistry(p)
	r.Seed([]string{"Sam Okafor"})
	if err := r.Save(); err != nil {
		t.Fatal(err)
	}
	st, _ := os.Stat(p)
	if st.Mode().Perm() != 0o600 {
		t.Errorf("mode = %o, want 600", st.Mode().Perm())
	}
}

func TestSaveRefusesInvalid(t *testing.T) {
	p := filepath.Join(t.TempDir(), "people.yaml")
	r := &Registry{path: p, People: []Person{{Name: "A One"}, {Name: "a one"}}}
	if err := r.Save(); err == nil {
		t.Fatal("expected error")
	}
	if _, err := os.Stat(p); err == nil {
		t.Error("file written despite invalid registry")
	}
}

func TestExampleFileLoads(t *testing.T) {
	r, err := LoadRegistry(filepath.Join("..", "..", "people.example.yaml"))
	if err != nil || len(r.People) == 0 {
		t.Fatalf("example registry: %v", err)
	}
}

// Integration: seeding from every meeting's attendees in the golden file
// yields exactly the golden people list, and re-seeding changes nothing.
func TestSeedFromGoldenDataset(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "golden", "items.json"))
	if err != nil {
		t.Fatal(err)
	}
	var g struct {
		People []string `json:"people"`
		Files  map[string]struct {
			Attendees []string `json:"attendees"`
		} `json:"files"`
	}
	if err := json.Unmarshal(data, &g); err != nil {
		t.Fatal(err)
	}
	r := &Registry{path: filepath.Join(t.TempDir(), "people.yaml")}
	files := make([]string, 0, len(g.Files))
	for f := range g.Files {
		files = append(files, f)
	}
	sort.Strings(files)
	for _, f := range files {
		r.Seed(g.Files[f].Attendees)
	}
	var got []string
	for _, p := range r.People {
		got = append(got, p.Name)
	}
	want := append([]string(nil), g.People...)
	sort.Strings(got)
	sort.Strings(want)
	if len(want) != 9 || !reflect.DeepEqual(got, want) {
		t.Fatalf("seeded %v, want %v", got, want)
	}
	for _, f := range files {
		if added := r.Seed(g.Files[f].Attendees); len(added) != 0 {
			t.Fatalf("re-seed added %v", added)
		}
	}
	if err := r.Save(); err != nil {
		t.Fatal(err)
	}
}
