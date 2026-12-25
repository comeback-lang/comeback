package types

import "testing"

// lends returns a function type that takes the parameters given in the modes given, and whose
// result borrows from parameter from in the way that how says.
func lends(T *Table, params []Type, modes []Mode, result Type, from int, how Lending) Type {
	return T.Borrowing(T.Func(params, modes, make([]bool, len(params)), false, T.Tuple([]Type{result})), from, how)
}

// TestResultsThatAFunctionTypeLends pins what the passes after the checker have for the result of
// each function type with a `from` clause, how the parameter that the clause names is passed, and
// what the type is called in a message.
func TestResultsThatAFunctionTypeLends(t *testing.T) {
	c := newConstraints()
	T := &c.T
	ints := T.Slice(Int)
	entry := named(T, "Entry", T.Struct([]Field{{Name: "keys", Type: ints}}))
	entries, bad := T.Slice(entry), named(T, "Bad", T.Struct([]Field{}))
	point := named(T, "Point", T.Struct([]Field{{Name: "x", Type: Int}}))
	of := func(name string, by Type) Field { return Field{Name: name, Type: by, By: by} }
	row := named(T, "Row", T.ViewStruct([]Field{of("keys", ints)}))
	link := named(T, "Link", T.ViewStruct([]Field{of("to", entry)}))
	at := named(T, "At", T.ViewStruct([]Field{of("some", T.Optional(ints))}))
	call := T.Func([]Type{}, []Mode{}, []bool{}, false, c.none)
	read, write, give := []Mode{ModeDefault}, []Mode{ModeInout}, []Mode{ModeSink}
	for _, r := range []struct {
		param  Type
		mode   []Mode
		result Type
		how    Lending
		lent   string
		whole  bool // the parameter is the place of the argument
		name   string
	}{
		{entries, read, entry, 0, "&Entry", false, "func(p []Entry) Entry from p"},
		{entries, write, entry, 0, "&inout Entry", false, "func(p inout []Entry) Entry from p"},
		{entry, read, ints, 0, "&[]int", true, "func(p Entry) []int from p"},
		{entry, read, Int, 0, "&int", true, "func(p Entry) int from p"},
		{point, read, Int, 0, "&int", true, "func(p Point) int from p"},
		{entries, read, T.Optional(entry), LendsMaybe, "&Entry?", false, "func(p []Entry) Entry? from p"},
		{entries, read, T.Optional(entry), 0, "&(Entry?)", false, "func(p []Entry) Entry? from p"},
		{entries, read, T.Result(entry, bad), 0, "&Entry ! Bad", false, "func(p []Entry) Entry ! Bad from p"},
		// Of a slice a window is lent, by its bits, and the place itself where the result is
		// declared with a type parameter.
		{ints, read, ints, 0, "&[]int", false, "func(p []int) []int from p"},
		{ints, read, ints, LendsWhole, "&[]int", true, "func(p []int) []int from p"},
		// A function value that borrows is a value, and one that a type parameter stands for
		// is a place.
		{entry, read, call, 0, "func()", false, "func(p Entry) (func()) from p"},
		{entry, read, call, LendsWhole, "&func()", true, "func(p Entry) (func()) from p"},
		{entry, read, T.Slice(call), 0, "&[]func()", true, "func(p Entry) ([]func()) from p"},
		{call, give, call, 0, "func()", false, "func(p sink func()) (func()) from p"},
		// A view is a value, and so is a slice of views, but for a window of what the parameter
		// holds. The clause is written where the view could refer to another parameter too.
		{ints, read, row, 0, "Row", false, "func([]int) Row"},
		{entry, read, row, 0, "Row", true, "func(Entry) Row"},
		{entry, read, link, 0, "Link", true, "func(Entry) Link"},
		{ints, read, at, 0, "At", false, "func([]int) At"},
		{T.Slice(row), read, T.Slice(row), 0, "[]Row", false, "func([]Row) []Row"},
		{T.Slice(row), read, T.Slice(row), LendsSelf, "&[]Row", false, "func(p []Row) []Row from &p"},
		{row, read, ints, 0, "&[]int", false, "func(p Row) []int from p"},
		{row, read, ints, LendsSelf, "&[]int", true, "func(p Row) []int from &p"},
	} {
		x := lends(T, []Type{r.param}, r.mode, r.result, 0, r.how)
		if got := T.String(x); got != r.name {
			t.Errorf("`%s` is called `%s`", r.name, got)
		}
		lent := T.LentResults(x)
		if got := T.String(T.At(lent, 0)); T.Count(lent) != 1 || got != r.lent {
			t.Errorf("%s: the passes after the checker have `%s`, want `%s`", r.name, got, r.lent)
		}
		B := T.Backend()
		if got := B.String(B.At(B.Results(x), 0)); got != r.lent {
			t.Errorf("%s: the back end has `%s`, want `%s`", r.name, got, r.lent)
		}
		for _, table := range []Table{*T, B} {
			if got := table.ParamLentWhole(x, 0); got != r.whole {
				t.Errorf("%s: the parameter is the place of the argument: %v, want %v", r.name, got, r.whole)
			}
		}
	}

	// The clause of a view is written where two parameters could be meant.
	two := lends(T, []Type{ints, ints}, []Mode{ModeDefault, ModeDefault}, row, 1, 0)
	if got := T.String(two); got != "func(_ []int, p []int) Row from p" {
		t.Errorf("the type is called `%s`", got)
	}
}

// TestLendingOfAnInstance pins that a function which is declared with a type parameter has, for
// each type argument, the type of the function that is written with that type, but where the
// result is a slice, an optional or a function: there the first lends a place that can be given
// another value, and the second a window, a place that may be missing, or a function that borrows.
func TestLendingOfAnInstance(t *testing.T) {
	c := newConstraints()
	T := &c.T
	p := T.NewParam("T", 0)
	entry := named(T, "Entry", T.Struct([]Field{{Name: "keys", Type: T.Slice(Int)}}))
	names, bad := named(T, "Names", T.Slice(String)), named(T, "Bad", T.Struct([]Field{}))
	generic := lends(T, []Type{T.Slice(p)}, []Mode{ModeDefault}, p, 0, LendsWhole)
	maybe := lends(T, []Type{T.Slice(p)}, []Mode{ModeDefault}, T.Optional(p), 0, LendsWhole|LendsMaybe)
	fails := lends(T, []Type{T.Slice(p)}, []Mode{ModeDefault}, T.Result(p, bad), 0, LendsWhole)
	if T.Lends(generic)&LendsWhole == 0 {
		t.Errorf("a function with a type parameter does not say that it lends the whole place")
	}
	for _, r := range []struct {
		arg  Type
		same bool
	}{
		{Int, true}, {String, true}, {entry, true}, {T.Map(String, Int), true}, {T.Pointer(entry), true}, {T.Array(Int, 2), true},
		{T.Slice(Int), false}, {names, false}, {T.Optional(entry), false}, {T.Func([]Type{}, []Mode{}, []bool{}, false, c.none), false},
	} {
		for _, f := range []struct {
			generic Type
			result  Type
			how     Lending
		}{{generic, r.arg, 0}, {maybe, T.Optional(r.arg), LendsMaybe}, {fails, T.Result(r.arg, bad), 0}} {
			made := T.Subst(f.generic, []Type{p}, []Type{r.arg})
			written := lends(T, []Type{T.Slice(r.arg)}, []Mode{ModeDefault}, f.result, 0, f.how)
			if (made == written) != r.same || T.SameLending(made, written) != r.same {
				t.Errorf("`%s` made for %s and written with it are one type: %v, want %v", T.String(written), T.String(r.arg), made == written, r.same)
			}
		}
	}
}
