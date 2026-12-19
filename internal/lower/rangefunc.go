package lower

import (
	"github.com/comeback-lang/comeback/internal/check"
	"github.com/comeback-lang/comeback/internal/constant"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

// This file lowers the `range` loop over a function.
//
// The loop is the call that the checker checked it as: the function is called with
// the body of the loop, a function literal that borrows what it captured. The body is
// a function of its own, which returns true to go on and false when the loop has
// ended. Whatever else leaves it, a `break` or a `continue` of a statement around the
// loop, or a `return` from the function around it, cannot be done from inside: the
// body says in a variable of the function around the loop how it was left, returns
// false, and that function does the rest once the call has returned.
//
// The same variable holds what Go checks of such a loop while the program runs. The
// body is entered only when the loop is ready for a turn, so a function that calls it
// again after it returned false, or after it panicked, is stopped by a panic. And a
// function that recovered a panic of the body and returned finds the loop still
// marked as running, which is a panic too.

// What the variable of a loop over a function says (see check.Func.State).
const (
	loopReady   = 0 // the body may be called
	loopRunning = 1 // the body is running; once the call is over, it panicked
	loopDone    = 2 // the body returned false: the loop has ended
	loopReturn  = 3 // a `return`, whose values the function around the loops holds
	loopBare    = 4 // a `return` of the results as they stand
	loopExits   = 5 // the first of check.Func.Exits, and the others after it
)

// What `runtime.rangeFailed` is told: which rule the function broke.
const (
	rangeAfterEnd   = 0 // it called the body after the body returned false
	rangeAfterPanic = 1 // it called the body after the body panicked
	rangeRecovered  = 2 // it recovered a panic of the body, and returned
)

// loopBodyOf returns the function that the body of a `range` loop is, when the loop
// ranges over a function.
func (l *lowerer) loopBodyOf(node int32) (int32, bool) {
	n := l.tree.Node(node)
	if n.D == 0 {
		return 0, false
	}
	fi, ok := l.literal(l.tree.ListAt(l.tree.Node(n.D).B, 0))
	if !ok || !l.info.Funcs[fi].Loop {
		return 0, false
	}
	return fi, true
}

// inBody reports whether the function being lowered is the body of a loop over a
// function.
func (l *lowerer) inBody() bool {
	return l.fn >= 0 && l.info.Funcs[l.fn].Loop
}

// returner returns the function that a `return` in the function being lowered
// leaves: the function itself, or, for the body of a loop over a function, the
// function around the loop.
func (l *lowerer) returner() int32 {
	fi := l.fn
	for fi >= 0 && l.info.Funcs[fi].Loop {
		fi = l.info.Funcs[fi].Outer
	}
	return fi
}

// fails reports whether a `return` in the function being lowered leaves a function
// that can fail.
func (l *lowerer) fails() bool {
	fi := l.returner()
	return fi >= 0 && l.info.Funcs[fi].Fails
}

// rets returns the locals that a `return` gives the results in. For the body of a
// loop over a function they are locals of the body, of the types that the function
// around the loop has for its results: what they hold is handed to that function.
func (l *lowerer) rets() []int32 {
	if l.inBody() {
		return l.outs
	}
	return l.f.Results
}

// unseen returns the place of a variable that no name reaches (see check.Func.State
// and Rets): the local of the function that has it, or what the body being lowered
// captured of it.
func (l *lowerer) unseen(obj int32) mir.Place {
	for i, c := range l.caps {
		if c.obj == obj && len(c.fields) == 0 {
			return mir.LocalPlace(l.f.Params[i])
		}
	}
	if local, ok := l.locals[obj]; ok {
		return mir.LocalPlace(local)
	}
	return l.variable(obj)
}

// truth returns a constant of the type bool.
func truth(v bool) mir.Operand {
	return mir.Const(constant.MakeBool(v), types.Bool)
}

// stateIs branches on whether the variable of a loop holds a number: the current
// block becomes the one where it does, and the other is returned.
func (l *lowerer) stateIs(state mir.Place, code int64, span source.Span) int32 {
	cond := l.compute(types.Bool, mir.Stmt{Rv: mir.RvBinary, Op: mir.OpEq, A: mir.Copy(state, types.Int), B: mir.Int(code)}, span)
	then, other := l.block(), l.block()
	l.branch(cond, then, other, span)
	l.cur = then
	return other
}

// rangeFailed ends the current block with the panic of a function that broke a rule
// of the loops over functions.
func (l *lowerer) rangeFailed(how int64, span source.Span) {
	l.invoke(mir.Term{Kind: mir.TermCall, Func: l.runtimeFunc("rangeFailed"), Args: []mir.Arg{{Value: mir.Int(how), Pass: mir.PassCopy}}, Dests: []mir.Place{}, Span: span})
	l.end(mir.Term{Kind: mir.TermUnreachable, Span: span})
	l.dead()
}

// rangeFunc lowers a `range` loop over a function. fi is the function that its body
// is.
func (l *lowerer) rangeFunc(node int32, fi int32) {
	n := l.tree.Node(node)
	span := n.Span
	over := l.span(n.B)
	end := source.Span{Start: span.End - 1, End: span.End}
	cf := l.info.Funcs[fi]
	l.open(false)
	state := l.unseen(cf.State)
	l.use(state, mir.Int(loopReady), over)
	// The loop: one call, which the function makes the turns of.
	l.call(n.D)
	// A body that did not return left the loop marked as running. The call returned
	// all the same: the function recovered the panic and did not pass it on.
	rest := l.stateIs(state, loopRunning, over)
	l.rangeFailed(rangeRecovered, over)
	l.cur = rest
	if cf.Returns {
		rest = l.stateIs(state, loopReturn, end)
		l.returned(false, end)
		l.cur = rest
	}
	if cf.Bare {
		rest = l.stateIs(state, loopBare, end)
		l.returned(true, end)
		l.cur = rest
	}
	for i, e := range cf.Exits {
		rest = l.stateIs(state, int64(loopExits+i), end)
		l.leaveTo(e.Continue, e.Target, end)
		l.cur = rest
	}
	l.close(end)
}

// leaveTo lowers a `break` or a `continue` (again) of a statement. One that the
// function being lowered does not hold is around the loop whose body the function is:
// the body says so and returns, and the function around it goes on from there.
func (l *lowerer) leaveTo(again bool, target int32, span source.Span) {
	if j, ok := l.jumps[target]; ok {
		l.ends(j.depth, span)
		if again {
			l.jump(j.next, span)
		} else {
			l.jump(j.exit, span)
		}
		l.dead()
		return
	}
	if !l.inBody() {
		broken("a `break` or `continue` without a statement to refer to")
	}
	cf := l.info.Funcs[l.fn]
	if target == cf.Range {
		if again {
			l.handBack(loopReady, true, span)
		} else {
			l.handBack(loopDone, false, span)
		}
		return
	}
	for i, e := range cf.Exits {
		if e.Continue == again && e.Target == target {
			l.handBack(int64(loopExits+i), false, span)
			return
		}
	}
	broken("a `break` or `continue` that the checker did not record with its loop")
}

// handBack leaves the body of a loop over a function: it says how in the variable of
// the loop, and returns whether the loop goes on.
func (l *lowerer) handBack(code int64, goesOn bool, span source.Span) {
	cf := l.info.Funcs[l.fn]
	l.use(l.unseen(cf.State), mir.Int(code), span)
	l.use(mir.LocalPlace(l.f.Results[0]), truth(goesOn), span)
	l.exit(span)
}

// enterBody starts the body of a loop over a function. A call of it is a turn of the
// loop only while the loop is ready for one: after the body returned false, or
// panicked, the function has no business calling it.
func (l *lowerer) enterBody(cf check.Func, span source.Span) {
	T := &l.info.Types
	state := l.unseen(cf.State)
	ready := l.compute(types.Bool, mir.Stmt{Rv: mir.RvBinary, Op: mir.OpEq, A: mir.Copy(state, types.Int), B: mir.Int(loopReady)}, span)
	turn, not := l.block(), l.block()
	l.branch(ready, turn, not, span)
	l.cur = not
	rest := l.stateIs(state, loopRunning, span)
	l.rangeFailed(rangeAfterPanic, span)
	l.cur = rest
	// The loop was left, and is marked as running again: a function that recovers
	// this panic and returns has swallowed a failed check, which the function around
	// the loop finds by the mark.
	l.use(state, mir.Int(loopRunning), span)
	l.rangeFailed(rangeAfterEnd, span)
	l.cur = turn
	l.use(state, mir.Int(loopRunning), span)
	// What a `return` in the body gives: the results of the function around the loop,
	// held here until they are handed out.
	l.outs = []int32{}
	if home := l.returner(); cf.Returns && home >= 0 {
		hf := l.self(home)
		if hf.Fails {
			l.outs = append(l.outs, l.temp(l.resultType(hf), span))
		} else {
			for _, r := range hf.Results {
				l.outs = append(l.outs, l.temp(l.obj(r).Type, span))
			}
		}
	}
	r := l.tree.Node(cf.Range)
	if r.Op != syntax.Assign {
		return
	}
	// `for k, v = range f`: each turn assigns what it is given.
	for i := 0; i < l.tree.ListLen(r.A); i++ {
		v := l.tree.ListAt(r.A, i)
		if l.blank(v) {
			continue
		}
		t := l.left(v, false)
		from := mir.Copy(mir.LocalPlace(l.locals[cf.Params[i]]), l.obj(cf.Params[i]).Type)
		if !T.IsCopy(from.Type) {
			from = l.give(from)
		}
		if first := l.info.PartConv(v, 0); first != 0 {
			from = l.wrap(from, first, l.span(v))
		}
		from.Type = t.typ
		l.put(t, from, l.span(v))
	}
}

// returnOut lowers the end of a `return` in the body of a loop over a function,
// whose values stand in the locals of rets: they are put in the variables that the
// function around the loop has for them, and the body is left.
func (l *lowerer) returnOut(span source.Span) {
	T := &l.info.Types
	home := l.info.Funcs[l.returner()]
	for i, out := range l.outs {
		if i >= len(home.Rets) {
			break
		}
		t := l.f.Locals[out].Type
		held := l.unseen(home.Rets[i])
		opt := T.Optional(t)
		tmp := mir.LocalPlace(l.temp(opt, span))
		l.build(tmp, mir.AltPresent, []mir.Operand{mir.Copy(mir.LocalPlace(out), t)}, span)
		l.use(held, mir.Copy(tmp, opt), span)
	}
	l.handBack(loopReturn, false, span)
}

// returned lowers what the function around a loop over a function does when the body
// was left by a `return`. The body of another such loop hands it on. The function that
// returns takes the values out of its variables, unless the results are returned as
// they stand (bare), and returns as the statement would have.
func (l *lowerer) returned(bare bool, span source.Span) {
	T := &l.info.Types
	if l.inBody() {
		if bare {
			l.handBack(loopBare, false, span)
		} else {
			l.handBack(loopReturn, false, span)
		}
		return
	}
	cf := l.self(l.fn)
	if bare {
		if cf.Fails {
			l.returnFailingAs(0, mir.Operand{}, false, span)
			return
		}
		l.leave(span)
		return
	}
	values := []mir.Operand{}
	for i, ret := range l.info.Funcs[l.fn].Rets {
		t := l.f.Locals[l.f.Results[i]].Type
		opt := T.Optional(t)
		held := l.unseen(ret)
		present, absent := l.block(), l.block()
		targets := make([]int32, 2)
		targets[mir.AltPresent], targets[mir.AltAbsent] = present, absent
		l.split(held.Root, opt, targets, span)
		l.cur = absent
		// The body gave every value before it said that it returns.
		l.end(mir.Term{Kind: mir.TermUnreachable, Span: span})
		l.cur = present
		values = append(values, l.taken(held.Root, opt, mir.AltPresent, span)[0])
	}
	if cf.Fails {
		l.returnFailingAs(0, values[0], true, span)
		return
	}
	for i, v := range values {
		v.Type = l.f.Locals[l.f.Results[i]].Type
		l.use(mir.LocalPlace(l.f.Results[i]), v, span)
	}
	l.leave(span)
}
