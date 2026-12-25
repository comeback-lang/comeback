package check

import (
	"fmt"
	"strings"
	"testing"
)

// What a declaration takes from an instance is not known where it is read as a rule: a type
// argument may be declared later, and what a function type says of its parameters rests on
// what other types hold. Every program here is checked with its declarations in every order.
func TestInstancesInEveryOrder(t *testing.T) {
	inEveryOrder(t, []declared{
		// An interface takes the methods and the terms of an instance.
		{"an interface embeds an instance", []string{"type Both interface { Seq[Item]; Close() }", "type Seq[T any] interface { Next() T }", "type Item struct { n int }", "func use(b Both) int { return b.Next().n }"}, ""},
		{"the same through another one", []string{"type All interface { Both[Item]; Open() }", "type Both[T any] interface { Seq[T]; Close() }", "type Seq[T any] interface { Next() T }", "type Item struct { n int }", "func use(b All) int { return b.Next().n }"}, ""},
		{"an interface embeds a list of types", []string{"type Num interface { Of[Item]; Get() int }", "type Of[T any] interface { ~[]T | ~map[string]T }", "type Item struct { n int }", "func use[F Num](x F) int { return x.Get() + len(x) }"}, ""},
		{"an interface embeds an instance over a function type", []string{"type Step mutating func()", "type Tock mutating func()", "type Num int", "type Pair[T, U any] T?", "type Each[T Pair[Step, Num] | Pair[Step, Tock]] interface { Do(f func(_ T)) }", "type Both interface { Each[Pair[Step, Tock]]; Close() }"}, ""},
		{"an interface asks for a method twice", []string{"type Both interface { Seq[Item]; Seq[Tock] }", "type Seq[T any] interface { Next() T }", "type Item struct { n int }", "type Tock mutating func()"}, "E0607"},
		{"an instance is a member of a union", []string{"type Both interface { Seq[Item] | Item }", "type Seq[T any] interface { Next() T }", "type Item struct { n int }"}, "E0603"},

		// A constraint is an instance.
		{"a constraint with methods", []string{"type Box[T Cmp[Node]] struct { v T }", "type Cmp[T any] interface { Less(x T) bool }", "type Node struct { n int }", "func (b Box[T]) F(n Node) bool { return b.v.Less(n) }"}, ""},
		{"a constraint that lists types", []string{"type Uses struct { u *Many[[]Num]? }", "type Num int", "type Of[T any] interface { ~[]T | ~map[string]T }", "type Many[F Of[Num]] struct { f F }"}, ""},
		{"a constraint that lists function types", []string{"type Uses struct { u *Calls[func(Num)]? }", "type Num int", "type Fn[T any] interface { ~func(T) | ~mutating func(T) }", "type Calls[F Fn[Num]] struct { f F }"}, ""},
		{"a constraint that asks about itself", []string{"type Tick[T any] func(T)", "type Self[F Tick[F] | mutating func(F)] struct { f func(_ F) }", "type Num int", "type Uses struct { s func(Self[Tick[Num]]) }"}, "E1403"},
		{"a constraint that asks about itself, given on", []string{"type Tick[T any] mutating func(T)", "type Self[F Tick[F] | mutating func(F)] struct { f func(_ F) }", "type Box[T any] struct { f func(_ T) }", "func use[F Tick[F] | mutating func(F)](x Self[F], y Box[F], z Box[Late]) {}", "type Late mutating func()"}, ""},

		// What a list of type parameters names is not held in place by the type that leads to
		// the list. A type that holds itself on another way as well is still refused.
		{"a list that leads back to the type", []string{"type H struct { h *Hook[Late]? }", "type Hook[T Late | Slot[Num]] mutating func(_ inout T)", "type Slot[T any] H?", "type Num int", "type Late mutating func(int)"}, ""},
		{"a list that leads back through an instance", []string{"type A struct { x *P[int]? }", "type P[T B[int] | int] struct { t T }", "type B[T any] struct { a A; c C[T] }", "type C[T any] struct { b *P[B[int]]?; a A }"}, ""},
		{"one that holds itself beside that", []string{"type A struct { x *P[int]?; b B[int] }", "type P[T B[int] | int] struct { t T }", "type B[T any] struct { a A; t T }"}, "E0215"},

		// A type that is declared over an instance which waits for that type has no shape.
		{"one over an instance that waits for it", []string{"type O Hook[Slot[Num]]", "type Hook[T any] func(_ inout T)", "type Slot[T any] O?", "type Num int"}, "E0215"},
		{"the same with a list that leads back", []string{"type O Hook[Slot[Num]]", "type Hook[T Late | Slot[Num]] mutating func(_ inout T)", "type Slot[T any] O?", "type Num int", "type Late mutating func(int)"}, "E0215"},

		{"one over an instance that waits for an instance of it", []string{"type O[T any] Hook[O[int]]", "type Hook[T any] struct { n int; kids []T }", "func (o O[T]) Len() int { return o.n }", "func use(x O[string]) int { return x.n }"}, "E0215"},
		{"one that waits for its own instance through others", []string{"type A[T any] B[[]T]", "type B[T any] C[A[int], T]", "type C[T, U any] struct { k []T; u []U }", "func same(x sink A[string]) A[string] { return x }"}, "E0215"},
		{"the same through function types", []string{"type A[T any] B[mutating func(_ T)]", "type B[T any] C[A[mutating func() int], int]", "type C[T, U any] struct { p *T?; f func(_ T, _ U) }", "type Has[T any] interface { Do(x A[T]) }", "func use(x sink A[int]) A[int] { return x }"}, "E0215"},

		// A type that holds itself through an instance is refused, whatever asks about it
		// before that is known.
		{"one listed by an interface", []string{"type Ring Box[Ring]?", "type Box[T any] (T)?", "type Many interface { ~int | Ring }"}, "E0215"},
		{"one listed beside a method set", []string{"type Ring Box[Ring]?", "type Box[T any] struct { v T }", "type Many interface { ~int | Ring; copyable }", "func use[T Many](x T) {}"}, "E0215"},
		{"one in a list of type parameters", []string{"type Ring struct { b Box[Ring] }", "type Box[T any] struct { v T }", "type Has[T Ring | int] struct { f func(_ T) }", "type Uses struct { h *Has[int]? }"}, "E0215"},
		{"one in an error union", []string{"type Ring struct { b Box[Ring] }", "type Box[T any] struct { v T }", "type Some interface { error; Ring | *Ring }"}, "E0215"},
		{"one that a function type asks about", []string{"type Ring Box[Ring]?", "type Box[T any] struct { v T; f func(_ inout T) }", "type Calls struct { f func(Ring) (Ring, error) }"}, "E0215"},

		// What an alias stands for is held in place, and what the list of an alias asks for is not.
		{"an alias whose list names the type that holds it", []string{"type Item struct { next Maybe[int] }", "type Maybe[T Plain[T]] = (T)?", "type Plain[T any] interface { int | Item | Maybe[Item] }", "func use(x Item) int { return x.next or { 0 } }"}, ""},

		// A list and an interface that lead to each other. What is known of one may be more
		// after a reading that ends in as many drafts as before.
		{"a list that names an interface that names it", []string{"type Of[T Some | int] interface {}", "type Some interface { Of[Some] }"}, ""},
		{"the same through an alias", []string{"type Of[T Name | int] interface {}", "type Some interface { Of[Name] }", "type Name = Some"}, ""},
		{"the same through an alias with type parameters", []string{"type Of[T Name[int] | int] interface { ~int | ~string }", "type Some interface { Of[int]; ~int }", "type Name[T any] = Some", "func use[T Some](x T) { _ = x }"}, ""},

		// A type that is declared over an instance is of the kind that the instance is of.
		{"a method on one over an interface", []string{"type O Seq[Late]", "type Seq[T any] interface { Next() T }", "type Late mutating func()", "func (x O) M() {}"}, "E0222"},
		{"a method on one over a pointer", []string{"type O Ref[Late]", "type Ref[T any] *T", "type Late mutating func()", "func (x O) M() {}"}, "E0222"},
		{"a method on one over a constraint", []string{"type O Of[Late]", "type Of[T any] interface { ~[]T | ~map[string]T }", "type Late int", "func (x O) M() {}"}, "E0222"},
		{"a method on one over a struct", []string{"type O Box[Late]", "type Box[T any] struct { v T }", "type Late mutating func()", "func (x O) M() {}"}, ""},
		{"one with methods among the types of a list", []string{"type Some[T O | Late] struct { v *T? }", "type O Seq[Late]", "type Seq[T any] interface { Next() T }", "type Late mutating func()"}, "E1402"},
		{"one that is embedded", []string{"type Both interface { O; Close() }", "type O Seq[Late]", "type Seq[T any] interface { Next() T }", "type Late mutating func()", "func use(b Both) { b.Close(); b.Next()() }"}, ""},

		// Lists that lead to each other.
		{"a circle through three lists", []string{"type H struct { h *G1[int]? }", "type G1[T G0[int] | int] struct { x T }", "type G0[T any] struct { f func(G3[G1[G0[int]]]) }", "type G3[T G1[G0[int]] | int] T?", "func get(x sink G1[int]) int { return x.x }"}, ""},
		{"a list that names an instance of its own type", []string{"type Num[T Addable[T]] struct { v T }", "type Addable[T any] interface { int | Num[int] }", "func use(x Num[Num[int]]) int { return x.v.v }"}, ""},

		// What is wrong is said in every order, and only where it stands.
		{"a type argument in the list of a draft", []string{"type Log[T Table[Row, Row]] interface { Table[Row, map[string]Cell] }", "type Table[R any, C ~map[string]Cell] interface { Rows() []R }", "type Cell struct { s string }", "type Row struct { n int }"}, "E1403"},
		{"a key that holds a type that is declared later", []string{"type Index struct { m map[Box[Late]]int }", "type Box[T any] struct { v T }", "type Late []int"}, "E0425"},
		{"a constraint that names a refused type", []string{"type Num int", "type C1[T any, U any] interface { Num | ~int | ~mutating func(T) }", "type C2[T C1[Num, U], U any] interface { M() }", "type C3[T C2[T, []int]] interface { M() }"}, "E1402"},
		{"a type that is declared with a refused one", []string{"type Two interface { Seq[int]; Seq[string] }", "type Seq[T any] interface { Next() T }", "type Has[T Seq[Two]] struct { t T }", "func use(x Has[int]) {}"}, "E0607"},
		{"an alias that drops a refused type", []string{"type Two interface { Seq[int]; Seq[string] }", "type Seq[T any] interface { Next() T }", "type Rows[T any] = []int", "type Index struct { m map[Rows[Two]]int }"}, "E0607"},
	})
}

// Every message on one line of an interface is given, in every order.
func TestDraftsSayAllThatIsWrong(t *testing.T) {
	decls := []string{"type Two interface { Pair[int]; Pair[Late] }", "type Pair[T any] interface { One[T]; Get() []T }", "type One[T any] interface { Next() T }", "type Late mutating func()"}
	for _, order := range orders(len(decls)) {
		text := "package main\n"
		for _, i := range order {
			text += "\n" + decls[i] + "\n"
		}
		_, _, diags := checkText(t, text+"\nfunc main() {}\n")
		if len(diags) != 2 || diags[0].Code != "E0607" || diags[1].Code != "E0607" || diags[0].Message == diags[1].Message {
			t.Errorf("%d messages, want one for `Next` and one for `Get`, for\n%s", len(diags), text)
		}
	}
}

// madeAnew checks that every instance of a program is what its declaration makes of its type
// arguments now that all types are known: nothing that was found on the way there is left.
func madeAnew(t *testing.T, info Info, text string) {
	t.Helper()
	T := &info.Types
	for i := 0; i < T.NumInstances(); i++ {
		x := T.InstanceAt(i)
		origin := T.Origin(x)
		if !T.Final(x) {
			t.Errorf("an instance of `%s` is not final, in\n%s", T.String(origin), text)
			return
		}
		if made := T.Underlying(T.Subst(T.Underlying(origin), T.TypeParams(origin), T.TypeArgs(x))); made != T.Underlying(x) {
			t.Errorf("`%s` is `%s`, and its declaration makes `%s`, in\n%s", T.String(x), T.String(T.Underlying(x)), T.String(made), text)
			return
		}
	}
}

// farFrom returns a program in which what the last of many types says of its parameter rests on
// `Late`, through all that stand between them.
func farFrom(links int, late bool, grows bool) string {
	b, names := strings.Builder{}, []string{"M0"}
	if !late {
		b.WriteString("type Late int\n")
	}
	params, fields, own := "F0 A[Late] | M0", "\tf0 (func(_ inout F0))?\n", "F0"
	decls := "type A[T any] func(T)\ntype M0 func(Late)\ntype L1[F A[Late] | M0] func(_ inout F)\n"
	last, term := "L1[M0]", "A[Late] | M0"
	for i := 1; i < links; i++ {
		m := fmt.Sprintf("M%d", i)
		term = last + " | " + m
		decls += fmt.Sprintf("type %s func(_ inout M%d)\ntype L%d[F %s] func(_ inout F)\n", m, i-1, i+1, term)
		params += fmt.Sprintf(", F%d %s", i, term)
		fields += fmt.Sprintf("\tf%d (func(_ inout F%d))?\n", i, i)
		own += fmt.Sprintf(", F%d", i)
		names = append(names, m)
		last = fmt.Sprintf("L%d[%s]", i+1, m)
	}
	end := fmt.Sprintf("M%d", links-1)
	decls += "type LX[F " + term + "] []func(_ inout F)\n"
	all := strings.Join(names, ", ") + ", MX"
	b.WriteString("type All struct { z *Z[" + all + "]? }\n" + decls)
	b.WriteString("type MX []func(_ inout " + end + ")\n")
	b.WriteString("type Z[" + params + ", FX LX[" + end + "] | MX] struct {\n" + fields + "\tg func(_ inout FX)\n}\n")
	b.WriteString("func (z Z[" + own + ", FX]) Do(x inout FX) {\n\tz.g(&x)\n}\n")
	if grows {
		b.WriteString("func grow(s inout var MX) {\n\ts = append(s, func(f inout " + end + ") {})\n}\n")
	} else {
		b.WriteString("func grow(s inout MX) {\n\tprintln(len(s))\n}\n")
	}
	b.WriteString("func main() {\n\tz := Z[" + all + "]{g: grow}\n\tm := MX{func(f inout " + end + ") {}, func(f inout " + end + ") {}}\n\tz.Do(&m[0:1])\n}\n")
	if late {
		b.WriteString("type Late int\n")
	}
	return "package main\n\n" + b.String()
}

// How long the way is to what an instance rests on has no say either: a function that grows
// the window it is lent is refused behind any number of types, and one that reads it is
// accepted.
func TestInstanceRestsOnAFarDeclaration(t *testing.T) {
	for _, links := range []int{3, 70, 150} {
		for _, late := range []bool{false, true} {
			for _, grows := range []bool{false, true} {
				_, info, diags := checkText(t, farFrom(links, late, grows))
				codes, want := []string{}, ""
				for _, d := range diags {
					codes = append(codes, string(d.Code)+" "+d.Message)
				}
				if grows {
					want = "E0402"
				}
				if got := strings.Join(codes, "; "); !strings.HasPrefix(got, want) || (got == "") != (want == "") || len(diags) > 1 {
					t.Errorf("%d links, late %t, grows %t: got %q, want %q", links, late, grows, got, want)
				}
				if len(diags) == 0 {
					madeAnew(t, info, "a chain")
				}
			}
		}
	}
}
