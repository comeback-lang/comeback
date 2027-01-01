package mir

import (
	"strconv"

	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/types"
)

// What the MIR says of the calls that the body of a loop over a function puts off (see Func.Later): the
// function around the loop is told of them, and the body may lend them nothing of its own.
//
// A call after which the loop may have another turn is told of ahead of the loop, since it waits while the turns
// after it run. A call after which the loop always ends is told of behind the loop, on each way out by which the
// body may leave then, that of a panic among them: nothing that a turn does comes after it.

// NoTurn is a number that the variable of a loop over a function never has (see stateOf). What is told of the calls is
// told on ways that a comparison with it guards: they are there for the passes, and no program goes them.
const NoTurn = 1<<31 - 1

// The numbers by which the body of a loop says that the function around it returns: with the values that the body handed
// over, or with its results as they stand.
const (
	LeavesReturning = 3
	LeavesBare      = 4
)

// AheadOf returns the statement of a block that says what the body of a loop puts off, where the statement at a
// position is one of the StmtHeld after it, that say what the body lends the call.
func (f Func) AheadOf(b int, j int) (Stmt, bool) {
	stmts := f.Blocks[b].Stmts
	for i := j; i >= 0; i-- {
		s := stmts[i]
		if s.Dest.Global || s.Dest.Root != stmts[j].Dest.Root || len(s.Dest.Proj) > 0 {
			return Stmt{}, false
		}
		if s.Kind != StmtHeld {
			return s, i < j && s.Kind == StmtAssign && s.Rv == RvDefer && s.Mut
		}
	}
	return Stmt{}, false
}

// GivesAddress reports whether a call that the body of a loop puts off may have the address of a place with a slice or a
// map of a type, and not only the bits that it found there. The function around the loop names the place for the list
// of the calls, and that says nothing of what each of them has: the function that is put off does.
func (p Program) GivesAddress(call Stmt, held types.Type) bool {
	if int(call.Func) < 0 || int(call.Func) >= len(p.Funcs) {
		return true
	}
	f := p.Funcs[call.Func]
	for _, param := range f.Params {
		if LeadsToBits(p, f, param, 0, held) {
			return true
		}
	}
	return false
}

// A Said is what the function around a loop says of the body of the loop with one statement: that a call was put off, with
// a Slot of -1, or what a borrow or a view leads to that the body captured as number Slot.
type Said struct {
	Body int32
	Slot int
}

// SaidByBodies returns the statements of a function, by block and number, that say what the bodies of its loops do.
func (p Program) SaidByBodies(f Func) map[[2]int]Said {
	out := map[[2]int]Said{}
	made := map[int32]Stmt{} // the bodies, by the local that has the function value
	owner := map[int32]int32{}
	for _, block := range f.Blocks {
		for _, s := range block.Stmts {
			if s.Kind != StmtAssign || s.Rv != RvClosure || s.Dest.Global || s.Func < 0 || int(s.Func) >= len(p.Funcs) || !p.Funcs[s.Func].Loop {
				continue
			}
			made[s.Dest.Root] = s
			for _, in := range p.Funcs[s.Func].Blocks {
				for _, off := range in.Stmts {
					if off.Kind == StmtAssign && off.Rv == RvDefer {
						owner[off.Func] = s.Func
					}
				}
			}
		}
	}
	if len(made) == 0 {
		return out
	}
	for b, block := range f.Blocks {
		for j, s := range block.Stmts {
			call, is := s, s.Kind == StmtAssign && s.Rv == RvDefer && s.Mut
			if s.Kind == StmtHeld {
				call, is = f.AheadOf(b, j)
			}
			if body, known := owner[call.Func]; is && known {
				out[[2]int{b, j}] = Said{Body: body, Slot: -1}
			}
		}
		for _, arg := range block.Term.Args {
			if !arg.Value.Reads() || arg.Value.Place.Global {
				continue
			}
			s, is := made[arg.Value.Place.Root]
			if !is {
				continue
			}
			p.saidBehind(f, out, s, block.Term.Then)
			for _, to := range f.ReturnsBehind(b) {
				p.saidBehind(f, out, s, to)
			}
			if block.Term.Unwind != 0 {
				p.saidBehind(f, out, s, block.Term.Unwind)
			}
		}
	}
	return out
}

// saidBehind adds the statements at the start of a block that say what the body of a loop led something to: s makes the body,
// and the call of the loop goes on in the block.
func (p Program) saidBehind(f Func, out map[[2]int]Said, s Stmt, to int32) {
	body, args := p.Funcs[s.Func], s.Passed()
	for j, held := range f.Blocks[to].Stmts {
		if held.Kind != StmtHeld || held.Dest.Global {
			return
		}
		for i, arg := range args {
			if i < int(body.Captures) && arg.Value.Reads() && !arg.Value.Place.Global && len(arg.Value.Place.Proj) == 0 && arg.Value.Place.Root == held.Dest.Root {
				out[[2]int{int(to), j}] = Said{Body: s.Func, Slot: i}
			}
		}
	}
}

// Agreed reports whether what two statements of the function around a loop say of its body was compared there: a call that
// the body puts off, and what the body leads a borrow to, or returns, that the call does not change.
func (p Program) Agreed(a Said, b Said) bool {
	if a.Body != b.Body || (a.Slot < 0) == (b.Slot < 0) {
		return false
	}
	slot := a.Slot
	if slot < 0 {
		slot = b.Slot
	}
	return !p.Funcs[a.Body].undone(int32(slot))
}

// CapturedAs returns the number of a local among what a function captured, or -1.
func (f Func) CapturedAs(local int32) int {
	for i := 0; i < int(f.Captures) && i < len(f.Params); i++ {
		if f.Params[i] == local {
			return i
		}
	}
	return -1
}

// undone reports whether a call that the body of a loop puts off changes what the body leads a slot to (see Undone).
func (f Func) undone(slot int32) bool {
	for _, k := range f.Undone {
		if k == slot {
			return true
		}
	}
	return false
}

// stateOf returns the local by which the body of a loop knows how the loop stands, what it captured of the variable that
// has a number for that: the body compares it with 0 first of all. It returns -1 for another function.
func stateOf(f Func) int32 {
	if !f.Loop || len(f.Blocks) == 0 {
		return -1
	}
	first := f.Blocks[0]
	if first.Term.Kind == TermAssert && first.Term.Panic == PanicInjected {
		first = f.Blocks[first.Term.Then] // a build for tests asks before anything else whether the turn to panic has come
	}
	if first.Term.Kind != TermBranch {
		return -1
	}
	for _, s := range first.Stmts {
		if of, n := compared(s); n == 0 && f.Captured(of) && first.Term.A.Reads() && samePlace(s.Dest, first.Term.A.Place) {
			return of
		}
	}
	return -1
}

// compared returns the local that a statement compares with a number, and the number, or -1 twice.
func compared(s Stmt) (int32, int32) {
	if s.Kind != StmtAssign || s.Rv != RvBinary || s.Op != OpEq || s.A.Kind != OperandCopy || s.A.Place.Global || len(s.A.Place.Proj) > 0 || s.B.Kind != OperandConst || s.B.Type != types.Int {
		return -1, -1
	}
	return s.A.Place.Root, int32(s.B.Value.I.Uint64())
}

// LeavesBy returns how the body of a loop over a function may end a turn once a statement has run, by the numbers that
// it gives the variable of the loop: 0 where the loop goes on.
func (f Func) LeavesBy(b int, j int) []int32 {
	state := stateOf(f)
	out := []int32{}
	if state < 0 {
		return out
	}
	after := behind(f, b)
	for at, block := range f.Blocks {
		if at != b && !after[at] {
			continue
		}
		for i, s := range block.Stmts {
			if at == b && i <= j && !after[at] || s.Kind != StmtAssign || s.Dest.Global || s.Dest.Root != state || s.Rv != RvUse || s.A.Kind != OperandConst {
				continue
			}
			code := int32(s.A.Value.I.Uint64())
			known := false
			for _, other := range out {
				known = known || other == code
			}
			if !known {
				out = append(out, code)
			}
		}
	}
	return out
}

// Reaches reports whether control may go from one statement of a function to another one, each a block and a number.
func (f Func) Reaches(from [2]int, to [2]int) bool {
	return from[0] == to[0] && from[1] < to[1] || behind(f, from[0])[to[0]]
}

// Entered returns to which blocks of a function control may come.
func (f Func) Entered() []bool {
	entered := behind(f, 0)
	entered[0] = true
	return entered
}

// PanicComes reports whether a panic alone comes to a block.
func (f Func) PanicComes(b int) bool {
	seen, next := map[int32]bool{}, []int32{}
	for _, block := range f.Blocks {
		if to := block.Term.Unwind; to != 0 && !seen[to] {
			seen[to] = true
			next = append(next, to)
		}
	}
	for i := 0; i < len(next); i++ {
		for _, to := range f.Blocks[next[i]].Term.successors() {
			if !seen[to] {
				seen[to] = true
				next = append(next, to)
			}
		}
	}
	return seen[int32(b)]
}

// GoesOn reports whether the loop that a function is the body of may have another turn once a statement has run.
func (f Func) GoesOn(b int, j int) bool {
	for _, code := range f.LeavesBy(b, j) {
		if code == 0 {
			return true
		}
	}
	return false
}

// Behind says what the body of a loop over a function does with a function value that it captured once it has given a slot
// another borrow.
type Behind uint8

const (
	// BehindNothing: the body called the value for the last time before that.
	BehindNothing Behind = iota
	// BehindCall: the value is called in the same turn, or is lent to a call.
	BehindCall
	// BehindTurn: the loop may have another turn.
	BehindTurn
	// BehindKept: neither of these, but the body made something that has the value, as another function literal, and nothing
	// is known of when that is called.
	BehindKept
	// BehindDone: the body called the value for the last time before that, and the value or the loop needs what the borrow
	// leads to alone, while the other one has it as well.
	BehindDone
)

// UsedBehind returns what the body of a loop does with a captured function value once it has given a slot another borrow, and
// where, for a call and for what has the value. Both are numbers among the parameters of the body.
func (p Program) UsedBehind(body int32, value int, slot int) (Behind, source.Span) {
	f := p.Funcs[body]
	at, to := f.Params[value], f.Params[slot]
	whole := func(place Place, list []bool) bool {
		return !place.Global && len(place.Proj) == 0 && list[place.Root]
	}
	// A turn begins with what the slot has in a variable of the body, and gives the slot what the variable has where it ends.
	first, back, holds := make([]bool, len(f.Locals)), make([]bool, len(f.Locals)), make([]bool, len(f.Locals))
	for _, block := range f.Blocks {
		for _, s := range block.Stmts {
			if s.Kind == StmtAssign && s.Rv == RvUse && !s.Dest.Global && s.Dest.Root == to && s.A.Reads() && !s.A.Place.Global {
				back[s.A.Place.Root] = true
			}
			if s.Kind == StmtBorrow && !s.Dest.Global && !s.Base.Global && s.Base.Root == to {
				first[s.Dest.Root] = true
			}
		}
	}
	some := false
	for _, block := range f.Blocks {
		for _, s := range block.Stmts {
			if s.Kind == StmtBorrow && whole(s.Dest, back) && !s.Base.Global && len(s.Base.Proj) == 0 {
				holds[s.Base.Root], some = true, true
			}
		}
	}
	led := [][2]int{}
	called, spans, has, kept := p.hasOf(f, at)
	for b, block := range f.Blocks {
		for j, s := range block.Stmts {
			begins := s.Kind == StmtBorrow && !s.Base.Global && s.Base.Root == to || s.Kind == StmtAssign && s.Rv == RvUse && s.A.Reads() && whole(s.A.Place, first)
			gives := s.Kind != StmtEnd && whole(s.Dest, holds) && !begins
			// The body of a loop in this one is handed the variable, to give it another borrow as well.
			hands := s.Kind == StmtBorrow && whole(s.Base, holds) && !whole(s.Dest, back) && f.Locals[s.Dest.Root].Kind == LocalTemp
			if gives || hands {
				led = append(led, [2]int{b, j})
			}
		}
		end := [2]int{b, len(block.Stmts)}
		uses := make([]int, len(f.Locals))
		block.Term.mentions(uses)
		if uses[at] > 0 {
			from := []Operand{block.Term.A, block.Term.X, block.Term.Y}
			for _, arg := range block.Term.Args {
				from = append(from, arg.Value)
			}
			span := spanOf(at, from, block.Term.Span)
			span.End = min(span.End, span.Start+len(f.Locals[at].Name)) // the name alone, where it is what is called
			called = append(called, end)
			spans = append(spans, span)
		}
		for _, dest := range block.Term.Dests {
			if whole(dest, holds) {
				led = append(led, end)
			}
		}
	}
	again := !some
	for _, from := range led {
		again = again || f.GoesOn(from[0], from[1])
		for i, use := range called {
			if f.Reaches(from, use) {
				return BehindCall, spans[i]
			}
		}
	}
	if again {
		return BehindTurn, source.Span{}
	}
	if has {
		return BehindKept, kept
	}
	return BehindNothing, source.Span{}
}

// hasOf returns where a function makes something that has the value of a local. The body of a loop is called by that loop
// alone, which is made and has ended before the function does anything else: with it come the places where such a body is
// made, and where in the text each has the value. The last two say whether anything else has it, and where.
func (p Program) hasOf(f Func, at int32) ([][2]int, []source.Span, bool, source.Span) {
	loops, spans, has, kept := [][2]int{}, []source.Span{}, false, source.Span{}
	inner := make([]bool, len(f.Locals))
	for b, block := range f.Blocks {
		for j, s := range block.Stmts {
			uses := make([]int, len(f.Locals))
			s.mentions(uses)
			if uses[at] == 0 {
				continue
			}
			list := []Operand{s.A, s.B}
			list = append(list, s.Args...)
			span := spanOf(at, list, s.Span)
			only := s.Kind == StmtAssign && s.Rv == RvClosure && s.Func >= 0 && p.Funcs[s.Func].Loop && !s.Dest.Global && len(s.Dest.Proj) == 0
			if only {
				for i, arg := range s.Args {
					if arg.Reads() && !arg.Place.Global && arg.Place.Root == at {
						_, _, more, _ := p.hasOf(p.Funcs[s.Func], p.Funcs[s.Func].Params[i])
						only = only && !more
					}
				}
			}
			if !only {
				has, kept = true, span
				continue
			}
			inner[s.Dest.Root] = true
			loops = append(loops, [2]int{b, j})
			spans = append(spans, span)
		}
	}
	for _, block := range f.Blocks {
		for _, s := range block.Stmts {
			uses := make([]int, len(f.Locals))
			s.mentions(uses)
			for local, is := range inner {
				if is && uses[local] > 0 && !(s.Kind == StmtAssign && s.Rv == RvClosure && s.Dest.Root == int32(local)) {
					has, kept = true, s.Span
				}
			}
		}
	}
	return loops, spans, has, kept
}

// spanOf returns where the first of some operands stands that reads a local, or the span that is given where none has one.
func spanOf(local int32, from []Operand, span source.Span) source.Span {
	for _, o := range from {
		if o.Reads() && !o.Place.Global && o.Place.Root == local && o.Span.End > o.Span.Start {
			return o.Span
		}
	}
	return span
}

// GoesOnWith reports whether the loop that a function is the body of may have another turn with what a statement has
// given a local: one before which no other statement gives the local a whole new value.
func (f Func) GoesOnWith(b int, j int, local int32) bool {
	state := stateOf(f)
	if state < 0 {
		return false
	}
	// Each block is come to with the variable of the loop as the statement found it, or with one of the numbers by
	// which the loop is left.
	seen := [2][]bool{make([]bool, len(f.Blocks)), make([]bool, len(f.Blocks))}
	type at struct{ block, left int }
	work, from := []at{{b, 0}}, j+1
	for i := 0; i < len(work); i++ {
		block, left := f.Blocks[work[i].block], work[i].left
		over := false
		for _, s := range block.Stmts[from:] {
			if s.Kind != StmtAssign || s.Dest.Global || len(s.Dest.Proj) > 0 {
				continue
			}
			if s.Dest.Root == state {
				if s.Rv != RvUse || s.A.Kind != OperandConst || s.A.Value.I.Uint64() == 0 {
					return true
				}
				left = 1
			}
			if s.Dest.Root == local {
				over = true
				break
			}
		}
		from = 0
		if over {
			continue
		}
		if block.Term.Kind == TermReturn && left == 0 && !f.left(b, j, func(code uint64) bool { return code != 0 }) {
			return true
		}
		next := block.Term.successors()
		if block.Term.Unwind != 0 {
			next = append(next, block.Term.Unwind)
		}
		for _, to := range next {
			if !seen[left][to] {
				seen[left][to] = true
				work = append(work, at{int(to), left})
			}
		}
	}
	return false
}

// Leaves reports whether the function around the loop returns where the body ends its turn in a block, by every number
// that the variable of the loop may have there. What the body led a borrow or a view to is not used from there on.
func (f Func) Leaves(b int) bool {
	return f.left(b, len(f.Blocks[b].Stmts), func(code uint64) bool { return code == LeavesReturning || code == LeavesBare })
}

// LeavesOnly reports whether the function around the loop returns by whatever block the body ends its turn in from a block on.
func (f Func) LeavesOnly(b int) bool {
	after, ends := behind(f, b), false
	for at, block := range f.Blocks {
		if (at == b || after[at]) && block.Term.Kind == TermReturn {
			if !f.Leaves(at) {
				return false
			}
			ends = true
		}
	}
	return ends
}

// ReturnsBehind returns the blocks in which a function has seen that it returns, because the body of a loop did: b is the
// block of the call that the loop is. Right behind the call the function compares the variable of the loop with
// one number after the other.
func (f Func) ReturnsBehind(b int) []int32 {
	out, _ := f.returnsBehind(b)
	return out
}

// returnsBehind is ReturnsBehind, with the numbers that the variable of the loop has in the blocks.
func (f Func) returnsBehind(b int) ([]int32, []int32) {
	out, codes := []int32{}, []int32{}
	state := int32(-1)
	at := f.Blocks[b].Term.Then
	for hops := 0; hops < len(f.Blocks); hops++ {
		block := f.Blocks[at]
		if block.Term.Kind == TermGoto {
			at = block.Term.Then
			continue
		}
		if block.Term.Kind != TermBranch || len(block.Stmts) == 0 || !block.Term.A.Reads() {
			break
		}
		last := block.Stmts[len(block.Stmts)-1]
		of, n := compared(last)
		if of < 0 || state >= 0 && of != state || !samePlace(last.Dest, block.Term.A.Place) {
			break
		}
		state = of
		if n == LeavesReturning || n == LeavesBare {
			out, codes = append(out, block.Term.Then), append(codes, n)
		}
		at = block.Term.Else
	}
	return out, codes
}

// asksOfReturns reports whether a function asks behind the call that ends a block of each way by which the bodies that
// the call is given make it return.
func (p *Program) asksOfReturns(f Func, b int) bool {
	_, asked := f.returnsBehind(b)
	for _, arg := range f.Blocks[b].Term.Args {
		s, ok := p.madeFor(f, arg)
		if !ok {
			continue
		}
		body := p.Funcs[s.Func]
		state := stateOf(body)
		for _, block := range body.Blocks {
			for _, in := range block.Stmts {
				if state < 0 || in.Kind != StmtAssign || in.Dest.Global || in.Dest.Root != state || in.Rv != RvUse || in.A.Kind != OperandConst {
					continue
				}
				code := int32(in.A.Value.I.Uint64())
				known := code != LeavesReturning && code != LeavesBare
				for _, n := range asked {
					known = known || n == code
				}
				if !known {
					return false
				}
			}
		}
	}
	return true
}

// left reports whether every number that the variable of the loop may have in front of a statement is one of some.
func (f Func) left(b int, j int, some func(code uint64) bool) bool {
	state := stateOf(f)
	if state < 0 {
		return false
	}
	from := make([][]int32, len(f.Blocks))
	for i, block := range f.Blocks {
		for _, to := range block.Term.successors() {
			from[to] = append(from[to], int32(i))
		}
		if to := block.Term.Unwind; to != 0 {
			from[to] = append(from[to], int32(i))
		}
	}
	seen := make([]bool, len(f.Blocks))
	work := []int32{int32(b)}
	for i := 0; i < len(work); i++ {
		stmts, said := f.Blocks[work[i]].Stmts, false
		if i == 0 {
			kept := []Stmt{}
			kept = append(kept, stmts[:j]...)
			stmts = kept
		}
		for k := len(stmts) - 1; k >= 0 && !said; k-- {
			s := stmts[k]
			if s.Kind != StmtAssign || s.Dest.Global || s.Dest.Root != state {
				continue
			}
			if s.Rv != RvUse || s.A.Kind != OperandConst || !some(s.A.Value.I.Uint64()) {
				return false
			}
			said = true
		}
		if said {
			continue
		}
		if work[i] == 0 {
			return false
		}
		for _, to := range from[work[i]] {
			if !seen[to] {
				seen[to] = true
				work = append(work, to)
			}
		}
	}
	return true
}

// KeepsWaiting reports whether the loop may have another turn after a `defer` statement of its body whose calls a
// local of the body stands for.
func (f Func) KeepsWaiting(holder int32) bool {
	for b, block := range f.Blocks {
		for j, s := range block.Stmts {
			if s.Kind == StmtAssign && s.Rv == RvDefer && !s.Dest.Global && s.Dest.Root == holder && f.GoesOn(b, j) {
				return true
			}
		}
	}
	return false
}

// LendsOnward returns the Lends of the body of a loop with what follows from its Leads: a call that waits since a turn before
// may be lent what one of them leads a slot to, where it is lent what is in the slot. What follows comes last.
func (f Func) LendsOnward() []Lead {
	out := []Lead{}
	out = append(out, f.Lends...)
	for _, lend := range f.Lends {
		if lend.Global || lend.From.Self || len(lend.From.Path) > 0 || !f.KeepsWaiting(int32(lend.Slot)) {
			continue
		}
		for _, lead := range f.Leads {
			if lead.Last || lead.Slot != lend.From.At {
				continue
			}
			lead.Slot, lead.Mut, lead.Returns, lead.Behind = lend.Slot, lend.Mut, false, false
			if !saidAlready(out, lead) {
				out = append(out, lead)
			}
		}
	}
	return out
}

// PutsOffAgain reports whether the body of a loop in a function puts off a call of the function with a number, and may
// have another turn after that, which may put it off again.
func (p Program) PutsOffAgain(f Func, call int32) bool {
	for _, block := range f.Blocks {
		for _, s := range block.Stmts {
			if s.Kind != StmtAssign || s.Rv != RvClosure || s.Func < 0 || int(s.Func) >= len(p.Funcs) || !p.Funcs[s.Func].Loop {
				continue
			}
			body := p.Funcs[s.Func]
			for b, in := range body.Blocks {
				for j, put := range in.Stmts {
					if put.Kind == StmtAssign && put.Rv == RvDefer && put.Func == call && body.GoesOn(b, j) {
						return true
					}
				}
			}
		}
	}
	return false
}

// BoundTo returns the number of the slot, among the captures of the body of a loop, whose borrow a
// variable of the body stands for where a turn begins, or -1. The body reads a slot nowhere else.
func BoundTo(f Func, local int32) int {
	slot := func(p Place) int {
		if p.Global || !p.Leads() || len(p.Proj) > 1 {
			return -1
		}
		for k := 0; k < int(f.Captures); k++ {
			if f.Params[k] == p.Root {
				return k
			}
		}
		return -1
	}
	for _, block := range f.Blocks {
		for _, s := range block.Stmts {
			if s.Dest.Global || s.Dest.Root != local || len(s.Dest.Proj) > 0 {
				continue
			}
			from := s.Base
			if s.Kind == StmtAssign && s.Rv == RvUse && s.A.Kind == OperandCopy && !s.A.Place.Global && len(s.A.Place.Proj) == 0 {
				// The bits of a window go by a temporary.
				for _, made := range block.Stmts {
					if made.Kind == StmtBorrow && !made.Dest.Global && made.Dest.Root == s.A.Place.Root && len(made.Dest.Proj) == 0 {
						from = made.Base
					}
				}
			} else if s.Kind != StmtBorrow {
				continue
			}
			if k := slot(from); k >= 0 {
				return k
			}
		}
	}
	return -1
}

// ReachedAround reports whether a deferred call of the body of a loop reaches an argument where it is, in what
// the body captured: a captured place, a field of one, or what a borrow refers to that the body has in
// a slot. It returns the number of the capture, or -1 for a package variable.
func ReachedAround(f Func, arg Arg) (int, bool) {
	o := arg.Value
	if o.Kind != OperandCopy || arg.Pass != PassRef && arg.Pass != PassInout {
		return 0, false
	}
	for _, step := range o.Place.Proj {
		if step.Kind != ProjField {
			return 0, false
		}
	}
	if o.Place.Global {
		return -1, true
	}
	for k := 0; k < int(f.Captures); k++ {
		if f.Params[k] == o.Place.Root {
			return k, true
		}
	}
	if k := BoundTo(f, o.Place.Root); k >= 0 {
		return k, true
	}
	return 0, false
}

// InFrame returns, by local, whether it may hold a function value that keeps what it captured in the frame
// of the function: one that borrows, made by the function itself.
func InFrame(p Program, f Func) []bool {
	out := make([]bool, len(f.Locals))
	T := p.Types
	marked := false
	for _, block := range f.Blocks {
		for _, s := range block.Stmts {
			if s.Kind == StmtAssign && s.Rv == RvClosure && !s.Flag && len(s.Args) > 0 && !s.Dest.Global {
				out[s.Dest.Root], marked = true, true
			}
		}
	}
	from := func(o Operand) bool {
		return o.Reads() && !o.Place.Global && out[o.Place.Root]
	}
	for marked {
		marked = false
		mark := func(to Place, is bool) {
			if is && !to.Global && !out[to.Root] && f.Locals[to.Root].Kind != LocalParam && T.HoldsFunc(f.Locals[to.Root].Type) {
				out[to.Root], marked = true, true
			}
		}
		for _, block := range f.Blocks {
			for _, s := range block.Stmts {
				if s.Kind != StmtAssign && s.Kind != StmtBorrow || s.Rv == RvDefer && s.Kind == StmtAssign {
					continue
				}
				is := from(s.A) || from(s.B) || s.usesBase() && !s.Base.Global && out[s.Base.Root]
				for _, arg := range s.Args {
					is = is || from(arg)
				}
				mark(s.Dest, is)
			}
			is := false
			for _, arg := range block.Term.Args {
				is = is || from(arg.Value)
			}
			for _, d := range block.Term.Dests {
				mark(d, is && !d.Global && f.Locals[d.Root].Dependent)
			}
		}
	}
	return out
}

// putsOff checks what a function says ahead of a loop of the calls that the body of the loop puts off.
func (v *verifier) putsOff() {
	f := v.f
	v.where = "signature"
	if f.Later != 0 {
		at := f.Later - 1
		if at < 0 || int(at) >= len(f.Locals) || f.Locals[at].Type != types.Int || f.Loop != f.Captured(at) || !f.Loop && f.Locals[at].Kind != LocalTemp && f.Locals[at].Kind != LocalVar {
			v.fail("the list of the deferred calls is no variable of the function around the loop")
			return
		}
	}
	for _, lead := range f.Lends {
		if !f.Loop || f.Later == 0 || lead.From.At < 0 || lead.From.At >= int(f.Captures) || lead.Slot < 0 || lead.Slot >= len(f.Locals) {
			v.fail("a deferred call is lent something that the body of a loop did not capture")
			return
		}
	}
	// Nothing needs to be said of a loop that control never comes to.
	runs := f.Entered()
	for b, block := range f.Blocks {
		for j, s := range block.Stmts {
			if !runs[b] || s.Kind != StmtAssign || s.Func < 0 || int(s.Func) >= len(v.p.Funcs) {
				continue
			}
			v.where = "b" + strconv.Itoa(b) + " statement " + strconv.Itoa(j)
			if s.Rv == RvDefer && f.Loop && f.Later == 0 {
				v.fail("the body of a loop puts a call off, and has no list to put it in")
			}
			if s.Rv != RvClosure || v.p.Funcs[s.Func].Later == 0 || !v.p.Funcs[s.Func].Loop {
				continue
			}
			body := v.p.Funcs[s.Func]
			passed := s.Passed()
			for k := 0; k < int(body.Captures) && k < len(passed); k++ {
				if o := passed[k].Value; body.Params[k] == body.Later-1 && (f.Later == 0 || !o.Reads() || !samePlace(o.Place, LocalPlace(f.Later-1))) {
					v.fail("the body of a loop puts calls off into another list than that of the function around the loop")
				}
			}
			for at, in := range body.Blocks {
				for i, call := range in.Stmts {
					if call.Kind != StmtAssign || call.Rv != RvDefer {
						continue
					}
					if body.GoesOn(at, i) {
						if !v.saidAhead(b, j, body, passed, call) {
							v.fail("nothing says ahead of the loop that " + body.Name + " puts off a call of " + v.p.Funcs[call.Func].Name)
						}
						continue
					}
					// The body may panic after it, and leaves the loop marked as running then.
					ways := []int32{1}
					ways = append(ways, body.LeavesBy(at, i)...)
					for _, code := range ways {
						if !v.saidBehind(s.Dest, body, passed, call, code) {
							v.fail("nothing says behind the loop that " + body.Name + " puts off a call of " + v.p.Funcs[call.Func].Name)
						}
					}
					if !v.saidOnPanic(s.Dest, body, passed, call) {
						v.fail("nothing says where a panic leaves the loop that " + body.Name + " puts off a call of " + v.p.Funcs[call.Func].Name)
					}
				}
			}
		}
	}
}

// saidAhead reports whether the function has a statement that says of a call what the body of a loop may put
// off, and from which control may go to the statement at a position, that makes the body.
func (v *verifier) saidAhead(b int, j int, body Func, passed []Arg, call Stmt) bool {
	for at, block := range v.f.Blocks {
		for i, s := range block.Stmts {
			if s.Kind == StmtAssign && s.Rv == RvDefer && s.Mut && s.Func == call.Func && v.sameAhead(body, passed, call, at, i, false) && v.f.Reaches([2]int{at, i}, [2]int{b, j}) {
				return true
			}
		}
	}
	return false
}

// saidBehind reports whether the function has a statement that says of a call what the body of a loop may put off, on
// the way out that the body leaves by when it gives the variable of the loop a number. held is the function value
// that the body is.
func (v *verifier) saidBehind(held Place, body Func, passed []Arg, call Stmt, code int32) bool {
	state := Place{}
	for k := 0; k < int(body.Captures); k++ {
		if body.Params[k] == stateOf(body) {
			state = passed[k].Value.Place
		}
	}
	next := []int32{}
	for _, t := range v.handedTo(held) {
		next = append(next, t.Then)
	}
	seen := make([]bool, len(v.f.Blocks))
	for i := 0; i < len(next); i++ {
		at := next[i]
		if seen[at] {
			continue
		}
		seen[at] = true
		block := v.f.Blocks[at]
		for j, s := range block.Stmts {
			if s.Kind == StmtAssign && s.Rv == RvDefer && s.Mut && s.Func == call.Func && v.sameAhead(body, passed, call, int(at), j, true) {
				return true
			}
		}
		switch block.Term.Kind {
		case TermGoto:
			next = append(next, block.Term.Then)
		case TermBranch:
			for _, s := range block.Stmts {
				if of, n := compared(s); of >= 0 && samePlace(LocalPlace(of), state) && block.Term.A.Reads() && samePlace(s.Dest, block.Term.A.Place) {
					if n != code {
						next = append(next, block.Term.Else)
					}
					if n == code || n == NoTurn {
						next = append(next, block.Term.Then)
					}
				}
			}
		}
	}
	return false
}

// handedTo returns the terminators that are given a function value.
func (v *verifier) handedTo(held Place) []Term {
	out := []Term{}
	for _, block := range v.f.Blocks {
		for _, arg := range block.Term.Args {
			if arg.Value.Reads() && samePlace(arg.Value.Place, held) {
				out = append(out, block.Term)
			}
		}
	}
	return out
}

// saidOnPanic reports whether the function has a statement that says of a call what the body of a loop may put off, on the
// way of a panic out of the loop, and runs the calls behind it.
func (v *verifier) saidOnPanic(held Place, body Func, passed []Arg, call Stmt) bool {
	for _, t := range v.handedTo(held) {
		if t.Unwind == 0 {
			return false
		}
		ways, said, runs := behind(v.f, int(t.Unwind)), false, false
		ways[t.Unwind] = true
		for b, block := range v.f.Blocks {
			for j, s := range block.Stmts {
				if !ways[b] || s.Kind != StmtAssign {
					continue
				}
				said = said || s.Rv == RvDefer && s.Mut && s.Func == call.Func && v.sameAhead(body, passed, call, b, j, true)
				runs = runs || s.Rv == RvRunDefers
			}
		}
		if !said || !runs {
			return false
		}
	}
	return true
}

// around returns the place of the function around a loop that is capture k of the body. begun says that the loop has begun:
// before it does, a variable that the body gives away is not in its slot yet.
func (v *verifier) around(body Func, passed []Arg, k int, begun bool) Place {
	place := passed[k].Value.Place
	if !begun && !place.Global && len(place.Proj) == 0 && v.f.Locals[place.Root].Slot && v.p.Types.Kind(body.Locals[body.Params[k]].Type) == types.KindOptional {
		for _, block := range v.f.Blocks {
			for _, s := range block.Stmts {
				if s.Kind == StmtAssign && s.Rv == RvBuild && samePlace(s.Dest, place) && len(s.Args) == 1 && s.Args[0].Reads() {
					return s.Args[0].Place
				}
			}
		}
		return place
	}
	if !v.p.Types.IsBorrow(body.Locals[body.Params[k]].Type) || !body.Locals[body.Params[k]].Ref {
		return place
	}
	for _, block := range v.f.Blocks {
		for _, s := range block.Stmts {
			if s.Kind == StmtBorrow && samePlace(s.Dest, place) {
				return s.Base // the borrow that was put into the slot
			}
		}
	}
	return place
}

// sameAhead reports whether what stands at a position says of a call what the body of a loop says of it: ahead of the
// loop, or, where begun is set, on a way out of it.
func (v *verifier) sameAhead(body Func, passed []Arg, call Stmt, b int, j int, begun bool) bool {
	stmts := v.f.Blocks[b].Stmts
	have := stmts[j].Passed()
	if len(have) != len(call.Args) {
		return false
	}
	for i, arg := range call.Passed() {
		k, reached := ReachedAround(body, arg)
		if !reached {
			if have[i].Value.Kind != OperandNone {
				return false
			}
			continue
		}
		at := arg.Value.Place
		if k >= 0 {
			from := v.around(body, passed, k, begun)
			at.Global, at.Root = from.Global, from.Root
			steps := []Proj{}
			steps = append(steps, from.Proj...)
			steps = append(steps, arg.Value.Place.Proj...)
			at.Proj = steps
		}
		if have[i].Pass != arg.Pass || have[i].Value.Kind != OperandCopy || !samePlace(have[i].Value.Place, at) {
			return false
		}
	}
	for _, lead := range body.Lends {
		if lead.Slot != int(call.Dest.Root) || SaysItself(v.p, body, call, lead) {
			continue
		}
		if lead.From.At < 0 || lead.From.At >= int(body.Captures) || lead.From.At >= len(passed) {
			return false // the body itself is told of that
		}
		place := LentBy(v.p, v.f, v.around(body, passed, lead.From.At, begun), lead)
		j++
		if j >= len(stmts) || stmts[j].Kind != StmtHeld || !stmts[j].Flag || stmts[j].Mut != lead.Mut || !samePlace(stmts[j].Dest, stmts[j-1].Dest) || !samePlace(stmts[j].Base, place) {
			return false
		}
	}
	return true
}

// SaysItself reports whether an argument of a call that the body of a loop puts off says what the call is lent already:
// it is what a borrow leads to that the call reaches in a slot. The function around the loop says of the call that it
// goes through the borrow, and not once more that it holds what is there.
func SaysItself(p Program, body Func, call Stmt, lead Lead) bool {
	if lead.Global || lead.From.Self || lead.Within || len(lead.From.Path) > 0 || p.Types.Kind(body.Locals[body.Params[lead.From.At]].Type) != types.KindBorrow {
		return false
	}
	for _, arg := range call.Passed() {
		if k, reached := ReachedAround(body, arg); reached && k == lead.From.At && (arg.Pass == PassInout || !lead.Mut) {
			return true
		}
	}
	return false
}

// LentBy returns what the body of a loop lends a call that it puts off, as the function around the loop names it,
// where place is what the body captured of it: a part of that, or what a view there borrows.
func LentBy(p Program, f Func, place Place, lead Lead) Place {
	for _, field := range lead.From.Path {
		place = Field(place, int(field))
	}
	if !lead.From.Self && p.Types.HoldsBorrow(PlaceType(p, f, place)) {
		return Lent(place)
	}
	return place
}
