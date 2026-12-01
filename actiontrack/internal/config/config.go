// Package config resolves store/registry locations and validates paths.
// It reads no secrets and writes nothing except the store directory and file.
package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	EnvDB     = "ACTIONTRACK_DB"
	EnvPeople = "ACTIONTRACK_PEOPLE"

	DefaultDB     = ".actiontrack/actiontrack.db"
	DefaultPeople = "people.yaml"

	DirPerm  os.FileMode = 0o700
	FilePerm os.FileMode = 0o600
)

// Resolve picks a value by precedence: flag > env > default.
func Resolve(flag, env, def string) string {
	if flag != "" {
		return flag
	}
	if env != "" {
		return env
	}
	return def
}

// DBPath resolves the database path; getenv is injected for testability.
func DBPath(flag string, getenv func(string) string) string {
	return Resolve(flag, getenv(EnvDB), DefaultDB)
}

// PeoplePath resolves the people registry path.
func PeoplePath(flag string, getenv func(string) string) string {
	return Resolve(flag, getenv(EnvPeople), DefaultPeople)
}

// CleanNotesDir validates a notes-folder argument: non-empty, no ".."
// segment in the raw input, and returns an absolute, cleaned path.
func CleanNotesDir(arg string) (string, error) {
	if arg == "" {
		return "", errors.New("notes folder must not be empty")
	}
	if strings.ContainsRune(arg, 0) {
		return "", errors.New("notes folder contains a NUL byte")
	}
	for _, seg := range strings.Split(filepath.ToSlash(arg), "/") {
		if seg == ".." {
			return "", fmt.Errorf("notes folder %q must not contain %q", arg, "..")
		}
	}
	abs, err := filepath.Abs(arg)
	if err != nil {
		return "", fmt.Errorf("resolve notes folder %q: %w", arg, err)
	}
	return abs, nil
}

// CheckStoreOutsideNotes refuses a store path located inside notesDir,
// comparing paths with symlinks resolved where they exist.
func CheckStoreOutsideNotes(dbPath, notesDir string) error {
	db, err := resolveReal(dbPath)
	if err != nil {
		return fmt.Errorf("resolve store path %q: %w", dbPath, err)
	}
	notes, err := resolveReal(notesDir)
	if err != nil {
		return fmt.Errorf("resolve notes folder %q: %w", notesDir, err)
	}
	rel, err := filepath.Rel(notes, db)
	if err != nil {
		return nil // different roots: cannot be inside
	}
	if rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))) {
		return fmt.Errorf("store path %q is inside the notes folder %q; notes are read-only source data", dbPath, notesDir)
	}
	return nil
}

// resolveReal makes p absolute and resolves symlinks in its longest
// existing prefix, so not-yet-created paths are handled.
func resolveReal(p string) (string, error) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	rest := ""
	cur := abs
	for {
		real, err := filepath.EvalSymlinks(cur)
		if err == nil {
			return filepath.Join(real, rest), nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return abs, nil
		}
		rest = filepath.Join(filepath.Base(cur), rest)
		cur = parent
	}
}

// PrepareStoreDir creates the store's directory (0700) and, if the file
// does not exist, an empty file with 0600 so permissions are fixed from
// the start. An existing file is left untouched.
func PrepareStoreDir(dbPath string) error {
	dir := filepath.Dir(dbPath)
	if err := os.MkdirAll(dir, DirPerm); err != nil {
		return fmt.Errorf("create store directory %q: %w", dir, err)
	}
	f, err := os.OpenFile(dbPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, FilePerm)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			return nil
		}
		return fmt.Errorf("create store file %q: %w", dbPath, err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("close store file %q: %w", dbPath, err)
	}
	return nil
}
