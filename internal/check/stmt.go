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

func (c *checker) stmtList(list int32) {
	outer := c.after
	count := c.tree.ListLen(list)
	for i := 0; i < count; i++ {
		c.after = 0
		if i+1 < count {
			c.after = c.tree.ListAt(list, i+1)
		}
		c.stmt(c.tree.ListAt(list, i))
	}
	c.after = outer
}

// stmt checks a statement, and keeps track of which statement is being checked: the
// innermost one that is no block, which is what a fix puts in an `unsafe` block.
func (c *checker) stmt(node int32) {
	outer := c.inStmt
	c.partNow = 0
	n := c.tree.Node(node)
	switch {
	case n.Kind == syntax.NodeBlock || n.Kind == syntax.NodeUnsafe || n.Kind == syntax.NodeLabeled:
	case n.Kind == syntax.NodeIf && n.Flag&syntax.FlagLoop != 0:
		// What the parser made of `for v := x { ... }`: the statement is the loop.
	default:
		c.inStmt = node
	}
	c.statement(node)
	c.inStmt = outer
}

// header checks a simple statement in the header of an `if`, a `for` or a `switch`:
// its first statement, and the one a `for` runs after each turn. The statement being
// checked stays the one whose header it is: a block cannot stand in a header, so the
// fix for an operation there puts the whole statement in the block.
func (c *checker) header(node int32) {
	outer := c.inHeader
	c.inHeader = node
	c.statement(node)
	c.inHeader = outer
}

// repeats records that a loop runs again from a part of it on, unless a loop around it does.
func (c *checker) repeats(part int32) {
	if c.loopFrom == 0 {
		c.loopFrom = c.span(part).Start
	}
}

func (c *checker) statement(node int32) {
	n := c.tree.Node(node)
	label := c.pending
	c.pending = ""
	switch n.Kind {
	case syntax.NodeExprStmt, syntax.NodeValues, syntax.NodeAssign, syntax.NodeIncDec, syntax.NodeSend:
		c.stmtEnd = n.Span.End
	}
	switch n.Kind {
	case syntax.NodeExprStmt, syntax.NodeValues, syntax.NodeAssign, syntax.NodeIncDec, syntax.NodeSend, syntax.NodeReturn, syntax.NodeDefer, syntax.NodeGo, syntax.NodeVarDecl, syntax.NodeConstDecl:
		// The names of other packages in a statement without blocks are found
		// before anything asks what the statement is made of.
		c.qualify(node)
	}
	switch n.Kind {
	case syntax.NodeBlock:
		c.open()
		c.stmtList(n.A)
		c.closeScope()
	case syntax.NodeExprStmt:
		c.exprStmt(node)
	case syntax.NodeValues:
		c.valuesUnused(node)
	case syntax.NodeAssign:
		switch n.Op {
		case syntax.Define:
			c.shortDecl(node)
		case syntax.Assign:
			c.assignment(node)
		default:
			c.opAssign(node)
		}
	case syntax.NodeIncDec:
		x := c.lhs(n.A)
		if x.mode == modeInvalid {
			return
		}
		if c.receiverRenewed(n.A, "`"+n.Op.String()+"` gives `"+c.text(n.A)+"` a new value") {
			return
		}
		if !c.place(&x, n.A, "`"+c.text(n.A)+"` is changed") {
			return
		}
		if c.computedElsewhere(node, x.typ) || c.entryFromZero(node, n.A, x) {
			return
		}
		if c.absentPlace(node, x, invalid()) {
			return
		}
		if c.info.Types.IsCell(x.typ) {
			x.node = n.A
			c.cellOperand(n.Span, x, "has no operator `"+n.Op.String()+"`")
			return
		}
		if c.isEnum(x.typ) {
			x.node = n.A
			c.enumStep(n.Span, n.Op.String(), x)
			return
		}
		if c.packedChanged(node, n.A, x.typ, invalid()) || c.changedByMethods(n.A, x.typ, "`"+c.text(n.A)+"` is changed") {
			return
		}
		if !c.info.Types.IsNumeric(x.typ) {
			d := diag.Diagnostic{
				Code:    diag.InvalidOperation,
				Message: "`" + n.Op.String() + "` needs a number, and `" + c.text(n.A) + "` is " + c.describe(x),
				Primary: diag.Label{Span: n.Span, Text: "`++` adds 1 to a number, and `--` takes 1 away"},
			}
			if T := &c.info.Types; T.IsShared(x.typ) && T.IsNumeric(T.Elem(T.Underlying(x.typ))) {
				// With the `*` the write would be refused.
				d.Notes, d.Help = c.sharedNotes(n.A)
			} else if !c.stillToCome(&d, n.A, x.typ, T.IsNumeric) {
				c.starWanted(&d, n.A, x.typ, false, func(elem types.Type) bool { return T.IsNumeric(elem) })
			}
			c.report(d)
		}
	case syntax.NodeVarDecl:
		for i := 0; i < c.tree.ListLen(n.A); i++ {
			c.localVar(c.tree.ListAt(n.A, i))
		}
	case syntax.NodeConstDecl:
		for _, obj := range c.collectConsts(node) {
			c.resolveConst(obj)
			c.declare(obj)
		}
	case syntax.NodeTypeDecl:
		for i := 0; i < c.tree.ListLen(n.A); i++ {
			spec := c.tree.ListAt(n.A, i)
			c.noteArray(spec)
			if c.tmpl != 0 {
				// One type for each use of the function: not built yet.
				c.notYet(c.span(spec), "types declared in a function with type parameters", []string{"declare the type outside the function, with type parameters of its own where it uses those of the function"})
			}
			if s := c.tree.Node(spec); s.Kind == syntax.NodeTypeSpec && s.C != 0 {
				// A type with type parameters, declared in a function.
				c.notYet(c.brackets(c.span(s.A).End, s.C, s.Span.End), "type parameters on a type that is declared in a function", []string{"declare the type outside the function: a type of a package may have type parameters"})
				g := c.addGeneric("", genericDecl{node: spec, list: s.C, name: c.tree.Name(s.A), isType: true, local: true, scope: c.current})
				c.typeParams(g)
				continue
			}
			c.unsettled++
			c.info.Types.Hold()
			c.info.Types.Declaring()
			declared := c.declareType(spec)
			c.resolveType(declared)
			c.readAgain()
			c.info.Types.Release()
			c.holdsItself(declared, false)
			c.emptyCircles()
			c.info.Types.Declared()
			c.unsettled--
			if c.declsDone && c.unsettled == 0 {
				c.checkArgsLater()
			}
		}
	case syntax.NodeIf:
		c.open()
		if n.A != 0 {
			c.header(n.A)
		}
		if c.tree.Node(n.B).Kind == syntax.NodeAssign {
			c.ifPresent(node)
			c.closeScope()
			return
		}
		c.ask(n.B, askWhether, 0)
		x := c.expr(n.B)
		c.condition(&x, "if")
		c.stmt(n.C)
		if n.D != 0 {
			c.stmt(n.D)
		}
		c.closeScope()
	case syntax.NodeFor:
		c.open()
		if n.A != 0 {
			c.header(n.A)
		}
		if n.B != 0 {
			c.ask(n.B, askWhether, 0)
			x := c.expr(n.B)
			c.condition(&x, "for")
		}
		again := c.loopFrom
		for _, part := range [3]int32{n.B, n.C, n.D} {
			if part != 0 {
				c.repeats(part)
			}
		}
		if n.C != 0 {
			c.header(n.C)
		}
		c.targets = append(c.targets, target{node: node, label: label, loop: true, fn: c.fn})
		c.stmt(n.D)
		c.leaveTarget()
		c.loopFrom = again
		c.closeScope()
	case syntax.NodeRange:
		c.rangeStmt(node, label)
	case syntax.NodeSwitch:
		c.switchStmt(node, label)
	case syntax.NodeTypeSwitch:
		c.typeSwitch(node, label)
	case syntax.NodeSend:
		c.sendStmt(node, false)
	case syntax.NodeSelect:
		c.selectStmt(node, label)
	case syntax.NodeReturn:
		returned := c.returned
		c.returned = 0
		if list := c.tree.Node(node).A; c.tree.ListLen(list) == 1 {
			c.returned = c.strip(c.tree.ListAt(list, 0))
		}
		c.returnStmt(node)
		c.returned = returned
	case syntax.NodeBreak, syntax.NodeContinue:
		c.branch(node)
	case syntax.NodeFallthrough:
		if node != c.fallOK {
			c.report(diag.Diagnostic{
				Code:    diag.MisplacedBranch,
				Message: "`fallthrough` stands where it cannot be used",
				Primary: diag.Label{Span: n.Span, Text: "not the last statement of a `case`"},
				Notes:   []string{"`fallthrough` goes on with the statements of the next `case`, so it must be the last statement of a `case` that has another one after it"},
			})
		}
	case syntax.NodeDefer:
		c.deferStmt(node)
	case syntax.NodeGo:
		c.goStmt(node)
	case syntax.NodeUnsafe:
		c.unsafeStmt(node)
	case syntax.NodeLabeled:
		if n.B == 0 {
			return
		}
		switch c.tree.Node(n.B).Kind {
		case syntax.NodeFor, syntax.NodeRange, syntax.NodeSwitch, syntax.NodeTypeSwitch, syntax.NodeSelect:
			c.pending = c.tree.Name(n.A)
		}
		c.stmt(n.B)
	}
}

// leaveTarget takes the innermost loop, `switch` or `select` off the list of statements that a
// `break` can leave.
func (c *checker) leaveTarget() {
	kept := []target{}
	for i := 0; i < len(c.targets)-1; i++ {
		kept = append(kept, c.targets[i])
	}
	c.targets = kept
}

// ---- Places

// lhs checks an expression that is written to. Storing into a variable is not a use
// of it, so the variable at the bottom of the place is not marked as used.
func (c *checker) lhs(node int32) operand {
	root := c.strip(node)
	path := []int32{}
	for {
		n := c.tree.Node(root)
		if n.Kind != syntax.NodeSelector && n.Kind != syntax.NodeIndex && n.Kind != syntax.NodeParen {
			break
		}
		path = append(path, root)
		root = n.A
	}
	outer, outerPlace := c.skipUse, c.written
	c.skipUse, c.written = root, path
	x := c.expr(node)
	c.skipUse, c.written = outer, outerPlace
	if c.behindRaw(node) != 0 && c.tree.Node(root).Kind == syntax.NodeIdent {
		// A store through a raw pointer, `p.f = v` or `s.p.f = v`, reads the pointer
		// to find the storage, as `(*p).f = v` does: the variable at the bottom
		// holds nothing of what is written, and is used.
		if obj := c.info.Ref[root]; obj != 0 && c.info.Objects[obj].Kind == ObjVar && c.info.Objects[obj].Func != -1 {
			c.info.Objects[obj].Used = true
		}
	}
	return x
}

// entryInPlace reports a write to part of a map entry, as in `m[k].x = 1`. It says
// whether it did: node selects from, or indexes, the entry x.
func (c *checker) entryInPlace(node int32, x operand) bool {
	if x.mode != modeMapEntry {
		return false
	}
	onPath := false
	for _, p := range c.written {
		onPath = onPath || p == node
	}
	if !onPath {
		return false
	}
	entry := c.text(c.tree.Node(node).A)
	if T := &c.info.Types; T.IsShared(x.typ) || c.wraps(x.typ) && T.IsShared(T.Elem(T.Underlying(x.typ))) {
		c.sharedEntry(node, entry)
		return true
	}
	inside := "e" + strings.TrimPrefix(c.text(node), entry)
	c.report(diag.Diagnostic{
		Code:    diag.NotAssignable,
		Message: "part of the map entry `" + entry + "` cannot be assigned: the key may be missing",
		Primary: diag.Label{Span: c.span(node), Text: "this writes into an entry that may not be there"},
		Notes:   []string{"a map has an entry only for the keys it holds, so a place inside an entry is reached through a borrow of the entry, which says what happens when the key is missing"},
		Help: []string{
			"to change the entry in place, borrow it: `if e := &" + entry + " { " + inside + " = ... }`",
			"or build the new value and store it whole: `" + entry + " = ...`",
		},
	})
	return true
}

// place checks that an operand can be written to. action says what the statement does,
// for the message about a read only parameter.
func (c *checker) place(x *operand, node int32, action string) bool {
	switch x.mode {
	case modeInvalid:
		return false
	case modeVar, modeMapEntry:
		if c.sealed(x.root, node) {
			c.frozen(node, x.root, action)
			x.mode = modeInvalid
			return false
		}
		if c.heldByLoop(node, *x) {
			x.mode = modeInvalid
			return false
		}
		if or := c.lostOn(node); or != 0 {
			c.lostWritten(node, or, action)
			x.mode = modeInvalid
			return false
		}
		if c.ofCopy(x.root) {
			c.receiverWritten(node, 0)
		}
		c.wrote(x.root, node)
		return true
	}
	switch call := c.strip(node); {
	case c.tree.Node(call).Kind != syntax.NodeCall:
		c.notAssignable(node, *x)
	case c.lendsMaybe(call):
		c.optionalNotLent(node, call)
	case !c.lendsBroken(call):
		c.notAssignable(node, *x)
	}
	x.mode = modeInvalid
	return false
}

// lendsBroken reports whether a call is one of a function that lends a place, and gives none
// all the same: what is wrong with the call has been reported.
func (c *checker) lendsBroken(call int32) bool {
	of := c.info.Calls[call]
	if of.Kind != CallFunc && of.Kind != CallMethod || c.info.Implicit[call] != 0 {
		return false
	}
	f := c.info.Funcs[of.Func]
	return c.info.Source(f) != 0 && c.info.Lends(f) && !f.Fails && c.info.Types.Lends(f.Sig, 0)&types.LendsMaybe == 0
}

// lendsMaybe reports whether a call is one of a function that lends a place or nothing, as
// `At` of an `arena.Table` does.
func (c *checker) lendsMaybe(call int32) bool {
	of := c.info.Calls[call]
	if of.Kind != CallFunc && of.Kind != CallMethod || len(c.info.Funcs[of.Func].Results) != 1 {
		return false
	}
	f := c.info.Funcs[of.Func]
	return c.info.Source(f) != 0 && c.info.Lends(f) && (f.Fails || c.info.Types.Lends(f.Sig, 0)&types.LendsMaybe != 0)
}

// notAssignable reports an expression on the left of an assignment that is not a place.
func (c *checker) notAssignable(node int32, x operand) {
	T := &c.info.Types
	inner := c.strip(node)
	n := c.tree.Node(inner)
	if cursor := c.cursorRead(inner); cursor != 0 {
		c.throughWritten(node, cursor, "`"+c.text(node)+"` is assigned")
		return
	}
	if by := c.sharedOn(node); by != 0 && x.mode != modeConst {
		// Of a value that no variable holds: other owners may read what this one shares.
		c.sharedWritten(node, by, "`"+c.text(node)+"` is assigned")
		return
	}
	d := diag.Diagnostic{
		Code:    diag.NotAssignable,
		Message: "`" + c.text(node) + "` cannot be assigned to",
		Primary: diag.Label{Span: c.span(node), Text: "not a variable, a field of one, an element or a map entry"},
	}
	switch {
	case c.address(inner) != 0 || x.mode == modeConst && n.Kind == syntax.NodeIdent && c.info.Ref[inner] != 0:
		o := c.info.Objects[c.info.Ref[inner]]
		o.Name = c.asWritten(c.info.Ref[inner])
		d.Message = "`" + o.Name + "` is a constant and cannot be assigned to"
		d.Primary.Text = "a constant keeps its value"
		switch {
		case c.foreign(c.info.Ref[inner]):
			d.Related = []diag.Label{{Span: c.span(o.Ident), Text: "`" + o.Name + "` is declared as a constant here, in package `" + c.info.Packages[o.Pkg].Path + "`"}}
		case o.Ident != 0:
			d.Related = []diag.Label{{Span: c.span(o.Ident), Text: "`" + o.Name + "` is declared as a constant here"}}
			d.Help = []string{"declare `" + o.Name + "` with `var` if it has to change"}
		}
	case x.mode == modeConst:
		d.Primary.Text = "this is a constant"
	case n.Kind == syntax.NodeIndex && T.Under(c.info.TypeOf[n.A]) == types.KindString:
		d.Message = "`" + c.text(node) + "` cannot be assigned to: a string cannot be changed in place"
		d.Primary.Text = "this is one byte of a string"
		d.Help = []string{"to change bytes, work on a slice of them: `b := []byte(" + c.text(n.A) + ")`"}
	case x.mode == modeFunc:
		d.Primary.Text = "this is a function"
	case x.mode == modeType:
		d.Primary.Text = "this is a type"
	case x.mode == modeBuiltin:
		d.Primary.Text = "this is a builtin function"
		c.sharedResult(&d, inner)
	case n.Kind == syntax.NodeCall:
		d.Primary.Text = "the result of a call is a value, not a place"
	case n.Kind == syntax.NodeSelector || n.Kind == syntax.NodeIndex || n.Kind == syntax.NodeOr:
		if or := c.foundOn(inner); or != 0 {
			// Under another name of its type, which makes it no place.
			c.foundWritten(node, or, "`"+c.text(node)+"` is assigned")
			return
		}
		if or := c.lostOn(inner); or != 0 {
			c.lostWritten(node, or, "`"+c.text(node)+"` is assigned")
			return
		}
		d.Primary.Text = "this is part of a value that no variable holds"
		if n.Kind == syntax.NodeOr {
			d.Primary.Text = "this is a value that no variable holds"
		}
		d.Notes = []string{"the value is gone when the statement ends, so nothing could read what was assigned"}
		base := c.lentIn(inner)
		if or := c.tree.Node(base); or.Kind == syntax.NodeOr && c.rootOf(or.A) != 0 {
			// What an optional in a variable holds, copied out of it by the `or`.
			d.Primary.Text = "this is part of a copy that the `or` made"
			if base == inner {
				d.Primary.Text = "this is a copy that the `or` made"
			}
			d.Help = []string{"to change the value where it is, declare a local variable for the borrow, `v := &" + c.unwrappedText(base) + "` with a block that leaves, and assign through `v`"}
		}
	}
	c.report(d)
}

// target checks one expression on the left of `=`. The second result is true for the
// blank name, which takes any value.
func (c *checker) target(node int32) (operand, bool) {
	inner := c.strip(node)
	if n := c.tree.Node(inner); n.Kind == syntax.NodeIdent && c.tree.Name(inner) == "_" {
		return invalid(), true
	}
	if c.tree.Node(inner).Kind == syntax.NodeIdent {
		if obj := c.lookup(c.tree.Name(inner)); obj != 0 && c.info.Objects[obj].Kind == ObjVar {
			if o := c.info.Objects[obj]; o.Lit != 0 {
				// A variable that is given another function is not one that only
				// holds the literal it was declared from: it owns its function value.
				c.escapeHow = "`" + o.Name + "` is given another function here, so it owns its function value, and the literal it was declared from owns what it captures"
				c.escape(o.Lit-1, node)
				c.escapeHow = ""
			}
			c.escapeHow = "`" + c.info.Objects[obj].Name + "` is given another function here, so it owns its function value"
			c.unbind(obj, node)
			c.escapeHow = ""
			if o := c.info.Objects[obj]; len(o.Lenders) > 0 {
				c.carriedAssigned(node, obj)
				return invalid(), false
			}
		}
	}
	if c.tree.Node(inner).Kind == syntax.NodeCall {
		c.opens = inner
	}
	x := c.lhs(node)
	c.opens = 0
	if x.mode == modeInvalid {
		return x, false
	}
	if c.tree.Node(inner).Kind == syntax.NodeCall && c.info.Aux[inner] == CallOpened {
		c.optionalNotLent(node, inner)
		return invalid(), false
	}
	if c.receiverRenewed(node, "this assigns `"+c.text(node)+"` as a whole") {
		return invalid(), false
	}
	if !c.place(&x, node, "`"+c.text(node)+"` is assigned") {
		return x, false
	}
	return x, false
}

// wholeWindow reports an assignment to an `inout` parameter that is a slice: a window
// of the caller's slice, whose elements can be written and whose length cannot change.
// The window that a call lends is no other: what was assigned would be lost with it.
func (c *checker) wholeWindow(l int32, x operand, value int32) bool {
	inner := c.strip(l)
	if x.window && c.lentAt(inner) != 0 {
		c.lentWindowGiven(l, inner)
		return true
	}
	if c.tree.Node(inner).Kind != syntax.NodeIdent || x.root == 0 {
		return false
	}
	o := c.info.Objects[x.root]
	if !o.Param || o.Mode != types.ModeInout || o.Whole || c.info.Types.Under(o.Type) != types.KindSlice {
		return false
	}
	if vn := c.tree.Node(c.strip(value)); value != 0 && vn.Kind == syntax.NodeSlice && vn.B != 0 && c.samePlace(l, vn.A) {
		// `w = w[1:]`: the function walks the slice. The word `var` would not help:
		// a slice that owns its elements does not give up the ones at its start.
		// `w = w[:n]` drops elements at the end, which `inout var` allows.
		c.report(diag.Diagnostic{
			Code:    diag.WindowLength,
			Message: "`" + o.Name + "` is a window of the caller's slice, and cannot be made shorter where it is",
			Primary: diag.Label{Span: c.span(l), Text: "this would change the length of the caller's slice"},
			Related: []diag.Label{{Span: c.span(o.Ident), Text: "`" + o.Name + "` is an `inout` slice: its elements can be written, its length cannot change"}},
			Notes:   []string{"an `inout` slice stands for what the caller lent, a slice or a part of one: its length is the caller's, and the function sees it and does not change it"},
			Help:    []string{"to walk the slice, keep a window of your own: `rest := " + o.Name + "` before the loop, then `rest = rest[" + c.cutText(c.strip(value)) + "]`; `" + o.Name + "` stays as the caller lent it"},
		})
		return true
	}
	if o.Loop {
		// A variable of a loop over a function: the slice is lent by that function,
		// which is where the word `var` would have to be written.
		t := c.typeName(o.Type)
		c.report(diag.Diagnostic{
			Code:    diag.WindowLength,
			Message: "`" + o.Name + "` is a window of a slice that the loop was lent, and cannot be given another value",
			Primary: diag.Label{Span: c.span(l), Text: "this would change the length of the slice that `" + o.Name + "` is in this turn"},
			Related: []diag.Label{{Span: c.span(o.Ident), Text: "the function that the loop ranges over lends `" + o.Name + "` as an `inout` slice: its elements can be written, its length cannot change"}},
			Notes:   []string{"an `inout` slice is a window: what is lent may be a part of a slice, as in `&buf[4:]`, and a part cannot grow or shrink. A slice that is declared `inout var` is lent as the variable that owns it, and its length may change"},
			Help:    []string{"to assign the elements, write them one by one, as in `" + o.Name + "[0] = ...`", "or let the function lend the variable that owns the slice: it declares the parameter of `yield` as `inout var " + t + "`"},
		})
		return true
	}
	note, help := c.lengthHelp(x.root)
	c.wantsVar(diag.Diagnostic{
		Code:    diag.WindowLength,
		Message: "`" + o.Name + "` is a window of the caller's slice, and cannot be given another value",
		Primary: diag.Label{Span: c.span(l), Text: "this would change the length of the caller's slice"},
		Related: []diag.Label{{Span: c.span(o.Ident), Text: "`" + o.Name + "` is an `inout` slice: its elements can be written, its length cannot change"}},
		Notes:   []string{note},
		Help:    []string{help},
	}, x.root)
	return true
}

// cutText returns the bounds of a slice expression as they are written: `1:` for
// `w[1:]`.
func (c *checker) cutText(node int32) string {
	n := c.tree.Node(node)
	text := c.text(node)
	if base := c.span(n.A).End - c.span(node).Start; base >= 0 && base+2 <= len(text) {
		return text[base+1 : len(text)-1]
	}
	return "1:"
}

// lengthHelp returns the note and the help for a function that wants to change the
// length of a slice it takes by `inout`. The first way out, declaring it `inout var`,
// is added when the message is reported.
func (c *checker) lengthHelp(obj int32) (string, string) {
	o := c.info.Objects[obj]
	t := c.typeName(o.Type)
	note := "an `inout` slice is a window: the caller may have lent a part of a slice, as in `&buf[4:]`, and a part cannot grow or shrink. A slice that is declared `inout var` is lent as the variable that owns it, and the function may change its length"
	if c.what(obj) == "receiver" {
		return note, "to do without `var`, the method takes the slice over and returns the new one: `func (" + o.Name + " sink " + t + ") ...(...) " + t + "`; the caller writes `x = x.m(...)`"
	}
	return note, "to do without `var`, the function takes the slice over and returns the new one, as `append` does: `func ...(" + o.Name + " sink " + t + ") " + t + "`; the caller writes `x = f(x)`"
}

// wantVar is a message about a slice parameter or receiver that is declared `inout`
// and would have to be `inout var`.
type wantVar struct {
	obj int32
	d   diag.Diagnostic
}

// wantsVar holds a message back until every call of the program has been checked.
func (c *checker) wantsVar(d diag.Diagnostic, obj int32) {
	c.wanted = append(c.wanted, wantVar{obj: obj, d: d})
}

// modeOf returns where the word `inout` of a parameter or a receiver ends, whether
// the parameter is the only one its mode applies to, and its type as it is written.
func (c *checker) modeOf(obj int32) (int, bool, string) {
	o := c.info.Objects[obj]
	written := c.typeName(o.Type)
	if o.Func < 0 || o.Ident == 0 {
		return 0, false, written
	}
	f := c.info.Funcs[o.Func]
	if f.Decl == 0 {
		return 0, false, written
	}
	decl := c.tree.Node(f.Decl)
	from, to, alone := 0, 0, false
	if f.Recv == obj && decl.D != 0 {
		recv := c.tree.Node(decl.D)
		from, to, alone, written = c.span(recv.A).End, c.span(recv.B).Start, true, c.text(recv.B)
	} else {
		sig := c.tree.Node(decl.B)
		for i := 0; i < c.tree.ListLen(sig.A); i++ {
			g := c.tree.Node(c.tree.ListAt(sig.A, i))
			for k := 0; k < c.tree.ListLen(g.A); k++ {
				if c.tree.ListAt(g.A, k) == o.Ident {
					count := c.tree.ListLen(g.A)
					from, to, alone, written = c.span(c.tree.ListAt(g.A, count-1)).End, c.span(g.B).Start, count == 1, c.text(g.B)
				}
			}
		}
	}
	at := strings.Index(c.tree.File.Text[from:to], "inout")
	if to == 0 || at < 0 {
		return 0, false, written
	}
	return from + at + len("inout"), alone, written
}

// canBeWhole reports whether a slice parameter or receiver that is declared `inout`
// can be declared `inout var` with nothing else in the program to change: no call
// lends it a window, and its function is written under no other type, as a function
// value or as a method that an interface may ask for.
func (c *checker) canBeWhole(obj int32) bool {
	o := c.info.Objects[obj]
	if o.Func < 0 {
		return false
	}
	f := c.info.Funcs[o.Func]
	if f.Abstract || f.Lit || c.asValue[o.Func] {
		return false
	}
	if _, lent := c.windowLent[obj]; lent {
		return false
	}
	if _, lent := c.calledLent[obj]; lent {
		return false
	}
	if _, lent := c.narrowLent[obj]; lent {
		return false
	}
	if _, lent := c.loopLent[obj]; lent {
		return false
	}
	if _, kept := c.kept[obj]; kept {
		return false
	}
	if f.Method && c.listsMethod(f.Name) {
		return false
	}
	_, alone, _ := c.modeOf(obj)
	return alone
}

// listsMethod reports whether an interface of the program lists a method of a name.
func (c *checker) listsMethod(name string) bool {
	for _, g := range c.info.Funcs {
		if g.Abstract && !g.Value && g.Name == name {
			return true
		}
	}
	return false
}

// wantedVars reports the messages that were held back, each with the first way out:
// the word `var`, as a fix where the program compiles with it, and as help otherwise.
// One word mends every such use of a parameter, so the first use is the one reported.
func (c *checker) wantedVars() {
	told := map[int32]bool{}
	for _, w := range c.wanted {
		if told[w.obj] {
			continue
		}
		told[w.obj] = true
		d := w.d
		o := c.info.Objects[w.obj]
		c.from(o.Ident)
		what := c.what(w.obj)
		at, _, written := c.modeOf(w.obj)
		switch {
		case c.info.Types.CalledUnder(o.Type) && at != 0 && c.canBeWhole(w.obj):
			d.Fixes = append(d.Fixes, diag.Fix{Span: source.Span{Start: at, End: at}, Replacement: " var", Text: "declare the " + what + " `inout var`: it is then lent the variable that holds the function value"})
		case c.info.Types.CalledUnder(o.Type):
			help := []string{"declare the " + what + " `" + o.Name + " inout var " + written + "`, and lend it a variable that holds the function value at every call"}
			// A place of another type is the first thing to say: `var` would not take it
			// in any case.
			if lent, ok := c.narrowLent[w.obj]; ok {
				d.Related = append(d.Related, diag.Label{Span: lent, Text: "`" + o.Name + "` is lent a place of another function type here, which an `inout var` " + what + " does not take: with `var`, what is lent has to be a variable of type `" + written + "`"})
			} else if lent, ok := c.calledLent[w.obj]; ok {
				d.Related = append(d.Related, diag.Label{Span: lent, Text: "`" + o.Name + "` is lent a function value here that borrows, or is itself only lent, which an `inout var` " + what + " does not take as it is"})
			} else if f := c.info.Funcs[o.Func]; o.Func >= 0 && c.asValue[o.Func] {
				help[0] += "; `" + f.Name + "` is also used as a function value, and the function type it is used as has to say `inout var` too"
			} else if o.Func >= 0 && f.Method && c.listsMethod(f.Name) {
				help[0] += "; an interface that lists `" + f.Name + "` has to say `inout var` there too"
			}
			help = append(help, d.Help...)
			d.Help = help
		case at != 0 && o.Func >= 0 && c.lentByLock(o.Func) != "":
			d.Help = []string{}
			d.Fixes = append(d.Fixes, diag.Fix{Span: source.Span{Start: at, End: at}, Replacement: " var", Text: "declare the " + what + " `inout var`: the lock lends the variable that owns the slice"})
		case at != 0 && c.canBeWhole(w.obj):
			d.Fixes = append(d.Fixes, diag.Fix{Span: source.Span{Start: at, End: at}, Replacement: " var", Text: "declare the " + what + " `inout var`: it is then lent the variable that owns the slice"})
		default:
			first := "declare the " + what + " `" + o.Name + " inout var " + written + "`, and lend it the variable that owns the slice at every call"
			if lent, ok := c.windowLent[w.obj]; ok {
				d.Related = append(d.Related, diag.Label{Span: lent, Text: "this call lends `" + o.Name + "` a window, which an `inout var` " + what + " does not take"})
			} else if lent, ok := c.loopLent[w.obj]; ok {
				d.Related = append(d.Related, diag.Label{Span: lent, Text: "this call lends `" + o.Name + "` a slice inside a loop that ranges over it, which an `inout var` " + what + " does not allow: the loop would have to count"})
			} else if kept, ok := c.kept[w.obj]; ok {
				d.Related = append(d.Related, diag.Label{Span: kept, Text: "`" + o.Name + "` is given to a variable here as a window, which an `inout var` " + what + " is not: a window of it is written `" + o.Name + "[:]`"})
			}
			help := []string{first}
			help = append(help, d.Help...)
			d.Help = help
		}
		c.report(d)
	}
}

// takesOwner checks a place on the left of an assignment that takes one of the values
// of a call: such a value owns what it holds, so a variable that holds a window cannot
// take it. value is the call, and at says which of its values it is.
func (c *checker) takesOwner(l int32, x operand, value int32, at int) bool {
	return c.takesOwned(l, x, value, "result "+strconv.Itoa(at+1)+" of `"+c.text(value)+"`")
}

// takesOwned is takesOwner for any value that no variable holds yet: what a loop takes out of what it
// ranges over, say. what names it, and value is the node that a message about it points at.
func (c *checker) takesOwned(l int32, x operand, value int32, what string) bool {
	inner := c.strip(l)
	if c.wholeWindow(l, x, 0) {
		return true
	}
	if c.tree.Node(inner).Kind != syntax.NodeIdent || x.root == 0 {
		return false
	}
	o := c.info.Objects[x.root]
	if o.undecided {
		c.info.Objects[x.root].undecided = false
	}
	if !o.Window {
		return false
	}
	if o.Stands {
		// The value is written to the place the variable stands for.
		c.stood = append(c.stood, stoodUse{obj: x.root, node: inner})
		return false
	}
	c.kindMismatch(l, x.root, operand{mode: modeValue, typ: o.Type, node: value}, value, what)
	return true
}

// readWindow reports whether the left side of an assignment is a variable that holds a window
// to read through, and that stands for no place.
func (c *checker) readWindow(l int32) bool {
	l = c.strip(l)
	if c.tree.Node(l).Kind != syntax.NodeIdent {
		return false
	}
	o := c.info.Objects[c.lookup(c.tree.Name(l))]
	return o.Kind == ObjVar && o.Window && o.ReadOnly && !o.Param && !o.Stands
}

// contextOf names the left side of an assignment for a message about types, and
// returns the node that declares it when it is a plain variable.
func (c *checker) contextOf(node int32) (string, int32) {
	inner := c.strip(node)
	if c.tree.Node(inner).Kind == syntax.NodeIdent && c.info.Ref[inner] != 0 {
		obj := c.info.Ref[inner]
		o := c.info.Objects[obj]
		return c.what(obj) + " `" + o.Name + "`", o.Ident
	}
	return "`" + c.text(node) + "`", 0
}

// ---- Assignments

func (c *checker) assignment(node int32) {
	T := &c.info.Types
	n := c.tree.Node(node)
	nl, nr := c.tree.ListLen(n.A), c.tree.ListLen(n.B)
	switch {
	case nl == nr:
		if nl == 2 && n.Op == syntax.Assign && c.exchange == 0 && c.exchanges(node) {
			c.exchange, c.exchangeSaid = node, false
			defer func() { c.exchange = 0 }()
		}
		for i := 0; i < nl; i++ {
			c.assignOne(c.tree.ListAt(n.A, i), c.tree.ListAt(n.B, i))
		}
	case nr == 1:
		value := c.tree.ListAt(n.B, 0)
		c.ask(value, askTwo, n.A)
		x, rewritten := c.severalFrom(node, n, value)
		if rewritten {
			c.assignment(node)
			return
		}
		lefts := []operand{}
		blanks := []bool{}
		for i := 0; i < nl; i++ {
			if l := c.tree.ListAt(n.A, i); x.mode == modeValue && c.readWindow(l) {
				// It takes no value that owns anything, also where it is made with `&`.
				c.takesOwner(l, c.lhs(l), value, i)
				lefts = append(lefts, invalid())
				blanks = append(blanks, false)
				continue
			}
			left, blank := c.target(c.tree.ListAt(n.A, i))
			lefts = append(lefts, left)
			blanks = append(blanks, blank)
		}
		if !c.several(&x, n.A, value, "place") {
			return
		}
		for i := 0; i < nl; i++ {
			if blanks[i] || lefts[i].mode == modeInvalid || c.takesOwner(c.tree.ListAt(n.A, i), lefts[i], value, i) || c.lentInterface(c.tree.ListAt(n.A, i), lefts[i], "given another value") {
				continue
			}
			context, decl := c.contextOf(c.tree.ListAt(n.A, i))
			c.assignable(T.At(x.typ, i), lefts[i].typ, value, i, "result "+strconv.Itoa(i+1)+" of `"+c.text(value)+"`", context, decl)
		}
	default:
		c.countMismatch(n.A, n.B, "place", false)
		for i := 0; i < nl; i++ {
			c.target(c.tree.ListAt(n.A, i))
		}
		for i := 0; i < nr; i++ {
			x := c.expr(c.tree.ListAt(n.B, i))
			c.single(&x)
			c.defaultType(&x)
		}
		return
	}
	if nl > 1 && n.Op == syntax.Assign && !(c.exchange == node && c.exchangeSaid) {
		// Not where `swap` is offered for the statement: it finds both places first.
		c.reachedThroughTarget(node)
	}
}

// exchanges reports whether an assignment of two places exchanges their values, as
// `a, b = b, a` does, with no call in either place. Its names are not resolved yet, so
// the places are compared as they are written: in one statement a name means one thing.
func (c *checker) exchanges(node int32) bool {
	n := c.tree.Node(node)
	l0, l1 := c.tree.ListAt(n.A, 0), c.tree.ListAt(n.A, 1)
	r0, r1 := c.tree.ListAt(n.B, 0), c.tree.ListAt(n.B, 1)
	return c.settledPlace(l0) && c.settledPlace(l1) && c.writtenAlike(l0, r1) && c.writtenAlike(l1, r0) && !c.writtenAlike(l0, l1)
}

// settledPlace reports whether an expression makes no call but of the predeclared `len`
// and `cap`, as `rows[len(rows)-1]`, so that it means the same wherever it stands in one
// statement.
func (c *checker) settledPlace(node int32) bool {
	n := c.tree.Node(node)
	if n.Kind == syntax.NodeCall {
		name := c.strip(n.A)
		if c.tree.Node(name).Kind != syntax.NodeIdent || c.tree.ListLen(n.B) != 1 {
			return false
		}
		o := c.info.Objects[c.lookup(c.tree.Name(name))]
		return o.Kind == ObjBuiltin && (o.Builtin == BuiltinLen || o.Builtin == BuiltinCap) && c.settledPlace(c.tree.ListAt(n.B, 0))
	}
	for _, child := range c.tree.Children(node) {
		if !c.settledPlace(child) {
			return false
		}
	}
	return !c.receives(node)
}

// writtenAlike reports whether two expressions are written alike: the same operations
// on the same names and literals, whatever the spaces and parentheses.
func (c *checker) writtenAlike(a int32, b int32) bool {
	a, b = c.strip(a), c.strip(b)
	na, nb := c.tree.Node(a), c.tree.Node(b)
	if na.Kind != nb.Kind || na.Op != nb.Op || na.Flag != nb.Flag {
		return false
	}
	ca, cb := c.tree.Children(a), c.tree.Children(b)
	if len(ca) != len(cb) {
		return false
	}
	if len(ca) == 0 {
		return c.tree.Text(a) == c.tree.Text(b)
	}
	for i := range ca {
		if !c.writtenAlike(ca[i], cb[i]) {
			return false
		}
	}
	return true
}

// reachedThroughTarget reports an assignment to several places of which a later one
// is found through something an earlier one assigns (ruling of 2026-12-13): an element
// of a slice, an entry of a map, what a pointer owns or what a borrow refers to. The
// places are assigned from left to right, so the later one would be found through the
// new value, where Go finds every place before it stores anything.
func (c *checker) reachedThroughTarget(node int32) {
	T := &c.info.Types
	n := c.tree.Node(node)
	nl, nr := c.tree.ListLen(n.A), c.tree.ListLen(n.B)
	for j := 1; j < nl; j++ {
		later := c.strip(c.tree.ListAt(n.A, j))
		for x := later; ; {
			nx := c.tree.Node(x)
			if nx.Kind != syntax.NodeIndex && nx.Kind != syntax.NodeSelector && !(nx.Kind == syntax.NodeUnary && nx.Op == syntax.Mul) {
				break
			}
			p := c.strip(nx.A)
			pt := c.info.TypeOf[p]
			for i := 0; i < j; i++ {
				earlier := c.strip(c.tree.ListAt(n.A, i))
				// A borrow that the statement gives another place is compared as the
				// variable it is. Every other place is compared as the place it is
				// when the borrows it is written through are followed to what they
				// stand for: `row = v` assigns `grid[0]` after `row := &grid[0]`.
				var from, to reach
				if c.tree.Node(earlier).Kind == syntax.NodeIdent && nl == nr && c.isBorrow(c.tree.ListAt(n.B, i)) {
					if !c.assigns(earlier, p) {
						continue
					}
				} else {
					from, to = c.reachOf(earlier), c.reachOf(p)
					if !from.covers(to) {
						continue
					}
				}
				through := ""
				switch {
				case pt == types.Invalid:
				case nx.Kind == syntax.NodeIndex && T.Under(pt) == types.KindSlice:
					through = "an element of the slice `" + c.text(p) + "`"
				case nx.Kind == syntax.NodeIndex && T.Under(pt) == types.KindMap:
					through = "an entry of the map `" + c.text(p) + "`"
				case nx.Kind == syntax.NodeUnary, T.Under(pt) == types.KindPointer:
					through = "part of what the pointer `" + c.text(p) + "` owns"
				case nl == nr && c.tree.Node(p).Kind == syntax.NodeIdent && c.samePlace(earlier, p) && c.isBorrow(c.tree.ListAt(n.B, i)) && c.info.Ref[p] != 0 && c.info.Objects[c.info.Ref[p]].Borrow:
					through = "part of what the borrow `" + c.text(p) + "` refers to"
				}
				if through == "" {
					continue
				}
				d := diag.Diagnostic{
					Code:    diag.ReachedThroughTarget,
					Message: "`" + c.text(later) + "` is found through `" + c.text(p) + "`, which the same statement assigns",
					Primary: diag.Label{Span: c.span(later), Text: "this is " + through},
					Related: []diag.Label{{Span: c.span(earlier), Text: "`" + c.text(earlier) + "` is given another value here, before `" + c.text(later) + "` is found"}},
					Notes:   []string{"the places on the left of one assignment are assigned from left to right, so `" + c.text(later) + "` would be found through the new value. In Go every place is found before anything is stored, and the statement would write through the old one; where the old value is a slice that the variable owns, it is freed by then. cb refuses the statement in place of giving it another meaning"},
				}
				if from.via != 0 || to.via != 0 {
					// The two statements of the fix would write to the place while a
					// borrow of it may still be used, which the aliasing rule refuses.
					if from.via != 0 {
						d.Related = append(d.Related, c.standsLabel(from, later))
					}
					if to.via != 0 && (from.via == 0 || c.info.Ref[to.via] != c.info.Ref[from.via]) {
						d.Related = append(d.Related, c.standsLabel(to, later))
					}
					d.Help = []string{"write one statement for each place, in the order that is meant"}
				} else if c.splits(node, i, j) {
					first := c.text(later) + " = " + c.text(c.tree.ListAt(n.B, j))
					second := c.text(earlier) + " = " + c.text(c.tree.ListAt(n.B, i))
					d.Fixes = []diag.Fix{{Span: c.span(node), Replacement: first + "\n" + c.indentOf(node) + second, Text: "write two statements: this order writes through `" + c.text(p) + "` as it is before the statement, which is what Go does"}}
				} else {
					d.Help = []string{"write one statement for each place, in the order that is meant"}
				}
				c.report(d)
				return
			}
			x = p
		}
	}
}

// reach is a place as an assignment to several places compares it with another: the
// variable it is part of and the steps from there, with every borrow it is written
// through followed to the place that borrow stands for.
type reach struct {
	// root is the variable, an object; 0 when it is not known, since a borrow on
	// the way is given another place somewhere, and -1 for what is no place of a
	// variable.
	root int32
	// path holds the steps: `.name;` for a field, `[];` for an element or an entry,
	// whatever its index, and `*;` for what a pointer owns.
	path string
	// loose is set when the steps are not known: the place is some part of root.
	loose bool
	// via is the borrow the place is written through, an identifier, and again
	// the place where that borrow is given another place; 0 when there is none.
	via   int32
	again int32
	// from is a borrow whose own place is not known, an object, and tail the steps from
	// there: a borrow stands for one place while a statement runs, so two places that are
	// written through it are compared from there. from is 0 where the steps are not known.
	from int32
	tail string
	// text is the place as the program would write it without a borrow.
	text string
}

// step returns the place that is one step further than r.
func (r reach) step(s string) reach {
	r.path, r.tail = r.path+s, r.tail+s
	return r
}

// anchored returns the place that the borrow obj stands for, where the steps to it are not
// known: what is written through the borrow is compared from there.
func (r reach) anchored(obj int32) reach {
	if r.loose && r.from == 0 {
		r.from, r.tail = obj, ""
	}
	return r
}

// covers reports whether an assignment to the place may change what the expression
// that p describes yields: the two are one place, or p is found through it. A place
// that is not known covers every other; one that is found through a borrow which is
// not known is covered by such a place only, since a write to what that borrow stands
// for, made any other way while it is in use, is refused by the aliasing rule. Two places
// that are written through one such borrow are compared from there.
func (r reach) covers(p reach) bool {
	switch {
	case r.from != 0 && r.from == p.from:
		return strings.HasPrefix(p.tail, r.tail)
	case r.root < 0 || p.root < 0:
		return false
	case r.root == 0:
		return true
	case r.root != p.root:
		return false
	}
	return r.loose || p.loose || strings.HasPrefix(p.path, r.path)
}

// reachOf describes the place an expression names.
func (c *checker) reachOf(node int32) reach {
	T := &c.info.Types
	node = c.strip(node)
	n := c.tree.Node(node)
	switch {
	case n.Kind == syntax.NodeIdent:
		obj := c.info.Ref[node]
		if obj == 0 {
			return reach{root: -1}
		}
		o := &c.info.Objects[obj]
		if o.Kind != ObjVar || !(o.Borrow || o.Window && o.Stands) {
			return reach{root: obj, text: o.Name}
		}
		if at := c.givenPlace(o.Name); at != 0 {
			return reach{loose: true, via: node, again: at}.anchored(obj)
		}
		if o.From != 0 {
			if r := c.reachOf(o.From); r.root >= 0 {
				if r.via == 0 || r.again == 0 {
					r.via = node
				}
				return r.anchored(obj)
			}
		}
		if o.Source != 0 {
			return reach{root: o.Source, loose: true, via: node}.anchored(obj)
		}
		return reach{root: obj, text: o.Name}
	case n.Kind == syntax.NodeUnary && n.Op == syntax.And:
		return c.reachOf(n.A)
	case n.Kind == syntax.NodeUnary && n.Op == syntax.Mul:
		r := c.reachOf(n.A).step("*;")
		r.text = "*" + r.text
		return r
	case n.Kind == syntax.NodeSelector:
		r := c.reachOf(n.A)
		if T.Points(c.info.TypeOf[c.strip(n.A)]) {
			r = r.step("*;")
		}
		r = r.step("." + c.tree.Name(n.B) + ";")
		r.text = operandText(r.text) + "." + c.tree.Name(n.B)
		return r
	case n.Kind == syntax.NodeIndex:
		r := c.reachOf(n.A).step("[];")
		r.text = operandText(r.text) + "[" + c.text(n.B) + "]"
		return r
	case n.Kind == syntax.NodeSlice:
		r := c.reachOf(n.A)
		r.loose, r.from = true, 0
		return r
	}
	return reach{root: -1}
}

// standsLabel words the label that says which place a borrow stands for, for a place
// of an assignment to several places that is written through the borrow.
func (c *checker) standsLabel(r reach, later int32) diag.Label {
	o := &c.info.Objects[c.info.Ref[r.via]]
	switch {
	case r.again != 0:
		return diag.Label{Span: c.span(r.again), Text: "`" + o.Name + "` is given another place here, so the compiler does not follow which place it stands for: it is taken for one that `" + c.text(later) + "` is found through"}
	case r.loose:
		return diag.Label{Span: c.span(o.Ident), Text: "`" + o.Name + "` stands for a part of `" + c.info.Objects[r.root].Name + "` from here on: what is assigned through it is assigned there"}
	}
	stands, written := c.reachOf(r.via).text, "`"+c.text(c.lent(o.From))+"`"
	if stands != c.text(c.lent(o.From)) && stands != "" {
		written += ", which is `" + stands + "`,"
	}
	return diag.Label{Span: c.span(o.Ident), Text: "`" + o.Name + "` stands for " + written + " from here on: what is assigned through it is assigned there"}
}

// operandText puts the text of a place in parentheses where a step written after it
// would bind to a part of it.
func operandText(text string) string {
	if strings.HasPrefix(text, "*") {
		return "(" + text + ")"
	}
	return text
}

// lent returns what is written after the `&` of a value, or the value where there is
// none.
func (c *checker) lent(node int32) int32 {
	node = c.strip(node)
	if n := c.tree.Node(node); n.Kind == syntax.NodeUnary && n.Op == syntax.And {
		return c.strip(n.A)
	}
	return node
}

// givenPlace returns a place where the function around the code being checked gives a
// borrow of a name another place, `u = &other`, or 0. A function literal is judged with
// the function it is written in.
func (c *checker) givenPlace(name string) int32 {
	fi := c.outermost()
	if fi < 0 {
		return 0
	}
	return c.placeGivenBelow(c.info.Funcs[fi].Decl, name)
}

func (c *checker) placeGivenBelow(node int32, name string) int32 {
	n := c.tree.Node(node)
	if n.Kind == syntax.NodeAssign && n.Op == syntax.Assign {
		left, right := c.tree.ListLen(n.A), c.tree.ListLen(n.B)
		for i := 0; i < left && left == right; i++ {
			l := c.strip(c.tree.ListAt(n.A, i))
			if c.tree.Node(l).Kind == syntax.NodeIdent && c.tree.Name(l) == name && c.isBorrow(c.tree.ListAt(n.B, i)) {
				return l
			}
		}
	}
	for _, child := range c.tree.Children(node) {
		if at := c.placeGivenBelow(child, name); at != 0 {
			return at
		}
	}
	return 0
}

// assigns reports whether an assignment to the place target may change what the
// expression p yields: the two are one place, or p is found through target. Two
// elements of one slice are taken for one.
func (c *checker) assigns(target int32, p int32) bool {
	if n := c.tree.Node(target); n.Kind == syntax.NodeIdent && c.tree.Name(target) == "_" {
		return false
	}
	for {
		if c.alike(target, p) {
			return true
		}
		n := c.tree.Node(p)
		if n.Kind != syntax.NodeIndex && n.Kind != syntax.NodeSelector && !(n.Kind == syntax.NodeUnary && n.Op == syntax.Mul) {
			return false
		}
		p = c.strip(n.A)
	}
}

// alike reports whether two expressions name places that may be one place: they are
// written alike, whatever their indexes are.
func (c *checker) alike(a int32, b int32) bool {
	a, b = c.strip(a), c.strip(b)
	na, nb := c.tree.Node(a), c.tree.Node(b)
	if na.Kind != nb.Kind {
		return false
	}
	switch na.Kind {
	case syntax.NodeIdent:
		return c.info.Ref[a] != 0 && c.info.Ref[a] == c.info.Ref[b]
	case syntax.NodeSelector:
		return c.tree.Name(na.B) == c.tree.Name(nb.B) && c.alike(na.A, nb.A)
	case syntax.NodeIndex:
		return c.alike(na.A, nb.A)
	case syntax.NodeUnary:
		return na.Op == syntax.Mul && nb.Op == syntax.Mul && c.alike(na.A, nb.A)
	}
	return false
}

// splits reports whether an assignment to two places can be written as two statements
// by a fix, the later place first: it stands on lines of its own, its values are
// computed without a call, and the value of the earlier place names nothing that the
// later place is written with, so that it is the same before and after the other store.
func (c *checker) splits(node int32, i int, j int) bool {
	n := c.tree.Node(node)
	if c.tree.ListLen(n.A) != 2 || c.tree.ListLen(n.B) != 2 || c.lineStart(c.span(node).Start) < 0 {
		return false
	}
	text := c.tree.File.Text
	for end := c.span(node).End; end < len(text) && text[end] != '\n'; end++ {
		if text[end] != ' ' && text[end] != '\t' && text[end] != '\r' {
			return false
		}
	}
	names := map[int32]bool{}
	c.named(c.tree.ListAt(n.A, j), names)
	value := map[int32]bool{}
	c.named(c.tree.ListAt(n.B, i), value)
	for obj := range value {
		if names[obj] {
			return false
		}
	}
	return c.calls(c.tree.ListAt(n.B, i)) == 0 && c.calls(c.tree.ListAt(n.B, j)) == 0
}

// named adds the objects that the names below a node refer to.
func (c *checker) named(node int32, out map[int32]bool) {
	if c.tree.Node(node).Kind == syntax.NodeIdent && c.info.Ref[node] != 0 {
		out[c.info.Ref[node]] = true
	}
	for _, child := range c.tree.Children(node) {
		c.named(child, out)
	}
}

// calls counts the calls and the receives below a node, itself included.
func (c *checker) calls(node int32) int {
	count := 0
	if c.tree.Node(node).Kind == syntax.NodeCall || c.receives(node) {
		count = 1
	}
	for _, child := range c.tree.Children(node) {
		count += c.calls(child)
	}
	return count
}

// yieldsOptional returns, for a call of `pop` or `delete`, when the value they yield is
// absent, and an empty text for every other expression.
func (c *checker) yieldsOptional(node int32) string {
	node = c.strip(node)
	if call := c.info.Calls[node]; c.tree.Node(node).Kind == syntax.NodeCall && call.Kind == CallBuiltin {
		switch call.Builtin {
		case BuiltinPop:
			return "`pop` yields `none` for an empty slice"
		case BuiltinDelete:
			return "`delete` yields `none` where the key is not in the map"
		}
	}
	return ""
}

// several checks the one value on the right of an assignment or declaration with
// several names on the left: it must be a call that returns that many values.
func (c *checker) several(x *operand, names int32, value int32, what string) bool {
	T := &c.info.Types
	nl := c.tree.ListLen(names)
	left := source.Span{Start: c.span(c.tree.ListAt(names, 0)).Start, End: c.span(c.tree.ListAt(names, nl-1)).End}
	if x.parts != 0 && c.isBorrow(value) {
		value = c.operandOf(value)
	}
	switch {
	case x.mode == modeInvalid:
		return false
	case x.mode == modeMapEntry:
		c.report(diag.Diagnostic{
			Code:    diag.AssignmentCount,
			Message: "comeback has no two value form of `" + c.text(value) + "`",
			Primary: diag.Label{Span: c.span(value), Text: "this yields one value of type `" + c.typeName(x.typ) + "?`, which may be absent"},
			Related: []diag.Label{{Span: left, Text: plural(nl, what)}},
			Notes:   []string{"in Go the second value tells a missing key from a zero value; in comeback the optional type `" + c.typeName(x.typ) + "?` does that"},
			Help:    []string{"`if v := " + c.text(value) + " { ... } else { ... }` runs the first block when the key is there, and `" + c.text(value) + " or { ... }` gives a value to use when it is not"},
		})
		return false
	case x.mode == modeValue && c.tree.Node(c.strip(value)).Kind == syntax.NodeTypeAssert && x.typ != types.Invalid:
		c.report(diag.Diagnostic{
			Code:    diag.AssignmentCount,
			Message: "comeback has no two value form of `" + c.text(value) + "`",
			Primary: diag.Label{Span: c.span(value), Text: "this yields one value of type `" + c.typeName(x.typ) + "`, which may be absent"},
			Related: []diag.Label{{Span: left, Text: plural(nl, what)}},
			Notes:   []string{"in Go the second value says whether the assertion held; in comeback the optional type `" + c.typeName(x.typ) + "` does that"},
			Help:    []string{"`if v := " + c.text(value) + " { ... } else { ... }` runs the first block when the assertion holds, and `" + c.text(value) + " or { ... }` gives a value to use when it does not"},
		})
		return false
	case x.mode == modeValue && c.receives(c.strip(value)):
		c.noSecondResult(*x, names, value, left, what)
		return false
	case x.mode == modeValue && c.yieldsOptional(value) != "":
		c.report(diag.Diagnostic{
			Code:    diag.AssignmentCount,
			Message: "comeback has no two value form of `" + c.text(value) + "`",
			Primary: diag.Label{Span: c.span(value), Text: "this yields one value of type `" + c.typeName(x.typ) + "`, which may be absent"},
			Related: []diag.Label{{Span: left, Text: plural(nl, what)}},
			Notes:   []string{"where Go would return a second value that says whether there is one, " + c.yieldsOptional(value) + "; the optional type `" + c.typeName(x.typ) + "` says so"},
			Help:    []string{"`if v := " + c.text(value) + " { ... } else { ... }` runs the first block when the value is there, and `" + c.text(value) + " or { ... }` gives a value to use when it is not"},
		})
		return false
	case x.mode == modeValue && nl == 2 && c.tree.Node(c.strip(value)).Kind == syntax.NodeCall && (T.Under(x.typ) == types.KindOptional || T.Under(x.typ) == types.KindResult && T.Kind(T.Value(x.typ)) != types.KindTuple):
		d := c.oneWithNone(value, x.typ, names)
		c.origin(&d, value, x.typ)
		c.report(d)
		return false
	case x.mode == modeValue && T.Under(x.typ) == types.KindResult && T.Kind(T.Value(x.typ)) == types.KindTuple && T.Count(T.Value(x.typ)) == nl:
		c.mayBeAbsent(*x, "`"+c.text(value)+"` may hold an error instead of its "+strconv.Itoa(nl)+" values", false)
		return false
	case x.mode == modeValue && T.Kind(x.typ) == types.KindTuple && T.Count(x.typ) == nl:
		return true
	case x.mode == modeValue && T.Kind(x.typ) == types.KindTuple:
		c.report(diag.Diagnostic{
			Code:    diag.AssignmentCount,
			Message: "`" + c.text(value) + "` returns " + strconv.Itoa(T.Count(x.typ)) + " values, but there are " + plural(nl, what) + " on the left",
			Primary: diag.Label{Span: c.span(value), Text: "returns `" + c.typeName(x.typ) + "`"},
			Related: []diag.Label{{Span: left, Text: plural(nl, what)}},
			Help:    []string{"give every value a place, and use `_` for a value that is not needed"},
		})
		return false
	}
	c.single(x)
	if x.mode == modeInvalid {
		return false
	}
	c.defaultType(x)
	d := diag.Diagnostic{
		Code:    diag.AssignmentCount,
		Message: plural(nl, what) + " cannot take 1 value",
		Primary: diag.Label{Span: c.span(value), Text: "1 value"},
		Related: []diag.Label{{Span: left, Text: plural(nl, what)}},
		Notes:   []string{"each name on the left takes one value from the right; only a call that returns several values can fill several names"},
	}
	c.stillToCome(&d, value, x.typ, func(types.Type) bool { return nl == 2 })
	c.failsInC(&d, value)
	c.report(d)
	return false
}

// assignOne checks `l = r`.
func (c *checker) assignOne(l int32, r int32) {
	before := len(c.diags)
	c.unstoodAt, c.unstoodCount = 0, 0
	c.assignValue(l, r)
	if n := c.unstoodCount; n > 0 && len(c.diags) > c.unstoodAt+n {
		// The statement made a variable a window, which reported the uses before it
		// that need the place, and then the statement was refused itself. Without it
		// the variable is the place and those uses are fine: one mistake, one message.
		kept := []diag.Diagnostic{}
		for i, d := range c.diags {
			if i < c.unstoodAt || i >= c.unstoodAt+n {
				kept = append(kept, d)
			}
		}
		c.diags = kept
	}
	c.unstoodAt, c.unstoodCount = 0, 0
	if len(c.diags) > before {
		c.refusedAgain[c.strip(l)] = true
	}
}

// assignValue is assignOne without the note of what was reported.
func (c *checker) assignValue(l int32, r int32) {
	T := &c.info.Types
	if c.rebind(l, r) {
		return
	}
	c.assignedHeld = false
	outer := c.fieldAssigned
	c.fieldAssigned = c.strip(l)
	lhs, blank := c.target(l)
	c.fieldAssigned = outer
	if f, lent := c.borrowingField(l); lent && !blank && lhs.mode != modeInvalid {
		context, _ := c.contextOf(l)
		root := c.info.Objects[lhs.root]
		c.fieldGiven(r, f, context, lhs.root != 0 && (root.Param && root.Mode == types.ModeInout || root.Borrow))
		return
	}
	if blank {
		c.expect(r, useDropped)
		x := c.expr(r)
		c.useNode = 0
		c.single(&x)
		c.defaultType(&x)
		return
	}
	value := c.strip(r)
	if inner := c.strip(l); lhs.mode != modeInvalid && c.isBorrow(r) && c.tree.Node(inner).Kind == syntax.NodeIdent && c.info.Ref[inner] != 0 {
		kind := c.tree.Node(c.strip(c.tree.Node(value).A)).Kind
		if o := c.info.Objects[c.info.Ref[inner]]; (kind == syntax.NodeOr || kind == syntax.NodeTypeAssert) && o.Kind == ObjVar && o.Func != -1 {
			// A variable that owns its value is given `&x.(T) or { ... }`.
			c.borrowToOwner(c.info.Ref[inner], r)
			return
		}
	}
	if c.tree.Node(value).Kind == syntax.NodeCall {
		c.appendFor, c.appendTo = value, l
	}
	if lhs.mode != modeInvalid {
		expectedBy, _ := c.contextOf(l)
		c.expects(r, lhs.typ, expectedBy)
	}
	if c.tree.Node(c.strip(l)).Kind == syntax.NodeIdent {
		c.assigning = value
	}
	x := c.expr(r)
	c.assigning, c.assignedHeld = 0, false
	c.appendFor, c.appendTo = 0, 0
	if lhs.mode == modeInvalid {
		c.unplaced(&x)
		return
	}
	if x.mode == modeInvalid || c.wholeWindow(l, lhs, r) || c.lentInterface(l, lhs, "given another value") {
		return
	}
	if x.window && T.Under(x.typ) == types.KindSlice {
		vn := c.tree.Node(value)
		if vn.Kind != syntax.NodeSlice || !c.samePlace(l, vn.A) {
			if inner := c.strip(l); c.tree.Node(inner).Kind == syntax.NodeIdent && x.lent == 0 && c.info.Ref[inner] != 0 && c.info.Objects[c.info.Ref[inner]].Func != -1 {
				if obj := c.info.Ref[inner]; c.info.Objects[obj].Stands {
					// A window that its form did not show: the variable is a window
					// from its declaration on, and the statement is checked as one
					// that gives a window to a window.
					c.windowGiven[inner] = true
					c.unstand(obj, inner)
					c.rebind(l, r)
					return
				}
				c.kindMismatch(l, c.info.Ref[inner], x, r, c.valueText(r))
				return
			}
			how := "stored in `" + c.text(l) + "`"
			if inner := c.strip(l); c.tree.Node(inner).Kind == syntax.NodeIdent && c.info.Ref[inner] != 0 && c.info.Objects[c.info.Ref[inner]].Func == -1 {
				how = "stored in the package variable `" + c.text(l) + "`"
			}
			c.takingAt(l, value, lhs.root, func() { c.noWindow(x, how) })
			return
		}
		if !c.ownerCut(l, value) {
			return
		}
	}
	context, decl := c.contextOf(l)
	before := x
	reported := len(c.diags)
	c.assign(&x, lhs.typ, context, decl)
	c.takingAt(l, value, lhs.root, func() { c.given(before, &x, "stored in `"+c.text(l)+"`") })
	if inner := c.strip(l); len(c.diags) == reported+1 && c.diags[reported].Code == diag.MovedOutOfPlace && c.stands(inner) && before.mode == modeVar && !before.window && before.root != 0 && !c.readOnly(before.root) {
		// `row = grid[1]` for a variable that stands for a place: the place cannot
		// give its slice away, and the variable can borrow it.
		start := c.span(r).Start
		c.diags[reported].Fixes = append(c.diags[reported].Fixes, diag.Fix{Span: source.Span{Start: start, End: start}, Replacement: "&", Text: "to make `" + c.text(l) + "` stand for `" + c.text(r) + "` from here on, borrow it"})
	}
}

// ownerCut checks `s = s[a:b]` for a slice that owns its elements: the slice is
// shortened in place, so a low bound above zero, which would move the start of the
// buffer it owns, is reported. It reports whether the cut is one an owner can make.
func (c *checker) ownerCut(l int32, value int32) bool {
	vn := c.tree.Node(value)
	if vn.B != 0 {
		if low := c.info.ValueOf[c.strip(vn.B)]; low.Kind != constant.Integer || !low.I.IsZero() {
			c.report(diag.Diagnostic{
				Code:    diag.OwnerResliced,
				Message: "`" + c.text(l) + "` owns its buffer from the first element, so its start cannot move",
				Primary: diag.Label{Span: c.span(vn.B), Text: "a low bound above zero"},
				Notes:   []string{"a slice that owns its buffer can be shortened at the end, as in `s = s[:n]`, but it always starts where the buffer starts"},
				Help:    []string{"keep an index that says where the part still needed starts, or look at that part through a new variable: `rest := " + c.text(value) + "`"},
			})
			return false
		}
	}
	c.info.Aux[value] = 1
	return true
}

// plainOp returns the operator of an assignment operator: `+` for `+=`.
func plainOp(op syntax.Kind) syntax.Kind {
	switch op {
	case syntax.AddAssign:
		return syntax.Add
	case syntax.SubAssign:
		return syntax.Sub
	case syntax.MulAssign:
		return syntax.Mul
	case syntax.QuoAssign:
		return syntax.Quo
	case syntax.RemAssign:
		return syntax.Rem
	case syntax.AndAssign:
		return syntax.And
	case syntax.OrAssign:
		return syntax.Or
	case syntax.XorAssign:
		return syntax.Xor
	case syntax.ShlAssign:
		return syntax.Shl
	case syntax.ShrAssign:
		return syntax.Shr
	}
	return syntax.AndNot
}

// opAssign checks `l op= r`.
func (c *checker) opAssign(node int32) {
	n := c.tree.Node(node)
	nl, nr := c.tree.ListLen(n.A), c.tree.ListLen(n.B)
	if nl != 1 || nr != 1 {
		first, last := c.tree.ListAt(n.A, 0), c.tree.ListAt(n.B, nr-1)
		c.report(diag.Diagnostic{
			Code:    diag.AssignmentCount,
			Message: "`" + n.Op.String() + "` takes one place and one value, and here are " + strconv.Itoa(nl) + " and " + strconv.Itoa(nr),
			Primary: diag.Label{Span: c.between(c.tree.ListAt(n.A, nl-1), c.tree.ListAt(n.B, 0), n.Op.String()), Text: "this updates one place"},
			Related: []diag.Label{{Span: source.Span{Start: c.span(first).Start, End: c.span(last).End}, Text: "write one statement for each place"}},
		})
		for i := 0; i < nl; i++ {
			c.lhs(c.tree.ListAt(n.A, i))
		}
		for i := 0; i < nr; i++ {
			x := c.expr(c.tree.ListAt(n.B, i))
			c.single(&x)
			c.defaultType(&x)
		}
		return
	}
	l, r := c.tree.ListAt(n.A, 0), c.tree.ListAt(n.B, 0)
	x := c.lhs(l)
	y := c.expr(r)
	c.single(&y)
	if x.mode != modeInvalid && c.receiverRenewed(l, "`"+n.Op.String()+"` gives `"+c.text(l)+"` a new value") {
		return
	}
	if x.mode == modeInvalid || !c.place(&x, l, "`"+c.text(l)+"` is changed") {
		c.defaultType(&y)
		return
	}
	if y.mode != modeInvalid && (c.absentPlace(node, x, y) || c.entryFromZero(node, l, x)) {
		return
	}
	if c.packedChanged(node, l, x.typ, y) || c.changedByMethods(l, x.typ, "`"+c.text(l)+"` is changed") {
		return
	}
	// The place is read as a value: `m[k] += v` starts from zero when the key is missing.
	x.mode = modeVar
	op := plainOp(n.Op)
	if op == syntax.Shl || op == syntax.Shr {
		c.shift(node, op, x, y)
		return
	}
	c.binaryOp(node, op, x, y)
}

// ---- Declarations in a function

func (c *checker) localVar(spec int32) {
	n := c.tree.Node(spec)
	declared := types.Invalid
	if n.B != 0 {
		declared = c.typ(n.B)
	}
	result, kinds, roots, values := c.initializers(n.A, declared, n.B, n.C, []int32{})
	if values != n.C {
		n.C = values
		c.tree.Nodes[spec] = n
	}
	paired := c.tree.ListLen(n.A) == c.tree.ListLen(n.C)
	for k := 0; k < c.tree.ListLen(n.A); k++ {
		ident := c.tree.ListAt(n.A, k)
		t := result[k]
		// A variable of a type without a zero value may be declared without a value:
		// the ownership checker sees to it that it is assigned before it is used.
		from := int32(0)
		if paired {
			from = c.tree.ListAt(n.C, k)
		}
		obj := c.variable(ident, t, kinds[k], from, roots[k])
		if c.tree.ListLen(n.C) == 0 && t != types.Invalid && c.info.Types.Under(t) == types.KindSlice {
			// Its first assignment says whether it owns its elements or holds a window.
			c.info.Objects[obj].undecided = true
		}
	}
}

// shortDecl checks `a, b := x, y`.
func (c *checker) shortDecl(node int32) {
	T := &c.info.Types
	n := c.tree.Node(node)
	nl, nr := c.tree.ListLen(n.A), c.tree.ListLen(n.B)
	// What each name on the left is: a variable of this scope that is assigned again
	// (its object), a new variable (0), or not a name at all (-1).
	existing := make([]int32, nl)
	names := true
	for i := 0; i < nl; i++ {
		l := c.tree.ListAt(n.A, i)
		if c.tree.Node(l).Kind != syntax.NodeIdent {
			c.report(diag.Diagnostic{
				Code:    diag.NoNewVariables,
				Message: "`:=` declares variables, and `" + c.text(l) + "` is not a name",
				Primary: diag.Label{Span: c.span(l), Text: "only names can stand on the left of `:=`"},
				Help:    []string{"to assign to it, write `=`"},
			})
			existing[i] = -1
			names = false
			continue
		}
		if obj, ok := c.scopes[c.current].names[c.tree.Name(l)]; ok {
			existing[i] = obj
		}
	}
	typesOf := make([]types.Type, nl)
	kinds := make([]local, nl)
	roots := make([]int32, nl)
	switch {
	case nl == nr:
		for i := 0; i < nl; i++ {
			l, r := c.tree.ListAt(n.A, i), c.tree.ListAt(n.B, i)
			switch {
			case existing[i] > 0:
				// A variable of this block is assigned again.
				before := len(c.diags)
				c.defining = true
				c.assignOne(l, r)
				c.defining = false
				for k := before; k < len(c.diags); k++ {
					c.diags[k].Notes = append(c.diags[k].Notes, "`"+c.tree.Name(l)+"` is already declared in this block: `:=` declares only the names on its left that are new, and assigns `"+c.tree.Name(l)+"`")
				}
			case existing[i] < 0 || c.tree.Name(l) == "_":
				if existing[i] >= 0 {
					c.expect(r, useDropped)
				}
				x := c.expr(r)
				c.single(&x)
				c.defaultType(&x)
			default:
				x, kind := c.initial(r, c.tree.Name(l), false, types.Invalid)
				if x.mode != modeInvalid {
					typesOf[i], kinds[i], roots[i] = x.typ, kind, x.root
				}
			}
		}
	case nr == 1:
		value := c.tree.ListAt(n.B, 0)
		c.ask(value, askTwo, n.A)
		x, rewritten := c.severalFrom(node, n, value)
		if rewritten {
			c.shortDecl(node)
			return
		}
		if c.several(&x, n.A, value, "variable") {
			for i := 0; i < nl; i++ {
				part := T.At(x.typ, i)
				if existing[i] > 0 {
					// One of the values of a call owns what it holds: it is written
					// to the place that a variable stands for.
					if c.info.Objects[existing[i]].Stands {
						c.stood = append(c.stood, stoodUse{obj: existing[i], node: c.tree.ListAt(n.A, i)})
						// The write reaches the place, so the variable is of use.
						c.wrote(existing[i], c.tree.ListAt(n.A, i))
						c.info.Objects[existing[i]].Used = true
					}
					if o := c.info.Objects[existing[i]]; o.Kind == ObjVar {
						c.assignable(part, o.Type, value, i, "result "+strconv.Itoa(i+1)+" of `"+c.text(value)+"`", c.what(existing[i])+" `"+o.Name+"`", o.Ident)
					}
					continue
				}
				typesOf[i] = part
			}
		}
	default:
		c.countMismatch(n.A, n.B, "variable", false)
		for i := 0; i < nr; i++ {
			x := c.expr(c.tree.ListAt(n.B, i))
			c.single(&x)
			c.defaultType(&x)
		}
	}
	// Declare the new variables, now that the values have been checked: a value on the
	// right cannot refer to a variable this statement declares.
	fresh := 0
	for i := 0; i < nl; i++ {
		l := c.tree.ListAt(n.A, i)
		switch {
		case existing[i] < 0 || c.tree.Name(l) == "_":
		case existing[i] > 0:
			c.info.Ref[l] = existing[i]
			if nl != nr {
				// One of the values of a call, or a count that does not fit.
				o := c.info.Objects[existing[i]]
				x := operand{mode: modeVar, typ: o.Type, root: existing[i], node: l}
				switch {
				case o.Kind != ObjVar:
					x.mode = modeConst
					c.notAssignable(l, x)
				case o.Type != types.Invalid:
					if nr == 1 && c.readWindow(l) {
						c.takesOwner(l, x, c.tree.ListAt(n.B, 0), i)
					} else if c.place(&x, l, "`"+o.Name+"` is assigned") && nr == 1 && !c.takesOwner(l, x, c.tree.ListAt(n.B, 0), i) {
						// One value of a call is a whole value, as in an assignment.
						c.lentInterface(l, x, "given another value")
					}
				}
			}
		default:
			fresh++
			from := int32(0)
			if nl == nr {
				from = c.tree.ListAt(n.B, i)
			}
			c.variable(l, typesOf[i], kinds[i], from, roots[i])
		}
	}
	if fresh == 0 && names {
		d := diag.Diagnostic{
			Code:    diag.NoNewVariables,
			Message: "`:=` declares no new variable here",
			Primary: diag.Label{Span: c.between(c.tree.ListAt(n.A, nl-1), c.tree.ListAt(n.B, 0), ":="), Text: "every name on the left exists already in this block"},
			Notes:   []string{"`:=` declares at least one new variable; `=` assigns to variables that exist"},
		}
		blank := true
		for i := 0; i < nl; i++ {
			blank = blank && c.tree.Name(c.tree.ListAt(n.A, i)) == "_"
		}
		if blank {
			d.Primary.Text = "`_` is not a variable"
		}
		d.Fixes = []diag.Fix{{Span: d.Primary.Span, Replacement: "=", Text: "assign instead"}}
		c.report(d)
	}
}

// ---- Statements that are expressions

func (c *checker) exprStmt(node int32) {
	n := c.tree.Node(node)
	inner := c.strip(n.A)
	in := c.tree.Node(inner)
	if or := c.lookedAt(n.A); or != 0 {
		c.lookAt(in, or)
		return
	}
	unused := func(message string, label string, help []string) {
		c.report(diag.Diagnostic{
			Code:    diag.UnusedValue,
			Message: message,
			Primary: diag.Label{Span: c.span(n.A), Text: label},
			Help:    help,
		})
	}
	if in.Kind == syntax.NodeUnary && in.Op == syntax.Arrow {
		// What comes is not needed, or that it came is: `<-done`.
		if x := c.expr(n.A); x.mode != modeInvalid && c.carried(x.typ) != types.Invalid {
			c.ignoredError(n.A, x)
		}
		return
	}
	switch in.Kind {
	case syntax.NodeCall:
		c.appendStmt = inner
		c.expect(n.A, useDropped)
		x := c.expr(n.A)
		c.appendStmt = 0
		call := c.info.Calls[inner]
		if x.mode != modeInvalid && (call.Kind != CallBuiltin || acts(call.Builtin)) {
			c.receiverLentTo(inner)
		}
		switch {
		case x.mode == modeInvalid || x.mode == modeNoValue:
		case call.Kind == CallConversion || call.Kind == CallToEnum:
			unused("the result of this conversion is not used", "this computes a value and drops it", []string{"assign it to a variable, or remove the statement"})
		case call.Kind == CallBuiltin && !acts(call.Builtin):
			unused("the result of `"+builtinNames[call.Builtin]+"` is not used", "this computes a value and drops it", []string{"assign it to a variable, or remove the statement"})
		case (x.mode == modeValue || x.called != 0) && c.carried(x.typ) != types.Invalid:
			c.ignoredError(n.A, x)
		}
	case syntax.NodeOr:
		// As a statement, `f() or { ... }` asks for no value: the block may simply end.
		// What the `or` leaves may be a result of its own, and that one is not dropped.
		c.orStmt = inner
		x := c.expr(n.A)
		c.orStmt = 0
		if x.mode == modeValue && c.carried(x.typ) != types.Invalid {
			c.ignoredError(n.A, x)
		}
	case syntax.NodeString:
		c.expr(n.A)
		c.report(diag.Diagnostic{
			Code:    diag.UnusedValue,
			Message: "this string is not used",
			Primary: diag.Label{Span: c.span(n.A), Text: "a value by itself does nothing"},
			Fixes:   []diag.Fix{{Span: c.span(n.A), Replacement: "println(" + c.tree.Text(n.A) + ")", Text: "to print it, pass it to `println`"}},
		})
	default:
		// A function or a method that stands alone was most likely meant to be called.
		c.expect(n.A, useCalled)
		x := c.expr(n.A)
		c.useNode = 0
		switch x.mode {
		case modeInvalid:
		case modeFunc, modeBuiltin, modeMethod:
			what, callable := "function", false
			switch x.mode {
			case modeBuiltin:
				b := c.info.Objects[x.obj].Builtin
				what, callable = "builtin", b == BuiltinPrint || b == BuiltinPrintln
			case modeMethod:
				what, callable = "method", len(c.info.Funcs[c.info.Objects[x.obj].Func].Params) == 0
			default:
				callable = len(c.info.Funcs[c.info.Objects[x.obj].Func].Params) == 0
			}
			d := diag.Diagnostic{
				Code:    diag.UnusedValue,
				Message: "the " + what + " `" + c.text(n.A) + "` is named but not called",
				Primary: diag.Label{Span: c.span(n.A), Text: "a name by itself does nothing"},
			}
			if callable {
				d.Fixes = []diag.Fix{{Span: c.span(n.A), Replacement: c.tree.Text(n.A) + "()", Text: "to call it, add parentheses"}}
			} else {
				d.Help = []string{"to call it, add its arguments in parentheses"}
			}
			c.report(d)
		default:
			c.single(&x)
			if x.mode == modeInvalid {
				return
			}
			c.defaultType(&x)
			if in.Kind == syntax.NodeFuncLit {
				d := diag.Diagnostic{
					Code:    diag.UnusedValue,
					Message: "this function literal is written but not called",
					Primary: diag.Label{Span: source.Span{Start: in.Span.Start, End: in.Span.Start + len("func")}, Text: "a function by itself does nothing"},
				}
				end := c.span(inner).End
				if c.tree.ListLen(c.tree.Node(in.B).A) == 0 {
					d.Fixes = []diag.Fix{{Span: source.Span{Start: end, End: end}, Replacement: "()", Text: "to call it, add parentheses after it"}}
				} else {
					d.Help = []string{"to call it, add its arguments in parentheses after it"}
				}
				c.report(d)
				return
			}
			if in.Kind == syntax.NodeGoValue {
				c.report(diag.Diagnostic{
					Code:    diag.UnusedValue,
					Message: "the channel that `" + c.text(inner) + "` gives is not used",
					Primary: diag.Label{Span: c.span(n.A), Text: "in parentheses this is a value: a channel, on which the result of the call comes"},
					Fixes:   []diag.Fix{{Span: c.span(n.A), Replacement: c.tree.Text(inner), Text: "to start the goroutine and nothing more, write the statement"}},
				})
				return
			}
			unused("`"+c.text(n.A)+"` is computed and never used", "a value by itself does nothing", []string{"assign it to a variable, or remove the statement"})
		}
	}
}

// ---- Loops and switches

func (c *checker) rangeStmt(node int32, label string) {
	T := &c.info.Types
	n := c.tree.Node(node)
	count := c.tree.ListLen(n.A)
	named := func(i int) bool {
		if i >= count {
			return false
		}
		v := c.tree.ListAt(n.A, i)
		return c.tree.Node(v).Kind != syntax.NodeIdent || c.tree.Name(v) != "_"
	}
	c.open()
	x := invalid()
	// `range &x` lends each element in place. `range x` copies each one, or takes x over and gives
	// each one away.
	borrowing := c.isBorrow(n.B)
	over := n.B
	if borrowing {
		over = c.operandOf(n.B)
		if inner := c.strip(over); c.tree.Node(inner).Kind == syntax.NodeOr {
			c.ampHolds = inner
		}
		around := c.loopFor // of a loop with this one in its operand, in the block of an `or`
		c.loopFor = c.strip(over)
		x = c.borrowed(n.B)
		c.loopFor = around
		if !x.dropped && c.opensFor(x, c.rangedOver) {
			lent := x
			lent.amp, lent.node = false, over
			over = c.starOf(over, lent)
			c.tree.Nodes[c.strip(n.B)].A = over
			x = c.borrowed(n.B)
		}
		c.ampHolds = 0
		if x.dropped {
			borrowing = false
		}
	} else {
		// A loop over a function calls it: a literal there is called where it is
		// written, and a method is not made a value of.
		c.expect(n.B, useCalled)
		lendable := c.lendable
		c.lendable = c.strip(n.B)
		x = c.readPartFor(n.B, partUse{keys: named(0), values: named(1)})
		if c.opensFor(x, c.rangedOver) {
			over = c.starOf(n.B, x)
			c.tree.Nodes[node].B = over
			c.tree.Nodes[n.D].A = over // the loop as a call, for a loop over a function
			n = c.tree.Node(node)
			c.expect(over, useCalled)
			x = c.expr(over)
		}
		c.useNode, c.lendable = 0, lendable
		if c.overFunc(x) {
			c.rangeFunc(node, label, x)
			c.closeScope()
			return
		}
		c.single(&x)
	}
	key, value := types.Invalid, types.Invalid
	if x.mode != modeInvalid {
		c.complete(x.typ)
		// A loop over a value of a type parameter whose types all have one underlying
		// type is the loop over that type.
		ranged := x.typ
		switch {
		case T.Under(x.typ) == types.KindParam:
			d := diag.Diagnostic{
				Code:    diag.InvalidRange,
				Message: "`" + c.text(over) + "` is " + c.describe(x) + ", which a loop cannot range over",
				Primary: diag.Label{Span: c.span(over), Text: "the types `" + c.typeName(x.typ) + "` stands for have no one underlying type"},
			}
			c.shapeless(&d, x.typ, "a loop over a value", "~[]int", "")
			c.report(d)
		case T.IsInteger(x.typ):
			c.defaultType(&x)
			if x.mode == modeInvalid {
				break
			}
			key = x.typ
			if first := c.tree.ListAt(n.A, 0); T.HasCleanup(x.typ) && count > 0 && !(count == 1 && c.tree.Node(first).Kind == syntax.NodeIdent && c.tree.Name(first) == "_") {
				// The loop would make a value of the type for every turn. The blank
				// name takes nothing, as in `for range c`.
				c.countsCleanup(over, c.tree.ListAt(n.A, 0), x.typ)
				key = types.Invalid
				break
			}
			if count > 1 {
				c.report(diag.Diagnostic{
					Code:    diag.InvalidRange,
					Message: "a loop over a number yields one value, and this loop has " + strconv.Itoa(count) + " variables",
					Primary: diag.Label{Span: c.span(c.tree.ListAt(n.A, 1)), Text: "there is nothing for this variable"},
					Notes:   []string{"`for i := range n` counts `i` from 0 to `n-1`"},
				})
				key = types.Invalid
			}
		case T.IsString(x.typ):
			c.defaultType(&x)
			key, value = types.Int, types.Int32
		case T.Under(x.typ) == types.KindArray, T.Under(x.typ) == types.KindSlice:
			key, value = types.Int, T.Elem(x.typ)
		case T.Under(x.typ) == types.KindMap:
			key, value = T.Key(x.typ), T.Elem(x.typ)
		case T.Under(x.typ) == types.KindChan:
			if elem, ok := c.carries(over, &x, chanRanges, false); ok && !c.rangesOver(n.A, count) {
				key = elem
			}
		case c.wraps(x.typ):
			c.rangesAbsent(node, x)
		case c.enumAsNumber(x, over, diag.InvalidRange, "the count of a loop"):
			// A member is no count: the loop would make values of the enum by adding.
		case borrowing && T.Under(x.typ) == types.KindFunc:
			c.report(diag.Diagnostic{
				Code:    diag.BorrowMisplaced,
				Message: "`range &" + c.text(over) + "` has no elements to borrow: `" + c.text(over) + "` is " + c.describe(x),
				Primary: diag.Label{Span: c.ampSpan(over), Text: "`range &` lends the elements of an array, a slice or a map"},
				Notes:   []string{"a loop over a function calls it, and the function says how it gives each value: lent for reading, lent with `inout` to be changed, or given away with `sink`"},
				Fixes:   []diag.Fix{{Span: c.ampSpan(over), Replacement: "", Text: "remove the `&`"}},
			})
			borrowing = false
		default:
			d := diag.Diagnostic{
				Code:    diag.InvalidRange,
				Message: "`" + c.text(over) + "` is " + c.describe(x) + ", which a loop cannot range over",
				Primary: diag.Label{Span: c.span(over), Text: "not a number, a string, an array, a slice, a map, a channel or a function"},
				Help:    c.loopHelp(x.typ, over),
			}
			if T.IsCFunc(x.typ) {
				d.Primary.Text = "this is the address of a function of C, which knows nothing of loops"
				d.Notes = append(d.Notes, "a loop over a function hands the function its body, as a function value of comeback")
			}
			leads := func(elem types.Type) bool { return c.rangedOver(c.leading(elem)) }
			if borrowing || !c.starWanted(&d, over, x.typ, false, leads) {
				c.shapeless(&d, c.leading(ranged), "a loop over a value", "~[]int", "")
			}
			c.onlyUnderLock(&d, over, x.typ)
			c.readPacked(&d, over, x.typ, T.IsInteger)
			c.report(d)
		}
	}
	lends := x.mode != modeInvalid && (T.Under(x.typ) == types.KindArray || T.Under(x.typ) == types.KindSlice || T.Under(x.typ) == types.KindMap)
	if borrowing && x.mode != modeInvalid && key != types.Invalid && !lends {
		// A number, a string or a channel: the loop makes its values or receives them, and there
		// is nothing to lend.
		what := "the loop counts, and a number holds nothing to lend"
		if T.IsString(x.typ) {
			what = "the loop decodes each character from the bytes of the string, and has no element to lend"
		}
		if T.IsChan(x.typ) {
			what = "each value that the loop receives belongs to the loop from then on: it is used as it is, and is no part of the channel"
		}
		c.report(diag.Diagnostic{
			Code:    diag.BorrowMisplaced,
			Message: "`range &" + c.text(over) + "` has no elements to borrow: `" + c.text(over) + "` is " + c.describe(x),
			Primary: diag.Label{Span: c.ampSpan(over), Text: "`range &` lends the elements of an array, a slice or a map"},
			Notes:   []string{what},
			Fixes:   []diag.Fix{{Span: c.ampSpan(over), Replacement: "", Text: "remove the `&`"}},
		})
		borrowing = false
	}
	if count > 2 {
		c.report(diag.Diagnostic{
			Code:    diag.InvalidRange,
			Message: "a `range` loop has at most two variables, and this one has " + strconv.Itoa(count),
			Primary: diag.Label{Span: c.span(c.tree.ListAt(n.A, 2)), Text: "there is nothing for this variable"},
		})
	}
	refused := -1  // the variable of the loop that was reported
	takes := false // whether the loop owns what it ranges over, and gives an element away on each turn
	if !borrowing && lends {
		// A loop that copies cannot make its variables from values of a move type. It is given the
		// value as a variable would be, `y := x`, where that can be left without it.
		at, t, part := 1, value, "element"
		if T.Under(x.typ) == types.KindMap {
			part = "value"
			if named(0) && key != types.Invalid && !T.IsCopy(key) {
				at, t, part = 0, key, "key"
			}
		}
		switch {
		case !named(at) || t == types.Invalid || T.IsCopy(t):
		case x.dropped:
			// The `&` that lends the elements is written, where it cannot stand: that has
			// been said.
		case c.loopTakes(n.B, x):
			takes = c.consume(&x, "taken over by this loop")
			c.info.Drained[node] = takes
		default:
			v := c.tree.ListAt(n.A, at)
			d := diag.Diagnostic{
				Code:    diag.RangeCopiesMove,
				Message: "this loop would copy each " + part + " of `" + c.text(over) + "`, and " + c.a(t) + " is never copied silently",
				Primary: diag.Label{Span: c.span(v), Text: "`" + c.text(v) + "` would be a copy of " + pick(part == "element", "an ", "a ") + part},
				Notes:   []string{c.moves(t) + ": each value has one owner, and a copy has to be asked for"},
			}
			start := c.span(over).Start
			if n.Op == syntax.Define {
				d.Fixes = []diag.Fix{{Span: source.Span{Start: start, End: start}, Replacement: "&", Text: "to use each " + part + " in place, borrow them"}}
			} else {
				d.Help = []string{"to use each " + part + " in place, declare the variables of the loop with `:=` and write `range &" + c.text(over) + "`"}
			}
			// A help is shown before a fix, so the one that stands beside the fix does
			// not begin with "or".
			or := "or "
			if len(d.Fixes) > 0 {
				or = ""
			}
			switch {
			case T.Under(x.typ) == types.KindMap && at == 1:
				d.Help = append(d.Help, or+"to use the keys alone, loop over them: `for k := range "+c.text(over)+"`")
			case T.Under(x.typ) != types.KindMap:
				d.Help = append(d.Help, or+"to use the indices alone, loop over them: `for i := range "+c.text(over)+"`")
			}
			if o := c.info.Objects[x.root]; n.Op == syntax.Define && x.root != 0 && o.Param && !o.Loop && o.Mode == types.ModeDefault && c.tree.Node(c.bare(n.B)).Kind == syntax.NodeIdent && !c.captured(x.root) && !c.mayBeCleaned(x.typ) {
				kept := map[types.Kind]string{types.KindMap: "map", types.KindArray: "array", types.KindSlice: "slice"}[T.Under(x.typ)]
				or = pick(len(d.Help) > 0, "or ", "")
				typ := c.typeName(o.Type)
				if c.takesRest(x.root) {
					typ = "..." + c.typeName(T.Elem(T.Underlying(o.Type)))
				}
				d.Help = append(d.Help, or+"to take the "+part+"s over, declare the parameter `"+o.Name+" sink "+typ+"`: the loop then owns the "+kept+", and each turn takes one of them out of it")
			}
			c.staysWhole(&d, n, x, part)
			if c.mayBeCleaned(x.typ) && c.givesAway(x) {
				d.Notes = append(d.Notes, "the cleanup method of `"+c.typeName(x.typ)+"` finds every "+part+" in place, so the loop takes none of them out")
			}
			c.report(d)
		}
		if !takes && named(at) && t != types.Invalid && !T.IsCopy(t) {
			refused = at
			if at == 0 {
				key = types.Invalid
			} else {
				value = types.Invalid
			}
		}
	}
	if borrowing && lends {
		if n.Op != syntax.Define && named(1) {
			refused = 1
			v := c.tree.ListAt(n.A, 1)
			c.report(diag.Diagnostic{
				Code:    diag.BorrowMisplaced,
				Message: "a loop that borrows its elements declares the variable that borrows them",
				Primary: diag.Label{Span: c.span(v), Text: "`" + c.text(v) + "` was declared before the loop, and cannot borrow a new element on each turn"},
				Related: []diag.Label{{Span: c.ampSpan(over), Text: "`range &` lends each element in place"}},
				Help:    []string{"declare the variables of the loop with `:=`"},
			})
			value = types.Invalid
		}
	}
	for i := 0; i < count && i < 2; i++ {
		v := c.tree.ListAt(n.A, i)
		t, what := key, "the index of this loop"
		if i == 1 {
			t, what = value, "the element of this loop"
		}
		if x.mode != modeInvalid && T.IsChan(x.typ) {
			what = "what this loop receives"
		}
		isMap := x.mode != modeInvalid && T.Under(x.typ) == types.KindMap
		if isMap && i == 0 {
			what = "the key of this loop"
		}
		if n.Op == syntax.Define {
			if c.tree.Node(v).Kind != syntax.NodeIdent {
				c.report(diag.Diagnostic{
					Code:    diag.NoNewVariables,
					Message: "`:=` declares variables, and `" + c.text(v) + "` is not a name",
					Primary: diag.Label{Span: c.span(v), Text: "only names can stand on the left of `:=`"},
					Help:    []string{"to assign to it, write `=`"},
				})
				continue
			}
			kind := local{}
			switch {
			case !borrowing || !lends || t == types.Invalid:
			case i == 1 && T.Under(t) == types.KindSlice:
				// A borrow of a slice is a window. An element owns its slice, so the
				// variable is the element itself when the loop gives it no other value.
				ro := c.sealed(x.root, n.B)
				_, again := c.rebound(c.tree.Name(v))
				kind = local{window: true, ro: ro, stands: !ro && !again && c.tree.Name(v) != "_", cutAt: c.cut(n.B), sharedAt: c.sharedOn(n.B)}
			case i == 1:
				kind = local{borrow: true, ro: c.sealed(x.root, n.B), cutAt: c.cut(n.B), sharedAt: c.sharedOn(n.B)}
			case isMap && !T.IsCopy(t):
				// The key of an entry is never written.
				kind = local{borrow: T.Under(t) != types.KindSlice, window: T.Under(t) == types.KindSlice, ro: true}
			}
			c.variable(v, t, kind, 0, x.root)
			if kind.borrow && c.ofCopy(x.root) {
				c.spareRead(over)
			}
			continue
		}
		if refused == i && c.tree.Node(c.strip(v)).Kind == syntax.NodeSelector {
			outer := c.fieldAssigned
			c.fieldAssigned = c.strip(v)
			c.expr(v)
			c.fieldAssigned = outer
			continue
		}
		lhs, blank := c.target(v)
		if blank || lhs.mode == modeInvalid || t == types.Invalid {
			continue
		}
		if owned := takes || x.mode != modeInvalid && T.IsChan(x.typ); owned && !T.IsCopy(t) && (T.Under(t) == types.KindSlice && c.takesOwned(v, lhs, v, what) || c.lentInterface(v, lhs, "given another value")) {
			continue
		}
		context, decl := c.contextOf(v)
		c.assignable(t, lhs.typ, v, 0, what, context, decl)
	}
	held := len(c.ranging)
	if !takes && x.mode != modeInvalid && x.root != 0 && (T.Under(x.typ) == types.KindSlice || T.Under(x.typ) == types.KindMap) {
		r := ranged{root: x.root, over: over, fn: c.fn, isMap: T.Under(x.typ) == types.KindMap}
		if count > 0 {
			r.key = c.tree.ListAt(n.A, 0)
		}
		c.ranging = append(c.ranging, r)
	}
	if !named(1) && T.Under(x.typ) == types.KindArray && c.ofCopy(x.root) {
		c.spareRead(over) // only its length is asked for, which its type says
	}
	again := c.loopFrom
	c.repeats(n.C)
	c.targets = append(c.targets, target{node: node, label: label, loop: true, fn: c.fn})
	c.stmt(n.C)
	c.leaveTarget()
	c.loopFrom = again
	kept := []ranged{}
	for i := 0; i < held; i++ {
		kept = append(kept, c.ranging[i])
	}
	c.ranging = kept
	c.closeScope()
}

// loopTakes reports whether a loop over the value of an operand takes it over, as `y := x` does: a whole
// variable, a `sink` parameter, a value that nothing holds yet. What an `or` only looks into stays where it is.
// So does a value whose type has a cleanup method, which finds every element in place.
func (c *checker) loopTakes(node int32, x operand) bool {
	for at := c.bare(node); at != 0; at = c.bare(c.tree.Node(at).A) {
		if c.info.InPlace[at] {
			return false
		}
		switch c.tree.Node(at).Kind {
		case syntax.NodeSelector, syntax.NodeIndex, syntax.NodeSlice, syntax.NodeUnary, syntax.NodeOr, syntax.NodeTypeAssert:
			continue
		}
		break
	}
	return !c.mayBeCleaned(x.typ) && c.givesAway(x)
}

// staysWhole says of a loop that would take over a part of a variable which the function owns why it
// cannot: the variable keeps the part, as a value with a cleanup method does.
func (c *checker) staysWhole(d *diag.Diagnostic, n syntax.Node, x operand, part string) {
	T := &c.info.Types
	o := c.info.Objects[x.root]
	owned := x.root != 0 && o.Func == c.fn && !o.Borrow && !o.Window && !o.Loop && o.call == 0 && o.field == 0 && (!o.Param || o.Mode == types.ModeSink)
	if !owned || n.Op != syntax.Define || c.tree.Node(c.bare(n.B)).Kind != syntax.NodeSelector || c.mayBeCleaned(x.typ) {
		return
	}
	if ok, from := c.movable(x); !ok && c.sharedOn(x.node) == 0 {
		d.Notes = append(d.Notes, "the loop cannot take `"+c.text(n.B)+"` over: that would move it out of "+from)
		if k := T.Under(x.typ); k == types.KindSlice || k == types.KindMap {
			or := pick(len(d.Help) > 0, "or ", "")
			d.Help = append(d.Help, or+"to take the "+part+"s over, leave an empty "+pick(k == types.KindMap, "map", "slice")+" in their place: `range replace(&"+c.text(n.B)+", "+c.typeName(x.typ)+"{})`")
		}
	}
}

// ranged is a slice or a map that a `range` loop around the statement being checked
// ranges over: the loop holds the place until it ends.
type ranged struct {
	root  int32 // the variable the place is part of
	over  int32 // the place
	fn    int32 // the function the loop is in
	isMap bool
	key   int32 // the name that the loop gives the index or the key, or 0
}

// placePath returns the path of a place from its variable: one entry for every field,
// index and pointer on the way, and an index that is a constant has its number there.
// ok is false for anything else.
func (c *checker) placePath(node int32) ([]string, bool) {
	node = c.bare(node)
	n := c.tree.Node(node)
	switch n.Kind {
	case syntax.NodeIdent:
		return []string{}, true
	case syntax.NodeSelector:
		path, ok := c.placePath(n.A)
		path = append(path, "."+c.tree.Name(n.B))
		return path, ok
	case syntax.NodeIndex:
		path, ok := c.placePath(n.A)
		at := "[]"
		if i, whole := constant.ToInt(c.info.ValueOf[n.B]); whole && c.info.ValueOf[n.B].Kind != constant.Unknown && i.Fits(63, true) && c.info.Types.Under(c.info.TypeOf[n.A]) != types.KindMap {
			at = "[" + strconv.FormatUint(i.Uint64(), 10) + "]"
		}
		path = append(path, at)
		return path, ok
	case syntax.NodeUnary:
		if n.Op == syntax.Mul {
			path, ok := c.placePath(n.A)
			path = append(path, "*")
			return path, ok
		}
	}
	return []string{}, false
}

// heldByLoop reports an assignment to a slice or a map inside a loop that ranges over
// it, or to something the slice or map is part of. The loop holds the place while it
// runs: the body may change elements and entries, and may not give the place another
// value. It says whether it reported.
func (c *checker) heldByLoop(node int32, x operand) bool {
	if x.root == 0 || len(c.ranging) == 0 {
		return false
	}
	written, ok := c.placePath(node)
	if !ok {
		return false
	}
	for i := len(c.ranging) - 1; i >= 0; i-- {
		r := c.ranging[i]
		if r.root != x.root || r.fn != c.fn {
			continue
		}
		held, known := c.placePath(r.over)
		if !known || len(written) > len(held) {
			continue
		}
		prefix := true
		for k := range written {
			a, b := written[k], held[k]
			prefix = prefix && (a == b || a == "[]" && b[0] == '[' || b == "[]" && a[0] == '[')
		}
		if !prefix {
			continue
		}
		what, may, way := "slice", "the body of the loop may assign elements, and may not grow, shorten or replace the slice", "a loop that counts, `for i := 0; i < len("+c.text(r.over)+"); i++`, holds nothing: its body may change `"+c.text(r.over)+"` freely"
		if r.isMap {
			what, may, way = "map", "the body of the loop may assign, insert and delete entries, and may not replace the map", "build the new map in another variable, and assign it after the loop"
		}
		d := diag.Diagnostic{
			Code:    diag.HeldByLoop,
			Message: "`" + c.text(node) + "` cannot be assigned inside a loop that ranges over it",
			Primary: diag.Label{Span: c.span(node), Text: "this would replace the " + what + " that the loop is walking"},
			Related: []diag.Label{{Span: c.span(r.over), Text: "the loop holds `" + c.text(r.over) + "` until it ends"}},
			Notes:   []string{"a `range` loop holds the " + what + " it ranges over while it runs: " + may},
			Help:    []string{way},
		}
		if len(written) < len(held) && c.text(node) != c.text(r.over) {
			d.Message = "`" + c.text(node) + "` cannot be assigned inside a loop that ranges over `" + c.text(r.over) + "`"
			d.Primary.Text = "the " + what + " that the loop is walking is part of this"
		}
		if by := c.sharedOn(r.over); by != 0 && c.isPath(by) {
			// The loop reads what is shared: any owner keeps it, and nobody changes it.
			owner, over := c.span(by), c.span(r.over)
			name := c.spare(c.lastName(by), "own", "kept", "held")
			all := c.tree.Text(r.over)
			d.Primary.Text = "the " + what + " that the loop is walking is reached through this"
			d.Notes = []string{"a `range` loop holds the " + what + " it ranges over while it runs, and `" + c.text(by) + "` is the owner that it is reached through: were `" + c.text(by) + "` given another value, this one could end"}
			d.Help = []string{"let the loop have an owner of its own: `" + name + " := " + c.text(by) + "` before the loop, and `range " + all[:owner.Start-over.Start] + name + all[owner.End-over.Start:] + "`; the copy costs a count, and what is shared is not copied"}
		}
		c.report(d)
		return true
	}
	return false
}

// caseValues counts the values that the clauses of a `switch` list.
func (c *checker) caseValues(clauses int32) int {
	count := 0
	for i := 0; i < c.tree.ListLen(clauses); i++ {
		count += c.tree.ListLen(c.tree.Node(c.tree.ListAt(clauses, i)).A)
	}
	return count
}

// caseOfAnotherType is the message on a `case` that was read as x at the node v and cannot be
// compared with the value of its `switch`.
func (c *checker) caseOfAnotherType(value int32, tag operand, v int32, x operand) diag.Diagnostic {
	d := diag.Diagnostic{
		Code:    diag.MismatchedTypes,
		Message: "this `case` is " + c.kindOf(x) + ", but the `switch` compares values of type `" + c.typeName(tag.typ) + "`",
		Primary: diag.Label{Span: c.span(v), Text: "this is " + c.kindOf(x)},
		Related: []diag.Label{{Span: c.span(value), Text: "this is `" + c.typeName(tag.typ) + "`"}},
		Notes:   []string{"each `case` is compared with the value of the `switch` using `==`, so they must be of one type"},
	}
	takes := func(value types.Type) bool { return c.way(x, value).state == wayFound }
	if !c.readPacked(&d, value, tag.typ, takes) && !c.readPacked(&d, v, x.typ, func(value types.Type) bool { return value == tag.typ }) {
		c.stillToCome(&d, value, tag.typ, func(elem types.Type) bool { return c.way(x, elem).state == wayFound })
	}
	return d
}

func (c *checker) switchStmt(node int32, label string) {
	T := &c.info.Types
	n := c.tree.Node(node)
	c.open()
	if n.A != 0 {
		c.header(n.A)
	}
	tag := invalid()
	noneOnly, held := false, false
	if n.B != 0 {
		tag = c.expr(n.B)
		c.single(&tag)
		c.defaultType(&tag)
		if _, _, held = c.cursorsMeet(tag.typ, tag.typ); held && tag.mode != modeInvalid {
			c.switchHeld(node, n.B, tag)
		}
		// An optional of a type without `==` can still be asked whether it is there:
		// `case none` looks at nothing it holds. Any other case is reported where it
		// stands.
		noneOnly = tag.mode != modeInvalid && !held && !T.Comparable(tag.typ) && T.Under(tag.typ) == types.KindOptional
		if tag.mode != modeInvalid && !held && !T.Comparable(tag.typ) && !noneOnly {
			d := diag.Diagnostic{
				Code:    diag.NotComparable,
				Message: "a `switch` compares its value with each `case`, and values of type `" + c.typeName(tag.typ) + "` cannot be compared",
				Primary: diag.Label{Span: c.span(n.B), Text: "`==` is not defined on `" + c.typeName(tag.typ) + "`"},
			}
			d.Notes, d.Help = c.noEquality(tag.typ)
			if T.Points(tag.typ) && T.Comparable(T.Elem(T.Underlying(tag.typ))) {
				d.Help = []string{"to compare the values that they lead to, write `*` before the value of the `switch` and of each `case`, as in `switch *a { case *b: }`"}
			}
			if T.IsUnion(tag.typ) {
				d.Help = []string{"switch on the type it holds: `switch v := " + c.tree.Text(n.B) + ".(type) { ... }`"}
			}
			c.report(d)
			tag.mode = modeInvalid
		}
	}
	c.targets = append(c.targets, target{node: node, label: label, fn: c.fn})
	seen := map[string]int32{}
	defaultAt := int32(0)
	cases := c.tree.ListLen(n.C)
	// A switch on a closed enum names every member or has a `default`: which members
	// the cases name, and the first case that is no constant, which names none.
	closed := tag.mode != modeInvalid && c.isEnum(tag.typ)
	named := map[int64]bool{}
	opaque, flawed := int32(0), false
	for i := 0; i < cases; i++ {
		clause := c.tree.ListAt(n.C, i)
		cn := c.tree.Node(clause)
		reported := len(c.diags)
		if cn.Flag&syntax.FlagDefault != 0 {
			if defaultAt != 0 {
				c.report(diag.Diagnostic{
					Code:    diag.DuplicateCase,
					Message: "this `switch` has two `default` clauses",
					Primary: diag.Label{Span: source.Span{Start: cn.Span.Start, End: cn.Span.Start + len("default")}, Text: "a second `default`"},
					Related: []diag.Label{{Span: source.Span{Start: c.span(defaultAt).Start, End: c.span(defaultAt).Start + len("default")}, Text: "the first is here"}},
				})
			} else {
				defaultAt = clause
			}
		}
		for k := 0; k < c.tree.ListLen(cn.A); k++ {
			v := c.tree.ListAt(cn.A, k)
			x := c.expr(v)
			if n.B == 0 {
				c.condition(&x, "case")
				continue
			}
			if x.mode == modeNone {
				// `case none:` asks whether an optional is absent.
				switch {
				case tag.mode == modeInvalid:
				case T.Under(tag.typ) != types.KindOptional:
					d := diag.Diagnostic{
						Code:    diag.NeverAbsent,
						Message: "`" + c.text(n.B) + "` is always there: it is " + c.describe(tag),
						Primary: diag.Label{Span: c.span(v), Text: "only an optional, written `T?`, can be compared with `none`"},
						Related: []diag.Label{{Span: c.span(n.B), Text: "this is " + c.kindOf(tag)}},
					}
					c.oneValue(&d, n.B, tag.typ)
					c.stillToCome(&d, n.B, tag.typ, func(types.Type) bool { return true })
					c.report(d)
				default:
					if first, twice := seen["none"]; twice {
						c.report(diag.Diagnostic{
							Code:    diag.DuplicateCase,
							Message: "`none` appears in two cases of this `switch`",
							Primary: diag.Label{Span: c.span(v), Text: "this case can never be chosen"},
							Related: []diag.Label{{Span: c.span(first), Text: "the first case with this value"}},
							Notes:   []string{"the cases are tried in order, and the first that matches is taken"},
						})
						continue
					}
					seen["none"] = v
					if held {
						c.caseHeld(cn.A, k, n.B, x)
						continue
					}
					c.follow(&x, way{state: wayFound, steps: []Conv{{Kind: ConvNone, To: tag.typ}}}, tag.typ)
				}
				continue
			}
			c.single(&x)
			if x.mode == modeInvalid || tag.mode == modeInvalid {
				c.defaultType(&x)
				continue
			}
			if noneOnly {
				notes := []string{"an optional can be compared when the type it holds can, and `" + c.typeName(T.Elem(tag.typ)) + "` cannot: slices and maps have no `==`"}
				help := []string{"`case none` is the one case such a `switch` can have; to look at the value, take it out first with `if v := " + c.tree.Text(n.B) + "`"}
				if _, _, ok := c.cursorOf(T.Elem(tag.typ)); ok {
					notes, help = c.noEquality(tag.typ)
				}
				c.report(diag.Diagnostic{
					Code:    diag.NotComparable,
					Message: "this `case` is compared with `" + c.text(n.B) + "` using `==`, and values of type `" + c.typeName(tag.typ) + "` cannot be compared",
					Primary: diag.Label{Span: c.span(v), Text: "`==` is not defined on `" + c.typeName(tag.typ) + "`"},
					Related: []diag.Label{{Span: c.span(n.B), Text: "this is " + c.kindOf(tag)}},
					Notes:   notes,
					Help:    help,
				})
				c.defaultType(&x)
				tag.mode = modeInvalid
				continue
			}
			if held {
				if _, _, ok := c.cursorsMeet(tag.typ, x.typ); ok {
					c.caseHeld(cn.A, k, n.B, x)
					continue
				}
				d := c.caseOfAnotherType(n.B, tag, v, x)
				c.cursorBeside(&d, tag, x)
				if len(d.Fixes) > 0 && c.caseValues(n.C) > 1 {
					// The other cases are written for the value as it stands.
					d.Help, d.Fixes = []string{"to compare the Refs, write `" + d.Fixes[0].Replacement + "` as the value of the `switch`, and a Ref in each `case`"}, []diag.Fix{}
				}
				if at := x.typ; T.Kind(at) == types.KindOptional && c.info.Types.Elem(at) == tag.typ {
					// The value is of a type declared over a cursor, and the case may be none.
					d.Notes, d.Help = c.noEquality(at)
				}
				c.report(d)
				continue
			}
			// The two are compared as `tag == case` would compare them, and that may
			// wrap the value of the switch for this one case: an `int` compared with
			// an `int?` is made an `int?`. What `==` would record on the value itself
			// is recorded on the case, since the value keeps its type for the others.
			if !T.IsUntyped(x.typ) && !T.Comparable(x.typ) && c.viaInterface(x, tag.typ) && c.way(x, tag.typ).state == wayFound {
				// As for `==`: the case would be stored in an interface value and then
				// compared, and for a type without `==` that could only panic.
				notes := []string{"two interface values are equal when they hold values of the same type that are equal; for a type without `==` there is no answer, and the comparison stops the program with a panic"}
				why, help := c.noEquality(x.typ)
				notes = append(notes, why...)
				if !T.Mentions(x.typ) {
					help = []string{} // it is about two values of that type
				}
				c.report(diag.Diagnostic{
					Code:    diag.NotComparable,
					Message: "`" + c.text(v) + "` is of type `" + c.typeName(x.typ) + "`, whose values cannot be compared with `==`",
					Primary: diag.Label{Span: c.span(v), Text: "this would be stored in " + c.a(tag.typ) + " and then compared"},
					Related: []diag.Label{{Span: c.span(n.B), Text: "a `switch` compares this with each `case` using `==`"}},
					Notes:   notes,
					Help:    help,
				})
				continue
			}
			before, t := x, tag
			key, shown, leaf := c.caseKey(x, tag.typ)
			kept := c.info.Conv[t.node]
			c.caseNode, c.caseTag = v, t.node
			// A `case` compares: a constant beside a value of a type with a cleanup
			// method makes no value of the type.
			operands := c.operands
			c.operands = true
			fits := c.unify(&t, &x, true, true)
			c.operands = operands
			c.caseNode, c.caseTag = 0, 0
			if !fits && c.unwrapFirst(tag, before, "a `case` is compared using `==`, which needs a value on each side", true) {
				continue
			}
			if !fits {
				d := c.caseOfAnotherType(n.B, tag, v, before)
				c.cursorBeside(&d, before, tag)
				// A number beside a union of closed enums names no member by itself.
				c.constantInUnion(&d, v, tag.typ, before.mode == modeConst && T.IsUntyped(before.typ))
				c.report(d)
				continue
			}
			if c.info.Conv[t.node] != kept {
				c.info.Tag[v] = c.info.Conv[t.node]
				c.info.Conv[t.node] = kept
			}
			if x.mode == modeInvalid || t.mode == modeInvalid {
				continue
			}
			if !T.Comparable(t.typ) {
				d := diag.Diagnostic{
					Code:    diag.NotComparable,
					Message: "this `case` is compared with `" + c.text(n.B) + "` using `==`, and values of type `" + c.typeName(t.typ) + "` cannot be compared",
					Primary: diag.Label{Span: c.span(v), Text: "this is " + c.kindOf(before)},
					Related: []diag.Label{{Span: c.span(n.B), Text: "this is " + c.kindOf(tag)}},
				}
				d.Notes, d.Help = c.noEquality(t.typ)
				c.report(d)
				continue
			}
			if closed && x.mode == modeConst && x.val.Kind == constant.Integer {
				// Outside its package a member that is not exported is named by no
				// case, whichever way its number is written: such a switch has a
				// `default`, which is what lets the package add members later.
				if m, ok := c.memberOf(tag.typ, x.val.I); ok && (T.Package(tag.typ) < 0 || !c.hidden(m.Name, T.Package(tag.typ))) {
					named[m.Value] = true
				}
			} else if closed && opaque == 0 {
				opaque = v
			}
			if key == "" {
				continue
			}
			if first, twice := seen[key]; twice {
				d := diag.Diagnostic{
					Code:    diag.DuplicateCase,
					Message: "the value " + shown + " appears in two cases of this `switch`",
					Primary: diag.Label{Span: c.span(v), Text: "this case can never be chosen"},
					Related: []diag.Label{{Span: c.span(first), Text: "the first case with this value"}},
					Notes:   []string{"the cases are tried in order, and the first that matches is taken"},
				}
				if m, ok := c.memberOf(tag.typ, x.val.I); closed && ok {
					d.Message = "the member `" + m.Name + "` appears in two cases of this `switch`"
					shown = "`" + m.Name + "`"
				}
				if c.tree.Text(first) != c.tree.Text(v) {
					// Two spellings of one value, as `0.1` and `0.10000000001` are in a
					// `float32`: say what they both are.
					d.Message = "`" + c.text(v) + "` is the value of an earlier case of this `switch`"
					d.Notes = append(d.Notes, "`"+c.text(first)+"` and `"+c.text(v)+"` are the same value of type `"+c.typeName(leaf)+"`: "+shown)
				}
				c.report(d)
				continue
			}
			seen[key] = v
		}
		if len(c.diags) != reported {
			flawed = true
		}
		c.open()
		outer := c.fallOK
		c.fallOK = 0
		if length := c.tree.ListLen(cn.B); length > 0 {
			last := c.tree.ListAt(cn.B, length-1)
			if c.tree.Node(last).Kind == syntax.NodeFallthrough {
				c.fallOK = last
				if i == cases-1 {
					c.report(diag.Diagnostic{
						Code:    diag.MisplacedBranch,
						Message: "`fallthrough` in the last clause of a `switch` has nowhere to go",
						Primary: diag.Label{Span: c.span(last), Text: "no clause follows this one"},
						Fixes:   []diag.Fix{{Span: c.lineOf(last), Replacement: "", Text: "remove it"}},
					})
				}
			}
		}
		c.stmtList(cn.B)
		c.fallOK = outer
		c.closeScope()
	}
	switch {
	case !closed && defaultAt == 0 && tag.mode != modeInvalid && n.B != 0:
		c.needsDefault(node, n.B, tag.typ)
	case closed && defaultAt == 0 && !flawed:
		c.enumSwitch(node, tag.typ, named, opaque)
	case closed && defaultAt == 0:
		// A case of the switch has a mistake of its own. Which members the switch
		// names is not known until that is mended, so it is taken to name them all:
		// one mistake gets one message, and none about a function that reaches its end.
		c.info.Aux[node] = SwitchReported
	}
	c.leaveTarget()
	c.closeScope()
}

// caseKey names the constant of a `case` together with the type it is compared as, so
// that two cases with one value are found also when the value is wrapped on its way:
// the `1` of `case 1` in a switch over an `int?`, or over an `any`. shown is the value
// alone, for the message. Both are empty for a case that is not a constant.
func (c *checker) caseKey(x operand, tag types.Type) (string, string, types.Type) {
	T := &c.info.Types
	if x.mode != modeConst {
		return "", "", types.Invalid
	}
	leaf := x.typ
	if T.IsUntyped(x.typ) {
		w := c.way(x, tag)
		if w.state != wayFound || w.leaf == types.Invalid {
			return "", "", types.Invalid
		}
		leaf = w.leaf
	}
	before := c.diags
	v, fits := c.represent(x.val, leaf, x.node)
	c.diags = before
	if !fits {
		return "", "", types.Invalid
	}
	return strconv.Itoa(int(leaf)) + " " + v.String(), v.String(), leaf
}

// lineOf returns the span of the whole line a statement stands on, with its line
// break, when the statement is alone on it. A fix that removes the statement removes
// that. Otherwise it is the span of the statement.
func (c *checker) lineOf(node int32) source.Span {
	span := c.span(node)
	text := c.tree.File.Text
	start, end := span.Start, span.End
	for start > 0 && (text[start-1] == ' ' || text[start-1] == '\t') {
		start--
	}
	for end < len(text) && (text[end] == ' ' || text[end] == '\t') {
		end++
	}
	if (start == 0 || text[start-1] == '\n') && end < len(text) && text[end] == '\n' {
		return source.Span{Start: start, End: end + 1}
	}
	return span
}

// ---- Leaving a statement

// collectLabels finds the labels of a function body, which are in scope in all of it.
func (c *checker) collectLabels(node int32) {
	if node == 0 {
		return
	}
	n := c.tree.Node(node)
	// A statement can stand anywhere an expression can, in the block of an `or`: the
	// whole tree of the body is searched.
	if n.Kind == syntax.NodeLabeled {
		name := c.tree.Name(n.A)
		twice := false
		for _, l := range c.labels {
			if l.name == name {
				c.report(diag.Diagnostic{
					Code:    diag.Redeclared,
					Message: "label `" + name + "` is declared twice",
					Primary: diag.Label{Span: c.span(n.A), Text: "declared again here"},
					Related: []diag.Label{{Span: c.span(l.ident), Text: "first declared here"}},
					Notes:   []string{"a label can be declared only once in a function"},
				})
				twice = true
			}
		}
		if !twice {
			c.labels = append(c.labels, label{name: name, ident: n.A, on: n.B})
		}
	}
	if n.Kind == syntax.NodeFuncLit {
		return // a function literal has labels of its own
	}
	for _, child := range c.tree.Children(node) {
		c.collectLabels(child)
	}
}

func (c *checker) branch(node int32) {
	n := c.tree.Node(node)
	word := "break"
	if n.Kind == syntax.NodeContinue {
		word = "continue"
	}
	leave := func(t target) {
		c.info.Aux[node] = t.node
		if n.Kind == syntax.NodeBreak {
			c.broken[t.node] = true
		}
		c.leavesThrough(t, n.Kind == syntax.NodeContinue)
	}
	if n.A == 0 {
		for i := len(c.targets) - 1; i >= 0; i-- {
			if n.Kind == syntax.NodeBreak || c.targets[i].loop {
				if c.targets[i].asks != 0 && n.Kind == syntax.NodeBreak {
					c.staysInside(node, i)
				}
				leave(c.targets[i])
				return
			}
		}
		d := diag.Diagnostic{
			Code:    diag.MisplacedBranch,
			Message: "`" + word + "` is not inside a loop",
			Primary: diag.Label{Span: n.Span, Text: "there is no loop here to go on with"},
		}
		if n.Kind == syntax.NodeBreak {
			d.Message = "`break` is not inside a loop, a `switch` or a `select`"
			d.Primary.Text = "there is nothing here to leave"
			if c.fn >= 0 && len(c.info.Funcs[c.fn].Results) == 0 {
				d.Help = []string{"to leave the function, write `return`"}
			}
		}
		c.report(d)
		return
	}
	name := c.tree.Name(n.A)
	at := -1
	names := []string{}
	for i, l := range c.labels {
		names = append(names, l.name)
		if l.name == name {
			at = i
		}
	}
	if at < 0 {
		d := diag.Diagnostic{
			Code:    diag.UndefinedLabel,
			Message: "label `" + name + "` is not declared in this function",
			Primary: diag.Label{Span: c.span(n.A), Text: "no statement has this label"},
		}
		if similar, found := closest(name, names); found {
			d.Fixes = []diag.Fix{{Span: c.span(n.A), Replacement: similar, Text: "a label with a similar name exists"}}
			// The label that was most likely meant is not also reported as unused.
			for i, l := range c.labels {
				if l.name == similar {
					l.used = true
					c.labels[i] = l
				}
			}
		} else {
			d.Help = []string{"a label is written before a loop, as in `" + name + ":` on the line above `for`"}
		}
		c.report(d)
		return
	}
	l := c.labels[at]
	l.used = true
	c.labels[at] = l
	for i := len(c.targets) - 1; i >= 0; i-- {
		if c.targets[i].label != name {
			continue
		}
		if n.Kind == syntax.NodeContinue && !c.targets[i].loop {
			kind := pick(c.tree.Node(c.targets[i].node).Kind == syntax.NodeSelect, "a `select`", "a `switch`")
			c.report(diag.Diagnostic{
				Code:    diag.MisplacedBranch,
				Message: "`continue` goes on with a loop, and label `" + name + "` names " + kind,
				Primary: diag.Label{Span: c.span(n.A), Text: "not the label of a loop"},
				Related: []diag.Label{{Span: c.span(l.ident), Text: "`" + name + "` labels " + kind}},
			})
			return
		}
		leave(c.targets[i])
		return
	}
	switch c.tree.Node(l.on).Kind {
	case syntax.NodeFor, syntax.NodeRange, syntax.NodeSwitch, syntax.NodeTypeSwitch, syntax.NodeSelect:
	default:
		d := diag.Diagnostic{
			Code:    diag.MisplacedBranch,
			Message: "label `" + name + "` stands before a statement that is no loop, no `switch` and no `select`",
			Primary: diag.Label{Span: c.span(n.A), Text: "not the label of something that `break` can leave"},
			Related: []diag.Label{{Span: c.span(l.ident), Text: "`" + name + "` is declared here"}},
			Help:    []string{"write the label on the line above the loop, the `switch` or the `select` that is meant"},
		}
		if word == "continue" {
			d.Primary.Text = "not the label of a loop"
			d.Help = []string{"write the label on the line above the loop that is meant"}
		}
		c.report(d)
		return
	}
	c.report(diag.Diagnostic{
		Code:    diag.MisplacedBranch,
		Message: "`" + word + " " + name + "` is not inside the statement that `" + name + "` labels",
		Primary: diag.Label{Span: n.Span, Text: "outside the statement labelled `" + name + "`"},
		Related: []diag.Label{{Span: c.span(l.ident), Text: "`" + name + "` is declared here"}},
		Notes:   []string{"a label names the loop, the `switch` or the `select` written after it, and `" + word + "` can refer to it only from inside that statement"},
	})
}

// resultNode returns the node that declares result i of a function: its name, or its
// type when it has none.
func (c *checker) resultNode(fi int32, i int) int32 {
	if through := c.info.Funcs[fi].Through; through != 0 {
		return through
	}
	sig := c.tree.Node(c.tree.Node(c.info.Funcs[fi].Decl).B)
	at := 0
	for g := 0; g < c.tree.ListLen(sig.B); g++ {
		group := c.tree.Node(c.tree.ListAt(sig.B, g))
		names := c.tree.ListLen(group.A)
		if names == 0 {
			if at == i {
				return group.B
			}
			at++
			continue
		}
		if i < at+names {
			return c.tree.ListAt(group.A, i-at)
		}
		at += names
	}
	return 0
}

// resultsSpan returns the span of the results in a function's signature.
// nameSpan returns where a label names a function: its name, or the keyword of a
// function literal.
func (c *checker) nameSpan(fi int32) source.Span {
	f := c.info.Funcs[fi]
	if name := c.tree.Node(f.Decl).A; !f.Lit && name != 0 {
		return c.span(name)
	}
	at := c.span(f.Decl).Start
	return source.Span{Start: at, End: at + len("func")}
}

func (c *checker) resultsSpan(fi int32) source.Span {
	sig := c.tree.Node(c.tree.Node(c.info.Funcs[fi].Decl).B)
	count := c.tree.ListLen(sig.B)
	return source.Span{Start: c.span(c.tree.ListAt(sig.B, 0)).Start, End: c.span(c.tree.ListAt(sig.B, count-1)).End}
}

func (c *checker) returnStmt(node int32) {
	T := &c.info.Types
	n := c.tree.Node(node)
	if c.fn < 0 {
		// In the `or` block of the value of a package variable.
		for i := 0; i < c.tree.ListLen(n.A); i++ {
			x := c.expr(c.tree.ListAt(n.A, i))
			c.discard(&x)
		}
		c.report(diag.Diagnostic{
			Code:    diag.MisplacedBranch,
			Message: "`return` is used outside a function",
			Primary: diag.Label{Span: n.Span, Text: "there is no function here to return from"},
			Notes:   []string{"the value of a package variable is computed before `main` starts"},
			Help:    []string{"end the block with the value to use instead, or stop the program with `panic`"},
		})
		return
	}
	// In the body of a loop over a function, the function around the loop returns.
	fn := c.returnsFrom()
	f := c.info.Funcs[fn]
	if fn != c.fn && c.namesResults(n.A, f) {
		c.returnsThrough(true)
		c.info.Aux[node] = ReturnsStanding
		for i := 0; i < c.tree.ListLen(n.A); i++ {
			c.expr(c.tree.ListAt(n.A, i))
		}
		return
	}
	c.returnsThrough(c.tree.ListLen(n.A) == 0)
	f = c.info.Funcs[fn]
	decl := c.tree.Node(f.Decl)
	count, results := c.tree.ListLen(n.A), len(f.Results)
	nth, with, said := c.nth, c.returnedWith, c.clauseSaid
	defer func() { c.nth, c.returnedWith, c.clauseSaid = nth, with, said }()
	c.nth, c.returnedWith, c.clauseSaid = 0, n.A, diag.Fix{}
	if count == 1 && results == 1 && c.info.Lends(f) {
		c.returnPlace(c.tree.ListAt(n.A, 0), fn)
		return
	}
	if f.Fails {
		c.returnResult(node)
		return
	}
	values := source.Span{}
	if count > 0 {
		values = source.Span{Start: c.span(c.tree.ListAt(n.A, 0)).Start, End: c.span(c.tree.ListAt(n.A, count-1)).End}
	}
	check := func() []operand {
		list := []operand{}
		for i := 0; i < count; i++ {
			x := c.expr(c.tree.ListAt(n.A, i))
			if x.mode != modeNone {
				// `none` is not asked for its type here: the number of values is the
				// mistake, and one mistake gets one message.
				c.single(&x)
				c.defaultType(&x)
			}
			list = append(list, x)
		}
		return list
	}
	switch {
	case count == 0 && results == 0:
	case count == 0:
		if c.info.Objects[f.Results[0]].Name != "" {
			return // the named results are returned as they stand
		}
		d := diag.Diagnostic{
			Code:    diag.WrongResultCount,
			Message: "this `return` gives no value, but " + f.shown() + " returns " + plural(results, "value"),
			Primary: diag.Label{Span: n.Span, Text: "a value is missing"},
			Related: []diag.Label{{Span: c.resultsSpan(fn), Text: f.shown() + " promises this"}},
		}
		if c.sharedSaid["result "+strconv.Itoa(int(fn))] {
			return // `shared = x > 1; return`: the first line was reported
		}
		if rt := c.info.Objects[f.Results[0]].Type; results == 1 && c.info.Types.Kind(rt) == types.KindOptional {
			d.Primary.Text = "a value, or `none`, is missing"
			d.Fixes = []diag.Fix{{Span: source.Span{Start: n.Span.End, End: n.Span.End}, Replacement: " none", Text: "to return no value, say so with `none`"}}
		}
		c.sharedResult(&d, 0)
		c.report(d)
	case results == 0:
		list := check()
		d := diag.Diagnostic{
			Code:    diag.WrongResultCount,
			Message: f.shown() + " has no result, but this `return` gives " + plural(count, "value"),
			Primary: diag.Label{Span: values, Text: "unexpected"},
			Related: []diag.Label{{Span: c.nameSpan(fn), Text: f.shown() + " is declared here without a result"}},
		}
		entry := !f.Method && (f.Name == "main" || f.Name == "init")
		switch {
		case count == 1 && list[0].mode == modeNone:
			d.Primary.Text = "`none` is the absent value of an optional, and there is no result to be absent"
			d.Fixes = []diag.Fix{{Span: source.Span{Start: n.Span.Start + len("return"), End: values.End}, Replacement: "", Text: "to leave the function, write `return` alone"}}
		case count == 1 && list[0].mode != modeInvalid && !entry && (T.IsBasic(list[0].typ) || T.Kind(list[0].typ) == types.KindNamed):
			end := c.span(decl.B).End
			d.Fixes = []diag.Fix{{Span: source.Span{Start: end, End: end}, Replacement: " " + c.typeName(list[0].typ), Text: "declare the result"}}
		}
		if clause := c.tree.Node(decl.B).E; clause != 0 {
			// `func (r Reader) pending() from r.buf`: the result was forgotten.
			d.Related = append(d.Related, diag.Label{Span: c.span(clause), Text: "the clause says what the result borrows from"})
			d.Fixes = []diag.Fix{}
			if at := c.span(clause).Start; count == 1 && list[0].mode != modeInvalid && list[0].mode != modeNone && !T.IsUntyped(list[0].typ) {
				d.Fixes = []diag.Fix{{Span: source.Span{Start: at, End: at}, Replacement: c.typeName(list[0].typ) + " ", Text: "declare the result in front of the clause"}}
			} else {
				d.Help = []string{"declare the result in front of the clause"}
			}
		}
		c.report(d)
	case count == results:
		for i := 0; i < count; i++ {
			c.nth, c.returned = i, c.strip(c.tree.ListAt(n.A, i))
			if results > 1 && c.info.LendsAt(f, i) {
				c.returnPlace(c.tree.ListAt(n.A, i), fn)
				continue
			}
			context := "the result of " + f.shown()
			if results > 1 {
				context = "result " + strconv.Itoa(i+1) + " of " + f.shown()
			}
			c.expects(c.tree.ListAt(n.A, i), c.info.Objects[f.Results[i]].Type, context)
			// A function literal in the value has `return` statements of its own.
			outer, outerTo := c.returning, c.returningTo
			c.returning, c.returningTo = c.strip(c.tree.ListAt(n.A, i)), c.info.Objects[f.Results[i]].Type
			if fn == c.fn && c.info.Source(f) != 0 {
				// What a function with `from` returns may borrow from the parameter
				// that the clause names.
				c.expect(c.tree.ListAt(n.A, i), useReturned)
			}
			x := c.expr(c.tree.ListAt(n.A, i))
			c.useNode = 0
			before := x
			c.assign(&x, c.info.Objects[f.Results[i]].Type, context, c.resultNode(fn, i))
			c.noWindow(x, "returned")
			c.given(before, &x, "returned")
			c.returning, c.returningTo = outer, outerTo
		}
	case count == 1:
		value := c.tree.ListAt(n.A, 0)
		x := c.expr(value)
		if parts, ok := c.partsFor(x, results, 0, 0); ok {
			n.A = parts
			c.tree.Nodes[node] = n
			c.returnStmt(node)
			return
		}
		if x.mode == modeValue && T.Kind(x.typ) == types.KindTuple && T.Count(x.typ) == results {
			for i := 0; i < results; i++ {
				c.assignable(T.At(x.typ, i), c.info.Objects[f.Results[i]].Type, value, i, "result "+strconv.Itoa(i+1)+" of `"+c.text(value)+"`", "result "+strconv.Itoa(i+1)+" of "+f.shown(), c.resultNode(fn, i))
			}
			return
		}
		if x.mode == modeInvalid {
			return
		}
		gives := "1 value"
		if x.mode == modeValue && T.Kind(x.typ) == types.KindTuple {
			gives = strconv.Itoa(T.Count(x.typ)) + " values"
		} else {
			c.single(&x)
			c.defaultType(&x)
			if x.mode == modeInvalid {
				return
			}
		}
		c.report(diag.Diagnostic{
			Code:    diag.WrongResultCount,
			Message: f.shown() + " returns " + plural(results, "value") + ", but this `return` gives " + gives,
			Primary: diag.Label{Span: values, Text: gives},
			Related: []diag.Label{{Span: c.resultsSpan(fn), Text: f.shown() + " promises " + plural(results, "value")}},
		})
	default:
		check()
		c.report(diag.Diagnostic{
			Code:    diag.WrongResultCount,
			Message: f.shown() + " returns " + plural(results, "value") + ", but this `return` gives " + strconv.Itoa(count),
			Primary: diag.Label{Span: values, Text: plural(count, "value")},
			Related: []diag.Label{{Span: c.resultsSpan(fn), Text: f.shown() + " promises " + plural(results, "value")}},
		})
	}
}

// terminates reports whether a statement always leaves the function or never ends, by
// Go's rules for terminating statements. A function with results must end in one.
func (c *checker) terminates(node int32) bool {
	if node == 0 {
		return false
	}
	n := c.tree.Node(node)
	switch n.Kind {
	case syntax.NodeReturn:
		return true
	case syntax.NodeExprStmt:
		call := c.info.Calls[c.strip(n.A)]
		return call.Kind == CallBuiltin && call.Builtin == BuiltinPanic
	case syntax.NodeBlock:
		length := c.tree.ListLen(n.A)
		return length > 0 && c.terminates(c.tree.ListAt(n.A, length-1))
	case syntax.NodeUnsafe:
		return c.terminates(n.A)
	case syntax.NodeIf:
		return n.D != 0 && c.terminates(n.C) && c.terminates(n.D)
	case syntax.NodeFor:
		return n.B == 0 && !c.broken[node]
	case syntax.NodeLabeled:
		return c.terminates(n.B)
	case syntax.NodeSwitch:
		if c.broken[node] {
			return false
		}
		hasDefault := false
		for i := 0; i < c.tree.ListLen(n.C); i++ {
			clause := c.tree.Node(c.tree.ListAt(n.C, i))
			if clause.Flag&syntax.FlagDefault != 0 {
				hasDefault = true
			}
			length := c.tree.ListLen(clause.B)
			if length == 0 {
				return false
			}
			last := c.tree.ListAt(clause.B, length-1)
			if c.tree.Node(last).Kind != syntax.NodeFallthrough && !c.terminates(last) {
				return false
			}
		}
		// A switch on a closed enum that names every member has a clause for every
		// value, as a type switch over a union has. One that does not was reported, and
		// is taken to name them here: the message about the missing cases is the only
		// one.
		return hasDefault || c.info.Aux[node] != 0
	case syntax.NodeSelect:
		// A `select` goes on in one of its clauses only, and one that has none waits for ever.
		if c.broken[node] {
			return false
		}
		for i := 0; i < c.tree.ListLen(n.A); i++ {
			clause := c.tree.Node(c.tree.ListAt(n.A, i))
			length := c.tree.ListLen(clause.B)
			if length == 0 || !c.terminates(c.tree.ListAt(clause.B, length-1)) {
				return false
			}
		}
		return true
	case syntax.NodeTypeSwitch:
		// A type switch that covers every member of a union has a clause for every value.
		// One that does not was reported, and is taken to cover them here: the message
		// about the missing cases is the only one.
		if c.broken[node] || c.info.Aux[node] == 0 {
			return false
		}
		for i := 0; i < c.tree.ListLen(n.C); i++ {
			clause := c.tree.Node(c.tree.ListAt(n.C, i))
			length := c.tree.ListLen(clause.B)
			if length == 0 || !c.terminates(c.tree.ListAt(clause.B, length-1)) {
				return false
			}
		}
		return true
	}
	return false
}
