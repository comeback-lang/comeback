package check

import (
	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
)

// A function that returns a window and whose signature lacks the clause is told so, once. As
// long as the clause is missing its result reads as a value that the caller owns, and what is
// said of the calls follows from there: that no variable holds the value, say. None of that is true
// once the clause is written, so it is not told beside the message that asks for it.

// resultSaid is a message on what a call returned.
type resultSaid struct {
	fn   int32
	code string
	span source.Span
}

// reportResult reports d, which speaks of the value at node. Where a function returned that, the
// message is held against what is found in the function.
func (c *checker) reportResult(node int32, d diag.Diagnostic) {
	if fn := c.returnedBy(node); fn >= 0 {
		c.resultsSaid = append(c.resultsSaid, resultSaid{fn: fn, code: d.Code, span: d.Primary.Span})
	}
	c.report(d)
}

// returnedBy returns the declared function whose result a value is a part of, or -1.
func (c *checker) returnedBy(node int32) int32 {
	for node != 0 {
		node = c.strip(node)
		n := c.tree.Node(node)
		switch n.Kind {
		case syntax.NodeCall:
			call := c.info.Calls[node]
			if (call.Kind == CallFunc || call.Kind == CallMethod) && call.Func >= 0 && !c.info.Funcs[call.Func].Lit {
				return call.Func
			}
			return -1
		case syntax.NodeUnary:
			if n.Op != syntax.And {
				return -1
			}
			node = n.A
		case syntax.NodeSlice, syntax.NodeIndex, syntax.NodeSelector, syntax.NodePart, syntax.NodeOr:
			node = n.A
		default:
			return -1
		}
	}
	return -1
}

// clauseMissing notes that the function being checked returns what it borrows, and that its
// signature is told to say so.
func (c *checker) clauseMissing(fixes []diag.Fix) {
	if len(fixes) > 0 && c.fn >= 0 && !c.info.Funcs[c.fn].Lit {
		c.unclaused[c.fn] = true
	}
}

// settleResults takes back what was said of the results of functions whose clause is missing.
func (c *checker) settleResults() {
	if len(c.unclaused) == 0 || len(c.resultsSaid) == 0 {
		return
	}
	kept := []diag.Diagnostic{}
	for _, d := range c.diags {
		follows := false
		for _, said := range c.resultsSaid {
			follows = follows || c.unclaused[said.fn] && said.code == d.Code && said.span == d.Primary.Span
		}
		if !follows {
			kept = append(kept, d)
		}
	}
	c.diags = kept
}
