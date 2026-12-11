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

// after applies a statement to what is known.
func after(known tags, s Stmt) {
	if s.Kind != StmtAssign {
		return
	}
	forget(known, s.Dest)
	if s.Rv == RvBuild && !s.Dest.Global && len(s.Dest.Proj) == 0 {
		known.locals[s.Dest.Root] = s.Alt
	}
	if s.Rv == RvInterface && !s.Dest.Global && len(s.Dest.Proj) == 0 {
		known.locals[s.Dest.Root] = int32(s.A.Type)
	}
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
				after(out, s)
			}
			switch b.Term.Kind {
			case TermGoto, TermAssert:
				changed = flow(b.Term.Then, out) || changed
			case TermBranch:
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
			case TermCall, TermCallMethod:
				for _, arg := range b.Term.Args {
					if arg.Ref && arg.Value.Kind == OperandCopy {
						forget(out, arg.Value.Place)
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
					if local >= 0 {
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
			v.held(s.Base, known)
			v.heldOperand(s.A, known)
			v.heldOperand(s.B, known)
			for _, arg := range s.Args {
				v.heldOperand(arg, known)
			}
			after(known, s)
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
	if o.Kind == OperandCopy {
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
