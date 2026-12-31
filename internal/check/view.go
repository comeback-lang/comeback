package check

import (
	"strings"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

// This file checks views: the values of a type that is declared `view struct`, which refer to
// what other values own.
//
//	type Row view struct {
//		Key  []byte // lent: the row refers to bytes that lie elsewhere
//		page int    // a value of its own
//	}
//
// A field of a copy type is a value, and a field marked `sink` is owned by the view. Every
// other field borrows what it is given, for reading, as a parameter in the default mode does
// (types.Lent). Such a field is read as a call that lends a place is: an object that no name
// declares stands for what the field borrows (Object.field), and the rules on borrows and on
// windows hold for it. It is given a place, which stays where it is.
//
// What a view may stand in is decided by its type alone: a variable of a function, a
// parameter, a result, and another view. What it borrows, and for how long, is followed by
// the ownership checker.

// ---- What may be made of a view

// A viewLater is a type written before every type of the program was declared, which is made
// of others: whether one of them is a view is asked once all are known.
type viewLater struct {
	node int32
	file int32
}

// composed asks whether a type, as it is written, is made of a view and may not be.
func (c *checker) composed(node int32) {
	n := c.tree.Node(node)
	switch n.Kind {
	case syntax.NodeInstance, syntax.NodeIndex, syntax.NodeMapType, syntax.NodeChanType, syntax.NodePointerType, syntax.NodeSharedType, syntax.NodeResultType, syntax.NodeStructType, syntax.NodeInterfaceType, syntax.NodeFuncType, syntax.NodeMethodSpec, syntax.NodeFuncLit, syntax.NodeSignature:
	case syntax.NodeUnary:
		if n.Op != syntax.Mul && n.Op != syntax.Not {
			return
		}
	case syntax.NodeCall, syntax.NodeBinary:
		if !c.sharedCallee(n.A) {
			return
		}
	default:
		return
	}
	if !c.typesDone {
		c.viewsWait = append(c.viewsWait, viewLater{node: node, file: c.file})
		return
	}
	c.madeOfViews(node)
}

// composedLater asks the same of the types that were written too early.
func (c *checker) composedLater() {
	for _, v := range c.viewsWait {
		c.enterFile(v.file)
		c.madeOfViews(v.node)
	}
	c.viewsWait = []viewLater{}
}

// madeOfViews reports a type that is made of a view and may not be.
func (c *checker) madeOfViews(node int32) {
	T := &c.info.Types
	n := c.tree.Node(node)
	of := int32(0)
	switch n.Kind {
	case syntax.NodeSharedType:
		of = n.A
	case syntax.NodeCall:
		of = c.tree.ListAt(n.B, 0)
	case syntax.NodeBinary:
		of = n.B
	}
	if of != 0 && c.info.TypeOf[of] != types.Invalid && c.sharedByMany(c.span(of), c.info.TypeOf[of]) || !c.anyView {
		return
	}
	// held returns the type that is written at a node when a value of it may hold a view.
	held := func(at int32) types.Type {
		if at == 0 {
			return types.Invalid
		}
		if t := c.info.TypeOf[at]; t != types.Invalid && T.HoldsBorrow(t) {
			return t
		}
		return types.Invalid
	}
	switch n.Kind {
	case syntax.NodeInstance, syntax.NodeIndex:
		t := c.info.TypeOf[node]
		switch {
		case t == types.Invalid || T.Kind(t) == types.KindNamed:
		case T.IsCell(t):
			c.noCellOfView(c.span(node), T.CellElem(t))
		case T.IsRawTyped(t):
			c.noRawView(c.span(node), T.Elem(t))
		}
	case syntax.NodeMapType:
		if t := held(n.A); t != types.Invalid {
			c.viewRefused(c.span(n.A), t, "a map cannot have views for keys", "a map can be kept anywhere, and for any time", "use as the key a value that is copied, such as a number or a string")
		}
		if t := held(n.B); t != types.Invalid {
			c.viewRefused(c.span(n.B), t, "a map cannot hold views", "a map can be kept anywhere, and for any time", "or keep the views in a slice, and in the map the number that each has there")
		}
	case syntax.NodeChanType:
		if t := held(n.A); t != types.Invalid {
			c.viewRefused(c.span(n.A), t, "a channel cannot carry a view", "one goroutine may read what it receives when the one that sent it has long returned", "send a struct that owns its parts, or a copy of what the view leads to")
		}
	case syntax.NodePointerType, syntax.NodeUnary:
		if t := held(n.A); t != types.Invalid && n.Kind == syntax.NodeUnary && n.Op == syntax.Not {
			c.viewRefused(c.span(n.A), t, "an error cannot be a view", "an error is passed on, from function to function")
		} else if t != types.Invalid {
			c.viewRefused(c.span(n.A), t, "a pointer cannot own a view", "a pointer can be kept anywhere, and for any time", "hold the view in a variable, and pass that to the functions that use it")
		}
	case syntax.NodeSharedType:
		c.sharedView(n.A, held(n.A))
	case syntax.NodeCall:
		c.sharedView(c.tree.ListAt(n.B, 0), held(c.tree.ListAt(n.B, 0)))
	case syntax.NodeBinary:
		c.sharedView(n.B, held(n.B))
	case syntax.NodeResultType:
		if t := held(n.B); t != types.Invalid {
			c.viewRefused(c.span(n.B), t, "an error cannot be a view", "an error is passed on, from function to function")
		}
	case syntax.NodeSignature:
		// `T ! E`, as a signature has it.
		if t := held(n.C); t != types.Invalid {
			c.viewRefused(c.span(n.C), t, "an error cannot be a view", "an error is passed on, from function to function")
		}
	case syntax.NodeStructType:
		c.fieldsOfViews(node)
	case syntax.NodeInterfaceType:
		for i := 0; i < c.tree.ListLen(n.A); i++ {
			for _, term := range c.tree.Children(c.tree.ListAt(n.A, i)) {
				if t := held(term); t != types.Invalid {
					c.viewRefused(c.span(term), t, "an interface cannot list a view among its types", "an interface value can be kept anywhere, and for any time")
				}
			}
		}
	}
}

// noRawView reports a raw pointer to a value that is a view or may hold one, and whether t is
// the type of such a value.
func (c *checker) noRawView(at source.Span, t types.Type) bool {
	if !c.anyView || !c.info.Types.HoldsBorrow(t) {
		return false
	}
	c.viewRefused(at, t, "a raw pointer cannot point at a view", "a raw pointer can be kept anywhere, and for any time")
	return true
}

// noCellOfView is noRawView for a cell that holds such a value.
func (c *checker) noCellOfView(at source.Span, t types.Type) bool {
	if !c.anyView || !c.info.Types.HoldsBorrow(t) {
		return false
	}
	c.viewRefused(at, t, "a cell cannot hold a view", "a cell can be kept anywhere, and is written while it is lent, so that nothing tells what the view in it borrows")
	return true
}

// fieldsOfViews checks the fields of a struct type: those of an ordinary struct hold no view,
// and those of a `view struct` have forms that this version compiles.
func (c *checker) fieldsOfViews(node int32) {
	T := &c.info.Types
	n := c.tree.Node(node)
	view := n.Flag&syntax.FlagView != 0
	for i := 0; i < c.tree.ListLen(n.A); i++ {
		f := c.tree.Node(c.tree.ListAt(n.A, i))
		t := c.info.TypeOf[f.B]
		if view || t == types.Invalid || !T.HoldsBorrow(t) {
			continue
		}
		// The name of the struct and that of the field, where they have one.
		of, field := "an ordinary struct", "a field"
		help := []string{}
		if spec := c.declaredAs(node); spec != 0 {
			name := c.tree.Name(c.tree.Node(spec).A)
			of = "`" + name + "`, which is no view"
			help = append(help, "or declare `"+name+"` as a view as well, `type "+name+" view struct { ... }`: it is then held to the same rules as `"+c.typeName(c.viewIn(t))+"`")
		}
		if c.tree.ListLen(f.A) > 0 {
			field = "the field `" + c.tree.Name(c.tree.ListAt(f.A, 0)) + "`"
		}
		c.viewRefused(c.span(f.B), t, field+" of "+of+", cannot hold a view", "a struct that is no view can be kept anywhere, and for any time", help...)
	}
}

// declaredAs returns the declaration whose type is written at node, or 0.
func (c *checker) declaredAs(node int32) int32 {
	for _, o := range c.info.Objects {
		if o.Kind == ObjType && o.spec != 0 && c.tree.Node(o.spec).B == node {
			return o.spec
		}
	}
	return 0
}

// viewIn returns the `view struct` that a type is or is made of.
func (c *checker) viewIn(t types.Type) types.Type {
	T := &c.info.Types
	for steps := 0; steps < 64; steps++ {
		switch T.Under(t) {
		case types.KindOptional, types.KindArray, types.KindSlice:
			t = T.Elem(T.Underlying(t))
		case types.KindResult:
			value := T.Value(T.Underlying(t))
			if !T.HoldsBorrow(value) {
				value = T.Err(T.Underlying(t))
			}
			t = value
		case types.KindTuple:
			next := types.Invalid
			for i := 0; i < T.Count(t); i++ {
				if part := T.At(t, i); next == types.Invalid && T.HoldsBorrow(part) {
					next = part
				}
			}
			t = next
		default:
			return t
		}
	}
	return t
}

// viewDeclared returns the label that says where a view is declared, when a name does.
func (c *checker) viewDeclared(view types.Type) []diag.Label {
	T := &c.info.Types
	if T.Kind(view) != types.KindNamed || T.Decl(view) == 0 {
		return []diag.Label{}
	}
	return []diag.Label{{Span: c.span(c.tree.Node(T.Decl(view)).A), Text: "`" + c.typeName(view) + "` is declared here, as a `view struct`"}}
}

// ownedForm returns how the program makes a value that owns its data from a view: its method
// `Own`, by the name that the convention gives it, and the type of what that returns.
func (c *checker) ownedForm(view types.Type) (types.Type, bool) {
	T := &c.info.Types
	if view == types.Invalid || !c.typesDone {
		return types.Invalid, false
	}
	sel := T.LookupFrom(view, "Own", c.at)
	if sel.Kind != types.MethodSel {
		return types.Invalid, false
	}
	return T.OwnedForm(c.methodSig(sel))
}

// ownerWanted completes the message on a view that is given where its owned form is wanted,
// and reports whether it is such a one: a `Row` for an `OwnedRow`, which `Own` returns.
func (c *checker) ownerWanted(d *diag.Diagnostic, node int32, target types.Type) bool {
	T := &c.info.Types
	view := c.info.TypeOf[c.strip(node)]
	if !T.IsView(view) {
		return false
	}
	switch T.Under(target) {
	case types.KindOptional:
		target = T.Elem(T.Underlying(target))
	case types.KindResult:
		target = T.Value(target)
	}
	if owned, ok := c.ownedForm(view); !ok || owned != target {
		return false
	}
	d.Notes = []string{"`" + c.typeName(view) + "` is a view, whose fields refer to values that live elsewhere, and " + c.a(target) + " owns what its fields hold"}
	if c.placeWanted {
		// A value that is made there would not be the place that is lent.
		if c.asArgument {
			name := c.spare("owned", "own", "kept")
			d.Help = []string{"make " + c.a(target) + " of the view first, `" + name + " := " + c.text(node) + ".Own()`, and lend that"}
		} else {
			d.Notes = append(d.Notes, "the place of the value is lent here, and a value that the method `Own` makes of the view has no place yet")
		}
		return true
	}
	text := "to keep the data, call the method `Own`, which makes " + c.a(target) + " of the view"
	switch c.tree.Node(node).Kind {
	case syntax.NodeIdent, syntax.NodeSelector, syntax.NodeCall, syntax.NodeIndex, syntax.NodeParen:
		end := c.span(node).End
		d.Fixes = []diag.Fix{{Span: source.Span{Start: end, End: end}, Replacement: ".Own()", Text: text, Choice: true}}
	default:
		d.Help = []string{text}
	}
	return true
}

// viewRefused reports a view where no value that borrows can stand. message says what
// cannot hold it, and why follows from there; help is what can be done beside keeping a value
// that owns its data.
func (c *checker) viewRefused(at source.Span, t types.Type, message string, why string, help ...string) {
	view := c.viewIn(t)
	label := c.a(t) + " refers to values that live elsewhere"
	if view != t {
		label = c.a(t) + " may hold " + c.a(view) + ", which refers to values that live elsewhere"
	}
	d := diag.Diagnostic{
		Code:    diag.ViewKept,
		Message: message,
		Primary: diag.Label{Span: at, Text: label},
		Related: c.viewDeclared(view),
		Notes:   []string{"a view must not outlive what it borrows from, so it is held by a variable of a function, a parameter, a result or another view, by itself or in a slice, an array or an optional; " + why},
	}
	if _, _, ok := c.cursorOf(view); ok {
		d.Help = append(d.Help, "keep the Ref of the place, which `"+c.arenaName()+".RefOf` returns of a cursor: it borrows nothing, and `"+c.arenaName()+".CursorOf` makes a cursor of it again")
	} else if c.isSpanRead(view) {
		d.Help = append(d.Help, "keep the Span itself, which borrows nothing: `(*n).kids` for a field `kids` that is read through a cursor `n`")
	} else if owned, ok := c.ownedForm(view); ok {
		d.Help = append(d.Help, "to keep the data, store "+c.a(owned)+", which the method `Own` of `"+c.typeName(view)+"` returns")
	} else {
		d.Help = append(d.Help, "to keep the data, declare a struct that owns it, and give `"+c.typeName(view)+"` a method that returns one: `Own`, by convention, which copies what the view borrows with `clone`")
	}
	for _, h := range help {
		d.Help = append(d.Help, h)
	}
	c.report(d)
}

// isSpanRead reports whether a view is what a cursor reads a Span as.
func (c *checker) isSpanRead(view types.Type) bool {
	_, items := c.info.ofArena(view, "Items")
	_, links := c.info.ofArena(view, "Links")
	return items || links
}

// viewsAtTop reports the package variables that hold a view, and the methods that a view
// cannot have.
func (c *checker) viewsAtTop(last int32) {
	c.markedAtTop(last)
	if !c.anyView {
		return
	}
	T := &c.info.Types
	for obj := int32(1); obj < last; obj++ {
		o := c.info.Objects[obj]
		if o.Ident == 0 || o.Type == types.Invalid {
			continue
		}
		if o.Kind == ObjVar && o.Func == -1 && T.HoldsBorrow(o.Type) {
			c.from(o.Ident)
			c.viewRefused(c.span(o.Ident), o.Type, "the package variable `"+o.Name+"` cannot hold a view", "a package variable lives as long as the program")
		}
		if o.Kind != ObjType || T.Kind(o.Type) != types.KindNamed || !T.HoldsBorrow(o.Type) || o.Name != T.Name(o.Type) {
			continue // no type with views, or another name of one
		}
		for _, m := range T.Methods(o.Type) {
			decl := c.tree.Node(c.info.Funcs[m.Func].Decl)
			recv := c.tree.Node(decl.D)
			c.from(c.info.Funcs[m.Func].Decl)
			owns := T.IsView(o.Type) && c.viewOwns(o.Type)
			switch {
			case m.Name == types.Cleanup && !T.IsView(o.Type):
				view := c.viewIn(o.Type)
				c.report(diag.Diagnostic{
					Code:    diag.ViewDeclared,
					Message: "`" + o.Name + "` holds views, and cannot have a cleanup method",
					Primary: diag.Label{Span: c.span(decl.A), Text: "this would run where the value ends, and what its views refer to may be gone by then"},
					Related: c.viewDeclared(view),
					Notes:   []string{"a value may end after what its views borrow, since nothing reads them there; a cleanup method would, and nothing else in the program shows that it runs"},
					Help:    []string{"declare the cleanup method on the struct that owns the resource, and let the view borrow that", "or write a function for what is to be done, and call it where the views are still in use"},
				})
			case m.Name == types.Cleanup:
				d := diag.Diagnostic{
					Code:    diag.ViewDeclared,
					Message: "the view `" + o.Name + "` cannot have a cleanup method",
					Primary: diag.Label{Span: c.span(decl.A), Text: "nothing of a view is released when the view ends"},
					Related: c.viewDeclared(o.Type),
					Notes:   []string{"a view refers to what other values own, and may be copied: a cleanup method would run once for every copy, on what is still in use elsewhere"},
					Help:    []string{"declare the cleanup method on the struct that owns the resource, and let the view borrow that"},
				}
				if owns {
					d.Primary.Text = "a view has no cleanup of its own"
					d.Notes = []string{"what a view borrows is in use elsewhere, and what it owns is released with it, each field as its own type has it: there is nothing left for a cleanup method of the view"}
					d.Help = []string{"declare the cleanup method on a struct that owns the resource: a field of the view may hold such a struct, marked `sink`, and it is released when the view ends"}
				}
				c.report(d)
			case m.Mode == types.ModeSink && T.IsView(o.Type) && !owns:
				mark := source.Span{Start: c.span(recv.A).End, End: c.span(recv.B).Start}
				if recv.A == 0 {
					mark.Start = c.span(decl.D).Start
				}
				c.report(diag.Diagnostic{
					Code:    diag.ViewDeclared,
					Message: "a method of the view `" + o.Name + "` cannot take its receiver over",
					Primary: diag.Label{Span: c.span(decl.D), Text: "`sink` would give the method a value to keep"},
					Related: c.viewDeclared(o.Type),
					Notes:   []string{"a view without a field that is marked `sink` keeps nothing that a method could be given: it refers to what other values own"},
					Fixes:   []diag.Fix{{Span: mark, Replacement: pick(recv.A == 0, "", " "), Text: "take the receiver in the default mode"}},
				})
			}
		}
	}
}

// viewOwns reports whether a view has storage that is released with it: a field that is marked
// `sink`, or one that has a value of a type that is moved.
func (c *checker) viewOwns(view types.Type) bool {
	T := &c.info.Types
	for i := range T.NumFields(view) {
		if f := T.Field(view, i); !T.Lent(f) && f.Type != types.Invalid && !T.IsCopy(f.Type) {
			return true
		}
	}
	return false
}

// nameInStruct reports whether the struct type that a field is declared in has a field with a
// name.
func (c *checker) nameInStruct(field int32, name string) bool {
	for _, o := range c.info.Objects {
		if o.Kind != ObjType || o.spec == 0 {
			continue
		}
		of := c.tree.Node(c.tree.Node(o.spec).B)
		if of.Kind != syntax.NodeStructType {
			continue
		}
		mine, found := false, false
		for i := 0; i < c.tree.ListLen(of.A); i++ {
			at := c.tree.ListAt(of.A, i)
			mine = mine || at == field
			names := c.tree.Node(at).A
			for k := 0; k < c.tree.ListLen(names); k++ {
				found = found || c.tree.Name(c.tree.ListAt(names, k)) == name
			}
		}
		if mine {
			return found
		}
	}
	return false
}

// viewField checks the parts of a field of a `view struct` that its declaration can get
// wrong. It returns false for a field that is refused.
func (c *checker) viewField(field int32, t types.Type) bool {
	f := c.tree.Node(field)
	if f.Flag&syntax.FlagEmbedded != 0 {
		if c.text(f.B) == "nocopy" {
			return false // reported: it is only the type of a field
		}
		d := diag.Diagnostic{
			Code:    diag.ViewDeclared,
			Message: "a view cannot embed a type",
			Primary: diag.Label{Span: f.Span, Text: "this field has no name"},
			Notes:   []string{"an embedded field gives a struct the methods of the type, also those that change the value; a field of a view only refers to a value, and lends it for reading"},
			Help:    []string{"give the field a name, and reach what it holds through that"},
		}
		if name := bare(c.text(f.B)); name != "" && t != types.Invalid && name[0] >= 'A' && name[0] <= 'Z' && c.tree.Node(c.strip(f.B)).Kind != syntax.NodeInstance {
			if low := lowered(name); !syntax.IsKeyword(low) && !c.nameInStruct(field, low) {
				at := c.span(f.B).Start
				d.Help = []string{}
				d.Fixes = []diag.Fix{{Span: source.Span{Start: at, End: at}, Replacement: low + " ", Text: "give the field a name, and reach what it holds through that"}}
			}
		}
		c.report(d)
		return false
	}
	if t == types.NoCopy || c.info.Types.IsNoShare(t) {
		c.report(diag.Diagnostic{
			Code:    diag.ViewDeclared,
			Message: "a view has no use for a `" + c.typeName(t) + "` field",
			Primary: diag.Label{Span: f.Span, Text: "a view that owns nothing is copied, and each copy borrows the same values"},
			Notes:   []string{pick(t == types.NoCopy, "`nocopy` marks a struct whose values stand for something that exists once; a view only refers to such a value", "`"+c.typeName(t)+"` marks a struct whose values one goroutine at a time may reach; a view only refers to such a value, and is held to the same where it does")},
			Help:    []string{"put the marker in the struct that owns the value, and let the view borrow that"},
		})
		return false
	}
	return true
}

// ---- Fields that borrow

// fieldRead makes the operand of a selector that reads a field of a view, where the field
// borrows what it was given: the place that it borrows. ok is false for every other field.
func (c *checker) fieldRead(node int32, x operand, sel types.Selection) (operand, bool) {
	T := &c.info.Types
	if len(sel.Path) != 1 || !T.IsView(x.typ) || c.fieldAssigned == node {
		return operand{}, false
	}
	f := T.Field(x.typ, int(sel.Path[0]))
	if !T.Lent(f) {
		return operand{}, false
	}
	window := T.LentBits(f) && T.Under(sel.Type) == types.KindSlice
	obj := c.add(Object{Kind: ObjVar, Name: c.text(node), Type: sel.Type, Func: c.fn, Window: window, Borrow: !window, ReadOnly: true, From: node, Source: x.root, Used: true, field: node, state: resolved})
	c.info.Implicit[node] = obj
	return operand{mode: modeVar, typ: sel.Type, node: node, root: obj, window: window, ro: window, reach: reachInside}, true
}

// borrowingField returns the field of a view that a selector names, when the field borrows
// what it is given.
func (c *checker) borrowingField(node int32) (types.Field, bool) {
	T := &c.info.Types
	node = c.strip(node)
	n := c.tree.Node(node)
	if n.Kind != syntax.NodeSelector || c.info.Sel[node] == 0 {
		return types.Field{}, false
	}
	sel := c.info.Selections[c.info.Sel[node]]
	of := c.info.TypeOf[c.strip(n.A)]
	if sel.Kind != types.FieldSel || len(sel.Path) != 1 || of == types.Invalid || !T.IsView(of) {
		return types.Field{}, false
	}
	f := T.Field(of, int(sel.Path[0]))
	return f, T.Lent(f)
}

// fieldGiven checks what a field of a view that borrows is given: value stands in a literal
// or on the right side of an assignment, t is the type of the field and context names it.
//
// The value is taken as an argument for a parameter in the default mode is, with no mark, and
// stays where it is. So a variable has to hold it, or something else that does not end with
// the statement.
//
// away is set where the view is not one that a variable of the function holds: it is returned,
// or it is the caller's.
func (c *checker) fieldGiven(value int32, f types.Field, context string, away bool) bool {
	T := &c.info.Types
	t := f.Type
	the := context
	if strings.HasPrefix(context, "field ") {
		the = "the " + context
	}
	inner := c.strip(value)
	n := c.tree.Node(inner)
	if c.isBorrow(value) && c.tree.Node(c.strip(n.A)).Kind != syntax.NodeCompositeLit {
		amp, before := c.ampSpan(n.A), len(c.diags)
		c.expr(c.operandOf(value))
		if len(c.diags) > before {
			return false // without the mark there is another mistake, and the message says what to do
		}
		c.report(diag.Diagnostic{
			Code:    diag.BorrowMisplaced,
			Message: "`&` marks what may be changed, and " + the + " only reads what it is given",
			Primary: diag.Label{Span: source.Span{Start: amp.Start, End: amp.Start + 1}, Text: "the value is lent for reading"},
			Fixes:   []diag.Fix{{Span: amp, Replacement: "", Text: "remove the `&`"}},
		})
		return false
	}
	if n.Kind == syntax.NodeCompositeLit && c.tree.ListLen(n.B) == 0 && T.LentBits(f) {
		// `[]T{}` is a window of nothing, and an empty map holds nothing to refer to.
		return c.element(value, t, context)
	}
	if c.lentToCall(inner) {
		if !(c.returning != 0 && c.info.Funcs[c.fn].Waits < 0) {
			c.functionGiven(value, inner, f, the, away)
		}
		return false
	}
	inCall := c.inCall
	if inCall {
		c.oneCall = inner
	}
	if n.Kind == syntax.NodeCompositeLit && n.A == 0 {
		ok := c.element(value, t, context)
		if ok && !inCall {
			c.fieldUnheld(value, operand{mode: modeValue, typ: t, node: value}, f, the, false, away)
		}
		return ok && inCall
	}
	c.expects(value, t, context)
	x := c.expr(value)
	if x.mode == modeNoValue {
		c.noValue(value, "so "+the+" cannot borrow one")
		return false
	}
	before := x
	outer := c.placeWanted
	// A view that is kept refers to a place; one that is made for a call also to a value.
	c.lendsWindow, c.lentField, c.placeWanted = true, true, !inCall
	c.assign(&x, t, context, 0)
	c.lendsWindow, c.lentField, c.placeWanted = false, false, outer
	if x.mode == modeInvalid || before.mode == modeNone {
		return x.mode != modeInvalid
	}
	made := c.info.Conv[inner] != 0 || c.info.Conv[value] != 0
	held := before.mode == modeVar || before.window || before.place
	if before.root == 0 {
		held = held && (c.behindRaw(value) != 0 || c.rawWindow(value))
	} else {
		held = held && !c.info.Objects[before.root].rootless
	}
	if made && inCall && (c.wrapped(inner) || c.wrapped(value)) {
		// An optional or a union that is made for the call takes the value over.
		if c.given(before, &x, "wrapped into "+c.a(t)+" for "+the); x.mode == modeInvalid {
			return false
		}
	}
	if (made || !held) && !inCall {
		c.fieldUnheld(value, before, f, the, made, away)
		return false
	}
	return true
}

// lentToCall reports whether an expression names a parameter that is lent to be called: a
// function in the default mode.
func (c *checker) lentToCall(node int32) bool {
	T := &c.info.Types
	if c.tree.Node(node).Kind != syntax.NodeIdent || c.fn < 0 {
		return false
	}
	o := c.info.Objects[c.lookup(c.tree.Name(node))]
	return o.Kind == ObjVar && o.Param && !o.Loop && o.Mode == types.ModeDefault && o.Type != types.Invalid && T.Under(o.Type) == types.KindFunc && T.IsMutating(o.Type)
}

// returnsView reports whether the function that is checked returns a view, or a value that may
// hold one: what a `return` hands out may then refer to what the statement names.
func (c *checker) returnsView() bool {
	if c.fn < 0 {
		return false
	}
	for _, r := range c.info.Funcs[c.fn].Results {
		if t := c.info.Objects[r].Type; t != types.Invalid && c.info.Types.HoldsBorrow(t) {
			return true
		}
	}
	return false
}

// functionGiven reports a function parameter that a field of a view should refer to. away is
// set as it is for fieldGiven.
func (c *checker) functionGiven(value int32, name int32, f types.Field, context string, away bool) {
	obj := c.lookup(c.tree.Name(name))
	c.info.Objects[obj].Used = true
	o := c.info.Objects[obj]
	help := []string{"take the function over, with `sink`: a view can then refer to it for as long as this function runs", "or take the struct that holds the function, and let the view refer to its field"}
	if away {
		// A function that is taken over is gone when this one returns.
		help[0] = "let the view own the function: take it over, with `sink`, and mark the field `sink` as well, `" + f.Name + " sink " + c.typeName(f.Type) + "`. The view is then moved and not copied"
	}
	c.report(diag.Diagnostic{
		Code:    diag.FieldBorrows,
		Message: "`" + o.Name + "` is lent to be called, and " + context + " cannot refer to it",
		Primary: diag.Label{Span: c.span(value), Text: "a view may be used to call it while something else does"},
		Related: []diag.Label{{Span: c.span(o.Ident), Text: "`" + o.Name + "` is declared in the default mode, which lends the function for the call"}},
		Notes:   []string{"a function parameter in the default mode may be any function, also one that changes what it captured, so it is called by the one function that it is lent to"},
		Help:    help,
	})
}

// fieldUnheld reports a value that a field of a view should borrow and that no variable
// holds. made is set where the value was made of another by a conversion, as an interface
// value is.
func (c *checker) fieldUnheld(value int32, x operand, f types.Field, context string, made bool, away bool) {
	T := &c.info.Types
	text := c.text(value)
	d := diag.Diagnostic{
		Code:    diag.FieldBorrows,
		Message: "`" + text + "` is a value that no variable holds, and " + context + " only borrows one",
		Primary: diag.Label{Span: c.span(value), Text: "this is gone when the statement ends"},
		Notes:   []string{"a field of a view refers to a value where it is, and owns nothing: what it is given has to be held by a variable, or be a part of what one holds"},
	}
	if made {
		d.Message = "`" + text + "` is " + c.a(x.typ) + ", and " + context + " borrows a place that holds " + c.a(f.Type)
		d.Primary.Text = "to store this, " + c.a(f.Type) + " would be made of it here, which is gone when the statement ends"
	}
	name := c.spare(lowered(f.Name), "held", "kept")
	switch {
	case c.fn < 0:
	case away:
		// A variable of the function would be gone as well when the view is used.
		d.Notes = append(d.Notes, "a variable of this function would not hold it for long enough: the view is used after the function has returned")
		d.Help = []string{c.sinkField(f), "or refer to a value that the caller holds, which the function is lent"}
	case made:
		d.Help = []string{"declare a variable of the type before the statement, `var " + name + " " + c.typeName(f.Type) + " = " + shortened(c.tree.Text(value)) + "`, and give the view `" + name + "`"}
	default:
		d.Help = []string{"give the value a name before the statement, `" + name + " := " + shortened(c.tree.Text(value)) + "`, and give the view `" + name + "`"}
	}
	if x.mode == modeConst && T.Mentions(f.By) {
		d.Notes = append(d.Notes, "the field is declared with a type parameter, so it borrows for every type argument, also for one whose values are copied")
	}
	c.reportResult(value, d)
}

// sinkField returns the advice to let a view own what one of its fields is given.
func (c *checker) sinkField(f types.Field) string {
	return "mark the field `sink`, `" + f.Name + " sink " + c.typeName(f.Type) + "`: the view then owns what the field is given, and is moved and not copied"
}

// lowered returns a name with a small first letter, as a local variable is named.
func lowered(name string) string {
	if name != "" && name[0] >= 'A' && name[0] <= 'Z' {
		return string(name[0]+'a'-'A') + name[1:]
	}
	return name
}

// frozenField reports a write through a field of a view, which only reads what it borrows.
func (c *checker) frozenField(node int32, root int32, action string) {
	at := c.info.Objects[root].field
	n := c.tree.Node(at)
	name := c.tree.Name(n.B)
	if at == c.strip(node) && strings.HasSuffix(action, "is assigned") {
		// One of several values that a call returns, or the index of a loop. Any other
		// value was looked at with the field (assignValue).
		held := c.spare(lowered(name), "held", "kept")
		c.report(diag.Diagnostic{
			Code:    diag.FieldBorrows,
			Message: "`" + c.text(at) + "` is given a value that no variable holds, and it only borrows one",
			Primary: diag.Label{Span: c.span(node), Text: "what is assigned here is gone when the statement ends"},
			Notes:   []string{"a field of a view refers to a value where it is, and owns nothing: what it is given has to be held by a variable, or be a part of what one holds"},
			Help:    []string{"declare a variable for the value, `" + held + "`, and then let the view borrow that: `" + c.text(at) + " = " + held + "`"},
		})
		return
	}
	view := c.info.TypeOf[c.strip(n.A)]
	d := diag.Diagnostic{
		Code:    diag.ReadOnly,
		Message: action + ", but `" + c.text(at) + "` only borrows what it was given",
		Primary: diag.Label{Span: c.span(node), Text: "this would change what the view only reads"},
		Notes:   []string{"a field of a view that is not marked `sink` refers to a value that something else owns, and others may be reading it at the same time"},
		Help:    []string{"to change the value, name the variable that owns it, where no view of it is in use"},
	}
	if c.swapWith != 0 && at == c.strip(c.operandOf(node)) {
		d.Help = []string{c.fieldAssignedHelp(c.text(at))}
	}
	if decl := c.fieldDecl(view, types.Selection{}, name); decl != 0 {
		d.Related = []diag.Label{{Span: c.span(decl), Text: "`" + name + "` is declared here, and is lent for reading"}}
	}
	c.report(d)
}

// ---- What a view that is returned borrows

// viewResult returns the first result of a function that is a view or may hold one, or -1.
func (c *checker) viewResult(results []types.Type) int {
	if !c.anyView {
		return -1
	}
	for i, t := range results {
		if t != types.Invalid && c.holdsView(t) {
			return i
		}
	}
	return -1
}

// readAhead reads the declarations of what a type is made of. Whether a signature returns a
// view, and what the view could borrow from, is part of the type of the function, so it has to
// be known where the signature is read, also when the types are declared further on. What is
// being read already is left as it is: see beingRead.
func (c *checker) readAhead(t types.Type, seen map[types.Type]bool) {
	if c.typesDone || !c.anyView || t == types.Invalid || seen[t] {
		return
	}
	seen[t] = true
	// What is being read here needs nothing of what the declarations around it hold: one that
	// names them makes no circle (see aroundList).
	outer := c.listFrom
	c.listFrom = max(outer, c.depth)
	c.resolveNamed(t)
	c.listFrom = outer
	T := &c.info.Types
	switch u := T.Underlying(t); T.Kind(u) {
	case types.KindSlice, types.KindArray, types.KindOptional:
		c.readAhead(T.Elem(u), seen)
	case types.KindResult:
		c.readAhead(T.Value(u), seen)
	case types.KindTuple:
		for i := 0; i < T.Count(u); i++ {
			c.readAhead(T.At(u, i), seen)
		}
	case types.KindStruct:
		for i := 0; i < T.NumFields(u); i++ {
			c.readAhead(c.info.Types.Field(u, i).Type, seen)
		}
	}
}

// beingRead returns what a declared type is written as, where its declaration is being read:
// it names itself, as `type Row view struct { next func(b []byte) Row }` does. It returns 0
// for every type that is known.
func (c *checker) beingRead(t types.Type) int32 {
	if c.typesDone || c.info.Types.Kind(t) != types.KindNamed {
		return 0
	}
	spec := c.tree.Node(c.info.Types.Decl(t))
	if obj := c.info.Ref[spec.A]; obj == 0 || c.info.Objects[obj].state != resolving {
		return 0
	}
	return c.strip(spec.B)
}

// holdsView reports whether a value of a type may hold a view, also where the declaration of
// the view is being read.
func (c *checker) holdsView(t types.Type) bool {
	T := &c.info.Types
	for steps := 0; steps < 16; steps++ {
		if at := c.beingRead(t); at != 0 {
			n := c.tree.Node(at)
			return n.Kind == syntax.NodeStructType && n.Flag&syntax.FlagView != 0
		}
		u := T.Underlying(t)
		if k := T.Kind(u); k != types.KindSlice && k != types.KindArray && k != types.KindOptional {
			break
		}
		t = T.Elem(u)
	}
	return T.HoldsBorrow(t)
}

// clausesKnown asks once more, when every type is declared, what the views borrow that the
// signatures without a clause return. Where types name each other in a circle, a signature may
// have been read before that could be told. A program with another mistake is not asked: what
// is wrong with its types may be the reason.
func (c *checker) clausesKnown() {
	if !c.anyView || len(c.diags) > 0 {
		return
	}
	T := &c.info.Types
	for fi := range c.info.Funcs {
		f := c.info.Funcs[fi]
		if f.Extern || f.Called || f.Lit || f.Decl == 0 || f.Waits != 0 || f.Sig == types.Invalid || !c.sound(int32(fi)) {
			continue
		}
		sig := c.tree.Node(c.tree.Node(f.Decl).B)
		if sig.Kind != syntax.NodeSignature || c.hasClause(sig) {
			continue
		}
		results := []types.Type{}
		for _, r := range f.Results {
			results = append(results, c.info.Objects[r].Type)
		}
		sources, want := T.Sources(f.Sig), []types.Source{}
		if c.viewResult(results) >= 0 {
			if s := c.viewSources(f, results); len(s.could) == 1 {
				want = []types.Source{{At: s.at}}
			}
		}
		known := types.EqualSources(sources, want)
		for i, r := range results {
			known = known && (len(want) == 0 || !T.HoldsBorrow(r) || T.Lends(f.Sig, i) == 0)
		}
		if known {
			continue
		}
		c.from(f.Decl)
		c.notYet(sig.Span, "signatures that return a view and do not say what it borrows from, in types that are declared by each other,", []string{"end the signature with `from` and the name of the parameter that the view refers to"})
	}
}

// viewSources is what a view that a function returns could borrow from: could has the
// parameters, the receiver included, and at the position of the last of them in the type of
// the function, -1 for the receiver. given has those that the function takes over, copied
// those of a copy type, and called one that is a function.
type viewSources struct {
	could  []int32
	at     int
	given  []int32
	copied []int32
	called int32
	bad    bool // the type of a parameter was reported
}

// viewSources finds the parameters that a view which a function returns could borrow from.
func (c *checker) viewSources(f Func, results []types.Type) viewSources {
	T := &c.info.Types
	placesOnly := c.ofGraphOnly(results)
	s := viewSources{could: []int32{}, given: []int32{}, copied: []int32{}}
	list := []int32{}
	if f.Recv != 0 {
		list = append(list, f.Recv)
	}
	list = append(list, f.Params...)
	for i, p := range list {
		o := c.info.Objects[p]
		view, read := c.holdsView(o.Type), c.beingRead(o.Type)
		switch {
		case o.Type == types.Invalid:
			s.bad = true
			return s
		case o.Mode == types.ModeSink && !view:
			s.given = append(s.given, p)
		case T.Under(o.Type) == types.KindFunc || read != 0 && c.tree.Node(read).Kind == syntax.NodeFuncType:
			// A function that is lent is called, and nothing borrows it.
			s.called = p
		case view || read != 0 || !T.IsCopy(o.Type):
			// A type that is named by a signature in its own declaration holds a function
			// or an interface value, and is moved.
			s.could = append(s.could, p)
			s.at = i
			if f.Recv != 0 {
				s.at--
			}
		case !c.plainValue(o.Type) && !c.isPlace(o.Type) && !(placesOnly && c.namesPlace(o.Type)) && o.Name != "" && o.Name != "_":
			s.copied = append(s.copied, p)
		}
	}
	return s
}

// viewSource finds the parameter that a view which a function returns borrows from, where its
// signature has no `from` clause: the one that it could, the receiver included. It reports a
// signature that leaves it open.
func (c *checker) viewSource(fi int32, f Func, results []types.Type) ([]types.Source, bool) {
	T := &c.info.Types
	decl := c.tree.Node(f.Decl)
	at := c.viewResult(results)
	if at < 0 {
		return []types.Source{}, false
	}
	sig := c.tree.Node(decl.B)
	c.info.Funcs[fi].Waits = -1
	written := c.resultNode(fi, at)
	for i := 0; i < c.tree.ListLen(sig.B); i++ {
		if c.tree.ListLen(c.tree.Node(c.tree.ListAt(sig.B, i)).A) > 0 {
			c.notYet(sig.Span, "views in a result with a name", []string{"declare the results without names"})
			return []types.Source{}, false
		}
	}
	found := c.viewSources(f, results)
	if found.bad {
		return []types.Source{}, false
	}
	could, given, copied, called := found.could, found.given, found.copied, found.called
	if len(could) == 1 {
		c.info.Funcs[fi].Waits = 0
		return []types.Source{{At: found.at}}, true
	}
	if asked := c.clauseAsked(f); asked != 0 {
		c.info.Funcs[fi].Waits = asked
		return []types.Source{}, false
	}
	view := c.viewIn(results[at])
	if view == types.Invalid {
		view = results[at] // its declaration is being read
	}
	name := c.signed(f)
	result := c.span(written)
	d := diag.Diagnostic{
		Code:    diag.ViewSource,
		Message: "the signature of " + name + " does not say what its result borrows from",
		Primary: diag.Label{Span: result, Text: c.a(view) + " refers to values that live elsewhere"},
		Notes:   []string{"what a function returns can refer only to what its caller lends it: to its receiver, or to a parameter in the default mode or in the mode `inout`"},
	}
	switch {
	case len(could) > 1:
		end := c.span(decl.B).End
		names, plain := []string{}, []string{}
		given := c.returnsAt(decl.C, at, could, returns{params: []int32{}})
		// beside has what each result that is no view borrows from, and own is the first that the
		// caller comes to own, where there is one.
		beside, own := []string{}, types.Invalid
		for i, r := range results {
			beside = append(beside, "")
			if r == types.Invalid || T.HoldsBorrow(r) || T.IsCopy(r) {
				continue
			}
			lent := c.returnsAt(decl.C, i, could, returns{params: []int32{}})
			if lent.other || len(lent.params) == 0 {
				own = pickType(own == types.Invalid, r, own)
				continue
			}
			from := []string{}
			for _, p := range could {
				if oneOf(lent.params, p) {
					from = append(from, c.info.Objects[p].Name)
				}
			}
			beside[i] = inList(from)
		}
		windows := T.Under(results[at]) == types.KindSlice && given.cut
		for _, p := range could {
			o := c.info.Objects[p]
			if o.Name == "" || o.Name == "_" || T.IsView(o.Type) && T.IsCopy(o.Type) && !c.refersTo(o.Type) {
				continue // a view of numbers alone has nothing to refer to
			}
			called := "`" + o.Name + "`"
			if f.Abstract && p == f.Recv {
				called = "the value that it is called on"
			}
			from := o.Name
			if windows && T.HoldsBorrow(o.Type) {
				// A window of a list of views is a part of the list itself.
				from = "&" + from
			}
			names = append(names, called)
			if len(given.params) > 0 && !given.other && !oneOf(given.params, p) {
				continue // nothing of this one is returned
			}
			plain = append(plain, from)
			d.Fixes = append(d.Fixes, c.viewClause(sig, results, beside, end, from, "when it refers to "+called+", say so"))
		}
		if len(names) == 0 {
			d.Help = []string{"give the parameter that it refers to a name, and name it at the end of the signature: `from name`"}
			break
		}
		if len(names) == 1 {
			break
		}
		d.Message = "the result of " + name + " could borrow from " + choice(names)
		all := c.viewClause(sig, results, beside, end, inList(plain), "when it may refer to "+pick(len(plain) == 2, "either", "each")+", name "+pick(len(plain) == 2, "both", "them all"))
		switch {
		case len(plain) == 1:
			d.Fixes[0].Text = "it returns a part of `" + strings.TrimPrefix(plain[0], "&") + "`: say so"
		case len(given.params) > 0 && !given.other:
			all.Text = "it returns a part of each: name them"
			d.Fixes = []diag.Fix{all}
		default:
			d.Fixes = append(d.Fixes, all)
		}
		d.Notes = []string{"with one parameter that a view could refer to, the signature needs no more. With several it names what stays lent for as long as the caller uses the result"}
		if c.lendsFunc(results) {
			// No clause is accepted there, whatever it names.
			d.Fixes = []diag.Fix{}
			d.Help = []string{lentBeside}
			break
		}
		if own != types.Invalid {
			held := "`" + c.typeName(own) + "`"
			d.Notes = append(d.Notes, "behind the results, a clause would speak of the "+held+" as well, which would then be lent: a place of what the clause names, and no value that the caller owns")
		}
	case T.IsView(view) && !c.refersTo(view):
		d.Message = name + " returns " + c.a(view) + ", a view that refers to nothing"
		d.Primary.Text = "every field of `" + c.typeName(view) + "` is a value of its own"
		d.Related = c.viewDeclared(view)
		d.Notes = []string{"a `view struct` is held to what its fields borrow; a struct whose fields all own what they hold is an ordinary one"}
		text := "declare it as an ordinary struct, `type " + bare(c.typeName(view)) + " struct { ... }`"
		if c.sinkFields(view) {
			text += ", with no field marked `sink`"
		}
		d.Help = []string{text + ": it can then be returned, stored and given away as any other value"}
	case len(copied) > 0:
		// Such a parameter has to be named: most functions only read a value that is copied.
		end := c.span(decl.B).End
		o := c.info.Objects[copied[0]]
		d.Notes = []string{"a view may refer to a part of a value whose type is copied, as an array is, and the signature then says so: with no `from` clause only what is lent or is itself a view counts"}
		if o.Ident != 0 {
			d.Related = []diag.Label{{Span: c.span(o.Ident), Text: "`" + o.Name + "` holds " + c.a(o.Type) + ", which is copied"}}
		}
		for _, p := range copied {
			o := c.info.Objects[p]
			d.Fixes = append(d.Fixes, diag.Fix{Span: source.Span{Start: end, End: end}, Replacement: " from " + o.Name, Text: "when it refers to a part of `" + o.Name + "`, say so"})
		}
	case len(given) > 0 && (T.Under(c.info.Objects[given[0]].Type) != types.KindFunc):
		o := c.info.Objects[given[0]]
		d.Primary.Text = c.a(view) + " refers to values that live elsewhere, and " + pick(decl.Kind == syntax.NodeFuncType, "a function of this type is lent nothing", "nothing is lent to "+name)
		if o.Ident != 0 {
			d.Related = []diag.Label{{Span: c.span(o.Ident), Text: "`" + o.Name + "` is given to the function, and is gone when it returns"}}
		}
		d.Help = []string{"take `" + o.Name + "` in the default mode, without `sink`: the caller keeps it, and the view refers to it"}
	case called != 0 || len(given) > 0:
		if called == 0 {
			called = given[0]
		}
		o := c.info.Objects[called]
		d.Primary.Text = c.a(view) + " refers to values that live elsewhere, and nothing that it could refer to is lent to " + name
		if o.Ident != 0 {
			d.Related = []diag.Label{{Span: c.span(o.Ident), Text: pick(o.Mode == types.ModeSink, "this function is given to "+name+", and is gone when it returns", "this function is lent to "+name+" to be called, and to nothing else")}}
		}
		d.Help = []string{"take the struct that holds the function as a parameter in the default mode, and let the view refer to its field"}
	default:
		d.Primary.Text = c.a(view) + " refers to values that live elsewhere, and " + pick(decl.Kind == syntax.NodeFuncType, "a function of this type is lent nothing", "nothing is lent to "+name)
		d.Help = []string{"take what the view refers to as a parameter"}
		if graph, of, ok := c.cursorOf(view); ok {
			d.Notes = append(d.Notes, "a cursor borrows its graph, and a Ref names a place without saying in which graph")
			d.Help = []string{"take the graph as a parameter in the default mode, a `" + c.typeName(graph) + "` beside the `" + c.arenaName() + ".Ref[" + c.typeName(of) + "]`"}
		}
	}
	if owned, ok := c.ownedForm(view); ok && len(could) == 0 {
		d.Help = append(d.Help, "or return "+c.a(owned)+", which owns its data")
	}
	c.report(d)
	return []types.Source{}, false
}

// viewClause returns the fix that writes a clause with these names into a signature which returns a
// view: behind the results, or behind each one, where not all of them borrow from the same. beside
// has what the results that are no views borrow from, and nothing for one that the caller owns.
func (c *checker) viewClause(sig syntax.Node, results []types.Type, beside []string, end int, names string, text string) diag.Fix {
	T := &c.info.Types
	from, alike := []string{}, true
	for i, r := range results {
		one := pick(T.HoldsBorrow(r), names, beside[i])
		from = append(from, one)
		alike = alike && (one == names || one == "" && T.IsCopy(r))
	}
	if alike {
		return diag.Fix{Span: source.Span{Start: end, End: end}, Replacement: " from " + names, Text: text}
	}
	return c.clausesBehind(sig, from, text)
}

// returns is what the `return` statements of a function give for one of its results, as they are
// written: the parameters that they give a place of, whether one of these is a window of the
// parameter itself, and whether some statement gives anything else.
type returns struct {
	params []int32
	cut    bool
	other  bool
}

// returnsAt adds to r what the `return` statements below a node give for the result number at.
// The statements have not been checked yet, so parameters are known by their names.
func (c *checker) returnsAt(node int32, at int, params []int32, r returns) returns {
	n := c.tree.Node(node)
	if node == 0 || n.Kind == syntax.NodeFuncLit {
		return r
	}
	if n.Kind == syntax.NodeReturn {
		if at >= c.tree.ListLen(n.A) {
			r.other = true
			return r
		}
		value, whole := c.strip(c.tree.ListAt(n.A, at)), true
		for part := c.tree.Node(value); part.Kind == syntax.NodeSelector || part.Kind == syntax.NodeIndex || part.Kind == syntax.NodeSlice; part = c.tree.Node(value) {
			whole = whole && part.Kind == syntax.NodeSlice
			value = c.strip(part.A)
		}
		found := int32(0)
		for _, p := range params {
			if c.tree.Node(value).Kind == syntax.NodeIdent && c.tree.Name(value) == c.info.Objects[p].Name {
				found = p
			}
		}
		r.other = r.other || found == 0
		r.cut = r.cut || found != 0 && whole
		if found != 0 && !oneOf(r.params, found) {
			r.params = append(r.params, found)
		}
		return r
	}
	for _, child := range c.tree.Children(node) {
		r = c.returnsAt(child, at, params, r)
	}
	return r
}

// lentBeside is the way to return a function value that stays where it is beside another value.
const lentBeside = "declare one result, a `view struct` with a field for each value: a field of a function type refers to the function where it is, and a field that is marked `sink` owns what it holds"

// lendsFunc reports whether one of several results is a function value, or an optional of one,
// which no clause can speak of yet.
func (c *checker) lendsFunc(results []types.Type) bool {
	T := &c.info.Types
	for _, r := range results {
		if r != types.Invalid && T.Under(r) == types.KindOptional {
			r = T.Elem(T.Underlying(r))
		}
		if r != types.Invalid && T.Under(r) == types.KindFunc && len(results) > 1 {
			return true
		}
	}
	return false
}

// couldLend reports whether a view that a function returns could refer to what this parameter
// is lent, where no clause says which one it does.
func (c *checker) couldLend(p int32) bool {
	T := &c.info.Types
	o := c.info.Objects[p]
	return p != 0 && (T.HoldsBorrow(o.Type) || o.Mode != types.ModeSink && T.Under(o.Type) != types.KindFunc && !T.IsCopy(o.Type))
}

// sinkFields reports whether a view has a field that is marked `sink`.
func (c *checker) sinkFields(view types.Type) bool {
	T := &c.info.Types
	for i := range T.NumFields(view) {
		if T.Field(view, i).Sink {
			return true
		}
	}
	return false
}

// refersTo reports whether a view has a field that refers to a value which lives elsewhere, or
// that may hold a view which does.
func (c *checker) refersTo(view types.Type) bool {
	T := &c.info.Types
	for i := 0; i < T.NumFields(view); i++ {
		if f := T.Field(view, i); T.Lent(f) || T.HoldsBorrow(f.Type) {
			return true
		}
	}
	return false
}

// The answers of viewFits.
const (
	viewKept      = iota // the type may hold a value of the type parameter
	viewReturned         // a function of the type, or one that it is given, returns one
	viewInMethods        // the type has methods, which are written for every type
	viewFits             // the type parameter may stand for a view
)

// viewFits tells whether a type parameter of a declared type may stand for a view: the type is
// one of functions, and the type parameter stands for what such a function is given, or for
// what a function is given that it is given itself. `iter.Seq[Row]` hands out views, and
// holds none.
func (c *checker) viewFits(d genericDecl, at int, constraint types.Type) int {
	T := &c.info.Types
	if !d.isType || at >= len(d.params) || len(T.Terms(constraint)) > 0 || T.NumIMethods(constraint) > 0 || T.ConstraintFlags(constraint)&^(types.ConsReturnable|types.ConsUnshared|types.ConsOnly) != 0 {
		return viewKept
	}
	t := d.typ
	if d.alias {
		t = c.info.TypeOf[c.tree.Node(d.node).B]
	}
	if t == types.Invalid || T.Under(t) != types.KindFunc {
		return viewKept
	}
	if !d.alias && len(T.Methods(t)) > 0 {
		return viewInMethods
	}
	return c.viewFitsIn(t, d.params[at], []types.Type{})
}

// viewFitsIn does the work of viewFits for a function type that names a type parameter. seen
// has the types that are looked at.
func (c *checker) viewFitsIn(t types.Type, p types.Type, seen []types.Type) int {
	T := &c.info.Types
	names := func(t types.Type) bool {
		return t != types.Invalid && T.Subst(t, []types.Type{p}, []types.Type{types.Int}) != t
	}
	for _, s := range seen {
		if s == t {
			return viewFits
		}
	}
	seen = append(seen, t)
	if T.Kind(t) == types.KindNamed && len(seen) > 1 && len(T.Methods(t)) > 0 {
		return viewInMethods
	}
	sig := T.Underlying(t)
	if names(T.Results(sig)) {
		return viewReturned
	}
	for i := 0; i < T.Count(sig); i++ {
		part := T.At(sig, i)
		for part != p && T.Kind(part) != types.KindNamed && (T.Kind(part) == types.KindSlice || T.Kind(part) == types.KindArray || T.Kind(part) == types.KindOptional) {
			part = T.Elem(part)
		}
		switch {
		case part == p, !names(part):
		case T.Under(part) == types.KindFunc:
			if fits := c.viewFitsIn(part, p, seen); fits != viewFits {
				return fits
			}
		default:
			return viewKept
		}
	}
	return viewFits
}

// WindowOfViews reports whether a result is a slice of views, or an optional of one, which can
// be either of two things: a slice that the caller comes to own, under `from p`, and a window
// of what `p` holds or borrows, under `from &p`.
func (info *Info) WindowOfViews(result types.Type) bool {
	T := info.Types
	if result != types.Invalid && T.Under(result) == types.KindOptional {
		result = T.Elem(T.Underlying(result))
	}
	return result != types.Invalid && T.Under(result) == types.KindSlice && T.HoldsBorrow(result)
}

// ownedApart returns the name of the first field that one of two views owns and the other is
// lent, where the two have the same fields but for that, and how each of them has it.
func (c *checker) ownedApart(a types.Type, b types.Type) (string, string, string) {
	T := &c.info.Types
	if !T.IsView(a) || !T.IsView(b) || T.NumFields(T.Underlying(a)) != T.NumFields(T.Underlying(b)) {
		return "", "", ""
	}
	name, first, second := "", "", ""
	for i := range T.NumFields(T.Underlying(a)) {
		f, g := T.Field(T.Underlying(a), i), T.Field(T.Underlying(b), i)
		if f.Name != g.Name || f.Type != g.Type {
			return "", "", ""
		}
		if name == "" && T.Lent(f) != T.Lent(g) {
			name, first, second = f.Name, pick(T.Lent(f), "lent", "owned"), pick(T.Lent(g), "lent", "owned")
		}
	}
	return name, first, second
}

// lendsRows returns the change that lets a function return a window of a slice of views that
// a parameter holds: `from rows` says that the result is a slice of its own, whose views
// borrow what those of `rows` do, and `from &rows` that it is a window of `rows` itself. node
// is what is returned, and root the variable that it is a place of.
func (c *checker) lendsRows(node int32, root int32) (diag.Fix, bool) {
	if root == 0 || c.fn < 0 || c.returned == 0 || c.returned != c.strip(node) {
		return diag.Fix{}, false
	}
	for c.info.Objects[root].field != 0 && c.info.Objects[root].Source != 0 {
		// The view that is read may itself be what the caller lent.
		root = c.info.Objects[root].Source
	}
	T := &c.info.Types
	f, o := c.info.Funcs[c.fn], c.info.Objects[root]
	if o.Mode == types.ModeSink {
		// The function was given the elements: they are gone when it returns.
		return diag.Fix{}, false
	}
	if !c.info.Names(f, root) || c.info.Lends(f) || c.declOf(c.fn) == 0 || len(f.Results) != 1 || !c.info.WindowOfViews(c.info.Objects[f.Results[0]].Type) {
		return diag.Fix{}, false
	}
	text := "to lend the caller the elements where they are, say so in the signature with `&`"
	sig := c.tree.Node(c.tree.Node(c.declOf(c.fn)).B)
	clause := c.clauseOver(sig, 0)
	if clause == 0 {
		return diag.Fix{Span: source.Span{Start: sig.Span.End, End: sig.Span.End}, Replacement: " from &" + o.Name, Text: text}, true
	}
	names := []string{}
	for _, s := range c.info.Sources(f) {
		names = append(names, pick(T.HoldsBorrow(c.info.Objects[s.Obj].Type), "&", "")+c.info.SourceText(s))
	}
	if len(names) > 1 {
		return diag.Fix{Span: c.span(clause), Replacement: "from " + inList(names), Text: text}, true
	}
	at := c.span(c.tree.ListAt(c.tree.Node(clause).A, 0)).Start
	return diag.Fix{Span: source.Span{Start: at, End: at}, Replacement: "&", Text: text}, true
}

// lending returns how each result of a function with a clause borrows (see types.Clause).
func (c *checker) lending(sig syntax.Node, sources []types.Source, results []types.Type) []types.Lending {
	list := []types.Lending{}
	if !c.hasClause(sig) && len(results) > 1 {
		// Without a clause the views borrow, and every other result is the caller's own.
		return make([]types.Lending, len(results))
	}
	for i, r := range results {
		self, how := false, types.Lending(0)
		for _, s := range types.SourcesOf(sources, i) {
			self = self || s.Self
		}
		if len(types.SourcesOf(sources, i)) > 0 {
			how = c.lendingOne(r, len(results) > 1, self)
		}
		list = append(list, how)
	}
	return list
}

// lendingOne returns how a result borrows which stands among several where that is set. A view
// is a value, which holds what it borrows.
func (c *checker) lendingOne(result types.Type, several bool, self bool) types.Lending {
	T := &c.info.Types
	if result == types.Invalid || c.holdsView(result) && !(self && c.info.WindowOfViews(result)) {
		return 0
	}
	return T.LendingOf(result, several, self)
}

// withClause gives the type of a function the clause that its signature has.
func (c *checker) withClause(f *Func, clause types.Clause) {
	plain := f.Sig
	f.Sig = c.info.Types.Borrowing(plain, clause)
	// The type of a method says nothing of its receiver but this.
	some := false
	for i := range clause.Lends {
		ofReceiver := false
		for _, s := range types.SourcesOf(clause.Sources, i) {
			ofReceiver = ofReceiver || s.At < 0
		}
		if _, place := c.info.Types.PlaceAt(f.Sig, i); place && ofReceiver && c.info.LendsToWrite(*f, i) {
			clause.Lends[i], some = clause.Lends[i]|types.LendsWrites, true
		}
	}
	if some {
		f.Sig = c.info.Types.Borrowing(plain, clause)
	}
}

// LendsToWrite reports whether what a function lends its caller as result i can be written
// through: the parameters that its clause names are `inout`, and none of them is a view. What a
// view borrows is read.
func (info *Info) LendsToWrite(f Func, i int) bool {
	list := info.Sources(info.Returning(f, i))
	for _, s := range list {
		if info.Objects[s.Obj].Mode != types.ModeInout || info.Types.HoldsBorrow(info.Objects[s.Obj].Type) {
			return false
		}
	}
	return len(list) > 0
}
