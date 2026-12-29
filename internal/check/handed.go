package check

import (
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

// handedLate records a place that the call of a `defer` statement is given to keep: `f` in `defer f.Close()`, where
// `Close` takes `f` over, and in `defer end(f)`. The call takes it over when it runs, so the function goes on using it.
// Only a variable of the function, or a field of one, can wait for that, and with it what it points at. What is made
// for the call goes to it at the statement, and so does a result: what that holds when the deferred calls have run is
// what the function returns.
func (c *checker) handedLate(x operand) {
	if c.deferredCall == 0 || c.fn < 0 || x.root == 0 || c.info.Objects[x.root].Result {
		return
	}
	place := c.strip(x.node)
	call := c.tree.Node(c.deferredCall)
	given, argument := false, false
	if callee := c.tree.Node(c.strip(call.A)); callee.Kind == syntax.NodeSelector {
		given = c.strip(callee.A) == place
	}
	for i := 0; i < c.tree.ListLen(call.B); i++ {
		argument = argument || c.strip(c.tree.ListAt(call.B, i)) == place
	}
	if n := c.tree.Node(place); n.Kind == syntax.NodeUnary && n.Op == syntax.Mul {
		place = c.strip(n.A) // `defer (*p).Close()`
	}
	if !given && !argument || !c.isFieldOfVariable(place) {
		return
	}
	f := c.info.Funcs[c.fn]
	f.Handed = append(f.Handed, Handing{Call: c.deferredCall, Place: place, Argument: argument})
	c.info.Funcs[c.fn] = f
}

// isFieldOfVariable reports whether a node is a variable that belongs to a function, or a field of one through structs
// only.
func (c *checker) isFieldOfVariable(node int32) bool {
	n := c.tree.Node(node)
	switch n.Kind {
	case syntax.NodeIdent:
		o := c.info.Objects[c.info.Ref[node]]
		return c.info.Ref[node] != 0 && o.Kind == ObjVar && o.Func != -1
	case syntax.NodeParen:
		return c.isFieldOfVariable(n.A)
	case syntax.NodeSelector:
		if c.info.Sel[node] == 0 || c.info.Selections[c.info.Sel[node]].Kind != types.FieldSel {
			return false
		}
		if t := c.info.TypeOf[n.A]; t == types.Invalid || c.info.Types.Under(t) != types.KindStruct {
			return false
		}
		if _, lent := c.borrowingField(node); lent {
			return false
		}
		return c.isFieldOfVariable(n.A)
	}
	return false
}
