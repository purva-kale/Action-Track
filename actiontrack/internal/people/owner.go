package people

import (
	"regexp"
	"strings"
)

// OwnerPhrase is the parsed owner part of an action item (FR-4.1, FR-4.6,
// FR-4.7). Names keep the text as written ("Priya N.", "anita"); matching them
// to registry people is Resolve's job.
type OwnerPhrase struct {
	Names      []string // owners, in order of appearance
	Helpers    []string // "(with X)" helpers; never owners (FR-4.6)
	Unassigned bool     // no owner, or only group words (FR-4.7)
}

var (
	helperRe   = regexp.MustCompile(`(?i)\(\s*with\s+([^)]*)\)`)
	andSplitRe = regexp.MustCompile(`(?i)\s*(?:&|,|\band\b)\s*`)
	toSplitRe  = regexp.MustCompile(`(?i)\s+to\s+`)
	groupWords = map[string]bool{"everyone": true, "everybody": true, "team": true, "tbd": true, "someone": true, "anyone": true, "all": true}
)

// OwnerPhraseFromItemText returns the raw owner phrase of an item's text (the
// text after the checkbox marker or "ACTION:" prefix): the subject before the
// first " to ", or a leading "@name". It returns "" when there is none.
// Table rows should pass their Owner cell to ParseOwnerPhrase directly.
func OwnerPhraseFromItemText(text string) string {
	text = strings.TrimSpace(text)
	if strings.HasPrefix(text, "@") {
		end := strings.IndexFunc(text, func(r rune) bool { return r == ':' || r == ' ' || r == '\t' })
		if end < 0 {
			return text
		}
		return text[:end]
	}
	loc := toSplitRe.FindStringIndex(text)
	if loc == nil {
		return ""
	}
	return strings.TrimSpace(text[:loc[0]])
}

// ParseOwnerPhrase splits a raw owner phrase into owners and helpers. Group
// words (Everyone, Team, TBD, Someone…) are never owners; a phrase with no
// real owner is Unassigned. A group word mixed with real names is dropped.
func ParseOwnerPhrase(phrase string) OwnerPhrase {
	var p OwnerPhrase
	for _, m := range helperRe.FindAllStringSubmatch(phrase, -1) {
		p.Helpers = append(p.Helpers, splitNames(m[1])...)
	}
	rest := helperRe.ReplaceAllString(phrase, " ")
	for _, n := range splitNames(rest) {
		if groupWords[fold(n)] {
			continue
		}
		p.Names = append(p.Names, n)
	}
	p.Unassigned = len(p.Names) == 0
	return p
}

func splitNames(s string) []string {
	var out []string
	for _, part := range andSplitRe.Split(s, -1) {
		part = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(part), "@"))
		part = strings.TrimRight(part, ":;,")
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}
