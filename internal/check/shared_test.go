package check

import (
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
	machine "github.com/comeback-lang/comeback/internal/target"
)

const sharedHead = `package main

type Config struct {
	name string
	port int
	tags []string
}

func config(n int) Config {
	return Config{name: "c", port: n, tags: []string{}}
}

func (c Config) Look() int {
	return c.port
}

type Looker interface {
	Look() int
}

type Point struct {
	x, y int
}

type Server struct {
	cfg  shared Config
	next shared Config?
}

type Handle shared Point

func keep(c shared Config) int {
	return c.port
}

func may(c shared Config?) int {
	return 1
}

func look(l shared Looker) int {
	return l.Look()
}

func sum(xs []int) int {
	return len(xs)
}

func main() {
	BODY
}
`

// TestFixesThatShare writes each program with one mistake, and wants one message with one
// fix, after which the program is accepted: what a program that comes from Go writes where a
// value is shared, and where the value behind a shared one is needed.
func TestFixesThatShare(t *testing.T) {
	for _, c := range []struct{ body, code, fix string }{
		{`s := Server{cfg: &Config{name: "a", port: 1, tags: []string{}}, next: none}; println(s.cfg.port)`, "E0801", `shared(Config{name: "a", port: 1, tags: []string{}})`},
		{`s := Server{cfg: shared(config(1)), next: none}; s.cfg = &Config{name: "a", port: 1, tags: []string{}}; println(s.cfg.port)`, "E0801", `shared(Config{name: "a", port: 1, tags: []string{}})`},
		{`s := Server{cfg: shared(config(1)), next: none}; s.next = &Config{name: "a", port: 1, tags: []string{}}; println(s.cfg.port)`, "E0801", `shared(Config{name: "a", port: 1, tags: []string{}})`},
		{`ps := []shared Point{&Point{1, 2}}; println(ps[0].x)`, "E0801", "shared(Point{1, 2})"},
		{`ps := []shared Point{}; ps = append(ps, &Point{1, 2}); println(ps[0].x)`, "E0801", "shared(Point{1, 2})"},
		{`ps := map[string]shared Point{"a": &Point{1, 2}}; println(len(ps))`, "E0801", "shared(Point{1, 2})"},
		{`var p shared Point = &Point{1, 2}; println(p.x)`, "E0803", "shared(Point{1, 2})"},
		{`var p shared Point? = &Point{1, 2}; println(p == none)`, "E0803", "shared(Point{1, 2})"},
		{`p := shared(&Point{1, 2}); println(p.x)`, "E0801", ""},
		{`println(keep(&Config{name: "a", port: 1, tags: []string{}}))`, "E0801", `shared(Config{name: "a", port: 1, tags: []string{}})`},
		{`mine := config(1); println(keep(&mine))`, "E0801", "shared(mine)"},
		{`ps := []shared Point{{1, 2}}; println(ps[0].x)`, "E0420", "shared(Point{1, 2})"},
		{`h := Handle{1, 2}; println(h.x)`, "E0420", "Handle(shared(Point{1, 2}))"},
		{`mine := config(1); println((shared mine).port)`, "E0213", "shared(mine)"},
		{`println(may(config(1)))`, "E0402", "shared(config(1))"},
		{`p := new(config(1)); println(keep(shared(p)))`, "E0402", "*p"},
		{`println(keep(shared(new(config(1)))))`, "E0402", "shared(config(1))"},
		{`println(look(shared(config(1))))`, "E0402", "Looker(config(1))"},
		{`v := config(1); println((shared Config)(v).port)`, "E0408", "shared(v)"},

		{`xs := new([]int{1}); for _, x := range xs { println(x) }`, "E0421", "*xs"},
		{`m := new(map[string]int{"a": 1}); for k := range m { println(k) }`, "E0421", "*m"},
		{`n := new(3); for i := range n { println(i) }`, "E0421", "*n"},
		{`xs := new([]int{1}); println(len(xs))`, "E0422", "*xs"},
		{`xs := new([]int{1}); println(cap(xs))`, "E0422", "*xs"},
		{`xs := new([]int{1}); println(sum(xs[1:]))`, "E0419", "(*xs)"},
		{`xs := new([]int{1}); println(xs[0])`, "E0418", "(*xs)"},
		{`xs := new([]int{1}); ys := append([]int{}, xs...); println(len(ys))`, "E0422", "*xs"},
		{`xs := new([]int{1}); ys := []int{0}; println(copy(ys, xs))`, "E0422", "*xs"},
		{`f := shared(func(n int) int { return n }); println(f(1))`, "E0207", "(*f)"},
		{`n := shared(1); println(n + 1)`, "E0401", "*n"},
		{`n := shared(1); println(1 + n)`, "E0401", "*n"},
		{`n := shared(1); println(n)`, "E0422", "*n"},
		{`p := shared(Point{1, 2}); println(p == Point{1, 2})`, "E0401", "*p"},
		{`b := shared([]byte{'a'}); println(string(b))`, "E0408", "*b"},
		{`n := shared(1); println(float64(n))`, "E0408", "*n"},
		{`p := shared(Point{1, 2}); q := Point(p); println(q.x)`, "E0408", "*p"},
		{`c := shared(config(1)); d := Config(c); println(d.port)`, "E0408", "clone(*c)"},
		{`on := shared(true); if on { println(1) }`, "E0414", "*on"},
	} {
		text := strings.Replace(sharedHead, "BODY", c.body, 1)
		_, _, diags := checkText(t, text)
		if len(diags) != 1 || diags[0].Code != c.code || len(diags[0].Fixes) != 1 || diags[0].Fixes[0].Replacement != c.fix {
			tree, _, _ := checkText(t, text)
			t.Errorf("%s\n\tgot  %s\n\twant %s with the fix %s", c.body, summary(tree, diags), c.code, c.fix)
			continue
		}
		fix := diags[0].Fixes[0]
		text = text[:fix.Span.Start] + fix.Replacement + text[fix.Span.End:]
		if tree, _, left := checkText(t, text); len(left) > 0 {
			t.Errorf("%s\n\tthe fix is refused: %s", c.body, summary(tree, left))
		}
	}
}

// TestRawPointerInSharedValue writes through a raw pointer that a shared value holds. A package
// that comes with cb may: a lock is such a pointer. Any other program is told to copy the
// pointer first.
func TestRawPointerInSharedValue(t *testing.T) {
	const text = `package box

import "unsafe"

type Pair struct {
	n  int
	xs [2]int
}

type Link struct {
	to   unsafe.Ptr[int]
	pair unsafe.Ptr[Pair]
	n    int
}

func add(n inout int) { n++ }

func Through(by shared Link, all shared []Link) {
	unsafe {
		*by.to = 4
		*all[0].to += 1
		(*by.pair).xs[1] = 2
		add(&(*by.pair).n)
		add(&*by.to)
	}
}
`
	const more = `
func Itself(by shared Link) { by.n = 1 }
`
	check := func(text string, held bool) (syntax.Tree, []diag.Diagnostic) {
		file := source.New("box.cb", text)
		toks, wrong := syntax.Lex(file)
		tree, found := syntax.Parse(file, toks)
		if len(wrong)+len(found) != 0 {
			t.Fatalf("the test program does not parse: %s", append(wrong, found...)[0].Message)
		}
		packages := []Package{{Path: "box", Name: "box", Files: []int{0}, Held: held}, {Path: "unsafe", Name: "unsafe", Files: []int{}, Builtin: true}}
		imports := []Import{{At: strings.Index(text, `"unsafe"`), Package: 1}}
		tree, _, diags := CheckPackage(tree, packages, imports, 0, machine.Native)
		return tree, diags
	}
	for _, c := range []struct {
		text string
		held bool
		want string
	}{
		{text, true, ""},
		{text + more, true, "E1509@28:31"},
		{text, false, "E1509@20:3; E1509@21:3; E1509@23:7; E1509@24:7"},
	} {
		if tree, diags := check(c.text, c.held); summary(tree, diags) != c.want {
			t.Errorf("held by cb: %v\n\tgot  %s\n\twant %s", c.held, summary(tree, diags), c.want)
		}
	}
	_, diags := check(text, false)
	const help = "copy the pointer first, `p := by.to`, and write through `p`"
	if len(diags) == 0 || len(diags[0].Help) != 1 || !strings.HasSuffix(diags[0].Help[0], help) {
		t.Errorf("the message does not say how the pointer is written through: %v", diags)
	}
}
