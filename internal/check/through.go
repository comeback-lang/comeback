package check

import (
	"strings"

	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

// This file has the builtin functions that only read an argument, a loop, and what is written in
// brackets behind a value, read through a shared value, as the call of a function does whose
// parameter only reads. The checker writes
// the `*` that the program leaves out, so that the rules on it are those of the written one.

// starOf returns `*` in front of the shared value at node, which was read as x. It stands where
// the value stands, so a message shows what the program has.
func (c *checker) starOf(node int32, x operand) int32 {
	return c.addNode(syntax.Node{Kind: syntax.NodeUnary, Op: syntax.Mul, Span: c.span(node), A: c.already(node, x)})
}

// opensFor reports whether an operand is a shared value that leads to one that takes accepts. An
// entry of a map is none yet: it may be absent.
func (c *checker) opensFor(x operand, takes func(elem types.Type) bool) bool {
	T := &c.info.Types
	return x.mode != modeInvalid && x.mode != modeType && x.mode != modeMapEntry && T.IsShared(x.typ) && takes(T.Elem(T.Underlying(x.typ)))
}

// throughShared reads the value at at, in front of the brackets of node, through the shared value that it
// is and that was read as x.
func (c *checker) throughShared(node int32, at int32, x operand) operand {
	over := c.starOf(at, x)
	c.tree.Nodes[node].A = over
	x = c.expr(over)
	c.single(&x)
	return x
}

// hasElements reports whether an index reads an element, or an entry, of a value of the type.
func (c *checker) hasElements(t types.Type) bool {
	if c.info.Types.Under(t) == types.KindParam {
		elem, _ := c.elementOf(t)
		return elem != types.Invalid
	}
	return c.oneKind(t, types.KindString, types.KindArray, types.KindSlice, types.KindMap)
}

// leadsLoop reports whether what an `or` takes out of the operand x is a shared value that a loop
// goes over.
func (c *checker) leadsLoop(x operand) bool {
	t := x.typ
	switch {
	case x.mode == modeInvalid:
		return false
	case c.wraps(t):
		t = c.inside(t)
	case x.mode != modeMapEntry:
		return false
	}
	return c.opensFor(operand{mode: modeValue, typ: t}, c.rangedOver)
}

// leading returns what a shared value of the type t leads to, and t itself for any other: `*`
// before a pointer to a shared value is enough for what is read through a shared value.
func (c *checker) leading(t types.Type) types.Type {
	T := &c.info.Types
	if t != types.Invalid && T.IsShared(t) {
		return T.Elem(T.Underlying(t))
	}
	return t
}

// readStarred reads the argument at a position of a list, which was read as x, through the shared
// value that it is, where what that leads to is one that takes accepts.
func (c *checker) readStarred(list int32, i int, x *operand, takes func(elem types.Type) bool) {
	if !c.opensFor(*x, takes) {
		return
	}
	star := c.starOf(c.tree.ListAt(list, i), *x)
	c.tree.Lists[list+1+int32(i)] = star
	*x = c.argument(star)
}

// indexed returns the text of the value at node as it stands before an index: `xs`, and `(*xs)` for
// what a shared value or a pointer leads to, also where the `*` is left out.
func (c *checker) indexed(node int32) string {
	if n := c.tree.Node(c.strip(node)); n.Kind == syntax.NodeUnary && n.Op == syntax.Mul {
		return "(*" + c.enclose(n.A) + ")"
	}
	if c.tree.Node(node).Kind == syntax.NodeOr {
		return "(" + c.text(node) + ")"
	}
	return c.text(node)
}

// addsTo reports whether `append` with `...`, and `copy`, add what a value of the type from holds to
// a slice whose elements are of the type elem.
func (c *checker) addsTo(elem types.Type, from types.Type) bool {
	T := &c.info.Types
	switch T.Under(from) {
	case types.KindSlice:
		return T.Elem(from) == elem
	case types.KindString:
		return T.IsByte(elem)
	}
	return T.IsByte(elem) && c.bytesOrStrings(from)
}

// sharedMembers returns the help for a value of a type parameter that stands for shared values which
// `len`, or `cap`, would read one by one: the parameter is to stand for what they lead to.
func (c *checker) sharedMembers(t types.Type, capacity bool) []string {
	T := &c.info.Types
	set, known := T.StandsFor(t)
	inner := []string{}
	for _, each := range set {
		if !T.IsShared(each) || !c.counts(c.leading(each), capacity) {
			return []string{}
		}
		inner = append(inner, "~"+c.typeName(T.Underlying(c.leading(each))))
	}
	if !known || len(inner) == 0 {
		return []string{}
	}
	name := c.typeName(t)
	return []string{"let `" + name + "` stand for what is shared, `" + name + " " + strings.Join(inner, " | ") + "`, and declare the value as " + "`shared " + name + "`"}
}

// counts reports whether `len`, or `cap`, has a number for a value of the type.
func (c *checker) counts(t types.Type, capacity bool) bool {
	if c.info.Types.Under(t) == types.KindParam {
		has, _ := c.lengthy(t, capacity)
		return has
	}
	return c.oneKind(t, types.KindArray, types.KindSlice, types.KindChan) || !capacity && c.oneKind(t, types.KindString, types.KindMap)
}
