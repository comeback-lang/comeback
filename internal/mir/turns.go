package mir

import (
	"strconv"

	"github.com/comeback-lang/comeback/internal/types"
)

// turns holds the deferred calls of a function to a rule on function values that borrow.
//
// What such a value holds lies in the frame, in one place for each statement that makes one, and
// a deferred call that is lent the value keeps the address of that place. The statement must not
// run again before the call does, unless it would write there what is there already.
func (v *verifier) turns() {
	for b, block := range v.f.Blocks {
		for _, s := range block.Stmts {
			if s.Kind != StmtAssign || s.Rv != RvDefer {
				continue
			}
			for k, o := range s.Args {
				if k < len(s.Passes) && s.Passes[k] == PassLend && wholeLocal(o) >= 0 && v.p.Types.Under(o.Type) == types.KindFunc {
					v.where = "b" + strconv.Itoa(b)
					v.keptWhereItWas(b, wholeLocal(o))
				}
			}
		}
	}
}

// keptWhereItWas follows a function value that a deferred call of block b is lent back to the
// statements that made it, and fails where one of them may run again and hold something else.
func (v *verifier) keptWhereItWas(b int, local int32) {
	// The blocks of the loop that the call is made in: those behind its block that lead back there.
	turn := behind(v.f, b)
	for i, later := range turn {
		turn[i] = later && behind(v.f, i)[b]
	}
	if !turn[b] {
		return
	}
	came := make([]bool, len(v.f.Locals))
	came[local] = true
	for changed := true; changed; {
		changed = false
		for _, block := range v.f.Blocks {
			for _, s := range block.Stmts {
				if s.Kind == StmtAssign && s.Rv == RvUse && !s.Dest.Global && len(s.Dest.Proj) == 0 && came[s.Dest.Root] {
					if from := wholeLocal(s.A); from >= 0 && !came[from] {
						came[from], changed = true, true
					}
				}
			}
		}
	}
	for i, block := range v.f.Blocks {
		if !turn[i] {
			continue
		}
		for _, s := range block.Stmts {
			if s.Kind != StmtAssign || s.Rv != RvClosure || s.Flag || s.Dest.Global || len(s.Dest.Proj) > 0 || !came[s.Dest.Root] {
				continue
			}
			for _, held := range s.Args {
				if held.Reads() && !v.onePlace(held.Place, turn) {
					v.fail("a deferred call is lent a function value in _" + strconv.Itoa(int(local)) + ", and what that holds may be written over before the call runs")
					return
				}
			}
		}
	}
}

// onePlace reports whether a place is the same one whenever one of some blocks finds it: no index
// that a local holds is on the way to it, and what the way starts at is a variable with a value of
// its own, or a borrow, a window or a temporary that none of the blocks fills.
func (v *verifier) onePlace(p Place, blocks []bool) bool {
	for _, step := range p.Proj {
		if step.Kind == ProjLent || step.Kind == ProjIndex && step.Local >= 0 {
			return false
		}
	}
	if p.Global {
		return true
	}
	root := v.f.Locals[p.Root]
	if root.Kind != LocalTemp && !root.Ref && !root.Dependent && !v.p.Types.HoldsBorrow(root.Type) {
		return true
	}
	fills := func(d Place) bool { return !d.Global && d.Root == p.Root }
	for b, block := range v.f.Blocks {
		if !blocks[b] {
			continue
		}
		for _, s := range block.Stmts {
			writes := s.Kind == StmtAssign || s.Kind == StmtBorrow || s.Kind == StmtHeld || s.Kind == StmtSwap
			if writes && fills(s.Dest) || s.Kind == StmtSwap && fills(s.Base) {
				return false
			}
		}
		for _, d := range block.Term.Dests {
			if fills(d) {
				return false
			}
		}
	}
	return true
}
