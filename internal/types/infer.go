package types

// Unify finds the types that the type parameters of params have to stand for so that
// the type x, which a function with type parameters writes for a parameter, is the
// type y of an argument. bound has one entry for each type parameter: Invalid for one
// that nothing has said yet. Unify fills it in and reports whether the two types fit;
// when they do not, what it bound before it found out stays bound, so whoever calls
// it keeps a copy of bound to go back to.
//
// Only x is looked at for type parameters. y is a type of the code that calls: a type
// parameter met there is a type like any other, also when it is one of params, as it
// is in a function that calls itself.
//
// A type parameter that is bound already has to meet the same type again. loose
// allows what an assignment allows on top of that, as Go's inference does:
//
//   - A declared type and an unnamed type of the same structure meet, and the type
//     parameter stands for the declared one, whichever came first.
//   - A declared type that is written with type parameters, as `iter.Seq[E]` is,
//     meets an unnamed type by what it is declared as: `func(yield func(int) bool)`
//     says that `E` is `int`. A type with a cleanup method meets no unnamed type.
//   - An optional `T?` meets a type that is no optional as `T` does: the value is
//     wrapped for the parameter.
//   - A function type meets one that differs only in the word `mutating`, or in what
//     it says about a slice or a function it is lent: whether the argument may stand
//     there is decided where it is passed. So does an optional of a function, one
//     optional deep, as the step goes: not between two declared types, and not
//     for a type with a cleanup method.
//
// Inside a type everything is compared as it is written: `[]T` meets `[]int`, and no
// declared type stands for the `int` there.
//
// fixed has one entry for each type parameter too, and says which of them may not be
// given another type: one that the program wrote in the list, and one that was met
// where types are compared as written (inside a type, or with loose not set). A
// declared type that meets such a type parameter loosely leaves it as it is: the value
// is converted where it is passed, or refused there. Unify sets the entry of what it
// binds as written.
func (t Table) Unify(x Type, y Type, params []Type, bound []Type, fixed []bool, loose bool) bool {
	return t.unify(x, y, params, bound, fixed, []Type{}, loose)
}

// UnifyOpen is Unify for a type y that is not known in full yet: a type of open that
// is met in y stands for a type that nothing has said, and whatever x has in that
// place fits and says nothing. That is how a function with type parameters is laid on
// the function type a call expects while the type arguments of the call are still
// being worked out: `func(T) U` with `int` for T and nothing for U takes
// `func(x X) string` and says that X is `int`.
func (t Table) UnifyOpen(x Type, y Type, params []Type, bound []Type, fixed []bool, open []Type, loose bool) bool {
	return t.unify(x, y, params, bound, fixed, open, loose)
}

// funcOrNamed reports whether x is a function type or a declared type, and so neither
// a type parameter nor anything else that the step one optional deep looks through.
func (t Table) funcOrNamed(x Type) bool {
	return t.types[x].kind == KindFunc || t.types[x].kind == KindNamed
}

// unify does the work of Unify and UnifyOpen.
func (t Table) unify(x Type, y Type, params []Type, bound []Type, fixed []bool, open []Type, loose bool) bool {
	if x == Invalid || y == Invalid {
		return false
	}
	for _, o := range open {
		if y == o {
			return true
		}
	}
	n := t.types[x]
	if n.kind == KindParam {
		for i, p := range params {
			if p != x || i >= len(bound) {
				continue
			}
			switch {
			case bound[i] == Invalid:
				bound[i] = y
				fixed[i] = !loose
			case bound[i] == y:
				fixed[i] = fixed[i] || !loose
			case !t.sameStructure(bound[i], y):
				return false
			case loose && !fixed[i] && t.IsDefined(y):
				// The declared type of the two is what the parameter stands for.
				bound[i] = y
			case loose:
				// The type parameter stays what it is: a value of one of the two
				// types may be passed for the other.
			case fixed[i]:
				return false
			default:
				// Compared as written, with a type parameter that a value said
				// loosely: the type that is written here is the one it stands for,
				// and the value that said the other is converted to it.
				bound[i] = y
				fixed[i] = true
			}
			return true
		}
		return x == y
	}
	m := t.types[y]
	if !t.Mentions(x) {
		inside := false
		for _, o := range open {
			inside = inside || t.MentionsParam(y, o)
		}
		switch {
		case x == y:
			return true
		case inside:
			// A part of y is open: the two are compared part by part.
		case !loose:
			return false
		case t.sameStructure(x, y):
			return true
		case t.Narrows(y, x):
			return true
		case n.kind != KindFunc || m.kind != KindFunc:
			return false
		}
		// Two function types are compared part by part, for what loose allows.
	}
	if loose && n.kind == KindOptional && t.types[t.Underlying(y)].kind != KindOptional {
		// A value that is no optional is wrapped where it is passed, so it says what
		// the optional holds: a declared type says itself, not what it is made of.
		return t.unify(n.elem, y, params, bound, fixed, open, true)
	}
	if loose && m.kind == KindNamed && n.kind != KindNamed {
		// An unnamed type with type parameters meets a declared type by what the
		// declared type is made of.
		return t.unify(x, m.elem, params, bound, fixed, open, true)
	}
	if loose && n.kind == KindNamed && m.kind != KindNamed && m.kind != KindParam && !n.unexpanded && !t.HasCleanup(x) {
		// A declared type with type parameters meets an unnamed type by what the
		// declared type is made of: `iter.Seq[E]` meets `func(yield func(int) bool)`,
		// and `E` is `int`.
		return t.unify(n.elem, y, params, bound, fixed, open, true)
	}
	if n.kind != m.kind {
		return false
	}
	switch n.kind {
	case KindArray:
		return n.length == m.length && t.unify(n.elem, m.elem, params, bound, fixed, open, false)
	case KindOptional:
		// One optional deep a function takes the step it takes at the top (ruling of
		// 2026-12-17), and so it says what the type parameters are through it, as the
		// written form takes it: `(func() int)?` meets `(mutating func() T)?`, and `T`
		// is `int`; so does a `Hook?` for a declared `Hook`. Two types with names of
		// their own take no step, and neither does a type with a cleanup method. A
		// type parameter is compared as written, on either side, also one whose types
		// are all functions of one form: `F?` meets what it is written against.
		a, b := n.elem, m.elem
		inner := loose && t.funcOrNamed(a) && t.funcOrNamed(b) && t.Kind(t.Underlying(a)) == KindFunc && t.Kind(t.Underlying(b)) == KindFunc &&
			!(t.types[a].kind == KindNamed && t.types[b].kind == KindNamed) && !t.HasCleanup(a) && !t.HasCleanup(b)
		return t.unify(a, b, params, bound, fixed, open, inner)
	case KindSlice, KindPointer, KindShared, KindRaw, KindBorrow:
		return n.code == m.code && t.unify(n.elem, m.elem, params, bound, fixed, open, false)
	case KindChan:
		// A channel that is used both ways is given for one that is used one way.
		return (n.dir == m.dir || loose && m.dir == ChanBoth) && t.unify(n.elem, m.elem, params, bound, fixed, open, false)
	case KindMap, KindResult:
		return t.unify(n.key, m.key, params, bound, fixed, open, false) && t.unify(n.elem, m.elem, params, bound, fixed, open, false)
	case KindTuple:
		if n.count != m.count {
			return false
		}
		for i := 0; i < int(n.count); i++ {
			if !t.unify(t.elems[int(n.first)+i], t.elems[int(m.first)+i], params, bound, fixed, open, false) {
				return false
			}
		}
		return true
	case KindFunc:
		if n.mutating || m.mutating {
			if !loose && (n.mutating != m.mutating || n.once != m.once) {
				return false
			}
			a, b := x, y
			if n.mutating {
				a = n.plain
			}
			if m.mutating {
				b = m.plain
			}
			return t.unify(a, b, params, bound, fixed, open, loose)
		}
		if n.count != m.count || n.variadic != m.variadic || !t.SameSources(x, y) {
			return false
		}
		for i := 0; i < int(n.count); i++ {
			if t.ParamMode(x, i) != t.ParamMode(y, i) {
				return false
			}
			if !loose && t.ParamWhole(x, i) != t.ParamWhole(y, i) && (t.ParamWhole(x, i) || !t.WholeFor(t.elems[int(n.first)+i], t.ParamMode(x, i), t.elems[int(m.first)+i])) {
				// An `inout T` is an `inout var` parameter where `T` stands for a slice.
				return false
			}
			if !loose && t.ParamReads(x, i) != t.ParamReads(y, i) && !t.Mentions(t.elems[int(n.first)+i]) {
				// The mark of a parameter that is only read is made by type arguments.
				// A type that still has type parameters in the place has none yet:
				// what it is with them in place is compared where the value is
				// passed.
				return false
			}
			if !t.unify(t.elems[int(n.first)+i], t.elems[int(m.first)+i], params, bound, fixed, open, false) {
				return false
			}
		}
		return t.unify(n.results, m.results, params, bound, fixed, open, false)
	case KindNamed:
		// Two instances of one declaration: `List[T]` meets `List[int]`, type
		// argument by type argument.
		if n.origin == Invalid || n.origin != m.origin || n.count != m.count {
			return false
		}
		for i := 0; i < int(n.count); i++ {
			if !t.unify(t.elems[int(n.first)+i], t.elems[int(m.first)+i], params, bound, fixed, open, false) {
				return false
			}
		}
		return true
	case KindStruct:
		if n.cell != m.cell || n.room != m.room || n.view != m.view || n.filled != m.filled || n.partial != m.partial || n.count != m.count {
			return false
		}
		for i := 0; i < int(n.count); i++ {
			f, g := t.fields[int(n.first)+i], t.fields[int(m.first)+i]
			if f.Name != g.Name || f.Embedded != g.Embedded || f.Pkg != g.Pkg || f.Sink != g.Sink || !t.unify(f.Type, g.Type, params, bound, fixed, open, false) {
				return false
			}
		}
		return true
	case KindInterface:
		if n.mcount != m.mcount || n.count != m.count || n.cflags != m.cflags {
			return false
		}
		for i := 0; i < int(n.mcount); i++ {
			f, g := t.imethods[int(n.mfirst)+i], t.imethods[int(m.mfirst)+i]
			if f.Name != g.Name || f.Mode != g.Mode || f.Whole != g.Whole || f.Pkg != g.Pkg || !t.unify(f.Sig, g.Sig, params, bound, fixed, open, false) {
				return false
			}
		}
		for i := 0; i < int(n.count); i++ {
			f, g := t.TermAt(x, i), t.TermAt(y, i)
			if f.Tilde != g.Tilde || !t.unify(f.Type, g.Type, params, bound, fixed, open, false) {
				return false
			}
		}
		return true
	}
	return false
}

// CopyOf returns a list of its own with the types of xs. Unify writes what it finds
// into the list it is given, so a caller that may have to take a step back keeps a
// copy.
func CopyOf(xs []Type) []Type {
	out := []Type{}
	for _, x := range xs {
		out = append(out, x)
	}
	return out
}

// sameStructure reports whether one of two types has a name of its own and the other
// is the unnamed type that it is declared as: the two that an assignment takes for
// each other without a conversion. Two types with names are never that, so `float64`
// and a `Celsius` that is declared as it are two types here as everywhere.
func (t Table) sameStructure(a Type, b Type) bool {
	if t.IsDefined(a) == t.IsDefined(b) || t.HasCleanup(a) || t.HasCleanup(b) {
		return false
	}
	return t.Underlying(a) == t.Underlying(b)
}

// InferCore takes what the constraints of the type parameters say into the types that
// bound holds for them, as far as a constraint has one underlying type for every type
// of its set (see Core). A parameter that is bound has to be built as its constraint
// says, which may say what another parameter is: with `S ~[]E` and `S` bound to
// `[]int`, `E` is `int`. A parameter that nothing bound, whose constraint is one type
// without `~`, is that type. It returns the position of the first parameter whose type
// is not built as its constraint says, or -1.
//
// The types that it binds are types of the code that calls, as those of Unify are: a
// type that a constraint writes with type parameters is bound once every one of them
// is known, with their types in place.
func (t *Table) InferCore(params []Type, bound []Type, fixed []bool) int {
	for again := true; again; {
		again = false
		for i, p := range params {
			core := t.Core(p)
			if core == Invalid || !t.Mentions(core) && bound[i] != Invalid {
				continue
			}
			if bound[i] != Invalid {
				before := CopyOf(bound)
				if !t.Unify(core, t.Underlying(bound[i]), params, bound, fixed, false) {
					return i
				}
				for k := range bound {
					again = again || bound[k] != before[k]
				}
				continue
			}
			c := t.ParamConstraint(p)
			if t.NumTerms(c) != 1 || t.TermAt(c, 0).Tilde || !t.known(t.TermAt(c, 0).Type, params, bound) {
				continue
			}
			bound[i] = t.Subst(t.TermAt(c, 0).Type, params, bound)
			again = true
		}
	}
	return -1
}

// known reports whether every type parameter of params that x mentions is bound.
func (t Table) known(x Type, params []Type, bound []Type) bool {
	for i, p := range params {
		if bound[i] == Invalid && t.MentionsParam(x, p) {
			return false
		}
	}
	return true
}

// MentionsParam reports whether the type parameter p is a part of the type x.
func (t Table) MentionsParam(x Type, p Type) bool {
	if x == p {
		return true
	}
	if x == Invalid || !t.Mentions(x) {
		return false
	}
	n := t.types[x]
	switch n.kind {
	case KindArray, KindSlice, KindPointer, KindShared, KindChan, KindRaw, KindOptional, KindBorrow:
		return t.MentionsParam(n.elem, p)
	case KindMap, KindResult:
		return t.MentionsParam(n.key, p) || t.MentionsParam(n.elem, p)
	case KindTuple:
		for i := 0; i < int(n.count); i++ {
			if t.MentionsParam(t.elems[int(n.first)+i], p) {
				return true
			}
		}
	case KindFunc:
		if n.mutating {
			return t.MentionsParam(n.plain, p)
		}
		for i := 0; i < int(n.count); i++ {
			if t.MentionsParam(t.elems[int(n.first)+i], p) {
				return true
			}
		}
		return t.MentionsParam(n.results, p)
	case KindStruct:
		for i := 0; i < int(n.count); i++ {
			if t.MentionsParam(t.fields[int(n.first)+i].Type, p) {
				return true
			}
		}
	case KindNamed:
		for i := 0; i < int(n.count); i++ {
			if t.MentionsParam(t.elems[int(n.first)+i], p) {
				return true
			}
		}
	case KindInterface:
		for i := 0; i < int(n.mcount); i++ {
			if t.MentionsParam(t.imethods[int(n.mfirst)+i].Sig, p) {
				return true
			}
		}
		for i := 0; i < int(n.count); i++ {
			if t.MentionsParam(t.TermAt(x, i).Type, p) {
				return true
			}
		}
	}
	return false
}
