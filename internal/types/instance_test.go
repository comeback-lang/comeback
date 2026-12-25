package types

import "testing"

// generic declares a type with one type parameter and returns it with the parameter.
// Its underlying type is not set: the caller says when the declaration is read.
func (c *constraints) generic(name string) (Type, Type) {
	T := &c.T
	anyType := T.Interface([]IMethod{}, []Type{})
	p := c.param("T", anyType)
	named := T.NewNamed(name, 0)
	T.SetTypeParams(named, []Type{p})
	return named, p
}

// TestInstanceIsOneType covers what tells two instances apart: the declaration and the
// type arguments, and nothing else.
func TestInstanceIsOneType(t *testing.T) {
	c := newConstraints()
	T := &c.T
	box, p := c.generic("Box")
	T.SetUnderlying(box, T.Struct([]Field{{Name: "v", Type: p}}))
	a, b := T.Instance(box, []Type{Int}), T.Instance(box, []Type{Int})
	if a != b {
		t.Errorf("two mentions of `Box[int]` are two types")
	}
	if other := T.Instance(box, []Type{String}); other == a {
		t.Errorf("`Box[string]` is `Box[int]`")
	}
	if T.Origin(a) != box || len(T.TypeArgs(a)) != 1 || T.TypeArgs(a)[0] != Int {
		t.Errorf("`Box[int]` does not say what it is an instance of")
	}
	if got := T.Field(a, 0).Type; got != Int {
		t.Errorf("the field of `Box[int]` is %s, want int", T.String(got))
	}
}

// TestInstanceWaits covers the order of declarations: an instance is made of nothing
// until its declaration and its type arguments are known, and is then the instance that
// the same program gets with its declarations in any other order.
func TestInstanceWaits(t *testing.T) {
	c := newConstraints()
	T := &c.T
	user, p := c.generic("User")
	step := T.NewNamed("Step", 0)

	// Asked for before either declaration is read.
	early := T.Instance(user, []Type{step})
	if T.Expanded(early) {
		t.Fatalf("an instance has an underlying type before its declaration is read")
	}
	held := T.Func([]Type{p}, []Mode{ModeDefault}, []bool{false}, false, c.none)
	T.SetUnderlying(user, T.Struct([]Field{{Name: "f", Type: held}}))
	if T.Expanded(early) {
		t.Fatalf("an instance has an underlying type before its type argument is read")
	}
	T.SetUnderlying(step, T.Mutating(T.Func([]Type{}, []Mode{}, []bool{}, false, c.none)))
	if !T.Expanded(early) {
		t.Fatalf("an instance still waits when its declaration and its type argument are known")
	}
	if f := T.Field(early, 0).Type; !T.ParamReads(f, 0) {
		t.Errorf("the field `f` of `User[Step]` is `%s` without the mark of a parameter that is only read", T.String(f))
	}

	// An instance that waits for an instance that waits.
	late := T.NewNamed("Late", 0)
	inner := T.Instance(user, []Type{late})
	outer := T.Instance(user, []Type{inner})
	if T.Expanded(inner) || T.Expanded(outer) {
		t.Fatalf("an instance is made while its type argument is not known")
	}
	T.SetUnderlying(late, T.Struct([]Field{}))
	if !T.Expanded(inner) || !T.Expanded(outer) {
		t.Errorf("an instance whose type argument is an instance still waits when that one is made")
	}

	// A type that is declared over an instance that waits has its shape with it, and
	// what waits for that type is made then as well.
	arg := T.NewNamed("Arg", 0)
	over, again := T.NewNamed("Over", 0), T.NewNamed("Again", 0)
	T.SetUnderlying(over, T.Instance(user, []Type{arg}))
	T.SetUnderlying(again, T.Instance(user, []Type{over}))
	if T.Kind(T.Underlying(over)) == KindStruct || T.Expanded(T.Instance(user, []Type{over})) {
		t.Fatalf("a type has the shape of an instance that is not made yet")
	}
	T.SetUnderlying(arg, T.Struct([]Field{}))
	if T.Underlying(over) != T.Underlying(T.Instance(user, []Type{arg})) {
		t.Errorf("a type that is declared over an instance does not have its shape")
	}
	if T.Underlying(again) != T.Underlying(T.Instance(user, []Type{over})) {
		t.Errorf("a type that is declared over an instance of such a type does not have its shape")
	}

	// A type argument behind a slice is not asked what it is.
	far := T.NewNamed("Far", 0)
	if x := T.Instance(user, []Type{T.Slice(far)}); !T.Expanded(x) {
		t.Errorf("an instance waits for a type that its type argument only holds in a slice")
	}
}

// TestDepthOfInterface covers the limit on type arguments for an interface type that
// is written in place: it is as deep as what its methods and members name.
func TestDepthOfInterface(t *testing.T) {
	c := newConstraints()
	T := &c.T
	if got := T.Depth(T.Interface([]IMethod{}, []Type{})); got != 1 {
		t.Errorf("an interface without methods is %d deep, want 1", got)
	}
	x := Int
	for i := 0; i < 3; i++ {
		sig := T.Func([]Type{}, []Mode{}, []bool{}, false, T.Tuple([]Type{x}))
		x = T.Interface([]IMethod{{Name: "M", Sig: sig}}, []Type{})
	}
	if got := T.Depth(x); got <= 3 {
		t.Errorf("an interface whose method names an interface whose method names an interface is %d deep", got)
	}
	u := T.Interface([]IMethod{}, []Type{Int, T.Slice(T.Slice(String))})
	if got := T.Depth(u); got != 4 {
		t.Errorf("`interface{ int | [][]string }` is %d deep, want 4", got)
	}

	// An instance that grows inside an interface passes the limit.
	box, p := c.generic("Box")
	T.SetUnderlying(box, T.Struct([]Field{{Name: "v", Type: p}}))
	arg := Int
	for i := 0; i <= MaxDepth; i++ {
		sig := T.Func([]Type{}, []Mode{}, []bool{}, false, T.Tuple([]Type{arg}))
		arg = T.Interface([]IMethod{{Name: "M", Sig: sig}}, []Type{})
	}
	deep := T.Instance(box, []Type{arg})
	if T.Expanded(deep) || len(T.Deep()) != 1 {
		t.Errorf("an instance with a type argument past the limit is made")
	}
	T.Resume()
}

// TestBackendKeepsTheNameOfAMethodWithItsOwnTypeParameters covers the table that the
// passes after the checker are given: a method with type parameters of its own has no
// function there, and it still hides and still makes ambiguous.
func TestBackendKeepsTheNameOfAMethodWithItsOwnTypeParameters(t *testing.T) {
	c := newConstraints()
	T := &c.T
	sig := T.Func([]Type{}, []Mode{}, []bool{}, false, T.Tuple([]Type{String}))
	asked := T.Interface([]IMethod{{Name: "M", Sig: sig}}, []Type{})

	plain := T.NewNamed("Plain", 0)
	T.SetUnderlying(plain, T.Struct([]Field{{Name: "n", Type: Int}}))
	T.AddMethod(plain, Method{Name: "M", Func: 7, Sig: sig, Own: 1})

	low := T.NewNamed("Low", 0)
	T.SetUnderlying(low, T.Struct([]Field{{Name: "k", Type: Int}}))
	T.AddMethod(low, Method{Name: "M", Func: 3, Sig: sig})
	mid := T.NewNamed("Mid", 0)
	T.SetUnderlying(mid, T.Struct([]Field{{Name: "Low", Type: low, Embedded: true}}))

	box, p := c.generic("Box")
	T.SetUnderlying(box, T.Struct([]Field{{Name: "v", Type: p}}))
	T.AddMethod(box, Method{Name: "M", Func: 9, Sig: sig, Own: 1, Generic: true})
	inst := T.Instance(box, []Type{Int})

	hidden := T.NewNamed("Hidden", 0)
	T.SetUnderlying(hidden, T.Struct([]Field{{Name: "Box", Type: inst, Embedded: true}, {Name: "Mid", Type: mid, Embedded: true}}))
	twice := T.NewNamed("Twice", 0)
	T.SetUnderlying(twice, T.Struct([]Field{{Name: "Plain", Type: plain, Embedded: true}, {Name: "Low", Type: low, Embedded: true}}))

	// What the lowerer does for every instance that the program uses.
	for _, m := range T.Methods(inst) {
		T.BindMethod(inst, m)
	}
	B := T.Backend()

	for _, x := range []Type{plain, inst} {
		sel := B.Lookup(x, "M")
		if sel.Kind != MethodSel || sel.Method.Func != -1 || sel.Method.Sig != Invalid || sel.Method.Own != 1 {
			t.Errorf("`%s` has `M` with function %d after the checker, want the name alone", B.String(x), sel.Method.Func)
		}
		if len(B.Methods(x)) != 0 {
			t.Errorf("`%s` lists a method that has no function", B.String(x))
		}
		if B.Implements(x, asked).Kind == NoFlaw {
			t.Errorf("`%s` implements an interface with a method that has type parameters of its own", B.String(x))
		}
	}
	for _, f := range B.MethodFuncs() {
		if f == 7 || f == 9 {
			t.Errorf("the function of a template is listed among the functions of methods")
		}
	}
	if B.Implements(hidden, asked).Kind == NoFlaw {
		t.Errorf("a method with type parameters of its own does not hide the method of a field embedded deeper")
	}
	if B.Implements(twice, asked).Kind == NoFlaw {
		t.Errorf("a method with type parameters of its own does not make a method at its depth ambiguous")
	}
	if B.Implements(mid, asked).Kind != NoFlaw {
		t.Errorf("a type that has the method through an embedded field does not implement the interface")
	}
}

// TestInstanceOverParamReadLater covers the order of a list of type parameters: an
// instance over a parameter whose constraint is read later, as `Hook[F]` in
// `[G Hook[F], F Tock? | Tick?]`, is what it is when the constraint is read first.
func TestInstanceOverParamReadLater(t *testing.T) {
	made := func(before bool) (bool, bool) {
		c := newConstraints()
		T := &c.T
		hook, p := c.generic("Hook")
		T.SetUnderlying(hook, T.Func([]Type{p}, []Mode{ModeDefault}, []bool{false}, false, c.none))
		user, q := c.generic("User")
		T.SetUnderlying(user, T.Struct([]Field{{Name: "f", Type: T.Instance(hook, []Type{q})}}))
		step := T.Mutating(T.Func([]Type{}, []Mode{}, []bool{}, false, c.none))
		tock, tick := named(T, "Tock", step), named(T, "Tick", step)
		set := T.Constraint([]IMethod{}, []Term{{Type: T.Optional(tock)}, {Type: T.Optional(tick)}}, ConsOnly)
		f := T.NewParam("F", 0)
		if !before {
			T.SetConstraint(f, set)
		}
		direct, nested := T.Instance(hook, []Type{f}), T.Instance(user, []Type{f})
		if before {
			T.SetConstraint(f, set)
		}
		return T.ParamReads(T.Underlying(direct), 0), T.ParamReads(T.Underlying(T.Field(nested, 0).Type), 0)
	}
	for _, before := range []bool{false, true} {
		direct, nested := made(before)
		if !direct || !nested {
			t.Errorf("with the instance made before the constraint is read: %v, `Hook[F]` says that it only reads: %v, and the field of `User[F]`: %v; want true for both", before, direct, nested)
		}
	}
}

// TestLendsMutating covers what a parameter is handed of a value that holds a
// `mutating func`: the function where it stands, or one that is wrapped on the way and
// is the call's own.
func TestLendsMutating(t *testing.T) {
	c := newConstraints()
	T := &c.T
	step := T.Mutating(T.Func([]Type{}, []Mode{}, []bool{}, false, c.none))
	tock, tick := named(T, "Tock", step), named(T, "Tick", step)
	top := c.param("G", T.Constraint([]IMethod{}, []Term{{Type: tock}, {Type: tick}}, ConsOnly))
	in := c.param("F", T.Constraint([]IMethod{}, []Term{{Type: T.Optional(tock)}, {Type: T.Optional(tick)}}, ConsOnly))
	for i, r := range []struct {
		from, to Type
		want     bool
	}{
		{tock, step, true},
		{top, top, true},
		{in, in, true},
		{in, T.Optional(step), true},
		{T.Optional(top), T.Optional(top), true},
		{top, T.Optional(top), false},
		{tock, T.Optional(tock), false},
		{top, Int, false},
		{Int, top, false},
	} {
		if got := T.LendsMutating(r.from, r.to); got != r.want {
			t.Errorf("rule %d: a `%s` lent as a `%s`: %v, want %v", i, T.String(r.from), T.String(r.to), got, r.want)
		}
	}
}
