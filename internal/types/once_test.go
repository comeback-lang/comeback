package types

import "testing"

// TestOnce covers the type `once func`: which type it is, what it answers for, and that
// what is made of a function type keeps the word.
func TestOnce(t *testing.T) {
	c := newConstraints()
	T := &c.T
	fn := func(x Type) Type {
		return T.Func([]Type{x}, []Mode{ModeDefault}, []bool{false}, false, c.none)
	}
	plain := fn(Int)
	changing, once := T.Mutating(plain), T.Once(plain)

	if once == plain || once == changing {
		t.Fatal("`once func(int)` is no type of its own")
	}
	if T.Once(plain) != once || T.Once(once) != once || T.Once(changing) != once {
		t.Error("one signature has several types `once func`")
	}
	if T.Mutating(once) != once {
		t.Error("a `once func` that is made mutating is another type: it may change what it captured as it is")
	}
	if T.Once(Int) != Int {
		t.Error("a type that is no function type gets the word `once`")
	}
	if !T.IsOnce(once) || !T.IsMutating(once) || T.IsOnce(plain) || T.IsOnce(changing) || T.IsOnce(Int) {
		t.Error("IsOnce or IsMutating is wrong of a function type")
	}
	if task := named(T, "Task", once); !T.IsOnce(task) || !T.IsMutating(task) {
		t.Error("a type declared over a `once func` is none")
	}
	if T.Promising(once) != plain || T.Promising(changing) != plain || T.Promising(plain) != plain {
		t.Error("a function type without its word is not the type that is written without it")
	}
	if got := T.A(once); got != "a `once func(int)`" {
		t.Errorf("a message writes %s", got)
	}

	// Type arguments take the place of type parameters, and the word stays.
	p := c.param("P", T.Interface([]IMethod{}, []Type{}))
	if got := T.Subst(T.Once(fn(p)), []Type{p}, []Type{Int}); got != once {
		t.Errorf("`once func(P)` with `int` for P is `%s`", T.String(got))
	}
	if !T.MentionsParam(T.Once(fn(p)), p) {
		t.Error("`once func(P)` is said not to name P")
	}
	step := T.Mutating(T.Func([]Type{}, []Mode{}, []bool{}, false, c.none))
	if got := T.Reading(T.Once(fn(step)), []bool{true}); !T.IsOnce(got) || !T.ParamReads(got, 0) {
		t.Errorf("a `once func` whose parameter is only read is `%s`, with mark %v", T.String(got), T.ParamReads(got, 0))
	}
}

// TestOnceWidens covers which function is given where: one that promises nothing stands
// where less is asked for, and never the other way round. Whoever has a `once func` calls
// it at most once, so every function of the signature can be given for one. A `once func`
// is given for no other type, whose value can be called twice.
func TestOnceWidens(t *testing.T) {
	T := New()
	none := T.Tuple([]Type{})
	sig := func(whole bool) Type {
		return T.Func([]Type{T.Slice(Int)}, []Mode{ModeInout}, []bool{whole}, false, none)
	}
	plain := sig(false)
	changing, once := T.Mutating(plain), T.Once(plain)
	task := named(&T, "Task", once)
	for _, c := range []struct {
		from, to Type
		want     bool
	}{
		{plain, once, true},
		{changing, once, true},
		{once, once, false}, // the same type needs no widening
		{once, changing, false},
		{once, plain, false},
		{plain, task, true},
		{changing, task, true},
		{task, changing, false},
		{plain, T.Once(sig(true)), true}, // and it may lend a window where the whole slice is asked for
		{once, T.Once(sig(true)), true},
		{T.Once(sig(true)), once, false},
		{sig(true), once, false},
		{T.Func([]Type{Int}, []Mode{ModeDefault}, []bool{false}, false, none), once, false},
	} {
		if got := T.Widens(c.from, c.to); got != c.want {
			t.Errorf("Widens(%s, %s) = %v", T.String(c.from), T.String(c.to), got)
		}
	}
	if T.AssignableTo(plain, once) || T.AssignableTo(once, plain) || T.AssignableTo(once, changing) {
		t.Error("a `once func` and another function type are assignable to each other")
	}
	if T.ConvertibleTo(once, plain) || T.ConvertibleTo(once, changing) || T.ConvertibleTo(task, changing) {
		t.Error("a `once func` is converted to a type whose value can be called twice")
	}
	if T.SameButWhole(once, changing) || T.SameButWhole(once, plain) || !T.SameButWhole(once, T.Once(sig(true))) {
		t.Error("SameButWhole takes a `once func` for another function type, or does not know its own")
	}
}
