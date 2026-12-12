package mir

import "strconv"

// The blocks a panic comes through. A terminator that may panic names the block to
// continue at when it does. Such a block is no part of what the function does when
// nothing goes wrong, and the verifier keeps the two apart:
//
//   - a block that a panic comes through only ends locals and frees what they own, by
//     their drop flags where it depends on the way, and then goes on unwinding or
//     continues in another block of that kind;
//   - nothing else jumps to such a block, and `resume` ends no other block.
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
			if (b.Term.Kind == TermGoto || b.Term.Kind == TermBranch) && !cleanup[b.Term.Then] {
				cleanup[b.Term.Then] = true
				changed = true
			}
			if b.Term.Kind == TermBranch && !cleanup[b.Term.Else] {
				cleanup[b.Term.Else] = true
				changed = true
			}
		}
	}
	for i, b := range f.Blocks {
		v.where = "b" + strconv.Itoa(i) + " terminator"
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
		if b.Term.Kind != TermResume && b.Term.Kind != TermGoto && !(b.Term.Kind == TermBranch && flagged(b.Term.A)) {
			v.fail("a block that a panic comes through does more than end locals and go on unwinding")
		}
		for j, s := range b.Stmts {
			sets := s.Kind == StmtAssign && s.Rv == RvUse && s.A.Kind == OperandConst && !s.Dest.Global && len(s.Dest.Proj) == 0 && isFlag[s.Dest.Root]
			runs := s.Kind == StmtAssign && s.Rv == RvRunDefers && j == 0
			if s.Kind != StmtEnd && s.Kind != StmtDrop && !sets && !runs {
				v.where = "b" + strconv.Itoa(i) + " statement " + strconv.Itoa(j)
				v.fail("a block that a panic comes through does more than end locals and go on unwinding")
			}
		}
	}
}
