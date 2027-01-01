package types

import "testing"

// lends returns a function type that takes the parameters given in the modes given, and whose
// result borrows from parameter from in the way that how says.
func lends(T *Table, params []Type, modes []Mode, result Type, from int, how Lending) Type {
	return T.Borrowing(T.Func(params, modes, make([]bool, len(params)), false, T.Tuple([]Type{result})), From(from, how))
}

// lendsSelf is lends for a clause that names the variable which holds a view.
func lendsSelf(T *Table, params []Type, modes []Mode, result Type, from int, how Lending) Type {
	clause := Clause{Sources: []Source{{At: from, Self: true}}, Lends: []Lending{how}}
	return T.Borrowing(T.Func(params, modes, make([]bool, len(params)), false, T.Tuple([]Type{result})), clause)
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
	counts := T.Map(String, Int)
	tally := named(T, "Tally", T.ViewStruct([]Field{of("counts", counts)}))
	call := T.Func([]Type{}, []Mode{}, []bool{}, false, c.none)
	read, write, give := []Mode{ModeDefault}, []Mode{ModeInout}, []Mode{ModeSink}
	for _, r := range []struct {
		param  Type
		mode   []Mode
		result Type
		how    Lending
		self   bool
		lent   string
		whole  bool // the parameter is the place of the argument
		name   string
	}{
		{entries, read, entry, 0, false, "&Entry", false, "func(p []Entry) Entry from p"},
		{entries, write, entry, 0, false, "&inout Entry", false, "func(p inout []Entry) Entry from p"},
		{entry, read, ints, 0, false, "&[]int", true, "func(p Entry) []int from p"},
		{entry, read, Int, 0, false, "&int", true, "func(p Entry) int from p"},
		{point, read, Int, 0, false, "&int", true, "func(p Point) int from p"},
		{entries, read, T.Optional(entry), LendsMaybe, false, "&Entry?", false, "func(p []Entry) Entry? from p"},
		{entries, read, T.Optional(entry), 0, false, "&(Entry?)", false, "func(p []Entry) Entry? from p"},
		{entries, read, T.Result(entry, bad), 0, false, "&Entry ! Bad", false, "func(p []Entry) Entry ! Bad from p"},
		// Of a slice a window is lent, by its bits, and the place itself where the result is
		// declared with a type parameter.
		{ints, read, ints, 0, false, "&[]int", false, "func(p []int) []int from p"},
		{ints, read, ints, LendsWhole, false, "&[]int", true, "func(p []int) []int from p"},
		// A function value that borrows is a value, and one that a type parameter stands for
		// is a place. The value may have captured the address of the parameter, or of a part
		// of it: that is the place of the argument, and not of a copy.
		{entry, read, call, 0, false, "func()", true, "func(p Entry) (func()) from p"},
		{entry, read, call, LendsWhole, false, "&func()", true, "func(p Entry) (func()) from p"},
		{entry, read, T.Slice(call), 0, false, "&[]func()", true, "func(p Entry) ([]func()) from p"},
		{call, give, call, 0, false, "func()", false, "func(p sink func()) (func()) from p"},
		// A view is a value, and so is a slice of views, but for a window of what the parameter
		// holds. The clause is written where the view could refer to another parameter too.
		{ints, read, row, 0, false, "Row", false, "func([]int) Row"},
		{entry, read, row, 0, false, "Row", true, "func(Entry) Row"},
		{entry, read, link, 0, false, "Link", true, "func(Entry) Link"},
		{ints, read, at, 0, false, "At", false, "func([]int) At"},
		// A view has a map by its handle, as it has a window of a slice.
		{counts, read, tally, 0, false, "Tally", false, "func(map[string]int) Tally"},
		{counts, read, row, 0, false, "Row", false, "func(map[string]int) Row"},
		{entry, read, tally, 0, false, "Tally", true, "func(Entry) Tally"},
		{T.Slice(row), read, T.Slice(row), 0, false, "[]Row", false, "func([]Row) []Row"},
		{T.Slice(row), read, T.Slice(row), 0, true, "&[]Row", false, "func(p []Row) []Row from &p"},
		{row, read, ints, 0, false, "&[]int", false, "func(p Row) []int from p"},
		{row, read, ints, 0, true, "&[]int", true, "func(p Row) []int from &p"},
	} {
		x := lends(T, []Type{r.param}, r.mode, r.result, 0, r.how)
		if r.self {
			x = lendsSelf(T, []Type{r.param}, r.mode, r.result, 0, r.how)
		}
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
// result is a slice, a map that is only read, an optional or a function: there the first lends a place that
// can be given another value, and the second a window, a handle, a place that may be missing, or a function that
// borrows.
func TestLendingOfAnInstance(t *testing.T) {
	c := newConstraints()
	T := &c.T
	p := T.NewParam("T", 0)
	entry := named(T, "Entry", T.Struct([]Field{{Name: "keys", Type: T.Slice(Int)}}))
	names, bad := named(T, "Names", T.Slice(String)), named(T, "Bad", T.Struct([]Field{}))
	generic := lends(T, []Type{T.Slice(p)}, []Mode{ModeDefault}, p, 0, LendsWhole)
	maybe := lends(T, []Type{T.Slice(p)}, []Mode{ModeDefault}, T.Optional(p), 0, LendsWhole|LendsMaybe)
	fails := lends(T, []Type{T.Slice(p)}, []Mode{ModeDefault}, T.Result(p, bad), 0, LendsWhole)
	if T.Lends(generic, 0)&LendsWhole == 0 {
		t.Errorf("a function with a type parameter does not say that it lends the whole place")
	}
	for _, r := range []struct {
		arg  Type
		same bool
	}{
		{Int, true}, {String, true}, {entry, true}, {T.Pointer(entry), true}, {T.Array(Int, 2), true},
		{T.Map(String, Int), false}, {T.Slice(Int), false}, {names, false}, {T.Optional(entry), false}, {T.Func([]Type{}, []Mode{}, []bool{}, false, c.none), false},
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

// TestLendingOfAMapToWrite pins the one way in which a map differs from a slice: the function that lends it to be
// written through lends the place of it, since it may get another table, so there an instance and the function that is
// written with the type are of one type.
func TestLendingOfAMapToWrite(t *testing.T) {
	c := newConstraints()
	T := &c.T
	p := T.NewParam("T", 0)
	generic := lends(T, []Type{T.Slice(p)}, []Mode{ModeInout}, p, 0, LendsWhole)
	for _, r := range []struct {
		arg  Type
		same bool
	}{{T.Map(String, Int), true}, {T.Slice(Int), false}} {
		made, written := T.Subst(generic, []Type{p}, []Type{r.arg}), lends(T, []Type{T.Slice(r.arg)}, []Mode{ModeInout}, r.arg, 0, 0)
		if (made == written) != r.same || T.SameLending(made, written) != r.same {
			t.Errorf("`%s` made for %s and written with it are one type: %v, want %v", T.String(written), T.String(r.arg), made == written, r.same)
		}
		if bits := T.LendsBits(r.arg, T.Lends(written, 0), T.LendsToWrite(written, 0)); bits == r.same {
			t.Errorf("`%s` lends bits: %v, want %v", T.String(written), bits, !r.same)
		}
	}
}

// TestLendingOfAnInstanceWithSeveralResults pins the same where the function returns more than
// one result: each of them is told apart as the one result of a function is, and where the type
// argument is copied, the instance lends a place and the function that is written with that type
// returns a value.
func TestLendingOfAnInstanceWithSeveralResults(t *testing.T) {
	c := newConstraints()
	T := &c.T
	p := T.NewParam("T", 0)
	entry := named(T, "Entry", T.Struct([]Field{{Name: "keys", Type: T.Slice(Int)}}))
	declared := func(param Type, results []Type) Type {
		clause := Clause{Sources: []Source{{At: 0}}, Lends: []Lending{}}
		for _, r := range results {
			clause.Lends = append(clause.Lends, T.LendingOf(r, true, false))
		}
		return T.Borrowing(T.Func([]Type{param}, []Mode{ModeDefault}, []bool{false}, false, T.Tuple(results)), clause)
	}
	generic := declared(T.Slice(p), []Type{Int, p, p})
	for _, r := range []struct {
		arg  Type
		same bool
	}{{entry, true}, {T.Map(String, Int), false}, {T.Pointer(entry), true}, {Int, false}, {T.Slice(Int), false}, {T.Optional(entry), false}} {
		made, written := T.Subst(generic, []Type{p}, []Type{r.arg}), declared(T.Slice(r.arg), []Type{Int, r.arg, r.arg})
		if (made == written) != r.same || T.SameLending(made, written) != r.same {
			t.Errorf("`%s` made for %s and written with it are one type: %v, want %v", T.String(written), T.String(r.arg), made == written, r.same)
		}
	}
}

// TestSeveralResultsThatAreLent pins the same for functions with several results: one whose
// type is copied is a value, as a view is, each other is a place, and a type parameter stands
// for a place whatever its type argument is.
func TestSeveralResultsThatAreLent(t *testing.T) {
	c := newConstraints()
	T := &c.T
	p := T.NewParam("T", 0)
	ints := T.Slice(Int)
	entry := named(T, "Entry", T.Struct([]Field{{Name: "keys", Type: ints}}))
	point := named(T, "Point", T.Struct([]Field{{Name: "x", Type: Int}}))
	row := named(T, "Row", T.ViewStruct([]Field{{Name: "keys", Type: ints, By: ints}}))
	bad := named(T, "Bad", T.Struct([]Field{}))
	entries := T.Slice(entry)
	for _, r := range []struct {
		param   Type
		self    bool
		mode    Mode
		results []Type
		by      Type // what the type parameter stands for
		fails   bool
		lent    string
		whole   bool
	}{
		{entries, false, ModeDefault, []Type{entry, Int}, Int, false, "(&Entry, int)", false},
		{entries, false, ModeInout, []Type{entry, point, entry}, Int, false, "(&inout Entry, Point, &inout Entry)", false},
		{ints, false, ModeDefault, []Type{ints, ints}, Int, false, "(&[]int, &[]int)", false},
		{ints, false, ModeDefault, []Type{row, ints}, Int, true, "(Row, &[]int) ! Bad", false},
		{ints, false, ModeDefault, []Type{row, Int}, Int, true, "(Row, int) ! Bad", false},
		{entry, false, ModeDefault, []Type{ints, Bool}, Int, false, "(&[]int, bool)", true},
		{point, false, ModeDefault, []Type{Int, Int}, Int, false, "(int, int)", false},
		{T.Slice(p), false, ModeDefault, []Type{p, Int}, Int, false, "(&int, int)", false},
		{T.Slice(p), false, ModeInout, []Type{Int, p}, ints, false, "(int, &inout []int)", false},
		{T.Slice(row), true, ModeDefault, []Type{T.Slice(row), row}, Int, false, "(&[]Row, Row)", false},
		{T.Slice(row), false, ModeDefault, []Type{T.Slice(row), row}, Int, false, "([]Row, Row)", false},
	} {
		clause := Clause{Sources: []Source{{At: 0, Self: r.self}}, Lends: []Lending{}}
		for _, result := range r.results {
			clause.Lends = append(clause.Lends, T.LendingOf(result, true, r.self))
		}
		results := T.Tuple(r.results)
		if r.fails {
			results = T.Tuple([]Type{T.Result(results, bad)})
		}
		x := T.Borrowing(T.Func([]Type{r.param}, []Mode{r.mode}, []bool{false}, false, results), clause)
		x = T.Subst(x, []Type{p}, []Type{r.by})
		lent := T.LentResults(x)
		if r.fails {
			lent = T.At(lent, 0)
		}
		if got := T.String(lent); got != r.lent {
			t.Errorf("%s: the passes after the checker have `%s`, want `%s`", T.String(x), got, r.lent)
		}
		B := T.Backend()
		if B.LentResults(x) != B.Results(x) {
			t.Errorf("%s: the results that the back end has are changed again", T.String(x))
		}
		for _, table := range []Table{*T, B} {
			if got := table.ParamLentWhole(x, 0); got != r.whole {
				t.Errorf("%s: the parameter is the place of the argument: %v, want %v", T.String(x), got, r.whole)
			}
		}
	}
}

// TestTypesThatHoldAnAddress pins which values that borrow may hold the address of a place, and which have only
// the bits of a slice or the handle of a map.
func TestTypesThatHoldAnAddress(t *testing.T) {
	c := newConstraints()
	T := &c.T
	ints, counts := T.Slice(Int), T.Map(String, Int)
	entry := named(T, "Entry", T.Struct([]Field{{Name: "keys", Type: ints}}))
	of := func(name string, by Type) Field { return Field{Name: name, Type: by, By: by} }
	row := named(T, "Row", T.ViewStruct([]Field{of("keys", ints), of("counts", counts)}))
	link := named(T, "Link", T.ViewStruct([]Field{of("to", entry)}))
	any := T.Interface([]IMethod{}, []Type{})
	call := T.Func([]Type{}, []Mode{}, []bool{}, false, c.none)
	for _, r := range []struct {
		x    Type
		want bool
	}{
		{row, false},
		{T.Slice(row), false},
		{T.Optional(row), false},
		{T.Tuple([]Type{row, Int}), false},
		{link, true},
		{T.Slice(link), true},
		{T.Optional(link), true},
		{T.Tuple([]Type{Int, link}), true},
		{T.Result(Int, link), true},
		{any, true},
		{call, true},
	} {
		if got := T.HoldsAddress(r.x); got != r.want {
			t.Errorf("`%s` may hold an address: %v, want %v", T.String(r.x), got, r.want)
		}
	}
}

// TestNamesOfAPath pins how a part of a parameter is written: with the names that lead to it,
// and without those of the embedded structs on the way where the name alone finds it.
func TestNamesOfAPath(t *testing.T) {
	c := newConstraints()
	T := &c.T
	ints := T.Slice(Int)
	field := func(name string, of Type) Field { return Field{Name: name, Type: of} }
	head := named(T, "Head", T.Struct([]Field{field("n", Int), field("names", ints)}))
	inner := named(T, "Inner", T.Struct([]Field{field("n", Int), field("buf", ints), {Name: "Head", Type: head, Embedded: true}}))
	msg := named(T, "Msg", T.Struct([]Field{field("n", Int), {Name: "Inner", Type: inner, Embedded: true}, field("head", head)}))
	for _, r := range []struct {
		path []int32
		name string
	}{
		{[]int32{}, ""},
		{[]int32{0}, ".n"},
		{[]int32{1}, ".Inner"},
		{[]int32{1, 1}, ".buf"},
		// Msg has an n of its own, so the one of Inner is named with the way to it.
		{[]int32{1, 0}, ".Inner.n"},
		{[]int32{1, 2}, ".Head"},
		{[]int32{1, 2, 1}, ".names"},
		{[]int32{1, 2, 0}, ".Inner.Head.n"},
		{[]int32{2, 1}, ".head.names"},
		{[]int32{0, 0}, ".n.?"},
		{[]int32{7}, ".?"},
	} {
		if name := T.PathText(msg, r.path); name != r.name {
			t.Errorf("the path %v is written %q, and should be %q", r.path, name, r.name)
		}
	}
}

// TestWhereAStringMayLie pins which types a function may find a string in, or bytes, when it is
// lent a value of them: a type that leads back to itself ends, a key of a map is never lent, and
// an interface value may hold anything.
func TestWhereAStringMayLie(t *testing.T) {
	c := newConstraints()
	T := &c.T
	field := func(of Type) Field { return Field{Name: "f", Type: of} }
	bytes := T.Slice(Uint8)
	ring := T.NewNamed("Ring", 0)
	T.SetUnderlying(ring, T.Struct([]Field{{Name: "n", Type: Int}, {Name: "next", Type: T.Pointer(ring)}}))
	text := named(T, "Text", String)
	octet := named(T, "Octet", Uint8)
	for _, r := range []struct {
		typ             Type
		strings, octets bool
	}{
		{String, true, false},
		{text, true, false},
		{Int, false, false},
		{Bool, false, false},
		{bytes, false, true},
		{T.Slice(octet), false, true},
		{T.Slice(Int), false, false},
		{T.Slice(bytes), false, true},
		{T.Slice(String), true, false},
		{T.Array(String, 2), true, false},
		{T.Map(String, Int), false, false},
		{T.Map(Int, T.Optional(text)), true, false},
		{T.Pointer(T.Struct([]Field{field(bytes), field(text)})), true, true},
		{ring, false, false},
		{T.Slice(ring), false, false},
		{T.Interface([]IMethod{}, []Type{}), true, false},
	} {
		if got := T.MayHoldString(r.typ); got != r.strings {
			t.Errorf("%s: a string may lie in it: %v, and should be %v", T.String(r.typ), got, r.strings)
		}
		if got := T.HoldsBytes(r.typ); got != r.octets {
			t.Errorf("%s: bytes lie in it: %v, and should be %v", T.String(r.typ), got, r.octets)
		}
	}
}

// TestWhatLeadsOut pins through which types a function that is lent a value may change something
// that lies outside of it, however deep that lies, and what a type parameter says of it.
func TestWhatLeadsOut(t *testing.T) {
	c := newConstraints()
	T := &c.T
	field := func(of Type) Field { return Field{Name: "f", Type: of} }
	call := T.Func([]Type{}, []Mode{}, []bool{}, false, T.Tuple([]Type{}))
	ring := T.NewNamed("Ring", 0)
	T.SetUnderlying(ring, T.Struct([]Field{{Name: "n", Type: Int}, {Name: "next", Type: T.Pointer(ring)}}))
	open := T.Interface([]IMethod{}, []Type{})
	for _, r := range []struct {
		typ  Type
		does bool
	}{
		{Int, false},
		{String, false},
		{T.Slice(T.Struct([]Field{field(T.Map(String, Int))})), false},
		{ring, false},
		{call, true},
		{T.Shared(Int), true},
		{T.Raw(Int), true},
		{T.Cell(Int), true},
		{open, true},
		{T.Slice(call), true},
		{T.Struct([]Field{field(Int), field(T.Optional(T.Raw(Int)))}), true},
		{T.Map(String, T.Pointer(T.Struct([]Field{field(T.Cell(Int))}))), true},
		{T.Result(T.Slice(Int), String), false},
		{T.Struct([]Field{field(T.Result(T.Shared(Int), String))}), true},
		{T.Slice(T.Result(Int, T.Raw(Int))), true},
		{T.Result(T.Tuple([]Type{Int, call}), String), true},
		{T.Interface([]IMethod{}, []Type{Int, String}), false},
		{T.Interface([]IMethod{}, []Type{Int, T.Struct([]Field{field(open)})}), true},
		{c.param("N", c.number), false},
		{c.param("C", c.copyable), true},
		{Invalid, true},
	} {
		if got := T.LeadsOut(r.typ); got != r.does {
			t.Errorf("%s: it leads out: %v, and should be %v", T.String(r.typ), got, r.does)
		}
	}
}
