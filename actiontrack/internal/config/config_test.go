package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolvePrecedence(t *testing.T) {
	tests := []struct {
		name, flag, env, want string
	}{
		{"flag wins", "f.db", "e.db", "f.db"},
		{"env over default", "", "e.db", "e.db"},
		{"default", "", "", DefaultDB},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			getenv := func(string) string { return tc.env }
			if got := DBPath(tc.flag, getenv); got != tc.want {
				t.Errorf("DBPath = %q, want %q", got, tc.want)
			}
		})
	}
	getenv := func(k string) string {
		if k == EnvPeople {
			return "env.yaml"
		}
		return ""
	}
	if got := PeoplePath("", getenv); got != "env.yaml" {
		t.Errorf("PeoplePath env = %q", got)
	}
	if got := PeoplePath("", func(string) string { return "" }); got != DefaultPeople {
		t.Errorf("PeoplePath default = %q", got)
	}
}

func TestCleanNotesDir(t *testing.T) {
	tests := []struct {
		arg     string
		wantErr bool
	}{
		{"", true},
		{"../notes", true},
		{"a/../b", true},
		{"/abs/../x", true},
		{"a\x00b", true},
		{"notes", false},
		{"./notes//sub/", false},
		{"/abs/notes", false},
	}
	for _, tc := range tests {
		got, err := CleanNotesDir(tc.arg)
		if (err != nil) != tc.wantErr {
			t.Errorf("CleanNotesDir(%q) err = %v, wantErr %v", tc.arg, err, tc.wantErr)
			continue
		}
		if err == nil && (!filepath.IsAbs(got) || got != filepath.Clean(got)) {
			t.Errorf("CleanNotesDir(%q) = %q, want absolute cleaned", tc.arg, got)
		}
	}
}

func TestCheckStoreOutsideNotes(t *testing.T) {
	root := t.TempDir()
	notes := filepath.Join(root, "notes")
	other := filepath.Join(root, "other")
	for _, d := range []string{notes, filepath.Join(notes, "sub"), other} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink(notes, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	t.Chdir(root)

	tests := []struct {
		name    string
		db      string
		wantErr bool
	}{
		{"directly inside", filepath.Join(notes, "a.db"), true},
		{"nested not yet created", filepath.Join(notes, "sub", "new", "a.db"), true},
		{"via symlink", filepath.Join(link, "a.db"), true},
		{"relative inside", "notes/a.db", true},
		{"relative dotted inside", "other/../notes/a.db", true},
		{"outside", filepath.Join(other, "a.db"), false},
		{"sibling with same prefix", filepath.Join(root, "notes2", "a.db"), false},
		{"relative outside", ".actiontrack/a.db", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := CheckStoreOutsideNotes(tc.db, notes)
			if (err != nil) != tc.wantErr {
				t.Errorf("err = %v, wantErr %v", err, tc.wantErr)
			}
		})
	}
}

func TestPrepareStoreDirPermissions(t *testing.T) {
	db := filepath.Join(t.TempDir(), ".actiontrack", "actiontrack.db")
	if err := PrepareStoreDir(db); err != nil {
		t.Fatal(err)
	}
	di, err := os.Stat(filepath.Dir(db))
	if err != nil {
		t.Fatal(err)
	}
	if di.Mode().Perm() != DirPerm {
		t.Errorf("dir perm = %o, want %o", di.Mode().Perm(), DirPerm)
	}
	fi, err := os.Stat(db)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != FilePerm {
		t.Errorf("file perm = %o, want %o", fi.Mode().Perm(), FilePerm)
	}
	// existing file is left untouched
	if err := os.WriteFile(db, []byte("x"), FilePerm); err != nil {
		t.Fatal(err)
	}
	if err := PrepareStoreDir(db); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(db); string(b) != "x" {
		t.Errorf("existing file modified: %q", b)
	}
}
