package types

import (
	"strings"
	"testing"
)

func TestPredeclared(t *testing.T) {
	tab := New()
	for x := Invalid; x <= UntypedString; x++ {
		if tab.Kind(x) != Kind(x) {
			t.Errorf("type %d has kind %d", x, tab.Kind(x))
		}
	}
	if tab.String(Int) != "int" || tab.String(UntypedRune) != "untyped rune" || tab.String(Uint8) != "uint8" {
		t.Errorf("names of predeclared types are wrong")
	}
	if tab.Default(UntypedInt) != Int || tab.Default(UntypedRune) != Int32 || tab.Default(UntypedFloat) != Float64 ||
		tab.Default(UntypedString) != String || tab.Default(UntypedBool) != Bool || tab.Default(Uint8) != Uint8 {
		t.Errorf("default types are wrong")
	}
	if tab.Bits(Int) != 64 || tab.Bits(Uint8) != 8 || tab.Bits(Int16) != 16 || tab.Bits(Float32) != 32 || tab.Bits(String) != 0 {
		t.Errorf("widths are wrong")
	}
}

func TestInterning(t *testing.T) {
	tab := New()
	if tab.Slice(Int) != tab.Slice(Int) || tab.Slice(Int) == tab.Slice(String) {
		t.Errorf("slices are not interned by element type")
	}
	if tab.Array(Int, 3) != tab.Array(Int, 3) || tab.Array(Int, 3) == tab.Array(Int, 4) {
		t.Errorf("arrays are not interned by element type and length")
	}
	if tab.Map(String, Int) != tab.Map(String, Int) || tab.Map(String, Int) == tab.Map(Int, String) {
		t.Errorf("maps are not interned by key and value type")
	}
	point := []Field{{Name: "x", Type: Int}, {Name: "y", Type: Int}}
	if tab.Struct(point) != tab.Struct(point) {
		t.Errorf("structs are not interned")
	}
	if tab.Struct(point) == tab.Struct([]Field{{Name: "x", Type: Int}, {Name: "z", Type: Int}}) {
		t.Errorf("structs with different field names are one type")
	}
	if tab.Struct([]Field{{Name: "T", Type: Int}}) == tab.Struct([]Field{{Name: "T", Type: Int, Embedded: true}}) {
		t.Errorf("an embedded field and a named one are one type")
	}
	if tab.Tuple([]Type{Int, String}) != tab.Tuple([]Type{Int, String}) || tab.Tuple([]Type{}) != tab.Tuple([]Type{}) {
		t.Errorf("tuples are not interned")
	}
	none := tab.Tuple([]Type{})
	if tab.Func([]Type{Int}, []Mode{}, []bool{}, false, none) != tab.Func([]Type{Int}, []Mode{}, []bool{}, false, none) ||
		tab.Func([]Type{tab.Slice(Int)}, []Mode{}, []bool{}, false, none) == tab.Func([]Type{tab.Slice(Int)}, []Mode{}, []bool{}, true, none) {
		t.Errorf("function types are not interned, or ignore `...`")
	}
	a := tab.NewNamed("Celsius", 1)
	b := tab.NewNamed("Celsius", 2)
	if a == b {
		t.Errorf("two declarations gave one named type")
	}
}

func TestStrings(t *testing.T) {
	tab := New()
	point := tab.NewNamed("Point", 0)
	tab.SetUnderlying(point, tab.Struct([]Field{{Name: "x", Type: Int}, {Name: "y", Type: Int}}))
	none := tab.Tuple([]Type{})
	cases := []struct {
		typ  Type
		want string
	}{
		{tab.Slice(tab.Slice(String)), "[][]string"},
		{tab.Array(tab.Array(Float64, 4), 3), "[3][4]float64"},
		{tab.Map(String, tab.Slice(point)), "map[string][]Point"},
		{tab.Struct([]Field{}), "struct{}"},
		{tab.Struct([]Field{{Name: "Point", Type: point, Embedded: true}, {Name: "r", Type: Float64}}), "struct{ Point; r float64 }"},
		{point, "Point"},
		{tab.Tuple([]Type{Int, Bool}), "(int, bool)"},
		{tab.Func([]Type{Int, tab.Slice(String)}, []Mode{}, []bool{}, true, none), "func(int, ...string)"},
		{tab.Func([]Type{}, []Mode{}, []bool{}, false, tab.Tuple([]Type{Int})), "func() int"},
		{tab.Func([]Type{String}, []Mode{}, []bool{}, false, tab.Tuple([]Type{Int, Bool})), "func(string) (int, bool)"},
		{tab.Mutating(tab.Func([]Type{String}, []Mode{}, []bool{}, false, none)), "mutating func(string)"},
		{tab.Once(tab.Func([]Type{String}, []Mode{}, []bool{}, false, none)), "once func(string)"},
		{tab.Optional(tab.Once(tab.Func([]Type{}, []Mode{}, []bool{}, false, none))), "(once func())?"},
	}
	for _, c := range cases {
		if got := tab.String(c.typ); got != c.want {
			t.Errorf("String() = %s, want %s", got, c.want)
		}
	}
}

func TestPredicates(t *testing.T) {
	tab := New()
	celsius := tab.NewNamed("Celsius", 0)
	tab.SetUnderlying(celsius, Float64)
	kelvin := tab.NewNamed("Kelvin", 0)
	tab.SetUnderlying(kelvin, celsius) // the underlying type of a named type is never named
	if tab.Underlying(kelvin) != Float64 {
		t.Errorf("the underlying type of Kelvin is %s", tab.String(tab.Underlying(kelvin)))
	}
	if !tab.IsFloat(celsius) || !tab.IsNumeric(celsius) || tab.IsInteger(celsius) || !tab.Ordered(celsius) {
		t.Errorf("Celsius is not treated as a float")
	}
	if !tab.IsInteger(UntypedRune) || !tab.IsUnsigned(Uintptr) || tab.IsUnsigned(Int) || !tab.IsString(UntypedString) || !tab.IsBoolean(UntypedBool) {
		t.Errorf("basic predicates are wrong")
	}
	if !tab.IsUntyped(UntypedInt) || tab.IsUntyped(Int) || !tab.IsDefined(Int) || !tab.IsDefined(celsius) || tab.IsDefined(tab.Slice(Int)) || tab.IsDefined(UntypedInt) {
		t.Errorf("IsUntyped or IsDefined is wrong")
	}

	ints := tab.Slice(Int)
	table := tab.Map(String, Int)
	plain := tab.Struct([]Field{{Name: "a", Type: Int}, {Name: "s", Type: String}})
	holder := tab.Struct([]Field{{Name: "a", Type: Int}, {Name: "items", Type: ints}})
	for _, c := range []struct {
		typ        Type
		copy       bool
		comparable bool
	}{
		{Int, true, true}, {String, true, true}, {Bool, true, true}, {celsius, true, true},
		{ints, false, false}, {table, false, false},
		{tab.Array(Int, 3), true, true}, {tab.Array(ints, 3), false, false},
		{plain, true, true}, {holder, false, false},
	} {
		if tab.IsCopy(c.typ) != c.copy {
			t.Errorf("IsCopy(%s) = %v", tab.String(c.typ), !c.copy)
		}
		if tab.Comparable(c.typ) != c.comparable {
			t.Errorf("Comparable(%s) = %v", tab.String(c.typ), !c.comparable)
		}
		if !tab.HasZero(c.typ) {
			t.Errorf("HasZero(%s) is false", tab.String(c.typ))
		}
	}
	if tab.HasZero(Invalid) || tab.Comparable(Invalid) {
		t.Errorf("the invalid type has a zero value or is comparable")
	}
}

func TestAssignableAndConvertible(t *testing.T) {
	tab := New()
	celsius := tab.NewNamed("Celsius", 0)
	tab.SetUnderlying(celsius, Float64)
	ints := tab.Slice(Int)
	list := tab.NewNamed("List", 0)
	tab.SetUnderlying(list, ints)
	other := tab.NewNamed("Other", 0)
	tab.SetUnderlying(other, ints)
	bytes := tab.Slice(Uint8)
	runes := tab.Slice(Int32)
	for _, c := range []struct {
		from, to    Type
		assignable  bool
		convertible bool
	}{
		{Int, Int, true, true},
		{Int, Int64, false, true},
		{Int, Float64, false, true},
		{Float64, celsius, false, true}, // both have names
		{celsius, Float64, false, true},
		{ints, list, true, true}, // one side has no name
		{list, ints, true, true},
		{list, other, false, true},
		{Int, String, false, true},
		{Float64, String, false, false},
		{String, Int, false, false},
		{bytes, String, false, true},
		{runes, String, false, true},
		{String, bytes, false, true},
		{String, runes, false, true},
		{ints, String, false, false},
		{String, ints, false, false},
		{Bool, Int, false, false},
		{ints, tab.Slice(Int64), false, false},
	} {
		if got := tab.AssignableTo(c.from, c.to); got != c.assignable {
			t.Errorf("AssignableTo(%s, %s) = %v", tab.String(c.from), tab.String(c.to), got)
		}
		if got := tab.ConvertibleTo(c.from, c.to); got != c.convertible {
			t.Errorf("ConvertibleTo(%s, %s) = %v", tab.String(c.from), tab.String(c.to), got)
		}
	}
}

// TestCFunc: the address of a function of C is one type for each signature, and becomes nothing but another
// such address and `unsafe.Pointer`.
func TestCFunc(t *testing.T) {
	tab := New()
	signature := func(result Type, params ...Type) Type {
		return tab.Func(params, make([]Mode, len(params)), make([]bool, len(params)), false, tab.Tuple([]Type{result}))
	}
	abs, pow := signature(Int32, Int32), signature(Float64, Float64, Float64)
	f, g, plain := tab.CFunc(abs), tab.CFunc(pow), tab.Raw(Invalid)
	if f != tab.CFunc(signature(Int32, Int32)) || f == g || f == tab.Raw(abs) || f == plain {
		t.Errorf("the types of functions of C are not interned by their signatures")
	}
	handler := tab.NewNamed("Handler", 0)
	tab.SetUnderlying(handler, f)
	for _, c := range []struct {
		of        Type
		says      string
		signature Type
	}{
		{f, "c.Func[func(int32) int32]", abs},
		{g, "c.Func[func(float64, float64) float64]", pow},
		{handler, "Handler", abs},
		{tab.Raw(abs), "unsafe.Ptr[func(int32) int32]", Invalid},
		{plain, "unsafe.Pointer", Invalid},
		{abs, "func(int32) int32", Invalid},
		{Invalid, "", Invalid},
	} {
		if c.of != Invalid && tab.String(c.of) != c.says {
			t.Errorf("the type is written %s, want %s", tab.String(c.of), c.says)
		}
		if tab.IsCFunc(c.of) != (c.signature != Invalid) || tab.CSignature(c.of) != c.signature {
			t.Errorf("%s: a function of C is %v, with the signature %d, want %d", c.says, tab.IsCFunc(c.of), tab.CSignature(c.of), c.signature)
		}
	}
	for _, c := range []struct {
		from, to    Type
		assignable  bool
		convertible bool
	}{
		{f, f, true, true},
		{f, handler, true, true},
		{handler, f, true, true},
		{f, g, false, true},
		{handler, g, false, true},
		{f, plain, false, true},
		{plain, f, false, true},
		{f, tab.Raw(Int32), false, false},
		{tab.Raw(Int32), f, false, false},
		{f, Uintptr, false, false},
		{Uintptr, f, false, false},
		{abs, f, false, false},
		{f, abs, false, false},
	} {
		if got := tab.AssignableTo(c.from, c.to); got != c.assignable {
			t.Errorf("AssignableTo(%s, %s) = %v", tab.String(c.from), tab.String(c.to), got)
		}
		if got := tab.ConvertibleTo(c.from, c.to); got != c.convertible {
			t.Errorf("ConvertibleTo(%s, %s) = %v", tab.String(c.from), tab.String(c.to), got)
		}
	}
}

func TestLookup(t *testing.T) {
	tab := New()
	// type Shape struct { name string; id int }      methods Name (default), Close (sink)
	// type Tag struct { id int }
	// type Circle struct { Shape; Tag; r float64 }   method Area
	// type Wheel struct { Circle; spokes int }
	shape := tab.NewNamed("Shape", 0)
	tab.SetUnderlying(shape, tab.Struct([]Field{{Name: "name", Type: String}, {Name: "id", Type: Int}}))
	tab.AddMethod(shape, Method{Name: "Name", Func: 1})
	tab.AddMethod(shape, Method{Name: "Close", Mode: ModeSink, Func: 2})
	tag := tab.NewNamed("Tag", 0)
	tab.SetUnderlying(tag, tab.Struct([]Field{{Name: "id", Type: Int}}))
	circle := tab.NewNamed("Circle", 0)
	tab.SetUnderlying(circle, tab.Struct([]Field{
		{Name: "Shape", Type: shape, Embedded: true}, {Name: "Tag", Type: tag, Embedded: true}, {Name: "r", Type: Float64},
	}))
	tab.AddMethod(circle, Method{Name: "Area", Mode: ModeInout, Func: 3})
	wheel := tab.NewNamed("Wheel", 0)
	tab.SetUnderlying(wheel, tab.Struct([]Field{{Name: "Circle", Type: circle, Embedded: true}, {Name: "spokes", Type: Int}}))

	path := func(p []int32) string {
		parts := []string{}
		for _, i := range p {
			parts = append(parts, string(rune('0'+i)))
		}
		return strings.Join(parts, ".")
	}
	for _, c := range []struct {
		typ  Type
		name string
		kind SelectionKind
		path string
	}{
		{circle, "r", FieldSel, "2"},
		{circle, "Shape", FieldSel, "0"},
		{circle, "name", FieldSel, "0.0"},
		{circle, "id", Ambiguous, ""}, // Shape.id and Tag.id at the same depth
		{circle, "Area", MethodSel, ""},
		{circle, "Name", MethodSel, "0"},
		{circle, "Close", SinkNotPromoted, "0"},
		{shape, "Close", MethodSel, ""}, // on the type itself a sink method is an ordinary method
		{circle, "missing", NotFound, ""},
		{wheel, "spokes", FieldSel, "1"},
		{wheel, "r", FieldSel, "0.2"},
		{wheel, "name", FieldSel, "0.0.0"},
		{wheel, "Area", MethodSel, "0"},
		{wheel, "Name", MethodSel, "0.0"},
		{wheel, "id", Ambiguous, ""},
		{Int, "x", NotFound, ""},
		{tab.Slice(circle), "r", NotFound, ""},
	} {
		sel := tab.Lookup(c.typ, c.name)
		if sel.Kind != c.kind || path(sel.Path) != c.path {
			t.Errorf("Lookup(%s, %s) = kind %d path %s; want kind %d path %s", tab.String(c.typ), c.name, sel.Kind, path(sel.Path), c.kind, c.path)
		}
	}
	if sel := tab.Lookup(wheel, "Area"); sel.Recv != circle || sel.Method.Func != 3 || sel.Method.Mode != ModeInout {
		t.Errorf("Lookup(Wheel, Area) found the wrong method: %+v", sel)
	}
	if sel := tab.Lookup(wheel, "r"); sel.Type != Float64 {
		t.Errorf("Lookup(Wheel, r) has type %s", tab.String(sel.Type))
	}
	if got := strings.Join(tab.Names(wheel, 0), " "); got != "Circle spokes Area Shape Tag r Name Close name id" {
		t.Errorf("Names(Wheel) = %s", got)
	}
	if len(tab.Methods(shape)) != 2 || tab.Methods(shape)[1].Name != "Close" || len(tab.Methods(Int)) != 0 {
		t.Errorf("Methods is wrong")
	}
}

// TestAlternatives covers the types whose values are one of several things: optionals,
// results and unions.
func TestAlternatives(t *testing.T) {
	tab := New()
	circle := tab.NewNamed("Circle", 1)
	tab.SetUnderlying(circle, tab.Struct([]Field{{Name: "r", Type: Int}}))
	rows := tab.NewNamed("Rows", 2)
	tab.SetUnderlying(rows, tab.Slice(Int))
	missing := tab.NewNamed("Missing", 3)
	tab.SetUnderlying(missing, tab.Struct([]Field{{Name: "key", Type: String}}))
	none := tab.Tuple([]Type{})

	optInt, optRows := tab.Optional(Int), tab.Optional(rows)
	res := tab.Result(Int, missing)
	resNone := tab.Result(none, missing)
	resTwo := tab.Result(tab.Tuple([]Type{Int, String}), missing)
	shape := tab.Interface([]IMethod{}, []Type{circle, Int})
	data := tab.Interface([]IMethod{}, []Type{circle, rows})
	empty := tab.Interface([]IMethod{}, []Type{})

	if tab.Optional(Int) != optInt || tab.Optional(optInt) == optInt || tab.Optional(String) == optInt {
		t.Errorf("optionals are not interned by element type")
	}
	if tab.Result(Int, missing) != res || tab.Result(Int, circle) == res || tab.Result(String, missing) == res {
		t.Errorf("results are not interned by value and error type")
	}
	if tab.Interface([]IMethod{}, []Type{Int, circle}) != shape {
		t.Errorf("the order of its members makes two unions")
	}
	if shape == data || shape == empty {
		t.Errorf("unions with different members are one type")
	}

	names := []struct {
		t    Type
		want string
	}{
		{optInt, "int?"},
		{tab.Optional(optInt), "int??"},
		{tab.Optional(tab.Slice(Int)), "[]int?"},
		{tab.Slice(optInt), "[](int?)"},
		{tab.Map(String, optInt), "map[string](int?)"},
		{tab.Array(optInt, 3), "[3](int?)"},
		{res, "int ! Missing"},
		{resNone, "! Missing"},
		{resTwo, "(int, string) ! Missing"},
		{tab.Result(optInt, missing), "int? ! Missing"},
		{tab.Optional(res), "(int ! Missing)?"},
		{tab.Slice(res), "[](int ! Missing)"},
		{shape, "interface{ Circle | int }"},
	}
	for _, c := range names {
		if got := tab.String(c.t); got != c.want {
			t.Errorf("String: got %q, want %q", got, c.want)
		}
	}

	if tab.Kind(optInt) != KindOptional || tab.Kind(res) != KindResult || tab.Kind(shape) != KindInterface {
		t.Errorf("kinds are wrong")
	}
	if tab.Elem(optInt) != Int || tab.Value(res) != Int || tab.Err(res) != missing || tab.Value(resNone) != none {
		t.Errorf("the parts of an optional or a result are wrong")
	}
	if !tab.IsUnion(shape) || tab.IsUnion(empty) || tab.IsUnion(optInt) {
		t.Errorf("IsUnion is wrong")
	}
	if tab.NumMembers(shape) != 2 || tab.Member(shape, 0) != circle || tab.Member(shape, 1) != Int {
		t.Errorf("members are not kept in the order they are written")
	}
	if tab.MemberIndex(shape, Int) != 1 || tab.MemberIndex(shape, circle) != 0 || tab.MemberIndex(shape, String) != -1 {
		t.Errorf("MemberIndex is wrong")
	}

	predicates := []struct {
		name       string
		t          Type
		comparable bool
		copies     bool
		zero       bool
	}{
		{"int?", optInt, true, true, true},
		{"Rows?", optRows, false, false, true},
		{"int ! Missing", res, false, true, false},
		{"! Missing", resNone, false, true, false},
		{"Rows ! Missing", tab.Result(rows, missing), false, false, false},
		{"Circle | int", shape, true, true, false},
		{"Circle | Rows", data, false, false, false},
		{"(Circle | int)?", tab.Optional(shape), true, true, true},
		{"struct with a union", tab.Struct([]Field{{Name: "s", Type: shape}}), true, true, false},
		{"struct with an optional", tab.Struct([]Field{{Name: "o", Type: optInt}}), true, true, true},
		{"[2]union", tab.Array(shape, 2), true, true, false},
		{"[0]union", tab.Array(shape, 0), true, true, true},
		{"[]union", tab.Slice(shape), false, false, true},
		{"map of unions", tab.Map(String, shape), false, false, true},
	}
	for _, c := range predicates {
		if got := tab.Comparable(c.t); got != c.comparable {
			t.Errorf("Comparable(%s) = %v", c.name, got)
		}
		if got := tab.IsCopy(c.t); got != c.copies {
			t.Errorf("IsCopy(%s) = %v", c.name, got)
		}
		if got := tab.HasZero(c.t); got != c.zero {
			t.Errorf("HasZero(%s) = %v", c.name, got)
		}
	}

	// Go's assignability knows nothing of wrapping: that is the checker's business,
	// which records each step for the passes that follow.
	if tab.AssignableTo(Int, optInt) || tab.AssignableTo(Int, res) || tab.AssignableTo(circle, shape) {
		t.Errorf("AssignableTo wraps a value by itself")
	}
	if !tab.AssignableTo(optInt, optInt) || !tab.AssignableTo(res, res) || !tab.AssignableTo(shape, shape) {
		t.Errorf("a type is not assignable to itself")
	}
}

// TestLayout checks sizes and alignments that can be worked out by hand, for a target
// with pointers of eight bytes. The emitter's tests compare many more with LLVM.
func TestLayout(t *testing.T) {
	T := New()
	l := Layout{Pointer: 8}
	empty := T.Struct([]Field{})
	mixed := T.Struct([]Field{{Name: "a", Type: Int8}, {Name: "b", Type: Int32}, {Name: "c", Type: Int8}})
	union := T.Interface([]IMethod{}, []Type{Int8, String})
	small := T.Interface([]IMethod{}, []Type{Int8, Bool})
	// What a value of an interface without members holds is known when the program
	// runs: the value is two pointers, whatever it holds.
	anything := T.Interface([]IMethod{}, []Type{})
	failure := T.Interface([]IMethod{{Name: "Error", Sig: T.Func([]Type{}, []Mode{}, []bool{}, false, String)}}, []Type{})
	cases := []struct {
		t     Type
		size  int64
		align int64
	}{
		{Bool, 1, 1},
		{Int16, 2, 2},
		{Float32, 4, 4},
		{Int, 8, 8},
		{String, 24, 8},
		{T.Slice(Int8), 24, 8},
		{T.Map(String, Int), 8, 8},
		{empty, 0, 1},
		{mixed, 12, 4},
		{T.Array(mixed, 3), 36, 4},
		{T.Array(Int, 0), 0, 8},
		{T.Optional(Int8), 2, 1},
		{T.Optional(Int), 16, 8},
		{T.Optional(String), 32, 8},
		{T.Optional(empty), 1, 1},
		{T.Optional(T.Optional(Int16)), 6, 2},
		{union, 32, 8},
		{small, 2, 1},
		{anything, 16, 8},
		{failure, 16, 8},
		{named(&T, "Failure", failure), 16, 8},
		{T.Optional(anything), 24, 8},
		{T.Result(Int8, failure), 24, 8},
		{T.Array(failure, 3), 48, 8},
		{T.Result(Int32, Int8), 8, 4},
		{T.Result(T.Tuple([]Type{}), empty), 1, 1},
		{T.Result(T.Tuple([]Type{Int8, Int}), Bool), 24, 8},
		{T.Result(T.Tuple([]Type{Int8, Int16, Int8}), Int8), 8, 2},
	}
	for _, c := range cases {
		if size, align := T.Size(c.t, l), T.Align(c.t, l); size != c.size || align != c.align {
			t.Errorf("%s: size %d and alignment %d, want %d and %d", T.String(c.t), size, align, c.size, c.align)
		}
	}
	// The room of a union: the largest member, as aligned as the most aligned one.
	odd := T.Interface([]IMethod{}, []Type{T.Array(Int8, 5), Int32})
	if size, align := T.Payload(odd, l); size != 8 || align != 4 {
		t.Errorf("%s: room of %d bytes aligned to %d, want 8 and 4", T.String(odd), size, align)
	}
	// Only pointers follow the width of a pointer.
	narrow := Layout{Pointer: 4}
	if T.Size(T.Map(String, Int), narrow) != 4 || T.Size(Int, narrow) != 8 || T.Size(String, narrow) != 24 {
		t.Errorf("sizes for pointers of four bytes: %d, %d, %d", T.Size(T.Map(String, Int), narrow), T.Size(Int, narrow), T.Size(String, narrow))
	}
	if T.Size(anything, narrow) != 8 || T.Align(failure, narrow) != 4 {
		t.Errorf("an interface value for pointers of four bytes: size %d, alignment %d", T.Size(anything, narrow), T.Align(failure, narrow))
	}
}

// named returns a new named type with the underlying type given.
// TestSizesDoNotWrap: the size of a type is counted in 64 bits, and a type can be
// written whose size does not fit them. Such a size must come out as too large, never
// as a small number: a frame would be made for the small number and written past.
func TestSizesDoNotWrap(t *testing.T) {
	T := New()
	l := Layout{Pointer: 8}
	row := T.Array(Int, 1<<30)                               // 8 GiB
	fits := T.Array(Int, 1<<37)                              // 1 TiB, the most there is
	grid := T.Array(row, 1<<30)                              // 2^63 bytes: negative, if it wrapped
	zero := T.Array(T.Array(T.Array(Int, 16), 1<<30), 1<<30) // 2^67 bytes: 0, if it wrapped
	sum := T.Array(T.Array(Int, 1<<29), 1<<30)               // 2^62 bytes: four of them wrap
	four := T.Struct([]Field{{Name: "a", Type: sum}, {Name: "b", Type: sum}, {Name: "c", Type: sum}, {Name: "d", Type: sum}})
	three := T.Struct([]Field{{Name: "a", Type: fits}, {Name: "b", Type: fits}, {Name: "c", Type: fits}})
	cases := []struct {
		name  string
		t     Type
		large bool
		own   bool
	}{
		{"8 GiB", row, false, false},
		{"1 TiB", fits, false, false},
		{"one byte more than 1 TiB", T.Optional(fits), true, true},
		{"2^63 bytes", grid, true, true},
		{"2^67 bytes", zero, true, true},
		{"2^62 bytes", sum, true, true},
		{"four times 2^62 bytes", four, true, false},
		{"three times 1 TiB", three, true, true},
		{"a result of 2^63 bytes", T.Result(grid, String), true, false},
		{"a union with 2^67 bytes", T.Interface([]IMethod{}, []Type{Int, zero}), true, false},
		{"a tuple of 2^62 bytes twice", T.Tuple([]Type{sum, sum}), true, false},
		{"an array of structs of 3 TiB", T.Array(three, 1<<40), true, false},
	}
	for _, c := range cases {
		size := T.Size(c.t, l)
		if size < 0 || (c.large && size <= MaxSize) || (!c.large && size > MaxSize) {
			t.Errorf("%s: size %d", c.name, size)
		}
		if large, own := T.TooLarge(c.t, l); large != c.large || own != c.own {
			t.Errorf("%s: TooLarge = %v, %v, want %v, %v", c.name, large, own, c.large, c.own)
		}
	}
	if size, _ := T.Payload(T.Result(grid, String), l); size <= MaxSize {
		t.Errorf("the room for a result of 2^63 bytes: %d", size)
	}
}

func named(T *Table, name string, underlying Type) Type {
	n := T.NewNamed(name, 0)
	T.SetUnderlying(n, underlying)
	return n
}

// TestHoldsDynamic checks which types can hold a value whose type is known only when
// the program runs. Comparing two values of such a type can panic, so the compiler
// must know each of them.
func TestHoldsDynamic(t *testing.T) {
	T := New()
	anything := T.Interface([]IMethod{}, []Type{})
	failure := named(&T, "Failure", T.Interface([]IMethod{{Name: "Error", Sig: T.Func([]Type{}, []Mode{}, []bool{}, false, String)}}, []Type{}))
	union := T.Interface([]IMethod{}, []Type{Int8, String})
	pair := T.Struct([]Field{{Name: "a", Type: Int}, {Name: "b", Type: anything}})
	plain := T.Struct([]Field{{Name: "a", Type: Int}, {Name: "b", Type: union}})
	yes := []Type{
		anything, failure, T.Optional(anything), T.Optional(T.Optional(failure)), T.Array(failure, 2), pair,
		named(&T, "Pair", pair), T.Array(pair, 4), T.Result(Int, failure), T.Result(anything, Int),
		T.Result(T.Tuple([]Type{Int, anything}), Bool), T.Struct([]Field{{Name: "p", Type: T.Optional(pair)}}),
		T.Interface([]IMethod{}, []Type{Int, pair}),
	}
	no := []Type{
		Int, String, Bool, union, plain, T.Optional(union), T.Array(plain, 2), T.Result(Int, String),
		T.Result(T.Tuple([]Type{Int, String}), union), named(&T, "Plain", plain),
		// Slices and maps cannot be compared at all, whatever they hold.
		T.Slice(anything), T.Map(String, failure),
	}
	for _, x := range yes {
		if !T.HoldsDynamic(x) {
			t.Errorf("%s: not seen to hold a value of an interface without members", T.String(x))
		}
	}
	for _, x := range no {
		if T.HoldsDynamic(x) {
			t.Errorf("%s: seen to hold a value of an interface without members", T.String(x))
		}
	}
}

// TestImplements checks which types have the methods an interface asks for, and the
// reason that is given for one that has not.
func TestImplements(t *testing.T) {
	T := New()
	nothing := T.Tuple([]Type{})
	text := T.Func([]Type{}, []Mode{}, []bool{}, false, T.Tuple([]Type{String}))
	number := T.Func([]Type{}, []Mode{}, []bool{}, false, T.Tuple([]Type{Int}))
	action := T.Func([]Type{Int}, []Mode{}, []bool{}, false, nothing)

	stringer := T.Interface([]IMethod{{Name: "String", Sig: text, Func: 7}}, []Type{})
	both := T.Interface([]IMethod{{Name: "String", Sig: text}, {Name: "Do", Sig: action}}, []Type{})
	empty := T.Interface([]IMethod{}, []Type{})
	// An interface grants each method what it may do to the value.
	changer := T.Interface([]IMethod{{Name: "String", Sig: text, Mode: ModeInout}}, []Type{})
	taker := T.Interface([]IMethod{{Name: "String", Sig: text, Mode: ModeSink}}, []Type{})

	named := func(name string, under Type) Type {
		n := T.NewNamed(name, 0)
		T.SetUnderlying(n, under)
		return n
	}
	method := func(on Type, name string, mode Mode, sig Type) {
		T.AddMethod(on, Method{Name: name, Mode: mode, Func: 1})
		T.SetMethodSig(on, name, sig)
	}

	good := named("Good", Int)
	method(good, "String", ModeDefault, text)
	method(good, "Do", ModeDefault, action)
	wrong := named("Wrong", Int)
	method(wrong, "String", ModeDefault, number)
	changes := named("Changes", Int)
	method(changes, "String", ModeInout, text)
	consumes := named("Consumes", Int)
	method(consumes, "String", ModeSink, text)
	unknown := named("Unknown", Int)
	T.AddMethod(unknown, Method{Name: "String", Func: 1})
	field := named("Field", T.Struct([]Field{{Name: "String", Type: Int}}))
	outer := named("Outer", T.Struct([]Field{{Name: "Good", Type: good, Embedded: true}, {Name: "n", Type: Int}}))
	twice := named("Twice", T.Struct([]Field{{Name: "Good", Type: good, Embedded: true}, {Name: "Wrong", Type: wrong, Embedded: true}}))
	hidden := named("Hidden", T.Struct([]Field{{Name: "Consumes", Type: consumes, Embedded: true}}))
	iface := named("Iface", both)
	union := T.Interface([]IMethod{{Name: "String", Sig: text}}, []Type{good, outer})

	cases := []struct {
		name  string
		x     Type
		iface Type
		want  FlawKind
	}{
		{"every method", good, both, NoFlaw},
		{"more than asked", good, stringer, NoFlaw},
		{"no methods asked", Int, empty, NoFlaw},
		{"a slice into the empty interface", T.Slice(Int), empty, NoFlaw},
		{"an optional into the empty interface", T.Optional(Int), empty, NoFlaw},
		{"a basic type", Int, stringer, MethodMissing},
		{"an optional has no methods", T.Optional(good), stringer, MethodMissing},
		{"one method of two", wrong, both, MethodMissing}, // Do comes first by name
		{"another signature", wrong, stringer, MethodDiffers},
		{"an inout receiver", changes, stringer, MethodChanges},
		{"a sink receiver", consumes, stringer, MethodChanges},
		{"an inout receiver where the interface grants inout", changes, changer, NoFlaw},
		{"a receiver that only reads where the interface grants inout", good, changer, NoFlaw},
		{"a sink receiver where the interface grants inout", consumes, changer, MethodChanges},
		{"a sink receiver where the interface grants sink", consumes, taker, NoFlaw},
		{"an interface that grants inout into one that only reads", changer, stringer, MethodChanges},
		{"an interface that only reads into one that grants inout", stringer, changer, NoFlaw},
		{"a union with a member that changes, into an interface that only reads", T.Interface([]IMethod{}, []Type{good, changes}), stringer, MethodChanges},
		{"a union with a member that changes, into an interface that grants inout", T.Interface([]IMethod{}, []Type{good, changes}), changer, NoFlaw},
		{"a signature with a mistake keeps quiet", unknown, stringer, NoFlaw},
		{"a field of the name", field, stringer, MethodIsField},
		{"promoted from an embedded field", outer, both, NoFlaw},
		{"two embedded fields with the name", twice, stringer, MethodAmbiguous},
		{"a sink method is not promoted", hidden, stringer, MethodChanges},
		{"an interface that asks for more", iface, stringer, NoFlaw},
		{"an interface that asks for less", stringer, both, MethodMissing},
		{"an interface with another signature", T.Interface([]IMethod{{Name: "String", Sig: number}}, []Type{}), stringer, MethodDiffers},
		{"a union that lists the method", union, stringer, NoFlaw},
		{"a union whose members all have it", T.Interface([]IMethod{}, []Type{good, outer}), stringer, NoFlaw},
		{"a union with a member that lacks it", T.Interface([]IMethod{}, []Type{good, field}), stringer, MethodIsField},
		{"a union with a member that has another signature", T.Interface([]IMethod{}, []Type{good, wrong}), stringer, MethodDiffers},
	}
	for _, c := range cases {
		if got := T.Implements(c.x, c.iface); got.Kind != c.want {
			t.Errorf("%s: `%s` into `%s`: got flaw %d on `%s`, want %d", c.name, T.String(c.x), T.String(c.iface), got.Kind, got.Asked.Name, c.want)
		}
	}
	if f := T.Implements(wrong, stringer); f.Have != number || f.Asked.Func != 7 || f.Found.Recv != wrong {
		t.Errorf("a method with another signature: the flaw is %+v", f)
	}

	// The methods of an interface are found by name, in the order of their names.
	if sel := T.Lookup(iface, "String"); sel.Kind != InterfaceSel || sel.Index != 1 || sel.Asked.Sig != text {
		t.Errorf("String in `Iface`: %+v", sel)
	}
	if sel := T.Lookup(union, "String"); sel.Kind != InterfaceSel || sel.Index != 0 {
		t.Errorf("String in the union: %+v", sel)
	}
	if sel := T.Lookup(empty, "String"); sel.Kind != NotFound {
		t.Errorf("String in `any`: %+v", sel)
	}
	if got := T.Names(iface, 0); len(got) != 2 || got[0] != "Do" || got[1] != "String" {
		t.Errorf("the names in `Iface`: %v", got)
	}

	// Two interfaces that ask for the same methods are one type, whatever the order,
	// and keep the declaration that was met first.
	again := T.Interface([]IMethod{{Name: "Do", Sig: action, Func: 9}, {Name: "String", Sig: text, Func: 9}}, []Type{})
	if again != both || T.IMethod(again, 0).Func != 0 {
		t.Errorf("the same methods in another order gave another type, or another declaration")
	}
	if !T.IsDynamic(empty) || !T.IsDynamic(iface) || T.IsDynamic(union) || !T.IsInterface(union) || T.IsInterface(good) {
		t.Errorf("IsDynamic or IsInterface is wrong for one of the types")
	}
	if got := T.String(empty) + ", " + T.String(stringer) + ", " + T.String(union); got != "any, interface{ String() string }, interface{ String() string; Good | Outer }" {
		t.Errorf("interfaces are written as %q", got)
	}
}

// TestWidens checks the one way in which a function may stand for one of another type: it
// takes by `inout` what the other takes by `inout var`, and nothing else differs.
func TestWidens(t *testing.T) {
	T := New()
	ints := T.Slice(Int)
	none := T.Tuple([]Type{})
	sig := func(modes []Mode, wholes []bool) Type {
		params := []Type{}
		for i := 0; i < len(modes); i++ {
			params = append(params, ints)
		}
		return T.Func(params, modes, wholes, false, none)
	}
	plain := sig([]Mode{ModeInout}, []bool{false})
	whole := sig([]Mode{ModeInout}, []bool{true})
	read := sig([]Mode{ModeDefault}, []bool{false})
	taken := sig([]Mode{ModeSink}, []bool{false})
	plainWhole := sig([]Mode{ModeInout, ModeInout}, []bool{false, true})
	wholePlain := sig([]Mode{ModeInout, ModeInout}, []bool{true, false})
	wholeWhole := sig([]Mode{ModeInout, ModeInout}, []bool{true, true})
	plainPlain := sig([]Mode{ModeInout, ModeInout}, []bool{false, false})
	editor := named(&T, "Editor", whole)
	writer := named(&T, "Writer", plain)
	counted := T.Func([]Type{ints}, []Mode{ModeInout}, []bool{true}, false, T.Tuple([]Type{Int}))
	strings := T.Func([]Type{T.Slice(String)}, []Mode{ModeInout}, []bool{true}, false, none)
	for _, c := range []struct {
		from, to Type
		want     bool
	}{
		{plain, whole, true},
		{whole, plain, false},
		{plain, plain, false}, // the same type needs no widening
		{whole, whole, false},
		{read, whole, false},
		{taken, whole, false},
		{plain, read, false},
		{plainPlain, wholeWhole, true},
		{plainPlain, plainWhole, true},
		{plainWhole, wholeWhole, true},
		{plainWhole, wholePlain, false}, // one parameter the right way, one the wrong way
		{wholeWhole, plainPlain, false},
		{plain, editor, true},
		{writer, editor, true},
		{editor, writer, false},
		{plain, counted, false}, // other results
		{plain, strings, false}, // another parameter type
		{plain, plainPlain, false},
		{Int, whole, false},
	} {
		if got := T.Widens(c.from, c.to); got != c.want {
			t.Errorf("Widens(%s, %s) = %v", T.String(c.from), T.String(c.to), got)
		}
	}
	// Assignability is untouched: the checker finds the widening as a way of its own.
	if T.AssignableTo(plain, whole) || T.AssignableTo(whole, plain) {
		t.Error("a function type is assignable to one that passes a parameter otherwise")
	}
	if !T.ConvertibleTo(writer, editor) || T.ConvertibleTo(editor, writer) || T.ConvertibleTo(whole, plain) {
		t.Error("a conversion between function types goes one way only: from `inout` to `inout var`")
	}
}

// TestHoldsMutating checks which values are lent in order to be called: those of a type
// that holds a `mutating func`, and those of a type parameter every type of whose set
// holds one of one form, also where the types of its set are type parameters again. A
// type parameter with a type that promises, one whose types hold functions of two forms,
// and a type two optionals deep are none, and two type parameters that name each other end
// the walk.
func TestHoldsMutating(t *testing.T) {
	T := New()
	fn := T.Func([]Type{}, []Mode{}, []bool{}, false, T.Tuple([]Type{Int}))
	mfn := T.Mutating(fn)
	tock := named(&T, "Tock", mfn)
	tick := named(&T, "Tick", mfn)
	hook := named(&T, "Hook", fn)
	gate := named(&T, "Gate", fn)
	opt := T.Optional
	param := func(name string, terms ...Type) Type {
		p := T.NewParam(name, 0)
		list := []Term{}
		for _, each := range terms {
			list = append(list, Term{Type: each})
		}
		T.SetConstraint(p, T.Constraint([]IMethod{}, list, ConsOnly))
		return p
	}
	ckm := named(&T, "CkM", mfn)
	T.AddMethod(ckm, Method{Name: Cleanup, Mode: ModeInout, Func: 1})
	held := param("F", opt(tock), opt(tick))  // F Tock? | Tick?
	top := param("G", tock, tick)             // G Tock | Tick: one underlying type
	apart := param("K", tock, ckm)            // K Tock | CkM: a cleanup method, so none
	mixed := param("H", opt(tock), opt(mfn))  // H Tock? | (mutating func() int)?
	plain := param("P", opt(hook), opt(gate)) // P Hook? | Gate?
	ckn := named(&T, "CkN", mfn)
	T.AddMethod(ckn, Method{Name: Cleanup, Mode: ModeInout, Func: 1})
	g2 := param("G2", tock, ckm)                  // G2 Tock | CkM
	h2 := param("H2", tick, ckn)                  // H2 Tick | CkN
	deep := param("D", opt(g2), opt(h2))          // D G2? | H2?: optionals of type parameters
	far := param("E", opt(opt(g2)), opt(opt(h2))) // E G2?? | H2??: two optionals deep
	// Two type parameters that name each other, and a type that promises beside each.
	a := T.NewParam("A", 0)
	b := T.NewParam("B", 0)
	T.SetConstraint(a, T.Constraint([]IMethod{}, []Term{{Type: b}, {Type: hook}}, ConsOnly))
	T.SetConstraint(b, T.Constraint([]IMethod{}, []Term{{Type: a}, {Type: gate}}, ConsOnly))
	other := T.Mutating(T.Func([]Type{}, []Mode{}, []bool{}, false, T.Tuple([]Type{String})))
	some := param("S", opt(tock), opt(hook))   // S Tock? | Hook?: one of them promises
	forms := param("M", opt(tock), opt(other)) // M Tock? | (mutating func() string)?
	depths := param("N", tock, opt(ckm))       // N Tock | CkM?: at the top and in an optional
	number := param("V", ckm, Int)             // V CkM | int
	open := T.NewParam("O", 0)                 // O any
	T.SetConstraint(open, T.Constraint([]IMethod{}, []Term{}, 0))
	for _, c := range []struct {
		x     Type
		holds bool
	}{
		{mfn, true},
		{opt(tock), true},
		{fn, false},
		{opt(hook), false},
		{held, true},
		{top, true}, // its one underlying type says so
		{opt(top), true},
		{apart, true},
		{opt(apart), true}, // K?: an optional of a `mutating func`
		{mixed, true},
		{plain, false},
		{some, false},
		{forms, false},
		{depths, false},
		{number, false},
		{open, false},
		{opt(open), false},
		{deep, true},
		{opt(deep), false},
		{far, false},
		{a, false},
		{opt(b), false},
		{opt(held), false},      // two optionals deep: nothing is lent to be called
		{opt(opt(tock)), false}, // the same, with no type parameter
		{Int, false},
	} {
		if got := T.HoldsMutating(c.x); got != c.holds {
			t.Errorf("HoldsMutating(%s) = %v, want %v", T.String(c.x), got, c.holds)
		}
	}
}

// TestOptionalsUnderName checks optionals of two types of one form (rulings of
// 2026-12-20). One optional deep a declared function type and the unnamed type it is
// declared as are assignable to each other, as at the top; two declared types, a type
// with a cleanup method, a type parameter, another form and a second optional are not.
// A conversion relabels at any depth where the values are only seen under another type,
// and never where it would make a new value.
func TestOptionalsUnderName(t *testing.T) {
	T := New()
	fn := T.Func([]Type{}, []Mode{}, []bool{}, false, T.Tuple([]Type{Int}))
	mfn := T.Mutating(fn)
	hk := named(&T, "Hk", fn)
	g := named(&T, "G", fn)
	hm := named(&T, "Hm", mfn)
	ck := named(&T, "Ck", fn)
	T.AddMethod(ck, Method{Name: Cleanup, Mode: ModeInout, Func: 1})
	ints := T.Slice(Int)
	list := named(&T, "List", ints)
	other := named(&T, "Other", ints)
	p := T.NewParam("P", 0)
	// F ~func() int: its one underlying type is that of Hk, and still it is no step.
	f := T.NewParam("F", 0)
	T.SetConstraint(f, T.Constraint([]IMethod{}, []Term{{Type: fn, Tilde: true}}, ConsOnly))
	// K ~func() int | Ck: no one underlying type, and every type of the set relabels.
	k := T.NewParam("K", 0)
	T.SetConstraint(k, T.Constraint([]IMethod{}, []Term{{Type: fn, Tilde: true}, {Type: ck}}, ConsOnly))
	// M ~func() int | ~[]int: one type of the set would make a new value.
	m := T.NewParam("M", 0)
	T.SetConstraint(m, T.Constraint([]IMethod{}, []Term{{Type: fn, Tilde: true}, {Type: ints, Tilde: true}}, ConsOnly))
	opt := T.Optional
	of := named(&T, "OF", opt(fn)) // type OF (func() int)?
	oh := named(&T, "OH", opt(hk)) // type OH Hook?
	// J Hk? | G?: no one underlying type, and each type of the set is an optional.
	j := T.NewParam("J", 0)
	T.SetConstraint(j, T.Constraint([]IMethod{}, []Term{{Type: opt(hk)}, {Type: opt(g)}}, ConsOnly))
	// W func() int | mutating func() int: two forms, one step apart.
	w := T.NewParam("W", 0)
	T.SetConstraint(w, T.Constraint([]IMethod{}, []Term{{Type: fn}, {Type: mfn}}, ConsOnly))
	for _, c := range []struct {
		from, to    Type
		assignable  bool
		convertible bool
		relabels    bool
	}{
		{opt(hk), opt(fn), true, true, true},
		{opt(fn), opt(hk), true, true, true},
		{opt(hm), opt(mfn), true, true, true},
		{opt(mfn), opt(hm), true, true, true},
		{opt(hk), opt(g), false, true, true},     // two declared types
		{opt(hk), opt(mfn), false, true, true},   // the step, which the checker takes as a way of its own
		{opt(mfn), opt(hk), false, false, false}, // no step back
		{opt(ck), opt(fn), false, true, true},    // a cleanup method: converted in its package only
		{opt(fn), opt(ck), false, true, true},
		{opt(list), opt(ints), false, true, true}, // not a function type
		{opt(list), opt(other), false, true, true},
		{opt(opt(hk)), opt(opt(fn)), false, true, true}, // two optionals deep
		{opt(Int), opt(Float64), false, false, false},   // a new value
		{opt(p), opt(fn), false, false, false},
		{opt(fn), opt(p), false, false, false},
		{opt(f), opt(fn), false, true, true}, // each type F stands for is a relabel
		{opt(fn), opt(f), false, true, true},
		{opt(f), opt(hk), false, true, true},
		{opt(fn), opt(k), false, true, true}, // each type of the set, a cleanup type too
		{opt(k), opt(hk), false, true, true},
		{opt(f), opt(mfn), false, false, false}, // no step through a type parameter
		{opt(opt(f)), opt(opt(mfn)), false, false, false},
		{opt(fn), opt(m), false, false, false},
		{opt(m), opt(fn), false, false, false},
		{hk, fn, true, true, true},
		{hk, g, false, true, true},
		{opt(hk), of, false, true, true}, // two names at once
		{of, opt(hk), false, true, true},
		{opt(fn), of, true, true, true}, // a name and its unnamed form, as at the top
		{oh, opt(fn), false, true, true},
		{oh, opt(hk), true, true, true},
		{j, opt(fn), false, true, true}, // each type J stands for, under another name
		{opt(fn), j, false, true, true},
		{j, opt(mfn), false, false, false}, // no step out of a type parameter, each type in turn
		{k, mfn, false, false, false},
		{w, mfn, false, false, false},
		{fn, w, false, false, false}, // nor into one
		{opt(j), opt(opt(mfn)), false, false, false},
	} {
		if got := T.AssignableTo(c.from, c.to); got != c.assignable {
			t.Errorf("AssignableTo(%s, %s) = %v", T.String(c.from), T.String(c.to), got)
		}
		if got := T.ConvertibleTo(c.from, c.to); got != c.convertible {
			t.Errorf("ConvertibleTo(%s, %s) = %v", T.String(c.from), T.String(c.to), got)
		}
		if got := T.Relabels(c.from, c.to); got != c.relabels {
			t.Errorf("Relabels(%s, %s) = %v", T.String(c.from), T.String(c.to), got)
		}
	}
	for _, c := range []struct {
		from, to Type
		want     bool
	}{
		{opt(fn), opt(ck), true},
		{opt(opt(fn)), opt(opt(ck)), true},
		{opt(ck), opt(fn), false}, // the value dies as the type it is converted to
		{fn, ck, false},           // at the top: not looked at here
		{opt(hk), opt(g), false},
		{opt(ck), opt(ck), false},
	} {
		if got := T.CleanedHeld(c.from, c.to); got != c.want {
			t.Errorf("CleanedHeld(%s, %s) = %v", T.String(c.from), T.String(c.to), got)
		}
	}
	// Renames is Relabels without the step, and no depth is too deep for either walk.
	if !T.Renames(opt(hk), opt(fn)) || T.Renames(opt(hk), opt(mfn)) || T.Renames(hk, mfn) {
		t.Error("Renames takes a name and never the step")
	}
	deepFn, deepCk := fn, ck
	for i := 0; i < 100; i++ {
		deepFn, deepCk = opt(deepFn), opt(deepCk)
	}
	if !T.CleanedHeld(deepFn, deepCk) || T.CleanedHeld(deepCk, deepFn) || !T.Relabels(deepCk, deepFn) {
		t.Error("a type with a cleanup method is found a hundred optionals deep")
	}
}

// TestWidensWhole checks which signature of a method stands for which signature that an
// interface lists: the one difference allowed is a parameter that the method takes by
// `inout` and the interface lists as `inout var`, and a type implements the interface
// then, one way only.
func TestWidensWhole(t *testing.T) {
	T := New()
	ints := T.Slice(Int)
	none := T.Tuple([]Type{})
	sig := func(modes []Mode, wholes []bool) Type {
		params := []Type{}
		for i := 0; i < len(modes); i++ {
			params = append(params, ints)
		}
		return T.Func(params, modes, wholes, false, none)
	}
	plain := sig([]Mode{ModeInout}, []bool{false})
	whole := sig([]Mode{ModeInout}, []bool{true})
	read := sig([]Mode{ModeDefault}, []bool{false})
	plainWhole := sig([]Mode{ModeInout, ModeInout}, []bool{false, true})
	wholePlain := sig([]Mode{ModeInout, ModeInout}, []bool{true, false})
	wholeWhole := sig([]Mode{ModeInout, ModeInout}, []bool{true, true})
	plainPlain := sig([]Mode{ModeInout, ModeInout}, []bool{false, false})
	counted := T.Func([]Type{ints}, []Mode{ModeInout}, []bool{true}, false, T.Tuple([]Type{Int}))
	changing := T.Mutating(whole)
	for _, c := range []struct {
		have, asked Type
		want        bool
		lost        int
		alike       bool
	}{
		{plain, whole, true, -1, true},
		{whole, plain, false, 0, true},
		{plain, plain, false, -1, true}, // the same signature needs no widening
		{read, whole, false, -1, false},
		{plainPlain, wholeWhole, true, -1, true},
		{plainPlain, plainWhole, true, -1, true},
		{plainWhole, wholeWhole, true, -1, true},
		{plainWhole, wholePlain, false, 1, true}, // one parameter the right way, one the wrong way
		{wholePlain, plainWhole, false, 0, true},
		{wholeWhole, plainPlain, false, 0, true},
		{plain, counted, false, -1, false},  // other results
		{plain, changing, false, -1, false}, // the word `mutating` is no part of this rule
		{plain, plainPlain, false, -1, false},
		{Int, whole, false, -1, false},
	} {
		if got := T.WidensWhole(c.have, c.asked); got != c.want {
			t.Errorf("WidensWhole(%s, %s) = %v", T.String(c.have), T.String(c.asked), got)
		}
		if got := T.WholeLost(c.have, c.asked); got != c.lost {
			t.Errorf("WholeLost(%s, %s) = %d, want %d", T.String(c.have), T.String(c.asked), got, c.lost)
		}
		if got := T.SameButWhole(c.have, c.asked); got != c.alike {
			t.Errorf("SameButWhole(%s, %s) = %v", T.String(c.have), T.String(c.asked), got)
		}
	}
	// A type with the method as `inout` implements both interfaces; one with the
	// method as `inout var` implements only the interface that lists it so.
	gentle := named(&T, "Gentle", T.Interface([]IMethod{{Name: "Edit", Sig: plain}}, []Type{}))
	editor := named(&T, "Editor", T.Interface([]IMethod{{Name: "Edit", Sig: whole}}, []Type{}))
	bump := named(&T, "Bump", T.Struct([]Field{}))
	T.AddMethod(bump, Method{Name: "Edit", Sig: plain})
	reset := named(&T, "Reset", T.Struct([]Field{}))
	T.AddMethod(reset, Method{Name: "Edit", Sig: whole})
	for _, c := range []struct {
		x, iface Type
		want     FlawKind
	}{
		{bump, gentle, NoFlaw},
		{bump, editor, NoFlaw},
		{reset, editor, NoFlaw},
		{reset, gentle, MethodDiffers},
		{gentle, editor, NoFlaw},
		{editor, gentle, MethodDiffers},
	} {
		if got := T.Implements(c.x, c.iface).Kind; got != c.want {
			t.Errorf("Implements(%s, %s) gives the flaw %d, want %d", T.String(c.x), T.String(c.iface), got, c.want)
		}
	}
}

// A closed enum is a type of its own kind: no number to the rules that ask for one, a
// value that is compared, ordered and copied, stored as the integer type under it, with
// a zero value only when a member has the value 0.
func TestEnum(t *testing.T) {
	tt := New()
	state := tt.NewNamed("State", 0)
	tt.SetUnderlying(state, tt.Enum(Int, []EnumMember{{Name: "Idle", Value: 0}, {Name: "Running", Value: 1}}))
	opcode := tt.NewNamed("Opcode", 0)
	tt.SetUnderlying(opcode, tt.Enum(Uint8, []EnumMember{{Name: "Query", Value: 'Q'}, {Name: "Sync", Value: 'S'}}))
	twin := tt.NewNamed("Twin", 0)
	tt.SetUnderlying(twin, tt.Enum(Int, []EnumMember{{Name: "Idle", Value: 0}, {Name: "Running", Value: 1}}))
	for _, x := range []Type{state, opcode} {
		if !tt.IsEnum(x) || tt.Under(x) != KindEnum {
			t.Errorf("%s is not a closed enum", tt.String(x))
		}
		if tt.IsInteger(x) || tt.IsNumeric(x) || tt.IsBasic(x) || tt.Bits(x) != 0 {
			t.Errorf("%s is taken for a number", tt.String(x))
		}
		if !tt.Comparable(x) || !tt.Ordered(x) || !tt.IsCopy(x) {
			t.Errorf("%s is not compared, ordered and copied", tt.String(x))
		}
		if tt.ConvertibleTo(x, Int) || tt.ConvertibleTo(Int, x) || tt.AssignableTo(Int, x) {
			t.Errorf("the type table converts between %s and int: only the checker's rules do", tt.String(x))
		}
	}
	if tt.Underlying(state) == tt.Underlying(twin) || tt.AssignableTo(state, twin) || tt.ConvertibleTo(state, twin) {
		t.Error("two enums that are written alike are one type")
	}
	if !tt.HasZero(state) || tt.HasZero(opcode) {
		t.Error("the zero value is the member whose value is 0, and only that")
	}
	if !tt.HasZero(tt.Optional(opcode)) || tt.HasZero(tt.Array(opcode, 2)) || tt.HasZero(tt.Struct([]Field{{Name: "op", Type: opcode}})) {
		t.Error("an optional of an enum has a zero value; an array and a struct of one with no 0 have none")
	}
	if tt.EnumBase(opcode) != Uint8 || tt.Stored(opcode) != Uint8 || tt.Stored(state) != Int || tt.Stored(Int) != Int {
		t.Error("an enum is stored as the integer type under it")
	}
	l := Layout{Pointer: 8}
	if tt.Size(opcode, l) != 1 || tt.Size(state, l) != 8 || tt.Align(opcode, l) != 1 {
		t.Error("an enum has the size of the integer type under it")
	}
	if m, ok := tt.EnumMemberOf(opcode, 'S'); !ok || m.Name != "Sync" {
		t.Error("the member with the value of 'S' is not found")
	}
	if _, ok := tt.EnumMemberOf(opcode, 0); ok || len(tt.EnumMembers(state)) != 2 || len(tt.EnumMembers(Int)) != 0 {
		t.Error("the members of an enum are not the ones it was made with")
	}
	if got := tt.String(tt.Underlying(state)); got != "enum int { Idle; Running }" {
		t.Errorf("an enum without its name is written %q", got)
	}
}

// TestFoundOnce asks about types that are changed, and about the types that two copies of
// one table add under the same number: what was found of a type is not kept past that.
func TestFoundOnce(t *testing.T) {
	l := Layout{Pointer: 8}
	table := New()
	item := table.NewNamed("Item", 1)
	holds := table.Struct([]Field{{Name: "a", Type: item}, {Name: "b", Type: item}})
	table.SetUnderlying(item, table.Struct([]Field{{Name: "x", Type: Uint8}}))
	if got := table.Size(holds, l); got != 2 {
		t.Errorf("a struct of two bytes takes %d", got)
	}
	table.SetUnderlying(item, table.Struct([]Field{{Name: "x", Type: Int}}))
	if got := table.Size(holds, l); got != 16 {
		t.Errorf("after its type has changed, a struct of two integers takes %d", got)
	}
	if got := table.Size(holds, Layout{Pointer: 4}); got != 16 {
		t.Errorf("where a pointer has 4 bytes, a struct of two integers takes %d", got)
	}

	param := table.NewParam("T", 2)
	copied := table.Clone()
	pointer := table.Pointer(param)
	one := table.Struct([]Field{{Name: "a", Type: pointer}, {Name: "b", Type: table.Optional(pointer)}})
	two := copied.Struct([]Field{{Name: "a", Type: copied.Slice(copied.Slice(Int8))}})
	if one != two {
		t.Fatalf("the two copies number their types %d and %d: the test asks for one number", one, two)
	}
	if !table.Mentions(one) || copied.Mentions(two) {
		t.Errorf("a type parameter appears in %v and %v, want true and false", table.Mentions(one), copied.Mentions(two))
	}
	if a, b := table.Depth(table.Slice(one)), copied.Depth(copied.Slice(copied.Slice(two))); a == b {
		t.Errorf("both are %d deep, though one is a slice of slices", a)
	}
	if a, b := table.Size(one, l), copied.Size(two, l); a == b {
		t.Errorf("both take %d bytes, though one holds two pointers and the other a slice", a)
	}
}

// TestSpell says what the two names of a type are written as, alone and in a list.
func TestSpell(t *testing.T) {
	table := New()
	list, array := table.Slice(Uint8), table.Array(Int32, 4)
	entry := table.Map(Uint8, table.Slice(Int32))
	cases := []struct {
		bytes, runes Spelling
		want         string
	}{
		{FirstName, FirstName, "uint8 int32 []uint8 [4]int32 map[uint8][]int32"},
		{InLists, InLists, "uint8 int32 []byte [4]rune map[uint8][]rune"},
		{SecondName, SecondName, "byte rune []byte [4]rune map[byte][]rune"},
		{SecondName, FirstName, "byte int32 []byte [4]int32 map[byte][]int32"},
	}
	for _, c := range cases {
		table.Spell(c.bytes, c.runes)
		got := []string{}
		for _, x := range []Type{Uint8, Int32, list, array, entry} {
			got = append(got, table.String(x))
		}
		if strings.Join(got, " ") != c.want {
			t.Errorf("Spell(%d, %d): got %q, want %q", c.bytes, c.runes, strings.Join(got, " "), c.want)
		}
	}
}

// TestPartial says what a struct has that holds more than its fields show: everything but `==`, which holds
// for whatever has one in it as well.
func TestPartial(t *testing.T) {
	T := New()
	plain := T.Struct([]Field{{Name: "a", Type: Uint32}, {Name: "b", Type: Uint32}})
	partial := T.Partial(plain)
	if partial == plain || partial != T.Partial(plain) || !T.IsPartial(partial) || T.IsPartial(plain) || T.IsPartial(Invalid) {
		t.Fatalf("a struct with a part that is not seen is one type of its own")
	}
	over := T.NewNamed("struct_flags", 0)
	T.SetUnderlying(over, partial)
	again := T.NewNamed("Flags", 0)
	T.SetUnderlying(again, over)
	l := Layout{Pointer: 8}
	for _, x := range []Type{partial, over, again, T.Optional(over), T.Array(again, 2), T.Struct([]Field{{Name: "in", Type: over}})} {
		if T.Comparable(x) || !T.HasZero(x) || !T.IsCopy(x) {
			t.Errorf("%s: comparable %v, zero value %v, copied %v", T.String(x), T.Comparable(x), T.HasZero(x), T.IsCopy(x))
		}
	}
	if !T.Comparable(plain) || !T.Comparable(T.Raw(over)) || T.Size(over, l) != 8 || !T.IsPartial(again) {
		t.Errorf("what the part changes besides `==`")
	}
	if cell := T.Cell(Uint32); T.Partial(Uint32) != Uint32 || T.Partial(cell) != cell {
		t.Errorf("a type that is no struct of C was made one with a part that is not seen")
	}
}

// TestFilled says what a struct of an integer that is never 0 has: no zero value, and an optional
// that is as large as it is.
func TestFilled(t *testing.T) {
	T := New()
	plain := T.Struct([]Field{{Name: "number", Type: Uint32}})
	filled := T.Filled(plain)
	if filled == plain || filled != T.Filled(plain) || !T.IsFilled(filled) || T.IsFilled(plain) {
		t.Fatalf("a filled struct is one type of its own")
	}
	over := T.NewNamed("Ref", 0)
	T.SetUnderlying(over, filled)
	again := T.NewNamed("Mark", 0)
	T.SetUnderlying(again, over)
	l := Layout{Pointer: 8}
	for _, c := range []struct {
		x    Type
		zero bool
		size int64
		none int64
	}{
		{plain, true, 4, 8}, {filled, false, 4, 4}, {over, false, 4, 4}, {again, false, 4, 4},
		{T.Array(filled, 2), false, 8, 12}, {T.Array(filled, 0), true, 0, 4}, {T.Optional(over), true, 4, 8},
		{T.Struct([]Field{{Name: "to", Type: over}}), false, 4, 8},
	} {
		if T.HasZero(c.x) != c.zero || T.Size(c.x, l) != c.size || T.Size(T.Optional(c.x), l) != c.none {
			t.Errorf("%s: zero value %v, size %d, optional %d; want %v, %d, %d", T.String(c.x), T.HasZero(c.x), T.Size(c.x, l), T.Size(T.Optional(c.x), l), c.zero, c.size, c.none)
		}
	}
	for _, x := range []Type{
		T.Struct([]Field{{Name: "a", Type: Uint32}, {Name: "b", Type: Uint32}}), T.Struct([]Field{{Name: "a", Type: String}}), T.Struct([]Field{}), T.Cell(Uint32),
	} {
		if T.Filled(x) != x {
			t.Errorf("%s was made a type that is never 0", T.String(x))
		}
	}
}

// TestEndsQuietly asks of values whether a cleanup method runs somewhere when they end.
func TestEndsQuietly(t *testing.T) {
	table := New()
	loud := table.NewNamed("File", 1)
	table.SetUnderlying(loud, table.Struct([]Field{{Name: "n", Type: Int}}))
	table.AddMethod(loud, Method{Name: Cleanup, Mode: ModeInout, Func: 1})
	list := table.NewNamed("List", 2) // a type that leads to itself
	table.SetUnderlying(list, table.Struct([]Field{{Name: "next", Type: table.Optional(table.Shared(list))}, {Name: "name", Type: String}}))
	for _, c := range []struct {
		t    Type
		want bool
	}{
		{Int, true},
		{String, true},
		{list, true},
		{table.Shared(list), true},
		{table.Chan(String, ChanBoth), true},
		{table.Slice(table.Pointer(String)), true},
		{table.Map(String, Int), true},
		{loud, false},
		{table.Shared(loud), false},
		{table.Chan(table.Optional(loud), ChanBoth), false},
		{table.Slice(loud), false},
		{table.Map(String, table.Shared(loud)), false},
		{table.Struct([]Field{{Name: "a", Type: String}, {Name: "b", Type: table.Shared(loud)}}), false},
		{table.Func([]Type{}, []Mode{}, []bool{}, false, Invalid), false},
	} {
		if got := table.EndsQuietly(c.t); got != c.want {
			t.Errorf("%s ends quietly: %v, want %v", table.String(c.t), got, c.want)
		}
	}
}
