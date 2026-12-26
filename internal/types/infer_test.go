package types

import "testing"

// TestUnify holds the rules by which an argument says what a type parameter stands
// for: by the structure of the types, loosely at the top and as written inside.
func TestUnify(t *testing.T) {
	T := New()
	P, Q := T.NewParam("P", 0), T.NewParam("Q", 0)
	params := []Type{P, Q}
	ints := T.Slice(Int)
	named := T.NewNamed("Ints", 0)
	T.SetUnderlying(named, ints)
	celsius := T.NewNamed("Celsius", 0)
	T.SetUnderlying(celsius, Float64)
	maybe := T.NewNamed("Maybe", 0)
	T.SetUnderlying(maybe, T.Optional(Int))
	none := T.Tuple([]Type{})
	failure := T.NewNamed("Failure", 0)
	plain := T.Func([]Type{Int}, []Mode{ModeDefault}, []bool{false}, false, T.Tuple([]Type{String}))
	inout := T.Func([]Type{Int}, []Mode{ModeInout}, []bool{false}, false, T.Tuple([]Type{String}))
	hook := T.NewNamed("Hook", 0)
	T.SetUnderlying(hook, plain)
	stepped := T.Optional(T.Mutating(T.Func([]Type{P}, []Mode{ModeDefault}, []bool{false}, false, T.Tuple([]Type{Q}))))
	asked := T.Once(T.Func([]Type{P}, []Mode{ModeDefault}, []bool{false}, false, T.Tuple([]Type{Q})))
	cases := []struct {
		name  string
		x, y  Type
		loose bool
		fits  bool
		p, q  Type
	}{
		{"a type parameter by itself", P, Int, true, true, Int, Invalid},
		{"the element of a slice", T.Slice(P), ints, true, true, Int, Invalid},
		{"a slice against a type that is none", T.Slice(P), Int, true, false, Invalid, Invalid},
		{"a declared slice type, for an unnamed one with a type parameter", T.Slice(P), named, true, true, Int, Invalid},
		{"the same, where nothing is taken loosely", T.Slice(P), named, false, false, Invalid, Invalid},
		{"key and element of a map", T.Map(P, Q), T.Map(String, ints), true, true, String, ints},
		{"an optional against an optional", T.Optional(P), T.Optional(Int), true, true, Int, Invalid},
		{"an optional against a value that is wrapped", T.Optional(P), Int, true, true, Int, Invalid},
		{"the same for `inout`, which takes no conversion", T.Optional(P), Int, false, false, Invalid, Invalid},
		{"an optional against a declared type, which is wrapped as it is", T.Optional(P), named, true, true, named, Invalid},
		{"an optional of a slice against a declared slice type", T.Optional(T.Slice(P)), named, true, true, Int, Invalid},
		{"an optional against a type declared as an optional", T.Optional(P), maybe, true, true, Int, Invalid},
		{"an optional inside a type is compared as written", T.Slice(T.Optional(P)), ints, true, false, Invalid, Invalid},
		{"parameter and result of a function", T.Func([]Type{P}, []Mode{ModeDefault}, []bool{false}, false, T.Tuple([]Type{Q})), plain, true, true, Int, String},
		{"a function whose mode differs", T.Func([]Type{P}, []Mode{ModeDefault}, []bool{false}, false, T.Tuple([]Type{Q})), inout, true, false, Invalid, Invalid},
		{"a `mutating func` against a function that promises", T.Mutating(T.Func([]Type{P}, []Mode{ModeDefault}, []bool{false}, false, T.Tuple([]Type{Q}))), plain, true, true, Int, String},
		{"the same, compared as written", T.Mutating(T.Func([]Type{P}, []Mode{ModeDefault}, []bool{false}, false, T.Tuple([]Type{Q}))), plain, false, false, Invalid, Invalid},
		{"a `once func` against a function that promises", asked, plain, true, true, Int, String},
		{"a `once func` against a `mutating func`", asked, T.Mutating(plain), true, true, Int, String},
		{"a `once func` against a `once func`, compared as written", asked, T.Once(plain), false, true, Int, String},
		{"a `once func` against a `mutating func`, compared as written", asked, T.Mutating(plain), false, false, Invalid, Invalid},
		{"a `once func` in a slice against a `mutating func`", T.Slice(asked), T.Slice(T.Mutating(plain)), true, false, Invalid, Invalid},
		{"an optional of a `mutating func` against an optional of a function that promises", T.Optional(T.Mutating(T.Func([]Type{P}, []Mode{ModeDefault}, []bool{false}, false, T.Tuple([]Type{Q})))), T.Optional(plain), true, true, Int, String},
		{"the same, compared as written", T.Optional(T.Mutating(T.Func([]Type{P}, []Mode{ModeDefault}, []bool{false}, false, T.Tuple([]Type{Q})))), T.Optional(plain), false, false, Invalid, Invalid},
		{"the same, two optionals deep", T.Optional(T.Optional(T.Mutating(T.Func([]Type{P}, []Mode{ModeDefault}, []bool{false}, false, T.Tuple([]Type{Q}))))), T.Optional(T.Optional(plain)), true, false, Invalid, Invalid},
		{"the same, in a slice", T.Slice(T.Mutating(T.Func([]Type{P}, []Mode{ModeDefault}, []bool{false}, false, T.Tuple([]Type{Q})))), T.Slice(plain), true, false, Invalid, Invalid},
		{"an optional of a type parameter against an optional of a declared type, as written", T.Optional(P), T.Optional(named), true, true, named, Invalid},
		{"an optional of a `mutating func` against an optional of a declared function type", stepped, T.Optional(hook), true, true, Int, String},
		{"the same, compared as written", stepped, T.Optional(hook), false, false, Invalid, Invalid},
		{"the same, two optionals deep", T.Optional(stepped), T.Optional(T.Optional(hook)), true, false, Invalid, Invalid},
		{"the same, in a slice", T.Slice(T.Mutating(T.Func([]Type{P}, []Mode{ModeDefault}, []bool{false}, false, T.Tuple([]Type{Q})))), T.Slice(hook), true, false, Invalid, Invalid},
		{"value and error of a result type", T.Result(P, Q), T.Result(Int, failure), true, true, Int, failure},
		{"an array of another length", T.Array(P, 3), T.Array(Int, 4), true, false, Invalid, Invalid},
		{"a function without results", T.Func([]Type{P}, []Mode{ModeDefault}, []bool{false}, false, none), T.Func([]Type{celsius}, []Mode{ModeDefault}, []bool{false}, false, none), true, true, celsius, Invalid},
	}
	for _, c := range cases {
		bound := []Type{Invalid, Invalid}
		fits := T.Unify(c.x, c.y, params, bound, []bool{false, false}, c.loose)
		if fits != c.fits {
			t.Errorf("%s: `%s` against `%s` fits: %v, want %v", c.name, T.String(c.x), T.String(c.y), fits, c.fits)
			continue
		}
		if fits && (bound[0] != c.p || bound[1] != c.q) {
			t.Errorf("%s: P is `%s` and Q is `%s`, want `%s` and `%s`", c.name, T.String(bound[0]), T.String(bound[1]), T.String(c.p), T.String(c.q))
		}
	}
}

// TestUnifyDeclaredWithParameters covers a declared type that is written with type
// parameters, against an unnamed type: the two meet by what the declared type is made
// of, loosely alone, and never when the declared type has a cleanup method.
func TestUnifyDeclaredWithParameters(t *testing.T) {
	c := newConstraints()
	T := &c.T
	anyType := T.Interface([]IMethod{}, []Type{})
	P := c.param("P", anyType)
	params := []Type{P}
	seq, v := c.generic("Seq")
	yieldOf := func(item Type) Type {
		return T.Mutating(T.Func([]Type{item}, []Mode{ModeDefault}, []bool{false}, false, T.Tuple([]Type{Bool})))
	}
	sequence := func(item Type) Type {
		return T.Func([]Type{yieldOf(item)}, []Mode{ModeDefault}, []bool{false}, false, c.none)
	}
	T.SetUnderlying(seq, T.Mutating(sequence(v)))
	list, e := c.generic("List")
	T.SetUnderlying(list, T.Slice(e))
	owned, o := c.generic("Owned")
	T.SetUnderlying(owned, T.Slice(o))
	T.AddMethod(owned, Method{Name: Cleanup, Mode: ModeInout, Func: 1})
	other := T.NewNamed("Other", 0)
	T.SetUnderlying(other, T.Slice(Int))
	gives := func(item Type) Type {
		return T.Func([]Type{}, []Mode{}, []bool{}, false, T.Tuple([]Type{item}))
	}
	gen, g := c.generic("Gen")
	T.SetUnderlying(gen, gives(g))
	hook := T.NewNamed("Hook", 0)
	T.SetUnderlying(hook, gives(Int))
	kept, k := c.generic("Kept")
	T.SetUnderlying(kept, gives(k))
	T.AddMethod(kept, Method{Name: Cleanup, Mode: ModeInout, Func: 1})
	held := T.NewNamed("Held", 0)
	T.SetUnderlying(held, gives(Int))
	T.AddMethod(held, Method{Name: Cleanup, Mode: ModeInout, Func: 1})
	cases := []struct {
		name  string
		x, y  Type
		loose bool
		fits  bool
		p     Type
	}{
		{"a sequence against a function that promises", T.Instance(seq, []Type{P}), sequence(Int), true, true, Int},
		{"a sequence against a `mutating func`", T.Instance(seq, []Type{P}), T.Mutating(sequence(String)), true, true, String},
		{"a declared slice type against a slice", T.Instance(list, []Type{P}), T.Slice(c.celsius), true, true, c.celsius},
		{"the same, where nothing is taken loosely", T.Instance(list, []Type{P}), T.Slice(Int), false, false, Invalid},
		{"a declared slice type against a map", T.Instance(list, []Type{P}), T.Map(String, Int), true, false, Invalid},
		{"a declared slice type against another declared type", T.Instance(list, []Type{P}), other, true, false, Invalid},
		{"against its own instance", T.Instance(list, []Type{P}), T.Instance(list, []Type{Int}), true, true, Int},
		{"inside a type, compared as written", T.Slice(T.Instance(list, []Type{P})), T.Slice(T.Slice(Int)), true, false, Invalid},
		{"a type with a cleanup method against a slice", T.Instance(owned, []Type{P}), T.Slice(Int), true, false, Invalid},
		{"a type with a cleanup method against its own instance", T.Instance(owned, []Type{P}), T.Instance(owned, []Type{Int}), true, true, Int},
		{"an optional of a declared function type against an optional of an unnamed one", T.Optional(T.Instance(gen, []Type{P})), T.Optional(gives(Int)), true, true, Int},
		{"an optional of a `mutating func` against an optional of a declared function type", T.Optional(T.Mutating(gives(P))), T.Optional(hook), true, true, Int},
		{"an optional of a declared function type against an optional of another", T.Optional(T.Instance(gen, []Type{P})), T.Optional(hook), true, false, Invalid},
		{"an optional of a type with a cleanup method against an optional of an unnamed one", T.Optional(T.Instance(kept, []Type{P})), T.Optional(gives(Int)), true, false, Invalid},
		{"an optional of a `mutating func` against an optional of a type with a cleanup method", T.Optional(T.Mutating(gives(P))), T.Optional(held), true, false, Invalid},
	}
	for _, k := range cases {
		bound := []Type{Invalid}
		fits := T.Unify(k.x, k.y, params, bound, []bool{false}, k.loose)
		if fits != k.fits {
			t.Errorf("%s: `%s` against `%s` fits: %v, want %v", k.name, T.String(k.x), T.String(k.y), fits, k.fits)
			continue
		}
		if fits && bound[0] != k.p {
			t.Errorf("%s: P is `%s`, want `%s`", k.name, T.String(bound[0]), T.String(k.p))
		}
	}
}

// TestUnifyParameterInOptional holds that a type parameter inside an optional is
// compared as written, also one whose constraint gives each of its types the form of a
// function: what it meets there is what it stands for, and a declared type that meets
// it loosely afterwards does not take its place.
func TestUnifyParameterInOptional(t *testing.T) {
	c := newConstraints()
	T := &c.T
	plain := T.Func([]Type{}, []Mode{}, []bool{}, false, T.Tuple([]Type{Int}))
	F := c.param("F", T.Constraint([]IMethod{}, []Term{{Type: plain, Tilde: true}}, 0))
	hook := T.NewNamed("Hook", 0)
	T.SetUnderlying(hook, plain)
	params := []Type{F}
	bound, fixed := []Type{Invalid}, []bool{false}
	if !T.Unify(T.Optional(F), T.Optional(plain), params, bound, fixed, true) || bound[0] != plain || !fixed[0] {
		t.Errorf("`F?` against `(func() int)?`: F is `%s`, as written: %v; want `func() int`, as written", T.String(bound[0]), fixed[0])
	}
	if !T.Unify(F, hook, params, bound, fixed, true) || bound[0] != plain {
		t.Errorf("`F` against `Hook` afterwards: F is `%s`, want `func() int`", T.String(bound[0]))
	}
}

// TestUnifyMeetsAgain holds what happens to a type parameter that an earlier argument
// decided: it meets the same type, or loosely a declared type and the unnamed type it
// is declared as, of which the declared one is kept. Two types with names of their own
// never meet, whichever came first.
func TestUnifyMeetsAgain(t *testing.T) {
	T := New()
	P := T.NewParam("P", 0)
	ints := T.Slice(Int)
	named := T.NewNamed("Ints", 0)
	T.SetUnderlying(named, ints)
	celsius := T.NewNamed("Celsius", 0)
	T.SetUnderlying(celsius, Float64)
	cases := []struct {
		name          string
		first, second Type
		loose, fits   bool
		is            Type
	}{
		{"the same type again", Int, Int, true, true, Int},
		{"another type", Int, String, true, false, Int},
		{"unnamed, then the declared type", ints, named, true, true, named},
		{"the declared type, then unnamed", named, ints, true, true, named},
		{"unnamed, then declared, compared as written", ints, named, false, false, ints},
		{"`float64`, then a type declared as it", Float64, celsius, true, false, Float64},
		{"a type declared as `float64`, then `float64`", celsius, Float64, true, false, celsius},
	}
	for _, c := range cases {
		bound, fixed := []Type{Invalid}, []bool{false}
		T.Unify(P, c.first, []Type{P}, bound, fixed, c.loose)
		fits := T.Unify(P, c.second, []Type{P}, bound, fixed, c.loose)
		if fits != c.fits || bound[0] != c.is {
			t.Errorf("%s: fits %v and P is `%s`, want %v and `%s`", c.name, fits, T.String(bound[0]), c.fits, T.String(c.is))
		}
	}
	// A type parameter of the code that calls is a type like any other there, also
	// when it is the one that is being worked out: a function that calls itself with
	// `[]P` for its `P` asks for the instance of `[]P`, and nothing is put into it.
	// What was compared as written stays: a declared type that comes later loosely
	// says nothing new, and the value is converted where it is passed. The other way
	// round, the type that is written is the one the type parameter stands for.
	bound, fixed := []Type{Invalid}, []bool{false}
	T.Unify(P, ints, []Type{P}, bound, fixed, false)
	if !T.Unify(P, named, []Type{P}, bound, fixed, true) || bound[0] != ints {
		t.Errorf("as written, then a declared type loosely: P is `%s`, want `%s`", T.String(bound[0]), T.String(ints))
	}
	bound, fixed = []Type{Invalid}, []bool{false}
	T.Unify(P, named, []Type{P}, bound, fixed, true)
	if !T.Unify(P, ints, []Type{P}, bound, fixed, false) || bound[0] != ints || !fixed[0] {
		t.Errorf("a declared type loosely, then the unnamed one as written: P is `%s`, want `%s`", T.String(bound[0]), T.String(ints))
	}
	if T.Unify(P, named, []Type{P}, bound, fixed, false) {
		t.Errorf("two types as written that differ fit")
	}
	// A type argument of the list is fixed from the start.
	bound, fixed = []Type{ints}, []bool{true}
	if !T.Unify(P, named, []Type{P}, bound, fixed, true) || bound[0] != ints {
		t.Errorf("a written type argument, then a declared type: P is `%s`, want `%s`", T.String(bound[0]), T.String(ints))
	}
	// A type with a cleanup method and the unnamed type it is declared as are told
	// apart everywhere, so they do not meet.
	held := T.NewNamed("Held", 0)
	T.SetUnderlying(held, ints)
	T.AddMethod(held, Method{Name: Cleanup})
	bound, fixed = []Type{ints}, []bool{false}
	if T.Unify(P, held, []Type{P}, bound, fixed, true) || bound[0] != ints {
		t.Errorf("a type with a cleanup method met the unnamed type it is declared as")
	}
	bound = []Type{Invalid}
	if !T.Unify(T.Slice(P), T.Slice(T.Slice(P)), []Type{P}, bound, []bool{false}, true) || bound[0] != T.Slice(P) {
		t.Errorf("a function that calls itself with a slice of its type parameter: P is `%s`", T.String(bound[0]))
	}
}

// TestInferCore holds what a constraint says about type parameters: the structure it
// gives every type of its set says what the type parameters in it stand for, and a
// constraint that is one type without `~` is that type.
func TestInferCore(t *testing.T) {
	T := New()
	S, E, K := T.NewParam("S", 0), T.NewParam("E", 0), T.NewParam("K", 0)
	T.SetConstraint(S, T.Constraint([]IMethod{}, []Term{{Type: T.Slice(E), Tilde: true}}, 0))
	T.SetConstraint(E, T.Constraint([]IMethod{}, []Term{}, 0))
	T.SetConstraint(K, T.Constraint([]IMethod{}, []Term{{Type: T.Map(String, E)}}, 0))
	params := []Type{S, E, K}
	named := T.NewNamed("Ints", 0)
	T.SetUnderlying(named, T.Slice(Int))
	bound := []Type{named, Invalid, Invalid}
	if bad := T.InferCore(params, bound, []bool{false, false, false}); bad != -1 || bound[1] != Int || bound[2] != T.Map(String, Int) {
		t.Errorf("`S ~[]E` with `Ints` for S: the first that does not fit is %d, E is `%s` and K is `%s`", bad, T.String(bound[1]), T.String(bound[2]))
	}
	bound = []Type{Int, Invalid, Invalid}
	if bad := T.InferCore(params, bound, []bool{false, false, false}); bad != 0 {
		t.Errorf("`S ~[]E` with `int` for S: the first that does not fit is %d, want 0", bad)
	}
	bound = []Type{Invalid, Invalid, Invalid}
	if bad := T.InferCore(params, bound, []bool{false, false, false}); bad != -1 || bound[0] != Invalid || bound[2] != Invalid {
		t.Errorf("nothing known: S is `%s` and K is `%s`, want neither", T.String(bound[0]), T.String(bound[2]))
	}
}

// TestUnifyOpen checks how a function with type parameters is laid on a function type
// that still has type parameters of the call in it: one of those fits anything and
// says nothing, and everything else says what it says to Unify.
func TestUnifyOpen(t *testing.T) {
	T := New()
	x, y, u := T.NewParam("X", 0), T.NewParam("Y", 0), T.NewParam("U", 0)
	one := func(a Type) []Type { return []Type{a} }
	fn := func(param Type, result Type) Type {
		return T.Func(one(param), []Mode{ModeDefault}, []bool{false}, false, T.Tuple(one(result)))
	}
	params := []Type{x, y}
	// func(X) Y on func(int) U: X is int, and Y stays open.
	bound, fixed := []Type{Invalid, Invalid}, []bool{false, false}
	if !T.UnifyOpen(fn(x, y), fn(Int, u), params, bound, fixed, one(u), true) {
		t.Fatal("func(X) Y does not fit func(int) U")
	}
	if bound[0] != Int || bound[1] != Invalid {
		t.Errorf("func(X) Y on func(int) U: X is %s and Y is %s", T.String(bound[0]), T.String(bound[1]))
	}
	// func(X) X on func(int) U: the result says nothing against X.
	bound, fixed = []Type{Invalid, Invalid}, []bool{false, false}
	if !T.UnifyOpen(fn(x, x), fn(Int, u), params, bound, fixed, one(u), true) || bound[0] != Int {
		t.Errorf("func(X) X on func(int) U: X is %s", T.String(bound[0]))
	}
	// func(X) string on func(int) U: a type that is written fits an open one.
	bound, fixed = []Type{Invalid, Invalid}, []bool{false, false}
	if !T.UnifyOpen(fn(x, String), fn(Int, u), params, bound, fixed, one(u), true) || bound[0] != Int {
		t.Errorf("func(X) string on func(int) U: X is %s", T.String(bound[0]))
	}
	// func([]X) string on func([]U) string: nothing is said, and nothing is wrong.
	bound, fixed = []Type{Invalid, Invalid}, []bool{false, false}
	if !T.UnifyOpen(fn(T.Slice(x), String), fn(T.Slice(u), String), params, bound, fixed, one(u), true) || bound[0] != Invalid {
		t.Errorf("func([]X) string on func([]U) string: X is %s", T.String(bound[0]))
	}
	// Without the open list the same type parameter is a type like any other.
	bound, fixed = []Type{Invalid, Invalid}, []bool{false, false}
	if !T.Unify(fn(x, y), fn(Int, u), params, bound, fixed, true) || bound[1] != u {
		t.Errorf("func(X) Y on func(int) U, U not open: Y is %s", T.String(bound[1]))
	}
	// What does not fit still does not: the result of func(X) bool is no string.
	bound, fixed = []Type{Invalid, Invalid}, []bool{false, false}
	if T.UnifyOpen(fn(x, Bool), fn(Int, String), params, bound, fixed, one(u), true) {
		t.Error("func(X) bool fits func(int) string")
	}
}

// TestUnmarked checks that a type without the marks of Reading is the type as it is
// written, at any depth, and that a type without marks is returned as it is.
func TestUnmarked(t *testing.T) {
	T := New()
	one := func(a Type) []Type { return []Type{a} }
	step := T.Mutating(T.Func([]Type{}, []Mode{}, []bool{}, false, T.Tuple(one(Int))))
	plain := T.Func(one(step), []Mode{ModeDefault}, []bool{false}, false, T.Tuple([]Type{}))
	marked := T.Reading(plain, []bool{true})
	if marked == plain {
		t.Fatal("the mark makes no other type")
	}
	if T.Unmarked(marked) != plain || T.Unmarked(plain) != plain {
		t.Error("func(Step) with the mark is not func(Step) without it")
	}
	// A type that still has a type parameter where the other has the mark meets it:
	// the mark is made by the type argument, and is compared where the value is
	// passed. A type that is written in full does not.
	u := T.NewParam("U", 0)
	open := T.Func(one(u), []Mode{ModeDefault}, []bool{false}, false, T.Tuple([]Type{}))
	wrap := func(inner Type) Type {
		return T.Func(one(T.Mutating(inner)), []Mode{ModeDefault}, []bool{false}, false, T.Tuple([]Type{}))
	}
	bound, fixed := []Type{Invalid}, []bool{false}
	if !T.Unify(wrap(open), wrap(marked), one(u), bound, fixed, true) || bound[0] != step {
		t.Errorf("func(func(U)) does not meet func(func(Step)) with the mark: U is %s", T.String(bound[0]))
	}
	bound, fixed = []Type{Invalid}, []bool{false}
	if T.Unify(wrap(plain), wrap(marked), one(u), bound, fixed, true) {
		t.Error("func(func(Step)) without the mark meets the one with it")
	}
	outer := T.Mutating(T.Func(one(T.Slice(T.Optional(marked))), []Mode{ModeDefault}, []bool{false}, false, T.Tuple([]Type{})))
	want := T.Mutating(T.Func(one(T.Slice(T.Optional(plain))), []Mode{ModeDefault}, []bool{false}, false, T.Tuple([]Type{})))
	if outer == want || T.Unmarked(outer) != want {
		t.Error("a mark inside the type of a parameter is not taken off")
	}
}
