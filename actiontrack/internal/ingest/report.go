package ingest

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"actiontrack/internal/model"
)

// IgnoredLine is an informational entry: a line that looked like an item but
// was deliberately not extracted (blockquote, code fence, HTML comment).
// Line text is not recorded, only its location and the reason.
type IgnoredLine struct {
	File   string `json:"file"`
	Line   int    `json:"line"`
	Reason string `json:"reason"`
}

// SkippedFile is a file that was seen but not ingested.
type SkippedFile struct {
	File   string `json:"file"`
	Reason string `json:"reason"`
	Detail string `json:"detail,omitempty"`
}

// ReportWarning is a non-fatal problem found while ingesting one file.
type ReportWarning struct {
	File    string `json:"file"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

// RunReport summarises one ingest run. Nothing skipped or unparseable is
// dropped silently: it appears here.
type RunReport struct {
	Seen            int             `json:"seen"`
	Ingested        int             `json:"ingested"`
	Skipped         []SkippedFile   `json:"skipped"`
	SkippedByReason map[string]int  `json:"skipped_by_reason"`
	Warnings        []ReportWarning `json:"warnings"`
	Ignored         []IgnoredLine   `json:"ignored_lines"`
	IgnoredByReason map[string]int  `json:"ignored_by_reason"`
}

// BuildReport assembles a RunReport from scanned files. For every ingested
// file it re-derives the meeting-level warnings (malformed front-matter, date
// fallback, unknown date, weekday mismatch). ignored is supplied by the
// caller once item extraction exists.
func BuildReport(files []File, ignored []IgnoredLine) RunReport {
	r := RunReport{
		Seen:            len(files),
		Skipped:         []SkippedFile{},
		SkippedByReason: map[string]int{},
		Warnings:        []ReportWarning{},
		Ignored:         append([]IgnoredLine{}, ignored...),
		IgnoredByReason: map[string]int{},
	}
	for _, f := range files {
		if f.Status != StatusOK {
			r.Skipped = append(r.Skipped, SkippedFile{File: f.Path, Reason: string(f.Reason), Detail: f.Warning})
			r.SkippedByReason[string(f.Reason)]++
			continue
		}
		r.Ingested++
		meta := ParseMeta(f.Path, f.Content)
		for _, w := range meta.Warnings {
			r.Warnings = append(r.Warnings, ReportWarning{File: f.Path, Code: "front_matter", Message: w})
		}
		for _, code := range ResolveMeetingDate(f.Path, meta).Flags {
			r.Warnings = append(r.Warnings, ReportWarning{File: f.Path, Code: string(code), Message: rpDateMessage(code)})
		}
	}
	sort.SliceStable(r.Ignored, func(i, j int) bool {
		if r.Ignored[i].File != r.Ignored[j].File {
			return r.Ignored[i].File < r.Ignored[j].File
		}
		return r.Ignored[i].Line < r.Ignored[j].Line
	})
	for _, l := range r.Ignored {
		r.IgnoredByReason[l.Reason]++
	}
	return r
}

func rpDateMessage(code model.FlagCode) string {
	switch code {
	case model.FlagHeaderDateFallback:
		return "header date unparseable; filename date used"
	case model.FlagDateUnknown:
		return "no usable meeting date; relative due dates cannot be resolved"
	case model.FlagWeekdayMismatch:
		return "weekday in header does not match the date"
	default:
		return string(code)
	}
}

// Text renders the report for the terminal.
func (r RunReport) Text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "Files seen: %d  ingested: %d  skipped: %d\n", r.Seen, r.Ingested, len(r.Skipped))
	if len(r.Skipped) > 0 {
		b.WriteString("\nSkipped files:\n")
		for _, s := range r.Skipped {
			fmt.Fprintf(&b, "  %s: %s", s.File, s.Reason)
			if s.Detail != "" {
				fmt.Fprintf(&b, " (%s)", s.Detail)
			}
			b.WriteByte('\n')
		}
	}
	if len(r.Warnings) > 0 {
		b.WriteString("\nWarnings:\n")
		for _, w := range r.Warnings {
			fmt.Fprintf(&b, "  %s: [%s] %s\n", w.File, w.Code, w.Message)
		}
	}
	if len(r.Ignored) > 0 {
		b.WriteString("\nIgnored lines (informational, not extracted):\n")
		for _, l := range r.Ignored {
			fmt.Fprintf(&b, "  %s:%d: %s\n", l.File, l.Line, l.Reason)
		}
	}
	return b.String()
}

// JSON renders the report as indented JSON.
func (r RunReport) JSON() ([]byte, error) {
	out, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("encode run report: %w", err)
	}
	return out, nil
}
