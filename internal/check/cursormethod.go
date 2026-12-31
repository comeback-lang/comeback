package check

import (
	"strings"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

// This file declares the methods of cursors. The package that declares a graph may give a cursor
// over it methods, which every package then finds:
//
//	type NodeAt = arena.Cursor[File, Node]
//
//	func (n NodeAt) Text() string from n { ... }
//
// What a link reads as is that cursor, so `n.parent.Text()` needs no conversion. Such a method
// belongs to the one instance of `arena.Cursor` that its receiver is.

// A cursorMethod is a method that is declared on a cursor, with its receiver as it is written.
type cursorMethod struct {
	fn   int32
	recv int32
}

// cursorReceiver attaches a method to a cursor, where its receiver is one: written out, as in
// `arena.Cursor[File, Node]`, or as another name for one. whole is the type of the receiver, base
// is that without the type arguments, and listed are those. It returns false for a receiver of
// any other type, about which nothing was said.
func (c *checker) cursorReceiver(fi int32, whole int32, base int32, listed []int32) bool {
	T := &c.info.Types
	shown, cursor := "", types.Invalid
	b := c.tree.Node(base)
	switch {
	case b.Kind == syntax.NodeSelector && c.tree.Node(b.A).Kind == syntax.NodeIdent:
		q := c.lookup(c.tree.Name(b.A))
		if q == 0 || c.info.Objects[q].Kind != ObjPackage || c.tree.Name(b.B) != "Cursor" {
			return false
		}
		if p := c.info.Packages[c.info.Objects[q].Imported]; !p.Held || p.Path != "arena" {
			return false
		}
		c.importsNamed(whole)
		if len(listed) != 2 {
			c.leftMethods[c.info.Funcs[fi].Name] = true
			c.report(diag.Diagnostic{
				Code:    diag.BadReceiver,
				Message: "the receiver of `" + c.info.Funcs[fi].Name + "` does not say which cursor has the method",
				Primary: diag.Label{Span: c.span(whole), Text: "a cursor is of a graph and of a value in it"},
				Notes:   []string{"a method of a cursor is declared for one graph and one type of its values, by the package that declares the graph"},
				Help:    []string{"write both, as in `" + c.text(base) + "[File, Node]`"},
			})
			return true
		}
		if by, ok := c.genericBy(listed[0]); ok && by == c.at {
			// `arena.Cursor[Graph[K], Node]`, where nothing declares a `K`.
			c.genericGraph(fi, whole)
			return true
		} else if ok && !c.info.Packages[by].Held && c.paramNamed(c.info.Funcs[fi], whole) != 0 {
			c.graphOfOther(fi, whole, c.text(listed[0]), by, []string{"write a function that takes the cursor, which can have type parameters"})
			return true
		}
		if c.ofNoGraph(fi, whole, listed) {
			return true
		}
		cursor = c.typ(whole)
		if cursor == types.Invalid {
			c.leftMethods[c.info.Funcs[fi].Name] = true
			return true
		}
		shown = c.typeName(cursor)
	case b.Kind == syntax.NodeIdent && c.scopes[c.pkg].names[c.tree.Name(base)] != 0:
		obj := c.scopes[c.pkg].names[c.tree.Name(base)]
		if c.info.Objects[obj].Kind != ObjType || !c.isAlias(obj) {
			return false
		}
		c.resolve(obj)
		cursor, shown = c.info.Objects[obj].Type, c.tree.Name(base)
		if _, ok := c.info.ofArena(cursor, "Cursor"); !ok {
			return false
		}
		c.info.Ref[base] = obj
		c.importsNamed(whole)
		if c.info.Objects[obj].generic != 0 {
			if args, _ := c.info.ofArena(cursor, "Cursor"); T.Origin(args[0]) != types.Invalid {
				c.genericGraph(fi, whole)
			} else if len(listed) == 0 || !c.ofNoGraph(fi, whole, listed) {
				c.throughAlias(fi, whole, obj, len(listed) > 0)
			}
			return true
		}
		if len(listed) > 0 {
			c.namesOnly = true
			c.takesNone(whole, listed)
			c.namesOnly = false
			c.leftMethods[c.info.Funcs[fi].Name] = true
			return true
		}
	default:
		return false
	}
	args, _ := c.info.ofArena(cursor, "Cursor")
	graph := args[0]
	decl := c.tree.Node(c.info.Funcs[fi].Decl)
	recv := c.tree.Node(decl.D)
	name := c.tree.Name(decl.A)
	d := diag.Diagnostic{Code: diag.BadReceiver, Primary: diag.Label{Span: c.span(whole)}}
	switch {
	case T.Kind(graph) != types.KindNamed && T.Under(graph) != types.KindStruct || T.Kind(graph) == types.KindNamed && T.Package(graph) >= 0 && c.info.Packages[T.Package(graph)].Held:
		// What a type with a name is declared as is known later: see cursorMethodNames. No type
		// of the packages that come with cb is a graph.
		c.noGraph(whole, graph, args[1], false)
		c.leftMethods[name] = true
		return true
	case T.Kind(graph) == types.KindNamed && T.Package(graph) < 0:
		d.Message = "a method cannot be declared on a cursor over `" + c.typeName(graph) + "`, which no package of the program declares"
		d.Primary.Text = "the methods of a cursor are declared by the package that declares its graph"
		d.Help = []string{"declare the graph, a struct that has Logs as fields, and use that"}
	case T.Kind(graph) != types.KindNamed:
		d.Message = "a method cannot be declared on a cursor over `" + c.typeName(graph) + "`, a type without a name"
		d.Primary.Text = "no package declares the graph of this cursor"
		d.Notes = []string{"the methods of a cursor are declared by the package that declares its graph"}
		d.Help = []string{"declare the graph, as in `type Graph " + c.typeName(graph) + "`, and use that"}
	case T.Package(graph) != c.at:
		c.graphOfOther(fi, whole, c.typeName(graph), T.Package(graph), []string{
			"write a function that takes the cursor, as in `func " + name + "(n " + shown + ")`",
			"or declare a type of this package over it, `type " + pick(b.Kind == syntax.NodeIdent, "My"+shown, "Place") + " " + shown + "`, and declare the method on that: it reads as the cursor does, and what its links lead to are cursors without the method",
		})
		return true
	case T.Origin(graph) != types.Invalid:
		c.genericGraph(fi, whole)
		return true
	case name == types.Cleanup:
		d.Code = diag.BadCleanup
		d.Message = "a cursor cannot have a cleanup method"
		d.Primary = diag.Label{Span: c.span(decl.A), Text: "nothing would call this when a cursor goes"}
		d.Notes = []string{"a cursor borrows the graph and owns nothing, so nothing is left to clean up when it goes"}
		d.Help = []string{"declare `cleanup` on the type that owns what is to be given back, as `" + c.typeName(graph) + "` or `" + c.typeName(args[1]) + "`"}
	case recv.Flag&(syntax.FlagInout|syntax.FlagSink) != 0:
		mode := pick(recv.Flag&syntax.FlagInout != 0, "inout", "sink")
		d.Message = "a method of a cursor takes the cursor in the default mode, and `" + name + "` takes it with `" + mode + "`"
		d.Primary = diag.Label{Span: c.span(decl.D), Text: "the receiver is the cursor `" + shown + "`"}
		d.Notes = []string{"a cursor only reads the graph, whatever the mode is, and it is copied where it is given to another variable"}
		d.Help = []string{"leave the mode out: a method that goes on to another place declares a variable for it, as in `at := n`, or returns the cursor, with a clause, as in `func (n " + shown + ") " + name + "() " + shown + " from n`"}
	default:
		c.declareCursorMethod(fi, whole, cursor, shown)
		return true
	}
	c.report(d)
	c.leftMethods[name] = true
	return true
}

// graphOfOther reports a method of a cursor over a graph that the package by declares, and not the
// one that is checked.
func (c *checker) graphOfOther(fi int32, whole int32, graph string, by int32, help []string) {
	c.leftMethods[c.info.Funcs[fi].Name] = true
	c.report(diag.Diagnostic{
		Code:    diag.MethodOnOtherPackage,
		Message: "a method cannot be declared on a cursor over `" + graph + "`, a graph of another package",
		Primary: diag.Label{Span: c.span(whole), Text: "`" + graph + "` is declared in package `" + c.info.Packages[by].Path + "`"},
		Notes:   []string{"the methods of a cursor are declared by the package that declares its graph: every program that has the cursor then finds the same ones"},
		Help:    help,
	})
}

// importsNamed marks the packages that a receiver names as used, also where it is refused.
func (c *checker) importsNamed(node int32) {
	n := c.tree.Node(node)
	if n.Kind == syntax.NodeSelector && c.tree.Node(n.A).Kind == syntax.NodeIdent {
		if q := c.lookup(c.tree.Name(n.A)); q != 0 && c.info.Objects[q].Kind == ObjPackage {
			c.info.Objects[q].Used = true
		}
	}
	for _, child := range c.tree.Children(node) {
		c.importsNamed(child)
	}
}

// ofNoGraph reports a receiver that names a type parameter, as in `arena.Cursor[G, T]`: one that
// the method declares itself, or a name that nothing declares and that such parameters have. listed
// are the type arguments of the receiver.
func (c *checker) ofNoGraph(fi int32, whole int32, listed []int32) bool {
	f := c.info.Funcs[fi]
	for _, node := range listed {
		ident := c.paramNamed(f, node)
		if ident == 0 {
			continue
		}
		d := diag.Diagnostic{
			Code:    diag.BadReceiver,
			Message: "the receiver of `" + f.Name + "` names no type for `" + c.tree.Name(ident) + "`",
			Primary: diag.Label{Span: c.span(ident), Text: "no type with this name is declared"},
			Notes:   []string{"a method of a cursor is declared for one graph and one type of its values, by the package that declares the graph: no type parameter can stand for them"},
			Help:    []string{"write the two types, as in `arena.Cursor[File, Node]`"},
		}
		if len(listed) == 2 && c.tree.Node(c.strip(listed[0])).Kind == syntax.NodeIdent && c.paramNamed(f, listed[0]) != 0 {
			d.Help = append(d.Help, "or write a function, which can take the cursor of any graph: `"+c.functionHead(f, whole, listed)+"`")
		} else {
			d.Help = append(d.Help, "or write a function that takes the cursor, which can have type parameters")
		}
		c.report(d)
		c.leftMethods[f.Name] = true
		return true
	}
	return false
}

// functionHead writes the head of the function that a method on a cursor would be, where the receiver
// names type parameters: those that the method declares, and before them the ones that nothing
// declares.
func (c *checker) functionHead(f Func, whole int32, listed []int32) string {
	decl := c.tree.Node(f.Decl)
	own, open := c.paramsItDeclares(f), []string{}
	for _, node := range listed {
		ident := c.paramNamed(f, node)
		if ident == 0 {
			continue
		}
		declared := false
		for _, name := range own {
			declared = declared || name == c.tree.Name(ident)
		}
		if !declared {
			own = append(own, c.tree.Name(ident))
			open = append(open, c.tree.Name(ident)+" any")
		}
	}
	if f.generic != 0 {
		list := c.gdecls[f.generic-1].list
		for i := 0; list != 0 && i < c.tree.ListLen(list); i++ {
			open = append(open, c.tree.Text(c.tree.ListAt(list, i)))
		}
	}
	recv := "c"
	if at := c.tree.Node(decl.D).A; at != 0 && c.tree.Name(at) != "_" {
		recv = c.tree.Name(at)
	}
	more := pick(c.tree.ListLen(c.tree.Node(decl.B).A) > 0, ", ...", "")
	return "func " + f.Name + "[" + strings.Join(open, ", ") + "](" + recv + " " + c.tree.Text(whole) + more + ")"
}

// paramsItDeclares returns the names of the type parameters that a method declares itself.
func (c *checker) paramsItDeclares(f Func) []string {
	names := []string{}
	if f.generic == 0 {
		return names
	}
	list := c.gdecls[f.generic-1].list
	for i := 0; list != 0 && i < c.tree.ListLen(list); i++ {
		group := c.tree.Node(c.tree.ListAt(list, i)).A
		for k := 0; k < c.tree.ListLen(group); k++ {
			names = append(names, c.tree.Name(c.tree.ListAt(group, k)))
		}
	}
	return names
}

// paramNamed returns the name of a type parameter that a type in the receiver of the method f is
// written with, or 0.
func (c *checker) paramNamed(f Func, node int32) int32 {
	n := c.tree.Node(node)
	if n.Kind == syntax.NodeSelector {
		return 0
	}
	if n.Kind == syntax.NodeIdent {
		name := c.tree.Name(node)
		for _, own := range c.paramsItDeclares(f) {
			if own == name {
				return node
			}
		}
		if c.lookup(name) == 0 && name != "" && len(name) <= 2 && 'A' <= name[0] && name[0] <= 'Z' {
			return node
		}
		return 0
	}
	for _, child := range c.tree.Children(node) {
		if found := c.paramNamed(f, child); found != 0 {
			return found
		}
	}
	return 0
}

// throughAlias reports a receiver that is another name for a cursor, with type parameters of its
// own: `AtOf[Node]`, for `type AtOf[T any] = arena.Cursor[File, T]`. listed says that it is written
// with type arguments.
func (c *checker) throughAlias(fi int32, whole int32, obj int32, listed bool) {
	o, f := c.info.Objects[obj], c.info.Funcs[fi]
	c.leftMethods[f.Name] = true
	d := diag.Diagnostic{
		Code:    diag.BadReceiver,
		Message: "a method cannot be declared on `" + c.text(whole) + "`: `" + o.Name + "` has type parameters, and stands for more than one cursor",
		Primary: diag.Label{Span: c.span(whole), Text: "this does not name one cursor"},
		Related: []diag.Label{{Span: c.span(o.Ident), Text: "`" + o.Name + "` is declared here"}},
		Notes:   []string{"a method of a cursor is declared for one graph and one type of its values, by the package that declares the graph"},
		Help:    []string{"write the cursor that has the method out, as in `arena.Cursor[File, Node]`, or declare a name for it"},
	}
	if listed {
		t := c.typ(whole)
		if t == types.Invalid {
			return
		}
		// A name for it: `NodeAt`, for a cursor at a `Node`.
		name := "At"
		if args, ok := c.info.ofArena(t, "Cursor"); ok && c.info.Types.Kind(args[1]) == types.KindNamed {
			name = c.info.Types.Name(args[1]) + "At"
		}
		d.Primary.Text = "this is written with type arguments"
		d.Help = []string{"write the cursor out, as `" + c.typeName(t) + "`", "or declare a name for this one, as in `type " + name + " = " + c.text(whole) + "`, and declare the method on that"}
	}
	c.report(d)
}

// ofGraphOnly reports whether every view among the results of a function borrows a graph and nothing
// else: a cursor, or a list that is read through one.
func (c *checker) ofGraphOnly(results []types.Type) bool {
	T := &c.info.Types
	for _, t := range results {
		if t != types.Invalid && T.Kind(t) == types.KindOptional {
			t = T.Elem(t)
		}
		if t == types.Invalid || !c.holdsView(t) {
			continue
		}
		_, _, cursor := c.cursorOf(t)
		_, items := c.info.ofArena(t, "Items")
		_, links := c.info.ofArena(t, "Links")
		if !cursor && !items && !links {
			return false
		}
	}
	return true
}

// isPlace reports whether a type is a Ref, a Span or a Handle, or is declared over one, or is an
// optional of such a type: nothing refers to a part of its value.
func (c *checker) isPlace(t types.Type) bool {
	T := &c.info.Types
	for depth := 0; depth < 64; depth++ {
		for _, name := range []string{"Ref", "Span", "Handle"} {
			if _, ok := c.info.ofArena(t, name); ok {
				return true
			}
		}
		over := c.overOnce(t)
		if over == t {
			break
		}
		t = over
	}
	return T.Under(t) == types.KindOptional && c.isPlace(T.Elem(T.Underlying(t)))
}

// namesPlace reports whether a type names places in an arena and holds nothing else that a graph
// could be: isPlace says it of the type, or it is an array of such types, or a struct that has them
// beside values that have no parts.
func (c *checker) namesPlace(t types.Type) bool {
	T := &c.info.Types
	if c.isPlace(t) {
		return true
	}
	switch T.Under(t) {
	case types.KindOptional, types.KindArray:
		return c.namesPlace(T.Elem(T.Underlying(t)))
	case types.KindStruct:
		place := false
		for i := 0; i < T.NumFields(t); i++ {
			switch held := T.Field(t, i).Type; {
			case c.namesPlace(held):
				place = true
			case !c.plainValue(held):
				return false
			}
		}
		return place
	}
	return false
}

// genericBy returns the package of a type that is declared with type parameters, where a type
// argument is written as one with type arguments of its own.
func (c *checker) genericBy(node int32) (int32, bool) {
	node = c.strip(node)
	n := c.tree.Node(node)
	if n.Kind != syntax.NodeInstance && n.Kind != syntax.NodeIndex {
		return 0, false
	}
	base, scope, by := c.strip(n.A), c.pkg, c.at
	if b := c.tree.Node(base); b.Kind == syntax.NodeSelector && c.tree.Node(b.A).Kind == syntax.NodeIdent {
		q := c.lookup(c.tree.Name(b.A))
		if q == 0 || c.info.Objects[q].Kind != ObjPackage {
			return 0, false
		}
		by = c.info.Objects[q].Imported
		base, scope = b.B, c.pkgScopes[by]
	}
	if c.tree.Node(base).Kind != syntax.NodeIdent {
		return 0, false
	}
	obj, ok := c.scopes[scope].names[c.tree.Name(base)]
	return by, ok && c.info.Objects[obj].generic != 0 && !c.isAlias(obj)
}

// genericGraph says that a cursor over a graph with type parameters has no methods yet.
func (c *checker) genericGraph(fi int32, whole int32) {
	c.leftMethods[c.info.Funcs[fi].Name] = true
	c.notYet(c.span(whole), "methods of a cursor over a graph with type parameters", []string{
		"write a function that takes the cursor",
		"or declare a type over the cursor, as in `type Place[K any] arena.Cursor[Graph[K], Node[K]]`, and declare the method on that: it reads as the cursor does, and what its links lead to are cursors without the method",
	})
}

// declareCursorMethod adds a method to the type of a cursor. shown is how the receiver is
// written.
func (c *checker) declareCursorMethod(fi int32, whole int32, cursor types.Type, shown string) {
	T := &c.info.Types
	f := c.info.Funcs[fi]
	decl := c.tree.Node(f.Decl)
	name := c.tree.Name(decl.A)
	template := f.generic != 0
	f.dropped, f.Method, f.RecvType = false, true, cursor
	c.info.Funcs[fi] = f
	c.info.Objects[f.Object].Name = shown + "." + name
	for _, m := range T.Methods(cursor) {
		if m.Name == name {
			c.report(diag.Diagnostic{
				Code:    diag.Redeclared,
				Message: "method `" + shown + "." + name + "` is declared twice",
				Primary: diag.Label{Span: c.span(decl.A), Text: "declared again here"},
				Related: []diag.Label{{Span: c.span(c.tree.Node(c.info.Funcs[m.Func].Decl).A), Text: "first declared here"}},
				Notes:   []string{"a type can have only one method of each name"},
				Help:    []string{"remove one of the two declarations, or give one a different name"},
			})
			return
		}
	}
	T.AddMethod(cursor, types.Method{Name: name, Unsafe: f.Unsafe, Func: fi, Generic: template, Own: c.ownTypeParams(fi), One: true, Pkg: c.at})
	c.cursorMethods = append(c.cursorMethods, cursorMethod{fn: fi, recv: whole})
}

// cursorMethodNames holds each method of a cursor to what is read through one, once the types are
// known: the graph has a Log of the value, and the value has no field and no method of the name.
// A method of a type that is declared over a cursor is held to the names too, since the type
// reads as the cursor does.
func (c *checker) cursorMethodNames() {
	T := &c.info.Types
	for _, m := range c.cursorMethods {
		f := c.info.Funcs[m.fn]
		graph, of, _ := c.cursorOf(f.RecvType)
		c.enterFile(f.File)
		c.complete(graph)
		c.complete(of)
		if c.isRefused(graph) || c.isRefused(of) {
			continue
		}
		if len(c.info.logsOf(graph, of)) != 1 {
			if !c.graphTold[f.RecvType] {
				c.graphTold[f.RecvType] = true
				c.noGraph(m.recv, graph, of, false)
			}
			continue
		}
		c.takenByValue(m.fn, of, "")
	}
	for fi, f := range c.info.Funcs {
		if !f.Method || f.dropped || f.Abstract || f.Of != 0 || !T.IsView(f.RecvType) {
			continue
		}
		cursor := c.cursorUnder(f.RecvType)
		if cursor == f.RecvType {
			continue
		}
		graph, of, is := c.cursorOf(cursor)
		if !is {
			continue
		}
		c.enterFile(f.File)
		c.complete(graph)
		c.complete(of)
		if !c.isRefused(graph) && !c.isRefused(of) {
			c.takenByValue(int32(fi), of, c.typeName(f.RecvType))
		}
	}
}

// takenByValue reports a method whose name the value has too that a cursor is at. over is the
// type with the method where it is one that is declared over the cursor, and empty for a method of
// the cursor itself.
func (c *checker) takenByValue(fi int32, of types.Type, over string) {
	T := &c.info.Types
	f := c.info.Funcs[fi]
	// A selector goes on to what a pointer, or a shared value, leads to.
	within := of
	if T.Points(of) || T.Under(of) == types.KindRaw && T.Elem(T.Underlying(of)) != types.Invalid {
		within = T.Elem(T.Underlying(of))
		c.complete(within)
	}
	sel := T.LookupFrom(within, f.Name, c.at)
	if sel.Kind == types.NotFound {
		return
	}
	what, value, at := "field", c.typeName(within), int32(0)
	if sel.Kind == types.FieldSel {
		at = c.fieldDecl(within, sel, f.Name)
	} else {
		what = "method"
		if sel.Kind == types.MethodSel || sel.Kind == types.SinkNotPromoted {
			at = c.tree.Node(c.info.Funcs[sel.Method.Func].Decl).A
		}
	}
	has, primary, why := "a cursor at "+c.a(of), "a method of a cursor needs a name that the value does not use", "a cursor has the fields and the methods of the value that it is at"
	if over != "" {
		has = article(over)
		primary = "a method of a type over a cursor needs a name that the value does not use"
		why = "a type that is declared over a cursor reads as the cursor does: it has the fields and the methods of the value that the cursor is at"
	}
	d := diag.Diagnostic{
		Code:    diag.Redeclared,
		Message: "`" + value + "` has a " + what + " `" + f.Name + "` already, which " + has + " has too",
		Primary: diag.Label{Span: c.span(c.tree.Node(f.Decl).A), Text: primary},
		Notes:   []string{why + ", so `n." + f.Name + "` would mean two things"},
		Help:    []string{"give the method another name"},
	}
	if sel.Kind == types.Ambiguous {
		d.Message = "`" + value + "` has the name `" + f.Name + "` more than once already, through what it embeds"
		d.Notes = []string{why + ", and for the value `" + f.Name + "` is ambiguous"}
	} else if at != 0 {
		d.Related = []diag.Label{{Span: c.span(at), Text: "the " + what + " is declared here"}}
	}
	c.report(d)
}

// declaredWith returns a type that is declared over a cursor and has a method of the name that this
// package can call, with the method: `At`, for `type At arena.Cursor[File, Node]`.
func (c *checker) declaredWith(cursor types.Type, name string) (int32, types.Method, bool) {
	T := &c.info.Types
	for obj, o := range c.info.Objects {
		if o.Kind != ObjType || o.Ident == 0 || o.Type == types.Invalid || c.isAlias(int32(obj)) || !T.IsView(o.Type) {
			continue
		}
		if c.hidden(o.Name, T.Package(o.Type)) {
			continue
		}
		if under := c.cursorUnder(o.Type); under == o.Type || !c.mayBeOne(under, cursor) {
			continue
		}
		for _, m := range T.Methods(o.Type) {
			if m.Name == name && !m.One && !c.hidden(name, T.Package(o.Type)) {
				return int32(obj), m, true
			}
		}
	}
	return 0, types.Method{}, false
}

// ofDeclaredType completes the message on a method that a cursor has not, and that a type which is
// declared over it has: most likely such a type was written without its `=`.
func (c *checker) ofDeclaredType(d *diag.Diagnostic, cursor int32, own types.Type, under types.Type, name string) bool {
	T := &c.info.Types
	obj, m, ok := c.declaredWith(under, name)
	if !ok {
		return false
	}
	t := c.info.Objects[obj].Type
	graph, _, _ := c.cursorOf(under)
	shown := c.typeName(t)
	d.Message = "`" + c.typeName(own) + "` has no field or method `" + name + "`"
	d.Primary.Text = "`" + name + "` is a method of `" + shown + "`, which is a type of its own"
	d.Related = []diag.Label{
		{Span: c.span(c.info.Objects[obj].Ident), Text: "`" + shown + "` is declared here, over the cursor"},
		{Span: c.span(c.tree.Node(c.info.Funcs[m.Func].Decl).A), Text: "the method is declared here"},
	}
	d.Notes = []string{"what a link is read as, and what the functions of `arena` return, is a cursor of the package: it has the methods that are declared on the cursor itself"}
	to := shown
	if T.Origin(t) != types.Invalid {
		d.Help = []string{"convert the cursor to `" + shown + "` first, with the type arguments that it needs"}
		return true
	}
	if own == under && T.Origin(graph) == types.Invalid && T.Package(graph) == T.Package(t) && T.Package(graph) == c.at {
		d.Help = []string{"declare `" + shown + "` as another name for the cursor, with `=`: `type " + shown + " = " + c.typeName(under) + "`"}
		to = "or convert it: `" + to
	} else {
		to = "convert it: `" + to
	}
	d.Help = append(d.Help, to+"("+c.text(cursor)+")."+name+"`")
	return true
}

// readThrough returns the cursor that the program wrote where a selector reads the value that it
// is at, with the type of the cursor and the type of cursor that this is declared over, or 0.
func (c *checker) readThrough(node int32) (int32, types.Type, types.Type) {
	cursor := c.wholeRead(c.strip(c.tree.Node(node).A))
	if cursor == 0 {
		return 0, types.Invalid, types.Invalid
	}
	if made := c.tree.Node(cursor); made.Kind == syntax.NodeCall && c.madeNames[made.A].as != types.Invalid {
		// The checker converted it: see asCursor.
		cursor = c.tree.ListAt(made.B, 0)
	}
	own := c.info.TypeOf[c.strip(cursor)]
	return cursor, own, c.cursorUnder(own)
}

// hiddenOfCursor reports a method that a cursor has and that its package does not export, where
// another package calls it.
func (c *checker) hiddenOfCursor(node int32, name string) bool {
	cursor, own, under := c.readThrough(node)
	if cursor == 0 || own != under {
		return false
	}
	for _, m := range c.cursorMethods {
		if f := c.info.Funcs[m.fn]; f.RecvType == under && f.Name == name && c.hidden(name, f.Pkg) {
			c.hiddenMember(c.tree.Node(node).B, name, under, f.Pkg, "method", c.tree.Node(f.Decl).A)
			return true
		}
	}
	return false
}

// methodOfCursor gives the message about a name that the value of a selector has not, which is of
// type t, the words of a method that a cursor at such a value has: under this name, or, where the
// program wrote a cursor, under one that is close to it. It returns false where there is none.
func (c *checker) methodOfCursor(d *diag.Diagnostic, node int32, t types.Type, name string) bool {
	T := &c.info.Types
	n := c.tree.Node(node)
	cursor, own, under := c.readThrough(node)
	names, has := []string{}, types.Invalid
	for _, m := range c.cursorMethods {
		f := c.info.Funcs[m.fn]
		if _, of, _ := c.cursorOf(f.RecvType); of != t || c.hidden(f.Name, f.Pkg) || cursor != 0 && f.RecvType != under {
			continue
		}
		names = append(names, f.Name)
		if f.Name == name {
			has = f.RecvType
		}
	}
	switch {
	case has == types.Invalid && cursor != 0 && c.ofDeclaredType(d, cursor, own, under, name):
	case has == types.Invalid && own == under:
		similar, found := closest(name, names)
		if found {
			// Of two that are as close, the one of the cursor is meant.
			all := names
			for _, of := range T.Names(t, c.at) {
				all = append(all, of)
			}
			if nearer, other := closest(name, all); other && nearer != similar {
				return false
			}
			d.Fixes = []diag.Fix{{Span: c.span(n.B), Replacement: similar, Text: "a cursor has a method with a similar name", Choice: true}}
		}
		return found
	case has == types.Invalid:
		return false
	case cursor == 0:
		d.Primary.Text = "a cursor has this method, and this is the value alone"
		d.Notes = []string{"`" + name + "` is a method of `" + c.typeName(has) + "`, a place in a graph, from which it can follow links"}
		d.Help = []string{"take the cursor in place of the value: it has the same fields and methods, and `" + name + "`"}
	case own != under:
		d.Message = "`" + c.typeName(own) + "` has no field or method `" + name + "`"
		d.Related = []diag.Label{}
		if T.Decl(own) != 0 {
			d.Related = []diag.Label{{Span: c.span(c.tree.Node(T.Decl(own)).A), Text: "`" + c.typeName(own) + "` is declared here"}}
		}
		d.Primary.Text = "a cursor has this method, and `" + c.typeName(own) + "` is a type of its own"
		d.Help = []string{"convert it to the cursor that it is declared over: `" + c.typeName(has) + "(" + c.text(cursor) + ")." + name + "`"}
	default:
		d.Primary.Text = "the cursor has this method, and this is the value that it is at"
		d.Fixes = []diag.Fix{{Span: c.span(n.A), Replacement: c.enclose(cursor), Text: "call it on the cursor"}}
	}
	return true
}
