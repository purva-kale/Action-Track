package gmail

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/http/httptest"
	"net/mail"
	"os"
	"strings"
	"sync/atomic"
	"testing"
)

type seenRequest struct {
	method, path, contentType string
	raw                       string
}

// fakeGmail records requests and answers with the given status and body.
func fakeGmail(t *testing.T, status int, respBody string) (*httptest.Server, *[]seenRequest, *atomic.Int32) {
	t.Helper()
	var seen []seenRequest
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		b, _ := io.ReadAll(r.Body)
		var in struct {
			Message struct {
				Raw string `json:"raw"`
			} `json:"message"`
		}
		_ = json.Unmarshal(b, &in)
		seen = append(seen, seenRequest{r.Method, r.URL.Path, r.Header.Get("Content-Type"), in.Message.Raw})
		w.WriteHeader(status)
		_, _ = io.WriteString(w, respBody)
	}))
	t.Cleanup(srv.Close)
	return srv, &seen, &n
}

func parseRaw(t *testing.T, raw string) (*mail.Message, string) {
	t.Helper()
	dec, err := base64.URLEncoding.DecodeString(raw)
	if err != nil {
		t.Fatalf("raw is not base64url: %v", err)
	}
	msg, err := mail.ReadMessage(strings.NewReader(string(dec)))
	if err != nil {
		t.Fatalf("raw is not RFC 2822: %v", err)
	}
	body, _ := io.ReadAll(msg.Body)
	return msg, string(body)
}

func TestCreateDraftRequestShape(t *testing.T) {
	srv, seen, n := fakeGmail(t, 200, `{"id":"r-42","message":{"id":"m1"}}`)
	c := &Client{HTTP: srv.Client(), BaseURL: srv.URL}

	id, err := c.CreateDraft(context.Background(), Message{
		To:      "karan.joshi@example.com",
		Subject: "Follow-up: 3 open items",
		Body:    "Hi Karan,\n\n- item one\n",
	})
	if err != nil {
		t.Fatal(err)
	}
	if id != "r-42" {
		t.Errorf("id = %q, want r-42", id)
	}
	if n.Load() != 1 || len(*seen) != 1 {
		t.Fatalf("requests = %d, want exactly 1", n.Load())
	}
	r := (*seen)[0]
	if r.method != http.MethodPost || r.path != "/gmail/v1/users/me/drafts" {
		t.Errorf("request = %s %s, want POST /gmail/v1/users/me/drafts", r.method, r.path)
	}
	if r.contentType != "application/json" {
		t.Errorf("content type = %q", r.contentType)
	}
	msg, body := parseRaw(t, r.raw)
	if got := msg.Header.Get("To"); got != "karan.joshi@example.com" {
		t.Errorf("To = %q", got)
	}
	if got := msg.Header.Get("Subject"); got != "Follow-up: 3 open items" {
		t.Errorf("Subject = %q", got)
	}
	if got := msg.Header.Get("Content-Type"); got != "text/plain; charset=UTF-8" {
		t.Errorf("Content-Type = %q", got)
	}
	if msg.Header.Get("MIME-Version") != "1.0" {
		t.Error("MIME-Version missing")
	}
	for _, h := range []string{"Cc", "Bcc", "From", "Reply-To"} {
		if msg.Header.Get(h) != "" {
			t.Errorf("header %s must not be set", h)
		}
	}
	if body != "Hi Karan,\r\n\r\n- item one\r\n" {
		t.Errorf("body = %q", body)
	}
}

func TestCreateDraftEncodesNonASCIISubject(t *testing.T) {
	srv, seen, _ := fakeGmail(t, 200, `{"id":"r-1"}`)
	c := &Client{HTTP: srv.Client(), BaseURL: srv.URL}
	subject := "Suivi — réunion"
	if _, err := c.CreateDraft(context.Background(), Message{To: "a@example.com", Subject: subject, Body: "x"}); err != nil {
		t.Fatal(err)
	}
	msg, _ := parseRaw(t, (*seen)[0].raw)
	hdr := msg.Header.Get("Subject")
	if !strings.HasPrefix(hdr, "=?utf-8?") {
		t.Errorf("subject header %q is not RFC 2047 encoded", hdr)
	}
	dec, err := new(mime.WordDecoder).DecodeHeader(hdr)
	if err != nil || dec != subject {
		t.Errorf("decoded subject = %q, %v", dec, err)
	}
}

func TestCreateDraftRejectsBadInputWithoutAnyRequest(t *testing.T) {
	srv, _, n := fakeGmail(t, 200, `{"id":"r-1"}`)
	c := &Client{HTTP: srv.Client(), BaseURL: srv.URL}
	tests := []struct {
		name string
		m    Message
	}{
		{"line break in recipient", Message{To: "a@example.com\r\nBcc: b@example.com", Subject: "s", Body: "b"}},
		{"line feed in recipient", Message{To: "a@example.com\nBcc: b@example.com", Subject: "s", Body: "b"}},
		{"line break in subject", Message{To: "a@example.com", Subject: "s\r\nBcc: b@example.com", Body: "b"}},
		{"empty recipient", Message{To: "", Subject: "s", Body: "b"}},
		{"not an address", Message{To: "not an address", Subject: "s", Body: "b"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if id, err := c.CreateDraft(context.Background(), tt.m); err == nil || id != "" {
				t.Errorf("got id %q, err %v; want an error", id, err)
			}
		})
	}
	if n.Load() != 0 {
		t.Errorf("%d requests were made for invalid input, want 0", n.Load())
	}
}

func TestCreateDraftNon2xxIsAnErrorAndNotRetried(t *testing.T) {
	const leakMarker = "TOP-RESPONSE-TEXT"
	srv, _, n := fakeGmail(t, 403, `{"error":"`+leakMarker+`"}`)
	c := &Client{HTTP: srv.Client(), BaseURL: srv.URL}
	id, err := c.CreateDraft(context.Background(), Message{To: "a@example.com", Subject: "s", Body: "b"})
	if err == nil || id != "" {
		t.Fatalf("got id %q, err %v; want an error", id, err)
	}
	if !strings.Contains(err.Error(), "HTTP 403") {
		t.Errorf("error %q does not name the status", err)
	}
	if strings.Contains(err.Error(), leakMarker) || strings.Contains(err.Error(), "a@example.com") {
		t.Errorf("error leaks response or address: %q", err)
	}
	if n.Load() != 1 {
		t.Errorf("requests = %d, want 1 (no retry)", n.Load())
	}
}

func TestCreateDraftWithoutIDIsNotSuccess(t *testing.T) {
	for _, resp := range []string{`{}`, `{"id":""}`, `{"id":"  "}`, `not json`, ``} {
		srv, _, _ := fakeGmail(t, 200, resp)
		c := &Client{HTTP: srv.Client(), BaseURL: srv.URL}
		id, err := c.CreateDraft(context.Background(), Message{To: "a@example.com", Subject: "s", Body: "b"})
		if !errors.Is(err, ErrNoDraftID) || id != "" {
			t.Errorf("response %q: id %q, err %v; want ErrNoDraftID", resp, id, err)
		}
	}
}

func TestCreateDraftNetworkErrorDoesNotEchoURL(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close()
	c := &Client{BaseURL: url}
	_, err := c.CreateDraft(context.Background(), Message{To: "a@example.com", Subject: "s", Body: "b"})
	if err == nil {
		t.Fatal("want an error")
	}
	if strings.Contains(err.Error(), "127.0.0.1") {
		t.Errorf("error echoes the URL: %q", err)
	}
}

func TestCreateDraftHonoursContext(t *testing.T) {
	srv, _, _ := fakeGmail(t, 200, `{"id":"r-1"}`)
	c := &Client{HTTP: srv.Client(), BaseURL: srv.URL}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.CreateDraft(ctx, Message{To: "a@example.com", Subject: "s", Body: "b"}); !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want context.Canceled", err)
	}
}

// The package must only ever create drafts: scan its production source.
func TestPackageSourceIsDraftOnly(t *testing.T) {
	banned := []string{"messages/send", "messages.send", "/send", "reply", "forward", "smtp", "http.MethodGet", "http.MethodPut", "http.MethodPatch", "http.MethodDelete"}
	for _, f := range []string{"client.go", "auth.go"} {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		src := strings.ToLower(string(b))
		for _, w := range banned {
			if strings.Contains(src, strings.ToLower(w)) {
				t.Errorf("%s contains %q", f, w)
			}
		}
	}
	b, _ := os.ReadFile("client.go")
	src := string(b)
	if n := strings.Count(src, "http.Method"); n != 1 || !strings.Contains(src, "http.MethodPost") {
		t.Errorf("client.go uses %d http.Method constants; want exactly one, MethodPost", n)
	}
	if n := strings.Count(src, "/gmail/v1/"); n != 1 || !strings.Contains(src, `"/gmail/v1/users/me/drafts"`) {
		t.Errorf("client.go must reference only the drafts path, found %d /gmail/v1/ occurrences", n)
	}
	auth, _ := os.ReadFile("auth.go")
	if strings.Contains(string(auth), "/gmail/v1/") {
		t.Error("auth.go must not call the Gmail API")
	}
}
