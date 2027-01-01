package lower

import (
	"github.com/comeback-lang/comeback/internal/check"
	"github.com/comeback-lang/comeback/internal/constant"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/rtir"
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
	loopReady   = 0                   // the body may be called
	loopRunning = 1                   // the body is running; once the call is over, it panicked
	loopDone    = 2                   // the body returned false: the loop has ended
	loopReturn  = mir.LeavesReturning // a `return`, whose values the function around the loops holds
	loopBare    = mir.LeavesBare      // a `return` of the results as they stand
	loopExits   = 5                   // the first of check.Func.Exits, and the others after it

	loopNever = mir.NoTurn // no loop is ever here: what a comparison with it guards is said, and never run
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

// outType returns the type of result i of a function where the body of a loop over a function hands it
// out: the borrow, for a place that the function lends. A function that can fail has one result, which
// holds its values or its error, but for one that hands them out apart.
func (l *lowerer) outType(cf check.Func, i int) types.Type {
	switch {
	case i == len(cf.Results):
		return l.sub(cf.Err)
	case l.info.LendsAt(cf, i):
		return l.lentType(cf, i)
	case cf.Fails && !l.info.OutApart(cf):
		return l.resultType(cf)
	}
	return l.obj(cf.Results[i]).Type
}

// retType returns the type of a variable that holds a result on its way out of such a body (see
// check.Object.Ret).
func (l *lowerer) retType(o check.Object) types.Type {
	T := &l.info.Types
	return T.Optional(l.outType(l.self(o.Func), int(o.Ret-1)))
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
	l.invoke(mir.Term{Kind: mir.TermCall, Func: l.runtimeFunc(rtir.RangeFailed), Args: []mir.Arg{{Value: mir.Int(how), Pass: mir.PassCopy}}, Dests: []mir.Place{}, Span: span})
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
	site := l.calledFrom(l.cur)
	l.putOffOnPanic(fi, span)
	// A panic may leave the call, or the check after it, when the body has returned
	// already: the function that returns takes over what the body gave (see takeOver).
	waits := cf.Returns && !l.inBody()
	if waits {
		l.sites = append(l.sites, site)
	}
	// A body that did not return left the loop marked as running. The call returned
	// all the same: the function recovered the panic and did not pass it on.
	rest := l.stateIs(state, loopRunning, over)
	l.putOffBehind(fi, loopRunning, over)
	if waits {
		l.sites = append(l.sites, l.cur)
	}
	l.rangeFailed(rangeRecovered, over)
	l.cur = rest
	if cf.Returns {
		rest = l.stateIs(state, loopReturn, end)
		l.saysReturning(site)
		l.putOffBehind(fi, loopReturn, end)
		l.takesBack(fi, loopReturn, end)
		l.returned(false, end)
		l.cur = rest
	}
	if cf.Bare {
		rest = l.stateIs(state, loopBare, end)
		l.saysReturning(site)
		l.putOffBehind(fi, loopBare, end)
		l.takesBack(fi, loopBare, end)
		l.returned(true, end)
		l.cur = rest
	}
	// Only from here on may the function use the borrows that the body gave another place.
	l.ledBack(fi)
	for i, e := range cf.Exits {
		rest = l.stateIs(state, int64(loopExits+i), end)
		l.putOffBehind(fi, int64(loopExits+i), end)
		l.takesBack(fi, int64(loopExits+i), end)
		l.leaveTo(e.Continue, e.Target, end)
		l.cur = rest
	}
	l.putOffBehind(fi, loopDone, end)
	if l.differs(fi) {
		// A `break` leaves less behind than the last turn does.
		rest = l.stateIs(state, loopDone, end)
		l.takesBack(fi, loopDone, end)
		done := l.block()
		l.jump(done, end)
		l.cur = rest
		l.takesBack(fi, loopReady, end)
		l.jump(done, end)
		l.cur = done
	} else {
		l.takesBack(fi, loopReady, end)
	}
	l.close(end)
}

// calledFrom returns the block whose call goes on in a block: the call that was
// lowered last.
func (l *lowerer) calledFrom(next int32) int32 {
	for i := len(l.f.Blocks) - 1; i >= 0; i-- {
		t := l.f.Blocks[i].Term
		if t.Then == next && (t.Kind == mir.TermCall || t.Kind == mir.TermCallMethod || t.Kind == mir.TermCallValue) {
			return int32(i)
		}
	}
	broken("a loop over a function without the call that it is")
	return 0
}

// takeOver builds what a function with deferred calls does where a panic leaves a
// loop over a function whose body has returned: the values of that `return` wait in
// the variables that the body put them in (see returnOut), and the function takes
// them over as its results before its deferred calls run, as it would have after the
// call. A deferred call so finds the results that the `return` gave, whether it
// recovers or only reads them, and after a recovery the function returns them, as in
// Go. Where the body has not returned, the variables hold nothing and the results
// stay as they are.
//
// start is the block that runs the deferred calls and goes on: in a function that can
// stop the panic, to the return of the named results as a success. In a function
// that can fail, the body may have been returning an error: the function then
// returns that error after a recovery, and failing is the block that runs the
// deferred calls and goes on to that return.
// givens has a local for what each variable holds (see takers), which the blocks
// that follow end. takeOver returns the block a panic comes to.
func (l *lowerer) takeOver(start int32, failing func() int32, givens []int32, span source.Span) int32 {
	T := &l.info.Types
	cf := l.self(l.fn)
	entry := l.block()
	l.cur = entry
	for i, ret := range cf.Rets {
		held := l.unseen(ret)
		opt := l.f.Locals[held.Root].Type
		t := mir.Holds(*T, opt, mir.AltPresent)
		present, next := l.block(), l.block()
		targets := make([]int32, 2)
		targets[mir.AltPresent], targets[mir.AltAbsent] = present, next
		l.end(mir.Term{Kind: mir.TermSwitch, A: mir.Copy(held, opt), Targets: targets, Span: span})
		l.cur = present
		given := givens[i]
		l.use(mir.LocalPlace(given), mir.Copy(mir.Payload(held.Root, mir.AltPresent), t), span)
		if !cf.Fails {
			l.use(l.variable(cf.Results[i]), mir.Copy(mir.LocalPlace(given), t), span)
			l.jump(next, span)
			l.cur = next
			continue
		}
		// The whole result of a function that can fail: its values go to the named
		// results, and an error to the result itself.
		succeeded, failed := l.block(), l.block()
		targets = make([]int32, 2)
		targets[mir.AltPresent], targets[mir.AltAbsent] = succeeded, failed
		l.end(mir.Term{Kind: mir.TermSwitch, A: mir.Copy(mir.LocalPlace(given), t), Targets: targets, Span: span})
		l.cur = failed
		l.use(mir.LocalPlace(l.f.Results[0]), mir.Copy(mir.LocalPlace(given), t), span)
		l.jump(failing(), span)
		l.cur = succeeded
		values := mir.Holds(*T, t, mir.AltPresent)
		switch {
		case values == types.Invalid:
		case T.Kind(values) != types.KindTuple:
			l.use(l.variable(cf.Results[0]), mir.Copy(mir.Payload(given, mir.AltPresent), values), span)
		default:
			for k := 0; k < T.Count(values); k++ {
				l.use(l.variable(cf.Results[k]), mir.Copy(mir.Field(mir.Payload(given, mir.AltPresent), k), T.At(values, k)), span)
			}
		}
		l.jump(next, span)
		l.cur = next
	}
	l.jump(start, span)
	return entry
}

// takers makes the locals that takeOver puts what the body of a loop handed over in:
// one for each variable of the function that holds a value of a `return`.
func (l *lowerer) takers() []int32 {
	T := &l.info.Types
	out := []int32{}
	if cf := l.self(l.fn); l.info.Lends(cf) || cf.Fails && !l.f.Stops && !l.namesResults(cf) {
		// It has no result with a name, and recovers from nothing: nobody sees its result, and
		// what the body handed over ends with the variables that hold it.
		return out
	}
	for _, ret := range l.self(l.fn).Rets {
		t := mir.Holds(*T, l.f.Locals[l.unseen(ret).Root].Type, mir.AltPresent)
		l.f.Locals = append(l.f.Locals, mir.Local{Kind: mir.LocalTemp, Type: t, Span: l.f.Span})
		out = append(out, int32(len(l.f.Locals)-1))
		l.f.Handed = append(l.f.Handed, int32(len(l.f.Locals)-1))
	}
	return out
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
	if l.takesOut() {
		l.putsBack(code, goesOn, span)
		return
	}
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
	if l.takesOut() {
		l.takeOut()
	}
	// What a `return` in the body gives: the results of the function around the loop,
	// held here until they are handed out.
	l.outs = []int32{}
	if home := l.returner(); cf.Returns && home >= 0 {
		if hf := l.self(home); l.info.OutApart(hf) {
			l.outs = append(l.outs, l.temp(l.resultType(hf), span))
		} else {
			for i := range hf.Rets {
				l.outs = append(l.outs, l.temp(l.outType(hf, i), span))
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
	home := l.self(l.returner())
	if len(home.Rets) > 0 && l.info.OutApart(home) {
		l.returnApart(home, span)
		return
	}
	for i, out := range l.outs {
		if i >= len(home.Rets) {
			break
		}
		l.putOut(home.Rets[i], mir.Copy(mir.LocalPlace(out), l.f.Locals[out].Type), span)
	}
	l.handBack(loopReturn, false, span)
}

// putOut gives a value to the variable that holds a result on its way out of the body of a loop.
func (l *lowerer) putOut(ret int32, value mir.Operand, span source.Span) {
	opt := l.info.Types.Optional(value.Type)
	tmp := mir.LocalPlace(l.temp(opt, span))
	l.build(tmp, mir.AltPresent, []mir.Operand{value}, span)
	l.use(l.unseen(ret), mir.Copy(tmp, opt), span)
}

// returnApart is returnOut for a function that hands its results out one by one, and its error beside
// them (see check.Info.OutApart).
func (l *lowerer) returnApart(home check.Func, span source.Span) {
	out := l.outs[0]
	whole := l.f.Locals[out].Type
	// Each of the two ways takes out what the local holds there, and ends it. Another `return` of the
	// body has it again.
	in, among := -1, []int32{}
	for i, scope := range l.scopes {
		for _, local := range scope.locals {
			if local == out {
				in, among = i, scope.locals
			}
		}
	}
	l.release(out)
	present, failed := l.block(), l.block()
	targets := make([]int32, 2)
	targets[mir.AltPresent], targets[mir.AltAbsent] = present, failed
	l.split(out, whole, targets, span)
	l.cur = failed
	last := len(home.Results)
	l.putOut(home.Rets[last], l.taken(out, whole, mir.AltAbsent, span)[0], span)
	l.over(out, span)
	// The body returns from each of the two by itself: which of the variables have something is known there.
	l.handBack(loopReturn, false, span)
	l.cur = present
	for i, v := range l.taken(out, whole, mir.AltPresent, span) {
		l.putOut(home.Rets[i], v, span)
	}
	l.over(out, span)
	l.handBack(loopReturn, false, span)
	if in >= 0 {
		l.scopes[in].locals = among
	}
}

// handedOutOf takes the value out of a variable that holds a result on its way out of the body of a loop,
// which gave every one of them before it said that it returns.
func (l *lowerer) handedOutOf(ret int32, span source.Span) mir.Operand {
	held := l.unseen(ret)
	opt := l.f.Locals[held.Root].Type
	present, absent := l.block(), l.block()
	targets := make([]int32, 2)
	targets[mir.AltPresent], targets[mir.AltAbsent] = present, absent
	l.split(held.Root, opt, targets, span)
	l.cur = absent
	l.end(mir.Term{Kind: mir.TermUnreachable, Span: span})
	l.cur = present
	return l.taken(held.Root, opt, mir.AltPresent, span)[0]
}

// returnedApart returns what the body of a loop handed out one by one: the error where there is one,
// and the values otherwise.
func (l *lowerer) returnedApart(cf check.Func, span source.Span) {
	res, last := mir.LocalPlace(l.f.Results[0]), len(cf.Results)
	held := l.unseen(cf.Rets[last])
	opt := l.f.Locals[held.Root].Type
	failed, succeeded := l.block(), l.block()
	targets := make([]int32, 2)
	targets[mir.AltPresent], targets[mir.AltAbsent] = failed, succeeded
	l.split(held.Root, opt, targets, span)
	l.cur = failed
	l.build(res, mir.AltAbsent, l.taken(held.Root, opt, mir.AltPresent, span), span)
	l.leave(span)
	l.cur = succeeded
	values := []mir.Operand{}
	for i := 0; i < last; i++ {
		values = append(values, l.handedOutOf(cf.Rets[i], span))
	}
	l.build(res, mir.AltPresent, values, span)
	l.leave(span)
}

// returned lowers what the function around a loop over a function does when the body
// was left by a `return`. The body of another such loop hands it on. The function that
// returns takes the values out of its variables, unless the results are returned as
// they stand (bare), and returns as the statement would have.
func (l *lowerer) returned(bare bool, span source.Span) {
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
	if l.info.OutApart(cf) {
		l.returnedApart(cf, span)
		return
	}
	values := []mir.Operand{}
	for _, ret := range l.info.Funcs[l.fn].Rets {
		values = append(values, l.handedOutOf(ret, span))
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
