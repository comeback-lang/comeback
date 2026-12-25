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
	for _, c := range []struct {
		name  string
		decls []string
		codes string
	}{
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
	} {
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
