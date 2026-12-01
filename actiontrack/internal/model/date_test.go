package model

import (
	"encoding/json"
	"testing"
	"time"
)

func TestParseDate(t *testing.T) {
	tests := []struct {
		in      string
		want    string
		wantErr bool
	}{
		{"2026-09-01", "2026-09-01", false},
		{"2028-02-29", "2028-02-29", false},
		{"2027-02-29", "", true},
		{"2026-13-01", "", true},
		{"2026-09-31", "", true},
		{"2026-9-1", "", true},
		{"", "", true},
		{"garbage", "", true},
	}
	for _, tc := range tests {
		d, err := ParseDate(tc.in)
		if (err != nil) != tc.wantErr {
			t.Errorf("ParseDate(%q) err = %v, wantErr %v", tc.in, err, tc.wantErr)
			continue
		}
		if err == nil && d.String() != tc.want {
			t.Errorf("ParseDate(%q) = %s, want %s", tc.in, d, tc.want)
		}
	}
}

func TestNewDateRejectsInvalid(t *testing.T) {
	if _, err := NewDate(2026, time.February, 30); err == nil {
		t.Error("expected error for 2026-02-30")
	}
	if _, err := NewDate(2028, time.February, 29); err != nil {
		t.Errorf("2028-02-29 should be valid: %v", err)
	}
}

func TestAddDays(t *testing.T) {
	tests := []struct {
		in   string
		n    int
		want string
	}{
		{"2028-02-28", 1, "2028-02-29"},
		{"2028-02-29", 1, "2028-03-01"},
		{"2027-02-28", 1, "2027-03-01"},
		{"2026-12-31", 1, "2027-01-01"},
		{"2027-01-01", -1, "2026-12-31"},
		{"2026-09-01", 0, "2026-09-01"},
		{"2026-09-01", 30, "2026-10-01"},
	}
	for _, tc := range tests {
		if got := MustDate(tc.in).AddDays(tc.n); got.String() != tc.want {
			t.Errorf("%s+%d = %s, want %s", tc.in, tc.n, got, tc.want)
		}
	}
}

func TestWeekday(t *testing.T) {
	tests := []struct {
		in   string
		want time.Weekday
	}{
		{"2026-09-01", time.Tuesday},
		{"2026-10-05", time.Monday},
		{"2026-10-11", time.Sunday},
		{"2028-02-29", time.Tuesday},
	}
	for _, tc := range tests {
		if got := MustDate(tc.in).Weekday(); got != tc.want {
			t.Errorf("Weekday(%s) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

func TestEndOfMonth(t *testing.T) {
	tests := []struct{ in, want string }{
		{"2026-09-15", "2026-09-30"},
		{"2026-12-01", "2026-12-31"},
		{"2028-02-10", "2028-02-29"},
		{"2027-02-10", "2027-02-28"},
	}
	for _, tc := range tests {
		if got := MustDate(tc.in).EndOfMonth(); got.String() != tc.want {
			t.Errorf("EndOfMonth(%s) = %s, want %s", tc.in, got, tc.want)
		}
	}
}

func TestWeekHelpers(t *testing.T) {
	tests := []struct {
		name string
		in   string
		got  func(Date) Date
		want string
	}{
		{"start from Monday", "2026-10-05", Date.WeekStart, "2026-10-05"},
		{"start from Sunday", "2026-10-11", Date.WeekStart, "2026-10-05"},
		{"start from Wednesday", "2026-10-07", Date.WeekStart, "2026-10-05"},
		{"end from Monday", "2026-10-05", Date.WeekEnd, "2026-10-11"},
		{"end from Sunday", "2026-10-11", Date.WeekEnd, "2026-10-11"},
		{"start across year", "2027-01-01", Date.WeekStart, "2026-12-28"},
		// S-1: said Mon 2026-10-05, "next Tuesday" -> 2026-10-13.
		{"next Tuesday from Monday", "2026-10-05", func(d Date) Date { return d.WeekdayInNextWeek(time.Tuesday) }, "2026-10-13"},
		{"next Tuesday from Sunday", "2026-10-11", func(d Date) Date { return d.WeekdayInNextWeek(time.Tuesday) }, "2026-10-13"},
		{"next Monday from Sunday", "2026-10-11", func(d Date) Date { return d.WeekdayInNextWeek(time.Monday) }, "2026-10-12"},
		{"next Sunday from Monday", "2026-10-05", func(d Date) Date { return d.WeekdayInNextWeek(time.Sunday) }, "2026-10-18"},
		// S-2: Friday of the following week.
		{"end of next week from Wednesday", "2026-10-07", Date.FridayOfNextWeek, "2026-10-16"},
		{"end of next week from Sunday", "2026-10-11", Date.FridayOfNextWeek, "2026-10-16"},
		{"end of next week year rollover", "2026-12-30", Date.FridayOfNextWeek, "2027-01-08"},
		// First weekday strictly after the date.
		{"by Friday from Tuesday", "2026-09-01", func(d Date) Date { return d.NextWeekdayAfter(time.Friday) }, "2026-09-04"},
		{"by Friday from Friday", "2026-09-04", func(d Date) Date { return d.NextWeekdayAfter(time.Friday) }, "2026-09-11"},
		{"by Monday from Thursday", "2026-10-08", func(d Date) Date { return d.NextWeekdayAfter(time.Monday) }, "2026-10-12"},
	}
	for _, tc := range tests {
		if got := tc.got(MustDate(tc.in)); got.String() != tc.want {
			t.Errorf("%s: got %s, want %s", tc.name, got, tc.want)
		}
	}
}

func TestCompare(t *testing.T) {
	a, b := MustDate("2026-09-01"), MustDate("2026-09-02")
	if a.Compare(b) != -1 || b.Compare(a) != 1 || a.Compare(a) != 0 {
		t.Error("Compare wrong")
	}
	if !a.Before(b) || a.After(b) || !b.After(a) || !a.Equal(a) || a.Equal(b) {
		t.Error("Before/After/Equal wrong")
	}
}

func TestZeroDate(t *testing.T) {
	var z Date
	if !z.IsZero() || z.String() != "" {
		t.Error("zero date misbehaves")
	}
	if MustDate("2026-09-01").IsZero() {
		t.Error("real date reported zero")
	}
}

func TestJSON(t *testing.T) {
	type wrap struct {
		D Date `json:"d"`
	}
	b, err := json.Marshal(wrap{MustDate("2026-09-01")})
	if err != nil || string(b) != `{"d":"2026-09-01"}` {
		t.Fatalf("marshal = %s, %v", b, err)
	}
	var w wrap
	if err := json.Unmarshal(b, &w); err != nil || w.D != MustDate("2026-09-01") {
		t.Fatalf("unmarshal = %v, %v", w, err)
	}
	if b, _ := json.Marshal(wrap{}); string(b) != `{"d":null}` {
		t.Errorf("zero marshal = %s", b)
	}
	if err := json.Unmarshal([]byte(`{"d":null}`), &w); err != nil || !w.D.IsZero() {
		t.Errorf("null unmarshal = %v, %v", w, err)
	}
	for _, bad := range []string{`{"d":"2026-02-30"}`, `{"d":5}`, `{"d":"x"}`} {
		if err := json.Unmarshal([]byte(bad), &w); err == nil {
			t.Errorf("expected error for %s", bad)
		}
	}
}

func TestSQLValueScan(t *testing.T) {
	d := MustDate("2026-09-01")
	v, err := d.Value()
	if err != nil || v != "2026-09-01" {
		t.Fatalf("Value = %v, %v", v, err)
	}
	if v, _ := (Date{}).Value(); v != nil {
		t.Errorf("zero Value = %v, want nil", v)
	}
	srcs := []any{"2026-09-01", []byte("2026-09-01"), time.Date(2026, 9, 1, 13, 0, 0, 0, time.UTC)}
	for _, s := range srcs {
		var got Date
		if err := got.Scan(s); err != nil || got != d {
			t.Errorf("Scan(%T) = %v, %v", s, got, err)
		}
	}
	got := d
	if err := got.Scan(nil); err != nil || !got.IsZero() {
		t.Errorf("Scan(nil) = %v, %v", got, err)
	}
	if err := got.Scan(42); err == nil {
		t.Error("Scan(int) should fail")
	}
	if err := got.Scan("2026-02-30"); err == nil {
		t.Error("Scan invalid should fail")
	}
}
