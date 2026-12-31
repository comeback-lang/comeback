// Package meaning says what the names of a checked program stand for: for each name in the source the thing
// that it names, where that is declared, and every other place that names it. It is made from what the
// checker learned (check.Info), on demand, for an editor that asks: a build never makes it.
//
// A program with mistakes in it has a table as well, of the names that the checker understood.
package meaning

import (
	"sort"

	"github.com/comeback-lang/comeback/internal/check"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

// Kind says what sort of thing a name stands for.
type Kind uint8

// The kinds of thing.
const (
	Nothing     Kind = iota
	Const            // a constant, a member of an enum among them
	Var              // a variable, a parameter, a result or a receiver
	Type             // a declared type or an alias
	TypeParam        // a type parameter
	Func             // a function
	Method           // a method, of a type or of an interface
	Field            // a field of a struct
	Label            // the label of a statement
	Package          // a package that the file imports
	Predeclared      // a name that every program knows, or one of the packages `unsafe` and `c` that cb answers itself
	Failure          // the error that the block of an `or` or of an `if` sees as `err`
)

// Thing is what one or several names stand for.
type Thing struct {
	Kind Kind
	Name string
	// Ident is the node of the name in the declaration, and 0 where no name declares the thing. At is the
	// place of the declaration: the name, or, for a Failure, the statement whose block sees it. A thing that
	// is predeclared has neither.
	Ident int32
	At    source.Span
	// Object is what the checker knows the thing as, an index into Info.Objects, or 0 for a field and a label.
	Object int32
	// Of is, for a field, the NodeStructType that declares it, and Type the node of the type that is written for
	// it, or for a parameter that the checker has no object for: one of a function type, of a method that an
	// interface asks for, or of a function of C.
	Of   int32
	Type int32
	// Held is set for a thing that is declared in a file that cb holds itself.
	Held bool
}

// Name is one name in the source.
type Name struct {
	Span  source.Span
	Thing int32 // what it stands for, an index into Table.Things
	Node  int32 // the NodeIdent
	// Object is what the checker knows the name as at this place, or 0. The variable of a type switch has
	// another type in each case, and is another object there.
	Object int32
	// Declares is set for the name in the declaration.
	Declares bool
}

// Table has the names of a program and what they stand for. Names has those in the files of the program, in
// the order of the source, and none of the files that cb holds itself. The first of Things is no thing.
type Table struct {
	Things []Thing
	Names  []Name
}

// maker makes a table.
type maker struct {
	tree   syntax.Tree
	info   check.Info
	things []Thing
	names  []Name
	// known has the things by the node that declares each, and predeclared by its object.
	known       map[int32]int32
	predeclared map[int32]int32
	// sees has the node whose block sees an error that no name declares, by the object of the error.
	sees map[int32]int32
	// bodies has the nodes that a declaration gives a name: such a type is one of its own.
	bodies map[int32]bool
	// literal has the node of each other struct type, by its type. One that is written several times is one type.
	literal map[types.Type]int32
	// literals has all of these nodes.
	literals []int32
}

// Of returns the table of a program.
func Of(tree syntax.Tree, info check.Info) Table {
	m := maker{
		tree: tree, info: info, things: []Thing{{}}, names: []Name{},
		known: map[int32]int32{}, predeclared: map[int32]int32{}, sees: map[int32]int32{}, literal: map[types.Type]int32{}, bodies: map[int32]bool{},
	}
	if len(info.Ref) < len(tree.Nodes) {
		return Table{Things: m.things, Names: m.names}
	}
	for i, o := range info.Objects {
		// The name that an import gives a package.
		if o.Kind == check.ObjPackage && o.Ident != 0 && tree.Node(o.Ident).Kind == syntax.NodeIdent {
			m.object(o.Ident, int32(i))
		}
	}
	for i, n := range tree.Nodes {
		if object := info.Implicit[i]; object != 0 && info.Objects[object].Ident == 0 {
			m.sees[object] = int32(i)
		}
		if n.Kind == syntax.NodeTypeSpec && n.Flag&syntax.FlagAlias == 0 {
			m.bodies[n.B] = true
		}
	}
	for i, n := range tree.Nodes {
		if n.Kind == syntax.NodeStructType && !m.bodies[int32(i)] {
			if t := info.TypeOf[i]; m.literal[t] == 0 {
				m.literal[t] = int32(i)
			}
			m.literals = append(m.literals, int32(i))
		}
	}
	for i := range tree.Nodes {
		m.node(int32(i))
	}
	sort.SliceStable(m.names, func(i int, j int) bool { return m.names[i].Span.Start < m.names[j].Span.Start })
	once := []Name{}
	for _, n := range m.names {
		// The checker writes some of what it understood as nodes of its own, with the places of those that
		// the programmer wrote.
		if len(once) == 0 || once[len(once)-1].Span != n.Span {
			once = append(once, n)
		}
	}
	return Table{Things: m.things, Names: once}
}

// node adds the names that one node has to say something of.
func (m *maker) node(at int32) {
	n := m.tree.Node(at)
	switch n.Kind {
	case syntax.NodeIdent:
		if object := m.info.Ref[at]; object != 0 {
			m.object(at, object)
		}
	case syntax.NodeSelector:
		if sel := m.info.Sel[at]; sel != 0 {
			m.selection(n, m.info.Selections[sel])
		}
	case syntax.NodeCall:
		if m.info.Calls[at].Builtin == check.BuiltinFieldOffset && m.info.Sel[at] != 0 {
			// The checker has written a field that is read through a cursor as a call, in the place of its name.
			m.reached(at, m.info.TypeOf[n.A], m.info.Selections[m.info.Sel[at]].Path)
		}
	case syntax.NodeSignature:
		m.signature(n)
	case syntax.NodeStructType:
		of := at
		if first := m.literal[m.info.TypeOf[at]]; !m.bodies[at] && first != 0 {
			of = first
		}
		for i := 0; i < m.tree.ListLen(n.A); i++ {
			field := m.tree.Node(m.tree.ListAt(n.A, i))
			for k := 0; k < m.tree.ListLen(field.A); k++ {
				ident := m.tree.ListAt(field.A, k)
				m.add(ident, m.field(of, m.tree.Name(ident)), 0)
			}
		}
	case syntax.NodeCompositeLit:
		m.literalOf(at, n)
	case syntax.NodeLabeled:
		m.add(n.A, m.label(n.A), 0)
	case syntax.NodeBreak, syntax.NodeContinue:
		if to := m.info.Aux[at]; n.A != 0 && to != 0 {
			m.jump(n.A, to)
		}
	}
}

// add notes that an identifier stands for a thing. A name in a file that cb holds is left out, and so is one
// that the programmer did not write there.
func (m *maker) add(ident int32, thing int32, object int32) {
	if thing == 0 {
		return
	}
	span := m.tree.Node(ident).Span
	file := m.tree.File.Part(span.Start)
	if file.Held {
		return
	}
	// A name of another package is one name in the tree, `sync.Mutex`: what stands for the thing is the
	// part behind the point.
	text := m.tree.Text(ident)
	name := m.things[thing].Name
	if len(text) < len(name) || text[len(text)-len(name):] != name || name == "_" {
		return
	}
	span.Start = span.End - len(name)
	m.names = append(m.names, Name{Span: span, Thing: thing, Node: ident, Object: object, Declares: m.things[thing].Ident == ident})
}

// object adds a name that the checker knows as an object.
func (m *maker) object(ident int32, object int32) {
	m.add(ident, m.thingOf(object), object)
}

// thingOf returns the thing that an object of the checker is.
func (m *maker) thingOf(object int32) int32 {
	o := m.info.Objects[object]
	if o.Ident == 0 {
		if thing := m.predeclared[object]; thing != 0 {
			return thing
		}
		thing := Thing{Kind: Predeclared, Name: o.Name, Object: object}
		if seen := m.sees[object]; seen != 0 {
			thing.Kind, thing.At = Failure, m.tree.Node(seen).Span
		}
		m.predeclared[object] = m.keep(thing)
		return m.predeclared[object]
	}
	if thing := m.known[o.Ident]; thing != 0 {
		return thing
	}
	kind := Nothing
	switch o.Kind {
	case check.ObjConst:
		kind = Const
	case check.ObjVar:
		kind = Var
	case check.ObjType:
		kind = Type
		if m.info.Types.Kind(o.Type) == types.KindParam {
			kind = TypeParam
		}
	case check.ObjFunc:
		kind = Func
		if f := m.info.Funcs[o.Func]; f.Method || f.Abstract {
			kind = Method
		}
	case check.ObjPackage:
		kind = Package
	default:
		return 0
	}
	name := o.Name
	if kind != Package {
		name = m.tree.Name(o.Ident) // the checker calls a method by the name of its type as well
	}
	m.known[o.Ident] = m.keep(Thing{Kind: kind, Name: name, Ident: o.Ident, At: m.tree.Node(o.Ident).Span, Object: object})
	return m.known[o.Ident]
}

// keep adds a thing and returns its number.
func (m *maker) keep(thing Thing) int32 {
	thing.Held = thing.At.End > 0 && m.tree.File.Part(thing.At.Start).Held
	m.things = append(m.things, thing)
	return int32(len(m.things) - 1)
}

// selection adds the name behind the point of `x.name`.
func (m *maker) selection(n syntax.Node, sel types.Selection) {
	switch sel.Kind {
	case types.MethodSel, types.SinkNotPromoted:
		m.function(n.B, sel.Method.Func)
	case types.InterfaceSel:
		m.function(n.B, sel.Asked.Func)
	case types.FieldSel:
		m.reached(n.B, m.info.TypeOf[n.A], sel.Path)
	}
}

// function adds a name that stands for a function of the checker's list.
func (m *maker) function(ident int32, f int32) {
	if f < 0 || int(f) >= len(m.info.Funcs) {
		return
	}
	if object := m.info.Funcs[f].Object; object != 0 && m.info.Objects[object].Ident != 0 {
		m.add(ident, m.thingOf(object), object)
		return
	}
	if d := m.info.Funcs[f].Decl; d != 0 && m.tree.Node(d).Kind == syntax.NodeMethodSpec {
		m.add(ident, m.known[m.tree.Node(d).A], 0)
		return
	}
	// The method of `error`, which nothing declares.
	if m.predeclared[-f] == 0 {
		m.predeclared[-f] = m.keep(Thing{Kind: Predeclared, Name: m.info.Funcs[f].Name})
	}
	m.add(ident, m.predeclared[-f], 0)
}

// signature adds the names of the parameters that the checker has no object for, and those by which the clause of
// such a signature names them.
func (m *maker) signature(n syntax.Node) {
	named := map[string]int32{}
	for i := 0; i < m.tree.ListLen(n.A); i++ {
		group := m.tree.Node(m.tree.ListAt(n.A, i))
		for k := 0; k < m.tree.ListLen(group.A); k++ {
			ident := m.tree.ListAt(group.A, k)
			if m.info.Ref[ident] != 0 {
				continue
			}
			if m.known[ident] == 0 {
				m.known[ident] = m.keep(Thing{Kind: Var, Name: m.tree.Name(ident), Ident: ident, At: m.tree.Node(ident).Span, Type: group.B})
			}
			named[m.tree.Name(ident)] = m.known[ident]
			m.add(ident, m.known[ident], 0)
		}
	}
	clauses := []int32{n.E}
	for i := 0; i < m.tree.ListLen(n.B); i++ {
		clauses = append(clauses, m.tree.Node(m.tree.ListAt(n.B, i)).C)
	}
	for _, clause := range clauses {
		if clause == 0 {
			continue
		}
		names := m.tree.Node(clause).A
		for i := 0; i < m.tree.ListLen(names); i++ {
			m.source(m.tree.ListAt(names, i), named)
		}
	}
}

// source adds the names in one source of a `from` clause, `b` or `b.items`, and returns the type of what it names.
func (m *maker) source(at int32, named map[string]int32) types.Type {
	n := m.tree.Node(at)
	switch n.Kind {
	case syntax.NodeIdent:
		if object := m.info.Ref[at]; object != 0 {
			return m.info.Objects[object].Type
		}
		if thing := named[m.tree.Name(at)]; thing != 0 {
			m.add(at, thing, 0)
			return m.info.TypeOf[m.things[thing].Type]
		}
	case syntax.NodeSelector:
		t := m.source(n.A, named)
		if t == types.Invalid {
			return t
		}
		if sel := m.info.Types.Lookup(t, m.tree.Name(n.B)); sel.Kind == types.FieldSel {
			m.reached(n.B, t, sel.Path)
			return sel.Type
		}
	}
	return types.Invalid
}

// reached adds the name of a field that a path leads to from a value of a type.
func (m *maker) reached(ident int32, t types.Type, path []int32) {
	table := m.info.Types
	for i, index := range path {
		for table.Points(t) || table.Kind(t) == types.KindBorrow || table.Under(t) == types.KindRaw {
			t = table.Elem(t)
		}
		if table.Under(t) != types.KindStruct || int(index) >= table.NumFields(t) {
			return
		}
		field := table.Field(t, int(index))
		if i < len(path)-1 {
			t = field.Type
			continue
		}
		of := m.structOf(t)
		if of == 0 {
			return
		}
		if field.Embedded {
			m.embedded(ident, of, int(index))
			return
		}
		m.add(ident, m.field(of, field.Name), 0)
	}
}

// structOf returns the NodeStructType that a type is declared with, or 0.
func (m *maker) structOf(t types.Type) int32 {
	table := m.info.Types
	for i := 0; i < 100 && table.Kind(t) == types.KindNamed; i++ {
		if table.Origin(t) != types.Invalid {
			t = table.Origin(t)
		}
		decl := table.Decl(t)
		if decl == 0 {
			return 0
		}
		body := m.tree.Node(decl).B
		if m.tree.Node(body).Kind == syntax.NodeStructType {
			return body
		}
		t = m.info.TypeOf[body]
	}
	if t = table.Underlying(t); m.literal[t] != 0 || t == types.Invalid || table.Kind(t) != types.KindStruct {
		return m.literal[t]
	}
	// The instance of an alias with type parameters, `type Marked[T any] = struct{...}`: no node has its type. It
	// is the one struct type that has fields of these names.
	found := int32(0)
	for _, at := range m.literals {
		if m.sameNames(at, t) {
			if found != 0 {
				return 0
			}
			found = at
		}
	}
	return found
}

// sameNames reports whether the fields of a struct type have the names that a NodeStructType gives its own.
func (m *maker) sameNames(at int32, t types.Type) bool {
	i, fields := 0, m.tree.Node(at).A
	for k := 0; k < m.tree.ListLen(fields); k++ {
		field := m.tree.Node(m.tree.ListAt(fields, k))
		if field.Flag&syntax.FlagEmbedded != 0 {
			i++
			continue
		}
		for l := 0; l < m.tree.ListLen(field.A); l++ {
			if i >= m.info.Types.NumFields(t) || m.info.Types.Field(t, i).Name != m.tree.Name(m.tree.ListAt(field.A, l)) {
				return false
			}
			i++
		}
	}
	return i == m.info.Types.NumFields(t)
}

// field returns the thing that a field of a struct type is.
func (m *maker) field(of int32, name string) int32 {
	fields := m.tree.Node(of).A
	for i := 0; i < m.tree.ListLen(fields); i++ {
		field := m.tree.Node(m.tree.ListAt(fields, i))
		for k := 0; k < m.tree.ListLen(field.A); k++ {
			ident := m.tree.ListAt(field.A, k)
			if m.tree.Name(ident) != name {
				continue
			}
			if m.known[ident] == 0 {
				m.known[ident] = m.keep(Thing{Kind: Field, Name: name, Ident: ident, At: m.tree.Node(ident).Span, Of: of, Type: field.B})
			}
			return m.known[ident]
		}
	}
	return 0
}

// embedded adds the name of an embedded field, which is the name of its type: the two are one thing.
func (m *maker) embedded(ident int32, of int32, index int) {
	fields := m.tree.Node(of).A
	at := 0
	for i := 0; i < m.tree.ListLen(fields); i++ {
		field := m.tree.Node(m.tree.ListAt(fields, i))
		if field.Flag&syntax.FlagEmbedded == 0 {
			at += m.tree.ListLen(field.A)
			continue
		}
		if at == index {
			t := field.B
			for m.tree.Node(t).Kind != syntax.NodeIdent && m.tree.Node(t).A != 0 {
				t = m.tree.Node(t).A // `*T`, `shared T` and `T[int]`
			}
			if m.tree.Node(t).Kind == syntax.NodeIdent && m.info.Ref[t] != 0 {
				m.object(ident, m.info.Ref[t])
			}
			return
		}
		at++
	}
}

// literalOf adds the names of the fields in a struct literal.
func (m *maker) literalOf(at int32, n syntax.Node) {
	table := m.info.Types
	t := m.info.TypeOf[at]
	for table.Points(t) {
		t = table.Elem(t)
	}
	if table.Under(t) != types.KindStruct {
		return
	}
	for i := 0; i < m.tree.ListLen(n.B); i++ {
		element := m.tree.ListAt(n.B, i)
		if e := m.tree.Node(element); e.Kind == syntax.NodeKeyValue && m.tree.Node(e.A).Kind == syntax.NodeIdent {
			m.reached(e.A, t, []int32{m.info.Aux[element]})
		}
	}
}

// label returns the thing that a label is.
func (m *maker) label(ident int32) int32 {
	if m.known[ident] == 0 {
		m.known[ident] = m.keep(Thing{Kind: Label, Name: m.tree.Name(ident), Ident: ident, At: m.tree.Node(ident).Span})
	}
	return m.known[ident]
}

// jump adds the label of a `break` or a `continue` that leaves or goes on with a statement.
func (m *maker) jump(ident int32, to int32) {
	for i, n := range m.tree.Nodes {
		if n.Kind == syntax.NodeLabeled && (n.B == to || int32(i) == to) && m.tree.Name(n.A) == m.tree.Name(ident) {
			m.add(ident, m.label(n.A), 0)
			return
		}
	}
}

// At returns the name that covers a place in the source: one that begins there, or has the place in it, or
// ends there, where the cursor of an editor stands behind it.
func (t Table) At(offset int) (Name, bool) {
	i := sort.Search(len(t.Names), func(i int) bool { return t.Names[i].Span.End >= offset })
	if i < len(t.Names) && t.Names[i].Span.Start <= offset {
		if i+1 < len(t.Names) && t.Names[i+1].Span.Start == offset {
			return t.Names[i+1], true
		}
		return t.Names[i], true
	}
	return Name{}, false
}

// Uses returns every name that stands for a thing, in the order of the source, its declaration among them.
func (t Table) Uses(thing int32) []Name {
	uses := []Name{}
	for _, n := range t.Names {
		if n.Thing == thing {
			uses = append(uses, n)
		}
	}
	return uses
}
