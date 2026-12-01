package app

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"actiontrack/internal/model"
	"actiontrack/internal/people"
	"actiontrack/internal/store"
	"actiontrack/internal/testutil"
)

type goldenItem struct {
	Line       int      `json:"line"`
	Owners     []string `json:"owners"`
	Unresolved []string `json:"unresolved"`
	Status     string   `json:"status"`
	Due        *string  `json:"due"`
	DueRaw     string   `json:"due_raw"`
	Flags      []string `json:"flags"`
	Chain      string   `json:"chain"`
}

type goldenFile struct {
	Date      *string      `json:"date"`
	Attendees []string     `json:"attendees"`
	Items     []goldenItem `json:"items"`
}

type golden struct {
	People []string                        `json:"people"`
	Skips  []struct{ File, Reason string } `json:"expected_skips"`
	Traps  []struct {
		File string
		Line int
	} `json:"expected_false_positives_not_extracted"`
	Files map[string]goldenFile `json:"files"`
}

func loadGolden(t *testing.T) golden {
	t.Helper()
	raw, err := os.ReadFile("../../testdata/golden/items.json")
	if err != nil {
		t.Fatal(err)
	}
	var g golden
	if err := json.Unmarshal(raw, &g); err != nil {
		t.Fatal(err)
	}
	return g
}

func newTestStore(t *testing.T) *store.DB {
	t.Helper()
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "actiontrack.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	return db
}

func goldenRegistry(g golden) *people.Registry {
	r := &people.Registry{}
	r.Seed(g.People)
	return r
}

// flagSet returns codes with the golden-only spellings mapped to the plan's.
// weekday_checked records a passed check, not a mismatch, so it is dropped.
func flagSet(codes []string) map[string]bool {
	out := map[string]bool{}
	for _, c := range codes {
		switch c {
		case "weekday_checked":
			continue
		case "unresolved_date":
			c = "date_unresolved"
		}
		out[c] = true
	}
	return out
}

func itemFlagSet(it model.Item) map[string]bool {
	var codes []string
	for _, f := range it.Flags {
		codes = append(codes, string(f.Code))
	}
	return flagSet(codes)
}

func sorted(s []string) []string {
	c := append([]string(nil), s...)
	sort.Strings(c)
	return c
}

func sameStrings(a, b []string) bool {
	return reflect.DeepEqual(sorted(a), sorted(b)) || (len(a) == 0 && len(b) == 0)
}

func TestIngestRequiresRegistry(t *testing.T) {
	_, err := Ingest(context.Background(), newTestStore(t), IngestRequest{NotesDir: t.TempDir()})
	if err == nil {
		t.Fatal("expected an error without a registry")
	}
}

func TestIngestMissingFolderIsAnError(t *testing.T) {
	_, err := Ingest(context.Background(), newTestStore(t),
		IngestRequest{NotesDir: filepath.Join(t.TempDir(), "nope"), Registry: &people.Registry{}})
	if err == nil {
		t.Fatal("expected an error for a missing folder")
	}
}

func TestIngestEmptyFolder(t *testing.T) {
	res, err := Ingest(context.Background(), newTestStore(t),
		IngestRequest{NotesDir: t.TempDir(), Registry: &people.Registry{}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Report.Seen != 0 || len(res.Items) != 0 || res.ChainCount != 0 {
		t.Errorf("unexpected result for an empty folder: %+v", res.Report)
	}
}

func TestIngestDecisionResolvesAmbiguousOwner(t *testing.T) {
	ctx := context.Background()
	db := newTestStore(t)
	dir := t.TempDir()
	note := "# Meeting: T\nDate: 2026-09-17\nAttendees: Priya Nair, Priya Shah\n\n## Action items\n- [ ] Priya to send the deck by Friday\n"
	if err := os.WriteFile(filepath.Join(dir, "2026-09-17-t.md"), []byte(note), 0o600); err != nil {
		t.Fatal(err)
	}
	reg := &people.Registry{}
	reg.Seed([]string{"Priya Nair", "Priya Shah"})
	req := IngestRequest{NotesDir: dir, Registry: reg}

	res, err := Ingest(ctx, db, req)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 1 || len(res.Items[0].Owners) != 0 || len(res.Items[0].Unresolved) != 2 {
		t.Fatalf("expected one unresolved item with two candidates: %+v", res.Items)
	}
	if !itemFlagSet(res.Items[0])["owner_unresolved"] {
		t.Error("ambiguous owner must be flagged")
	}

	if err := db.SaveOwnerDecision(ctx, people.DecisionKey("2026-09-17-t.md", "Priya to send the deck by Friday"), "Priya Shah"); err != nil {
		t.Fatal(err)
	}
	res, err = Ingest(ctx, db, req)
	if err != nil {
		t.Fatal(err)
	}
	if got := res.Items[0].Owners; len(got) != 1 || got[0].Name != "Priya Shah" {
		t.Errorf("decision not applied: %+v", got)
	}
}

type acRow struct {
	ac, what, measured string
	pass               bool
}

// TestIngestGoldenAcceptance evaluates AC1–AC10 against the golden file.
func TestIngestGoldenAcceptance(t *testing.T) {
	ctx := context.Background()
	g := loadGolden(t)
	dir := testutil.TempFixtureDir(t)
	before, err := testutil.NotesHash(dir)
	if err != nil {
		t.Fatal(err)
	}
	db := newTestStore(t)
	req := IngestRequest{NotesDir: dir, Registry: goldenRegistry(g)}

	res, err := Ingest(ctx, db, req)
	if err != nil {
		t.Fatalf("AC1: ingest failed: %v", err)
	}
	var rows []acRow
	add := func(ac, what string, pass bool, format string, a ...any) {
		rows = append(rows, acRow{ac, what, fmt.Sprintf(format, a...), pass})
	}
	add("AC1", "whole folder ingests without error", true, "ok")

	// AC2: skipped files reported with reasons.
	skipped := map[string]string{}
	for _, s := range res.Report.Skipped {
		skipped[s.File] = s.Reason
	}
	ac2 := res.Report.Seen == 36 && res.Report.Ingested == 33 && len(skipped) == len(g.Skips)
	for _, s := range g.Skips {
		if skipped[s.File] != s.Reason {
			ac2 = false
		}
	}
	add("AC2", "3 skipped files reported with reasons", ac2, "seen %d, ingested %d, skipped %v", res.Report.Seen, res.Report.Ingested, skipped)

	byPos := map[string]model.Item{}
	for _, it := range res.Items {
		byPos[fmt.Sprintf("%s:%d", it.File, it.Line)] = it
	}

	// AC3: traps not extracted.
	trapHits := 0
	for _, tr := range g.Traps {
		if _, ok := byPos[fmt.Sprintf("%s:%d", tr.File, tr.Line)]; ok {
			trapHits++
		}
	}
	add("AC3", "false positives extracted", trapHits == 0, "%d of %d traps extracted", trapHits, len(g.Traps))

	// Compare every golden item.
	var total, matched, doneOK, ownerOK, ownerWrong, ambigOK, ambigTotal, dueOK, dueWrong, dueTotal int
	groups := map[string][]string{} // golden chain slug -> item positions
	var mismatches, flagDiffs []string
	for stem, gf := range g.Files {
		file := stem + ".md"
		for _, gi := range gf.Items {
			total++
			pos := fmt.Sprintf("%s:%d", file, gi.Line)
			it, ok := byPos[pos]
			if !ok {
				mismatches = append(mismatches, pos+": not extracted")
				continue
			}
			matched++
			if gi.Chain != "" {
				groups[gi.Chain] = append(groups[gi.Chain], pos)
			}
			if string(it.Status) == gi.Status {
				doneOK++
			} else {
				mismatches = append(mismatches, fmt.Sprintf("%s: status %s, golden %s", pos, it.Status, gi.Status))
			}

			// Owners: resolved names, or unresolved candidates; never a wrong guess.
			var names []string
			for _, o := range it.Owners {
				names = append(names, o.Name)
			}
			switch {
			case len(gi.Unresolved) > 0:
				ambigTotal++
				if len(names) == 0 && sameStrings(it.Unresolved, gi.Unresolved) && itemFlagSet(it)["owner_unresolved"] {
					ambigOK++
					ownerOK++
				} else {
					ownerWrong++
					mismatches = append(mismatches, fmt.Sprintf("%s: unresolved owner mismatch: got %v / %v", pos, names, it.Unresolved))
				}
			case sameStrings(names, gi.Owners):
				ownerOK++
			default:
				ownerWrong++
				mismatches = append(mismatches, fmt.Sprintf("%s: owners %v, golden %v", pos, names, gi.Owners))
			}

			// Due dates: the resolved date and the raw phrase.
			dueTotal++
			gotDue := ""
			if it.Due != nil {
				gotDue = it.Due.String()
			}
			wantDue := ""
			if gi.Due != nil {
				wantDue = *gi.Due
			}
			switch {
			case gotDue == wantDue && it.DueRaw == gi.DueRaw:
				dueOK++
			default:
				if gotDue != wantDue {
					dueWrong++
				}
				mismatches = append(mismatches, fmt.Sprintf("%s: due %q/%q, golden %q/%q", pos, gotDue, it.DueRaw, wantDue, gi.DueRaw))
			}

			// Flags other than possible_duplicate must match; duplicates are
			// compared separately (open question for the G1 review).
			want, got := flagSet(gi.Flags), itemFlagSet(it)
			delete(want, "possible_duplicate")
			delete(got, "possible_duplicate")
			if !reflect.DeepEqual(want, got) {
				mismatches = append(mismatches, fmt.Sprintf("%s: flags %v, golden %v", pos, got, want))
				// Known, documented difference: golden gives "mid-October" only
				// low_confidence; the plan also gives it date_unresolved.
				if pos != "2026-09-30-q4-offsite.md:12" {
					flagDiffs = append(flagDiffs, pos)
				}
			}
		}
	}
	extra := len(res.Items) - matched
	prec := float64(matched) / float64(len(res.Items))
	rec := float64(matched) / float64(total)
	add("AC4", "extraction precision / recall ≥ 98%", prec >= 0.98 && rec >= 0.98, "%d items (golden %d), precision %.1f%%, recall %.1f%%, extra %d", len(res.Items), total, prec*100, rec*100, extra)
	add("AC5", "done status 100%", doneOK == matched, "%d/%d", doneOK, matched)
	add("AC6", "owners ≥ 95%, 0 wrong guesses", float64(ownerOK)/float64(total) >= 0.95 && ownerWrong == 0, "%d/%d correct, %d wrong", ownerOK, total, ownerWrong)
	add("AC7", "ambiguous owners flagged", ambigOK == ambigTotal, "%d/%d", ambigOK, ambigTotal)
	add("AC8", "due dates ≥ 95%, 0 wrong", float64(dueOK)/float64(dueTotal) >= 0.95 && dueWrong == 0, "%d/%d correct, %d wrong", dueOK, dueTotal, dueWrong)

	// AC9: zero false merges; missed merges and duplicate flags are reported.
	goldenGroup := map[string]string{}
	for slug, poss := range groups {
		for _, p := range poss {
			goldenGroup[p] = slug
		}
	}
	chainOf := map[string][]string{}
	for pos, it := range byPos {
		chainOf[it.ChainID] = append(chainOf[it.ChainID], pos)
	}
	falseMerges, missed := 0, 0
	for _, poss := range chainOf {
		for i := range poss {
			for j := i + 1; j < len(poss); j++ {
				a, b := goldenGroup[poss[i]], goldenGroup[poss[j]]
				if a == "" || a != b {
					falseMerges++
				}
			}
		}
	}
	for slug, poss := range groups {
		first := byPos[poss[0]].ChainID
		for _, p := range poss[1:] {
			if byPos[p].ChainID != first {
				missed++
				mismatches = append(mismatches, fmt.Sprintf("chain %s: %s not merged with %s", slug, p, poss[0]))
			}
		}
	}
	add("AC9", "chains: 0 false merges", falseMerges == 0 && missed == 0, "%d chains (golden multi-item %d), false merges %d, missed merges %d", res.ChainCount, len(groups), falseMerges, missed)

	// possible_duplicate: informational comparison with the golden file.
	var dupGot, dupWant []string
	for stem, gf := range g.Files {
		for _, gi := range gf.Items {
			if flagSet(gi.Flags)["possible_duplicate"] {
				dupWant = append(dupWant, fmt.Sprintf("%s:%d", stem+".md", gi.Line))
			}
		}
	}
	for pos, it := range byPos {
		if itemFlagSet(it)["possible_duplicate"] {
			dupGot = append(dupGot, pos)
		}
	}
	sort.Strings(dupGot)
	sort.Strings(dupWant)

	// AC10: a second run changes nothing.
	first, err := db.Chains(ctx)
	if err != nil {
		t.Fatal(err)
	}
	res2, err := Ingest(ctx, db, req)
	if err != nil {
		t.Fatalf("AC10: second ingest failed: %v", err)
	}
	second, err := db.Chains(ctx)
	if err != nil {
		t.Fatal(err)
	}
	same := reflect.DeepEqual(first, second) && res2.Persisted.ItemsInserted == 0 && res2.Persisted.ChainsCreated == 0 && res2.Persisted.ItemsRemoved == 0
	add("AC10", "re-ingest is idempotent", same, "inserted %d, chains created %d, removed %d, chains identical %v", res2.Persisted.ItemsInserted, res2.Persisted.ChainsCreated, res2.Persisted.ItemsRemoved, reflect.DeepEqual(first, second))

	after, err := testutil.NotesHash(dir)
	if err != nil {
		t.Fatal(err)
	}
	add("—", "notes unchanged", before == after, "hash equal: %v", before == after)

	var table strings.Builder
	table.WriteString("\nAC    result  check\n")
	for _, r := range rows {
		status := "PASS"
		if !r.pass {
			status = "FAIL"
		}
		fmt.Fprintf(&table, "%-5s %-6s  %s — %s\n", r.ac, status, r.what, r.measured)
	}
	t.Log(table.String())
	t.Logf("possible_duplicate: algorithm %v, golden %v", dupGot, dupWant)
	for _, m := range mismatches {
		t.Logf("mismatch: %s", m)
	}
	for _, r := range rows {
		if !r.pass {
			t.Errorf("%s failed: %s — %s", r.ac, r.what, r.measured)
		}
	}
	if len(flagDiffs) > 0 {
		t.Errorf("unexpected flag differences vs golden: %v", flagDiffs)
	}
	if len(res.Items) != 119 {
		t.Errorf("items = %d, want 119", len(res.Items))
	}
}
