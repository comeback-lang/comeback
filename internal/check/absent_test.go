package check

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

// absentHead declares what the cases about optionals, results and unions share. Line 1
// of the text that follows it is line 38 of the program.
const absentHead = `package main

type NotFound struct{ key string }
type Bad struct{ code int }
type Failure interface {
	NotFound | Bad
}
type Circle struct{ r int }
type Square struct{ side int }
type Shape interface {
	Circle | Square
}

var table = map[string]int{"a": 1}

func find(k string) int? {
	return table[k]
}

func lookup(k string) int ! NotFound {
	v := table[k] or {
		return NotFound{k}
	}
	return v
}

func pair(k string) (int, string) ! NotFound {
	if k == "" {
		return NotFound{k}
	}
	return 1, k
}

func run(k string) ! NotFound {
	return
}

`

// absent puts declarations after the shared ones.
func absent(body string) string {
	return absentHead + strings.TrimLeft(body, "\n")
}

// absentMain puts statements in a main function after the shared declarations. Line 1
// of the text given is line 39 of the program.
func absentMain(body string) string {
	return absentHead + "func main() {\n" + strings.Trim(body, "\n") + "\n}\n"
}

// TestAcceptsFiles checks the programs under testdata/accept, which use every form of
// optionals, results and unions that the checker must accept without a word.
func TestAcceptsFiles(t *testing.T) {
	paths, err := filepath.Glob("testdata/accept/*.cb")
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) < 2 {
		t.Fatalf("found only %d programs", len(paths))
	}
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		tree, _, diags := checkText(t, string(data))
		if len(diags) != 0 {
			t.Errorf("%s: %s (%s)", path, summary(tree, diags), diags[0].Message)
		}
	}
}

func TestAcceptsAbsence(t *testing.T) {
	cases := []struct {
		name string
		text string
	}{
		{"none into an optional variable", absentMain("var o int? = none\no = 3\no = none\n_ = o")},
		{"none as an argument and a result", absent("func pass(o int?) int? { return o }\nfunc nothing() int? { return none }\nfunc main() { _ = pass(none); _ = nothing() }")},
		{"comparing with none", absentMain("o := find(\"a\")\nprintln(o == none, o != none, none == o, none != o)")},
		{"comparing optionals and values", absentMain("o := find(\"a\")\nprintln(o == o, o == 1, 1 == o, o != find(\"b\"))")},
		{"none for a type that cannot be compared", absent("func main() {\n\trows := map[string][]int{}\n\tr := delete(rows, \"a\")\n\tprintln(r == none)\n}")},
		{"optional of optional", absentMain("var oo int?? = none\noo = int?(none)\noo = 3\nif v := oo {\n\tif w := v {\n\t\tprintln(w)\n\t}\n}")},
		{"map of optionals", absentMain("m := map[string](int?){}\nm[\"a\"] = none\nm[\"b\"] = 1\nif v := m[\"a\"] {\n\tprintln(v or { 0 })\n}")},
		{"conversions to an optional", absentMain("a := int?(3)\nb := int?(none)\nc := int??(a)\n_, _, _ = a, b, c")},
		{"named optional type", absent("type Maybe int?\nfunc main() {\n\tvar m Maybe = none\n\tm = 3\n\tprintln(m or { 0 })\n}")},
		{"or return in a function without results", absent("func show(k string) {\n\tv := find(k) or return\n\tprintln(v)\n}\nfunc main() { show(\"a\") }")},
		{"or return passes absence on", absent("func twice(k string) int? {\n\tv := find(k) or return\n\treturn v * 2\n}\nfunc main() { _ = twice(\"a\") }")},
		{"or return passes the error on", absent("func twice(k string) int ! NotFound {\n\tv := lookup(k) or return\n\treturn v * 2\n}\nfunc main() { _ = twice(\"a\") }")},
		{"or return into a wider error", absent("func twice(k string) int ! Failure {\n\tv := lookup(k) or return\n\tif v > 9 {\n\t\treturn Bad{v}\n\t}\n\treturn v * 2\n}\nfunc main() { _ = twice(\"a\") }")},
		{"or return from an error only call", absent("func both(k string) ! NotFound {\n\trun(k) or return\n\trun(k) or return\n\treturn\n}\nfunc main() { _ = both(\"a\") }")},
		{"or return of two values", absent("func again(k string) (int, string) ! NotFound {\n\tn, s := pair(k) or return\n\treturn n + 1, s\n}\nfunc main() { _ = again(\"a\") }")},
		{"or block with a fallback", absentMain("a := find(\"a\") or { 0 }\nb := lookup(\"a\") or { -1 }\nprintln(a, b)")},
		{"or block that leaves", absentMain("for i := 0; i < 2; i++ {\n\ta := find(\"a\") or { continue }\n\tb := find(\"b\") or { break }\n\tc := find(\"c\") or { panic(\"gone\") }\n\td := find(\"d\") or { return }\n\tprintln(a, b, c, d)\n}")},
		{"or block with statements before the value", absentMain("a := lookup(\"a\") or {\n\tprintln(err.key)\n\tn := len(err.key)\n\tn\n}\nprintln(a)")},
		{"or block that names the error", absentMain("a := lookup(\"a\") or e {\n\tprintln(e.key)\n\t0\n}\nprintln(a)")},
		{"or block as a statement", absentMain("run(\"a\") or {\n\tprintln(err.key)\n}\nlookup(\"a\") or {\n\tprintln(err.key)\n}\nfind(\"a\") or {\n\tprintln(\"none\")\n}")},
		{"or block on two values must leave", absentMain("n, s := pair(\"a\") or {\n\tprintln(err.key)\n\treturn\n}\nprintln(n, s)")},
		{"or inside an expression", absentMain("println((find(\"a\") or { 0 }) + 1, -(find(\"b\") or { 0 }), len(table) + find(\"c\") or { 0 })")},
		{"nested or blocks", absentMain("a := lookup(\"a\") or {\n\tb := lookup(\"b\") or {\n\t\tprintln(err.key)\n\t\t0\n\t}\n\tprintln(err.key)\n\tb\n}\nprintln(a)")},
		{"label inside an or block", absentMain("a := find(\"a\") or {\nagain:\n\tfor {\n\t\tbreak again\n\t}\n\t0\n}\nprintln(a)")},
		{"or in the value of a package variable", absent("var first = find(\"a\") or {\n\tn := len(table)\n\tn\n}\nfunc main() { println(first) }")},
		{"presence test on an optional", absentMain("if v := find(\"a\") {\n\tprintln(v)\n} else {\n\tprintln(\"none\")\n}")},
		{"presence test on a result", absentMain("if v := lookup(\"a\") {\n\tprintln(v)\n} else {\n\tprintln(err.key)\n}")},
		{"presence test on two values", absentMain("if n, s := pair(\"a\") {\n\tprintln(n, s)\n} else {\n\tprintln(err.key)\n}")},
		{"presence test with an init statement", absentMain("if k := \"a\"; v := find(k) {\n\tprintln(v)\n}")},
		{"result kept in a variable", absentMain("r := lookup(\"a\")\np := pair(\"a\")\ne := run(\"a\")\nv := r or { 0 }\nn, s := p or { return }\ne or { return }\nprintln(v, n, s)")},
		{"a whole result returned", absent("func again(k string) int ! NotFound { return lookup(k) }\nfunc two(k string) (int, string) ! NotFound { return pair(k) }\nfunc main() { _ = again(\"a\"); _ = two(\"a\") }")},
		{"named results of a failing function", absent("func count(k string) (n int) ! NotFound {\n\tn = lookup(k) or return\n\treturn\n}\nfunc main() { _ = count(\"a\") }")},
		{"an error discarded in writing", absentMain("_ = run(\"a\")\n_ = lookup(\"a\")\n_ = pair(\"a\")")},
		{"delete as a value", absentMain("own := map[string]int{\"a\": 1}\nold := delete(own, \"a\")\ndelete(own, \"b\")\nprintln(old or { 0 }, delete(own, \"c\") or { 0 })")},
		{"switch on an optional", absentMain("switch find(\"a\") {\ncase none:\n\tprintln(\"none\")\ncase 1, 2:\n\tprintln(\"low\")\n}")},
		{"members into a union", absent("var first Shape = Circle{1}\nfunc pick(n int) Shape {\n\tif n > 0 {\n\t\treturn Circle{n}\n\t}\n\treturn Square{n}\n}\nfunc take(s Shape) {}\nfunc main() {\n\ts := pick(1)\n\ts = Square{2}\n\ttake(s)\n\ttake(Circle{3})\n\tlist := []Shape{Circle{1}, Square{2}}\n\tlist = append(list, Circle{3})\n\tm := map[string]Shape{\"a\": Circle{1}}\n\tm[\"b\"] = Square{2}\n\tprintln(len(list), len(m))\n\t_ = first\n}\nfunc init() {\n\tfirst = pick(0)\n}")},
		{"union equality", absentMain("var a Shape = Circle{1}\nvar b Shape = Square{1}\nprintln(a == b, a != b, a == Circle{1}, Circle{1} == a)")},
		{"union as a map key", absentMain("m := map[Shape]int{}\nm[Circle{1}] = 1\nprintln(len(m))")},
		{"optional union and union in a result", absent("func make1(k string) Shape ! NotFound {\n\tif k == \"\" {\n\t\treturn NotFound{k}\n\t}\n\treturn Circle{1}\n}\nfunc maybe(n int) Shape? {\n\tif n == 0 {\n\t\treturn none\n\t}\n\treturn Square{n}\n}\nfunc main() {\n\tvar s Shape? = Circle{1}\n\ts = maybe(1)\n\t_ = s\n\t_ = make1(\"a\")\n}")},
		{"type assertion", absentMain("var s Shape = Circle{1}\nc := s.(Circle) or { Circle{0} }\nif q := s.(Square) {\n\tprintln(q.side)\n}\nprintln(c.r, s.(Circle) != none)")},
		{"exhaustive type switch returns", absent("func area(s Shape) int {\n\tswitch v := s.(type) {\n\tcase Circle:\n\t\treturn 3 * v.r * v.r\n\tcase Square:\n\t\treturn v.side * v.side\n\t}\n}\nfunc main() { println(area(Circle{1})) }")},
		{"type switch with default", absent("func name(s Shape) string {\n\tswitch s.(type) {\n\tcase Circle:\n\t\treturn \"circle\"\n\tdefault:\n\t\treturn \"other\"\n\t}\n}\nfunc main() { println(name(Circle{1})) }")},
		{"type switch with two types in a case", absent("func same(s Shape) Shape {\n\tswitch v := s.(type) {\n\tcase Circle, Square:\n\t\treturn v\n\t}\n}\nfunc main() { _ = same(Circle{1}) }")},
		{"type switch on the error", absent("func wide(k string) int ! Failure {\n\treturn Bad{1}\n}\nfunc main() {\n\tn := wide(\"a\") or {\n\t\tswitch e := err.(type) {\n\t\tcase NotFound:\n\t\t\tprintln(e.key)\n\t\tcase Bad:\n\t\t\tprintln(e.code)\n\t\t}\n\t\t0\n\t}\n\tprintln(n)\n}")},
		{"labelled type switch", absentMain("var s Shape = Circle{1}\nouter:\nswitch s.(type) {\ncase Circle:\n\tfor {\n\t\tbreak outer\n\t}\ncase Square:\n}")},
		{"union that refers to itself through a slice", absent("type Lit struct{ v int }\ntype Add struct{ args []Expr }\ntype Expr interface {\n\tLit | Add\n}\nfunc eval(e Expr) int {\n\tswitch v := &e.(type) {\n\tcase Lit:\n\t\treturn v.v\n\tcase Add:\n\t\tn := 0\n\t\tfor i := range v.args {\n\t\t\tn += eval(v.args[i])\n\t\t}\n\t\treturn n\n\t}\n}\nfunc main() { println(eval(Add{[]Expr{Lit{1}, Lit{2}}})) }")},
		{"a constant that one member can hold", absent("type Number interface {\n\tint | float64 | string\n}\nfunc main() {\n\tvar n Number = \"x\"\n\tn = 1.5\n\tn = int(1)\n\tn = Number(float64(2))\n\t_ = n\n}")},
		{"optional fields and elements start absent", absent("type User struct {\n\tname string\n\tage  int?\n}\nfunc main() {\n\tvar u User\n\tvar ages [3](int?)\n\tlist := make([](int?), 3)\n\tclear(list)\n\tprintln(u.name, len(ages), len(list), User{name: \"a\"}.name)\n}")},
		{"a slice of unions made empty", absentMain("list := make([]Shape, 0, 4)\nlist = append(list, Circle{1})\nrow := [2]Shape{Circle{1}, Square{2}}\nprintln(len(list), len(row))")},
	}
	for _, c := range cases {
		tree, _, diags := checkText(t, c.text)
		if len(diags) != 0 {
			t.Errorf("%s: %s\n  (%s)", c.name, summary(tree, diags), diags[0].Message)
		}
	}
}

func TestRejectsAbsence(t *testing.T) {
	cases := []struct {
		name string
		text string
		want string
	}{
		{"none without a type", absentMain("x := none\n_ = x"), "E0501@39:6"},
		{"none in a var without a type", absentMain("var x = none\n_ = x"), "E0501@39:9"},
		{"none into a plain variable", absentMain("var n int = none\n_ = n"), "E0501@39:13"},
		{"none as a plain argument", absent("func f(n int) {}\nfunc main() { f(none) }"), "E0501@39:17"},
		{"none returned as a plain value", absent("func f() int { return none }\nfunc main() { _ = f() }"), "E0501@38:23"},
		{"none compared with none", absentMain("println(none == none)"), "E0501@39:9"},
		{"none in arithmetic", absentMain("println(none + 1)"), "E0501@39:9"},
		{"none discarded", absentMain("_ = none"), "E0501@39:5"},
		{"none as a constant", absent("const c = none\nfunc main() {}"), "E0501@38:11"},
		{"nil points to none", absentMain("var o int? = nil\n_ = o"), "E0201@39:14 fix=none"},
		{"nil for a slice", absentMain("var b []byte = nil\n_ = b"), "E0201@39:16 fix=[]byte{}"},
		{"nil for a declared slice", absent("type Rows []int\nfunc main() {\n\tvar r Rows = nil\n\t_ = r\n}"), "E0201@40:15 fix=Rows{}"},
		{"nil for a map", absentMain("m := map[string]int{}\nm = nil\n_ = m"), "E0201@40:5 fix=map[string]int{}"},
		{"nil for a parameter", absent("func f(b []int, m map[int]bool) {}\nfunc main() { f(nil, nil) }"), "E0201@39:17 fix=[]int{}; E0201@39:22 fix=map[int]bool{}"},
		{"nil for a number", absentMain("var n int = nil\n_ = n"), "E0201@39:13"},
		{"nil for a pointer", absentMain("var p *int = nil\n_ = p"), "E0201@39:14"},
		{"nil returned as one of two", absent("func f() ([]int, int?) { return nil, nil }\nfunc main() { _, _ = f() }"), "E0201@38:33 fix=[]int{}; E0201@38:38 fix=none"},
		{"nil in a field and an element", absent("type L struct { b []int }\nfunc main() { println(len(L{b: nil}.b), len([][]int{nil})) }"), "E0201@39:32 fix=[]int{}; E0201@39:53 fix=[]int{}"},
		{"nil appended", absentMain("m := [][]int{}\nm = append(m, nil)"), "E0201@40:15 fix=[]int{}"},
		{"a slice compared with nil", absentMain("b := []int{1}\nprintln(b == nil, b != nil)"), "E0201@40:14 fix=len(b) == 0; E0201@40:24 fix=len(b) != 0"},
		{"nil compared with a map", absentMain("m := map[int]int{}\nprintln(nil == m)"), "E0201@40:9 fix=len(m) == 0"},
		{"an optional compared with nil", absentMain("o := find(\"a\")\nprintln(o == nil)"), "E0201@40:14 fix=none"},
		{"a pointer compared with nil", absentMain("p := new(1)\nprintln(p == nil)"), "E0201@40:14"},

		{"optional in arithmetic", absentMain("println(find(\"a\") + 1)"), "E0502@39:9 fix=(find(\"a\") or return)"},
		{"optional negated", absentMain("println(-find(\"a\"))"), "E0502@39:10 fix=(find(\"a\") or return)"},
		{"optional assigned to a plain variable", absentMain("var n int = find(\"a\")\n_ = n"), "E0502@39:13 fix= or return"},
		{"optional as an argument", absent("func f(n int) {}\nfunc main() { f(find(\"a\")) }"), "E0502@39:17 fix= or return"},
		{"optional as a condition", absent("func flag() bool? { return true }\nfunc main() {\n\tif flag() {\n\t}\n}"), "E0502@40:5 fix= or return"},
		{"optional as a loop condition", absent("func flag() bool? { return true }\nfunc main() {\n\tfor flag() {\n\t}\n}"), "E0502@40:6 fix= or return"},
		{"field of an optional", absent("type U struct{ n int }\nfunc u() U? { return none }\nfunc main() { println(u().n) }"), "E0502@40:23 fix=(u() or return)"},
		{"index of an optional", absent("func l() []int? { return none }\nfunc main() { println(l()[0]) }"), "E0502@39:23 fix=(l() or return)"},
		{"slice of an optional", absent("func l() []int? { return none }\nfunc main() { println(len(l()[1:])) }"), "E0502@39:27 fix=(l() or return)"},
		{"range over an optional", absent("func l() []int? { return none }\nfunc main() {\n\tfor range l() {\n\t}\n}"), "E0502@40:12 fix= or return"},
		{"optional printed", absentMain("println(find(\"a\"))"), "E0502@39:9 fix= or return"},
		{"optional as an index", absentMain("s := []int{1}\nprintln(s[find(\"a\")])"), "E0502@40:11 fix= or return"},
		{"optional incremented", absentMain("o := find(\"a\")\no++\n_ = o"), "E0502@40:1"},
		{"optional updated in place", absentMain("o := find(\"a\")\no += 1\n_ = o"), "E0502@40:1"},
		{"result in arithmetic", absentMain("println(lookup(\"a\") + 1)"), "E0502@39:9"},
		{"result in arithmetic where it can be passed on", absent("func f() int ! NotFound { return lookup(\"a\") + 1 }\nfunc main() { _ = f() }"), "E0502@38:34 fix=(lookup(\"a\") or return)"},
		{"result assigned to an optional", absentMain("var o int? = lookup(\"a\")\n_ = o"), "E0502@39:14"},
		{"two values of a result taken without or", absentMain("n, s := pair(\"a\")\nprintln(n, s)"), "E0502@39:9"},
		{"optional returned where a result is declared", absent("func f() int ! NotFound { return find(\"a\") }\nfunc main() { _ = f() }"), "E0502@38:34"},
		{"mismatched optionals stay a type error", absentMain("var a int? = 1\nvar b int64? = a\n_ = b"), "E0402@40:16"},

		{"plain value compared with none", absentMain("n := 1\nprintln(n == none)"), "E0503@40:14"},
		{"result compared with none", absentMain("println(lookup(\"a\") == none)"), "E0503@39:24"},
		{"or on a plain value", absentMain("n := 1\nm := n or { 0 }\n_ = m"), "E0503@40:8 fix="},
		{"presence test on a plain value", absentMain("n := 1\nif v := n {\n\t_ = v\n}"), "E0503@40:9"},
		{"presence test on a boolean", absentMain("ok := true\nif v := ok {\n\t_ = v\n}"), "E0503@40:9 fix=; v"},
		{"case none for a plain value", absentMain("n := 1\nswitch n {\ncase none:\n}"), "E0503@41:6"},

		{"error ignored", absentMain("run(\"a\")"), "E0504@39:1 fix=_ = "},
		{"error ignored where it can be passed on", absent("func f() ! NotFound {\n\trun(\"a\")\n\treturn\n}\nfunc main() { _ = f() }"), "E0504@39:2 fix= or return fix=_ = "},
		{"error with a value ignored", absentMain("lookup(\"a\")"), "E0504@39:1 fix=_ = "},
		{"error of a method ignored", absent("type T struct{}\nfunc (t T) save() ! NotFound { return }\nfunc main() { T{}.save() }"), "E0504@40:15 fix=_ = "},

		{"or return discards the error in main", absentMain("n := lookup(\"a\") or return\n_ = n"), "E0505@39:18"},
		{"or return discards the error into an optional", absent("func f() int? {\n\tn := lookup(\"a\") or return\n\treturn n\n}\nfunc main() { _ = f() }"), "E0505@39:19"},
		{"or return outside a function", absent("var n = find(\"a\") or return\nfunc main() { println(n) }"), "E0505@38:19"},
		{"or return with another error type", absent("func f() int ! Bad {\n\tn := lookup(\"a\") or return\n\treturn n\n}\nfunc main() { _ = f() }"), "E0506@39:19"},
		{"or return of absence from a value function", absent("func f() int {\n\tn := find(\"a\") or return\n\treturn n\n}\nfunc main() { _ = f() }"), "E0507@39:17"},
		{"or return of absence from a failing function", absent("func f() int ! NotFound {\n\tn := find(\"a\") or return\n\treturn n\n}\nfunc main() { _ = f() }"), "E0507@39:17"},
		{"or return of absence from two results", absent("func f() (int, int) {\n\tn := find(\"a\") or return\n\treturn n, n\n}\nfunc main() { _, _ = f() }"), "E0507@39:17"},

		{"or block without a value", absentMain("n := find(\"a\") or {\n\tprintln(\"x\")\n}\n_ = n"), "E0508@40:2"},
		{"empty or block", absentMain("n := find(\"a\") or {}\n_ = n"), "E0508@39:20"},
		{"or block that ends in a statement", absentMain("n := find(\"a\") or {\n\tm := 1\n\t_ = m\n}\n_ = n"), "E0508@42:1"},
		{"or block with one value for two", absentMain("n, s := pair(\"a\") or { 0 }\nprintln(n, s)"), "E0508@39:24"},
		{"or block value of another type", absentMain("n := find(\"a\") or { \"x\" }\n_ = n"), "E0402@39:21"},
		{"or block as an argument without a value", absentMain("println(find(\"a\") or { println(\"x\") })"), "E0508@39:24"},
		{"fallback of a statement is not used", absentMain("lookup(\"a\") or { 0 }"), "E0205@39:18"},

		{"result with one type twice", absent("func f() int ! int { return 1 }\nfunc main() { _ = f() }"), "E0509@38:10"},
		{"result whose value fits the error", absent("func f() Circle ! Shape { return Circle{1} }\nfunc main() { _ = f() }"), "E0509@38:10"},
		{"result type written in a variable", absentMain("var r int ! int = 1\n_ = r"), "E0509@39:7"},
		{"constant that fits two members", absent("type N interface {\n\tint | float64\n}\nfunc main() {\n\tvar n N = 1\n\t_ = n\n}"), "E0510@42:12 fix=int(1) fix=float64(1)"},

		{"package variable of a result without a value", absent("var r int ! NotFound\nfunc main() { _ = r }"), "E0511@38:5"},
		{"struct literal that leaves a union out", absent("type D struct {\n\tn int\n\ts Shape\n}\nfunc main() { _ = D{n: 1} }"), "E0511@42:19"},
		{"empty struct literal with a union field", absent("type D struct{ s Shape }\nfunc main() { _ = D{} }"), "E0511@39:19"},
		{"array literal that leaves unions out", absentMain("_ = [3]Shape{Circle{1}}"), "E0511@39:5"},
		{"slice literal with a gap", absentMain("_ = []Shape{2: Circle{1}}"), "E0511@39:5"},
		{"make of unions with a length", absentMain("_ = make([]Shape, 2)"), "E0511@39:19"},
		{"make of unions with a length that is not constant", absentMain("n := 2\n_ = make([]Shape, n)"), "E0511@40:19"},
		{"clear of a slice of unions", absentMain("s := []Shape{}\nclear(s)"), "E0511@40:7"},

		{"or names the error of an optional", absentMain("n := find(\"a\") or e { 0 }\n_ = n"), "E0512@39:19 fix="},
		{"presence test on a result without a value", absentMain("if v := run(\"a\") {\n\t_ = v\n}"), "E0512@39:4"},
		{"presence test with too many names", absentMain("if a, b := find(\"a\") {\n\t_, _ = a, b\n}"), "E0411@39:12"},
		{"presence test with two values", absentMain("if a, b := find(\"a\"), find(\"b\") {\n\t_, _ = a, b\n}"), "E0411@39:12"},
		{"presence test on a result without else", absentMain("if v := lookup(\"a\") {\n\t_ = v\n}"), "E0504@39:9 fix= else {\n}"},
		{"presence test on a result without else, with the blank name", absentMain("if _ := lookup(\"a\") {\n}"), "E0504@39:9 fix= else {\n}"},
		{"presence test whose name is not read", absentMain("if v := find(\"a\") {\n}"), "E0209@39:4 fix=find(\"a\") != none"},
		{"presence name used in the else block", absentMain("if v := find(\"a\") {\n\t_ = v\n} else {\n\t_ = v\n}"), "E0201@42:6"},
		{"err in the else block of an optional", absentMain("if v := find(\"a\") {\n\t_ = v\n} else {\n\tprintln(err.key)\n}"), "E0201@42:10"},
		{"error name that is not read", absentMain("n := lookup(\"a\") or e { 0 }\n_ = n"), "E0209@39:21"},

		{"assertion to a type that is no member", absentMain("var s Shape = Circle{1}\n_ = s.(Bad)"), "E0601@40:8"},
		{"case of a type that is no member", absentMain("var s Shape = Circle{1}\nswitch s.(type) {\ncase Circle, Square:\ncase Bad:\n}"), "E0601@42:6"},
		{"type switch that misses a member", absentMain("var s Shape = Circle{1}\nswitch s.(type) {\ncase Circle:\n}"), "E0602@40:8 fix=case Square:\n"},
		{"type switch that misses a member and returns", absent("func f(s Shape) int {\n\tswitch s.(type) {\n\tcase Circle:\n\t\treturn 1\n\t}\n}\nfunc main() { _ = f(Circle{1}) }"), "E0602@39:9"},
		{"member listed twice", absent("type T interface {\n\tCircle | Circle\n}\nfunc main() {}"), "E0603@39:11 fix="},
		{"union as a member", absent("type T interface {\n\tShape | Bad\n}\nfunc main() {}"), "E0603@39:2"},
		{"members in two lists", absent("type T interface {\n\tCircle\n\tSquare\n}\nfunc main() {}"), "E0603@40:2"},
		{"type guard outside a switch", absentMain("var s Shape = Circle{1}\n_ = s.(type)"), "E0604@40:6"},
		{"assertion on a plain value", absentMain("c := Circle{1}\n_ = c.(Circle)"), "E0605@40:6"},
		{"assertion on an optional union", absentMain("var s Shape? = Circle{1}\n_ = s.(Circle)"), "E0605@40:6"},
		{"type switch on a plain value", absentMain("n := 1\nswitch n.(type) {\ncase int:\n}"), "E0605@40:9"},

		{"value of another type into a union", absentMain("var s Shape = Bad{1}\n_ = s"), "E0402@39:15"},
		{"field read from a union", absentMain("var s Shape = Circle{1}\nprintln(s.r)"), "E0219@40:11"},
		{"union printed", absentMain("var s Shape = Circle{1}\nprintln(s)"), "E0422@40:9"},
		{"results compared", absentMain("println(lookup(\"a\") == lookup(\"b\"))"), "E0425@39:21"},
		{"unions that hold slices compared", absent("type B struct{ b []int }\ntype D interface {\n\tB | Circle\n}\nfunc main() {\n\tvar a D = Circle{1}\n\tprintln(a == a)\n}"), "E0425@44:12"},
		{"optional slices compared", absent("func l() []int? { return none }\nfunc main() { println(l() == l()) }"), "E0425@39:27"},
		{"union that holds itself", absent("type L struct{ v int }\ntype N struct{ in E }\ntype E interface {\n\tL | N\n}\nfunc main() {}"), "E0215@41:6"},
		{"optional that holds itself", absent("type N struct{ next N? }\nfunc main() {}"), "E0215@38:21"},
		{"fallthrough in a type switch", absentMain("var s Shape = Circle{1}\nswitch s.(type) {\ncase Circle:\n\tfallthrough\ncase Square:\n}"), "E0415@42:2"},
		{"type twice in a type switch", absentMain("var s Shape = Circle{1}\nswitch s.(type) {\ncase Circle:\ncase Square, Circle:\n}"), "E0416@42:14"},
		{"variable of a type switch not read", absentMain("var s Shape = Circle{1}\nswitch v := s.(type) {\ncase Circle:\ncase Square:\n}"), "E0209@40:8 fix="},
		{"break in a type switch that should return", absent("func f(s Shape) int {\n\tswitch s.(type) {\n\tcase Circle:\n\t\tbreak\n\tcase Square:\n\t\treturn 2\n\t}\n}\nfunc main() { _ = f(Circle{1}) }"), "E0412@45:1"},
		{"two values from a type assertion", absentMain("var s Shape = Circle{1}\nc, ok := s.(Circle)\n_, _ = c, ok"), "E0411@40:10"},
		{"two values from a map", absentMain("v, ok := table[\"a\"]\n_, _ = v, ok"), "E0411@39:10"},
		{"move type read from a map", absentMain("m := map[string][]int{}\nr := m[\"a\"]\n_ = r"), "E0701@40:6"},
		{"part of a map entry written", absent("type P struct{ x int }\nfunc main() {\n\tm := map[string]P{}\n\tm[\"a\"].x = 1\n\tprintln(len(m))\n}"), "E0409@41:2"},

		{"return of neither value nor error", absent("func f() int ! NotFound { return \"x\" }\nfunc main() { _ = f() }"), "E0402@38:34"},
		{"return without a value from a failing function", absent("func f() int ! NotFound { return }\nfunc main() { _ = f() }"), "E0413@38:27"},
		{"return of a value where only an error fits", absent("func f() ! NotFound { return 1 }\nfunc main() { _ = f() }"), "E0413@38:30"},
		{"return of one value of two", absent("func f() (int, string) ! NotFound { return 1 }\nfunc main() { _ = f() }"), "E0413@38:44"},
		{"return of too many values", absent("func f() int ! NotFound { return 1, 2 }\nfunc main() { _ = f() }"), "E0413@38:34"},
		{"missing return in a failing function", absent("func f() int ! NotFound {\n}\nfunc main() { _ = f() }"), "E0412@39:1"},
		{"return in the value of a package variable", absent("var n = find(\"a\") or {\n\treturn\n}\nfunc main() { println(n) }"), "E0415@39:2"},
		{"break in the value of a package variable", absent("var n = find(\"a\") or { break }\nfunc main() { println(n) }"), "E0415@38:24"},
		{"main that fails with its own type", absent("func main() ! NotFound { return }"), "E0217@38:15"},
		{"init that fails", absent("func init() ! NotFound { return }\nfunc main() {}"), "E0217@38:15"},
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

// chain writes the implicit conversions of a node as the checker recorded them.
func chain(info Info, first int32) string {
	if first == 0 {
		return ""
	}
	parts := []string{}
	for at := first; at != 0; at = info.Convs[at].Next {
		step := info.Convs[at]
		name := ""
		switch step.Kind {
		case ConvNone:
			name = "none"
		case ConvSome:
			name = "some"
		case ConvValue:
			name = "value"
		case ConvError:
			name = "error"
		case ConvMember:
			name = "member" + strconv.Itoa(int(step.Index))
		}
		parts = append(parts, name+":"+info.Types.String(step.To))
	}
	return strings.Join(parts, " ")
}

// TestConversions checks the implicit conversions the checker records: lowering turns
// each one into an explicit construction, so every one of them matters.
func TestConversions(t *testing.T) {
	tree, info, diags := checkText(t, absent(`
type Number interface {
	int | float64 | string
}

func opt() int?? {
	return 7
}

func fail(k string) int? ! Failure {
	if k == "" {
		return NotFound{"k"}
	}
	if k == "x" {
		return none
	}
	return 8
}

func two() (int, Circle) {
	return 1, Circle{1}
}

func take(o int?, s Shape) {}

func main() {
	var a int? = 5
	var b int?? = none
	var c Shape? = Square{2}
	var d Number = 2.5
	var e int64? = 6
	a, c = two()
	take(two())
	take(9, Circle{3})
	println(a == 4, b == none)
	_, _, _, _, _ = a, b, c, d, e
}
`))
	if len(diags) != 0 {
		t.Fatalf("%s: %s", summary(tree, diags), diags[0].Message)
	}
	at := func(kind syntax.NodeKind, text string) string {
		return chain(info, info.Conv[find(t, tree, kind, text)])
	}
	cases := []struct {
		got  string
		want string
	}{
		{at(syntax.NodeInt, "7"), "some:int? some:int??"},
		{at(syntax.NodeCompositeLit, `NotFound{"k"}`), "member0:Failure error:int? ! Failure"},
		{at(syntax.NodeInt, "8"), "some:int? value:int? ! Failure"},
		{at(syntax.NodeInt, "5"), "some:int?"},
		{at(syntax.NodeCompositeLit, "Square{2}"), "member1:Shape some:Shape?"},
		{at(syntax.NodeFloat, "2.5"), "member1:Number"},
		{at(syntax.NodeInt, "6"), "some:int64?"},
		{at(syntax.NodeInt, "9"), "some:int?"},
		{at(syntax.NodeCompositeLit, "Circle{3}"), "member0:Shape"},
		{at(syntax.NodeInt, "4"), "some:int?"},
	}
	for i, c := range cases {
		if c.got != c.want {
			t.Errorf("case %d: got %q, want %q", i, c.got, c.want)
		}
	}
	// `none` is replaced where it stands, by the absent value of the type that is wanted.
	nones := []string{}
	for i := range tree.Nodes {
		if tree.Nodes[i].Kind == syntax.NodeIdent && tree.Text(int32(i)) == "none" && info.Conv[int32(i)] != 0 {
			nones = append(nones, chain(info, info.Conv[int32(i)]))
		}
	}
	if got, want := strings.Join(nones, "; "), "none:int? value:int? ! Failure; none:int??; none:int??"; got != want {
		t.Errorf("none: got %q, want %q", got, want)
	}
	// The untyped constants took the type of the alternative they went into.
	if got := info.Types.String(info.TypeOf[find(t, tree, syntax.NodeInt, "6")]); got != "int64" {
		t.Errorf("the constant 6 has the type %s", got)
	}
	if got := info.Types.String(info.TypeOf[find(t, tree, syntax.NodeFloat, "2.5")]); got != "float64" {
		t.Errorf("the constant 2.5 has the type %s", got)
	}
	// The values of a call that returns several are converted one by one.
	parts := []string{}
	for _, p := range info.Parts {
		parts = append(parts, tree.Text(p.Node)+"#"+strconv.Itoa(int(p.Index))+" "+chain(info, p.Conv))
	}
	want := "two()#0 some:int?; two()#1 member0:Shape some:Shape?; two()#0 some:int?; two()#1 member0:Shape"
	if got := strings.Join(parts, "; "); got != want {
		t.Errorf("parts:\n  got  %q\n  want %q", got, want)
	}
	call := find(t, tree, syntax.NodeCall, "two()")
	if got := chain(info, info.PartConv(call, 1)); got != "member0:Shape some:Shape?" {
		t.Errorf("PartConv: got %q", got)
	}
}

// TestAbsenceInfo checks the rest of what the checker records about `or`, tests for
// presence, type assertions and type switches.
func TestAbsenceInfo(t *testing.T) {
	tree, info, diags := checkText(t, absent(`
func wide(k string) int ! Failure {
	n := lookup(k) or return
	return n
}

func main() {
	a := find("a") or { 0 }
	b := find("b") or { return }
	run("c") or {
		println(err.key)
	}
	d := lookup("d") or e {
		println(e.key)
		0
	}
	if v := lookup("f") {
		println(v)
	} else {
		println(err.key)
	}
	var s Shape = Circle{1}
	q := s.(Square) or { Square{0} }
	switch v := s.(type) {
	case Circle:
		println(v.r)
	case Square:
		println(v.side)
	}
	switch s.(type) {
	case Circle:
	default:
	}
	m := table["a"]
	println(a, b, d, q.side, m != none, m == 1)
}
`))
	if len(diags) != 0 {
		t.Fatalf("%s: %s", summary(tree, diags), diags[0].Message)
	}
	T := &info.Types
	ends := func(text string) int32 {
		return info.Aux[find(t, tree, syntax.NodeOr, text)]
	}
	if got := ends(`find("a") or { 0 }`); got != OrFallback {
		t.Errorf("fallback: %d", got)
	}
	if got := ends(`find("b") or { return }`); got != OrLeaves {
		t.Errorf("leaves: %d", got)
	}
	// `or return` passes the error on as the wider type.
	handler := tree.Node(find(t, tree, syntax.NodeOr, "lookup(k) or return")).C
	if got := chain(info, info.Conv[handler]); got != "member0:Failure" {
		t.Errorf("or return: %q", got)
	}
	for i := range tree.Nodes {
		n := tree.Nodes[i]
		switch {
		case n.Kind == syntax.NodeOr && strings.HasPrefix(tree.Text(int32(i)), `run("c")`):
			if info.Aux[int32(i)] != OrEnds {
				t.Errorf("statement: %d", info.Aux[int32(i)])
			}
			if o := info.Objects[info.Implicit[int32(i)]]; o.Name != "err" || T.String(o.Type) != "NotFound" {
				t.Errorf("err of the statement: %+v", o)
			}
		case n.Kind == syntax.NodeOr && strings.HasPrefix(tree.Text(int32(i)), `lookup("d")`):
			if o := info.Objects[info.Implicit[int32(i)]]; o.Name != "e" || T.String(o.Type) != "NotFound" {
				t.Errorf("named error: %+v", o)
			}
		case n.Kind == syntax.NodeIf && strings.HasPrefix(tree.Text(int32(i)), "if v := lookup"):
			if o := info.Objects[info.Implicit[int32(i)]]; o.Name != "err" || T.String(o.Type) != "NotFound" {
				t.Errorf("err of the else block: %+v", o)
			}
		case n.Kind == syntax.NodeTypeSwitch && strings.HasPrefix(tree.Text(int32(i)), "switch v :="):
			if info.Aux[int32(i)] != 1 {
				t.Errorf("the type switch is not marked exhaustive")
			}
			names := []string{}
			for k := 0; k < tree.ListLen(n.C); k++ {
				clause := tree.ListAt(n.C, k)
				o := info.Objects[info.Implicit[clause]]
				names = append(names, o.Name+" "+T.String(o.Type))
			}
			if got := strings.Join(names, "; "); got != "v Circle; v Square" {
				t.Errorf("variables of the clauses: %s", got)
			}
		}
	}
	assert := find(t, tree, syntax.NodeTypeAssert, "s.(Square)")
	if info.Aux[assert] != 1 || T.String(info.TypeOf[assert]) != "Square?" {
		t.Errorf("assertion: member %d, type %s", info.Aux[assert], T.String(info.TypeOf[assert]))
	}
	if got := T.String(info.TypeOf[find(t, tree, syntax.NodeIndex, `table["a"]`)]); got != "int?" {
		t.Errorf("a map read has the type %s", got)
	}
	if info.Aux[find(t, tree, syntax.NodeBinary, "m != none")] != 1 {
		t.Errorf("the comparison with none is not marked")
	}
	if got := T.Under(info.TypeOf[find(t, tree, syntax.NodeCall, `lookup("d")`)]); got != types.KindResult {
		t.Errorf("the call of a failing function has kind %d", got)
	}
}
