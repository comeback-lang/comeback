package check

import (
	"slices"
	"strings"
	"testing"
)

// An alias means the type that its declaration writes, read where the alias is used, so
// the order of the declarations is no part of what a program means. Every program here
// is checked with its declarations in every order, and each order has the same codes.
func TestAliasesInEveryOrder(t *testing.T) {
	inEveryOrder(t, []declared{
		// Circles through an alias that are as good as the ones that are written out.
		{"an alias of the type itself behind a pointer", []string{"type A = Node", "type Node struct { n int; next *A? }"}, ""},
		{"an alias of an alias", []string{"type A = B", "type B = Node", "type Node struct { n int; next *A? }"}, ""},
		{"a struct without a name that holds the type", []string{"type A = struct { x Node }", "type Node struct { n int; next *A? }"}, ""},
		{"an array of the type", []string{"type A = [2]Node", "type Node struct { n int; xs []A }"}, ""},
		{"a union with a member that points at it", []string{"type U = J", "type J interface { Node | Leaf }", "type Node struct { l *U; r *U }", "type Leaf struct { n int }"}, ""},
		{"a result whose error points at it", []string{"type R = (int ! E)", "type E = F", "type F struct { r []R }"}, ""},
		{"an instance of a type", []string{"type A = Box[Node]", "type Box[T any] struct { v T }", "type Node struct { n int; next *A? }"}, ""},
		{"an alias with type parameters", []string{"type Kid[T any] = Tree[T]", "type Tree[T any] struct { v T; kid *Kid[T]? }", "var t Tree[int]"}, ""},
		{"an argument behind a pointer", []string{"type P[T any] = struct { v *T? }", "type S struct { n int; x P[S] }"}, ""},
		{"an argument of an alias of an alias", []string{"type P[T any] = []T", "type Q[T any] = P[P[T]]", "type S struct { all Q[S] }"}, ""},

		// Circles that have no end.
		{"an alias of itself", []string{"type A = []B", "type B = []A"}, "E0215"},
		{"an alias with type parameters of itself", []string{"type A[T any] = []B[T]", "type B[T any] = *A[T]?"}, "E0215"},
		{"a type that holds itself through an alias", []string{"type A = struct { x Node }", "type Node struct { n int; next A }"}, "E0215"},
		{"a type that holds itself as an argument", []string{"type P[T any] = struct { v T }", "type S struct { n int; x P[[2]S] }"}, "E0215"},
		{"an alias in the value of a member", []string{"type A enum { X = int(B(1)) }", "type B = A"}, "E0216"},
		{"an alias of a struct in the value of a member", []string{"type S = struct { x [2]int; e E }", "type E enum { Red = len(S{}.x); Green }"}, "E0216"},

		// What is wrong with a declaration is said there, once.
		{"a name that is not declared", []string{"type A = []Nope", "type S struct { p *A? }"}, "E0201"},
		{"a mode that is written wrongly, with type parameters", []string{"type A[T any] = func(x inout var int, y T)", "func f(a A[int], b A[string]) {}"}, "E0820"},
		{"a constant that counts what it is the length of", []string{"type A = [n]int", "const n = len(A{})"}, "E0216"},
		{"the same where nothing names the alias as a value", []string{"type A = [n]int", "const n = len([1]*A{})"}, "E0216"},
		{"a member that counts what it is the length of", []string{"type A = [int(Y)]int", "type E enum { X; Y = len(A{}) }"}, "E0216"},
		{"an alias that doubles what another stands for", []string{"type D[T any] = func(a T, b T)", "type E[T any] = D[D[D[D[D[T]]]]]", "type F[T any] = E[E[E[T]]]", "func f(x F[int]) {}"}, "E1407"},
		{"a name that is not declared, with type parameters", []string{"type A[T any] = []Nope", "func f(x A[int], y A[string]) {}"}, "E0201"},
		{"a key that cannot be compared", []string{"type A = map[[]int]int", "type S struct { p *A? }"}, "E0425"},
		{"a constraint where a value has its type", []string{"type N interface { ~int }", "type A = []N", "type S struct { p *A? }"}, "E1401"},

		// What the type arguments make is said where they are written.
		{"a value and an error of one type", []string{"type E struct { m string }", "type R[T any] = T ! E", "type S struct { x []R[E] }"}, "E1408"},
		{"the same in a type that has instances", []string{"type R[T any] = T ! E", "type E struct { n int }", "type H[T any] struct { z R[E]; t T }", "func f(x *H[int]?, y *H[bool]?) {}"}, "E1408"},
		{"the same as an argument of another alias", []string{"type R[T any] = T ! E", "type E struct { n int }", "type P[T returnable] = map[int]T", "func f(x []P[R[E]]) {}"}, "E1408"},
		{"the same in two aliases", []string{"type R[T any] = T ! E", "type E struct { n int }", "type P[T any] = map[int]R[T]", "func f(x P[E]) {}", "func g(x R[E]) {}"}, "E1408"},
		{"the same through an alias without type parameters", []string{"type E struct { m string }", "type R[T any] = T ! E", "type P = *struct { x []R[E] }?", "type S struct { p *P? }"}, "E1408"},
		{"a constraint that lists a type twice", []string{"type C[T any] = interface { ~[]T | []int }", "func f[X C[int]](x X) {}"}, "E1402"},
		{"a constraint that lists two types", []string{"type C[T any] = interface { ~[]T | []int }", "func f[X C[string]](x X) {}"}, ""},

		// No method is declared on an alias of what has none.
		{"a method on an alias of an interface", []string{"type I interface { M() int }", "type A = I", "func (a A) N() int { return 1 }"}, "E0222"},
		{"a method on an alias of a pointer", []string{"type S struct { n int }", "type A = *S", "func (a A) N() int { return 1 }"}, "E0222"},
	})
}

// Whether the value and the error of a result type can be told apart depends on what
// their types are declared as and on the methods that they have, wherever those are
// declared.
func TestResultTypesInEveryOrder(t *testing.T) {
	inEveryOrder(t, []declared{
		{"an error that has the method the value asks for", []string{"type S struct { r (Namer ! E); n int }", "type Namer interface { Name() string }", "type E struct { n int }", "func (e E) Name() string { return \"e\" }"}, "E0509"},
		{"a type that has instances", []string{"type S[T any] struct { x (E ! E); y (int ! int); z T }", "type E struct { n int }", "func f(x *S[int]?, y *S[bool]?) {}"}, "E0509"},
		{"an alias with type parameters", []string{"type S[T any] = E ! error", "type E struct { n int }", "func (e E) Error() string { return \"e\" }", "func f(x S[int], y S[bool]) {}"}, "E0509"},
		{"an alias of a type of no declaration", []string{"type A = int ! int", "type L[T any] = A", "type S[T any] struct { x L[T]; y L[bool]; z A }", "func f(x *S[int]?, y L[int], z A) {}"}, "E0509"},
		{"a type whose values are given", []string{"type S E ! E", "type E struct { n int }", "func f() S { return E{n: 1} }", "type R int ! int", "func g() R { return 1 }"}, "E0509"},
		{"a constant that asks how long an array of it is", []string{"const n = len([2][](int ! int){})", "type S [n]int"}, "E0509"},
		{"an error that is a result type", []string{"type S struct { xs [](string ! E) }", "type E int ! Bad", "type Bad struct { code int }"}, "E0509"},
		{"an error that may hold a result", []string{"type S struct { x *(string ! E)? }", "type E M?", "type M int ! Bad", "type Bad struct { code int }"}, "E0509"},
		{"an error that is a member of the value", []string{"type S struct { x (U ! E) }", "type U interface { E | F }", "type E struct { n int }", "type F struct { n int }"}, "E0509"},
		{"the same in the constraint of a type parameter", []string{"type S[T interface { M() (U ! E) }] struct { x T }", "type U interface { E | F }", "type E struct { n int }", "type F struct { n int }"}, "E0509"},
		{"an error without a value", []string{"type S struct { x (! E) }", "type E int ! Bad", "type Bad struct { code int }"}, "E0509"},
		{"a value and an error that are told apart", []string{"type S struct { x (U ! E) }", "type U interface { G | F }", "type E struct { n int }", "type F struct { n int }", "type G struct { n int }"}, ""},
	})
}

// A type that is declared over another one has what that one has, also where the other is
// known only when an instance of a type further on is made.
func TestTypesOverTypesInEveryOrder(t *testing.T) {
	inEveryOrder(t, []declared{
		{"a type over a type over an instance", []string{"type M G[S]", "type N M", "type S struct { n *N }", "type G[T any] struct { a T; b int }", "func f(n N, m M) int { return n.b + m.b }"}, ""},
		{"a type three deep", []string{"type O N", "type N M", "type M G[S]", "type S struct { o *O? }", "type G[T any] struct { a T; b int }\n\nfunc f(o O) int { return o.b }"}, ""},
		{"a type over a slice of an instance", []string{"type M G[S]", "type N M", "type S struct { n N }", "type G[T any] []T", "func f(n N) int { return len(n) }"}, ""},
		{"a type that holds itself through a type over an instance", []string{"type M G[N]", "type N M", "type G[T any] struct { a T }"}, "E0215"},
		{"the same with an optional between them", []string{"type M G[N]", "type N M?", "type G[T any] struct { a T }"}, "E0215"},
		{"the same three deep", []string{"type M G[O]", "type N M", "type O N", "type G[T any] struct { a T }"}, "E0215"},
	})
}

func TestContainersInEveryOrder(t *testing.T) {
	inEveryOrder(t, []declared{
		{"a tree that holds a list of trees", []string{"type Tree[T any] struct { value T; kids List[Tree[T]] }", "type List[T any] struct { items []T }", "func count[T any](t Tree[T]) int { return len(t.kids.items) }", "func f() int { return len([]Tree[int]{}) }"}, ""},
		{"two that hold containers of each other", []string{"type One[T any] struct { of []Two[T]; v T }", "type Two[T any] struct { of Box[One[Two[T]?]] }", "type Box[T any] struct { of *T? }", "func f(o One[int]) int { return len(o.of) }"}, "E1407"},
		{"a union behind a slice that lists what holds it", []string{"type Dot struct { x int }", "type Group struct { parts []interface { Dot | Frame } }", "type Frame struct { g Group }"}, ""},
		{"the same through an alias", []string{"type Dot struct { x int }", "type Group struct { parts []Shape }", "type Shape = interface { Dot | Frame }", "type Frame struct { g Group }"}, ""},
		{"the same with type parameters", []string{"type Dot struct { x int }", "type Group[T any] struct { parts map[int]interface { Dot | Frame[T] } }", "type Frame[T any] struct { g Group[T]; v T }"}, ""},
		{"the same held in place", []string{"type Dot struct { x int }", "type Group struct { part interface { Dot | Frame } }", "type Frame struct { g Group }"}, "E0215"},
		{"a union behind a slice that lists an interface", []string{"type Dot struct { x int }", "type Group struct { parts []interface { Dot | Other } }", "type Other Shape", "type Shape interface { int | string }"}, "E0603"},
		{"a key that was refused", []string{"type Index map[Key]int", "type Key struct { a Missing }"}, "E0201"},
		{"a key that holds one that was refused", []string{"type Index map[Box[Key]]int", "type Key struct { a Missing }", "type Box[T any] struct { v T }"}, "E0201"},
		{"a key that cannot be compared", []string{"type Index map[Key]int", "type Key struct { a []int }"}, "E0425"},
		{"a type that is an optional of an instance of itself", []string{"type Then[T any] mutating func(T) int", "type Step Then[Step]?", "func call(f inout Then[Step], next Step) int { return f(next) }"}, ""},
		{"the same as a key that holds a slice", []string{"type Box[T any] struct { items []T }", "type Some Box[Some]?", "type Index struct { of map[Some]int }"}, "E0425"},
		{"the same with type parameters", []string{"type Box[T any] struct { items []T }", "type Some[T any] Box[Some[T]]?", "type Index struct { of map[Box[Some[int]]]int }"}, "E0425"},
		{"the same as a key that can be compared", []string{"type Box[T any] struct { n int }", "type Some[T any] Box[Some[T]]?", "type Index struct { of map[Box[Some[int]]]int }"}, ""},
		{"what is lent to a function made with one", []string{"type Then[T any] mutating func(T)", "type Step Then[Step]?", "type User[T any] struct { f func(T); n int }", "func h() { _ = User[Step]{f: func(g Step) { if k := &g { var e Step; k(e) } }, n: 1} }"}, "E0808"},
		{"two that ask for each other with more each time", []string{"type S1[T any] struct { a []S2[T] }", "type S2[T any] struct { b []S1[S1[S2[T]]] }", "func f(a S1[int], b S2[string]) {}", "type Other struct { n int }"}, "E1407"},
		// What was given up says nothing more.
		{"a read of what holds a type that grows", []string{"type Grow[T any] struct { next *Grow[[]T]?; v T }", "type U struct { g Grow[int]; n int }", "type E struct { Grow[int]; n int }", "func f(u U, e E) int { if g := &u.g.next { return g.v }; return u.n + u.g.w + e.n + e.v + e.w }"}, "E1407"},
		{"a type that grows as a type argument", []string{"type Nest[T any] []Nest[[]T]", "type Set[S ~[]int] struct { s S }", "type U struct { n *Set[Nest[int]]? }", "type A interface { Nest[int] | Dot }", "type Dot struct { x int }\n\nfunc f(a A) int { switch v := &a.(type) { case Dot: return v.x }; return 0 }"}, "E1407"},
		{"a value for a type that grows", []string{"type Grow[T any] struct { next *Grow[[]T]? }", "type U struct { g Grow[int]; n int }", "type Own Grow[string]", "func take(g Grow[int], o Own) Own { return 1 }", "func f() { take(3, Own{more: 4}); u := U{g: 5, n: 1}; u.g = 6; var o Own = 7; println(o, u.n) }"}, "E1407"},
		{"a type with type parameters over one that grows", []string{"type A[T any] B[T]", "type B[T any] C[T]", "type C[T any] struct { x []T; y *A[B[T]]? }", "func f(s A[int]) int { return len(s.x) }"}, "E1407"},
		{"a type that grows beside a circle", []string{"type Grow[T any] struct { next *Grow[[]T]? }", "type A[T any] B[T]", "type B[T any] A[T]", "func f(a A[int], g Grow[int]) { println(a.x, g.x) }"}, "E0215 E1407"},
		// The list of a constraint that is written in place, and a union.
		{"a list in place that names a constraint", []string{"type Page struct { g *Box[int]? }", "type Box[T interface{ Dot | Number }] struct { v T }", "type Number Wide", "type Wide interface { ~int | ~float64 }", "type Dot struct { x int }"}, ""},
		{"a list in a list", []string{"type Page struct { g *Box[int]? }", "type Box[T interface{ interface { Dot | Number } }] struct { v T }", "type Number Wide", "type Wide interface { ~int | ~float64 }", "type Dot struct { x int }"}, ""},
		{"a list that names a constraint with type parameters", []string{"type Page struct { g *Box[int]? }", "type Box[T interface{ Dot | Number }] struct { v T }", "type Number Wide[int8]", "type Wide[T any] interface { ~int | ~float64 }", "type Dot struct { x int }"}, ""},
		{"a union that names a constraint", []string{"type Rows struct { of []interface { Dot | Other } }", "type Dot struct { x int }", "type Other Shape", "type Shape interface { ~int | ~string }"}, "E1401"},
		{"a union that names a union", []string{"type Rows struct { of []interface { Dot | Other } }", "type Dot struct { x int }", "type Other Shape", "type Shape interface { int | string }"}, "E0603"},
	})
}

// TestMarksInEveryOrder covers what the function types of an instance say of the type
// argument: that a parameter is only read, and that one is changed as a whole. Whether that
// is said depends on what other types hold, and these may be declared later, as `Step` is
// here, or be instances that are not made yet, as `Box[Step]` is.
func TestMarksInEveryOrder(t *testing.T) {
	step, box := "type Step mutating func()", "type Box[T any] T?"
	holder := "type Holder struct { a *User[Step]? }"
	user := "type User[T any] struct { f func(Box[T]) }"
	calls := "{f: func(g Box[Step]) { if k := &g { k() } }} }"
	reads := "{f: func(g Box[Step]) { println(g == none) }} }"
	inEveryOrder(t, []declared{
		{"a box of the function, that is called", []string{box, user, holder, step, "func h() { _ = User[Step]" + calls}, "E0808"},
		{"a box of the function, that is read", []string{box, user, holder, step, "func (u User[T]) Go(x Box[T]) { u.f(x) }\n\nfunc h() { u := User[Step]" + strings.TrimSuffix(reads, " }") + "; u.Go(none) }"}, ""},
		{"a struct that holds the function", []string{"type Box[T any] struct { v T }", user, holder, step, "func h() { _ = User[Step]{f: func(g Box[Step]) { g.v() }} }"}, "E0808"},
		{"a box that something else asks for as well", []string{box, user, "type Holder struct { a *User[Step]?; b *Box[Step]? }", step, "func h() { _ = User[Step]" + calls}, "E0808"},
		{"a function that is given a box of itself", []string{box, user, holder, "type Step mutating func(Box[Step])", "func h() { _ = User[Step]{f: func(g Box[Step]) { if k := &g { var b Box[Step]; k(b) } }} }"}, "E0808"},
		{"a type over the instance", []string{box, user, "type Mine User[Step]", step, "func h() { _ = Mine" + calls}, "E0808"},
		{"an alias of the box", []string{"type Box[T any] = Held[T]\n\ntype Held[T any] T?", user, holder, step, "func h() { _ = User[Step]" + calls}, "E0808"},
		{"an instance that holds the instance", []string{box, user, "type Holder struct { a *Outer[Step]? }\n\ntype Outer[T any] struct { u User[T] }", step, "func h() { _ = Outer[Step]{u: User[Step]" + strings.TrimSuffix(calls, " }") + "} }"}, "E0808"},
	})
}

// TestPlaceOfGrowth covers where the message on a type that asks for larger and larger
// instances of itself stands: at the name of the declaration that grows, in every order.
func TestPlaceOfGrowth(t *testing.T) {
	for _, c := range []struct {
		decls []string
		at    string
	}{
		{[]string{"type U struct { g Grow[int]; n int }", "type Grow[T any] struct { next *Grow[[]T]? }", "type Own Grow[string]", "func f(u U) int { return u.n }"}, "Grow"},
		{[]string{"type P[T any] struct { q *Q[[]T]? }", "type Q[T any] struct { p *P[T]? }", "type U struct { q Q[int] }", "func f(p P[string]) {}"}, "P"},
		{[]string{"type S1[T any] struct { a []S2[T] }", "type S2[T any] struct { b []S1[S1[S2[T]]] }", "func f(a S1[int], b S2[string]) {}", "type U struct { s S1[int] }"}, "S2"},
		{[]string{"type Leaf[T any] struct { v T }", "type Grow[T any] struct { l *Leaf[[][]T]?; next *Grow[[]T]? }", "type U struct { l Leaf[Grow[int]] }"}, "Grow"},
		{[]string{"type D1[T any] struct { n *D1[*T]? }", "type D2[T any] struct { d *D1[T]?; n *D2[map[int]T]? }", "type D3[T any] struct { d *D2[T]?; n *D3[[]T]? }", "type U struct { d D3[int] }"}, "D1 D2 D3"},
	} {
		for _, order := range orders(len(c.decls)) {
			decls := []string{}
			for _, i := range order {
				decls = append(decls, c.decls[i])
			}
			tree, _, diags := checkText(t, "package main\n\n"+strings.Join(decls, "\n\n")+"\n\nfunc main() {}\n")
			at := []string{}
			for _, d := range diags {
				span := d.Primary.Span
				at = append(at, d.Code+" "+tree.File.Text[span.Start:span.End])
				if before := tree.File.Text[:span.Start]; !strings.HasSuffix(before, "type ") {
					t.Errorf("a message stands at a use of `%s`, not at its declaration", tree.File.Text[span.Start:span.End])
				}
			}
			slices.Sort(at)
			if got, want := strings.Join(at, ", "), "E1407 "+strings.ReplaceAll(c.at, " ", ", E1407 "); got != want {
				t.Fatalf("the messages stand at %q, want %q, for\n%s", got, want, tree.File.Text)
			}
		}
	}
}

// declared is a program by its declarations, and the codes of what is wrong with it.
type declared struct {
	name  string
	decls []string
	codes string
}

// inEveryOrder checks each program with its declarations in every order.
func inEveryOrder(t *testing.T, programs []declared) {
	for _, c := range programs {
		seen := []string{}
		for _, order := range orders(len(c.decls)) {
			decls := []string{}
			for _, i := range order {
				decls = append(decls, c.decls[i])
			}
			text := "package main\n\n" + strings.Join(decls, "\n\n") + "\n\nfunc main() {}\n"
			_, info, diags := checkText(t, text)
			if len(diags) == 0 {
				madeAnew(t, info, text)
			}
			codes := []string{}
			for _, d := range diags {
				if len(codes) == 0 || codes[len(codes)-1] != string(d.Code) {
					codes = append(codes, string(d.Code))
				}
			}
			slices.Sort(codes)
			if got := strings.Join(codes, " "); got != c.codes && !slices.Contains(seen, got) {
				seen = append(seen, got)
				t.Errorf("%s: codes %q, want %q, for\n%s", c.name, got, c.codes, text)
			}
		}
	}
}

// orders returns every order of n things.
func orders(n int) [][]int {
	if n == 0 {
		return [][]int{{}}
	}
	all := [][]int{}
	for _, order := range orders(n - 1) {
		for at := 0; at <= len(order); at++ {
			all = append(all, slices.Insert(slices.Clone(order), at, n-1))
		}
	}
	return all
}
