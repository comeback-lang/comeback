package check

import (
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/comeback-lang/comeback/internal/constant"
	"github.com/comeback-lang/comeback/internal/cuts"
	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
)

func checkText(t *testing.T, text string) (syntax.Tree, Info, []diag.Diagnostic) {
	t.Helper()
	file := source.New("test.cb", text)
	toks, lexDiags := syntax.Lex(file)
	tree, parseDiags := syntax.Parse(file, toks)
	if len(lexDiags)+len(parseDiags) != 0 {
		all := append(lexDiags, parseDiags...)
		t.Fatalf("the test program does not parse: %s\n%s", all[0].Message, text)
	}
	info, diags := Check(tree)
	return tree, info, diags
}

// summary writes diagnostics as `code@line:column`, with the replacement of each fix.
func summary(tree syntax.Tree, diags []diag.Diagnostic) string {
	parts := []string{}
	for _, d := range diags {
		line, column := tree.File.Position(d.Primary.Span.Start)
		part := d.Code + "@" + strconv.Itoa(line) + ":" + strconv.Itoa(column)
		for _, fix := range d.Fixes {
			part += " fix=" + fix.Replacement
		}
		parts = append(parts, part)
	}
	return strings.Join(parts, "; ")
}

// program wraps the declarations of a test in a package clause. Line 1 of the text
// given is line 3 of the program.
func program(body string) string {
	return "package main\n\n" + strings.TrimLeft(body, "\n")
}

// inMain wraps statements in a main function. Line 1 of the text given is line 4 of
// the program.
func inMain(body string) string {
	return "package main\n\nfunc main() {\n" + strings.Trim(body, "\n") + "\n}\n"
}

// TestAccepts holds programs the checker must accept without a word.
func TestAccepts(t *testing.T) {
	cases := []struct {
		name string
		text string
	}{
		{"hello", inMain(`println("Hello, World!")`)},
		{"append to an element at a computed index", inMain("rows := [][]int{{}, {}}\nfor i := range 4 {\n\trows[i%2] = append(rows[i%2], i)\n\trows[(i + 1) % 2] = append(rows[(i+1)%2], i)\n}\nprintln(len(rows))")},
		{"append in an assignment of several values", inMain("a, b, n := []int{}, []int{}, 0\na, b, n = append(a, 1), append(b, 2), 3\nprintln(len(a), len(b), n)")},
		{"float variable divided by zero", inMain("x := 1.5\nprintln(x / 0.0, x / 0)")},
		{"variable shifted by a large count", inMain("n := 1\nprintln(n << 100000, n >> 100000)")},
		{"slice parameter read and passed on", program("func total(xs []int) int {\n\tn := 0\n\tfor _, x := range xs {\n\t\tn += x\n\t}\n\treturn n\n}\nfunc twice(xs []int) int { return total(xs) + total(xs[1:]) + len(append([]int{}, xs...)) }\nfunc main() { println(twice([]int{1, 2})) }")},
		{"empty main", program(`func main() {}`)},
		{"call before declaration", program("func main() { hello() }\nfunc hello() { println(\"hi\") }")},
		{"recursion", program(`func main() { main() }`)},
		{"println redefined", program("func println() {}\nfunc main() { println() }")},
		{"init functions", program("func init() {}\nfunc main() {}\nfunc init() { println(\"x\") }")},

		{"constants", program(`
const a = 1 << 62
const b = a * 4 / 8
const c float64 = 1 / 3.0
const d = "x" + "y"
const e = len(d) + 1
const f = 'a' + 1
const g uint8 = 255
const h = ^g
const i = 7 / 2 * 2.0
const j = 1 < 2 && "a" < "b"
const k = 5.0
var arr [k]int
func main() { println(a, b, c, d, e, f, g, h, i, j, len(arr)) }`)},
		{"iota", program(`
const (
	A = iota
	B
	C = 1 << iota
	D
	_
	F
)
type Color uint8
const (
	Red Color = iota + 1
	Green
	Blue
)
const (
	x, y = iota, iota * 10
	z, w
)
func main() { println(A, B, C, D, F, Red, Green, Blue, x, y, z, w) }`)},
		{"untyped constants take their type from use", inMain(`
	var a int8 = 100 + 27
	var b float32 = 1 << 10
	var c byte = 'a' + 1
	var d int = 2.0
	var e uint = 1e3
	f := 1 << 3
	var g float64 = 3
	g = g * 2 + 1
	h := g > 1
	println(a, b, c, d, e, f, g, h, d == 3.0)`)},
		{"shift by a variable", inMain(`
	n := 3
	var a int64 = 1 << n
	b := 1 << n
	c := uint8(1) << n
	var d uint = 1<<n + 2
	e := 1<<n == 8
	n <<= 2
	println(a, b, c, d, e, n >> 1)`)},
		{"named types", program(`
type Celsius float64
type Flag bool
type Names []string
type Pair [2]int
func main() {
	var c Celsius = 36.6
	c = c*2 + 1
	f := float64(c)
	var ok Flag = c > 0
	var names Names = []string{"a"}
	names = append(names, "b")
	p := Pair{1, 2}
	println(f, bool(ok), len(names), p[0], Celsius(f) == c, p == Pair{1, 2})
}`)},
		{"structs and methods", program(`
type Point struct{ X, Y int }
type Named struct {
	Point
	Name string
	Tags []string
}
type Counter struct{ n int }
func (p Point) Add(q Point) Point { return Point{p.X + q.X, p.Y + q.Y} }
func (p Point) Scale(f int) Point {
	p.X *= f
	p.Y *= f
	return p
}
func (c inout Counter) Inc() { c.n++ }
func (c Counter) Value() int { return c.n }
func (n inout Named) Tag(t string) { n.Tags = append(n.Tags, t) }
func (n inout Named) Move(d Point) { n.Point = n.Add(d) }
func (n sink Named) Drop() int { return len(n.Tags) }
func counter() Counter { return Counter{} }
func main() {
	p := Point{X: 1, Y: 2}
	q := p.Add(Point{3, 4}).Scale(2)
	var c Counter
	c.Inc()
	counter().Inc()
	n := Named{Name: "a", Point: Point{1, 1}}
	n.Tag("x")
	n.Move(q)
	n.X = 5
	println(q.X, c.Value(), n.Name, n.X, n.Point.Y, Point{1, 2}.Add(p).X, n.Drop())
}`)},
		{"recursive type through a slice and a map", program(`
type Tree struct {
	Value int
	Kids  []Tree
	Index map[string]Tree
}
func (t Tree) Size() int {
	n := 1
	for i := range t.Kids {
		n += t.Kids[i].Size()
	}
	return n
}
func main() { println(Tree{Value: 1}.Size()) }`)},
		{"functions", program(`
func gcd(a, b int) int {
	for b != 0 {
		a, b = b, a%b
	}
	return a
}
func divmod(a, b int) (q, r int) {
	q = a / b
	r = a % b
	return
}
func sum(base int, nums ...int) int {
	for _, n := range nums {
		base += n
	}
	return base
}
func pair() (int, int) { return divmod(7, 2) }
func add(a, b int) int { return a + b }
func main() {
	q, r := divmod(7, 2)
	var s, _ = pair()
	nums := []int{1, 2}
	println(gcd(12, 18), q, r, s, sum(1), sum(1, 2, 3), sum(1, nums...), add(pair()), sum(pair()))
}`)},
		{"package variables in dependency order", program(`
var total = start + 1
var start = initial()
var names = []string{"a", "b"}
var a, b = pair()
func initial() int { return len(names) }
func pair() (int, string) { return 1, "x" }
func main() { println(total, start, a, b) }`)},
		{"statements", inMain(`
	x := 0
	if y := x + 1; y > 0 {
		x = y
	} else if y < 0 {
		x = -y
	} else {
		x = 0
	}
	for i := 0; i < 3; i++ {
		x += i
	}
	for x < 100 {
		x *= 2
	}
	for {
		break
	}
	for range 3 {
		x--
	}
	var i int
	for i = range 5 {
	}
outer:
	for a := range 3 {
		for b := range 3 {
			switch {
			case a == b:
				continue outer
			case a > b:
				break outer
			}
		}
	}
	switch z := x % 3; z {
	case 0:
		println("zero")
		fallthrough
	case 1, 2:
		println("small")
	default:
		println("other")
	}
	println(x, i)`)},
		{"terminating statements", program(`
func a(n int) int {
	for {
		if n > 3 {
			return n
		}
		n++
	}
}
func b(n int) string {
	switch {
	case n < 0:
		return "negative"
	case n == 0:
		panic("zero")
	default:
		return "positive"
	}
}
func c(n int) int {
	if n > 0 {
		return 1
	} else {
		return 2
	}
}
func d() int { panic("never") }
func main() { println(a(1), b(1), c(1), d()) }`)},
		{"slices", inMain(`
	s := []int{1, 2, 3}
	s = append(s, 4, 5)
	t := make([]int, 2, 10)
	s = append(s, t...)
	s = s[:3]
	s = s[0:2]
	w := s[1:]
	n := copy(t, w)
	copy(s, s[1:])
	bs := append([]byte{}, "abc"...)
	bs[0] = 'A'
	u := append([]int{}, s...)
	var grid [][]int
	grid = append(grid, []int{1})
	grid[0] = append(grid[0], 2)
	for i, v := range s[1:] {
		println(i, v)
	}
	clear(t)
	println(len(s), cap(s), len(w), w[0], n, string(bs), len(u), len(grid[0]), len(s[1:]))`)},
		{"strings", inMain(`
	s := "héllo"
	b := s[0]
	t := s[1:3] + "!"
	for i, r := range s {
		println(i, r)
	}
	for i, r := range "aé" {
		println(i, r)
	}
	const greeting = "hi"
	for range greeting {
	}
	bytes := []byte(s)
	runes := []rune(s)
	u := string(bytes) + string(runes) + string(runes[0]) + string(b)
	println(len(s), t, u < s, s == "x", "abc"[1], len("abc"[1:]))`)},
		{"maps", program(`
type Point struct{ X, Y int }
func main() {
	counts := map[string]int{"a": 1}
	counts["b"] = 2
	counts["a"]++
	counts["c"] += 5
	groups := make(map[int][]string)
	groups[1] = append(groups[1], "x")
	points := map[Point]string{{1, 2}: "a"}
	points[Point{3, 4}] = "b"
	delete(counts, "b")
	for k, v := range counts {
		println(k, v)
	}
	for k := range groups {
		println(k)
	}
	var empty map[string]bool
	empty["x"] = true
	clear(empty)
	println(len(counts), len(points))
}`)},
		{"arrays", inMain(`
	var a [3]int
	b := [...]string{2: "c", 0: "a"}
	c := [2][2]int{{1, 2}, {3, 4}}
	a[0] = len(b)
	d := a
	d[1] = 7
	var e [len(a) * 2]bool
	for i, v := range a {
		println(i, v)
	}
	w := a[1:]
	println(a == d, c[1][0], len(e), b[2], len(w))`)},
		{"builtins", inMain(`
	x, y := 3, 4.5
	println(min(x, 1), max(y, 2), min(1, 2.5), max("a", "b"), min(x, x, x))
	print("a", 1, true, 1.5, 'x')
	println()
	if x > 10 {
		panic("too large")
	}`)},
		{"parameters of copy types can be assigned", program(`
type Vec struct{ X, Y float64 }
func (v Vec) Scale(f float64) Vec {
	v.X *= f
	v.Y *= f
	return v
}
func clamp(n int, top int) int {
	if n > top {
		n = top
	}
	return n
}
func main() { println(clamp(5, 3), Vec{1, 2}.Scale(2).X) }`)},
		{"read only parameters can be read", program(`
func total(values []int, weights map[string]int) int {
	t := len(weights)
	for _, v := range values {
		t += v
	}
	for i := range values {
		t += values[i]
	}
	return t + len(values[1:])
}
func main() { println(total([]int{1}, map[string]int{})) }`)},
		{"scopes", inMain(`
	x, y := 1, 2
	x, z := 3, 4
	{
		x := "inner"
		println(x)
	}
	const k = 10
	type local struct{ v int }
	l := local{k}
	_ = y
	println(x, z, l.v)`)},
		{"blank names", program(`
func pair() (int, int) { return 1, 2 }
func ignore(_ int, _ string) {}
func main() {
	_, b := pair()
	var _ = b
	_ = b
	for _, v := range []int{1} {
		_ = v
	}
	for range []int{1} {
	}
	ignore(1, "x")
}`)},
	}
	for _, c := range cases {
		tree, _, diags := checkText(t, c.text)
		if len(diags) != 0 {
			t.Errorf("%s: unexpected %s (%s)\n%s", c.name, summary(tree, diags), diags[0].Message, c.text)
		}
	}
}

// TestRejects holds programs with mistakes, and where each is reported. The wording
// of the messages is covered by the cases under tests/fail.
func TestRejects(t *testing.T) {
	cases := []struct {
		name string
		text string
		want string
	}{
		{"not main package", "package hello\n\nfunc main() {}\n", "E0202@1:9 fix=main"},
		{"no main", program(`func start() {}`), "E0203@1:9"},
		{"main is a variable", program(`var main = 1`), "E0203@1:9"},
		{"declared twice", program("func main() {}\nfunc main() {}"), "E0204@4:6"},
		{"type and function of one name", program("type T int\nfunc T() {}\nfunc main() {}"), "E0204@4:6"},
		{"init is not a name", inMain(`init()`), "E0201@4:1"},
		{"nil", inMain(`println(nil)`), "E0201@4:9"},
		{"iota outside a constant", inMain(`println(iota)`), "E0201@4:9"},
		{"undefined with a similar function", program("func greet() {}\nfunc main() { great() }"), "E0201@4:15 fix=greet"},
		{"short names get no guess", inMain("x := 1\nprintln(x, y)"), "E0201@5:12"},

		{"unused in an inner block", inMain("if true {\n\tx := 1\n}"), "E0209@5:2"},
		{"only assigned", inMain("x := 1\nx = 2\nx++\nx += 3"), "E0209@4:1"},
		{"field assigned only", program("type P struct{ X int }\nfunc main() {\n\tvar p P\n\tp.X = 1\n}"), "E0209@5:6"},
		{"window written through is used", inMain("s := []int{1, 2}\nw := &s[1:]\nw[0] = 5"), ""},
		{"window to read through is written", inMain("s := []int{1, 2}\nw := s[1:]\nw[0] = 5"), "E0410@6:1 fix=&"},
		{"unused range variable", inMain("for i, v := range []int{1} {\n\tprintln(i)\n}"), "E0209@4:8"},
		{"shadowed and unused", inMain("x := 1\n{\n\tx := 2\n}\nprintln(x)"), "E0209@6:2"},

		{"type refers to itself", program("type T T\nfunc main() {}"), "E0215@3:8"},
		{"type contains itself through an array", program("type T struct{ a [2]T }\nfunc main() {}"), "E0215@3:21"},
		{"two types contain each other", program("type A struct{ b B }\ntype B struct{ a A }\nfunc main() {}"), "E0215@4:18"},
		{"variable defined by itself", program("var x = x + 1\nfunc main() {}"), "E0216@3:9"},
		{"typed variable defined by itself", program("var x int = x + 1\nfunc main() {}"), "E0216@3:5"},
		{"cycle through a method", program("type T struct{}\nfunc (t T) get() int { return v }\nvar v = T{}.get()\nfunc main() {}"), "E0216@5:5"},
		{"init with a parameter", program("func init(n int) {}\nfunc main() {}"), "E0217@3:10"},
		{"field and method of one name", program("type T struct{ size int }\nfunc (t T) size() int { return 1 }\nfunc main() {}"), "E0204@4:12"},
		{"method on an alias of a predeclared type", program("type Text = string\nfunc (t Text) Len() int { return len(t) }\nfunc main() {}"), "E0222@4:9"},
		{"method on an undeclared type", program("func (t Missing) Len() int { return 1 }\nfunc main() {}"), "E0201@3:9"},
		{"method expression", program("type T struct{}\nfunc (t T) m() {}\nfunc main() { T.m(T{}) }"), "E0199@5:15"},
		{"array length from a float", program("var a [1.5]int\nfunc main() {}"), "E0426@3:8"},
		{"ellipsis array without a literal", program("var a [...]int\nfunc main() {}"), "E0426@3:7"},
		{"result with dots", program("func f() (a ...int) { return }\nfunc main() {}"), "E0433@3:11"},

		{"constant overflow in an operation", program("const k uint8 = 255\nconst m = k + 1\nfunc main() {}"), "E0404@4:11"},
		{"negated unsigned constant", program("const k uint8 = 1\nconst m = -k\nfunc main() {}"), "E0404@4:11"},
		{"untyped overflow", program("const k = 1 << 300\nfunc main() {}"), "E0404@3:11"},
		{"constant shift too far", program("const k = 1 << 70000\nfunc main() {}"), "E0424@3:16"},
		{"float constant too large for float32", inMain("var f float32 = 1e39\n_ = f"), "E0404@4:17"},
		{"division of constants by zero", program("const k = 1 / 0\nfunc main() {}"), "E0405@3:15"},
		{"float constants divided by zero", inMain("println(1.5 / 0.0)"), "E0405@4:15"},
		{"remainder by zero", inMain("x := 7\nx %= 0\nprintln(x)"), "E0405@5:6"},
		{"constant from a variable", program("var v = 1\nconst k = v\nfunc main() {}"), "E0406@4:11"},
		{"constant index out of a constant string", inMain(`println("abc"[3])`), "E0418@4:15"},
		{"conversion of a constant that does not fit", inMain(`println(uint8(256))`), "E0404@4:15"},
		{"conversion of a constant with a fraction", inMain(`println(int(2.5))`), "E0407@4:13"},
		{"string to number", inMain("s := \"1\"\nprintln(float64(s))"), "E0408@5:9"},
		{"struct to number", program("type P struct{ X int }\nfunc main() { println(int(P{1})) }"), "E0408@4:23"},

		{"mismatched named types", program("type A int\ntype B int\nfunc main() {\n\tvar a A = 1\n\tvar b B = 2\n\tprintln(a + b)\n}"), "E0401@8:12 fix=A(b)"},
		{"comparison of two types", inMain("a, b := 1, \"x\"\nprintln(a == b)"), "E0401@5:11"},
		{"string times number", inMain(`println("ab" * 2)`), "E0401@4:14"},
		{"ordering of booleans", inMain("a, b := true, false\nprintln(a < b)"), "E0403@5:11"},
		{"comparison of maps", inMain("a := map[int]int{}\nprintln(a == a)"), "E0425@5:11"},
		{"struct with a slice compared", program("type T struct{ s []int }\nfunc main() {\n\tvar a T\n\tprintln(a == a)\n}"), "E0425@6:12"},
		{"switch on a slice", inMain("s := []int{}\nswitch s {\n}"), "E0425@5:8"},
		{"logical and of numbers", inMain("a, b := 1, 2\nprintln(a && b)"), "E0403@5:11"},
		{"minus on a string", inMain("s := \"a\"\nprintln(-s)"), "E0403@5:9"},
		{"complement of a float", inMain("f := 1.5\nprintln(^f)"), "E0403@5:9"},
		{"shift count is a float", inMain("n, f := 1, 2.0\nprintln(n << f)"), "E0424@5:14"},

		{"wrong type in a short declaration that assigns", inMain("x := 1\nx, y := \"a\", 2\nprintln(x, y)"), "E0402@5:9"},
		{"named and unnamed", program("type Celsius float64\nfunc main() {\n\tf := 1.5\n\tvar c Celsius = f\n\tprintln(c)\n}"), "E0402@6:18 fix=Celsius(f)"},
		{"argument from a call with several results", program("func pair() (int, string) { return 1, \"a\" }\nfunc add(a, b int) int { return a + b }\nfunc main() { println(add(pair())) }"), "E0402@5:27"},
		{"wrong count from a call with several results", program("func pair() (int, int) { return 1, 2 }\nfunc one(a int) int { return a }\nfunc main() { println(one(pair())) }"), "E0206@5:27"},
		{"variadic argument of the wrong type", program("func sum(n ...int) int { return len(n) }\nfunc main() { println(sum(1, \"a\")) }"), "E0402@4:30"},
		{"spread with extra values", program("func sum(n ...int) int { return len(n) }\nfunc main() {\n\ts := []int{1}\n\tprintln(sum(1, s...))\n}"), "E0433@6:17"},
		{"spread of the wrong slice", program("func sum(n ...int) int { return len(n) }\nfunc main() {\n\ts := []string{\"a\"}\n\tprintln(sum(s...))\n}"), "E0402@6:14"},
		{"map key of the wrong type", inMain("m := map[string]int{}\nm[1] = 2\nprintln(len(m))"), "E0402@5:3"},
		{"element of the wrong type", inMain("s := []int{1, \"a\"}\n_ = s"), "E0402@4:15"},
		{"nested literal of the wrong type", program("type P struct{ X, Y int }\nfunc main() {\n\ts := []P{{1, \"a\"}}\n\t_ = s\n}"), "E0402@5:15"},
		{"return of the wrong type", program("func f() (int, string) { return \"a\", 1 }\nfunc main() { f() }"), "E0402@3:33; E0402@3:38"},
		{"range variable assigned to the wrong type", inMain("var s string\nfor s = range 3 {\n}\nprintln(s)"), "E0402@5:5"},

		{"assign to a function", program("func f() {}\nfunc main() { f = 1 }"), "E0409@4:15"},
		{"assign to a type", inMain(`int = 1`), "E0409@4:1"},
		{"assign to a map entry field", program("type P struct{ X int }\nfunc main() {\n\tm := map[string]P{}\n\tm[\"a\"].X = 1\n\tprintln(len(m))\n}"), "E0409@6:2"},
		{"increment of a constant", program("const k = 1\nfunc main() { k++ }"), "E0409@4:15"},
		{"inout method on a constant", program("type N int\nfunc (n inout N) Inc() { n++ }\nconst k N = 1\nfunc main() { k.Inc() }"), "E0409@6:15"},
		{"whole read only parameter assigned", program("func f(s []int) { s = []int{} }\nfunc main() { f([]int{}) }"), "E0410@3:19"},
		{"read only parameter appended to", program("func f(s []int) []int {\n\tt := append(s, 1)\n\treturn t\n}\nfunc main() { f([]int{}) }"), "E0410@4:14"},
		{"read only map written", program("func f(m map[string]int) { m[\"a\"]++ }\nfunc main() { f(map[string]int{}) }"), "E0410@3:28"},
		{"copy into a read only parameter", program("func f(s []int) { copy(s, s[1:]) }\nfunc main() { f([]int{}) }"), "E0410@3:24"},
		{"clear of a read only parameter", program("func f(s []int) { clear(s) }\nfunc main() { f([]int{}) }"), "E0410@3:25"},
		{"sink method on a read only parameter", program("type T struct{ s []int }\nfunc (t sink T) Drop() {}\nfunc f(t T) { t.Drop() }\nfunc main() { f(T{}) }"), "E0410@5:15"},
		{"read only struct field written", program("type T struct{ s []int }\nfunc f(t T) { t.s[0] = 1 }\nfunc main() { f(T{}) }"), "E0410@4:15"},

		{"missing return in a switch without default", program("func f(n int) int {\n\tswitch n {\n\tcase 1:\n\t\treturn 1\n\t}\n}\nfunc main() { f(1) }"), "E0412@8:1"},
		{"missing return when a loop has a break", program("func f() int {\n\tfor {\n\t\tbreak\n\t}\n}\nfunc main() { f() }"), "E0412@7:1"},
		{"missing return with a condition on the loop", program("func f(n int) int {\n\tfor n > 0 {\n\t\treturn 1\n\t}\n}\nfunc main() { f(1) }"), "E0412@7:1"},
		{"missing return when a switch has a break", program("func f(n int) int {\n\tswitch {\n\tcase n > 0:\n\t\tbreak\n\tdefault:\n\t\treturn 1\n\t}\n}\nfunc main() { f(1) }"), "E0412@10:1"},
		{"too many results returned", program("func f() int { return 1, 2 }\nfunc main() { f() }"), "E0413@3:23"},
		{"result count from a call", program("func two() (int, int) { return 1, 2 }\nfunc f() (int, int, int) { return two() }\nfunc main() { f() }"), "E0413@4:35"},
		{"main returns a value", program("func main() { return 1 }"), "E0413@3:22"},

		{"case that is not a boolean", inMain("n := 1\nswitch {\ncase n:\n}"), "E0414@6:6 fix=n != 0"},
		{"labelled continue of an outer statement", inMain("a:\n\tfor range 3 {\n\t}\n\tfor range 3 {\n\t\tcontinue a\n\t}"), "E0415@8:3"},
		{"fallthrough outside a switch", inMain(`fallthrough`), "E0415@4:1"},
		{"duplicate string case", inMain("s := \"a\"\nswitch s {\ncase \"x\", \"y\":\ncase \"x\":\n}"), "E0416@7:6"},
		{"duplicate label", inMain("a:\n\tfor {\n\t\tbreak a\n\t}\na:\n\tfor {\n\t\tbreak a\n\t}"), "E0204@8:1"},
		{"undefined label without a guess", inMain("for {\n\tbreak done\n}"), "E0210@5:8"},

		{"index with a fraction", inMain("s := []int{1}\nprintln(s[0.5])"), "E0418@5:11"},
		{"index of an empty array", inMain("var a [0]int\nprintln(a[0])"), "E0418@5:11"},
		{"slice bound past an array", inMain("var a [3]int\nw := a[1:4]\n_ = w"), "E0418@5:10"},
		{"slice of an array value", program("func arr() [3]int { return [3]int{} }\nfunc main() { println(len(arr()[1:])) }"), "E0419@4:27"},
		{"string slice bounds", inMain(`println("abc"[2:1])`), "E0419@4:15"},
		{"map slice", inMain("m := map[int]int{}\nprintln(m[1:2])"), "E0419@5:9"},

		{"positional struct literal with too many values", program("type P struct{ X int }\nfunc main() { _ = P{1, 2} }"), "E0420@4:19"},
		{"map literal without keys", inMain(`_ = map[string]int{1}`), "E0420@4:20"},
		{"array index not constant", inMain("i := 1\n_ = [3]int{i: 1}"), "E0420@5:12"},
		{"array index twice", inMain(`_ = [3]int{0: 1, 0: 2}`), "E0420@4:18"},
		{"slice literal index negative", inMain(`_ = []int{-1: 1}`), "E0420@4:11"},
		{"key in a struct literal that is not a name", program("type P struct{ X int }\nfunc main() { _ = P{1 + 2: 3} }"), "E0420@4:21"},

		{"range over a function", program("func f() {}\nfunc main() {\n\tfor range f {\n\t}\n}"), "E0421@5:12"},
		{"range value of a map of slices", inMain("m := map[string][]int{}\nfor k, v := range m {\n\tprintln(k, len(v))\n}"), ""},
		{"range value of a lent map of slices", program("func f(m map[string][]int) {\n\tfor k, v := range m {\n\t\tprintln(k, len(v))\n\t}\n}\nfunc main() { f(map[string][]int{}) }"), "E0431@4:9 fix=&"},
		{"range over a map of slices by key", inMain("m := map[string][]int{}\nfor k := range m {\n\tprintln(k)\n}"), ""},

		{"cap of a map", inMain("m := map[int]int{}\nprintln(cap(m))"), "E0422@5:13"},
		{"append to a number", inMain("n := 1\nn = append(n, 2)"), "E0422@5:12"},
		{"append a string to ints", inMain("s := []int{}\ns = append(s, \"a\"...)"), "E0422@5:15"},
		{"make without a length", inMain("s := make([]int)\n_ = s"), "E0206@4:16"},
		{"make with a negative length", inMain("s := make([]int, -1)\n_ = s"), "E0422@4:18"},
		{"delete from a slice", inMain("s := []int{1}\ndelete(s, 0)"), "E0422@5:8"},
		{"delete with the wrong key", inMain("m := map[string]int{}\ndelete(m, 1)"), "E0402@5:11"},
		{"print of a struct", program("type P struct{ X int }\nfunc main() { print(P{1}) }"), "E0422@4:21"},
		{"spread into len", inMain("s := []int{}\nprintln(len(s...))"), "E0433@5:13"},
		{"min of a boolean", inMain(`println(min(true, false))`), "E0422@4:13"},

		{"append result dropped into a call", inMain("s := []int{}\nprintln(len(append(s, 1)))"), "E0423@5:13"},
		{"append assigned to another field", program("type T struct{ a, b []int }\nfunc main() {\n\tvar t T\n\tt.a = append(t.b, 1)\n\tprintln(len(t.a))\n}"), "E0423@6:8"},
		{"append with a different index", inMain("g := [][]int{{}, {}}\ni, j := 0, 1\ng[i] = append(g[j], 1)"), "E0423@6:8"},
		{"append of a literal goes anywhere", inMain("t := append([]int{1}, 2)\nprintln(len(t))"), ""},
		{"append of a window", inMain("s := []int{1, 2}\nt := append(s[:1], 9)\nprintln(len(t))"), "E0422@5:13"},

		{"window stored in a struct", program("type T struct{ s []int }\nfunc main() {\n\ta := []int{1}\n\tt := T{a[:1]}\n\tprintln(len(t.s))\n}"), "E0804@6:9 fix=clone(a[:1])"},
		{"window copied to another variable", inMain("a := []int{1}\nw := a[:1]\nv := w\nprintln(len(v))"), ""},
		{"window variable assigned", inMain("a := []int{1}\nw := a[:1]\nw = a[1:]\nprintln(len(w))"), ""},
		{"window variable assigned an owner", inMain("a := []int{1}\nw := a[:1]\nw = []int{2}\nprintln(len(w))"), "E0805@6:5"},
		{"owner assigned a window", inMain("a := []int{1}\nb := []int{2}\nb = a[:1]\nprintln(len(b))"), "E0805@6:5 fix=clone(a[:1])"},
		{"truncation with a low bound of a variable", inMain("s := []int{1, 2}\nn := 1\ns = s[n:]\nprintln(len(s))"), "E0430@6:7"},

		{"value used as a statement", inMain("x := 1\nx"), "E0205@5:1"},
		{"function named in a statement", program("func f(n int) {}\nfunc main() { f }"), "E0205@4:15"},
		{"conversion as a statement", inMain("x := 1\nfloat64(x)"), "E0205@5:1"},
		{"function as an argument", program("func f() {}\nfunc g(n int) {}\nfunc main() { g(f) }"), "E0402@5:17"},
		{"call of a call without a value", program("func f() {}\nfunc main() { f()() }"), "E0208@4:15"},
		{"too many arguments for no parameters", program("func f() {}\nfunc main() { f(1) }"), "E0206@4:17 fix=f()"},
		{"comma ok in an assignment", inMain("m := map[string]int{}\nvar v int\nvar ok bool\nv, ok = m[\"a\"]\nprintln(v, ok)"), "E0411@7:9"},
		{"blank alone on the left of define", inMain(`_ := 1`), "E0218@4:3 fix=="},
	}
	for _, c := range cases {
		tree, _, diags := checkText(t, c.text)
		if got := summary(tree, diags); got != c.want {
			message := ""
			if len(diags) > 0 {
				message = diags[0].Message
			}
			t.Errorf("%s:\n  got  %s\n  want %s\n  (%s)", c.name, got, c.want, message)
		}
	}
}

// constantsOf returns the package constants of a program as `name type value`.
func constantsOf(info Info) map[string]string {
	result := map[string]string{}
	for _, o := range info.Objects {
		if o.Kind == ObjConst && o.Ident != 0 {
			result[o.Name] = info.Types.String(o.Type) + " " + o.Value.String()
		}
	}
	return result
}

func TestConstantValues(t *testing.T) {
	_, info, diags := checkText(t, program(`
const a = 1 << 62
const b = a * 4 / 8
const c = 7 / 2
const d = 7 / 2.0
const e = -7 % 3
const f = 'a' + 1
const g uint8 = 255
const h = ^g
const i = ^5
const j = 1<<8 - 1&^0x0f
const k = "x" + "y"
const l = len(k) + len("héllo")
const m = 1 < 2 && "a" < "b"
const n float32 = 0.1
const o = 5.0
const p int = o
const q = string(65) + string('é')
const r = float64(3) / 2
const s int8 = -128
const u = 10 >> 1
const v = -9 >> 1
const w = uint8(200) + 55
const x = min(3, 1.5, 2)
const y = max("a", "b")
const z = 6 &^ 3 | 8 ^ 1
type Kind int
const (
	K0 Kind = iota * 10
	K1
	K2
)
func main() {}`))
	if len(diags) != 0 {
		t.Fatalf("unexpected diagnostic: %s", diags[0].Message)
	}
	want := map[string]string{
		"a": "untyped int 4611686018427387904", "b": "untyped int 2305843009213693952",
		"c": "untyped int 3", "d": "untyped float 3.5", "e": "untyped int -1",
		"f": "untyped rune 98", "g": "uint8 255", "h": "uint8 0", "i": "untyped int -6",
		"j": "untyped int 256", "k": "untyped string \"xy\"", "l": "int 8", "m": "untyped bool true",
		"n": "float32 0.10000000149011612", "o": "untyped float 5", "p": "int 5",
		"q": "string \"Aé\"", "r": "float64 1.5", "s": "int8 -128", "u": "untyped int 5",
		"v": "untyped int -5", "w": "uint8 255", "x": "untyped float 1.5", "y": "untyped string \"b\"",
		"z": "untyped int 13", "K0": "Kind 0", "K1": "Kind 10", "K2": "Kind 20",
	}
	got := constantsOf(info)
	for name, value := range want {
		if got[name] != value {
			t.Errorf("const %s: got %q, want %q", name, got[name], value)
		}
	}
	if len(got) != len(want) {
		t.Errorf("the program has %d constants, the test knows %d", len(got), len(want))
	}
}

func TestInitializationOrder(t *testing.T) {
	tree, info, diags := checkText(t, program(`
var a = b + c
var b = f()
var c, d = 1, e
var e = 2
var g = 3
func f() int { return e + h() }
func h() int { return g }
func main() { println(a, d) }`))
	if len(diags) != 0 {
		t.Fatalf("unexpected diagnostic: %s", diags[0].Message)
	}
	order := []string{}
	for _, g := range info.Globals {
		order = append(order, tree.Name(tree.ListAt(tree.Node(g.Spec).A, int(max(g.Index, 0)))))
	}
	if got, want := strings.Join(order, " "), "c e d g b a"; got != want {
		t.Errorf("order of initialization: got %q, want %q", got, want)
	}
}

// find returns the first node of a kind whose source text is as given.
func find(t *testing.T, tree syntax.Tree, kind syntax.NodeKind, text string) int32 {
	t.Helper()
	for i := range tree.Nodes {
		if tree.Nodes[i].Kind == kind && tree.Text(int32(i)) == text {
			return int32(i)
		}
	}
	t.Fatalf("no %s node with the text %q", kind, text)
	return 0
}

// TestInfo checks what the checker records for the passes that follow.
func TestInfo(t *testing.T) {
	tree, info, diags := checkText(t, program(`
type Point struct{ X, Y int }
type Named struct {
	Point
	Name string
}
func (p Point) Sum() int { return p.X + p.Y }
func pair() (int, int) { return 1, 2 }
func add(a, b int) int { return a + b }
func main() {
	n := Named{Name: "a"}
	s := []int{5: 1, 2}
	s = s[:3]
	w := s[1:2]
	var f int64 = 1 << uint(len(s))
	total := add(pair())
	for i := range 3 {
		if i == 1 {
			break
		}
	}
	println(n.X, n.Sum(), len(w), f, total, float64(total), 1 < 2)
}`))
	if len(diags) != 0 {
		t.Fatalf("unexpected diagnostic: %s", diags[0].Message)
	}
	typeOf := func(kind syntax.NodeKind, text string) string {
		return info.Types.String(info.TypeOf[find(t, tree, kind, text)])
	}
	checks := []struct{ got, want string }{
		{typeOf(syntax.NodeSelector, "n.X"), "int"},
		{typeOf(syntax.NodeCompositeLit, "[]int{5: 1, 2}"), "[]int"},
		{typeOf(syntax.NodeSlice, "s[1:2]"), "[]int"},
		{typeOf(syntax.NodeBinary, "1 << uint(len(s))"), "int64"},
		{typeOf(syntax.NodeCall, "pair()"), "(int, int)"},
		{typeOf(syntax.NodeBinary, "1 < 2"), "bool"},
		{typeOf(syntax.NodeBinary, "i == 1"), "bool"},
		{typeOf(syntax.NodeInt, "3"), "int"},
	}
	for i, c := range checks {
		if c.got != c.want {
			t.Errorf("check %d: got %q, want %q", i, c.got, c.want)
		}
	}
	if sel := info.Selections[info.Sel[find(t, tree, syntax.NodeSelector, "n.X")]]; len(sel.Path) != 2 || sel.Path[0] != 0 || sel.Path[1] != 0 {
		t.Errorf("n.X: path %v, want [0 0]", sel.Path)
	}
	if call := info.Calls[find(t, tree, syntax.NodeCall, "n.Sum()")]; call.Kind != CallMethod || info.Funcs[call.Func].Name != "Sum" {
		t.Errorf("n.Sum(): %+v", call)
	}
	if call := info.Calls[find(t, tree, syntax.NodeCall, "add(pair())")]; call.Kind != CallFunc || !call.Spread {
		t.Errorf("add(pair()): %+v", call)
	}
	if call := info.Calls[find(t, tree, syntax.NodeCall, "float64(total)")]; call.Kind != CallConversion {
		t.Errorf("float64(total): %+v", call)
	}
	if call := info.Calls[find(t, tree, syntax.NodeCall, "len(w)")]; call.Kind != CallBuiltin || call.Builtin != BuiltinLen {
		t.Errorf("len(w): %+v", call)
	}
	lit := find(t, tree, syntax.NodeCompositeLit, "[]int{5: 1, 2}")
	if info.Aux[lit] != 7 {
		t.Errorf("the slice literal has length %d, want 7", info.Aux[lit])
	}
	if info.Aux[find(t, tree, syntax.NodeSlice, "s[:3]")] != 1 || info.Aux[find(t, tree, syntax.NodeSlice, "s[1:2]")] != 0 {
		t.Errorf("only `s = s[:3]` truncates in place")
	}
	if v := info.ValueOf[find(t, tree, syntax.NodeBinary, "1 < 2")]; v.Kind != constant.Bool || !v.B {
		t.Errorf("1 < 2 is the constant true, got %s", v.String())
	}
	loop := find(t, tree, syntax.NodeRange, "for i := range 3 {\n\t\tif i == 1 {\n\t\t\tbreak\n\t\t}\n\t}")
	if info.Aux[find(t, tree, syntax.NodeBreak, "break")] != loop {
		t.Errorf("the break does not refer to its loop")
	}
	w := info.Objects[info.Ref[find(t, tree, syntax.NodeIdent, "w")]]
	if !w.Window || w.Name != "w" {
		t.Errorf("w should be a window: %+v", w)
	}
}

// TestNeverPanics runs the front end on every test program cut at every byte. A
// program that still parses must go through the checker without a panic.
func TestNeverPanics(t *testing.T) {
	paths := []string{}
	for _, pattern := range []string{"../../tests/run/*.cb", "../../tests/fail/*.cb", "../../tests/mir/*.cb", "../syntax/testdata/parse/*/*.cb", "testdata/accept/*.cb"} {
		found, err := filepath.Glob(pattern)
		if err != nil {
			t.Fatal(err)
		}
		paths = append(paths, found...)
	}
	if len(paths) < 100 {
		t.Fatalf("found only %d test programs", len(paths))
	}
	// The programs are shared out among the processors: there are hundreds of thousands
	// of cuts, and the check of one shares nothing with the check of another.
	queue := make(chan string, len(paths))
	for _, path := range paths {
		queue <- path
	}
	close(queue)
	var count sync.Mutex
	checked := 0
	var workers sync.WaitGroup
	for range runtime.GOMAXPROCS(0) {
		workers.Go(func() {
			for path := range queue {
				n := everyCut(t, path)
				count.Lock()
				checked += n
				count.Unlock()
			}
		})
	}
	workers.Wait()
	if checked < len(paths) {
		t.Errorf("only %d cuts of %d programs reached the checker", checked, len(paths))
	}
}

// everyCut hands the checker one test program cut at every byte, and returns how many
// of the cuts reached it. A panic of the front end fails the test with the program and
// the cut that caused it; the cuts after it are not tried.
func everyCut(t *testing.T, path string) (checked int) {
	data, err := os.ReadFile(path)
	if err != nil {
		t.Error(err)
		return 0
	}
	text := string(data)
	cut := 0
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("%s cut at byte %d: the front end panics: %v\n%s", path, cut, r, debug.Stack())
		}
	}()
	open := cuts.Open(text)
	last := cuts.Program{}
	for cut = 0; cut <= len(text); cut++ {
		// The declaration that a cut leaves open is parsed by itself: what comes before it
		// was parsed with the cuts before. One in sixteen has it all the same.
		left, from := text[:cut], cuts.Closed
		if open[cut] != cuts.Closed && cut%16 != 0 {
			from = open[cut]
			left = "package cut\n" + text[from:cut]
		}
		file := source.New(path, left)
		toks, lexDiags := syntax.Lex(file)
		if len(lexDiags) == 0 {
			// A cut inside a comment or a space is the program of the cut before it.
			program := cuts.ProgramOf(from, toks)
			if program == last {
				continue
			}
			last = program
		}
		tree, parseDiags := syntax.Parse(file, toks)
		if len(lexDiags)+len(parseDiags) != 0 {
			continue
		}
		if open[cut] != cuts.Closed {
			t.Errorf("%s cut at byte %d leaves a bracket open and is a program", path, cut)
		}
		Check(tree)
		checked++
	}
	return checked
}
