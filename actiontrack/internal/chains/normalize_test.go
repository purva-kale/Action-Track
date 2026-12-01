package chains

import (
	"reflect"
	"testing"
)

func TestNormalize(t *testing.T) {
	tests := []struct {
		name, text, owner, due string
		want                   []string
	}{
		{"owner, to, due stripped", "Priya to send the revised quote to Acme by Friday", "Priya", "Friday", []string{"acm", "quot", "revis", "send"}},
		{"due detected when not given", "Rahul to set up the staging environment by 2026-09-08", "Rahul", "", []string{"environment", "set", "stag"}},
		{"initial owner", "Priya N. to notify customers about the maintenance window", "Priya N.", "", []string{"about", "customer", "maintenanc", "notify", "window"}},
		{"dash before due", "Priya N. to send revised quote to Acme — by Friday", "Priya N.", "Friday", []string{"acm", "quot", "revis", "send"}},
		{"from-date kept out", "Karan to freeze invoice edits from 9 Oct", "Karan", "from 9 Oct", []string{"edit", "freez", "invoic"}},
		{"checkbox marker", "- [x] Sam to share the VPN guide", "Sam", "", []string{"guid", "shar", "vpn"}},
		{"empty", "", "", "", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Normalize(tt.text, tt.owner, tt.due)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Normalize = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestSimilarityBoundaries(t *testing.T) {
	tests := []struct {
		name string
		a, b []string
		want float64
	}{
		{"identical", []string{"a", "b"}, []string{"a", "b"}, 1},
		{"exactly 0.75", []string{"a", "b", "c"}, []string{"a", "b", "c", "d"}, 0.75},
		{"one third", []string{"a", "b"}, []string{"a", "c"}, 1.0 / 3},
		{"disjoint", []string{"a"}, []string{"b"}, 0},
		{"empty vs empty", nil, nil, 0},
		{"empty vs set", nil, []string{"a"}, 0},
		{"duplicates in b ignored", []string{"a", "b"}, []string{"a", "a", "b"}, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Similarity(tt.a, tt.b); got != tt.want {
				t.Errorf("Similarity = %v, want %v", got, tt.want)
			}
		})
	}
	// {a,b} vs {a,c} is 1/3; exactly 0.5 needs 2 of 4.
	if got := Similarity([]string{"a", "b", "c"}, []string{"a", "b", "d"}); got != 0.5 {
		t.Errorf("2/4 = %v, want 0.5", got)
	}
	if MergeThreshold != 0.75 || FlagThreshold != 0.5 {
		t.Errorf("thresholds changed: %v %v (needs user approval)", MergeThreshold, FlagThreshold)
	}
}
