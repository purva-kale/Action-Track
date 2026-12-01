package ingest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"actiontrack/internal/testutil"
)

func TestScanLines(t *testing.T) {
	tests := []struct {
		name    string
		in      string
		ignored map[int]IgnoreReason // line number -> reason; others must not be ignored
	}{
		{"empty input", "", nil},
		{"plain", "# T\n- [ ] a\n", nil},
		{"fence", "a\n```\n- [ ] x\n```\n- [ ] y\n", map[int]IgnoreReason{2: IgnoreCodeFence, 3: IgnoreCodeFence, 4: IgnoreCodeFence}},
		{"tilde fence", "~~~\nx\n~~~\ny\n", map[int]IgnoreReason{1: IgnoreCodeFence, 2: IgnoreCodeFence, 3: IgnoreCodeFence}},
		{"longer fence not closed by shorter", "````\n```\nx\n````\ny\n", map[int]IgnoreReason{1: IgnoreCodeFence, 2: IgnoreCodeFence, 3: IgnoreCodeFence, 4: IgnoreCodeFence}},
		{"fence char mismatch does not close", "```\n~~~\nx\n```\ny\n", map[int]IgnoreReason{1: IgnoreCodeFence, 2: IgnoreCodeFence, 3: IgnoreCodeFence, 4: IgnoreCodeFence}},
		{"unterminated fence runs to EOF", "a\n```\nb\nc", map[int]IgnoreReason{2: IgnoreCodeFence, 3: IgnoreCodeFence, 4: IgnoreCodeFence}},
		{"single-line comment", "a\n<!-- - [ ] x -->\nb\n", map[int]IgnoreReason{2: IgnoreHTMLComment}},
		{"multi-line comment", "a\n<!--\n- [ ] x\n-->\nb\n", map[int]IgnoreReason{2: IgnoreHTMLComment, 3: IgnoreHTMLComment, 4: IgnoreHTMLComment}},
		{"unterminated comment runs to EOF", "a\n<!-- x\nb\n", map[int]IgnoreReason{2: IgnoreHTMLComment, 3: IgnoreHTMLComment, 4: IgnoreHTMLComment}},
		{"blockquote", "> q\n> - [ ] x\nafter\n", map[int]IgnoreReason{1: IgnoreBlockquote, 2: IgnoreBlockquote}},
		{"nested blockquote", ">> deep\n", map[int]IgnoreReason{1: IgnoreBlockquote}},
		{"quote inside list", "- > quoted\n- [ ] real\n", map[int]IgnoreReason{1: IgnoreBlockquote}},
		{"fence inside comment is comment", "<!--\n```\n-->\nx\n", map[int]IgnoreReason{1: IgnoreHTMLComment, 2: IgnoreHTMLComment, 3: IgnoreHTMLComment}},
		{"comment inside fence is fence", "```\n<!--\n```\nx\n", map[int]IgnoreReason{1: IgnoreCodeFence, 2: IgnoreCodeFence, 3: IgnoreCodeFence}},
		{"front-matter", "---\ntitle: T\n---\n- [ ] x\n", map[int]IgnoreReason{1: IgnoreFrontMatter, 2: IgnoreFrontMatter, 3: IgnoreFrontMatter}},
		{"unclosed front-matter is not ignored", "---\ntitle: T\n- [ ] x\n", nil},
		{"crlf and bom", "\xef\xbb\xbf```\r\nx\r\n```\r\ny\r\n", map[int]IgnoreReason{1: IgnoreCodeFence, 2: IgnoreCodeFence, 3: IgnoreCodeFence}},
		{"inline comment after text keeps line", "- [ ] a <!-- c -->\nb\n", nil},
		{"inline backticks are not a fence", "```code``` x\n", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			lines := ScanLines([]byte(tt.in))
			for _, l := range lines {
				want := tt.ignored[l.Number]
				if l.Reason != want || l.Ignored != (want != IgnoreNone) {
					t.Errorf("line %d %q: ignored=%v reason=%q, want reason %q", l.Number, l.Text, l.Ignored, l.Reason, want)
				}
			}
			for n := range tt.ignored {
				if n > len(lines) {
					t.Errorf("expected ignored line %d beyond %d lines", n, len(lines))
				}
			}
		})
	}
}

func TestScanLinesSectionsAndNumbers(t *testing.T) {
	in := "# Meeting: T\nintro\n## Discussion\ntext\n```\n## Not a heading\n```\n## Action items\n- [ ] a\n"
	lines := ScanLines([]byte(in))
	if len(lines) != 10 { // trailing newline yields a final empty line
		t.Fatalf("got %d lines", len(lines))
	}
	for i, l := range lines {
		if l.Number != i+1 {
			t.Errorf("line %d has Number %d", i+1, l.Number)
		}
	}
	checks := map[int]struct {
		section string
		level   int
		heading bool
	}{
		1: {"Meeting: T", 1, true}, 2: {"Meeting: T", 1, false}, 3: {"Discussion", 2, true},
		4: {"Discussion", 2, false}, 6: {"Discussion", 2, false}, 8: {"Action items", 2, true}, 9: {"Action items", 2, false},
	}
	for n, c := range checks {
		l := lines[n-1]
		if l.Section != c.section || l.SectionLevel != c.level || l.Heading != c.heading {
			t.Errorf("line %d: section=%q level=%d heading=%v, want %+v", n, l.Section, l.SectionLevel, l.Heading, c)
		}
	}
}

func TestScanLinesQuoteDepth(t *testing.T) {
	lines := ScanLines([]byte("> a\n>> b\n> > c\n"))
	for i, want := range []int{1, 2, 2} {
		if lines[i].QuoteDepth != want {
			t.Errorf("line %d depth %d, want %d", i+1, lines[i].QuoteDepth, want)
		}
	}
}

// Acceptance: the planted false positives in the real notes are ignored, and
// real action items are not. Reads a temp copy; notes/ is never opened for write.
func TestScanLinesPlantedTraps(t *testing.T) {
	dir := testutil.TempFixtureDir(t)
	read := func(name string) []Line {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return ScanLines(b)
	}

	sec := read("2026-10-09-security-review.md")
	want := map[int]IgnoreReason{8: IgnoreCodeFence, 9: IgnoreCodeFence, 10: IgnoreCodeFence, 11: IgnoreCodeFence, 13: IgnoreHTMLComment}
	for _, l := range sec {
		if w := want[l.Number]; l.Reason != w {
			t.Errorf("security note line %d: reason %q, want %q", l.Number, l.Reason, w)
		}
	}
	if got := sec[17].Section; got != "Action items" || sec[17].Ignored {
		t.Errorf("security note line 18: section %q ignored=%v", got, sec[17].Ignored)
	}

	inc := read("2026-09-21-incident-review.md")
	for _, n := range []int{8, 9} {
		if inc[n-1].Reason != IgnoreBlockquote {
			t.Errorf("incident note line %d: reason %q, want blockquote", n, inc[n-1].Reason)
		}
	}
	if inc[13].Ignored || !strings.HasPrefix(inc[13].Text, "- [ ] Sam") {
		t.Errorf("incident note line 14 wrongly ignored: %+v", inc[13])
	}
}

func TestScanLinesFrontMatterNotes(t *testing.T) {
	dir := testutil.TempFixtureDir(t)
	b, err := os.ReadFile(filepath.Join(dir, "2026-09-16-standup.md"))
	if err != nil {
		t.Fatal(err)
	}
	lines := ScanLines(b)
	for n := 1; n <= 5; n++ {
		if lines[n-1].Reason != IgnoreFrontMatter {
			t.Errorf("line %d reason %q, want front_matter", n, lines[n-1].Reason)
		}
	}
	if lines[5].Ignored {
		t.Errorf("line 6 should not be ignored")
	}
}

func FuzzScanLines(f *testing.F) {
	for _, s := range []string{
		"", "```", "~~~\n", "<!--", "-->", "<!-- a -->\n", "> q\n>> r", "---\n", "---\na: b\n---\n",
		"\xef\xbb\xbf# T\r\n", "\x00\xff\xfe", "```\n<!--\n```\n-->", "- > x\n1. > y\n", "#\n####### x\n# ok",
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		lines := ScanLines(data)
		if len(lines) == 0 {
			t.Fatal("ScanLines returned no lines")
		}
		for i, l := range lines {
			if l.Number != i+1 {
				t.Fatalf("line %d has Number %d", i+1, l.Number)
			}
			if l.Ignored != (l.Reason != IgnoreNone) {
				t.Fatalf("line %d: Ignored=%v Reason=%q", l.Number, l.Ignored, l.Reason)
			}
		}
	})
}
