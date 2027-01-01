package build

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/emit"
	"github.com/comeback-lang/comeback/internal/load"
	"github.com/comeback-lang/comeback/internal/target"
)

const hintsFile = "testdata/hints.txt"

// TestHintsOfTheCases asks for the hints of every run case, which is a program that is right, and compares them
// with the ones in testdata/hints.txt, where each was read by a person when it was written there. Every change that
// one of them offers has to compile: package hint is right about the parameters by itself, before the changes are
// tried. For the declared types it leaves the question to that trial.
//
// With `-args -update` the test writes the file again. A hint that is new there has to be read.
func TestHintsOfTheCases(t *testing.T) {
	paths, err := filepath.Glob(filepath.Join("..", "..", "tests", "run", "*.cb"))
	if err != nil {
		t.Fatal(err)
	}
	asking := []string{} // the programs with a word that a hint can be about
	for _, path := range paths {
		text, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(text), "inout") || strings.Contains(string(text), "mutating func") {
			asking = append(asking, path)
		}
	}
	// In these a view, or an interface value with a copy in it, is made for the parameter once it is not lent for writing
	// any more. The program does the same, and pays for that.
	unshown := []string{"interface_lent_narrowed.cb", "view_method_value.cb"}
	var lock sync.Mutex
	got := []string{}
	sideBySide(t, asking, func(t *testing.T, path string) {
		opts := Options{Source: path, Target: target.Native, Hints: AllHints}
		prog, found := load.LoadWith([]string{path}, target.Native, headerReader{opts: opts})
		lowered, file, diags := front(prog, found, target.Native, false, asked{hints: AllHints}, emit.Roots())
		if diag.Failed(diags) {
			t.Fatal(rendered(file, diags))
		}
		if !slices.ContainsFunc(diags, func(d diag.Diagnostic) bool { return d.Hint }) {
			return
		}
		program, wrong := checked(lowered)
		if len(wrong) != 0 {
			t.Fatal(rendered(file, wrong))
		}
		rows := func(diags []diag.Diagnostic) []string {
			out := []string{}
			for _, d := range diags {
				if d.Hint {
					line, _ := file.Position(d.Primary.Span.Start)
					out = append(out, filepath.Base(path)+":"+strconv.Itoa(line)+": "+d.Code+": "+d.Message)
				}
			}
			return out
		}
		kept := rows(tried(opts, program, file, diags))
		for _, row := range rows(diags) {
			if !slices.Contains(kept, row) && !strings.Contains(row, diag.NeverMutates) && !slices.Contains(unshown, filepath.Base(path)) {
				t.Errorf("the change does not compile that this hint offers, or the program does something else after it:\n%s", row)
			}
		}
		lock.Lock()
		got = append(got, kept...)
		lock.Unlock()
	})
	slices.Sort(got)
	text := strings.Join(got, "\n") + "\n"
	if *updateTurns {
		if err := os.WriteFile(hintsFile, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(hintsFile)
	if err != nil {
		t.Fatal(err)
	}
	known := strings.Split(strings.TrimSpace(string(want)), "\n")
	for _, row := range got {
		if !slices.Contains(known, row) {
			t.Errorf("a new hint, to be read before it goes into %s:\n%s", hintsFile, row)
		}
	}
	for _, row := range known {
		if !slices.Contains(got, row) {
			t.Errorf("no such hint is given any more:\n%s", row)
		}
	}
}

// TestHintsOfAPackage says which hints a package gets by what others can see of it.
func TestHintsOfAPackage(t *testing.T) {
	const reads = "func %s(xs inout []int) int { return len(xs) }\n"
	name := func(n string) string { return strings.Replace(reads, "%s", n, 1) }
	types := "type %s mutating func() int\n\nfunc one() int { return 1 }\n\nfunc first%s() %s { return one }\n"
	typed := func(n string) string { return strings.ReplaceAll(types, "%s", n) }
	// A type for functions, a struct with a field of it, and a function that makes one.
	stored := func(of string, in string, field string, by string) string {
		return "type " + of + " mutating func() int\n\ntype " + in + " struct { " + field + " " + of + " }\n\nfunc " + by + "() " + in + " { return " + in + "{" + field + ": func() int { return 1 }} }\n\n"
	}
	for _, c := range []struct {
		name   string
		files  map[string]string
		source string
		own    []string // what --hints says, by the name in each message
		all    []string // what --hints=all says beside it
	}{
		{"a program", map[string]string{"a.cb": "package main\n\n" + name("Exported") + name("own") + typed("Kept") + "\nfunc main() {}\n"}, "a.cb",
			[]string{"Exported", "own", "Kept"}, []string{}},
		{"a library", map[string]string{"cb.mod": modText, "util/a.cb": "package util\n\n" + name("Exported") + name("own") + typed("Kept")}, "util",
			[]string{"own"}, []string{"Exported", "Kept"}},
		{"a package for its own module", map[string]string{"cb.mod": modText, "internal/util/a.cb": "package util\n\n" + name("Exported") + name("own") + typed("Kept")}, "internal/util",
			[]string{"own"}, []string{"Exported", "Kept"}},
		{"another package of the module", map[string]string{
			"cb.mod":    modText,
			"util/a.cb": "package util\n\n" + name("Exported") + name("own"),
			"app/a.cb":  "package main\n\nimport \"example.com/x/util\"\n\nfunc main() {\n\txs := []int{1}\n\tprintln(util.Exported(&xs))\n}\n",
		}, "app", []string{}, []string{}},
		{"a file for another target", map[string]string{
			"main.cb":  "package main\n\n" + name("size") + name("other") + "\nfunc main() { println(size(&[]int{}), other(&[]int{})) }\n",
			"wasm.cb":  "//cb:build wasip1\n\npackage main\n\nfunc more(xs inout []int) int { return size(&xs) }\n",
			"_not.cb":  "package main\n\nfunc never(xs inout []int) int { return other(&xs) }\n",
			"apart.cb": "//cb:build wasip1\n\npackage main\n\nfunc main() { println(other(1)) }\n",
		}, ".", []string{"other"}, []string{}},
		{"a file that was not named", map[string]string{
			"a.cb": "package util\n\n" + name("size") + name("other"),
			"b.cb": "package util\n\nfunc more(xs inout []int) int { return size(&xs) }\n",
		}, "a.cb", []string{"other"}, []string{}},
		{"a program for each target", map[string]string{
			"util.cb":        "package main\n\n" + name("size") + name("other"),
			"main_here.cb":   "//cb:build !wasm\n\npackage main\n\nfunc main() { println(other(&[]int{})) }\n",
			"main_wasip1.cb": "package main\n\nfunc main() { println(size(&[]int{})) }\n",
		}, ".", []string{"other"}, []string{}},
		{"two programs with a file in common", map[string]string{
			"a.cb":    "package main\n\nfunc main() { println(other(&[]int{})) }\n",
			"b.cb":    "package main\n\nfunc main() { more() }\n",
			"c.cb":    "package main\n\nfunc more() { println(size(&[]int{})) }\n",
			"util.cb": "package main\n\n" + name("size") + name("other"),
		}, "a.cb util.cb", []string{"other"}, []string{}},
		{"a type that a test stores in without its name", map[string]string{
			"a.cb":      "package main\n\n" + stored("Step", "Job", "f", "kept") + stored("Rule", "Filter", "f", "strict") + "\nfunc main() {\n\tj, f := kept(), strict()\n\tprintln(j.f(), f.f())\n}\n",
			"a_test.cb": "package main\n\nfunc more() Job { n := 0; return Job{f: func() int { n++; return n }} }\n",
		}, "a.cb", []string{"Rule"}, []string{}},
		{"a type that another package stores in without its name", map[string]string{
			"cb.mod":    modText,
			"util/a.cb": "package util\n\n" + stored("step", "Job", "F", "kept") + stored("rule", "filter", "F", "strict") + stored("guard", "gate", "F", "Open") + stored("own", "Own", "f", "Mine"),
		}, "util", []string{"rule", "own"}, []string{"step", "guard"}},
		{"a file for another target that is tied to the package by the member of an enum", map[string]string{
			"main.cb":  "package main\n\nfunc fill(xs inout var []int) {\n\ts := Idle\n\ts.fill(&xs)\n}\n\nfunc set(xs inout var []int) { xs[0] = 1 }\n\nfunc main() {\n\txs := []int{1}\n\tfill(&xs)\n\tset(&xs)\n}\n",
			"here.cb":  "//cb:build !wasm\n\npackage main\n\ntype State enum {\n\tIdle\n\tRunning\n}\n\nfunc (s State) fill(xs inout []int) { xs[0] = 2 }\n",
			"there.cb": "//cb:build wasm\n\npackage main\n\ntype State enum {\n\tIdle\n\tRunning\n}\n\nfunc (s State) fill(xs inout var []int) { xs = append(xs, 2) }\n",
		}, ".", []string{"set"}, []string{}},
		{"an argument that has another type for another target", map[string]string{
			"main.cb":  "package main\n\nfunc one(v inout any, n int) { println(n) }\n\nfunc two(v inout any, n int) { println(n) }\n\nfunc main() {\n\txs, ys := row(), [][]int{[]int{1}}\n\tone(&xs[0], 4/len(xs))\n\tother(&ys)\n}\n\nfunc other(ys inout [][]int) {\n\tys[0][0] = 2\n\ttwo(&ys[0], 5)\n}\n",
			"here.cb":  "//cb:build !wasm\n\npackage main\n\nfunc row() [][]int { return [][]int{[]int{1}} }\n",
			"there.cb": "//cb:build wasm\n\npackage main\n\nfunc row() []int { return []int{1} }\n",
		}, ".", []string{"two"}, []string{}},
		{"a package beside one with raw pointers", map[string]string{
			"cb.mod":   modText,
			"raw/a.cb": "package raw\n\nimport \"unsafe\"\n\nfunc Get(p unsafe.Ptr[int]) int { unsafe { return *p } }\n",
			"app/a.cb": "package main\n\nimport \"unsafe\"\nimport \"example.com/x/raw\"\n\n" + name("size") + typed("Kept") + "func of(n inout int) int { return n }\n\nfunc main() {\n\tn := 1\n\tprintln(raw.Get(unsafe.Addr(&n)), of(&n), size(&[]int{}))\n}\n",
		}, "app", []string{"Kept"}, []string{}},
		{"a package beside one with raw pointers for another target", map[string]string{
			"cb.mod":          modText,
			"raw/a.cb":        "package raw\n\nfunc Get() int { return 1 }\n",
			"raw/a_wasip1.cb": "package raw\n\nimport \"unsafe\"\n\nfunc More(p unsafe.Ptr[int]) int { unsafe { return *p } }\n",
			"app/a.cb":        "package main\n\nimport \"example.com/x/raw\"\n\n" + name("size") + "\nfunc main() { println(raw.Get(), size(&[]int{})) }\n",
		}, "app", []string{}, []string{}},
		{"a package that has raw pointers for another target", map[string]string{
			"a.cb":        "package main\n\n" + name("size") + typed("Kept") + "\nfunc main() { println(size(&[]int{}), more()) }\n",
			"b_here.cb":   "//cb:build !wasm\n\npackage main\n\nfunc more() int { return 1 }\n",
			"b_wasip1.cb": "package main\n\nextern func getpid() int32\n\nfunc more() int { unsafe { return int(getpid()) } }\n",
		}, ".", []string{}, []string{}},
		{"a method that writes for another target", map[string]string{
			"a.cb":        "package main\n\nfunc visit(c inout counter) int { return c.size() }\n\ntype pair struct { one counter }\n\nfunc made() pair { return pair{} }\n\nfunc deep(n inout int) int {\n\tp := made()\n\treturn p.one.size() + n\n}\n\n" + name("other") + "\nfunc main() {\n\tc, n := counter{}, 1\n\tprintln(visit(&c), deep(&n), other(&[]int{}))\n}\n",
			"b_here.cb":   "//cb:build !wasm\n\npackage main\n\ntype counter struct { n int }\n\nfunc (c counter) size() int { return c.n }\n",
			"b_wasip1.cb": "package main\n\ntype counter struct { n int }\n\nfunc (c inout counter) size() int { c.n++; return c.n }\n",
		}, ".", []string{"other"}, []string{}},
		{"a method that writes for another target, in another package", map[string]string{
			"cb.mod":          modText,
			"lib/a_here.cb":   "//cb:build !wasm\n\npackage lib\n\ntype Counter struct { N int }\n\nfunc (c Counter) Size() int { return c.N }\n",
			"lib/a_wasip1.cb": "package lib\n\ntype Counter struct { N int }\n\nfunc (c inout Counter) Size() int { c.N++; return c.N }\n",
			"app/a.cb":        "package main\n\nimport \"example.com/x/lib\"\n\nfunc visit(c inout lib.Counter) int { return c.Size() }\n\n" + name("other") + "\nfunc main() {\n\tc := lib.Counter{}\n\tprintln(visit(&c), other(&[]int{}))\n}\n",
		}, "app", []string{"other"}, []string{}},
		{"a type that has a cleanup for another target", map[string]string{
			"a.cb":        "package main\n\ntype lease struct { n int }\n\nfunc visit(l inout lease) int { return l.n }\n\n" + name("other") + "\nfunc main() {\n\tl := lease{}\n\tprintln(visit(&l), other(&[]int{}))\n}\n",
			"b_wasip1.cb": "package main\n\nfunc (l inout lease) cleanup() {}\n",
		}, ".", []string{"other"}, []string{}},
		{"a file that was not named in place of one that was", map[string]string{
			"a.cb": "package main\n\nfunc visit(c inout counter) int { return c.size() }\n\n" + name("other") + typed("Kept") + "\nfunc main() {\n\tc := counter{}\n\tprintln(visit(&c), other(&[]int{}))\n}\n",
			"b.cb": "package main\n\ntype counter struct { n int }\n\nfunc (c counter) size() int { return c.n }\n",
			"c.cb": "package main\n\ntype counter struct { n int }\n\nfunc (c inout counter) size() int { c.n++; return c.n }\n",
		}, "a.cb b.cb", []string{"other"}, []string{}},
		{"a constant that follows from one of another target", map[string]string{
			"a.cb":        "package main\n\nconst (\n\tfirst = width\n\tsecond\n)\n\nfunc visit(n inout int) int { return n + second }\n\n" + name("other") + "\nfunc main() {\n\tn := 1\n\tprintln(visit(&n), other(&[]int{}))\n}\n",
			"b_here.cb":   "//cb:build !wasm\n\npackage main\n\nconst width = 8\n",
			"b_wasip1.cb": "package main\n\nconst width = 4\n",
		}, ".", []string{"other"}, []string{}},
		{"a type that another package stores in through a variable without a type", map[string]string{
			"cb.mod":    modText,
			"util/a.cb": "package util\n\ntype step mutating func() int\n\ntype rule mutating func() int\n\ntype own struct { s step; r rule }\n\nvar Hook = own{s: func() int { return 1 }, r: func() int { return 1 }}.s\n",
		}, "util", []string{"rule"}, []string{"step"}},
		{"a folder of programs", map[string]string{
			"a.cb": "package main\n\n" + name("size") + "\nfunc main() {}\n",
			"b.cb": "package main\n\n" + name("size") + "\nfunc main() { println(size(&[]int{})) }\n",
		}, "a.cb", []string{"size"}, []string{}},
		{"a method", map[string]string{"cb.mod": modText, "util/a.cb": "package util\n\ntype T struct {\n\tn int\n\txs []int\n}\n\nfunc (t inout T) Len() int { return t.n }\n\nfunc (t inout T) size() int { return t.n }\n"}, "util",
			[]string{"size"}, []string{"Len"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			module(t, c.files)
			named := strings.Fields(c.source)
			for _, hints := range []Hints{NoHints, OwnHints, AllHints} {
				said, ok := Check(Options{Source: named[0], More: named[1:], Target: target.Native, Hints: hints})
				want := []string{}
				if hints != NoHints {
					want = append(want, c.own...)
				}
				if hints == AllHints {
					want = append(want, c.all...)
				}
				if !ok || strings.Count(said, "hint[") != len(want) {
					t.Errorf("hints %d: %d expected, and cb check says (%v)\n%s", hints, len(want), ok, said)
				}
				for _, name := range want {
					if !strings.Contains(said, "`"+name+"`") {
						t.Errorf("hints %d: nothing is said of %s:\n%s", hints, name, said)
					}
				}
				// The ones that another package can see are for the programmer to decide.
				made := Fix(Options{Source: named[0], More: named[1:], Target: target.Native, Hints: hints}, true)
				if n := strings.Count(made.Report, "hint["); n != len(want)-min(len(want), len(c.own)) || !made.OK {
					t.Errorf("hints %d: cb fix leaves %d of %d:\n%s", hints, n, len(want), made.Report)
				}
			}
		})
	}
}

// TestHintsOfAFileWithTwoNames has a file that is one of two packages: a change is judged with what it does in both.
func TestHintsOfAFileWithTwoNames(t *testing.T) {
	const x = "package util\n\nfunc size(xs inout []int) int { return len(xs) }\n"
	module(t, map[string]string{
		"cb.mod":  modText,
		"b/x.cb":  x,
		"b/y.cb":  "package util\n\nfunc More() int {\n\txs := []int{1}\n\treturn size(&xs)\n}\n",
		"a/y.cb":  "package util\n\nimport other \"example.com/x/b\"\n\nfunc More() int { return other.More() }\n",
		"none.cb": "package none\n",
	})
	if err := os.Symlink("../b/x.cb", "a/x.cb"); err != nil {
		t.Skip(err)
	}
	made := Fix(Options{Source: "a", Target: target.Native, Hints: OwnHints}, false)
	if text, err := os.ReadFile("b/x.cb"); !made.OK || err != nil || string(text) != x {
		t.Errorf("cb fix: %v\n%s%s\n%s", err, made.Changes, made.Report, text)
	}
	if said, ok := Check(Options{Source: "a", Target: target.Native}); !ok {
		t.Errorf("the package is not right any more:\n%s", said)
	}
}

// TestHintsThatDoNotGoTogether has two changes that write the same text, and one that would not compile: of a type
// that holds a function which changes what it captured nothing is said, whatever is said of the others.
func TestHintsThatDoNotGoTogether(t *testing.T) {
	module(t, map[string]string{"a.cb": `package main

type Never mutating func() int

type Ever mutating func() int

func two(a, b inout []int, c inout []int) int {
	c[0] = 1
	return len(a) + len(b)
}

func some(a, b, c inout []int) int {
	b[0] = 1
	return len(a) + len(c)
}

func main() {
	x, y, z := []int{1}, []int{2}, []int{3}
	println(two(&x, &y, &z), some(&x, &y, &z))
	n := 0
	a := Never(func() int { return 1 })
	b := Ever(func() int { n++; return n })
	println(a(), b())
}
`})
	opts := Options{Source: "a.cb", Target: target.Native, Hints: OwnHints}
	said, ok := Check(opts)
	for _, part := range []string{"`Never` is declared", "`a` and `b` are declared `inout`, and `two` writes neither", "`a` is declared `inout`, and `some`", "`c` is declared `inout`, and `some`", "cb: found 4 hints;", "can make the changes that they offer"} {
		if !ok || !strings.Contains(said, part) {
			t.Errorf("cb check does not say %q:\n%s", part, said)
		}
	}
	made := Fix(opts, false)
	if !made.OK || made.Report != "" {
		t.Errorf("cb fix leaves something:\n%s", made.Report)
	}
	text, err := os.ReadFile("a.cb")
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{"type Never func() int", "type Ever mutating func() int", "func two(a, b []int, c inout []int) int", "func some(a []int, b inout []int, c []int) int", "two(x, y, &z), some(x, &y, z)"} {
		if !strings.Contains(string(text), part) {
			t.Errorf("after cb fix there is no %q in\n%s", part, text)
		}
	}
}
