package mir

import (
	"strconv"
)

// A value with alternatives holds one of them at a time, and what one alternative
// holds must never be read as another: a slice read as a number, or the other way
// round, is a pointer the program made up. Lowering reaches what an alternative holds
// only behind the edge of the switch that found it. This part of the verifier checks
// that, in every program cb compiles: a place that goes through a ProjPayload is used
// only where its local is known to hold that alternative.
//
// A local is known to hold an alternative behind the edge of a TermSwitch for it, and
// after an RvBuild of that alternative into it. It stops being known when the local is
// assigned as a whole, when it receives the result of a call, and when a call gets the
// local itself to work on. Where two paths meet, what both know is known.
//
// An interface value is the same with types for alternatives: what it holds is read as
// a value of one type, through a ProjConcrete, only where its local is known to hold a
// value of that type. That is behind the edge of a TermIs for the type, and after an
// RvInterface that stored a value of the type in it. Here the number kept for a local
// is the type.
//
// As with indices, the emitter does not rest on this: it compares the tag again at
// every use (see `payload` in the package emit), and the type likewise (see
// `concrete`). This pass finds a mistake of the compiler earlier, when the program is
// compiled, where a test can see it.

// unknown is the tag of a local nothing is known about.
const unknown = -1

// tags is what is known at one point of a function: for each local, the alternative
// it holds, or unknown.
type tags struct {
	top    bool // nothing is known yet about this point: everything counts as known
	locals []int32
}

func noTags(n int) tags {
	locals := make([]int32, n)
	for i := range locals {
		locals[i] = unknown
	}
	return tags{locals: locals}
}

func (t tags) clone() tags {
	locals := make([]int32, len(t.locals))
	copy(locals, t.locals)
	return tags{top: t.top, locals: locals}
}

// join returns what is known when control may come from either of two points, and
// whether that is less than a.
func join(a tags, b tags) (tags, bool) {
	if b.top {
		return a, false
	}
	if a.top {
		return b.clone(), true
	}
	changed := false
	for i := range a.locals {
		if a.locals[i] != unknown && a.locals[i] != b.locals[i] {
			a.locals[i] = unknown
			changed = true
		}
	}
	return a, changed
}

// forget drops what is known about the local a place is, when the place is the whole
// local.
func forget(known tags, place Place) {
	if !place.Global && len(place.Proj) == 0 {
		known.locals[place.Root] = unknown
	}
}

// forgetRefs drops what is known about every local that stands for a place: the place
// may have changed.
func forgetRefs(known tags, f Func) {
	for i, l := range f.Locals {
		if l.Ref {
			lose(known, f, int32(i))
		}
	}
}

// lose drops what is known about a local that may have been written by another name. A
// holder that a deferred literal was handed goes on holding its value: nothing but the
// literal has it, and nothing there may empty it (kept).
func lose(known tags, f Func, local int32) {
	if l := f.Locals[local]; l.Ref && l.Holder != NotHolder && known.locals[local] == AltPresent {
		return
	}
	known.locals[local] = unknown
}

// after applies a statement to what is known. lent says, for each local, whether some
// statement of the function borrows it for writing, and through whether a local is
// one that such a borrow is kept in.
//
// A local that stands for a place is known to hold an alternative behind the switch
// on it, as any local is. This pass does not follow which place that is. So what is
// known of every such local is dropped at each write to anything but a temporary of
// the compiler, and at each call: only those can change a place of the program.
func after(known tags, s Stmt, f Func, lent []bool, through []bool) {
	if s.Kind == StmtBorrow && s.Mut && !s.Base.Global {
		// The local has a second name from here on: what it holds may change behind
		// the back of this pass. The place that a borrow leads to is no part of the
		// local which holds the borrow: it is one of those that the call was lent.
		if !s.Base.Leads() {
			lose(known, f, s.Base.Root)
		}
		return
	}
	if s.Kind == StmtAssign && (s.Rv == RvClosure || s.Rv == RvDefer) {
		// A function that is given a local to write may do so whenever it runs.
		for _, arg := range s.Passed() {
			if arg.Pass == PassInout && arg.Value.Reads() && !arg.Value.Place.Global {
				lose(known, f, arg.Value.Place.Root)
			}
		}
	}
	if s.Kind == StmtAssign && s.Rv == RvRunDefers {
		// The deferred calls run here, and write what they were given to write.
		for i := range lent {
			if lent[i] {
				lose(known, f, int32(i))
			}
		}
	}
	writes := s.Kind == StmtAssign || s.Kind == StmtDelete || s.Kind == StmtClear || s.Kind == StmtSwap
	if writes {
		targets := []Place{}
		switch {
		case s.Kind == StmtSwap || (s.Kind == StmtAssign && (s.Rv == RvReplace || s.Rv == RvPop)):
			targets = append(targets, s.Dest, s.Base)
		case s.Kind == StmtAssign:
			targets = append(targets, s.Dest)
		default:
			targets = append(targets, s.Base)
		}
		for _, target := range targets {
			// What a pointer or a shared value leads to lies outside the local that holds it.
			outside := false
			for _, step := range target.Proj {
				if step.Kind == ProjDeref || step.Kind == ProjShared {
					outside = true
				}
			}
			if outside || target.Global || f.Locals[target.Root].Kind != LocalTemp || f.Locals[target.Root].Ref {
				forgetRefs(known, f)
			}
		}
		// A write through a borrow may reach any local that is lent for writing.
		for _, place := range []Place{s.Dest, s.Base} {
			if !place.Global && int(place.Root) < len(through) && through[place.Root] {
				for i := range lent {
					if lent[i] {
						lose(known, f, int32(i))
					}
				}
			}
		}
	}
	if s.Kind == StmtSwap {
		forget(known, s.Dest)
		forget(known, s.Base)
		return
	}
	if s.Kind != StmtAssign {
		return
	}
	forget(known, s.Dest)
	if s.Rv == RvReplace {
		forget(known, s.Base)
	}
	if s.Rv == RvBuild && !s.Flag && !s.Dest.Global && len(s.Dest.Proj) == 0 {
		known.locals[s.Dest.Root] = s.Alt
	}
	if s.Rv == RvInterface && !s.Dest.Global && len(s.Dest.Proj) == 0 {
		known.locals[s.Dest.Root] = int32(s.A.Type)
	}
}

// borrowed finds the locals that some statement of a function borrows for writing, and
// the locals such borrows are kept in.
func borrowed(f Func) ([]bool, []bool) {
	lent, through := make([]bool, len(f.Locals)), make([]bool, len(f.Locals))
	for _, b := range f.Blocks {
		for _, s := range b.Stmts {
			if s.Kind == StmtBorrow && s.Mut && !s.Dest.Global {
				through[s.Dest.Root] = true
				if !s.Base.Global {
					lent[s.Base.Root] = true
				}
			}
			if s.Kind == StmtHeld && s.Mut && !s.Base.Global {
				// What the call lends is a part of this place.
				lent[s.Base.Root] = true
			}
			if s.Kind == StmtAssign && (s.Rv == RvClosure || s.Rv == RvDefer) {
				for _, arg := range s.Passed() {
					if arg.Pass == PassInout && arg.Value.Reads() && !arg.Value.Place.Global {
						lent[arg.Value.Place.Root] = true
					}
				}
			}
		}
	}
	return lent, through
}

// captures reports whether some function value or deferred call of a function was
// given a local to write.
func captures(f Func) bool {
	for _, b := range f.Blocks {
		for _, s := range b.Stmts {
			if s.Kind != StmtAssign || (s.Rv != RvClosure && s.Rv != RvDefer) {
				continue
			}
			for _, pass := range s.Passes {
				if pass == PassInout {
					return true
				}
			}
		}
	}
	return false
}

// alive reports every use of what an alternative holds at a point where the local is
// not known to hold that alternative.
func (v *verifier) alive() {
	f := v.f
	uses := false
	for _, l := range f.Locals {
		if Alternatives(v.p.Types, l.Type) > 0 || v.p.Types.IsDynamic(l.Type) {
			uses = true
		}
	}
	if !uses {
		return
	}
	in := make([]tags, len(f.Blocks))
	for i := range in {
		in[i] = tags{top: true}
	}
	in[0] = noTags(len(f.Locals))
	lent, through := borrowed(f)
	calls := captures(f)
	flow := func(to int32, out tags) bool {
		merged, less := join(in[to], out)
		if less {
			in[to] = merged
		}
		return less
	}
	for changed := true; changed; {
		changed = false
		for i, b := range f.Blocks {
			if in[i].top {
				continue
			}
			out := in[i].clone()
			for _, s := range b.Stmts {
				after(out, s, f, lent, through)
			}
			switch b.Term.Kind {
			case TermGoto, TermAssert:
				if local := wholeLocal(b.Term.X); b.Term.Kind == TermAssert && b.Term.Panic == PanicHeld && local >= 0 {
					out.locals[local] = AltPresent
				}
				changed = flow(b.Term.Then, out) || changed
			case TermBranch:
				changed = flow(b.Term.Then, out) || changed
				changed = flow(b.Term.Else, out) || changed
			case TermFind:
				for _, d := range b.Term.Dests {
					forget(out, d)
				}
				changed = flow(b.Term.Then, out) || changed
				changed = flow(b.Term.Else, out) || changed
			case TermIs:
				edge := out.clone()
				if local := wholeLocal(b.Term.A); local >= 0 {
					edge.locals[local] = int32(b.Term.Type)
				}
				changed = flow(b.Term.Then, edge) || changed
				changed = flow(b.Term.Else, out) || changed
			case TermCompare:
				for _, d := range b.Term.Dests {
					forget(out, d)
				}
				changed = flow(b.Term.Then, out) || changed
			case TermCall, TermCallMethod, TermCallValue:
				forgetRefs(out, f)
				if calls {
					// The call may run a function value of this function, which
					// writes what it was given to write.
					for k := range lent {
						if lent[k] {
							lose(out, f, int32(k))
						}
					}
				}
				for _, arg := range b.Term.Args {
					if arg.Pass == PassInout && arg.Value.Kind == OperandCopy {
						forget(out, arg.Value.Place)
						if !arg.Value.Place.Global && through[arg.Value.Place.Root] {
							// The callee writes through a borrow that the function keeps.
							for k := range lent {
								if lent[k] {
									lose(out, f, int32(k))
								}
							}
						}
					}
				}
				for _, d := range b.Term.Dests {
					forget(out, d)
				}
				changed = flow(b.Term.Then, out) || changed
			case TermSwitch:
				local := wholeLocal(b.Term.A)
				for alt, target := range b.Term.Targets {
					edge := out.clone()
					if local >= 0 && Alternatives(v.p.Types, b.Term.A.Type) > 0 {
						edge.locals[local] = int32(alt)
					}
					changed = flow(target, edge) || changed
				}
			}
		}
	}
	for i, b := range f.Blocks {
		if in[i].top {
			continue // no path leads here
		}
		known := in[i].clone()
		for j, s := range b.Stmts {
			v.where = "b" + strconv.Itoa(i) + " statement " + strconv.Itoa(j)
			if s.Kind == StmtAssign {
				v.held(s.Dest, known)
			}
			if s.Kind == StmtAssign && s.Rv == RvAs && s.Flag && s.A.Reads() && !s.A.Place.Global && len(s.A.Place.Proj) == 0 {
				// The test that the statement relies on was made, for this very type.
				if to := PlaceType(v.p, f, s.Dest); known.locals[s.A.Place.Root] != int32(to) {
					v.fail("_" + strconv.Itoa(int(s.A.Place.Root)) + " is taken as a " + v.name(to) + ", which it is not known to have the methods of here")
				}
			}
			v.held(s.Base, known)
			v.heldOperand(s.A, known)
			v.heldOperand(s.B, known)
			for _, arg := range s.Args {
				v.heldOperand(arg, known)
			}
			after(known, s, f, lent, through)
		}
		v.where = "b" + strconv.Itoa(i) + " terminator"
		v.heldOperand(b.Term.A, known)
		v.heldOperand(b.Term.X, known)
		v.heldOperand(b.Term.Y, known)
		for _, arg := range b.Term.Args {
			v.heldOperand(arg.Value, known)
		}
	}
}

func (v *verifier) heldOperand(o Operand, known tags) {
	if o.Reads() {
		v.held(o.Place, known)
	}
}

// held reports a place that reaches what an alternative holds where its local is not
// known to hold that alternative.
func (v *verifier) held(place Place, known tags) {
	if len(place.Proj) == 0 || place.Global {
		return
	}
	if place.Proj[0].Kind == ProjConcrete {
		if known.locals[place.Root] != int32(place.Proj[0].Type) {
			v.fail("_" + strconv.Itoa(int(place.Root)) + " is used as a value of the type " + v.name(place.Proj[0].Type) + ", which it is not known to hold here")
		}
		return
	}
	if place.Proj[0].Kind != ProjPayload {
		return
	}
	if known.locals[place.Root] != place.Proj[0].Field {
		name := AltName(v.p.Types, v.f.Locals[place.Root].Type, int(place.Proj[0].Field))
		v.fail("_" + strconv.Itoa(int(place.Root)) + " is used as its alternative " + name + ", which it is not known to hold here")
	}
}
