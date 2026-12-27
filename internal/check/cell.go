package check

import (
	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

// Cells: `unsafe.Cell[T]`, storage for one T that may be written while it is lent for
// reading. Safe code makes a cell, moves it, lends it and frees it. What it holds is
// reached in one way, `unsafe.CellData(&c)`, which yields a raw pointer: so no borrow
// of the inside of a cell exists, and no rule about borrows has to know of cells.
//
// A room, `unsafe.Room[T]`, is a cell that may hold nothing. It starts empty, and what is written
// into it is neither freed nor moved with it as a T: the code that owns the room knows when there is
// a T in it, and takes it out again with `unsafe.Read`.

// roomOf checks `unsafe.Room[T]()`, which makes an empty room.
func (c *checker) roomOf(node int32, target types.Type) operand {
	c.info.Calls[node] = Call{Kind: CallBuiltin, Builtin: BuiltinRoom}
	if n := c.tree.Node(node); c.tree.ListLen(n.B) > 0 {
		T, u := &c.info.Types, c.unsafeName()
		at := c.tree.ListAt(n.B, 0)
		elem := T.CellElem(target)
		d := diag.Diagnostic{
			Code:    diag.WrongArgumentCount,
			Message: "`" + c.typeName(target) + "()` makes an empty room, and takes no value",
			Primary: diag.Label{Span: c.span(at), Text: "a room is filled after it was made"},
			Notes:   []string{"a room that takes a value over as it is made would never free it: a value goes in where the code says so in an `unsafe` block, and that code takes it out again"},
		}
		x := invalid()
		if !c.isBorrow(at) {
			x = c.argumentOnce(at)
		}
		if inner := c.operandOf(at); c.tree.ListLen(n.B) == 1 && c.isBorrow(at) {
			// `unsafe.Room[T](&r)` for a type that is declared over the room: the `&` belongs in front.
			if y := c.argument(inner); T.IsRoom(y.typ) && T.IsDefined(y.typ) && T.Underlying(y.typ) == T.Underlying(target) {
				d.Code = diag.BorrowMisplaced
				d.Message = "`&` cannot stand inside of a conversion"
				d.Primary = diag.Label{Span: source.Span{Start: c.span(at).Start, End: c.span(inner).Start}, Text: "a borrow is not a value that can be converted"}
				d.Notes = []string{"`" + c.text(inner) + "` is " + c.a(y.typ) + ". A place is lent under the other name of its type where the `&` stands in front of the conversion"}
				if T.HasCleanup(y.typ) {
					d.Notes[0] += ", but for a type with a cleanup method, which the borrow would not know of"
				} else {
					d.Fixes = []diag.Fix{{Span: n.Span, Replacement: "&" + c.tree.Text(n.A) + "(" + c.tree.Text(inner) + ")", Text: "write the `&` in front"}}
				}
				c.report(d)
				return invalid()
			}
		}
		if c.tree.ListLen(n.B) == 1 && T.IsRoom(x.typ) {
			d.Primary.Text = "this is " + c.a(x.typ) + ", which is a room already"
			d.Notes = []string{"`" + c.typeName(target) + "()` makes a room of its own each time. With a value it is a conversion, and only from a type that is declared over `" + c.typeName(target) + "`"}
			d.Help = []string{"where a place takes the room, give it the type `" + c.typeName(x.typ) + "`"}
			if x.typ == target {
				d.Help = []string{}
				d.Fixes = []diag.Fix{{Span: n.Span, Replacement: c.tree.Text(at), Text: "use the room as it is"}}
			}
			c.report(d)
			return invalid()
		}
		room, value, what := c.spare("r", "room", "slot"), "v", c.a(elem)
		if x.mode != modeInvalid && c.way(x, elem).state == wayFound {
			value, what = c.text(at), "the value"
			d.Help = []string{"for storage that holds a value from the start and frees it, there is `" + u + ".Cell[" + c.typeName(elem) + "](" + value + ")`"}
		}
		help := []string{"declare the room, `var " + room + " " + c.typeName(target) + "`, and write " + what + " into it: `" + u + ".Write(" + u + ".CellData(&" + room + "), " + value + ")`"}
		help = append(help, d.Help...)
		d.Help = help
		c.report(d)
		c.rest(n.B, 1)
		return invalid()
	}
	return operand{mode: modeValue, typ: target}
}

// bareCell reports whether a type is a cell or a room that no declaration names. A call of such a
// type makes a new one, but where it leads back from a type that is declared over it.
func (c *checker) bareCell(t types.Type) bool {
	T := &c.info.Types
	return T.IsCell(t) && !T.IsDefined(t)
}

// leadsBack reports whether `unsafe.Cell[T](x)` or `unsafe.Room[T](x)` is the conversion that every
// other type has: `x` is of a type that is declared over that very cell or room. What was learned
// of `x` is kept for whoever checks the call.
func (c *checker) leadsBack(node int32, target types.Type) bool {
	T := &c.info.Types
	n := c.tree.Node(node)
	if c.tree.ListLen(n.B) != 1 || n.Flag&syntax.FlagVariadic != 0 || c.isBorrow(c.tree.ListAt(n.B, 0)) {
		return false
	}
	arg := c.tree.ListAt(n.B, 0)
	x := c.argument(arg)
	c.learned[arg] = x
	return x.mode != modeInvalid && x.mode != modeNone && T.IsDefined(x.typ) && T.IsCell(x.typ) && T.Underlying(x.typ) == T.Underlying(target)
}

// argumentOnce is argument for one that leadsBack may have checked already.
func (c *checker) argumentOnce(node int32) operand {
	x, known := c.learned[node]
	if !known {
		return c.argument(node)
	}
	delete(c.learned, node)
	return x
}

// roomAsked adds to a message about something that is always there what a program asks of a room:
// whether it holds a value.
func (c *checker) roomAsked(d *diag.Diagnostic, t types.Type) {
	if !c.info.Types.IsRoom(t) {
		return
	}
	d.Notes = append(d.Notes, "a room does not know whether it holds a value: the code that owns it does, and keeps that beside the room, in a `bool` or in a count")
	d.Help = []string{"storage that knows whether it is empty is an optional, `" + c.typeName(c.info.Types.Optional(c.info.Types.CellElem(t))) + "`"}
}

// cellMade writes how a value of the type t, a cell or a room, is made from v, the text of a value.
func (c *checker) cellMade(t types.Type, v string) string {
	T, u := &c.info.Types, c.unsafeName()
	made := u + ".Cell[" + c.typeName(T.CellElem(t)) + "](" + v + ")"
	if T.IsRoom(t) {
		made = u + ".Room[" + c.typeName(T.CellElem(t)) + "]()"
	}
	if T.IsDefined(t) {
		made = c.typeName(t) + "(" + made + ")"
	}
	return made
}

// cellOf checks `unsafe.Cell[T](v)`, which makes a cell from the value it holds. It
// reads like a conversion and is none: the cell is a new value that takes `v` over,
// never the place of `v` under another type, so it is no place and cannot be lent as
// one.
func (c *checker) cellOf(node int32, target types.Type) operand {
	T := &c.info.Types
	n := c.tree.Node(node)
	c.info.Calls[node] = Call{Kind: CallBuiltin, Builtin: BuiltinCell}
	if !c.builtinCount(node, 1, 1) {
		return invalid()
	}
	elem := T.CellElem(target)
	v := c.argumentOnce(c.tree.ListAt(n.B, 0))
	c.pass(&v, types.ModeSink, elem, "the value that the new `"+c.typeName(target)+"` holds", 0, false, 0)
	if v.mode == modeInvalid {
		return invalid()
	}
	return operand{mode: modeValue, typ: target}
}

// cellAside reports whether a value and the type it is wanted as are a cell on one
// side and something that is no cell on the other: the mistake of using a cell as the
// value it holds, or a value as a cell.
func (c *checker) cellAside(x operand, target types.Type) bool {
	T := &c.info.Types
	if x.mode == modeNone || x.typ == types.Invalid || target == types.Invalid || T.IsDynamic(target) {
		return false
	}
	if c.wraps(x.typ) {
		return false // it may hold nothing, and that is said first
	}
	for c.wraps(target) {
		target = c.inside(target) // an optional of a cell is given a cell
	}
	return target != types.Invalid && !T.IsDynamic(target) && T.IsCell(x.typ) != T.IsCell(target)
}

// cellMismatch reports a cell that is given where the value it holds is wanted, and a
// value that is given where a cell is wanted.
func (c *checker) cellMismatch(x operand, target types.Type, context string, decl int32) {
	T := &c.info.Types
	u := c.unsafeName()
	d := diag.Diagnostic{
		Code:    diag.CellUse,
		Message: "`" + c.text(x.node) + "` is " + c.describe(x) + ", but " + context + " is `" + c.typeName(target) + "`",
		Primary: diag.Label{Span: c.span(x.node)},
	}
	if decl != 0 {
		d.Related = []diag.Label{{Span: c.span(decl), Text: context + " is declared here"}}
	}
	for c.wraps(target) {
		target = c.inside(target)
	}
	if T.IsRoom(target) {
		d.Primary.Text = "a value is not a room"
		d.Notes = []string{"a room starts empty, and a value goes into it where the code that owns the room says so: nothing becomes a room by itself"}
		room, value, what := c.spare("r", "room", "slot"), c.text(x.node), "the value"
		if elem := T.CellElem(target); x.mode == modeNone || c.way(x, elem).state != wayFound {
			value, what = "v", c.a(elem)
		}
		d.Help = []string{"make an empty one, `" + c.cellMade(target, "") + "`, and write " + what + " into it in an `unsafe` block: `" + u + ".Write(" + u + ".CellData(&" + room + "), " + value + ")`, where `" + room + "` is the room"}
		c.report(d)
		return
	}
	if T.IsCell(target) {
		d.Primary.Text = "a value is not a cell"
		d.Notes = []string{"a cell is made from the value it holds, in writing: nothing becomes a cell by itself"}
		d.Help = []string{"write `" + u + ".Cell[" + c.typeName(T.CellElem(target)) + "](" + c.text(x.node) + ")`"}
		if T.IsDefined(target) {
			d.Help = []string{"write `" + c.typeName(target) + "(" + u + ".Cell[" + c.typeName(T.CellElem(target)) + "](" + c.text(x.node) + "))`"}
		}
		if c.way(x, T.CellElem(target)).state == wayFound {
			c.report(d)
			return
		}
		d.Help = []string{c.a(target) + " is made from " + c.a(T.CellElem(target)) + ": `" + u + ".Cell[" + c.typeName(T.CellElem(target)) + "](v)`"}
		c.report(d)
		return
	}
	d.Primary.Text = c.cellUnread(x.typ)
	d.Notes, d.Help = c.cellIs(x.node)
	c.report(d)
}

// cellUnread is the label of a cell, or of a room, that stands where a value is wanted.
func (c *checker) cellUnread(t types.Type) string {
	return pick(c.info.Types.IsRoom(t), "a room is not read as the value it may hold", "a cell is not read as the value it holds")
}

// cellPlace returns how a cell is written where its address is taken, and the sentence that says what
// is declared before that. A cell in a variable, or behind a raw pointer, is lent where it is, and the
// sentence is empty. A value that the statement makes is given a variable, the whole of it, since an
// element cannot be moved out alone. An entry of a map has no address that lasts, so it is borrowed
// first.
func (c *checker) cellPlace(node int32, name string) (string, string) {
	T := &c.info.Types
	node = c.strip(node)
	made, whole := true, true // no variable holds it, and nothing was left out on the way
	at := node
	for made {
		in := c.placeIn(at)
		n := c.tree.Node(in)
		if n.Kind == syntax.NodeIndex && T.Under(c.info.TypeOf[c.strip(n.A)]) == types.KindMap {
			v := c.spare("v", "entry", "found")
			return c.pathFrom(node, at, v), "borrow the entry first, `" + v + " := &" + c.text(in) + " or { ... }`. "
		}
		step := n.Kind == syntax.NodeSelector && c.info.Sel[in] != 0 || n.Kind == syntax.NodeIndex || n.Kind == syntax.NodeSlice || n.Kind == syntax.NodeUnary && n.Op == syntax.Mul
		if !step {
			call := c.info.Calls[in]
			made = c.rootOf(in) == 0 && !(n.Kind == syntax.NodeCall && call.Kind == CallBuiltin && call.Builtin == BuiltinSlice)
			break
		}
		made = !T.IsRaw(c.info.TypeOf[c.strip(n.A)])
		at, whole = n.A, false
	}
	if !made {
		return c.text(node), ""
	}
	if whole {
		return name, "give it a variable first, `" + name + " := " + c.text(node) + "`. "
	}
	held := c.spare("v", "held", "whole")
	return c.pathFrom(node, at, held), "give what holds it a variable first, `" + held + " := " + c.text(c.strip(at)) + "`. "
}

// pathFrom writes the place node with the part of it that is the node at written as name.
func (c *checker) pathFrom(node int32, at int32, name string) string {
	if node == at || c.strip(node) == c.strip(at) {
		return name
	}
	in := c.placeIn(node)
	n := c.tree.Node(in)
	switch n.Kind {
	case syntax.NodeSelector:
		return c.pathFrom(n.A, at, name) + "." + c.tree.Text(n.B)
	case syntax.NodeIndex:
		return c.pathFrom(n.A, at, name) + "[" + c.text(n.B) + "]"
	case syntax.NodeUnary:
		return "(*" + c.pathFrom(n.A, at, name) + ")"
	}
	return name
}

// cellIs returns the note and the help of a message about a cell that is used as a
// value: what a cell is for, and the one way to what it holds. node is the cell.
func (c *checker) cellIs(node int32) ([]string, []string) {
	u := c.unsafeName()
	t := c.info.TypeOf[c.strip(node)]
	room := c.info.Types.IsRoom(t)
	place, named := c.cellPlace(node, c.spare(pick(room, "r", "c"), pick(room, "room", "cell"), "slot"))
	if c.info.Types.IsRoom(t) {
		return []string{"a room is a cell that may hold nothing, and only the code that fills it knows when there is a value in it: safe code moves a room and lends it, and never looks inside"},
			[]string{named + pick(named != "", "Where", "where") + " the room is known to be full, `" + u + ".CellData(&" + place + ")` is the raw pointer to the value: `" + u + ".Read` takes the value out, and `*p` reaches it where it is, both in an `unsafe` block"}
	}
	return []string{"a cell is storage that may be written while it is lent for reading, so the compiler cannot say what it holds at any moment: safe code moves a cell, lends it and frees it, and never looks inside"},
		[]string{named + pick(named != "", "The", "the") + " code that owns the cell reaches what it holds through a raw pointer, in an `unsafe` block: `" + u + ".CellData(&" + place + ")` is that pointer"}
}

// cellOperand reports a cell that stands where an operator, an index, a selector or a
// builtin wants the value it holds. at is where, and does says what was tried, as "has
// no operator `+`".
func (c *checker) cellOperand(at source.Span, x operand, does string) {
	notes, help := c.cellIs(x.node)
	c.report(diag.Diagnostic{
		Code:    diag.CellUse,
		Message: "`" + c.text(x.node) + "` is " + c.describe(x) + ", which " + does,
		Primary: diag.Label{Span: at, Text: c.cellUnread(x.typ)},
		Notes:   notes,
		Help:    help,
	})
}
