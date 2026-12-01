package cli

import (
	"fmt"

	"actiontrack/internal/app"
	"actiontrack/internal/ingest"
	"actiontrack/internal/people"

	"github.com/spf13/cobra"
)

func init() { register(newIngestCmd) }

func newIngestCmd(st *State) *cobra.Command {
	var recursive, seed, asJSON bool
	cmd := &cobra.Command{
		Use:   "ingest <folder>",
		Short: "Read meeting notes from a folder and store their action items",
		Args: func(_ *cobra.Command, args []string) error {
			if len(args) != 1 {
				return Usagef("ingest takes exactly one folder argument, got %d", len(args))
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			reg, err := loadRegistry(st)
			if err != nil {
				return err
			}
			if seed {
				if err := ingSeedRegistry(reg, args[0], recursive, cmd); err != nil {
					return err
				}
			}
			db, err := openStore(ctx, st)
			if err != nil {
				return err
			}
			defer db.Close()

			res, err := app.Ingest(ctx, db, app.IngestRequest{
				NotesDir: args[0], Recursive: recursive, Registry: reg,
			})
			if err != nil {
				return fmt.Errorf("ingest %s: %w", args[0], err)
			}
			out := cmd.OutOrStdout()
			if asJSON {
				b, err := res.Report.JSON()
				if err != nil {
					return fmt.Errorf("render report: %w", err)
				}
				fmt.Fprintln(out, string(b))
			} else {
				fmt.Fprint(out, res.Report.Text())
				fmt.Fprintf(out, "Stored: %d items in %d chains; %d possible duplicates flagged.\n",
					len(res.Items), res.ChainCount, res.PossibleDuplicates)
			}
			if len(res.Report.Skipped) > 0 || len(res.Report.Warnings) > 0 {
				st.Warn()
			}
			return nil
		},
	}
	f := cmd.Flags()
	f.BoolVar(&recursive, "recursive", false, "also read notes in sub-folders")
	f.BoolVar(&seed, "seed-registry", false, "add meeting attendees missing from the people registry")
	f.BoolVar(&asJSON, "json", false, "print the run report as JSON")
	return cmd
}

// ingSeedRegistry adds attendee names from the notes to the registry and saves
// it. Emails are never touched or printed.
func ingSeedRegistry(reg *people.Registry, dir string, recursive bool, cmd *cobra.Command) error {
	files, err := ingest.Scan(dir, recursive)
	if err != nil {
		return fmt.Errorf("scan %s for attendees: %w", dir, err)
	}
	var names []string
	for _, f := range files {
		if f.Status == ingest.StatusOK {
			names = append(names, ingest.ParseMeta(f.Path, f.Content).Attendees...)
		}
	}
	added := reg.Seed(names)
	if len(added) == 0 {
		return nil
	}
	if err := reg.Save(); err != nil {
		return fmt.Errorf("save people registry: %w", err)
	}
	fmt.Fprintf(cmd.OutOrStdout(), "Registry: added %d people without email.\n", len(added))
	return nil
}
