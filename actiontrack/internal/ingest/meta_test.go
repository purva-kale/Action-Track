package ingest

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"actiontrack/internal/testutil"
)

func TestParseMeta(t *testing.T) {
	tests := []struct {
		name      string
		path      string
		content   string
		title     string
		attendees []string
		fmDate    string
		hdrDate   string
		bodyStart int
		warnings  int
	}{
		{"header", "a.md", "# Meeting: Kickoff\nDate: 2026-09-01\nAttendees: A B, C D\n", "Kickoff", []string{"A B", "C D"}, "", "2026-09-01", 1, 0},
		{"front-matter", "x/standup.md", "---\ntitle: Team standup\ndate: 2026-09-16\nattendees: [A B, C D]\n---\n\n## Items\n", "Team standup", []string{"A B", "C D"}, "2026-09-16", "", 6, 0},
		{"heading beats front-matter title", "a.md", "---\ntitle: FM\n---\n# Meeting: Heading\n", "Heading", []string{}, "", "", 4, 0},
		{"no header falls back to filename", "notes/untitled.md", "no header, no date, no attendees\n", "untitled", []string{}, "", "", 1, 0},
		{"missing attendees", "a.md", "# Meeting: T\nDate: 2026-09-01\n", "T", []string{}, "", "2026-09-01", 1, 0},
		{"crlf", "a.md", "# Meeting: T\r\nAttendees: A B, C D\r\n", "T", []string{"A B", "C D"}, "", "", 1, 0},
		{"bom", "a.md", "\xef\xbb\xbf# Meeting: T\nAttendees: A\n", "T", []string{"A"}, "", "", 1, 0},
		{"unclosed front-matter", "dir/f.md", "---\ntitle: X\nno end\n", "f", []string{}, "", "", 1, 1},
		{"quoted values", "a.md", "---\ntitle: \"Q T\"\nattendees: [\"A B\", 'C D']\n---\n", "Q T", []string{"A B", "C D"}, "", "", 5, 0},
		{"empty content", "e.md", "", "e", []string{}, "", "", 1, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := ParseMeta(tt.path, []byte(tt.content))
			if m.Title != tt.title {
				t.Errorf("Title = %q, want %q", m.Title, tt.title)
			}
			if !reflect.DeepEqual(m.Attendees, tt.attendees) {
				t.Errorf("Attendees = %#v, want %#v", m.Attendees, tt.attendees)
			}
			if m.FMDate != tt.fmDate || m.HeaderDate != tt.hdrDate {
				t.Errorf("dates = %q/%q, want %q/%q", m.FMDate, m.HeaderDate, tt.fmDate, tt.hdrDate)
			}
			if m.BodyStartLine != tt.bodyStart {
				t.Errorf("BodyStartLine = %d, want %d", m.BodyStartLine, tt.bodyStart)
			}
			if len(m.Warnings) != tt.warnings {
				t.Errorf("Warnings = %v, want %d", m.Warnings, tt.warnings)
			}
		})
	}
}

// Attendees of every ingested note must match the golden file (attendees only;
// the golden item rules are not exercised here).
func TestParseMetaMatchesGoldenAttendees(t *testing.T) {
	raw, err := os.ReadFile("../../testdata/golden/items.json")
	if err != nil {
		t.Fatal(err)
	}
	var golden struct {
		Files map[string]struct {
			Attendees []string `json:"attendees"`
		} `json:"files"`
	}
	if err := json.Unmarshal(raw, &golden); err != nil {
		t.Fatal(err)
	}
	dir := testutil.TempFixtureDir(t)
	files, err := Scan(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	for _, f := range files {
		if f.Status != StatusOK {
			continue
		}
		stem := strings.TrimSuffix(filepath.Base(f.Path), ".md")
		want, ok := golden.Files[stem]
		if !ok {
			t.Errorf("%s: not in golden file", stem)
			continue
		}
		got := ParseMeta(f.Path, f.Content).Attendees
		if len(got) == 0 && len(want.Attendees) == 0 {
			checked++
			continue
		}
		if !reflect.DeepEqual(got, want.Attendees) {
			t.Errorf("%s: attendees = %v, golden %v", stem, got, want.Attendees)
		}
		checked++
	}
	if checked != 33 {
		t.Errorf("checked %d notes, want 33", checked)
	}
}
