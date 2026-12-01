package cli

import (
	"context"
	"fmt"

	"actiontrack/internal/people"
	"actiontrack/internal/store"

	"github.com/spf13/cobra"
)

// commandFactories holds the subcommands; each command file registers itself
// from init so the root never needs editing when a command is added.
var commandFactories []func(*State) *cobra.Command

func register(f func(*State) *cobra.Command) {
	commandFactories = append(commandFactories, f)
}

// openStore opens the configured database and brings the schema up to date.
func openStore(ctx context.Context, st *State) (*store.DB, error) {
	db, err := store.Open(ctx, st.Options.DBPath)
	if err != nil {
		return nil, fmt.Errorf("open store: %w", err)
	}
	if err := db.Migrate(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("migrate store: %w", err)
	}
	return db, nil
}

// loadRegistry loads the people registry from the configured path.
func loadRegistry(st *State) (*people.Registry, error) {
	reg, err := people.LoadRegistry(st.Options.PeoplePath)
	if err != nil {
		return nil, fmt.Errorf("load people registry: %w", err)
	}
	return reg, nil
}
