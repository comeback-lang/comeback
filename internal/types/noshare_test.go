package types

import "testing"

// TestOfOneGoroutine covers what the marker `unsafe.NoShare` makes of the types that hold it: what a
// value leads to counts, and what a cell, a channel or a function hides does not.
func TestOfOneGoroutine(t *testing.T) {
	c := newConstraints()
	T := &c.T
	marker := named(T, "unsafe.NoShare", NoCopy)
	T.SetNoShare(marker)
	if !T.IsNoShare(marker) || T.IsNoShare(NoCopy) || T.IsNoShare(Invalid) {
		t.Fatal("the marker is not told from other types")
	}
	marked := named(T, "Count", T.Struct([]Field{{Name: "n", Type: Int}, {Name: "_", Type: marker}}))
	token := T.Struct([]Field{{Name: "id", Type: Int}, {Name: "_", Type: NoCopy}})
	any := T.Interface([]IMethod{}, []Type{})
	plain := T.Func([]Type{marked}, []Mode{ModeDefault}, []bool{false}, false, T.Tuple([]Type{marked}))
	open := c.param("P", any)
	wide := c.param("Q", T.Constraint([]IMethod{}, []Term{}, ConsUnshared|ConsOnly))
	result := c.param("R", T.Constraint([]IMethod{}, []Term{}, ConsReturnable|ConsOnly))
	cases := []struct {
		name string
		t    Type
		want bool
	}{
		{"the struct with the marker", marked, true},
		{"a struct that holds one", T.Struct([]Field{{Name: "a", Type: Int}, {Name: "c", Type: marked}}), true},
		{"an array", T.Array(marked, 2), true},
		{"a slice", T.Slice(marked), true},
		{"the entries of a map", T.Map(Int, marked), true},
		{"the keys of a map", T.Map(marked, Int), true},
		{"a pointer", T.Pointer(marked), true},
		{"a raw pointer", T.Raw(marked), true},
		{"an optional", T.Optional(marked), true},
		{"the value of a result", T.Result(marked, Int), true},
		{"the error of a result", T.Result(Int, marked), true},
		{"one of several values", T.Tuple([]Type{Int, marked}), true},
		{"a closed union", T.Interface([]IMethod{}, []Type{Int, marked}), true},
		{"a type parameter that says so", wide, true},
		{"a type parameter for any result", result, true},
		{"a slice of such a type parameter", T.Slice(wide), true},

		{"an int", Int, false},
		{"a struct with `nocopy`", token, false},
		{"a channel", T.Chan(marked, ChanBoth), false},
		{"a function", plain, false},
		{"an interface value", any, false},
		{"a type parameter for every type", open, false},
	}
	for _, k := range cases {
		if got := T.OfOneGoroutine(k.t); got != k.want {
			t.Errorf("%s, `%s`: one goroutine at a time is said to reach it: %v", k.name, T.String(k.t), got)
		}
	}

	// Which constraint admits it.
	for _, k := range []struct {
		name string
		cons Type
		want UnmetKind
	}{
		{"any", any, UnmetShared},
		{"unshared", T.Constraint([]IMethod{}, []Term{}, ConsUnshared|ConsOnly), Met},
		{"returnable", T.Constraint([]IMethod{}, []Term{}, ConsReturnable|ConsOnly), Met},
		{"cloneable", T.Constraint([]IMethod{}, []Term{}, ConsCloneable|ConsOnly), UnmetCloneable},
	} {
		if got := T.Satisfies(marked, k.cons).Kind; got != k.want {
			t.Errorf("`Count` for the constraint `%s`: %d, and not %d", k.name, got, k.want)
		}
		if got := T.Satisfies(token, k.cons).Kind; k.name != "cloneable" && got != Met {
			t.Errorf("a struct with `nocopy` for the constraint `%s`: %d", k.name, got)
		}
	}
	if got := T.Satisfies(wide, any).Kind; got != UnmetShared {
		t.Errorf("a type parameter with `unshared` for one with `any`: %d", got)
	}
	if got := T.Satisfies(open, T.Constraint([]IMethod{}, []Term{}, ConsUnshared|ConsOnly)).Kind; got != Met {
		t.Errorf("a type parameter with `any` for one with `unshared`: %d", got)
	}
}

// TestOfOneGoroutineInARing covers a type that holds itself behind a slice: the search ends, and finds the
// marker on whatever way it lies.
func TestOfOneGoroutineInARing(t *testing.T) {
	T := New()
	marker := named(&T, "unsafe.NoShare", NoCopy)
	T.SetNoShare(marker)
	ring, bare := T.NewNamed("Ring", 0), T.NewNamed("Bare", 0)
	T.SetUnderlying(bare, T.Struct([]Field{{Name: "parts", Type: T.Slice(bare)}, {Name: "n", Type: Int}}))
	T.SetUnderlying(ring, T.Struct([]Field{{Name: "parts", Type: T.Slice(ring)}, {Name: "_", Type: marker}}))
	if T.OfOneGoroutine(bare) || !T.OfOneGoroutine(ring) || !T.OfOneGoroutine(T.Slice(ring)) {
		t.Error("a type that holds itself behind a slice is judged wrongly")
	}
}
