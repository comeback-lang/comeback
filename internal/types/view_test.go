package types

import "testing"

// TestFieldsOfViews pins which fields of a view borrow what they are given, and what that says
// of the view: that it is copied, whether it has a zero value and can be compared, that none is
// cloned, and what the back end sees in place of each field.
func TestFieldsOfViews(t *testing.T) {
	c := newConstraints()
	T := &c.T
	ints := T.Slice(Int)
	entry := T.Struct([]Field{{Name: "keys", Type: ints}})
	point := T.Struct([]Field{{Name: "x", Type: Int}, {Name: "y", Type: Int}})
	of := func(name string, by Type) Field { return Field{Name: name, Type: by, By: by} }
	inner := T.ViewStruct([]Field{of("keys", ints), of("at", Int)})
	cases := []struct {
		name string
		by   Type
		lent bool
		bits bool // lent as the bits of the value, and not as its address
		zero bool // a view with the field has a zero value
	}{
		{"a number", Int, false, false, true},
		{"a string", String, false, false, true},
		{"a struct of a copy type", point, false, false, true},
		{"an array of a copy type", T.Array(Int, 3), false, false, true},
		{"an optional of a copy type", T.Optional(Int), false, false, true},
		{"a slice", ints, true, true, true},
		{"a slice type with a name", c.names, true, true, true},
		{"a map", T.Map(String, Int), true, true, true},
		{"an optional of a slice", T.Optional(ints), true, false, true},
		{"a struct that owns", entry, true, false, false},
		{"an array of slices", T.Array(ints, 2), true, false, false},
		{"a pointer", T.Pointer(point), true, false, false},
		{"a function", T.Func([]Type{Int}, []Mode{}, []bool{}, false, c.none), true, false, false},
		{"a type with a cleanup method", c.handle, true, false, false},
		{"another view", inner, false, false, true},
	}
	for _, x := range cases {
		f := of("f", x.by)
		view := T.ViewStruct([]Field{f, of("n", Int)})
		if T.Lent(f) != x.lent || T.LentBits(f) != x.bits {
			t.Errorf("%s: a field of it borrows: %v, and holds the bits: %v; want %v, %v", x.name, T.Lent(f), T.LentBits(f), x.lent, x.bits)
		}
		if !T.IsView(view) || !T.HoldsBorrow(view) || T.IsBorrow(view) {
			t.Errorf("%s: a view of it is not known as a view", x.name)
		}
		if !T.IsCopy(view) || T.NeedsDrop(view) != (!x.lent && T.NeedsDrop(x.by)) || T.Clones(view) {
			t.Errorf("%s: a view of it is copied: %v, freed: %v, cloned: %v", x.name, T.IsCopy(view), T.NeedsDrop(view), T.Clones(view))
		}
		if T.HasZero(view) != x.zero {
			t.Errorf("%s: a view of it has a zero value: %v; want %v", x.name, T.HasZero(view), x.zero)
		}
		if want := !x.lent && x.by != inner; T.Comparable(view) != want {
			t.Errorf("%s: a view of it can be compared: %v; want %v", x.name, T.Comparable(view), want)
		}
		if T.Satisfies(view, T.Interface([]IMethod{}, []Type{})).Kind != UnmetView {
			t.Errorf("%s: a view of it can be a type argument", x.name)
		}
		B := T.Backend()
		got := B.Field(view, 0).Type
		if (B.Borrowed(got) != Invalid) != x.lent || !x.lent && got != x.by {
			t.Errorf("%s: the back end sees the field as %s", x.name, B.Name(got))
		}
		if x.lent && (B.Writes(got) || B.HoldsBits(got) != x.bits || B.Elem(got) != x.by) {
			t.Errorf("%s: the back end sees the field as %s", x.name, B.Name(got))
		}
	}
}

// TestFieldOfViewDeclaredWithTypeParameter pins that a field which is declared with a type
// parameter borrows in every instance, also in one whose type argument is copied, and is a value
// where the constraint admits copy types alone.
func TestFieldOfViewDeclaredWithTypeParameter(t *testing.T) {
	c := newConstraints()
	T := &c.T
	free, number := c.param("T", T.Interface([]IMethod{}, []Type{})), c.param("N", c.number)
	view := T.ViewStruct([]Field{{Name: "of", Type: free, By: free}, {Name: "n", Type: number, By: number}})
	made := T.Subst(view, []Type{free, number}, []Type{Int, Float64})
	of, n := T.Field(made, 0), T.Field(made, 1)
	if !T.IsView(made) || of.Type != Int || n.Type != Float64 {
		t.Fatalf("the instance is %s", T.Name(made))
	}
	if !T.Lent(of) || T.LentBits(of) || T.Lent(n) {
		t.Errorf("the first field borrows: %v, and holds the bits: %v, and the second borrows: %v; want true, false, false", T.Lent(of), T.LentBits(of), T.Lent(n))
	}
	if B := T.Backend(); B.Borrowed(B.Field(made, 0).Type) == Invalid || B.Borrowed(B.Field(made, 1).Type) != Invalid {
		t.Errorf("the back end sees the instance as %s", B.Name(made))
	}
	plain := T.Struct([]Field{{Name: "of", Type: free}, {Name: "n", Type: number}})
	if T.Subst(plain, []Type{free, number}, []Type{Int, Float64}) == made || T.IsView(plain) {
		t.Errorf("a struct and a view with the same fields are one type")
	}
}

// TestViewThatOwnsAPart pins what a field that is marked `sink` makes of a view: it is a value
// of the view, which is then moved and freed where the type of the field is, while the slice of
// such views and of others stays what a slice is.
func TestViewThatOwnsAPart(t *testing.T) {
	c := newConstraints()
	T := &c.T
	ints := T.Slice(Int)
	view := func(by Type, sink bool) Type {
		return T.ViewStruct([]Field{{Name: "lent", Type: ints, By: ints}, {Name: "f", Type: by, By: by, Sink: sink}})
	}
	borrows := view(ints, false)
	for _, x := range []struct {
		name  string
		view  Type
		moved bool // the view is moved and freed
	}{
		{"a view that owns nothing", borrows, false},
		{"a view that owns a slice", view(ints, true), true},
		{"a view that owns a number", view(Int, true), false},
		{"a view that owns a value with a cleanup method", view(c.handle, true), true},
		{"a view that owns views that own nothing", view(T.Slice(borrows), true), true},
		{"a view that owns a string", view(String, true), false},
	} {
		f := T.Field(x.view, 1)
		if T.Lent(f) == (f.Sink || T.IsCopy(f.By)) {
			t.Errorf("%s: the field is lent: %v", x.name, T.Lent(f))
		}
		if T.IsCopy(x.view) == x.moved || T.NeedsDrop(x.view) != (f.Sink && T.NeedsDrop(f.Type)) || T.Clones(x.view) {
			t.Errorf("%s: it is copied: %v, freed: %v, cloned: %v", x.name, T.IsCopy(x.view), T.NeedsDrop(x.view), T.Clones(x.view))
		}
		for _, held := range []Type{T.Slice(x.view), T.Array(x.view, 2), T.Optional(x.view)} {
			if !T.HoldsBorrow(held) || T.IsView(held) {
				t.Errorf("%s: %s holds a borrow: %v, and is a view: %v", x.name, T.Name(held), T.HoldsBorrow(held), T.IsView(held))
			}
		}
		if T.IsCopy(T.Slice(x.view)) || !T.NeedsDrop(T.Slice(x.view)) || T.Clones(T.Slice(x.view)) == x.moved {
			t.Errorf("%s: a slice of it is copied: %v, freed: %v, cloned: %v", x.name, T.IsCopy(T.Slice(x.view)), T.NeedsDrop(T.Slice(x.view)), T.Clones(T.Slice(x.view)))
		}
		if B := T.Backend(); f.Sink && B.Borrowed(B.Field(x.view, 1).Type) != Invalid {
			t.Errorf("%s: the back end sees the field as %s", x.name, B.Name(B.Field(x.view, 1).Type))
		}
	}
}

// TestViewsBuiltTheSameWay pins which views are converted to each other, and that the back end
// has one struct type for those: it knows nothing of how their fields were declared.
func TestViewsBuiltTheSameWay(t *testing.T) {
	c := newConstraints()
	T := &c.T
	ints := T.Slice(Int)
	free, other := c.param("T", T.Interface([]IMethod{}, []Type{})), c.param("U", T.Interface([]IMethod{}, []Type{}))
	named := func(name string, fields ...Field) Type {
		n := T.NewNamed(name, 0)
		T.SetUnderlying(n, T.ViewStruct(fields))
		return n
	}
	of := named("Of", Field{Name: "of", Type: Int, By: free}, Field{Name: "n", Type: Int, By: Int})
	for _, x := range []struct {
		name string
		to   Type
		same bool
	}{
		{"declared with another type parameter", named("A", Field{Name: "of", Type: Int, By: other}, Field{Name: "n", Type: Int, By: Int}), true},
		{"a field that is a value", named("B", Field{Name: "of", Type: Int, By: Int}, Field{Name: "n", Type: Int, By: Int}), false},
		{"a field that is owned", named("C", Field{Name: "of", Type: Int, By: free, Sink: true}, Field{Name: "n", Type: Int, By: Int}), false},
		{"a field of another name", named("D", Field{Name: "at", Type: Int, By: free}, Field{Name: "n", Type: Int, By: Int}), false},
		{"a field more", named("E", Field{Name: "of", Type: Int, By: free}, Field{Name: "n", Type: Int, By: Int}, Field{Name: "m", Type: Int, By: Int}), false},
	} {
		if T.ConvertibleTo(of, x.to) != x.same || T.Relabels(of, x.to) != x.same || T.Relabels(T.Optional(of), T.Optional(x.to)) != x.same {
			t.Errorf("%s: converted: %v, relabelled: %v; want %v", x.name, T.ConvertibleTo(of, x.to), T.Relabels(of, x.to), x.same)
		}
		if B := T.Backend(); (B.Underlying(of) == B.Underlying(x.to)) != x.same {
			t.Errorf("%s: the back end has %s and %s", x.name, B.Name(B.Underlying(of)), B.Name(B.Underlying(x.to)))
		}
	}
	whole := named("Whole", Field{Name: "xs", Type: ints, By: ints}, Field{Name: "ys", Type: ints, By: ints, Sink: true})
	if B := T.Backend(); T.Underlying(whole) != B.Underlying(whole) || T.Lent(T.Field(T.Underlying(whole), 0)) == T.Lent(T.Field(T.Underlying(whole), 1)) {
		t.Errorf("a view with no other that is built the same way is changed by the back end")
	}
}

// TestMayLend pins what a value may lend a place of: a view the elements of a list that it borrows, and not its own
// fields, and neither of them where what is there holds nothing of the kind.
func TestMayLend(t *testing.T) {
	c := newConstraints()
	T := &c.T
	of := func(name string, by Type) Field { return Field{Name: name, Type: by, By: by} }
	owned := func(name string, by Type) Field { return Field{Name: name, Type: by, By: by, Sink: true} }
	bytes := T.Slice(Uint8)
	row := T.ViewStruct([]Field{of("key", bytes), of("n", Int)})
	rows := T.Slice(row)
	page := T.ViewStruct([]Field{of("rows", rows), of("key", bytes)})
	pair := T.ViewStruct([]Field{of("a", row), of("b", row)})
	item := T.Struct([]Field{{Name: "name", Type: String}, {Name: "list", Type: T.Slice(Int)}})
	own := T.ViewStruct([]Field{of("key", bytes), owned("rows", rows), owned("it", item)})
	tree, trunk := T.NewNamed("main.Tree", 1), T.NewNamed("main.Trunk", 2)
	T.SetUnderlying(tree, T.ViewStruct([]Field{of("kids", T.Slice(tree)), of("key", bytes)}))
	T.SetUnderlying(trunk, T.ViewStruct([]Field{owned("kids", T.Slice(trunk)), of("rows", rows)}))
	cases := []struct {
		name   string
		x, to  Type
		within bool // among what the value borrows
		itself bool // there, or in the value itself
	}{
		{"the row of a list that a view borrows", page, row, true, true},
		{"the list that a view borrows", page, rows, true, true},
		{"any view of a page", page, Invalid, true, true},
		{"a view that reads bytes", row, row, false, true},
		{"any view of what reads bytes", row, Invalid, false, true},
		{"a page in a row", row, page, false, false},
		{"the views in a view", pair, row, false, true},
		{"the rows that a view owns", own, row, false, true},
		{"a page in what a view owns", own, page, false, false},
		{"bytes", bytes, row, false, false},
		{"bytes, for any view", bytes, Invalid, false, false},
		{"a list of items", T.Slice(item), row, false, false},
		{"a list of pages", T.Slice(page), row, true, true},
		{"rows in a row", T.Optional(row), row, false, true},
		{"a borrow of a page", T.Borrow(page, true, false), page, true, true},
		{"the rows of a borrowed page", T.Borrow(page, true, false), row, true, true},
		{"a tree among the trees that it borrows", tree, tree, true, true},
		{"a row in a tree of trees", tree, row, false, false},
		{"a tree among those that it owns", trunk, trunk, false, true},
		{"the rows of a tree that owns the others", trunk, row, true, true},
	}
	for _, x := range cases {
		if got := T.MayLend(x.x, x.to, false); got != x.within {
			t.Errorf("%s: may be among what the value borrows: %v; want %v", x.name, got, x.within)
		}
		if got := T.MayLend(x.x, x.to, true); got != x.itself {
			t.Errorf("%s: may be there or in the value itself: %v; want %v", x.name, got, x.itself)
		}
	}
}
