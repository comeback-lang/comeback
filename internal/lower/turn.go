package lower

import (
	"github.com/comeback-lang/comeback/internal/constant"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/own"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/types"
)

// This file lowers what the body of a loop over a function takes over from the function around
// the loop: a variable, or a field of one, that the body gives away where it leaves the loop.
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

// A handedOut is a place that the body of a loop is handed in a slot: the number of the capture, the
// slot, the place, and the type of the slot.
type handedOut struct {
	k     int
	slot  int32
	place mir.Place
	typ   types.Type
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
		if c.given {
			return true
		}
	}
	return false
}

// takeOut starts a turn: every place that the body gives away leaves its slot, for a variable of the body.
// What the turn declares gets a scope of its own, which ends before these variables do.
func (l *lowerer) takeOut() {
	for i, c := range l.caps {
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
// its slot, and the body returns.
func (l *lowerer) putsBack(code int64, goesOn bool, span source.Span) {
	l.ends(1, span)
	for i, c := range l.caps {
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

// remaining asks what the body of a loop leaves of the places that it took over, once the body is lowered.
func (l *lowerer) remaining(fi int32) {
	l.rests[fi] = []remains{}
	if len(l.lefts) == 0 {
		return
	}
	points := []own.Point{}
	for _, left := range l.lefts {
		points = append(points, left.at)
	}
	now := l.prog
	now.Types = l.info.Types
	for i, rest := range own.Left(now, l.f, points) {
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
