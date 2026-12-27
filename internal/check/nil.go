package check

import (
	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/types"
)

// This file says what is written where a program has Go's `nil`. One name stands for many
// things there: a slice without elements, a map without entries, a value that is absent. The
// message on the name is given where the name is read, and it is completed where the type that is
// asked for is known.

// nilSaid returns the place in c.diags of the message on the name `nil` at node, or -1 where
// none was given.
func (c *checker) nilSaid(node int32) int {
	if node == 0 || !c.isNil(c.strip(node)) {
		return -1
	}
	span := c.span(c.strip(node))
	for i := len(c.diags) - 1; i >= 0; i-- {
		if d := c.diags[i]; d.Code == diag.Undefined && d.Primary.Span == span {
			return i
		}
	}
	return -1
}

// writtenType returns the text of a type as a program writes it, for a fix.
func (c *checker) writtenType(t types.Type) string {
	if T := &c.info.Types; T.Kind(t) == types.KindSlice && T.IsByte(T.Elem(t)) {
		return "[]byte"
	}
	return c.typeName(t)
}

// nullPointer is the fix that writes the null pointer in place of the `nil` that d speaks of.
func (c *checker) nullPointer(d *diag.Diagnostic) {
	d.Notes = []string{"a raw pointer may point at nothing, and the null pointer has a name of its own"}
	d.Fixes = []diag.Fix{{Span: d.Primary.Span, Replacement: c.unsafeName() + ".Null", Text: "write the null pointer"}}
	d.Help = []string{}
}

// nilStored completes the message on a `nil` that is stored where a value of the type target is
// needed. context names what takes it, and decl is the node that declares that, or 0.
func (c *checker) nilStored(node int32, target types.Type, context string, decl int32) {
	T := &c.info.Types
	i := c.nilSaid(node)
	if i < 0 || target == types.Invalid || T.Mentions(target) {
		return
	}
	d := c.diags[i]
	span, name := d.Primary.Span, c.writtenType(target)
	d.Help = []string{}
	switch {
	case T.Under(target) == types.KindSlice:
		d.Notes = []string{c.a(target) + " is always there, and one without elements is a value as any other: its length is 0, and `append` adds to it"}
		d.Fixes = []diag.Fix{{Span: span, Replacement: name + "{}", Text: "write the slice that has no elements"}}
	case T.Under(target) == types.KindMap:
		d.Notes = []string{c.a(target) + " is always there, and one without entries is a value as any other: nothing is found in it, and an entry can be added"}
		d.Fixes = []diag.Fix{{Span: span, Replacement: name + "{}", Text: "write the map that has no entries"}}
	case T.Under(target) == types.KindOptional:
		d.Fixes = []diag.Fix{{Span: span, Replacement: "none", Text: "the absent value of an optional type is written `none`"}}
	case T.IsRaw(target):
		c.nullPointer(&d)
	case T.IsChan(target):
		d.Notes = []string{c.a(target) + " is always there: it is made with `make`. In Go every send and every receive on a nil channel waits for ever"}
		d.Help = []string{"a channel that may be absent has the type `" + c.typeName(T.Optional(target)) + "`, and is `none` where Go has nil: a case of a `select` whose channel is `none` is never taken"}
	default:
		d.Notes = []string{c.a(target) + " is always there: a value that may be absent has an optional type, written `T?`, and the compiler checks every use of it"}
		if decl != 0 {
			d.Related = []diag.Label{{Span: c.span(decl), Text: context + " is declared here"}}
		}
		if !c.partOfCb(decl) {
			may, but := c.absentForm(target)
			d.Help = []string{"if " + context + " may be absent, declare it as `" + may + "`, whose absent value is written `none`" + but}
		}
	}
	c.diags[i] = d
}

// absentForm returns the type of what may be absent and is otherwise of the type t, as a message
// offers it, and what there is to add. A `once func` is always there, so the word goes.
func (c *checker) absentForm(t types.Type) (string, string) {
	T := &c.info.Types
	if T.IsOnce(t) {
		return c.typeName(T.Optional(c.withoutOnce(t))), ": what is given for it then gives away nothing that it captured"
	}
	return c.typeName(T.Optional(t)), ""
}

// nilCompared completes the message on a `nil` that x is compared with, by `==` where equal is
// set and by `!=` where it is not. node is the whole comparison, and at is the `nil`.
func (c *checker) nilCompared(node int32, x operand, at int32, equal bool) {
	T := &c.info.Types
	i := c.nilSaid(at)
	if i < 0 || x.mode == modeInvalid || x.typ == types.Invalid || T.IsUntyped(x.typ) || T.Mentions(x.typ) {
		return
	}
	d := c.diags[i]
	text, kind := c.text(x.node), T.Under(x.typ)
	d.Help = []string{}
	switch {
	case kind == types.KindSlice || kind == types.KindMap:
		what := pick(kind == types.KindSlice, "elements", "entries")
		d.Notes = []string{"`" + text + "` is " + c.a(x.typ) + ", which is always there: it may have no " + what + ", and that is what a program asks"}
		d.Fixes = []diag.Fix{{Span: c.span(node), Replacement: "len(" + c.tree.Text(c.strip(x.node)) + ")" + pick(equal, " == 0", " != 0"), Text: "ask whether there are " + what}}
	case kind == types.KindOptional:
		d.Fixes = []diag.Fix{{Span: d.Primary.Span, Replacement: "none", Text: "the absent value of an optional type is written `none`"}}
	case T.IsRaw(x.typ):
		c.nullPointer(&d)
	default:
		d.Notes = []string{"`" + text + "` is " + c.a(x.typ) + ", which is always there, so there is nothing to ask"}
		if d.Help = []string{"leave the comparison out"}; T.IsOnce(x.typ) {
			break
		}
		d.Help = []string{"leave the comparison out; what may be absent is declared with an optional type, `" + c.typeName(T.Optional(x.typ)) + "`, and compared with `none`"}
	}
	c.diags[i] = d
}
