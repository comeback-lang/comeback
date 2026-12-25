package check

import (
	"strings"
	"testing"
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

		{`xs := shared([]int{1}); for _, x := range xs { println(x) }`, "E0421", "*xs"},
		{`m := shared(map[string]int{"a": 1}); for k := range m { println(k) }`, "E0421", "*m"},
		{`n := shared(3); for i := range n { println(i) }`, "E0421", "*n"},
		{`xs := shared([]int{1}); println(len(xs))`, "E0422", "*xs"},
		{`xs := shared([]int{1}); println(cap(xs))`, "E0422", "*xs"},
		{`xs := shared([]int{1}); println(sum(xs[1:]))`, "E0419", "(*xs)"},
		{`xs := shared([]int{1}); println(xs[0])`, "E0418", "(*xs)"},
		{`xs := shared([]int{1}); ys := append([]int{}, xs...); println(len(ys))`, "E0422", "*xs"},
		{`xs := shared([]int{1}); ys := []int{0}; println(copy(ys, xs))`, "E0422", "*xs"},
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
