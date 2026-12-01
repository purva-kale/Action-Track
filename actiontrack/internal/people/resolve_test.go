package people

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"

	"actiontrack/internal/model"
	"actiontrack/internal/testutil"
)

func testRegistry() *Registry {
	return &Registry{People: []Person{
		{Name: "Priya Nair", Aliases: []string{"PN"}},
		{Name: "Priya Shah"},
		{Name: "Rahul Mehta"},
		{Name: "Rahul Verma"},
		{Name: "Anita Desai"},
		{Name: "Sam Okafor"},
	}}
}

func TestResolve(t *testing.T) {
	both := []string{"Priya Nair", "Priya Shah", "Anita Desai"}
	tests := []struct {
		name       string
		phrase     string
		attendees  []string
		want       string   // resolved name, "" when unresolved
		candidates []string // for unresolved
		flags      []model.FlagCode
	}{
		{"exact name", "Anita Desai", nil, "Anita Desai", nil, nil},
		{"case-insensitive", "anita desai", nil, "Anita Desai", nil, nil},
		{"alias", "pn", both, "Priya Nair", nil, nil},
		{"initial-qualified", "Priya N.", both, "Priya Nair", nil, nil},
		{"initial-qualified other", "Priya S.", nil, "Priya Shah", nil, nil},
		{"initial without dot", "Priya S", nil, "Priya Shah", nil, nil},
		{"initial no match", "Priya K.", both, "", nil, []model.FlagCode{model.FlagOwnerUnresolved}},
		{"bare unique attendee", "Anita", both, "Anita Desai", nil, nil},
		{"bare narrowed by one attendee", "Priya", []string{"Priya Shah", "Sam Okafor"}, "Priya Shah", nil, nil},
		{"bare ambiguous among attendees", "Priya", both, "", []string{"Priya Nair", "Priya Shah"}, []model.FlagCode{model.FlagOwnerUnresolved}},
		{"bare ambiguous no attendees", "Rahul", nil, "", []string{"Rahul Mehta", "Rahul Verma"}, []model.FlagCode{model.FlagOwnerUnresolved}},
		{"bare ambiguous attendees miss", "Rahul", both, "", []string{"Rahul Mehta", "Rahul Verma"}, []model.FlagCode{model.FlagOwnerUnresolved}},
		{"bare unique in registry, no attendee list", "Sam", nil, "Sam Okafor", nil, nil},
		{"bare unique in registry, not attendee", "Sam", both, "Sam Okafor", nil, []model.FlagCode{model.FlagOwnerNotAttendee}},
		{"@alias lower case first name", "anita", both, "Anita Desai", nil, nil},
		{"unknown first name", "Zed", both, "", nil, []model.FlagCode{model.FlagOwnerUnresolved}},
		{"unknown full name", "Zed Quill", both, "", nil, []model.FlagCode{model.FlagOwnerUnresolved}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := testRegistry().Resolve(ParseOwnerPhrase(tt.phrase), tt.attendees)
			if len(res.Owners) != 1 {
				t.Fatalf("got %d owners, want 1", len(res.Owners))
			}
			o := res.Owners[0]
			if o.Name != tt.want {
				t.Errorf("Name = %q, want %q", o.Name, tt.want)
			}
			if !reflect.DeepEqual(o.Candidates, tt.candidates) {
				t.Errorf("Candidates = %v, want %v", o.Candidates, tt.candidates)
			}
			if !reflect.DeepEqual(o.Flags, tt.flags) {
				t.Errorf("Flags = %v, want %v", o.Flags, tt.flags)
			}
		})
	}
}

func TestResolveMultiOwnerAndUnassigned(t *testing.T) {
	r := testRegistry()
	res := r.Resolve(ParseOwnerPhrase("Anita & Rahul"), []string{"Anita Desai", "Rahul Mehta"})
	if len(res.Owners) != 2 || res.Owners[0].Name != "Anita Desai" || res.Owners[1].Name != "Rahul Mehta" {
		t.Errorf("multi-owner = %+v", res)
	}
	if res := r.Resolve(ParseOwnerPhrase("Everyone"), nil); !res.Unassigned || len(res.Owners) != 0 {
		t.Errorf("Everyone = %+v, want unassigned", res)
	}
}

var (
	checkboxRe = regexp.MustCompile(`^\s*[-*+]\s+\[[ xX]\]\s+`)
	actionRe   = regexp.MustCompile(`^\s*ACTION:\s*`)
)

// ownerPhraseOfLine extracts the raw owner phrase from a source line holding a
// checkbox item, an ACTION: line or a table row (first cell is the owner).
func ownerPhraseOfLine(line string) string {
	switch {
	case checkboxRe.MatchString(line):
		return OwnerPhraseFromItemText(checkboxRe.ReplaceAllString(line, ""))
	case actionRe.MatchString(line):
		return OwnerPhraseFromItemText(actionRe.ReplaceAllString(line, ""))
	case strings.HasPrefix(strings.TrimSpace(line), "|"):
		cells := strings.Split(strings.Trim(strings.TrimSpace(line), "|"), "|")
		return strings.TrimSpace(cells[0])
	}
	return ""
}

// TestResolveMatchesGoldenOwners resolves all 119 golden items from the real
// note lines (read from a temp copy) and compares them with the golden file.
func TestResolveMatchesGoldenOwners(t *testing.T) {
	raw, err := os.ReadFile("../../testdata/golden/items.json")
	if err != nil {
		t.Fatal(err)
	}
	var golden struct {
		People []string `json:"people"`
		Files  map[string]struct {
			Attendees []string `json:"attendees"`
			Items     []struct {
				Line       int      `json:"line"`
				Owners     []string `json:"owners"`
				Unresolved []string `json:"unresolved"`
				Unassigned bool     `json:"unassigned"`
				Flags      []string `json:"flags"`
			} `json:"items"`
		} `json:"files"`
	}
	if err := json.Unmarshal(raw, &golden); err != nil {
		t.Fatal(err)
	}
	reg := &Registry{}
	reg.Seed(golden.People)

	dir := testutil.TempFixtureDir(t)
	var total, unresolved, unassigned int
	for stem, f := range golden.Files {
		data, err := os.ReadFile(filepath.Join(dir, stem+".md"))
		if err != nil {
			t.Fatalf("%s: %v", stem, err)
		}
		lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
		for _, it := range f.Items {
			total++
			phrase := ownerPhraseOfLine(lines[it.Line-1])
			res := reg.Resolve(ParseOwnerPhrase(phrase), f.Attendees)
			where := stem + ":" + strings.TrimSpace(lines[it.Line-1])

			var gotOwners, gotCands []string
			var flagged bool
			for _, o := range res.Owners {
				if o.Resolved() {
					gotOwners = append(gotOwners, o.Name)
				} else {
					gotCands = append(gotCands, o.Candidates...)
				}
				for _, fl := range o.Flags {
					if fl == model.FlagOwnerUnresolved {
						flagged = true
					}
					if fl == model.FlagOwnerNotAttendee {
						t.Errorf("%s: unexpected owner_not_attendee", where)
					}
				}
			}
			sort.Strings(gotCands)
			wantCands := append([]string(nil), it.Unresolved...)
			sort.Strings(wantCands)

			if !reflect.DeepEqual(nonNil(gotOwners), nonNil(it.Owners)) {
				t.Errorf("%s: owners = %v, golden %v", where, gotOwners, it.Owners)
			}
			if !reflect.DeepEqual(nonNil(gotCands), nonNil(wantCands)) {
				t.Errorf("%s: unresolved candidates = %v, golden %v", where, gotCands, wantCands)
			}
			if res.Unassigned != it.Unassigned {
				t.Errorf("%s: unassigned = %v, golden %v", where, res.Unassigned, it.Unassigned)
			}
			wantFlag := false
			for _, fl := range it.Flags {
				if fl == "owner_unresolved" {
					wantFlag = true
				}
			}
			if flagged != wantFlag {
				t.Errorf("%s: owner_unresolved = %v, golden %v", where, flagged, wantFlag)
			}
			if flagged {
				unresolved++
			}
			if res.Unassigned {
				unassigned++
			}
		}
	}
	if total != 119 || unresolved != 7 || unassigned != 5 {
		t.Errorf("totals items/unresolved/unassigned = %d/%d/%d, want 119/7/5", total, unresolved, unassigned)
	}
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
