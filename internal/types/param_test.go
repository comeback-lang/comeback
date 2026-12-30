package types

import (
	"strings"
	"testing"
)

// constraints is what the tests below share: a table with some declared types and the
// three predeclared constraints.
type constraints struct {
	T          Table
	none       Type // the results of a function that returns nothing
	comparable Type
	copyable   Type
	cloneable  Type
	celsius    Type // type Celsius int
	handle     Type // type Handle int, with a cleanup method
	names      Type // type Names []string
	number     Type // interface{ int | float64 }, a closed union
}

func newConstraints() constraints {
	c := constraints{T: New()}
	T := &c.T
	c.none = T.Tuple([]Type{})
	c.comparable = T.Constraint([]IMethod{}, []Term{}, ConsComparable|ConsOnly)
	c.copyable = T.Constraint([]IMethod{}, []Term{}, ConsCopyable|ConsOnly)
	c.cloneable = T.Constraint([]IMethod{}, []Term{}, ConsCloneable|ConsOnly)
	c.celsius = T.NewNamed("Celsius", 0)
	T.SetUnderlying(c.celsius, Int)
	c.handle = T.NewNamed("Handle", 0)
	T.SetUnderlying(c.handle, Int)
	T.AddMethod(c.handle, Method{Name: Cleanup, Mode: ModeInout, Func: 1})
	c.names = T.NewNamed("Names", 0)
	T.SetUnderlying(c.names, T.Slice(String))
	c.number = T.Interface([]IMethod{}, []Type{Int, Float64})
	return c
}

// param makes a type parameter with a constraint.
func (c *constraints) param(name string, constraint Type) Type {
	p := c.T.NewParam(name, 0)
	c.T.SetConstraint(p, constraint)
	return p
}

func TestConstraintIdentity(t *testing.T) {
	c := newConstraints()
	T := &c.T
	if T.Constraint([]IMethod{}, []Term{{Type: Int}, {Type: Float64}}, 0) != c.number {
		t.Errorf("a constraint without `~` and without flags is not the union of the same members")
	}
	tilde := T.Constraint([]IMethod{}, []Term{{Type: Int, Tilde: true}, {Type: Float64}}, ConsOnly)
	if tilde == c.number || tilde != T.Constraint([]IMethod{}, []Term{{Type: Float64}, {Type: Int, Tilde: true}}, ConsOnly) {
		t.Errorf("`~int | float64` is the union, or depends on the order of its terms")
	}
	if tilde == T.Constraint([]IMethod{}, []Term{{Type: Int}, {Type: Float64, Tilde: true}}, ConsOnly) {
		t.Errorf("`~int | float64` and `int | ~float64` are one type")
	}
	if c.comparable == c.copyable || c.comparable == T.Interface([]IMethod{}, []Type{}) {
		t.Errorf("the predeclared constraints are not types of their own")
	}
	if !T.IsConstraintOnly(tilde) || !T.IsConstraintOnly(c.comparable) || T.IsConstraintOnly(c.number) {
		t.Errorf("which interfaces are constraints only is wrong")
	}
	if got := T.TermAt(tilde, 0); !got.Tilde || got.Type != Int || T.TermAt(tilde, 1).Tilde {
		t.Errorf("the terms of `~int | float64` lost their marks")
	}
	for _, s := range []struct {
		typ  Type
		want string
	}{
		{c.comparable, "comparable"},
		{c.copyable, "copyable"},
		{c.cloneable, "cloneable"},
		{tilde, "interface{ ~int | float64 }"},
		{T.Constraint([]IMethod{}, []Term{{Type: String, Tilde: true}}, ConsComparable|ConsOnly), "interface{ comparable; ~string }"},
		{T.Slice(c.param("E", c.cloneable)), "[]E"},
	} {
		if got := T.String(s.typ); got != s.want {
			t.Errorf("a type is written %q, want %q", got, s.want)
		}
	}
	a, b := T.NewParam("T", 0), T.NewParam("T", 0)
	if a == b || T.Slice(a) == T.Slice(b) || T.Slice(a) != T.Slice(a) {
		t.Errorf("two type parameters of one name are one type, or a slice of one is not interned")
	}
}

func TestTerms(t *testing.T) {
	c := newConstraints()
	T := &c.T
	ints, texts := Term{Type: Int, Tilde: true}, Term{Type: String, Tilde: true}
	for _, s := range []struct {
		name string
		term Term
		typ  Type
		want bool
	}{
		{"int in ~int", ints, Int, true},
		{"Celsius in ~int", ints, c.celsius, true},
		{"Celsius in int", Term{Type: Int}, c.celsius, false},
		{"Celsius in Celsius", Term{Type: c.celsius}, c.celsius, true},
		{"a type with a cleanup method in ~int", ints, c.handle, false},
		{"a type with a cleanup method in its own term", Term{Type: c.handle}, c.handle, true},
		{"Names in ~[]string", Term{Type: T.Slice(String), Tilde: true}, c.names, true},
		{"string in ~int", ints, String, false},
		{"a type parameter in ~int", ints, c.param("P", T.Constraint([]IMethod{}, []Term{ints}, ConsOnly)), false},
	} {
		if got := T.Covers(s.term, s.typ); got != s.want {
			t.Errorf("%s: %v, want %v", s.name, got, s.want)
		}
	}
	same := func(a []Term, b []Term) bool {
		if len(a) != len(b) {
			return false
		}
		for i := range a {
			if a[i] != b[i] {
				return false
			}
		}
		return true
	}
	if got := T.Normalize([]Term{{Type: c.celsius}, ints, {Type: Int}, texts, ints, {Type: c.handle}}); !same(got, []Term{ints, texts, {Type: c.handle}}) {
		t.Errorf("Normalize gave %v", got)
	}
	for _, s := range []struct {
		name string
		a    []Term
		b    []Term
		want []Term
	}{
		{"~int and int", []Term{ints, texts}, []Term{{Type: Int}}, []Term{{Type: Int}}},
		{"~int and Celsius", []Term{ints}, []Term{{Type: c.celsius}, {Type: String}}, []Term{{Type: c.celsius}}},
		{"~int and ~int", []Term{ints, texts}, []Term{texts, {Type: Float64}}, []Term{texts}},
		{"nothing in common", []Term{ints}, []Term{texts}, []Term{}},
		{"a cleanup method keeps a type out of ~int", []Term{ints}, []Term{{Type: c.handle}}, []Term{}},
	} {
		if got := T.Intersect(s.a, s.b); !same(got, s.want) {
			t.Errorf("%s: %v, want %v", s.name, got, s.want)
		}
		if got := T.Intersect(s.b, s.a); !same(got, s.want) {
			t.Errorf("%s, the other way around: %v, want %v", s.name, got, s.want)
		}
	}
}

func TestSubst(t *testing.T) {
	c := newConstraints()
	T := &c.T
	anyType := T.Interface([]IMethod{}, []Type{})
	p, q := c.param("T", anyType), c.param("U", anyType)
	params := []Type{p, q}
	args := []Type{Int, T.Slice(String)}
	less := T.Func([]Type{p}, []Mode{}, []bool{}, false, T.Tuple([]Type{Bool}))
	grow := T.Func([]Type{p, T.Slice(q)}, []Mode{ModeInout, ModeSink}, []bool{true, false}, true, T.Tuple([]Type{q}))
	for _, s := range []struct {
		name string
		typ  Type
		want Type
	}{
		{"the parameter", p, Int},
		{"a type without parameters", T.Map(String, c.celsius), T.Map(String, c.celsius)},
		{"a declared type", c.names, c.names},
		{"a slice", T.Slice(p), T.Slice(Int)},
		{"an array", T.Array(p, 4), T.Array(Int, 4)},
		{"a map", T.Map(p, q), T.Map(Int, T.Slice(String))},
		{"a pointer to an optional", T.Pointer(T.Optional(q)), T.Pointer(T.Optional(T.Slice(String)))},
		{"a result", T.Result(p, c.celsius), T.Result(Int, c.celsius)},
		{"a raw pointer", T.Raw(p), T.Raw(Int)},
		{"a cell", T.Cell(p), T.Cell(Int)},
		{"a room", T.Room(p), T.Room(Int)},
		{"a struct", T.Struct([]Field{{Name: "v", Type: p, Pkg: 2}, {Name: "E", Type: q, Embedded: true}}),
			T.Struct([]Field{{Name: "v", Type: Int, Pkg: 2}, {Name: "E", Type: T.Slice(String), Embedded: true}})},
		{"a function", less, T.Func([]Type{Int}, []Mode{}, []bool{}, false, T.Tuple([]Type{Bool}))},
		{"a function with modes", grow, T.Func([]Type{Int, T.Slice(T.Slice(String))}, []Mode{ModeInout, ModeSink}, []bool{true, false}, true, T.Tuple([]Type{T.Slice(String)}))},
		{"a mutating function", T.Mutating(less), T.Mutating(T.Func([]Type{Int}, []Mode{}, []bool{}, false, T.Tuple([]Type{Bool})))},
		{"an interface", T.Constraint([]IMethod{{Name: "Less", Sig: less, Mode: ModeInout}}, []Term{{Type: T.Slice(p), Tilde: true}}, ConsComparable|ConsOnly),
			T.Constraint([]IMethod{{Name: "Less", Sig: T.Func([]Type{Int}, []Mode{}, []bool{}, false, T.Tuple([]Type{Bool})), Mode: ModeInout}}, []Term{{Type: T.Slice(Int), Tilde: true}}, ConsComparable|ConsOnly)},
	} {
		if got := T.Subst(s.typ, params, args); got != s.want {
			t.Errorf("%s: got `%s`, want `%s`", s.name, T.String(got), T.String(s.want))
		}
	}
	if !T.Mentions(T.Map(String, T.Slice(q))) || T.Mentions(T.Map(String, c.names)) || !T.Mentions(grow) {
		t.Errorf("Mentions is wrong")
	}
	if other := c.param("V", anyType); T.Subst(T.Slice(other), params, args) != T.Slice(other) {
		t.Errorf("a parameter of another declaration was replaced")
	}
	if got := T.Subst(grow, params, args); T.ParamMode(got, 0) != ModeInout || !T.ParamWhole(got, 0) || T.ParamMode(got, 1) != ModeSink || !T.Variadic(got) {
		t.Errorf("substitution lost the modes of a function type")
	}
}

func TestParamPredicates(t *testing.T) {
	c := newConstraints()
	T := &c.T
	anyType := T.Interface([]IMethod{}, []Type{})
	text := T.Func([]Type{}, []Mode{}, []bool{}, false, T.Tuple([]Type{String}))
	terms := func(flags uint8, list ...Term) Type {
		return T.Constraint([]IMethod{}, list, flags|ConsOnly)
	}
	for _, s := range []struct {
		name       string
		constraint Type
		copies     bool
		compares   bool
		zero       bool
		clones     bool
		drops      bool
	}{
		{"any", anyType, false, false, false, false, true},
		{"methods alone", T.Interface([]IMethod{{Name: "String", Sig: text}}, []Type{}), false, false, false, false, true},
		{"comparable", c.comparable, false, true, false, false, true},
		{"copyable", c.copyable, true, false, false, true, true},
		{"cloneable", c.cloneable, false, false, false, true, true},
		{"numbers", terms(0, Term{Type: Int, Tilde: true}, Term{Type: Float64, Tilde: true}), true, true, true, true, false},
		{"numbers as a union", c.number, true, true, true, true, false},
		{"numbers and strings", terms(0, Term{Type: Int, Tilde: true}, Term{Type: String, Tilde: true}), true, true, true, true, true},
		{"slices", terms(0, Term{Type: T.Slice(Int), Tilde: true}), false, false, true, true, true},
		{"a number or a slice", terms(0, Term{Type: Int}, Term{Type: T.Slice(Int)}), false, false, true, true, true},
		{"a type with a cleanup method", terms(0, Term{Type: c.handle}), false, true, false, false, true},
		{"pointers", terms(0, Term{Type: T.Pointer(Int), Tilde: true}), false, false, false, true, true},
		{"functions", terms(0, Term{Type: text, Tilde: true}), false, false, false, false, true},
		// A term that the rest of the constraint bars stands for no type: what is left
		// says what the parameter is.
		{"slices or numbers that compare", terms(ConsComparable, Term{Type: T.Slice(Int), Tilde: true}, Term{Type: Int, Tilde: true}), true, true, true, true, false},
		{"slices or strings that are copied", terms(ConsCopyable, Term{Type: T.Slice(Int)}, Term{Type: String}), true, true, true, true, true},
		// No type is in this set, which the checker refuses: the strict answers.
		{"slices that compare", terms(ConsComparable, Term{Type: T.Slice(Int), Tilde: true}), false, true, false, false, true},
		// What a term that mentions a type parameter admits is not known here.
		{"arrays of a parameter that are copied", terms(ConsCopyable, Term{Type: T.Array(c.param("E", T.Interface([]IMethod{}, []Type{})), 2), Tilde: true}), true, false, false, true, true},
	} {
		p := c.param("T", s.constraint)
		if T.IsCopy(p) != s.copies || T.Comparable(p) != s.compares || T.HasZero(p) != s.zero || T.Cloneable(p) != s.clones || T.NeedsDrop(p) != s.drops {
			t.Errorf("%s: copy %v, comparable %v, zero %v, cloneable %v, needs drop %v", s.name, T.IsCopy(p), T.Comparable(p), T.HasZero(p), T.Cloneable(p), T.NeedsDrop(p))
		}
		if T.HasCleanup(p) {
			t.Errorf("%s: a type parameter has no cleanup method of its own", s.name)
		}
		if why := T.WhyMoves(p); !T.IsCopy(p) && !strings.HasPrefix(why, "`T` stands for any type its constraint admits, and ") {
			t.Errorf("%s: WhyMoves does not say why a `T` is moved: %s", s.name, why)
		}
	}
	// What holds a type parameter is as strict as the parameter.
	open, copies, clones := c.param("T", anyType), c.param("C", c.copyable), c.param("K", c.cloneable)
	if T.IsCopy(T.Array(open, 2)) || !T.IsCopy(T.Array(copies, 2)) || !T.IsCopy(T.Optional(copies)) || T.IsCopy(T.Slice(copies)) {
		t.Errorf("a type made of a type parameter is a copy type when the parameter is not, or the reverse")
	}
	if T.HasZero(T.Struct([]Field{{Name: "v", Type: copies}})) || !T.HasZero(T.Optional(open)) || !T.HasZero(T.Slice(open)) {
		t.Errorf("zero values of types made of a type parameter are wrong")
	}
	if !T.HoldsCleanup(T.Array(open, 2)) || T.HoldsCleanup(T.Array(copies, 2)) || !T.HoldsCleanup(clones) {
		t.Errorf("which types may hold a value with a cleanup method is wrong")
	}
	if T.Cloneable(T.Slice(open)) || !T.Cloneable(T.Array(copies, 2)) {
		t.Errorf("what `clone` accepts of types made of a type parameter is wrong")
	}
	// `cloneable` admits no type that holds a raw pointer, so a slice of such a
	// parameter is cloned; a copyable parameter may be a raw pointer, and a slice of
	// raw pointers is not cloned.
	if !T.Cloneable(T.Slice(clones)) || !T.Cloneable(T.Map(String, clones)) || !T.Cloneable(T.Struct([]Field{{Name: "v", Type: T.Slice(clones)}})) {
		t.Errorf("a slice, a map or a struct of a cloneable type parameter is not cloned")
	}
	if T.Cloneable(T.Slice(copies)) || T.HoldsRaw(clones) || !T.HoldsRaw(copies) {
		t.Errorf("a slice of a type parameter that may be a raw pointer is cloned")
	}
	if numbers := c.param("N", c.number); !T.Cloneable(T.Slice(numbers)) || !T.Comparable(T.Array(numbers, 3)) {
		t.Errorf("a slice of numbers is not cloned, or an array of them not compared")
	}
	if got := T.WhyMoves(open); got != "`T` stands for any type its constraint admits, and its constraint does not say `copyable`, so a `T` is moved" {
		t.Errorf("WhyMoves of a type parameter: %s", got)
	}
	if got := T.WhyMoves(T.Struct([]Field{{Name: "v", Type: open}})); got != "a `struct{ v T }` holds a value of a type parameter that may stand for a move type, which makes it a move type" {
		t.Errorf("WhyMoves of a struct that holds a type parameter: %s", got)
	}
}

func TestSatisfies(t *testing.T) {
	c := newConstraints()
	T := &c.T
	anyType := T.Interface([]IMethod{}, []Type{})
	text := T.Func([]Type{}, []Mode{}, []bool{}, false, T.Tuple([]Type{String}))
	method := func(on Type, name string, mode Mode, sig Type) {
		T.AddMethod(on, Method{Name: name, Mode: mode, Func: 1})
		T.SetMethodSig(on, name, sig)
	}
	method(c.celsius, "String", ModeDefault, text)
	loud := T.NewNamed("Loud", 0)
	T.SetUnderlying(loud, Int)
	method(loud, "String", ModeInout, text)
	stringer := T.Interface([]IMethod{{Name: "String", Sig: text}}, []Type{})
	changer := T.Interface([]IMethod{{Name: "String", Sig: text, Mode: ModeInout}}, []Type{})
	ints := Term{Type: Int, Tilde: true}
	integer := T.Constraint([]IMethod{}, []Term{ints}, ConsOnly)
	shown := T.Constraint([]IMethod{{Name: "String", Sig: text}}, []Term{ints}, ConsOnly)
	shapes := T.Interface([]IMethod{}, []Type{c.celsius, loud})
	listed := T.Interface([]IMethod{{Name: "String", Sig: text}}, []Type{c.celsius})
	raw := T.Raw(Int)
	cases := []struct {
		name       string
		arg        Type
		constraint Type
		want       UnmetKind
	}{
		{"int for any", Int, anyType, Met},
		{"a slice for any", T.Slice(Int), anyType, Met},
		{"an interface for any", stringer, anyType, Met},
		{"a result for any", T.Result(Int, c.celsius), anyType, UnmetResult},
		{"an optional of a result for any", T.Optional(T.Result(Int, c.celsius)), anyType, UnmetResult},
		{"int for ~int", Int, integer, Met},
		{"Celsius for ~int", c.celsius, integer, Met},
		{"string for ~int", String, integer, UnmetTerm},
		{"a type with a cleanup method for ~int", c.handle, integer, UnmetCleanup},
		{"a type with a cleanup method for its own term", c.handle, T.Constraint([]IMethod{}, []Term{ints, {Type: c.handle}}, ConsOnly), Met},
		{"int for the union", Int, c.number, Met},
		{"Celsius for the union", c.celsius, c.number, UnmetTerm},
		{"the union for itself", c.number, c.number, UnmetItself},
		{"a smaller union for the union", T.Interface([]IMethod{}, []Type{Int}), c.number, UnmetItself},
		{"another union for the union", T.Interface([]IMethod{}, []Type{Int, String}), c.number, UnmetTerm},
		{"int for comparable", Int, c.comparable, Met},
		{"a slice for comparable", T.Slice(Int), c.comparable, UnmetComparable},
		{"an interface for comparable", stringer, c.comparable, Met},
		{"a union of comparable members for comparable", c.number, c.comparable, Met},
		{"a union with a slice for comparable", T.Interface([]IMethod{}, []Type{Int, T.Slice(Int)}), c.comparable, UnmetComparable},
		{"int for copyable", Int, c.copyable, Met},
		{"a slice for copyable", T.Slice(Int), c.copyable, UnmetCopyable},
		{"a type with a cleanup method for copyable", c.handle, c.copyable, UnmetCopyable},
		{"a slice for cloneable", T.Slice(Int), c.cloneable, Met},
		{"a function for cloneable", text, c.cloneable, UnmetCloneable},
		{"a raw pointer for cloneable", raw, c.cloneable, UnmetRaw},
		{"a slice of raw pointers for cloneable", T.Slice(raw), c.cloneable, UnmetCloneable},
		{"a struct that holds a raw pointer for cloneable", T.Struct([]Field{{Name: "p", Type: raw}}), c.cloneable, UnmetRaw},
		{"a slice of raw pointers for cloneable", T.Slice(raw), c.cloneable, UnmetCloneable},
		{"a type with the method", c.celsius, stringer, Met},
		{"a type without the method", Int, stringer, UnmetMethod},
		{"a method that changes for one that reads", loud, stringer, UnmetMethod},
		{"a method that changes for one that may", loud, changer, Met},
		{"a term and a method", c.celsius, shown, Met},
		{"a term without the method", Int, shown, UnmetMethod},
		{"an interface that lists the method", stringer, stringer, Met},
		{"a union whose members have the method", shapes, stringer, UnmetMethod},
		{"a union that lists the method", listed, stringer, Met},
	}
	for _, s := range cases {
		if got := T.Satisfies(s.arg, s.constraint); got.Kind != s.want {
			t.Errorf("%s: %d, want %d", s.name, got.Kind, s.want)
		}
	}
	if got := T.Satisfies(loud, stringer); got.Flaw.Kind != MethodChanges || got.Flaw.Asked.Name != "String" {
		t.Errorf("a method that changes its receiver: flaw %d", got.Flaw.Kind)
	}
	if got := T.Satisfies(c.handle, integer); got.Term != ints {
		t.Errorf("the term a cleanup method keeps a type out of is not named")
	}

	// A type parameter as a type argument: its constraint must say as much.
	for _, s := range []struct {
		name string
		own  Type
		want Type
		kind UnmetKind
	}{
		{"any for any", anyType, anyType, Met},
		{"any for ~int", anyType, integer, UnmetTerm},
		{"~int for ~int", integer, integer, Met},
		{"int for ~int", T.Interface([]IMethod{}, []Type{Int}), integer, Met},
		{"~int for int", integer, T.Interface([]IMethod{}, []Type{Int}), UnmetTerm},
		{"~int for the union", integer, c.number, UnmetTerm},
		{"the union for the union", c.number, c.number, Met},
		{"the union for ~int | ~float64", c.number, T.Constraint([]IMethod{}, []Term{ints, {Type: Float64, Tilde: true}}, ConsOnly), Met},
		{"any for comparable", anyType, c.comparable, UnmetComparable},
		{"comparable for comparable", c.comparable, c.comparable, Met},
		{"copyable for comparable", c.copyable, c.comparable, UnmetComparable},
		{"numbers for comparable", c.number, c.comparable, Met},
		{"numbers for copyable", c.number, c.copyable, Met},
		{"numbers for cloneable", c.number, c.cloneable, Met},
		{"copyable for cloneable", c.copyable, c.cloneable, UnmetRaw},
		{"numbers that are copied for cloneable", T.Constraint([]IMethod{}, []Term{{Type: Int, Tilde: true}, {Type: String, Tilde: true}}, ConsOnly|ConsCopyable), c.cloneable, Met},
		{"cloneable for copyable", c.cloneable, c.copyable, UnmetCopyable},
		{"any for a method", anyType, stringer, UnmetMethod},
		{"the method for the method", stringer, stringer, Met},
		{"a method that may change for one that reads", changer, stringer, UnmetMethod},
		{"a method that reads for one that may change", stringer, changer, Met},
		{"terms with the method for the method", shown, stringer, Met},
		{"a union whose members have the method", shapes, stringer, UnmetMethod},
	} {
		p := c.param("P", s.own)
		if got := T.Satisfies(p, s.want); got.Kind != s.kind {
			t.Errorf("a type parameter, %s: %d, want %d", s.name, got.Kind, s.kind)
		}
	}
	if got := T.Satisfies(c.param("P", anyType), integer); !got.Open {
		t.Errorf("a type parameter without terms is not reported as open")
	}
	if got := T.Satisfies(c.param("P", c.number), integer); got.Term != (Term{Type: Float64}) {
		t.Errorf("the term a type parameter has too many of is not named")
	}

	// The constraint of an instantiation mentions the other type arguments.
	elem := c.param("E", anyType)
	slices := T.Constraint([]IMethod{}, []Term{{Type: T.Slice(elem), Tilde: true}}, ConsOnly)
	of := func(arg Type) Type {
		return T.Subst(slices, []Type{elem}, []Type{arg})
	}
	if got := T.Satisfies(c.names, of(String)); got.Kind != Met {
		t.Errorf("Names does not satisfy ~[]E with E string: %d", got.Kind)
	}
	if got := T.Satisfies(c.names, of(Int)); got.Kind != UnmetTerm {
		t.Errorf("Names satisfies ~[]E with E int: %d", got.Kind)
	}
}

// A constraint may name its own parameter, and two parameters may name each other. No
// type is in such a set, and every question about it ends, with the strict answer.
// TestReturnableAdmitsResults checks the one constraint that admits result types: every
// type satisfies it, a result type and a type parameter that may stand for one satisfy
// nothing else, and a value of such a parameter is stored in no interface value.
func TestReturnableAdmitsResults(t *testing.T) {
	c := newConstraints()
	T := &c.T
	anyType := T.Interface([]IMethod{}, []Type{})
	returnable := T.Constraint([]IMethod{}, []Term{}, ConsReturnable|ConsOnly)
	if got := T.String(returnable); got != "returnable" {
		t.Errorf("the constraint is written %q, want returnable", got)
	}
	failure := T.NewNamed("Failure", 0)
	T.SetUnderlying(failure, Int)
	result := T.Result(Int, failure)
	only := T.Result(c.none, failure)
	parsed := T.NewNamed("Parsed", 0)
	T.SetUnderlying(parsed, result)
	r := c.param("R", returnable)
	plain := c.param("T", anyType)
	for _, x := range []Type{Int, String, c.names, c.handle, anyType, T.Optional(Int), result, only, parsed, T.Optional(result), r, T.Optional(r), plain} {
		if u := T.Satisfies(x, returnable); u.Kind != Met {
			t.Errorf("%s does not satisfy returnable: %d", T.String(x), u.Kind)
		}
	}
	for _, x := range []Type{result, only, parsed, T.Optional(result), r, T.Optional(r)} {
		for _, constraint := range []Type{anyType, c.comparable, c.copyable, c.cloneable} {
			if u := T.Satisfies(x, constraint); u.Kind != UnmetResult {
				t.Errorf("%s against %s: %d, want a result that no other constraint admits", T.String(x), T.String(constraint), u.Kind)
			}
		}
		if !T.MayCarryError(x) {
			t.Errorf("%s may hold an error, and MayCarryError does not say so", T.String(x))
		}
		if f := T.Implements(x, anyType); f.Kind != HoldsError {
			t.Errorf("%s is stored in an interface value: %d", T.String(x), f.Kind)
		}
	}
	for _, x := range []Type{Int, c.names, plain, T.Optional(plain), T.Slice(r), T.Slice(result)} {
		if T.MayCarryError(x) {
			t.Errorf("%s holds no error as a whole, and MayCarryError says it may", T.String(x))
		}
	}
	if T.MayBeResult(r) != r || T.MayBeResult(T.Optional(r)) != r || T.MayBeResult(result) != Invalid || T.MayBeResult(plain) != Invalid {
		t.Errorf("MayBeResult does not name the type parameter with returnable, and that one alone")
	}
	if T.Comparable(r) || T.IsCopy(r) || T.Cloneable(r) {
		t.Errorf("a type parameter with returnable is compared, copied or cloned")
	}
}

func TestParamCycles(t *testing.T) {
	c := newConstraints()
	T := &c.T
	only := func(of Type, flags uint8) Type {
		return T.Constraint([]IMethod{}, []Term{{Type: of, Tilde: true}}, flags)
	}
	self := T.NewParam("T", 0)
	T.SetConstraint(self, only(T.Slice(self), 0))
	pair := T.NewParam("T", 0)
	T.SetConstraint(pair, only(T.Array(pair, 2), 0))
	node := T.NewParam("T", 0)
	T.SetConstraint(node, only(T.Struct([]Field{{Name: "next", Type: T.Optional(node)}}), 0))
	a, b := T.NewParam("A", 0), T.NewParam("B", 0)
	T.SetConstraint(a, only(T.Optional(b), 0))
	T.SetConstraint(b, only(T.Optional(a), 0))
	for _, p := range []Type{self, pair, node, a, b} {
		if T.IsCopy(p) && p != self {
			// Nothing says that a type of the set is a move type, and nothing that it
			// is a copy type: the question met itself.
			t.Errorf("`%s` with `%s`: a copy type", T.String(p), T.String(T.ParamConstraint(p)))
		}
		T.Comparable(p)
		T.HasZero(p)
		T.Cloneable(p)
		T.HoldsRaw(p)
		T.HoldsCell(p)
		T.LeadsOut(p)
		T.HoldsDynamic(p)
		T.ZeroCleans(p)
		// A slice keeps its values elsewhere, so the variable itself holds no cleanup
		// method; every other shape here may.
		if !T.NeedsDrop(p) || T.HoldsCleanup(p) == (p == self) {
			t.Errorf("`%s` with `%s`: no drop, or the wrong answer on a cleanup method", T.String(p), T.String(T.ParamConstraint(p)))
		}
		T.WhyMoves(p)
	}
	if T.IsCopy(self) || !T.Cloneable(T.Slice(c.param("N", c.number))) {
		t.Errorf("a slice of itself is a copy type, or the question left a mark behind")
	}
	if len(T.asking) != 0 {
		t.Errorf("%d questions were left open", len(T.asking))
	}
	// A declared type over a type parameter is as strict as the parameter.
	named := T.NewNamed("N", 0)
	T.SetUnderlying(named, c.param("C", c.copyable))
	if !T.IsCopy(named) || !T.Cloneable(named) || T.Comparable(named) {
		t.Errorf("a type declared as a copyable type parameter: copy %v, cloneable %v, comparable %v", T.IsCopy(named), T.Cloneable(named), T.Comparable(named))
	}
}

// A type of package `c` is in no `~U` term: the number under it differs by target.
func TestTypesOfCAndTerms(t *testing.T) {
	c := newConstraints()
	T := &c.T
	long := T.NewNamed("long", 0)
	T.SetUnderlying(long, Int64)
	T.SetOfC(long, CNumber)
	wide := Term{Type: Int64, Tilde: true}
	if T.Covers(wide, long) || !T.Covers(Term{Type: long}, long) {
		t.Errorf("`~int64` admits `c.long`, or its own term does not")
	}
	integer := T.Constraint([]IMethod{}, []Term{wide}, 0)
	if got := T.Satisfies(long, integer); got.Kind != UnmetOfC || got.Term != wide {
		t.Errorf("`c.long` for `~int64`: %d", got.Kind)
	}
	if got := T.Satisfies(long, T.Constraint([]IMethod{}, []Term{wide, {Type: long}}, 0)); got.Kind != Met {
		t.Errorf("`c.long` for `~int64 | c.long`: %d", got.Kind)
	}
	if !T.IsConstraintOnly(integer) {
		t.Errorf("an interface with a `~T` term is not a constraint only when the flag is left out")
	}
}

// Substitution may make two terms one type.
func TestSubstNormalizes(t *testing.T) {
	c := newConstraints()
	T := &c.T
	anyType := T.Interface([]IMethod{}, []Type{})
	p, q := c.param("T", anyType), c.param("U", anyType)
	ints := Term{Type: T.Slice(Int), Tilde: true}
	twice := T.Constraint([]IMethod{}, []Term{{Type: T.Slice(p), Tilde: true}, ints}, 0)
	if got := T.Subst(twice, []Type{p}, []Type{Int}); got != T.Constraint([]IMethod{}, []Term{ints}, 0) {
		t.Errorf("`~[]T | ~[]int` with T int is `%s`", T.String(got))
	}
	// A closed union keeps what is written: the one who makes the instance reports it.
	union := T.Interface([]IMethod{}, []Type{T.Slice(p), T.Slice(q)})
	if got := T.Subst(union, []Type{p, q}, []Type{Int, Int}); T.NumMembers(got) != 2 {
		t.Errorf("a union lost a member in substitution: `%s`", T.String(got))
	}
}

// TestParamOperations pins the questions that the checker asks about the operators, the
// conversions and the structure of a type parameter: each is answered for every type
// the parameter may stand for.
func TestParamOperations(t *testing.T) {
	c := newConstraints()
	T := &c.T
	set := func(terms ...Term) Type {
		return T.Constraint([]IMethod{}, terms, ConsOnly)
	}
	tilde := func(x Type) Term {
		return Term{Type: x, Tilde: true}
	}
	any := c.param("A", T.Interface([]IMethod{}, []Type{}))
	ints := c.param("I", set(tilde(Int), tilde(Int64)))
	unsigned := c.param("U", set(tilde(Uint8), tilde(Uint)))
	numbers := c.param("N", set(tilde(Int), tilde(Float64)))
	floats := c.param("F", set(tilde(Float32), tilde(Float64)))
	texts := c.param("S", set(tilde(String)))
	added := c.param("P", set(tilde(Int), tilde(String)))
	flags := c.param("B", set(tilde(Bool)))
	mixed := c.param("M", set(tilde(Int), tilde(Bool)))
	nested := c.param("Q", set(Term{Type: ints}, tilde(Uint8)))
	open := c.param("O", set(Term{Type: any}, tilde(Int)))
	type answers struct {
		boolean, integer, unsigned, float, numeric, text, adds, ordered bool
	}
	for _, s := range []struct {
		name string
		typ  Type
		want answers
	}{
		{"any", any, answers{}},
		{"~int | ~int64", ints, answers{integer: true, numeric: true, adds: true, ordered: true}},
		{"~uint8 | ~uint", unsigned, answers{integer: true, unsigned: true, numeric: true, adds: true, ordered: true}},
		{"~int | ~float64", numbers, answers{numeric: true, adds: true, ordered: true}},
		{"~float32 | ~float64", floats, answers{float: true, numeric: true, adds: true, ordered: true}},
		{"~string", texts, answers{text: true, adds: true, ordered: true}},
		{"~int | ~string", added, answers{adds: true, ordered: true}},
		{"~bool", flags, answers{boolean: true}},
		{"~int | ~bool", mixed, answers{}},
		{"I | ~uint8", nested, answers{integer: true, numeric: true, adds: true, ordered: true}},
		{"A | ~int", open, answers{}},
		{"int", Int, answers{integer: true, numeric: true, adds: true, ordered: true}},
	} {
		got := answers{T.IsBoolean(s.typ), T.IsInteger(s.typ), T.IsUnsigned(s.typ), T.IsFloat(s.typ), T.IsNumeric(s.typ), T.IsString(s.typ), T.Adds(s.typ), T.Ordered(s.typ)}
		if got != s.want {
			t.Errorf("%s: the kind questions answer %+v, want %+v", s.name, got, s.want)
		}
	}

	// The types a parameter stands for.
	for _, s := range []struct {
		name  string
		typ   Type
		want  []Type
		known bool
	}{
		{"any", any, []Type{}, false},
		{"~int | ~int64", ints, []Type{Int, Int64}, true},
		{"I | ~uint8", nested, []Type{Uint8, Int, Int64}, true},
		{"A | ~int", open, []Type{}, false},
		{"Celsius", c.celsius, []Type{c.celsius}, true},
	} {
		got, known := T.StandsFor(s.typ)
		same := known == s.known && len(got) == len(s.want)
		for _, w := range s.want {
			found := false
			for _, g := range got {
				found = found || g == w
			}
			same = same && found
		}
		if !same {
			t.Errorf("%s stands for %v (known %v), want %v (known %v)", s.name, got, known, s.want, s.known)
		}
	}

	// The one type that a parameter can stand for, also through another parameter.
	one := c.param("C1", set(Term{Type: c.celsius}))
	again := c.param("C2", set(Term{Type: one}))
	for _, s := range []struct {
		name string
		typ  Type
		want Type
	}{
		{"Celsius", c.celsius, c.celsius},
		{"int", Int, Int},
		{"C1", one, c.celsius},
		{"C2", again, c.celsius},
		{"~string", texts, texts},
		{"~int | ~int64", ints, ints},
		{"any", any, any},
	} {
		if got := T.OnlyType(s.typ); got != s.want {
			t.Errorf("%s: the only type is %s, want %s", s.name, T.String(got), T.String(s.want))
		}
	}

	// Conversions: every pair converts.
	for _, s := range []struct {
		name     string
		from, to Type
		want     bool
	}{
		{"I to float64", ints, Float64, true},
		{"float64 to I", Float64, ints, true},
		{"I to N", ints, numbers, true},
		{"N to string", numbers, String, false},
		{"I to string", ints, String, true},
		{"S to []byte", texts, T.Slice(Uint8), true},
		{"P to []byte", added, T.Slice(Uint8), false},
		{"A to int", any, Int, false},
		{"int to A", Int, any, false},
		{"A to A", any, any, true},
		{"O to int", open, Int, false},
		{"M to int", mixed, Int, false},
	} {
		if got := T.ConvertibleTo(s.from, s.to); got != s.want {
			t.Errorf("%s: ConvertibleTo answers %v, want %v", s.name, got, s.want)
		}
	}

	// The one underlying type of a set.
	slices := c.param("L", set(tilde(T.Slice(String))))
	listed := c.param("L2", set(Term{Type: c.names}, tilde(T.Slice(String))))
	two := c.param("L3", set(tilde(T.Slice(String)), tilde(T.Slice(Int))))
	cleaned := c.param("H", set(Term{Type: c.handle}))
	over := c.param("V", set(Term{Type: ints}))
	onlyCopies := c.param("C", T.Constraint([]IMethod{}, []Term{tilde(T.Slice(String)), tilde(Int)}, ConsCopyable|ConsOnly))
	for _, s := range []struct {
		name string
		typ  Type
		want Type
	}{
		{"any", any, Invalid},
		{"~[]string", slices, T.Slice(String)},
		{"Names | ~[]string", listed, T.Slice(String)},
		{"~[]string | ~[]int", two, Invalid},
		{"~int | ~int64", ints, Invalid},
		{"~string", texts, String},
		{"Handle, which has a cleanup method", cleaned, Invalid},
		{"a term that is a type parameter", over, Invalid},
		{"copyable; ~[]string | ~int, where the slices are barred", onlyCopies, Int},
		{"no type parameter", c.names, Invalid},
	} {
		if got := T.Core(s.typ); got != s.want {
			t.Errorf("%s: the underlying type of the set is %s, want %s", s.name, T.String(got), T.String(s.want))
		}
	}

	// A type parameter has a name of its own, and no step leads into or out of one,
	// also where its one underlying type would take the step.
	plain := T.Func([]Type{}, []Mode{}, []bool{}, false, T.Tuple([]Type{}))
	changing := T.Mutating(plain)
	calls := c.param("C", set(tilde(plain)))
	changes := c.param("D", set(tilde(changing)))
	if !T.IsDefined(calls) || !T.IsDefined(any) {
		t.Errorf("a type parameter has no name of its own")
	}
	if !T.Widens(plain, changing) {
		t.Errorf("a function that changes nothing does not stand for one that may")
	}
	if T.Widens(calls, changes) || T.Widens(plain, changes) || T.Widens(calls, changing) {
		t.Errorf("a function steps into or out of a type parameter")
	}
	if !T.Widens(T.Optional(plain), T.Optional(changing)) {
		t.Errorf("an optional of a function that changes nothing does not stand for an optional of one that may")
	}
	if T.Widens(T.Optional(calls), T.Optional(changing)) || T.Widens(T.Optional(plain), T.Optional(changes)) || T.Widens(T.Optional(calls), T.Optional(changes)) {
		t.Errorf("a function steps into or out of a type parameter one optional deep")
	}
	if T.AssignableTo(calls, changes) || T.AssignableTo(plain, calls) || T.AssignableTo(calls, plain) {
		t.Errorf("a value of another type is assignable to a type parameter, or one of a type parameter to another type")
	}

	// A type parameter without one underlying type has no element: what its entry
	// holds in that place is its constraint.
	maybe := c.param("E", set(tilde(T.Optional(Int))))
	if T.Elem(any) != Invalid || T.Value(any) != Invalid || T.EnumBase(any) != Invalid || T.CellElem(any) != Invalid {
		t.Errorf("a type parameter without one underlying type has an element")
	}
	if T.Elem(maybe) != Int {
		t.Errorf("a type parameter over `int?` has the element %s, want int", T.String(T.Elem(maybe)))
	}
}

// TestReadingMark covers the mark "lent for reading only" that a parameter of a
// function type carries in an instance: how Subst sets it, that it makes another type,
// which way Widens lets a value pass, and what a message is told about two types that
// differ in nothing else.
func TestReadingMark(t *testing.T) {
	c := newConstraints()
	T := &c.T
	anyType := T.Interface([]IMethod{}, []Type{})
	p := c.param("A", anyType)
	step := T.Mutating(T.Func([]Type{}, []Mode{}, []bool{}, false, T.Tuple([]Type{Int})))
	plain := T.Func([]Type{}, []Mode{}, []bool{}, false, T.Tuple([]Type{Int}))
	over := T.Func([]Type{p, Int}, []Mode{ModeDefault, ModeDefault}, []bool{false, false}, false, c.none)

	// The rule itself: a default mode parameter written as a type parameter that
	// stands for a function which may change what it captured, or an optional of one.
	// A type parameter every type of whose set holds such a function says so itself: a
	// parameter that is written with it is lent to be called, in every instance.
	tock := named(T, "Tock", step)
	tick := named(T, "Tick", step)
	holds := c.param("F", T.Constraint([]IMethod{}, []Term{{Type: T.Optional(tock)}, {Type: T.Optional(tick)}}, ConsOnly))
	rules := []struct {
		from Type
		mode Mode
		to   Type
		want bool
	}{
		{holds, ModeDefault, T.Optional(tock), false},
		{holds, ModeDefault, holds, false},
		{p, ModeDefault, holds, true},
		{p, ModeDefault, step, true},
		{p, ModeDefault, T.Optional(step), true},
		{p, ModeDefault, plain, false},
		{p, ModeDefault, Int, false},
		{p, ModeSink, step, false},
		{p, ModeInout, step, false},
		{step, ModeDefault, step, false},
		{p, ModeDefault, p, false},
	}
	for i, r := range rules {
		if got := T.ReadsFor(r.from, r.mode, r.to); got != r.want {
			t.Errorf("rule %d: ReadsFor says %v, want %v", i, got, r.want)
		}
	}

	// Subst marks the parameter, and only that one.
	marked := T.Subst(over, []Type{p}, []Type{step})
	written := T.Func([]Type{step, Int}, []Mode{ModeDefault, ModeDefault}, []bool{false, false}, false, c.none)
	if marked == written {
		t.Fatalf("an instance of `func(A, int)` for a `mutating func` is the type that is written `func(Step, int)`")
	}
	if !T.ParamReads(marked, 0) || T.ParamReads(marked, 1) {
		t.Errorf("the marks of the instance are %v and %v, want true and false", T.ParamReads(marked, 0), T.ParamReads(marked, 1))
	}
	if T.ParamReads(written, 0) {
		t.Errorf("a function type that the program writes has a mark")
	}
	if again := T.Subst(over, []Type{p}, []Type{step}); again != marked {
		t.Errorf("the same instance made twice gives two types")
	}
	if T.Subst(over, []Type{p}, []Type{Int}) != T.Func([]Type{Int, Int}, []Mode{ModeDefault, ModeDefault}, []bool{false, false}, false, c.none) {
		t.Errorf("an instance for `int` is not the type that is written")
	}
	if T.Reading(written, []bool{false, false}) != written {
		t.Errorf("a list of marks that marks nothing makes another type")
	}
	if T.Reading(written, []bool{true, false}) != marked {
		t.Errorf("Reading and Subst make two types of one mark")
	}

	// A function that only reads stands where one that may call is asked for, and
	// never the other way round.
	if !T.Widens(marked, written) {
		t.Errorf("a function that only reads its parameter is refused where one that may call it is expected")
	}
	if T.Widens(written, marked) {
		t.Errorf("a function that may call its parameter is accepted where one that only reads it is expected")
	}

	// The mark holds in a `mutating func` type too.
	both := T.Reading(T.Mutating(written), []bool{true, false})
	if !T.IsMutating(both) || !T.ParamReads(T.Underlying(both), 0) {
		t.Errorf("the mark is lost in a `mutating func` type")
	}

	// What a message is told.
	if k, ok := T.ReadsApart(written, marked); !ok || k != 0 {
		t.Errorf("ReadsApart(written, marked) = %d, %v; want 0, true", k, ok)
	}
	if k, ok := T.ReadsApart(marked, written); !ok || k != -1 {
		t.Errorf("ReadsApart(marked, written) = %d, %v; want -1, true", k, ok)
	}
	if _, ok := T.ReadsApart(T.Optional(written), T.Optional(marked)); !ok {
		t.Errorf("two optionals of types that differ in the mark alone are not told apart by it")
	}
	other := T.Func([]Type{step, String}, []Mode{ModeDefault, ModeDefault}, []bool{false, false}, false, c.none)
	if _, ok := T.ReadsApart(other, marked); ok {
		t.Errorf("two types that differ in a parameter are said to differ in the mark alone")
	}
	if _, ok := T.ReadsApart(written, written); ok {
		t.Errorf("a type is said to differ from itself")
	}
}

// TestReadingMarkThroughSteps covers the two shapes that a review found the first form
// of the rule to miss, each of which let a function that was lent for reading be
// called: an optional of the type parameter, and a type argument that is itself a type
// parameter whose constraint says it is a `mutating func`. The answer must not depend
// on the number of steps in which the type arguments arrive.
func TestReadingMarkThroughSteps(t *testing.T) {
	c := newConstraints()
	T := &c.T
	anyType := T.Interface([]IMethod{}, []Type{})
	a, b := c.param("A", anyType), c.param("B", anyType)
	step := T.Mutating(T.Func([]Type{}, []Mode{}, []bool{}, false, T.Tuple([]Type{Int})))
	f := c.param("F", T.Constraint([]IMethod{}, []Term{{Type: step, Tilde: true}}, 0))
	one := func(x Type) Type {
		return T.Func([]Type{x}, []Mode{ModeDefault}, []bool{false}, false, c.none)
	}

	// `func(A?)` for a `mutating func`.
	if got := T.Subst(one(T.Optional(a)), []Type{a}, []Type{step}); !T.ParamReads(got, 0) {
		t.Errorf("`func(A?)` for a `mutating func` may call what the optional holds")
	}
	// `func(B)` made `func(A?)` and then `func(Step?)` is what `func(B)` made
	// `func(Step?)` at once is.
	stepwise := T.Subst(T.Subst(one(b), []Type{b}, []Type{T.Optional(a)}), []Type{a}, []Type{step})
	atOnce := T.Subst(one(b), []Type{b}, []Type{T.Optional(step)})
	if stepwise != atOnce || !T.ParamReads(atOnce, 0) {
		t.Errorf("the mark depends on the steps: `%s` with mark %v, `%s` with mark %v", T.String(stepwise), T.ParamReads(stepwise, 0), T.String(atOnce), T.ParamReads(atOnce, 0))
	}
	// `func(B)` asked for with F, whose constraint says `~mutating func() int`.
	asked := T.Subst(one(b), []Type{b}, []Type{f})
	if !T.ParamReads(asked, 0) {
		t.Errorf("`func(B)` for a type parameter that is a `mutating func` may call it")
	}
	if closed := T.Subst(asked, []Type{f}, []Type{step}); !T.ParamReads(closed, 0) {
		t.Errorf("the mark is lost when the type parameter gets its type argument")
	}
	// A template that takes its parameter for a function keeps the type that is
	// written: `func(F)` for Step is `func(Step)`.
	if kept := T.Subst(one(f), []Type{f}, []Type{step}); T.ParamReads(kept, 0) || kept != one(step) {
		t.Errorf("`func(F)` with `F ~mutating func() int` is not the type that is written for its type argument")
	}
	// Decision 28 the same way: `inout T` asked for with S, whose constraint says
	// `~[]int`, takes the whole slice.
	s := c.param("S", T.Constraint([]IMethod{}, []Term{{Type: T.Slice(Int), Tilde: true}}, 0))
	if !T.WholeFor(a, ModeInout, s) {
		t.Errorf("`inout T` for a type parameter that is a slice takes a window")
	}

	// HoldsReading finds the mark wherever a type holds the function type.
	marked := T.Subst(one(a), []Type{a}, []Type{step})
	for _, holder := range []Type{marked, T.Slice(marked), T.Map(String, marked), T.Optional(marked), T.Array(marked, 2), T.Struct([]Field{{Name: "g", Type: marked}}), one(marked), T.Mutating(one(marked)), T.Func([]Type{}, []Mode{}, []bool{}, false, T.Tuple([]Type{marked}))} {
		if !T.HoldsReading(holder) {
			t.Errorf("`%s` is said to hold no function type with the mark", T.String(holder))
		}
	}
	for _, plain := range []Type{one(step), T.Slice(one(step)), Int, c.names} {
		if T.HoldsReading(plain) {
			t.Errorf("`%s` is said to hold a function type with the mark", T.String(plain))
		}
	}
}

// TestWholeFor covers decision 28: `inout T` lends the caller's variable, so for a
// slice type it is `inout var`.
func TestWholeFor(t *testing.T) {
	c := newConstraints()
	T := &c.T
	anyType := T.Interface([]IMethod{}, []Type{})
	p := c.param("T", anyType)
	slices := c.param("S", T.Constraint([]IMethod{}, []Term{{Type: T.Slice(Int), Tilde: true}}, 0))
	rules := []struct {
		from Type
		mode Mode
		to   Type
		want bool
	}{
		{p, ModeInout, T.Slice(Int), true},
		{p, ModeInout, c.names, true},
		{p, ModeInout, Int, false},
		{p, ModeInout, T.Array(Int, 3), false},
		{p, ModeDefault, T.Slice(Int), false},
		{p, ModeSink, T.Slice(Int), false},
		{T.Slice(p), ModeInout, T.Slice(Int), false},
		{p, ModeInout, p, false},
		// A type parameter whose set is made of slices keeps the two forms.
		{slices, ModeInout, T.Slice(Int), false},
	}
	for i, r := range rules {
		if got := T.WholeFor(r.from, r.mode, r.to); got != r.want {
			t.Errorf("rule %d: WholeFor says %v, want %v", i, got, r.want)
		}
	}
	over := T.Func([]Type{p, T.Slice(p)}, []Mode{ModeInout, ModeInout}, []bool{false, false}, false, c.none)
	made := T.Subst(over, []Type{p}, []Type{T.Slice(Int)})
	if !T.ParamWhole(made, 0) || T.ParamWhole(made, 1) {
		t.Errorf("`func(inout T, inout []T)` for a slice has wholes %v and %v, want true and false", T.ParamWhole(made, 0), T.ParamWhole(made, 1))
	}
}

// TestDepth covers what the limit on type arguments measures: how deep a type is written.
func TestDepth(t *testing.T) {
	c := newConstraints()
	T := &c.T
	cases := []struct {
		x    Type
		want int
	}{
		{Int, 1},
		{c.names, 1},
		{T.Slice(Int), 2},
		{T.Slice(T.Slice(c.names)), 3},
		{T.Map(String, T.Slice(Int)), 3},
		{T.Optional(T.Pointer(Int)), 3},
		{T.Result(T.Slice(Int), Int), 3},
		{T.Func([]Type{T.Slice(T.Slice(Int))}, []Mode{ModeDefault}, []bool{false}, false, T.Tuple([]Type{Int})), 4},
		{T.Mutating(T.Func([]Type{Int}, []Mode{ModeDefault}, []bool{false}, false, c.none)), 2},
		{T.Struct([]Field{{Name: "a", Type: T.Slice(Int)}}), 3},
	}
	for i, k := range cases {
		if got := T.Depth(k.x); got != k.want {
			t.Errorf("case %d: `%s` is %d deep, want %d", i, T.String(k.x), got, k.want)
		}
	}
}

// TestParts covers the other measure of the limit: how many types a type is made of.
func TestParts(t *testing.T) {
	c := newConstraints()
	T := &c.T
	cases := []struct {
		x    Type
		want int
	}{
		{Int, 1},
		{c.names, 1},
		{T.Slice(Int), 2},
		{T.Map(String, T.Slice(Int)), 4},
		{T.Result(T.Slice(Int), Int), 4},
		{T.Func([]Type{Int, Int}, []Mode{ModeDefault, ModeDefault}, []bool{false, false}, false, T.Tuple([]Type{Int, String})), 5},
		{T.Struct([]Field{{Name: "a", Type: T.Slice(Int)}, {Name: "b", Type: T.Slice(Int)}}), 5},
	}
	for i, k := range cases {
		if got := T.Parts(k.x); got != k.want {
			t.Errorf("case %d: `%s` is made of %d types, want %d", i, T.String(k.x), got, k.want)
		}
		if T.Beyond(k.x) {
			t.Errorf("case %d: `%s` passes the limit", i, T.String(k.x))
		}
	}
	// A type that doubles at every step passes the limit long before it is too deep, and
	// is counted and written in no time.
	x := Int
	for steps := 1; steps <= 60; steps++ {
		x = T.Struct([]Field{{Name: "a", Type: x}, {Name: "b", Type: x}})
		if got, want := T.Beyond(x), steps >= 13; got != want {
			t.Errorf("a type that doubled %d times: beyond the limit is %v, want %v", steps, got, want)
		}
		if n := len(T.String(x)); n > 4000 {
			t.Errorf("a type that doubled %d times is written with %d bytes", steps, n)
		}
	}
	if got, want := T.String(x), "struct{ a ...; b ... }"; got != want {
		t.Errorf("a type that doubled 60 times is written `%s`, want `%s`", got, want)
	}
	// What is small is written out beside what is not.
	if got, want := T.String(T.Map(String, x)), "map[string]..."; got != want {
		t.Errorf("a map of such a type is written `%s`, want `%s`", got, want)
	}
	// Depth alone passes the limit as well.
	x = Int
	for i := 0; i < MaxDepth; i++ {
		x = T.Slice(x)
	}
	if !T.Beyond(x) || T.Beyond(T.Elem(x)) {
		t.Errorf("a slice that is %d types deep: beyond the limit is %v, and %v for its element", T.Depth(x), T.Beyond(x), T.Beyond(T.Elem(x)))
	}
}

// TestTypesInACircle covers what is asked of a type that holds itself in place while the
// declarations are still being read: the answer comes, whatever it is.
func TestTypesInACircle(t *testing.T) {
	T := New()
	u := T.NewNamed("U", 0)
	T.SetUnderlying(u, T.Struct([]Field{{Name: "n", Type: Int}, {Name: "u", Type: T.Array(u, 2)}}))
	if !T.Comparable(u) || T.HoldsUnmade(u) {
		t.Errorf("a struct of numbers that holds itself: comparable %v, holds what is not made %v", T.Comparable(u), T.HoldsUnmade(u))
	}
	v := T.NewNamed("V", 0)
	T.SetUnderlying(v, T.Struct([]Field{{Name: "v", Type: T.Optional(v)}, {Name: "s", Type: T.Slice(Int)}}))
	if T.Comparable(v) {
		t.Errorf("a struct that holds itself and a slice can be compared")
	}
}
