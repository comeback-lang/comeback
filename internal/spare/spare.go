// Package spare hands a counted value over where a copy of it would be made only to let the
// original go.
//
// A string, a shared value and a channel are copied by counting one owner more, and each owner that
// ends is counted off again. Both are atomic operations, since the owners may be in several
// goroutines, and where the owners are on several processors each of them waits until the other
// processors have given the number up. So a pair that says nothing is worth taking out. Lowering
// writes many: what an expression made is copied into the variable that gets it, and ends with the
// statement; what a goroutine is given is copied into its function value, and the variable that
// held it for the statement ends right behind that.
//
// The pass looks for a statement or a call that copies a whole local x into a place of its own,
// behind which x ends at once, on every way there is. The value is moved there instead, and x does
// not end any more: whoever got it has the one owner that x was.
//
// At once means that nothing lies between the two that could tell the difference: no call, no
// other thing that is done by the program, no end of a value that runs a cleanup method. So no
// value ends earlier than it did, with one exception: what a function is given ends with the
// function, and no longer right behind its call. A type whose end can run a cleanup method is
// therefore left alone there, since the order of the cleanups is for the program to see.
//
// The pass runs when every check is done, on what drop elaboration made. So what cb shows with
// --emit-mir, and what is proved about it, is the plain form, in which a copy type is copied. What
// the pass makes is a program that the second net accepts as well, and it is asked again about
// every function that the pass has changed.
package spare

import (
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/types"
)

// Counts returns a program in which counted values are lent and handed over where they can be, and
// says for each function whether it was changed, and whether that depends on the rest of the program:
// a function has another form where one of its parameters is lent, or one of a function it calls.
func Counts(p mir.Program) (mir.Program, []bool, []bool) {
	left := alone(p)
	p, by := params(p, left)
	changed := make([]bool, len(p.Funcs))
	funcs := []mir.Func{}
	funcs = append(funcs, p.Funcs...)
	for i, f := range p.Funcs {
		changed[i] = by[i]
		if left[i] || f.Extern != "" || len(f.Blocks) == 0 {
			continue
		}
		s := prepared(p, f)
		f, is := lend(p, f, s.gives())
		if is {
			changed[i] = true
			s = prepared(p, f)
		}
		if some(s.may) && s.walk() {
			f.Blocks = s.blocks
			changed[i] = true
		}
		funcs[i] = f
	}
	p.Funcs = funcs
	return p, changed, by
}

// prepared returns what goes through a function.
func prepared(p mir.Program, f mir.Func) sparer {
	s := sparer{p: p, f: f, may: candidates(p, f), ways: make([]int, len(f.Blocks)), blocks: []mir.Block{}}
	s.blocks = append(s.blocks, f.Blocks...)
	s.countWays()
	return s
}

func some(list []bool) bool {
	for _, is := range list {
		if is {
			return true
		}
	}
	return false
}

// A sparer goes through one function.
type sparer struct {
	p mir.Program
	f mir.Func
	// may has the locals whose value may be handed over: see candidates.
	may []bool
	// ways is how many ways lead into each block.
	ways   []int
	blocks []mir.Block
}

// countWays counts the ways into each block. The way into the function is one.
func (s *sparer) countWays() {
	s.ways[0]++
	for _, b := range s.f.Blocks {
		for _, to := range mir.Successors(b.Term) {
			s.ways[to]++
		}
		if b.Term.Unwind != 0 {
			s.ways[b.Term.Unwind]++
		}
	}
}

// whole returns the local that a place is, all of it, or -1.
func whole(p mir.Place) int32 {
	if p.Global || len(p.Proj) != 0 {
		return -1
	}
	return p.Root
}

// candidates returns the locals whose value may be handed over: those that own a value of a copy
// type with a count in it, which the end of their scope or of the statement lets go, and from which
// nothing in the function borrows. Something that borrows would be left with what the new owner may
// have let go in the meantime.
func candidates(p mir.Program, f mir.Func) []bool {
	T := p.Types
	may := make([]bool, len(f.Locals))
	ends := make([]bool, len(f.Locals))
	for _, b := range f.Blocks {
		for _, s := range b.Stmts {
			if at := whole(s.Base); s.Kind == mir.StmtDrop && !s.Flag && at >= 0 {
				ends[at] = true
			}
		}
	}
	for i, l := range f.Locals {
		may[i] = ends[i] && !l.Ref && !l.Dependent && l.Holder == mir.NotHolder && T.IsCopy(l.Type) && T.NeedsDrop(l.Type) && !T.HoldsBorrow(l.Type)
	}
	if !some(may) {
		return may
	}
	for _, local := range f.Results {
		may[local] = false
	}
	for _, local := range f.Handed {
		may[local] = false
	}
	not := func(p mir.Place) {
		if !p.Global {
			may[p.Root] = false
		}
	}
	// lends reports whether what is written to a place may be a borrow of what was read for it.
	lends := func(d mir.Place) bool {
		if d.Global {
			return false
		}
		l := f.Locals[d.Root]
		return l.Ref || l.Dependent || l.Holder != mir.NotHolder || T.HoldsBorrow(l.Type)
	}
	for _, b := range f.Blocks {
		for _, s := range b.Stmts {
			switch s.Kind {
			case mir.StmtEnd, mir.StmtDrop, mir.StmtPrint:
				continue
			case mir.StmtAssign:
				if s.Rv == mir.RvClosure || s.Rv == mir.RvDefer {
					// A function value, or a call that waits, is lent what it was not given.
					for _, arg := range s.Passed() {
						if arg.Value.Reads() && arg.Pass != mir.PassCopy && arg.Pass != mir.PassMove {
							not(arg.Value.Place)
						}
					}
					continue
				}
				if !s.UsesBase() && !lends(s.Dest) {
					continue
				}
			}
			for _, place := range mir.ReadBy(s) {
				not(place)
			}
			not(s.Base)
		}
		borrows := false
		for _, d := range b.Term.Dests {
			borrows = borrows || lends(d)
		}
		for _, arg := range b.Term.Args {
			if arg.Value.Reads() && (arg.Pass == mir.PassInout || borrows && arg.Pass != mir.PassCopy) {
				not(arg.Value.Place)
			}
		}
	}
	return may
}

// walk goes through the function once and hands over what it can. It reports whether it changed
// anything.
func (s *sparer) walk() bool {
	changed := false
	for at := range s.blocks {
		for j := 0; j < len(s.blocks[at].Stmts); j++ {
			for _, o := range s.copied(s.blocks[at].Stmts[j]) {
				if s.hands(at, j, o) {
					changed = true
				}
			}
		}
		if s.calls(at) {
			changed = true
		}
	}
	return changed
}

// copied returns the operands of a statement whose value it copies into a place that owns it: 0 is
// A, 1 is B, and 2 and more are Args.
func (s *sparer) copied(st mir.Stmt) []int {
	out := []int{}
	if st.Kind != mir.StmtAssign || st.Binds() || !st.Dest.Global && s.f.Locals[st.Dest.Root].Dependent && len(st.Dest.Proj) == 0 {
		return out
	}
	switch st.Rv {
	case mir.RvUse, mir.RvNew, mir.RvShare:
		out = append(out, 0)
	case mir.RvInterface:
		if !st.Flag && !st.Mut {
			out = append(out, 0)
		}
	case mir.RvSend:
		out = append(out, 1)
	case mir.RvBuild:
		for i := range st.Args {
			out = append(out, 2+i)
		}
	case mir.RvClosure, mir.RvDefer:
		for i := range st.Args {
			if i < len(st.Passes) && st.Passes[i] == mir.PassCopy {
				out = append(out, 2+i)
			}
		}
	}
	return out
}

// operand returns the operand of a statement with a number: see copied.
func operand(st mir.Stmt, o int) mir.Operand {
	switch o {
	case 0:
		return st.A
	case 1:
		return st.B
	}
	return st.Args[o-2]
}

// given returns the local that an operand copies whole and that may be handed over, or -1. What an
// optional holds is all that it owns, and counts as the whole of it.
func (s *sparer) given(o mir.Operand) int32 {
	if o.Kind != mir.OperandCopy || o.Place.Global {
		return -1
	}
	at := o.Place.Root
	if !s.may[at] {
		return -1
	}
	steps := o.Place.Proj
	if len(steps) == 0 || len(steps) == 1 && steps[0].Kind == mir.ProjPayload && s.p.Types.Under(s.f.Locals[at].Type) == types.KindOptional {
		return at
	}
	return -1
}

// uses returns how often a list of places comes to a local.
func uses(places []mir.Place, local int32) int {
	n := 0
	for _, p := range places {
		if !p.Global && p.Root == local {
			n++
		}
		for _, step := range p.Proj {
			if step.Kind == mir.ProjIndex && step.Local == local {
				n++
			}
		}
	}
	return n
}

// leaving returns the local whose value operand o of statement j of a block copies, where that local
// ends at once behind the statement, and -1 otherwise.
func (s *sparer) leaving(at int, j int, o int) int32 {
	st := s.blocks[at].Stmts[j]
	x := s.given(operand(st, o))
	if x < 0 || uses(mir.ReadBy(st), x) != 1 || !st.Dest.Global && st.Dest.Root == x {
		return -1
	}
	if st.Rv == mir.RvSend && !s.p.Types.EndsQuietly(s.f.Locals[x].Type) {
		return -1 // whoever receives it may end it before the local would have
	}
	if !s.ends(at, j+1, x, 0) {
		return -1
	}
	return x
}

// hands hands over the value that operand o of statement j of a block copies, where the local it is
// in ends at once behind the statement. It reports whether it did.
func (s *sparer) hands(at int, j int, o int) bool {
	x := s.leaving(at, j, o)
	if x < 0 {
		return false
	}
	st := s.blocks[at].Stmts[j]
	s.strike(at, j+1, x)
	switch o {
	case 0:
		st.A.Kind = mir.OperandMove
	case 1:
		st.B.Kind = mir.OperandMove
	default:
		args := []mir.Operand{}
		args = append(args, st.Args...)
		args[o-2].Kind = mir.OperandMove
		st.Args = args
	}
	stmts := []mir.Stmt{}
	stmts = append(stmts, s.blocks[at].Stmts...)
	stmts[j] = st
	s.blocks[at].Stmts = stmts
	return true
}

// far is how many blocks behind a copy are looked at for the end of the original.
const far = 6

// ends reports whether a local ends at once behind statement from of a block, on every way there
// is: only quiet statements lie between, a check, and the start of a goroutine.
func (s *sparer) ends(at int, from int, x int32, depth int) bool {
	b := s.blocks[at]
	for k := from; k < len(b.Stmts); k++ {
		st := b.Stmts[k]
		if lets(st, x) {
			return true
		}
		if !s.quiet(st) || names(st, x) {
			return false
		}
	}
	if depth == far || uses(mir.ReadByTerm(b.Term), x) != 0 || uses(b.Term.Dests, x) != 0 {
		return false
	}
	if b.Term.Kind != mir.TermGoto && b.Term.Kind != mir.TermAssert && !s.begins(b.Term) {
		return false
	}
	for _, to := range nextOf(b.Term) {
		if !s.ends(int(to), 0, x, depth+1) {
			return false
		}
	}
	return true
}

// nextOf returns the blocks that a terminator leads to, with the one that a panic comes through last.
func nextOf(t mir.Term) []int32 {
	out := []int32{}
	out = append(out, mir.Successors(t)...)
	if t.Unwind != 0 {
		out = append(out, t.Unwind)
	}
	return out
}

// lets reports whether a statement lets go what a local holds, all of it.
func lets(st mir.Stmt, x int32) bool {
	return st.Kind == mir.StmtDrop && !st.Flag && whole(st.Base) == x
}

// names reports whether a statement has anything to do with a local.
func names(st mir.Stmt, x int32) bool {
	for _, local := range st.Locals {
		if local == x {
			return true
		}
	}
	return uses(mir.ReadBy(st), x) != 0 || st.Kind == mir.StmtAssign && !st.Dest.Global && st.Dest.Root == x
}

// begins reports whether a terminator starts a goroutine. That runs nothing of the program where it
// stands, and what the goroutine was given is no longer anybody else's.
func (s *sparer) begins(t mir.Term) bool {
	return t.Kind == mir.TermCall && s.p.Funcs[t.Func].Name == "runtime.start"
}

// strike takes out the statements that let go what a local holds, which ends has found behind
// statement from of a block.
func (s *sparer) strike(at int, from int, x int32) {
	b := s.blocks[at]
	for k := from; k < len(b.Stmts); k++ {
		if lets(b.Stmts[k], x) {
			stmts := []mir.Stmt{}
			stmts = append(stmts, b.Stmts[:k]...)
			stmts = append(stmts, b.Stmts[k+1:]...)
			s.blocks[at].Stmts = stmts
			return
		}
	}
	t := b.Term
	t.Then = s.without(t.Then, x)
	if t.Unwind != 0 {
		t.Unwind = s.without(t.Unwind, x)
	}
	s.blocks[at].Term = t
}

// quiet reports whether a statement does nothing that could tell whether a value which is about to
// end has ended already: it ends locals, frees what has no cleanup method anywhere in it, or makes
// a value for a local that holds none.
func (s *sparer) quiet(st mir.Stmt) bool {
	switch st.Kind {
	case mir.StmtEnd:
		return true
	case mir.StmtDrop:
		return s.p.Types.EndsQuietly(mir.PlaceType(s.p, s.f, st.Base))
	case mir.StmtAssign:
		if st.Drops || whole(st.Dest) < 0 {
			return false
		}
		switch st.Rv {
		case mir.RvUse, mir.RvUnary, mir.RvBinary, mir.RvBuild, mir.RvInterface, mir.RvNew, mir.RvShare, mir.RvClosure:
			return true
		}
	}
	return false
}

// leavingWith returns the local whose value a call is given a copy of as an argument, where that
// local ends at once behind the call, and -1 otherwise.
func (s *sparer) leavingWith(t mir.Term, arg mir.Arg) int32 {
	if t.Kind != mir.TermCall && t.Kind != mir.TermCallMethod && t.Kind != mir.TermCallValue || arg.Pass != mir.PassCopy {
		return -1
	}
	if t.Kind == mir.TermCall && s.p.Funcs[t.Func].Extern != "" {
		return -1 // what is outside of the program ends nothing
	}
	x := s.given(arg.Value)
	if x < 0 || uses(mir.ReadByTerm(t), x) != 1 || uses(t.Dests, x) != 0 || !s.p.Types.EndsQuietly(s.f.Locals[x].Type) {
		return -1
	}
	// Where the call is not known to come back there is still a block behind it.
	if !s.ends(int(t.Then), 0, x, 0) || t.Unwind != 0 && !s.ends(int(t.Unwind), 0, x, 0) {
		return -1
	}
	return x
}

// A gift is a value that leaves the local it is in as that local ends: to is the local that gets
// it, or -1 for any other place, and for a call. f is the function that is called where that is
// known, and at the place among its parameters, and f is -1 otherwise.
type gift struct{ from, to, f, at int32 }

// gives returns the values that walk would hand over.
func (s *sparer) gives() []gift {
	out := []gift{}
	for at, b := range s.blocks {
		for j, st := range b.Stmts {
			for _, o := range s.copied(st) {
				if x := s.leaving(at, j, o); x >= 0 {
					to := int32(-1)
					if st.Rv == mir.RvUse {
						to = whole(st.Dest)
					}
					out = append(out, gift{from: x, to: to, f: -1})
				}
			}
		}
		for i, arg := range b.Term.Args {
			if x := s.leavingWith(b.Term, arg); x >= 0 {
				g := gift{from: x, to: -1, f: -1}
				if b.Term.Kind == mir.TermCall {
					g.f, g.at = b.Term.Func, int32(i)
				}
				out = append(out, g)
			}
		}
	}
	return out
}

// calls hands over what the call at the end of a block is given a copy of, where the local that it
// is in ends at once behind the call: where it returns, and where a panic comes through it.
func (s *sparer) calls(at int) bool {
	t := s.blocks[at].Term
	changed := false
	for i, arg := range t.Args {
		x := s.leavingWith(t, arg)
		if x < 0 {
			continue
		}
		t.Then = s.without(t.Then, x)
		if t.Unwind != 0 {
			t.Unwind = s.without(t.Unwind, x)
		}
		args := []mir.Arg{}
		args = append(args, t.Args...)
		args[i].Value.Kind = mir.OperandMove
		t.Args = args
		s.blocks[at].Term = t
		changed = true
	}
	return changed
}

// without returns a block that is as another one, and does not let go what a local holds: neither
// itself nor the blocks behind it where that is done. It is that block itself where no other way
// leads there, and a copy of it otherwise.
func (s *sparer) without(at int32, x int32) int32 {
	if s.ways[at] > 1 {
		b := s.blocks[at]
		s.ways[at]--
		for _, to := range nextOf(b.Term) {
			s.ways[to]++
		}
		s.blocks = append(s.blocks, b)
		s.ways = append(s.ways, 1)
		at = int32(len(s.blocks) - 1)
	}
	s.strike(int(at), 0, x)
	return at
}
