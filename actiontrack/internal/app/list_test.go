package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"actiontrack/internal/chains"
	"actiontrack/internal/dates"
	"actiontrack/internal/ingest"
	"actiontrack/internal/model"
	"actiontrack/internal/store"
	"actiontrack/internal/testutil"
)

var lsAsOf = model.MustDate("2026-10-15")

// lsExpect holds what the golden file says about one chain, computed without
// using the store or the list code.
type lsExpect struct {
	open, overdue, flagged bool
	owners                 []string
	due                    *model.Date
	files                  []string
}

type lsGolden struct {
	in     store.IngestInput
	expect []lsExpect
}

type lsGoldenItem struct {
	Line   int      `json:"line"`
	Owners []string `json:"owners"`
	Status string   `json:"status"`
	Due    *string  `json:"due"`
	Flags  []string `json:"flags"`
}

// lsLoadGolden builds an ingest input from the golden file plus the real item
// text of a temp copy of notes/, linked with chains.Link (same pattern as the
// store tests).
func lsLoadGolden(t *testing.T) lsGolden {
	t.Helper()
	raw, err := os.ReadFile("../../testdata/golden/items.json")
	if err != nil {
		t.Fatal(err)
	}
	var g struct {
		Files map[string]struct {
			Date      *string        `json:"date"`
			Attendees []string       `json:"attendees"`
			Items     []lsGoldenItem `json:"items"`
		} `json:"files"`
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

	var out lsGolden
	var occs []chains.Occurrence
	var flagged []bool
	for _, stem := range stems {
		gf := g.Files[stem]
		file := stem + ".md"
		content, err := os.ReadFile(filepath.Join(dir, file))
		if err != nil {
			t.Fatal(err)
		}
		m := model.Meeting{File: file, Title: stem, Attendees: gf.Attendees, DateUnknown: gf.Date == nil}
		var md model.Date
		if gf.Date != nil {
			md = model.MustDate(*gf.Date)
			m.Date = &md
		}
		out.in.Meetings = append(out.in.Meetings, m)
		out.in.ScannedFiles = append(out.in.ScannedFiles, file)

		extracted := ingest.ExtractItems(file, content)
		texts := make([]string, len(extracted))
		byLine := map[int]int{}
		for i, e := range extracted {
			texts[i] = e.Text
			byLine[e.Line] = i
		}
		keys := chains.FileKeys(file, texts)
		for _, gi := range gf.Items {
			i, ok := byLine[gi.Line]
			if !ok {
				t.Fatalf("%s:%d: no extracted item", stem, gi.Line)
			}
			ri := extracted[i]
			ri.Done = gi.Status == "done"
			it := model.Item{Key: keys[i], Meeting: model.Meeting{File: file}, RawItem: ri,
				DueState: model.DueMissing, Status: model.StatusOpen}
			if ri.Done {
				it.Status = model.StatusDone
			}
			for _, o := range gi.Owners {
				it.Owners = append(it.Owners, model.PersonRef{Name: o})
			}
			for _, f := range gi.Flags {
				it.Flags = append(it.Flags, model.Flag{Code: model.FlagCode(f)})
			}
			occ := chains.Occurrence{Key: it.Key, File: file, Line: gi.Line, MeetingDate: md, Text: ri.Text,
				OwnerRaw: ri.OwnerRaw, Owners: gi.Owners, Done: ri.Done}
			if raw, found := dates.ExtractPhrase(ri.Text); found {
				occ.DueRaw = raw
			}
			if gi.Due != nil {
				dd := model.MustDate(*gi.Due)
				it.Due, it.DueState, occ.Due = &dd, model.DueResolved, &dd
				it.DueRaw = occ.DueRaw
			}
			out.in.Items = append(out.in.Items, it)
			occs = append(occs, occ)
			flagged = append(flagged, len(gi.Flags) > 0)
		}
	}
	res := chains.Link(occs)
	for _, c := range res.Chains {
		ci := store.ChainInput{Status: c.Status, Title: occs[c.Members[0]].Text}
		e := lsExpect{open: c.Status == model.StatusOpen}
		owners := map[string]bool{}
		for _, m := range c.Members {
			ci.MemberKeys = append(ci.MemberKeys, occs[m].Key)
			for _, o := range occs[m].Owners {
				owners[o] = true
			}
			if occs[m].Due != nil {
				d := *occs[m].Due
				e.due = &d
			}
			if flagged[m] {
				e.flagged = true
			}
			e.files = append(e.files, occs[m].File)
		}
		for o := range owners {
			e.owners = append(e.owners, o)
		}
		sort.Strings(e.owners)
		e.overdue = e.open && e.due != nil && e.due.Before(lsAsOf)
		out.in.Chains = append(out.in.Chains, ci)
		out.expect = append(out.expect, e)
	}
	return out
}

func lsOpenStore(t *testing.T, in store.IngestInput) *store.DB {
	t.Helper()
	ctx := context.Background()
	d, err := store.Open(ctx, filepath.Join(t.TempDir(), "s", "a.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	if err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := d.PersistIngest(ctx, in); err != nil {
		t.Fatal(err)
	}
	return d
}

func lsCount(t *testing.T, st store.Store, f ListFilter) int {
	t.Helper()
	rows, err := List(context.Background(), st, f, lsAsOf)
	if err != nil {
		t.Fatalf("List(%+v): %v", f, err)
	}
	return len(rows)
}

func TestListGoldenCountsAtAsOf(t *testing.T) {
	g := lsLoadGolden(t)
	st := lsOpenStore(t, g.in)

	var open, done, overdue, unassigned, flagged int
	perOwner := map[string]int{}
	for _, e := range g.expect {
		if e.open {
			open++
		} else {
			done++
		}
		if e.overdue {
			overdue++
		}
		if len(e.owners) == 0 {
			unassigned++
		}
		if e.flagged {
			flagged++
		}
		for _, o := range e.owners {
			perOwner[o]++
		}
	}
	if overdue == 0 || open == 0 || done == 0 {
		t.Fatalf("degenerate golden expectations: open=%d done=%d overdue=%d", open, done, overdue)
	}

	checks := []struct {
		name string
		f    ListFilter
		want int
	}{
		{"all", ListFilter{}, len(g.expect)},
		{"open", ListFilter{Status: ListOpen}, open},
		{"done", ListFilter{Status: ListDone}, done},
		{"overdue", ListFilter{Status: ListOverdue}, overdue},
		{"unassigned", ListFilter{Unassigned: true}, unassigned},
		{"flagged", ListFilter{Flagged: true}, flagged},
	}
	for _, c := range checks {
		t.Run(c.name, func(t *testing.T) {
			if got := lsCount(t, st, c.f); got != c.want {
				t.Errorf("count = %d, want %d", got, c.want)
			}
		})
	}
	for owner, want := range perOwner {
		if lsCount(t, st, ListFilter{Owner: owner}) != want {
			t.Errorf("owner %q: count = %d, want %d", owner, lsCount(t, st, ListFilter{Owner: owner}), want)
		}
	}

	// due-before: chains with a resolved due strictly before the date.
	cut := model.MustDate("2026-09-20")
	var dueBefore, dueAfter int
	for _, e := range g.expect {
		if e.due != nil && e.due.Before(cut) {
			dueBefore++
		}
		if e.due != nil && e.due.After(cut) {
			dueAfter++
		}
	}
	if got := lsCount(t, st, ListFilter{DueBefore: &cut}); got != dueBefore {
		t.Errorf("due-before count = %d, want %d", got, dueBefore)
	}
	if got := lsCount(t, st, ListFilter{DueAfter: &cut}); got != dueAfter {
		t.Errorf("due-after count = %d, want %d", got, dueAfter)
	}
}

func TestListOverdueRowsAreOpenAndPastDue(t *testing.T) {
	g := lsLoadGolden(t)
	st := lsOpenStore(t, g.in)
	rows, err := List(context.Background(), st, ListFilter{Status: ListOverdue}, lsAsOf)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if r.Status != model.StatusOpen || r.Due == nil || !r.Due.Before(lsAsOf) || !r.Overdue {
			t.Errorf("%s is not an overdue open chain: %+v", r.ChainID, r)
		}
	}
	// Same data, earlier as-of: fewer or equal overdue chains, and a chain
	// without a due date is never overdue at any date.
	early, err := List(context.Background(), st, ListFilter{Status: ListOverdue}, model.MustDate("2026-09-05"))
	if err != nil {
		t.Fatal(err)
	}
	if len(early) > len(rows) {
		t.Errorf("overdue at 2026-09-05 (%d) exceeds overdue at 2026-10-15 (%d)", len(early), len(rows))
	}
	far, err := List(context.Background(), st, ListFilter{}, model.MustDate("2030-01-01"))
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range far {
		if r.Due == nil && r.Overdue {
			t.Errorf("%s has no due date but is overdue", r.ChainID)
		}
	}
}

func TestListOwnerFilterAmbiguityAndUnknown(t *testing.T) {
	g := lsLoadGolden(t)
	st := lsOpenStore(t, g.in)
	ctx := context.Background()

	// Two Priyas exist: a bare first name must be rejected with candidates.
	_, err := List(ctx, st, ListFilter{Owner: "Priya"}, lsAsOf)
	if !errors.Is(err, ErrAmbiguousOwner) {
		t.Fatalf("Priya: err = %v, want ErrAmbiguousOwner", err)
	}
	for _, name := range []string{"Priya Nair", "Priya Shah"} {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("error %q does not name candidate %s", err, name)
		}
	}
	// Case-insensitive full name works; a unique first name is accepted.
	if a, b := lsCount(t, st, ListFilter{Owner: "priya nair"}), lsCount(t, st, ListFilter{Owner: "Priya Nair"}); a != b || a == 0 {
		t.Errorf("case-insensitive owner: %d vs %d", a, b)
	}
	if a, b := lsCount(t, st, ListFilter{Owner: "Karan"}), lsCount(t, st, ListFilter{Owner: "Karan Joshi"}); a != b || a == 0 {
		t.Errorf("unique first name: %d vs %d", a, b)
	}
	if _, err := List(ctx, st, ListFilter{Owner: "Nobody Here"}, lsAsOf); err == nil {
		t.Error("unknown owner: want an error")
	}
}

func TestListInvalidFilters(t *testing.T) {
	g := lsLoadGolden(t)
	st := lsOpenStore(t, g.in)
	zero := model.Date{}
	tests := []struct {
		name string
		f    ListFilter
		asOf model.Date
	}{
		{"bad status", ListFilter{Status: "late"}, lsAsOf},
		{"owner and unassigned", ListFilter{Owner: "Karan Joshi", Unassigned: true}, lsAsOf},
		{"zero due-before", ListFilter{DueBefore: &zero}, lsAsOf},
		{"zero as-of", ListFilter{}, model.Date{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := List(context.Background(), st, tt.f, tt.asOf); err == nil {
				t.Error("want an error")
			}
		})
	}
	if _, err := List(context.Background(), st, ListFilter{Status: "late"}, lsAsOf); !errors.Is(err, ErrInvalidFilter) {
		t.Errorf("bad status error = %v, want ErrInvalidFilter", err)
	}
}

func TestListChainAndSourceFilters(t *testing.T) {
	g := lsLoadGolden(t)
	st := lsOpenStore(t, g.in)
	all, err := List(context.Background(), st, ListFilter{}, lsAsOf)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) == 0 {
		t.Fatal("no rows")
	}
	rows, err := List(context.Background(), st, ListFilter{ChainID: all[0].ChainID}, lsAsOf)
	if err != nil || len(rows) != 1 || rows[0].ChainID != all[0].ChainID {
		t.Fatalf("chain filter: rows=%d err=%v", len(rows), err)
	}
	want := 0
	for _, r := range all {
		if r.File == all[0].File {
			want++
		}
	}
	if got := lsCount(t, st, ListFilter{Source: all[0].File}); got < want {
		t.Errorf("source filter returned %d rows, want at least %d", got, want)
	}
	if got := lsCount(t, st, ListFilter{ChainID: "AT-9999"}); got != 0 {
		t.Errorf("unknown chain id: %d rows, want 0", got)
	}
}

func TestListRowDueStatesAndEmailView(t *testing.T) {
	g := lsLoadGolden(t)
	st := lsOpenStore(t, g.in)
	rows, err := List(context.Background(), st, ListFilter{}, lsAsOf)
	if err != nil {
		t.Fatal(err)
	}
	states := map[model.DueState]int{}
	for _, r := range rows {
		states[r.DueState]++
		if r.Due != nil && r.DueState != model.DueResolved {
			t.Errorf("%s: due set but state %s", r.ChainID, r.DueState)
		}
		v := r.EmailView()
		if v.ID != r.ChainID || v.Open != (r.Status == model.StatusOpen) || v.File != r.File || v.Line != r.Line {
			t.Errorf("%s: email view mismatch: %+v", r.ChainID, v)
		}
		if (r.Due == nil) != v.Due.IsZero() {
			t.Errorf("%s: due mapping mismatch", r.ChainID)
		}
		if len(v.Owners) != len(r.Owners) {
			t.Errorf("%s: owner count %d != %d", r.ChainID, len(v.Owners), len(r.Owners))
		}
		for _, o := range v.Owners {
			if !o.Resolved {
				t.Errorf("%s: owner %s not marked resolved", r.ChainID, o.Name)
			}
		}
	}
	if states[model.DueResolved] == 0 || states[model.DueMissing] == 0 {
		t.Errorf("expected resolved and missing due states, got %v", states)
	}
}

func TestListEmptyStoreReturnsEmptyNotNil(t *testing.T) {
	st := lsOpenStore(t, store.IngestInput{})
	rows, err := List(context.Background(), st, ListFilter{}, lsAsOf)
	if err != nil {
		t.Fatal(err)
	}
	if rows == nil || len(rows) != 0 {
		t.Errorf("rows = %#v, want empty non-nil", rows)
	}
}

func TestListUnresolvedDueIsShownNotGuessed(t *testing.T) {
	d := model.MustDate("2026-09-01")
	it := model.Item{Key: "k1", Meeting: model.Meeting{File: "a.md"},
		RawItem: model.RawItem{File: "a.md", Line: 3, Text: "Ann to do it mid-October", DueRaw: "mid-October",
			Confidence: model.ConfidenceHigh, Kind: model.KindCheckbox},
		Owners: []model.PersonRef{{Name: "Ann Lee"}}, DueState: model.DueUnresolved, Status: model.StatusOpen}
	st := lsOpenStore(t, store.IngestInput{
		Meetings:     []model.Meeting{{File: "a.md", Title: "A", Date: &d}},
		Items:        []model.Item{it},
		Chains:       []store.ChainInput{{Title: it.Text, Status: model.StatusOpen, MemberKeys: []string{"k1"}}},
		ScannedFiles: []string{"a.md"},
	})
	rows, err := List(context.Background(), st, ListFilter{Status: ListOverdue}, lsAsOf)
	if err != nil || len(rows) != 0 {
		t.Fatalf("unresolved due must never be overdue: rows=%d err=%v", len(rows), err)
	}
	rows, err = List(context.Background(), st, ListFilter{}, lsAsOf)
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows=%d err=%v", len(rows), err)
	}
	if r := rows[0]; r.Due != nil || r.DueState != model.DueUnresolved || r.DueRaw != "mid-October" {
		t.Errorf("row = %+v, want unresolved due with raw phrase", r)
	}
}
