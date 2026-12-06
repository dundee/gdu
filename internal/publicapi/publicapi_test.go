package publicapi

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"go/build"
	"go/importer"
	"go/token"
	"go/types"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
)

// Every package of the module outside internal/ is public, and the public
// packages expose no types of internal packages.
func TestPublicAPIUsesNoInternalTypes(t *testing.T) {
	exports := exportData(t)
	imp := importer.ForCompiler(token.NewFileSet(), "gc", func(path string) (io.ReadCloser, error) {
		file, ok := exports[path]
		if !ok {
			return nil, fmt.Errorf("no export data for %s", path)
		}
		return os.Open(file)
	})

	for _, path := range Packages {
		pkg, err := imp.Import(path)
		if err != nil {
			t.Fatalf("importing %s: %v", path, err)
		}
		for _, name := range pkg.Scope().Names() {
			obj := pkg.Scope().Lookup(name)
			if !obj.Exported() {
				continue
			}
			c := checker{t: t, where: pkg.Name() + "." + name, seen: map[types.Type]bool{}}
			c.check(obj.Type(), true)
		}
	}
}

func TestEveryPackageOutsideInternalIsListed(t *testing.T) {
	modPath, modDir := currentModule(t)
	pkgs, err := nonInternalPackages(modPath, modDir)
	if err != nil {
		t.Fatal(err)
	}
	listed := map[string]bool{"github.com/dundee/gdu/v6/cmd/gdu": true}
	for _, path := range Packages {
		listed[path] = true
	}
	for _, path := range pkgs {
		if !listed[path] {
			t.Errorf("%s can be imported by other modules: move it to internal/ or add it to Packages", path)
		}
	}
}

func TestNonInternalPackagesIgnoresTransientDirs(t *testing.T) {
	root := t.TempDir()
	mustWrite := func(rel, content string) {
		t.Helper()
		full := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	mustWrite("go.mod", "module example.com/mod\ngo 1.26.0\n")
	mustWrite("pkg/a/a.go", "package a\n")
	mustWrite("pkg/onlytest/a_test.go", "package onlytest_test\n")
	mustWrite("pkg/ignored/a.go", "//go:build ignore\n\npackage ignored\n")
	mustWrite("pkg/vendor/v.go", "package vendor\n")
	mustWrite("internal/secret/s.go", "package secret\n")
	mustWrite("pkg/internal/hidden/h.go", "package hidden\n")
	mustWrite("testdata/td.go", "package testdata\n")
	mustWrite(".hidden/h.go", "package hidden\n")
	mustWrite("_under/u.go", "package under\n")
	mustWrite("vendor/v/v.go", "package v\n")
	mustWrite("submod/go.mod", "module example.com/sub\ngo 1.26.0\n")
	mustWrite("submod/s/s.go", "package s\n")

	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		testDir := filepath.Join(root, "pkg", "a", "test_dir")
		nested := filepath.Join(testDir, "nested", "subnested")
		for {
			select {
			case <-done:
				return
			default:
				_ = os.MkdirAll(nested, 0o755)
				_ = os.WriteFile(filepath.Join(nested, "file"), []byte("hello"), 0o600)
				_ = os.RemoveAll(testDir)
			}
		}
	}()

	want := []string{
		"example.com/mod/pkg/a",
		"example.com/mod/pkg/onlytest",
		"example.com/mod/pkg/vendor",
	}
	for range 50 {
		got, err := nonInternalPackages("example.com/mod", root)
		if err != nil {
			close(done)
			wg.Wait()
			t.Fatalf("nonInternalPackages failed during concurrent dir churn: %v", err)
		}
		if !slices.Equal(got, want) {
			close(done)
			wg.Wait()
			t.Fatalf("got %v, want %v", got, want)
		}
	}
	close(done)
	wg.Wait()
}

func currentModule(t *testing.T) (string, string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "go", "list", "-m", "-f", "{{.Path}}\t{{.Dir}}")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list -m: %v\n%s", err, stderr.String())
	}
	modPath, modDir, ok := strings.Cut(strings.TrimSpace(string(out)), "\t")
	if !ok || modPath == "" || modDir == "" {
		t.Fatalf("unexpected go list -m output: %q", out)
	}
	return modPath, modDir
}

// nonInternalPackages returns the import paths of all buildable packages in
// the module outside any internal directory, tolerating transient directories
// (such as test_dir fixtures) created and deleted by concurrent package tests.
func nonInternalPackages(modPath, modDir string) ([]string, error) {
	var pkgs []string
	err := filepath.WalkDir(modDir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			if errors.Is(walkErr, fs.ErrNotExist) {
				return nil
			}
			return walkErr
		}
		if !d.IsDir() {
			return nil
		}
		if shouldSkipDir(modDir, path, d.Name()) {
			return filepath.SkipDir
		}
		ok, err := hasGoFiles(path)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		if !ok {
			return nil
		}
		var noGo *build.NoGoError
		if _, err := build.Default.ImportDir(path, 0); err != nil {
			if errors.As(err, &noGo) || errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			if _, statErr := os.Stat(path); errors.Is(statErr, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		rel, err := filepath.Rel(modDir, path)
		if err != nil {
			return err
		}
		importPath := modPath
		if rel != "." {
			importPath += "/" + filepath.ToSlash(rel)
		}
		pkgs = append(pkgs, importPath)
		return nil
	})
	return pkgs, err
}

func shouldSkipDir(modDir, path, name string) bool {
	if path == modDir {
		return false
	}
	if name == "internal" || name == "testdata" ||
		strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") {
		return true
	}
	if name == "vendor" && filepath.Dir(path) == modDir {
		return true
	}
	_, err := os.Stat(filepath.Join(path, "go.mod"))
	return err == nil
}

func hasGoFiles(dir string) (bool, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false, err
	}
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".go") {
			return true, nil
		}
	}
	return false, nil
}

// A program scanning directories with pkg/analyze links neither the
// databases, which pkg/analyze/badger and pkg/analyze/sqlite bring in, nor
// the terminal UI.
func TestAnalyzeLinksNoDatabaseNorUI(t *testing.T) {
	out, err := exec.CommandContext(t.Context(), "go", "list", "-deps", "github.com/dundee/gdu/v6/pkg/analyze").Output()
	if err != nil {
		t.Fatal(err)
	}
	for path := range strings.FieldsSeq(string(out)) {
		for _, heavy := range []string{"github.com/dgraph-io/", "modernc.org/", "github.com/rivo/tview", "github.com/gdamore/tcell"} {
			if strings.HasPrefix(path, heavy) {
				t.Errorf("pkg/analyze depends on %s", path)
			}
		}
	}
}

// exportData returns the files holding the compiled export data of the
// public packages and their dependencies, by import path.
func exportData(t *testing.T) map[string]string {
	t.Helper()
	args := append([]string{"list", "-export", "-deps", "-f", "{{.ImportPath}}\t{{.Export}}"}, Packages...)
	cmd := exec.CommandContext(t.Context(), "go", args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list: %v\n%s", err, stderr.String())
	}
	exports := map[string]string{}
	scanner := bufio.NewScanner(bytes.NewReader(out))
	for scanner.Scan() {
		if path, file, ok := strings.Cut(scanner.Text(), "\t"); ok && file != "" {
			exports[path] = file
		}
	}
	return exports
}

type checker struct {
	t     *testing.T
	where string
	seen  map[types.Type]bool
}

// check reports types of internal packages used by typ. Named types of other
// packages are not looked into, as each public package is checked on its own.
func (c *checker) check(typ types.Type, declared bool) {
	if c.seen[typ] {
		return
	}
	c.seen[typ] = true

	switch typ := typ.(type) {
	case *types.Alias:
		c.check(types.Unalias(typ), declared)
	case *types.Named:
		if pkg := typ.Obj().Pkg(); pkg != nil && strings.Contains(pkg.Path(), "/internal/") {
			c.t.Errorf("%s uses %s.%s", c.where, pkg.Path(), typ.Obj().Name())
			return
		}
		if !declared {
			return
		}
		c.check(typ.Underlying(), false)
		for method := range typ.Methods() {
			if method.Exported() {
				c.check(method.Type(), false)
			}
		}
	case *types.Pointer:
		c.check(typ.Elem(), false)
	case *types.Slice:
		c.check(typ.Elem(), false)
	case *types.Array:
		c.check(typ.Elem(), false)
	case *types.Map:
		c.check(typ.Key(), false)
		c.check(typ.Elem(), false)
	case *types.Chan:
		c.check(typ.Elem(), false)
	case *types.Signature:
		for param := range typ.Params().Variables() {
			c.check(param.Type(), false)
		}
		for result := range typ.Results().Variables() {
			c.check(result.Type(), false)
		}
	case *types.Struct:
		for field := range typ.Fields() {
			if field.Exported() || field.Embedded() {
				c.check(field.Type(), false)
			}
		}
	case *types.Interface:
		for method := range typ.Methods() {
			c.check(method.Type(), false)
		}
		for embedded := range typ.EmbeddedTypes() {
			c.check(embedded, false)
		}
	}
}
