package cli

import (
	"errors"
	"fmt"

	"actiontrack/internal/model"
	"actiontrack/internal/people"
	"actiontrack/internal/store"

	"github.com/spf13/cobra"
)

func init() { register(newResolveCmd) }

func newResolveCmd(st *State) *cobra.Command {
	var owner string
	cmd := &cobra.Command{
		Use:   "resolve <chain-id> --owner \"Full Name\"",
		Short: "Record the owner of an item whose owner could not be determined",
		Args: func(_ *cobra.Command, args []string) error {
			if len(args) != 1 {
				return Usagef("resolve takes exactly one chain id")
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if owner == "" {
				return Usagef("--owner is required")
			}
			ctx := cmd.Context()
			reg, err := loadRegistry(st)
			if err != nil {
				return err
			}
			db, err := openStore(ctx, st)
			if err != nil {
				return err
			}
			defer db.Close()
			msg, err := resRun(cmd, db, reg, args[0], owner)
			if err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), msg)
			return nil
		},
	}
	cmd.Flags().StringVar(&owner, "owner", "", "full name (or alias) of the owner, as in the people registry")
	return cmd
}

// resRun validates the name against the registry, then stores one decision per
// live item of the chain whose owner is unresolved. Decisions are applied by
// the next ingest (they are keyed by file and item text).
func resRun(cmd *cobra.Command, db store.Store, reg *people.Registry, id, person string) (string, error) {
	ctx := cmd.Context()
	chain, err := db.Chain(ctx, id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return "", fmt.Errorf("unknown chain id %q", id)
		}
		return "", fmt.Errorf("look up chain %s: %w", id, err)
	}
	var targets []model.Item
	for _, it := range chain.Items {
		if !it.SourceRemoved && len(it.Unresolved) > 0 {
			targets = append(targets, it)
		}
	}
	if len(targets) == 0 {
		return "", fmt.Errorf("%s has no unresolved owner; nothing to resolve", id)
	}
	name, err := reg.ValidateDecision(person)
	if err != nil {
		return "", err
	}
	for _, it := range targets {
		if err := db.SaveOwnerDecision(ctx, people.DecisionKey(it.File, it.Text), name); err != nil {
			return "", fmt.Errorf("save owner decision for %s: %w", id, err)
		}
	}
	return fmt.Sprintf("Recorded %s as the owner of %s (%d item(s)). It applies on the next ingest.", name, id, len(targets)), nil
}
