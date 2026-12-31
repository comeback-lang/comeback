package mir

import (
	"strconv"

	"github.com/comeback-lang/comeback/internal/types"
)

// The blocks a panic comes through. A terminator that may panic names the block to
// continue at when it does. Such a block is no part of what the function does when
// nothing goes wrong, and the verifier keeps the two apart:
//
//   - a block that a panic comes through only ends locals and frees what they own, by
//     their drop flags where it depends on the way, and then goes on unwinding or
//     continues in another block of that kind;
//   - nothing else jumps to such a block, and `resume` ends no other block;
//   - in a function that can stop a panic, such a block may ask whether one of the
//     deferred calls recovered it. Then the function goes on in a block of the other kind,
//     which does nothing but gather the results and return;
//   - before the deferred calls run, the results that they are handed through holders are
//     moved into those, as far as they hold a value;
//   - before that, such a block may say which calls the body of a loop over a function has put
//     off by then, on ways that no program goes (see NoTurn), and bind the borrows again there that these
//     calls use;
//   - before the deferred calls run, such a block may ask what the body of a loop over a function
//     handed over when it returned, by a switch on a local of Handed, and move what
//     that local holds on: into a result, since the deferred calls may read it, and
//     the function returns it if the panic is recovered.
//
// With that, what is true of a function that returns is not put in question by the
// blocks that run when it does not, and the passes that follow can treat the two
// apart.

// unwinding checks the blocks of one function that a panic comes through.
func (v *verifier) unwinding() {
	f := v.f
	isFlag := map[int32]bool{}
	for _, flag := range f.Flags {
		isFlag[flag.Local] = true
	}
	// flagged reports whether an operand reads a drop flag.
	flagged := func(o Operand) bool {
		return o.Kind == OperandCopy && !o.Place.Global && len(o.Place.Proj) == 0 && isFlag[o.Place.Root]
	}
	// ran has the locals that say whether a panic was recovered.
	ran := map[int32]bool{}
	for _, b := range f.Blocks {
		for _, s := range b.Stmts {
			if f.Stops && s.Kind == StmtAssign && s.Rv == RvRunDefers && !s.Dest.Global && len(s.Dest.Proj) == 0 && int(s.Dest.Root) < len(f.Locals) && f.Locals[s.Dest.Root].Type == types.Bool {
				ran[s.Dest.Root] = true
			}
		}
	}
	// asks reports whether a block ends by asking whether the panic was recovered.
	asks := func(b Block) bool {
		return b.Term.Kind == TermBranch && b.Term.A.Kind == OperandCopy && ran[wholeLocal(b.Term.A)]
	}
	handed := map[int32]bool{}
	for _, local := range f.Handed {
		handed[local] = true
	}
	// takes reports whether a block ends by asking what the body of a loop over a
	// function handed over.
	takes := func(b Block) bool {
		return b.Term.Kind == TermSwitch && handed[wholeLocal(b.Term.A)]
	}
	// hands reports whether a statement moves on what such a body handed over.
	hands := func(s Stmt) bool {
		from := s.Kind == StmtAssign && s.Rv == RvUse && (s.A.Kind == OperandCopy || s.A.Kind == OperandMove) && !s.A.Place.Global && handed[s.A.Place.Root]
		return from && !s.Dest.Global && len(s.Dest.Proj) == 0
	}
	// binds reports whether a statement of a block binds a borrow again that the body of a loop was handed in a slot, for
	// the calls that the blocks behind the next comparison say of.
	binds := func(b int, j int) bool {
		for _, s := range f.Blocks[b].Stmts[j:] {
			if of, n := compared(s); of >= 0 {
				return n == NoTurn
			}
			if s.Dest.Global || len(s.Dest.Proj) > 0 {
				return false
			}
			held := s.Kind == StmtBorrow && !s.Base.Global && len(s.Base.Proj) == 1 && crosses(s.Base) && v.p.Types.Kind(f.Locals[s.Base.Root].Type) == types.KindBorrow
			window := s.Kind == StmtAssign && s.Rv == RvUse && f.Locals[s.Dest.Root].Dependent && wholeLocal(s.A) >= 0 && f.Locals[wholeLocal(s.A)].Dependent
			if !held && !window {
				return false
			}
		}
		return false
	}
	// tells reports whether a statement of a block says of calls that the body of a loop put them off, or guards that.
	tells := func(b int, j int) bool {
		s := f.Blocks[b].Stmts[j]
		if of, n := compared(s); of >= 0 && n == NoTurn {
			return !s.Dest.Global && len(s.Dest.Proj) == 0 && f.Locals[s.Dest.Root].Kind == LocalTemp
		}
		_, held := f.AheadOf(b, j)
		return s.Kind == StmtAssign && s.Rv == RvDefer && s.Mut || s.Kind == StmtHeld && held || binds(b, j)
	}
	// guards reports whether a block ends by a branch into what no program runs.
	guards := func(b Block) bool {
		if b.Term.Kind != TermBranch || len(b.Stmts) == 0 {
			return false
		}
		last := b.Stmts[len(b.Stmts)-1]
		of, n := compared(last)
		return of >= 0 && n == NoTurn && b.Term.A.Kind == OperandCopy && samePlace(last.Dest, b.Term.A.Place)
	}
	cleanup := make([]bool, len(f.Blocks))
	for _, b := range f.Blocks {
		if b.Term.Unwind != 0 {
			cleanup[b.Term.Unwind] = true
		}
	}
	for changed := true; changed; {
		changed = false
		for i, b := range f.Blocks {
			if !cleanup[i] {
				continue
			}
			if takes(b) {
				for _, to := range b.Term.Targets {
					if !cleanup[to] {
						cleanup[to] = true
						changed = true
					}
				}
			}
			if (b.Term.Kind == TermGoto || b.Term.Kind == TermBranch && !asks(b)) && !cleanup[b.Term.Then] {
				cleanup[b.Term.Then] = true
				changed = true
			}
			if b.Term.Kind == TermBranch && !cleanup[b.Term.Else] {
				cleanup[b.Term.Else] = true
				changed = true
			}
		}
	}
	// runs reports whether a block runs the deferred calls as its statement j.
	runs := func(block int32, j int) bool {
		stmts := f.Blocks[block].Stmts
		return j >= 0 && j < len(stmts) && stmts[j].Kind == StmtAssign && stmts[j].Rv == RvRunDefers
	}
	// fills reports whether a statement gives a holder what a result holds, or leaves it
	// empty.
	fills := func(s Stmt) bool {
		whole := s.Kind == StmtAssign && !s.Dest.Global && len(s.Dest.Proj) == 0 && int(s.Dest.Root) < len(f.Locals)
		return whole && f.Locals[s.Dest.Root].Holder != NotHolder && (s.Rv == RvBuild || s.Rv == RvUse && s.A.Kind == OperandZero)
	}
	// clears reports whether a statement frees what no deferred literal took over.
	clears := func(s Stmt) bool {
		return fills(s) && s.Rv == RvUse && f.Locals[s.Dest.Root].Slot
	}
	// early has the blocks that a panic reaches before the deferred calls have run, which
	// is where the holders are filled: the blocks from which one that runs them is reached.
	early := make([]bool, len(f.Blocks))
	for changed := true; changed; {
		changed = false
		for i, b := range f.Blocks {
			if !cleanup[i] || early[i] {
				continue
			}
			for j := range b.Stmts {
				early[i] = early[i] || runs(int32(i), j) && !f.Loop // where nothing runs yet
			}
			if b.Term.Kind == TermGoto || b.Term.Kind == TermBranch && !asks(b) {
				early[i] = early[i] || early[b.Term.Then]
			}
			if b.Term.Kind == TermBranch && !asks(b) {
				early[i] = early[i] || early[b.Term.Else]
			}
			if takes(b) {
				for _, to := range b.Term.Targets {
					early[i] = early[i] || early[to]
				}
			}
			changed = changed || early[i]
		}
	}
	// held reports whether a block ends by the claim that a holder holds a value.
	held := func(b Block) bool {
		return b.Term.Kind == TermAssert && b.Term.Panic == PanicHeld
	}
	// back has the blocks that a function which stopped a panic goes on in.
	back := make([]bool, len(f.Blocks))
	for i, b := range f.Blocks {
		if cleanup[i] && asks(b) {
			back[b.Term.Then] = true
		}
	}
	for changed := true; changed; {
		changed = false
		for i, b := range f.Blocks {
			// The parameters are freed there, by their drop flags where it depends on
			// the way.
			branches := b.Term.Kind == TermBranch && flagged(b.Term.A)
			if back[i] && (b.Term.Kind == TermGoto || held(b) || branches) && !back[b.Term.Then] {
				back[b.Term.Then] = true
				changed = true
			}
			if back[i] && branches && !back[b.Term.Else] {
				back[b.Term.Else] = true
				changed = true
			}
		}
	}
	for i, b := range f.Blocks {
		v.where = "b" + strconv.Itoa(i) + " terminator"
		if back[i] && b.Term.Kind != TermGoto && b.Term.Kind != TermReturn && !held(b) && !(b.Term.Kind == TermBranch && flagged(b.Term.A)) {
			v.fail("a function that stopped a panic does more than return")
		}
		if b.Term.Kind == TermAssert && b.Term.Panic == PanicDeferred {
			if !runs(int32(i), len(b.Stmts)-1) {
				v.fail("a check of deferred calls that does not follow their run")
			}
			if b.Term.Unwind != 0 && early[b.Term.Unwind] {
				v.fail("a panic of a deferred call that leads to running the deferred calls again")
			}
		}
		if !cleanup[i] {
			if b.Term.Kind == TermResume {
				v.fail("a block that no panic comes through goes on unwinding")
			}
			next := []int32{}
			switch b.Term.Kind {
			case TermGoto, TermCall, TermCallMethod, TermCallValue, TermCompare, TermAssert:
				next = append(next, b.Term.Then)
			case TermBranch, TermIs, TermFind:
				next = append(next, b.Term.Then, b.Term.Else)
			case TermSwitch:
				next = append(next, b.Term.Targets...)
			}
			for _, to := range next {
				if cleanup[to] {
					v.fail("a jump into b" + strconv.Itoa(int(to)) + ", which a panic comes through")
				}
			}
			continue
		}
		if b.Term.Kind != TermResume && b.Term.Kind != TermGoto && !(b.Term.Kind == TermBranch && flagged(b.Term.A)) && !asks(b) && !((takes(b) || guards(b)) && early[i]) && !(guards(b) && f.Loop) {
			v.fail("a block that a panic comes through does more than end locals and go on unwinding")
		}
		// Until the deferred calls run, only the holders are filled, and what was left of a
		// result that a part was moved out of is freed.
		waits := early[i]
		for j, s := range b.Stmts {
			sets := s.Kind == StmtAssign && s.Rv == RvUse && s.A.Kind == OperandConst && !s.Dest.Global && len(s.Dest.Proj) == 0 && isFlag[s.Dest.Root]
			fine := sets || s.Kind == StmtDrop || !waits && (s.Kind == StmtEnd || clears(s)) || waits && (fills(s) || hands(s))
			fine = fine || (waits || f.Loop) && tells(i, j)
			if (waits || f.Loop) && runs(int32(i), j) {
				fine, waits = true, false
			}
			if !fine {
				v.where = "b" + strconv.Itoa(i) + " statement " + strconv.Itoa(j)
				v.fail("a block that a panic comes through does more than end locals and go on unwinding")
			}
		}
	}
}
