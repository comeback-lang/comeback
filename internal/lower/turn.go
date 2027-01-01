package lower

import (
	"github.com/comeback-lang/comeback/internal/constant"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/own"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/types"
)

// This file lowers what the body of a loop over a function takes over from the function around
// the loop: a variable, or a field of one, that the body gives away where it leaves the loop, and a
// borrow or a window that the body gives another place.
//
// A variable that is given away comes first.
//
// The place moves into a slot of the function around the loop, an optional, right before the call that
// the loop is, and the body is lent the slot. Where a turn begins, the body takes the value out into a
// variable of its own, and where the turn ends it puts it back. Between the two the name stands for a
// variable that the body owns, so what is said of every function about moves, fields and frees holds
// in the body.
//
// Where the loop goes on, the value is put back without a condition: a turn after one that gave the value
// away would find nothing, and the ownership checker says so. Where the body leaves the loop, it puts
// back what is there. The function around the loop then takes it back into the variable, by the way on
// which the loop was left. What is there on each way is known once the body is lowered (see own.Left).
//
// Where a panic leaves the body, its variable is freed as every other one. Where the panic comes from the
// function that makes the turns, between two of them, the slot has the value, and is freed.
//
// A borrow that is given another place, as `best` is in `for i := range seq { best = &xs[i] }`, goes the
// same way. The slot holds the address of the place that the borrow stands for, or the bits of the window.
// The body binds a variable of its own to that where a turn begins, and what is said of every borrow holds
// of it. Where the turn ends, on every way, the slot is given what the variable stands for by then, and
// the function around the loop binds its borrow to it after the call. What it may stand for the body
// says (see mir.Lead): the ownership checker finds it once the body is lowered.

// A handedOut is a place that the body of a loop is handed in a slot: the number of the capture, the
// slot, the place, and the type of the slot.
type handedOut struct {
	k     int
	slot  int32
	place mir.Place
	typ   types.Type
}

// A ledOut is a borrow or a window that the body of a loop is handed in a slot: the slot, the variable, and
// the name in the body by which it is given another place first.
type ledOut struct {
	slot int32
	obj  int32
	at   int32
}

// A leftAt is a statement of the body of a loop that puts back what is left of a place where the loop
// is left: the number of the capture, how the loop is left (see loopReady), and where the statement is.
type leftAt struct {
	k    int
	code int64
	at   own.Point
}

// remains is what the body of a loop leaves of a place on one of the ways out of the loop.
type remains struct {
	k    int
	code int64
	rest own.Rest
}

// takesOut reports whether the function being lowered is the body of a loop which takes a place over
// for each turn.
func (l *lowerer) takesOut() bool {
	if !l.inBody() {
		return false
	}
	for _, c := range l.caps {
		if c.given || c.led != 0 {
			return true
		}
	}
	return false
}

// lendsOut puts a borrow or a window in a slot, for the body of a loop that gives it another place, and
// returns the slot as the function value takes it.
func (l *lowerer) lendsOut(fi int32, c capture, place mir.Place, readOnly bool) mir.Arg {
	at := l.span(c.led)
	slot := mir.LocalPlace(l.temp(c.typ, at))
	l.emit(mir.Stmt{Kind: mir.StmtBorrow, Dest: slot, Base: place, Mut: l.info.Types.Writes(c.typ), Span: at})
	l.ledOut[fi] = append(l.ledOut[fi], ledOut{slot: slot.Root, obj: c.obj, at: c.led})
	arg := mir.Arg{Value: mir.Copy(slot, c.typ), Pass: mir.PassInout}
	arg.Value.Span = at
	if readOnly {
		arg.Pass = mir.PassRef
	}
	return arg
}

// boundTo binds a variable that is a borrow, or holds a window, to what a borrow leads to.
func (l *lowerer) boundTo(obj int32, held mir.Place, span source.Span) {
	o := l.obj(obj)
	writes := l.info.Types.Writes(l.f.Locals[held.Root].Type)
	if addresses(o) {
		l.emit(mir.Stmt{Kind: mir.StmtBorrow, Dest: l.variable(obj), Base: mir.Lent(held), Mut: writes, Span: span})
		return
	}
	l.use(l.variable(obj), l.bitsOf(mir.Lent(held), o.Type, writes, span), span)
}

// ledBack binds the borrows that the body of a loop was handed in slots to what is there after the loop.
func (l *lowerer) ledBack(fi int32) {
	for _, led := range l.ledOut[fi] {
		l.boundTo(led.obj, mir.LocalPlace(led.slot), l.span(led.at))
	}
}

// takeOut starts a turn: every place that the body gives away leaves its slot, for a variable of the body,
// and one is bound to every borrow that it gives another place. What the turn declares gets a scope
// of its own, which ends before these variables do.
func (l *lowerer) takeOut() {
	for i, c := range l.caps {
		if c.led != 0 {
			o := l.obj(c.obj)
			l.f.Locals = append(l.f.Locals, mir.Local{Kind: mir.LocalVar, Name: o.Name, Type: o.Type, Ref: addresses(o), Dependent: !addresses(o), Span: l.span(o.Ident)})
			l.received[i] = int32(len(l.f.Locals) - 1)
			l.locals[c.obj] = l.received[i]
			l.boundTo(c.obj, mir.LocalPlace(l.f.Params[i]), l.span(c.led))
			continue
		}
		if !c.given {
			continue
		}
		at := l.unpacked(c, l.f.Params[i])
		l.received[i] = at
		if len(c.fields) == 0 {
			l.locals[c.obj] = at
		}
	}
	l.open(true)
}

// putsBack ends a turn: what the turn declared ends, every place that the body took over goes back into
// its slot, every borrow is put there as it is by then if the function around the loop may use it, and the body returns.
func (l *lowerer) putsBack(code int64, goesOn bool, span source.Span) {
	l.ends(1, span)
	for i, c := range l.caps {
		if c.led != 0 && (code == loopReturn || code == loopBare) {
			continue // the function around the loop returns, and does not go on with the borrow
		}
		if c.led != 0 {
			held := mir.LocalPlace(l.temp(c.typ, span))
			l.emit(mir.Stmt{Kind: mir.StmtBorrow, Dest: held, Base: mir.LocalPlace(l.received[i]), Mut: l.info.Types.Writes(c.typ), Span: span})
			l.emit(mir.Stmt{Kind: mir.StmtAssign, Rv: mir.RvUse, Dest: mir.LocalPlace(l.f.Params[i]), A: mir.Copy(held, c.typ), Span: span})
			continue
		}
		if !c.given {
			continue
		}
		if !goesOn {
			l.lefts = append(l.lefts, leftAt{k: i, code: code, at: l.here()})
		}
		v := mir.Move(mir.LocalPlace(l.received[i]), l.info.Types.Elem(c.typ))
		l.emit(mir.Stmt{Kind: mir.StmtAssign, Rv: mir.RvBuild, Dest: mir.LocalPlace(l.f.Params[i]), Alt: mir.AltPresent, Args: []mir.Operand{v}, Flag: !goesOn, Span: span})
	}
	l.ended(l.scopes[0].locals, span)
	l.returns(span)
}

// remaining asks what the body of a loop leaves of the places that it took over, and what the borrows
// that it gave another place may refer to by then, once the body is lowered. What it lends the calls that it puts
// off comes last: a call may be lent what an earlier turn led a borrow to.
func (l *lowerer) remaining(fi int32) {
	l.rests[fi] = []remains{}
	leads, at := false, l.funcAt[fi]
	for _, c := range l.lits[fi] {
		leads = leads || c.led != 0
	}
	now := l.typed()
	for _, p := range l.prog.Funcs[at].Params {
		leads = leads || now.LedView(l.prog.Funcs[at], p)
	}
	if leads {
		l.prog.Funcs[at].Leads, l.prog.Funcs[at].Through = own.Leads(l.followed(), l.prog.Funcs[at])
	}
	if l.info.Funcs[fi].PutsOff {
		l.prog.Funcs[at].Lends = own.Lends(l.followed(), l.prog.Funcs[at])
	}
	if len(l.prog.Funcs[at].Leads) > 0 {
		l.prog.Funcs[at].Leads = own.Clashing(l.followed(), l.prog.Funcs[at])
		if l.info.Funcs[fi].PutsOff {
			l.prog.Funcs[at].Undone = own.Undone(l.followed(), l.prog.Funcs[at])
		}
	}
	if len(l.lefts) == 0 {
		return
	}
	points := []own.Point{}
	for _, left := range l.lefts {
		points = append(points, left.at)
	}
	for i, rest := range own.Left(l.typed(), l.f, points) {
		l.rests[fi] = append(l.rests[fi], remains{k: l.lefts[i].k, code: l.lefts[i].code, rest: rest})
	}
	l.lefts = []leftAt{}
}

// restOf returns what the body of a loop leaves of a place that it took over, where the loop is left in a
// way. A turn that goes on puts everything back, and where nothing leaves the loop so, nothing is said.
func (l *lowerer) restOf(fi int32, k int, code int64) own.Rest {
	if code == loopReady {
		return own.Whole
	}
	known, lowered := l.rests[fi]
	if !lowered {
		return own.Unsure // this function is only tried, before the literals in it (see handed)
	}
	out := own.Nowhere
	for _, r := range known {
		if r.k == k && r.code == code {
			out = out.Join(r.rest)
		}
	}
	return out
}

// differs reports whether a `break` may leave something out that the last turn of a loop leaves there.
func (l *lowerer) differs(fi int32) bool {
	for _, given := range l.lentOut[fi] {
		if rest := l.restOf(fi, given.k, loopDone); rest != own.Whole && rest != own.Nowhere {
			return true
		}
	}
	return false
}

// takesBack takes what the body of a loop put back out of the slots, into the places that they came
// from, where the loop was left in a way.
func (l *lowerer) takesBack(fi int32, code int64, span source.Span) {
	T := &l.info.Types
	for _, given := range l.lentOut[fi] {
		rest := l.restOf(fi, given.k, code)
		if rest == own.Gone || rest == own.Nowhere {
			continue
		}
		there, not := l.block(), l.block()
		targets := make([]int32, 2)
		targets[mir.AltPresent], targets[mir.AltAbsent] = there, not
		l.split(given.slot, given.typ, targets, span)
		next := not
		if rest == own.Whole {
			// The body put it back, and nothing else reaches the slot. That is checked, and not
			// taken for granted.
			l.cur = not
			l.end(mir.Term{Kind: mir.TermPanic, A: mir.Const(constant.MakeString("a loop over a function did not give back a variable that it took over"), types.String), Span: span})
			next = l.block()
		}
		l.cur = there
		l.use(given.place, mir.Copy(mir.Payload(given.slot, mir.AltPresent), T.Elem(given.typ)), span)
		l.jump(next, span)
		l.cur = next
	}
}
