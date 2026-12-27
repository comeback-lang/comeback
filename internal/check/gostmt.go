package check

import (
	"github.com/comeback-lang/comeback/internal/constant"
	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

// This file holds `go`.
//
// A `go` statement starts a goroutine, which makes one call. The function that is called, the
// value a method is called on, and the arguments are computed where the statement stands and
// given to the goroutine: a value of a copied type is copied, any other is moved. The
// goroutine owns them. It lends them to the call as the parameters ask, and frees them when
// the call returns. So the call itself is checked like any other, and beside that each of its
// parts is checked as a value that is given away.
//
// Two kinds of place are not moved. A package variable is there for as long as the program
// runs, so the goroutine names it. What lies behind a shared value is reached through one more
// owner of that value, which the goroutine is given. What lies behind a raw pointer is reached
// through a copy of the pointer, on the word of whoever wrote the `unsafe` block.

// going is the call of a `go` statement while it is checked.
type going struct {
	call    int32       // the NodeCall, or 0
	callee  int32       // what it calls, without parentheses and without a list of type arguments
	keyword source.Span // the word `go`
	parts   []int32     // what is computed where the statement stands: see Info.Goes
	// recv is, for the call of a method, the value that it is called on, and sel what the
	// selector found.
	recv operand
	sel  types.Selection
}

// starts reports whether a call is the one of the `go` statement that is being checked.
func (c *checker) starts(call int32) bool {
	return c.going.call != 0 && c.going.call == c.strip(call)
}

// selectsFor reports whether a selector is what that call calls.
func (c *checker) selectsFor(selector int32) bool {
	return c.going.call != 0 && c.going.callee == selector
}

// givenToGoroutine reports whether a node is an argument of that call, the value that it calls
// a method on, or what one of these unwraps.
func (c *checker) givenToGoroutine(node int32) bool {
	if c.going.call == 0 {
		return false
	}
	is := func(part int32) bool {
		part = c.strip(part)
		n := c.tree.Node(part)
		return part == node || n.Kind == syntax.NodeOr && c.strip(n.A) == node
	}
	if n := c.tree.Node(c.going.callee); n.Kind == syntax.NodeSelector && is(n.A) {
		return true
	}
	args := c.tree.Node(c.going.call).B
	for i := 0; i < c.tree.ListLen(args); i++ {
		if is(c.tree.ListAt(args, i)) {
			return true
		}
	}
	return false
}

// goStmt checks `go f(...)`. The parser has made sure that it holds a call.
func (c *checker) goStmt(node int32) {
	n := c.tree.Node(node)
	keyword := source.Span{Start: n.Span.Start, End: n.Span.Start + len("go")}
	inner := c.strip(n.A)
	if c.on.WASI {
		c.cannotStart(keyword, "this starts a goroutine", "make the call without `go`")
	}
	outer := c.going
	c.going = going{call: inner, callee: c.strip(c.tree.Node(inner).A), keyword: keyword, parts: []int32{}}
	if n := c.tree.Node(c.going.callee); n.Kind == syntax.NodeIndex || n.Kind == syntax.NodeInstance {
		if of := c.strip(n.A); c.tree.Node(of).Kind == syntax.NodeSelector {
			c.going.callee = of // `x.M[T](...)`, or an element of a field, which selects no method
		}
	}
	// One goroutine calls the literal, once.
	c.onceArg = c.literalCalled(inner)
	told := len(c.diags)
	x := c.expr(n.A)
	c.onceArg = 0
	parts := c.going.parts
	c.going = outer
	call := c.info.Calls[inner]
	if x.mode != modeInvalid && call.Kind == CallBuiltin && len(c.diags) == told {
		if !c.builtinStarted(node, inner, call.Builtin, keyword) {
			return
		}
		n := c.tree.Node(inner)
		for i := 0; i < c.tree.ListLen(n.B); i++ {
			if arg := c.strip(c.tree.ListAt(n.B, i)); c.info.ValueOf[arg].Kind == constant.Unknown {
				parts = append(parts, arg)
			}
		}
	}
	c.info.Goes[node] = parts
	switch {
	case x.mode == modeInvalid || x.mode == modeNoValue:
	case call.Kind == CallConversion || call.Kind == CallToEnum:
		c.nothingStarted(node, keyword, "`go` cannot start a conversion")
	case x.mode == modeValue && c.carried(x.typ) != types.Invalid:
		c.startedError(node, keyword, x)
	}
}

// cannotStart reports what starts a goroutine on a target that has none. instead says what can be
// written in its place.
func (c *checker) cannotStart(at source.Span, label string, instead string) {
	c.report(diag.Diagnostic{
		Code:    diag.NotImplemented,
		Message: "goroutines are not supported on " + c.on.Name + " yet",
		Primary: diag.Label{Span: at, Text: label},
		Notes:   []string{"each goroutine has a stack of its own, and a WebAssembly module has one stack, which this version of cb does not divide"},
		Help:    []string{"build the program for a system such as Linux or macOS, or " + instead},
	})
}

// nothingStarted reports a `go` statement whose call only computes a value.
func (c *checker) nothingStarted(node int32, keyword source.Span, message string) {
	c.report(diag.Diagnostic{
		Code:    diag.UnusedValue,
		Message: message,
		Primary: diag.Label{Span: c.span(c.tree.Node(node).A), Text: "this only computes a value, and nobody could see it"},
		Related: []diag.Label{{Span: keyword, Text: "`go` runs a call for what it does, while the function goes on"}},
		Fixes:   []diag.Fix{{Span: c.lineOf(node), Replacement: "", Text: "remove the statement"}},
	})
}

// builtinStarted checks a `go` statement that calls a builtin, and reports whether a goroutine
// can make the call: that of `print`, `println` or `panic`, with arguments that are copied.
func (c *checker) builtinStarted(node int32, call int32, b Builtin, keyword source.Span) bool {
	n := c.tree.Node(call)
	name := "the builtin `" + builtinNames[b] + "`"
	if b >= BuiltinAddr {
		name = "`" + c.text(n.A) + "`" // as the file names the package
	}
	switch b {
	case BuiltinPrint, BuiltinPrintln, BuiltinPanic:
		copied := true
		for i := 0; i < c.tree.ListLen(n.B); i++ {
			t := c.info.TypeOf[c.strip(c.tree.ListAt(n.B, i))]
			copied = copied && (t == types.Invalid || c.info.Types.IsCopy(t) && !c.info.Types.HoldsBorrow(t))
		}
		if copied {
			return true
		}
	case BuiltinClear, BuiltinClose, BuiltinCopy, BuiltinDelete, BuiltinPop, BuiltinSwap, BuiltinWrite,
		BuiltinAtomicStore, BuiltinAtomicSwap, BuiltinAtomicCompareAndSwap, BuiltinAtomicAdd, BuiltinAtomicAnd, BuiltinAtomicOr:
	default:
		c.nothingStarted(node, keyword, "`go` cannot start "+name)
		return false
	}
	c.notYet(c.span(n.A), "goroutines that start with "+name, []string{
		"start a function literal that makes the call: `go func() { " + c.text(call) + " }()`",
	})
	return false
}

// startedError reports a goroutine whose error nothing looks at. Nobody waits for the
// goroutine, so the error is handled or discarded in it.
func (c *checker) startedError(node int32, keyword source.Span, x operand) {
	T := &c.info.Types
	n := c.tree.Node(node)
	text := c.text(n.A)
	if p := c.carried(x.typ); T.IsParam(p) {
		c.ignoredParam(n.A, x, p, keyword)
		return
	}
	d := diag.Diagnostic{
		Code:    diag.IgnoredError,
		Message: "the error of `" + text + "` is ignored: a goroutine has nobody to return it to",
		Primary: diag.Label{Span: c.span(n.A), Text: "this call can fail with " + c.a(T.Err(c.carried(x.typ))) + ", and nothing looks at it"},
		Related: []diag.Label{{Span: keyword, Text: "the function goes on, and does not see what the call returns"}},
		Notes:   []string{"an error is handled, passed on to the caller, or discarded in writing; it is never dropped without a trace"},
	}
	if f, found := c.declared(c.info.Calls[c.strip(n.A)]); found && f.Decl != 0 {
		if sig := c.tree.Node(c.tree.Node(f.Decl).B); sig.C != 0 {
			d.Related = append(d.Related, diag.Label{Span: c.span(sig.C), Text: "`" + f.Name + "` is declared with this error type"})
		}
	}
	blanks := "_"
	if T.Kind(x.typ) == types.KindTuple {
		for i := 1; i < T.Count(x.typ); i++ {
			blanks += ", _"
		}
	}
	d.Help = []string{"to handle the error, start a function literal that does: `go func() { " + text + " or { ... } }()`"}
	d.Fixes = []diag.Fix{{Span: c.span(n.A), Replacement: "func() { " + blanks + " = " + c.tree.Text(n.A) + " }()", Text: "to discard the error on purpose, start a function literal that says so"}}
	c.report(d)
}

// toGoroutine is what consume is told where a part of the call goes to the goroutine, and
// goneOn what the word `go` is marked with where that cannot be.
const (
	toGoroutine = "given to a goroutine"
	goneOn      = "the goroutine may run on when this function has returned"
)

// startedWrites reports a literal that a goroutine runs and that writes a package variable.
func (c *checker) startedWrites(f Func, why diag.Label) {
	name := "`" + c.asWritten(f.globalWritten) + "`"
	c.report(diag.Diagnostic{
		Code:    diag.ReadOnly,
		Message: "a goroutine cannot write the package variable " + name,
		Primary: diag.Label{Span: c.span(f.writesGlobal), Text: "the goroutine runs once the program is initialized"},
		Related: []diag.Label{why},
		Notes:   []string{"package variables are written only while the program is initialized: by their own values and by `init`. From then on every goroutine reads them, and none has to wait for another"},
		Help:    []string{"compute the value without `go`, while the program is initialized"},
	})
}

// functionStarted gives the goroutine the function value that it calls, written at node.
func (c *checker) functionStarted(node int32, f operand) bool {
	return c.partStarted(node, f)
}

// argumentStarted gives the goroutine an argument of the call, for the parameter p of the
// function name.
func (c *checker) argumentStarted(x operand, p Object, name string) bool {
	if x.mode == modeInvalid {
		return false
	}
	if p.Mode != types.ModeInout && !x.amp {
		return c.partStarted(x.node, x)
	}
	if p.Mode != types.ModeInout || !x.amp && (x.mode != modeVar || x.typ != p.Type) {
		return true // `&` for a parameter that takes none, or a value where a variable goes: any call is refused for it
	}
	if x.root != 0 && c.info.Objects[x.root].Func == -1 {
		if !c.starting() {
			return true // as is a write to a package variable
		}
		x.node = c.placeOf(x.node)
		c.writtenByGoroutine(x, name, "its argument")
		return false
	}
	c.lentToGoroutine(x, p, name)
	return false
}

// receiverStarted gives the goroutine the value that a method is called on, whatever the mode
// of the receiver is.
func (c *checker) receiverStarted(call int32) bool {
	x, sel := c.going.recv, c.going.sel
	at := c.going.callee
	if c.tree.Node(at).Kind != syntax.NodeSelector || x.mode == modeInvalid {
		return true
	}
	on := c.tree.Node(at).A
	mode := sel.Method.Mode
	if sel.Kind == types.InterfaceSel {
		mode = sel.Asked.Mode
	}
	x.node = on
	T := &c.info.Types
	if mode != types.ModeInout {
		if at := c.strip(on); c.rawReceiver(x) && T.IsCopy(T.Elem(T.Underlying(c.info.TypeOf[at]))) {
			c.info.GoesRead[at] = true // as `(*p).Show()` does
		}
		return c.partStarted(on, x)
	}
	if c.rawReceiver(x) {
		c.going.parts = append(c.going.parts, c.strip(on)) // `p.M()`, which is `(*p).M()`
		return true
	}
	if c.behindRaw(on) != 0 {
		// The method changes what the pointer leads to, also where that is copied.
		if parts, there := c.staysThere(on); there {
			c.going.parts = append(c.going.parts, parts...)
			return true
		}
	}
	name := c.tree.Name(c.tree.Node(at).B)
	t := c.info.TypeOf[c.strip(on)] // a pointer that owns the value goes with it
	switch {
	case x.root != 0 && c.info.Objects[x.root].Func == -1:
		c.writtenByGoroutine(x, name, "what it is called on")
		return false
	case t != types.Invalid && T.IsCopy(t) && !T.HoldsBorrow(t) && (x.mode == modeVar || x.place) && !c.ofResult(on):
		c.copyStarted(x, sel, name)
		return false
	}
	return c.partStarted(on, x)
}

// ofResult reports whether an expression names a part of what a call returns, as `f()[1]` does.
// Nobody else has that.
func (c *checker) ofResult(node int32) bool {
	T := &c.info.Types
	for at := c.strip(node); ; at = c.strip(c.tree.Node(at).A) {
		n := c.tree.Node(at)
		t := c.info.TypeOf[at]
		switch {
		case t == types.Invalid || c.lentAt(at) != 0 || T.HoldsBorrow(t):
			return false
		case n.Kind == syntax.NodeCall:
			return true
		case n.Kind == syntax.NodeSelector && c.info.Sel[at] != 0:
		case n.Kind == syntax.NodeUnary && n.Op == syntax.Mul, n.Kind == syntax.NodeIndex, n.Kind == syntax.NodeSlice:
		default:
			return false
		}
	}
}

// partStarted gives the goroutine one part of its call, written at node: it notes what is
// computed where the `go` statement stands, and reports a part that cannot be given away.
func (c *checker) partStarted(node int32, x operand) bool {
	T := &c.info.Types
	at := c.strip(node)
	switch x.mode {
	case modeVar, modeValue, modeMapEntry:
	default:
		return x.mode != modeInvalid // a constant, a function by its name, `none`
	}
	t := c.info.TypeOf[at]
	if t == types.Invalid {
		t = x.typ
	}
	if T.HoldsBorrow(t) {
		c.viewToGoroutine(at, t)
		return false
	}
	if x.mode != modeMapEntry && !T.IsUntyped(t) && !T.IsCopy(t) {
		if parts, there := c.staysThere(at); there {
			c.going.parts = append(c.going.parts, parts...)
			return true
		}
		told := len(c.diags)
		if c.noWindow(x, toGoroutine); len(c.diags) == told && !c.lentToBeCalled(x, "a goroutine") {
			y := x
			y.typ = t // where a method is called on a pointer, what is moved is the pointer
			c.given(y, &y, toGoroutine)
		}
		if len(c.diags) > told {
			c.whyGiven(told)
			return false
		}
	}
	c.going.parts = append(c.going.parts, at)
	return true
}

// whyGiven adds, to a message on a part of the call that cannot be given away, why `go` asks
// for that where the call alone would not.
func (c *checker) whyGiven(told int) {
	d := &c.diags[told]
	d.Related = append(d.Related, diag.Label{Span: c.going.keyword, Text: goneOn})
	d.Notes = append(d.Notes, diag.GoGives)
}

// staysThere reports whether an expression names a place that is there for as long as the
// goroutine needs it, and is therefore not moved: a part of a package variable, or a part of
// what a shared value or a raw pointer leads to.
//
// # Returns
//
// What is computed where the `go` statement stands, for the goroutine to find the place when
// it starts: the shared value or the pointer, and every index and bound that is no constant,
// in the order they are written.
func (c *checker) staysThere(node int32) ([]int32, bool) {
	T := &c.info.Types
	back := []int32{} // the last one first
	index := func(at int32) {
		if at != 0 && c.info.ValueOf[at].Kind == constant.Unknown {
			back = append(back, c.strip(at))
		}
	}
	forth := func() []int32 {
		out := []int32{}
		for i := len(back) - 1; i >= 0; i-- {
			out = append(out, back[i])
		}
		return out
	}
	for at := c.strip(node); ; {
		n := c.tree.Node(at)
		if t := c.info.TypeOf[at]; t != types.Invalid && at != c.strip(node) && (T.IsShared(t) || T.Under(t) == types.KindRaw) {
			back = append(back, at)
			return forth(), true
		}
		switch {
		case n.Kind == syntax.NodeIdent:
			o := c.info.Objects[c.info.Ref[at]]
			return forth(), c.info.Ref[at] != 0 && o.Kind == ObjVar && o.Func == -1
		case n.Kind == syntax.NodeSelector && c.info.Sel[at] != 0 && c.lentAt(at) == 0:
		case n.Kind == syntax.NodeUnary && n.Op == syntax.Mul:
		case n.Kind == syntax.NodeIndex && c.info.TypeOf[n.A] != types.Invalid && T.Under(c.info.TypeOf[n.A]) != types.KindMap:
			index(n.B)
		case n.Kind == syntax.NodeSlice:
			index(n.C)
			index(n.B)
		case c.rawWindow(at):
			// What `unsafe.Slice(p, n)` refers to is there on the same word.
			for i := c.tree.ListLen(n.B) - 1; i >= 0; i-- {
				index(c.tree.ListAt(n.B, i))
			}
			return forth(), true
		default:
			return []int32{}, false
		}
		at = c.strip(n.A)
	}
}

// lentToGoroutine reports an argument that the call may write: `go fill(&buf)`.
func (c *checker) lentToGoroutine(x operand, p Object, name string) {
	T := &c.info.Types
	arg := c.span(x.node)
	x.node = c.placeOf(x.node)
	if T.HoldsBorrow(x.typ) {
		c.viewToGoroutine(x.node, x.typ) // no variable that the goroutine owns can hold one
		return
	}
	text := c.text(x.node)
	// with writes the call as a function literal makes it, with a variable in the place of
	// this one.
	with := func(variable string) string {
		call := c.span(c.going.call)
		before := c.tree.File.Slice(source.Span{Start: call.Start, End: arg.Start})
		return "`go func() { " + shortened(before+"&"+variable+c.tree.File.Slice(source.Span{Start: arg.End, End: call.End})) + " }()`"
	}
	d := diag.Diagnostic{
		Code:    diag.GoLends,
		Message: "`go` cannot lend `" + text + "` to a goroutine",
		Primary: diag.Label{Span: arg, Text: "the call would write what this function still has"},
		Related: []diag.Label{{Span: c.going.keyword, Text: "the function goes on while the goroutine runs, and may return before it"}},
		Notes:   []string{"an `inout` parameter borrows a variable of the caller for as long as the call runs, and nothing else uses the variable meanwhile. Nobody waits for a goroutine, so it owns what it writes"},
		Help:    []string{},
	}
	if p.Ident != 0 {
		d.Related = append(d.Related, diag.Label{Span: c.span(p.Ident), Text: "`" + p.Name + "` of `" + name + "` is `inout`"})
	}
	mine := c.freeName("mine", "own", "its", "copied")
	// A variable that another function lent to this one.
	o := c.info.Objects[x.root]
	lent := x.root != 0 && (o.Borrow || o.Param && o.Mode != types.ModeSink)
	switch raw := c.behindRaw(x.node); {
	case raw != 0:
		d.Help = append(d.Help, "to write what `"+c.text(raw)+"` points at, start a function literal that makes the call: "+with(text)+". The goroutine then has a copy of the pointer")
	case T.IsCopy(x.typ):
		d.Help = append(d.Help, "to give the goroutine a copy that it may change, make one before the `go` statement, `"+mine+" := "+text+"`, and start a function literal that uses it: "+with(mine)+". This function does not see what becomes of it")
	case c.givesAway(x):
		d.Help = append(d.Help, "to give the goroutine `"+text+"`, start a function literal that uses it: "+with(text)+". The literal takes `"+text+"` over")
	default:
		if c.cloneable(x.typ) {
			d.Help = append(d.Help, "to give the goroutine a copy, make one before the `go` statement, `"+mine+" := clone("+text+")`, and start a function literal that uses it: "+with(mine))
		}
		if lent && o.Param && c.tree.Node(c.bare(x.node)).Kind == syntax.NodeIdent {
			d.Help = append(d.Help, c.modeHelp(x.root, types.ModeSink)+". Then start a function literal that uses `"+text+"`: "+with(text))
		}
	}
	if len(d.Help) == 0 {
		d.Help = append(d.Help, "make the call without `go`: `"+text+"` is free again when it returns")
	}
	c.report(d)
}

// viewToGoroutine reports a part of the call that borrows, or may hold what borrows.
func (c *checker) viewToGoroutine(node int32, t types.Type) {
	T := &c.info.Types
	view := c.viewIn(t)
	text := "`" + c.text(node) + "`"
	d := diag.Diagnostic{
		Code:    diag.GoLends,
		Message: text + " cannot be given to a goroutine: it is " + c.a(t) + ", which borrows",
		Primary: diag.Label{Span: c.span(node), Text: "this refers to values that live elsewhere"},
		Related: []diag.Label{{Span: c.going.keyword, Text: "the goroutine may run on when they are gone"}},
		Notes:   []string{"a view must not outlive what it borrows from, and nobody waits for a goroutine: it owns what it uses, or shares it"},
		Help:    []string{"start a function literal that takes over what the view borrows from, and make the view in it: `go func() { ... }()`"},
	}
	if view != t {
		d.Message = text + " cannot be given to a goroutine: it is " + c.a(t) + ", which may hold " + c.a(view)
	}
	d.Related = append(d.Related, c.viewDeclared(view)...)
	if owned, ok := c.ownedForm(view); ok && view == t && c.tree.Node(node).Kind == syntax.NodePart {
		// One of the values of a call: they are named first.
		n := c.tree.Node(node)
		name := c.nameFor(int(n.B), T.Count(c.info.TypeOf[c.strip(n.A)]))
		d.Help = append(d.Help, "or store the results of `"+c.text(node)+"` in variables first, and give the goroutine a value that owns its data: `"+name+".Own()` is "+c.a(owned))
	} else if ok && view == t {
		d.Help = append(d.Help, "or give the goroutine a value that owns its data: `"+c.text(node)+".Own()` is "+c.a(owned))
	}
	c.report(d)
}

// copyStarted reports a goroutine that would change a copy of a value: `go c.count()`.
func (c *checker) copyStarted(x operand, sel types.Selection, name string) {
	text := c.text(x.node)
	mine := c.freeName("mine", "own", "its", "copied")
	call := c.span(c.going.call)
	args := shortened(c.tree.File.Slice(source.Span{Start: c.span(c.going.callee).End, End: call.End}))
	d := diag.Diagnostic{
		Code:    diag.CopyHeldApart,
		Message: "`" + name + "` changes what it is called on, and a goroutine would change a copy of `" + text + "`",
		Primary: diag.Label{Span: c.span(x.node), Text: c.a(x.typ) + " is copied, so the goroutine gets one of its own"},
		Related: []diag.Label{},
		Notes:   []string{"two goroutines never share a variable, so what this one changes in its copy is seen by nobody. In Go both would use `" + text + "` at once"},
		Help:    []string{"to give the goroutine a copy that it may change, make one before the `go` statement, `" + mine + " := " + text + "`, and start a function literal that uses it: `go func() { " + mine + "." + name + args + " }()`. This function does not see what becomes of it"},
	}
	if decl := c.info.Funcs[sel.Method.Func].Decl; sel.Kind == types.MethodSel && decl != 0 {
		d.Related = append(d.Related, diag.Label{Span: c.span(c.tree.Node(c.tree.Node(decl).D).B), Text: "`" + name + "` takes its receiver by `inout`"})
	}
	c.report(d)
}

// writtenByGoroutine reports a goroutine, started while the program is initialized, that would
// write a package variable. changes says what the function name changes.
func (c *checker) writtenByGoroutine(x operand, name string, changes string) {
	o := c.info.Objects[x.root]
	c.report(diag.Diagnostic{
		Code:    diag.ReadOnly,
		Message: "`" + name + "` changes " + changes + ", and a goroutine cannot write the package variable `" + c.asWritten(x.root) + "`",
		Primary: diag.Label{Span: c.span(x.node), Text: "the goroutine runs once the program is initialized"},
		Related: []diag.Label{{Span: c.span(o.Ident), Text: "`" + o.Name + "` is a package variable"}, {Span: c.going.keyword, Text: "started here"}},
		Notes:   []string{"package variables are written only while the program is initialized: by their own values and by `init`. From then on every goroutine reads them, and none has to wait for another"},
		Help:    []string{"call `" + name + "` without `go`: `init` may write the variable"},
	})
}
