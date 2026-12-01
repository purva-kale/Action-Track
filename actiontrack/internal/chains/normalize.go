// Package chains contains normalization, similarity and chain linking.
package chains

import (
	"regexp"
	"sort"
	"strings"

	"actiontrack/internal/dates"
)

// Thresholds from architecture D-7. They change only with the user's approval.
const (
	// MergeThreshold is the minimum similarity to merge two occurrences into
	// one chain (when owners match and are resolved).
	MergeThreshold = 0.75
	// FlagThreshold is the minimum similarity to flag a possible duplicate.
	// Scores in [FlagThreshold, MergeThreshold) are flagged, never merged.
	FlagThreshold = 0.5
)

var (
	nonWordRe = regexp.MustCompile(`[^\p{L}\p{N}]+`)
	markerRe  = regexp.MustCompile(`^\s*(?:[-*+]\s+)?(?:\[[ xX]\]\s*)?`)
	stopwords = map[string]bool{
		"a": true, "an": true, "the": true, "to": true, "for": true, "of": true, "on": true,
		"in": true, "with": true, "by": true, "from": true, "and": true, "their": true,
		"our": true, "his": true, "her": true, "its": true, "this": true, "that": true,
		"at": true, "up": true, "out": true,
	}
	trailingConnectives = []string{"by", "on", "from", "for", "due", "before"}
)

// stripOwnerAndDue removes the status marker, the owner prefix, a leading "to"
// and the due phrase (with its connective) from an item's text.
func stripOwnerAndDue(text, ownerRaw, dueRaw string) string {
	s := markerRe.ReplaceAllString(text, "")
	s = strings.TrimSpace(s)
	if ownerRaw != "" && strings.HasPrefix(strings.ToLower(s), strings.ToLower(ownerRaw)) {
		s = strings.TrimSpace(s[len(ownerRaw):])
	}
	if lower := strings.ToLower(s); strings.HasPrefix(lower, "to ") {
		s = strings.TrimSpace(s[3:])
	}
	s = stripDue(s, dueRaw)
	return strings.TrimSpace(s)
}

func stripDue(s, dueRaw string) string {
	if dueRaw == "" {
		raw, found := dates.ExtractPhrase(s)
		if !found {
			return s
		}
		dueRaw = raw
	}
	trimmed := strings.TrimRight(s, " \t.;,")
	if i := strings.LastIndex(strings.ToLower(trimmed), strings.ToLower(dueRaw)); i >= 0 && i+len(dueRaw) == len(trimmed) {
		s = trimmed[:i]
	}
	s = strings.TrimRight(s, " \t—–-:,;")
	for {
		lower := strings.ToLower(s)
		cut := false
		for _, w := range trailingConnectives {
			if lower == w || strings.HasSuffix(lower, " "+w) {
				s = strings.TrimRight(s[:len(s)-len(w)], " \t—–-:,;")
				cut = true
				break
			}
		}
		if !cut {
			return s
		}
	}
}

// stem applies light stemming: plural "s", then "ing"/"ed", then a final "e".
func stem(w string) string {
	if len(w) > 3 && strings.HasSuffix(w, "ies") {
		w = w[:len(w)-3] + "y"
	} else if len(w) > 3 && strings.HasSuffix(w, "s") && !strings.HasSuffix(w, "ss") {
		w = w[:len(w)-1]
	}
	switch {
	case len(w) > 5 && strings.HasSuffix(w, "ing"):
		w = w[:len(w)-3]
	case len(w) > 4 && strings.HasSuffix(w, "ed"):
		w = w[:len(w)-2]
	}
	if len(w) > 3 && strings.HasSuffix(w, "e") {
		w = w[:len(w)-1]
	}
	return w
}

// Normalize returns the sorted, de-duplicated stemmed tokens of an item's
// text: lowercase, owner prefix, "to", status marker and due phrase removed,
// stopwords dropped. ownerRaw and dueRaw may be empty; an empty dueRaw is
// detected from the text.
func Normalize(text, ownerRaw, dueRaw string) []string {
	s := strings.ToLower(stripOwnerAndDue(text, ownerRaw, dueRaw))
	seen := map[string]bool{}
	var out []string
	for _, w := range nonWordRe.Split(s, -1) {
		if w == "" || stopwords[w] {
			continue
		}
		if w = stem(w); w != "" && !seen[w] {
			seen[w] = true
			out = append(out, w)
		}
	}
	sort.Strings(out)
	return out
}

// Similarity is the Jaccard similarity of two token sets. Two empty sets score
// 0, so contentless items are never merged.
func Similarity(a, b []string) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	in := map[string]bool{}
	for _, t := range a {
		in[t] = true
	}
	union := len(in)
	inter := 0
	seen := map[string]bool{}
	for _, t := range b {
		if seen[t] {
			continue
		}
		seen[t] = true
		if in[t] {
			inter++
		} else {
			union++
		}
	}
	return float64(inter) / float64(union)
}
