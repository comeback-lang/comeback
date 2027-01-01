// Command cbvet checks that the Stage 0 compiler stays inside Convertible Go, the subset of
// Go that `cb convert` translates completely. It runs in CI from the first milestone, so
// that porting the compiler to comeback holds no surprise.
//
// Usage:
//
//	go run ./tools/cbvet [packages]     (default ./...)
//
// It prints one line for each finding, as `file:line:col: CGnn: message`, and exits 1 if
// there is any. There is no way to suppress a finding: the code changes, or the rule does.
//
// Packages under tools/ and tests/, and all _test.go files, are not checked. They are
// development tooling and are never converted.
//
// A file that uses cgo, or that build constraints exclude on the platform cbvet runs on,
// cannot be type checked here. Such a file gets the import rule (CG01) and nothing else, so
// platform specific files are fully checked only by a run on their own platform.
//
// # Rules
//
//	CG01  imports come from the allowlist; os, os/exec, runtime, syscall and time only in
//	      internal/host
//	CG02  no goroutines, channels or select
//	CG03  no pointer types in struct fields, slices, arrays, maps, package variables or
//	      type declarations (receivers, parameters and locals may be pointers)
//	CG04  a package variable is never assigned, incremented or addressed after its declaration
//	CG05  append only in the form x = append(x, ...)
//	CG06  no reslicing in place; a slice expression is never stored, appended as an
//	      element, or returned
//	CG07  no struct embedding
//	CG08  error is the last result; a return that carries an error returns zero values
//	      for everything else, and is never a bare return
//	CG09  nil only as the error operand of a return or in a comparison with an error
//	CG10  no recover
//	CG11  a function literal is called, passed as an argument, or bound to a local
//	      variable; a local function value is never returned or stored
//	CG12  no init functions, no goto, no go:linkname, no assembly
//	CG13  only the fmt print and format functions; formats are constants using only
//	      %d %s %q %x %%, with operands of basic types
//	CG14  range over a map either collects its keys into a slice that the next statement
//	      sorts, or is a loop whose result cannot depend on the order (integer counting,
//	      constant flags, writes under the loop key, constant returns); maps.Keys,
//	      maps.Values and maps.All only inside slices.Sorted
//
// # What it cannot check
//
// Some Stage 0 rules are not mechanical and remain matters for code review: slice aliasing
// beyond what CG05 and CG06 catch, a closure that the function it is passed to keeps, an
// interface value whose dynamic value is also referenced from elsewhere, and the interning
// of repeated strings.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// listedPackage is the part of `go list -json` output that cbvet reads.
type listedPackage struct {
	ImportPath     string
	Dir            string
	GoFiles        []string
	CgoFiles       []string
	IgnoredGoFiles []string
	SFiles         []string
	Standard       bool
	Module         *struct {
		Path string
		Main bool
	}
	Error *struct{ Err string }
}

func run(args []string, stdout, stderr io.Writer) int {
	patterns := args
	if len(patterns) == 0 {
		patterns = []string{"./..."}
	}
	pkgs, err := listPackages(patterns)
	if err != nil {
		fmt.Fprintf(stderr, "cbvet: %v\n", err)
		return 2
	}

	fset := token.NewFileSet()
	imp := &moduleImporter{own: map[string]*types.Package{}, std: importer.Default()}
	var findings []Finding
	checked := 0
	for _, lp := range pkgs {
		if lp.Standard || lp.Module == nil || !lp.Module.Main {
			continue
		}
		if lp.Error != nil {
			fmt.Fprintf(stderr, "cbvet: %s: %s\n", lp.ImportPath, lp.Error.Err)
			return 2
		}
		rel := strings.TrimPrefix(strings.TrimPrefix(lp.ImportPath, lp.Module.Path), "/")
		if excluded(rel) {
			continue
		}
		files, err := parseFiles(fset, lp)
		if err != nil {
			fmt.Fprintf(stderr, "cbvet: %v\n", err)
			return 2
		}
		pkg, info, err := typeCheck(fset, lp.ImportPath, files, imp)
		if err != nil {
			fmt.Fprintf(stderr, "cbvet: %s does not type check: %v\n", lp.ImportPath, err)
			return 2
		}
		imp.own[lp.ImportPath] = pkg
		cfg := Config{ModulePath: lp.Module.Path, HostPackage: rel == "internal/host"}
		findings = append(findings, Analyze(fset, files, pkg, info, cfg)...)
		unchecked, err := importFindings(fset, lp, cfg)
		if err != nil {
			fmt.Fprintf(stderr, "cbvet: %v\n", err)
			return 2
		}
		findings = append(findings, unchecked...)
		for _, name := range lp.SFiles {
			findings = append(findings, Finding{
				Pos:     token.Position{Filename: filepath.Join(lp.Dir, name), Line: 1, Column: 1},
				Rule:    "CG12",
				Message: "assembly files are not Convertible Go",
			})
		}
		checked++
	}

	sortFindings(findings)
	cwd, _ := os.Getwd()
	for _, f := range findings {
		name := f.Pos.Filename
		if rel, err := filepath.Rel(cwd, name); err == nil && !strings.HasPrefix(rel, "..") {
			name = rel
		}
		fmt.Fprintf(stdout, "%s:%d:%d: %s: %s\n", name, f.Pos.Line, f.Pos.Column, f.Rule, f.Message)
	}
	if len(findings) > 0 {
		fmt.Fprintf(stderr, "cbvet: %d findings in %d packages\n", len(findings), checked)
		return 1
	}
	fmt.Fprintf(stdout, "cbvet: %d packages are Convertible Go\n", checked)
	return 0
}

// excluded reports whether a package, named by its path inside the module, is development
// tooling that is never converted.
func excluded(rel string) bool {
	for _, root := range []string{"tools", "tests"} {
		if rel == root || strings.HasPrefix(rel, root+"/") {
			return true
		}
	}
	return false
}

// listPackages asks the go command for the packages matching the patterns and everything
// they depend on. With -deps the output lists dependencies before their dependents, which
// is the order type checking needs.
func listPackages(patterns []string) ([]listedPackage, error) {
	args := append([]string{"list", "-e", "-json", "-deps"}, patterns...)
	cmd := exec.Command("go", args...)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go list: %v\n%s", err, stderr.String())
	}
	var pkgs []listedPackage
	dec := json.NewDecoder(strings.NewReader(string(out)))
	for {
		var lp listedPackage
		if err := dec.Decode(&lp); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			return nil, fmt.Errorf("reading go list output: %v", err)
		}
		pkgs = append(pkgs, lp)
	}
	return pkgs, nil
}

func parseFiles(fset *token.FileSet, lp listedPackage) ([]*ast.File, error) {
	var files []*ast.File
	for _, name := range lp.GoFiles {
		f, err := parser.ParseFile(fset, filepath.Join(lp.Dir, name), nil, parser.ParseComments)
		if err != nil {
			return nil, err
		}
		files = append(files, f)
	}
	return files, nil
}

// importFindings applies the import rule to the files of a package that cannot be type
// checked: those that use cgo, and those excluded by build constraints. Depending on
// whether cgo is enabled, the go command reports a cgo file as one or the other.
func importFindings(fset *token.FileSet, lp listedPackage, cfg Config) ([]Finding, error) {
	var findings []Finding
	names := append(append([]string{}, lp.CgoFiles...), lp.IgnoredGoFiles...)
	for _, name := range names {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, filepath.Join(lp.Dir, name), nil, parser.ImportsOnly)
		if err != nil {
			return nil, err
		}
		findings = append(findings, CheckImports(fset, f, lp.ImportPath, cfg)...)
	}
	return findings, nil
}

func typeCheck(fset *token.FileSet, path string, files []*ast.File, imp types.Importer) (*types.Package, *types.Info, error) {
	info := &types.Info{
		Types:      map[ast.Expr]types.TypeAndValue{},
		Defs:       map[*ast.Ident]types.Object{},
		Uses:       map[*ast.Ident]types.Object{},
		Selections: map[*ast.SelectorExpr]*types.Selection{},
	}
	conf := types.Config{Importer: imp}
	pkg, err := conf.Check(path, fset, files, info)
	return pkg, info, err
}

// moduleImporter resolves imports of the module's own packages from the ones already type
// checked, and everything else through the standard importer.
type moduleImporter struct {
	own map[string]*types.Package
	std types.Importer
}

func (m *moduleImporter) Import(path string) (*types.Package, error) {
	if pkg, ok := m.own[path]; ok {
		return pkg, nil
	}
	return m.std.Import(path)
}

func sortFindings(findings []Finding) {
	sort.SliceStable(findings, func(i, j int) bool {
		a, b := findings[i], findings[j]
		if a.Pos.Filename != b.Pos.Filename {
			return a.Pos.Filename < b.Pos.Filename
		}
		if a.Pos.Line != b.Pos.Line {
			return a.Pos.Line < b.Pos.Line
		}
		if a.Pos.Column != b.Pos.Column {
			return a.Pos.Column < b.Pos.Column
		}
		return a.Rule < b.Rule
	})
}
