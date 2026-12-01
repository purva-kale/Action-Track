package people

import (
	"strings"

	"actiontrack/internal/model"
)

// Resolution is the outcome for one owner name. Name is empty when the owner
// is unresolved; Candidates then lists who it could be (empty when the name is
// unknown to the registry). The tool never guesses (FR-4.4).
type Resolution struct {
	Ref        string // as written in the note
	Name       string // registry full name when resolved
	Candidates []string
	Flags      []model.FlagCode
}

// Resolved reports whether the owner was identified.
func (r Resolution) Resolved() bool { return r.Name != "" }

// Result is the outcome for a whole item.
type Result struct {
	Unassigned bool
	Owners     []Resolution // one per owner name in the phrase
}

// Resolve resolves every owner in the phrase against the registry, using the
// meeting's attendees to narrow bare first names (FR-4.3).
func (r *Registry) Resolve(phrase OwnerPhrase, attendees []string) Result {
	res := Result{Unassigned: phrase.Unassigned}
	for _, ref := range phrase.Names {
		res.Owners = append(res.Owners, r.resolveOne(ref, attendees))
	}
	return res
}

// resolveOne applies the approved order: exact name/alias, initial-qualified,
// bare first name narrowed by attendees, unique in registry, else unresolved.
func (r *Registry) resolveOne(ref string, attendees []string) Resolution {
	out := Resolution{Ref: ref}
	key := fold(ref)

	// 1. Exact full name or alias.
	for _, p := range r.People {
		if fold(p.Name) == key || hasAlias(p, key) {
			out.Name = p.Name
			return out
		}
	}

	tokens := strings.Fields(strings.TrimRight(ref, "."))
	if len(tokens) == 0 {
		return finish(out, nil)
	}
	first := fold(tokens[0])

	// 2. Initial-qualified: "Priya N." matches first name + last-name initial.
	if len(tokens) == 2 && len([]rune(tokens[1])) == 1 {
		initial := fold(tokens[1])
		var matches []string
		for _, p := range r.People {
			f, l := splitName(p.Name)
			if fold(f) == first && l != "" && strings.HasPrefix(fold(l), initial) {
				matches = append(matches, p.Name)
			}
		}
		return finish(out, matches)
	}
	if len(tokens) != 1 {
		return finish(out, nil) // a full name that is not in the registry is unknown
	}

	// 3/4. Bare first name.
	var candidates []string
	for _, p := range r.People {
		if f, _ := splitName(p.Name); fold(f) == first {
			candidates = append(candidates, p.Name)
		}
	}
	var attending []string
	for _, c := range candidates {
		if contains(attendees, c) {
			attending = append(attending, c)
		}
	}
	if len(attending) > 0 {
		return finish(out, attending)
	}
	if len(candidates) == 1 {
		out.Name = candidates[0]
		if len(attendees) > 0 {
			out.Flags = append(out.Flags, model.FlagOwnerNotAttendee)
		}
		return out
	}
	out.Candidates = candidates
	out.Flags = append(out.Flags, model.FlagOwnerUnresolved)
	return out
}

// finish resolves when exactly one match remains, otherwise marks unresolved.
func finish(out Resolution, matches []string) Resolution {
	if len(matches) == 1 {
		out.Name = matches[0]
		return out
	}
	out.Candidates = matches
	out.Flags = append(out.Flags, model.FlagOwnerUnresolved)
	return out
}

func hasAlias(p Person, key string) bool {
	for _, a := range p.Aliases {
		if fold(a) == key {
			return true
		}
	}
	return false
}

func splitName(full string) (first, last string) {
	f := strings.Fields(full)
	if len(f) == 0 {
		return "", ""
	}
	return f[0], strings.Join(f[1:], " ")
}

func contains(list []string, name string) bool {
	for _, s := range list {
		if fold(s) == fold(name) {
			return true
		}
	}
	return false
}
