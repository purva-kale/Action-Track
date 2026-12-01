package ingest

import (
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"

	"actiontrack/internal/model"
)

// Where a meeting date came from.
const (
	DateSourceHeader      = "header"
	DateSourceFrontMatter = "front_matter"
	DateSourceFilename    = "filename"
	DateSourceNone        = "none"
)

// MeetingDate is the resolved date of a meeting. Date is the zero value when
// no date could be determined (Source is DateSourceNone).
type MeetingDate struct {
	Date   model.Date
	Source string
	Flags  []model.FlagCode
}

var (
	mdFilenameDate = regexp.MustCompile(`^(\d{4}-\d{2}-\d{2})`)
	mdTextualDate  = regexp.MustCompile(`^(?:([A-Za-z]+),?\s+)?(\d{1,2})\s+([A-Za-z]+)\.?,?\s+(\d{4})$`)
)

// ResolveMeetingDate picks the meeting date: the header "Date:" line, else the
// front-matter date, else the date in the filename. A date that is present but
// unparseable falls back to the filename with header_date_fallback; if nothing
// is usable the result carries date_unknown. Dates are never guessed.
func ResolveMeetingDate(filePath string, m Meta) MeetingDate {
	var flags []model.FlagCode

	raw, source := m.HeaderDate, DateSourceHeader
	if raw == "" {
		raw, source = m.FMDate, DateSourceFrontMatter
	}
	if raw != "" {
		d, weekdayMismatch, ok := mdParseDate(raw)
		if ok {
			if weekdayMismatch {
				flags = append(flags, model.FlagWeekdayMismatch)
			}
			return MeetingDate{Date: d, Source: source, Flags: flags}
		}
		if d, ok := mdFilenameToDate(filePath); ok {
			return MeetingDate{Date: d, Source: DateSourceFilename, Flags: []model.FlagCode{model.FlagHeaderDateFallback}}
		}
		return MeetingDate{Source: DateSourceNone, Flags: []model.FlagCode{model.FlagDateUnknown}}
	}

	if d, ok := mdFilenameToDate(filePath); ok {
		return MeetingDate{Date: d, Source: DateSourceFilename}
	}
	return MeetingDate{Source: DateSourceNone, Flags: []model.FlagCode{model.FlagDateUnknown}}
}

func mdFilenameToDate(filePath string) (model.Date, bool) {
	match := mdFilenameDate.FindString(path.Base(filePath))
	if match == "" {
		return model.Date{}, false
	}
	d, err := model.ParseDate(match)
	return d, err == nil
}

// mdParseDate accepts ISO (2026-09-01), "9 September 2026" and
// "Monday, 14 September 2026". weekdayMismatch is true when a weekday name is
// given and does not match the date.
func mdParseDate(s string) (d model.Date, weekdayMismatch, ok bool) {
	s = strings.TrimSpace(s)
	if d, err := model.ParseDate(s); err == nil {
		return d, false, true
	}
	m := mdTextualDate.FindStringSubmatch(s)
	if m == nil {
		return model.Date{}, false, false
	}
	day, _ := strconv.Atoi(m[2])
	year, _ := strconv.Atoi(m[4])
	month, found := mdMonth(m[3])
	if !found {
		return model.Date{}, false, false
	}
	d, err := model.NewDate(year, month, day)
	if err != nil {
		return model.Date{}, false, false
	}
	if m[1] != "" {
		wd, found := mdWeekday(m[1])
		if !found {
			return model.Date{}, false, false
		}
		weekdayMismatch = d.Weekday() != wd
	}
	return d, weekdayMismatch, true
}

func mdMonth(name string) (time.Month, bool) {
	name = strings.ToLower(name)
	for i := time.January; i <= time.December; i++ {
		full := strings.ToLower(i.String())
		if name == full || (len(name) == 3 && name == full[:3]) || (name == "sept" && i == time.September) {
			return i, true
		}
	}
	return 0, false
}

func mdWeekday(name string) (time.Weekday, bool) {
	name = strings.ToLower(name)
	for i := time.Sunday; i <= time.Saturday; i++ {
		full := strings.ToLower(i.String())
		if name == full || (len(name) == 3 && name == full[:3]) {
			return i, true
		}
	}
	return 0, false
}
