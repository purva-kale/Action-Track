// Package dates extracts due phrases from item text and resolves them to
// calendar dates relative to the meeting date. All functions are pure: the
// meeting date and the as-of date are always passed in, never read from a clock
// (except the explicit now() hook in ResolveAsOf).
package dates

import (
	"regexp"
	"strconv"
	"strings"
	"time"

	"actiontrack/internal/model"
)

// Due is the outcome of resolving the due phrase of one item (requirements §4.2).
type Due struct {
	Raw   string // phrase as written (without a leading "by"); empty when missing
	State model.DueState
	Date  model.Date // set only when State is DueResolved
	Flags []model.FlagCode
}

// ---- TASK-021: phrase extraction -------------------------------------------

const (
	reWeekday = `(?:mon(?:day)?|tue(?:s(?:day)?)?|wed(?:nesday)?|thu(?:r(?:s(?:day)?)?)?|fri(?:day)?|sat(?:urday)?|sun(?:day)?)`
	reMonth   = `(?:jan(?:uary)?|feb(?:ruary)?|mar(?:ch)?|apr(?:il)?|may|jun(?:e)?|jul(?:y)?|aug(?:ust)?|sep(?:t(?:ember)?)?|oct(?:ober)?|nov(?:ember)?|dec(?:ember)?)`
	reOrd     = `\d{1,2}(?:st|nd|rd|th)?`
	// reDate matches any phrase body the resolver understands.
	reDate = `(?:\d{4}-\d{2}-\d{2}` +
		`|(?:` + reWeekday + `,? )?` + reOrd + ` ` + reMonth + `(?: \d{4})?` +
		`|(?:` + reWeekday + `,? )?` + reMonth + ` ` + reOrd + `(?:,? \d{4})?` +
		`|end of (?:the )?month|end of next week|eod tomorrow|eod|tomorrow|today` +
		`|next ` + reWeekday + `|` + reWeekday + `)`
)

// Phrase patterns, tried in order against the end of the item text. Group 1 is
// the raw phrase to keep.
var phrasePatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)\b(from ` + reDate + `)$`),
	regexp.MustCompile(`(?i)\b(on ` + reDate + `)$`),
	regexp.MustCompile(`(?i)\b((?:results )?due ` + reDate + `)$`),
	regexp.MustCompile(`(?i)\bby (` + reDate + `)$`),
	regexp.MustCompile(`(?i)\bby (mid-[a-z]+)$`),
	regexp.MustCompile(`(?i)\b(before(?: \S+){1,4})$`),
	regexp.MustCompile(`(?i)\bfor (` + reDate + `)$`),
	regexp.MustCompile(`(?i)\b(for ` + reMonth + `)$`),
	regexp.MustCompile(`(?i)\b(?:by )?(soon)$`),
	regexp.MustCompile(`(?i)\b(tomorrow|today|eod)$`),
}

var reBareCell = regexp.MustCompile(`(?i)^` + reDate + `$`)

// ExtractPhrase finds the due phrase at the end of an item's text (checkbox
// text, ACTION: line or table row). It returns the phrase as written.
func ExtractPhrase(text string) (raw string, found bool) {
	s := strings.TrimSpace(text)
	if strings.HasPrefix(s, "|") {
		cells := strings.Split(strings.Trim(s, "| \t"), "|")
		s = strings.TrimSpace(cells[len(cells)-1])
		if reBareCell.MatchString(s) { // a Due column holds the date on its own
			return s, true
		}
	}
	s = strings.TrimRight(s, " \t.;,")
	for _, re := range phrasePatterns {
		if m := re.FindStringSubmatch(s); m != nil {
			return m[1], true
		}
	}
	return "", false
}

// ---- TASK-022 / 023: resolution --------------------------------------------

var weekdays = map[string]time.Weekday{
	"mon": time.Monday, "tue": time.Tuesday, "wed": time.Wednesday, "thu": time.Thursday,
	"fri": time.Friday, "sat": time.Saturday, "sun": time.Sunday,
}

var months = map[string]time.Month{
	"jan": time.January, "feb": time.February, "mar": time.March, "apr": time.April,
	"may": time.May, "jun": time.June, "jul": time.July, "aug": time.August,
	"sep": time.September, "oct": time.October, "nov": time.November, "dec": time.December,
}

func weekdayOf(word string) (time.Weekday, bool) {
	if len(word) < 3 {
		return 0, false
	}
	w, ok := weekdays[strings.ToLower(word[:3])]
	return w, ok
}

func monthOf(word string) (time.Month, bool) {
	if len(word) < 3 {
		return 0, false
	}
	m, ok := months[strings.ToLower(word[:3])]
	return m, ok
}

var (
	reISO       = regexp.MustCompile(`(?i)^(\d{4}-\d{2}-\d{2})$`)
	reDayMonth  = regexp.MustCompile(`(?i)^(?:(` + reWeekday + `),? )?(\d{1,2})(?:st|nd|rd|th)? (` + reMonth + `)(?: (\d{4}))?$`)
	reMonthDay  = regexp.MustCompile(`(?i)^(?:(` + reWeekday + `),? )?(` + reMonth + `) (\d{1,2})(?:st|nd|rd|th)?(?:,? (\d{4}))?$`)
	reNextDay   = regexp.MustCompile(`(?i)^next (` + reWeekday + `)$`)
	reBareDay   = regexp.MustCompile(`(?i)^(` + reWeekday + `)$`)
	reMonthOnly = regexp.MustCompile(`(?i)^` + reMonth + `$`)
	reMid       = regexp.MustCompile(`(?i)^mid-[a-z]+$`)
)

// ResolveDue resolves a raw phrase against the meeting date. A zero meeting
// date means "unknown": relative phrases and year-less dates stay unresolved.
// An empty raw phrase is a Missing due date. It never guesses.
func ResolveDue(raw string, meeting model.Date) Due {
	d := Due{Raw: raw}
	phrase := strings.TrimSpace(raw)
	if phrase == "" {
		d.State = model.DueMissing
		return d
	}
	low := strings.ToLower(phrase)

	unresolved := func(flag model.FlagCode) Due {
		d.State = model.DueUnresolved
		d.Flags = append(d.Flags, flag)
		return d
	}

	switch {
	case strings.HasPrefix(low, "from "):
		return unresolved(model.FlagStartOnly) // start date, not a deadline (S-3)
	case strings.HasPrefix(low, "before"):
		return unresolved(model.FlagEventRelative)
	case reMid.MatchString(phrase), low == "soon":
		return unresolved(model.FlagDateUnresolved)
	}

	body := phrase
	for _, p := range []string{"on ", "results due ", "due ", "for "} {
		if strings.HasPrefix(low, p) {
			body = phrase[len(p):]
			break
		}
	}
	if reMonthOnly.MatchString(body) {
		return unresolved(model.FlagDateUnresolved)
	}

	date, flags, state := resolveBody(strings.TrimSpace(body), meeting)
	d.State, d.Date = state, date
	d.Flags = append(d.Flags, flags...)
	return d
}

func resolveBody(body string, meeting model.Date) (model.Date, []model.FlagCode, model.DueState) {
	fail := func(flags ...model.FlagCode) (model.Date, []model.FlagCode, model.DueState) {
		return model.Date{}, flags, model.DueUnresolved
	}
	low := strings.ToLower(body)

	// Explicit dates (no meeting date needed unless the year is missing).
	if m := reISO.FindStringSubmatch(body); m != nil {
		dt, err := model.ParseDate(m[1])
		if err != nil {
			return fail(model.FlagDateUnresolved)
		}
		return dt, nil, model.DueResolved
	}
	var wd, dayS, monS, yearS string
	if m := reDayMonth.FindStringSubmatch(body); m != nil {
		wd, dayS, monS, yearS = m[1], m[2], m[3], m[4]
	} else if m := reMonthDay.FindStringSubmatch(body); m != nil {
		wd, monS, dayS, yearS = m[1], m[2], m[3], m[4]
	}
	if dayS != "" {
		return resolveExplicit(wd, dayS, monS, yearS, meeting)
	}

	// Everything below is relative to the meeting date.
	if meeting.IsZero() {
		return fail(model.FlagDateUnknown)
	}
	switch low {
	case "tomorrow":
		return meeting.AddDays(1), nil, model.DueResolved
	case "today", "eod":
		return meeting, nil, model.DueResolved
	case "eod tomorrow":
		return meeting.AddDays(1), nil, model.DueResolved
	case "end of month", "end of the month":
		return meeting.EndOfMonth(), nil, model.DueResolved
	case "end of next week":
		return meeting.FridayOfNextWeek(), nil, model.DueResolved
	}
	if m := reNextDay.FindStringSubmatch(body); m != nil {
		w, _ := weekdayOf(m[1])
		return meeting.WeekdayInNextWeek(w), nil, model.DueResolved
	}
	if m := reBareDay.FindStringSubmatch(body); m != nil {
		w, _ := weekdayOf(m[1])
		return meeting.NextWeekdayAfter(w), nil, model.DueResolved
	}
	return fail(model.FlagDateUnresolved)
}

func resolveExplicit(wd, dayS, monS, yearS string, meeting model.Date) (model.Date, []model.FlagCode, model.DueState) {
	fail := func(flag model.FlagCode) (model.Date, []model.FlagCode, model.DueState) {
		return model.Date{}, []model.FlagCode{flag}, model.DueUnresolved
	}
	day, _ := strconv.Atoi(dayS)
	mon, ok := monthOf(monS)
	if !ok {
		return fail(model.FlagDateUnresolved)
	}
	var date model.Date
	var err error
	if yearS != "" {
		year, _ := strconv.Atoi(yearS)
		date, err = model.NewDate(year, mon, day)
	} else {
		if meeting.IsZero() {
			return fail(model.FlagDateUnknown) // year cannot be inferred
		}
		date, err = model.NewDate(meeting.Year(), mon, day)
		// Year rollover (TC-DUE-26): a year-less date more than half a year
		// behind the meeting is taken as next year's.
		if err == nil && date.Before(meeting.AddDays(-183)) {
			date, err = model.NewDate(meeting.Year()+1, mon, day)
		}
	}
	if err != nil {
		return fail(model.FlagDateUnresolved)
	}
	var flags []model.FlagCode
	if wd != "" {
		if w, _ := weekdayOf(wd); w != date.Weekday() {
			flags = append(flags, model.FlagWeekdayMismatch) // explicit date wins
		}
	}
	return date, flags, model.DueResolved
}

// ResolveText extracts the phrase from item text and resolves it.
func ResolveText(text string, meeting model.Date) Due {
	raw, _ := ExtractPhrase(text)
	return ResolveDue(raw, meeting)
}

// ---- TASK-024: overdue and as-of -------------------------------------------

// IsOverdue reports whether an item is overdue: not done, due date resolved and
// strictly before asOf. Missing and unresolved dates are never overdue.
func IsOverdue(done bool, state model.DueState, due, asOf model.Date) bool {
	return !done && state == model.DueResolved && due.Before(asOf)
}

// ResolveAsOf returns the as-of date: the parsed --as-of value if given,
// otherwise today according to now (injected so tests never read the clock).
func ResolveAsOf(flag string, now func() time.Time) (model.Date, error) {
	if strings.TrimSpace(flag) == "" {
		return model.DateFromTime(now()), nil
	}
	d, err := model.ParseDate(strings.TrimSpace(flag))
	if err != nil {
		return model.Date{}, errAsOf(flag, err)
	}
	return d, nil
}
