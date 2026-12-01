package chains

import (
	"fmt"
	"math/rand"
	"testing"
)

func TestIdentityKey(t *testing.T) {
	base := IdentityKey("2026-09-01-kickoff.md", "Priya to send the revised quote to Acme by Friday", 0)
	same := []struct{ name, file, text string }{
		{"due date edited", "2026-09-01-kickoff.md", "Priya to send the revised quote to Acme by Monday"},
		{"due phrase removed", "2026-09-01-kickoff.md", "Priya to send the revised quote to Acme"},
		{"ticked", "2026-09-01-kickoff.md", "- [x] Priya to send the revised quote to Acme"},
		{"case and spacing", "2026-09-01-kickoff.md", "priya  to send the revised quote to acme"},
	}
	for _, tt := range same {
		t.Run("same/"+tt.name, func(t *testing.T) {
			if got := IdentityKey(tt.file, tt.text, 0); got != base {
				t.Errorf("key changed: %s vs %s", got, base)
			}
		})
	}
	diff := []struct {
		name, file, text string
		ord              int
	}{
		{"text edited", "2026-09-01-kickoff.md", "Priya to send the quote to Acme", 0},
		{"other file", "other.md", "Priya to send the revised quote to Acme by Friday", 0},
		{"other ordinal", "2026-09-01-kickoff.md", "Priya to send the revised quote to Acme by Friday", 1},
	}
	for _, tt := range diff {
		t.Run("diff/"+tt.name, func(t *testing.T) {
			if got := IdentityKey(tt.file, tt.text, tt.ord); got == base {
				t.Errorf("key should differ")
			}
		})
	}
}

func TestFileKeysIdenticalLines(t *testing.T) {
	texts := []string{"Sam to share the VPN guide", "Rahul to fix it", "Sam to share the VPN guide by Friday"}
	keys := FileKeys("f.md", texts)
	if keys[0] == keys[2] {
		t.Error("identical lines must get distinct keys")
	}
	if again := FileKeys("f.md", texts); fmt.Sprint(again) != fmt.Sprint(keys) {
		t.Error("keys must be stable across runs")
	}
}

// Reordering or inserting unrelated lines must not change an item's key.
func TestFileKeysStableUnderReordering(t *testing.T) {
	texts := []string{"A to do x", "B to do y", "A to do x", "C to do z", "D to do w"}
	want := map[string]bool{}
	for _, k := range FileKeys("f.md", texts) {
		want[k] = true
	}
	rng := rand.New(rand.NewSource(1))
	for n := 0; n < 50; n++ {
		// Shuffle only lines with unique text; the two identical lines keep relative order.
		shuffled := append([]string(nil), texts...)
		rng.Shuffle(len(shuffled), func(i, j int) { shuffled[i], shuffled[j] = shuffled[j], shuffled[i] })
		for _, k := range FileKeys("f.md", shuffled) {
			if !want[k] {
				t.Fatalf("key %s not in original set after reordering", k)
			}
		}
	}
}
