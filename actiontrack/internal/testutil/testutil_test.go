package testutil

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestClockReturnsInjectedDate(t *testing.T) {
	c := NewClock(2026, time.September, 1)
	if got := c.Now().Format("2006-01-02"); got != "2026-09-01" {
		t.Errorf("Now = %s, want 2026-09-01", got)
	}
}

func TestTempFixtureDirCopiesAll36(t *testing.T) {
	dir := TempFixtureDir(t)
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 36 {
		t.Errorf("copied %d files, want 36", len(entries))
	}
	if dir == notesDir(t) {
		t.Error("fixture dir must not be the source notes dir")
	}
}

func TestTempFixtureDirSubset(t *testing.T) {
	dir := TempFixtureDir(t, "untitled.md")
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 || entries[0].Name() != "untitled.md" {
		t.Errorf("unexpected subset: %v", entries)
	}
}

func TestNotesHashDetectsOneByteChange(t *testing.T) {
	dir := TempFixtureDir(t)
	before, err := NotesHash(dir)
	if err != nil {
		t.Fatal(err)
	}
	again, _ := NotesHash(dir)
	if before != again {
		t.Fatal("hash not deterministic")
	}
	p := filepath.Join(dir, "untitled.md")
	data, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	data = append(data, 'x')
	if err := os.WriteFile(p, data, 0o600); err != nil {
		t.Fatal(err)
	}
	after, _ := NotesHash(dir)
	if before == after {
		t.Error("hash did not change after one-byte edit")
	}
}

func TestNotesHashUnchangedByFixtureUse(t *testing.T) {
	src := notesDir(t)
	before, err := NotesHash(src)
	if err != nil {
		t.Fatal(err)
	}
	_ = TempFixtureDir(t)
	after, _ := NotesHash(src)
	if before != after {
		t.Error("source notes changed")
	}
}

// time.Now may appear only in cmd/ wiring (CLAUDE.md §6).
func TestTimeNowOnlyInCmd(t *testing.T) {
	root := moduleRoot(t)
	internal := filepath.Join(root, "internal")
	err := filepath.WalkDir(internal, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") {
			return err
		}
		f, err := parser.ParseFile(token.NewFileSet(), p, nil, 0)
		if err != nil {
			return err
		}
		ast.Inspect(f, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "Now" {
				return true
			}
			if id, ok := sel.X.(*ast.Ident); ok && id.Name == "time" {
				t.Errorf("%s uses time.Now; inject a clock instead", p)
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
