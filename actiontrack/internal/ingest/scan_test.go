package ingest

import (
	"os"
	"path/filepath"
	"sort"
	"testing"

	"actiontrack/internal/testutil"
)

func write(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func byPath(files []File) map[string]File {
	m := map[string]File{}
	for _, f := range files {
		m[f.Path] = f
	}
	return m
}

func TestScanClassification(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "good.md"), []byte("# Meeting: x\n"))
	write(t, filepath.Join(dir, "empty.md"), nil)
	write(t, filepath.Join(dir, "nul.md"), []byte("abc\x00def"))
	write(t, filepath.Join(dir, "badutf8.md"), []byte{0xff, 0xfe, 'a'})
	write(t, filepath.Join(dir, "draft.txt"), []byte("hello"))

	files, err := Scan(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	got := byPath(files)
	tests := []struct {
		name   string
		status Status
		reason Reason
	}{
		{"good.md", StatusOK, ""},
		{"empty.md", StatusSkipped, ReasonEmpty},
		{"nul.md", StatusSkipped, ReasonBinary},
		{"badutf8.md", StatusSkipped, ReasonBinary},
		{"draft.txt", StatusSkipped, ReasonNonMD},
	}
	if len(files) != len(tests) {
		t.Fatalf("got %d files, want %d", len(files), len(tests))
	}
	for _, tc := range tests {
		f, ok := got[tc.name]
		if !ok {
			t.Errorf("%s missing", tc.name)
			continue
		}
		if f.Status != tc.status || f.Reason != tc.reason {
			t.Errorf("%s: got %s/%s, want %s/%s", tc.name, f.Status, f.Reason, tc.status, tc.reason)
		}
		if tc.status == StatusOK && len(f.Content) == 0 {
			t.Errorf("%s: ok file has no content", tc.name)
		}
		if tc.status == StatusSkipped && (f.Content != nil || f.Warning == "") {
			t.Errorf("%s: skipped file needs warning and no content", tc.name)
		}
	}
}

func TestScanUnreadable(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can read everything")
	}
	dir := t.TempDir()
	p := filepath.Join(dir, "secret.md")
	write(t, p, []byte("x"))
	if err := os.Chmod(p, 0); err != nil {
		t.Fatal(err)
	}
	files, err := Scan(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || files[0].Reason != ReasonUnreadable {
		t.Fatalf("got %+v, want one unreadable file", files)
	}
}

func TestScanSymlinks(t *testing.T) {
	outside := t.TempDir()
	write(t, filepath.Join(outside, "ext.md"), []byte("outside"))
	dir := t.TempDir()
	write(t, filepath.Join(dir, "real.md"), []byte("inside"))
	if err := os.Symlink(filepath.Join(outside, "ext.md"), filepath.Join(dir, "escape.md")); err != nil {
		t.Skip("symlinks unsupported:", err)
	}
	if err := os.Symlink(filepath.Join(dir, "real.md"), filepath.Join(dir, "alias.md")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, "gone.md"), filepath.Join(dir, "dangling.md")); err != nil {
		t.Fatal(err)
	}
	got := byPath(mustScan(t, dir, false))
	if got["escape.md"].Reason != ReasonSymlinkOutside {
		t.Errorf("escape.md: %+v", got["escape.md"])
	}
	if got["alias.md"].Status != StatusOK {
		t.Errorf("alias.md inside folder should be ok: %+v", got["alias.md"])
	}
	if got["dangling.md"].Reason != ReasonUnreadable {
		t.Errorf("dangling.md: %+v", got["dangling.md"])
	}
}

func mustScan(t *testing.T, dir string, rec bool) []File {
	t.Helper()
	files, err := Scan(dir, rec)
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestScanRecursion(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "top.md"), []byte("a"))
	write(t, filepath.Join(dir, "sub", "nested.md"), []byte("b"))
	if n := len(mustScan(t, dir, false)); n != 1 {
		t.Errorf("non-recursive: %d files, want 1", n)
	}
	files := mustScan(t, dir, true)
	if len(files) != 2 || files[0].Path != "sub/nested.md" || files[1].Path != "top.md" {
		t.Errorf("recursive: %+v", files)
	}
}

func TestScanErrors(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "f.md"), []byte("a"))
	tests := []struct{ name, arg string }{
		{"empty arg", ""},
		{"missing", filepath.Join(dir, "nope")},
		{"traversal", dir + "/../" + filepath.Base(dir)},
		{"file not dir", filepath.Join(dir, "f.md")},
	}
	for _, tc := range tests {
		if _, err := Scan(tc.arg, false); err == nil {
			t.Errorf("%s: expected error", tc.name)
		}
	}
}

func TestScanRealNotesCopy(t *testing.T) {
	dir := testutil.TempFixtureDir(t)
	before, err := testutil.NotesHash(dir)
	if err != nil {
		t.Fatal(err)
	}
	files := mustScan(t, dir, false)
	if len(files) != 36 {
		t.Fatalf("seen %d files, want 36", len(files))
	}
	var ok int
	reasons := map[Reason]int{}
	for _, f := range files {
		if f.Status == StatusOK {
			ok++
		} else {
			reasons[f.Reason]++
		}
	}
	if ok != 33 || reasons[ReasonEmpty] != 1 || reasons[ReasonBinary] != 1 || reasons[ReasonNonMD] != 1 {
		t.Errorf("ok=%d reasons=%v, want 33 ok and one each of empty/binary/non_md", ok, reasons)
	}
	byp := byPath(files)
	if byp["2026-09-09-notes-final-v2.md"].Reason != ReasonEmpty ||
		byp["scratch.md"].Reason != ReasonBinary ||
		byp["2026-09-19-offsite-draft.txt"].Reason != ReasonNonMD {
		t.Errorf("wrong files skipped: %+v", reasons)
	}
	paths := make([]string, len(files))
	for i, f := range files {
		paths[i] = f.Path
	}
	if !sort.StringsAreSorted(paths) {
		t.Error("files not sorted")
	}
	again := mustScan(t, dir, false)
	for i := range files {
		if files[i].Path != again[i].Path {
			t.Fatal("order not deterministic")
		}
	}
	after, err := testutil.NotesHash(dir)
	if err != nil {
		t.Fatal(err)
	}
	if before != after {
		t.Error("scan modified files")
	}
}
