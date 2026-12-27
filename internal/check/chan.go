package check

import (
	"strconv"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

// This file holds channels: their types, `ch <- v`, `<-ch`, `close`, and `select`.
//
// A channel is a handle that is copied and counted. What is sent goes from one owner to the
// next: a value of a copied type is copied, any other is moved, so two goroutines never reach
// one value through a channel. A receive yields an optional, which is none once the channel is
// closed and nothing is left in it: Go's second result says the same.
//
// The operation of a case of a `select` is a statement like any other, but for three things.
// Its channel may be absent, and the case is then never taken. A send gives its value away only
// where its case is taken, so nothing is taken out of a place to be sent: it would be lost with
// every other case. And the value of a send may be absent too, which leaves the case out as
// well.

// What is done with a channel.
const (
	chanReceives = iota
	chanSends
	chanCloses
	chanRanges
)

// offer is the value of a send in a case of a `select`, while it is checked.
type offer struct {
	value int32 // the value, without parentheses around it, or 0
	in    int32 // the function that the `select` is in
	// lost is the first place that was given away while the value was computed: what it held
	// is no longer there where another case is taken.
	lost operand
}

// oneWayOnly says how the three types of channels go together.
const oneWayOnly = "a `chan T` sends and receives. It is given for a `chan<- T`, which only sends, and for a `<-chan T`, which only receives, and never the other way round: a function that takes one of these two promises to do no more than that"

// oneWay reports whether a channel is found where one for the same values is asked for that does
// what its own type leaves out.
func (c *checker) oneWay(found types.Type, target types.Type) bool {
	T := &c.info.Types
	if !T.IsChan(found) || !T.IsChan(target) || T.Elem(T.Underlying(found)) != T.Elem(T.Underlying(target)) {
		return false
	}
	return T.ChanDir(found) != types.ChanBoth && T.ChanDir(found) != T.ChanDir(target)
}

// chanType returns the type `chan T`, `chan<- T` or `<-chan T` that is written at a node.
func (c *checker) chanType(node int32) types.Type {
	n := c.tree.Node(node)
	c.indirect++
	elem := c.typeExpr(n.A)
	c.indirect--
	if elem == types.Invalid {
		return types.Invalid
	}
	dir := types.ChanBoth
	switch {
	case n.Flag&syntax.FlagSends != 0:
		dir = types.ChanSends
	case n.Flag&syntax.FlagReceives != 0:
		dir = types.ChanReceives
	}
	return c.info.Types.Chan(elem, dir)
}

// carries returns what the channel x, written at node, carries, and reports an operand that is
// no channel, or none that can do what the program asks of it. waits is set for the operation
// of a case, whose channel may be absent.
func (c *checker) carries(node int32, x *operand, asked int, waits bool) (types.Type, bool) {
	T := &c.info.Types
	c.single(x)
	if x.mode == modeInvalid {
		return types.Invalid, false
	}
	t, text := x.typ, c.text(node)
	if waits && T.Under(t) == types.KindOptional && T.IsChan(T.Elem(T.Underlying(t))) {
		t = T.Elem(T.Underlying(t))
	}
	switch {
	case T.IsChan(t):
	case c.wraps(t) && c.inside(t) != types.Invalid && T.IsChan(c.inside(t)):
		what := "`<-` receives from a channel"
		switch asked {
		case chanSends:
			what = "`<-` sends on a channel"
		case chanCloses:
			what = "`close` closes a channel"
		}
		c.mayBeAbsent(*x, what+", and `"+text+"` "+c.lost(t), asked != chanCloses)
		return types.Invalid, false
	default:
		c.noChannel(node, *x, asked)
		return types.Invalid, false
	}
	receiving := asked == chanReceives || asked == chanRanges
	if dir := T.ChanDir(t); dir == types.ChanSends && receiving || dir == types.ChanReceives && !receiving {
		c.otherWay(node, *x, t, asked)
		return types.Invalid, false
	}
	return T.Elem(T.Underlying(t)), true
}

// noChannel reports an operand that is used as a channel and is none.
func (c *checker) noChannel(node int32, x operand, asked int) {
	T := &c.info.Types
	text := c.text(node)
	d := diag.Diagnostic{
		Code:    diag.InvalidOperation,
		Message: "`<-` receives from a channel, and `" + text + "` is " + c.describe(x),
		Primary: diag.Label{Span: c.span(node), Text: "not a channel"},
	}
	op := "a receive"
	switch asked {
	case chanSends:
		d.Message = "`<-` sends on a channel, and `" + text + "` is " + c.describe(x)
		op = "a send"
	case chanCloses:
		d.Message = "`close` closes a channel, and `" + text + "` is " + c.describe(x)
		op = "`close`"
	}
	if !c.starWanted(&d, node, x.typ, false, func(elem types.Type) bool { return T.IsChan(elem) }) {
		c.shapeless(&d, c.leading(x.typ), op, "~chan int", "")
	}
	c.report(d)
}

// otherWay reports a channel that is used in the direction which its type leaves out.
func (c *checker) otherWay(node int32, x operand, t types.Type, asked int) {
	T := &c.info.Types
	text, elem := "`"+c.text(node)+"`", T.Elem(T.Underlying(t))
	d := diag.Diagnostic{
		Code:    diag.ChannelDirection,
		Message: text + " is a channel to send on, and nothing is received from it",
		Primary: diag.Label{Span: c.span(node), Text: "this is " + c.a(t)},
		Notes:   []string{oneWayOnly},
	}
	wanted := types.ChanReceives
	switch asked {
	case chanSends:
		d.Message = text + " is a channel to receive from, and nothing is sent on it"
		wanted = types.ChanSends
	case chanCloses:
		d.Message = text + " is a channel to receive from, and it is closed by one who sends on it"
		wanted = types.ChanSends
	}
	inner := c.strip(node)
	if obj := c.info.Ref[inner]; c.tree.Node(inner).Kind == syntax.NodeIdent && obj != 0 && c.info.Objects[obj].Ident != 0 {
		o := c.info.Objects[obj]
		d.Related = []diag.Label{{Span: c.span(o.Ident), Text: "`" + o.Name + "` is declared here"}}
		if o.Param && T.Kind(t) == types.KindChan {
			d.Help = []string{"to do it here, declare the parameter `" + c.typeName(T.Chan(elem, wanted)) + "`, or `" + c.typeName(T.Chan(elem, types.ChanBoth)) + "` to do both"}
		}
	}
	c.report(d)
}

// receive checks `<-ch`, which yields an optional of what the channel carries.
func (c *checker) receive(node int32) operand {
	n := c.tree.Node(node)
	waits := c.comm == node
	if waits {
		c.comm = 0
	}
	x := c.expr(n.A)
	elem, ok := c.carries(n.A, &x, chanReceives, waits)
	if !ok {
		return invalid()
	}
	return operand{mode: modeValue, typ: c.info.Types.Optional(elem)}
}

// sendStmt checks `ch <- v`. waits is set for the operation of a case of a `select`.
func (c *checker) sendStmt(node int32, waits bool) {
	T := &c.info.Types
	n := c.tree.Node(node)
	x := c.expr(n.A)
	elem, ok := c.carries(n.A, &x, chanSends, waits)
	if !ok {
		y := c.argument(n.B)
		c.unplaced(&y)
		return
	}
	context := "what `" + c.text(n.A) + "` carries"
	c.expects(n.B, elem, context)
	outer := c.sending
	if waits {
		c.sending = offer{value: c.strip(n.B), in: c.fn}
	}
	y := c.argument(n.B)
	lost := c.sending.lost
	c.sending = outer
	if waits && y.mode != modeInvalid && y.mode != modeNone && y.typ != types.Invalid && T.Kind(y.typ) == types.KindOptional && T.Elem(y.typ) == elem {
		// The case is left out where there is no value, and leaves none where it is taken.
		c.sentOut(n.B, y)
		return
	}
	before := y
	c.assign(&y, elem, context, 0)
	c.noWindow(y, "sent")
	c.given(before, &y, "sent on `"+c.text(n.A)+"`")
	if waits && y.mode != modeInvalid {
		c.takenOut(n.B, lost)
	}
}

// sentOut checks the value of a send in a case that is an optional of what the channel carries:
// it is a variable, or a part of one, that `take` could empty.
func (c *checker) sentOut(node int32, x operand) {
	if x.mode != modeVar || c.isBorrow(node) {
		if at, _ := c.takesOut(node); at != 0 {
			c.takenOut(node, operand{})
			return
		}
		c.report(diag.Diagnostic{
			Code:    diag.SelectLoses,
			Message: "`" + c.text(node) + "` may be absent, and no variable holds it",
			Primary: diag.Label{Span: c.span(node), Text: "this is " + c.a(x.typ) + ", worked out before the choice"},
			Notes:   []string{"a case that sends an optional is left out where that holds nothing. Where the case is taken the value goes and leaves `none` behind, so a variable is sent, or a part of one"},
			Help:    []string{"hold it in a variable before the `select`: `next := " + c.text(node) + "`, then `case ... <- next:`"},
		})
		return
	}
	if c.sealed(x.root, x.node) {
		c.frozen(x.node, x.root, "the case that sends `"+c.text(node)+"` leaves `none` in it")
		return
	}
	c.wrote(x.root, x.node)
}

// takenOut reports the value of a send in a case that takes something out of its place on the
// way: it is worked out before the choice, and would be lost with every other case. lost is the
// first place that was given away in it, if there is one.
func (c *checker) takenOut(value int32, lost operand) {
	at, what := c.takesOut(value)
	if lost.mode != modeInvalid && lost.node != 0 && (at == 0 || c.span(lost.node).Start < c.span(at).Start) {
		at, what = lost.node, "`"+c.text(lost.node)+"`"
	}
	if at == 0 {
		return
	}
	d := diag.Diagnostic{
		Code:    diag.SelectLoses,
		Message: what + " would be lost where another case is taken",
		Primary: diag.Label{Span: c.span(at), Text: "worked out before the choice, whichever case it falls on"},
		Notes:   []string{"a variable that a case sends is given away only where that case is taken: with every other case it holds its value"},
		Help:    []string{"work it out before the `select`, and send the variable: `next := " + c.text(value) + "`, then `case ... <- next:`"},
	}
	if n := c.tree.Node(c.strip(value)); n.Kind == syntax.NodeOr {
		d.Help = []string{"take it out before the `select`, and send the variable, which may be absent: `next := " + c.text(n.A) + "`, then `case ... <- next:`. Where `next` is `none` the case is left out"}
	}
	c.report(d)
}

// takesOut returns the first part of an expression that takes something out of the place where
// it is, or receives it, and names that.
func (c *checker) takesOut(node int32) (int32, string) {
	n := c.tree.Node(node)
	switch n.Kind {
	case syntax.NodeFuncLit:
		return 0, ""
	case syntax.NodeUnary:
		if n.Op == syntax.Arrow {
			return node, "what `" + c.text(node) + "` receives"
		}
	case syntax.NodeCall:
		call := c.info.Calls[node]
		if call.Kind != CallBuiltin || c.tree.ListLen(n.B) == 0 {
			break
		}
		switch call.Builtin {
		case BuiltinPop, BuiltinTake, BuiltinDelete, BuiltinReplace:
			return node, "what `" + builtinNames[call.Builtin] + "` takes out of `" + c.text(c.placeOf(c.tree.ListAt(n.B, 0))) + "`"
		}
	}
	for _, child := range c.tree.Children(node) {
		if at, what := c.takesOut(child); at != 0 {
			return at, what
		}
	}
	return 0, ""
}

// closeCall checks `close(ch)`.
func (c *checker) closeCall(node int32) operand {
	if !c.builtinCount(node, 1, 1) {
		return invalid()
	}
	arg := c.tree.ListAt(c.tree.Node(node).B, 0)
	x := c.argument(arg)
	if _, ok := c.carries(arg, &x, chanCloses, false); !ok {
		return invalid()
	}
	return operand{mode: modeNoValue}
}

// noGoroutines reports what waits for other goroutines, on a target that runs one.
func (c *checker) noGoroutines(at source.Span, what string, label string) {
	c.report(diag.Diagnostic{
		Code:    diag.NotImplemented,
		Message: what + " are not supported on " + c.on.Name + " yet",
		Primary: diag.Label{Span: at, Text: label},
		Notes:   []string{"goroutines wait for each other on stacks of their own, and a WebAssembly module has one stack, which this version of cb does not divide"},
		Help:    []string{"build the program for a system such as Linux or macOS"},
	})
}

// Received returns the `<-ch` that the operation of a case waits for: it is the statement, or
// what is assigned, or what an `or` of either handles. It returns 0 for a send, and for a
// statement that is neither.
func Received(tree *syntax.Tree, operation int32) int32 {
	at := int32(0)
	switch n := tree.Node(operation); n.Kind {
	case syntax.NodeExprStmt:
		at = n.A
	case syntax.NodeAssign:
		if (n.Op == syntax.Define || n.Op == syntax.Assign) && tree.ListLen(n.B) == 1 {
			at = tree.ListAt(n.B, 0)
		}
	}
	for at != 0 {
		n := tree.Node(at)
		switch {
		case n.Kind == syntax.NodeParen || n.Kind == syntax.NodeOr:
			at = n.A
		case n.Kind == syntax.NodeUnary && n.Op == syntax.Arrow:
			return at
		default:
			return 0
		}
	}
	return 0
}

// selectStmt checks a `select`.
func (c *checker) selectStmt(node int32, label string) {
	n := c.tree.Node(node)
	if c.on.WASI {
		c.noGoroutines(source.Span{Start: n.Span.Start, End: n.Span.Start + len("select")}, "`select` statements", "this waits for other goroutines")
	}
	word := func(clause int32) source.Span {
		start := c.span(clause).Start
		return source.Span{Start: start, End: start + len("default")}
	}
	c.targets = append(c.targets, target{node: node, label: label, fn: c.fn})
	defaultAt := int32(0)
	for i := 0; i < c.tree.ListLen(n.A); i++ {
		clause := c.tree.ListAt(n.A, i)
		cn := c.tree.Node(clause)
		c.open()
		switch {
		case cn.Flag&syntax.FlagDefault != 0 && defaultAt != 0:
			c.report(diag.Diagnostic{
				Code:    diag.DuplicateCase,
				Message: "this `select` has two `default` clauses",
				Primary: diag.Label{Span: word(clause), Text: "a second `default`"},
				Related: []diag.Label{{Span: word(defaultAt), Text: "the first one is here"}},
			})
		case cn.Flag&syntax.FlagDefault != 0:
			defaultAt = clause
		case cn.A != 0:
			c.commCase(cn.A)
		}
		c.stmtList(cn.B)
		c.closeScope()
	}
	c.leaveTarget()
	if len(c.diags) == 0 && !c.on.WASI {
		c.notYet(source.Span{Start: n.Span.Start, End: n.Span.Start + len("select")}, "`select` statements", []string{
			"give each thing that is waited for a goroutine that sends what comes to one channel, and receive from that one",
		})
	}
}

// commCase checks the operation of one case of a `select`.
func (c *checker) commCase(operation int32) {
	last := len(c.targets) - 1
	c.targets[last].asks = operation
	outer := c.comm
	switch from := Received(&c.tree, operation); {
	case c.tree.Node(operation).Kind == syntax.NodeSend:
		c.qualify(operation)
		c.sendStmt(operation, true)
	case from == 0:
		c.noOperation(operation)
	default:
		c.comm = from
		c.header(operation)
	}
	c.comm = outer
	c.targets[last].asks = 0
}

// noOperation reports a case of a `select` that neither sends nor receives.
func (c *checker) noOperation(operation int32) {
	n := c.tree.Node(operation)
	d := diag.Diagnostic{
		Code:    diag.SelectCase,
		Message: "a case of a `select` sends or receives, and `" + c.text(operation) + "` does neither",
		Primary: diag.Label{Span: n.Span, Text: "nothing here is waited for"},
		Notes:   []string{"a `select` waits until one of its cases can send or receive, and runs that one"},
		Help:    []string{"a case is written `case ch <- v:`, `case <-ch:`, `case v := <-ch:` or `case v = <-ch:`"},
	}
	if at := c.receivesIn(operation); at != 0 {
		d.Message = "a case of a `select` receives and does nothing else, and `" + c.text(at) + "` is a part of `" + c.text(operation) + "`"
		d.Primary = diag.Label{Span: c.span(at), Text: "the receive that this case would wait for"}
		d.Help = []string{"name what comes, and use it in the case: `case v := " + c.text(at) + ":`"}
	}
	c.report(d)
	told, declared := len(c.diags), len(c.info.Objects)
	c.header(operation)
	for obj := declared; obj < len(c.info.Objects); obj++ {
		c.info.Objects[obj].Used = true
	}
	if len(c.diags) > told {
		// What is wrong with a statement that cannot stand there is of no use.
		kept := []diag.Diagnostic{}
		kept = append(kept, c.diags[:told]...)
		c.diags = kept
	}
}

// receives reports whether a node is a receive, `<-ch`.
func (c *checker) receives(node int32) bool {
	n := c.tree.Node(node)
	return n.Kind == syntax.NodeUnary && n.Op == syntax.Arrow
}

// receivesIn returns the first receive in what a statement computes, or 0.
func (c *checker) receivesIn(node int32) int32 {
	n := c.tree.Node(node)
	if n.Kind == syntax.NodeFuncLit || n.Kind == syntax.NodeBlock {
		return 0
	}
	if c.receives(node) {
		return node
	}
	for _, child := range c.tree.Children(node) {
		if at := c.receivesIn(child); at != 0 {
			return at
		}
	}
	return 0
}

// staysInside reports a `break` without a label in the operation of a case, the one of target
// i: it would leave the `select`, and a loop around that goes on.
func (c *checker) staysInside(node int32, i int) {
	n := c.tree.Node(node)
	operation := c.targets[i].asks
	from := Received(&c.tree, operation)
	closed := from != 0 && c.span(from).End <= n.Span.Start // in the `or` of the receive
	d := diag.Diagnostic{
		Code:    diag.SelectBreak,
		Message: "this `break` leaves the `select`, and nothing around it",
		Primary: diag.Label{Span: n.Span, Text: "taken before the choice, so that no case runs"},
		Notes:   []string{"as in Go, a `break` without a label leaves the innermost `for`, `switch` or `select`"},
	}
	if closed {
		d.Primary.Text = "taken where the channel is closed, and does what an empty case does"
		d.Help = []string{"to do nothing where the channel is closed, take the optional, `case v := " + c.text(from) + ":`, and ask in the case: `if x := v { ... }`"}
	}
	loop := i - 1
	for loop >= 0 && !c.targets[loop].loop {
		loop--
	}
	if loop < 0 {
		c.report(d)
		return
	}
	around := c.targets[loop]
	start := c.span(around.node).Start
	d.Message = "this `break` leaves the `select`, and the loop goes on"
	d.Related = []diag.Label{{Span: source.Span{Start: start, End: start + len("for")}, Text: "the loop around the `select`"}}
	if closed {
		d.Primary.Text = "taken in each round once the channel is closed: a closed channel is always ready"
	}
	if around.label != "" {
		for j := range c.labels {
			if c.labels[j].on == around.node {
				c.labels[j].used = true // by what is offered here
			}
		}
		d.Fixes = []diag.Fix{{Span: n.Span, Replacement: "break " + around.label, Text: "to leave the loop, name its label"}}
		d.Help = []string{}
	} else {
		d.Help = []string{"to leave the loop, give it a label, `loop: for { ... }`, and write `or { break loop }`"}
	}
	if closed {
		ch := c.tree.Node(from).A
		if t := c.info.TypeOf[c.strip(ch)]; t != types.Invalid && c.info.Types.IsChan(t) {
			d.Help = append(d.Help, "to go on without this case, hold the channel in an optional, `var in "+c.typeName(c.info.Types.Optional(t))+" = "+c.text(ch)+"`, wait for `<-in`, and write `or { in = none; continue }`: a case whose channel is absent is never taken")
		}
	}
	c.report(d)
}

// noSecondResult reports `v, ok := <-ch`: x is what the receive at value yields, and left the
// names that would take it.
func (c *checker) noSecondResult(x operand, names int32, value int32, left source.Span, what string) {
	nl := c.tree.ListLen(names)
	first := c.tree.Text(c.tree.ListAt(names, 0))
	if first == "_" {
		first = "v"
	}
	d := diag.Diagnostic{
		Code:    diag.AssignmentCount,
		Message: "comeback has no two value form of `" + c.text(value) + "`",
		Primary: diag.Label{Span: c.span(value), Text: "this yields one value of type `" + c.typeName(x.typ) + "`, which may be absent"},
		Related: []diag.Label{{Span: left, Text: plural(nl, what)}},
		Notes:   []string{"in Go the second value is false once the channel is closed and empty; in comeback the optional type `" + c.typeName(x.typ) + "` says so: it is `none` then"},
		Help:    []string{"`if " + first + " := " + c.text(value) + " { ... } else { ... }` runs the first block when a value came, and `" + c.text(value) + " or { ... }` gives a value to use when the channel is closed"},
	}
	if at := len(c.targets) - 1; at >= 0 && c.targets[at].asks != 0 {
		d.Help = []string{"take the optional in the case, and ask in it: `case " + first + " := " + c.text(value) + ":`, then `if x := " + first + " { ... } else { ... }`"}
	}
	c.report(d)
}

// rangesOver reports a loop over a channel that has more than one variable, and says whether it
// did.
func (c *checker) rangesOver(names int32, count int) bool {
	if count != 2 {
		return false // more than two are more than any loop has, which is said for all of them
	}
	c.report(diag.Diagnostic{
		Code:    diag.InvalidRange,
		Message: "a loop over a channel yields one value, and this loop has " + strconv.Itoa(count) + " variables",
		Primary: diag.Label{Span: c.span(c.tree.ListAt(names, 1)), Text: "there is nothing for this variable"},
		Notes:   []string{"`for v := range ch` receives until the channel is closed and empty; what comes has no index"},
	})
	return true
}
