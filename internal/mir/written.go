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
//
// One that is lent to a parameter which only reads it is not called: see OnlyRead.
//
// The result of a call that lends a place is written through where the local that is bound
// to that place is.
func Written(p Program, f Func) []bool {
	out := make([]bool, len(f.Locals))
	eachWrite(p, f, func(w Write) {
		if p := w.Place; !p.Global && (f.Locals[p.Root].Dependent || f.Locals[p.Root].Ref || p.Leads()) {
			out[p.Root] = true
		}
	})
	for changed := true; changed; {
		changed = false
		for _, block := range f.Blocks {
			for _, s := range block.Stmts {
				if s.Kind == StmtAssign && s.Rv == RvUse && s.A.Kind == OperandCopy && holdsBits(f, s.Dest) && holdsBits(f, s.A.Place) && out[s.Dest.Root] && !out[s.A.Place.Root] {
					out[s.A.Place.Root] = true
					changed = true
				}
			}
		}
	}
	return out
}

// holdsBits reports whether a place is the whole of a local that holds the bits of a value
// which something else owns.
func holdsBits(f Func, p Place) bool {
	return !p.Global && len(p.Proj) == 0 && f.Locals[p.Root].Dependent && !f.Locals[p.Root].Ref
}

// A Write is a place that a function stores in, changes where it is, or lends to be written:
// the block and the position of the statement, minus one for the terminator. Arg is the
// position among the arguments of a place that is lent as one, and minus one for every other.
// Inside is set where the place itself keeps its value, and what it leads to is written: an
// element of a slice, or an entry of a map.
type Write struct {
	Block  int
	Stmt   int
	Place  Place
	Arg    int
	Inside bool
}

// Writes returns every Write of a function, in the order of its blocks.
func Writes(p Program, f Func) []Write {
	out := []Write{}
	eachWrite(p, f, func(w Write) { out = append(out, w) })
	return out
}

// eachWrite calls see for every Write of a function. A local that is given something to stand
// for, or the bits of a value, is not written by that.
func eachWrite(p Program, f Func, see func(w Write)) {
	called := func(arg Arg) bool {
		return arg.Pass == PassLend && arg.Value.Reads() && Mutates(p, f, arg.Value)
	}
	for i, block := range f.Blocks {
		at := 0
		mark := func(place Place) {
			see(Write{Block: i, Stmt: at, Place: place, Arg: -1})
		}
		inside := func(place Place) {
			see(Write{Block: i, Stmt: at, Place: place, Arg: -1, Inside: true})
		}
		for j, s := range block.Stmts {
			at = j
			switch s.Kind {
			case StmtDelete:
				inside(s.Base)
			case StmtClear:
				inside(s.Base)
				inside(Filled(f, s.Base))
			case StmtSwap:
				mark(s.Dest)
				mark(s.Base)
			case StmtBorrow:
				if s.Mut {
					mark(s.Base)
				}
			case StmtAssign:
				if !holdsBits(f, s.Dest) && !(s.Binds() && len(s.Dest.Proj) == 0) {
					mark(s.Dest)
				}
				switch s.Rv {
				case RvCopy:
					if s.A.Reads() {
						inside(s.A.Place)
						inside(Filled(f, s.A.Place))
					}
				case RvReplace, RvPop:
					mark(s.Base)
				case RvMapEntry, RvMapTake:
					inside(s.Base)
				case RvWindow, RvMapKey, RvMapValue:
					if s.Mut {
						inside(s.Base)
					}
				case RvBuild:
					// A function that is lent inside an optional is called there.
					for _, o := range LendsCalled(p, f, s) {
						mark(o.Place)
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
					for k, arg := range s.Passed() {
						if (arg.Pass == PassInout && arg.Value.Reads()) || LendsWindow(p, s, k) || (called(arg) && !OnlyReadHeld(p, s, k)) {
							see(Write{Block: i, Stmt: at, Place: arg.Value.Place, Arg: k})
						}
					}
				}
			}
		}
		at = -1
		t := block.Term
		for k, arg := range t.Args {
			if (arg.Pass == PassInout && arg.Value.Reads()) || (called(arg) && !OnlyRead(p, t, k)) {
				see(Write{Block: i, Stmt: at, Place: arg.Value.Place, Arg: k, Inside: p.Types.Under(arg.Value.Type) == types.KindSlice && !lentWhole(p, t, k)})
			}
		}
		for _, d := range t.Dests {
			if t.Kind != TermFind {
				mark(d)
			}
		}
		if t.Kind == TermFind && t.Mut && t.A.Reads() {
			inside(t.A.Place)
		}
		if t.Kind == TermCallValue && t.A.Reads() && Mutates(p, f, t.A) {
			// The call may change what the function captured.
			mark(t.A.Place)
		}
	}
}

// lentWhole reports whether argument k of a call goes to a parameter that is declared `inout var`:
// the variable of the caller, which owns its slice. Without the word a slice is lent as a window.
func lentWhole(p Program, t Term, k int) bool {
	T := p.Types
	switch t.Kind {
	case TermCall:
		if int(t.Func) < 0 || int(t.Func) >= len(p.Funcs) {
			return true
		}
		callee := p.Funcs[t.Func]
		return k >= len(callee.Params) || callee.Locals[callee.Params[k]].Whole
	case TermCallMethod:
		if k == 0 || len(t.Args) == 0 {
			return true
		}
		iface := T.Underlying(t.Args[0].Value.Type)
		if T.Kind(iface) != types.KindInterface || int(t.Slot) < 0 || int(t.Slot) >= T.NumIMethods(iface) {
			return true
		}
		sig := T.IMethod(iface, int(t.Slot)).Sig
		return k-1 >= T.Count(sig) || T.ParamWhole(sig, k-1)
	case TermCallValue:
		sig := T.Underlying(t.A.Type)
		return T.Kind(sig) != types.KindFunc || k >= T.Count(sig) || T.ParamWhole(sig, k)
	}
	return true
}

// Filled returns the place whose elements `copy` or `clear` writes, for the place that it
// is given. In `copy(xs[1:], xs)` it is given a window that is made for the call alone.
// MIR does not mark that window as one to write through, since the source may be the same
// slice, so whoever asks what the statement writes asks for the place behind it: `xs`. For
// every other place the answer is the place itself.
func Filled(f Func, given Place) Place {
	place, _, _ := FilledFrom(f, given)
	return place
}

// FilledFrom is Filled with the bounds of the window that was made of that place, or two operands
// of no kind where none was. What is written lies between the two.
func FilledFrom(f Func, given Place) (Place, Operand, Operand) {
	low, high := Operand{}, Operand{}
	for range f.Locals {
		from, a, b, found := windowOf(f, given)
		if !found {
			break
		}
		given, low, high = from, a, b
	}
	return given, low, high
}

// windowOf returns the place that a window was made of and its bounds, where a local that the
// compiler made holds the window and nothing else.
func windowOf(f Func, held Place) (Place, Operand, Operand, bool) {
	from, low, high, times := Place{}, Operand{}, Operand{}, 0
	if held.Global || len(held.Proj) != 0 || f.Locals[held.Root].Kind != LocalTemp {
		return from, low, high, false
	}
	for _, block := range f.Blocks {
		for _, s := range block.Stmts {
			if (s.Kind != StmtAssign && s.Kind != StmtBorrow) || s.Dest.Global || s.Dest.Root != held.Root {
				continue
			}
			switch {
			case len(s.Dest.Proj) != 0:
				return from, low, high, false
			case s.Kind == StmtBorrow:
				from = s.Base
			case s.Rv == RvWindow:
				from, low, high = s.Base, s.A, s.B
			case s.Rv == RvUse && s.A.Kind == OperandCopy:
				from = s.A.Place
			default:
				return from, low, high, false
			}
			times++
		}
	}
	return from, low, high, times == 1
}

// OnlyRead reports whether argument k of a call goes to a parameter that only reads
// what it is lent: a function that is lent to it is not called by the one that takes
// it, so the lend is a read of the place that holds the function, and needs it no more
// alone than any other read does.
//
// Such a parameter is the receiver of a method on a function type in the default mode,
// and a parameter of an instance that its template declares with a type parameter: the
// body was checked with the value as one that is never called. For a call of a
// function the parameter itself says so; for a call through a function value or an
// interface value the type of what is called says it (types.Reading).
func OnlyRead(p Program, t Term, k int) bool {
	T := p.Types
	switch t.Kind {
	case TermCall:
		if int(t.Func) < 0 || int(t.Func) >= len(p.Funcs) {
			return false
		}
		callee := p.Funcs[t.Func]
		return k < len(callee.Params) && callee.Locals[callee.Params[k]].ReadOnly
	case TermCallMethod:
		if k == 0 || len(t.Args) == 0 {
			return false
		}
		iface := T.Underlying(t.Args[0].Value.Type)
		if T.Kind(iface) != types.KindInterface || int(t.Slot) < 0 || int(t.Slot) >= T.NumIMethods(iface) {
			return false
		}
		sig := T.IMethod(iface, int(t.Slot)).Sig
		return k-1 < T.Count(sig) && T.ParamReads(sig, k-1)
	case TermCallValue:
		sig := T.Underlying(t.A.Type)
		return T.Kind(sig) == types.KindFunc && k < T.Count(sig) && T.ParamReads(sig, k)
	}
	return false
}

// LendsWindow reports whether value k that a deferred call is given is a window which the call has by its bits, and writes
// through (see Local.Borrow).
func LendsWindow(p Program, s Stmt, k int) bool {
	if s.Kind != StmtAssign || s.Rv != RvDefer || int(s.Func) < 0 || int(s.Func) >= len(p.Funcs) || !s.Args[k].Reads() {
		return false
	}
	callee := p.Funcs[s.Func]
	return k < len(callee.Params) && callee.Locals[callee.Params[k]].lentWindow()
}

// OnlyReadHeld reports the same of value k that a function value or a deferred call is
// given (RvClosure, RvDefer): the function behind the statement takes it in a
// parameter that only reads it. For a deferred call that is the function the compiler
// writes to hold the call, whose parameters say what the call itself says.
func OnlyReadHeld(p Program, s Stmt, k int) bool {
	if int(s.Func) < 0 || int(s.Func) >= len(p.Funcs) {
		return false
	}
	callee := p.Funcs[s.Func]
	return k >= 0 && k < len(callee.Params) && callee.Locals[callee.Params[k]].ReadOnly
}
