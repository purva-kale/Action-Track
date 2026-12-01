package model

// Confidence says how sure the parser is that a line is an action item.
type Confidence string

const (
	ConfidenceHigh Confidence = "high"
	ConfidenceLow  Confidence = "low"
)

// Valid reports whether c is a known confidence value.
func (c Confidence) Valid() bool { return c == ConfidenceHigh || c == ConfidenceLow }

// Status is the completion state of an item or chain.
type Status string

const (
	StatusOpen Status = "open"
	StatusDone Status = "done"
)

// Valid reports whether s is a known status value.
func (s Status) Valid() bool { return s == StatusOpen || s == StatusDone }

// DueState records what is known about an item's due date (requirements §4.2).
type DueState string

const (
	DueMissing    DueState = "missing"    // no due phrase in the note
	DueResolved   DueState = "resolved"   // phrase resolved to a calendar date
	DueUnresolved DueState = "unresolved" // phrase present but not resolvable; never guessed
)

// Valid reports whether d is a known due-state value.
func (d DueState) Valid() bool {
	return d == DueMissing || d == DueResolved || d == DueUnresolved
}

// Kind is the syntactic form an item was extracted from.
type Kind string

const (
	KindCheckbox Kind = "checkbox"
	KindTable    Kind = "table"
	KindAction   Kind = "action"
)

// Valid reports whether k is a known kind value.
func (k Kind) Valid() bool { return k == KindCheckbox || k == KindTable || k == KindAction }

// PersonRef identifies a resolved owner.
type PersonRef struct {
	Name string
}

// Meeting is one ingested note file's metadata.
type Meeting struct {
	File        string
	Title       string
	Date        *Date
	DateUnknown bool
	Attendees   []string
	Flags       []Flag
}

// RawItem is an item straight from the parser, before owner/date resolution.
type RawItem struct {
	File       string
	Line       int
	Text       string
	OwnerRaw   string
	DueRaw     string
	Done       bool
	Confidence Confidence
	Section    string
	Kind       Kind
}

// Item is a resolved action item.
type Item struct {
	ID      string
	Key     string
	ChainID string
	Meeting Meeting
	RawItem
	Owners        []PersonRef
	Unresolved    []string // candidate names when the owner is unresolved
	Helpers       []string
	Due           *Date
	DueState      DueState
	Status        Status
	Flags         []Flag
	SourceRemoved bool
}

// Chain groups repeated commitments across meetings.
type Chain struct {
	ID     string
	Items  []Item
	Status Status
	Owners []PersonRef
	Due    *Date
	Title  string
}
