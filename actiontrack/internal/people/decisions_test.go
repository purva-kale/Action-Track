package people

import "testing"

func lookupOf(m map[string]string) DecisionLookup {
	return func(k string) (string, bool) { p, ok := m[k]; return p, ok }
}

func TestDecisionKeyNormalizes(t *testing.T) {
	a := DecisionKey("a.md", "Priya  to Send\tthe Deck ")
	b := DecisionKey("a.md", "priya to send the deck")
	if a != b {
		t.Errorf("keys differ: %q vs %q", a, b)
	}
	if DecisionKey("b.md", "x") == DecisionKey("a.md", "x") {
		t.Error("different files must give different keys")
	}
}

func TestValidateDecision(t *testing.T) {
	r := testRegistry()
	tests := []struct {
		in, want string
		wantErr  bool
	}{
		{"Priya Shah", "Priya Shah", false},
		{"pn", "Priya Nair", false},
		{"Priya", "", true},       // ambiguous
		{"Nobody Here", "", true}, // unknown
		{"", "", true},
	}
	for _, tt := range tests {
		got, err := r.ValidateDecision(tt.in)
		if (err != nil) != tt.wantErr || got != tt.want {
			t.Errorf("ValidateDecision(%q) = %q, %v", tt.in, got, err)
		}
	}
}

func TestResolveWithDecision(t *testing.T) {
	r := testRegistry()
	key := DecisionKey("a.md", "Priya to send slides")
	phrase := ParseOwnerPhrase("Priya") // ambiguous without attendees

	if res := r.Resolve(phrase, nil); res.Owners[0].Resolved() {
		t.Fatal("precondition: owner must be unresolved")
	}

	tests := []struct {
		name   string
		lookup DecisionLookup
		want   string // "" = still unresolved
	}{
		{"no lookup", nil, ""},
		{"no decision", lookupOf(nil), ""},
		{"decision applies", lookupOf(map[string]string{key: "Priya Shah"}), "Priya Shah"},
		{"other item's decision ignored", lookupOf(map[string]string{"zzz": "Priya Shah"}), ""},
		{"stale decision (person gone) ignored", lookupOf(map[string]string{key: "Gone Person"}), ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := r.ResolveWithDecision(phrase, nil, key, tt.lookup)
			if len(res.Owners) != 1 || res.Owners[0].Name != tt.want {
				t.Errorf("owners = %+v, want name %q", res.Owners, tt.want)
			}
		})
	}
}

func TestResolveWithDecisionNeverOverridesResolved(t *testing.T) {
	r := testRegistry()
	key := DecisionKey("a.md", "x")
	res := r.ResolveWithDecision(ParseOwnerPhrase("Sam Okafor"), nil, key,
		lookupOf(map[string]string{key: "Anita Desai"}))
	if len(res.Owners) != 1 || res.Owners[0].Name != "Sam Okafor" {
		t.Errorf("resolved owner overridden: %+v", res.Owners)
	}
}

func TestResolveWithDecisionKeepsResolvedAndFillsUnresolved(t *testing.T) {
	r := testRegistry()
	key := DecisionKey("a.md", "x")
	res := r.ResolveWithDecision(ParseOwnerPhrase("Sam Okafor & Priya"), nil, key,
		lookupOf(map[string]string{key: "Priya Nair"}))
	if len(res.Owners) != 2 || res.Owners[0].Name != "Sam Okafor" || res.Owners[1].Name != "Priya Nair" {
		t.Errorf("owners = %+v", res.Owners)
	}
}
