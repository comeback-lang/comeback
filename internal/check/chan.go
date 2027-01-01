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

// reached is a place that a case of a `select` empties, and the variable that borrows it, or
// something that leads to it.
type reached struct {
	by   int32
	node int32
	at   int   // the place of the `select` among the statements that a `break` can leave
	fn   int32 // the function that it is written in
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
	if waits {
		c.leaving = c.around // what follows runs once this case is taken
	}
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
	if waits && y.mode == modeVar && T.Kind(y.typ) == types.KindOptional && !T.IsCopy(y.typ) && c.way(y, elem).state == wayNone && c.way(typed(T.Elem(y.typ)), elem).state == wayFound {
		if c.sealed(y.root, y.node) {
			c.frozen(y.node, y.root, "a case that sends `"+c.text(n.B)+"` leaves `none` in it")
			return
		}
		c.absentSent(n.A, n.B, y, elem)
		return
	}
	before := y
	c.assign(&y, elem, context, 0)
	c.noWindow(y, "sent")
	c.given(before, &y, "sent on `"+c.text(n.A)+"`")
	if waits && y.mode != modeInvalid && !c.takenOut(n.B, lost) {
		c.madeOf(n.A, n.B, before, elem)
	}
}

// writtenIn reports whether a node stands inside another one. What a variable holds may be
// followed to where it was made, which is written before.
func (c *checker) writtenIn(node int32, whole int32) bool {
	at, in := c.span(node), c.span(whole)
	return at.Start >= in.Start && at.End <= in.End
}

// A madeSend is a variable of a move type that a case sends as a value of another type. What is made of
// it is made before the choice, and unmade where another case is taken.
type madeSend struct {
	value int32 // what the case sends, as it is written
	root  int32 // its variable
	elem  types.Type
}

// madeOf looks at the value of a send in a case that is made into what the channel carries on the way.
func (c *checker) madeOf(ch int32, value int32, x operand, elem types.Type) {
	T := &c.info.Types
	if x.mode != modeVar && !x.place || c.info.Conv[x.node] == 0 || T.IsCopy(x.typ) {
		return
	}
	from, kept := x.typ, c.writtenPlace(value)
	renamed, steps := 0, 0
	for at := c.info.Conv[x.node]; at != 0; at = c.info.Convs[at].Next {
		step := c.info.Convs[at]
		if step.Kind == ConvInterface && (T.IsInterface(from) || T.IsUnion(from) || T.Under(from) == types.KindParam) {
			kept = false // what such a value holds is one of several types
		}
		if step.Kind == ConvFunc {
			renamed++
		}
		steps++
		from = step.To
	}
	if renamed == steps {
		return // the same function under another type, so nothing is made
	}
	if kept && renamed == 0 {
		c.madeSends = append(c.madeSends, madeSend{value: value, root: x.root, elem: elem})
		return
	}
	name, into, next := "`"+c.text(value)+"`", c.typeName(elem), c.spare("next", "made")
	why := "The `" + c.typeName(x.typ) + "` that it was cannot be found again in the `" + into + "` that is made of it"
	if !c.writtenPlace(value) {
		why = "A variable and a field of one get their value back there; " + name + " is neither"
	}
	c.report(diag.Diagnostic{
		Code:    diag.SelectLoses,
		Message: name + " would be lost where another case is taken",
		Primary: diag.Label{Span: c.span(value), Text: "made into " + c.a(elem) + " before the choice, whichever case it falls on"},
		Related: []diag.Label{{Span: c.span(ch), Text: "carries `" + into + "`, and " + name + " is " + c.a(x.typ)}},
		Notes:   []string{"a variable that a case sends is given away only where that case is taken, and with every other case it holds its value. " + why},
		Help:    []string{"make the `" + into + "` before the `select`, and send the variable that holds it: `var " + next + " " + into + " = " + c.text(value) + "`, then `case " + c.text(ch) + " <- " + next + ":`"},
	})
}

// writtenPlace reports whether an expression is a variable or a field of one, by its form.
func (c *checker) writtenPlace(node int32) bool {
	node = c.strip(node)
	switch n := c.tree.Node(node); n.Kind {
	case syntax.NodeIdent:
		return c.info.Ref[node] != 0 && c.info.Objects[c.info.Ref[node]].Kind == ObjVar
	case syntax.NodeSelector:
		return c.info.Sel[node] != 0 && c.info.Selections[c.info.Sel[node]].Kind == types.FieldSel && c.writtenPlace(n.A)
	}
	return false
}

// fieldsTo returns the fields that lead from a variable to a place, up to the first step that is no
// field, and whether there is none.
func (c *checker) fieldsTo(node int32) ([]int32, bool) {
	node = c.placeIn(node)
	switch n := c.tree.Node(node); n.Kind {
	case syntax.NodeIdent:
		return []int32{}, true
	case syntax.NodeSelector:
		path, all := c.fieldsTo(n.A)
		if !all || c.info.Sel[node] == 0 || c.info.Selections[c.info.Sel[node]].Kind != types.FieldSel {
			return path, false
		}
		for _, field := range c.info.Selections[c.info.Sel[node]].Path {
			path = append(path, int32(field))
		}
		return path, true
	case syntax.NodeIndex, syntax.NodeUnary:
		path, _ := c.fieldsTo(n.A)
		return path, false
	}
	return []int32{}, false
}

// partShared reports whether two places of one variable have a part in common: the way to one of them is
// the beginning of the way to the other.
func (c *checker) partShared(a int32, b int32) bool {
	one, _ := c.fieldsTo(a)
	other, _ := c.fieldsTo(b)
	for i := range min(len(one), len(other)) {
		if one[i] != other[i] {
			return false
		}
	}
	return true
}

// leavesPlace reports whether the case of a send needs what it sends in its place until the choice: a
// value that is copied is not, unless the case empties the optional that holds it. It does where the
// channel carries what the optional holds, and not where it carries such optionals.
func (c *checker) leavesPlace(send int32) bool {
	T := &c.info.Types
	op := c.tree.Node(send)
	t, ch := c.info.TypeOf[op.B], T.Underlying(c.info.TypeOf[op.A])
	if T.Kind(ch) == types.KindOptional {
		ch = T.Underlying(T.Elem(ch)) // the channel of a case may be absent
	}
	return !T.IsCopy(t) || T.Kind(t) == types.KindOptional && T.Kind(ch) == types.KindChan && T.Elem(ch) == T.Elem(t)
}

// madeTwice reports a variable that a case of the `select` node sends as a value of another type where
// a second case sends it too, or a part of it: only one of the two can have it before the choice.
func (c *checker) madeTwice(node int32, sends []madeSend) {
	n := c.tree.Node(node)
	for _, m := range sends {
		seen := false // whether the case of m was met: a pair is reported once
		for i := 0; i < c.tree.ListLen(n.A) && m.root != 0; i++ {
			op := c.tree.Node(c.tree.Node(c.tree.ListAt(n.A, i)).A)
			if op.Kind != syntax.NodeSend || op.B == m.value || c.rootOf(op.B) != m.root || !c.leavesPlace(c.tree.Node(c.tree.ListAt(n.A, i)).A) || !c.partShared(op.B, m.value) {
				seen = seen || op.Kind == syntax.NodeSend && op.B == m.value
				continue
			}
			other := types.Invalid // what the other case makes of it
			for _, o := range sends {
				if o.value == op.B {
					other = o.elem
				}
			}
			if other != types.Invalid && !seen {
				break
			}
			name, into, next := "`"+c.text(m.value)+"`", c.typeName(m.elem), c.spare("next", "made")
			help := "let one case alone send " + name
			if other == m.elem && c.text(op.B) == c.text(m.value) {
				help = "make the `" + into + "` before the `select`, and let both cases send the variable that holds it: `var " + next + " " + into + " = " + c.text(m.value) + "`"
			} else if c.cloneable(c.info.TypeOf[m.value]) {
				help += ", or give each a value of its own: `var " + next + " " + into + " = clone(" + c.text(m.value) + ")` before the `select`"
			}
			missing := "this case would find nothing in it"
			if mine, _ := c.fieldsTo(m.value); true {
				if theirs, _ := c.fieldsTo(op.B); len(theirs) < len(mine) {
					missing = "this case would send it without " + name
				}
			}
			c.report(diag.Diagnostic{
				Code:    diag.SelectLoses,
				Message: name + " is made into " + c.a(m.elem) + " for one case, and another case of this `select` sends `" + c.text(op.B) + "`",
				Primary: diag.Label{Span: c.span(m.value), Text: "made into " + c.a(m.elem) + " before the choice, and given back where another case is taken"},
				Related: []diag.Label{{Span: c.span(op.B), Text: missing}},
				Notes:   []string{"a variable may stand in several cases where each sends it as it is: only the case that is taken gives it away"},
				Help:    []string{help},
			})
			break
		}
	}
}

// absentSent reports an optional of a move type that a case sends where its value would first be
// made into what the channel carries. No `or` helps there: it would take the value out before the
// choice.
func (c *checker) absentSent(ch int32, value int32, x operand, elem types.Type) {
	name, into, next, held := "`"+c.text(value)+"`", c.typeName(c.info.Types.Optional(elem)), c.spare("next", "made"), c.spare("v", "found")
	d := c.absentValue(x, name+" "+c.lost(x.typ)+", but what `"+c.text(ch)+"` carries is `"+c.typeName(elem)+"`")
	d.Notes = []string{"a case that sends an optional is left out where that holds nothing, and empties it where the case is taken. That needs an optional of what the channel carries"}
	d.Help = []string{"make the `" + into + "` before the `select`: `var " + next + " " + into + " = none`, then `if " + held + " := take(&" + c.text(value) + ") { " + next + " = " + held + " }`. The case that sends it is `case " + c.text(ch) + " <- " + next + ":`"}
	c.report(d)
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
	if o := c.info.Objects[x.root]; x.root != 0 && (o.Borrow || o.Window) {
		leaving := []reached{}
		leaving = append(leaving, c.leaving...)
		leaving = append(leaving, reached{by: x.root, node: node, at: len(c.targets) - 1, fn: c.fn})
		c.leaving = leaving
	}
}

// leadsAway reports a borrow that is given another place, r, where it has to keep the one it has:
// a case of a `select` sends what is there, or a function that it holds was called through it.
func (c *checker) leadsAway(obj int32, r int32) bool {
	for _, s := range c.leaving {
		if s.by != obj {
			continue
		}
		name, sent := "`"+c.info.Objects[obj].Name+"`", "`"+c.text(s.node)+"`"
		c.report(diag.Diagnostic{
			Code:    diag.ChangedWhileBorrowed,
			Message: name + " cannot be given another place before the `select` has chosen: a case sends " + sent,
			Primary: diag.Label{Span: c.span(r), Text: name + " would lead somewhere else when the case is taken"},
			Related: []diag.Label{{Span: c.span(s.node), Text: "where this case is taken, what " + sent + " holds is sent and `none` is left there"}},
			Notes:   []string{notChosen},
			Help:    []string{"give " + name + " the other place before the `select`, or in the body of a case"},
		})
		return true
	}
	return c.givenAfterCall(obj, r)
}

// notChosen says when a `select` works out what its cases need.
const notChosen = "every channel and every value of a `select` is worked out before one of its cases is chosen, and what a case sends stays in its place until that case is taken"

// takenOut reports the value of a send in a case that takes something out of its place on the
// way: it is worked out before the choice, and would be lost with every other case. lost is the
// first place that was given away in it, if there is one. The result says that something was.
func (c *checker) takenOut(value int32, lost operand) bool {
	at, what := c.takesOut(value)
	if lost.mode != modeInvalid && lost.node != 0 && (at == 0 || c.span(lost.node).Start < c.span(at).Start) {
		at, what = lost.node, "`"+c.text(lost.node)+"`"
	}
	if at == 0 {
		return false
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
	return true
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
	case syntax.NodeOr:
		if at, what := c.takesOut(n.A); at != 0 || n.C == 0 {
			return at, what
		}
		block := c.tree.Node(n.C)
		count := c.tree.ListLen(block.A)
		if count == 0 {
			return 0, ""
		}
		last := c.tree.ListAt(block.A, count-1)
		if c.namesFrom(last, n.C) {
			break // a variable of the block, which may hold what was taken out before
		}
		return c.takesOut(last)
	}
	for _, child := range c.tree.Children(node) {
		if at, what := c.takesOut(child); at != 0 {
			return at, what
		}
	}
	return 0, ""
}

// namesFrom reports whether an expression names a variable that is declared in a block.
func (c *checker) namesFrom(node int32, block int32) bool {
	n := c.tree.Node(node)
	if n.Kind == syntax.NodeIdent {
		at := c.info.Objects[c.info.Ref[node]].Ident
		return at != 0 && c.writtenIn(at, block)
	}
	for _, child := range c.tree.Children(node) {
		if c.namesFrom(child, block) {
			return true
		}
	}
	return false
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
	c.demand.chosen = true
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
	around, sent := c.leaving, c.leaving
	outer, before := c.around, c.madeSends
	made := []madeSend{}
	c.around = around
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
			c.leaving, c.madeSends = sent, []madeSend{}
			c.commCase(cn.A)
			made = append(made, c.madeSends...)
			if c.tree.Node(cn.A).Kind == syntax.NodeSend {
				sent = c.leaving
			}
			c.leaving = around
		}
		c.stmtList(cn.B)
		c.closeScope()
	}
	c.around, c.madeSends = outer, before
	c.madeTwice(node, made)
	c.leaveTarget()
}

// stillChosen returns what the cases of the `select` statements around send, for a block that ends
// in the statement last. Where that leaves a `select` before it has chosen, nothing is sent.
func (c *checker) stillChosen(last int32) []reached {
	kept := len(c.targets)
	if last == 0 {
		return c.leaving
	}
	switch n := c.tree.Node(last); n.Kind {
	case syntax.NodeReturn:
		kept = 0
	case syntax.NodeBreak, syntax.NodeContinue:
		for i := len(c.targets) - 1; i >= 0; i-- {
			t := c.targets[i]
			if t.fn != c.fn || n.A != 0 && t.label != c.tree.Name(n.A) || n.A == 0 && n.Kind == syntax.NodeContinue && !t.loop {
				continue
			}
			kept = i
			if n.Kind == syntax.NodeContinue {
				kept++ // the loop goes on, and what is around it
			}
			break
		}
	}
	still := []reached{}
	for _, s := range c.leaving {
		if s.fn != c.fn || s.at < kept {
			still = append(still, s)
		}
	}
	return still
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
		d.Fixes = []diag.Fix{{Span: n.Span, Replacement: "break " + around.label, Text: "to leave the loop, name its label", Choice: true}}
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
