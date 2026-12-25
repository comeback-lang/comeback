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
			_, _, diags := checkText(t, text)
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
