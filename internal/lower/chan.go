package lower

import (
	"github.com/comeback-lang/comeback/internal/check"
	"github.com/comeback-lang/comeback/internal/constant"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

// This file lowers channels: `ch <- v`, `<-ch`, and `select`.

// receiveExpr lowers `<-ch`, which yields an optional of what the channel carries.
func (l *lowerer) receiveExpr(node int32) mir.Operand {
	if came, ok := l.came[node]; ok {
		return came // in a case of a `select`, which has received it
	}
	T := &l.info.Types
	n := l.tree.Node(node)
	ch := l.looked(n.A, types.Invalid)
	return l.compute(T.Optional(T.Elem(T.Underlying(ch.Type))), mir.Stmt{Rv: mir.RvReceive, A: ch}, n.Span)
}

// sendStmt lowers `ch <- v`. The channel is worked out first, then the value, as Go does.
func (l *lowerer) sendStmt(node int32) {
	T := &l.info.Types
	n := l.tree.Node(node)
	ch := l.first(n.A, types.Invalid, n.B)
	elem := T.Elem(T.Underlying(ch.Type))
	v := l.give(l.value(n.B, elem))
	v.Type = elem
	left := l.compute(T.Optional(elem), mir.Stmt{Rv: mir.RvSend, A: l.outlives(ch, v, l.span(n.A)), B: v}, n.Span)
	l.check(mir.PanicSend, left, mir.Operand{}, n.Span)
}

// outlives returns a channel to send a value to that is there until the value was sent. In
// `job.reply <- job` the handle goes with the value, and whoever takes that may free it while
// the send still looks at the channel: there the send has a handle of its own. So it has
// wherever the value may own the place that the channel is read from.
func (l *lowerer) outlives(ch mir.Operand, v mir.Operand, span source.Span) mir.Operand {
	T := &l.info.Types
	if !ch.Reads() || v.Kind != mir.OperandMove || !T.MayOwnChan(v.Type, T.Elem(T.Underlying(ch.Type))) {
		return ch
	}
	if !ch.Place.Global && len(ch.Place.Proj) == 0 && !l.f.Locals[ch.Place.Root].Ref && !l.f.Locals[ch.Place.Root].Dependent {
		return ch // a handle in a variable of its own, which the value is no owner of
	}
	return l.read(ch, span)
}

// A commCase is a case of a `select` that waits for something.
type commCase struct {
	clause int32
	from   int32       // the `<-ch` of a case that receives, or 0
	ch     mir.Operand // the channel
	sent   mir.Operand // what the case sends, where it is
	taken  bool        // which is an optional that the case leaves empty
}

// selectStmt lowers a `select`. Every channel and every value is worked out first, in the order in
// which they are written. What a case sends stays where it is until the case is taken: a variable
// is only looked at, and leaves for the channel in the target of its own case.
func (l *lowerer) selectStmt(node int32) {
	T := &l.info.Types
	n := l.tree.Node(node)
	word := source.Span{Start: n.Span.Start, End: n.Span.Start + len("select")}
	exit := l.block()
	depth := len(l.scopes)
	l.jumps[node] = jump{exit: exit, next: -1, depth: depth}

	cases := []commCase{}
	fallback := int32(0) // the `default`
	for i := 0; i < l.tree.ListLen(n.A); i++ {
		clause := l.tree.ListAt(n.A, i)
		cn := l.tree.Node(clause)
		if cn.Flag&syntax.FlagDefault != 0 {
			fallback = clause
			continue
		}
		cases = append(cases, commCase{clause: clause, from: check.Received(&l.tree, cn.A)})
	}
	// later says of each case whether what the ones after it wait for runs code of the program,
	// which may change a variable that this one has named.
	later := make([]bool, len(cases)+1)
	for i := len(cases) - 1; i >= 0; i-- {
		op := l.tree.Node(l.tree.Node(cases[i].clause).A)
		if cases[i].from != 0 {
			later[i] = later[i+1] || l.calls(l.tree.Node(cases[i].from).A)
		} else {
			later[i] = later[i+1] || l.calls(op.A) || l.calls(op.B)
		}
	}
	l.open(false)
	args := []mir.Operand{}
	for i, c := range cases {
		op := l.tree.Node(l.tree.Node(c.clause).A)
		if c.from != 0 {
			c.ch = l.waitedFor(l.tree.Node(c.from).A, later[i+1])
			args = append(args, c.ch, mir.Operand{})
		} else {
			c.ch = l.waitedFor(op.A, later[i+1] || l.calls(op.B))
			looked := mir.Operand{}
			c.sent, looked, c.taken = l.sentIn(op.B, l.carriedOn(c.ch.Type), later[i+1])
			args = append(args, c.ch, looked)
		}
		cases[i] = c
	}
	index := l.compute(types.Int, mir.Stmt{Rv: mir.RvSelect, Args: args, Flag: fallback != 0}, word)
	// What was made for the choice is over on each way that goes on from it.
	made := l.scopes[len(l.scopes)-1].locals
	open := []scope{}
	open = append(open, l.scopes[:len(l.scopes)-1]...)
	l.scopes = open
	if len(cases) == 0 && fallback == 0 {
		l.end(mir.Term{Kind: mir.TermUnreachable, Span: word})
		l.cur = exit
		return
	}
	targets := []int32{}
	for range cases {
		targets = append(targets, l.block())
	}
	if fallback != 0 {
		targets = append(targets, l.block())
	}
	l.split(index.Place.Root, types.Int, targets, word)
	for i, target := range targets {
		l.cur = target
		clause := fallback
		l.open(true)
		if i < len(cases) {
			c := cases[i]
			clause = c.clause
			operation := l.tree.Node(clause).A
			l.open(false)
			elem := l.carriedOn(c.ch.Type)
			if c.from != 0 {
				l.came[c.from] = l.compute(T.Optional(elem), mir.Stmt{Rv: mir.RvReceived, Alt: int32(i)}, l.span(c.from))
				l.ended(made, word)
				l.stmt(operation)
			} else {
				at := l.span(operation)
				if c.taken {
					empty := mir.LocalPlace(l.temp(c.sent.Type, at))
					l.build(empty, mir.AltAbsent, []mir.Operand{}, at)
					c.sent = l.compute(c.sent.Type, mir.Stmt{Rv: mir.RvReplace, Base: c.sent.Place, A: l.give(mir.Copy(empty, c.sent.Type))}, at)
					c.sent.Kind = mir.OperandMove
				}
				left := l.compute(T.Optional(elem), mir.Stmt{Rv: mir.RvSent, Alt: int32(i), A: c.sent}, at)
				l.check(mir.PanicSend, left, mir.Operand{}, at)
				l.ended(made, word)
			}
			l.close(l.span(operation))
		} else {
			l.ended(made, word)
		}
		cn := l.tree.Node(clause)
		l.stmts(cn.B)
		l.close(source.Span{Start: cn.Span.End - 1, End: cn.Span.End})
		l.jump(exit, n.Span)
	}
	l.cur = exit
}

// carriedOn returns what the channel of a case carries, which may be absent.
func (l *lowerer) carriedOn(t types.Type) types.Type {
	T := &l.info.Types
	if T.Under(t) == types.KindOptional {
		t = T.Elem(T.Underlying(t))
	}
	return T.Elem(T.Underlying(t))
}

// waitedFor lowers the channel of a case. The handle in a variable is read there; any other is held
// by one of its own, since the value that a case sends may own the place that it is in, and so is
// one that the operands after it may change, which later says.
func (l *lowerer) waitedFor(node int32, later bool) mir.Operand {
	ch := l.looked(node, types.Invalid)
	if p := ch.Place; ch.Reads() && !later && !p.Global && len(p.Proj) == 0 && !l.f.Locals[p.Root].Ref && !l.f.Locals[p.Root].Dependent {
		return ch
	}
	return l.fix(ch, l.span(node))
}

// sentIn lowers the value that a case sends on a channel of elem. It returns the value as one that
// is given away, which the target of the case does, and as the choice looks at it. The last result
// says that the value is an optional which the case empties: then the first one is only looked at.
func (l *lowerer) sentIn(node int32, elem types.Type, later bool) (mir.Operand, mir.Operand, bool) {
	T := &l.info.Types
	span := l.span(node)
	v := mir.Operand{}
	of := l.typeOf(node)
	maybe := l.info.Conv[node] == 0 && l.info.ValueOf[node].Kind == constant.Unknown && T.Kind(of) == types.KindOptional && T.Elem(of) == elem
	if maybe {
		p, t := l.place(l.strip(node))
		v = mir.Copy(p, t)
	} else {
		v = l.value(node, elem)
		if !v.Reads() || T.IsCopy(elem) {
			// The choice needs an address, and what is copied is copied now.
			v = mir.Copy(l.hold(v, span), elem)
		}
		v = l.give(v)
		v.Type = elem
		v.Kind = mir.OperandMove
	}
	looked := mir.Copy(v.Place, v.Type)
	if later && !l.isTemp(looked) {
		// It is lent until the choice, so that nothing else is made of it before.
		looked.Place = mir.LocalPlace(l.stand(v.Place, v.Type, false, span))
	}
	return v, looked, maybe
}
