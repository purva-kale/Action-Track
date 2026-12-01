// Package app contains use cases (Ingest, List, Complete, Resolve, Followup, Summary).
package app

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"actiontrack/internal/email"
	"actiontrack/internal/model"
	"actiontrack/internal/store"
)

// Status filter values for ListFilter.Status.
const (
	ListOpen    = "open"
	ListDone    = "done"
	ListOverdue = "overdue"
)

// ErrAmbiguousOwner is returned when a bare first name matches several people.
var ErrAmbiguousOwner = errors.New("ambiguous owner")

// ErrInvalidFilter is returned for an unknown filter value.
var ErrInvalidFilter = errors.New("invalid filter")

// ListFilter selects chains. Empty fields do not filter. Filters combine with
// AND.
type ListFilter struct {
	Status     string      // "", open, done or overdue
	Owner      string      // full name; a unique first name is accepted
	Unassigned bool        // chains with no resolved owner
	DueBefore  *model.Date // resolved due strictly before this date
	DueAfter   *model.Date // resolved due strictly after this date
	Flagged    bool        // any live item carries a flag
	ChainID    string
	Source     string // case-insensitive substring of a source file name
}

// ListRow is one chain, summarised for display and follow-up.
type ListRow struct {
	ChainID       string
	Text          string
	Status        model.Status
	Overdue       bool
	Owners        []string
	Due           *model.Date // latest resolved due in the chain's history
	DueState      model.DueState
	DueRaw        string
	Flags         []model.FlagCode
	SourceRemoved bool // every occurrence vanished from its note
	File          string
	Line          int
	MeetingTitle  string
	MeetingDate   *model.Date
	Occurrences   int
}

// List returns one row per chain matching f, ordered by chain ID. Overdue is
// judged against asOf, which the caller injects; chains without a resolved due
// date are never overdue.
func List(ctx context.Context, st store.Store, f ListFilter, asOf model.Date) ([]ListRow, error) {
	if asOf.IsZero() {
		return nil, fmt.Errorf("list: as-of date is required")
	}
	if err := lsValidate(f); err != nil {
		return nil, err
	}
	chains, err := st.Chains(ctx)
	if err != nil {
		return nil, fmt.Errorf("list chains: %w", err)
	}
	owner, err := lsResolveOwner(chains, f.Owner)
	if err != nil {
		return nil, err
	}
	rows := []ListRow{}
	for _, c := range chains {
		r := lsRow(c, asOf)
		if lsMatches(r, f, owner) {
			rows = append(rows, r)
		}
	}
	return rows, nil
}

func lsValidate(f ListFilter) error {
	switch f.Status {
	case "", ListOpen, ListDone, ListOverdue:
	default:
		return fmt.Errorf("%w: status %q (want open, done or overdue)", ErrInvalidFilter, f.Status)
	}
	if f.Unassigned && strings.TrimSpace(f.Owner) != "" {
		return fmt.Errorf("%w: owner and unassigned cannot be combined", ErrInvalidFilter)
	}
	if f.DueBefore != nil && f.DueBefore.IsZero() || f.DueAfter != nil && f.DueAfter.IsZero() {
		return fmt.Errorf("%w: due date is empty", ErrInvalidFilter)
	}
	return nil
}

// lsResolveOwner maps the owner filter to one full name present in the data.
// A bare word matching several people is rejected with the candidates.
func lsResolveOwner(chains []model.Chain, want string) (string, error) {
	want = strings.TrimSpace(want)
	if want == "" {
		return "", nil
	}
	names := map[string]bool{}
	for _, c := range chains {
		for _, o := range c.Owners {
			names[o.Name] = true
		}
	}
	var exact, byFirst []string
	for n := range names {
		if strings.EqualFold(n, want) {
			exact = append(exact, n)
		} else if first, _, _ := strings.Cut(n, " "); strings.EqualFold(first, want) {
			byFirst = append(byFirst, n)
		}
	}
	switch {
	case len(exact) == 1:
		return exact[0], nil
	case len(exact) == 0 && len(byFirst) == 1:
		return byFirst[0], nil
	case len(exact) == 0 && len(byFirst) > 1:
		sort.Strings(byFirst)
		return "", fmt.Errorf("%w: %q matches %s; use the full name", ErrAmbiguousOwner, want, strings.Join(byFirst, ", "))
	}
	return "", fmt.Errorf("no chain has owner %q", want)
}

func lsRow(c model.Chain, asOf model.Date) ListRow {
	r := ListRow{ChainID: c.ID, Status: c.Status, Due: c.Due, DueState: model.DueMissing, Occurrences: len(c.Items)}
	for _, o := range c.Owners {
		r.Owners = append(r.Owners, o.Name)
	}
	var live []model.Item
	for _, it := range c.Items {
		if !it.SourceRemoved {
			live = append(live, it)
		}
	}
	r.SourceRemoved = len(live) == 0
	if r.SourceRemoved {
		live = c.Items
	}
	if len(live) == 0 {
		r.Text = c.Title
		return r
	}
	latest := live[len(live)-1]
	r.Text, r.File, r.Line = latest.Text, latest.File, latest.Line
	r.MeetingTitle, r.MeetingDate = latest.Meeting.Title, latest.Meeting.Date

	seen := map[model.FlagCode]bool{}
	for _, it := range live {
		for _, fl := range it.Flags {
			if !seen[fl.Code] {
				seen[fl.Code] = true
				r.Flags = append(r.Flags, fl.Code)
			}
		}
		switch {
		case it.DueState == model.DueUnresolved:
			if r.Due == nil {
				r.DueState, r.DueRaw = model.DueUnresolved, it.DueRaw
			}
		case it.Due != nil:
			r.DueState, r.DueRaw = model.DueResolved, it.DueRaw
		}
	}
	// A resolved due anywhere in the chain beats an unresolved phrase.
	if r.Due != nil {
		r.DueState = model.DueResolved
	}
	sort.Slice(r.Flags, func(i, j int) bool { return r.Flags[i] < r.Flags[j] })
	r.Overdue = r.Status == model.StatusOpen && r.Due != nil && r.Due.Before(asOf)
	return r
}

func lsMatches(r ListRow, f ListFilter, owner string) bool {
	switch f.Status {
	case ListOpen:
		if r.Status != model.StatusOpen {
			return false
		}
	case ListDone:
		if r.Status != model.StatusDone {
			return false
		}
	case ListOverdue:
		if !r.Overdue {
			return false
		}
	}
	if owner != "" && !lsHasOwner(r, owner) {
		return false
	}
	if f.Unassigned && len(r.Owners) > 0 {
		return false
	}
	if f.DueBefore != nil && (r.Due == nil || !r.Due.Before(*f.DueBefore)) {
		return false
	}
	if f.DueAfter != nil && (r.Due == nil || !r.Due.After(*f.DueAfter)) {
		return false
	}
	if f.Flagged && len(r.Flags) == 0 {
		return false
	}
	if f.ChainID != "" && !strings.EqualFold(r.ChainID, strings.TrimSpace(f.ChainID)) {
		return false
	}
	if f.Source != "" && !strings.Contains(strings.ToLower(r.File), strings.ToLower(f.Source)) {
		return false
	}
	return true
}

func lsHasOwner(r ListRow, owner string) bool {
	for _, o := range r.Owners {
		if o == owner {
			return true
		}
	}
	return false
}

// EmailView maps the row to the input of the follow-up logic. Owners stored on
// a chain are always resolved; candidates of unresolved owners are not part of
// ListRow and so never reach an email.
func (r ListRow) EmailView() email.ChainView {
	v := email.ChainView{
		ID:            r.ChainID,
		Text:          r.Text,
		DueRaw:        r.DueRaw,
		Open:          r.Status == model.StatusOpen,
		SourceRemoved: r.SourceRemoved,
		MeetingTitle:  r.MeetingTitle,
		File:          r.File,
		Line:          r.Line,
	}
	for _, o := range r.Owners {
		v.Owners = append(v.Owners, email.OwnerRef{Name: o, Resolved: true})
	}
	if r.Due != nil {
		v.Due = *r.Due
	}
	if r.MeetingDate != nil {
		v.MeetingDate = *r.MeetingDate
	}
	return v
}
