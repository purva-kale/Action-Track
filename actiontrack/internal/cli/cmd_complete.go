package cli

import (
	"errors"
	"fmt"
	"time"

	"actiontrack/internal/model"
	"actiontrack/internal/store"

	"github.com/spf13/cobra"
)

func init() { register(newCompleteCmd) }

func newCompleteCmd(st *State) *cobra.Command {
	return &cobra.Command{
		Use:   "complete <chain-id>",
		Short: "Mark an action-item chain as done (stored in the database only)",
		Args: func(_ *cobra.Command, args []string) error {
			if len(args) != 1 {
				return Usagef("complete takes exactly one chain id")
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			db, err := openStore(ctx, st)
			if err != nil {
				return err
			}
			defer db.Close()
			msg, err := cmpRun(cmd, db, args[0], st.Options.AsOf)
			if err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), msg)
			return nil
		},
	}
}

// cmpRun completes the chain and returns the message to print. The notes are
// never touched; completion lives only in the database.
func cmpRun(cmd *cobra.Command, db store.Store, id string, asOf model.Date) (string, error) {
	ctx := cmd.Context()
	chain, err := db.Chain(ctx, id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return "", fmt.Errorf("unknown chain id %q", id)
		}
		return "", fmt.Errorf("look up chain %s: %w", id, err)
	}
	if chain.Status == model.StatusDone {
		return fmt.Sprintf("%s is already done; nothing changed.", id), nil
	}
	at := time.Date(asOf.Year(), asOf.Month(), asOf.Day(), 0, 0, 0, 0, time.UTC)
	if err := db.MarkComplete(ctx, id, at); err != nil {
		return "", fmt.Errorf("complete %s: %w", id, err)
	}
	return fmt.Sprintf("Marked %s as done.", id), nil
}
