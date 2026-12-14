package check

import (
	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/types"
)

// Cells: `unsafe.Cell[T]`, storage for one T that may be written while it is lent for
// reading. Safe code makes a cell, moves it, lends it and frees it. What it holds is
// reached in one way, `unsafe.CellData(&c)`, which yields a raw pointer: so no borrow
// of the inside of a cell exists, and no rule about borrows has to know of cells.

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
	v := c.argument(c.tree.ListAt(n.B, 0))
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
	return T.IsCell(x.typ) != T.IsCell(target)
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
	if T.IsCell(target) {
		d.Primary.Text = "a value is not a cell"
		d.Notes = []string{"a cell is made from the value it holds, in writing: nothing becomes a cell by itself"}
		d.Help = []string{"write `" + u + ".Cell[" + c.typeName(T.CellElem(target)) + "](" + c.text(x.node) + ")`"}
		if T.IsDefined(target) {
			d.Help = []string{"write `" + c.typeName(target) + "(" + u + ".Cell[" + c.typeName(T.CellElem(target)) + "](" + c.text(x.node) + "))`"}
		}
		if T.IsUntyped(x.typ) || T.AssignableTo(x.typ, T.CellElem(target)) {
			c.report(d)
			return
		}
		d.Help = []string{"a `" + c.typeName(target) + "` is made from a `" + c.typeName(T.CellElem(target)) + "`: `" + u + ".Cell[" + c.typeName(T.CellElem(target)) + "](v)`"}
		c.report(d)
		return
	}
	d.Primary.Text = "a cell is not read as the value it holds"
	d.Notes, d.Help = c.cellIs(x.node)
	c.report(d)
}

// cellIs returns the note and the help of a message about a cell that is used as a
// value: what a cell is for, and the one way to what it holds. node is the cell.
func (c *checker) cellIs(node int32) ([]string, []string) {
	u := c.unsafeName()
	place := c.text(c.strip(node))
	return []string{"a cell is storage that may be written while it is lent for reading, so the compiler cannot say what it holds at any moment: safe code moves a cell, lends it and frees it, and never looks inside"},
		[]string{"the code that owns the cell reaches what it holds through a raw pointer, in an `unsafe` block: `" + u + ".CellData(&" + place + ")` is that pointer"}
}

// cellOperand reports a cell that stands where an operator, an index, a selector or a
// builtin wants the value it holds. at is where, and does says what was tried, as "has
// no operator `+`".
func (c *checker) cellOperand(at source.Span, x operand, does string) {
	notes, help := c.cellIs(x.node)
	c.report(diag.Diagnostic{
		Code:    diag.CellUse,
		Message: "`" + c.text(x.node) + "` is " + c.describe(x) + ", which " + does,
		Primary: diag.Label{Span: at, Text: "a cell is not read as the value it holds"},
		Notes:   notes,
		Help:    help,
	})
}
