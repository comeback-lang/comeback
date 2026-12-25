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
	first := T.Borrowing(plain, 0, 0)
	second := T.Borrowing(plain, 1, 0)
	receiver := T.Borrowing(plain, -1, 0)

	// One type for each source, and the same type every time it is asked for.
	for _, pair := range [][2]Type{{plain, first}, {plain, second}, {plain, receiver}, {first, second}, {first, receiver}, {second, receiver}} {
		if pair[0] == pair[1] {
			t.Errorf("`%s` and `%s` are one type", T.String(pair[0]), T.String(pair[1]))
		}
	}
	if again := T.Borrowing(plain, 0, 0); again != first {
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
		from, ok := T.Borrows(c.typ)
		if ok != c.marks || from != c.from {
			t.Errorf("%s: Borrows is %d, %v; want %d, %v", c.name, from, ok, c.from, c.marks)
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
		{"a marked type marked again", T.Borrowing(first, 1, 0), first},
		{"a parameter the function does not have", T.Borrowing(plain, 2, 0), plain},
		{"a place before the receiver", T.Borrowing(plain, -2, 0), plain},
		{"a type that is no function", T.Borrowing(T.Slice(Int), 0, 0), T.Slice(Int)},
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
	generic := T.Borrowing(values(P), 0, 0)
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
