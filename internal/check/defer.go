package check

import (
	"strconv"
	"strings"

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

// literalCalled returns the function literal that a deferred call calls itself, or 0.
func (c *checker) literalCalled(call int32) int32 {
	if c.tree.Node(call).Kind != syntax.NodeCall {
		return 0
	}
	if callee := c.strip(c.tree.Node(call).A); c.tree.Node(callee).Kind == syntax.NodeFuncLit {
		return callee
	}
	return 0
}

// deferStmt checks `defer f(...)`. The parser has made sure that it holds a call.
func (c *checker) deferStmt(node int32) {
	n := c.tree.Node(node)
	keyword := source.Span{Start: n.Span.Start, End: n.Span.Start + len("defer")}
	inner := c.strip(n.A)
	if c.inLoopBody() {
		// The call would run when the function around the loop returns, which the
		// body, a function of its own for the one that is ranged over, cannot arrange. The
		// call is checked as it stands, with its literal as one that is deferred.
		c.notYet(keyword, "`defer` statements in the body of a loop over a function", []string{"the call would run when the function around the loop returns; write the `defer` statement before the loop, or call the function where the body ends"})
		before := c.deferring
		c.deferring = c.literalCalled(inner)
		x := c.expr(n.A)
		c.deferring = before
		if x.mode != modeNoValue {
			c.discard(&x)
		}
		return
	}
	first := int32(len(c.info.Funcs))
	before := c.deferring
	c.deferring = c.literalCalled(inner)
	deferred := c.deferredCall
	c.deferredCall = inner
	x := c.expr(n.A)
	c.deferring, c.deferredCall = before, deferred
	call, names := c.info.Calls[inner], int32(-1)
	if call.Kind == CallFunc || call.Kind == CallMethod {
		names = call.Func
	}
	if callee := c.strip(c.tree.Node(inner).A); c.tree.Node(callee).Kind == syntax.NodeFuncLit && int(first) < len(c.info.Funcs) && c.info.Funcs[first].Decl == callee {
		names = first
	}
	c.takesTurns(inner, first)
	if c.fn >= 0 {
		f := c.info.Funcs[c.fn]
		f.Defers = append(f.Defers, node)
		f.DeferTo = append(f.DeferTo, names)
		c.info.Funcs[c.fn] = f
	}
	if x.mode != modeInvalid && call.Kind == CallBuiltin {
		switch call.Builtin {
		case BuiltinRecover:
			c.report(diag.Diagnostic{
				Code:    diag.RecoverDeferred,
				Message: "`defer recover()` never stops a panic",
				Primary: diag.Label{Span: c.span(n.A), Text: "no deferred function calls `recover` here: it is the deferred call itself"},
				Related: []diag.Label{{Span: keyword, Text: "`recover` stops a panic when a function that a `defer` statement names calls it"}},
				Fixes:   []diag.Fix{{Span: c.span(n.A), Replacement: "func() { " + c.tree.Text(n.A) + " }()", Text: "defer a function literal that calls it, which stops the panic and drops its value"}},
			})
			return
		case BuiltinClear, BuiltinCopy, BuiltinDelete, BuiltinPop, BuiltinSwap, BuiltinWrite,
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
	case call.Kind == CallBuiltin && call.Builtin != BuiltinCopy && call.Builtin != BuiltinDelete && call.Builtin != BuiltinPop:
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
	if p := c.carried(x.typ); T.IsParam(p) {
		c.ignoredParam(n.A, x, p, keyword)
		return
	}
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
		d.Fixes = append(d.Fixes, diag.Fix{Span: c.span(n.A), Replacement: "func() { " + blanks + " = " + c.tree.Text(n.A) + " }()", Text: "to discard the error on purpose, defer a function literal that says so"})
		d.Help = append(d.Help, "to handle the error, defer a function literal that does: `defer func() { "+text+" or { ... } }()`")
	}
	c.report(d)
}

// recoveries finds the functions that can stop a panic, once every body is checked: those
// with a `defer` statement that names a function which calls `recover`. Such a function
// returns after a panic, with what its named results hold, so it has to name them.
//
// What a function value or an interface value calls is not known where the statement
// stands. A function that runs that way gets nothing from `recover`.
func (c *checker) recoveries() {
	for fi := range c.info.Funcs {
		f := c.info.Funcs[fi]
		if f.Of != 0 {
			// An instance has the body of its template, and is given what was found
			// about it when the instances are settled.
			continue
		}
		for i, node := range f.Defers {
			if f.DeferTo[i] < 0 {
				continue
			}
			// What the body of an instance does is known from its template.
			by := c.info.Funcs[f.DeferTo[i]]
			if by.Of != 0 {
				by = c.info.Funcs[by.Of-1]
			}
			if by.Recovers == 0 {
				continue
			}
			f.Recovery = node
			c.info.Funcs[fi] = f
			c.enterFile(f.File)
			c.resultsNamed(f, node, by)
			break
		}
	}
	c.enterFile(c.firstFile(c.goal))
}

// resultsNamed reports a function that can stop a panic and has results without names. node
// is the `defer` statement, and by the function that it names.
func (c *checker) resultsNamed(f Func, node int32, by Func) {
	if len(f.Results) == 0 || c.info.Objects[f.Results[0]].Name != "" {
		return
	}
	n := c.tree.Node(node)
	sig := c.tree.Node(c.tree.Node(f.Decl).B)
	count := c.tree.ListLen(sig.B)
	first, last := c.span(c.tree.ListAt(sig.B, 0)), c.span(c.tree.ListAt(sig.B, count-1))
	results := source.Span{Start: first.Start, End: last.End}
	what, has, label := "its result", "has no name", "this result has no name"
	if count > 1 {
		what, has, label = "its results", "have no names", "these results have no names"
	}
	name := f.shown()
	d := diag.Diagnostic{
		Code:    diag.RecoverUnnamed,
		Message: name + " can recover from a panic, and " + what + " " + has,
		Primary: diag.Label{Span: c.span(n.A), Text: "this deferred call can stop a panic, and " + name + " then returns"},
		Related: []diag.Label{
			{Span: c.span(by.Recovers), Text: "`recover` is called here"},
			{Span: results, Text: label},
		},
		Notes: []string{"a panic ends the function before any `return` is done, so after a recovery the function returns what its named results hold"},
	}
	if c.info.Source(f) != 0 {
		// A result that borrows has no name, and nothing stands for a place that was
		// not found.
		from := c.lentOf(f)
		d.Message = name + " can recover from a panic, and has nothing to return then: its result borrows from " + from
		d.Related[1].Text = "this is lent from " + from
		d.Notes = []string{"a panic ends the function before any `return` is done, and a result that borrows from " + from + " has no name which could hold one: after a recovery there would be nothing to return"}
		d.Help = []string{"recover in a function around this one: one that calls " + name + ", uses what it lends, and returns values of its own"}
		c.report(d)
		return
	}
	// The names that the fix gives are new to the function.
	text := c.tree.Text(f.Decl)
	fresh := func(want string) string {
		for strings.Contains(text, want) {
			want += "_"
		}
		return want
	}
	named := ""
	for i := 0; i < count; i++ {
		if i > 0 {
			named += ", "
		}
		to := fresh("out")
		if count > 1 {
			to = fresh("out" + strconv.Itoa(i+1))
		}
		named += to + " " + c.tree.Text(c.tree.ListAt(sig.B, i))
	}
	// One result may stand in parentheses already.
	wrapped := named
	if count == 1 && !strings.HasSuffix(strings.TrimRight(c.tree.File.Text[:results.Start], " \t\n"), "(") {
		wrapped = "(" + named + ")"
	}
	if f.Through != 0 {
		// The one result is a result type under another name.
		d.Fixes = []diag.Fix{{Span: results, Replacement: wrapped, Text: "name the whole result: the deferred function can then give it an error"}}
	} else if sig.C != 0 {
		whole := source.Span{Start: results.Start, End: c.span(sig.C).End}
		if count > 1 {
			whole.Start-- // the parenthesis
		}
		d.Help = []string{
			"name the values, `(" + named + ") ! " + c.tree.Text(sig.C) + "`: after a recovery the function succeeds with what they hold",
		}
		if count == 1 {
			d.Help = append(d.Help, "or name the whole result, `("+named+" ! "+c.tree.Text(sig.C)+")`: a deferred function literal can then give it an error, as in `"+fresh("out")+" = err`, and `or return` in the function becomes `or err { return err }`")
		}
	} else if count > 1 {
		d.Fixes = []diag.Fix{{Span: results, Replacement: named, Text: "name the results"}}
	} else {
		d.Fixes = []diag.Fix{{Span: results, Replacement: wrapped, Text: "name the result"}}
	}
	c.report(d)
}
