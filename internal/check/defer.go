package check

import (
	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

// This file holds `defer`.
//
// The function and the arguments of a deferred call are computed where the statement
// stands, and the call runs when the function around it returns. What the call was
// given it holds until then: a value that an argument lends stays lent to every exit of
// the function, which the passes on MIR enforce. Here the call is checked like any
// other, and so is what becomes of its result: a deferred call gets no exemption from
// the rule on ignored errors.

// deferStmt checks `defer f(...)`. The parser has made sure that it holds a call.
func (c *checker) deferStmt(node int32) {
	n := c.tree.Node(node)
	keyword := source.Span{Start: n.Span.Start, End: n.Span.Start + len("defer")}
	inner := c.strip(n.A)
	first := int32(len(c.info.Funcs))
	before := c.deferring
	if callee := c.strip(c.tree.Node(inner).A); c.tree.Node(inner).Kind == syntax.NodeCall && c.tree.Node(callee).Kind == syntax.NodeFuncLit {
		c.deferring = callee
	}
	x := c.expr(n.A)
	c.deferring = before
	if c.fn >= 0 {
		f := c.info.Funcs[c.fn]
		f.Defers = append(f.Defers, node)
		c.info.Funcs[c.fn] = f
	}
	if callee := c.strip(c.tree.Node(inner).A); c.tree.Node(callee).Kind == syntax.NodeFuncLit && int(first) < len(c.info.Funcs) && c.info.Funcs[first].Decl == callee {
		// A literal that is deferred runs once, when the function returns.
		lit := c.info.Funcs[first]
		lit.Deferred = true
		c.info.Funcs[first] = lit
	}
	call := c.info.Calls[inner]
	if x.mode != modeInvalid && call.Kind == CallBuiltin {
		switch call.Builtin {
		case BuiltinClear, BuiltinCopy, BuiltinDelete, BuiltinSwap, BuiltinWrite,
			BuiltinAtomicStore, BuiltinAtomicSwap, BuiltinAtomicCompareAndSwap, BuiltinAtomicAdd, BuiltinAtomicAnd, BuiltinAtomicOr:
			name := "the builtin `" + builtinNames[call.Builtin] + "`"
			if call.Builtin >= BuiltinAddr {
				name = "`" + c.text(c.tree.Node(inner).A) + "`" // as the file names the package
			}
			c.notYet(c.span(n.A), "deferred calls of "+name, []string{
				"defer a function literal that makes the call: `defer func() { " + c.text(n.A) + " }()`",
				"the literal reads the arguments when it runs, at the end of the function, not at the `defer` statement",
			})
			return
		}
	}
	if x.mode == modeInvalid || x.mode == modeNoValue {
		return
	}
	dropped := func(message string) {
		c.report(diag.Diagnostic{
			Code:    diag.UnusedValue,
			Message: message,
			Primary: diag.Label{Span: c.span(n.A), Text: "this only computes a value, and a deferred call drops what it returns"},
			Related: []diag.Label{{Span: keyword, Text: "`defer` runs a call for what it does, when the function returns"}},
			Fixes:   []diag.Fix{{Span: c.lineOf(node), Replacement: "", Text: "remove the statement"}},
		})
	}
	switch {
	case call.Kind == CallConversion || call.Kind == CallToEnum:
		dropped("`defer` cannot run a conversion")
	case call.Kind == CallBuiltin && call.Builtin >= BuiltinAddr:
		dropped("`defer` cannot run `" + c.text(c.tree.Node(inner).A) + "`")
	case call.Kind == CallBuiltin && call.Builtin != BuiltinCopy && call.Builtin != BuiltinDelete:
		dropped("`defer` cannot run the builtin `" + builtinNames[call.Builtin] + "`")
	case x.mode == modeValue && c.carried(x.typ) != types.Invalid:
		c.deferredError(node, keyword, x)
	}
}

// deferredError reports a deferred call whose error nothing looks at. No statement
// follows the call, so the two ways out are a function literal that handles or
// discards the error, and, for a value that cleans itself up, no `defer` at all.
func (c *checker) deferredError(node int32, keyword source.Span, x operand) {
	T := &c.info.Types
	n := c.tree.Node(node)
	inner := c.strip(n.A)
	text := c.text(n.A)
	err := c.a(T.Err(c.carried(x.typ)))
	d := diag.Diagnostic{
		Code:    diag.IgnoredError,
		Message: "the error of the deferred call `" + text + "` is ignored",
		Primary: diag.Label{Span: c.span(n.A), Text: "this call can fail with " + err + ", and nothing looks at it"},
		Related: []diag.Label{{Span: keyword, Text: "the call runs when the function returns, where no statement can handle its error"}},
		Notes:   []string{"an error is handled, passed on to the caller, or discarded in writing; it is never dropped without a trace, and a deferred call is no exception"},
	}
	call := c.info.Calls[inner]
	sink, recv := false, types.Invalid
	if f, found := c.declared(call); found {
		sink = f.Recv != 0 && c.info.Objects[f.Recv].Mode == types.ModeSink
		if callee := c.strip(c.tree.Node(inner).A); call.Kind == CallInterface && c.tree.Node(callee).Kind == syntax.NodeSelector {
			// A method that an interface lists as `sink` consumes the value as well.
			sink = c.info.Selections[c.info.Sel[callee]].Asked.Mode == types.ModeSink
		}
		if sig := c.tree.Node(c.tree.Node(f.Decl).B); f.Decl != 0 && sig.C != 0 {
			d.Related = append(d.Related, diag.Label{Span: c.span(sig.C), Text: "`" + f.Name + "` is declared with this error type"})
		}
	}
	callee := c.tree.Node(c.strip(c.tree.Node(inner).A))
	if call.Kind == CallMethod && callee.Kind == syntax.NodeSelector {
		recv = c.info.TypeOf[callee.A]
		if recv != types.Invalid && T.Under(recv) == types.KindPointer {
			recv = T.Elem(recv)
		}
	}
	if recv != types.Invalid && T.HasCleanup(recv) {
		// The value releases what it holds when its owner dies, with no call written.
		d.Fixes = append(d.Fixes, diag.Fix{Span: c.lineOf(node), Replacement: "", Text: c.a(recv) + " cleans itself up when its owner dies: to rely on that, remove the statement"})
	}
	blanks := "_"
	if T.Kind(x.typ) == types.KindTuple {
		for i := 1; i < T.Count(x.typ); i++ {
			blanks += ", _"
		}
	}
	if sink {
		// A function literal cannot give away what it captured, so it cannot make this
		// call for the function.
		d.Help = append(d.Help, "`"+c.info.Funcs[call.Func].Name+"` takes its receiver over, so it is called where the value is last used, not deferred: write `"+text+" or { ... }` there")
	} else {
		d.Fixes = append(d.Fixes, diag.Fix{Span: c.span(n.A), Replacement: "func() { " + blanks + " = " + text + " }()", Text: "to discard the error on purpose, defer a function literal that says so"})
		d.Help = append(d.Help, "to handle the error, defer a function literal that does: `defer func() { "+text+" or { ... } }()`")
	}
	c.report(d)
}
