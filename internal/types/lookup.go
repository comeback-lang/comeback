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
)

// Selection is the result of looking a name up in a type.
type Selection struct {
	Kind SelectionKind
	// Path leads from the type to what was found: the index of an embedded field at
	// each step, and for a field its own index last. A method of the type itself has
	// an empty path.
	Path   []int32
	Type   Type   // FieldSel: the type of the field
	Recv   Type   // MethodSel and SinkNotPromoted: the named type that declares the method
	Method Method // MethodSel and SinkNotPromoted
}

// method returns the method of a named type with the given name.
func (t Table) method(x Type, name string) (Method, bool) {
	if t.types[x].kind != KindNamed {
		return Method{}, false
	}
	for i := t.types[x].methods; i >= 0; i = t.methods[i].next {
		if t.methods[i].Name == name {
			return t.methods[i], true
		}
	}
	return Method{}, false
}

// Lookup finds the field or method that `x.name` selects in a value of type x, by Go's
// rule: the shallowest one wins, and two at the same depth are ambiguous.
func (t Table) Lookup(x Type, name string) Selection {
	type candidate struct {
		typ  Type
		path []int32
	}
	level := []candidate{{typ: x, path: []int32{}}}
	seen := map[Type]bool{}
	for len(level) > 0 {
		found := []Selection{}
		next := []candidate{}
		for _, c := range level {
			if t.types[c.typ].kind == KindNamed {
				if seen[c.typ] {
					continue
				}
				seen[c.typ] = true
				if m, ok := t.method(c.typ, name); ok {
					found = append(found, Selection{Kind: MethodSel, Path: c.path, Recv: c.typ, Method: m})
					continue
				}
			}
			if t.Under(c.typ) != KindStruct {
				continue
			}
			for i := 0; i < t.NumFields(c.typ); i++ {
				f := t.Field(c.typ, i)
				if f.Name != name && !f.Embedded {
					continue
				}
				path := make([]int32, len(c.path))
				copy(path, c.path)
				path = append(path, int32(i))
				if f.Name == name {
					found = append(found, Selection{Kind: FieldSel, Path: path, Type: f.Type})
				} else {
					next = append(next, candidate{typ: f.Type, path: path})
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

// Names returns the names that `x.name` could select: every field and method of the
// type, promoted ones included. The checker uses it to suggest a spelling.
func (t Table) Names(x Type) []string {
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
					if !have[m.Name] {
						have[m.Name] = true
						names = append(names, m.Name)
					}
				}
			}
			for i := 0; i < t.NumFields(typ); i++ {
				f := t.Field(typ, i)
				if !have[f.Name] {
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
