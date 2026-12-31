package build

import (
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/drop"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/own"
)

// capturesText declares what the programs of the test below use, up to the body of the function that
// each of them is.
const capturesText = `package main

type File struct {
	name string
	n    *int
}

func (f inout File) cleanup() { println("close", f.name) }

type Pair struct {
	a File
	b File
}

type Part view struct {
	at []byte
	n  int
}

type Group struct {
	name  string
	files []File
}

func (g Group) Names() (func(func(string) bool)) from g {
	return func(yield func(string) bool) {
		for i := range g.files {
			if !yield(g.files[i].name) {
				return
			}
		}
	}
}

func open(name string) File { return File{name: name, n: new(1)} }

func eat(f sink File) { println(f.name) }

func keep(xs sink []int) int { return len(xs) }

func shut(g sink Group) {}

func both(p Pair) { println(p.a.name, p.b.name) }

func fill(m inout map[string]int) { m["b"] = 2 }

func grow(xs inout var []int) { xs = append(xs, 1) }

func bump(x inout int) { x++ }

func count(n int) (func(func(int) bool)) {
	return func(yield func(int) bool) {
		for i := range n {
			if !yield(i) {
				return
			}
		}
	}
}

func main() {}

func f(n int, xs inout var []int, m inout map[string]int) {`

// TestNetsOnCaptures holds both nets, each by itself, to what a function literal does with a variable that it
// captured: whether it gives the variable another value or writes its elements alone, and what the body
// of a loop over a function gives away. Where wrong is set, either net finds that alone. The others are
// taken by both.
func TestNetsOnCaptures(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name  string
		wrong bool
		body  string
	}{
		{"a literal writes an element of what the loop walks", false, `
	for i := range xs {
		func() { xs[i] = 7 }()
	}
	for _, v := range xs {
		func() { func() { xs[0] = v }() }()
	}`},
		{"a literal appends to what the loop walks", true, `
	for _, v := range xs {
		func() { xs = append(xs, v) }()
	}`},
		{"a literal inside of a literal appends to what the loop walks", true, `
	for _, v := range xs {
		func() { func() { xs = append(xs, v) }() }()
	}`},
		{"a literal has what the loop walks grown by a function", true, `
	for range xs {
		func() { grow(&xs) }()
	}`},
		{"a function value writes an element of what the loop walks", false, `
	for i := range xs {
		set := func(v int) { xs[i] = v }
		set(1)
		set(2)
	}`},
		{"a function value appends to what the loop walks", true, `
	for _, v := range xs {
		add := func() { xs = append(xs, v) }
		add()
	}`},
		{"a literal writes an entry of the map that the loop walks", false, `
	for k, v := range m {
		func() { m[k] = v + 1 }()
	}`},
		{"a literal gives the map that the loop walks another value", true, `
	for k, v := range m {
		func() { m = map[string]int{k: v} }()
	}`},
		{"a literal lends the map that the loop walks to a function", true, `
	for range m {
		func() { fill(&m) }()
	}`},
		{"a literal writes an element while a window is held", true, `
	w := xs[1:]
	func() { xs[1] = 7 }()
	println(w[0])`},
		{"a function value writes an element while a window is held", true, `
	w := xs[1:]
	set := func() { xs[1] = 7 }
	set()
	println(w[0])`},
		{"a function value writes an element beside the window that is held", false, `
	set := func() { xs[1] = 7 }
	set()
	w := xs[1:]
	println(w[0])`},
		{"a literal writes an element behind the last use of a window", false, `
	w := xs[1:]
	println(w[0])
	func() { xs[1] = 7 }()`},
		{"the body of a loop over a function writes an element of what a loop walks", false, `
	for i := range xs {
		for v := range count(n) {
			xs[i] += v
		}
	}`},
		{"the body of a loop over a function appends to what a loop walks", true, `
	for range xs {
		for v := range count(n) {
			xs = append(xs, v)
		}
	}`},
		{"the body gives a variable away and leaves the loop", false, `
	a := open("a")
	for v := range count(n) {
		if v == 1 {
			eat(a)
			break
		}
		println(a.name)
	}`},
		{"the body gives a variable away, and the loop goes on", true, `
	a := open("a")
	for v := range count(n) {
		if v == 1 {
			eat(a)
		}
	}`},
		{"the body gives a variable away, and puts another value there", false, `
	a := open("a")
	for v := range count(n) {
		if v == 1 {
			eat(a)
			a = open("b")
		}
	}
	println(a.name)`},
		{"what the body gave away is used behind the loop", true, `
	a := open("a")
	for v := range count(n) {
		if v == 1 {
			eat(a)
			break
		}
	}
	println(a.name)`},
		{"what the body gave away is used behind the loop where it is there", false, `
	a := open("a")
	for v := range count(n) {
		if v == 1 {
			eat(a)
			return
		}
	}
	println(a.name)`},
		{"what the body of an inner loop gave away is used behind the outer one", true, `
	a := open("a")
outer:
	for v := range count(n) {
		for w := range count(v) {
			if w == 2 {
				eat(a)
				break outer
			}
		}
	}
	println(a.name)`},
		{"what the body of an inner loop gave away is needed by the next turn of the outer one", true, `
	a := open("a")
	for v := range count(n) {
		for w := range count(v) {
			if w == 2 {
				eat(a)
				break
			}
		}
	}`},
		{"the body gives a field away, and the other one is used", false, `
	p := Pair{a: open("a"), b: open("b")}
	for v := range count(n) {
		if v == 1 {
			eat(p.a)
			break
		}
	}
	println(p.b.name)`},
		{"the body gives a field away, and the whole is used", true, `
	p := Pair{a: open("a"), b: open("b")}
	for v := range count(n) {
		if v == 1 {
			eat(p.a)
			break
		}
	}
	both(p)`},
		{"a window of what the body gives away is used behind the loop", true, `
	ys := []int{1, 2, 3}
	w := ys[1:]
	for v := range count(n) {
		if v == 1 {
			println(keep(ys))
			break
		}
	}
	println(w[0])`},
		{"a window of what the body gives away is used before the loop", false, `
	ys := []int{1, 2, 3}
	w := ys[1:]
	println(w[0])
	for v := range count(n) {
		if v == 1 {
			println(keep(ys))
			break
		}
	}`},
		{"a window that the body makes is used once its slice is given away", true, `
	ys := []int{1, 2, 3}
	for range count(n) {
		w := ys[1:]
		println(keep(ys), w[0])
		break
	}`},
		{"a window that the body uses is one of what it gives away", true, `
	ys := []int{1, 2, 3}
	w := ys[1:]
	for v := range count(n) {
		println(w[0])
		if v == 1 {
			println(keep(ys))
			break
		}
	}`},
		{"the function that makes the turns reads what the body gives away", true, `
	g := Group{name: "g", files: []File{open("a")}}
	for name := range g.Names() {
		println(name)
		shut(g)
		break
	}`},
		{"what the function that made the turns read is given away behind the loop", false, `
	g := Group{name: "g", files: []File{open("a")}}
	for name := range g.Names() {
		println(name)
	}
	shut(g)`},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			program := loweredText(t, capturesText+c.body+"\n}\n")
			found := own.Check(program)
			built := drop.Elaborate(program)
			problems := append(mir.VerifyBorrows(built), mir.VerifyFrees(built)...)
			if c.wrong && len(found) == 0 {
				t.Error("the ownership checker accepts the function")
			}
			if c.wrong && len(problems) == 0 {
				t.Error("without the ownership checker, the second net accepts the function")
			}
			if !c.wrong && len(found) > 0 {
				t.Errorf("the ownership checker says: %s", found[0].Message)
			}
			if !c.wrong && len(problems) > 0 {
				t.Errorf("the second net says: %s", strings.Join(problems, "\n"))
			}
		})
	}
}
