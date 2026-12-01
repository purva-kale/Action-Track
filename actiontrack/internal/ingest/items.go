package ingest

import (
	"regexp"
	"strings"

	"actiontrack/internal/model"
)

var (
	exCheckbox = regexp.MustCompile(`^\s*[-*+]\s+\[([ xX])\]\s*(.*)$`)
	exAction   = regexp.MustCompile(`^\s*ACTION:\s*(.*)$`)
	exAtOwner  = regexp.MustCompile(`^(@[\w.-]+)\s*:\s*(.*)$`)
	exBy       = regexp.MustCompile(`(?i) by `)
)

// exMaxOwnerWords bounds the owner phrase so "Send the quotes to Acme" is not
// read as owner "Send the quotes". Owner resolution validates the phrase later.
const exMaxOwnerWords = 4

// ExtractItems returns the raw, unresolved action items in a note: checkbox
// items, table rows with Owner/Action/Due columns, and ACTION: lines. Lines
// inside front-matter, code fences, HTML comments and blockquotes are skipped.
// Items outside an "Action items" section get low confidence.
func ExtractItems(file string, content []byte) []model.RawItem {
	lines := ScanLines(content)
	var items []model.RawItem
	tbl := exTable{}

	for _, l := range lines {
		if l.Ignored || l.Heading {
			tbl = exTable{}
			continue
		}
		base := model.RawItem{File: file, Line: l.Number, Section: l.Section, Confidence: exConfidence(l.Section)}

		if m := exCheckbox.FindStringSubmatch(l.Text); m != nil {
			tbl = exTable{}
			it := base
			it.Kind = model.KindCheckbox
			it.Done = m[1] != " "
			it.Text = strings.TrimSpace(m[2])
			it.OwnerRaw, it.DueRaw = exSplitText(it.Text)
			items = append(items, it)
			continue
		}
		if m := exAction.FindStringSubmatch(l.Text); m != nil {
			tbl = exTable{}
			it := base
			it.Kind = model.KindAction
			it.Text = strings.TrimSpace(m[1])
			it.OwnerRaw, it.DueRaw = exSplitText(it.Text)
			items = append(items, it)
			continue
		}
		if cells, ok := exCells(l.Text); ok {
			if it, ok := tbl.row(cells, base); ok {
				items = append(items, it)
			}
			continue
		}
		tbl = exTable{}
	}
	return items
}

func exConfidence(section string) model.Confidence {
	if strings.Contains(strings.ToLower(section), "action item") {
		return model.ConfidenceHigh
	}
	return model.ConfidenceLow
}

// exSplitText extracts the raw owner phrase and raw due phrase from item text.
// Nothing is resolved here.
func exSplitText(text string) (owner, due string) {
	rest := text
	if m := exAtOwner.FindStringSubmatch(text); m != nil {
		owner = m[1]
	} else if i := strings.Index(text, " to "); i > 0 {
		prefix := strings.TrimSpace(text[:i])
		if len(strings.Fields(prefix)) <= exMaxOwnerWords {
			owner = prefix
		}
	}
	// Match on the original text: lowercasing can change byte offsets.
	if locs := exBy.FindAllStringIndex(rest, -1); len(locs) > 0 {
		due = strings.TrimSpace(strings.TrimRight(rest[locs[len(locs)-1][1]:], " .;"))
	}
	return owner, due
}

// exTable tracks a Markdown table across lines.
type exTable struct {
	owner, action, due int // column index, -1 if absent; valid when active
	active             bool
	sawHeader          bool
}

func exCells(line string) ([]string, bool) {
	t := strings.TrimSpace(line)
	if !strings.HasPrefix(t, "|") {
		return nil, false
	}
	t = strings.Trim(t, "|")
	parts := strings.Split(t, "|")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	return parts, true
}

func exIsSeparator(cells []string) bool {
	for _, c := range cells {
		if strings.Trim(c, "-: ") != "" {
			return false
		}
	}
	return len(cells) > 0
}

// row consumes one table line. It returns an item for a data row of a table
// whose header has Owner and Action columns.
func (t *exTable) row(cells []string, base model.RawItem) (model.RawItem, bool) {
	if !t.sawHeader {
		t.sawHeader = true
		t.owner, t.action, t.due = -1, -1, -1
		for i, c := range cells {
			switch strings.ToLower(c) {
			case "owner":
				t.owner = i
			case "action", "action item":
				t.action = i
			case "due", "due date":
				t.due = i
			}
		}
		t.active = t.owner >= 0 && t.action >= 0
		return model.RawItem{}, false
	}
	if !t.active || exIsSeparator(cells) {
		return model.RawItem{}, false
	}
	cell := func(i int) string {
		if i < 0 || i >= len(cells) {
			return ""
		}
		return cells[i]
	}
	text := cell(t.action)
	if text == "" {
		return model.RawItem{}, false
	}
	it := base
	it.Kind = model.KindTable
	it.Text = text
	it.OwnerRaw = cell(t.owner)
	it.DueRaw = strings.Trim(cell(t.due), "-– ")
	return it, true
}
