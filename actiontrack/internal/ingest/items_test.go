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

func TestExtractItemsCheckbox(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    []model.RawItem // compared on Line, Text, OwnerRaw, DueRaw, Done, Kind, Confidence
	}{
		{"bullets and statuses",
			"## Action items\n- [ ] A to do x\n* [x] B to do y\n+ [X] C to do z\n",
			[]model.RawItem{
				{Line: 2, Text: "A to do x", OwnerRaw: "A", Kind: model.KindCheckbox, Confidence: model.ConfidenceHigh},
				{Line: 3, Text: "B to do y", OwnerRaw: "B", Done: true, Kind: model.KindCheckbox, Confidence: model.ConfidenceHigh},
				{Line: 4, Text: "C to do z", OwnerRaw: "C", Done: true, Kind: model.KindCheckbox, Confidence: model.ConfidenceHigh},
			}},
		{"nested is its own item",
			"## Action items\n- [ ] Parent to plan\n  - [ ] Karan to validate targets by Oct 5th\n",
			[]model.RawItem{
				{Line: 2, Text: "Parent to plan", OwnerRaw: "Parent", Kind: model.KindCheckbox, Confidence: model.ConfidenceHigh},
				{Line: 3, Text: "Karan to validate targets by Oct 5th", OwnerRaw: "Karan", DueRaw: "Oct 5th", Kind: model.KindCheckbox, Confidence: model.ConfidenceHigh},
			}},
		{"empty text kept",
			"## Action items\n- [ ]\n",
			[]model.RawItem{{Line: 2, Kind: model.KindCheckbox, Confidence: model.ConfidenceHigh}}},
		{"em dash and by",
			"## Action items\n- [ ] Priya N. to send revised quote to Acme — by Friday\n* [ ] Sam to cut cloud costs by 10% — proposal by 2026-10-09\n",
			[]model.RawItem{
				{Line: 2, Text: "Priya N. to send revised quote to Acme — by Friday", OwnerRaw: "Priya N.", DueRaw: "Friday", Kind: model.KindCheckbox, Confidence: model.ConfidenceHigh},
				{Line: 3, Text: "Sam to cut cloud costs by 10% — proposal by 2026-10-09", OwnerRaw: "Sam", DueRaw: "2026-10-09", Kind: model.KindCheckbox, Confidence: model.ConfidenceHigh},
			}},
		{"at-owner, multi owner, helper",
			"## Action items\n- [ ] @anita: audit contrast by Mon\n- [ ] Anita & Rahul to agree by Wednesday\n- [ ] Lena (with Priya) to collect feedback\n",
			[]model.RawItem{
				{Line: 2, Text: "@anita: audit contrast by Mon", OwnerRaw: "@anita", DueRaw: "Mon", Kind: model.KindCheckbox, Confidence: model.ConfidenceHigh},
				{Line: 3, Text: "Anita & Rahul to agree by Wednesday", OwnerRaw: "Anita & Rahul", DueRaw: "Wednesday", Kind: model.KindCheckbox, Confidence: model.ConfidenceHigh},
				{Line: 4, Text: "Lena (with Priya) to collect feedback", OwnerRaw: "Lena (with Priya)", Kind: model.KindCheckbox, Confidence: model.ConfidenceHigh},
			}},
		{"no owner, long prefix is not an owner",
			"## Action items\n- [ ] Send the final quotes out to the customer today\n",
			[]model.RawItem{{Line: 2, Text: "Send the final quotes out to the customer today", Kind: model.KindCheckbox, Confidence: model.ConfidenceHigh}}},
		{"outside action items section is low confidence",
			"## Discussion\n- [ ] Sam to chase the vendor\n",
			[]model.RawItem{{Line: 2, Text: "Sam to chase the vendor", OwnerRaw: "Sam", Kind: model.KindCheckbox, Confidence: model.ConfidenceLow}}},
		{"no heading at all is low confidence",
			"- [ ] Sam to chase\n",
			[]model.RawItem{{Line: 1, Text: "Sam to chase", OwnerRaw: "Sam", Kind: model.KindCheckbox, Confidence: model.ConfidenceLow}}},
		{"traps ignored",
			"## Action items\n> - [ ] quoted to skip\n```\n- [ ] fenced to skip\n```\n<!-- - [ ] commented to skip -->\n- [ ] Real to keep\n",
			[]model.RawItem{{Line: 7, Text: "Real to keep", OwnerRaw: "Real", Kind: model.KindCheckbox, Confidence: model.ConfidenceHigh}}},
		{"not an item", "## Action items\n- plain bullet\n- [] no space\n[ ] no bullet\n", nil},
		{"empty input", "", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ExtractItems("f.md", []byte(tt.content))
			if len(got) != len(tt.want) {
				t.Fatalf("got %d items %+v, want %d", len(got), got, len(tt.want))
			}
			for i, w := range tt.want {
				g := got[i]
				w.File, w.Section = "f.md", g.Section
				if !reflect.DeepEqual(g, w) {
					t.Errorf("item %d = %+v, want %+v", i, g, w)
				}
			}
		})
	}
}

func TestExtractItemsTableAndAction(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    []model.RawItem
	}{
		{"standard table",
			"## Action items\n| Owner | Action | Due |\n|-------|--------|-----|\n| Anita | Refresh the brand kit | 2026-10-09 |\n",
			[]model.RawItem{{Line: 4, Text: "Refresh the brand kit", OwnerRaw: "Anita", DueRaw: "2026-10-09", Kind: model.KindTable}}},
		{"other column order",
			"## Action items\n| Due | Action | Owner |\n|--|--|--|\n| Friday | Ship it | Sam |\n",
			[]model.RawItem{{Line: 4, Text: "Ship it", OwnerRaw: "Sam", DueRaw: "Friday", Kind: model.KindTable}}},
		{"missing due column",
			"## Action items\n| Owner | Action |\n|--|--|\n| Sam | Ship it |\n",
			[]model.RawItem{{Line: 4, Text: "Ship it", OwnerRaw: "Sam", Kind: model.KindTable}}},
		{"dash due is empty",
			"## Action items\n| Owner | Action | Due |\n|--|--|--|\n| Sam | Ship it | - |\n",
			[]model.RawItem{{Line: 4, Text: "Ship it", OwnerRaw: "Sam", Kind: model.KindTable}}},
		{"short row and empty action",
			"## Action items\n| Owner | Action | Due |\n|--|--|--|\n| Sam | Ship it |\n| Lee |  | Mon |\n",
			[]model.RawItem{{Line: 4, Text: "Ship it", OwnerRaw: "Sam", Kind: model.KindTable}}},
		{"table without owner/action header yields nothing",
			"## Notes\n| Topic | Decision |\n|--|--|\n| a | b |\n", nil},
		{"header only",
			"## Action items\n| Owner | Action | Due |\n|--|--|--|\n", nil},
		{"action line",
			"## Action items\nACTION: Karan to circulate the summary tomorrow\nACTION:\n",
			[]model.RawItem{{Line: 2, Text: "Karan to circulate the summary tomorrow", OwnerRaw: "Karan", Kind: model.KindAction},
				{Line: 3, Kind: model.KindAction}}},
		{"second table needs its own header",
			"## Action items\n| Owner | Action |\n|--|--|\n| A | x |\ntext\n| B | y |\n", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ExtractItems("f.md", []byte(tt.content))
			if tt.name == "second table needs its own header" {
				if len(got) != 1 || got[0].Line != 4 {
					t.Fatalf("got %+v, want only line 4", got)
				}
				return
			}
			if len(got) != len(tt.want) {
				t.Fatalf("got %d items %+v, want %d", len(got), got, len(tt.want))
			}
			for i, w := range tt.want {
				g := got[i]
				w.File, w.Section, w.Confidence = "f.md", g.Section, g.Confidence
				if !reflect.DeepEqual(g, w) {
					t.Errorf("item %d = %+v, want %+v", i, g, w)
				}
			}
		})
	}
}

func TestCompareKeys(t *testing.T) {
	a, b, c := ItemKey{"f", 1}, ItemKey{"f", 2}, ItemKey{"g", 1}
	m := CompareKeys([]ItemKey{a, b}, []ItemKey{b, c})
	if m.Precision != 0.5 || m.Recall != 0.5 {
		t.Errorf("precision/recall = %v/%v, want 0.5/0.5", m.Precision, m.Recall)
	}
	if !reflect.DeepEqual(m.Missing, []ItemKey{a}) || !reflect.DeepEqual(m.Extra, []ItemKey{c}) {
		t.Errorf("missing=%v extra=%v", m.Missing, m.Extra)
	}
	if m := CompareKeys(nil, nil); m.Precision != 1 || m.Recall != 1 {
		t.Errorf("empty sets should score 1/1, got %v", m)
	}
	if !strings.Contains(m.String(), "missing=") {
		t.Error("String should list missing items")
	}
}

type goldenItem struct {
	Line   int      `json:"line"`
	Status string   `json:"status"`
	Kind   string   `json:"kind"`
	Flags  []string `json:"flags"`
}

// TestExtractionAgainstGolden is the AC3/AC4/AC5 oracle for extraction. Only
// line, status, kind and the low_confidence flag are compared; owners, dates and
// chains belong to later stages.
func TestExtractionAgainstGolden(t *testing.T) {
	raw, err := os.ReadFile("../../testdata/golden/items.json")
	if err != nil {
		t.Fatal(err)
	}
	var golden struct {
		Files map[string]struct {
			Items []goldenItem `json:"items"`
		} `json:"files"`
		Traps []struct {
			File string `json:"file"`
			Line int    `json:"line"`
		} `json:"expected_false_positives_not_extracted"`
	}
	if err := json.Unmarshal(raw, &golden); err != nil {
		t.Fatal(err)
	}

	dir := testutil.TempFixtureDir(t)
	before, err := testutil.NotesHash(dir)
	if err != nil {
		t.Fatal(err)
	}
	files, err := Scan(dir, false)
	if err != nil {
		t.Fatal(err)
	}

	var want, got []ItemKey
	gotItems := map[ItemKey]interface { /* model.RawItem */
	}{}
	done := 0
	for _, f := range files {
		if f.Status != StatusOK {
			continue
		}
		stem := strings.TrimSuffix(filepath.Base(f.Path), ".md")
		for _, it := range ExtractItems(f.Path, f.Content) {
			k := ItemKey{stem, it.Line}
			got = append(got, k)
			gotItems[k] = it
		}
		for _, gi := range golden.Files[stem].Items {
			want = append(want, ItemKey{stem, gi.Line})
		}
	}
	m := CompareKeys(want, got)
	t.Log(m)
	if len(want) != 119 {
		t.Errorf("golden has %d items, want 119", len(want))
	}
	if m.Precision < 1 || m.Recall < 1 {
		t.Fatalf("extraction differs from golden: %s", m)
	}

	for _, tr := range golden.Traps {
		k := ItemKey{strings.TrimSuffix(tr.File, ".md"), tr.Line}
		if _, ok := gotItems[k]; ok {
			t.Errorf("trap extracted: %v", k)
		}
	}

	for _, f := range files {
		if f.Status != StatusOK {
			continue
		}
		stem := strings.TrimSuffix(filepath.Base(f.Path), ".md")
		byLine := map[int]model.RawItem{}
		for _, it := range ExtractItems(f.Path, f.Content) {
			byLine[it.Line] = it
		}
		for _, gi := range golden.Files[stem].Items {
			it := byLine[gi.Line]
			wantDone := gi.Status == "done"
			if it.Done != wantDone {
				t.Errorf("%s:%d done = %v, want %v", stem, gi.Line, it.Done, wantDone)
			}
			if it.Done {
				done++
			}
			wantKind := model.KindCheckbox
			if gi.Kind != "" {
				wantKind = model.Kind(gi.Kind)
			}
			if it.Kind != wantKind {
				t.Errorf("%s:%d kind = %q, want %q", stem, gi.Line, it.Kind, wantKind)
			}
			wantLow := false
			for _, fl := range gi.Flags {
				if fl == "low_confidence" {
					wantLow = true
				}
			}
			if (it.Confidence == model.ConfidenceLow) != wantLow {
				t.Errorf("%s:%d confidence = %q, golden low_confidence = %v", stem, gi.Line, it.Confidence, wantLow)
			}
		}
	}
	if done != 13 {
		t.Errorf("done items = %d, want 13", done)
	}

	after, err := testutil.NotesHash(dir)
	if err != nil || after != before {
		t.Errorf("fixture copy changed during extraction (err=%v)", err)
	}
}
