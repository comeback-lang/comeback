package types

import "testing"

// TestBorrowing holds what the mark of a `from` clause is in the type of a function: a
// type of its own for each parameter that the result may borrow from, which stands for
// no function type without the mark and for none with another, and which keeps the
// mark when its type parameters are replaced.
func TestBorrowing(t *testing.T) {
	T := New()
	P := T.NewParam("P", 0)
	seq := func(item Type) Type {
		yield := T.Func([]Type{item}, []Mode{ModeDefault}, []bool{false}, false, T.Tuple([]Type{Bool}))
		return T.Mutating(T.Func([]Type{yield}, []Mode{ModeDefault}, []bool{false}, false, T.Tuple([]Type{})))
	}
	values := func(item Type) Type {
		return T.Func([]Type{T.Slice(item), Int}, []Mode{ModeDefault, ModeDefault}, []bool{false, false}, false, T.Tuple([]Type{seq(item)}))
	}
	plain := values(Int)
	first := T.Borrowing(plain, From(0, 0))
	second := T.Borrowing(plain, From(1, 0))
	receiver := T.Borrowing(plain, From(-1, 0))

	// One type for each source, and the same type every time it is asked for.
	for _, pair := range [][2]Type{{plain, first}, {plain, second}, {plain, receiver}, {first, second}, {first, receiver}, {second, receiver}} {
		if pair[0] == pair[1] {
			t.Errorf("`%s` and `%s` are one type", T.String(pair[0]), T.String(pair[1]))
		}
	}
	if again := T.Borrowing(plain, From(0, 0)); again != first {
		t.Errorf("the type that borrows from the first parameter is made twice: %d and %d", first, again)
	}

	// What the mark says, and the type without it.
	for _, c := range []struct {
		name  string
		typ   Type
		from  int
		marks bool
	}{
		{"no mark", plain, 0, false},
		{"the first parameter", first, 0, true},
		{"the second parameter", second, 1, true},
		{"the receiver", receiver, -1, true},
		{"a type that is no function", T.Slice(Int), 0, false},
		{"the invalid type", Invalid, 0, false},
	} {
		from, ok := T.SourceAt(c.typ)
		if ok != c.marks || ok != T.Borrows(c.typ) || from.At != c.from {
			t.Errorf("%s: SourceAt is %d, %v; want %d, %v", c.name, from.At, ok, c.from, c.marks)
		}
		if c.typ != Invalid && T.Owning(c.typ) != T.Owning(T.Owning(c.typ)) {
			t.Errorf("%s: Owning takes a second step", c.name)
		}
	}
	for _, marked := range []Type{first, second, receiver} {
		if T.Owning(marked) != plain {
			t.Errorf("`%s` without its mark is `%s`", T.String(marked), T.String(T.Owning(marked)))
		}
	}
	if T.Owning(plain) != plain {
		t.Errorf("a type without the mark is not its own owning type")
	}

	// Nothing is marked twice, and nothing but a parameter of the function is named.
	for _, c := range []struct {
		name string
		got  Type
		want Type
	}{
		{"a marked type marked again", T.Borrowing(first, From(1, 0)), first},
		{"a parameter the function does not have", T.Borrowing(plain, From(2, 0)), plain},
		{"a place before the receiver", T.Borrowing(plain, From(-2, 0)), plain},
		{"a type that is no function", T.Borrowing(T.Slice(Int), From(0, 0)), T.Slice(Int)},
	} {
		if c.got != c.want {
			t.Errorf("%s: `%s`, want `%s`", c.name, T.String(c.got), T.String(c.want))
		}
	}

	// The mark is read in the name of the type, so that a message can tell the two.
	if T.String(first) == T.String(plain) || T.String(first) == T.String(second) || T.String(receiver) == T.String(first) {
		t.Errorf("the names do not tell the marks apart: `%s`, `%s`, `%s`, `%s`", T.String(plain), T.String(first), T.String(second), T.String(receiver))
	}

	// A function with the mark stands for none without it, and the other way round.
	for _, pair := range [][2]Type{{first, plain}, {plain, first}, {first, second}, {receiver, plain}} {
		a, b := pair[0], pair[1]
		if T.AssignableTo(a, b) {
			t.Errorf("`%s` is assignable to `%s`", T.String(a), T.String(b))
		}
		if T.Widens(a, b) {
			t.Errorf("`%s` widens to `%s`", T.String(a), T.String(b))
		}
		if T.SameButWhole(a, b) {
			t.Errorf("`%s` and `%s` are the same but for `inout var`", T.String(a), T.String(b))
		}
		if _, ok := T.ReadsApart(a, b); ok {
			t.Errorf("`%s` and `%s` differ only in what they read", T.String(a), T.String(b))
		}
		if T.Unify(a, b, []Type{}, []Type{}, []bool{}, true) {
			t.Errorf("`%s` unifies with `%s`", T.String(a), T.String(b))
		}
	}
	if !T.AssignableTo(first, first) || !T.Unify(first, first, []Type{}, []Type{}, []bool{}, false) {
		t.Errorf("a marked type does not stand for itself")
	}

	// An instance keeps the mark of the function it is made of.
	generic := T.Borrowing(values(P), From(0, 0))
	made := T.Subst(generic, []Type{P}, []Type{Int})
	if made != first {
		t.Errorf("the instance is `%s`, want `%s`", T.String(made), T.String(first))
	}
	if T.Subst(values(P), []Type{P}, []Type{Int}) != plain {
		t.Errorf("an instance of a function without the mark gained one")
	}
	bound := []Type{Invalid}
	if !T.Unify(generic, first, []Type{P}, bound, []bool{false}, false) || bound[0] != Int {
		t.Errorf("a marked type with a type parameter does not unify with its instance: %s", T.String(bound[0]))
	}
	if T.Unify(generic, plain, []Type{P}, []Type{Invalid}, []bool{false}, true) {
		t.Errorf("a marked type with a type parameter unifies with a type without the mark")
	}
}

// TestClauses pins what tells two clauses apart, and what each is called: which parameters are
// named, by which `&` and through which fields, and how each of several results borrows. The
// order in which a program writes the names is no part of the type.
func TestClauses(t *testing.T) {
	c := newConstraints()
	T := &c.T
	bytes := T.Slice(Uint8)
	row := named(T, "Row", T.ViewStruct([]Field{{Name: "key", Type: bytes, By: bytes}}))
	inner := named(T, "Inner", T.Struct([]Field{{Name: "len", Type: Int}, {Name: "data", Type: bytes}}))
	page := named(T, "Page", T.Struct([]Field{{Name: "n", Type: Int}, {Name: "buf", Type: bytes}, {Name: "in", Type: inner}}))
	bad := named(T, "Bad", T.Struct([]Field{}))
	fn := func(params []Type, results ...Type) Type {
		return T.Func(params, make([]Mode, len(params)), make([]bool, len(params)), false, T.Tuple(results))
	}
	one := func(at int, path ...int32) []Source { return []Source{{At: at, Path: path}} }
	both := []Source{{At: 0}, {At: 1}}
	name := "`%s`: %s"
	made := map[string]Type{}
	for _, r := range []struct {
		sig  Type
		from []Source
		how  []Lending
		name string
	}{
		{fn([]Type{bytes, bytes}, bytes), one(0), []Lending{0}, "func(p []uint8, _ []uint8) []uint8 from p"},
		{fn([]Type{bytes, bytes}, bytes), both, []Lending{0}, "func(p []uint8, q []uint8) []uint8 from (p, q)"},
		{fn([]Type{bytes, bytes}, row), both, []Lending{0}, "func(p []uint8, q []uint8) Row from (p, q)"},
		{fn([]Type{row, row}, row), []Source{{At: 0}, {At: 1, Self: true}}, []Lending{0}, "func(p Row, q Row) Row from (p, &q)"},
		{fn([]Type{page}, bytes), one(0), []Lending{0}, "func(p Page) []uint8 from p"},
		{fn([]Type{page}, bytes), one(0, 1), []Lending{0}, "func(p Page) []uint8 from p.buf"},
		{fn([]Type{page}, bytes), one(0, 2, 1), []Lending{0}, "func(p Page) []uint8 from p.in.data"},
		{fn([]Type{page}, bytes), []Source{{At: 0, Path: []int32{1}}, {At: 0, Path: []int32{2, 1}}}, []Lending{0}, "func(p Page) []uint8 from (p.buf, p.in.data)"},
		{fn([]Type{page}, row), one(0, 1), []Lending{0}, "func(p Page) Row from p.buf"},
		{fn([]Type{page}, row), one(0), []Lending{0}, "func(Page) Row"},
		{fn([]Type{bytes}, row, Int), one(0), []Lending{0, 0}, "func([]uint8) (Row, int)"},
		{fn([]Type{bytes}, row, bytes), one(0), []Lending{0, 0}, "func([]uint8) (Row, []uint8)"},
		{fn([]Type{bytes}, row, bytes), one(0), []Lending{0, LendsPlace}, "func(p []uint8) (Row, []uint8) from p"},
		{fn([]Type{bytes}, T.Result(T.Tuple([]Type{row, bytes}), bad)), one(0), []Lending{0, LendsPlace}, "func(p []uint8) (Row, []uint8) ! Bad from p"},
		{fn([]Type{page, bytes}, bytes), one(-1), []Lending{0}, "func(Page, []uint8) []uint8 from receiver"},
	} {
		x := T.Borrowing(r.sig, Clause{Sources: r.from, Lends: r.how})
		if got := T.String(x); got != r.name {
			t.Errorf(name, r.name, "called `"+got+"`")
		}
		if other, ok := made[r.name]; ok || other == x {
			t.Errorf(name, r.name, "made twice")
		}
		made[r.name] = x
		turned := []Source{}
		for i := len(r.from) - 1; i >= 0; i-- {
			turned = append(turned, r.from[i])
		}
		if T.Borrowing(r.sig, Clause{Sources: turned, Lends: r.how}) != x {
			t.Errorf(name, r.name, "another type where the names are written in another order")
		}
		for text, y := range made {
			if y != x && (T.SameLending(x, y) && T.Owning(x) == T.Owning(y) || T.AssignableTo(x, y) || T.SameButWhole(x, y)) {
				t.Errorf(name, r.name, "stands for `"+text+"`")
			}
		}
	}
}
