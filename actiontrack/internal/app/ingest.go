package app

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"

	"actiontrack/internal/chains"
	"actiontrack/internal/dates"
	"actiontrack/internal/ingest"
	"actiontrack/internal/model"
	"actiontrack/internal/people"
	"actiontrack/internal/store"
)

// IngestRequest is the input of the Ingest use case. The clock is not needed:
// due dates resolve against each meeting's own date, never against today.
type IngestRequest struct {
	NotesDir  string
	Recursive bool
	Registry  *people.Registry
}

// IngestResult is what one ingest run produced. It carries no formatting.
type IngestResult struct {
	Report    ingest.RunReport
	Persisted store.IngestResult
	// Items are all resolved items of the run, with ChainID filled in from
	// the store.
	Items []model.Item
	// ChainCount is the number of chains the run's items belong to.
	ChainCount int
	// PossibleDuplicates is the number of items flagged possible_duplicate.
	PossibleDuplicates int
}

// Ingest runs scan → parse → extract → resolve owners → resolve dates → link
// chains → persist, and returns the run report. Nothing is printed. Notes are
// only read.
func Ingest(ctx context.Context, st store.Store, req IngestRequest) (IngestResult, error) {
	if req.Registry == nil {
		return IngestResult{}, errors.New("ingest: people registry is required")
	}
	files, err := ingest.Scan(req.NotesDir, req.Recursive)
	if err != nil {
		return IngestResult{}, fmt.Errorf("scan notes: %w", err)
	}
	decisions, err := st.OwnerDecisions(ctx)
	if err != nil {
		return IngestResult{}, fmt.Errorf("load owner decisions: %w", err)
	}
	lookup := func(key string) (string, bool) {
		p, ok := decisions[key]
		return p, ok
	}

	var (
		in      store.IngestInput
		occs    []chains.Occurrence
		ignored []ingest.IgnoredLine
	)
	for _, f := range files {
		if f.Status != ingest.StatusOK {
			continue
		}
		if err := ctx.Err(); err != nil {
			return IngestResult{}, fmt.Errorf("ingest cancelled: %w", err)
		}
		meta := ingest.ParseMeta(f.Path, f.Content)
		md := ingest.ResolveMeetingDate(f.Path, meta)
		meeting := model.Meeting{File: f.Path, Title: meta.Title, Attendees: meta.Attendees, DateUnknown: md.Source == ingest.DateSourceNone}
		if !meeting.DateUnknown {
			d := md.Date
			meeting.Date = &d
		}
		for _, c := range md.Flags {
			meeting.Flags = append(meeting.Flags, model.Flag{Code: c})
		}
		in.Meetings = append(in.Meetings, meeting)
		in.ScannedFiles = append(in.ScannedFiles, f.Path)
		ignored = append(ignored, igIgnoredItemLines(f)...)

		raws := ingest.ExtractItems(f.Path, f.Content)
		texts := make([]string, len(raws))
		for i, r := range raws {
			texts[i] = r.Text
		}
		keys := chains.FileKeys(f.Path, texts)
		for i, raw := range raws {
			item, occ := igResolveItem(req.Registry, meeting, md.Date, raw, keys[i], lookup)
			in.Items = append(in.Items, item)
			occs = append(occs, occ)
		}
	}

	linked := chains.Link(occs)
	igApplyLinks(&in, occs, linked)

	persisted, err := st.PersistIngest(ctx, in)
	if err != nil {
		return IngestResult{}, fmt.Errorf("persist ingest: %w", err)
	}
	res := IngestResult{
		Report:     ingest.BuildReport(files, ignored),
		Persisted:  persisted,
		ChainCount: len(in.Chains),
	}
	for i := range in.Items {
		in.Items[i].ChainID = persisted.ChainIDs[in.Items[i].Key]
		for _, fl := range in.Items[i].Flags {
			if fl.Code == model.FlagPossibleDuplicate {
				res.PossibleDuplicates++
				break
			}
		}
	}
	res.Items = in.Items
	return res, nil
}

// igResolveItem turns one raw item into a resolved item plus its chain-linking
// view. Owners and dates are never guessed.
func igResolveItem(reg *people.Registry, meeting model.Meeting, meetingDate model.Date, raw model.RawItem, key string, lookup people.DecisionLookup) (model.Item, chains.Occurrence) {
	item := model.Item{
		Key:      key,
		Meeting:  model.Meeting{File: raw.File},
		RawItem:  raw,
		DueState: model.DueMissing,
		Status:   model.StatusOpen,
	}
	if raw.Done {
		item.Status = model.StatusDone
	}
	var codes []model.FlagCode
	if raw.Confidence == model.ConfidenceLow {
		codes = append(codes, model.FlagLowConfidence)
	}

	// Owners.
	phrase := people.ParseOwnerPhrase(raw.OwnerRaw)
	item.Helpers = phrase.Helpers
	own := reg.ResolveWithDecision(phrase, meeting.Attendees, people.DecisionKey(raw.File, raw.Text), lookup)
	var names []string
	allResolved := !own.Unassigned && len(own.Owners) > 0
	for _, o := range own.Owners {
		codes = append(codes, o.Flags...)
		if o.Resolved() {
			item.Owners = append(item.Owners, model.PersonRef{Name: o.Name})
			names = append(names, o.Name)
			continue
		}
		allResolved = false
		item.Unresolved = append(item.Unresolved, o.Candidates...)
	}
	if !allResolved {
		names = nil // never chain on a partly known owner set
	}

	// Due date.
	var due dates.Due
	if raw.Kind == model.KindTable && raw.DueRaw != "" {
		due = dates.ResolveDue(raw.DueRaw, meetingDate)
	} else {
		due = dates.ResolveText(raw.Text, meetingDate)
	}
	item.DueRaw = due.Raw
	item.DueState = due.State
	codes = append(codes, due.Flags...)
	occ := chains.Occurrence{
		Key: key, File: raw.File, Line: raw.Line, MeetingDate: meetingDate,
		Text: raw.Text, OwnerRaw: raw.OwnerRaw, DueRaw: due.Raw,
		Owners: names, Done: raw.Done,
	}
	if due.State == model.DueResolved {
		d := due.Date
		item.Due = &d
		occ.Due = &d
	}
	item.Flags = igFlags(nil, codes...)
	return item, occ
}

// igApplyLinks fills in.Chains from the linking result and adds the
// possible_duplicate and reopened flags to the affected items.
func igApplyLinks(in *store.IngestInput, occs []chains.Occurrence, linked chains.Result) {
	for _, c := range linked.Chains {
		ci := store.ChainInput{Status: c.Status, Title: occs[c.Members[0]].Text}
		for _, m := range c.Members {
			ci.MemberKeys = append(ci.MemberKeys, occs[m].Key)
		}
		in.Chains = append(in.Chains, ci)
		if c.Reopened {
			last := c.Members[len(c.Members)-1]
			in.Items[last].Flags = igFlags(in.Items[last].Flags, model.FlagReopened)
		}
	}
	for _, d := range linked.Flagged {
		in.Items[d.Item].Flags = igFlags(in.Items[d.Item].Flags, model.FlagPossibleDuplicate)
	}
}

// igFlags appends codes that are not yet present, keeping first-seen order.
func igFlags(flags []model.Flag, codes ...model.FlagCode) []model.Flag {
	have := map[model.FlagCode]bool{}
	for _, f := range flags {
		have[f.Code] = true
	}
	for _, c := range codes {
		if !have[c] {
			have[c] = true
			flags = append(flags, model.Flag{Code: c})
		}
	}
	return flags
}

var igItemLike = regexp.MustCompile(`(?i)\[[ x]\]|\bACTION:`)

// igIgnoredItemLines lists lines that look like items but sit in a blockquote,
// code fence or HTML comment and are therefore not extracted (reported only).
func igIgnoredItemLines(f ingest.File) []ingest.IgnoredLine {
	var out []ingest.IgnoredLine
	for _, l := range ingest.ScanLines(f.Content) {
		if l.Ignored && l.Reason != ingest.IgnoreFrontMatter && igItemLike.MatchString(l.Text) {
			out = append(out, ingest.IgnoredLine{File: f.Path, Line: l.Number, Reason: string(l.Reason)})
		}
	}
	sort.SliceStable(out, func(a, b int) bool { return out[a].Line < out[b].Line })
	return out
}
