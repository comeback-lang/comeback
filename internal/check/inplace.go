package check

import (
	"strings"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

// This file finds, before a place under `&` is checked, each `or` that the place is reached
// through and that unwraps where the place is: `inc(&(o or { return }).x)` changes what `o`
// holds, as `inc(&v.x)` does after `v := &o or { return }`.

// unwrapsUnder marks each `or` on the way to the place that an `&` borrows. inner is what the
// `&` stands before, without parentheses. An `or` or a type assertion that is the whole of it
// needs no mark: the `&` is its own.
func (c *checker) unwrapsUnder(inner int32) {
	n := c.tree.Node(inner)
	if n.Kind == syntax.NodeOr {
		inner = c.strip(n.A)
		n = c.tree.Node(inner)
	}
	if n.Kind == syntax.NodeTypeAssert && n.B != 0 {
		inner = c.strip(n.A)
	}
	c.unwrapsTo(inner)
}

// unwrapsTo marks each `or` that a place is reached through, the one that is the whole of the
// expression included.
func (c *checker) unwrapsTo(node int32) {
	if !c.unwrapsIn(node) {
		return
	}
	c.qualify(node)
	for _, at := range c.ahead(node).unwraps {
		c.info.InPlace[at] = true
	}
	for node != 0 {
		node = c.strip(node)
		n := c.tree.Node(node)
		switch n.Kind {
		case syntax.NodeOr:
			c.toPlace[node] = true
			node = n.A
		case syntax.NodeSelector, syntax.NodeIndex, syntax.NodeSlice, syntax.NodeUnary, syntax.NodeTypeAssert:
			node = n.A
		default:
			node = 0
		}
	}
}

// readPart checks what a part is read of, a field, an element or what a pointer owns. An `or`
// there looks into the place that it asks where the value could not be taken out of it, as
// in `(c.base or { return }).name` for a `c` that the caller lent: the part is all that the
// program wants. It decides that when it knows the place (see staysFound).
func (c *checker) readPart(node int32) operand {
	return c.readPartFor(node, partUse{})
}

// partUse says what is done with what an `or` finds where only a part of it is read, for what
// takes the whole of it all the same: a call of a `once func`, and of a method with a `sink`
// receiver, and a loop that names what its elements are.
type partUse struct {
	called bool       // it is called, or lent to a function that may call it
	method string     // the method of this name is called on it
	keys   bool       // a loop over it has a variable for its keys
	values bool       // a loop over it has a variable for its elements, or for the values of its entries
	as     types.Type // the type that a conversion around it gives, or the invalid type
}

// usesUpWhole reports whether a use of a value of the type t takes the value from where it is.
func (c *checker) usesUpWhole(t types.Type, use partUse) bool {
	T := &c.info.Types
	if use.as != types.Invalid {
		t = use.as
	}
	if use.method != "" {
		sel := T.LookupFrom(t, use.method, c.at)
		return sel.Kind == types.MethodSel && len(sel.Path) == 0 && sel.Method.Mode == types.ModeSink
	}
	if use.keys || use.values {
		return c.loopEmpties(t, use)
	}
	return use.called && T.IsOnce(t)
}

// loopEmpties reports whether a loop that owns a value of the type t gives an element, a key or the
// value of an entry away on each turn: one of a move type that it names. A value that has a cleanup
// method keeps every element.
func (c *checker) loopEmpties(t types.Type, use partUse) bool {
	T := &c.info.Types
	switch T.Under(t) {
	case types.KindArray, types.KindSlice:
		return use.values && !T.IsCopy(T.Elem(t)) && !c.mayBeCleaned(t)
	case types.KindMap:
		return (use.values && !T.IsCopy(T.Elem(t)) || use.keys && !T.IsCopy(T.Key(t))) && !c.mayBeCleaned(t)
	}
	return false
}

// readPartFor is readPart where more is known of what is done with the part.
func (c *checker) readPartFor(node int32, use partUse) operand {
	c.onlyLooks(node)
	use.as = c.partUse.as
	c.partUse = use
	x := c.expr(node)
	c.partRead = 0
	return x
}

// onlyLooks notes that what an expression gives is only read, by a parameter in the default
// mode, by `len` or by a loop, so that an `or` there need not take it out (see readPart). A
// conversion that gives the value another name alone is looked through: it shows the same place.
func (c *checker) onlyLooks(node int32) {
	c.partUse = partUse{}
	at := c.strip(node)
	for c.tree.Node(at).Kind == syntax.NodeCall && c.unwrapsIn(at) {
		x := c.ahead(at)
		if !x.place {
			break
		}
		if c.partUse.as == types.Invalid {
			c.partUse.as = x.typ
		}
		at = c.strip(c.tree.ListAt(c.tree.Node(at).B, 0))
	}
	if c.tree.Node(at).Kind == syntax.NodeOr {
		c.partRead = at
	}
}

// staysFound reports whether an `or` that a part is read of leaves the value in the place x
// that it looks into: the value is of a move type, and use does not take the whole of it. It is
// one that `&` would borrow as well (see foundIn). The block is known to leave.
func (c *checker) staysFound(x operand, use partUse) bool {
	T := &c.info.Types
	if x.mode != modeVar && x.mode != modeMapEntry && !x.place || x.typ == types.Invalid {
		return false
	}
	if x.mode == modeMapEntry {
		return !T.IsCopy(x.typ) // the entry may be absent, and stays in its map
	}
	if !c.wraps(x.typ) {
		return false
	}
	value := T.Elem(x.typ)
	if T.Under(x.typ) == types.KindResult {
		if !T.IsCopy(T.Err(x.typ)) {
			return false
		}
		value = T.Value(x.typ)
	}
	return !T.IsCopy(value) && T.Kind(value) != types.KindTuple && (T.HasCleanup(x.typ) || c.leftWhole(x, value, use))
}

// leftWhole reports whether what is found in a place, of the type t, stays there where only a
// part of it is read: what is only read is never moved. It is taken out where use takes the
// whole of it and the place can give it away.
func (c *checker) leftWhole(x operand, t types.Type, use partUse) bool {
	return !c.usesUpWhole(t, use) || !c.givesAway(x)
}

// mayGiveLater keeps the place x that an `or`, or the type assertion that it asks, looks into,
// where that place could give the value away, or lies in what another one like it found.
func (c *checker) mayGiveLater(node int32, x operand) {
	if x.mode != modeVar && !x.place || c.info.Types.HasCleanup(x.typ) {
		return // the second is cleaned up as a whole
	}
	x.node = c.tree.Node(node).A
	if around := c.foundOn(x.node); around != 0 {
		if _, may := c.mayTake[around]; !may {
			return
		}
	} else if !c.givesAway(x) {
		return
	}
	c.mayTake[node] = x
}

// takenAfterAll has an `or` take out what it finds, where it looked into a place that could have
// given it away and the part x that is read of it turns out to be given away itself, as in
// `eat((o or { return }).file)`. The literal around it is then one that is called at most once. It
// reports whether that is so.
func (c *checker) takenAfterAll(x operand) bool {
	return c.takeOut(x, false)
}

// changedAfterAll is takenAfterAll for a part at a node that is written: where the value can be
// given away, the write is one to a value that no variable holds, as in `(o or { return }).Close()`
// for a method that changes its receiver. A literal is not made one that is called at most once
// for that.
func (c *checker) changedAfterAll(node int32) bool {
	return c.takeOut(operand{node: node}, true)
}

// letGo makes the receiver x of a method that changes it a value of its own, where an `or` on the
// way to it looked into a place that can give the value away (see changedAfterAll).
func (c *checker) letGo(node int32, x *operand) {
	if (x.mode == modeVar || x.place) && c.changedAfterAll(node) {
		c.asTakenOut(node, x)
	}
}

// asTakenOut makes the operand x at a node, which was read while an `or` on the way to it looked into
// a place, the one that it is since that `or` takes out what it finds: no variable holds it, and a
// part that cannot leave what it is a part of stays there.
func (c *checker) asTakenOut(node int32, x *operand) {
	y := *x
	y.node, y.root = node, 0
	ok, part := c.movable(y)
	x.mode, x.root, x.lent, x.place = modeValue, 0, 0, !ok && part != heldByNone
}

// takeOut has the `or` that x is reached through take out what it finds. changed says that x is
// written, and not given away itself.
func (c *checker) takeOut(x operand, changed bool) bool {
	or := c.foundOn(x.node)
	from, may := c.mayTake[or]
	at := or
	if asked := c.strip(c.tree.Node(or).A); c.lookedInto[asked] {
		from, may = c.mayTake[asked]
		at = asked
	}
	if or == 0 || !may || changed && c.captured(from.root) && c.undecided(from.root) {
		return false
	}
	c.info.InPlace[or], c.lookedInto[or] = false, false
	c.info.InPlace[at], c.lookedInto[at] = false, false
	// The value is one that no variable holds then, and gives away what such a value does.
	ok := changed
	if !changed {
		x.root = 0
		movable, part := c.movable(x)
		ok = movable || part == heldByNone
	}
	if ok && c.foundOn(from.node) != 0 {
		ok = c.takenAfterAll(from)
	} else if ok {
		c.gave(from)
	}
	if !ok {
		c.info.InPlace[or], c.lookedInto[or] = true, true
		c.info.InPlace[at], c.lookedInto[at] = true, true
	}
	c.tookOut[or] = ok
	return ok
}

// foundOn finds, in a place, the `or` without an `&` that it is reached through and that
// left what it found where it was (see staysFound). Nothing is written through it. It
// returns 0 where there is none.
func (c *checker) foundOn(node int32) int32 {
	return c.orOn(node, c.lookedInto)
}

// orOn finds, in a place, the `or` of a set that it is reached through, or returns 0.
func (c *checker) orOn(node int32, set map[int32]bool) int32 {
	for node = c.underNames(node); node != 0; node = c.outward(node) {
		if set[node] {
			return node
		}
	}
	return 0
}

// outward returns the place that the one at a node is a part of, or that an `or` or an `&` there
// looks into, and 0 where it is a part of nothing that is written there.
func (c *checker) outward(node int32) int32 {
	n := c.tree.Node(node)
	switch {
	case n.Kind == syntax.NodeSelector && c.info.Sel[node] != 0, n.Kind == syntax.NodeUnary && n.Op == syntax.Mul:
		if c.lentAt(node) != 0 || c.leadsOn(c.info.TypeOf[c.strip(n.A)]) {
			return 0 // what a view, a raw pointer or a shared value refers to
		}
		return c.underNames(n.A)
	case n.Kind == syntax.NodeIndex, n.Kind == syntax.NodeSlice, n.Kind == syntax.NodeOr, n.Kind == syntax.NodeTypeAssert,
		n.Kind == syntax.NodeUnary && n.Op == syntax.And:
		return c.underNames(n.A)
	}
	return 0
}

// lostOn finds, in a place, the `or` that it is reached through and that took what it found out of
// a variable: the value is gone when the statement ends, and with it what is written there. Of
// several it is the first that did, the one that stands next to the variable: the others look into
// what is gone already. A call on the way that lends a place is followed (see lostInCall). It
// returns 0 where there is none, as in what a call returned.
func (c *checker) lostOn(node int32) int32 {
	first := int32(0)
	for node = c.underNames(node); node != 0; node = c.outward(node) {
		n := c.tree.Node(node)
		if inner := c.strip(n.A); n.Kind == syntax.NodeUnary && n.Op == syntax.And && c.tree.Node(inner).Kind == syntax.NodeOr {
			// Right under an `&` it looks at the value where that is.
			node = inner
			continue
		}
		if n.Kind == syntax.NodeCall {
			if or := c.lostInCall(node); or != 0 {
				first = or
			}
			return first
		}
		if n.Kind != syntax.NodeOr || c.info.InPlace[node] {
			continue
		}
		// A value that is copied is taken out as well where the error beside it is moved.
		if T := &c.info.Types; T.IsCopy(c.info.TypeOf[node]) && T.IsCopy(c.info.TypeOf[c.strip(n.A)]) {
			continue
		}
		if c.inVariable(c.askedPlace(node)) {
			first = node
		}
	}
	return first
}

// lostInCall is lostOn for a place that a call lends, which is a part of what the clause of the
// function names. It is lost where all of these are, unless the type of one says that something may
// lie behind it that others see as well, as behind a raw pointer or a shared value: the call may
// lend a place there.
func (c *checker) lostInCall(call int32) int32 {
	if c.lentAt(call) == 0 {
		return 0
	}
	T := &c.info.Types
	first := int32(0)
	for _, from := range c.lentFrom(call) {
		if from == 0 {
			return 0
		}
		if t := c.info.TypeOf[c.strip(from)]; T.LeadsOut(t) || T.HoldsBorrow(t) {
			return 0
		}
		or := c.lostOn(from)
		if or == 0 {
			return 0
		}
		if first == 0 {
			first = or
		}
	}
	return first
}

// lentPast returns the call through which a place is reached that lies in what an `or` took out,
// or 0 where the place is reached without one.
func (c *checker) lentPast(node int32) int32 {
	for node = c.underNames(node); node != 0; node = c.outward(node) {
		if c.tree.Node(node).Kind == syntax.NodeCall {
			return node
		}
	}
	return 0
}

// inVariable reports whether a place is a variable or lies in one, and is not reached through a
// call that lends it: nothing is taken out of what such a call lends.
func (c *checker) inVariable(node int32) bool {
	for node = c.underNames(node); node != 0; node = c.outward(node) {
		if c.tree.Node(node).Kind == syntax.NodeIdent {
			return c.info.Objects[c.info.Ref[node]].Kind == ObjVar
		}
	}
	return false
}

// askedPlace returns what an `or` looks into: the place before it, or the one whose type is asserted
// there.
func (c *checker) askedPlace(or int32) int32 {
	at := c.strip(c.tree.Node(or).A)
	if n := c.tree.Node(at); n.Kind == syntax.NodeTypeAssert {
		at = c.strip(n.A)
	}
	return at
}

// lostWritten reports a write into what an `or` took out of a variable (see lostOn).
func (c *checker) lostWritten(node int32, or int32, action string) {
	v := c.spare("v", "w", "found")
	c.lostReport(node, or, v, "change `"+v+"`", diag.Diagnostic{
		Code:    diag.NotAssignable,
		Message: action + ", but that value is gone when the statement ends",
		Primary: diag.Label{Span: c.span(node), Text: "no variable holds what is changed here"},
	})
}

// lostLent reports a place in what an `or` took out of a variable that is lent for writing to a
// call (see lostOn). whole is the argument with its `&`.
func (c *checker) lostLent(whole int32, or int32) {
	v := c.spare("v", "w", "found")
	then := "lend that part of `" + v + "`"
	text, taken := c.tree.Text(whole), "("+c.tree.Text(or)+")"
	if at := strings.Index(text, taken); at >= 0 {
		name := v
		if at > 0 && !strings.Contains("&*( ", text[at-1:at]) {
			name = "(" + v + ")" // the parentheses are those of a conversion, as in `&Sheet(o or { return })`
		}
		if part := text[:at] + name + text[at+len(taken):]; part == shortened(part) {
			then = "lend `" + part + "`"
		}
	}
	c.lostReport(whole, or, v, then, diag.Diagnostic{
		Code:    diag.NotBorrowable,
		Message: "`" + c.text(whole) + "` is lent for writing, but that value is gone when the statement ends",
		Primary: diag.Label{Span: c.span(whole), Text: "no variable holds what the function may change here"},
	})
}

// cleanedBy returns the conversion on the way from an argument to an `or` that gives the value a cleanup
// method or takes it from it, or 0. No place is lent under such a conversion: it makes a value.
func (c *checker) cleanedBy(whole int32, or int32) int32 {
	T := &c.info.Types
	for node := c.strip(whole); node != or; {
		n := c.tree.Node(node)
		switch n.Kind {
		case syntax.NodeSelector, syntax.NodeIndex, syntax.NodeSlice, syntax.NodeOr, syntax.NodeTypeAssert, syntax.NodeUnary:
			node = c.strip(n.A)
		case syntax.NodeCall:
			if c.info.Calls[node].Kind != CallConversion {
				return 0
			}
			arg := c.strip(c.tree.ListAt(n.B, 0))
			if T.HoldsCleanup(c.info.TypeOf[arg]) != T.HoldsCleanup(c.info.TypeOf[node]) {
				return node
			}
			node = arg
		default:
			return 0
		}
	}
	return 0
}

// lostReport completes and reports what lostWritten and lostLent have to say. v is the variable that
// the help declares, and then says what is done with it.
func (c *checker) lostReport(node int32, or int32, v string, then string, d diag.Diagnostic) {
	n := c.tree.Node(or)
	from := c.text(c.askedPlace(or))
	d.Related = []diag.Label{{Span: c.span(or), Text: "this `or` takes the value out of `" + from + "`"}}
	d.Notes = c.whyOut(or, c.info.TypeOf[c.strip(n.A)])
	if call := c.lentPast(node); call != 0 {
		d.Related = append(d.Related, diag.Label{Span: c.span(call), Text: "what this call lends lies in that value"})
		if len(d.Notes) == 0 {
			d.Notes = []string{"a method that changes its receiver is called on a value of its own there: the `or` takes it out of `" + from + "`, and leaves nothing behind"}
		}
	}
	if made := c.cleanedBy(node, or); made != 0 {
		d.Help = []string{"to use the changed value, give it a name first, `" + v + " := " + shortened(c.text(made)) + "`, and lend `&" + v + "`"}
		c.report(d)
		return
	}
	d.Help = []string{"to change the value where it is, borrow it first, `" + v + " := &" + c.text(n.A) + " or { ... }` with a block that leaves, and " + then}
	if c.endsInPlace(or) {
		d.Help = []string{"to change the value where it is, borrow it first, `" + v + " := &" + shortened(c.text(or)) + "`, and " + then}
	}
	if !c.leavesAhead(n.C) {
		d.Help = append(d.Help, "to use the changed value, give it a name first, `"+v+" := "+shortened(c.text(or))+"`, and "+then)
	}
	c.report(d)
}

// underNames is bare for a place: it stops, with 0, at a conversion that copies what it is given, as
// one from a string to a slice of bytes does. What that makes lies in no place of the program.
func (c *checker) underNames(node int32) int32 {
	for node = c.strip(node); c.tree.Node(node).Kind == syntax.NodeCall && c.info.Calls[node].Kind == CallConversion && c.tree.ListLen(c.tree.Node(node).B) == 1; {
		arg := c.tree.ListAt(c.tree.Node(node).B, 0)
		from, to := c.info.TypeOf[c.strip(arg)], c.info.TypeOf[node]
		if T := &c.info.Types; (T.IsCopy(from) || T.IsCopy(to)) && !T.Relabels(from, to) {
			return 0
		}
		node = c.strip(arg)
	}
	return node
}

// foundWritten reports a write through an `or` that only looks at what it finds.
func (c *checker) foundWritten(node int32, or int32, action string) {
	n := c.tree.Node(or)
	v := c.spare("v", "w", "found")
	c.report(diag.Diagnostic{
		Code:    diag.ReadOnly,
		Message: action + ", but what an `or` without an `&` finds is only read",
		Primary: diag.Label{Span: c.span(node), Text: "this would change what `" + c.text(n.A) + "` holds"},
		Related: []diag.Label{{Span: c.span(or), Text: "this `or` looks at the value where it is"}},
		Notes:   []string{"a borrow that is written through is made with `&`, so that the program shows where a value may change"},
		Help:    []string{"borrow the value first, `" + v + " := &" + c.text(n.A) + " or { ... }`, and change `" + v + "`"},
	})
}

// lendsHere reports whether an `or` stands on the way to the place that a function which lends
// returns, or is the whole of it.
func (c *checker) lendsHere(or int32) bool {
	if c.orLends == or {
		return true
	}
	for node := c.returning; node != 0; {
		node = c.strip(node)
		if node == or {
			return c.info.InPlace[or]
		}
		n := c.tree.Node(node)
		switch n.Kind {
		case syntax.NodeOr, syntax.NodeSelector, syntax.NodeIndex, syntax.NodeSlice, syntax.NodeUnary, syntax.NodeTypeAssert:
			node = n.A
		case syntax.NodeCall:
			if c.convertedAhead(node) == types.Invalid {
				return false
			}
			node = c.tree.ListAt(n.B, 0)
		default:
			return false
		}
	}
	return false
}

// takenOnWay is whyTaken for the outermost `or` on the way to what is checked at a node, which
// takes a value out of its place where the place was asked for.
func (c *checker) takenOnWay(node int32) []string {
	for node != 0 {
		node = c.strip(node)
		n := c.tree.Node(node)
		switch n.Kind {
		case syntax.NodeOr:
			if why := c.whyTaken(node, c.info.TypeOf[c.strip(n.A)]); len(why) > 0 {
				return why
			}
			node = n.A
		case syntax.NodeSelector, syntax.NodeIndex, syntax.NodeSlice, syntax.NodeUnary, syntax.NodeTypeAssert:
			node = n.A
		default:
			return []string{}
		}
	}
	return []string{}
}

// whyTaken returns the note that says why an `or` on the way to a place that is lent takes what
// it finds out of a place of type t, where another one would leave it there, or nothing.
func (c *checker) whyTaken(or int32, t types.Type) []string {
	if or == 0 {
		return []string{}
	}
	if !c.toPlace[or] {
		if name := c.calledOn(or); name != "" {
			return []string{"what this `or` gives is what `" + name + "` is called on: a value of its own, so that `" + name + "` would lend a part of that. A variable that borrows it, `v := &" + c.text(c.tree.Node(or).A) + " or { ... }`, is a place that stays, and `v." + name + "(...)` lends a part of it"}
		}
		return []string{}
	}
	return c.whyOut(or, t)
}

// noted reports whether a message has a note already.
func noted(d diag.Diagnostic, note string) bool {
	for _, n := range d.Notes {
		if n == note {
			return true
		}
	}
	return false
}

// whyOut is whyTaken for an `or` that is known to take what it finds out.
func (c *checker) whyOut(or int32, t types.Type) []string {
	T := &c.info.Types
	n := c.tree.Node(or)
	held := "what `" + c.text(n.A) + "` holds"
	moved := T.Under(t) == types.KindResult && !T.IsCopy(T.Err(t))
	switch {
	case c.endsInPlace(or):
		return []string{"what this `or` gives is a value of its own, which is taken out of `" + c.text(n.A) + "`, or out of the place that the block names. With an `&` right in front, as in `v := &" + shortened(c.text(or)) + "`, each of the two stays where it is"}
	case !c.leavesAhead(n.C) && moved:
		return []string{"the block of this `or` gives a value to use instead, and that is in no place: so " + held + " is taken out as well. It stays where it is in `v := &" + c.text(n.A) + " or { ... }`, with a block that leaves with `return`, `break`, `continue` or a call of `panic`"}
	case !c.leavesAhead(n.C):
		return []string{"the block of this `or` gives a value to use instead, and that is in no place: so " + held + " is taken out as well. It stays where it is, and can be lent, when the block leaves, with `return`, `break`, `continue` or a call of `panic`"}
	case moved:
		does := "gives the error to its block"
		if c.tree.Node(n.C).Kind == syntax.NodeReturn {
			does = "passes the error on"
		} else if c.tree.Short(or) {
			does = "ends the life of the error"
		}
		return []string{"this `or` " + does + ", and " + c.a(T.Err(t)) + " is moved: so the whole result is taken out. In `v := &" + c.text(n.A) + " or { ... }` the block borrows the error, and " + held + " stays where it is"}
	}
	return []string{}
}

// calledOn returns the name of the method that lends and is called on what an `or` gives, where a
// function that lends returns what the call gives or a part of it, or "".
func (c *checker) calledOn(or int32) string {
	if c.returned == 0 || !c.info.Lends(c.info.Funcs[c.returnsFrom()]) {
		return ""
	}
	name := ""
	for node := c.returned; node != 0; {
		node = c.strip(node)
		if node == or {
			return name
		}
		n := c.tree.Node(node)
		switch n.Kind {
		case syntax.NodeOr, syntax.NodeSelector, syntax.NodeIndex, syntax.NodeSlice, syntax.NodeUnary, syntax.NodeTypeAssert:
			node = n.A
		case syntax.NodeCall:
			callee := c.tree.Node(c.strip(n.A))
			if callee.Kind != syntax.NodeSelector {
				return ""
			}
			name, node = c.tree.Name(callee.B), callee.A
		default:
			return ""
		}
	}
	return ""
}

// unwrapsIn reports whether an `or` stands on the way to a place, whatever it does.
func (c *checker) unwrapsIn(node int32) bool {
	for node != 0 {
		node = c.strip(node)
		n := c.tree.Node(node)
		switch n.Kind {
		case syntax.NodeOr:
			return true
		case syntax.NodeSelector, syntax.NodeIndex, syntax.NodeSlice, syntax.NodeUnary, syntax.NodeTypeAssert:
			node = n.A
		case syntax.NodeCall:
			if c.tree.ListLen(n.B) != 1 {
				return false
			}
			node = c.tree.ListAt(n.B, 0) // a conversion, or a call, which ahead tells apart
		default:
			return false
		}
	}
	return false
}

// foundAhead is what ahead finds of an expression.
type foundAhead struct {
	// typ is the type of the expression, where it is a place.
	typ types.Type
	// place says that the expression is a place of the program, and not a value.
	place bool
	// unwraps has each `or` on the way that unwraps in place, and the type assertion before
	// one.
	unwraps []int32
}

// ahead works out, of an expression that is not checked yet, whether it is a place and which
// `or` on the way to it unwraps in place. That has to be known first, because an `or` takes
// what it finds out of its place, or copies it, where it does not unwrap in place.
//
// An `or` unwraps in place where its block leaves, what it looks into is a place, and what it
// finds can stay there. An `or` whose block gives a value has no place to give. The error of a
// result that is moved is given over to the block, or to the caller, so such a result is used
// up. A copy of a raw pointer, of a shared value and of a cursor leads to the same place as
// the one it was copied from. What a call lends is a place as well, but the type of a call is
// not known before the call is checked. For all of these the expression is no place, and
// nothing in it is marked: each `or` does what it does without the `&` (see whyCopied).
//
// Nothing is reported here: where something is wrong or not known, the expression is no place,
// and the check of it that follows says what is wrong.
func (c *checker) ahead(node int32) foundAhead {
	T := &c.info.Types
	none := foundAhead{typ: types.Invalid}
	node = c.strip(node)
	n := c.tree.Node(node)
	switch n.Kind {
	case syntax.NodeIdent:
		obj := c.lookup(c.tree.Name(node))
		if o := c.info.Objects[obj]; o.Kind == ObjVar && o.Func == -1 {
			c.resolve(obj) // it may be declared further down
		}
		o := c.info.Objects[obj]
		if o.Kind != ObjVar || o.state != resolved || o.Type == types.Invalid {
			return none
		}
		return foundAhead{typ: o.Type, place: true, unwraps: []int32{}}
	case syntax.NodeCall:
		// A conversion that changes only the name shows the place under another type.
		to := c.convertedAhead(node)
		if to == types.Invalid {
			return none
		}
		x := c.ahead(c.tree.ListAt(n.B, 0))
		if !x.place || T.IsCopy(x.typ) || !T.Renames(x.typ, to) {
			return none
		}
		if x.typ != to && (T.CleanedHeld(x.typ, to) || T.HasCleanup(x.typ) || T.HasCleanup(to)) {
			return none
		}
		x.typ = to
		return x
	case syntax.NodeSelector, syntax.NodeUnary, syntax.NodeIndex, syntax.NodeSlice, syntax.NodeTypeAssert, syntax.NodeOr:
	default:
		return none
	}
	x := c.ahead(n.A)
	if !x.place {
		return none
	}
	c.complete(x.typ)
	to := types.Invalid
	switch n.Kind {
	case syntax.NodeSelector:
		from := c.ledTo(x.typ)
		c.complete(from)
		if sel := T.LookupFrom(from, c.tree.Name(n.B), c.at); sel.Kind == types.FieldSel {
			to = sel.Type
		}
	case syntax.NodeUnary:
		if from := c.ledTo(x.typ); n.Op == syntax.Mul && from != x.typ {
			to = from
		}
	case syntax.NodeIndex:
		switch u := T.Underlying(x.typ); T.Kind(u) {
		case types.KindSlice, types.KindArray:
			to = T.Elem(u)
		case types.KindMap:
			to = T.Optional(T.Elem(u))
		}
	case syntax.NodeSlice:
		switch u := T.Underlying(x.typ); T.Kind(u) {
		case types.KindSlice:
			to = x.typ
		case types.KindArray:
			to = T.Slice(T.Elem(u))
		}
	case syntax.NodeTypeAssert:
		if n.B == 0 {
			return none
		}
		t := c.typ(n.B)
		c.typesAhead[n.B] = t
		if t != types.Invalid {
			to = T.Optional(t)
		}
		x.unwraps = append(x.unwraps, node)
	case syntax.NodeOr:
		to = c.foundIn(x.typ, n.C)
		x.unwraps = append(x.unwraps, node)
	}
	if to == types.Invalid {
		return none
	}
	x.typ = to
	return x
}

// foundIn returns the type of what an `or` with a handler finds in a place of type t, or the
// invalid type where it does not unwrap in place (see ahead).
func (c *checker) foundIn(t types.Type, handler int32) types.Type {
	T := &c.info.Types
	if !c.wraps(t) || !c.leavesAhead(handler) {
		return types.Invalid
	}
	value := types.Invalid
	if T.Under(t) == types.KindResult {
		if !T.IsCopy(T.Err(t)) {
			return types.Invalid
		}
		value = T.Value(t)
	} else {
		value = T.Elem(t)
	}
	if _, _, ok := c.cursorOf(value); ok || c.leadsOn(value) || T.Kind(value) == types.KindTuple {
		return types.Invalid
	}
	return value
}

// ledTo returns the type of what a pointer owns, a shared value leads to or a raw pointer
// points at, and every other type as it is: a field is selected through each of them.
func (c *checker) ledTo(t types.Type) types.Type {
	T := &c.info.Types
	if T.Points(t) || T.Under(t) == types.KindRaw {
		return T.Elem(T.Underlying(t))
	}
	return t
}

// convertedAhead returns the type that a call converts to, or the invalid type for a call that
// is no conversion of one value.
func (c *checker) convertedAhead(node int32) types.Type {
	n := c.tree.Node(node)
	if c.tree.ListLen(n.B) != 1 || n.Flag&syntax.FlagVariadic != 0 {
		return types.Invalid
	}
	to := c.strip(n.A)
	switch at := c.tree.Node(to); at.Kind {
	case syntax.NodeIdent:
		o := c.info.Objects[c.lookup(c.tree.Name(to))]
		if o.Kind != ObjType || o.generic != 0 {
			return types.Invalid
		}
		return o.Type
	case syntax.NodeIndex, syntax.NodeInstance:
		if !c.namesGenericType(at.A) {
			return types.Invalid
		}
	case syntax.NodeSliceType, syntax.NodeArrayType, syntax.NodeMapType, syntax.NodeChanType, syntax.NodeOptionalType, syntax.NodeFuncType, syntax.NodeStructType:
	default:
		return types.Invalid
	}
	t := c.typ(to)
	c.typesAhead[to] = t
	return t
}

// endsInPlace reports whether the block of an `or` ends in a place that is there without the block, and
// that holds what the `or` gives: under an `&` it is borrowed, like what the `or` finds. A window is none.
func (c *checker) endsInPlace(or int32) bool {
	h := c.tree.Node(c.tree.Node(or).C)
	if h.Kind != syntax.NodeBlock || c.tree.ListLen(h.A) == 0 {
		return false
	}
	last := c.tree.Node(c.tree.ListAt(h.A, c.tree.ListLen(h.A)-1))
	if last.Kind != syntax.NodeExprStmt {
		return false
	}
	at, wanted := c.strip(last.A), c.inside(c.info.TypeOf[c.strip(c.tree.Node(or).A)])
	if c.windowValue(at) {
		return false
	}
	if name := c.tree.Node(at); name.Kind == syntax.NodeIdent && c.info.Ref[at] == 0 && c.tree.ListLen(h.A) == 1 {
		// The block is checked later: its one statement names what stands in front of it.
		o := c.info.Objects[c.lookup(c.tree.Name(at))]
		return o.Kind == ObjVar && o.Type == wanted
	}
	o := c.info.Objects[c.rootOf(at)]
	return o.Kind == ObjVar && c.info.TypeOf[at] == wanted && (c.span(o.Ident).Start < h.Span.Start || c.span(o.Ident).Start >= h.Span.End)
}

// leavesAhead reports whether the handler of an `or` leaves, as far as that shows before it is
// checked: it is a `return`, or a block that does not end in a value. A block that neither
// leaves nor gives a value, as one that ends in a call of `println`, is a mistake, which its
// check reports: that it has to leave.
func (c *checker) leavesAhead(handler int32) bool {
	h := c.tree.Node(handler)
	if h.Kind == syntax.NodeReturn {
		return true
	}
	count := c.tree.ListLen(h.A)
	if count == 0 {
		return true
	}
	last := c.tree.Node(c.tree.ListAt(h.A, count-1))
	if last.Kind != syntax.NodeExprStmt {
		return true
	}
	call := c.strip(last.A)
	if c.tree.Node(call).Kind != syntax.NodeCall {
		return false
	}
	callee := c.strip(c.tree.Node(call).A)
	for c.tree.Node(callee).Kind == syntax.NodeSelector {
		callee = c.strip(c.tree.Node(callee).A)
	}
	if c.tree.Node(callee).Kind != syntax.NodeIdent {
		return false
	}
	name := c.tree.Name(callee)
	for i := 0; i < count-1; i++ {
		if c.introduces(c.tree.ListAt(h.A, i), name, false) {
			return false // a name of the block, which nothing is known of yet
		}
	}
	if o := c.info.Objects[c.lookup(name)]; o.Kind == ObjBuiltin {
		return o.Builtin == BuiltinPanic || o.Builtin == BuiltinPrint || o.Builtin == BuiltinPrintln
	}
	fi := c.calledBefore(call)
	return fi >= 0 && len(c.info.Funcs[fi].Results) == 0 && !c.info.Funcs[fi].Fails
}

// placeIn is bare for a place: it looks into an `or` that unwraps in place as well, and into the
// type assertion before it.
func (c *checker) placeIn(node int32) int32 {
	node = c.bare(node)
	for c.info.InPlace[node] {
		node = c.bare(c.tree.Node(node).A)
	}
	return node
}
