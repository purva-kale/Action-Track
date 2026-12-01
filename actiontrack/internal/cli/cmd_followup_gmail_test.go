package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/oauth2"

	"actiontrack/internal/gmail"
	"actiontrack/internal/store"
)

// gmFake is a Drafter that records what it was asked to create. No test in
// this file touches the network except through an httptest server.
type gmFake struct {
	ids   []string // ids returned in order; the last one repeats
	err   error
	calls []gmail.Message

	factoryCalls int
	credsPath    string
	tokenPath    string
}

func (g *gmFake) CreateDraft(_ context.Context, m gmail.Message) (string, error) {
	g.calls = append(g.calls, m)
	if g.err != nil {
		return "", g.err
	}
	if len(g.ids) == 0 {
		return "", nil
	}
	i := len(g.calls) - 1
	if i >= len(g.ids) {
		i = len(g.ids) - 1
	}
	return g.ids[i], nil
}

func (g *gmFake) factory() DrafterFactory {
	return func(_ context.Context, credsPath, tokenPath string) (Drafter, error) {
		g.factoryCalls++
		g.credsPath, g.tokenPath = credsPath, tokenPath
		return g, nil
	}
}

func (f fuFixture) runGmail(env Env, stdin string, args ...string) (code int, stdout, stderr string) {
	if stdin != "" {
		env.Stdin = strings.NewReader(stdin)
	}
	var out, errb bytes.Buffer
	full := append([]string{"--db", f.db, "--people", f.people, "--as-of", fuAsOf}, args...)
	code = Execute(full, &out, &errb, env)
	return code, out.String(), errb.String()
}

func gmEnv(g *gmFake) Env {
	e := fuEnv()
	e.NewDrafter = g.factory()
	return e
}

func (f fuFixture) drafts(t *testing.T, owner string) []store.DraftRecord {
	t.Helper()
	db, err := store.Open(context.Background(), f.db)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	recs, err := db.DraftsByOwner(context.Background(), owner)
	if err != nil {
		t.Fatal(err)
	}
	return recs
}

const gmOwner = "Karan Joshi"

func TestCreateDraftWithYesCreatesAndRecordsOnce(t *testing.T) {
	f := fuSetup(t)
	p := f.payload(t, gmOwner)
	g := &gmFake{ids: []string{"r-1"}}
	code, out, errs := f.runGmail(gmEnv(g), "", "followup", "--owner", gmOwner, "--create-draft", "--yes", "--gmail-credentials", "/some/client.json")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errs)
	}
	if !strings.Contains(out, "Draft created: r-1. Nothing was sent; review it in Gmail Drafts and send manually.") {
		t.Errorf("success line missing:\n%s", out)
	}
	if !strings.Contains(out, p.Subject) || !strings.Contains(out, p.Body) || !strings.Contains(out, p.Hash) {
		t.Error("the full email and hash must be printed")
	}
	if strings.Contains(out, "[y/N]") {
		t.Error("--yes must skip the prompt")
	}
	if len(g.calls) != 1 {
		t.Fatalf("CreateDraft calls = %d, want 1", len(g.calls))
	}
	if m := g.calls[0]; m.To != p.To || m.Subject != p.Subject || m.Body != p.Body {
		t.Errorf("draft content differs from the shown email: %+v", m)
	}
	if g.credsPath != "/some/client.json" {
		t.Errorf("credentials path = %q, want the flag value", g.credsPath)
	}
	if want := filepath.Join(filepath.Dir(f.db), "gmail-token.json"); g.tokenPath != want {
		t.Errorf("token path = %q, want %q", g.tokenPath, want)
	}
	recs := f.drafts(t, gmOwner)
	if len(recs) != 1 || recs[0].DraftID != "r-1" || recs[0].Hash != p.Hash {
		t.Errorf("records = %+v, want exactly r-1 for the payload hash", recs)
	}
}

func TestCreateDraftCredentialsFromEnvironment(t *testing.T) {
	f := fuSetup(t)
	g := &gmFake{ids: []string{"r-1"}}
	env := gmEnv(g)
	env.Getenv = func(k string) string {
		if k == "ACTIONTRACK_GMAIL_CREDENTIALS" {
			return "/env/client.json"
		}
		return ""
	}
	if code, _, errs := f.runGmail(env, "", "followup", "--owner", gmOwner, "--create-draft", "--yes"); code != 0 {
		t.Fatalf("exit %d: %s", code, errs)
	}
	if g.credsPath != "/env/client.json" {
		t.Errorf("credentials path = %q, want the environment value", g.credsPath)
	}
}

func TestCreateDraftPromptOnlyYesProceeds(t *testing.T) {
	for _, tc := range []struct {
		name, stdin string
		proceed     bool
	}{
		{"y", "y\n", true},
		{"yes uppercase", "YES\n", true},
		{"n", "n\n", false},
		{"enter", "\n", false},
		{"maybe", "maybe\n", false},
		{"yes please", "yes please\n", false},
		{"no input", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := fuSetup(t)
			g := &gmFake{ids: []string{"r-7"}}
			code, out, errs := f.runGmail(gmEnv(g), tc.stdin, "followup", "--owner", gmOwner, "--create-draft")
			if code != 0 {
				t.Fatalf("exit %d: %s", code, errs)
			}
			if !strings.Contains(out, "Create Gmail draft? [y/N]") {
				t.Error("the prompt was not shown")
			}
			if tc.proceed {
				if len(g.calls) != 1 || !strings.Contains(out, "Draft created: r-7") {
					t.Errorf("expected a created draft; calls=%d out=%s", len(g.calls), out)
				}
				return
			}
			if len(g.calls) != 0 || strings.Contains(out, "Draft created") {
				t.Errorf("declined prompt must create nothing; calls=%d", len(g.calls))
			}
			if !strings.Contains(out, "Aborted; no draft was created.") {
				t.Errorf("abort message missing:\n%s", out)
			}
			if recs := f.drafts(t, gmOwner); len(recs) != 0 {
				t.Errorf("records = %+v, want none", recs)
			}
		})
	}
}

func TestCreateDraftDuplicateRefusedWithoutForce(t *testing.T) {
	f := fuSetup(t)
	g := &gmFake{ids: []string{"r-1", "r-2"}}
	args := []string{"followup", "--owner", gmOwner, "--create-draft", "--yes"}
	if code, _, errs := f.runGmail(gmEnv(g), "", args...); code != 0 {
		t.Fatalf("first run exit %d: %s", code, errs)
	}
	code, out, errs := f.runGmail(gmEnv(g), "", args...)
	if code != 1 {
		t.Fatalf("duplicate exit = %d, want 1", code)
	}
	if !strings.Contains(errs, "refusing") || !strings.Contains(errs, "r-1") || !strings.Contains(errs, "--force") {
		t.Errorf("duplicate message = %q", errs)
	}
	if strings.Contains(out, "Draft created") || len(g.calls) != 1 {
		t.Errorf("a duplicate must create nothing; calls=%d", len(g.calls))
	}

	code, out, errs = f.runGmail(gmEnv(g), "", append(args, "--force")...)
	if code != 0 {
		t.Fatalf("--force exit %d: %s", code, errs)
	}
	if !strings.Contains(out, "Draft created: r-2") || len(g.calls) != 2 {
		t.Errorf("--force must create another draft; calls=%d out=%s", len(g.calls), out)
	}
	if recs := f.drafts(t, gmOwner); len(recs) != 1 || recs[0].DraftID != "r-2" {
		t.Errorf("records = %+v, want the record replaced by r-2", recs)
	}
}

func TestCreateDraftGmailErrorRecordsNothingAndIsNotRetried(t *testing.T) {
	f := fuSetup(t)
	g := &gmFake{err: errors.New("gmail: create draft failed: HTTP 403 Forbidden")}
	code, out, errs := f.runGmail(gmEnv(g), "", "followup", "--owner", gmOwner, "--create-draft", "--yes")
	if code != 1 {
		t.Fatalf("exit = %d, want 1", code)
	}
	if len(g.calls) != 1 {
		t.Errorf("CreateDraft calls = %d, want 1 (no retry)", len(g.calls))
	}
	if strings.Contains(out, "Draft created") {
		t.Error("success must not be claimed when Gmail failed")
	}
	if !strings.Contains(errs, "HTTP 403") || !strings.Contains(errs, "not retried") {
		t.Errorf("error = %q", errs)
	}
	if strings.Contains(errs, "@") {
		t.Errorf("error text must not contain an address: %q", errs)
	}
	if recs := f.drafts(t, gmOwner); len(recs) != 0 {
		t.Errorf("records = %+v, want none", recs)
	}
}

func TestCreateDraftWithoutIDIsNotSuccess(t *testing.T) {
	f := fuSetup(t)
	g := &gmFake{ids: []string{"  "}}
	code, out, errs := f.runGmail(gmEnv(g), "", "followup", "--owner", gmOwner, "--create-draft", "--yes")
	if code != 1 || strings.Contains(out, "Draft created") {
		t.Fatalf("exit %d, out %q", code, out)
	}
	if !strings.Contains(errs, "no draft id") {
		t.Errorf("error = %q", errs)
	}
	if recs := f.drafts(t, gmOwner); len(recs) != 0 {
		t.Errorf("records = %+v, want none", recs)
	}
}

func TestCreateDraftRefusalsStayInForce(t *testing.T) {
	f := fuSetup(t)
	for _, tc := range []struct {
		name, owner string
		code        int
		want        string
	}{
		{"ambiguous first name", "Priya", 1, "ambiguous"},
		{"owner without email", "Lena Fischer", 1, "no email"},
		{"unknown owner", "Nobody Atall", 1, "not in the people registry"},
		{"nothing open", "Zed Nobody", 0, "No open items"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := &gmFake{ids: []string{"r-1"}}
			code, out, errs := f.runGmail(gmEnv(g), "y\n", "followup", "--owner", tc.owner, "--create-draft")
			if code != tc.code {
				t.Fatalf("exit = %d, want %d (%s)", code, tc.code, errs)
			}
			if !strings.Contains(out+errs, tc.want) {
				t.Errorf("output %q / %q lacks %q", out, errs, tc.want)
			}
			if len(g.calls) != 0 {
				t.Errorf("a refused owner must create nothing; calls=%d", len(g.calls))
			}
		})
	}
	if recs := f.drafts(t, gmOwner); len(recs) != 0 {
		t.Errorf("records = %+v, want none", recs)
	}
}

func TestCreateDraftUsageErrors(t *testing.T) {
	f := fuSetup(t)
	for name, args := range map[string][]string{
		"with --json":               {"--create-draft", "--json"},
		"with --record-draft":       {"--create-draft", "--record-draft"},
		"--yes alone":               {"--yes"},
		"--gmail-credentials alone": {"--gmail-credentials", "/x.json"},
		"--force alone":             {"--force"},
	} {
		t.Run(name, func(t *testing.T) {
			g := &gmFake{ids: []string{"r-1"}}
			full := append([]string{"followup", "--owner", gmOwner}, args...)
			code, _, errs := f.runGmail(gmEnv(g), "", full...)
			if code != 2 {
				t.Errorf("exit = %d, want 2 (%s)", code, errs)
			}
			if len(g.calls) != 0 || g.factoryCalls != 0 {
				t.Error("a usage error must not reach Gmail")
			}
		})
	}
}

// Without --create-draft the command is unchanged: no Gmail setup is read.
func TestFollowupWithoutCreateDraftNeverTouchesGmail(t *testing.T) {
	f := fuSetup(t)
	g := &gmFake{ids: []string{"r-1"}}
	code, out, errs := f.runGmail(gmEnv(g), "", "followup", "--owner", gmOwner)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errs)
	}
	if g.factoryCalls != 0 || len(g.calls) != 0 {
		t.Error("the dry run must not build a Gmail client")
	}
	if !strings.Contains(out, "Hash: sha256:") {
		t.Errorf("dry run output changed:\n%s", out)
	}
}

func TestCreateDraftMissingSetupSaysWhatToDo(t *testing.T) {
	f := fuSetup(t)

	// No credentials configured (the real factory is used).
	code, out, errs := f.runGmail(fuEnv(), "y\n", "followup", "--owner", gmOwner, "--create-draft")
	if code != 1 {
		t.Fatalf("exit = %d, want 1", code)
	}
	if !strings.Contains(errs, "ACTIONTRACK_GMAIL_CREDENTIALS") || !strings.Contains(errs, "--gmail-credentials") {
		t.Errorf("error = %q", errs)
	}
	if strings.Contains(out, "[y/N]") || strings.Contains(out, "Draft created") {
		t.Error("the prompt must not appear before the setup is complete")
	}

	// Credentials present but not signed in: points at gmail-auth.
	creds := gmWriteClientFile(t, t.TempDir(), "http://127.0.0.1:1/token")
	code, _, errs = f.runGmail(fuEnv(), "y\n", "followup", "--owner", gmOwner, "--create-draft", "--gmail-credentials", creds)
	if code != 1 || !strings.Contains(errs, "gmail-auth") {
		t.Errorf("exit %d, error %q; want 1 and a pointer to gmail-auth", code, errs)
	}
	if strings.Contains(errs, gmSecret) || strings.Contains(errs, creds) {
		t.Errorf("error leaks the credentials or their path: %q", errs)
	}
	if recs := f.drafts(t, gmOwner); len(recs) != 0 {
		t.Errorf("records = %+v, want none", recs)
	}
}

// End to end through the real Gmail client against a fake HTTP server.
func TestCreateDraftThroughRealClientAgainstFakeServer(t *testing.T) {
	f := fuSetup(t)
	p := f.payload(t, gmOwner)
	var hits []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits = append(hits, r.Method+" "+r.URL.Path)
		_, _ = io.Copy(io.Discard, r.Body)
		_, _ = io.WriteString(w, `{"id":"srv-9"}`)
	}))
	defer srv.Close()

	env := fuEnv()
	env.NewDrafter = func(context.Context, string, string) (Drafter, error) {
		return &gmail.Client{HTTP: srv.Client(), BaseURL: srv.URL}, nil
	}
	code, out, errs := f.runGmail(env, "", "followup", "--owner", gmOwner, "--create-draft", "--yes")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errs)
	}
	if len(hits) != 1 || hits[0] != "POST /gmail/v1/users/me/drafts" {
		t.Errorf("requests = %v, want one POST to the drafts collection", hits)
	}
	if !strings.Contains(out, "Draft created: srv-9") {
		t.Errorf("output:\n%s", out)
	}
	if recs := f.drafts(t, gmOwner); len(recs) != 1 || recs[0].DraftID != "srv-9" || recs[0].Hash != p.Hash {
		t.Errorf("records = %+v", recs)
	}
}

const gmSecret = "fake-sec"

func gmWriteClientFile(t *testing.T, dir, tokenURL string) string {
	t.Helper()
	type entry struct {
		ClientID     string `json:"client_id"`
		ClientSecret string `json:"client_secret"`
		AuthURI      string `json:"auth_uri"`
		TokenURI     string `json:"token_uri"`
	}
	b, err := json.Marshal(struct {
		Installed entry `json:"installed"`
	}{entry{"cid.example", gmSecret, "https://auth.example/authorize", tokenURL}})
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "client.json")
	if err := os.WriteFile(p, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestGmailAuthSavesTokenWithRestrictivePermissions(t *testing.T) {
	f := fuSetup(t)
	creds := gmWriteClientFile(t, t.TempDir(), "http://127.0.0.1:1/token")
	var gotCreds gmail.Credentials
	env := fuEnv()
	env.Login = func(_ context.Context, c gmail.Credentials, out io.Writer) (*oauth2.Token, error) {
		gotCreds = c
		_, _ = io.WriteString(out, "Open this URL: https://auth.example/authorize?x=1\n")
		return &oauth2.Token{AccessToken: "acc-tok", RefreshToken: "ref-tok", TokenType: "Bearer", Expiry: time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)}, nil
	}
	code, out, errs := f.runGmail(env, "", "gmail-auth", "--gmail-credentials", creds)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errs)
	}
	if gotCreds.ClientID != "cid.example" {
		t.Errorf("login got credentials %+v", gotCreds)
	}
	tokenPath := filepath.Join(filepath.Dir(f.db), "gmail-token.json")
	fi, err := os.Stat(tokenPath)
	if err != nil {
		t.Fatalf("token file missing: %v", err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("token mode = %o, want 600", fi.Mode().Perm())
	}
	saved, err := gmail.LoadToken(tokenPath)
	if err != nil || saved.AccessToken != "acc-tok" || saved.RefreshToken != "ref-tok" {
		t.Errorf("saved token = %+v, %v", saved, err)
	}
	if !strings.Contains(out, "Gmail authorization saved") {
		t.Errorf("output:\n%s", out)
	}
	for _, secret := range []string{"acc-tok", "ref-tok", gmSecret} {
		if strings.Contains(out+errs, secret) {
			t.Errorf("output leaks %q", secret)
		}
	}
}

func TestGmailAuthErrors(t *testing.T) {
	f := fuSetup(t)
	tokenPath := filepath.Join(filepath.Dir(f.db), "gmail-token.json")

	t.Run("no credentials configured", func(t *testing.T) {
		code, _, errs := f.runGmail(fuEnv(), "", "gmail-auth")
		if code != 1 || !strings.Contains(errs, "ACTIONTRACK_GMAIL_CREDENTIALS") {
			t.Errorf("exit %d, error %q", code, errs)
		}
	})
	t.Run("credentials from environment", func(t *testing.T) {
		creds := gmWriteClientFile(t, t.TempDir(), "http://127.0.0.1:1/token")
		env := fuEnv()
		env.Getenv = func(k string) string {
			if k == "ACTIONTRACK_GMAIL_CREDENTIALS" {
				return creds
			}
			return ""
		}
		env.Login = func(context.Context, gmail.Credentials, io.Writer) (*oauth2.Token, error) {
			return &oauth2.Token{AccessToken: "acc-tok", TokenType: "Bearer"}, nil
		}
		if code, _, errs := f.runGmail(env, "", "gmail-auth"); code != 0 {
			t.Errorf("exit %d: %s", code, errs)
		}
		_ = os.Remove(tokenPath)
	})
	t.Run("login fails", func(t *testing.T) {
		creds := gmWriteClientFile(t, t.TempDir(), "http://127.0.0.1:1/token")
		env := fuEnv()
		env.Login = func(context.Context, gmail.Credentials, io.Writer) (*oauth2.Token, error) {
			return nil, errors.New("Gmail authorization was denied")
		}
		code, _, errs := f.runGmail(env, "", "gmail-auth", "--gmail-credentials", creds)
		if code != 1 || !strings.Contains(errs, "denied") {
			t.Errorf("exit %d, error %q", code, errs)
		}
		if _, err := os.Stat(tokenPath); err == nil {
			t.Error("a failed login must not leave a token file")
		}
	})
	t.Run("extra argument is a usage error", func(t *testing.T) {
		if code, _, _ := f.runGmail(fuEnv(), "", "gmail-auth", "extra"); code != 2 {
			t.Errorf("exit = %d, want 2", code)
		}
	})
}
