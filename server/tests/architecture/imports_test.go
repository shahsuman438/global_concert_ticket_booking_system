// Package architecture_test checks the dependency rules between internal packages,
// which files in one Go package cannot enforce by themselves.
package architecture_test

import (
	"go/parser"
	"go/token"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const (
	module      = "concert-booking/server/internal/"
	internalDir = "../../internal"
)

// imports returns what a source file imports.
func imports(t *testing.T, file string) []string {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), file, nil, parser.ImportsOnly)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, spec := range f.Imports {
		path, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, path)
	}
	return out
}

// sources returns a package's non-test files.
func sources(t *testing.T, pkg string) []string {
	t.Helper()
	all, err := filepath.Glob(filepath.Join(internalDir, pkg, "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	files := slices.DeleteFunc(all, func(f string) bool { return strings.HasSuffix(f, "_test.go") })
	if len(files) == 0 {
		t.Fatalf("no source files in %s", pkg)
	}
	return files
}

func TestPackageDependencies(t *testing.T) {
	allowed := map[string][]string{
		"common":       {},
		"tier":         {},
		"tasks":        {},
		"notification": {"tasks", "tier"},
		"booking":      {"common", "tier", "tasks"},
		"event":        {"common", "tier"},
	}
	for pkg, deps := range allowed {
		for _, file := range sources(t, pkg) {
			for _, path := range imports(t, file) {
				if dep, ok := strings.CutPrefix(path, module); ok && !slices.Contains(deps, dep) {
					t.Errorf("%s imports %s", file, dep)
				}
			}
		}
	}
}

func TestBusinessLogicIsFreeOfTransportAndStorage(t *testing.T) {
	logic := map[string][]string{
		"booking":      {"service.go", "data.go"},
		"event":        {"service.go", "data.go"},
		"tasks":        {"worker.go", "data.go"},
		"notification": {"handler.go", "data.go"},
	}
	for pkg, names := range logic {
		for _, name := range names {
			file := filepath.Join(internalDir, pkg, name)
			for _, path := range imports(t, file) {
				if path == "net/http" || strings.HasPrefix(path, "github.com/jackc/") {
					t.Errorf("%s imports %s", file, path)
				}
			}
		}
	}
}
