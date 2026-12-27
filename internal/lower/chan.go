package lower

import (
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/types"
)

// This file lowers channels: `ch <- v`, `<-ch`, and `select`.

// receiveExpr lowers `<-ch`, which yields an optional of what the channel carries.
func (l *lowerer) receiveExpr(node int32) mir.Operand {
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
