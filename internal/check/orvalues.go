package check

import (
	"strconv"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

// This file checks what the block of an `or` gives in place of what its operand holds: one value
// as a rule, a list of them behind a call that returns several, and a place behind a call that
// lends one.
//
//	name, port := parse(s) or { "localhost", 80 }
//	row := find(rows, k) or { rows[0] }
//	k, v := field(line) or { line[:0], line[:0] }
//
// Where the call lends a place, what is used after the `or` is that place, on either way: the one
// that the call found, or the one that the block gives. So the name on the left borrows from both,
// and both are left alone for as long as it is used.

// A gift is what the block of an `or` gives for one value of the operand.
type gift struct {
	at   int32 // the value, with the `&` that the checker writes in front of it, or 0 for a value that is no place
	root int32 // the variable that the place is a part of
	ro   bool  // the place can only be read
}

// placesWanted says for each value of the operand of an `or` whether the block has to give a place
// for it: where the call lends one and the form uses it where it is. A value of a copy type is
// copied out of the place unless a `&` asks for the place itself, so there any value will do.
func (c *checker) placesWanted(call int32, value types.Type, several bool, amp bool) []bool {
	T := &c.info.Types
	if !several {
		return []bool{amp || !T.IsCopy(value)}
	}
	f := c.info.Funcs[c.info.Calls[call].Func]
	out := []bool{}
	for i := 0; i < T.Count(value); i++ {
		out = append(out, c.info.LendsAt(f, i) && (amp || !T.IsCopy(T.At(value, i))))
	}
	return out
}

// blockGives checks the values that the block of an `or` ends in: list has one for each value that the
// operand holds. first is the first variable that the block can have declared. It returns what is
// given for each, and whether that will do.
func (c *checker) blockGives(node int32, x operand, value types.Type, wants []bool, list []int32, first int32) ([]gift, []int32, bool) {
	T := &c.info.Types
	gifts, nodes, ok := []gift{}, []int32{}, true
	for i, e := range list {
		if c.ampMade[e] {
			e = c.tree.Node(e).A // the block is checked again
		}
		t, context := value, "the value of this `or` expression"
		if len(list) > 1 {
			t, context = T.At(value, i), "value "+strconv.Itoa(i+1)+" of this `or` expression"
		}
		if i < len(wants) && wants[i] {
			g, fine := c.placeGivenFor(node, x, i, e, t, context, first)
			if g.at != 0 {
				e = g.at
			}
			gifts, nodes, ok = append(gifts, g), append(nodes, e), ok && fine
			continue
		}
		y := c.expr(e)
		before := y
		c.assign(&y, t, context, 0)
		c.noWindow(y, "used as the value of an `or` block")
		c.given(before, &y, "used as the value of an `or` block")
		ok = ok && y.mode != modeInvalid
		gifts, nodes = append(gifts, gift{}), append(nodes, e)
	}
	return gifts, nodes, ok
}

// orList checks the list of values that the block of an `or` ends in, which is the statement last. It
// returns how the block ends, and what it gives for each value.
func (c *checker) orList(node int32, x operand, value types.Type, wants []bool, last int32, first int32) (int, []gift) {
	T := &c.info.Types
	list := c.tree.Node(last).A
	nodes := []int32{}
	for i := 0; i < c.tree.ListLen(list); i++ {
		nodes = append(nodes, c.tree.ListAt(list, i))
	}
	count := 1
	if T.Kind(value) == types.KindTuple {
		count = T.Count(value)
	}
	if x.mode == modeInvalid || len(nodes) != count {
		reported := len(c.diags)
		for _, e := range nodes {
			y := c.expr(e)
			c.discard(&y)
		}
		if x.mode != modeInvalid && len(c.diags) == reported {
			label := strconv.Itoa(len(nodes)) + " values cannot stand for " + pick(count == 1, "one", strconv.Itoa(count))
			c.orEnd(node, x, value, last, label, []source.Span{})
		}
		return OrEnds, []gift{}
	}
	gifts, written, ok := c.blockGives(node, x, value, wants, nodes, first)
	if !ok {
		return OrEnds, []gift{}
	}
	c.tree.Nodes[last].A = c.addList(written)
	return OrFallback, gifts
}

// orCall checks a call that returns as many values as the operand of an `or` holds, y, which the
// block of the `or` ends in: the values of the call are those of the block, as they are those of a
// function that returns them.
func (c *checker) orCall(node int32, x operand, value types.Type, wants []bool, last int32, y operand, first int32) (int, []gift) {
	T := &c.info.Types
	e, count := c.tree.Node(last).A, T.Count(value)
	if parts, ok := c.partsFor(y, count, 0, 0); ok {
		// Some of them are places: each value stands for itself.
		c.tree.Nodes[last].Kind, c.tree.Nodes[last].A = syntax.NodeValues, parts
		return c.orList(node, x, value, wants, last, first)
	}
	gifts := []gift{}
	for i := 0; i < count; i++ {
		if i < len(wants) && wants[i] {
			c.valueNotPlace(node, e, x, T.At(value, i))
			return OrEnds, []gift{}
		}
		if !c.assignable(T.At(y.typ, i), T.At(value, i), e, i, "result "+strconv.Itoa(i+1)+" of `"+c.text(e)+"`", "value "+strconv.Itoa(i+1)+" of this `or` expression", 0) {
			return OrEnds, []gift{}
		}
		gifts = append(gifts, gift{})
	}
	return OrFallback, gifts
}

// valuesUnused checks a list of values that ends the block of an `or` which is a statement: nothing
// is given the values.
func (c *checker) valuesUnused(node int32) {
	n := c.tree.Node(node)
	reported := len(c.diags)
	for i := 0; i < c.tree.ListLen(n.A); i++ {
		y := c.expr(c.tree.ListAt(n.A, i))
		c.discard(&y)
	}
	if len(c.diags) > reported {
		return
	}
	c.report(diag.Diagnostic{
		Code:    diag.UnusedValue,
		Message: "these values are not used",
		Primary: diag.Label{Span: n.Span, Text: "values by themselves do nothing"},
		Notes:   []string{"an `or` that is a statement asks its block for no value: the block may simply end"},
		Help:    []string{"to use what the `or` gives, declare or assign a variable for each value: `a, b := f() or { x, y }`"},
	})
}

// placeGivenFor checks value i of the block of an `or` where a place is wanted: held is the type of
// what the call lends there. The place is borrowed as `&e` borrows it, and the checker writes the
// `&` into its tree, for the passes that follow.
func (c *checker) placeGivenFor(node int32, x operand, i int, e int32, held types.Type, context string, first int32) (gift, bool) {
	T := &c.info.Types
	window := c.callFinds(node) && c.info.LendsWindow(c.info.Funcs[c.info.Calls[c.strip(c.tree.Node(node).A)].Func], i, held)
	if c.isBorrow(e) {
		if told := len(c.diags); c.borrowed(e).mode != modeInvalid || len(c.diags) == told {
			c.ampInBlock(node, e, x)
		}
		return gift{}, false
	}
	at := c.addNode(syntax.Node{Kind: syntax.NodeUnary, Op: syntax.And, Span: c.span(e), A: e})
	c.ampMade[at] = true
	told := len(c.diags)
	y := c.borrowed(at)
	if noPlace := y.mode != modeInvalid && (y.dropped || y.root == 0 && c.behindRaw(e) == 0 && !c.rawWindow(e)); noPlace || c.toldNoPlace(told) {
		kept := []diag.Diagnostic{}
		kept = append(kept, c.diags[:told]...)
		c.diags = kept
		c.valueNotPlace(node, e, x, held)
		return gift{}, false
	}
	if y.mode == modeInvalid || c.receiverBorrowed(at, "what this `or` finds") || !c.rooted(y, at, window, "") {
		return gift{}, false
	}
	if y.typ != held && (c.otherForm(y.typ, held) || T.IsDynamic(held) && !T.IsDynamic(y.typ) && T.Implements(y.typ, held).Kind == types.NoFlaw) {
		c.placeOfOther(node, e, y.typ, held, context)
		return gift{}, false
	}
	if y.typ != held {
		y.node = e
		c.placeWanted = true
		c.wrongType(e, c.kindOf(y), c.describe(y), held, context, 0, false)
		c.placeWanted = false
		return gift{}, false
	}
	if T.Under(held) == types.KindSlice && !window && !c.placeGiven(y, at, false) {
		c.windowNotPlace(node, e, held)
		return gift{}, false
	}
	for _, root := range c.reached(y.root) {
		if o := c.info.Objects[root]; root >= first && o.Kind == ObjVar && o.call == 0 && o.field == 0 && !o.Borrow && !o.Window {
			c.goneWithBlock(node, e, root)
			return gift{}, false
		}
	}
	return gift{at: at, root: y.root, ro: c.sealed(y.root, at)}, true
}

// toldNoPlace reports whether the one thing that was told since a number of reports is that a value
// is no place to borrow.
func (c *checker) toldNoPlace(since int) bool {
	return len(c.diags) == since+1 && c.diags[since].Code == diag.NotBorrowable
}

// callFinds reports whether a call stands in front of an `or`, which lends the place that is found.
func (c *checker) callFinds(or int32) bool {
	at := c.strip(c.tree.Node(or).A)
	return c.tree.Node(at).Kind == syntax.NodeCall && c.info.Calls[at].Kind != CallConversion
}

// foundOr returns the object for what an `or` under `&` finds, where its block gives a place to go on with: that of the
// call which lends the first one, or one that is made here, since a variable goes on without the place of the block.
func (c *checker) foundOr(or int32, x operand, value types.Type) int32 {
	if c.callFinds(or) {
		return x.root
	}
	at := c.tree.Node(or).A
	obj := c.add(Object{Kind: ObjVar, Name: c.text(at), Type: value, Func: c.fn, Borrow: true, ReadOnly: c.sealed(x.root, at), From: at, Source: x.root, raw: x.root == 0, Used: true, found: or, state: resolved})
	c.info.Found[or] = obj
	return obj
}

// lentToo makes what a call lends stand for the place that the block of the `or` behind it gives as
// well. obj is the object of what is lent.
func (c *checker) lentToo(obj int32, g gift) {
	if g.at == 0 {
		return
	}
	c.binds = append(c.binds, bound{borrow: obj, source: g.root, at: g.at})
	c.standsFor(obj, g.at)
	if g.ro && !c.info.Objects[obj].ReadOnly {
		c.info.Objects[obj].ReadOnly = true
		c.readGiven[c.info.Objects[obj].call+c.info.Objects[obj].found] = g.at
	}
	if g.ro {
		c.sealedTold(g.root)
	}
}

// partsGiven is lentToo for a call that returns several values: the parts of the `or` stand for what
// the call lends and for what the block gives. Where the block was refused a place for one of them,
// that part is a value, so that no second message is made of the same mistake.
func (c *checker) partsGiven(or int32, gifts []gift) {
	made := c.parts[or]
	for i := range made.list {
		part := made.first + int32(i)
		c.info.Aux[part] = 0
		if i >= len(gifts) || made.list[i].mode != modeVar {
			continue
		}
		if gifts[i].at == 0 {
			c.info.Aux[part], c.info.Implicit[part] = int32(OrFallback), 0
			made.list[i] = operand{mode: modeValue, typ: made.list[i].typ, node: part}
			continue
		}
		c.info.Aux[part] = int32(OrPlace)
		c.lentToo(made.list[i].root, gifts[i])
		made.list[i].ro = made.list[i].window && c.info.Objects[made.list[i].root].ReadOnly
	}
	c.parts[or] = made
}

// ampInBlock reports an `&` in front of what the block of an `or` gives, where the call in front of
// the `or` lends a place: whether the place can be written is said once, in front of the call.
func (c *checker) ampInBlock(node int32, e int32, x operand) {
	at, text := c.span(c.strip(e)), c.text(c.tree.Node(node).A)
	d := diag.Diagnostic{
		Code:    diag.BorrowMisplaced,
		Message: "what the block of an `or` gives has no `&` of its own: it is " + pick(c.callFinds(node), "used as what `"+text+"` lends is", "borrowed as what `"+text+"` holds is"),
		Primary: diag.Label{Span: source.Span{Start: at.Start, End: at.Start + 1}, Text: "this place is lent already"},
		Related: []diag.Label{{Span: c.span(c.tree.Node(node).A), Text: "whether it can be written through is said here"}},
		Fixes:   []diag.Fix{{Span: source.Span{Start: at.Start, End: c.span(c.operandOf(e)).Start}, Replacement: "", Text: "remove the `&`"}},
	}
	if !c.ampedOr(node, x) {
		d.Help = []string{"to write through what the `or` finds, write the `&` in front of the call: `&" + text + " or { ... }`"}
	}
	c.report(d)
}

// ampedOr reports whether the program wrote an `&` in front of an `or`.
func (c *checker) ampedOr(node int32, x operand) bool {
	return x.amp || c.ampSeveral == node || c.parts[node].amp
}

// valueNotPlace reports the block of an `or` that gives a value of its own, behind a call that lends
// a place: nothing would own the value.
func (c *checker) valueNotPlace(node int32, e int32, x operand, held types.Type) {
	n := c.tree.Node(node)
	text := c.text(n.A)
	if !c.callFinds(node) {
		c.report(diag.Diagnostic{
			Code:    diag.NotBorrowable,
			Message: "under `&`, the block of this `or` has to give a place, and not a value",
			Primary: diag.Label{Span: c.span(e), Text: "no variable holds this value, so there is nothing to borrow"},
			Related: []diag.Label{{Span: c.ampSpan(n.A), Text: "the `&` borrows what `" + text + "` holds, where it is"}},
			Notes:   []string{"a borrow needs a place to refer to. Where `" + text + "` holds no value, the block gives another place, or it leaves with `return`, `break`, `continue` or a call of `panic`"},
			Help: []string{
				"give a place that holds " + c.a(held) + ", a variable or a part of one: the block may declare none, since what it declares is gone when it ends",
				"or test for the value, and use another one where there is none: `if v := &" + text + " { ... } else { ... }`",
			},
		})
		return
	}
	several := c.severalIn(c.info.TypeOf[c.strip(n.A)])
	d := diag.Diagnostic{
		Code:    diag.LentNotOpened,
		Message: "the block of this `or` has to give a place, as `" + text + "` does, and not a value",
		Primary: diag.Label{Span: c.span(e), Text: "no variable holds this value, so nothing would own it"},
		Related: []diag.Label{{Span: c.span(n.A), Text: "this lends " + c.a(held) + " that stays where it is"}},
		Help:    []string{"give a place that holds " + c.a(held) + ", a variable or a part of one: the block may declare none, since what it declares is gone when it ends"},
	}
	if c.ampedOr(node, x) {
		d.Notes = []string{"the `&` borrows what the call lends, where it is. What the block gives is used in its place, and so it is borrowed as well"}
	} else {
		d.Notes = []string{c.moves(held) + ", so what is lent is used where it is, and no copy of it is made"}
	}
	if several {
		d.Help = append(d.Help, "or leave the block with `return`, `break`, `continue` or `panic`")
	} else {
		amp := pick(c.ampedOr(node, x), "&", "")
		d.Help = append(d.Help, "or test for it, and use the value in the other block: `if v := "+amp+text+" { ... } else { ... }`")
		if c.cloneable(held) && amp == "" {
			d.Help = append(d.Help, "or keep a value of its own in both ways: `var v "+c.typeName(held)+" = ...`, and `if found := "+text+" { v = clone(found) }`")
		}
	}
	c.report(d)
}

// placeOfOther reports a place that the block of an `or` gives, of the type found, which a value could
// go to from held, the type of what the call in front of the `or` lends: a place that is lent stays
// what it is.
func (c *checker) placeOfOther(node int32, e int32, found types.Type, held types.Type, context string) {
	T := &c.info.Types
	d := diag.Diagnostic{
		Code:    diag.WrongType,
		Message: "`" + c.text(e) + "` is " + c.a(found) + ", but " + context + " is `" + c.typeName(held) + "`",
		Primary: diag.Label{Span: c.span(e), Text: "this place is lent as what it is"},
		Related: []diag.Label{{Span: c.span(c.tree.Node(node).A), Text: "this " + pick(c.callFinds(node), "lends ", "holds ") + c.a(held)}},
		Notes:   []string{"what the block gives is borrowed where it is, as what " + pick(c.callFinds(node), "the call lends", "is found in front of the `or`") + ", and a place has one type: a value goes to another type where it is assigned or converted"},
	}
	switch {
	case !T.HasCleanup(found) && !T.HasCleanup(held) && !T.IsCopy(found) && !T.IsDynamic(held) && c.tree.Node(c.strip(e)).Kind != syntax.NodeOr:
		d.Fixes = []diag.Fix{{Span: c.span(e), Replacement: c.convName(held) + "(" + c.tree.Text(e) + ")", Text: "write the conversion: the place itself is lent, seen as " + c.a(held)}}
	default:
		d.Help = []string{"declare a variable of type `" + c.typeName(held) + "` in front of the statement, give it the value, and let the block give that variable"}
	}
	c.report(d)
}

// windowNotPlace reports a window that the block of an `or` gives, behind a call that lends the place
// of a slice.
func (c *checker) windowNotPlace(node int32, e int32, held types.Type) {
	text := c.text(c.tree.Node(node).A)
	c.report(diag.Diagnostic{
		Code:    diag.OwnerOrWindow,
		Message: "the block of this `or` has to give the place of a slice, as `" + text + "` does, and `" + c.text(e) + "` is a window",
		Primary: diag.Label{Span: c.span(e), Text: "this refers to elements that something else owns"},
		Related: []diag.Label{{Span: c.span(c.tree.Node(node).A), Text: "this " + pick(c.callFinds(node), "lends ", "holds ") + c.a(held) + pick(c.callFinds(node), " whole, where it is", ", and the `&` borrows it whole, where it is")}},
		Notes:   []string{"through the place of a slice the slice itself can be changed, and grown where it is lent for writing. A window has no such place: its start and its length are its own"},
		Help:    []string{"give a variable, a field or an element that holds the slice"},
	})
}

// goneWithBlock reports a variable of the block of an `or` that the block gives, or a part of one,
// where a place is wanted.
func (c *checker) goneWithBlock(node int32, e int32, root int32) {
	o := c.info.Objects[root]
	d := diag.Diagnostic{
		Code:    diag.NotBorrowable,
		Message: "`" + c.text(e) + "` is gone when the block of this `or` ends, and cannot be used in place of what `" + c.text(c.tree.Node(node).A) + "` " + pick(c.callFinds(node), "lends", "holds"),
		Primary: diag.Label{Span: c.span(e), Text: "the place has to be there for as long as it is used"},
		Notes:   []string{"a variable that a block declares lives until the end of the block"},
		Help:    []string{"declare `" + o.Name + "` in front of the statement, or give a place that is there already"},
	}
	if o.Ident != 0 {
		d.Related = []diag.Label{{Span: c.span(o.Ident), Text: "`" + o.Name + "` is a variable of the block"}}
	} else {
		d.Related = []diag.Label{{Span: c.handlerSpan(node), Text: "`" + o.Name + "` is the error, a variable of the block"}}
		d.Help = []string{"give a place that is there already: a variable that was declared in front of the statement, or a part of one"}
	}
	c.report(d)
}
