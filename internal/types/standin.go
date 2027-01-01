package types

// Stand in types. The body of a function with type parameters is followed once by the
// passes after the checker, whether the program calls the function or not: each type
// parameter is replaced there by a type that is made for the purpose, a stand in, which
// has what one end of the parameter's set of types has. A stand in is a named type of
// its own, with the name of its type parameter, so a message that names it names the
// parameter. No value of a running program has such a type: the functions that are
// made with them are followed and then given up.

// NewStandIn adds a stand in for a type parameter: a named type without a package,
// written as the parameter is. Its underlying type is set as that of any named type.
func (t *Table) NewStandIn(param Type) Type {
	n := t.types[param]
	return t.add(info{kind: KindNamed, name: n.name, decl: n.decl, stands: param}, "")
}

// HoldsStandIn returns the type parameter that a part of a value of x stands in for,
// in a field, an element or what an optional or a result holds, or Invalid. A message
// about such a type speaks of the type parameter: what the stand in is made of is no
// part of the program.
func (t Table) HoldsStandIn(x Type) Type {
	return t.holdsStandIn(x, map[Type]bool{})
}

func (t Table) holdsStandIn(x Type, seen map[Type]bool) Type {
	if x == Invalid || seen[x] {
		return Invalid
	}
	seen[x] = true
	if p := t.StandInFor(x); p != Invalid {
		return p
	}
	u := t.Underlying(x)
	if u == Invalid {
		return Invalid
	}
	n := t.types[u]
	switch n.kind {
	case KindArray, KindOptional:
		return t.holdsStandIn(n.elem, seen)
	case KindResult:
		if p := t.holdsStandIn(n.elem, seen); p != Invalid {
			return p
		}
		return t.holdsStandIn(n.key, seen)
	case KindTuple:
		for i := 0; i < int(n.count); i++ {
			if p := t.holdsStandIn(t.elems[int(n.first)+i], seen); p != Invalid {
				return p
			}
		}
	case KindStruct:
		for i := 0; i < int(n.count); i++ {
			if p := t.holdsStandIn(t.fields[int(n.first)+i].Type, seen); p != Invalid {
				return p
			}
		}
	}
	return Invalid
}

// ForgetStandIns takes the methods off every type that stands in for a type parameter.
// It is called for the program that is built: no value of a stand in type is in it,
// and the methods of one have no function there, so no stand in type is to be found
// among the types that implement an interface.
func (t *Table) ForgetStandIns() {
	for i := range t.types {
		if t.types[i].kind == KindNamed && t.types[i].stands != Invalid {
			t.types[i].methods = -1
		}
	}
}

// StandInFor returns the type parameter that a named type stands in for, or Invalid for
// every other type.
func (t Table) StandInFor(x Type) Type {
	if x == Invalid || t.types[x].kind != KindNamed {
		return Invalid
	}
	return t.types[x].stands
}

// Clone returns a table with the same types that shares nothing with t: a type that
// is added to one of the two is not in the other. The lowering adds types and writes
// methods into instances, and a program that is lowered to be followed and given up
// must leave the table as the program that is compiled finds it.
func (t Table) Clone() Table {
	c := t
	c.types = []info{}
	for _, x := range t.types {
		c.types = append(c.types, x)
	}
	c.fields = []Field{}
	for _, x := range t.fields {
		c.fields = append(c.fields, x)
	}
	c.elems = CopyOf(t.elems)
	c.methods = []Method{}
	for _, x := range t.methods {
		c.methods = append(c.methods, x)
	}
	c.imethods = []IMethod{}
	for _, x := range t.imethods {
		c.imethods = append(c.imethods, x)
	}
	c.modes = []Mode{}
	for _, x := range t.modes {
		c.modes = append(c.modes, x)
	}
	c.wholes, c.reads, c.tildes = copyBools(t.wholes), copyBools(t.reads), copyBools(t.tildes)
	c.clauses = []Clause{}
	for _, x := range t.clauses {
		c.clauses = append(c.clauses, x)
	}
	c.members = []EnumMember{}
	for _, x := range t.members {
		c.members = append(c.members, x)
	}
	c.interned = map[string]Type{}
	for key, x := range t.interned {
		c.interned[key] = x
	}
	c.forwards = map[forwarded]int32{}
	for of, fn := range t.forwards {
		c.forwards[of] = fn
	}
	c.asking = map[int]bool{}
	// What was found of a type is found again: the types that the two tables add from
	// here on have the same numbers.
	c.written, c.mentioned, c.extents = map[Type]writtenAs{}, map[Type]bool{}, map[laid]measured{}
	c.shown = []string{}
	for _, x := range t.shown {
		c.shown = append(c.shown, x)
	}
	// Every type is known where a table is copied, so nothing waits.
	c.waits, c.over, c.asks = map[Type][]Type{}, map[Type][]Type{}, map[Type][]Type{}
	c.met, c.through, c.circles = map[int]bool{}, map[int]bool{}, map[int]bool{}
	c.again, c.opened, c.queue, c.withheld = []Type{}, []Type{}, []Type{}, []Type{}
	c.steps, c.reached, c.endless, c.deep = map[Type][]Step{}, map[Type]bool{}, map[Type]bool{}, CopyOf(t.deep)
	c.led, c.noted = map[ledBy]int{}, map[Type]bool{}
	c.insts, c.shownFor = CopyOf(t.insts), CopyOf(t.shownFor)
	c.shownAs = []string{}
	for _, x := range t.shownAs {
		c.shownAs = append(c.shownAs, x)
	}
	return c
}

func copyBools(list []bool) []bool {
	out := []bool{}
	for _, x := range list {
		out = append(out, x)
	}
	return out
}
