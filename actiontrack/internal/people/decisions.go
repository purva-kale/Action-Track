package people

import (
	"fmt"
	"strings"

	"actiontrack/internal/model"
)

// DecisionKey identifies an item for manual owner decisions: the source file
// plus the normalized item text (FR-4.5). Normalization makes the key survive
// whitespace and case edits but not rewording.
func DecisionKey(sourceFile, itemText string) string {
	return sourceFile + "\x1f" + strings.ToLower(strings.Join(strings.Fields(itemText), " "))
}

// DecisionLookup returns the stored person for an item key. It is a plain
// function so this package does not depend on the store.
type DecisionLookup func(key string) (person string, ok bool)

// ValidateDecision checks that person identifies exactly one registry person
// by name or alias and returns the canonical name. Unknown or ambiguous names
// are rejected so a bad decision is never stored (TC-OWN-13).
func (r *Registry) ValidateDecision(person string) (string, error) {
	res := r.resolveOne(person, nil)
	if !res.Resolved() {
		if len(res.Candidates) > 1 {
			return "", fmt.Errorf("owner %q is ambiguous: matches %s", person, strings.Join(res.Candidates, ", "))
		}
		return "", fmt.Errorf("owner %q is not in the people registry", person)
	}
	return res.Name, nil
}

// ResolveWithDecision resolves the phrase, then lets a stored decision for
// this item replace the owners that stayed unresolved. Resolved owners are
// never overridden and nothing is guessed. A decision naming someone no longer
// in the registry is ignored and the unresolved result stands.
func (r *Registry) ResolveWithDecision(phrase OwnerPhrase, attendees []string, key string, lookup DecisionLookup) Result {
	res := r.Resolve(phrase, attendees)
	if lookup == nil {
		return res
	}
	person, ok := lookup(key)
	if !ok {
		return res
	}
	name, err := r.ValidateDecision(person)
	if err != nil {
		return res
	}
	var out []Resolution
	placed := false
	for _, o := range res.Owners {
		if o.Resolved() {
			out = append(out, o)
			continue
		}
		if placed {
			continue // one decision fills the unresolved slot(s) once
		}
		placed = true
		out = append(out, Resolution{Ref: o.Ref, Name: name, Flags: withoutFlag(o.Flags, model.FlagOwnerUnresolved)})
	}
	if !placed {
		return res
	}
	// Drop duplicates if the decided person was already an owner.
	seen := map[string]bool{}
	dedup := out[:0]
	for _, o := range out {
		if seen[o.Name] {
			continue
		}
		seen[o.Name] = true
		dedup = append(dedup, o)
	}
	res.Owners = dedup
	return res
}

func withoutFlag(flags []model.FlagCode, drop model.FlagCode) []model.FlagCode {
	var out []model.FlagCode
	for _, f := range flags {
		if f != drop {
			out = append(out, f)
		}
	}
	return out
}
