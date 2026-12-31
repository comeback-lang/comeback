package mir

import (
	"strconv"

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

// GoesOn reports whether the loop that a function is the body of may have another turn once a statement has run.
func (f Func) GoesOn(b int, j int) bool {
	for _, code := range f.LeavesBy(b, j) {
		if code == 0 {
			return true
		}
	}
	return false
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
		if p.Global || !p.Leads() {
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
	for b, block := range f.Blocks {
		for j, s := range block.Stmts {
			if s.Kind != StmtAssign || s.Func < 0 || int(s.Func) >= len(v.p.Funcs) {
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
			if s.Kind == StmtAssign && s.Rv == RvDefer && s.Mut && s.Func == call.Func && v.sameAhead(body, passed, call, at, i) && v.f.Reaches([2]int{at, i}, [2]int{b, j}) {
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
			if s.Kind == StmtAssign && s.Rv == RvDefer && s.Mut && s.Func == call.Func && v.sameAhead(body, passed, call, int(at), j) {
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
				said = said || s.Rv == RvDefer && s.Mut && s.Func == call.Func && v.sameAhead(body, passed, call, b, j)
				runs = runs || s.Rv == RvRunDefers
			}
		}
		if !said || !runs {
			return false
		}
	}
	return true
}

// around returns the place of the function around a loop that is capture k of the body.
func (v *verifier) around(body Func, passed []Arg, k int) Place {
	place := passed[k].Value.Place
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

// sameAhead reports whether what stands at a position ahead of a loop says of a call what the body says of it.
func (v *verifier) sameAhead(body Func, passed []Arg, call Stmt, b int, j int) bool {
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
			from := v.around(body, passed, k)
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
		if lead.Slot != int(call.Dest.Root) {
			continue
		}
		if lead.From.At < 0 || lead.From.At >= int(body.Captures) || lead.From.At >= len(passed) {
			return false // the body itself is told of that
		}
		place := LentBy(v.p, v.f, v.around(body, passed, lead.From.At), lead)
		j++
		if j >= len(stmts) || stmts[j].Kind != StmtHeld || !stmts[j].Flag || stmts[j].Mut != lead.Mut || !samePlace(stmts[j].Dest, stmts[j-1].Dest) || !samePlace(stmts[j].Base, place) {
			return false
		}
	}
	return true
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
