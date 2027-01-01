package check

import (
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

// ifaceHead declares what the cases about interfaces share. Line 1 of the text that
// follows it is line 46 of the program.
const ifaceHead = `package main

type Shape interface {
	Area() float64
}
type Named interface {
	Name() string
}
type Other interface {
	Area() int
}
type Circle struct{ r float64 }

func (c Circle) Area() float64 { return 3 * c.r * c.r }
func (c Circle) Name() string  { return "circle" }

type Square struct{ side float64 }

func (s Square) Area() float64 { return s.side * s.side }

type Label struct{ text string }
type Counter struct{ n int }

func (c inout Counter) Area() float64 {
	c.n++
	return 0
}

type Failed struct{ why string }

func (f Failed) Error() string { return f.why }

type Number struct{ v int }
type Word struct{ s string }
type Token interface {
	Number | Word
}

func parse(s string) int ! Failed {
	if s == "" {
		return Failed{"empty"}
	}
	return len(s)
}

`

// iface puts declarations after the shared ones.
func iface(body string) string {
	return ifaceHead + strings.TrimLeft(body, "\n")
}

// ifaceMain puts statements in a main function after the shared declarations. Line 1
// of the text given is line 47 of the program.
func ifaceMain(body string) string {
	return ifaceHead + "func main() {\n" + strings.Trim(body, "\n") + "\n}\n"
}

func TestIfaceHeadLength(t *testing.T) {
	if lines := strings.Count(ifaceHead, "\n"); lines != 45 {
		t.Fatalf("the shared declarations are %d lines long; the positions in the cases assume 45", lines)
	}
}

func TestAcceptsInterfaces(t *testing.T) {
	cases := []struct {
		name string
		text string
	}{
		{"a value into an interface", ifaceMain("var s Shape = Circle{1}\ns = Square{2}\nprintln(s.Area())")},
		{"a sink method of an interface", iface("type Eater interface {\n\tsink Eat() int\n}\ntype Meal struct{ xs []int }\nfunc (m sink Meal) Eat() int { return len(m.xs) }\ntype Snack struct{ xs []int }\nfunc (s Snack) Eat() int { return len(s.xs) }\ntype Drink struct{ xs []int }\nfunc (d inout Drink) Eat() int { return len(d.xs) }\nfunc feed(e sink Eater) int { return e.Eat() }\nfunc main() {\n\tvar e Eater = Snack{}\n\tprintln(feed(Meal{}), feed(Drink{}), e.Eat())\n}")},
		{"a sink method of a union", iface("type Meal struct{ xs []int }\nfunc (m sink Meal) Eat() int { return len(m.xs) }\ntype Snack struct{ xs []int }\nfunc (s Snack) Eat() int { return len(s.xs) }\ntype Food interface {\n\tMeal | Snack\n\tsink Eat() int\n}\nfunc main() {\n\tvar f Food = Snack{}\n\tprintln(f.Eat())\n}")},
		{"an interface as a parameter and a result", iface("func pass(s sink Shape) Shape { return s }\nfunc main() { println(pass(Circle{1}).Area()) }")},
		{"an interface into a narrower one", iface("type Both interface {\n\tShape\n\tNamed\n}\nfunc main() {\n\tvar b Both = Circle{1}\n\tvar s Shape = b\n\tvar n Named = b\n\tprintln(s.Area(), n.Name())\n}")},
		{"an interface literal", ifaceMain("var s interface{ Area() float64 } = Circle{1}\nvar t Shape = s\nprintln(t.Area())")},
		{"an alias of an interface", iface("type S = Shape\nfunc main() {\n\tvar s S = Circle{1}\n\tprintln(s.Area())\n}")},
		{"a named type whose underlying type is an interface", iface("type S Shape\nfunc main() {\n\tvar s S = Circle{1}\n\tvar t Shape = s\n\tprintln(s.Area(), t.Area())\n}")},
		{"panic with an error", ifaceMain("var e error = Failed{\"x\"}\npanic(e)")},
		{"panic with a value of any type", ifaceMain("n := 1\nif n == 1 {\n\tpanic(Circle{1})\n}\nif n == 2 {\n\tpanic([]int{n})\n}\npanic(2.5)")},
		{"any takes every value", ifaceMain("var a any = 1\na = \"x\"\na = Circle{1}\na = []int{1}\na = map[string]int{}\nvar o int? = none\na = o\n_ = a")},
		{"a constant into any is of its default type", ifaceMain("var a any = 1\nif n := a.(int) {\n\tprintln(n)\n}\nvar f any = 1.5\nif x := f.(float64) {\n\tprintln(x)\n}")},
		{"error and its method", ifaceMain("var e error = Failed{\"x\"}\nprintln(e.Error())")},
		{"an error of a concrete type as error", iface("func f(s string) int ! error {\n\tif s == \"\" {\n\t\treturn Failed{\"empty\"}\n\t}\n\treturn 1\n}\nfunc main() { _ = f(\"a\") }")},
		{"or return widens to error", iface("func f(s string) int ! error {\n\tn := parse(s) or return\n\treturn n + 1\n}\nfunc main() { _ = f(\"a\") }")},
		{"or return of error into error", iface("func f(s string) int ! error {\n\treturn 1\n}\nfunc g(s string) ! error {\n\tf(s) or return\n\treturn\n}\nfunc main() { _ = g(\"a\") }")},
		{"err in an or block is the interface", iface("func f(s string) int ! error {\n\treturn 1\n}\nfunc main() {\n\tn := f(\"a\") or {\n\t\tprintln(err.Error())\n\t\treturn\n\t}\n\tprintln(n)\n}")},
		{"main that fails with error", iface("func main() ! error {\n\tn := parse(\"a\") or return\n\tprintln(n)\n\treturn Failed{\"end\"}\n}")},
		{"main that fails and ends", iface("func main() ! error {\n\tparse(\"a\") or return\n}")},
		{"assertion to a concrete type", ifaceMain("var s Shape = Circle{1}\nc := s.(Circle) or return\nprintln(c.r)")},
		{"assertion to an interface", ifaceMain("var s Shape = Circle{1}\nn := s.(Named) or return\nprintln(n.Name())")},
		{"assertion from any to a union", ifaceMain("var t Token = Number{1}\nvar a any = t\nif n := a.(Number) {\n\tprintln(n.v)\n}\nif u := a.(Token) {\n\t_ = u\n}")},
		{"assertion from a union to an interface", iface("func (n Number) Name() string { return \"n\" }\nfunc main() {\n\tvar t Token = Number{1}\n\tif n := t.(Named) {\n\t\tprintln(n.Name())\n\t}\n}")},
		{"type switch on an interface", ifaceMain("var s Shape = Circle{1}\nswitch v := s.(type) {\ncase Circle:\n\tprintln(v.r)\ncase Square:\n\tprintln(v.side)\ncase Named:\n\tprintln(v.Name())\n}")},
		{"type switch on any", ifaceMain("var a any = 1\nswitch v := a.(type) {\ncase int:\n\tprintln(v + 1)\ncase string, bool:\n\t_ = v\ncase error:\n\tprintln(v.Error())\ncase Shape:\n\tprintln(v.Area())\ncase Token:\n\t_ = v\ncase int?:\n\t_ = v\ndefault:\n\t_ = v\n}")},
		{"type switch on a union with an interface case", iface("func (n Number) Name() string { return \"n\" }\nfunc (w Word) Name() string { return w.s }\nfunc main() {\n\tvar t Token = Number{1}\n\tswitch v := t.(type) {\n\tcase Named:\n\t\tprintln(v.Name())\n\t}\n}")},
		{"type switch where an interface covers one member", iface("func (n Number) Name() string { return \"n\" }\nfunc main() {\n\tvar t Token = Number{1}\n\tswitch t.(type) {\n\tcase Named:\n\tcase Word:\n\t}\n}")},
		{"union that lists a method", iface("type Tok interface {\n\tNumber | Word\n\tText() string\n}\nfunc (n Number) Text() string { return \"n\" }\nfunc (w Word) Text() string { return w.s }\nfunc main() {\n\tvar t Tok = Word{\"w\"}\n\tprintln(t.Text())\n}")},
		{"union with a method into an interface", iface("type Texter interface{ Text() string }\ntype Tok interface {\n\tNumber | Word\n\tTexter\n}\nfunc (n Number) Text() string { return \"n\" }\nfunc (w Word) Text() string { return w.s }\nfunc main() {\n\tvar t Tok = Word{\"w\"}\n\tvar x Texter = t\n\tvar a any = t\n\tprintln(x.Text())\n\t_ = a\n}")},
		{"embedded union gives its members", iface("type Tok interface {\n\tToken\n}\nfunc main() {\n\tvar t Tok = Number{1}\n\tswitch t.(type) {\n\tcase Number:\n\tcase Word:\n\t}\n}")},
		{"interfaces compared", ifaceMain("var a Shape = Circle{1}\nvar b Shape = Square{1}\nprintln(a == b, a != b, a == Circle{1}, Circle{1} == a)")},
		{"any compared with constants", ifaceMain("var a any = 1\nprintln(a == 1, a == \"x\", 2.5 == a)")},
		{"switch on an interface value", ifaceMain("var a any = 1\nswitch a {\ncase 1:\ncase \"one\":\ncase Circle{1}:\n}")},
		{"interface as a map key", ifaceMain("m := map[any]int{1: 1, \"a\": 2}\nm[Circle{1}] = 3\nprintln(len(m))")},
		{"interface values in a slice and a struct", iface("type Scene struct {\n\tshapes []Shape\n\tmain   Shape\n\tnote   error?\n}\nfunc main() {\n\ts := Scene{[]Shape{Circle{1}, Square{2}}, Circle{3}, none}\n\tfor i := range s.shapes {\n\t\tprintln(s.shapes[i].Area())\n\t}\n\ts.note = Failed{\"x\"}\n\ts.main = Square{4}\n}")},
		{"methods promoted from an embedded field", iface("type Tagged struct {\n\tCircle\n\ttag string\n}\nfunc main() {\n\tvar s Shape = Tagged{Circle{1}, \"t\"}\n\tvar n Named = Tagged{Circle{1}, \"t\"}\n\tprintln(s.Area(), n.Name())\n}")},
		{"method that returns the interface itself", iface("type Node interface {\n\tNext() Node?\n\tAll() []Node\n}\ntype End struct{}\nfunc (e End) Next() Node? { return none }\nfunc (e End) All() []Node { return []Node{} }\nfunc main() {\n\tvar n Node = End{}\n\tif m := n.Next() {\n\t\t_ = m\n\t}\n\tprintln(len(n.All()))\n}")},
		{"method with a result that can fail", iface("type Loader interface {\n\tLoad(key string) (int, string) ! error\n\tCount(keys ...string) int\n}\ntype Mem struct{}\nfunc (m Mem) Load(key string) (int, string) ! error { return 1, key }\nfunc (m Mem) Count(keys ...string) int { return len(keys) }\nfunc use(l Loader) int ! error {\n\tn, s := l.Load(\"a\") or return\n\treturn n + len(s) + l.Count(\"a\", \"b\")\n}\nfunc main() { _ = use(Mem{}) }")},
		{"conversions to an interface", ifaceMain("a := any(1)\ne := error(Failed{\"x\"})\ns := Shape(Circle{1})\nn := Named(Circle{1})\n_, _, _, _ = a, e, s, n")},
		{"value that fits both sides, said with a conversion", iface("type Both struct{}\nfunc (b Both) Name() string { return \"\" }\nfunc (b Both) Error() string { return \"\" }\nfunc f(b Both, bad bool) Named ! error {\n\tif bad {\n\t\treturn error(b)\n\t}\n\treturn Named(b)\n}\nfunc main() { _ = f(Both{}, true) }")},
		{"a local interface type", ifaceMain("type local interface{ Area() float64 }\nvar l local = Circle{1}\nvar s Shape = l\nprintln(s.Area())")},
		{"an interface that is asked for twice by embedding", iface("type A interface {\n\tShape\n}\ntype B interface {\n\tShape\n}\ntype C interface {\n\tA\n\tB\n}\nfunc main() {\n\tvar c C = Circle{1}\n\tprintln(c.Area())\n}")},
		{"package variables of interface types", iface("var first Shape = Circle{1}\nvar every = []any{1, \"a\", Circle{2}}\nvar problem error = Failed{\"p\"}\nfunc main() { println(first.Area(), len(every), problem.Error()) }")},
		{"an interface that lists an inout method", iface("type Grower interface {\n\tinout Area() float64\n}\nfunc main() {\n\tvar g Grower = Counter{1}\n\tprintln(g.Area())\n\tg = Circle{1}\n}")},
		{"a value lent for writing under an interface", iface("type Grower interface {\n\tinout Area() float64\n}\nfunc grow(g inout Grower) float64 { return g.Area() }\nfunc again(g inout Grower) float64 { return grow(&g) }\nfunc main() {\n\tc := Counter{1}\n\tvar g Grower = Counter{2}\n\tprintln(grow(&c), again(&c), grow(&g))\n}")},
		{"an inout method through a borrow seen as an interface", iface("type Grower interface {\n\tinout Area() float64\n}\nfunc main() {\n\tvar a any = Counter{1}\n\tswitch v := &a.(type) {\n\tcase Grower:\n\t\tprintln(v.Area())\n\t}\n\tif g := &a.(Grower) {\n\t\tprintln(g.Area())\n\t}\n}")},
		{"an interface that only reads into one that lists inout", iface("type Grower interface {\n\tinout Area() float64\n}\nfunc main() {\n\tvar s Shape = Circle{1}\n\tvar g Grower = s\n\tprintln(g.Area())\n}")},
		{"a variable set through a method that an interface may call", iface("type T struct{}\nfunc (t T) Name() string { return label.Name() }\nfunc first(n Named) string { return n.Name() }\nvar title = first(Circle{1})\nvar label Named = T{}\nfunc main() { println(title) }")},
	}
	for _, c := range cases {
		tree, _, diags := checkText(t, c.text)
		if len(diags) != 0 {
			t.Errorf("%s: %s (%s)", c.name, summary(tree, diags), diags[0].Message)
		}
	}
}

func TestRejectsInterfaces(t *testing.T) {
	cases := []struct {
		name string
		text string
		want string
	}{
		{"a type without the method", ifaceMain("var s Shape = Label{\"x\"}\n_ = s"), "E0606@47:15"},
		{"a method under another spelling", iface("type T struct{}\nfunc (t T) area() float64 { return 0 }\nfunc main() {\n\tvar s Shape = T{}\n\t_ = s\n}"), "E0606@49:16"},
		{"a method with another signature", iface("type T struct{}\nfunc (t T) Area() int { return 0 }\nfunc main() {\n\tvar s Shape = T{}\n\t_ = s\n}"), "E0606@49:16"},
		{"a field where a method is asked for", iface("type T struct{ Area float64 }\nfunc main() {\n\tvar s Shape = T{1}\n\t_ = s\n}"), "E0606@48:16"},
		{"a method with an inout receiver", ifaceMain("var s Shape = Counter{1}\n_ = s"), "E0606@47:15"},
		{"a constant that does not implement", ifaceMain("var s Shape = 3\n_ = s"), "E0606@47:15"},
		{"an argument that does not implement", iface("func draw(s Shape) {}\nfunc main() { draw(Label{\"x\"}) }"), "E0606@47:20"},
		{"a result that does not implement", iface("func make() Shape { return Label{\"x\"} }\nfunc main() { _ = make() }"), "E0606@46:28"},
		{"one of several results that does not implement", iface("func two() (int, Label) { return 1, Label{\"x\"} }\nfunc main() {\n\tvar s Shape = Circle{1}\n\tn := 0\n\tn, s = two()\n\t_, _ = n, s\n}"), "E0606@50:9"},
		{"an interface that asks for less", iface("func main() {\n\tvar n Named = Circle{1}\n\tvar s Shape = n\n\t_ = s\n}"), "E0606@48:16"},
		{"an optional into an interface", ifaceMain("var o Circle? = Circle{1}\nvar s Shape = o\n_ = s"), "E0502@48:15 fix= or return"},
		{"none into any", ifaceMain("var a any = none\n_ = a"), "E0501@47:13"},

		{"a method listed twice", iface("type T interface {\n\tClose()\n\tClose()\n}\nfunc main() {}"), "E0607@48:2 fix="},
		{"a method with two signatures through embedding", iface("type T interface {\n\tShape\n\tArea() int\n}\nfunc main() {}"), "E0607@48:2"},
		{"two embedded interfaces that disagree", iface("type T interface {\n\tShape\n\tOther\n}\nfunc main() {}"), "E0607@48:2"},
		{"a method without a name", iface("type T interface {\n\t_()\n}\nfunc main() {}"), "E0607@47:2"},
		{"an interface that embeds itself", iface("type T interface {\n\tT\n\tM()\n}\nfunc main() {}"), "E0607@47:2"},
		{"two interfaces that embed each other", iface("type A interface {\n\tB\n}\ntype B interface {\n\tA\n}\nfunc main() {}"), "E0607@50:2"},
		{"a member without the method of its union", iface("type Tok interface {\n\tNumber | Word\n\tText() string\n}\nfunc (n Number) Text() string { return \"n\" }\nfunc main() {}"), "E0606@47:11"},
		{"a method declared on an interface", iface("func (s Shape) Double() float64 { return 2 }\nfunc main() {}"), "E0222@46:9"},
		{"a method declared on a union", iface("func (t Token) Text() string { return \"\" }\nfunc main() {}"), "E0222@46:9"},
		{"a struct that embeds an interface, and its method with another signature", iface("type T struct {\n\tShape\n\tn int\n}\ntype Sized interface { Area() int }\nfunc f(t sink T) Sized { return t }\nfunc main() {}"), "E0606@51:33"},
		{"any or error", iface("func f() any ! error { return 1 }\nfunc main() { _ = f() }"), "E0509@46:10"},
		{"any or error in a method of an interface", iface("type T interface {\n\tGet() any ! error\n}\nfunc main() {}"), "E0509@47:8"},
		{"an interface and one that embeds it", iface("type Fancy interface {\n\terror\n\tCode() int\n}\nfunc f() Fancy ! error { panic(\"no\") }\nfunc main() { _ = f() }"), "E0509@50:10"},
		{"a value that fits both sides", iface("type Both struct{}\nfunc (b Both) Name() string { return \"\" }\nfunc (b Both) Error() string { return \"\" }\nfunc f(b Both) Named ! error { return b }\nfunc main() { _ = f(Both{}) }"), "E0510@49:39 fix=Named(b) fix=error(b)"},
		{"or return of an error that is no error", iface("type Plain struct{}\nfunc g() int ! Plain { return 1 }\nfunc f() int ! error {\n\tn := g() or return\n\treturn n\n}\nfunc main() { _ = f() }"), "E0506@49:11"},

		{"assertion to a type that does not implement", ifaceMain("var s Shape = Circle{1}\n_ = s.(Label)"), "E0608@48:8"},
		{"assertion to an interface that disagrees", ifaceMain("var s Shape = Circle{1}\n_ = s.(Other)"), "E0608@48:8"},
		{"assertion from a union to an interface no member implements", ifaceMain("var t Token = Number{1}\n_ = t.(Shape)"), "E0608@48:8"},
		{"assertion from an interface to a union no member implements", ifaceMain("var s Shape = Circle{1}\n_ = s.(Token)"), "E0608@48:8"},
		{"case of a type that does not implement", ifaceMain("var s Shape = Circle{1}\nswitch s.(type) {\ncase Circle:\ncase Label:\n}"), "E0608@50:6"},
		{"case of a basic type on an interface with methods", ifaceMain("var s Shape = Circle{1}\nswitch s.(type) {\ncase int:\n}"), "E0608@49:6"},
		{"type twice in a type switch on any", ifaceMain("var a any = 1\nswitch a.(type) {\ncase int:\ncase string, int:\n}"), "E0416@50:14"},
		{"union switch not covered by an interface case", iface("func (n Number) Name() string { return \"n\" }\nfunc main() {\n\tvar t Token = Number{1}\n\tswitch t.(type) {\n\tcase Named:\n\t}\n}"), "E0602@49:9 fix=\tcase Word:\n"},

		{"type switch on an interface that should return", iface("func f(a any) int {\n\tswitch v := a.(type) {\n\tcase int:\n\t\treturn v\n\t}\n}\nfunc main() { _ = f(1) }"), "E0412@51:1"},

		{"a method the interface does not ask for", ifaceMain("var s Shape = Circle{1}\nprintln(s.Aera())"), "E0219@48:11 fix=Area"},
		{"a method on any", ifaceMain("var a any = 1\na.Foo()"), "E0219@48:3"},
		{"a field read through an interface", ifaceMain("var s Shape = Circle{1}\nprintln(s.r)"), "E0219@48:11"},
		{"a method every member has but the union does not list", iface("func (n Number) Text() string { return \"n\" }\nfunc (w Word) Text() string { return w.s }\nfunc main() {\n\tvar t Token = Number{1}\n\tprintln(t.Text())\n}"), "E0219@50:12"},
		{"too many arguments for a method of an interface", ifaceMain("var s Shape = Circle{1}\nprintln(s.Area(1))"), "E0206@48:16"},
		{"an argument for Error", ifaceMain("var e error = Failed{\"x\"}\nprintln(e.Error(1))"), "E0206@48:17 fix="},
		{"a method of an interface that is not called", ifaceMain("var s Shape = Circle{1}\ns.Area"), "E0205@48:1 fix=s.Area()"},

		{"an error printed", ifaceMain("var e error = Failed{\"x\"}\nprintln(e)"), "E0422@48:9 fix=e.Error()"},
		{"a value with an Error method printed", ifaceMain("println(Failed{\"x\"})"), "E0422@47:9 fix=(Failed{\"x\"}).Error()"},
		{"any printed", ifaceMain("var a any = 1\nprintln(a)"), "E0422@48:9"},
		{"conversion from an interface to a type", ifaceMain("var a any = 1\nn := int(a)\n_ = n"), "E0408@48:6"},
		{"interface compared with a slice", ifaceMain("var a any = 1\ns := []int{1}\nprintln(a == s)"), "E0425@49:11"},
		{"interface compared with a type that does not implement", ifaceMain("var s Shape = Circle{1}\nprintln(s == Label{\"x\"})"), "E0401@48:11"},
		{"interface compared with none", ifaceMain("var s Shape = Circle{1}\nprintln(s == none)"), "E0503@48:14"},
		{"range over interface values", ifaceMain("shapes := []Shape{Circle{1}}\nfor _, s := range shapes {\n\tprintln(s.Area())\n}"), ""},
		{"range over lent interface values", iface("func f(shapes []Shape) {\n\tfor _, s := range shapes {\n\t\tprintln(s.Area())\n\t}\n}\nfunc main() { f([]Shape{Circle{1}}) }"), "E0431@47:9 fix=&"},
		{"an interface parameter assigned", iface("func f(s Shape) {\n\ts = Circle{2}\n}\nfunc main() { f(Circle{1}) }"), "E0410@47:2"},

		{"main that fails with its own error type", iface("func main() ! Failed {\n\treturn Failed{\"x\"}\n}"), "E0217@46:15 fix=error"},
		{"main that fails with a type that is no error", iface("func main() ! Label {\n\treturn\n}"), "E0217@46:15"},
		{"init that fails with error", iface("func init() ! error { return }\nfunc main() {}"), "E0217@46:15"},
		{"main that fails with a value", iface("func main() int ! error { return 1 }"), "E0217@46:10"},

		{"an inout method of an interface on a read only parameter", iface("type Grower interface {\n\tinout Area() float64\n}\nfunc peek(g Grower) float64 { return g.Area() }\nfunc main() { println(peek(Counter{1})) }"), "E0410@49:38"},
		{"an interface that lists inout into one that only reads", iface("type Grower interface {\n\tinout Area() float64\n}\nfunc main() {\n\tvar g Grower = Counter{1}\n\tvar s Shape = g\n\t_ = s\n}"), "E0606@51:16"},
		{"a sink method of an interface on a read only parameter", iface("type Eater interface {\n\tsink Eat()\n}\nfunc feed(e Eater) { e.Eat() }\nfunc main() {}"), "E0410@49:22"},
		{"a sink method of an interface as a value that may be called again", iface("type Eater interface {\n\tsink Eat()\n}\nfunc feed(e sink Eater) {\n\tvar f func() = e.Eat\n\tf()\n}\nfunc main() {}"), "E0701@50:17"},
		{"a sink method of an interface on an element", iface("type Eater interface {\n\tsink Eat()\n}\nfunc feed(es sink []Eater) { es[0].Eat() }\nfunc main() {}"), "E0701@49:30"},
		{"an interface that lists sink into one that only reads", iface("type Eater interface {\n\tsink Area() float64\n}\nfunc main() {\n\tvar e Eater = Counter{1}\n\tvar s Shape = e\n\t_ = s\n}"), "E0606@51:16"},
		{"a sink receiver into an interface that only reads", iface("type Gone struct{ xs []int }\nfunc (g sink Gone) Area() float64 { return 0 }\nfunc main() {\n\tvar s Shape = Gone{}\n\t_ = s\n}"), "E0606@49:16"},
		{"an interface parameter given another value", iface("type Grower interface {\n\tinout Area() float64\n}\nfunc reset(g inout Grower) { g = Circle{1} }\nfunc main() {\n\tc := Counter{1}\n\treset(&c)\n}"), "E0806@49:30"},
		{"an interface parameter given another value through a borrow", iface("type Grower interface {\n\tinout Area() float64\n}\nfunc reset(g inout Grower) {\n\tb := &g\n\tb = Circle{1}\n}\nfunc main() {\n\tc := Counter{1}\n\treset(&c)\n}"), "E0806@51:2"},
		{"a borrow seen as an interface given another value", iface("type Grower interface {\n\tinout Area() float64\n}\nfunc main() {\n\tvar a any = Counter{1}\n\tif g := &a.(Grower) {\n\t\tg = Circle{1}\n\t}\n}"), "E0806@52:3"},
		{"a borrow seen as a union the value is no member of", iface("func main() {\n\tvar a any = Number{1}\n\tswitch v := &a.(type) {\n\tcase Token:\n\t\t_ = v\n\t}\n}"), "E0803@49:7"},

		{"a variable that a method reached through an interface needs", iface("type T struct{}\nfunc (t T) Name() string { return title }\nfunc first(n Named) string { return n.Name() }\nvar title = first(T{})\nfunc main() { println(title) }"), "E0216@49:5"},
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

// TestInterfaceInfo checks what the checker records about interfaces for the passes
// that follow.
func TestInterfaceInfo(t *testing.T) {
	tree, info, diags := checkText(t, iface(`
type Tok interface {
	Number | Word
	Text() string
}
func (n Number) Text() string { return "n" }
func (w Word) Text() string { return w.s }
func load(s string) Shape ! error {
	if s == "" {
		return Failed{"none"}
	}
	return Circle{1}
}
func widen(s string) int ! error {
	n := parse(s) or return
	return n
}
func main() {
	var s Shape = Circle{1}
	var a any = s
	var t Tok = Word{"w"}
	a = t
	println(s.Area(), t.Text())
	c := a.(Circle) or return
	u := a.(Tok) or return
	w := t.(Word) or return
	_, _, _ = c, u, w
}`))
	if len(diags) != 0 {
		t.Fatalf("unexpected diagnostic: %s", diags[0].Message)
	}
	T := &info.Types
	if T.String(info.Any) != "any" || T.String(info.Error) != "error" || T.NumIMethods(info.Error) != 1 {
		t.Errorf("the predeclared interfaces are %q and %q", T.String(info.Any), T.String(info.Error))
	}

	// Every implicit conversion is recorded as a chain of steps.
	chain := func(node int32) string {
		parts := []string{}
		for at := info.Conv[node]; at != 0; at = info.Convs[at].Next {
			step := info.Convs[at]
			kind := map[ConvKind]string{ConvNone: "none", ConvSome: "some", ConvValue: "value", ConvError: "error", ConvMember: "member", ConvInterface: "interface"}[step.Kind]
			parts = append(parts, kind+" "+T.String(step.To))
		}
		return strings.Join(parts, ", ")
	}
	steps := []struct {
		kind syntax.NodeKind
		text string
		want string
	}{
		{syntax.NodeCompositeLit, `Failed{"none"}`, "interface error, error Shape ! error"},
		{syntax.NodeCompositeLit, `Circle{1}`, "interface Shape, value Shape ! error"},
		{syntax.NodeCompositeLit, `Word{"w"}`, "member Tok"},
	}
	for _, s := range steps {
		if got := chain(find(t, tree, s.kind, s.text)); got != s.want {
			t.Errorf("conversions of `%s`: got %q, want %q", s.text, got, s.want)
		}
	}
	// `a = t` stores a union in an interface, and `var a any = s` an interface in one.
	for i := range tree.Nodes {
		n := tree.Nodes[i]
		if n.Kind != syntax.NodeIdent || info.Conv[i] == 0 {
			continue
		}
		if got := chain(int32(i)); got != "interface any" && got != "value int ! error" {
			t.Errorf("conversions of the name `%s`: %q", tree.Text(int32(i)), got)
		}
	}
	// `parse(s) or return` passes a `Failed` on as an `error`: the step is on the handler.
	or := find(t, tree, syntax.NodeOr, "parse(s) or return")
	if got := chain(tree.Node(or).C); got != "interface error" {
		t.Errorf("conversion of the error that `or return` passes on: %q", got)
	}

	// A method called through an interface, and one called on a union.
	for _, text := range []string{"s.Area()", "t.Text()"} {
		call := find(t, tree, syntax.NodeCall, text)
		target := info.Calls[call]
		if target.Kind != CallInterface || !info.Funcs[target.Func].Abstract {
			t.Errorf("`%s`: the call is of kind %d", text, target.Kind)
			continue
		}
		sel := info.Selections[info.Sel[tree.Node(call).A]]
		if sel.Kind != types.InterfaceSel || sel.Index != 0 || sel.Asked.Name != info.Funcs[target.Func].Name {
			t.Errorf("`%s`: the selection is %+v", text, sel)
		}
	}
	// The methods that interfaces ask for stand after the functions of the file.
	abstract := false
	for _, f := range info.Funcs {
		if f.Abstract {
			abstract = true
		} else if abstract {
			t.Errorf("the function `%s` stands after a method that an interface asks for", f.Name)
		}
	}

	// A type assertion on a union records the member it asks for.
	if got := info.Aux[find(t, tree, syntax.NodeTypeAssert, "t.(Word)")]; got != 1 {
		t.Errorf("`t.(Word)`: the member is recorded as %d", got)
	}
	if got := T.String(info.TypeOf[find(t, tree, syntax.NodeTypeAssert, "a.(Tok)")]); got != "Tok?" {
		t.Errorf("`a.(Tok)` is of type %q", got)
	}
}

// TestInitializationThroughInterfaces checks that a variable is initialized before a
// call through an interface that may reach a method that reads it.
func TestInitializationThroughInterfaces(t *testing.T) {
	tree, info, diags := checkText(t, iface(`
type T struct{}
func (t T) Name() string { return prefix + label.Name() }
func first(n Named) string { return n.Name() }
var title = first(Circle{1})
var label Named = T{}
var prefix = "p"
var unrelated = 1
func main() { println(title, unrelated) }`))
	if len(diags) != 0 {
		t.Fatalf("unexpected diagnostic: %s", diags[0].Message)
	}
	order := []string{}
	for _, g := range info.Globals {
		order = append(order, tree.Name(tree.ListAt(tree.Node(g.Spec).A, int(max(g.Index, 0)))))
	}
	if got, want := strings.Join(order, " "), "label prefix title unrelated"; got != want {
		t.Errorf("order of initialization: got %q, want %q", got, want)
	}
}
