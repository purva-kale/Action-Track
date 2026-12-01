package ingest

import (
	"os"
	"path/filepath"
	"testing"

	"actiontrack/internal/model"
)

// exSeedNotes adds every real note as a fuzz seed. The notes are only read.
func exSeedNotes(f *testing.F) {
	f.Helper()
	paths, _ := filepath.Glob("../../../notes/*.md")
	for _, p := range paths {
		if b, err := os.ReadFile(p); err == nil {
			f.Add(string(b))
		}
	}
	for _, s := range []string{
		"", "\xef\xbb\xbf# Meeting: x", "---\ntitle: a\n", "```\n- [ ] x\n", "<!-- \n- [ ] y",
		"> - [ ] q", "| Owner | Action |\n|--|--|\n| a | b |", "ACTION:", "- [x]", "\x00\xff\xfe",
		"Date: 31 February 2026", "Date: Monday, 14 September 2026",
	} {
		f.Add(s)
	}
}

func FuzzParseMeta(f *testing.F) {
	exSeedNotes(f)
	f.Fuzz(func(t *testing.T, s string) {
		m := ParseMeta("fuzz.md", []byte(s))
		if m.Attendees == nil || m.BodyStartLine < 1 {
			t.Fatalf("invariant broken: %+v", m)
		}
	})
}

func FuzzResolveMeetingDate(f *testing.F) {
	exSeedNotes(f)
	f.Fuzz(func(t *testing.T, s string) {
		md := ResolveMeetingDate("2026-09-01-fuzz.md", ParseMeta("2026-09-01-fuzz.md", []byte(s)))
		if md.Source == "" {
			t.Fatalf("empty source: %+v", md)
		}
		_ = model.Date(md.Date)
	})
}

func FuzzExtractItems(f *testing.F) {
	exSeedNotes(f)
	f.Fuzz(func(t *testing.T, s string) {
		for _, it := range ExtractItems("fuzz.md", []byte(s)) {
			if it.Line < 1 || !it.Kind.Valid() || !it.Confidence.Valid() {
				t.Fatalf("invalid item: %+v", it)
			}
		}
	})
}
