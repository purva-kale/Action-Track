package store

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
	"time"

	"actiontrack/internal/chains"
	"actiontrack/internal/dates"
	"actiontrack/internal/ingest"
	"actiontrack/internal/model"
	"actiontrack/internal/testutil"
)

func migrated(t *testing.T) *DB {
	t.Helper()
	d := openTemp(t)
	if err := d.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	return d
}

func rowCounts(t *testing.T, d *DB) map[string]int {
	t.Helper()
	out := map[string]int{}
	for _, tbl := range []string{"meetings", "meeting_flags", "items", "item_owners", "flags",
		"chains", "manual_completions", "counters"} {
		var n int
		if err := d.sql.QueryRow(`SELECT COUNT(*) FROM ` + tbl).Scan(&n); err != nil {
			t.Fatal(err)
		}
		out[tbl] = n
	}
	return out
}

// ---- synthetic helpers -----------------------------------------------------

func mtg(file, date string) model.Meeting {
	d := model.MustDate(date)
	return model.Meeting{File: file, Title: file, Date: &d, Attendees: []string{"Ann", "Bob"}}
}

func itm(file string, line int, text, owner string) model.Item {
	return model.Item{
		Key:     file + "#" + text,
		Meeting: model.Meeting{File: file},
		RawItem: model.RawItem{File: file, Line: line, Text: text, OwnerRaw: owner,
			Confidence: model.ConfidenceHigh, Kind: model.KindCheckbox, Section: "Action items"},
		Owners:   []model.PersonRef{{Name: owner}},
		DueState: model.DueMissing,
		Status:   model.StatusOpen,
	}
}

func chainOf(items ...model.Item) ChainInput {
	c := ChainInput{Title: items[0].Text, Status: model.StatusOpen}
	for _, it := range items {
		c.MemberKeys = append(c.MemberKeys, it.Key)
	}
	return c
}

func synthetic() IngestInput {
	a1 := itm("a.md", 3, "send quote", "Ann")
	b1 := itm("b.md", 4, "send quote again", "Ann")
	c1 := itm("b.md", 5, "book room", "Bob")
	return IngestInput{
		Meetings:     []model.Meeting{mtg("a.md", "2026-09-01"), mtg("b.md", "2026-09-08")},
		Items:        []model.Item{a1, b1, c1},
		Chains:       []ChainInput{chainOf(a1, b1), chainOf(c1)},
		ScannedFiles: []string{"a.md", "b.md"},
	}
}

func TestPersistIngestIdempotentSynthetic(t *testing.T) {
	ctx := context.Background()
	d := migrated(t)
	in := synthetic()
	r1, err := d.PersistIngest(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	if r1.ItemsInserted != 3 || r1.ChainsCreated != 2 {
		t.Fatalf("first result = %+v", r1)
	}
	before, err := d.Chains(ctx)
	if err != nil {
		t.Fatal(err)
	}
	counts := rowCounts(t, d)
	r2, err := d.PersistIngest(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	if r2.ItemsInserted != 0 || r2.ItemsUpdated != 3 || r2.ChainsCreated != 0 || r2.ItemsRemoved != 0 {
		t.Errorf("second result = %+v", r2)
	}
	if got := rowCounts(t, d); !reflect.DeepEqual(got, counts) {
		t.Errorf("row counts changed: %v -> %v", counts, got)
	}
	after, _ := d.Chains(ctx)
	if !reflect.DeepEqual(before, after) {
		t.Error("stored state differs after re-ingest")
	}
	if before[0].ID != "AT-0001" || before[1].ID != "AT-0002" || len(before[0].Items) != 2 {
		t.Errorf("chains = %+v", before)
	}
	if before[0].Items[0].File != "a.md" || before[0].Items[1].File != "b.md" {
		t.Error("history is not in meeting order")
	}
}

func TestPersistIngestRoundTripsFields(t *testing.T) {
	ctx := context.Background()
	d := migrated(t)
	it := itm("a.md", 3, "send quote by Friday", "Ann")
	due := model.MustDate("2026-09-04")
	it.Due, it.DueRaw, it.DueState = &due, "Friday", model.DueResolved
	it.Helpers = []string{"Bob"}
	it.Unresolved = []string{"Cy A", "Cy B"}
	it.Status = model.StatusDone
	it.Flags = []model.Flag{{Code: model.FlagPossibleDuplicate, Message: "m"}}
	m := mtg("a.md", "2026-09-01")
	m.Flags = []model.Flag{{Code: model.FlagHeaderDateFallback}}
	if _, err := d.PersistIngest(ctx, IngestInput{Meetings: []model.Meeting{m}, Items: []model.Item{it},
		Chains: []ChainInput{{Title: "t", Status: model.StatusDone, MemberKeys: []string{it.Key}}}, ScannedFiles: []string{"a.md"}}); err != nil {
		t.Fatal(err)
	}
	c, err := d.Chain(ctx, "AT-0001")
	if err != nil {
		t.Fatal(err)
	}
	got := c.Items[0]
	if got.Line != 3 || got.DueRaw != "Friday" || got.Due == nil || *got.Due != due || got.DueState != model.DueResolved ||
		got.Status != model.StatusDone || got.Meeting.Title != "a.md" || got.Meeting.Date == nil ||
		!reflect.DeepEqual(got.Helpers, []string{"Bob"}) || !reflect.DeepEqual(got.Unresolved, []string{"Cy A", "Cy B"}) ||
		len(got.Flags) != 1 || got.Flags[0].Code != model.FlagPossibleDuplicate {
		t.Errorf("round trip lost data: %+v", got)
	}
	if c.Status != model.StatusDone || c.Due == nil || len(c.Owners) != 1 || c.Owners[0].Name != "Ann" {
		t.Errorf("chain = %+v", c)
	}
	var n int
	if err := d.sql.QueryRow(`SELECT COUNT(*) FROM meeting_flags WHERE code = 'header_date_fallback'`).Scan(&n); err != nil || n != 1 {
		t.Errorf("meeting flag rows = %d, err %v", n, err)
	}
}

func TestEditedLineUpdatesInPlace(t *testing.T) {
	ctx := context.Background()
	d := migrated(t)
	in := synthetic()
	if _, err := d.PersistIngest(ctx, in); err != nil {
		t.Fatal(err)
	}
	// Same text on a different line and now checked: same key, updated row.
	in2 := synthetic()
	in2.Items[2].Line = 9
	in2.Items[2].Status = model.StatusDone
	if _, err := d.PersistIngest(ctx, in2); err != nil {
		t.Fatal(err)
	}
	if got := rowCounts(t, d)["items"]; got != 3 {
		t.Errorf("items = %d, want 3", got)
	}
	c, _ := d.Chain(ctx, "AT-0002")
	if c.Items[0].Line != 9 || c.Items[0].Status != model.StatusDone {
		t.Errorf("item not updated in place: %+v", c.Items[0])
	}
}

func TestDeletedLineIsMarkedSourceRemovedNotDeleted(t *testing.T) {
	ctx := context.Background()
	d := migrated(t)
	if _, err := d.PersistIngest(ctx, synthetic()); err != nil {
		t.Fatal(err)
	}
	in := synthetic()
	in.Items = in.Items[:2] // "book room" deleted from b.md
	in.Chains = in.Chains[:1]
	res, err := d.PersistIngest(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	if res.ItemsRemoved != 1 {
		t.Errorf("removed = %d, want 1", res.ItemsRemoved)
	}
	c, err := d.Chain(ctx, "AT-0002")
	if err != nil {
		t.Fatalf("chain with a removed item must remain: %v", err)
	}
	if !c.Items[0].SourceRemoved || len(c.Owners) != 0 {
		t.Errorf("removed item = %+v, owners = %v", c.Items[0], c.Owners)
	}
	// Removing again is not counted twice; restoring the line clears the flag.
	if res, _ := d.PersistIngest(ctx, in); res.ItemsRemoved != 0 {
		t.Errorf("removed again = %d, want 0", res.ItemsRemoved)
	}
	if _, err := d.PersistIngest(ctx, synthetic()); err != nil {
		t.Fatal(err)
	}
	c, _ = d.Chain(ctx, "AT-0002")
	if c.Items[0].SourceRemoved {
		t.Error("restored item is still source_removed")
	}
}

func TestChainIDsStayStableWhenNotesAreAdded(t *testing.T) {
	ctx := context.Background()
	d := migrated(t)
	if _, err := d.PersistIngest(ctx, synthetic()); err != nil {
		t.Fatal(err)
	}
	in := synthetic()
	a2 := itm("c.md", 2, "send quote once more", "Ann")
	d1 := itm("c.md", 3, "new thing", "Bob")
	in.Meetings = append(in.Meetings, mtg("c.md", "2026-09-15"))
	in.Items = append(in.Items, a2, d1)
	// Order the chains differently on purpose: IDs must follow the items.
	in.Chains = []ChainInput{chainOf(d1), chainOf(in.Items[2]), chainOf(in.Items[0], in.Items[1], a2)}
	in.ScannedFiles = append(in.ScannedFiles, "c.md")
	res, err := d.PersistIngest(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	if res.ChainsCreated != 1 || res.ChainIDs[d1.Key] != "AT-0003" ||
		res.ChainIDs[in.Items[0].Key] != "AT-0001" || res.ChainIDs[in.Items[2].Key] != "AT-0002" {
		t.Errorf("chain ids = %v (created %d)", res.ChainIDs, res.ChainsCreated)
	}
	if c, _ := d.Chain(ctx, "AT-0001"); len(c.Items) != 3 {
		t.Errorf("AT-0001 has %d items, want 3", len(c.Items))
	}
}

func TestChainIDIsNotReusedAfterChainsMerge(t *testing.T) {
	ctx := context.Background()
	d := migrated(t)
	a := itm("a.md", 1, "task one", "Ann")
	b := itm("b.md", 1, "task one", "Ann")
	in := IngestInput{Meetings: []model.Meeting{mtg("a.md", "2026-09-01"), mtg("b.md", "2026-09-08")},
		Items: []model.Item{a, b}, Chains: []ChainInput{chainOf(a), chainOf(b)}}
	if _, err := d.PersistIngest(ctx, in); err != nil {
		t.Fatal(err)
	}
	in.Chains = []ChainInput{chainOf(a, b)} // AT-0002 merges into AT-0001 and disappears
	if _, err := d.PersistIngest(ctx, in); err != nil {
		t.Fatal(err)
	}
	x := itm("x.md", 1, "totally new", "Bob")
	in2 := IngestInput{Meetings: []model.Meeting{mtg("x.md", "2026-10-01")}, Items: []model.Item{x},
		Chains: []ChainInput{chainOf(x)}}
	res, err := d.PersistIngest(ctx, in2)
	if err != nil {
		t.Fatal(err)
	}
	if got := res.ChainIDs[x.Key]; got != "AT-0003" {
		t.Errorf("new chain id = %s, want AT-0003 (AT-0002 must not be reused)", got)
	}
}

func TestManualCompletionSurvivesReingest(t *testing.T) {
	ctx := context.Background()
	d := migrated(t)
	if _, err := d.PersistIngest(ctx, synthetic()); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	if err := d.MarkComplete(ctx, "AT-0001", at); err != nil {
		t.Fatal(err)
	}
	if err := d.MarkComplete(ctx, "AT-0001", at.Add(time.Hour)); err != nil {
		t.Fatalf("completing twice must be harmless: %v", err)
	}
	if err := d.MarkComplete(ctx, "AT-9999", at); err == nil {
		t.Error("completing an unknown chain should fail")
	}
	for i := 0; i < 2; i++ {
		if _, err := d.PersistIngest(ctx, synthetic()); err != nil {
			t.Fatal(err)
		}
	}
	c, _ := d.Chain(ctx, "AT-0001")
	if c.Status != model.StatusDone {
		t.Errorf("status = %s, want done (manual completion kept)", c.Status)
	}
	if c2, _ := d.Chain(ctx, "AT-0002"); c2.Status != model.StatusOpen {
		t.Errorf("other chain status = %s, want open", c2.Status)
	}
	var stored string
	if err := d.sql.QueryRow(`SELECT completed_at FROM manual_completions WHERE chain_id='AT-0001'`).Scan(&stored); err != nil || stored != "2026-12-01T09:00:00Z" {
		t.Errorf("completed_at = %q, err %v (first time should be kept)", stored, err)
	}
}

func TestManualCompletionCarriesOverWhenChainsMerge(t *testing.T) {
	ctx := context.Background()
	d := migrated(t)
	a := itm("a.md", 1, "task one", "Ann")
	b := itm("b.md", 1, "task one", "Ann")
	base := IngestInput{Meetings: []model.Meeting{mtg("a.md", "2026-09-01"), mtg("b.md", "2026-09-08")},
		Items: []model.Item{a, b}, Chains: []ChainInput{chainOf(a), chainOf(b)}}
	if _, err := d.PersistIngest(ctx, base); err != nil {
		t.Fatal(err)
	}
	if err := d.MarkComplete(ctx, "AT-0002", time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	base.Chains = []ChainInput{chainOf(a, b)}
	if _, err := d.PersistIngest(ctx, base); err != nil {
		t.Fatal(err)
	}
	cs, _ := d.Chains(ctx)
	if len(cs) != 1 || cs[0].ID != "AT-0001" || cs[0].Status != model.StatusDone {
		t.Errorf("chains after merge = %+v", cs)
	}
}

func TestPersistIngestRollsBackOnFailure(t *testing.T) {
	ctx := context.Background()
	d := migrated(t)
	empty := rowCounts(t, d)

	// Fresh DB: the failure comes after earlier rows were written.
	bad := synthetic()
	bad.Items[2].DueState = "bogus" // violates the CHECK constraint on the last item
	if _, err := d.PersistIngest(ctx, bad); err == nil {
		t.Fatal("expected an error")
	}
	if got := rowCounts(t, d); !reflect.DeepEqual(got, empty) {
		t.Errorf("rows leaked after rollback: %v", got)
	}

	// Populated DB: state is unchanged by a failing second ingest.
	if _, err := d.PersistIngest(ctx, synthetic()); err != nil {
		t.Fatal(err)
	}
	before, _ := d.Chains(ctx)
	counts := rowCounts(t, d)
	bad2 := synthetic()
	bad2.Items[0].Text = "edited text"
	bad2.Items[2].Confidence = "bogus"
	if _, err := d.PersistIngest(ctx, bad2); err == nil {
		t.Fatal("expected an error")
	}
	after, _ := d.Chains(ctx)
	if !reflect.DeepEqual(before, after) || !reflect.DeepEqual(rowCounts(t, d), counts) {
		t.Error("state changed by a failed ingest")
	}
}

func TestPersistIngestRejectsInconsistentInput(t *testing.T) {
	ctx := context.Background()
	d := migrated(t)
	tests := map[string]func(in *IngestInput){
		"item in no chain":     func(in *IngestInput) { in.Chains = in.Chains[:1] },
		"unknown chain member": func(in *IngestInput) { in.Chains[0].MemberKeys = append(in.Chains[0].MemberKeys, "nope") },
		"item in two chains":   func(in *IngestInput) { in.Chains[1].MemberKeys = append(in.Chains[1].MemberKeys, in.Items[0].Key) },
		"missing key":          func(in *IngestInput) { in.Items[0].Key = "" },
		"duplicate key":        func(in *IngestInput) { in.Items[1].Key = in.Items[0].Key },
	}
	for name, mutate := range tests {
		t.Run(name, func(t *testing.T) {
			in := synthetic()
			mutate(&in)
			if _, err := d.PersistIngest(ctx, in); err == nil {
				t.Error("expected an error")
			}
			if got := rowCounts(t, d)["items"]; got != 0 {
				t.Errorf("items = %d after rejected input", got)
			}
		})
	}
}

// ---- golden integration ----------------------------------------------------

type goldenItem struct {
	Line   int      `json:"line"`
	Owners []string `json:"owners"`
	Status string   `json:"status"`
	Due    *string  `json:"due"`
	Flags  []string `json:"flags"`
}

// goldenIngest builds a full ingest input from the golden file plus the real
// item text of a temp copy of notes/, linked with chains.Link.
func goldenIngest(t *testing.T) IngestInput {
	t.Helper()
	raw, err := os.ReadFile("../../testdata/golden/items.json")
	if err != nil {
		t.Fatal(err)
	}
	var g struct {
		Files map[string]struct {
			Date      *string      `json:"date"`
			Attendees []string     `json:"attendees"`
			Items     []goldenItem `json:"items"`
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

	var in IngestInput
	var occs []chains.Occurrence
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
		in.Meetings = append(in.Meetings, m)
		in.ScannedFiles = append(in.ScannedFiles, file)

		extracted := ingest.ExtractItems(file, content)
		texts := make([]string, len(extracted))
		for i, e := range extracted {
			texts[i] = e.Text
		}
		keys := chains.FileKeys(file, texts)
		byLine := map[int]int{}
		for i, e := range extracted {
			byLine[e.Line] = i
		}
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
			in.Items = append(in.Items, it)
			occs = append(occs, occ)
		}
	}
	res := chains.Link(occs)
	for _, c := range res.Chains {
		ci := ChainInput{Status: c.Status, Title: occs[c.Members[0]].Text}
		for _, m := range c.Members {
			ci.MemberKeys = append(ci.MemberKeys, occs[m].Key)
		}
		in.Chains = append(in.Chains, ci)
	}
	return in
}

func TestGoldenIngestTwiceGivesIdenticalState(t *testing.T) {
	ctx := context.Background()
	d := migrated(t)
	in := goldenIngest(t)
	if len(in.Items) != 119 {
		t.Fatalf("golden items = %d, want 119", len(in.Items))
	}
	if _, err := d.PersistIngest(ctx, in); err != nil {
		t.Fatal(err)
	}
	counts := rowCounts(t, d)
	if counts["items"] != 119 || counts["chains"] != len(in.Chains) || counts["meetings"] != len(in.Meetings) {
		t.Fatalf("counts = %v, want 119 items / %d chains / %d meetings", counts, len(in.Chains), len(in.Meetings))
	}
	before, err := d.Chains(ctx)
	if err != nil {
		t.Fatal(err)
	}
	res, err := d.PersistIngest(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	if res.ItemsInserted != 0 || res.ChainsCreated != 0 || res.ItemsRemoved != 0 {
		t.Errorf("second ingest changed state: %+v", res)
	}
	if got := rowCounts(t, d); !reflect.DeepEqual(got, counts) {
		t.Errorf("row counts changed: %v -> %v", counts, got)
	}
	after, _ := d.Chains(ctx)
	if !reflect.DeepEqual(before, after) {
		t.Error("stored state differs after re-ingest")
	}
	items := 0
	for _, c := range after {
		items += len(c.Items)
	}
	if items != 119 {
		t.Errorf("items across chains = %d, want 119", items)
	}
}
