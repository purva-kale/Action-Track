package model

import (
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"time"
)

const dateLayout = "2006-01-02"

// Date is a calendar date without time or time zone. The zero value is
// invalid; use IsZero to detect it.
type Date struct {
	year  int
	month time.Month
	day   int
}

// NewDate builds a Date, rejecting values that are not real calendar days.
func NewDate(year int, month time.Month, day int) (Date, error) {
	t := time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
	if t.Year() != year || t.Month() != month || t.Day() != day || year < 1 || year > 9999 {
		return Date{}, fmt.Errorf("invalid date %04d-%02d-%02d", year, int(month), day)
	}
	return Date{year, month, day}, nil
}

// ParseDate parses a strict ISO YYYY-MM-DD date.
func ParseDate(s string) (Date, error) {
	t, err := time.Parse(dateLayout, s)
	if err != nil {
		return Date{}, fmt.Errorf("parse date %q: %w", s, err)
	}
	return fromTime(t), nil
}

// MustDate parses an ISO date and panics on error; intended for tests and constants.
func MustDate(s string) Date {
	d, err := ParseDate(s)
	if err != nil {
		panic(err)
	}
	return d
}

// DateFromTime returns the calendar date of t in t's own location.
func DateFromTime(t time.Time) Date { return Date{t.Year(), t.Month(), t.Day()} }

func fromTime(t time.Time) Date { return Date{t.Year(), t.Month(), t.Day()} }

func (d Date) t() time.Time {
	return time.Date(d.year, d.month, d.day, 0, 0, 0, 0, time.UTC)
}

// IsZero reports whether d is the unset zero value.
func (d Date) IsZero() bool { return d == Date{} }

// Year, Month and Day expose the components.
func (d Date) Year() int         { return d.year }
func (d Date) Month() time.Month { return d.month }
func (d Date) Day() int          { return d.day }

// String formats as ISO YYYY-MM-DD; the zero value formats as "".
func (d Date) String() string {
	if d.IsZero() {
		return ""
	}
	return d.t().Format(dateLayout)
}

// Compare returns -1, 0 or +1.
func (d Date) Compare(o Date) int {
	switch {
	case d.t().Before(o.t()):
		return -1
	case d.t().After(o.t()):
		return 1
	}
	return 0
}

func (d Date) Before(o Date) bool { return d.Compare(o) < 0 }
func (d Date) After(o Date) bool  { return d.Compare(o) > 0 }
func (d Date) Equal(o Date) bool  { return d == o }

// AddDays returns d shifted by n days (n may be negative).
func (d Date) AddDays(n int) Date { return fromTime(d.t().AddDate(0, 0, n)) }

// Weekday returns the day of the week.
func (d Date) Weekday() time.Weekday { return d.t().Weekday() }

// EndOfMonth returns the last day of d's month.
func (d Date) EndOfMonth() Date {
	return fromTime(time.Date(d.year, d.month+1, 0, 0, 0, 0, 0, time.UTC))
}

// WeekStart returns the Monday of d's Monday–Sunday week.
func (d Date) WeekStart() Date {
	return d.AddDays(-((int(d.Weekday()) + 6) % 7))
}

// WeekEnd returns the Sunday of d's Monday–Sunday week.
func (d Date) WeekEnd() Date { return d.WeekStart().AddDays(6) }

// WeekdayInWeek returns the given weekday within d's Monday–Sunday week.
func (d Date) WeekdayInWeek(w time.Weekday) Date {
	return d.WeekStart().AddDays((int(w) + 6) % 7)
}

// WeekdayInNextWeek returns the given weekday in the Monday–Sunday week
// following d's week ("next Tuesday", S-1).
func (d Date) WeekdayInNextWeek(w time.Weekday) Date {
	return d.WeekdayInWeek(w).AddDays(7)
}

// FridayOfNextWeek returns the Friday of the following week ("end of next week", S-2).
func (d Date) FridayOfNextWeek() Date { return d.WeekdayInNextWeek(time.Friday) }

// NextWeekdayAfter returns the first given weekday strictly after d.
func (d Date) NextWeekdayAfter(w time.Weekday) Date {
	n := (int(w) - int(d.Weekday()) + 7) % 7
	if n == 0 {
		n = 7
	}
	return d.AddDays(n)
}

// MarshalJSON encodes as an ISO string, or null for the zero value.
func (d Date) MarshalJSON() ([]byte, error) {
	if d.IsZero() {
		return []byte("null"), nil
	}
	return json.Marshal(d.String())
}

// UnmarshalJSON decodes an ISO string or null.
func (d *Date) UnmarshalJSON(b []byte) error {
	if string(b) == "null" {
		*d = Date{}
		return nil
	}
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return fmt.Errorf("decode date: %w", err)
	}
	p, err := ParseDate(s)
	if err != nil {
		return err
	}
	*d = p
	return nil
}

// Value implements driver.Valuer; the zero value is stored as NULL.
func (d Date) Value() (driver.Value, error) {
	if d.IsZero() {
		return nil, nil
	}
	return d.String(), nil
}

// Scan implements sql.Scanner for NULL, string, []byte and time.Time.
func (d *Date) Scan(src any) error {
	switch v := src.(type) {
	case nil:
		*d = Date{}
	case string:
		p, err := ParseDate(v)
		if err != nil {
			return err
		}
		*d = p
	case []byte:
		p, err := ParseDate(string(v))
		if err != nil {
			return err
		}
		*d = p
	case time.Time:
		*d = fromTime(v)
	default:
		return fmt.Errorf("scan date: unsupported type %T", src)
	}
	return nil
}
