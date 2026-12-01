package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"actiontrack/internal/app"
	"actiontrack/internal/model"
	"actiontrack/internal/people"
	"actiontrack/internal/store"
	"actiontrack/internal/testutil"

	"gopkg.in/yaml.v3"
)

const fuAsOf = "2026-10-15"

type fuGolden struct {
	People []string `json:"people"`
	Chains map[string]struct {
		Owner  string `json:"owner"`
		Status string `json:"status"`
		Due    string `json:"due"`
	} `json:"chains"`
	Files map[string]struct {
		Items []struct {
			Owners []string `json:"owners"`
			Status string   `json:"status"`
			Due    string   `json:"due"`
			Chain  string   `json:"chain"`
		} `json:"items"`
	} `json:"files"`
}

func fuLoadGolden(t *testing.T) fuGolden {
	t.Helper()
	raw, err := os.ReadFile("../../testdata/golden/items.json")
	if err != nil {
		t.Fatal(err)
	}
	var g fuGolden
	if err := json.Unmarshal(raw, &g); err != nil {
		t.Fatal(err)
	}
	return g
}

// fuEnv is a CLI environment with no variables set and a fixed clock.
func fuEnv() Env {
	return Env{
		Now:    func() time.Time { return time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC) },
		Getenv: func(string) string { return "" },
	}
}

type fuFixture struct {
	db, people string
}

// fuSetup ingests a temp copy of the sample notes into a temp database and
// writes a registry with example.com addresses. Lena Fischer has no email and
// "Zed Nobody" has no open items.
func fuSetup(t *testing.T) fuFixture {
	t.Helper()
	g := fuLoadGolden(t)
	dir := t.TempDir()
	reg := &people.Registry{}
	reg.Seed(g.People)
	for i := range reg.People {
		if reg.People[i].Name == "Lena Fischer" {
			continue
		}
		slug := strings.ToLower(strings.ReplaceAll(reg.People[i].Name, " ", "."))
		reg.People[i].Email = slug + "@example.com"
	}
	reg.People = append(reg.People, people.Person{Name: "Zed Nobody", Email: "zed.nobody@example.com"})
	peoplePath := filepath.Join(dir, "people.yaml")
	raw, err := yaml.Marshal(struct {
		People []people.Person `yaml:"people"`
	}{reg.People})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(peoplePath, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	loaded, err := people.LoadRegistry(peoplePath)
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	dbPath := filepath.Join(dir, "actiontrack.db")
	db, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	notes := testutil.TempFixtureDir(t)
	if _, err := app.Ingest(ctx, db, app.IngestRequest{NotesDir: notes, Registry: loaded}); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	return fuFixture{db: dbPath, people: peoplePath}
}

func (f fuFixture) run(args ...string) (code int, stdout, stderr string) {
	var out, errb bytes.Buffer
	full := append([]string{"--db", f.db, "--people", f.people, "--as-of", fuAsOf}, args...)
	code = Execute(full, &out, &errb, fuEnv())
	return code, out.String(), errb.String()
}

func (f fuFixture) payload(t *testing.T, owner string) (p struct {
	Owner   string   `json:"owner"`
	To      string   `json:"to"`
	Subject string   `json:"subject"`
	Body    string   `json:"body"`
	ItemIDs []string `json:"item_ids"`
	Hash    string   `json:"hash"`
	AsOf    string   `json:"as_of"`
}) {
	t.Helper()
	code, out, errs := f.run("followup", "--owner", owner, "--json")
	if code != 0 {
		t.Fatalf("followup --json exit %d: %s", code, errs)
	}
	if err := json.Unmarshal([]byte(out), &p); err != nil {
		t.Fatalf("payload is not JSON: %v\n%s", err, out)
	}
	return p
}

func TestFollowupKaranMatchesGolden(t *testing.T) {
	f := fuSetup(t)
	g := fuLoadGolden(t)
	asOf, err := model.ParseDate(fuAsOf)
	if err != nil {
		t.Fatal(err)
	}
	overdue := func(due string) bool {
		d, err := model.ParseDate(due)
		return err == nil && d.Before(asOf)
	}
	wantOpen, wantOverdue := 0, 0
	// The golden "chains" map covers only the linked chains; every golden item
	// without a chain name is its own single-item chain.
	for _, c := range g.Chains {
		if c.Owner == "Karan Joshi" && c.Status == "open" {
			wantOpen++
			if c.Due != "" && overdue(c.Due) {
				wantOverdue++
			}
		}
	}
	for _, file := range g.Files {
		for _, it := range file.Items {
			if it.Chain != "" || it.Status != "open" {
				continue
			}
			for _, o := range it.Owners {
				if o == "Karan Joshi" {
					wantOpen++
					if it.Due != "" && overdue(it.Due) {
						wantOverdue++
					}
				}
			}
		}
	}
	if wantOpen == 0 {
		t.Fatal("golden has no open Karan Joshi chain; test is meaningless")
	}
	p := f.payload(t, "Karan Joshi")
	if len(p.ItemIDs) != wantOpen {
		t.Errorf("item_ids = %d, golden open chains for Karan = %d", len(p.ItemIDs), wantOpen)
	}
	if p.To != "karan.joshi@example.com" || p.AsOf != fuAsOf || !strings.HasPrefix(p.Hash, "sha256:") {
		t.Errorf("unexpected payload header: to=%q as_of=%q hash=%q", p.To, p.AsOf, p.Hash)
	}
	hasOverdue := strings.Contains(p.Body, "OVERDUE (")
	if hasOverdue != (wantOverdue > 0) {
		t.Errorf("OVERDUE section present = %v, golden overdue chains with due = %d", hasOverdue, wantOverdue)
	}
	if !strings.Contains(p.Body, ".md:") {
		t.Errorf("body has no source file:line reference:\n%s", p.Body)
	}
}

func TestFollowupDeterministicAndShortOwnerForms(t *testing.T) {
	f := fuSetup(t)
	a := f.payload(t, "Karan Joshi")
	b := f.payload(t, "karan") // unique first name
	if a.Hash != b.Hash || a.Body != b.Body {
		t.Errorf("same owner gave different payloads: %s vs %s", a.Hash, b.Hash)
	}
}

func TestFollowupHashChangesAfterCompletion(t *testing.T) {
	f := fuSetup(t)
	before := f.payload(t, "Karan Joshi")
	if len(before.ItemIDs) == 0 {
		t.Fatal("no open items to complete")
	}
	ctx := context.Background()
	db, err := store.Open(ctx, f.db)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.MarkComplete(ctx, before.ItemIDs[0], time.Date(2026, 10, 15, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	after := f.payload(t, "Karan Joshi")
	if after.Hash == before.Hash {
		t.Error("hash did not change after completing an item")
	}
	if len(after.ItemIDs) != len(before.ItemIDs)-1 {
		t.Errorf("item_ids %d -> %d, want one fewer", len(before.ItemIDs), len(after.ItemIDs))
	}
}

func TestFollowupRefusals(t *testing.T) {
	f := fuSetup(t)
	tests := []struct {
		name       string
		args       []string
		wantCode   int
		wantStderr []string
	}{
		{"ambiguous first name", []string{"followup", "--owner", "Priya", "--json"}, 1, []string{"ambiguous", "Priya Nair", "Priya Shah"}},
		{"unknown owner", []string{"followup", "--owner", "Nobody Here"}, 1, []string{"not in the people registry"}},
		{"owner without email", []string{"followup", "--owner", "Lena Fischer", "--json"}, 1, []string{"Lena Fischer", "no email"}},
		{"missing owner flag", []string{"followup"}, 2, []string{"--owner is required"}},
		{"hash flag without record-draft", []string{"followup", "--owner", "Karan Joshi", "--hash", "sha256:x"}, 2, []string{"--record-draft"}},
		{"record-draft without draft id", []string{"followup", "--owner", "Karan Joshi", "--record-draft", "--hash", "sha256:abc"}, 2, []string{"--draft-id"}},
		{"record-draft with bad hash", []string{"followup", "--owner", "Karan Joshi", "--record-draft", "--hash", "abc", "--draft-id", "r-1"}, 2, []string{"--hash"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, out, errs := f.run(tt.args...)
			if code != tt.wantCode {
				t.Fatalf("exit = %d, want %d (stderr %q)", code, tt.wantCode, errs)
			}
			if strings.Contains(out, "Subject:") || strings.Contains(out, `"hash"`) {
				t.Errorf("a payload was printed on refusal: %q", out)
			}
			for _, w := range tt.wantStderr {
				if !strings.Contains(errs, w) {
					t.Errorf("stderr %q does not contain %q", errs, w)
				}
			}
			if strings.Contains(errs, "@") {
				t.Errorf("error output leaks an email address: %q", errs)
			}
		})
	}
}

func TestFollowupNoOpenItemsIsMessageOnly(t *testing.T) {
	f := fuSetup(t)
	code, out, errs := f.run("followup", "--owner", "Zed Nobody", "--json")
	if code != 0 {
		t.Fatalf("exit = %d: %s", code, errs)
	}
	if !strings.Contains(out, "No open items for Zed Nobody") {
		t.Errorf("missing message: %q", out)
	}
	if strings.Contains(out, "{") || strings.Contains(out, "Subject:") {
		t.Errorf("a payload was printed: %q", out)
	}
}

func TestFollowupDryRunPrintsEmailAndRecordsNothing(t *testing.T) {
	f := fuSetup(t)
	code, out, errs := f.run("followup", "--owner", "Karan Joshi")
	if code != 0 {
		t.Fatalf("exit = %d: %s", code, errs)
	}
	for _, want := range []string{"To: karan.joshi@example.com", "Subject:", "Dry run: nothing was sent or drafted"} {
		if !strings.Contains(out, want) {
			t.Errorf("dry run output missing %q:\n%s", want, out)
		}
	}
	db, err := store.Open(context.Background(), f.db)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	recs, err := db.DraftsByOwner(context.Background(), "Karan Joshi")
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 0 {
		t.Errorf("dry run recorded %d drafts", len(recs))
	}
}

func TestFollowupRecordDraftIsIdempotent(t *testing.T) {
	f := fuSetup(t)
	p := f.payload(t, "Karan Joshi")
	rec := []string{"followup", "--owner", "Karan Joshi", "--record-draft", "--hash", p.Hash}

	code, out, errs := f.run(append(rec, "--draft-id", "r-1")...)
	if code != 0 || !strings.Contains(out, "Draft r-1 recorded for Karan Joshi") {
		t.Fatalf("first record: exit %d, out %q, err %q", code, out, errs)
	}
	code, out, errs = f.run(append(rec, "--draft-id", "r-2")...)
	if code != 0 || !strings.Contains(out, "already recorded as r-1") {
		t.Fatalf("duplicate: exit %d, out %q, err %q", code, out, errs)
	}
	code, out, errs = f.run(append(rec, "--draft-id", "r-3", "--force")...)
	if code != 0 || !strings.Contains(out, "Draft r-3 recorded") {
		t.Fatalf("force: exit %d, out %q, err %q", code, out, errs)
	}

	db, err := store.Open(context.Background(), f.db)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	recs, err := db.DraftsByOwner(context.Background(), "Karan Joshi")
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 1 || recs[0].DraftID != "r-3" {
		t.Errorf("records = %+v, want one record r-3", recs)
	}
}

// Spec change (user decision): the command may call the internal/gmail
// package to create drafts, but it holds no HTTP, OAuth or send-capable code
// of its own: scan its source.
func TestFollowupSourceHasNoSendOrRawMailServiceCode(t *testing.T) {
	src, err := os.ReadFile("cmd_followup.go")
	if err != nil {
		t.Fatal(err)
	}
	lower := strings.ToLower(string(src))
	for _, banned := range []string{
		"send_message", "create_draft", "update_draft", "net/http", "net/smtp", "oauth",
		"googleapis", "users.messages", "messages/send", "/send", "forward", "reply", "smtp",
	} {
		if strings.Contains(lower, banned) {
			t.Errorf("cmd_followup.go contains %q", banned)
		}
	}
}
