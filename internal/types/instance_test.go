package types

import (
	"runtime/debug"
	"testing"
)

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
	if !T.GivenUp(deep) || T.NumFields(deep) != 0 || T.Deep() != deep {
		t.Errorf("an instance with a type argument past the limit is made, or is not noted")
	}
	held := T.Instance(box, []Type{Int})
	if T.GivenUp(held) || T.NumFields(held) != 1 {
		t.Errorf("an instance is not made after another passed the limit")
	}
	T.NextDeep()
	if T.Deep() != Invalid {
		t.Errorf("an instance that passed the limit is told of twice")
	}
}

// TestInstanceThatHoldsOneOfItself covers an instance that asks, while it is made, for
// another one with itself as the type argument: that one is made when the first is.
func TestInstanceThatHoldsOneOfItself(t *testing.T) {
	c := newConstraints()
	T := &c.T
	list, e := c.generic("List")
	T.SetUnderlying(list, T.Struct([]Field{{Name: "items", Type: T.Slice(e)}}))
	tree, v := c.generic("Tree")
	kids := T.Instance(list, []Type{tree})
	T.SetUnderlying(tree, T.Struct([]Field{{Name: "value", Type: v}, {Name: "kids", Type: kids}}))
	if !T.Expanded(kids) {
		t.Errorf("`List[Tree[T]]` waits after `Tree` is declared")
	}
	// Every type is declared now, and the program asks for one instance.
	of := T.Instance(tree, []Type{Int})
	held := T.Field(of, 1).Type
	if !T.Expanded(held) || T.NumFields(held) != 1 || T.Field(held, 0).Type != T.Slice(of) {
		t.Errorf("`List[Tree[int]]` is not made with `Tree[int]`")
	}
	if led := T.AskedAfter(held); len(led) != 2 || led[0] != of || led[1] != held {
		t.Errorf("`List[Tree[int]]` is not asked for by `Tree[int]`")
	}
}

// turning declares a type that asks for two instances of itself, whose type arguments
// change places and never grow: `count` of them give one instance for each order.
func turning(c *constraints, count int) Type {
	T := &c.T
	params := []Type{}
	for i := 0; i < count; i++ {
		params = append(params, c.param(string(rune('A'+i)), T.Interface([]IMethod{}, []Type{})))
	}
	turn := T.NewNamed("Turn", 0)
	T.SetTypeParams(turn, params)
	// The first two change places, and all move on by one.
	swapped, moved := []Type{params[1], params[0]}, []Type{}
	for i := range params {
		if i > 1 {
			swapped = append(swapped, params[i])
		}
		moved = append(moved, params[(i+1)%len(params)])
	}
	T.SetUnderlying(turn, T.Struct([]Field{{Name: "a", Type: T.Slice(T.Instance(turn, swapped))}, {Name: "b", Type: T.Slice(T.Instance(turn, moved))}}))
	return turn
}

// TestInstancesInARow covers instances that ask for one another with type arguments that
// change places and never grow: all are made, up to a number that one may lead to.
func TestInstancesInARow(t *testing.T) {
	few := newConstraints()
	turning(&few, 6)
	if n := few.T.NumInstances(); n != 719 || few.T.Deep() != Invalid {
		t.Errorf("%d instances are made of a type with six type parameters, want 719", n)
	}
	for i := 0; i < few.T.NumInstances(); i++ {
		// Most of them are more than maxRow after the first, and waited for their turn.
		x := few.T.InstanceAt(i)
		want := few.T.Subst(few.T.Underlying(few.T.Origin(x)), few.T.TypeParams(x), few.T.TypeArgs(x))
		if !few.T.Expanded(x) || few.T.Underlying(x) != want {
			t.Fatalf("%s is made of %s, want %s", few.T.String(x), few.T.String(few.T.Underlying(x)), few.T.String(want))
		}
	}
	// The row of the next ones is thousands long: they are not made each inside the other.
	defer debug.SetMaxStack(debug.SetMaxStack(16 << 20))
	many := newConstraints()
	T := &many.T
	turn := turning(&many, 10)
	if T.Deep() == Invalid {
		t.Errorf("no limit is met by %d instances", T.NumInstances())
	}
	if n := T.NumInstances(); n > 3*MaxLed {
		t.Errorf("%d instances are made before the limit is met", n)
	}
	if T.GivenUp(turn) || len(T.AllDeep()) != 1 || T.Deep() != Invalid {
		t.Errorf("the limit is noted more than once for one declaration")
	}
	if circles := T.Endless(); len(circles) > 0 {
		t.Errorf("a type whose type arguments only change places is said to have no end")
	}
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

// TestInstanceMadeAgain covers what an instance says of a parameter of a function type
// when a type that decides it is known only after the instance is made: `func(Box[T])` in
// `User[Step]`, where `Box[Step]` waits for `Step`. The instance is made again then, and a
// type that is declared over it has what it has.
func TestInstanceMadeAgain(t *testing.T) {
	c := newConstraints()
	T := &c.T
	box, p := c.generic("Box")
	T.SetUnderlying(box, T.Optional(p))
	user, q := c.generic("User")
	held := T.Instance(box, []Type{q})
	T.SetUnderlying(user, T.Struct([]Field{{Name: "f", Type: T.Func([]Type{held}, []Mode{ModeDefault}, []bool{false}, false, c.none)}}))
	outer, r := c.generic("Outer")
	T.SetUnderlying(outer, T.Struct([]Field{{Name: "u", Type: T.Instance(user, []Type{r})}}))

	step := T.NewNamed("Step", 0)
	of := T.Instance(user, []Type{T.Pointer(step)})
	direct, nested := T.Instance(user, []Type{step}), T.Instance(outer, []Type{step})
	// The box is asked for after them, so it is made after them as well.
	T.Instance(box, []Type{step})
	over := T.NewNamed("Over", 0)
	T.SetUnderlying(over, direct)
	before := T.NumInstances()
	T.SetUnderlying(step, T.Mutating(T.Func([]Type{}, []Mode{}, []bool{}, false, c.none)))
	for _, x := range []Type{direct, T.Field(nested, 0).Type, over} {
		if f := T.Field(x, 0).Type; !T.ParamReads(f, 0) {
			t.Errorf("the field `f` of `%s` is `%s` without the mark of a parameter that is only read", T.String(x), T.String(f))
		}
	}
	if !T.Expanded(of) {
		t.Errorf("an instance waits for a type that its type argument only points at")
	}
	if n := T.NumInstances(); n != before {
		t.Errorf("%d instances are added when one is made again", n-before)
	}
}

// TestInstanceMadeAgainEnds covers two instances whose marks ask about each other: they
// are made again a few times, and no more.
func TestInstanceMadeAgainEnds(t *testing.T) {
	c := newConstraints()
	T := &c.T
	tick, p := c.generic("Tick")
	T.SetUnderlying(tick, T.Mutating(T.Func([]Type{p}, []Mode{ModeDefault}, []bool{false}, false, c.none)))
	f := T.NewParam("F", 0)
	form := T.Mutating(T.Func([]Type{f}, []Mode{ModeDefault}, []bool{false}, false, c.none))
	of := T.Instance(tick, []Type{f})
	T.SetConstraint(f, T.Constraint([]IMethod{}, []Term{{Type: of}, {Type: form}}, ConsOnly))
	if !T.Expanded(of) || T.Underlying(of) == Invalid {
		t.Errorf("`Tick[F]` is not made in the constraint of `F`")
	}
}

// TestCleanupMethodDeclaredLater covers an instance that asked what a type is built as
// before the cleanup method of that type was declared.
func TestCleanupMethodDeclaredLater(t *testing.T) {
	for _, before := range []bool{true, false} {
		c := newConstraints()
		T := &c.T
		sig := T.Func([]Type{}, []Mode{}, []bool{}, false, c.none)
		rows, p := c.generic("Rows")
		T.SetUnderlying(rows, T.Slice(p))
		if before {
			T.AddMethod(rows, Method{Name: Cleanup, Sig: sig, Mode: ModeInout})
		}
		hold, q := c.generic("Hold")
		T.SetUnderlying(hold, T.Struct([]Field{{Name: "f", Type: T.Func([]Type{q}, []Mode{ModeInout}, []bool{false}, false, c.none)}}))
		r := c.param("R", T.Constraint([]IMethod{}, []Term{{Type: T.Instance(rows, []Type{Int})}}, ConsOnly))
		x := T.Instance(hold, []Type{r})
		if !before {
			T.AddMethod(rows, Method{Name: Cleanup, Sig: sig, Mode: ModeInout})
		}
		T.MethodsDeclared()
		f := T.Field(x, 0).Type
		if want := T.Subst(T.Field(hold, 0).Type, []Type{q}, []Type{r}); f != want {
			t.Errorf("with the method declared before the instance is made: %v, the field is `%s`, want `%s`", before, T.String(f), T.String(want))
		}
		// The table of the passes after the checker has methods of its own, and no
		// instance is made again there.
		B := T.Backend()
		if B.NumTypes() != T.NumTypes() {
			t.Errorf("the table of the passes after the checker has %d types, want %d", B.NumTypes(), T.NumTypes())
		}
	}
}

// TestGivenUp covers a declaration that asks for larger and larger instances of itself:
// it is made of nothing with all of its instances, and what holds one keeps its own.
func TestGivenUp(t *testing.T) {
	c := newConstraints()
	T := &c.T
	user := T.NewNamed("User", 0)
	grow, p := c.generic("Grow")
	early := T.Instance(grow, []Type{Int})
	over := T.NewNamed("Over", 0)
	T.SetUnderlying(over, early)
	T.SetUnderlying(user, T.Struct([]Field{{Name: "g", Type: early}, {Name: "n", Type: Int}}))
	T.SetUnderlying(grow, T.Struct([]Field{{Name: "next", Type: T.Optional(T.Pointer(T.Instance(grow, []Type{T.Slice(p)})))}}))
	if T.Expanded(early) || !T.GivenUp(early) || T.NumInstances() != 2 {
		t.Errorf("an instance of a type that has no end is made")
	}
	if circles := T.Endless(); len(circles) != 1 || len(circles[0]) != 1 || circles[0][0].In != grow || !circles[0][0].Grows {
		t.Fatalf("`Grow` is not refused for asking for itself")
	}
	late := T.Instance(grow, []Type{String})
	for _, x := range []Type{grow, early, over, late, T.Slice(late), T.Optional(T.Pointer(over)), T.Map(String, early)} {
		if !T.GivenUp(x) {
			t.Errorf("`%s` is not given up", T.String(x))
		}
	}
	for _, x := range []Type{user, Int, T.Slice(user), T.Slice(p)} {
		if T.GivenUp(x) {
			t.Errorf("`%s` is given up", T.String(x))
		}
	}
	if T.NumFields(user) != 2 || T.NumFields(early) != 0 || T.NumFields(over) != 0 || T.NumFields(late) != 0 {
		t.Errorf("`User` has %d fields, want 2, and the instances of `Grow` have %d, %d and %d, want none", T.NumFields(user), T.NumFields(early), T.NumFields(over), T.NumFields(late))
	}
	for i := 0; i < T.NumInstances(); i++ {
		if !T.Expanded(T.InstanceAt(i)) {
			t.Fatalf("`%s` waits for ever", T.String(T.InstanceAt(i)))
		}
	}
	holder := T.NewNamed("Holder", 0)
	T.SetUnderlying(holder, T.Struct([]Field{{Name: "User", Type: user, Embedded: true}}))
	if T.EmbedsGivenUp(holder) {
		t.Errorf("a type that embeds one with a sound list of names is said to embed one that was given up")
	}
	deeper := T.NewNamed("Deeper", 0)
	T.SetUnderlying(deeper, T.Struct([]Field{{Name: "Over", Type: over, Embedded: true}}))
	T.SetUnderlying(holder, T.Struct([]Field{{Name: "Deeper", Type: deeper, Embedded: true}}))
	if !T.EmbedsGivenUp(holder) {
		t.Errorf("a type that embeds one that was given up, two deep, is not said to")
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

// TestQuestionsOnATypeThatHoldsItself covers the questions that follow what a value holds,
// asked of a type that holds itself in place: `type Ring Pair[Ring]` where a `Pair[T]` holds
// two of `T`. Such a type is refused once every type is known. Until then each question has
// an end, and an answer that leads to no message.
func TestQuestionsOnATypeThatHoldsItself(t *testing.T) {
	c := newConstraints()
	T := &c.T
	pair, p := c.generic("Pair")
	T.SetUnderlying(pair, T.Struct([]Field{{Name: "a", Type: p}, {Name: "b", Type: p}}))
	ring := T.NewNamed("Ring", 0)
	T.SetUnderlying(ring, T.Struct([]Field{{Name: "own", Type: T.Instance(pair, []Type{ring})}, {Name: "n", Type: Int}}))
	many := T.Interface([]IMethod{}, []Type{Int, ring})
	for _, x := range []Type{ring, T.Instance(pair, []Type{ring}), T.Optional(ring), T.Array(ring, 3), many, T.Result(ring, c.none)} {
		if !T.IsCopy(x) || !T.MayCopy(x) {
			t.Errorf("a value of %s is moved, before its declaration is refused", T.String(x))
		}
		if T.CarriesError(x) || T.MayBeResult(x) != Invalid || T.HoldsCell(x) || T.HasZero(x) || T.HoldsDynamic(x) || T.HoldsCleanup(x) || T.ZeroCleans(x) || T.NeedsDrop(x) {
			t.Errorf("something is said of what %s holds, before its declaration is refused", T.String(x))
		}
	}
	// What only leads to such a type holds none of it, and what a type holds twice is no
	// circle.
	slice := T.Slice(ring)
	if T.IsCopy(slice) || !T.NeedsDrop(slice) {
		t.Errorf("a slice of a type that holds itself is no slice any more")
	}
	twice := T.Instance(pair, []Type{T.Instance(pair, []Type{T.Slice(Int)})})
	if T.IsCopy(twice) || !T.HasZero(twice) || !T.NeedsDrop(twice) {
		t.Errorf("%s is taken for a type that holds itself", T.String(twice))
	}
}

// TestRestsOn covers the way from a type that waits for itself back to that type.
func TestRestsOn(t *testing.T) {
	c := newConstraints()
	T := &c.T
	up, p := c.generic("Up")
	down, q := c.generic("Down")
	both, r := c.generic("Both")
	T.SetUnderlying(both, T.Struct([]Field{{Name: "v", Type: r}}))
	T.SetUnderlying(up, T.Instance(down, []Type{T.Slice(p)}))
	T.SetUnderlying(down, T.Instance(both, []Type{T.Instance(up, []Type{Int})}))
	_ = q
	seen := map[Type]bool{}
	for x := T.RestsOn(up); x != up; x = T.RestsOn(x) {
		if x == Invalid || seen[x] {
			t.Fatalf("the way from `Up` does not lead back to it")
		}
		seen[x] = true
	}
	if got := T.RestsOn(both); got != Invalid {
		t.Errorf("a type that is known waits for %s", T.String(got))
	}
}
