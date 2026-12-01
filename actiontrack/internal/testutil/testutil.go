package testutil

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"testing"
	"time"
)

// Clock is a fixed clock for tests.
type Clock struct{ T time.Time }

// NewClock returns a Clock fixed at the given calendar date (UTC midnight).
func NewClock(year int, month time.Month, day int) Clock {
	return Clock{T: time.Date(year, month, day, 0, 0, 0, 0, time.UTC)}
}

// Now returns the injected instant.
func (c Clock) Now() time.Time { return c.T }

// TempFixtureDir copies the given files (names relative to the notes folder)
// into a fresh t.TempDir(); if none are given, it copies every regular file.
// The source folder is only ever opened for reading.
func TempFixtureDir(t testing.TB, files ...string) string {
	t.Helper()
	src := notesDir(t)
	dst := t.TempDir()
	if len(files) == 0 {
		entries, err := os.ReadDir(src)
		if err != nil {
			t.Fatalf("read notes dir: %v", err)
		}
		for _, e := range entries {
			if e.Type().IsRegular() {
				files = append(files, e.Name())
			}
		}
	}
	for _, name := range files {
		if err := copyFile(filepath.Join(src, name), filepath.Join(dst, name)); err != nil {
			t.Fatalf("copy fixture %s: %v", name, err)
		}
	}
	return dst
}

// NotesHash returns a SHA-256 over the names and bytes of all regular files
// under dir, so any one-byte change (or added/removed file) alters it.
func NotesHash(dir string) (string, error) {
	var names []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type().IsRegular() {
			rel, err := filepath.Rel(dir, p)
			if err != nil {
				return err
			}
			names = append(names, rel)
		}
		return nil
	})
	if err != nil {
		return "", fmt.Errorf("walk %s: %w", dir, err)
	}
	sort.Strings(names)
	h := sha256.New()
	for _, n := range names {
		f, err := os.Open(filepath.Join(dir, n))
		if err != nil {
			return "", fmt.Errorf("open %s: %w", n, err)
		}
		fmt.Fprintf(h, "%s\x00", n)
		_, err = io.Copy(h, f)
		f.Close()
		if err != nil {
			return "", fmt.Errorf("read %s: %w", n, err)
		}
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func notesDir(t testing.TB) string {
	t.Helper()
	dir := filepath.Join(moduleRoot(t), "..", "notes")
	if _, err := os.Stat(dir); err != nil {
		t.Fatalf("notes dir: %v", err)
	}
	return dir
}

func moduleRoot(t testing.TB) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("go.mod not found")
		}
		dir = parent
	}
}

func copyFile(src, dst string) error {
	in, err := os.Open(src) // read-only
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
