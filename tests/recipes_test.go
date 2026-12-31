package tests

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// suites are the variables that turn a suite on. A test that asks for one of them is
// skipped by `go test ./...`, and is run only where a recipe names it.
var suites = []string{
	"CB_GOLDEN", "CB_COMPAT", "CB_SANITIZE", "CB_PANICS", "CB_WASI", "CB_PROOF", "CB_EDITORS", "CB_RACE", "CB_STATIC", "CB_SQLITE", "CB_NETS",
}

// recipeOfTests finds the tests that a recipe asks `go test` for, and the package they are in.
var recipeOfTests = regexp.MustCompile(`go test \./(tests|internal/build) -run '([^']+)'`)

// TestRecipesNameEveryTest: each test of a suite is named by a recipe of the justfile, or
// no gate and no job of the CI would ever run it, and each name in a recipe is a test, or
// the recipe would pass without it.
func TestRecipesNameEveryTest(t *testing.T) {
	text, err := os.ReadFile("../justfile")
	if err != nil {
		t.Fatal(err)
	}
	asked := []string{}
	for _, m := range recipeOfTests.FindAllStringSubmatch(string(text), -1) {
		asked = append(asked, m[2])
	}
	if len(asked) < 5 {
		t.Fatalf("%d recipes that run tests were found in the justfile: %q", len(asked), asked)
	}
	gated, all := testsOfSuites(t)
	for _, name := range gated {
		if !slices.ContainsFunc(asked, func(p string) bool { return regexp.MustCompile(p).MatchString(name) }) {
			t.Errorf("%s is skipped unless a suite is on, and no recipe of the justfile names it", name)
		}
	}
	for _, p := range asked {
		for name := range strings.SplitSeq(strings.Trim(p, "^()$"), "|") {
			exact := strings.HasSuffix(p, "$")
			if !slices.ContainsFunc(all, func(test string) bool {
				return test == name || !exact && strings.HasPrefix(test, name)
			}) {
				t.Errorf("a recipe of the justfile names the test %s, and there is none", name)
			}
		}
	}
}

// testsOfSuites returns the tests of this package and of internal/build that read the variable of a
// suite, themselves or through a function they call, and all of their tests.
func testsOfSuites(t *testing.T) (gated, all []string) {
	t.Helper()
	files, err := filepath.Glob("*_test.go")
	if err != nil {
		t.Fatal(err)
	}
	more, err := filepath.Glob("../internal/build/*_test.go")
	if err != nil {
		t.Fatal(err)
	}
	files = append(files, more...)
	reads, calls := map[string]bool{}, map[string][]string{}
	for _, path := range files {
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range file.Decls {
			f, ok := d.(*ast.FuncDecl)
			if !ok || f.Recv != nil || f.Body == nil {
				continue
			}
			name := f.Name.Name
			if strings.HasPrefix(name, "Test") && name != "TestMain" {
				all = append(all, name)
			}
			ast.Inspect(f.Body, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				switch fun := call.Fun.(type) {
				case *ast.Ident:
					calls[name] = append(calls[name], fun.Name)
				case *ast.SelectorExpr:
					if fun.Sel.Name == "Getenv" && slices.Contains(suites, literal(call)) {
						reads[name] = true
					}
				}
				return true
			})
		}
	}
	for again := true; again; {
		again = false
		for name, called := range calls {
			if !reads[name] && slices.ContainsFunc(called, func(f string) bool { return reads[f] }) {
				reads[name], again = true, true
			}
		}
	}
	for _, name := range all {
		if reads[name] {
			gated = append(gated, name)
		}
	}
	return gated, all
}

// literal returns the text of the one argument of a call, or nothing where it is no
// literal.
func literal(call *ast.CallExpr) string {
	if len(call.Args) != 1 {
		return ""
	}
	lit, ok := call.Args[0].(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return ""
	}
	text, err := strconv.Unquote(lit.Value)
	if err != nil {
		return ""
	}
	return text
}
