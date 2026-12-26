package check

import (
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
	case syntax.NodeSliceType, syntax.NodeArrayType, syntax.NodeMapType, syntax.NodeOptionalType:
	default:
		return types.Invalid
	}
	t := c.typ(to)
	c.typesAhead[to] = t
	return t
}

// leavesAhead reports whether the handler of an `or` leaves, as far as that shows before it is
// checked: it is a `return`, or a block that does not end in a value. A block that neither
// leaves nor gives a value is a mistake, which its check reports.
func (c *checker) leavesAhead(handler int32) bool {
	h := c.tree.Node(handler)
	if h.Kind == syntax.NodeReturn {
		return true
	}
	count := c.tree.ListLen(h.A)
	if count == 0 {
		return false
	}
	last := c.tree.Node(c.tree.ListAt(h.A, count-1))
	if last.Kind != syntax.NodeExprStmt {
		return true
	}
	call := c.tree.Node(c.strip(last.A))
	if call.Kind != syntax.NodeCall || c.tree.Node(c.strip(call.A)).Kind != syntax.NodeIdent {
		return false
	}
	name := c.tree.Name(c.strip(call.A))
	for i := 0; i < count-1; i++ {
		if c.introduces(c.tree.ListAt(h.A, i), name, false) {
			return false // a name of the block, which nothing is known of yet
		}
	}
	o := c.info.Objects[c.lookup(name)]
	return o.Kind == ObjBuiltin && o.Builtin == BuiltinPanic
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
