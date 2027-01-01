package lower

import (
	"github.com/comeback-lang/comeback/internal/check"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

// This file lowers the `or` whose block gives something to go on with: one value or several, or a
// place where the call in front of the `or` lends one.
//
// The two ways that control takes, the one with what the operand holds and the one with what the
// block gives, meet behind the `or`. What each value is stands in one local by then, which is bound
// on both ways: a temporary that gets the value, or one that stands for the place, as a variable
// that is declared with `&` does. The ownership checker and the verifier follow a borrow that two
// ways bind, so a place is left alone from where it may be used on.

// A landing is the local that value i of such an `or` is in where the two ways meet.
type landing struct {
	local int32
	typ   types.Type
	place bool // it stands for a place, which is borrowed
	write bool // the place is written through
}

// goesOn reports whether the block of an `or` gives something to go on with.
func (l *lowerer) goesOn(node int32) bool {
	how := l.info.Aux[node]
	return how == check.OrFallback || how == check.OrPlace
}

// landings makes the locals for what an `or` yields. holds is what the operand holds: one type or a
// list of them, and a borrow for each place that the call in front of the `or` lends.
func (l *lowerer) landings(node int32, holds types.Type, span source.Span) []landing {
	T := &l.info.Types
	operand := l.strip(l.tree.Node(node).A)
	if T.Kind(holds) != types.KindTuple {
		return []landing{l.landing(holds, l.info.Aux[node] == check.OrPlace, l.info.Implicit[operand], span)}
	}
	out := []landing{}
	first := l.info.Several[operand]
	for i := 0; i < T.Count(holds); i++ {
		part := int32(0)
		if first != 0 {
			part = first + int32(i)
		}
		to := l.landing(T.At(holds, i), part != 0 && l.info.Aux[part] == check.OrPlace, l.info.Implicit[part], span)
		if to.place {
			// All the values are found where the first of them is asked for, and what is done to
			// that one says nothing of the others.
			o := l.obj(l.info.Implicit[part])
			to.write = o.Written && !o.ReadOnly
		}
		out = append(out, to)
	}
	return out
}

// landing makes the local for one value of the type t. lent is the object of the place that a call lends, or that is
// found in front of the `or`.
func (l *lowerer) landing(t types.Type, place bool, lent int32, span source.Span) landing {
	T := &l.info.Types
	if T.IsBorrow(t) {
		t = T.Elem(t)
	}
	if !place {
		return landing{local: l.temp(t, span), typ: t}
	}
	bits := l.obj(lent).Window || l.obj(lent).Handle
	l.f.Locals = append(l.f.Locals, mir.Local{Kind: mir.LocalTemp, Type: t, Ref: !bits, Dependent: true, Span: span})
	local := int32(len(l.f.Locals) - 1)
	l.leads[local] = true
	return landing{local: local, typ: t, place: true, write: l.writesTo(lent)}
}

// landed returns the values of an `or` where its two ways have met.
func (l *lowerer) landed(at []landing) []mir.Operand {
	out := []mir.Operand{}
	for _, to := range at {
		out = append(out, mir.Copy(mir.LocalPlace(to.local), to.typ))
	}
	return out
}

// landHeld binds the locals to what the operand of an `or` holds, on the way where it is there. from is
// the place of that.
func (l *lowerer) landHeld(at []landing, from mir.Place, holds types.Type, span source.Span) {
	T := &l.info.Types
	for i, to := range at {
		p, t := from, holds
		if T.Kind(holds) == types.KindTuple {
			p, t = mir.Field(from, i), T.At(holds, i)
		}
		switch {
		case to.place:
			if T.IsBorrow(t) {
				p = mir.Lent(p)
			}
			l.emit(mir.Stmt{Kind: mir.StmtBorrow, Dest: mir.LocalPlace(to.local), Base: p, Mut: to.write, Span: span})
		case T.IsBorrow(t):
			// A copy of what the call lends.
			l.use(mir.LocalPlace(to.local), l.led(p, t, false, span), span)
		default:
			l.use(mir.LocalPlace(to.local), mir.Copy(p, to.typ), span)
		}
	}
}

// landGiven lowers the last statement in the block of an `or`, which gives the values to go on with,
// and binds the locals to them.
func (l *lowerer) landGiven(at []landing, stmt int32) {
	last := l.tree.Node(stmt)
	l.open(false)
	values := []int32{}
	switch {
	case last.Kind == syntax.NodeValues:
		for i := 0; i < l.tree.ListLen(last.A); i++ {
			values = append(values, l.tree.ListAt(last.A, i))
		}
	case len(at) == 1:
		values = append(values, last.A)
	default:
		// A call that returns as many.
		for i, v := range l.call(last.A) {
			v = l.part(last.A, i, v)
			v.Type = at[i].typ
			l.use(mir.LocalPlace(at[i].local), v, last.Span)
		}
	}
	for i, value := range values {
		if at[i].place {
			l.landPlace(at[i], value)
			continue
		}
		v := l.value(value, at[i].typ)
		v.Type = at[i].typ
		l.use(mir.LocalPlace(at[i].local), v, last.Span)
	}
	l.close(last.Span)
}

// landPlace binds a local to the place that the block of an `or` gives, written as `&place`: as depend
// does for a variable.
func (l *lowerer) landPlace(to landing, value int32) {
	dest, span := mir.LocalPlace(to.local), l.span(value)
	if window, ok := l.cutUnder(value); ok {
		v := l.slice(l.cut(window, to.write))
		v.Type = to.typ
		l.use(dest, v, span)
		return
	}
	place, _ := l.commit(l.pathFor(value, to.write))
	l.emit(mir.Stmt{Kind: mir.StmtBorrow, Dest: dest, Base: place, Mut: to.write, Span: span})
}
