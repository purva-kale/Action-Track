package chains

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"actiontrack/internal/dates"
	"actiontrack/internal/ingest"
	"actiontrack/internal/model"
	"actiontrack/internal/testutil"
)

func d(s string) model.Date { return model.MustDate(s) }

func occ(file, date, text, owner string, done bool, owners ...string) Occurrence {
	return Occurrence{Key: file + text, File: file, MeetingDate: d(date), Text: text, OwnerRaw: owner, Owners: owners, Done: done}
}

func TestLinkSynthetic(t *testing.T) {
	const txt = "Priya to send the revised quote to Acme"
	tests := []struct {
		name       string
		occs       []Occurrence
		chains     [][]int
		status     []model.Status
		reopened   bool
		flagged    int
		wantNotMrg bool
	}{
		{"reworded same owner merges", []Occurrence{
			occ("a.md", "2026-09-01", txt+" by Friday", "Priya", false, "Priya Nair"),
			occ("b.md", "2026-09-08", "Priya N. to send revised quote to Acme", "Priya N.", false, "Priya Nair"),
		}, [][]int{{0, 1}}, []model.Status{model.StatusOpen}, false, 0, false},
		{"different owners never merge", []Occurrence{
			occ("a.md", "2026-09-01", txt, "Priya", false, "Priya Nair"),
			occ("b.md", "2026-09-08", txt, "Priya", false, "Priya Shah"),
		}, [][]int{{0}, {1}}, []model.Status{model.StatusOpen, model.StatusOpen}, false, 0, true},
		{"unresolved owners never merge", []Occurrence{
			occ("a.md", "2026-09-01", txt, "Priya", false),
			occ("b.md", "2026-09-08", txt, "Priya", false),
		}, [][]int{{0}, {1}}, []model.Status{model.StatusOpen, model.StatusOpen}, false, 0, true},
		{"done in any occurrence closes", []Occurrence{
			occ("a.md", "2026-09-01", txt, "Priya", false, "Priya Nair"),
			occ("b.md", "2026-09-08", txt, "Priya", true, "Priya Nair"),
		}, [][]int{{0, 1}}, []model.Status{model.StatusDone}, false, 0, false},
		{"unchecked after done reopens", []Occurrence{
			occ("a.md", "2026-09-01", txt, "Priya", true, "Priya Nair"),
			occ("b.md", "2026-09-08", txt, "Priya", false, "Priya Nair"),
		}, [][]int{{0, 1}}, []model.Status{model.StatusOpen}, true, 0, false},
		{"same text twice in one file stays distinct", []Occurrence{
			{File: "a.md", Line: 1, MeetingDate: d("2026-09-01"), Text: txt, OwnerRaw: "Priya", Owners: []string{"Priya Nair"}},
			{File: "a.md", Line: 2, MeetingDate: d("2026-09-01"), Text: txt, OwnerRaw: "Priya", Owners: []string{"Priya Nair"}},
		}, [][]int{{0}, {1}}, []model.Status{model.StatusOpen, model.StatusOpen}, false, 0, true},
		{"moderate similarity flags, no merge", []Occurrence{
			occ("a.md", "2026-09-01", "Anita to share first wireframes", "Anita", false, "Anita Desai"),
			occ("b.md", "2026-09-15", "Anita to share updated wireframes", "Anita", false, "Anita Desai"),
		}, [][]int{{0}, {1}}, []model.Status{model.StatusOpen, model.StatusOpen}, false, 1, true},
		{"low similarity: separate, no flag", []Occurrence{
			occ("a.md", "2026-09-01", "Meera to ask Acme for their procurement contact", "Meera", false, "Meera Iyer"),
			occ("b.md", "2026-09-22", "Meera to send Acme the procurement form", "Meera", false, "Meera Iyer"),
		}, [][]int{{0}, {1}}, []model.Status{model.StatusOpen, model.StatusOpen}, false, 0, true},
		{"input order does not matter", []Occurrence{
			occ("b.md", "2026-09-08", txt, "Priya", true, "Priya Nair"),
			occ("a.md", "2026-09-01", txt, "Priya", false, "Priya Nair"),
		}, [][]int{{1, 0}}, []model.Status{model.StatusDone}, false, 0, false},
		{"empty input", nil, nil, nil, false, 0, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := Link(tt.occs)
			var got [][]int
			var status []model.Status
			reopened := false
			for _, c := range res.Chains {
				got = append(got, c.Members)
				status = append(status, c.Status)
				reopened = reopened || c.Reopened
			}
			if !reflect.DeepEqual(got, tt.chains) {
				t.Errorf("chains = %v, want %v", got, tt.chains)
			}
			if !reflect.DeepEqual(status, tt.status) {
				t.Errorf("status = %v, want %v", status, tt.status)
			}
			if reopened != tt.reopened {
				t.Errorf("reopened = %v, want %v", reopened, tt.reopened)
			}
			if len(res.Flagged) != tt.flagged {
				t.Errorf("flagged = %v, want %d", res.Flagged, tt.flagged)
			}
		})
	}
}

func TestLinkIsDeterministic(t *testing.T) {
	occs := []Occurrence{
		occ("b.md", "2026-09-08", "Priya to send the quote", "Priya", false, "Priya Nair"),
		occ("a.md", "2026-09-01", "Priya to send the quote", "Priya", false, "Priya Nair"),
		occ("c.md", "2026-09-15", "Priya to send the quote", "Priya", true, "Priya Nair"),
	}
	first := fmt.Sprint(Link(occs))
	for i := 0; i < 20; i++ {
		if got := fmt.Sprint(Link(occs)); got != first {
			t.Fatalf("run %d differs", i)
		}
	}
}

func TestChainDueIsLatestResolvedDue(t *testing.T) {
	due := d("2026-09-07")
	occs := []Occurrence{
		{File: "a.md", MeetingDate: d("2026-09-03"), Text: "Rahul to review the schema doc", OwnerRaw: "Rahul", Owners: []string{"Rahul Verma"}, Due: &due},
		{File: "b.md", MeetingDate: d("2026-09-17"), Text: "Rahul to review the schema doc", OwnerRaw: "Rahul", Owners: []string{"Rahul Verma"}},
	}
	res := Link(occs)
	if len(res.Chains) != 1 || res.Chains[0].Due == nil || *res.Chains[0].Due != due {
		t.Fatalf("chain due = %+v, want %v", res.Chains, due)
	}
}

// ---- golden integration ----------------------------------------------------

type goldenItem struct {
	Line       int      `json:"line"`
	Owners     []string `json:"owners"`
	Status     string   `json:"status"`
	Due        *string  `json:"due"`
	Chain      string   `json:"chain"`
	Flags      []string `json:"flags"`
	Unassigned bool     `json:"unassigned"`
}

type goldenFile struct {
	Date  *string      `json:"date"`
	Items []goldenItem `json:"items"`
}

type goldenChain struct {
	Owner   string  `json:"owner"`
	Status  string  `json:"status"`
	Members int     `json:"members"`
	Due     *string `json:"due"`
}

// goldenInputs builds linking input from the golden file (owners, dates, done
// state) and the real item text from a temp copy of notes/.
func goldenInputs(t *testing.T) ([]Occurrence, []goldenItem, map[string]goldenChain, []string) {
	t.Helper()
	raw, err := os.ReadFile("../../testdata/golden/items.json")
	if err != nil {
		t.Fatal(err)
	}
	var g struct {
		Files  map[string]goldenFile  `json:"files"`
		Chains map[string]goldenChain `json:"chains"`
	}
	if err := json.Unmarshal(raw, &g); err != nil {
		t.Fatal(err)
	}
	dir := testutil.TempFixtureDir(t)
	stems := make([]string, 0, len(g.Files))
	for s := range g.Files {
		stems = append(stems, s)
	}
	sort.Strings(stems)
	var occs []Occurrence
	var items []goldenItem
	var labels []string
	for _, stem := range stems {
		gf := g.Files[stem]
		content, err := os.ReadFile(filepath.Join(dir, stem+".md"))
		if err != nil {
			t.Fatal(err)
		}
		byLine := map[int]model.RawItem{}
		for _, it := range ingest.ExtractItems(stem+".md", content) {
			byLine[it.Line] = it
		}
		for _, gi := range gf.Items {
			ri, ok := byLine[gi.Line]
			if !ok {
				t.Fatalf("%s:%d: no extracted item", stem, gi.Line)
			}
			o := Occurrence{File: stem + ".md", Line: gi.Line, Text: ri.Text, OwnerRaw: ri.OwnerRaw, Done: gi.Status == "done", Owners: gi.Owners}
			if raw, found := dates.ExtractPhrase(ri.Text); found {
				o.DueRaw = raw
			}
			if gf.Date != nil {
				o.MeetingDate = d(*gf.Date)
			}
			if gi.Due != nil {
				dd := d(*gi.Due)
				o.Due = &dd
			}
			occs = append(occs, o)
			items = append(items, gi)
			labels = append(labels, fmt.Sprintf("%s:%d", stem, gi.Line))
		}
	}
	return occs, items, g.Chains, labels
}

func TestLinkMatchesGoldenChains(t *testing.T) {
	occs, items, goldenChains, labels := goldenInputs(t)
	if len(occs) != 119 {
		t.Fatalf("got %d items, want 119", len(occs))
	}
	res := Link(occs)

	// Golden grouping: items sharing a chain slug form a chain; every other
	// item is its own chain; slugs with a single member are singleton chains.
	want := map[string][]string{}
	for i, gi := range items {
		key := gi.Chain
		if key == "" {
			key = "~" + labels[i]
		}
		want[key] = append(want[key], labels[i])
	}
	gotGroups := map[string]bool{}
	for _, c := range res.Chains {
		var ls []string
		for _, m := range c.Members {
			ls = append(ls, labels[m])
		}
		sort.Strings(ls)
		gotGroups[strings.Join(ls, ",")] = true
	}
	for slug, ls := range want {
		sort.Strings(ls)
		if !gotGroups[strings.Join(ls, ",")] {
			t.Errorf("golden chain %q %v not reproduced", slug, ls)
		}
	}
	if len(res.Chains) != len(want) {
		t.Errorf("chains = %d, golden implies %d", len(res.Chains), len(want))
	}

	// Status and due of every multi-member golden chain.
	slugOf := map[string]string{}
	for i, gi := range items {
		if gi.Chain != "" {
			slugOf[labels[i]] = gi.Chain
		}
	}
	for _, c := range res.Chains {
		slug := slugOf[labels[c.Members[0]]]
		gc, ok := goldenChains[slug]
		if slug == "" || !ok {
			continue
		}
		if string(c.Status) != gc.Status {
			t.Errorf("%s: status = %s, golden %s", slug, c.Status, gc.Status)
		}
		if c.Reopened {
			t.Errorf("%s: unexpectedly reopened", slug)
		}
		// Golden singleton chains list no due; only multi-member chains are compared.
		if gc.Status == "open" && gc.Members > 1 {
			var got *string
			if c.Due != nil {
				s := c.Due.String()
				got = &s
			}
			if (got == nil) != (gc.Due == nil) || (got != nil && *got != *gc.Due) {
				t.Errorf("%s: due = %v, golden %v", slug, deref(got), deref(gc.Due))
			}
		}
	}

	// Flagged pairs: log exactly what the algorithm yields vs golden flags.
	goldenFlagged := map[string]bool{}
	for i, gi := range items {
		for _, f := range gi.Flags {
			if f == "possible_duplicate" {
				goldenFlagged[labels[i]] = true
			}
		}
	}
	got := map[string]bool{}
	for _, f := range res.Flagged {
		t.Logf("flagged: %s ~ %s (%.2f)", labels[f.Item], labels[f.Other], f.Similarity)
		got[labels[f.Item]], got[labels[f.Other]] = true, true
	}
	t.Logf("golden possible_duplicate items: %v", keysOf(goldenFlagged))
	t.Logf("items involved in algorithm flags: %v", keysOf(got))
}

func deref(s *string) string {
	if s == nil {
		return "null"
	}
	return *s
}

func keysOf(m map[string]bool) []string {
	var k []string
	for s := range m {
		k = append(k, s)
	}
	sort.Strings(k)
	return k
}

// TestSimilarityTable prints the similarity of every same-owner pair of items
// that fall in or above the flag band, for review.
func TestSimilarityTable(t *testing.T) {
	occs, _, _, labels := goldenInputs(t)
	toks := make([][]string, len(occs))
	for i, o := range occs {
		toks[i] = Normalize(o.Text, o.OwnerRaw, o.DueRaw)
	}
	for i := range occs {
		for j := i + 1; j < len(occs); j++ {
			if len(occs[i].Owners) == 0 || fmt.Sprint(occs[i].Owners) != fmt.Sprint(occs[j].Owners) {
				continue
			}
			if s := Similarity(toks[i], toks[j]); s >= FlagThreshold && s < MergeThreshold {
				t.Logf("band %.2f  %s  ~  %s", s, labels[i], labels[j])
			}
		}
	}
}

// Golden pairs that must keep their expected relationship.
func TestGoldenPairs(t *testing.T) {
	sim := func(a, ao, b, bo string) float64 {
		return Similarity(Normalize(a, ao, ""), Normalize(b, bo, ""))
	}
	if s := sim("Meera to ask Acme for their procurement contact", "Meera", "Meera to send Acme the procurement form by 2026-09-25", "Meera"); s >= MergeThreshold {
		t.Errorf("procurement contact vs form = %.2f, must stay below merge", s)
	}
	if s := sim("Anita to share first wireframes by Thursday", "Anita", "Anita to share updated wireframes by Thursday", "Anita"); s < FlagThreshold || s >= MergeThreshold {
		t.Errorf("wireframes first vs updated = %.2f, want flag band", s)
	}
	if s := sim("Rahul to estimate the SSO work", "Rahul", "Rahul to estimate SSO work by Monday", "Rahul"); s < MergeThreshold {
		t.Errorf("sso estimate = %.2f, want merge", s)
	}
}
