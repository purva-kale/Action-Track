package dates

import (
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"actiontrack/internal/model"
	"actiontrack/internal/testutil"
)

func d(s string) model.Date { return model.MustDate(s) }

func hasFlag(fs []model.FlagCode, f model.FlagCode) bool {
	for _, x := range fs {
		if x == f {
			return true
		}
	}
	return false
}

func TestExtractPhrase(t *testing.T) {
	tests := []struct {
		text, raw string
		found     bool
	}{
		{"Priya to send the revised quote to Acme by Friday", "Friday", true},
		{"Rahul to set up staging by 2026-09-08", "2026-09-08", true},
		{"Priya N. to send revised quote to Acme — by Friday", "Friday", true},
		{"Sam to cut cloud costs by 10% — proposal by 2026-10-09", "2026-10-09", true},
		{"Anita to finalise copy by Wed 16 Sep", "Wed 16 Sep", true},
		{"Sam to schedule cutover for Saturday 10 Oct", "Saturday 10 Oct", true},
		{"Karan to freeze invoice edits from 9 Oct", "from 9 Oct", true},
		{"Meera to demo the portal to Acme on 2026-10-14", "on 2026-10-14", true},
		{"Lena to run the customer survey, results due 15 October", "results due 15 October", true},
		{"Meera to finalise targets by Oct 3rd", "Oct 3rd", true},
		{"Sam to propose the on-call rotation by mid-October", "mid-October", true},
		{"Sam to snapshot the production DB before cutover", "before cutover", true},
		{"Everyone to review the prototype before the next review", "before the next review", true},
		{"Lena to schedule the quarterly business review for November", "for November", true},
		{"Sam to write the postmortem by EOD tomorrow", "EOD tomorrow", true},
		{"Karan to circulate the offsite summary tomorrow", "tomorrow", true},
		{"Priya to draft the test plan by end of next week", "end of next week", true},
		{"Rahul to start SSO spike by next Tuesday", "next Tuesday", true},
		{"| Anita | Refresh the brand kit | 2026-10-09 |", "2026-10-09", true},
		{"Sam to chase the vendor", "", false},
		{"Sam to confirm cloud budget with finance", "", false},
		{"", "", false},
	}
	for _, tt := range tests {
		raw, found := ExtractPhrase(tt.text)
		if raw != tt.raw || found != tt.found {
			t.Errorf("ExtractPhrase(%q) = %q,%v; want %q,%v", tt.text, raw, found, tt.raw, tt.found)
		}
	}
}

func TestResolveDue(t *testing.T) {
	tests := []struct {
		id      string
		meeting string // "" = unknown
		raw     string
		state   model.DueState
		due     string
		flag    model.FlagCode // expected flag, "" = none required
	}{
		{"TC-DUE-01", "2026-09-01", "Friday", model.DueResolved, "2026-09-04", ""},
		{"TC-DUE-02", "2026-09-01", "Thursday", model.DueResolved, "2026-09-03", ""},
		{"TC-DUE-03", "2026-09-01", "2026-09-08", model.DueResolved, "2026-09-08", ""},
		{"TC-DUE-04", "2026-09-03", "10 Sep", model.DueResolved, "2026-09-10", ""},
		{"TC-DUE-05", "2026-09-03", "Monday", model.DueResolved, "2026-09-07", ""},
		{"TC-DUE-06", "2026-09-03", "end of next week", model.DueResolved, "2026-09-11", ""},
		{"TC-DUE-07", "2026-09-08", "Wed", model.DueResolved, "2026-09-09", ""},
		{"TC-DUE-08", "2026-09-10", "tomorrow", model.DueResolved, "2026-09-11", ""},
		{"TC-DUE-09", "2026-09-14", "Wed 16 Sep", model.DueResolved, "2026-09-16", ""},
		{"TC-DUE-10", "2026-09-14", "end of month", model.DueResolved, "2026-09-30", ""},
		{"TC-DUE-10b", "2026-09-14", "end of the month", model.DueResolved, "2026-09-30", ""},
		{"TC-DUE-11", "2026-09-21", "EOD tomorrow", model.DueResolved, "2026-09-22", ""},
		{"TC-DUE-12", "2026-09-30", "Oct 3rd", model.DueResolved, "2026-10-03", ""},
		{"TC-DUE-13", "2026-09-30", "Friday", model.DueResolved, "2026-10-02", ""},
		{"TC-DUE-14", "2026-09-30", "mid-October", model.DueUnresolved, "", model.FlagDateUnresolved},
		{"TC-DUE-15", "2026-09-30", "results due 15 October", model.DueResolved, "2026-10-15", ""},
		{"TC-DUE-16", "2026-10-02", "Wednesday", model.DueResolved, "2026-10-07", ""},
		{"TC-DUE-17", "2026-10-05", "next Tuesday", model.DueResolved, "2026-10-13", ""},
		{"TC-DUE-18a", "2026-10-06", "tomorrow", model.DueResolved, "2026-10-07", ""},
		{"TC-DUE-18b", "2026-10-06", "Thursday", model.DueResolved, "2026-10-08", ""},
		{"TC-DUE-19", "2026-10-06", "on 2026-10-14", model.DueResolved, "2026-10-14", ""},
		{"TC-DUE-20", "2026-09-29", "from 9 Oct", model.DueUnresolved, "", model.FlagStartOnly},
		{"TC-DUE-21", "2026-10-08", "EOD", model.DueResolved, "2026-10-08", ""},
		{"TC-DUE-22", "2026-10-03", "Friday", model.DueResolved, "2026-10-09", ""},
		{"TC-DUE-23", "", "Friday", model.DueUnresolved, "", model.FlagDateUnknown},
		{"TC-DUE-24", "2026-09-04", "Friday", model.DueResolved, "2026-09-11", ""},
		{"TC-DUE-25", "2026-09-14", "Thu 16 Sep", model.DueResolved, "2026-09-16", model.FlagWeekdayMismatch},
		{"TC-DUE-26", "2026-12-20", "5 Jan", model.DueResolved, "2027-01-05", ""},
		{"TC-DUE-27", "2028-02-10", "end of month", model.DueResolved, "2028-02-29", ""},
		{"TC-DUE-28", "2026-09-01", "", model.DueMissing, "", ""},
		{"event-relative", "2026-09-03", "before cutover", model.DueUnresolved, "", model.FlagEventRelative},
		{"for-month", "2026-10-14", "for November", model.DueUnresolved, "", model.FlagDateUnresolved},
		{"soon", "2026-10-14", "soon", model.DueUnresolved, "", model.FlagDateUnresolved},
		{"explicit-no-meeting", "", "2026-09-08", model.DueResolved, "2026-09-08", ""},
		{"year-needs-meeting", "", "10 Sep", model.DueUnresolved, "", model.FlagDateUnknown},
		{"explicit-year", "", "10 Sep 2027", model.DueResolved, "2027-09-10", ""},
		{"invalid-date", "2026-09-01", "31 Feb", model.DueUnresolved, "", model.FlagDateUnresolved},
		{"garbage", "2026-09-01", "whenever", model.DueUnresolved, "", model.FlagDateUnresolved},
		{"on-prefix-weekday", "2026-09-01", "on Monday", model.DueResolved, "2026-09-07", ""},
		{"for-saturday", "2026-09-29", "Saturday 10 Oct", model.DueResolved, "2026-10-10", ""},
	}
	for _, tt := range tests {
		t.Run(tt.id, func(t *testing.T) {
			var meeting model.Date
			if tt.meeting != "" {
				meeting = d(tt.meeting)
			}
			got := ResolveDue(tt.raw, meeting)
			if got.State != tt.state {
				t.Fatalf("state = %q, want %q", got.State, tt.state)
			}
			if got.Raw != tt.raw {
				t.Errorf("raw = %q, want %q", got.Raw, tt.raw)
			}
			if tt.due != "" && got.Date != d(tt.due) {
				t.Errorf("date = %v, want %s", got.Date, tt.due)
			}
			if tt.due == "" && !got.Date.IsZero() {
				t.Errorf("date = %v, want none (never guessed)", got.Date)
			}
			if tt.flag != "" && !hasFlag(got.Flags, tt.flag) {
				t.Errorf("flags = %v, want %q", got.Flags, tt.flag)
			}
			if tt.flag == "" && tt.state == model.DueResolved && len(got.Flags) != 0 {
				t.Errorf("unexpected flags %v", got.Flags)
			}
		})
	}
}

func TestIsOverdue(t *testing.T) {
	asOf := d("2026-10-10")
	tests := []struct {
		name  string
		done  bool
		state model.DueState
		due   string
		want  bool
	}{
		{"before as-of", false, model.DueResolved, "2026-10-09", true},
		{"due today is not overdue", false, model.DueResolved, "2026-10-10", false},
		{"future", false, model.DueResolved, "2026-10-11", false},
		{"done is never overdue", true, model.DueResolved, "2026-10-01", false},
		{"missing never overdue", false, model.DueMissing, "", false},
		{"unresolved never overdue", false, model.DueUnresolved, "", false},
	}
	for _, tt := range tests {
		var due model.Date
		if tt.due != "" {
			due = d(tt.due)
		}
		if got := IsOverdue(tt.done, tt.state, due, asOf); got != tt.want {
			t.Errorf("%s: IsOverdue = %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestResolveAsOf(t *testing.T) {
	clock := testutil.NewClock(2026, time.December, 1)
	got, err := ResolveAsOf("", clock.Now)
	if err != nil || got != d("2026-12-01") {
		t.Errorf("default = %v, %v; want 2026-12-01", got, err)
	}
	got, err = ResolveAsOf("2026-10-10", clock.Now)
	if err != nil || got != d("2026-10-10") {
		t.Errorf("override = %v, %v", got, err)
	}
	for _, bad := range []string{"10/10/2026", "2026-13-01", "tomorrow", "2026-02-30"} {
		if _, err := ResolveAsOf(bad, clock.Now); err == nil {
			t.Errorf("ResolveAsOf(%q): expected error", bad)
		}
	}
}

type goldenItem struct {
	Line   int      `json:"line"`
	Due    string   `json:"due"`
	DueRaw string   `json:"due_raw"`
	Flags  []string `json:"flags"`
}

// Every golden item: the raw phrase, resolved date and state must match,
// reading the item text from a temp copy of the notes at the golden line.
func TestMatchesGolden(t *testing.T) {
	raw, err := os.ReadFile("../../testdata/golden/items.json")
	if err != nil {
		t.Fatal(err)
	}
	var golden struct {
		Files map[string]struct {
			Date  string       `json:"date"`
			Items []goldenItem `json:"items"`
		} `json:"files"`
	}
	if err := json.Unmarshal(raw, &golden); err != nil {
		t.Fatal(err)
	}
	dir := testutil.TempFixtureDir(t)
	var items, resolved, unresolved, missing int
	for stem, f := range golden.Files {
		note, err := os.ReadFile(dir + "/" + stem + ".md")
		if err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(strings.ReplaceAll(string(note), "\r\n", "\n"), "\n")
		var meeting model.Date
		if f.Date != "" {
			meeting = d(f.Date)
		}
		for _, it := range f.Items {
			items++
			text := lines[it.Line-1]
			got := ResolveText(text, meeting)
			where := stem + ":" + strconv.Itoa(it.Line)
			if got.Raw != it.DueRaw {
				t.Errorf("%s: raw = %q, golden %q (%s)", where, got.Raw, it.DueRaw, strings.TrimSpace(text))
				continue
			}
			switch {
			case it.DueRaw == "":
				missing++
				if got.State != model.DueMissing {
					t.Errorf("%s: state = %q, want missing", where, got.State)
				}
			case it.Due != "":
				resolved++
				if got.State != model.DueResolved || got.Date != d(it.Due) {
					t.Errorf("%s: got %q %v, golden %s", where, got.State, got.Date, it.Due)
				}
			default:
				unresolved++
				if got.State != model.DueUnresolved || !got.Date.IsZero() {
					t.Errorf("%s: got %q %v, golden unresolved", where, got.State, got.Date)
				}
			}
			for _, gf := range it.Flags {
				switch gf {
				case "event_relative", "start_only", "date_unknown":
					if !hasFlag(got.Flags, model.FlagCode(gf)) {
						t.Errorf("%s: missing flag %q, got %v", where, gf, got.Flags)
					}
				}
			}
		}
	}
	t.Logf("items=%d resolved=%d unresolved=%d missing=%d", items, resolved, unresolved, missing)
	if items != 119 || resolved != 76 || unresolved != 7 || missing != 36 {
		t.Errorf("counts items/resolved/unresolved/missing = %d/%d/%d/%d, want 119/76/7/36", items, resolved, unresolved, missing)
	}
}
