package cli

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"

	"actiontrack/internal/config"
	"actiontrack/internal/model"
)

func testEnv(env map[string]string) Env {
	return Env{
		Now:    func() time.Time { return time.Date(2026, 10, 15, 23, 59, 0, 0, time.UTC) },
		Getenv: func(k string) string { return env[k] },
	}
}

// exec runs the command tree with a probe subcommand that runs fn.
func exec(t *testing.T, env Env, args []string, fn func(*State) error) (code int, st *State, stdout, stderr string) {
	t.Helper()
	root, st := NewRoot(env)
	root.AddCommand(&cobra.Command{
		Use: "probe",
		RunE: func(*cobra.Command, []string) error {
			if fn == nil {
				return nil
			}
			return fn(st)
		},
	})
	var out, errb bytes.Buffer
	code = run(root, st, args, &out, &errb)
	return code, st, out.String(), errb.String()
}

func TestExitCodeMapping(t *testing.T) {
	tests := []struct {
		name     string
		err      error
		strict   bool
		warnings int
		want     int
	}{
		{"ok", nil, false, 0, ExitOK},
		{"warnings without strict", nil, false, 2, ExitOK},
		{"warnings with strict", nil, true, 1, ExitWarnings},
		{"strict without warnings", nil, true, 0, ExitOK},
		{"runtime failure", errors.New("boom"), false, 0, ExitFailure},
		{"usage error", Usagef("bad"), false, 0, ExitUsage},
		{"wrapped usage error", fmt.Errorf("ctx: %w", Usagef("bad")), false, 0, ExitUsage},
		{"error beats strict warnings", errors.New("boom"), true, 3, ExitFailure},
		{"usage beats strict warnings", Usagef("bad"), true, 3, ExitUsage},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ExitCode(tt.err, tt.strict, tt.warnings); got != tt.want {
				t.Errorf("ExitCode = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestExecuteExitCodes(t *testing.T) {
	tests := []struct {
		name       string
		args       []string
		fn         func(*State) error
		want       int
		stderrHas  string
		stderrNone bool
	}{
		{"no args shows help", nil, nil, 0, "", true},
		{"subcommand ok", []string{"probe"}, nil, 0, "", true},
		{"unknown command", []string{"nope"}, nil, 2, `unknown command "nope"`, false},
		{"unknown flag", []string{"--nope"}, nil, 2, "unknown flag", false},
		{"unknown flag on subcommand", []string{"probe", "--nope"}, nil, 2, "unknown flag", false},
		{"invalid as-of", []string{"--as-of", "2026-13-40", "probe"}, nil, 2, "as-of", false},
		{"as-of wrong format", []string{"--as-of", "tomorrow", "probe"}, nil, 2, "as-of", false},
		{"runtime failure", []string{"probe"}, func(*State) error { return errors.New("disk full") }, 1, "disk full", false},
		{"strict with warning", []string{"--strict", "probe"}, func(s *State) error { s.Warn(); return nil }, 3, "warnings", false},
		{"warning without strict", []string{"probe"}, func(s *State) error { s.Warn(); return nil }, 0, "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, _, _, stderr := exec(t, testEnv(nil), tt.args, tt.fn)
			if code != tt.want {
				t.Fatalf("exit = %d, want %d (stderr: %s)", code, tt.want, stderr)
			}
			if tt.stderrHas != "" && !strings.Contains(stderr, tt.stderrHas) {
				t.Errorf("stderr %q missing %q", stderr, tt.stderrHas)
			}
			if tt.stderrNone && stderr != "" {
				t.Errorf("unexpected stderr: %q", stderr)
			}
		})
	}
}

func TestUsageErrorsPrintUsage(t *testing.T) {
	_, _, _, stderr := exec(t, testEnv(nil), []string{"--nope"}, nil)
	if !strings.Contains(stderr, "Usage:") {
		t.Errorf("usage error should print usage, got %q", stderr)
	}
	_, _, _, stderr = exec(t, testEnv(nil), []string{"probe"}, func(*State) error { return errors.New("x") })
	if strings.Contains(stderr, "Usage:") {
		t.Errorf("runtime failure should not print usage, got %q", stderr)
	}
}

func TestHelpFlagExitsZero(t *testing.T) {
	code, _, out, _ := exec(t, testEnv(nil), []string{"--help"}, nil)
	if code != 0 {
		t.Fatalf("exit = %d, want 0", code)
	}
	for _, flag := range []string{"--db", "--people", "--as-of", "--strict"} {
		if !strings.Contains(out, flag) {
			t.Errorf("help missing %s", flag)
		}
	}
}

func TestAsOfResolution(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"default is injected today", []string{"probe"}, "2026-10-15"},
		{"override", []string{"--as-of", "2026-12-01", "probe"}, "2026-12-01"},
		{"override after subcommand", []string{"probe", "--as-of", "2027-02-28"}, "2027-02-28"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got model.Date
			code, _, _, stderr := exec(t, testEnv(nil), tt.args, func(s *State) error {
				got = s.Options.AsOf
				return nil
			})
			if code != 0 {
				t.Fatalf("exit = %d: %s", code, stderr)
			}
			if got.String() != tt.want {
				t.Errorf("AsOf = %s, want %s", got, tt.want)
			}
		})
	}
}

func TestPathPrecedence(t *testing.T) {
	tests := []struct {
		name       string
		env        map[string]string
		args       []string
		wantDB     string
		wantPeople string
	}{
		{"defaults", nil, []string{"probe"}, config.DefaultDB, config.DefaultPeople},
		{"env beats default", map[string]string{"ACTIONTRACK_DB": "/e/db", "ACTIONTRACK_PEOPLE": "/e/p.yaml"}, []string{"probe"}, "/e/db", "/e/p.yaml"},
		{"flag beats env", map[string]string{"ACTIONTRACK_DB": "/e/db", "ACTIONTRACK_PEOPLE": "/e/p.yaml"},
			[]string{"--db", "/f/db", "--people", "/f/p.yaml", "probe"}, "/f/db", "/f/p.yaml"},
		{"flag after subcommand", nil, []string{"probe", "--db", "/f/db"}, "/f/db", config.DefaultPeople},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var opts Options
			code, _, _, stderr := exec(t, testEnv(tt.env), tt.args, func(s *State) error {
				opts = s.Options
				return nil
			})
			if code != 0 {
				t.Fatalf("exit = %d: %s", code, stderr)
			}
			if opts.DBPath != tt.wantDB || opts.PeoplePath != tt.wantPeople {
				t.Errorf("paths = %q, %q; want %q, %q", opts.DBPath, opts.PeoplePath, tt.wantDB, tt.wantPeople)
			}
		})
	}
}

func TestMissingEnvironmentIsRuntimeFailure(t *testing.T) {
	code, _, _, stderr := exec(t, Env{}, []string{"probe"}, nil)
	if code != ExitFailure || !strings.Contains(stderr, "not configured") {
		t.Errorf("exit = %d, stderr = %q; want 1 and a configuration error", code, stderr)
	}
}
