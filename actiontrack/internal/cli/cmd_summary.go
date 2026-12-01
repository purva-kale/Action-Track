package cli

import (
	"fmt"
	"sort"
	"text/tabwriter"

	"actiontrack/internal/app"
	"actiontrack/internal/model"

	"github.com/spf13/cobra"
)

func init() { register(newSummaryCmd) }

func newSummaryCmd(st *State) *cobra.Command {
	return &cobra.Command{
		Use:   "summary",
		Short: "Show per-owner counts of open, overdue and done items",
		Args: func(_ *cobra.Command, args []string) error {
			if len(args) > 0 {
				return Usagef("summary takes no arguments")
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			db, err := openStore(ctx, st)
			if err != nil {
				return err
			}
			defer db.Close()
			rows, err := app.List(ctx, db, app.ListFilter{}, st.Options.AsOf)
			if err != nil {
				return err
			}
			sumRender(cmd, sumCount(rows), st.Options.AsOf)
			return nil
		},
	}
}

type sumOwner struct {
	Name                string
	Open, Overdue, Done int
}

type sumResult struct {
	Owners     []sumOwner // sorted by name
	Unresolved int        // chains whose owner could not be determined
	Unassigned int        // chains with no owner at all (Everyone, TBD, ...)
}

// sumCount counts chains per resolved owner. A chain with several owners counts
// for each of them. Unresolved and unassigned chains are counted separately.
func sumCount(rows []app.ListRow) sumResult {
	by := map[string]*sumOwner{}
	var res sumResult
	for _, r := range rows {
		if len(r.Owners) == 0 {
			if sumHasFlag(r, model.FlagOwnerUnresolved) {
				res.Unresolved++
			} else {
				res.Unassigned++
			}
			continue
		}
		for _, name := range r.Owners {
			o := by[name]
			if o == nil {
				o = &sumOwner{Name: name}
				by[name] = o
			}
			if r.Status == model.StatusDone {
				o.Done++
				continue
			}
			o.Open++
			if r.Overdue {
				o.Overdue++
			}
		}
	}
	for _, o := range by {
		res.Owners = append(res.Owners, *o)
	}
	sort.Slice(res.Owners, func(i, j int) bool { return res.Owners[i].Name < res.Owners[j].Name })
	return res
}

func sumHasFlag(r app.ListRow, code model.FlagCode) bool {
	for _, f := range r.Flags {
		if f == code {
			return true
		}
	}
	return false
}

func sumRender(cmd *cobra.Command, res sumResult, asOf model.Date) {
	out := cmd.OutOrStdout()
	fmt.Fprintf(out, "Summary as of %s\n\n", asOf)
	tw := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "OWNER\tOPEN\tOVERDUE\tDONE")
	for _, o := range res.Owners {
		fmt.Fprintf(tw, "%s\t%d\t%d\t%d\n", o.Name, o.Open, o.Overdue, o.Done)
	}
	_ = tw.Flush()
	fmt.Fprintf(out, "\nOwner unresolved (needs `resolve`): %d\nUnassigned (no owner named): %d\n", res.Unresolved, res.Unassigned)
}
