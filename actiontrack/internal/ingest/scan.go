package ingest

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"actiontrack/internal/config"
)

// Status is the classification of a scanned file.
type Status string

const (
	StatusOK      Status = "ok"
	StatusSkipped Status = "skipped"
)

// Reason explains why a file was skipped.
type Reason string

const (
	ReasonEmpty          Reason = "empty"
	ReasonBinary         Reason = "binary"
	ReasonNonMD          Reason = "non_md"
	ReasonUnreadable     Reason = "unreadable"
	ReasonSymlinkOutside Reason = "symlink_outside"
)

// File is one scanned file. Content is set only for StatusOK files.
type File struct {
	Path    string // slash-separated, relative to the scanned folder
	Status  Status
	Reason  Reason // set when Status is StatusSkipped
	Warning string // human-readable detail for skipped files
	Content []byte
}

// Scan classifies the files in dir in deterministic (sorted) order. Only *.md
// files are read; recursion into sub-folders happens only when recursive is
// true. Files are opened read-only and never modified.
func Scan(dir string, recursive bool) ([]File, error) {
	root, err := config.CleanNotesDir(dir)
	if err != nil {
		return nil, fmt.Errorf("validate notes folder: %w", err)
	}
	info, err := os.Stat(root)
	if err != nil {
		return nil, fmt.Errorf("access notes folder %q: %w", root, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("notes folder %q is not a directory", root)
	}
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, fmt.Errorf("resolve notes folder %q: %w", root, err)
	}

	var files []File
	walkErr := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if p == root {
				return err
			}
			rel := relPath(root, p)
			files = append(files, skipped(rel, ReasonUnreadable, err.Error()))
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			if p != root && !recursive {
				return fs.SkipDir
			}
			return nil
		}
		files = append(files, classify(root, realRoot, p))
		return nil
	})
	if walkErr != nil {
		return nil, fmt.Errorf("scan notes folder %q: %w", root, walkErr)
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	return files, nil
}

func classify(root, realRoot, p string) File {
	rel := relPath(root, p)
	if filepath.Ext(p) != ".md" {
		return skipped(rel, ReasonNonMD, "not a .md file")
	}
	real, err := filepath.EvalSymlinks(p)
	if err != nil {
		return skipped(rel, ReasonUnreadable, err.Error())
	}
	if r, err := filepath.Rel(realRoot, real); err != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) {
		return skipped(rel, ReasonSymlinkOutside, "symlink resolves outside the notes folder")
	}
	f, err := os.Open(p) // read-only
	if err != nil {
		return skipped(rel, ReasonUnreadable, err.Error())
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		return skipped(rel, ReasonUnreadable, "not a regular file")
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return skipped(rel, ReasonUnreadable, err.Error())
	}
	switch {
	case len(data) == 0:
		return skipped(rel, ReasonEmpty, "file is empty")
	case isBinary(data):
		return skipped(rel, ReasonBinary, "contains NUL bytes or invalid UTF-8")
	}
	return File{Path: rel, Status: StatusOK, Content: data}
}

func isBinary(data []byte) bool {
	return !utf8.Valid(data) || strings.IndexByte(string(data), 0) >= 0
}

func skipped(rel string, r Reason, warn string) File {
	return File{Path: rel, Status: StatusSkipped, Reason: r, Warning: warn}
}

func relPath(root, p string) string {
	rel, err := filepath.Rel(root, p)
	if err != nil {
		return filepath.ToSlash(p)
	}
	return filepath.ToSlash(rel)
}
