package mir

import (
	"strconv"

	"github.com/comeback-lang/comeback/internal/types"
)

// An index into a slice or a string is safe only when it was compared with the length
// and no code of the program ran since: a call may make the slice shorter. Lowering
// computes what a statement needs first and checks each place right where it is used.
// This part of the verifier looks for one way of getting that wrong, in every program
// cb compiles: an index that a check guards somewhere in the function, used at a
// point where a call has run since its last check. It follows the checks along the
// control flow graph, and a check lives until the next call.
//
// It is a net, not a proof. It knows an index by its local or its constant and not
// by the slice it was compared with; it trusts the indices the compiler makes itself
// and no check guards, such as the counter of a loop over a slice; and it does not
// look at the bounds of windows or the positions of maps. What keeps a mistake of
// the compiler from becoming a read or a write outside a buffer is the second check
// the emitter adds at every use (see `within` in the package emit). This pass finds
// the mistake earlier, when the program is compiled, where a test can see it.

// facts is what is known at one point of a function.
type facts struct {
	top    bool    // nothing is known yet about this point: every check counts as made
	locals []bool  // for each local: it was checked as an index, and no call ran since
	consts []int64 // the constant indices that were checked, and no call ran since
}

func (f facts) hasConst(c int64) bool {
	for _, known := range f.consts {
		if known == c {
			return true
		}
	}
	return f.top
}

// meet returns what is known when control may come from either of two points, and
// whether that is less than a.
func meet(a facts, b facts) (facts, bool) {
	if b.top {
		return a, false
	}
	if a.top {
		locals := make([]bool, len(b.locals))
		copy(locals, b.locals)
		consts := []int64{}
		consts = append(consts, b.consts...)
		return facts{locals: locals, consts: consts}, true
	}
	changed := false
	for i := range a.locals {
		if a.locals[i] && !b.locals[i] {
			a.locals[i] = false
			changed = true
		}
	}
	kept := []int64{}
	for _, c := range a.consts {
		if b.hasConst(c) {
			kept = append(kept, c)
		} else {
			changed = true
		}
	}
	a.consts = kept
	return a, changed
}

// wholeLocal returns the local an operand copies as a whole, or -1.
func wholeLocal(o Operand) int32 {
	if o.Kind == OperandCopy && !o.Place.Global && len(o.Place.Proj) == 0 {
		return o.Place.Root
	}
	return -1
}

// fresh reports every use of an index whose check is missing or stale.
func (v *verifier) fresh() {
	f := v.f
	// The locals that are indices some check of this function guards. A local that
	// no check guards is an index the compiler made itself, such as the counter of
	// a loop over a slice.
	guarded := make([]bool, len(f.Locals))
	for _, b := range f.Blocks {
		if b.Term.Kind == TermAssert && b.Term.Panic == PanicIndex {
			if l := wholeLocal(b.Term.X); l >= 0 {
				guarded[l] = true
			}
		}
	}
	in := make([]facts, len(f.Blocks))
	for i := range in {
		in[i] = facts{top: true}
	}
	in[0] = facts{locals: make([]bool, len(f.Locals)), consts: []int64{}}
	for changed := true; changed; {
		changed = false
		for i, b := range f.Blocks {
			if in[i].top {
				continue
			}
			out, _ := meet(facts{top: true}, in[i])
			for _, s := range b.Stmts {
				if s.Kind == StmtAssign && s.Rv == RvRunDefers {
					// The deferred calls run code of the program.
					out = facts{locals: make([]bool, len(f.Locals)), consts: []int64{}}
				}
			}
			next := []int32{}
			switch b.Term.Kind {
			case TermGoto:
				next = append(next, b.Term.Then)
			case TermBranch, TermIs, TermFind:
				next = append(next, b.Term.Then, b.Term.Else)
			case TermSwitch:
				next = append(next, b.Term.Targets...)
			case TermCompare:
				// A comparison runs no code of the program.
				next = append(next, b.Term.Then)
			case TermCall, TermCallMethod, TermCallValue:
				out = facts{locals: make([]bool, len(f.Locals)), consts: []int64{}}
				next = append(next, b.Term.Then)
			case TermAssert:
				if b.Term.Panic == PanicIndex {
					if l := wholeLocal(b.Term.X); l >= 0 {
						out.locals[l] = true
					} else if b.Term.X.Kind == OperandConst {
						if c, ok := constIndex(b.Term.X); ok && !out.hasConst(c) {
							out.consts = append(out.consts, c)
						}
					}
				}
				next = append(next, b.Term.Then)
			}
			for _, s := range next {
				merged, less := meet(in[s], out)
				if less {
					in[s] = merged
					changed = true
				}
			}
		}
	}
	for i, b := range f.Blocks {
		if in[i].top {
			continue // no path leads here
		}
		cur := in[i]
		for j, s := range b.Stmts {
			v.where = "b" + strconv.Itoa(i) + " statement " + strconv.Itoa(j)
			if s.Kind == StmtHeld {
				continue // it names what the call before it was lent, and reaches nothing
			}
			v.usable(s.Dest, cur, guarded, s.Kind == StmtAssign || s.Kind == StmtSwap)
			// A case of a `select` that was taken empties the place that the choice looked
			// at, whose indices were checked where it was lent (see choices).
			v.usable(s.Base, cur, guarded, !b.sends(j))
			v.usableOperand(s.A, cur, guarded)
			v.usableOperand(s.B, cur, guarded)
			for _, arg := range s.Args {
				v.usableOperand(arg, cur, guarded)
			}
			if s.Kind == StmtAssign && s.Rv == RvRunDefers {
				// The deferred calls ran code of the program: no check holds any more.
				cur = facts{locals: make([]bool, len(f.Locals)), consts: []int64{}}
			}
		}
		v.where = "b" + strconv.Itoa(i) + " terminator"
		v.usableOperand(b.Term.A, cur, guarded)
		v.usableOperand(b.Term.X, cur, guarded)
		v.usableOperand(b.Term.Y, cur, guarded)
		for _, arg := range b.Term.Args {
			v.usableOperand(arg.Value, cur, guarded)
		}
	}
}

func (v *verifier) usableOperand(o Operand, known facts, guarded []bool) {
	if o.Reads() {
		v.usable(o.Place, known, guarded, true)
	}
}

// sends reports whether a statement takes out of an optional what a case of a `select` has sent.
func (b Block) sends(at int) bool {
	s := b.Stmts[at]
	if s.Kind != StmtAssign || s.Rv != RvReplace || s.Dest.Global {
		return false
	}
	for _, then := range b.Stmts[at+1:] {
		if then.Kind == StmtAssign && then.Rv == RvSent {
			return samePlace(then.A.Place, LocalPlace(s.Dest.Root))
		}
	}
	return false
}

// usable reports the indices of a place whose check is missing or stale. A slice held
// by a temporary of the compiler is exempt at its first step: no call can change it.
func (v *verifier) usable(place Place, known facts, guarded []bool, present bool) {
	if !present || len(place.Proj) == 0 {
		return
	}
	t := RootType(v.p, v.f, place)
	held := !place.Global && v.f.Locals[place.Root].Kind == LocalTemp && !v.f.Locals[place.Root].Ref
	for k, step := range place.Proj {
		kind := v.kind(t)
		if step.Kind == ProjIndex && (kind == types.KindSlice || kind == types.KindString) {
			switch {
			case step.Local >= 0:
				if guarded[step.Local] && !known.locals[step.Local] {
					v.fail("the index _" + strconv.Itoa(int(step.Local)) + " is used without a check since the last call")
				}
			case !(held && k == 0) && !known.hasConst(step.Const):
				v.fail("the index " + strconv.FormatInt(step.Const, 10) + " is used without a check since the last call")
			}
		}
		t = Step(v.p.Types, t, step)
	}
}
