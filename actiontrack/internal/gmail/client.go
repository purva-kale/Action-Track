// Package gmail creates Gmail drafts through the Gmail REST API. It can only
// create drafts: the one request it ever makes is a POST to the drafts
// collection. It has no code path that delivers, answers or relays mail, never
// retries (a retry could create a second draft) and never logs credentials,
// tokens or addresses.
package gmail

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/mail"
	"strings"
	"time"
)

// DefaultBaseURL is the production Gmail API host. Tests inject their own.
const DefaultBaseURL = "https://gmail.googleapis.com"

// draftsPath is the only API path this package calls.
const draftsPath = "/gmail/v1/users/me/drafts"

const maxResponseBytes = 1 << 20

// Message is the content of a draft. Only the recipient, subject and body are
// supported: no Cc, Bcc or From header is ever written.
type Message struct {
	To      string
	Subject string
	Body    string
}

// Client creates drafts. HTTP must carry the OAuth credentials (see
// NewHTTPClient); BaseURL defaults to DefaultBaseURL.
type Client struct {
	HTTP    *http.Client
	BaseURL string
}

// ErrNoDraftID is returned when Gmail answers successfully without a draft id,
// so a draft is never reported as created without proof.
var ErrNoDraftID = errors.New("gmail: response contained no draft id; the draft was not confirmed")

// CreateDraft creates one draft and returns its id. It makes exactly one
// request and does not retry on failure.
func (c *Client) CreateDraft(ctx context.Context, m Message) (string, error) {
	raw, err := buildRaw(m)
	if err != nil {
		return "", err
	}
	body, err := json.Marshal(struct {
		Message struct {
			Raw string `json:"raw"`
		} `json:"message"`
	}{Message: struct {
		Raw string `json:"raw"`
	}{Raw: raw}})
	if err != nil {
		return "", fmt.Errorf("gmail: encode draft: %w", err)
	}

	base := strings.TrimRight(c.BaseURL, "/")
	if base == "" {
		base = DefaultBaseURL
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+draftsPath, bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("gmail: build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	hc := c.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 30 * time.Second}
	}
	resp, err := hc.Do(req)
	if err != nil {
		// The URL error text can echo the request URL; keep only the cause.
		var ctxErr error
		switch {
		case errors.Is(err, context.Canceled):
			ctxErr = context.Canceled
		case errors.Is(err, context.DeadlineExceeded):
			ctxErr = context.DeadlineExceeded
		}
		if ctxErr != nil {
			return "", fmt.Errorf("gmail: create draft: %w", ctxErr)
		}
		return "", errors.New("gmail: create draft: request failed (network or authorization error); no draft was confirmed")
	}
	defer func() { _ = resp.Body.Close() }()

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return "", errors.New("gmail: create draft: could not read the response; no draft was confirmed")
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		// The response body is deliberately not included in the error.
		return "", fmt.Errorf("gmail: create draft failed: HTTP %d %s", resp.StatusCode, http.StatusText(resp.StatusCode))
	}
	var out struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return "", ErrNoDraftID
	}
	if strings.TrimSpace(out.ID) == "" {
		return "", ErrNoDraftID
	}
	return out.ID, nil
}

// buildRaw renders the message as RFC 2822 text, base64url encoded for the API.
func buildRaw(m Message) (string, error) {
	if strings.ContainsAny(m.To, "\r\n") || strings.ContainsAny(m.Subject, "\r\n") {
		return "", errors.New("gmail: recipient and subject must not contain line breaks")
	}
	addr, err := mail.ParseAddress(strings.TrimSpace(m.To))
	if err != nil {
		return "", errors.New("gmail: recipient is not a valid email address")
	}
	body := strings.ReplaceAll(strings.ReplaceAll(m.Body, "\r\n", "\n"), "\n", "\r\n")

	var b strings.Builder
	b.WriteString("To: " + addr.Address + "\r\n")
	b.WriteString("Subject: " + mime.QEncoding.Encode("utf-8", m.Subject) + "\r\n")
	b.WriteString("MIME-Version: 1.0\r\n")
	b.WriteString("Content-Type: text/plain; charset=UTF-8\r\n")
	b.WriteString("Content-Transfer-Encoding: 8bit\r\n")
	b.WriteString("\r\n")
	b.WriteString(body)
	return base64.URLEncoding.EncodeToString([]byte(b.String())), nil
}
