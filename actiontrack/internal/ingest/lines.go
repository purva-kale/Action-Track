package ingest

import (
	"strings"
)

// IgnoreReason says why a line must not be treated as note content.
type IgnoreReason string

const (
	IgnoreNone        IgnoreReason = ""
	IgnoreFrontMatter IgnoreReason = "front_matter"
	IgnoreCodeFence   IgnoreReason = "code_fence"
	IgnoreHTMLComment IgnoreReason = "html_comment"
	IgnoreBlockquote  IgnoreReason = "blockquote"
)

// Line is one source line with the structural context it appears in. It does
// not say whether the line is an action item; that is a later stage.
type Line struct {
	Number       int    // 1-based, identical to the line number in the file
	Text         string // raw text without the line terminator
	Section      string // text of the most recent heading (including this line if it is one)
	SectionLevel int    // heading level 1-6 of Section; 0 before any heading
	Heading      bool   // this line is itself a heading
	QuoteDepth   int    // number of leading '>' markers
	Ignored      bool
	Reason       IgnoreReason // set when Ignored
}

// ScanLines splits a note into lines and marks front-matter, fenced code, HTML
// comments and blockquotes. Unterminated fences and comments run to the end of
// the file. It never fails or panics on arbitrary bytes.
func ScanLines(content []byte) []Line {
	meta := ParseMeta("", content)
	text := strings.TrimPrefix(string(content), "\xef\xbb\xbf")
	text = strings.ReplaceAll(text, "\r\n", "\n")
	raw := strings.Split(text, "\n")

	frontMatterEnd := 0 // lines 1..frontMatterEnd are front-matter
	if meta.FrontMatter {
		frontMatterEnd = meta.BodyStartLine - 1
	}

	out := make([]Line, 0, len(raw))
	var (
		section   string
		level     int
		fenceChar byte
		fenceLen  int
		inComment bool
	)
	for i, l := range raw {
		ln := Line{Number: i + 1, Text: l, Section: section, SectionLevel: level}

		switch {
		case ln.Number <= frontMatterEnd:
			ln.Ignored, ln.Reason = true, IgnoreFrontMatter

		case fenceChar != 0:
			ln.Ignored, ln.Reason = true, IgnoreCodeFence
			if lnClosesFence(l, fenceChar, fenceLen) {
				fenceChar, fenceLen = 0, 0
			}

		case inComment:
			ln.Ignored, ln.Reason = true, IgnoreHTMLComment
			inComment = lnCommentOpenAfter(l, true)

		default:
			trimmed := strings.TrimSpace(l)
			if c, n := lnOpensFence(trimmed); c != 0 {
				fenceChar, fenceLen = c, n
				ln.Ignored, ln.Reason = true, IgnoreCodeFence
				break
			}
			if depth := lnQuoteDepth(trimmed); depth > 0 {
				ln.QuoteDepth = depth
				ln.Ignored, ln.Reason = true, IgnoreBlockquote
				break
			}
			if strings.HasPrefix(trimmed, "<!--") {
				ln.Ignored, ln.Reason = true, IgnoreHTMLComment
			}
			inComment = lnCommentOpenAfter(l, false)
			if !ln.Ignored {
				if h, text := lnHeading(trimmed); h > 0 {
					section, level = text, h
					ln.Section, ln.SectionLevel, ln.Heading = text, h, true
				}
			}
		}
		out = append(out, ln)
	}
	return out
}

// lnOpensFence reports the fence character and length if trimmed opens a
// fenced code block (three or more ` or ~).
func lnOpensFence(trimmed string) (byte, int) {
	if trimmed == "" || (trimmed[0] != '`' && trimmed[0] != '~') {
		return 0, 0
	}
	c := trimmed[0]
	n := 0
	for n < len(trimmed) && trimmed[n] == c {
		n++
	}
	if n < 3 {
		return 0, 0
	}
	// A backtick fence's info string may not contain backticks.
	if c == '`' && strings.Contains(trimmed[n:], "`") {
		return 0, 0
	}
	return c, n
}

func lnClosesFence(line string, c byte, minLen int) bool {
	trimmed := strings.TrimSpace(line)
	n := 0
	for n < len(trimmed) && trimmed[n] == c {
		n++
	}
	return n >= minLen && n == len(trimmed)
}

// lnQuoteDepth counts leading '>' markers, allowing a list marker before them
// ("- > quoted"). Returns 0 if the line is not a blockquote.
func lnQuoteDepth(trimmed string) int {
	s := lnStripListMarker(trimmed)
	depth := 0
	for len(s) > 0 && s[0] == '>' {
		depth++
		s = strings.TrimLeft(s[1:], " \t")
	}
	return depth
}

func lnStripListMarker(s string) string {
	if len(s) >= 2 && (s[0] == '-' || s[0] == '*' || s[0] == '+') && (s[1] == ' ' || s[1] == '\t') {
		return strings.TrimLeft(s[2:], " \t")
	}
	i := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	if i > 0 && i+1 < len(s) && (s[i] == '.' || s[i] == ')') && (s[i+1] == ' ' || s[i+1] == '\t') {
		return strings.TrimLeft(s[i+2:], " \t")
	}
	return s
}

// lnCommentOpenAfter reports whether an HTML comment is still open at the end
// of line, given whether one was open at its start.
func lnCommentOpenAfter(line string, open bool) bool {
	for {
		if open {
			i := strings.Index(line, "-->")
			if i < 0 {
				return true
			}
			line, open = line[i+3:], false
			continue
		}
		i := strings.Index(line, "<!--")
		if i < 0 {
			return false
		}
		line, open = line[i+4:], true
	}
}

func lnHeading(trimmed string) (int, string) {
	n := 0
	for n < len(trimmed) && trimmed[n] == '#' {
		n++
	}
	if n == 0 || n > 6 || n >= len(trimmed) || (trimmed[n] != ' ' && trimmed[n] != '\t') {
		return 0, ""
	}
	return n, strings.TrimSpace(trimmed[n:])
}
