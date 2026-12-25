package types

import "strings"

// Declared types with type parameters, and their instances. A type that is declared
// with type parameters, `type List[T any] struct { ... }`, is a named type that keeps
// them. With type arguments in their place it is an instance: `List[int]` is a named
// type of its own, found again by the declaration and the arguments, so that two
// mentions of `List[int]`, in any package, are one type. The declared type is the
// instance for its own type parameters, which is what `List[T]` means in its
// declaration and in its methods.
//
// An instance is made of what the declaration is made of, with the type arguments in
// place, as soon as the declaration is known. Its methods are those of the declaration
// and are not copied: a lookup finds them there and returns each with the signature
// that the instance gives it (see lookup). That keeps a method which returns a larger
// instance, as `func (l List[T]) Wrap() List[List[T]]` does, from asking for types
// without end. Which function a method of an instance is, the checker says where the
// method is used; the methods that the program reaches are written into the instance
// when the checker is done (see BindMethod), and they are what the passes after the
// checker find.

// MaxDepth is how many types deep a type argument may be written: see Depth. A
// declaration that asks for itself with a type argument that grows each time, as
// `type A[T any] struct { next *A[[]T]? }` does, would ask without end, and the limit
// stops it.
const MaxDepth = 64

// MaxParts is how many types a type argument may be made of, each counted as often as it
// is written: see Parts. A type argument that holds the one before it twice, as in
// `type A[T any] struct { next *A[Pair[T, T]]? }`, is a billion types large before it is
// MaxDepth types deep.
const MaxParts = 10000

// SetTypeParams says that a named type is declared with type parameters.
func (t *Table) SetTypeParams(named Type, params []Type) {
	first := int32(len(t.elems))
	t.elems = append(t.elems, params...)
	n := t.types[named]
	n.origin, n.first, n.count = named, first, int32(len(params))
	t.types[named] = n
}

// Origin returns the declared type that x is an instance of: x itself for a type that
// is declared with type parameters, and Invalid for every other type.
func (t Table) Origin(x Type) Type {
	if x == Invalid || t.types[x].kind != KindNamed {
		return Invalid
	}
	return t.types[x].origin
}

// IsGeneric reports whether x is a type that is declared with type parameters, as it
// is declared: with its own type parameters for type arguments.
func (t Table) IsGeneric(x Type) bool {
	return x != Invalid && t.types[x].kind == KindNamed && t.types[x].origin == x
}

// TypeArgs returns the type arguments of an instance, and of a type that is declared
// with type parameters those parameters. Any other type has none.
func (t Table) TypeArgs(x Type) []Type {
	args := []Type{}
	if t.Origin(x) == Invalid {
		return args
	}
	n := t.types[x]
	for i := 0; i < int(n.count); i++ {
		args = append(args, t.elems[int(n.first)+i])
	}
	return args
}

// TypeParams returns the type parameters of the declaration that x is an instance of.
func (t Table) TypeParams(x Type) []Type {
	return t.TypeArgs(t.Origin(x))
}

// Instance returns the instance of a type declared with type parameters for a list of
// type arguments, one for each parameter: the same type each time it is asked for with
// the same arguments.
func (t *Table) Instance(origin Type, args []Type) Type {
	n := t.types[origin]
	if n.kind != KindNamed || n.origin != origin || int(n.count) != len(args) {
		return Invalid
	}
	same := true
	ids := []string{}
	for i, arg := range args {
		same = same && t.elems[int(n.first)+i] == arg
		ids = append(ids, id(arg))
	}
	if same {
		return origin
	}
	key := "instance" + id(origin) + "[" + strings.Join(ids, ",") + "]"
	if found, ok := t.interned[key]; ok {
		if t.types[found].unexpanded {
			t.expand(found)
		}
		return found
	}
	first := int32(len(t.elems))
	t.elems = append(t.elems, args...)
	x := t.add(info{kind: KindNamed, name: n.name, decl: n.decl, pkg: n.pkg, origin: origin, first: first, count: int32(len(args))}, key)
	t.insts = append(t.insts, x)
	t.expand(x)
	return x
}

// expand gives an instance its underlying type: that of the declaration with the type
// arguments in place. An instance of a declaration that is not known yet waits for it
// (see SetUnderlying), and so does one with a type argument that is not known yet: what
// a type argument is decides what the instance is made of (see ReadsFor and WholeFor),
// so an instance made before would differ from the one that the same program gets with
// its declarations in another order. Every instance that is asked for after a type
// argument passed the limit waits as well, until the one who reports it says to go on
// (see Resume).
func (t *Table) expand(x Type) {
	n := t.types[x]
	under := t.types[n.origin].elem
	if under == Invalid || t.endless {
		t.types[x].unexpanded = true
		return
	}
	for i := 0; i < int(n.count); i++ {
		if !t.settled(t.elems[int(n.first)+i]) {
			t.types[x].unexpanded = true
			return
		}
	}
	for i := 0; i < int(n.count); i++ {
		if t.Beyond(t.elems[int(n.first)+i]) {
			t.types[x].unexpanded = true
			t.deep = append(t.deep, x)
			t.endless = true
			return
		}
	}
	t.types[x].unexpanded = false
	made := t.Subst(under, t.TypeArgs(n.origin), t.TypeArgs(x))
	t.changes++
	t.types[x].elem = t.Underlying(made)
}

// settled reports whether a type argument is known as far as an instance asks: a named
// type has its underlying type, and so has the named type that an optional holds.
func (t Table) settled(x Type) bool {
	n := t.types[x]
	switch n.kind {
	case KindNamed:
		if n.unexpanded || n.elem == Invalid {
			return false
		}
		if u := t.types[n.elem]; u.kind == KindOptional {
			return t.settled(u.elem)
		}
	case KindOptional:
		return t.settled(n.elem)
	}
	return true
}

// NumInstances returns how many instances the table holds. They are numbered in the
// order they were first asked for.
func (t Table) NumInstances() int {
	return len(t.insts)
}

// InstanceAt returns an instance by its number.
func (t Table) InstanceAt(i int) Type {
	return t.insts[i]
}

// Deep returns the instances that were asked for with a type argument that passes the
// limit (see Beyond). Such an instance is made of nothing, and no instance is made
// of anything after the first of them until Resume is called.
func (t Table) Deep() []Type {
	return t.deep
}

// Resume lets instances be made again after a type argument passed the limit, and
// forgets the instances that Deep returned.
func (t *Table) Resume() {
	t.deep = []Type{}
	t.endless = false
}

// ShowAs makes String write each of the type parameters in params under the name at
// the same place in names, until ShowAsDeclared is called. The receiver of a method
// may name the type parameters of its type as it likes, and a message on the method
// names them as the method does.
func (t *Table) ShowAs(params []Type, names []string) {
	t.shownFor, t.shownAs = params, names
}

// ShowAsDeclared ends what ShowAs started: every type parameter is written under the
// name of its declaration again.
func (t *Table) ShowAsDeclared() {
	t.shownFor, t.shownAs = []Type{}, []string{}
}

// Blank makes an instance one that is made of nothing: the one who reported that it
// cannot be made says so, and no later pass then follows what it would have held.
func (t *Table) Blank(x Type) {
	if t.types[x].kind != KindNamed || t.types[x].origin == Invalid || t.types[x].origin == x {
		return
	}
	t.types[x].unexpanded = false
	t.changes++
	t.types[x].elem = t.Struct([]Field{})
}

// Expanded reports whether a named type has its underlying type: an instance does not
// while its declaration is still being read, or when it was asked for after a type
// argument passed the limit.
func (t Table) Expanded(x Type) bool {
	return x != Invalid && !t.types[x].unexpanded
}

// BindMethod writes a method into an instance, with the signature and the function
// that the instance has for it. The methods written this way are the ones that the
// table has for the instance once the checker is done (see Renumbered).
func (t *Table) BindMethod(x Type, m Method) {
	if t.types[x].kind != KindNamed || t.types[x].origin == Invalid || t.types[x].origin == x {
		return
	}
	m = nameOnly(m)
	for i := t.types[x].methods; i >= 0; i = t.methods[i].next {
		if t.methods[i].Name == m.Name {
			t.methods[i].Func, t.methods[i].Sig = m.Func, m.Sig
			return
		}
	}
	m.Generic = false
	t.AddMethod(x, m)
}

// declared returns the named type whose list of methods is the one of x: for an
// instance, while the checker works, the declaration it is an instance of.
func (t Table) declared(x Type) Type {
	if o := t.types[x].origin; o != Invalid && !t.backend {
		return o
	}
	return x
}
