package mir

import (
	"strconv"

	"github.com/comeback-lang/comeback/internal/types"
)

// Who owns what. A value of a move type has one owner, and every other name for it is
// a loan. The checker decides which is which, lowering writes it down, and this part of
// the verifier holds every program cb compiles to four rules that follow from it, so
// that a mistake in either is found when the program is compiled:
//
//  1. A value of a move type is never copied where it is stored. A place that keeps a
//     value gets it by a move; a copy of a move type is only ever read, or lent.
//  2. A value that is only lent stays lent. The bits a dependent local holds go to
//     another dependent local or to a call that borrows them, and nowhere else, and
//     nothing is moved out of a local that borrows, out of an element, or out of a
//     package variable.
//  3. Nothing is written through a borrow that was made for reading: a local that
//     stands for a place, or holds a window, is written through only where every
//     statement that may have given it what it stands for there lent it for writing.
//  4. A package variable is written only by the functions that run before main.
//  5. A slice that a function is lent for writing keeps its length and its storage:
//     the parameter is a window of the caller's slice, and only elements are written
//     through it. The ownership checker lets a caller lend a slice that a loop holds
//     on the strength of this. A parameter that is declared `inout var` is the one
//     exception: it stands for a variable of the caller that owns its slice, and what
//     is lent to it is held to that in lent.go.
//
// The passes that follow lowering rest on these: the ownership checker takes a move for
// the end of an owner and a borrow for the start of a loan, and frees are put where
// owners die. A copy of a move type that slipped through would be a second owner, and
// what it holds would be freed twice.

// isBits reports whether a place is a whole local that holds the bits of a value it
// does not own.
func (v *verifier) isBits(p Place) bool {
	return !p.Global && len(p.Proj) == 0 && v.f.Locals[p.Root].Dependent && !v.f.Locals[p.Root].Ref
}

// moves reports whether a type is a move type.
func (v *verifier) moves(t types.Type) bool {
	return t != types.Invalid && !v.p.Types.IsCopy(t)
}

// samePlace reports whether two places are written alike.
func samePlace(a Place, b Place) bool {
	if a.Global != b.Global || a.Root != b.Root || len(a.Proj) != len(b.Proj) {
		return false
	}
	for i := range a.Proj {
		if a.Proj[i] != b.Proj[i] {
			return false
		}
	}
	return true
}

// taken checks an operand that moves a value out of a place: the place is one that can
// be left without a value.
func (v *verifier) taken(o Operand) {
	if o.Kind != OperandMove {
		return
	}
	switch {
	case o.Place.Global:
		v.fail("a value is moved out of a package variable")
		return
	case v.f.Locals[o.Place.Root].Ref || v.f.Locals[o.Place.Root].Dependent:
		v.fail("a value is moved out of _" + strconv.Itoa(int(o.Place.Root)) + ", which only borrows it")
		return
	}
	for _, step := range o.Place.Proj {
		if step.Kind == ProjIndex {
			v.fail("a value is moved out of an element")
			return
		}
	}
}

// stored checks an operand whose value is kept: in a place, in a value that is built,
// on the heap, or by a function that takes it over.
func (v *verifier) stored(o Operand, where string) {
	if !o.Reads() || !v.moves(o.Type) {
		return
	}
	if o.Kind == OperandMove {
		v.taken(o)
		return
	}
	if v.isBits(o.Place) {
		v.fail("a value that _" + strconv.Itoa(int(o.Place.Root)) + " only borrows is stored " + where)
		return
	}
	v.fail("a value of the move type " + v.name(o.Type) + " is copied, not moved, where it is stored " + where)
}

// added checks the slice o whose elements go to the end of a slice of the type to: elements
// of a move type are moved, so their slice is given over with them, and any others are
// copied, so it is only read.
func (v *verifier) added(o Operand, to types.Type) {
	T := v.p.Types
	if T.Under(to) != types.KindSlice || !v.moves(T.Elem(T.Underlying(to))) {
		v.shown(o, "read to be added to a slice")
		return
	}
	if o.Kind != OperandMove {
		v.fail("elements of the move type " + v.name(T.Elem(T.Underlying(to))) + " are added to a slice, and the slice they come from keeps them")
		return
	}
	v.taken(o)
	if T.HasCleanup(PlaceType(v.p, v.f, o.Place)) {
		v.fail("elements are taken out of a value of the type " + v.name(o.Type) + ", which is cleaned up as a whole")
	}
}

// shown checks an operand whose value is lent or only read: it stays where it is.
func (v *verifier) shown(o Operand, where string) {
	if o.Kind == OperandMove {
		v.fail("a value is moved where it is only " + where)
	}
}

// lentWindow reports whether a parameter is a window that a deferred call is lent for writing by its bits (see
// Local.Borrow).
func (l Local) lentWindow() bool {
	return l.Kind == LocalParam && l.Dependent && !l.Ref && l.Borrow == BorrowWrite
}

// expected returns how an argument goes to a parameter of a function.
func (v *verifier) expected(param Local) PassKind {
	return PassOf(v.p.Types, param)
}

// PassOf returns how an argument goes to a parameter of a function.
func PassOf(table types.Table, param Local) PassKind {
	switch {
	case param.Ref && param.ReadOnly:
		return PassRef
	case param.Ref:
		return PassInout
	case param.Dependent:
		return PassLend
	case param.Type != types.Invalid && !table.IsCopy(param.Type):
		return PassMove
	}
	return PassCopy
}

// passed checks one argument of a call against the way it is passed.
func (v *verifier) passed(arg Arg, what string) {
	switch arg.Pass {
	case PassMove:
		v.stored(arg.Value, "in "+what)
	case PassCopy:
		if arg.Value.Reads() && v.moves(arg.Value.Type) {
			v.fail("a value of the move type " + v.name(arg.Value.Type) + " is copied into " + what)
		}
	case PassLend, PassInout, PassRef:
		v.shown(arg.Value, "lent to "+what)
	}
}

// ownership checks the four rules on one function.
func (v *verifier) ownership(index int) {
	f := v.f
	T := v.p.Types
	starts := false
	for _, s := range v.p.Start {
		if int(s) == index {
			starts = true
		}
	}
	writable := v.writable()
	block, stmt := 0, 0
	v.unchanged()
	// written checks a place that a statement writes to or lends for writing.
	written := func(p Place) {
		if p.Global {
			if !starts {
				v.fail("the package variable " + v.p.Globals[p.Root].Name + " is written after the program is initialized")
			}
			return
		}
		l := f.Locals[p.Root]
		through := l.Ref || (l.Dependent && len(p.Proj) > 0)
		if through && !writable[p.Root] && !v.writableThere(writable, p.Root, block, stmt, []int32{}) {
			v.fail("a write through _" + strconv.Itoa(int(p.Root)) + ", which was not lent for writing")
		}
	}
	// lentWhole checks a place that is written through as a whole: it is handed on for
	// writing, or a statement writes to its elements or entries, as one that puts an entry
	// in a map or copies elements into a slice does. A local that holds the bits of such a
	// value, as a parameter that is lent for reading does, is written through there.
	lentWhole := func(p Place) {
		if v.isBits(p) && !writable[p.Root] && !v.writableThere(writable, p.Root, block, stmt, []int32{}) {
			v.fail("a write through _" + strconv.Itoa(int(p.Root)) + ", which was not lent for writing")
			return
		}
		written(p)
	}
	// lentToCall checks a function value that an argument lends. Where the one that takes
	// it may call it, the place that holds it is reached as a write reaches it, since a
	// call may change what the function captured: a field, an element or an entry of
	// what is only read is not lent to be called, and a package variable is not once the
	// program is initialized. The receiver of a method on a function type is itself only
	// lent for reading, and is not what is lent either.
	lentToCall := func(arg Arg, calls bool, what string) {
		if !calls || arg.Pass != PassLend || arg.Value.Kind != OperandCopy || !Mutates(v.p, f, arg.Value) {
			return
		}
		p := arg.Value.Place
		if !p.Global && len(p.Proj) == 0 {
			if l := f.Locals[p.Root]; l.Kind == LocalParam && l.ReadOnly && !l.Ref {
				v.fail(what + " lends _" + strconv.Itoa(int(p.Root)) + " to be called, a function that was lent for reading")
				return
			}
		}
		lentWhole(p)
	}
	// replaced checks a place that a statement stores a whole value in: it is not the
	// slice a parameter is a window of. What a function literal captured is the
	// variable itself, which the literal may give another slice.
	replaced := func(p Place) {
		if p.Global || len(p.Proj) > 0 || f.Captured(p.Root) {
			return
		}
		if l := f.Locals[p.Root]; l.Kind == LocalParam && l.Ref && !l.Whole && T.Under(l.Type) == types.KindSlice {
			v.fail("the slice that _" + strconv.Itoa(int(p.Root)) + " is a window of is replaced or given another length")
		}
	}
	// exchanged checks a place that a statement gives another value as a whole while what
	// it held goes on, as an exchange does, and a slice that grows, is cut short where it is
	// or gives its last element away: the place owns what it holds. A local that has only the bits of a value, as a
	// window has, would hand on, or give another length to, what something else owns.
	exchanged := func(p Place) {
		if v.isBits(p) {
			v.fail("what _" + strconv.Itoa(int(p.Root)) + " only borrows is exchanged or given another length")
			return
		}
		written(p)
		replaced(p)
	}
	// lentOn checks a whole local that a call is lent for writing. A function parameter
	// in the default mode counts as writable, since the function around it may call
	// it; but it is lent for the call and is no place of the caller, so no other
	// function is lent it to put another function there. A function value that
	// captures it in order to call it is the one that reaches it this way.
	lentOn := func(p Place) {
		if !p.Global && len(p.Proj) == 0 {
			if l := f.Locals[p.Root]; l.Kind == LocalParam && l.Dependent && !l.Ref && (T.Under(l.Type) == types.KindFunc || T.HoldsMutating(l.Type)) {
				v.fail("_" + strconv.Itoa(int(p.Root)) + ", a function that was lent to be called, is lent on to a call for writing")
				return
			}
		}
		lentWhole(p)
	}
	for i, code := range f.Blocks {
		for j, s := range code.Stmts {
			block, stmt = i, j
			v.where = "b" + strconv.Itoa(i) + " statement " + strconv.Itoa(j)
			switch s.Kind {
			case StmtDelete:
				lentWhole(s.Base)
				continue
			case StmtClear:
				lentWhole(Filled(f, s.Base))
				continue
			case StmtSwap:
				exchanged(s.Dest)
				exchanged(s.Base)
				continue
			case StmtBorrow:
				if s.Mut && !f.HoldsLead(s) {
					lentWhole(s.Base)
				}
				continue
			case StmtAssign:
			default:
				continue
			}
			bits := v.isBits(s.Dest)
			if !(s.Binds() && !s.Dest.Global && len(s.Dest.Proj) == 0) {
				// An entry of a map gives the local a place to stand for; every other
				// assignment writes to the destination.
				written(s.Dest)
				replaced(s.Dest)
			}
			switch s.Rv {
			case RvUse:
				switch {
				case !bits:
					v.stored(s.A, "in a place")
				case s.A.Kind == OperandMove:
					v.fail("a value moves into _" + strconv.Itoa(int(s.Dest.Root)) + ", which owns nothing")
				case s.A.Kind == OperandCopy && v.moves(s.A.Type) && !v.isBits(s.A.Place):
					v.fail("_" + strconv.Itoa(int(s.Dest.Root)) + " takes the bits of what an owner holds without a borrow")
				}
			case RvBuild:
				for _, arg := range s.Args {
					if bits {
						// A value that is built to be looked at borrows its parts, and
						// whoever has it may call a function in it.
						v.shown(arg, "lent to a value with alternatives")
						lentToCall(Arg{Value: arg, Pass: PassLend}, s.Mut, "a value with alternatives")
					} else {
						v.stored(arg, "in a value with alternatives")
					}
				}
			case RvInterface:
				if s.Flag {
					v.shown(s.A, "lent to an interface value")
				} else {
					v.stored(s.A, "in an interface value")
				}
				if s.Mut && s.A.Kind == OperandCopy {
					// The interface value is made to change the place.
					lentWhole(s.A.Place)
				}
			case RvAs:
				if bits {
					v.shown(s.A, "lent as another interface type")
				} else {
					v.stored(s.A, "as another interface type")
				}
				if s.Mut && s.A.Kind == OperandCopy {
					lentWhole(s.A.Place)
				}
			case RvNew, RvShare:
				v.stored(s.A, "on the heap")
			case RvBinary:
				if s.Op == OpMin || s.Op == OpMax {
					// The result is one of the two as it is.
					v.stored(s.A, "as the smaller or the larger of two values")
					v.stored(s.B, "as the smaller or the larger of two values")
				}
			case RvClosure, RvDefer:
				if int(s.Func) < 0 || int(s.Func) >= len(v.p.Funcs) {
					continue
				}
				callee := v.p.Funcs[s.Func]
				for k, arg := range s.Passed() {
					if k >= len(callee.Params) {
						break
					}
					param := callee.Locals[callee.Params[k]]
					what := "value " + strconv.Itoa(k+1) + " of " + callee.Name
					want := v.expected(param)
					if s.Rv == RvClosure && s.Flag && param.Borrow == BorrowNone {
						// The function value keeps the value itself, and the function
						// reaches it where it is kept.
						want = PassCopy
						if v.moves(param.Type) {
							want = PassMove
						}
						if !param.Ref {
							v.fail(what + " is kept by a function value, and the function does not reach it as a place")
						}
					}
					if arg.Pass != want {
						v.fail(what + " is passed the wrong way")
						continue
					}
					v.passed(arg, what)
					// A deferred call, or a function value, that is lent a function
					// and may call it: as an argument of a call that is made here.
					lentToCall(arg, !param.ReadOnly, what)
					if param.lentWindow() && (s.Rv != RvDefer || !f.Loop && !s.Mut || T.Under(param.Type) != types.KindSlice) {
						v.fail(what + " is a window to write, and no deferred call of the body of a loop")
					}
					if (arg.Pass == PassInout || param.lentWindow()) && arg.Value.Kind == OperandCopy {
						lentWhole(arg.Value.Place)
					}
				}
				if to := PlaceType(v.p, f, s.Dest); s.Rv == RvClosure && T.Under(to) == types.KindFunc && !T.IsMutating(to) {
					// The type promises that a call changes nothing the function
					// captured. The checker gave the value that type; here the body of
					// the function is asked, which is another way to the same answer.
					wrote := Written(v.p, callee)
					for k := 0; k < int(callee.Captures) && k < len(callee.Params); k++ {
						if wrote[callee.Params[k]] || (k < len(s.Passes) && s.Passes[k] == PassInout) {
							v.fail("a function value of type " + v.name(to) + ", which promises to change nothing it captured, is made of " + callee.Name + ", which writes through value " + strconv.Itoa(k+1))
						}
					}
				}
			case RvClone:
				v.shown(s.A, "read to be copied")
				if bits {
					v.fail("a copy that owns what it holds goes to _" + strconv.Itoa(int(s.Dest.Root)) + ", which owns nothing")
				}
			case RvReplace:
				v.stored(s.A, "in a place")
				exchanged(s.Base)
			case RvPop:
				exchanged(s.Base)
			case RvSend:
				v.shown(s.A, "read to be sent to")
				v.stored(s.B, "in a channel")
			case RvReceive, RvClose:
				v.shown(s.A, "read to be received from, or closed")
			case RvSelect:
				for _, arg := range s.Args {
					v.shown(arg, "looked at by a `select`")
				}
			case RvSent:
				if s.A.Kind != OperandMove {
					v.fail("a value that a case of a `select` has sent stays where it was")
				}
				v.stored(s.A, "in a channel")
			case RvConvert:
				// A slice of bytes or of code points that becomes a string is read:
				// the string gets bytes of its own. A value that keeps what it
				// holds under another type is stored there.
				if to := PlaceType(v.p, f, s.Dest); v.moves(to) && (!s.A.Reads() || v.p.Types.Under(s.A.Type) == v.p.Types.Under(to)) {
					v.stored(s.A, "as another type")
				} else {
					v.shown(s.A, "read to make a value of another type")
				}
			case RvMapEntry:
				v.stored(s.A, "as the key of a map")
				lentWhole(s.Base)
			case RvMapTake:
				lentWhole(s.Base)
			case RvCopy:
				if s.A.Kind == OperandCopy {
					lentWhole(Filled(f, s.A.Place))
				}
			case RvGrow, RvAppend:
				// The slice grows where it is: it is taken over and yielded again.
				if !s.A.Reads() || !samePlace(s.A.Place, s.Dest) {
					v.fail("a slice grows into another place than the one that holds it")
				} else if bits {
					exchanged(s.Dest)
				}
				if s.Rv == RvAppend {
					v.added(s.B, PlaceType(v.p, f, s.Dest))
				}
			case RvWindow:
				switch {
				case s.Flag:
					if !samePlace(s.Base, s.Dest) {
						v.fail("a slice is made shorter into another place than the one that holds it")
					} else if bits {
						exchanged(s.Dest)
					}
				case v.moves(PlaceType(v.p, f, s.Dest)) && !bits:
					v.fail("a window goes to a place that owns what it holds")
				}
				if s.Mut {
					lentWhole(s.Base)
				}
			case RvMapKey, RvMapValue, RvMapLookup:
				if s.Mut {
					lentWhole(s.Base)
				}
				if t := PlaceType(v.p, f, s.Dest); !bits && !s.Binds() && v.moves(t) {
					held := t
					if s.Rv == RvMapLookup {
						held = T.Elem(T.Underlying(t))
					}
					if v.moves(held) {
						v.fail("what a map holds is copied out of it")
					}
				}
			}
		}
		v.where = "b" + strconv.Itoa(i) + " terminator"
		t := code.Term
		block, stmt = i, len(code.Stmts)
		switch t.Kind {
		case TermCall:
			if int(t.Func) < 0 || int(t.Func) >= len(v.p.Funcs) {
				continue
			}
			callee := v.p.Funcs[t.Func]
			for k, arg := range t.Args {
				if k >= len(callee.Params) {
					break
				}
				what := "argument " + strconv.Itoa(k+1) + " of " + callee.Name
				if want := v.expected(callee.Locals[callee.Params[k]]); arg.Pass != want || callee.Locals[callee.Params[k]].lentWindow() {
					v.fail(what + " is passed the wrong way")
					continue
				}
				v.passed(arg, what)
				lentToCall(arg, !callee.Locals[callee.Params[k]].ReadOnly, what)
				if arg.Pass == PassInout && arg.Value.Kind == OperandCopy {
					if k < int(callee.Captures) {
						// A function literal that is called where it is written is
						// handed what it captured as a function value is: a function
						// that the function around it was lent to call may be reached
						// by the literal in order to call it.
						lentWhole(arg.Value.Place)
					} else {
						lentOn(arg.Value.Place)
					}
				}
			}
			for _, d := range t.Dests {
				written(d)
				replaced(d)
			}
		case TermCallMethod:
			m := T.IMethod(t.Args[0].Value.Type, int(t.Slot))
			for k, arg := range t.Args {
				what := "argument " + strconv.Itoa(k) + " of a call through an interface value"
				if k == 0 {
					if m.Mode == types.ModeSink {
						// The method takes the value over.
						v.passed(arg, "a call through it that consumes it")
						continue
					}
					v.shown(arg.Value, "lent to a call through it")
					if arg.Pass == PassInout && arg.Value.Kind == OperandCopy {
						// The method may change what the value holds.
						lentOn(arg.Value.Place)
					}
					continue
				}
				// The method is declared by the interface type: every type that
				// implements it takes its arguments the same way.
				if arg.Pass != PassAt(T, m.Sig, k-1) {
					v.fail(what + " is passed the wrong way")
					continue
				}
				v.passed(arg, what)
				lentToCall(arg, !T.ParamReads(m.Sig, k-1), what)
			}
			for _, d := range t.Dests {
				written(d)
				replaced(d)
			}
		case TermCallValue:
			sig := T.Underlying(t.A.Type)
			if T.Kind(sig) != types.KindFunc || len(t.Args) != T.Count(sig) {
				continue
			}
			// The call may change what the function captured: it needs the place that
			// holds the function value as a write does. A receiver that holds a
			// function is lent for reading, and is not called.
			v.shown(t.A, "called")
			if t.A.Kind == OperandCopy && Mutates(v.p, v.f, t.A) {
				if p := t.A.Place; v.isBits(p) && f.Locals[p.Root].Kind == LocalParam && f.Locals[p.Root].ReadOnly {
					v.fail("a call through _" + strconv.Itoa(int(p.Root)) + ", a function that was lent for reading")
				} else {
					lentWhole(p)
				}
			}
			for k, arg := range t.Args {
				what := "argument " + strconv.Itoa(k+1) + " of a call through a function value"
				if want := PassAt(T, sig, k); arg.Pass != want {
					v.fail(what + " is passed the wrong way")
					continue
				}
				v.passed(arg, what)
				// A parameter that the type marks as only read is one of an instance,
				// whose template calls no value of a type parameter.
				lentToCall(arg, !T.ParamReads(sig, k), what)
				if arg.Pass == PassInout && arg.Value.Kind == OperandCopy {
					lentOn(arg.Value.Place)
				}
			}
			for _, d := range t.Dests {
				written(d)
				replaced(d)
			}
		case TermCompare:
			for _, d := range t.Dests {
				written(d)
				replaced(d)
			}
		case TermFind:
			if t.Mut && t.A.Kind == OperandCopy {
				lentWhole(t.A.Place)
			}
		}
	}
}

// writable finds, for each local that borrows, whether it may be written through: a
// parameter that is lent for writing, and a local that every statement which gives it
// something to stand for lends for writing. A local that takes the bits of another is
// as good as that one.
func (v *verifier) writable() []bool {
	return Writable(v.p, v.f)
}

// Writable finds, for each local of a function that borrows, whether it may be written
// through. A function value that borrows counts as one that may: calling it is the
// only thing done through it, and its type does not say whether the call writes, so a
// function that is lent is lent to be called.
func Writable(p Program, f Func) []bool {
	can := make([]bool, len(f.Locals))
	for i, l := range f.Locals {
		can[i] = l.Ref || l.Dependent
	}
	for _, at := range f.Params {
		l := f.Locals[at]
		if (l.Dependent && !l.Ref && !l.lentWindow() && !p.Types.HoldsMutating(l.Type)) || l.ReadOnly {
			can[at] = false
		}
	}
	whole := func(p Place) bool {
		return !p.Global && len(p.Proj) == 0
	}
	for changed := true; changed; {
		changed = false
		deny := func(local int32) {
			if can[local] {
				can[local] = false
				changed = true
			}
		}
		for _, block := range f.Blocks {
			for _, s := range block.Stmts {
				if s.Kind != StmtAssign && s.Kind != StmtBorrow {
					continue
				}
				if !whole(s.Dest) || !can[s.Dest.Root] {
					continue
				}
				if lentToRead(p, f, s, func(from int32) bool { return can[from] }) {
					deny(s.Dest.Root)
				}
			}
			if t := block.Term; t.Kind == TermFind && !t.Mut && len(t.Dests) == 1 && whole(t.Dests[0]) {
				deny(t.Dests[0].Root)
			}
		}
	}
	return can
}

// lentToRead reports whether a statement gives the local that it stores in something to stand for that it is
// not to be written through. can says whether another local may be, whose bits it gets.
func lentToRead(p Program, f Func, s Stmt, can func(local int32) bool) bool {
	whole := func(p Place) bool {
		return !p.Global && len(p.Proj) == 0
	}
	dest := s.Dest.Root
	switch {
	case s.Kind == StmtBorrow:
		if !s.Mut || f.HoldsLead(s) {
			return true
		}
	case s.Kind != StmtAssign || f.Locals[dest].Ref:
		// A local that stands for a place is given one by a borrow, by an
		// entry of a map, by a part of one, or by a search in one: any
		// other assignment to it is a write through it.
		if s.Binds() && s.Rv != RvMapEntry && !s.Mut {
			return true
		}
	case s.Rv == RvWindow || s.Rv == RvMapValue:
		if !s.Mut {
			return true
		}
	case s.Rv == RvUse && s.A.Kind == OperandCopy && whole(s.A.Place) && f.Locals[s.A.Place.Root].Dependent:
		if !can(s.A.Place.Root) {
			return true
		}
	case s.Rv == RvUse && !s.A.Reads():
		// A window of nothing, which a variable holds before it is given
		// one: there is nothing to write through it.
	case s.Rv == RvRawSlice:
		// A window of what a raw pointer points at: no owner lent it, and
		// what is written through it is for the program to get right.
	case s.Rv == RvClosure:
		// A function value that borrows: it is there to be called.
	case s.Rv == RvBuild && p.Types.HoldsMutating(f.Locals[dest].Type):
		// An optional that borrows a function. One that may change what it
		// captured was lent to be called or it was not, and a call of any
		// other one changes nothing.
		for _, arg := range s.Args {
			if !s.Mut && Mutates(p, f, arg) {
				return true
			}
		}
	case (s.Rv == RvInterface || s.Rv == RvAs) && s.Mut:
		// An interface value that holds the address of a place it was lent
		// for writing.
	default:
		return true
	}
	return false
}

// writableThere reports whether a local may be written through at one position of the function, though it may
// not everywhere: what it stands for there was lent for writing on every way to the position. The borrow
// that the body of a loop is handed may be for reading alone, where the program writes through the same
// variable before the loop. asked has the locals that the answer is already sought for.
func (v *verifier) writableThere(can []bool, local int32, block int, stmt int, asked []int32) bool {
	f := v.f
	if f.Locals[local].Kind == LocalParam {
		return false
	}
	for _, other := range asked {
		if other == local {
			return false
		}
	}
	asked = append(asked, local)
	whole := func(p Place) bool {
		return !p.Global && len(p.Proj) == 0 && p.Root == local
	}
	// behind returns whether the local may stand for something that is only read behind the first
	// statements of a block, where it did or did not when the block began.
	behind := func(at int, count int, reads bool) bool {
		for j := 0; j < count; j++ {
			s := f.Blocks[at].Stmts[j]
			if s.Kind == StmtAssign && s.Rv == RvUse && !s.A.Reads() {
				continue // a window of nothing says nothing of the others
			}
			if whole(s.Dest) && (s.Kind == StmtBorrow || s.Kind == StmtAssign && (s.Binds() || !f.Locals[local].Ref)) {
				reads = lentToRead(v.p, f, s, func(from int32) bool {
					return can[from] || v.writableThere(can, from, at, j, asked)
				})
			}
		}
		return reads
	}
	in, seen := make([]bool, len(f.Blocks)), make([]bool, len(f.Blocks))
	seen[0] = true
	work := []int{0}
	for i := 0; i < len(work); i++ {
		at := work[i]
		reads := behind(at, len(f.Blocks[at].Stmts), in[at])
		if t := f.Blocks[at].Term; t.Kind == TermFind && len(t.Dests) == 1 && whole(t.Dests[0]) {
			reads = !t.Mut
		}
		for _, to := range Successors(f.Blocks[at].Term) {
			if !seen[to] || reads && !in[to] {
				seen[to], in[to] = true, in[to] || reads
				work = append(work, int(to))
			}
		}
	}
	return !behind(block, stmt, in[block])
}
