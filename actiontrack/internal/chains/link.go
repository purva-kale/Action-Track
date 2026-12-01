package chains

import (
	"sort"

	"actiontrack/internal/model"
)

// Occurrence is one resolved item as chain linking sees it.
type Occurrence struct {
	Key         string
	File        string
	Line        int
	MeetingDate model.Date // zero value when the meeting date is unknown
	Text        string
	OwnerRaw    string
	DueRaw      string
	// Owners are the resolved registry names. Empty means unresolved or
	// unassigned: such an occurrence never joins and never receives a chain.
	Owners []string
	Done   bool
	Due    *model.Date
}

// DupFlag reports a possible duplicate: Item (an index into the input) was
// similar, but not similar enough to merge, to the earlier occurrence Other.
type DupFlag struct {
	Item       int
	Other      int
	Similarity float64
}

// Chain is a group of occurrences of one commitment.
type Chain struct {
	Members  []int // indexes into the input, in processing order
	Owners   []string
	Status   model.Status
	Reopened bool        // a later unchecked occurrence followed a done one
	Due      *model.Date // latest resolved due among members; nil when none
}

// Result is the outcome of Link.
type Result struct {
	Chains  []Chain
	Flagged []DupFlag
}

// Link groups occurrences into chains. It is deterministic: occurrences are
// processed by meeting date, file, then line, regardless of input order.
// An occurrence joins a chain only when its owner set equals the chain's
// (both resolved), it comes from a different file than every member, and its
// similarity to a member is at least MergeThreshold. Similarity in
// [FlagThreshold, MergeThreshold) is flagged and never merged.
func Link(occs []Occurrence) Result {
	order := make([]int, len(occs))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool {
		x, y := occs[order[a]], occs[order[b]]
		if c := x.MeetingDate.Compare(y.MeetingDate); c != 0 {
			return c < 0
		}
		if x.File != y.File {
			return x.File < y.File
		}
		return x.Line < y.Line
	})

	tokens := make([][]string, len(occs))
	owners := make([]string, len(occs))
	for i, o := range occs {
		tokens[i] = Normalize(o.Text, o.OwnerRaw, o.DueRaw)
		owners[i] = ownerKey(o.Owners)
	}

	var res Result
	for _, i := range order {
		if owners[i] == "" {
			res.Chains = append(res.Chains, Chain{Members: []int{i}})
			continue
		}
		best, bestSim := -1, 0.0
		flagOther, flagSim := -1, 0.0
		for ci, c := range res.Chains {
			if ownerKey(c.Owners) != owners[i] || sharesFile(occs, c.Members, occs[i].File) {
				continue
			}
			for _, m := range c.Members {
				s := Similarity(tokens[i], tokens[m])
				if s >= MergeThreshold && s > bestSim {
					best, bestSim = ci, s
				}
				if s >= FlagThreshold && s < MergeThreshold && s > flagSim {
					flagOther, flagSim = m, s
				}
			}
		}
		switch {
		case best >= 0:
			res.Chains[best].Members = append(res.Chains[best].Members, i)
		default:
			if flagOther >= 0 {
				res.Flagged = append(res.Flagged, DupFlag{Item: i, Other: flagOther, Similarity: flagSim})
			}
			res.Chains = append(res.Chains, Chain{Members: []int{i}, Owners: sortedCopy(occs[i].Owners)})
		}
	}
	for ci := range res.Chains {
		deriveStatus(&res.Chains[ci], occs)
	}
	return res
}

// deriveStatus applies the lifecycle rules: a done occurrence closes the
// chain; a later unchecked occurrence reopens it and sets Reopened.
func deriveStatus(c *Chain, occs []Occurrence) {
	c.Status = model.StatusOpen
	closed := false
	for _, m := range c.Members {
		o := occs[m]
		switch {
		case o.Done:
			closed = true
			c.Status = model.StatusDone
		case closed:
			c.Status = model.StatusOpen
			c.Reopened = true
			closed = false
		}
		if o.Due != nil {
			d := *o.Due
			c.Due = &d
		}
	}
}

func sharesFile(occs []Occurrence, members []int, file string) bool {
	for _, m := range members {
		if occs[m].File == file {
			return true
		}
	}
	return false
}

func sortedCopy(s []string) []string {
	out := append([]string(nil), s...)
	sort.Strings(out)
	return out
}

func ownerKey(owners []string) string {
	k := ""
	for _, o := range sortedCopy(owners) {
		k += o + "\x00"
	}
	return k
}
