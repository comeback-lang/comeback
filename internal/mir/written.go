package mir

import "github.com/comeback-lang/comeback/internal/types"

// Written finds the locals a function writes through: a local that stands for a place
// or holds the bits of a value, and that some statement assigns a part of, lends for
// writing or borrows for writing, and every local whose bits such a local was given.
//
// It is what tells a borrow that is written through from one that is only read, where
// the program does not say: a local borrow, and what a function literal captures.
//
// A function value that is lent to a call, to a function value or to a deferred call
// is called there, and a call may change what the function captured: lending it counts
// as writing through the local that holds it.
func Written(p Program, f Func) []bool {
	out := make([]bool, len(f.Locals))
	called := func(arg Arg) bool {
		return arg.Pass == PassLend && arg.Value.Reads() && p.Types.Under(arg.Value.Type) == types.KindFunc
	}
	mark := func(p Place) {
		if !p.Global && (f.Locals[p.Root].Dependent || f.Locals[p.Root].Ref) {
			out[p.Root] = true
		}
	}
	bits := func(p Place) bool {
		return !p.Global && len(p.Proj) == 0 && f.Locals[p.Root].Dependent && !f.Locals[p.Root].Ref
	}
	for _, block := range f.Blocks {
		for _, s := range block.Stmts {
			switch s.Kind {
			case StmtDelete, StmtClear:
				mark(s.Base)
			case StmtSwap:
				mark(s.Dest)
				mark(s.Base)
			case StmtBorrow:
				if s.Mut {
					mark(s.Base)
				}
			case StmtAssign:
				if !bits(s.Dest) && !(s.Binds() && len(s.Dest.Proj) == 0) {
					mark(s.Dest)
				}
				switch s.Rv {
				case RvCopy:
					if s.A.Reads() {
						mark(s.A.Place)
					}
				case RvReplace, RvMapEntry, RvMapTake:
					mark(s.Base)
				case RvWindow, RvMapKey, RvMapValue:
					if s.Mut {
						mark(s.Base)
					}
				case RvInterface, RvAs:
					// An interface value that is made to change a place.
					if s.Mut && s.A.Reads() {
						mark(s.A.Place)
					}
				case RvClosure, RvDefer:
					// A place that is lent to be written is written when the function
					// runs. A function value that is lent is called then, which needs
					// it alone.
					for _, arg := range s.Passed() {
						if (arg.Pass == PassInout && arg.Value.Reads()) || called(arg) {
							mark(arg.Value.Place)
						}
					}
				}
			}
		}
		t := block.Term
		for _, arg := range t.Args {
			if (arg.Pass == PassInout && arg.Value.Reads()) || called(arg) {
				mark(arg.Value.Place)
			}
		}
		for _, d := range t.Dests {
			if t.Kind != TermFind {
				mark(d)
			}
		}
		if t.Kind == TermFind && t.Mut && t.A.Reads() {
			mark(t.A.Place)
		}
		if t.Kind == TermCallValue && t.A.Reads() {
			// The call may change what the function captured.
			mark(t.A.Place)
		}
	}
	for changed := true; changed; {
		changed = false
		for _, block := range f.Blocks {
			for _, s := range block.Stmts {
				if s.Kind == StmtAssign && s.Rv == RvUse && s.A.Kind == OperandCopy && bits(s.Dest) && bits(s.A.Place) && out[s.Dest.Root] && !out[s.A.Place.Root] {
					out[s.A.Place.Root] = true
					changed = true
				}
			}
		}
	}
	return out
}
