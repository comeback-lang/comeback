package main

import (
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

var wantComment = regexp.MustCompile(`// want((?: CG\d\d)+)`)

// analyzeFixture type checks one fixture file as a package of its own and returns the
// findings and the expectations, both as sorted "line: rule" strings. A fixture marks each
// line that must be reported with a trailing `// want CGnn` comment.
func analyzeFixture(t *testing.T, path string) (got, want []string) {
	t.Helper()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, nil, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	pkg, info, err := typeCheck(fset, "example.com/mod/fixture", []*ast.File{file}, importer.Default())
	if err != nil {
		t.Fatalf("fixture does not type check: %v", err)
	}
	cfg := Config{
		ModulePath:  "example.com/mod",
		HostPackage: strings.HasPrefix(filepath.Base(path), "host_"),
	}
	for _, f := range Analyze(fset, []*ast.File{file}, pkg, info, cfg) {
		got = append(got, fmt.Sprintf("%d: %s", f.Pos.Line, f.Rule))
	}
	for _, group := range file.Comments {
		for _, comment := range group.List {
			m := wantComment.FindStringSubmatch(comment.Text)
			if m == nil {
				continue
			}
			line := fset.Position(comment.Pos()).Line
			for _, rule := range strings.Fields(m[1]) {
				want = append(want, fmt.Sprintf("%d: %s", line, rule))
			}
		}
	}
	sort.Strings(got)
	sort.Strings(want)
	return got, want
}

func TestFixtures(t *testing.T) {
	paths, err := filepath.Glob("testdata/*.go")
	if err != nil || len(paths) == 0 {
		t.Fatalf("no fixtures found: %v", err)
	}
	covered := map[string]bool{}
	ran := 0
	for _, path := range paths {
		name := filepath.Base(path)
		t.Run(name, func(t *testing.T) {
			ran++
			got, want := analyzeFixture(t, path)
			if strings.HasSuffix(name, "good.go") && len(want) != 0 {
				t.Fatalf("a good fixture must expect no findings")
			}
			if strings.Join(got, "\n") != strings.Join(want, "\n") {
				t.Errorf("findings differ\n got: %v\nwant: %v", got, want)
			}
			for _, w := range want {
				covered[w[strings.Index(w, "CG"):]] = true
			}
		})
	}
	if ran != len(paths) {
		return // a -run filter selected some fixtures only; coverage cannot be judged
	}
	for n := 1; n <= 14; n++ {
		rule := fmt.Sprintf("CG%02d", n)
		if !covered[rule] {
			t.Errorf("no fixture expects a %s finding", rule)
		}
	}
}

func TestBadVerb(t *testing.T) {
	cases := []struct{ format, bad string }{
		{"plain text", ""},
		{"%d %s %q %x 100%%", ""},
		{"%5d|%-8s|%02x|%.3s", ""},
		{"%v", "%v"},
		{"ok %d then %+v", "%+v"},
		{"%w", "%w"},
		{"trailing %", "%"},
		{"%*d", "%*"},
	}
	for _, c := range cases {
		if got := badVerb(c.format); got != c.bad {
			t.Errorf("badVerb(%q) = %q, want %q", c.format, got, c.bad)
		}
	}
}

func TestExcluded(t *testing.T) {
	for rel, want := range map[string]bool{
		"tools": true, "tools/cbvet": true, "tests": true, "tests/golden": true,
		"internal/cli": false, "cmd/cb": false, "toolsmith": false, "internal/tests": false,
	} {
		if got := excluded(rel); got != want {
			t.Errorf("excluded(%q) = %v, want %v", rel, got, want)
		}
	}
}
