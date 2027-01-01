package check

import (
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/constant"
	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

// ---- Selectors

// receiverStays reports whether the receiver of a method value that is lent is borrowed: a place
// that a variable holds, one behind a raw pointer, a window, which owns nothing, and a value of a
// move type, which cannot be copied. Of a copied value that no variable holds the method value has a
// copy, which is there for as long as it is.
func (c *checker) receiverStays(node int32, x operand, name string) bool {
	T := &c.info.Types
	t := x.typ
	if t != types.Invalid && T.Under(t) == types.KindRaw {
		own := T.LookupFrom(t, name, c.at)
		return own.Kind != types.MethodSel || len(own.Path) > 0
	}
	if x.mode != modeVar {
		return x.window
	}
	if T.Points(t) {
		t = T.Elem(T.Underlying(t))
	}
	if !T.IsCopy(t) {
		return true
	}
	_, held := c.placeRoot(node)
	return held || c.behindRaw(node) != 0
}

// selector checks `x.name`: a field or a method.
func (c *checker) selector(node int32) operand {
	T := &c.info.Types
	if c.refusedName[node] {
		return invalid() // a name of another package that was reported
	}
	was := c.readFor()
	n := c.tree.Node(node)
	name := c.tree.Name(n.B)
	called := toCall(c.usedAs(node))
	// Whether a list of type arguments follows this very selector: asked before the
	// operand is read, which may hold a list of its own, as in `xs[0].Scale[int]`.
	listed := c.listed == node
	// Whether a method that is selected here is called: where it is written, or
	// after its list of type arguments.
	lend := called || listed && c.listedCalled
	c.listed, c.listedCalled = 0, false
	useNode, useKind, onceArg := c.useNode, c.useKind, c.onceArg
	litArg, argFor, argThrough := c.litArg, c.argFor, c.argThrough
	forNode, forType, forWhat := c.forNode, c.forType, c.forWhat
	if lend {
		// What a method is called on is lent for the call where the receiver is in
		// the default mode, as an argument is for a function parameter: a function
		// value that borrows may stand there. Whether the method is such a one is
		// known once it is found, and lentToMethod takes the word back where not.
		c.expect(n.A, useLent)
		if c.selectsFor(node) {
			c.expect(n.A, useStored) // the goroutine takes it over
		}
		c.oneCall = c.strip(n.A)
	} else {
		c.selecting, c.selectedAt = c.strip(n.A), node
	}
	use := partUse{}
	if lend {
		use.method = name
	}
	x := c.readPartFor(n.A, use)
	c.selecting, c.selectedAt = 0, 0
	// What the selector itself is read for, which a call on the way to its operand has overwritten.
	c.onceArg, c.litArg, c.argFor, c.argThrough = onceArg, litArg, argFor, argThrough
	c.forNode, c.forType, c.forWhat = forNode, forType, forWhat
	if lend || c.receiverStays(n.A, x, name) || x.typ != types.Invalid && T.HoldsBorrow(x.typ) {
		// What is known of the use of a method value is so whatever was read on the way to its
		// receiver, as the call in `xs[len(xs)-1].Show`. A method value of a view is lent, also of
		// one that no variable holds: it could not own the view.
		c.useNode, c.useKind = useNode, useKind
	}
	if x.mode == modeInvalid {
		return invalid()
	}
	if x.mode == modeType && c.isEnum(x.typ) && c.memberOfType(node, n.A, name, x.typ) {
		return invalid()
	}
	if x.mode == modeType {
		c.notYet(n.Span, "method expressions", []string{"call the method on a value of the type: `x." + name + "(...)`"})
		return invalid()
	}
	if c.entryInPlace(node, x) {
		return invalid()
	}
	c.single(&x)
	c.defaultType(&x)
	if x.mode == modeInvalid {
		return invalid()
	}
	c.complete(x.typ)
	if _, _, ok := c.cursorOf(x.typ); ok && !c.inArena() && T.LookupFrom(x.typ, name, c.at).Kind != types.MethodSel {
		return c.throughCursor(node, x, was)
	}
	raw := false
	if T.Points(x.typ) {
		// Fields and methods are reached through the pointer, as in Go, and through a
		// shared value.
		x = c.pointee(x)
		x.node = n.A
		c.complete(x.typ)
	} else if T.Under(x.typ) == types.KindRaw {
		// Through a raw pointer too, which is a dereference like `*p`. A method of a
		// defined raw pointer type itself is called on the pointer.
		if own := T.LookupFrom(x.typ, name, c.at); !(own.Kind == types.MethodSel && len(own.Path) == 0) {
			x = c.rawPointee(node, n.A, x)
			if x.mode == modeInvalid {
				return invalid()
			}
			x.node = n.A
			raw = true
		}
	}
	sel := c.through(T.LookupFrom(x.typ, name, c.at), x.typ)
	if sel.Kind == types.NotFound {
		// Nothing that this package can name. What the spelling selects among the
		// names of other packages is reported below as not exported.
		if far := T.Lookup(x.typ, name); far.Kind != types.Ambiguous {
			sel = far
		}
	}
	if c.wraps(x.typ) && !(sel.Kind == types.MethodSel && len(sel.Path) == 0) {
		// A named optional or result type may have methods of its own, and those are
		// called on the value as it is. Everything else is read from what it holds.
		c.mayBeAbsent(x, "`"+c.text(node)+"` reads from `"+c.absentText(x, c.text(n.A), false)+"`, which "+c.lost(x.typ), true)
		return invalid()
	}
	switch {
	case sel.Kind == types.MethodSel && name == types.Cleanup && c.hidden(name, sel.Pkg):
		// Nothing calls a cleanup method, in its own package or outside it.
		c.cleanupUsed(node, x, sel)
		return invalid()
	case sel.Kind == types.FieldSel && c.hidden(name, sel.Pkg):
		what := "field"
		if c.embeddedAt(x.typ, sel.Path) {
			what = "embedded field"
		}
		c.hiddenMember(n.B, name, x.typ, sel.Pkg, what, c.fieldDecl(x.typ, sel, name))
		return invalid()
	case (sel.Kind == types.MethodSel || sel.Kind == types.InterfaceSel || sel.Kind == types.SinkNotPromoted) && c.hidden(name, sel.Pkg):
		decl := int32(0)
		switch {
		case sel.Kind == types.InterfaceSel:
			decl = c.info.Funcs[sel.Asked.Func].Decl
		default:
			decl = c.tree.Node(c.info.Funcs[sel.Method.Func].Decl).A
		}
		c.hiddenMember(n.B, name, x.typ, sel.Pkg, "method", decl)
		return invalid()
	}
	if raw {
		switch sel.Kind {
		case types.FieldSel:
			c.crossing(node, n.A, crossField)
		case types.MethodSel, types.InterfaceSel:
			c.crossing(node, n.A, crossMethod)
		}
	}
	if sel.Kind == types.InterfaceSel && sel.Promoted() {
		n.A = c.namedField(n.A, n.B, x, sel.Path)
		return c.rewritten(node, n, was)
	}
	if c.selectsFor(node) {
		c.going.recv, c.going.sel = x, sel
	}
	switch sel.Kind {
	case types.FieldSel:
		c.info.TypeOf[n.B] = sel.Type
		return c.fieldOf(node, x, sel)
	case types.MethodSel:
		if name == types.Cleanup {
			c.cleanupUsed(node, x, sel)
			return invalid()
		}
		if sel.Method.Mode == types.ModeInout {
			c.letGo(n.A, &x)
		}
		if lend && !c.lentToMethod(n.A, &x, sel.Method.Mode, sel.Method.Whole, sel.Method.Func) {
			return invalid()
		}
		declared := c.info.Funcs[sel.Method.Func]
		c.resolve(declared.Object)
		c.use(declared.Object)
		if declared.Starts && c.on.WASI {
			c.cannotStart(c.span(n.B), "`"+name+"` starts a goroutine", "call the function itself")
			return invalid()
		}
		if sel.Method.Generic {
			// A method of a type with type parameters: the instance of the method
			// for the type arguments of the type it was found on.
			if c.info.Funcs[sel.Method.Func].Sig == types.Invalid || !c.sound(sel.Method.Func) {
				// What is wrong with the signature was said at the declaration.
				return invalid()
			}
			if sel.Method.Own > 0 {
				// A method with type parameters of its own. Those of its type are
				// said by the value; the rest by a list, or by the arguments of
				// the call.
				with := listed
				if !called && !with {
					c.methodNeedsTypeArgs(node, sel)
					return invalid()
				}
				c.partial[node] = []types.Type{}
				if !sel.Method.One {
					c.partial[node] = types.CopyOf(T.TypeArgs(sel.Recv))
				}
				c.info.Selections = append(c.info.Selections, sel)
				c.info.Sel[node] = int32(len(c.info.Selections) - 1)
				if with {
					c.heldRecv, c.heldSel = x, sel
				} else if !c.receiver(node, x, sel) {
					return invalid()
				}
				return operand{mode: modeMethod, typ: c.info.Objects[declared.Object].Type, obj: declared.Object}
			}
			inst := c.methodFunc(sel, node)
			sel.Method.Func = inst
			c.info.Inst[node] = inst + 1
			if !c.info.Funcs[inst].Open {
				c.use(c.info.Funcs[inst].Object)
			}
		}
		c.info.Selections = append(c.info.Selections, sel)
		c.info.Sel[node] = int32(len(c.info.Selections) - 1)
		f := c.info.Funcs[sel.Method.Func]
		if !called {
			// `x.M` as a value: a function that holds x.
			if sel.Method.Mode == types.ModeInout && !c.receiver(node, x, sel) {
				return invalid()
			}
			return c.methodValue(node, x, sel.Method.Mode, c.info.Funcs[sel.Method.Func].Sig, sel.Method.Func)
		}
		if !c.receiver(node, x, sel) {
			return invalid()
		}
		return operand{mode: modeMethod, typ: c.info.Objects[f.Object].Type, obj: f.Object}
	case types.InterfaceSel:
		// A method that the interface asks for. On a union the call goes to the method
		// of the member the value holds, so the call depends on each of them.
		c.info.Selections = append(c.info.Selections, sel)
		c.info.Sel[node] = int32(len(c.info.Selections) - 1)
		if T.NumMembers(x.typ) > 0 {
			// The method of a member that is an instance of a type with type
			// parameters is an instance too, and this call is what asks for it.
			c.stores(x.typ)
		}
		for i := 0; i < T.NumMembers(x.typ); i++ {
			if own := T.LookupFrom(T.Member(x.typ, i), name, sel.Pkg); own.Promoted() {
				c.throughPromoted(c.depends, own, false)
			} else if own.Kind == types.MethodSel {
				f := c.info.Funcs[own.Method.Func]
				c.resolve(f.Object)
				c.use(f.Object)
			}
		}
		if T.IsDynamic(x.typ) && c.depends != 0 {
			// Which methods the call may reach is known when the whole file is checked.
			c.dynamicCalls = append(c.dynamicCalls, dynamicCall{from: c.depends, iface: x.typ, name: name, pkg: sel.Pkg})
		}
		if T.Mentions(x.typ) && c.depends != 0 {
			c.paramCalls = append(c.paramCalls, dynamicCall{from: c.depends, iface: x.typ, name: name, pkg: sel.Pkg})
		}
		if sel.Asked.Mode == types.ModeInout {
			c.letGo(n.A, &x)
		}
		if lend && !c.lentToMethod(n.A, &x, sel.Asked.Mode, sel.Asked.Whole, sel.Asked.Func) {
			return invalid()
		}
		// A method that the interface lists as `inout` changes what the value holds:
		// the value has to be one the function may change.
		// A method value of one that is listed as `sink` looks at that itself.
		if (sel.Asked.Mode == types.ModeInout || sel.Asked.Mode == types.ModeSink && called) && !c.receiver(node, x, sel) {
			return invalid()
		}
		if !called {
			return c.methodValue(node, x, sel.Asked.Mode, sel.Asked.Sig, sel.Asked.Func)
		}
		return operand{mode: modeMethod, typ: sel.Asked.Sig, obj: c.info.Funcs[sel.Asked.Func].Object}
	case types.Ambiguous:
		c.ambiguousName(node, x.typ, name)
	case types.SinkNotPromoted:
		// Spell out the path to the field that has the method.
		path := c.wayTo(x.typ, sel)
		related := c.listsPromoted(sel, types.IMethod{})
		if !sel.Promoted() {
			related = []diag.Label{{Span: c.span(c.tree.Node(c.tree.Node(c.info.Funcs[sel.Method.Func].Decl).D).B), Text: "`" + name + "` takes its receiver by `sink`"}}
		}
		d := diag.Diagnostic{
			Code:    diag.SinkNotPromoted,
			Message: "`" + name + "` consumes its receiver, so it cannot be called through `" + c.text(n.A) + "`",
			Primary: diag.Label{Span: c.span(n.B), Text: "`" + name + "` is a method of the embedded field `" + path + "`"},
			Related: related,
			Notes:   []string{"a method with a `sink` receiver takes ownership of the value it is called on; called through the outer value it would take a field out of it with nothing at the call to show it, so such a method is not promoted"},
			Help:    c.staysOnWay(x.typ, sel),
		}
		switch {
		case len(d.Help) > 0:
		case c.sharedOn(n.A) != 0 || c.info.Types.IsShared(c.info.TypeOf[c.strip(n.A)]):
			d.Help = []string{"the other owners of a shared value read the same field, so no owner gives it away"}
		default:
			d.Fixes = []diag.Fix{{Span: c.span(n.B), Replacement: path + "." + name, Text: "name the field that is consumed"}}
		}
		c.report(d)
	default:
		c.noSuchName(node, x.typ, name, "")
	}
	return invalid()
}

// fieldOf checks a selector that selects a field of the value x in front of its dot.
func (c *checker) fieldOf(node int32, x operand, sel types.Selection) operand {
	T := &c.info.Types
	c.info.Selections = append(c.info.Selections, sel)
	c.info.Sel[node] = int32(len(c.info.Selections) - 1)
	if sel.Type == types.Invalid {
		return invalid()
	}
	if y, ok := c.fieldRead(node, x, sel); ok {
		return y
	}
	if x.mode == modeVar {
		y := operand{mode: modeVar, typ: sel.Type, root: x.root}
		if x.reach == reachWhole || x.reach == reachField {
			y.reach = reachField
		}
		return y
	}
	if x.place {
		// A field of a value that a conversion shows under another type: it is
		// still a part of the place the value lives in.
		y := operand{mode: modeValue, typ: sel.Type, place: true, root: x.root}
		if x.reach == reachWhole || x.reach == reachField {
			y.reach = reachField
		}
		return y
	}
	// A field of a value that no variable holds can be taken out of it, unless the
	// value is cleaned up as a whole: then the field stays in it, as in a variable.
	// A conversion only shows the value under another type, so what counts is also
	// the type that the value was made with.
	stays := false
	if !T.IsCopy(sel.Type) {
		_, made := c.cleanedAsMade(c.tree.Node(node).A)
		stays = made != types.Invalid || c.staysTogether(x.typ, sel)
	}
	return operand{mode: modeValue, typ: sel.Type, place: stays}
}

// namedField writes the selectors that a program leaves out where it reaches a method through an interface
// that a struct embeds: `c.Conn` in `c.Read(p)`, which is `c.Conn.Read(p)`. So the call lends, changes and
// keeps the field and nothing else of the struct, by the rules for a field that is named, and nothing
// that follows has to know of such a call. on is the value in front of the dot, which is x, and name is
// what stands behind it. The field need not be one that the package could name.
func (c *checker) namedField(on int32, name int32, x operand, path []int32) int32 {
	T := &c.info.Types
	text, start := c.text(on), c.span(name).Start
	for _, step := range path {
		f := T.Field(x.typ, int(step))
		text += "." + f.Name
		ident := c.addNode(syntax.Node{Kind: syntax.NodeIdent, Span: source.Span{Start: start, End: start}, Name: c.tree.Names.Intern(f.Name)})
		made := c.addNode(syntax.Node{Kind: syntax.NodeSelector, Span: c.span(on), A: on, B: ident})
		c.spelled[made] = text
		x = c.fieldOf(made, x, types.Selection{Kind: types.FieldSel, Path: []int32{step}, Type: f.Type, Pkg: f.Pkg})
		x.node = made
		c.info.TypeOf[ident], c.info.TypeOf[made] = f.Type, f.Type
		on = made
	}
	return c.already(on, x)
}

// unnamedField reports whether node is a field that the program does not name, which namedField has written.
func (c *checker) unnamedField(node int32) bool {
	n := c.tree.Node(node)
	return n.Kind == syntax.NodeSelector && c.span(n.B).Start == c.span(n.B).End
}

// beforeUnnamed is the part of node that the program names: node itself, or what stands in front of the fields
// that namedField has written there.
func (c *checker) beforeUnnamed(node int32) int32 {
	for c.unnamedField(node) {
		node = c.tree.Node(node).A
	}
	return node
}

// staysOnWay says why the field that a type has the method of a selection from is not given away here: another
// package alone can name it, or it stays in its struct. It says nothing where naming the field is enough.
func (c *checker) staysOnWay(t types.Type, sel types.Selection) []string {
	T := &c.info.Types
	if who := c.hiddenOnWay(t, sel); len(who) > 0 {
		return who
	}
	for _, step := range sel.Path {
		f := T.Field(T.Underlying(t), int(step))
		if T.HasCleanup(t) {
			return []string{"`" + c.typeName(t) + "` has a cleanup method, which must find every field in place, so the field `" + f.Name + "` is not given away; a field of an optional type can be emptied with `take`, and the cleanup method then finds `none` in it"}
		}
		t = f.Type
	}
	return []string{}
}

// hiddenOnWay says who can name the field that a type has the method of a selection from, where this package
// cannot, and nothing otherwise.
func (c *checker) hiddenOnWay(t types.Type, sel types.Selection) []string {
	T := &c.info.Types
	for _, step := range sel.Path {
		f := T.Field(T.Underlying(t), int(step))
		if c.hidden(f.Name, f.Pkg) {
			return []string{"only package `" + c.info.Packages[f.Pkg].Name + "` can name the field `" + f.Name + "` of `" + c.typeName(t) + "`, so a `" + sel.Method.Name + "` that gives it away has to be declared there"}
		}
		t = f.Type
	}
	return []string{}
}

// unnamedHidden reports whether this package cannot name the field that namedField has written at node, or one on the
// way to it.
func (c *checker) unnamedHidden(node int32) bool {
	for ; c.unnamedField(node); node = c.tree.Node(node).A {
		if at := c.info.Sel[node]; c.hidden(c.tree.Name(c.tree.Node(node).B), c.info.Selections[at].Pkg) {
			return true
		}
	}
	return false
}

// choice joins alternatives: "a or b", "a, b or c".
func choice(items []string) string {
	text := ""
	for i, item := range items {
		switch {
		case i == 0:
		case i == len(items)-1:
			text += " or "
		default:
			text += ", "
		}
		text += item
	}
	return text
}

// embeddedAt reports whether the field at the end of a path through a type is an
// embedded one.
func (c *checker) embeddedAt(t types.Type, path []int32) bool {
	T := &c.info.Types
	for i, at := range path {
		if T.Points(t) {
			t = T.Elem(T.Underlying(t))
		}
		if T.Under(t) != types.KindStruct || int(at) >= T.NumFields(t) {
			return false
		}
		f := T.Field(t, int(at))
		if i == len(path)-1 {
			return f.Embedded
		}
		t = f.Type
	}
	return false
}

// isRefused reports whether t is a declared type, or an instance of one, whose declaration
// was refused. The values of such a type, which its methods still have, are made of nothing.
func (c *checker) isRefused(t types.Type) bool {
	T := &c.info.Types
	if T.Kind(t) != types.KindNamed || T.Decl(t) == 0 {
		return false
	}
	obj := c.info.Ref[c.tree.Node(T.Decl(t)).A]
	return obj != 0 && c.info.Objects[obj].Type == types.Invalid
}

// ambiguousName reports a selector whose name several embedded fields of a type have, and names
// the fields that lead to it.
func (c *checker) ambiguousName(node int32, t types.Type, name string) {
	T := &c.info.Types
	ways := []string{}
	for i := 0; i < T.NumFields(t); i++ {
		if f := T.Field(t, i); f.Embedded && T.LookupFrom(f.Type, name, c.at).Kind != types.NotFound {
			ways = append(ways, "`"+c.text(c.tree.Node(node).A)+"."+f.Name+"."+name+"`")
		}
	}
	d := diag.Diagnostic{
		Code:    diag.AmbiguousSelector,
		Message: "`" + c.text(node) + "` is ambiguous: more than one embedded field of `" + c.typeName(t) + "` has `" + name + "`",
		Primary: diag.Label{Span: c.span(c.tree.Node(node).B), Text: "which `" + name + "` is meant?"},
		Notes:   []string{"a name is promoted from an embedded field only when no other embedded field at the same depth has it"},
	}
	if len(ways) > 1 {
		d.Help = []string{"name the embedded field: " + choice(ways)}
	}
	c.report(d)
}

// noSuchName reports a selector, or a key of a struct literal, that names nothing in
// its type. literal is the text of the literal's type, or empty for a selector.
func (c *checker) noSuchName(node int32, t types.Type, name string, literal string) {
	T := &c.info.Types
	at := node
	if literal == "" {
		at = c.tree.Node(node).B
		if c.leftMethods[name] {
			// A method with type parameters: reported where it is declared.
			return
		}
		if T.EmbedsGivenUp(t) || c.isRefused(t) {
			// The name may be one of the embedded type, which was reported where it is
			// declared, or one that the type has once its own declaration is corrected.
			return
		}
	}
	if literal == "" && T.IsParam(t) {
		c.noSuchNameInParam(node, t, name)
		return
	}
	if on := c.info.TypeOf[c.strip(c.tree.Node(node).A)]; literal == "" && T.Points(on) && T.IsView(T.Elem(T.Underlying(on))) {
		// A pointer to a view: that there is none was reported where its type is written.
		return
	}
	of := c.tree.Node(node).A
	if literal != "" {
		of = 0
	}
	if literal == "" && c.hiddenOfCursor(node, name) || c.fieldOfHeader(at, t, name, of) {
		return
	}
	candidates := T.Names(t, c.at)
	what := "field or method"
	if literal != "" {
		what = "field"
		candidates = []string{}
		for i := 0; i < T.NumFields(t); i++ {
			if f := T.Field(t, i); !c.hidden(f.Name, f.Pkg) {
				candidates = append(candidates, f.Name)
			}
		}
	}
	d := diag.Diagnostic{
		Code:    diag.NoFieldOrMethod,
		Message: "`" + c.typeName(t) + "` has no " + what + " `" + name + "`",
		Primary: diag.Label{Span: c.span(at), Text: "nothing in `" + c.typeName(t) + "` has this name"},
	}
	if T.Kind(t) == types.KindNamed && T.Decl(t) != 0 {
		spec := c.tree.Node(T.Decl(t))
		d.Related = []diag.Label{{Span: c.span(spec.A), Text: "`" + c.typeName(t) + "` is declared here"}}
	}
	switch similar, found := closest(name, candidates); {
	case literal == "" && c.sharedField(&d, t, name), literal != "" && c.sharedKey(&d, t, name):
		// `shared Thing` in the struct, which reads as an embedded shared value.
	case T.IsCell(t) && literal == "":
		// What the cell holds may have the name: the cell does not show it.
		d.Code = diag.CellUse
		d.Primary.Text = "a cell does not show what it holds"
		d.Notes, d.Help = c.cellIs(c.tree.Node(node).A)
	case literal == "" && c.methodOfCursor(&d, node, t, name):
		// `(*n).Text()` or `n.Txt()`, where a cursor has a method `Text`.
	case literal == "" && c.notOfCursor(&d, node, name):
		// `n.Ref()`, which a function of package `arena` does.
	case literal == "" && c.notOfSync(&d, c.tree.Node(node).A, t, name):
		// `mu.Unlock()`, or `mu.hits` for what the lock holds.
	case literal == "" && c.packedField(&d, c.tree.Node(node).A, at, t, name):
		// `h.at.x`, where `at` is a struct that C has at any address.
	case literal == "" && c.calledOtherwise(&d, at, t, name, c.tree.Node(node).A):
		// `nodes.Add(n)` on an `arena.Log`, where `At` is the closest name.
	case found && literal == "" && T.LookupFrom(t, similar, c.at).Kind == types.MethodSel && !c.called(c.span(at)):
		// `r.index` for a method `Index`: what is read is what the method returns. A method
		// gives no place to assign to, and one that takes arguments is only named.
		sig := c.methodSig(T.LookupFrom(t, similar, c.at))
		if c.getsValue(c.span(at)) || sig == types.Invalid || T.Count(sig) > 0 {
			d.Help = []string{"a method with a similar name exists, `" + similar + "`, and a method is called: `" + c.text(c.tree.Node(node).A) + "." + similar + pick(sig != types.Invalid && T.Count(sig) > 0, "(...)`", "()`")}
			break
		}
		d.Fixes = []diag.Fix{{Span: c.span(at), Replacement: similar + "()", Text: "a method with a similar name exists", Choice: true}}
	case found:
		d.Fixes = []diag.Fix{{Span: c.span(at), Replacement: similar, Text: "a " + what + " with a similar name exists", Choice: true}}
	case T.IsUnion(t) && literal == "":
		d.Primary.Text = "a union has no fields of its own"
		d.Notes = []string{c.a(t) + " holds exactly one of: " + c.members(t)}
		d.Help = []string{"find out which member it holds, with `switch v := " + c.text(c.tree.Node(node).A) + ".(type) { ... }` or a type assertion, and read `" + name + "` from that"}
		// A method that every member has can be called on the union once it lists it.
		shared, sig := true, types.Invalid
		for i := 0; i < T.NumMembers(t); i++ {
			own := T.LookupFrom(T.Member(t, i), name, c.at)
			if own.Kind != types.MethodSel || own.Method.Mode != types.ModeDefault {
				shared = false
				break
			}
			have := c.methodSig(own)
			if i > 0 && have != sig {
				shared = false
				break
			}
			sig = have
		}
		if shared && sig != types.Invalid {
			d.Message = "`" + c.typeName(t) + "` does not list a method `" + name + "`"
			d.Primary.Text = "every member has this method, but the union does not ask for it"
			d.Help = []string{"add `" + name + strings.TrimPrefix(c.typeName(sig), "func") + "` to the declaration of `" + c.typeName(t) + "`; the call then goes to the method of the member the value holds"}
		}
	case T.IsDynamic(t) && literal == "":
		d.Primary.Text = "the interface does not ask for a method of this name"
		if len(candidates) == 0 {
			d.Notes = []string{"`" + c.typeName(t) + "` asks for no methods, so nothing can be called on it"}
		}
		d.Help = []string{"find out which type it holds, with `switch v := " + c.text(c.tree.Node(node).A) + ".(type) { ... }` or a type assertion, and use that"}
	case literal == "" && c.doubled(c.tree.Node(node).A):
		// A pointer to a shared value, say: one step is done by itself, and not two.
		over := c.tree.Node(node).A
		t := c.info.TypeOf[c.strip(over)]
		d.Notes = []string{"fields and methods are reached through one pointer or one shared value by themselves, and `" + c.text(over) + "` leads to " + c.a(T.Elem(T.Underlying(t))) + ", which is another"}
		if T.LookupFrom(T.Elem(T.Underlying(T.Elem(T.Underlying(t)))), name, c.at).Kind != types.NotFound {
			d.Fixes = []diag.Fix{{Span: c.span(over), Replacement: "(*" + c.enclose(over) + ")", Text: "take the first step with `*`"}}
		}
	case c.opaque(t) != "":
		d.Primary.Text = "only C knows what is in it"
		d.Notes = []string{c.opaque(t)}
		d.Help = []string{"call a function of the library that returns what you need of it"}
	case len(candidates) == 0:
		d.Notes = []string{"`" + c.typeName(t) + "` has no fields and no methods"}
		if literal == "" {
			c.stillToCome(&d, c.tree.Node(node).A, t, func(elem types.Type) bool { return T.LookupFrom(elem, name, c.at).Kind != types.NotFound })
		}
	case T.Under(t) == types.KindStruct && T.NumFields(t) > 0 && T.NumFields(t) <= 8:
		// The fields this package can name; the others are not its to know.
		fields := []string{}
		for i := 0; i < T.NumFields(t); i++ {
			if f := T.Field(t, i); !c.hidden(f.Name, f.Pkg) {
				fields = append(fields, "`"+f.Name+"`")
			}
		}
		switch all := len(fields) == T.NumFields(t); {
		case len(fields) == 0:
			d.Notes = []string{"none of its fields is exported"}
		case len(fields) == 1 && all:
			d.Notes = []string{"its only field is " + fields[0]}
		case len(fields) == 1:
			d.Notes = []string{"its only exported field is " + fields[0]}
		case all:
			d.Notes = []string{"its fields are " + list(fields)}
		default:
			d.Notes = []string{"its exported fields are " + list(fields)}
		}
	}
	if help := c.asFunction(name, t, c.tree.Node(node).A); literal == "" && help != "" {
		d.Help = append(d.Help, help)
	}
	c.report(d)
}

// asFunction returns the help for a predeclared function that is written as a method of a
// slice, as other languages have it: `s.pop()`, `s.len()` and `s.append(v)`. It is empty
// for every other name, for a value of another type, and where the program has a function
// of its own under the name.
func (c *checker) asFunction(name string, t types.Type, value int32) string {
	if c.info.Types.Under(t) != types.KindSlice {
		return ""
	}
	if obj := c.lookup(name); obj == 0 || c.info.Objects[obj].Kind != ObjBuiltin {
		return ""
	}
	text := c.text(value)
	switch name {
	case builtinNames[BuiltinPop]:
		return "`pop` is a function: `pop(&" + text + ")` takes the last element out, and yields `none` when the slice is empty"
	case builtinNames[BuiltinLen]:
		return "`len` is a function: `len(" + text + ")`"
	case builtinNames[BuiltinAppend]:
		return "`append` is a function, and its result is assigned: `" + text + " = append(" + text + ", ...)`"
	}
	return ""
}

// noSuchNameInParam reports a selector on a value of a type parameter that names no
// method its constraint lists: a field of the types it stands for, a method that they
// have and the constraint does not list, or nothing at all.
func (c *checker) noSuchNameInParam(node int32, t types.Type, name string) {
	T := &c.info.Types
	n := c.tree.Node(node)
	p := c.typeName(t)
	cons := T.ParamConstraint(t)
	d := diag.Diagnostic{
		Code:    diag.NoFieldOrMethod,
		Message: "`" + p + "` has no method `" + name + "`",
		Primary: diag.Label{Span: c.span(n.B), Text: "the constraint of `" + p + "` lists no method of this name"},
		Notes:   []string{"a method is called on a value of a type parameter only when the constraint lists it: the function is checked once, for every type `" + p + "` may stand for"},
	}
	listed := []string{}
	if cons != types.Invalid {
		listed = T.Names(cons, c.at)
	}
	set, known := T.StandsFor(t)
	field, method, sig := known, known, types.Invalid
	for i, each := range set {
		own := T.LookupFrom(each, name, c.at)
		if own.Kind != types.FieldSel {
			field = false
		}
		if own.Kind != types.MethodSel {
			method = false
			continue
		}
		have := c.methodSig(own)
		if i > 0 && have != sig {
			sig = types.Invalid
		} else if i == 0 {
			sig = have
		}
	}
	// A selector that is not called names a field: no method value is taken through a
	// type parameter either.
	called := false
	if src, end := c.tree.File.Text, c.span(node).End; end <= len(src) {
		called = strings.HasPrefix(strings.TrimLeft(src[end:], " \t"), "(")
	}
	switch similar, found := closest(name, listed); {
	case field:
		d.Message = "`" + c.text(node) + "` reads a field through the type parameter `" + p + "`"
		d.Primary.Text = "a field is never reached through a type parameter"
		d.Notes = []string{"a constraint lists types and methods, and no fields: the types `" + p + "` stands for today have a field `" + name + "`, and nothing holds a later one to it (as in Go)"}
		d.Help = []string{"list a method in the constraint that returns the field, and call that; or take the struct type itself as the parameter, where the function needs no other"}
	case !called && !method && !found:
		d.Message = "`" + c.text(node) + "` reads a field through the type parameter `" + p + "`"
		d.Primary.Text = "a field is never reached through a type parameter"
		d.Notes = []string{"a constraint lists types and methods, and no fields: `" + p + "` stands for every type its constraint admits, and the function is checked once, for all of them"}
		d.Help = []string{"list a method in the constraint that returns the field, and call that; or take the struct type itself as the parameter, where the function needs no other"}
	case found:
		d.Fixes = []diag.Fix{{Span: c.span(n.B), Replacement: similar, Text: "the constraint lists a method with a similar name", Choice: true}}
	case method && sig != types.Invalid:
		d.Message = "the constraint of `" + p + "` does not list a method `" + name + "`"
		d.Primary.Text = "every type `" + p + "` stands for has this method, but the constraint does not ask for it"
		d.Help = []string{"add `" + name + strings.TrimPrefix(c.typeName(sig), "func") + "` to the constraint of `" + p + "`"}
	case !known && len(listed) == 0:
		d.Help = []string{"give `" + p + "` a constraint that lists the method: an interface with `" + name + "` in it, alone or beside what constrains `" + p + "` now"}
		if in := c.inPlace(t); in != "" {
			d.Help = []string{"give `" + p + "` a constraint that lists the method, an interface with `" + name + "` in it," + in}
		}
	default:
		d.Help = []string{"add `" + name + "` to the methods the constraint of `" + p + "` lists; every type given for `" + p + "` then has to have it"}
	}
	if label, ok := c.declaredParam(t); ok {
		d.Related = append(d.Related, label)
	}
	c.report(d)
}

// receiver checks that a method may be called on an operand: a method that changes or
// consumes its receiver needs one that the function may change.
func (c *checker) receiver(node int32, x operand, sel types.Selection) bool {
	n := c.tree.Node(node)
	name := c.tree.Name(n.B)
	asked := sel.Kind == types.InterfaceSel
	if asked {
		// A method of an interface: what the interface grants it is its mode.
		sel.Method.Mode, sel.Method.Func, sel.Method.Whole = sel.Asked.Mode, sel.Asked.Func, sel.Asked.Whole
	}
	if sel.Method.Mode == types.ModeDefault {
		return true
	}
	does := "changes"
	if sel.Method.Mode == types.ModeSink {
		does = "consumes"
	}
	mode := "inout"
	if sel.Method.Mode == types.ModeSink {
		mode = "sink"
	}
	if sel.Method.Whole {
		mode = "inout var"
	}
	does += " its receiver"
	lends := !asked && c.info.Lends(c.info.Funcs[sel.Method.Func])
	if lends {
		does = "lends a place of its receiver to write to"
	}
	declared := diag.Label{}
	if asked && sel.Recv != types.Invalid {
		declared = diag.Label{Span: c.span(c.info.Funcs[sel.Method.Func].Decl), Text: "the constraint of `" + c.typeName(sel.Recv) + "` lists `" + name + "` as `" + mode + "`"}
	} else if asked {
		declared = diag.Label{Span: c.span(c.info.Funcs[sel.Method.Func].Decl), Text: "the interface lists `" + name + "` as `" + mode + "`: it may " + pick(sel.Method.Mode == types.ModeSink, "take the value over", "change the value")}
	} else {
		recv := c.tree.Node(c.tree.Node(c.info.Funcs[sel.Method.Func].Decl).D)
		declared = diag.Label{Span: c.span(recv.B), Text: "`" + name + "` takes its receiver by `" + mode + "`"}
	}
	if x.lent != 0 {
		// A slice the caller lent, under another type: as read only as the parameter.
		x.root = x.lent
	}
	if conv := c.widened(n.A); conv != 0 && sel.Method.Mode == types.ModeInout {
		// The method could store a function that grows its parameter in a place whose
		// own type lets a window be lent.
		c.notWider(conv, "`"+name+"` "+does+", and `"+c.text(n.A)+"` would lend", c.span(n.A), "there it", "call `"+name+"` on that", []diag.Label{declared})
		return false
	}
	if sel.Method.Mode == types.ModeInout && c.onlyRead(n.A, "`"+name+"` "+does+", and `"+c.text(n.A)+"`") {
		return false
	}
	if conv := c.copiedUnder(n.A); conv != 0 && sel.Method.Mode == types.ModeInout && !c.leadsOn(c.info.TypeOf[c.strip(n.A)]) {
		// The method would change a copy that the conversion made (ruling of
		// 2026-12-13), as `&float64(c)` would lend one.
		c.copyReceived(n.A, conv, name, declared)
		return false
	}
	if sel.Method.Mode == types.ModeInout && c.lendsUnderOther(n.A, n.A, "`"+name+"` "+does+", and `"+c.text(n.A)+"` would lend", x) {
		return false
	}
	switch {
	case x.mode == modeConst:
		c.report(diag.Diagnostic{
			Code:    diag.NotAssignable,
			Message: "`" + name + "` " + does + ", and `" + c.text(n.A) + "` is a constant",
			Primary: diag.Label{Span: c.span(n.A), Text: "a constant cannot be changed"},
			Related: []diag.Label{declared},
			Help:    []string{"copy the constant into a variable and call `" + name + "` on that"},
		})
		return false
	case x.root != 0 && c.readOnly(x.root):
		o := c.info.Objects[x.root]
		what := c.what(x.root)
		d := diag.Diagnostic{
			Code:    diag.ReadOnly,
			Message: "`" + name + "` " + does + ", but the " + what + " `" + o.Name + "` is read only",
			Primary: diag.Label{Span: c.span(n.A), Text: "this would change what the caller lent"},
			Related: []diag.Label{
				{Span: c.span(o.Ident), Text: "`" + o.Name + "` is declared in the default mode, which borrows it for reading"},
				declared,
			},
			Notes: []string{c.moves(o.Type) + ", and a " + what + " of a move type is lent by the caller; only the mode `inout` lets the function change it"},
		}
		if sel.Method.Mode == types.ModeSink {
			d.Primary.Text = "this would take over what the caller only lent"
			d.Notes = []string{c.moves(o.Type) + ", and a " + what + " of a move type is lent by the caller; only the mode `sink` gives the function the value, to keep or to give away"}
		}
		f := c.info.Funcs[o.Func]
		if f.Recv == x.root && sel.Method.Mode == types.ModeInout {
			outer := c.tree.Node(c.tree.Node(f.Decl).D)
			d.Fixes = []diag.Fix{{Span: c.span(outer.B), Replacement: "inout " + c.tree.Text(outer.B), Text: "declare the receiver `inout`"}}
		} else if f.Recv != x.root {
			d.Help = []string{c.modeHelp(x.root, sel.Method.Mode)}
		}
		if lends {
			d.Primary.Text = "what the caller lent to read could be changed through this"
			help := []string{"to read, call a method that lends its receiver's places and takes the receiver in the default mode"}
			if other, does := c.twin(node, false); other != "" {
				help = []string{"to read, call `" + other + "` in place of `" + name + "`: it " + does + ", and takes the receiver in the default mode"}
			}
			help = append(help, d.Help...)
			d.Help = help
		}
		c.report(d)
		return false
	case c.info.Types.IsShared(c.info.TypeOf[n.A]) || c.sharedOn(n.A) != 0:
		by := c.sharedOn(n.A)
		if by == 0 {
			by = n.A // the method is called through the shared value itself
		}
		c.sharedReceiver(n.A, by, "`"+name+"` "+does, declared)
		return false
	case sel.Method.Mode != types.ModeSink && c.sealed(x.root, n.A):
		c.frozen(n.A, x.root, "`"+name+"` "+does+"")
		return false
	case x.window && c.info.Types.Under(x.typ) == types.KindSlice && sel.Method.Mode == types.ModeSink:
		c.noWindow(x, "consumed by `"+name+"`")
		return false
	case sel.Method.Whole && c.info.Types.CalledUnder(x.typ) && c.lentInterface(n.A, x, "lent as the variable that holds it to `"+name+"`"):
		// The method may put another function value in the place of its receiver,
		// and the function value is only lent to be called.
		return false
	case x.window && c.info.Types.Under(x.typ) == types.KindSlice && sel.Method.Whole && !c.standsAt(n.A):
		// The method may grow its receiver, and a window cannot grow.
		if asked {
			declared.Text = "the interface lists `" + name + "` as `inout var`: it may grow the value"
		} else {
			declared.Text = "`" + name + "` takes its receiver by `inout var`: it may grow it"
		}
		c.wholeNeeded(x, n.A, "`"+name+"` takes its receiver by `inout var`", declared, "a method that only writes elements needs no `var`: the receiver of `"+name+"` can then be declared `inout`, and takes a window")
		return false
	case x.window && c.info.Types.Under(x.typ) == types.KindSlice && x.ro:
		c.report(diag.Diagnostic{
			Code:    diag.ReadOnly,
			Message: "`" + name + "` " + does + ", and `" + c.text(n.A) + "` is a read only window",
			Primary: diag.Label{Span: c.span(n.A), Text: "nothing can be written through this"},
			Related: []diag.Label{declared},
			Notes:   []string{"`s[a:b]` is a window to read through; `&s[a:b]` is one that elements can be written through, and nothing else may use that part of the slice while it is alive"},
			Help:    []string{"make a window to write through, and call the method on it: `w := &" + c.text(n.A) + "`, then `w." + name + "(...)`"},
		})
		return false
	}
	if !asked && c.info.Types.Under(x.typ) == types.KindSlice && sel.Method.Mode == types.ModeInout && !sel.Method.Whole && c.ranged(x.root) {
		// The receiver is lent inside a loop that walks the slice: only a window
		// allows that.
		if recv := c.info.Funcs[sel.Method.Func].Recv; recv != 0 {
			if _, seen := c.loopLent[recv]; !seen {
				c.loopLent[recv] = c.span(n.A)
			}
		}
	}
	if !asked && x.window && c.info.Types.Under(x.typ) == types.KindSlice && sel.Method.Mode == types.ModeInout && c.placeBehind(n.A) == 0 {
		// The receiver is lent a window: it cannot be declared `inout var` as it is.
		if recv := c.info.Funcs[sel.Method.Func].Recv; recv != 0 {
			if _, seen := c.windowLent[recv]; !seen {
				c.windowLent[recv] = c.span(n.A)
			}
		}
	}
	if !asked && sel.Method.Mode == types.ModeInout && len(sel.Path) == 0 && (c.info.Types.Under(x.typ) != types.KindSlice || sel.Method.Whole) {
		// A method called on the receiver of another, whole and not as a window:
		// whether it may give the receiver a new value is known when every method
		// has been checked. A window of a slice is never given a new value.
		c.renewed(n.A, node, sel.Method.Func, renewByCall)
	}
	if sel.Method.Mode != types.ModeSink || !c.captured(x.root) {
		c.wrote(x.root, n.A)
	}
	if sel.Method.Mode == types.ModeSink {
		// The method takes the value over: it moves out of the place it is called on. A literal
		// that has it do so gives away what it captured, which is no change that it makes.
		return c.consume(&x, "consumed by `"+name+"`")
	}
	return true
}

// ---- Index and slice expressions

// indexValue checks an index, or a bound of a slice expression when bound is set. It
// returns the value when it is a constant, and -1 otherwise. length is the number of
// elements when that is known, or -1, and of says what has them.
func (c *checker) indexValue(node int32, bound bool, length int64, of string) (int64, bool) {
	T := &c.info.Types
	what := "index"
	if bound {
		what = "bound"
	}
	x := c.expr(node)
	c.single(&x)
	if x.mode == modeInvalid {
		return -1, false
	}
	if c.enumAsNumber(x, node, diag.InvalidIndex, one(what)) {
		return -1, false
	}
	bad := func(message string, label string) (int64, bool) {
		d := diag.Diagnostic{
			Code:    diag.InvalidIndex,
			Message: message,
			Primary: diag.Label{Span: c.span(node), Text: label},
		}
		if !c.readAtomic(&d, node, x.typ, c.info.Types.IsInteger) && !c.stillToCome(&d, node, x.typ, c.info.Types.IsInteger) {
			c.starWanted(&d, node, x.typ, false, func(elem types.Type) bool { return T.IsInteger(elem) })
		}
		c.report(d)
		return -1, false
	}
	if x.mode == modeConst && (x.val.Kind == constant.Integer || x.val.Kind == constant.Float) {
		v, whole := constant.ToInt(x.val)
		switch {
		case !whole:
			return bad(one(what)+" must be a whole number, and this is "+x.val.String(), "not a whole number")
		case v.Sign() < 0:
			return bad(one(what)+" cannot be negative, and this is "+v.String(), "elements are counted from 0")
		case !v.Fits(63, false):
			return bad("the "+what+" "+v.String()+" is too large", "too large")
		}
		value := int64(v.Uint64())
		switch {
		case length < 0:
		case bound && value > length:
			return bad("the bound "+v.String()+" is out of range for "+of, "the largest bound is "+strconv.FormatInt(length, 10))
		case !bound && length == 0:
			return bad("the index "+v.String()+" is out of range for "+of, "there is no element to index")
		case !bound && value >= length:
			return bad("the index "+v.String()+" is out of range for "+of, "the last element has the index "+strconv.FormatInt(length-1, 10))
		}
		if T.IsUntyped(x.typ) {
			c.convertUntyped(&x, types.Int)
		}
		return value, true
	}
	if c.wraps(x.typ) && T.IsInteger(c.inside(x.typ)) {
		c.mayBeAbsent(x, one(what)+" must be an integer, and `"+c.text(node)+"` "+c.lost(x.typ), false)
		return -1, false
	}
	if !T.IsInteger(x.typ) {
		return bad(one(what)+" must be an integer, and `"+c.text(node)+"` is "+c.describe(x), "not an integer")
	}
	c.defaultType(&x)
	return -1, true
}

// one puts the article before "index" or "bound".
func one(what string) string {
	if what == "index" {
		return "an " + what
	}
	return "a " + what
}

// elements says how many elements something has, for a message.
func elements(length int64) string {
	if length == 1 {
		return "1 element"
	}
	return strconv.FormatInt(length, 10) + " elements"
}

// index checks `x[i]`.
func (c *checker) index(node int32) operand {
	T := &c.info.Types
	n := c.tree.Node(node)
	if obj, ok := c.generic(n.A); ok {
		// `unsafe.Ptr[T]`, a type that stands where an expression is read.
		t := c.instance(node, obj, []int32{n.B})
		if t == types.Invalid {
			return invalid()
		}
		return operand{mode: modeType, typ: t}
	}
	if c.namesGenericType(n.A) {
		// `List[int]`, a type that stands where an expression is read.
		t := c.typ(node)
		if t == types.Invalid {
			return invalid()
		}
		return operand{mode: modeType, typ: t}
	}
	if c.namesLeftOut(n.A) {
		if g, ok := c.genericOf(n.A); ok && !c.typeArgs(g, node, []int32{n.B}) {
			return invalid()
		}
		c.argsNotYet(node)
		return invalid()
	}
	if fi, ok := c.genericFunc(n.A); ok {
		// `Map[int]`: a function with type parameters, and its type arguments.
		return c.instanceOf(node, fi, []int32{n.B})
	}
	called := toCall(c.usedAs(node))
	if sel := c.strip(n.A); c.tree.Node(sel).Kind == syntax.NodeSelector {
		c.listed, c.listedCalled = sel, called
	}
	x := c.readPart(n.A)
	c.listed, c.listedCalled = 0, false
	if x.mode == modeMethod && c.info.Funcs[c.info.Objects[x.obj].Func].Template() {
		// `c.Scale[float64]`: a method with type parameters of its own.
		return c.methodWithList(node, x, []int32{n.B}, called)
	}
	if x.mode == modeType {
		c.argsNotYet(node)
		return invalid()
	}
	if c.entryInPlace(node, x) {
		y := c.expr(n.B)
		c.discard(&y)
		return invalid()
	}
	c.single(&x)
	c.defaultType(&x)
	if x.mode == modeInvalid {
		c.expr(n.B)
		return invalid()
	}
	c.complete(x.typ)
	if c.opensFor(x, c.hasElements) {
		x = c.throughShared(node, n.A, x)
		n = c.tree.Node(node)
		if x.mode == modeInvalid {
			c.expr(n.B)
			return invalid()
		}
		c.complete(x.typ)
	}
	indexed, why := x.typ, ""
	if T.Under(x.typ) == types.KindParam {
		// Types that are built differently: an index reads an element when each of
		// them has elements of one type that is copied.
		elem, reason := c.elementOf(x.typ)
		if elem != types.Invalid && len(c.written) > 0 && c.written[0] == node {
			// The statement stores the element, and only one underlying type says
			// where an element is stored.
			set, _ := T.StandsFor(x.typ)
			d := diag.Diagnostic{
				Code:    diag.NotAssignable,
				Message: "`" + c.text(node) + "` cannot be assigned to: the types `" + c.typeName(x.typ) + "` may stand for are built differently",
				Primary: diag.Label{Span: c.span(node), Text: "an index on " + c.a(x.typ) + " only reads"},
				Notes:   []string{"`" + c.typeName(x.typ) + "` may stand for " + c.a(set[0]) + " and for " + c.a(set[len(set)-1]) + ": an element is read out of either, and stored in a way that each of them has for itself"},
				Help:    []string{"give `" + c.typeName(x.typ) + "` a constraint with one underlying type, such as `~[]" + c.typeName(elem) + "`: an index then does all that it does on that type"},
			}
			if label, ok := c.declaredParam(x.typ); ok {
				d.Related = append(d.Related, label)
			}
			c.report(d)
			y := c.expr(n.B)
			c.discard(&y)
			return invalid()
		}
		if elem != types.Invalid {
			// A constant index is held to the shortest array of the set, as Go does.
			length, of := c.shortest(x.typ)
			if _, ok := c.indexValue(n.B, false, length, of); !ok {
				return invalid()
			}
			return operand{mode: modeValue, typ: elem}
		}
		why = reason
	}
	if c.wraps(x.typ) {
		y := c.expr(n.B)
		c.discard(&y)
		c.mayBeAbsentIn(x, "`"+c.text(node)+"` indexes `"+c.text(n.A)+"`, which "+c.lost(x.typ), true, false, c.sliceOfOptionals(x))
		return invalid()
	}
	switch T.Under(x.typ) {
	case types.KindString:
		limit, of := int64(-1), ""
		if x.mode == modeConst {
			limit, of = int64(len(x.val.S)), "a string of "+strconv.Itoa(len(x.val.S))+" bytes"
		}
		if _, ok := c.indexValue(n.B, false, limit, of); !ok {
			return invalid()
		}
		return operand{mode: modeValue, typ: types.Uint8}
	case types.KindArray:
		length := T.Len(T.Underlying(x.typ))
		if _, ok := c.indexValue(n.B, false, length, "an array of "+elements(length)); !ok {
			return invalid()
		}
		elem := T.Elem(x.typ)
		if x.mode == modeVar {
			return operand{mode: modeVar, typ: elem, root: x.root}
		}
		if x.place {
			// An element of an array that a conversion shows under another type: it
			// is still a part of the place the array lives in.
			return operand{mode: modeValue, typ: elem, place: true, root: x.root}
		}
		// An element of an array that the expression made. The array holds a value at
		// every index until it dies, as one in a variable does, so an element of a
		// move type is looked at where it is and cannot leave: only a field can be
		// taken out of a value that a call returned.
		return operand{mode: modeValue, typ: elem, place: !T.IsCopy(elem)}
	case types.KindSlice:
		if _, ok := c.indexValue(n.B, false, -1, ""); !ok {
			return invalid()
		}
		return operand{mode: modeVar, typ: T.Elem(x.typ), root: x.root}
	case types.KindMap:
		k := c.expr(n.B)
		asRead := k
		c.assign(&k, T.Key(x.typ), "the key of `"+c.typeName(x.typ)+"`", 0)
		if k.mode == modeInvalid {
			return invalid()
		}
		// A lookup only compares its key with those of the map, so the key is lent:
		// also one that is wrapped into an optional or a union on its way to the
		// type of the keys. Nothing is asked of the place it is read from.
		if len(c.written) > 0 && c.written[0] == node {
			// The statement stores the entry, and when the key is new it stores the
			// key with it: the map owns its keys.
			if c.info.Conv[c.strip(n.B)] != 0 || c.info.Conv[n.B] != 0 {
				// The key is wrapped on its way to the type of the keys, into an
				// optional, a union or an interface value that the map owns: what
				// moves into the map is the value as it was read.
				k = asRead
			}
			if k.node == 0 {
				k.node = n.B
			}
			if !c.consume(&k, "stored as a key of `"+c.text(n.A)+"`") {
				return invalid()
			}
		}
		return operand{mode: modeMapEntry, typ: T.Elem(x.typ), root: x.root}
	}
	by := c.expr(n.B)
	if by.mode == modeType && T.Under(x.typ) == types.KindFunc {
		// `double[int](2)`: a type argument for a function that takes none.
		list := source.Span{Start: c.span(n.A).End, End: n.Span.End}
		c.report(diag.Diagnostic{
			Code:    diag.InvalidIndex,
			Message: "`" + c.text(n.A) + "` takes no type arguments, but " + given(1),
			Primary: diag.Label{Span: list, Text: "unexpected"},
			Notes:   []string{"a list in brackets gives type arguments to a function that has type parameters; `" + c.text(n.A) + "` is a function without them, of the type `" + c.typeName(x.typ) + "`"},
			Fixes:   []diag.Fix{{Span: list, Replacement: "", Text: "remove the brackets"}},
		})
		return invalid()
	}
	d := diag.Diagnostic{
		Code:    diag.InvalidIndex,
		Message: "`" + c.text(n.A) + "` is " + c.describe(x) + " and has no elements to index",
		Primary: diag.Label{Span: c.span(n.A), Text: "not a string, an array, a slice or a map"},
	}
	c.shapeless(&d, indexed, "an index", "~[]int", why)
	d.Help = append(d.Help, c.lookupHelp(x.typ, n.A, by, c.text(n.B))...)
	c.stillToCome(&d, n.A, x.typ, func(elem types.Type) bool {
		return c.oneKind(elem, types.KindString, types.KindArray, types.KindSlice, types.KindMap)
	})
	c.onlyUnderLock(&d, n.A, x.typ)
	if _, _, ok := c.cursorOf(x.typ); ok {
		c.starWanted(&d, n.A, x.typ, true, func(elem types.Type) bool {
			return c.oneKind(elem, types.KindString, types.KindArray, types.KindSlice, types.KindMap)
		})
	}
	if T.IsCFunc(x.typ) {
		d.Notes = []string{"a `" + c.cName() + ".Func` is the address of a function of C: it is called, and has no elements"}
		d.Help = []string{"for a table of functions, use a raw pointer to such pointers"}
	} else if T.IsRaw(x.typ) {
		u := c.unsafeName()
		d.Notes = []string{"a raw pointer is an address and nothing more: it does not know how many elements lie there, so no index can be checked against it"}
		d.Help = []string{
			"`" + u + ".Add(" + c.text(n.A) + ", " + c.text(n.B) + ")` is the pointer to that element",
			"or make a window of the elements, in an `unsafe` block, and index that: `" + u + ".Slice(" + c.text(n.A) + ", n)`",
		}
		if T.IsRawTyped(x.typ) {
			switch T.Under(T.Elem(T.Underlying(x.typ))) {
			case types.KindString, types.KindArray, types.KindSlice, types.KindMap:
				// What it points at has elements: Go reaches them by itself.
				d.Notes = []string{"fields and methods are reached through a raw pointer by themselves, in an `unsafe` block; elements are not"}
				d.Help = []string{}
				d.Fixes = []diag.Fix{{Span: c.span(n.A), Replacement: "(*" + c.tree.Text(n.A) + ")", Text: "index what the pointer points at, in an `unsafe` block"}}
			}
		}
	}
	if T.Points(x.typ) && !T.IsShared(x.typ) {
		switch T.Under(T.Elem(x.typ)) {
		case types.KindString, types.KindArray, types.KindSlice, types.KindMap:
			d.Notes = []string{"fields and methods are reached through a pointer by themselves; elements are not"}
			d.Fixes = []diag.Fix{{Span: c.span(n.A), Replacement: "(*" + c.tree.Text(n.A) + ")", Text: "index what the pointer owns"}}
		}
	}
	c.report(d)
	return invalid()
}

// sliceExpr checks `x[low:high]`.
func (c *checker) sliceExpr(node int32) operand {
	T := &c.info.Types
	n := c.tree.Node(node)
	x := c.readPart(n.A)
	c.single(&x)
	c.defaultType(&x)
	if c.opensFor(x, func(elem types.Type) bool { return c.oneKind(elem, types.KindString, types.KindArray, types.KindSlice) }) {
		x = c.throughShared(node, n.A, x)
		n = c.tree.Node(node)
	}
	cut := x.typ
	bounds := func(limit int64, of string) bool {
		low, high, ok := int64(-1), int64(-1), true
		if n.B != 0 {
			v, fine := c.indexValue(n.B, true, limit, of)
			low, ok = v, fine
		}
		if n.C != 0 {
			v, fine := c.indexValue(n.C, true, limit, of)
			high, ok = v, ok && fine
		}
		if ok && low >= 0 && high >= 0 && low > high {
			c.report(diag.Diagnostic{
				Code:    diag.InvalidSlice,
				Message: "the bounds of this slice expression are the wrong way round: " + strconv.FormatInt(low, 10) + " is above " + strconv.FormatInt(high, 10),
				Primary: diag.Label{Span: source.Span{Start: c.span(n.B).Start, End: c.span(n.C).End}, Text: "`x[low:high]` needs `low` to be at most `high`"},
			})
			return false
		}
		return ok
	}
	if x.mode == modeInvalid {
		bounds(-1, "")
		return invalid()
	}
	c.complete(x.typ)
	if c.wraps(x.typ) {
		bounds(-1, "")
		c.mayBeAbsent(x, "`"+c.text(node)+"` slices `"+c.text(n.A)+"`, which "+c.lost(x.typ), true)
		return invalid()
	}
	switch T.Under(x.typ) {
	case types.KindString:
		limit, of := int64(-1), ""
		if x.mode == modeConst {
			limit, of = int64(len(x.val.S)), "a string of "+strconv.Itoa(len(x.val.S))+" bytes"
		}
		if !bounds(limit, of) {
			return invalid()
		}
		if T.HasCleanup(x.typ) {
			// Part of a string has the type of the string: the cut would make a
			// second value of a type whose cleanup method runs once for each.
			if c.computedElsewhere(node, x.typ) {
				return invalid()
			}
			under := c.typeName(T.Underlying(x.typ))
			c.report(diag.Diagnostic{
				Code:    diag.MovedOutOfPlace,
				Message: "`" + c.text(node) + "` would make a second `" + c.typeName(x.typ) + "` out of the bytes of `" + c.text(n.A) + "`, and " + c.a(x.typ) + " is moved, not copied",
				Primary: diag.Label{Span: c.span(node), Text: "part of " + c.a(x.typ) + " would be " + c.a(x.typ) + " of its own"},
				Notes:   []string{c.moves(x.typ) + ": part of a string has the type of the string, and the cleanup method would then run for the part as well as for the whole"},
				Fixes:   []diag.Fix{{Span: c.span(n.A), Replacement: under + "(" + c.text(n.A) + ")", Text: "take the part from the `" + under + "` that `" + c.text(n.A) + "` holds: it is a `" + under + "`"}},
			})
			return invalid()
		}
		return operand{mode: modeValue, typ: x.typ}
	case types.KindArray:
		length := T.Len(T.Underlying(x.typ))
		if !bounds(length, "an array of "+elements(length)) {
			return invalid()
		}
		if x.mode != modeVar {
			d := diag.Diagnostic{
				Code:    diag.InvalidSlice,
				Message: "`" + c.text(n.A) + "` is an array that no variable holds, so no window can refer to it",
				Primary: diag.Label{Span: c.span(n.A), Text: "this array is gone when the expression ends"},
				Help:    []string{"store the array in a variable first, then take the window from the variable"},
			}
			if why := c.takenOnWay(n.A); len(why) > 0 {
				d.Notes, d.Help = why, []string{"to take the window from the place, let the block leave"}
			}
			c.report(d)
			return invalid()
		}
		return operand{mode: modeValue, typ: T.Slice(T.Elem(x.typ)), root: x.root, window: true, ro: true}
	case types.KindSlice:
		if !bounds(-1, "") {
			return invalid()
		}
		return operand{mode: modeValue, typ: x.typ, root: x.root, window: true, ro: true}
	}
	bounds(-1, "")
	d := diag.Diagnostic{
		Code:    diag.InvalidSlice,
		Message: "`" + c.text(n.A) + "` is " + c.describe(x) + " and has no part to take",
		Primary: diag.Label{Span: c.span(n.A), Text: "not a string, an array or a slice"},
	}
	if !c.starWanted(&d, n.A, cut, true, func(elem types.Type) bool { return c.oneKind(elem, types.KindString, types.KindArray, types.KindSlice) }) {
		c.shapeless(&d, cut, "a slice expression", "~[]int", "")
	}
	d.Help = append(d.Help, c.partHelp(x.typ, n.A)...)
	c.report(d)
	return invalid()
}

// ---- Composite literals

// composite checks a composite literal. hint is the type of a literal written without
// one, as the elements of `[]Point{{1, 2}, {3, 4}}` are.
func (c *checker) composite(node int32, hint types.Type) operand {
	T := &c.info.Types
	n := c.tree.Node(node)
	inCall := c.inCall
	c.inCall = c.oneCall == node
	defer func() { c.inCall = inCall }()
	t := hint
	counted := false
	switch {
	case n.A == 0:
		if hint == types.Invalid {
			c.report(diag.Diagnostic{
				Code:    diag.InvalidLiteral,
				Message: "this literal does not say what type it builds",
				Primary: diag.Label{Span: n.Span, Text: "a type is needed before `{`"},
				Notes:   []string{"only an element of an array, slice or map literal may leave its type out, because the outer literal gives it"},
			})
			c.elementsOnly(n.B)
			return invalid()
		}
	case c.tree.Node(n.A).Kind == syntax.NodeArrayType && c.tree.Node(n.A).Flag&syntax.FlagEllipsis != 0:
		elem := c.typ(c.tree.Node(n.A).B)
		if elem == types.Invalid {
			c.elementsOnly(n.B)
			return invalid()
		}
		t, counted = T.Array(elem, 0), true
	default:
		if c.valueBeforeBrace(n.A) {
			c.elementsOnly(n.B)
			return invalid()
		}
		t = c.typ(n.A)
		if t == types.Invalid || T.GivenUp(t) {
			// What is wrong with the type is said where it is declared.
			c.elementsOnly(n.B)
			return invalid()
		}
	}
	c.complete(t)
	written := t
	if pkg := c.elsewhere(t); pkg >= 0 && !c.fieldsExported(t) {
		// Outside its package, a value of a type with a cleanup method is made by
		// what the package exports (ruling of 2026-12-13). A struct with exported
		// fields is built by a literal anywhere, which is the package's choice.
		what := "`" + c.text(node) + "`"
		if n.A == 0 {
			what = "the literal `" + c.text(node) + "`"
		}
		c.madeElsewhere(node, t, pkg, what+" makes "+c.a(t), "a literal of `"+c.typeName(t)+"`")
		c.elementsOnly(n.B)
		return invalid()
	}
	ok := true
	switch T.Under(t) {
	case types.KindStruct:
		if T.IsCell(t) {
			d := diag.Diagnostic{
				Code:    diag.InvalidLiteral,
				Message: "`" + c.typeName(t) + "` has no literal written with braces",
				Primary: diag.Label{Span: n.Span, Text: "a cell has no fields to list"},
				Notes:   []string{"a cell is made from the one value it holds, in parentheses"},
				Help:    []string{"write `" + c.cellMade(t, "v") + "`, with the value for `v`"},
			}
			if T.IsRoom(t) {
				d.Primary.Text = "a room has no fields to list"
				d.Notes, d.Help = []string{"a room starts empty, and is made with empty parentheses"}, []string{}
				if c.tree.ListLen(n.B) == 0 {
					d.Fixes = []diag.Fix{{Span: n.Span, Replacement: c.cellMade(t, ""), Text: "make an empty one"}}
				} else {
					d.Help = []string{"write `" + c.cellMade(t, "") + "`, and fill the room afterwards, in an `unsafe` block"}
				}
			}
			c.report(d)
			c.elementsOnly(n.B)
			return invalid()
		}
		ok = c.structLit(node, t)
	case types.KindArray:
		elem := T.Elem(t)
		length := T.Len(T.Underlying(t))
		if counted {
			length = -1
		}
		size, fine := c.listLit(node, elem, length, t)
		ok = fine
		if counted && fine {
			t = T.Array(elem, size)
			c.info.TypeOf[n.A] = t
		}
	case types.KindSlice:
		size, fine := c.listLit(node, T.Elem(t), -1, t)
		ok = fine
		c.info.Aux[node] = int32(size)
	case types.KindMap:
		ok = c.mapLit(node, t)
	default:
		d := diag.Diagnostic{
			Code:    diag.InvalidLiteral,
			Message: "`" + c.typeName(written) + "` has no literal written with braces",
			Primary: diag.Label{Span: n.Span, Text: "braces build structs, arrays, slices and maps"},
			Help:    []string{"to convert a value to `" + c.typeName(written) + "`, use parentheses: `" + c.typeName(written) + "(x)`"},
		}
		if T.IsShared(written) {
			c.sharedBraces(&d, node, written)
		}
		if T.IsParam(written) {
			d.Help = []string{}
			c.shapeless(&d, written, "a literal", "~[]int", "")
		}
		c.report(d)
		c.elementsOnly(n.B)
		ok = false
	}
	if !ok {
		return invalid()
	}
	return operand{mode: modeValue, typ: t}
}

// fieldsExported reports whether a struct type has a field that other packages can
// name: such a struct is built by a literal anywhere, also when it has a cleanup
// method, since its package chose to show what it is made of.
func (c *checker) fieldsExported(t types.Type) bool {
	T := &c.info.Types
	if T.Under(t) != types.KindStruct {
		return false
	}
	for i := 0; i < T.NumFields(t); i++ {
		if f := T.Field(t, i); f.Name != "_" && T.Reaches(c.at, f.Name, f.Pkg) {
			return true
		}
	}
	return false
}

// elementsOnly checks the elements of a literal whose type is not known, for their own
// mistakes.
func (c *checker) elementsOnly(list int32) {
	for i := 0; i < c.tree.ListLen(list); i++ {
		e := c.tree.ListAt(list, i)
		if en := c.tree.Node(e); en.Kind == syntax.NodeKeyValue {
			e = en.B
		}
		if c.tree.Node(e).Kind == syntax.NodeCompositeLit && c.tree.Node(e).A == 0 {
			c.elementsOnly(c.tree.Node(e).B)
			continue
		}
		x := c.expr(e)
		c.unplaced(&x)
	}
}

// element checks one value of a literal against the type its place has.
func (c *checker) element(node int32, t types.Type, context string) bool {
	if n := c.tree.Node(node); n.Kind == syntax.NodeCompositeLit && n.A == 0 {
		x := c.composite(node, t)
		x.node = node
		if x.mode == modeInvalid {
			c.info.TypeOf[node] = types.Invalid
			return false
		}
		c.info.TypeOf[node] = x.typ
		return true
	}
	c.expects(node, t, context)
	x := c.expr(node)
	if x.mode == modeNoValue {
		c.noValue(node, "so it cannot be an element")
		return false
	}
	before := x
	c.assign(&x, t, context, 0)
	c.noWindow(x, "stored in a literal")
	c.given(before, &x, "stored in a literal")
	return x.mode != modeInvalid
}

// fieldElement checks the value that a literal of the struct type t gives a field.
func (c *checker) fieldElement(value int32, f types.Field, t types.Type) bool {
	context := "field `" + f.Name + "` of `" + c.typeName(t) + "`"
	if c.info.Types.Lent(f) {
		return c.fieldGiven(value, f, context, c.returning != 0 && c.returnsView())
	}
	if c.inCall {
		c.oneCall = c.strip(value)
	}
	ok := false
	c.taking(value, t, f.Name, func() { ok = c.element(value, f.Type, context) })
	return ok
}

// structLit checks the elements of a struct literal.
func (c *checker) structLit(node int32, t types.Type) bool {
	T := &c.info.Types
	n := c.tree.Node(node)
	count := c.tree.ListLen(n.B)
	fields := T.NumFields(t)
	keyed := 0
	for i := 0; i < count; i++ {
		if c.tree.Node(c.tree.ListAt(n.B, i)).Kind == syntax.NodeKeyValue {
			keyed++
		}
	}
	ok := true
	switch {
	case count == 0:
		ok = c.unset(node, t, map[int]int32{})
	case keyed == count:
		if c.cursorLiteral(n, t) {
			return false
		}
		first := map[int]int32{}
		for i := 0; i < count; i++ {
			e := c.tree.ListAt(n.B, i)
			en := c.tree.Node(e)
			if c.tree.Node(en.A).Kind != syntax.NodeIdent || strings.Contains(c.tree.Name(en.A), ".") {
				// A name of another package is no field either. One that the package
				// does not have, or does not export, was reported as that.
				if !c.refusedName[en.A] {
					c.report(diag.Diagnostic{
						Code:    diag.InvalidLiteral,
						Message: "`" + c.text(en.A) + "` is not the name of a field",
						Primary: diag.Label{Span: c.span(en.A), Text: "in a struct literal, the name of a field stands before `:`"},
					})
				}
				c.elementsOnly(n.B)
				return false
			}
			name := c.tree.Name(en.A)
			at := -1
			for k := 0; k < fields; k++ {
				if T.Field(t, k).Name == name {
					at = k
				}
			}
			if at < 0 {
				c.noSuchName(en.A, t, name, c.typeName(t))
				x := c.expr(en.B)
				c.single(&x)
				ok = false
				continue
			}
			if f := T.Field(t, at); c.hidden(name, f.Pkg) {
				c.hiddenMember(en.A, name, t, f.Pkg, "field", c.fieldDecl(t, types.Selection{}, name))
				first[at] = en.A // it is not left out
				x := c.expr(en.B)
				c.single(&x)
				ok = false
				continue
			}
			if before, twice := first[at]; twice {
				c.report(diag.Diagnostic{
					Code:    diag.InvalidLiteral,
					Message: "field `" + name + "` is set twice in this literal",
					Primary: diag.Label{Span: c.span(en.A), Text: "set again here"},
					Related: []diag.Label{{Span: c.span(before), Text: "first set here"}},
				})
				ok = false
			}
			first[at] = en.A
			c.info.Aux[e] = int32(at)
			if !c.fieldElement(en.B, T.Field(t, at), t) {
				ok = false
			}
		}
		if !c.unset(node, t, first) {
			ok = false
		}
	case keyed > 0:
		c.report(diag.Diagnostic{
			Code:    diag.InvalidLiteral,
			Message: "this literal names some of its fields and not others",
			Primary: diag.Label{Span: n.Span, Text: "either every value has its field's name, or none has"},
			Notes:   []string{"without names the values are taken in the order the fields are declared, and then all of them must be given"},
		})
		c.elementsOnly(n.B)
		return false
	case count != fields:
		names := []string{}
		for k := 0; k < fields; k++ {
			names = append(names, "`"+T.Field(t, k).Name+"`")
		}
		d := diag.Diagnostic{
			Code:    diag.InvalidLiteral,
			Message: "this literal gives " + plural(count, "value") + ", but `" + c.typeName(t) + "` has " + plural(fields, "field"),
			Primary: diag.Label{Span: n.Span, Text: "without field names, every field needs a value"},
		}
		if fields > 0 && fields <= 8 {
			d.Notes = []string{"the fields are, in order: " + list(names)}
		}
		if count < fields && fields > 0 {
			d.Help = []string{"name the fields that are set, as in `" + c.typeName(t) + "{" + T.Field(t, 0).Name + ": ...}`; the others start at their zero value"}
		}
		c.report(d)
		c.elementsOnly(n.B)
		return false
	default:
		for k := 0; k < fields; k++ {
			f := T.Field(t, k)
			if !c.hidden(f.Name, f.Pkg) {
				continue
			}
			// A literal without field names gives every field a value, and this
			// package cannot name all of them.
			exported := []string{}
			for j := 0; j < fields; j++ {
				if g := T.Field(t, j); !c.hidden(g.Name, g.Pkg) {
					exported = append(exported, g.Name+": ...")
				}
			}
			// The type as the literal writes it, which may be another name for it.
			written := c.typeName(t)
			if n.A != 0 {
				written = c.text(n.A)
			}
			d := diag.Diagnostic{
				Code:    diag.NotExported,
				Message: "a literal of `" + written + "` without field names sets the field `" + f.Name + "`, which is not exported",
				Primary: diag.Label{Span: c.span(c.tree.ListAt(n.B, k)), Text: "this value is for `" + f.Name + "`, a field that can be used inside `" + c.info.Packages[f.Pkg].Path + "` only"},
				Notes:   []string{"a literal that lists its values by position gives every field a value, so it can be written only where every field of the type can be named"},
			}
			if len(exported) > 0 {
				d.Help = []string{"name the fields that are exported, as in `" + written + "{" + strings.Join(exported, ", ") + "}`; the others start at their zero value"}
			} else {
				d.Help = []string{"`" + written + "` exports no field: use what package `" + c.info.Packages[f.Pkg].Name + "` offers to make a value of it"}
			}
			if made := c.cursorMade(t, c.valuesIn(n.B)); len(made) > 0 {
				d.Help = made
			}
			c.report(d)
			c.elementsOnly(n.B)
			return false
		}
		for i := 0; i < count; i++ {
			e := c.tree.ListAt(n.B, i)
			if !c.fieldElement(e, T.Field(t, i), t) {
				ok = false
			}
		}
	}
	return ok
}

// listLit checks the elements of an array or slice literal. length is the length of
// the array, or -1 when the literal decides it. It returns the number of elements the
// literal describes.
func (c *checker) listLit(node int32, elem types.Type, length int64, t types.Type) (int64, bool) {
	n := c.tree.Node(node)
	ok := true
	next, size := int64(0), int64(0)
	first := map[int64]int32{}
	context := "an element of `" + c.typeName(t) + "`"
	if length < 0 && c.info.Types.Under(t) == types.KindArray {
		context = "an element of `[...]" + c.typeName(elem) + "`"
	}
	for i := 0; i < c.tree.ListLen(n.B); i++ {
		e := c.tree.ListAt(n.B, i)
		value := e
		if en := c.tree.Node(e); en.Kind == syntax.NodeKeyValue {
			value = en.B
			x := c.expr(en.A)
			c.single(&x)
			if x.mode == modeInvalid {
				c.element(value, elem, context)
				ok = false
				continue
			}
			if x.mode != modeConst {
				c.report(diag.Diagnostic{
					Code:    diag.InvalidLiteral,
					Message: "the index of an element in a literal must be a constant",
					Primary: diag.Label{Span: c.span(en.A), Text: "this is computed when the program runs"},
					Help:    []string{"build the value first and assign the element afterwards: `x[" + c.text(en.A) + "] = ...`"},
				})
				c.element(value, elem, context)
				ok = false
				continue
			}
			at, whole := constant.ToInt(x.val)
			if (x.val.Kind != constant.Integer && x.val.Kind != constant.Float) || !whole || at.Sign() < 0 || !at.Fits(31, false) {
				c.report(diag.Diagnostic{
					Code:    diag.InvalidLiteral,
					Message: "the index of an element must be a whole number that is not negative, and this is " + x.val.String(),
					Primary: diag.Label{Span: c.span(en.A), Text: "not usable as an index"},
				})
				c.element(value, elem, context)
				ok = false
				continue
			}
			c.convertUntyped(&x, types.Int)
			next = int64(at.Uint64())
		}
		if length >= 0 && next >= length {
			c.report(diag.Diagnostic{
				Code:    diag.InvalidLiteral,
				Message: "this literal has an element at index " + strconv.FormatInt(next, 10) + ", but `" + c.typeName(t) + "` has " + elements(length),
				Primary: diag.Label{Span: c.span(e), Text: "past the end of the array"},
				Help:    []string{"make the array longer, or write `[...]" + c.typeName(elem) + "{...}` and let the literal count"},
			})
			c.element(value, elem, context)
			return size, false
		}
		if before, twice := first[next]; twice {
			c.report(diag.Diagnostic{
				Code:    diag.InvalidLiteral,
				Message: "this literal sets the element at index " + strconv.FormatInt(next, 10) + " twice",
				Primary: diag.Label{Span: c.span(e), Text: "set again here"},
				Related: []diag.Label{{Span: c.span(before), Text: "first set here"}},
			})
			ok = false
		}
		first[next] = e
		if c.inCall {
			c.oneCall = c.strip(value)
		}
		c.taking(value, t, "", func() {
			if !c.element(value, elem, context) {
				ok = false
			}
		})
		next++
		size = max(size, next)
	}
	// An element the literal leaves out would start at the zero value of its type.
	if total := max(size, length); int64(len(first)) < total && c.needsValue(elem) {
		c.noZero(node, elem, "every element of this literal", "this literal leaves "+plural(int(total)-len(first), "element")+" out", "give every element a value", false)
		ok = false
	}
	return size, ok
}

// unset reports the fields that a struct literal leaves out although their type has no
// zero value. set holds the fields that the literal names.
func (c *checker) unset(node int32, t types.Type, set map[int]int32) bool {
	T := &c.info.Types
	if T.IsFilled(t) && len(set) == 0 {
		help := "convert a Ref to it: `" + c.typeName(t) + "(...)`"
		if c.isRef(t) {
			help = "`Push` returns the Ref of the value that it adds, and `" + T.Packages()[T.Package(t)] + ".RefFrom[" + c.typeName(T.TypeArgs(t)[0]) + "](i)` makes one again from the index `i` that was kept of it"
		}
		c.noZero(node, t, "this literal", "written with no value in it", help, false)
		return false
	}
	ok := true
	for k := 0; k < T.NumFields(t); k++ {
		f := T.Field(t, k)
		if _, given := set[k]; given || !c.fieldNeedsValue(f) {
			continue
		}
		help := "give it a value in the literal: `" + f.Name + ": ...`"
		if T.IsChan(f.Type) {
			help = "make one in the literal: `" + f.Name + ": make(" + c.typeName(f.Type) + ")`"
		}
		if c.hidden(f.Name, f.Pkg) {
			// The field cannot be named here: only its package makes such a value.
			help = "`" + f.Name + "` is not exported, so a literal of `" + c.typeName(t) + "` cannot be written outside package `" + c.info.Packages[f.Pkg].Name + "`: use what that package offers to make the value"
		}
		if made := c.cursorMade(t, []int32{}); len(made) > 0 {
			help = made[0]
		}
		ok = false
		if T.Lent(f) {
			c.report(diag.Diagnostic{
				Code:    diag.NoZeroValue,
				Message: "field `" + f.Name + "` of `" + c.typeName(t) + "` needs a value: it borrows " + c.a(f.Type) + ", and there is none that it could refer to",
				Primary: diag.Label{Span: c.span(node), Text: "this literal leaves `" + f.Name + "` out"},
				Notes:   []string{"a field of a view that borrows a slice, a map or an optional can be left out, and is empty then; one that borrows anything else always refers to a value"},
				Help:    []string{help},
			})
			continue
		}
		c.noZero(node, f.Type, "field `"+f.Name+"` of `"+c.typeName(t)+"`", "this literal leaves `"+f.Name+"` out", help, false)
	}
	return ok
}

// mapLit checks the entries of a map literal.
func (c *checker) mapLit(node int32, t types.Type) bool {
	T := &c.info.Types
	n := c.tree.Node(node)
	ok := true
	first := map[string]int32{}
	for i := 0; i < c.tree.ListLen(n.B); i++ {
		e := c.tree.ListAt(n.B, i)
		en := c.tree.Node(e)
		if en.Kind != syntax.NodeKeyValue {
			c.report(diag.Diagnostic{
				Code:    diag.InvalidLiteral,
				Message: "an entry of a map literal needs a key",
				Primary: diag.Label{Span: c.span(e), Text: "written as `key: value`"},
			})
			c.elementsOnly(n.B)
			return false
		}
		if !c.element(en.A, T.Key(t), "the key of `"+c.typeName(t)+"`") {
			ok = false
		} else if v := c.info.ValueOf[en.A]; v.Kind != constant.Unknown {
			// Where the keys are of a union or an interface, two keys are one only when
			// they are of one type too: `Running` of one enum and `Sync` of another may
			// both be stored as 1, and so may an `int` and a `uint8`.
			key, shown := v.String(), v.String()
			own := c.info.TypeOf[c.strip(en.A)]
			if own != types.Invalid && own != T.Key(t) {
				key = strconv.Itoa(int(own)) + " " + key
			}
			if whole, isInt := constant.ToInt(v); isInt && c.isEnum(own) {
				// A member is known by its name, and its number is how it is stored.
				if m, found := c.memberOf(own, whole); found {
					shown = "`" + m.Name + "`"
				}
			}
			if before, twice := first[key]; twice {
				c.report(diag.Diagnostic{
					Code:    diag.InvalidLiteral,
					Message: "the key " + shown + " appears twice in this map literal",
					Primary: diag.Label{Span: c.span(en.A), Text: "given again here"},
					Related: []diag.Label{{Span: c.span(before), Text: "first given here"}},
					Notes:   []string{"a map holds one value for each key, so the second entry would silently replace the first"},
				})
				ok = false
			}
			first[key] = en.A
		}
		if !c.element(en.B, T.Elem(t), "a value of `"+c.typeName(t)+"`") {
			ok = false
		}
	}
	return ok
}
