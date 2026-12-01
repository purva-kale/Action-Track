package cli

import (
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"actiontrack/internal/app"
	"actiontrack/internal/model"
)

func init() { register(newListCmd) }

type lstOpts struct {
	status, owner, chain, source string
	dueBefore, dueAfter          string
	unassigned, flagged          bool
	asJSON, asCSV                bool
}

func newListCmd(st *State) *cobra.Command {
	var f lstOpts
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List action-item chains (one row per commitment)",
		Args: func(_ *cobra.Command, args []string) error {
			if len(args) > 0 {
				return Usagef("list takes no arguments, got %q", args[0])
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, _ []string) error {
			filter, err := lstBuildFilter(f)
			if err != nil {
				return err
			}
			if f.asJSON && f.asCSV {
				return Usagef("--json and --csv cannot be combined")
			}
			ctx := cmd.Context()
			db, err := openStore(ctx, st)
			if err != nil {
				return err
			}
			defer db.Close()

			rows, err := app.List(ctx, db, filter, st.Options.AsOf)
			if err != nil {
				if errors.Is(err, app.ErrInvalidFilter) {
					return &UsageError{Err: err}
				}
				return err
			}
			out := cmd.OutOrStdout()
			switch {
			case f.asJSON:
				return lstWriteJSON(out, rows)
			case f.asCSV:
				return lstWriteCSV(out, rows)
			default:
				return lstWriteTable(out, rows)
			}
		},
	}
	fl := cmd.Flags()
	fl.StringVar(&f.status, "status", "", "filter by status: open, done or overdue")
	fl.StringVar(&f.owner, "owner", "", "filter by owner (full name; an ambiguous first name is rejected)")
	fl.BoolVar(&f.unassigned, "unassigned", false, "only chains with no resolved owner")
	fl.StringVar(&f.dueBefore, "due-before", "", "resolved due date strictly before YYYY-MM-DD")
	fl.StringVar(&f.dueAfter, "due-after", "", "resolved due date strictly after YYYY-MM-DD")
	fl.BoolVar(&f.flagged, "flagged", false, "only chains that carry a flag")
	fl.StringVar(&f.chain, "chain", "", "only this chain id")
	fl.StringVar(&f.source, "source", "", "only chains whose source file name contains this text")
	fl.BoolVar(&f.asJSON, "json", false, "print JSON")
	fl.BoolVar(&f.asCSV, "csv", false, "print CSV")
	return cmd
}

func lstBuildFilter(f lstOpts) (app.ListFilter, error) {
	filter := app.ListFilter{
		Status: f.status, Owner: f.owner, Unassigned: f.unassigned,
		Flagged: f.flagged, ChainID: f.chain, Source: f.source,
	}
	for _, d := range []struct {
		name, val string
		dst       **model.Date
	}{
		{"--due-before", f.dueBefore, &filter.DueBefore},
		{"--due-after", f.dueAfter, &filter.DueAfter},
	} {
		if d.val == "" {
			continue
		}
		date, err := model.ParseDate(d.val)
		if err != nil {
			return filter, Usagef("%s: %v", d.name, err)
		}
		*d.dst = &date
	}
	return filter, nil
}

func lstStatus(r app.ListRow) string {
	if r.Overdue {
		return "overdue"
	}
	return string(r.Status)
}

func lstOwners(r app.ListRow) string {
	if len(r.Owners) == 0 {
		return "—"
	}
	return strings.Join(r.Owners, ", ")
}

// lstDue shows the date, "—" when there is no phrase, or the raw phrase when
// it could not be resolved (requirements §4.2).
func lstDue(r app.ListRow) string {
	switch {
	case r.Due != nil:
		return r.Due.String()
	case r.DueState == model.DueUnresolved:
		return "date unresolved: " + r.DueRaw
	}
	return "—"
}

func lstFlags(r app.ListRow) string {
	codes := make([]string, len(r.Flags))
	for i, c := range r.Flags {
		codes[i] = string(c)
	}
	if r.SourceRemoved {
		codes = append(codes, string(model.FlagSourceRemoved))
	}
	return strings.Join(codes, ",")
}

func lstSource(r app.ListRow) string {
	if r.File == "" {
		return ""
	}
	return r.File + ":" + strconv.Itoa(r.Line)
}

func lstOneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

func lstWriteTable(w io.Writer, rows []app.ListRow) error {
	if len(rows) == 0 {
		_, err := fmt.Fprintln(w, "No matching action items.")
		return err
	}
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "ID\tSTATUS\tOWNER\tDUE\tFLAGS\tACTION\tSOURCE")
	for _, r := range rows {
		flags := lstFlags(r)
		if flags == "" {
			flags = "—"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", r.ChainID, lstStatus(r), lstOwners(r),
			lstDue(r), flags, lstOneLine(r.Text), lstSource(r))
	}
	if err := tw.Flush(); err != nil {
		return fmt.Errorf("write table: %w", err)
	}
	_, err := fmt.Fprintf(w, "\n%d item(s)\n", len(rows))
	return err
}

type lstJSONRow struct {
	ID       string   `json:"id"`
	Status   string   `json:"status"`
	Overdue  bool     `json:"overdue"`
	Owners   []string `json:"owners"`
	Action   string   `json:"action"`
	Due      *string  `json:"due"`
	DueState string   `json:"due_state"`
	DueRaw   string   `json:"due_raw,omitempty"`
	Flags    []string `json:"flags"`
	File     string   `json:"file,omitempty"`
	Line     int      `json:"line,omitempty"`
	Meeting  string   `json:"meeting,omitempty"`
	Date     *string  `json:"meeting_date,omitempty"`
}

func lstWriteJSON(w io.Writer, rows []app.ListRow) error {
	out := make([]lstJSONRow, 0, len(rows))
	for _, r := range rows {
		j := lstJSONRow{
			ID: r.ChainID, Status: string(r.Status), Overdue: r.Overdue,
			Owners: append([]string{}, r.Owners...), Action: lstOneLine(r.Text),
			DueState: string(r.DueState), DueRaw: r.DueRaw, Flags: []string{},
			File: r.File, Line: r.Line, Meeting: r.MeetingTitle,
		}
		for _, c := range r.Flags {
			j.Flags = append(j.Flags, string(c))
		}
		if r.SourceRemoved {
			j.Flags = append(j.Flags, string(model.FlagSourceRemoved))
		}
		if r.Due != nil {
			s := r.Due.String()
			j.Due = &s
		}
		if r.MeetingDate != nil {
			s := r.MeetingDate.String()
			j.Date = &s
		}
		out = append(out, j)
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	if err := enc.Encode(out); err != nil {
		return fmt.Errorf("write json: %w", err)
	}
	return nil
}

func lstWriteCSV(w io.Writer, rows []app.ListRow) error {
	cw := csv.NewWriter(w)
	if err := cw.Write([]string{"id", "status", "owners", "due", "due_state", "due_raw", "flags", "action", "file", "line"}); err != nil {
		return fmt.Errorf("write csv: %w", err)
	}
	for _, r := range rows {
		due := ""
		if r.Due != nil {
			due = r.Due.String()
		}
		owners := strings.Join(r.Owners, "; ")
		line := ""
		if r.Line > 0 {
			line = strconv.Itoa(r.Line)
		}
		rec := []string{r.ChainID, lstStatus(r), owners, due, string(r.DueState), r.DueRaw,
			lstFlags(r), lstOneLine(r.Text), r.File, line}
		for i, v := range rec {
			rec[i] = lstCSVSafe(v)
		}
		if err := cw.Write(rec); err != nil {
			return fmt.Errorf("write csv: %w", err)
		}
	}
	cw.Flush()
	if err := cw.Error(); err != nil {
		return fmt.Errorf("write csv: %w", err)
	}
	return nil
}

// lstCSVSafe stops spreadsheet programs from running note text as a formula.
func lstCSVSafe(s string) string {
	if s != "" && strings.ContainsRune("=+-@", rune(s[0])) {
		return "'" + s
	}
	return s
}
