package email

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/mail"
	"strings"

	"actiontrack/internal/model"
)

// Owner is the recipient of a follow-up email.
type Owner struct {
	Name  string
	Email string
}

// ErrNoEmail means the owner has no usable registry email, so no draft can be
// made. Use errors.As to read the owner's name.
type ErrNoEmail struct{ Owner string }

func (e *ErrNoEmail) Error() string {
	return fmt.Sprintf("owner %q has no email address in the people registry", e.Owner)
}

// ErrNothingOpen means the owner has no open items, so no email is built.
var ErrNothingOpen = errors.New("no open items for owner")

// Payload is the CLI-to-skill contract (arch §6). There is deliberately no CC,
// signature or sender field (FR-9.7).
type Payload struct {
	Owner   string   `json:"owner"`
	To      string   `json:"to"`
	Subject string   `json:"subject"`
	Body    string   `json:"body"`
	ItemIDs []string `json:"item_ids"`
	Hash    string   `json:"hash"`
	AsOf    string   `json:"as_of"`
}

// JSON renders the payload as indented JSON.
func (p Payload) JSON() ([]byte, error) {
	b, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("encode payload: %w", err)
	}
	return b, nil
}

// Build selects, orders and renders the follow-up for owner. It refuses an
// owner without a valid email and returns ErrNothingOpen when nothing is open.
// Identical input and asOf always give an identical body and hash.
func Build(owner Owner, chains []ChainView, asOf model.Date) (Payload, error) {
	if _, err := mail.ParseAddress(owner.Email); err != nil || strings.TrimSpace(owner.Email) == "" {
		return Payload{}, &ErrNoEmail{Owner: owner.Name}
	}
	items := Select(chains, owner.Name)
	if len(items) == 0 {
		return Payload{}, ErrNothingOpen
	}
	Order(items, asOf)

	var overdue, open []ChainView
	ids := make([]string, 0, len(items))
	for _, c := range items {
		ids = append(ids, c.ID)
		if c.Overdue(asOf) {
			overdue = append(overdue, c)
		} else {
			open = append(open, c)
		}
	}
	subject := Subject(len(items), len(overdue), asOf)
	body := renderBody(owner.Name, overdue, open, asOf)
	return Payload{
		Owner:   owner.Name,
		To:      owner.Email,
		Subject: subject,
		Body:    body,
		ItemIDs: ids,
		Hash:    Hash(owner.Email, subject, body),
		AsOf:    asOf.String(),
	}, nil
}

// Subject builds the subject line with counts and the as-of date.
func Subject(total, overdue int, asOf model.Date) string {
	noun := "action items"
	if total == 1 {
		noun = "action item"
	}
	return fmt.Sprintf("Follow-up: %d open %s (%d overdue) — as of %s", total, noun, overdue, asOf)
}

// Hash is the dedup hash over to+subject+body, with a separator so fields
// cannot run together.
func Hash(to, subject, body string) string {
	sum := sha256.Sum256([]byte(to + "\x00" + subject + "\x00" + body))
	return "sha256:" + hex.EncodeToString(sum[:])
}

func renderBody(name string, overdue, open []ChainView, asOf model.Date) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Hi %s,\n\nHere are your open action items as of %s.\n", firstName(name), asOf)
	if len(overdue) > 0 {
		fmt.Fprintf(&b, "\nOVERDUE (%d)\n", len(overdue))
		for _, c := range overdue {
			b.WriteString(line(c))
		}
	}
	if len(open) > 0 {
		fmt.Fprintf(&b, "\nOPEN (%d)\n", len(open))
		for _, c := range open {
			b.WriteString(line(c))
		}
	}
	return b.String()
}

func line(c ChainView) string {
	return fmt.Sprintf("- %s — %s — open — %s, %s, %s:%d\n",
		oneLine(c.Text), dueText(c), oneLine(c.MeetingTitle), meetingDate(c.MeetingDate), oneLine(c.File), c.Line)
}

func dueText(c ChainView) string {
	switch {
	case !c.Due.IsZero() && c.DueRaw != "" && c.DueRaw != c.Due.String():
		return fmt.Sprintf("due %s (%s)", c.Due, oneLine(c.DueRaw))
	case !c.Due.IsZero():
		return "due " + c.Due.String()
	case c.DueRaw != "":
		return fmt.Sprintf("due date unclear: %q", oneLine(c.DueRaw))
	default:
		return "no due date"
	}
}

func meetingDate(d model.Date) string {
	if d.IsZero() {
		return "date unknown"
	}
	return d.String()
}

func firstName(full string) string {
	if f := strings.Fields(full); len(f) > 0 {
		return f[0]
	}
	return full
}

// oneLine collapses line breaks so note text cannot add lines to the body.
func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }
