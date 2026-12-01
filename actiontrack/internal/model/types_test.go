package model

import (
	"encoding/json"
	"os"
	"testing"
)

func TestEnumValidity(t *testing.T) {
	tests := []struct {
		name string
		got  bool
		want bool
	}{
		{"confidence high", ConfidenceHigh.Valid(), true},
		{"confidence low", ConfidenceLow.Valid(), true},
		{"confidence bogus", Confidence("maybe").Valid(), false},
		{"confidence empty", Confidence("").Valid(), false},
		{"status open", StatusOpen.Valid(), true},
		{"status done", StatusDone.Valid(), true},
		{"status bogus", Status("closed").Valid(), false},
		{"due missing", DueMissing.Valid(), true},
		{"due resolved", DueResolved.Valid(), true},
		{"due unresolved", DueUnresolved.Valid(), true},
		{"due bogus", DueState("").Valid(), false},
		{"kind checkbox", KindCheckbox.Valid(), true},
		{"kind table", KindTable.Valid(), true},
		{"kind action", KindAction.Valid(), true},
		{"kind bogus", Kind("list").Valid(), false},
		{"flag known", FlagPossibleDuplicate.Valid(), true},
		{"flag unknown", FlagCode("nope").Valid(), false},
	}
	for _, tc := range tests {
		if tc.got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.name, tc.got, tc.want)
		}
	}
}

// Reads the golden file read-only; no golden approval needed (flag names only).
func TestGoldenFlagsAreKnownConstants(t *testing.T) {
	data, err := os.ReadFile("../../testdata/golden/items.json")
	if err != nil {
		t.Fatalf("read golden: %v", err)
	}
	var doc any
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("parse golden: %v", err)
	}
	seen := 0
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			for k, val := range x {
				if arr, ok := val.([]any); ok && k == "flags" {
					for _, f := range arr {
						s, ok := f.(string)
						if !ok {
							t.Errorf("non-string flag %v", f)
							continue
						}
						seen++
						if !FlagCode(s).Valid() {
							t.Errorf("golden flag %q is not a known constant", s)
						}
					}
					continue
				}
				walk(val)
			}
		case []any:
			for _, e := range x {
				walk(e)
			}
		}
	}
	walk(doc)
	if seen == 0 {
		t.Fatal("no flags found in golden file; test is vacuous")
	}
}
