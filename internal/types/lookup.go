package types

// SelectionKind says what a name selects in a type.
type SelectionKind uint8

// The results of looking a name up in a type.
const (
	NotFound  SelectionKind = iota
	FieldSel                // a field, of the type itself or promoted from an embedded field
	MethodSel               // a method, of the type itself or promoted
	Ambiguous               // two embedded fields at the same depth both have the name
	// SinkNotPromoted is a method that an embedded field has, but that takes its
	// receiver by `sink`. Such a method is not promoted: calling it through the outer
	// value would move a field out of it with nothing at the call to show it.
	SinkNotPromoted
	// InterfaceSel is a method that an interface asks for: Index is its position among
	// the methods of the interface, and Asked the method.
	InterfaceSel
)

// Selection is the result of looking a name up in a type.
type Selection struct {
	Kind SelectionKind
	// Path leads from the type to what was found: the index of an embedded field at
	// each step, and for a field its own index last. A method of the type itself has
	// an empty path.
	Path []int32
	Type Type // FieldSel: the type of the field
	// Recv is the named type that declares the method, for MethodSel and
	// SinkNotPromoted. For an InterfaceSel it is the type parameter whose constraint
	// lists the method, or Invalid for a method called on a value of an interface type.
	Recv   Type
	Method Method // MethodSel and SinkNotPromoted
	Index  int32  // InterfaceSel
	Asked  IMethod
	// Pkg is the package that declares what was found: the field, the type of the
	// method, or the interface. A name that is not exported is used in that package
	// only.
	Pkg int32
}

// method returns the method of a named type with the given name.
func (t Table) method(x Type, name string) (Method, bool) {
	if t.types[x].kind != KindNamed {
		return Method{}, false
	}
	for i := t.types[t.declared(x)].methods; i >= 0; i = t.methods[i].next {
		if t.methods[i].Name == name {
			return t.methods[i], true
		}
	}
	if t.declared(x) != x {
		for i := t.types[x].methods; i >= 0; i = t.methods[i].next {
			if t.methods[i].One && t.methods[i].Name == name {
				return t.methods[i], true
			}
		}
	}
	return Method{}, false
}

// methodBy returns the package that declares a method of a type.
func (t Table) methodBy(x Type, m Method) int32 {
	if m.One {
		return m.Pkg
	}
	return t.declaring(x)
}

// bySpelling stands for no package in particular: a name is then found by its spelling
// alone, whichever package declares it.
const bySpelling = int32(-2)

// Lookup finds the field or method that the spelling `name` selects in a value of type
// x, whichever package declares it. It serves the names that the language itself gives
// a meaning, the cleanup method for one, and the messages that say what a name would
// have been had it been in reach; a name that a program writes is found by LookupFrom.
func (t *Table) Lookup(x Type, name string) Selection {
	return t.lookup(x, name, bySpelling)
}

// LookupFrom finds the field or method that `x.name` selects when it is written in a
// package, or asked for by an interface of that package. A name that is not exported
// belongs to the package that declares it: the `run` of one package and the `run` of
// another are two names, and neither hides the other nor makes the other ambiguous.
func (t *Table) LookupFrom(x Type, name string, pkg int32) Selection {
	return t.lookup(x, name, pkg)
}

// MethodOf finds the method of a name that a value of x has where an interface value holds it,
// and where x is a type argument. It is what LookupFrom finds, but for a shared value: that has
// no methods of its own, and those of the value it leads to are called through it.
func (t *Table) MethodOf(x Type, name string, pkg int32) Selection {
	if t.IsShared(x) {
		x = t.Elem(t.Underlying(x))
	}
	return t.lookup(x, name, pkg)
}

// lookup finds a name by Go's rule: the shallowest one wins, and two at the same depth
// are ambiguous. A type that is embedded by two paths of the same depth is there
// twice, so what is found in it, or below it, is ambiguous as well.
func (t *Table) lookup(x Type, name string, pkg int32) Selection {
	// same reports whether the name, declared by a package, is the name looked for.
	same := func(declared int32) bool {
		return pkg == bySpelling || t.Reaches(pkg, name, declared)
	}
	type candidate struct {
		typ   Type
		path  []int32
		twice bool
	}
	level := []candidate{{typ: x, path: []int32{}}}
	seen := map[Type]bool{}
	for len(level) > 0 {
		found := []Selection{}
		next := []candidate{}
		times := map[Type]int{}
		for _, c := range level {
			times[c.typ]++
			if c.twice {
				times[c.typ]++
			}
		}
		done := []Type{}
		for _, c := range level {
			twice := false
			if t.types[c.typ].kind == KindNamed {
				if seen[c.typ] {
					continue
				}
				seen[c.typ] = true
				done = append(done, c.typ)
				twice = times[c.typ] > 1
				if m, ok := t.method(c.typ, name); ok && same(t.methodBy(c.typ, m)) {
					if o := t.types[c.typ].origin; o != Invalid && o != c.typ && !t.backend && !m.One {
						// A method of an instance, as the instance has it.
						m.Sig = t.Subst(m.Sig, t.TypeArgs(o), t.TypeArgs(c.typ))
					}
					sel := Selection{Kind: MethodSel, Path: c.path, Recv: c.typ, Method: m, Pkg: t.methodBy(c.typ, m)}
					found = append(found, sel)
					if twice {
						found = append(found, sel)
					}
					continue
				}
			}
			if len(c.path) == 0 && t.types[c.typ].kind == KindParam {
				// A value of a type parameter has the methods its constraint lists, and
				// no others: every type the parameter stands for has those.
				if cons := t.types[c.typ].elem; cons != Invalid {
					if at := t.imethodIndex(cons, name, pkg); at >= 0 {
						return Selection{Kind: InterfaceSel, Path: c.path, Recv: c.typ, Index: int32(at), Asked: t.IMethod(cons, at), Pkg: t.IMethod(cons, at).Pkg}
					}
				}
				continue
			}
			if len(c.path) == 0 && t.Under(c.typ) == KindInterface {
				if at := t.imethodIndex(c.typ, name, pkg); at >= 0 {
					return Selection{Kind: InterfaceSel, Path: c.path, Index: int32(at), Asked: t.IMethod(c.typ, at), Pkg: t.IMethod(c.typ, at).Pkg}
				}
			}
			if t.Under(c.typ) != KindStruct || t.IsCell(c.typ) {
				// A cell has one field, which no name selects.
				continue
			}
			for i := 0; i < t.NumFields(c.typ); i++ {
				f := t.Field(c.typ, i)
				is := f.Name == name && same(f.Pkg)
				if !is && !f.Embedded {
					continue
				}
				path := make([]int32, len(c.path))
				copy(path, c.path)
				path = append(path, int32(i))
				if is {
					sel := Selection{Kind: FieldSel, Path: path, Type: f.Type, Pkg: f.Pkg}
					found = append(found, sel)
					if twice {
						found = append(found, sel)
					}
				} else {
					next = append(next, candidate{typ: f.Type, path: path, twice: twice})
				}
			}
		}
		switch {
		case len(found) > 1:
			return Selection{Kind: Ambiguous}
		case len(found) == 1:
			sel := found[0]
			if sel.Kind == MethodSel && len(sel.Path) > 0 && sel.Method.Mode == ModeSink {
				sel.Kind = SinkNotPromoted
			}
			return sel
		}
		level = next
	}
	return Selection{Kind: NotFound}
}

// Names returns the names that `x.name` could select when it is written in a package:
// every field and method of the type that the package can reach, promoted ones
// included. The checker uses it to suggest a spelling.
func (t Table) Names(x Type, pkg int32) []string {
	names := []string{}
	have := map[string]bool{}
	level := []Type{x}
	seen := map[Type]bool{}
	for len(level) > 0 {
		next := []Type{}
		for _, typ := range level {
			if t.types[typ].kind == KindNamed {
				if seen[typ] {
					continue
				}
				seen[typ] = true
				for _, m := range t.Methods(typ) {
					if !have[m.Name] && (Exported(m.Name) || t.methodBy(typ, m) == pkg) {
						have[m.Name] = true
						names = append(names, m.Name)
					}
				}
			}
			for i := 0; i < t.NumIMethods(typ); i++ {
				if m := t.IMethod(typ, i); !have[m.Name] && (Exported(m.Name) || m.Pkg == pkg) {
					have[m.Name] = true
					names = append(names, m.Name)
				}
			}
			for i := 0; i < t.NumFields(typ) && !t.IsCell(typ); i++ {
				f := t.Field(typ, i)
				if !have[f.Name] && f.Name != "_" && t.Reaches(pkg, f.Name, f.Pkg) {
					have[f.Name] = true
					names = append(names, f.Name)
				}
				if f.Embedded {
					next = append(next, f.Type)
				}
			}
		}
		level = next
	}
	return names
}
