package ingest

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"actiontrack/internal/model"
	"actiontrack/internal/testutil"
)

func TestResolveMeetingDate(t *testing.T) {
	tests := []struct {
		name   string
		path   string
		meta   Meta
		want   string // ISO or "" for unknown
		source string
		flags  []model.FlagCode
	}{
		{"iso header", "2026-01-01-x.md", Meta{HeaderDate: "2026-09-01"}, "2026-09-01", DateSourceHeader, nil},
		{"day month year", "x.md", Meta{HeaderDate: "9 September 2026"}, "2026-09-09", DateSourceHeader, nil},
		{"weekday day month year", "x.md", Meta{HeaderDate: "Monday, 14 September 2026"}, "2026-09-14", DateSourceHeader, nil},
		{"short month", "x.md", Meta{HeaderDate: "9 Sep 2026"}, "2026-09-09", DateSourceHeader, nil},
		{"weekday mismatch", "x.md", Meta{HeaderDate: "Tuesday, 14 September 2026"}, "2026-09-14", DateSourceHeader, []model.FlagCode{model.FlagWeekdayMismatch}},
		{"header beats front-matter", "x.md", Meta{HeaderDate: "2026-09-01", FMDate: "2026-09-02"}, "2026-09-01", DateSourceHeader, nil},
		{"front-matter", "2026-09-16-standup.md", Meta{FMDate: "2026-09-16"}, "2026-09-16", DateSourceFrontMatter, nil},
		{"filename only", "dir/2026-10-03-sales.md", Meta{}, "2026-10-03", DateSourceFilename, nil},
		{"unparseable header falls back", "2026-10-03-sales.md", Meta{HeaderDate: "sometime last week"}, "2026-10-03", DateSourceFilename, []model.FlagCode{model.FlagHeaderDateFallback}},
		{"unparseable header no filename date", "untitled.md", Meta{HeaderDate: "soon"}, "", DateSourceNone, []model.FlagCode{model.FlagDateUnknown}},
		{"nothing usable", "untitled.md", Meta{}, "", DateSourceNone, []model.FlagCode{model.FlagDateUnknown}},
		{"impossible date", "2026-09-01-a.md", Meta{HeaderDate: "31 February 2026"}, "2026-09-01", DateSourceFilename, []model.FlagCode{model.FlagHeaderDateFallback}},
		{"unknown month", "x.md", Meta{HeaderDate: "9 Smarch 2026"}, "", DateSourceNone, []model.FlagCode{model.FlagDateUnknown}},
		{"invalid filename date", "2026-13-45-x.md", Meta{}, "", DateSourceNone, []model.FlagCode{model.FlagDateUnknown}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ResolveMeetingDate(tt.path, tt.meta)
			wantDate := model.Date{}
			if tt.want != "" {
				wantDate = model.MustDate(tt.want)
			}
			if got.Date != wantDate {
				t.Errorf("Date = %v, want %v", got.Date, wantDate)
			}
			if got.Source != tt.source {
				t.Errorf("Source = %q, want %q", got.Source, tt.source)
			}
			if !reflect.DeepEqual(got.Flags, tt.flags) {
				t.Errorf("Flags = %v, want %v", got.Flags, tt.flags)
			}
		})
	}
}

// All 33 ingested notes must resolve to the golden file's date (date field
// only; item rules are not exercised).
func TestResolveMeetingDateMatchesGolden(t *testing.T) {
	raw, err := os.ReadFile("../../testdata/golden/items.json")
	if err != nil {
		t.Fatal(err)
	}
	var golden struct {
		Files map[string]struct {
			Date  *string  `json:"date"`
			Flags []string `json:"flags"`
		} `json:"files"`
	}
	if err := json.Unmarshal(raw, &golden); err != nil {
		t.Fatal(err)
	}
	files, err := Scan(testutil.TempFixtureDir(t), false)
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
		got := ResolveMeetingDate(f.Path, ParseMeta(f.Path, f.Content))
		gotDate := ""
		if !got.Date.IsZero() {
			gotDate = got.Date.String()
		}
		wantDate := ""
		if want.Date != nil {
			wantDate = *want.Date
		}
		if gotDate != wantDate {
			t.Errorf("%s: date = %q, golden %q", stem, gotDate, wantDate)
		}
		// Meeting-level date flags must agree with the golden file.
		for _, fl := range []model.FlagCode{model.FlagHeaderDateFallback, model.FlagDateUnknown} {
			inGolden := false
			for _, g := range want.Flags {
				inGolden = inGolden || g == string(fl)
			}
			inGot := false
			for _, g := range got.Flags {
				inGot = inGot || g == fl
			}
			if inGolden != inGot {
				t.Errorf("%s: flag %s got=%v golden=%v", stem, fl, inGot, inGolden)
			}
		}
		checked++
	}
	if checked != 33 {
		t.Errorf("checked %d notes, want 33", checked)
	}
}
