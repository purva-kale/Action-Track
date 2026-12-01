package model

// FlagCode identifies a kind of flag raised on an item or meeting.
type FlagCode string

// Flag codes. The last group are the spellings used in the draft golden file
// (testdata/golden/items.json) that differ from the names in modules §1.
const (
	FlagOwnerUnresolved    FlagCode = "owner_unresolved"
	FlagPossibleDuplicate  FlagCode = "possible_duplicate"
	FlagLowConfidence      FlagCode = "low_confidence"
	FlagOwnerNotAttendee   FlagCode = "owner_not_attendee"
	FlagWeekdayMismatch    FlagCode = "weekday_mismatch"
	FlagSourceRemoved      FlagCode = "source_removed"
	FlagReopened           FlagCode = "reopened"
	FlagHeaderDateFallback FlagCode = "header_date_fallback"
	FlagDateUnknown        FlagCode = "date_unknown"
	FlagDateUnresolved     FlagCode = "date_unresolved"
	FlagStartOnly          FlagCode = "start_only"
	FlagEventRelative      FlagCode = "event_relative"

	// Golden-file spellings; naming to be settled at golden review (G1).
	FlagUnresolvedDate FlagCode = "unresolved_date"
	FlagWeekdayChecked FlagCode = "weekday_checked"
)

var knownFlags = map[FlagCode]bool{
	FlagOwnerUnresolved: true, FlagPossibleDuplicate: true, FlagLowConfidence: true,
	FlagOwnerNotAttendee: true, FlagWeekdayMismatch: true, FlagSourceRemoved: true,
	FlagReopened: true, FlagHeaderDateFallback: true, FlagDateUnknown: true,
	FlagDateUnresolved: true, FlagStartOnly: true, FlagEventRelative: true,
	FlagUnresolvedDate: true, FlagWeekdayChecked: true,
}

// Valid reports whether c is a known flag code.
func (c FlagCode) Valid() bool { return knownFlags[c] }

// Flag is a coded note attached to an item or meeting.
type Flag struct {
	Code    FlagCode
	Message string
}
