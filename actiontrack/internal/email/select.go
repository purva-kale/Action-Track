// Package email contains follow-up selection, rendering and payload hashing.
package email

import (
	"sort"
	"strings"

	"actiontrack/internal/model"
)

// ChainView is what the follow-up logic needs to know about one chain. A later
// list use case fills it from stored data; this package does no I/O.
type ChainView struct {
	ID            string // stable chain id, e.g. "AT-0007"
	Text          string // action text (data only, never interpreted)
	Owners        []OwnerRef
	Due           model.Date // zero when there is no resolved due date
	DueRaw        string     // original due phrase, may be empty
	Open          bool       // false once the chain is done
	SourceRemoved bool
	MeetingTitle  string
	MeetingDate   model.Date
	File          string
	Line          int
}

// OwnerRef is one owner of a chain. Resolved is false for unresolved or
// ambiguous owners; such owners never receive an email.
type OwnerRef struct {
	Name     string
	Resolved bool
}

// Overdue reports whether the chain is due strictly before asOf. Chains with
// no due date are never overdue.
func (c ChainView) Overdue(asOf model.Date) bool {
	return !c.Due.IsZero() && c.Due.Before(asOf)
}

func (c ChainView) ownedBy(owner string) bool {
	for _, o := range c.Owners {
		if o.Resolved && strings.EqualFold(o.Name, owner) {
			return true
		}
	}
	return false
}

// Select returns the open, non-removed chains for which owner is a resolved
// owner. Unassigned and unresolved owners never match. Multi-owner chains are
// returned for each of their resolved owners.
func Select(chains []ChainView, owner string) []ChainView {
	var out []ChainView
	if strings.TrimSpace(owner) == "" {
		return out
	}
	for _, c := range chains {
		if c.Open && !c.SourceRemoved && c.ownedBy(owner) {
			out = append(out, c)
		}
	}
	return out
}

// Order sorts chains in place: overdue (oldest due first), then open with a
// due date (earliest first), then undated (oldest meeting first). Ties break
// by meeting date, then chain ID.
func Order(chains []ChainView, asOf model.Date) {
	group := func(c ChainView) int {
		switch {
		case c.Overdue(asOf):
			return 0
		case !c.Due.IsZero():
			return 1
		default:
			return 2
		}
	}
	sort.SliceStable(chains, func(i, j int) bool {
		a, b := chains[i], chains[j]
		if ga, gb := group(a), group(b); ga != gb {
			return ga < gb
		}
		if ga := group(a); ga < 2 {
			if c := a.Due.Compare(b.Due); c != 0 {
				return c < 0
			}
		}
		if c := a.MeetingDate.Compare(b.MeetingDate); c != 0 {
			return c < 0
		}
		return a.ID < b.ID
	})
}
