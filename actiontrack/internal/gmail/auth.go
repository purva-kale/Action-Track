package gmail

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/oauth2"
)

// Scope is the narrowest Google OAuth scope that allows creating drafts.
// Google offers no draft-only scope: gmail.compose also permits other
// compose-type actions. The restriction to drafts is therefore enforced by
// this tool's code (one POST to the drafts collection) and by the deny rules,
// not by the token.
const Scope = "https://www.googleapis.com/auth/gmail.compose"

const (
	defaultAuthURL  = "https://accounts.google.com/o/oauth2/v2/auth"
	defaultTokenURL = "https://oauth2.googleapis.com/token"
)

// Errors that tell the user which setup step is missing.
var (
	ErrNoCredentials = errors.New("no Gmail OAuth client file configured: set ACTIONTRACK_GMAIL_CREDENTIALS or pass --gmail-credentials (see the README, section \"Gmail drafts from the CLI\")")
	ErrNoToken       = errors.New("not signed in to Gmail yet: run `actiontrack gmail-auth` first")
)

// Credentials is the OAuth client from a Google Cloud "Desktop app" client
// file. Its fields are never printed or logged.
type Credentials struct {
	ClientID     string
	ClientSecret string
	AuthURL      string
	TokenURL     string
}

// CredentialsPath returns the client file path: the flag value, else the
// ACTIONTRACK_GMAIL_CREDENTIALS environment variable, else empty.
func CredentialsPath(flagValue string, getenv func(string) string) string {
	if strings.TrimSpace(flagValue) != "" {
		return flagValue
	}
	if getenv != nil {
		return strings.TrimSpace(getenv("ACTIONTRACK_GMAIL_CREDENTIALS"))
	}
	return ""
}

// TokenPath is where the token cache lives: next to the database.
func TokenPath(dbPath string) string {
	return filepath.Join(filepath.Dir(dbPath), "gmail-token.json")
}

type clientFile struct {
	Installed *clientEntry `json:"installed"`
	Web       *clientEntry `json:"web"`
}

type clientEntry struct {
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
	AuthURI      string `json:"auth_uri"`
	TokenURI     string `json:"token_uri"`
}

// LoadCredentials reads a Google client file. Errors never quote file content.
func LoadCredentials(path string) (Credentials, error) {
	if strings.TrimSpace(path) == "" {
		return Credentials{}, ErrNoCredentials
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return Credentials{}, fmt.Errorf("read Gmail OAuth client file: %w", errors.Unwrap(err))
	}
	var f clientFile
	if err := json.Unmarshal(data, &f); err != nil {
		return Credentials{}, errors.New("Gmail OAuth client file is not valid JSON")
	}
	e := f.Installed
	if e == nil {
		e = f.Web
	}
	if e == nil || e.ClientID == "" || e.ClientSecret == "" {
		return Credentials{}, errors.New("Gmail OAuth client file has no client id and secret; download the \"Desktop app\" client JSON from Google Cloud")
	}
	c := Credentials{ClientID: e.ClientID, ClientSecret: e.ClientSecret, AuthURL: e.AuthURI, TokenURL: e.TokenURI}
	if c.AuthURL == "" {
		c.AuthURL = defaultAuthURL
	}
	if c.TokenURL == "" {
		c.TokenURL = defaultTokenURL
	}
	return c, nil
}

func (c Credentials) config(redirect string) *oauth2.Config {
	return &oauth2.Config{
		ClientID:     c.ClientID,
		ClientSecret: c.ClientSecret,
		Endpoint:     oauth2.Endpoint{AuthURL: c.AuthURL, TokenURL: c.TokenURL},
		RedirectURL:  redirect,
		Scopes:       []string{Scope},
	}
}

// LoginOptions controls the browser login.
type LoginOptions struct {
	// Out receives the authorization URL for the user to open.
	Out io.Writer
	// Timeout bounds the wait for the browser; default 3 minutes.
	Timeout time.Duration
	// Visit, if set, is called with the authorization URL instead of waiting
	// for a person (used by tests).
	Visit func(authURL string)
}

// Login runs the OAuth loopback flow with PKCE: it listens on 127.0.0.1 on a
// random port, prints the URL, waits for the redirect and exchanges the code.
// The listener goroutine stops before Login returns, whatever the outcome.
func Login(ctx context.Context, c Credentials, opts LoginOptions) (*oauth2.Token, error) {
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = 3 * time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("listen for the login redirect: %w", err)
	}
	cfg := c.config("http://" + ln.Addr().String() + "/callback")

	stateBytes := make([]byte, 16)
	if _, err := rand.Read(stateBytes); err != nil {
		_ = ln.Close()
		return nil, fmt.Errorf("generate state: %w", err)
	}
	state := hex.EncodeToString(stateBytes)
	verifier := oauth2.GenerateVerifier()

	type result struct {
		code string
		err  error
	}
	resCh := make(chan result, 1)
	var once sync.Once
	deliver := func(r result) { once.Do(func() { resCh <- r }) }

	mux := http.NewServeMux()
	mux.HandleFunc("/callback", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch {
		case q.Get("state") != state:
			http.Error(w, "state mismatch", http.StatusBadRequest)
			deliver(result{err: errors.New("login redirect had the wrong state; try again")})
		case q.Get("error") != "":
			http.Error(w, "authorization was not granted", http.StatusBadRequest)
			deliver(result{err: errors.New("Gmail authorization was denied")})
		case q.Get("code") == "":
			http.Error(w, "missing code", http.StatusBadRequest)
			deliver(result{err: errors.New("login redirect had no authorization code")})
		default:
			_, _ = io.WriteString(w, "Authorization received. You can close this tab and return to the terminal.")
			deliver(result{code: q.Get("code")})
		}
	})
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}

	// Lifecycle: Login starts the server goroutine and always stops it with
	// Shutdown and waits for it to exit before returning.
	served := make(chan struct{})
	go func() {
		defer close(served)
		_ = srv.Serve(ln)
	}()
	defer func() {
		shutCtx, shutCancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer shutCancel()
		_ = srv.Shutdown(shutCtx)
		<-served
	}()

	authURL := cfg.AuthCodeURL(state, oauth2.AccessTypeOffline, oauth2.S256ChallengeOption(verifier))
	if opts.Out != nil {
		_, _ = fmt.Fprintf(opts.Out, "Open this URL in your browser to authorize draft creation:\n\n%s\n\nWaiting for the browser (up to %s)...\n", authURL, timeout)
	}
	if opts.Visit != nil {
		go opts.Visit(authURL)
	}

	var res result
	select {
	case res = <-resCh:
	case <-ctx.Done():
		return nil, fmt.Errorf("waiting for the Gmail login: %w", ctx.Err())
	}
	if res.err != nil {
		return nil, res.err
	}
	tok, err := cfg.Exchange(ctx, res.code, oauth2.VerifierOption(verifier))
	if err != nil {
		// The exchange error can quote the server response; keep it generic.
		return nil, errors.New("Gmail token exchange failed; check the OAuth client file and try `actiontrack gmail-auth` again")
	}
	return tok, nil
}

// SaveToken writes the token cache atomically with mode 0600, creating the
// directory with 0700 if needed.
func SaveToken(path string, tok *oauth2.Token) error {
	if tok == nil {
		return errors.New("no token to save")
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create token directory: %w", err)
	}
	data, err := json.Marshal(tok)
	if err != nil {
		return fmt.Errorf("encode token: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".gmail-token-*")
	if err != nil {
		return fmt.Errorf("create token file: %w", err)
	}
	tmpName := tmp.Name()
	cleanup := func() { _ = os.Remove(tmpName) }
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		cleanup()
		return fmt.Errorf("restrict token file: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		cleanup()
		return fmt.Errorf("write token file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return fmt.Errorf("close token file: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		cleanup()
		return fmt.Errorf("save token file: %w", err)
	}
	return nil
}

// LoadToken reads the token cache, returning ErrNoToken if it does not exist.
func LoadToken(path string) (*oauth2.Token, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNoToken
	}
	if err != nil {
		return nil, fmt.Errorf("read token file: %w", errors.Unwrap(err))
	}
	var tok oauth2.Token
	if err := json.Unmarshal(data, &tok); err != nil || (tok.AccessToken == "" && tok.RefreshToken == "") {
		return nil, errors.New("token file is unreadable; run `actiontrack gmail-auth` again")
	}
	return &tok, nil
}

// NewHTTPClient returns an HTTP client that authorizes requests with the saved
// token and refreshes it automatically, saving the refreshed token back.
func NewHTTPClient(ctx context.Context, c Credentials, tokenPath string) (*http.Client, error) {
	tok, err := LoadToken(tokenPath)
	if err != nil {
		return nil, err
	}
	src := &savingSource{
		src:  c.config("").TokenSource(ctx, tok),
		path: tokenPath,
		last: tok.AccessToken,
	}
	return oauth2.NewClient(ctx, src), nil
}

// savingSource persists a token whenever a refresh produces a new one.
type savingSource struct {
	mu   sync.Mutex
	src  oauth2.TokenSource
	path string
	last string
}

func (s *savingSource) Token() (*oauth2.Token, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tok, err := s.src.Token()
	if err != nil {
		return nil, errors.New("could not refresh the Gmail token; run `actiontrack gmail-auth` again")
	}
	if tok.AccessToken != s.last {
		if err := SaveToken(s.path, tok); err != nil {
			return nil, err
		}
		s.last = tok.AccessToken
	}
	return tok, nil
}
