package own

import (
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/source"
)

// The body of a loop over a function may give a borrow of the function around the loop something to refer to, and put a
// call off that changes the same thing when it runs:
//
//	for i := range seq {
//		x := &xs[i]
//		last = Row{Key: x.key}
//		defer trim(&x)
//	}
//	return last
//
// The function around the loop is told that `last` borrows from `xs`, and that the call changes something in `xs`: it
// knows neither which element that is, nor whether it is one. The body does, so it compares the two where a turn ends, and
// says which borrows are undone so (mir.Func.Undone). Only of these the function around the loop asks whether one of
// them is still in use once the calls have run. The message on it stands in the body, where both are written.

// Undone returns the slots and the views of the function around the loop, by their numbers among what the body of the
// loop captured, that the body leads to something which a call that it puts off changes when it runs.
func Undone(p mir.Program, f mir.Func) []int32 {
	ls := borrows(p, f)
	return ls.undone()
}

// undone is Undone for a body whose loans are known.
func (ls *loans) undone() []int32 {
	is := make([]bool, ls.f.Captures)
	ls.undoing(func(x clash) {
		is[ls.f.CapturedAs(x.user)] = true
	})
	out := []int32{}
	for k, undone := range is {
		if undone {
			out = append(out, int32(k))
		}
	}
	return out
}

// undoing finds what the calls that the body of a loop puts off do to what a borrow of the function around the loop leads to
// by the end of a turn. The user of each clash is the slot, or the view.
func (ls *loans) undoing(each func(x clash)) {
	f := ls.f
	if !f.Loop || f.Later == 0 || len(f.Leads) == 0 || len(ls.list) == 0 {
		return
	}
	leaves, bound := ls.leaves()
	said := ls.p.SaidByBodies(f)
	windows := ls.windowsWritten()
	st := ls.nothing()
	for b, block := range f.Blocks {
		if !ls.reached[b] {
			continue
		}
		st.load(ls.in[b])
		for j, s := range block.Stmts {
			if s.Kind != mir.StmtAssign || s.Rv != mir.RvRunDefers {
				ls.step(&st, b, j)
				continue
			}
			for h, local := range ls.holders {
				k := f.CapturedAs(local)
				if k < 0 && leaves[b] && bound[h] {
					k = mir.BoundTo(f, local) // the function returns, and the borrow is not put back
				}
				if k < 0 || f.Locals[f.Params[k]].Out || !ls.slot(f.Params[k]) && !ls.p.LedView(f, f.Params[k]) {
					continue
				}
				for _, a := range ls.doneLate(&st, s.Args, k, int32(h), windows) {
					for id, l := range ls.list {
						if !st.has(int32(h), int32(id)) || l.kind == loanKeep || !conflicts(a, l) || ls.agreed(said, a.from, l.made) || ls.clearOfLoan(a, int32(id), b, j) {
							continue
						}
						each(clash{kind: clashLoan, acc: a, loan: int32(id), block: int32(b), stmt: int32(j), user: f.Params[k], atReturn: true})
						break
					}
				}
			}
			ls.step(&st, b, j)
		}
	}
}

// doneLate returns what the calls that a body puts off do when they run, but for what they do by the borrow itself
// that was captured as number k: the function around the loop may go on to use that after them. A loop inside of the body
// says of its own calls what they are lent. What a call is lent for writing from the statement on, it changes when it runs:
// an element, and what a window refers to (see windowsWritten). A loan that the borrow has as well, by its number user among
// the holders, is of a window that both were cut from, and the loans of their parts say whether they meet.
func (ls *loans) doneLate(st *held, calls []mir.Operand, k int, user int32, windows map[[2]int32]bool) []access {
	out := []access{}
	for _, use := range ls.keptLong(st, calls) {
		if at := use.acc.place; at.Global || ls.f.CapturedAs(at.Root) != k && mir.BoundTo(ls.f, at.Root) != k {
			out = append(out, use.acc)
		}
	}
	for _, arg := range calls {
		h := ls.whole(arg.Place)
		for id, l := range ls.list {
			if h < 0 || l.kind != loanExcl || !st.has(h, int32(id)) || st.has(user, int32(id)) {
				continue
			}
			s, told := ls.told(l.made)
			if !told && l.made > 0 {
				s, told = ls.stmtAt(int(l.made-1)>>16, int(l.made-1)&0xffff)
				told = told && (s.Kind == mir.StmtAssign && s.Rv == mir.RvDefer || windows[[2]int32{arg.Place.Root, int32(id)}]) && ls.f.CapturedAs(l.place.Root) != k && mir.BoundTo(ls.f, l.place.Root) != k
			}
			if told {
				out = append(out, access{place: l.place, cut: l.cut, how: accWrite, span: s.Span, from: l.made})
			}
		}
	}
	return out
}

// windowsWritten returns the loans of the windows that the deferred calls write, each by the local that stands for the call
// and the number of the loan. The borrow was taken before the `defer` statement, and only that says who writes.
func (ls *loans) windowsWritten() map[[2]int32]bool {
	out := map[[2]int32]bool{}
	st := ls.nothing()
	for b, block := range ls.f.Blocks {
		if !ls.reached[b] {
			continue
		}
		st.load(ls.in[b])
		for j, s := range block.Stmts {
			for i, arg := range s.Passed() {
				if !mir.LendsWindow(ls.p, s, i) {
					continue
				}
				h := ls.whole(arg.Value.Place)
				for id, l := range ls.list {
					if h >= 0 && l.kind == loanExcl && st.has(h, int32(id)) {
						out[[2]int32{s.Dest.Root, int32(id)}] = true
					}
				}
			}
			ls.step(&st, b, j)
		}
	}
	return out
}

// agreed reports whether two loans, by the statements that made them, are of a call that the body of a loop in this function
// puts off and of what that body led a borrow to, and the body has compared them. It has not where the loop runs again
// while the call waits: no turn knows of the calls that the turns of an earlier run put off.
func (ls *loans) agreed(said map[[2]int]mir.Said, a int32, b int32) bool {
	if a == 0 || b == 0 {
		return false
	}
	call, other := [2]int{int(a-1) >> 16, int(a-1) & 0xffff}, [2]int{int(b-1) >> 16, int(b-1) & 0xffff}
	first, is := said[call]
	second, too := said[other]
	if second.Slot < 0 {
		call = other
	}
	return is && too && ls.p.Agreed(first, second) && !ls.f.Reaches(call, call)
}

// usedBehind returns where a borrow that the body of a loop leads somewhere is used once the calls have run that the body
// puts off, for those that such a call undoes: by the body and the number of the borrow among what it captured. A body
// runs no calls, so what is used behind those of a loop inside of it is asked of the function around both: that one is
// followed first.
func usedBehind(p mir.Program) map[lateResult]source.Span {
	out := map[lateResult]source.Span{}
	order := []int{}
	for i, f := range p.Funcs {
		if !f.Loop {
			order = append(order, i)
		}
	}
	for n := 0; n < len(order); n++ {
		f := p.Funcs[order[n]]
		for _, block := range f.Blocks {
			for _, s := range block.Stmts {
				if s.Kind == mir.StmtAssign && s.Rv == mir.RvClosure && s.Func >= 0 && p.Funcs[s.Func].Loop {
					order = append(order, int(s.Func))
				}
			}
		}
		said, asked := p.SaidByBodies(f), false
		for b, block := range f.Blocks {
			for j := 0; j < len(block.Stmts) && len(said) > 0; j++ {
				x, is := said[[2]int{b, j}]
				asked = asked || is && x.Slot >= 0 && len(p.Funcs[x.Body].Undone) > 0
			}
		}
		if !asked {
			continue
		}
		ls := borrows(p, f)
		st := ls.nothing()
		for b, block := range f.Blocks {
			if len(ls.list) == 0 || !ls.reached[b] {
				continue
			}
			st.load(ls.in[b])
			for j, s := range block.Stmts {
				if s.Kind == mir.StmtAssign && s.Rv == mir.RvRunDefers {
					ls.behindCalls(out, said, order[n], &st, b, j)
				}
				ls.step(&st, b, j)
			}
		}
	}
	return out
}

// behindCalls is usedBehind for a position at which the deferred calls of a function run, or for the end of the turn of a
// body, by its number at: what that one captured is used behind the calls where the function around it uses it so, and
// what it returns for that function is.
func (ls *loans) behindCalls(out map[lateResult]source.Span, said map[[2]int]mir.Said, at int, st *held, b int, j int) {
	live, around := ls.after(b), map[int]source.Span{}
	for k := len(ls.f.Blocks[b].Stmts); k > j; k-- {
		ls.back(live, b, k)
	}
	for h, local := range ls.holders {
		if k := ls.f.CapturedAs(local); ls.f.Loop && k >= 0 && !ls.f.Locals[local].Out {
			use, used := out[lateResult{body: at, param: k}]
			live[h], around[h] = used, use
		}
	}
	for id, l := range ls.list {
		if l.made == 0 {
			continue
		}
		x, is := said[[2]int{int(l.made-1) >> 16, int(l.made-1) & 0xffff}]
		at := lateResult{body: int(x.Body), param: x.Slot}
		if _, known := out[at]; !is || known || x.Slot < 0 || ls.p.Agreed(x, mir.Said{Body: x.Body, Slot: -1}) || !ls.waitsOf(said, x.Body, st, ls.f.Blocks[b].Stmts[j].Args) {
			continue
		}
		for h := range ls.holders {
			if live[h] && st.has(int32(h), int32(id)) {
				if use, is := around[h]; is {
					out[at] = use
				} else if use, user, _ := ls.next(st, live, []int32{}, int32(id), b, j); user >= 0 {
					out[at] = use
				}
				break
			}
		}
	}
}

// waitsOf reports whether one of the calls that wait was put off by the body of a loop.
func (ls *loans) waitsOf(said map[[2]int]mir.Said, body int32, st *held, calls []mir.Operand) bool {
	for _, arg := range calls {
		h := ls.whole(arg.Place)
		for id, l := range ls.list {
			if h < 0 || l.made == 0 || !st.has(h, int32(id)) {
				continue
			}
			if x, is := said[[2]int{int(l.made-1) >> 16, int(l.made-1) & 0xffff}]; is && x.Slot < 0 && x.Body == body {
				return true
			}
		}
	}
	return false
}
