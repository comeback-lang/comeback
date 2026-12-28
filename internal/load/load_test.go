package load

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/target"
)

// module writes the files of a program into a new directory and returns it.
func module(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, text := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

const mod = "module example.com/app\n\ncb 0.1\n"

// ofProgram returns the packages and the files of a build that are the program's own. The
// package `runtime` is in every build, after them, and no file of it is named like one of
// the program.
func ofProgram(t *testing.T, prog Program) ([]Package, []source.File) {
	t.Helper()
	parts := prog.File.Parts()
	last := prog.Packages[len(prog.Packages)-1]
	for last.Builtin {
		prog.Packages = prog.Packages[:len(prog.Packages)-1]
		last = prog.Packages[len(prog.Packages)-1]
	}
	if !last.Held || last.Path != "runtime" || last.Name != "runtime" || len(last.Files) == 0 {
		t.Fatalf("the last package is %+v, and not the package runtime", last)
	}
	first := last.Files[0]
	for i, part := range parts {
		if part.Held != (i >= first) || part.Held != strings.HasPrefix(part.Path, "cb:runtime/") {
			t.Errorf("file %d is %s, held: %v", i, part.Path, part.Held)
		}
	}
	return prog.Packages[:len(prog.Packages)-1], parts[:first]
}

// The packages of a program come in the order they are initialized: a package after
// the packages it imports, and among those that are ready the one whose path sorts
// first. The order does not depend on the order of the imports in the files.
func TestPackagesInOrderOfInitialization(t *testing.T) {
	dir := module(t, map[string]string{
		"cb.mod":       mod,
		"cmd/app/a.cb": "package main\n\nimport (\n\t\"example.com/app/zeta\"\n\t\"example.com/app/beta\"\n)\n\nfunc main() {}\n",
		"zeta/z.cb":    "package zeta\n\nimport \"example.com/app/core\"\n",
		"beta/b.cb":    "package beta\n\nimport \"example.com/app/core\"\nimport \"example.com/app/alpha\"\n",
		"alpha/a.cb":   "package alpha\n",
		"core/c.cb":    "package core\n",
	})
	prog, diags := Load([]string{filepath.Join(dir, "cmd", "app")}, target.Native)
	if len(diags) != 0 {
		t.Fatalf("diagnostics: %+v", diags)
	}
	got := []string{}
	packages, parts := ofProgram(t, prog)
	for _, p := range packages {
		got = append(got, strings.TrimPrefix(p.Path, "example.com/app/")+":"+p.Name)
	}
	want := "alpha:alpha core:core beta:beta zeta:zeta cmd/app:main"
	if strings.Join(got, " ") != want {
		t.Errorf("order %v, want %s", got, want)
	}
	if prog.Target != 4 || prog.Module != "example.com/app" || prog.Name() != "app" {
		t.Errorf("target %d, module %q, name %q", prog.Target, prog.Module, prog.Name())
	}
	// Every import names the package it was resolved to, and each file its package.
	main := prog.Packages[prog.Target]
	if len(main.Imports) != 2 || prog.Packages[main.Imports[0].Package].Name != "zeta" || prog.Packages[main.Imports[1].Package].Name != "beta" {
		t.Errorf("imports of main: %+v", main.Imports)
	}
	for i, p := range packages {
		for _, f := range p.Files {
			if prog.PackageOf(f) != i || !strings.HasPrefix(parts[f].Text, "package "+p.Name) {
				t.Errorf("file %d of package %s: %q", f, p.Path, parts[f].Path)
			}
		}
	}
	for _, imp := range main.Imports {
		if got := prog.File.Slice(imp.Span); got != `"`+imp.Path+`"` {
			t.Errorf("the span of import %s holds %q", imp.Path, got)
		}
	}
}

// The files of a package are the files of its directory that end in .cb, in the order
// of their names, but for tests and files that start with `_` or a dot.
func TestFilesOfAPackage(t *testing.T) {
	dir := module(t, map[string]string{
		"b.cb":      "package main\n",
		"a.cb":      "package main\n\nfunc main() {}\n",
		"a_test.cb": "package main\n",
		"_old.cb":   "package other\n",
		".hid.cb":   "package other\n",
		"notes.txt": "nothing\n",
		"sub/c.cb":  "package sub\n",
	})
	prog, diags := Load([]string{dir}, target.Native)
	if len(diags) != 0 {
		t.Fatalf("diagnostics: %+v", diags)
	}
	names := []string{}
	packages, parts := ofProgram(t, prog)
	for _, part := range parts {
		names = append(names, filepath.Base(part.Path))
	}
	if got := strings.Join(names, " "); got != "a.cb b.cb" {
		t.Errorf("files %q, want a.cb b.cb", got)
	}
	// Without a cb.mod the package is known by its name.
	if len(packages) != 1 || packages[0].Path != "main" || prog.Module != "" {
		t.Errorf("packages %+v", prog.Packages)
	}
	// Files named on the command line are the package, whatever else the directory has.
	prog, diags = Load([]string{filepath.Join(dir, "b.cb")}, target.Native)
	if _, parts = ofProgram(t, prog); len(diags) != 0 || len(parts) != 1 || prog.Name() != "b" {
		t.Errorf("one file: %d parts, name %q, %+v", len(parts), prog.Name(), diags)
	}
}

func TestParseMod(t *testing.T) {
	good := "// the module of the program\nmodule example.com/app // its path\n\ncb 0.1\n"
	m, diags := ParseMod(source.New("cb.mod", good))
	if len(diags) != 0 || m.Path != "example.com/app" || m.Version != "0.1" || good[m.PathSpan.Start:m.PathSpan.End] != "example.com/app" {
		t.Errorf("got %+v, %+v", m, diags)
	}
	for text, want := range map[string]string{
		"":                               "`cb.mod` does not name its module",
		"module a\n":                     "`cb.mod` does not name the version of the language",
		"module a\ncb 1\n":               "`1` is not a version of comeback",
		"module a\ncb 0.01\n":            "`0.01` is not a version of comeback",
		"module a\ncb 0.1\ncb 0.1\n":     "`cb.mod` names the language version twice",
		"module a\ncb 0.1\nreplace a b":  "`replace` lines in `cb.mod` are not supported yet",
		"module a/\ncb 0.1\n":            "`a/` cannot be the path of a module",
		"module a/.b\ncb 0.1\n":          "`a/.b` cannot be the path of a module",
		"module a\r\ncb 0.1\r\nmodule b": "`cb.mod` names the module twice",
	} {
		_, diags := ParseMod(source.New("cb.mod", text))
		if len(diags) != 1 || diags[0].Message != want {
			t.Errorf("%q: got %+v, want %q", text, diags, want)
		}
	}
}

// A file by itself is a program that can import nothing of its own.
func TestSingle(t *testing.T) {
	prog, diags := Single(source.New("x/hello.cb", "package main\n\nimport (\n\t\"app/store\"\n\t\"strings\"\n)\n"), target.Native, NoReader{})
	if len(diags) != 2 || diags[0].Code != "E0901" || diags[1].Code != "E0199" {
		t.Fatalf("got %+v", diags)
	}
	if packages, _ := ofProgram(t, prog); len(packages) != 1 || prog.Name() != "hello" || len(prog.Packages[0].Imports) != 2 || prog.Packages[0].Imports[0].Package != -1 {
		t.Errorf("got %+v", prog.Packages)
	}
}

// An import path is written as its directories are named, letter for letter: the loader
// compares the names itself, so that a disk that takes upper and lower case for one
// letter finds no more than another. The test looks at what the comparison offers,
// the path as the directories are named, and not at what the disk does with the path
// as written, which on such a disk would be found.
func TestImportPathSpeltAsDirectoriesAre(t *testing.T) {
	for _, c := range []struct {
		imported string
		want     string
	}{
		{"example.com/app/Shapes", `"example.com/app/shapes"`},
		{"example.com/app/geo/Plane", `"example.com/app/geo/plane"`},
		{"Example.com/app/Shapes", `"example.com/app/shapes"`},
	} {
		dir := module(t, map[string]string{
			"cb.mod":         mod,
			"main.cb":        "package main\n\nimport \"" + c.imported + "\"\n\nfunc main() {}\n",
			"shapes/a.cb":    "package shapes\n",
			"geo/plane/p.cb": "package plane\n",
		})
		_, diags := Load([]string{dir}, target.Native)
		if len(diags) != 1 || len(diags[0].Fixes) != 1 || diags[0].Fixes[0].Replacement != c.want {
			t.Errorf("%s: got %+v, want one message whose fix is %s", c.imported, diags, c.want)
		}
	}
}
