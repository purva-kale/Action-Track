package actiontrack_test

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const modPrefix = "actiontrack/internal/"

// Dependency rule (arch §3): cli → app → {domain, store} → model.
// forbidden lists, per package, the internal packages it must not import.
var forbidden = map[string][]string{
	"model":  {"cli", "app", "store", "ingest", "people", "dates", "chains", "email", "config", "testutil"},
	"ingest": {"cli", "app", "store"},
	"people": {"cli", "app", "store"},
	"dates":  {"cli", "app", "store"},
	"chains": {"cli", "app", "store"},
	"email":  {"cli", "app", "store"},
	"store":  {"cli", "app"},
	"config": {"cli", "app", "store"},
	"gmail":  {"cli", "app", "store", "model", "config"},
	"app":    {"cli"},
}

func TestDependencyDirection(t *testing.T) {
	for pkg, banned := range forbidden {
		dir := filepath.Join("internal", pkg)
		files, err := filepath.Glob(filepath.Join(dir, "*.go"))
		if err != nil {
			t.Fatalf("glob %s: %v", dir, err)
		}
		if len(files) == 0 {
			t.Errorf("package %s has no Go files", pkg)
		}
		for _, f := range files {
			if strings.HasSuffix(f, "_test.go") {
				continue
			}
			af, err := parser.ParseFile(token.NewFileSet(), f, nil, parser.ImportsOnly)
			if err != nil {
				t.Fatalf("parse %s: %v", f, err)
			}
			for _, imp := range af.Imports {
				path, _ := strconv.Unquote(imp.Path.Value)
				if !strings.HasPrefix(path, modPrefix) {
					continue
				}
				dep := strings.TrimPrefix(path, modPrefix)
				for _, b := range banned {
					if dep == b {
						t.Errorf("%s imports forbidden package %s", f, dep)
					}
				}
			}
		}
	}
}

func TestExampleFileHasOnlyPlaceholderAddresses(t *testing.T) {
	data, err := os.ReadFile("people.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(data), "\n") {
		if i := strings.Index(line, "@"); i >= 0 && !strings.Contains(line, "@example.com") {
			t.Errorf("non-placeholder address: %q", line)
		}
	}
}
