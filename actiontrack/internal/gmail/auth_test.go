package gmail

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/oauth2"
)

const (
	testClientID     = "test-client-id.example"
	testClientSecret = "TEST-CLIENT-SECRET-VALUE"
)

type tokenReply struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token,omitempty"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int    `json:"expires_in"`
}

// fakeTokenServer answers token requests and records the form it received.
func fakeTokenServer(t *testing.T, reply tokenReply) (*httptest.Server, *url.Values, *atomic.Int32) {
	t.Helper()
	var form url.Values
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		_ = r.ParseForm()
		form = r.PostForm
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(reply)
	}))
	t.Cleanup(srv.Close)
	return srv, &form, &n
}

func writeClientFile(t *testing.T, dir, tokenURL string) string {
	t.Helper()
	type entry struct {
		ClientID     string `json:"client_id"`
		ClientSecret string `json:"client_secret"`
		AuthURI      string `json:"auth_uri"`
		TokenURI     string `json:"token_uri"`
	}
	b, err := json.Marshal(struct {
		Installed entry `json:"installed"`
	}{entry{testClientID, testClientSecret, "https://auth.example/authorize", tokenURL}})
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "client.json")
	if err := os.WriteFile(p, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestCredentialsPathPrecedence(t *testing.T) {
	env := func(k string) string {
		if k == "ACTIONTRACK_GMAIL_CREDENTIALS" {
			return " /from/env.json "
		}
		return ""
	}
	tests := []struct {
		name, flag string
		getenv     func(string) string
		want       string
	}{
		{"flag wins", "/from/flag.json", env, "/from/flag.json"},
		{"env used", "", env, "/from/env.json"},
		{"none", "", func(string) string { return "" }, ""},
		{"nil getenv", "", nil, ""},
	}
	for _, tt := range tests {
		if got := CredentialsPath(tt.flag, tt.getenv); got != tt.want {
			t.Errorf("%s: got %q, want %q", tt.name, got, tt.want)
		}
	}
}

func TestLoadCredentials(t *testing.T) {
	dir := t.TempDir()
	good := writeClientFile(t, dir, "https://token.example/token")
	c, err := LoadCredentials(good)
	if err != nil {
		t.Fatal(err)
	}
	if c.ClientID != testClientID || c.ClientSecret != testClientSecret || c.TokenURL != "https://token.example/token" {
		t.Errorf("unexpected credentials %+v", c)
	}

	if _, err := LoadCredentials(""); !errors.Is(err, ErrNoCredentials) {
		t.Errorf("empty path: err = %v, want ErrNoCredentials", err)
	}
	if !strings.Contains(ErrNoCredentials.Error(), "ACTIONTRACK_GMAIL_CREDENTIALS") || !strings.Contains(ErrNoCredentials.Error(), "--gmail-credentials") {
		t.Error("missing-credentials message must say how to configure them")
	}

	bad := filepath.Join(dir, "bad.json")
	_ = os.WriteFile(bad, []byte("not json "+testClientSecret), 0o600)
	_, err = LoadCredentials(bad)
	if err == nil || strings.Contains(err.Error(), testClientSecret) {
		t.Errorf("invalid JSON: err = %v (must be an error without content)", err)
	}

	empty := filepath.Join(dir, "empty.json")
	_ = os.WriteFile(empty, []byte(`{"installed":{}}`), 0o600)
	if _, err := LoadCredentials(empty); err == nil {
		t.Error("client file without id and secret must be rejected")
	}

	_, err = LoadCredentials(filepath.Join(dir, "missing.json"))
	if err == nil || strings.Contains(err.Error(), dir) {
		t.Errorf("missing file: err = %v (must not echo the path)", err)
	}
}

func TestLoginUsesPKCEAndReturnsToken(t *testing.T) {
	tokSrv, form, _ := fakeTokenServer(t, tokenReply{AccessToken: "access-1", RefreshToken: "refresh-1", TokenType: "Bearer", ExpiresIn: 3600})
	creds := Credentials{ClientID: testClientID, ClientSecret: testClientSecret, AuthURL: "https://auth.example/authorize", TokenURL: tokSrv.URL}

	var authURL atomic.Value
	var out bytes.Buffer
	tok, err := Login(context.Background(), creds, LoginOptions{
		Out:     &out,
		Timeout: 5 * time.Second,
		Visit: func(raw string) {
			authURL.Store(raw)
			u, _ := url.Parse(raw)
			q := u.Query()
			cb := q.Get("redirect_uri") + "?code=auth-code&state=" + url.QueryEscape(q.Get("state"))
			resp, err := http.Get(cb)
			if err == nil {
				_ = resp.Body.Close()
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if tok.AccessToken != "access-1" || tok.RefreshToken != "refresh-1" {
		t.Errorf("unexpected token %+v", tok)
	}

	raw, _ := authURL.Load().(string)
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	if q.Get("scope") != Scope {
		t.Errorf("scope = %q, want %q", q.Get("scope"), Scope)
	}
	if q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "" {
		t.Error("PKCE S256 challenge missing")
	}
	if q.Get("access_type") != "offline" {
		t.Error("offline access (refresh token) not requested")
	}
	if !strings.HasPrefix(q.Get("redirect_uri"), "http://127.0.0.1:") {
		t.Errorf("redirect_uri = %q, want a 127.0.0.1 loopback", q.Get("redirect_uri"))
	}
	verifier := form.Get("code_verifier")
	sum := sha256.Sum256([]byte(verifier))
	if verifier == "" || base64.RawURLEncoding.EncodeToString(sum[:]) != q.Get("code_challenge") {
		t.Error("token request verifier does not match the challenge")
	}
	if form.Get("code") != "auth-code" || form.Get("grant_type") != "authorization_code" {
		t.Errorf("token request form = %v", *form)
	}
	if !strings.Contains(out.String(), raw) {
		t.Error("the authorization URL was not printed")
	}
	if strings.Contains(out.String(), testClientSecret) {
		t.Error("output contains the client secret")
	}
}

func TestLoginRejectsWrongStateAndDenial(t *testing.T) {
	tokSrv, _, n := fakeTokenServer(t, tokenReply{AccessToken: "x", TokenType: "Bearer"})
	creds := Credentials{ClientID: testClientID, ClientSecret: testClientSecret, AuthURL: "https://auth.example/authorize", TokenURL: tokSrv.URL}
	for name, query := range map[string]func(state string) string{
		"wrong state": func(string) string { return "code=c&state=wrong" },
		"denied":      func(s string) string { return "error=access_denied&state=" + s },
		"no code":     func(s string) string { return "state=" + s },
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Login(context.Background(), creds, LoginOptions{
				Timeout: 5 * time.Second,
				Visit: func(raw string) {
					u, _ := url.Parse(raw)
					resp, err := http.Get(u.Query().Get("redirect_uri") + "?" + query(u.Query().Get("state")))
					if err == nil {
						_ = resp.Body.Close()
					}
				},
			})
			if err == nil {
				t.Error("want an error")
			}
		})
	}
	if n.Load() != 0 {
		t.Errorf("token endpoint called %d times for rejected redirects, want 0", n.Load())
	}
}

func TestLoginTimeoutStopsListener(t *testing.T) {
	creds := Credentials{ClientID: testClientID, ClientSecret: testClientSecret, AuthURL: "https://auth.example/authorize", TokenURL: "http://127.0.0.1:1/token"}
	var addr atomic.Value
	_, err := Login(context.Background(), creds, LoginOptions{
		Timeout: 100 * time.Millisecond,
		Visit: func(raw string) {
			u, _ := url.Parse(raw)
			ru, _ := url.Parse(u.Query().Get("redirect_uri"))
			addr.Store(ru.Host)
		},
	})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want a deadline error", err)
	}
	host, _ := addr.Load().(string)
	if host == "" {
		t.Fatal("redirect host not captured")
	}
	if c, err := net.DialTimeout("tcp", host, 300*time.Millisecond); err == nil {
		_ = c.Close()
		t.Error("listener still accepting after Login returned")
	}
}

func TestLoginHonoursCancel(t *testing.T) {
	creds := Credentials{ClientID: testClientID, ClientSecret: testClientSecret, AuthURL: "https://auth.example/authorize", TokenURL: "http://127.0.0.1:1/token"}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Login(ctx, creds, LoginOptions{Timeout: 5 * time.Second}); !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want context.Canceled", err)
	}
}

func TestSaveAndLoadTokenPermissions(t *testing.T) {
	base := t.TempDir()
	path := filepath.Join(base, "newdir", "gmail-token.json")
	tok := &oauth2.Token{AccessToken: "a", RefreshToken: "r", TokenType: "Bearer", Expiry: time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)}
	if err := SaveToken(path, tok); err != nil {
		t.Fatal(err)
	}
	di, err := os.Stat(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	if di.Mode().Perm() != 0o700 {
		t.Errorf("dir mode = %o, want 700", di.Mode().Perm())
	}
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("file mode = %o, want 600", fi.Mode().Perm())
	}
	got, err := LoadToken(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.AccessToken != "a" || got.RefreshToken != "r" {
		t.Errorf("round trip = %+v", got)
	}
	// Overwriting keeps the restrictive mode and leaves no temp files.
	if err := SaveToken(path, tok); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o600 {
		t.Errorf("mode after overwrite = %o", fi.Mode().Perm())
	}
	entries, _ := os.ReadDir(filepath.Dir(path))
	if len(entries) != 1 {
		t.Errorf("token dir has %d entries, want 1", len(entries))
	}
	if err := SaveToken(path, nil); err == nil {
		t.Error("nil token must be rejected")
	}
}

func TestLoadTokenErrors(t *testing.T) {
	dir := t.TempDir()
	if _, err := LoadToken(filepath.Join(dir, "none.json")); !errors.Is(err, ErrNoToken) {
		t.Errorf("missing: err = %v, want ErrNoToken", err)
	}
	if !strings.Contains(ErrNoToken.Error(), "gmail-auth") {
		t.Error("missing-token message must name the gmail-auth command")
	}
	bad := filepath.Join(dir, "bad.json")
	_ = os.WriteFile(bad, []byte("garbage"), 0o600)
	if _, err := LoadToken(bad); err == nil {
		t.Error("garbage token file must be an error")
	}
}

func TestNewHTTPClientRefreshesAndSavesToken(t *testing.T) {
	tokSrv, _, n := fakeTokenServer(t, tokenReply{AccessToken: "fresh-access", TokenType: "Bearer", ExpiresIn: 3600})
	creds := Credentials{ClientID: testClientID, ClientSecret: testClientSecret, AuthURL: "https://auth.example/authorize", TokenURL: tokSrv.URL}
	path := filepath.Join(t.TempDir(), "gmail-token.json")
	expired := &oauth2.Token{AccessToken: "old-access", RefreshToken: "keep-refresh", TokenType: "Bearer", Expiry: time.Now().Add(-time.Hour)}
	if err := SaveToken(path, expired); err != nil {
		t.Fatal(err)
	}

	var gotAuth atomic.Value
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth.Store(r.Header.Get("Authorization"))
	}))
	defer api.Close()

	hc, err := NewHTTPClient(context.Background(), creds, path)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := hc.Get(api.URL)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()

	if a, _ := gotAuth.Load().(string); a != "Bearer fresh-access" {
		t.Errorf("Authorization = %q, want the refreshed token", a)
	}
	if n.Load() != 1 {
		t.Errorf("token endpoint calls = %d, want 1", n.Load())
	}
	saved, err := LoadToken(path)
	if err != nil {
		t.Fatal(err)
	}
	if saved.AccessToken != "fresh-access" || saved.RefreshToken != "keep-refresh" {
		t.Errorf("saved token = %+v, want refreshed access and kept refresh token", saved)
	}
	if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o600 {
		t.Errorf("mode after refresh = %o", fi.Mode().Perm())
	}
}

func TestNewHTTPClientWithoutTokenSaysWhatToDo(t *testing.T) {
	_, err := NewHTTPClient(context.Background(), Credentials{}, filepath.Join(t.TempDir(), "none.json"))
	if !errors.Is(err, ErrNoToken) {
		t.Errorf("err = %v, want ErrNoToken", err)
	}
}

func TestTokenPathIsNextToDatabase(t *testing.T) {
	if got := TokenPath("/data/.actiontrack/actiontrack.db"); got != "/data/.actiontrack/gmail-token.json" {
		t.Errorf("TokenPath = %q", got)
	}
}
