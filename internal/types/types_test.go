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
	if tab.Func([]Type{Int}, false, none) != tab.Func([]Type{Int}, false, none) ||
		tab.Func([]Type{tab.Slice(Int)}, false, none) == tab.Func([]Type{tab.Slice(Int)}, true, none) {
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
		{tab.Func([]Type{Int, tab.Slice(String)}, true, none), "func(int, ...string)"},
		{tab.Func([]Type{}, false, tab.Tuple([]Type{Int})), "func() int"},
		{tab.Func([]Type{String}, false, tab.Tuple([]Type{Int, Bool})), "func(string) (int, bool)"},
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
	if got := strings.Join(tab.Names(wheel), " "); got != "Circle spokes Area Shape Tag r Name Close name id" {
		t.Errorf("Names(Wheel) = %s", got)
	}
	if len(tab.Methods(shape)) != 2 || tab.Methods(shape)[1].Name != "Close" || len(tab.Methods(Int)) != 0 {
		t.Errorf("Methods is wrong")
	}
}
