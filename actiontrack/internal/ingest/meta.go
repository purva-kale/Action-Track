package ingest

import (
	"path"
	"strings"
)

// Meta is the first-stage result of parsing a note: title, attendees and the
// raw date strings. Date resolution is a later stage (TASK-010).
type Meta struct {
	Title         string
	Attendees     []string
	FrontMatter   bool   // a well-formed front-matter block was found
	FMDate        string // raw front-matter "date" value
	HeaderDate    string // raw "Date:" line value
	BodyStartLine int    // 1-based line where content after front-matter begins
	Warnings      []string
}

const meetingHeading = "# Meeting:"

// ParseMeta reads title and attendees from a note. filePath is only used for
// the title fallback. It never fails: problems degrade to Warnings.
func ParseMeta(filePath string, content []byte) Meta {
	text := strings.TrimPrefix(string(content), "\xef\xbb\xbf")
	text = strings.ReplaceAll(text, "\r\n", "\n")
	lines := strings.Split(text, "\n")

	m := Meta{BodyStartLine: 1}
	var fmTitle string
	var fmAttendees []string

	if len(lines) > 0 && strings.TrimSpace(lines[0]) == "---" {
		end := -1
		for i := 1; i < len(lines); i++ {
			if strings.TrimSpace(lines[i]) == "---" {
				end = i
				break
			}
		}
		if end < 0 {
			m.Warnings = append(m.Warnings, "front-matter block is not closed; ignored")
		} else {
			m.FrontMatter = true
			m.BodyStartLine = end + 2
			for _, l := range lines[1:end] {
				key, val, ok := strings.Cut(l, ":")
				if !ok {
					continue
				}
				val = strings.TrimSpace(val)
				switch strings.ToLower(strings.TrimSpace(key)) {
				case "title":
					fmTitle = unquote(val)
				case "date":
					m.FMDate = unquote(val)
				case "attendees":
					fmAttendees = splitList(strings.TrimSuffix(strings.TrimPrefix(val, "["), "]"))
				}
			}
		}
	}

	var headingTitle string
	var attendeesLine []string
	for i := m.BodyStartLine - 1; i < len(lines); i++ {
		l := strings.TrimSpace(lines[i])
		switch {
		case headingTitle == "" && strings.HasPrefix(l, meetingHeading):
			headingTitle = strings.TrimSpace(strings.TrimPrefix(l, meetingHeading))
		case m.HeaderDate == "" && hasLabel(l, "Date:"):
			m.HeaderDate = strings.TrimSpace(l[len("Date:"):])
		case attendeesLine == nil && hasLabel(l, "Attendees:"):
			attendeesLine = splitList(l[len("Attendees:"):])
		}
	}

	switch {
	case headingTitle != "":
		m.Title = headingTitle
	case fmTitle != "":
		m.Title = fmTitle
	default:
		m.Title = strings.TrimSuffix(path.Base(filePath), path.Ext(filePath))
	}

	if attendeesLine != nil {
		m.Attendees = attendeesLine
	} else {
		m.Attendees = fmAttendees
	}
	if m.Attendees == nil {
		m.Attendees = []string{}
	}
	return m
}

func hasLabel(line, label string) bool {
	return len(line) >= len(label) && strings.EqualFold(line[:len(label)], label)
}

func splitList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = unquote(strings.TrimSpace(p)); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func unquote(s string) string {
	if len(s) >= 2 && (s[0] == '"' && s[len(s)-1] == '"' || s[0] == '\'' && s[len(s)-1] == '\'') {
		return s[1 : len(s)-1]
	}
	return s
}
