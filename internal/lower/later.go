package lower

import (
	"github.com/comeback-lang/comeback/internal/check"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/types"
)

// This file lowers a `defer` statement in the body of a loop over a function.
//
// The call runs when the function around the loop returns, the last one first among all that wait there,
// so it goes into the list of that function: a variable that no name reaches stands for the list, and
// every body on the way captures it (see mir.Func.Later). The body has an RvDefer as every function has. By
// then the body has returned, so what it has of its own goes to the call at the statement, and what the call
// is lent has to belong to the function around the loop. That is why the run of the deferred calls, which does
// nothing in a body, stands on each way out after the ends of all that the body declared.
//
// The function around the loop is told ahead of the loop what the body may put off. Between the last operand of
// the loop and the call that the loop is, it has a loop of its own which is never entered (see mir.NoTurn), and which
// puts off each of these calls on a way of its own: any number of times, in any order, as the turns of the loop
// may. What the ownership checker says of deferred calls in a loop over a slice then holds here with no
// rule of its own: from there on the calls wait, whatever leaves the loop, a panic included.
//
// A call after which the loop has no other turn, as in `defer m.Unlock(); return m.find(k)`, waits for nothing that a
// turn does. It is told of behind the loop, on each way out by which the body may leave after it, in the order that
// the body has. A panic leaves the loop as well, that of the body behind the statement or one of the function that is
// ranged over: it runs the calls as every panic does, so they are told of on its way too, before they run there.
//
// A variable of the function around the loop that a call reaches where it is, as one that a deferred literal
// names, is said there as the place of the variable. What a call is lent in another way, as the elements of a
// slice of which it has a window, is found by the ownership checker once the body is lowered (see
// mir.Func.Lends), and follows the arguments. What belongs to the call is left out.

// waitsAlready makes the list of the calls that the bodies of the loops in a function put off, or finds the one
// that the body of such a loop captured. It returns what waits where the function starts, as the locals of its
// `defer` statements hold it.
func (l *lowerer) waitsAlready(cf check.Func) mir.Operand {
	switch {
	case cf.Later != 0:
		list := l.unseen(cf.Later)
		l.use(list, mir.Int(0), l.f.Span)
		l.f.Later = list.Root + 1
	case cf.PutsOff:
		list := l.unseen(l.info.Funcs[l.returner()].Later)
		l.f.Later = list.Root + 1
		return mir.Copy(list, types.Int)
	}
	return mir.Int(0)
}

// waitsInBodies makes the locals for what the bodies of the loops in a function put off, one for each statement.
func (l *lowerer) waitsInBodies(fi int32, cf check.Func, waiting mir.Operand) {
	if l.f.Later == 0 {
		return
	}
	for body := range l.info.Funcs {
		if f := l.info.Funcs[body]; !f.Loop || f.Outer != fi || !f.PutsOff {
			continue
		}
		for _, s := range l.putOffBy(int32(body)) {
			l.f.Locals = append(l.f.Locals, mir.Local{Kind: mir.LocalTemp, Type: types.Int, Dependent: true, Span: s.Span})
			holder := int32(len(l.f.Locals) - 1)
			l.ahead[int32(body)] = append(l.ahead[int32(body)], holder)
			l.order = append(l.order, holder)
			l.use(mir.LocalPlace(holder), waiting, s.Span)
		}
	}
}

// putOffBy returns the statements that put calls off in the body of a loop over a function, with those of the
// bodies in it. There is none while the body is not lowered yet (see handed).
func (l *lowerer) putOffBy(body int32) []mir.Stmt {
	out := []mir.Stmt{}
	for _, block := range l.prog.Funcs[l.funcAt[body]].Blocks {
		for _, s := range block.Stmts {
			if s.Kind == mir.StmtAssign && s.Rv == mir.RvDefer {
				out = append(out, s)
			}
		}
	}
	return out
}

// A deferring is what the body of a loop over a function puts off by a statement of its own or by one of a body in it: the
// statement, where the body has it, and the number of the local that the function around the loop has for it.
type deferring struct {
	s      mir.Stmt
	at     [2]int
	holder int32
}

// putOff returns what the body of a loop puts off, what it goes on after for one, and the rest for the other.
func (l *lowerer) putOff(body int32, goesOn bool) []deferring {
	out := []deferring{}
	if len(l.ahead[body]) == 0 {
		return out
	}
	f, n := l.prog.Funcs[l.funcAt[body]], 0
	for b, block := range f.Blocks {
		for j, s := range block.Stmts {
			if s.Kind != mir.StmtAssign || s.Rv != mir.RvDefer {
				continue
			}
			if f.GoesOn(b, j) == goesOn {
				out = append(out, deferring{s: s, at: [2]int{b, j}, holder: l.ahead[body][n]})
			}
			n++
		}
	}
	return out
}

// putOffAhead says before a loop over a function begins what the body puts off and goes on after.
func (l *lowerer) putOffAhead(body int32) {
	calls := l.putOff(body, true)
	if len(calls) == 0 {
		return
	}
	span := l.prog.Funcs[l.funcAt[body]].Span
	state := l.unseen(l.info.Funcs[body].State)
	again := l.block()
	l.jump(again, span)
	l.cur = again
	for _, d := range calls {
		next := l.stateIs(state, loopNever, span)
		l.tellOf(body, d, false)
		l.jump(again, span)
		l.cur = next
	}
}

// putOffBehind says, on a way out of a loop over a function, what the body may have put off before it left by it: the
// calls that it does not go on after. code is the number of the way, that of a running loop for a body that did
// not return.
func (l *lowerer) putOffBehind(body int32, code int64, span source.Span) {
	f := l.prog.Funcs[l.funcAt[body]]
	calls := []deferring{}
	for _, d := range l.putOff(body, false) {
		leaves := code == loopRunning
		for _, way := range f.LeavesBy(d.at[0], d.at[1]) {
			leaves = leaves || int64(way) == code
		}
		if leaves {
			calls = append(calls, d)
		}
	}
	l.tellOfAny(body, calls, code != loopRunning && code != loopReturn && code != loopBare, span)
}

// usedLed returns the borrows and windows that the body of a loop gives another place, and through which one of the calls
// that it puts off is lent something.
func (l *lowerer) usedLed(body int32, calls []deferring) []ledOut {
	f := l.prog.Funcs[l.funcAt[body]]
	uses := map[int32]bool{}
	use := func(k int) {
		if k >= 0 && k < len(l.lits[body]) && l.lits[body][k].led != 0 {
			uses[l.lits[body][k].obj] = true
		}
	}
	for _, d := range calls {
		for _, arg := range d.s.Passed() {
			if k, reached := mir.ReachedAround(f, arg); reached {
				use(k)
			}
		}
		for _, lead := range f.Lends {
			if lead.Slot == int(d.s.Dest.Root) && !lead.Global {
				use(lead.From.At)
			}
		}
	}
	out := []ledOut{}
	for _, led := range l.ledOut[body] {
		if uses[led.obj] {
			out = append(out, led)
		}
	}
	return out
}

// A telling is a call that a loop is, by its block, and the blocks in which the function says what the body of the loop
// may have put off when a panic comes out of the call. They stand together, and the last one goes on to where the deferred
// calls run, which is known when the function is whole (see unwinds).
type telling struct {
	site  int32
	entry int32
	last  int32
}

// putOffOnPanic says, on the way of a panic out of a loop over a function, what the body may have put off by then of the
// calls that it does not go on after. The current block is the one behind the loop.
func (l *lowerer) putOffOnPanic(body int32, span source.Span) {
	if l.f.Later == 0 {
		return
	}
	calls := l.putOff(body, false)
	if len(calls) == 0 {
		return
	}
	behind := l.cur
	t := telling{site: l.calledFrom(behind), entry: l.block()}
	l.cur = t.entry
	l.tellOfAny(body, calls, false, span)
	t.last = l.cur
	l.end(mir.Term{Kind: mir.TermResume, Span: span})
	l.telling = append(l.telling, t)
	l.cur = behind
}

// tellOfAny says of calls of the body of a loop that each of them may have been put off, or none, in the orders in which
// the body can come to them. bound says that the function has bound again by then what the body gives another place.
func (l *lowerer) tellOfAny(body int32, calls []deferring, bound bool, span source.Span) {
	if len(calls) == 0 {
		return
	}
	f := l.prog.Funcs[l.funcAt[body]]
	state := l.unseen(l.info.Funcs[body].State)
	blocks, rest := []int32{}, l.block()
	for range calls {
		blocks = append(blocks, l.block())
	}
	if led := l.usedLed(body, calls); !bound && len(led) > 0 {
		binds, never := l.block(), l.stateIs(state, loopNever, span)
		l.jump(binds, span)
		l.cur = never
		l.jump(rest, span)
		l.cur = binds
		for _, one := range led {
			l.boundTo(one.obj, mir.LocalPlace(one.slot), l.span(one.at))
		}
	}
	// Any of them may be the first, or none, and after each those that the body leads to from there.
	for from := -1; from < len(calls); from++ {
		if from >= 0 {
			l.cur = blocks[from]
			l.tellOf(body, calls[from], true)
		}
		for to, d := range calls {
			if from >= 0 && !f.Reaches(calls[from].at, d.at) {
				continue
			}
			next := l.stateIs(state, loopNever, span)
			l.jump(blocks[to], span)
			l.cur = next
		}
		l.jump(rest, span)
	}
	l.cur = rest
}

// tellOf writes the statement that says of a call what the body of a loop puts off, in the function around the loop. A
// variable that the body gives away is in a slot once the loop has begun, and what a view there borrows is asked of the
// slot from then on: what the body gave the variable is known of it alone.
func (l *lowerer) tellOf(body int32, d deferring, begun bool) {
	f := l.prog.Funcs[l.funcAt[body]]
	places := []mir.Place{}
	for _, c := range l.lits[body] {
		places = append(places, l.heldAt(c))
	}
	for _, given := range l.lentOut[body] {
		if begun {
			places[given.k] = mir.LocalPlace(given.slot)
		}
	}
	s := d.s
	args, passes := []mir.Operand{}, []mir.PassKind{}
	for _, arg := range s.Passed() {
		k, reached := mir.ReachedAround(f, arg)
		switch {
		case !reached:
			arg.Value = mir.Operand{Kind: mir.OperandNone, Type: arg.Value.Type, Span: arg.Value.Span}
		case k >= 0:
			arg.Value.Place = within(places[k], arg.Value.Place.Proj)
		}
		args, passes = append(args, arg.Value), append(passes, arg.Pass)
	}
	holder := s.Dest.Root
	s.Dest, s.Mut, s.Args, s.Passes = mir.LocalPlace(d.holder), true, args, passes
	l.emit(s)
	for _, lead := range f.Lends {
		if lead.Slot == int(holder) && !mir.SaysItself(l.typed(), f, d.s, lead) {
			l.emit(mir.Stmt{Kind: mir.StmtHeld, Dest: s.Dest, Base: mir.LentBy(l.typed(), l.f, places[lead.From.At], lead), Mut: lead.Mut, Flag: true, Span: lead.Span})
		}
	}
}

// within returns a part of a place.
func within(place mir.Place, steps []mir.Proj) mir.Place {
	proj := []mir.Proj{}
	proj = append(proj, place.Proj...)
	proj = append(proj, steps...)
	return mir.Place{Global: place.Global, Root: place.Root, Proj: proj}
}

// heldAt returns the place of the function being lowered that a literal in it captures.
func (l *lowerer) heldAt(c capture) mir.Place {
	p := path{typ: l.obj(c.obj).Type, steps: []step{}, at: l.span(c.node)}
	switch {
	case c.holder != mir.NotHolder:
		p.root, p.typ = mir.LocalPlace(l.held[c.obj]), c.typ
	case l.foreign(c.obj):
		p.cap = c.obj
	default:
		p.root = l.variable(c.obj)
	}
	for _, f := range c.fields {
		p.steps = append(p.steps, step{field: int(f)})
	}
	place, _ := l.commit(p)
	return place
}
