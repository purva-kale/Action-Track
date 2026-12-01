// Package cli contains commands, flags and output formatting. Commands hold
// no business logic; they parse flags, call the app layer and map errors to
// exit codes (D-11).
package cli

import (
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/spf13/cobra"

	"actiontrack/internal/config"
	"actiontrack/internal/dates"
	"actiontrack/internal/model"
)

// Exit codes (D-11).
const (
	ExitOK       = 0 // success
	ExitFailure  = 1 // runtime failure
	ExitUsage    = 2 // usage error: unknown command/flag, invalid flag value
	ExitWarnings = 3 // completed with warnings, only when --strict is set
)

// Env carries the process-level inputs the CLI must not read itself, so tests
// can inject them (the clock is read only in cmd/ wiring).
type Env struct {
	Now    func() time.Time
	Getenv func(string) string
	// Stdin answers the confirmation prompt of `followup --create-draft`.
	// Nil means no input is available, so the prompt is declined.
	Stdin io.Reader
	// NewDrafter and Login are nil in production (the real Gmail client and
	// browser login are used); tests inject fakes so no network is touched.
	NewDrafter DrafterFactory
	Login      LoginFunc
}

// Options holds the resolved global flags.
type Options struct {
	DBPath     string
	PeoplePath string
	AsOf       model.Date
	Strict     bool
}

// State is shared between the root command and its subcommands. Options is
// filled in before any subcommand runs.
type State struct {
	Options  Options
	env      Env
	warnings int
}

// Warn records that the run completed with a warning. With --strict the exit
// code becomes ExitWarnings.
func (s *State) Warn() { s.warnings++ }

// UsageError marks an error as a usage problem (exit code 2).
type UsageError struct{ Err error }

func (e *UsageError) Error() string { return e.Err.Error() }
func (e *UsageError) Unwrap() error { return e.Err }

// Usagef builds a UsageError.
func Usagef(format string, args ...any) error {
	return &UsageError{Err: fmt.Errorf(format, args...)}
}

// ExitCode maps a command error and the run state to a process exit code.
func ExitCode(err error, strict bool, warnings int) int {
	var ue *UsageError
	switch {
	case errors.As(err, &ue):
		return ExitUsage
	case err != nil:
		return ExitFailure
	case strict && warnings > 0:
		return ExitWarnings
	default:
		return ExitOK
	}
}

// NewRoot builds the root command. Subcommands added later read the resolved
// global options from the returned State.
func NewRoot(env Env) (*cobra.Command, *State) {
	st := &State{env: env}
	var db, people, asOf string

	root := &cobra.Command{
		Use:   "actiontrack",
		Short: "Track action items from meeting notes",
		// Errors and usage are printed by run so the format is ours.
		SilenceUsage:  true,
		SilenceErrors: true,
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				return Usagef("unknown command %q", args[0])
			}
			return nil
		},
		PersistentPreRunE: func(cmd *cobra.Command, _ []string) error {
			if env.Now == nil || env.Getenv == nil {
				return errors.New("cli environment (clock, getenv) is not configured")
			}
			d, err := dates.ResolveAsOf(asOf, env.Now)
			if err != nil {
				return &UsageError{Err: err}
			}
			st.Options.AsOf = d
			st.Options.DBPath = config.DBPath(db, env.Getenv)
			st.Options.PeoplePath = config.PeoplePath(people, env.Getenv)
			return nil
		},
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
	}
	root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error {
		return &UsageError{Err: err}
	})

	f := root.PersistentFlags()
	f.StringVar(&db, "db", "", "path to the database (env ACTIONTRACK_DB; default ./.actiontrack/actiontrack.db)")
	f.StringVar(&people, "people", "", "path to the people registry (env ACTIONTRACK_PEOPLE; default ./people.yaml)")
	f.StringVar(&asOf, "as-of", "", "treat this date (YYYY-MM-DD) as today")
	f.BoolVar(&st.Options.Strict, "strict", false, "exit with code 3 if the run completed with warnings")
	for _, factory := range commandFactories {
		root.AddCommand(factory(st))
	}
	return root, st
}

// Execute runs the CLI in-process and returns the exit code.
func Execute(args []string, stdout, stderr io.Writer, env Env) int {
	root, st := NewRoot(env)
	return run(root, st, args, stdout, stderr)
}

func run(root *cobra.Command, st *State, args []string, stdout, stderr io.Writer) int {
	root.SetArgs(args)
	root.SetOut(stdout)
	root.SetErr(stderr)
	err := root.Execute()
	code := ExitCode(err, st.Options.Strict, st.warnings)
	if err != nil {
		fmt.Fprintf(stderr, "Error: %v\n", err)
		if code == ExitUsage {
			fmt.Fprintln(stderr)
			fmt.Fprint(stderr, root.UsageString())
		}
	} else if code == ExitWarnings {
		fmt.Fprintln(stderr, "Completed with warnings (--strict).")
	}
	return code
}
