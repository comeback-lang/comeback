package mir

import (
	"strconv"

	"github.com/comeback-lang/comeback/internal/types"
)

// This file holds the verifier's rules on borrows that are values: what a function with a
// `from` clause returns when it lends its caller a place, what the caller makes of it, and what
// the fields of a view hold.
//
// Everywhere else in MIR a borrow is a mark on a local (Local.Ref, Local.Dependent), and a
// statement binds the local to a place that it names. The result of a call is bound to a
// place that only the callee names. So it has a type that says it (types.KindBorrow), and
// a statement after the call says what the place is part of. The rules here hold lowering
// to that, so that the other passes take nothing on trust:
//
//   - a borrow is no part of a value but of a view: nothing else holds one than an optional
//     and a result that a function returns, and no variable is of such a type, no parameter,
//     and nothing that a function value captures;
//   - a value that holds a borrow is given to a whole local and to nothing else: by a
//     call, by a copy or a move of another, by the statement that builds an optional or a
//     result, and by a StmtBorrow. It is never passed on, stored or borrowed;
//   - what a borrow leads to is named by a StmtBorrow alone, which binds a local to it that
//     the other rules know: one that stands for a place, or one that holds a window;
//   - nothing is lent for writing through a borrow that was made for reading;
//   - a function that returns a borrow has From, which names a parameter that is lent, and
//     what it returns is written through exactly where that parameter is;
//   - right after a call whose result holds a borrow stands the StmtHeld that says what the
//     borrow is a part of: the place that the argument for the parameter of From lends. No
//     StmtHeld stands anywhere else;
//   - a borrow is not made of the storage of a local of the function itself.
//
// A view is a value whose fields may be borrows, made for reading. It is held by locals of
// every kind, by optionals, results, arrays, slices and other views, and by nothing that
// could outlive a function: no pointer, no map and no package variable. A field that borrows
// is given a borrow, or the zero value of one, and is read through a StmtBorrow like any other.
// Where a view is what From names, the result leads to what the fields of the view lead to,
// which Lent writes; with FromSelf it may lead to the view as well.
//
// That what is returned is a place of the parameter that From names is held by the
// ownership checker and by VerifyBorrows, which know what each local refers to.

// borrowTypes checks that no type of the program is made of borrows, but for what a
// function returns.
func (v *verifier) borrowTypes() {
	T := v.p.Types
	v.f = Func{Name: "the program"}
	v.where = "types"
	refuse := func(x types.Type, part types.Type) {
		if part != types.Invalid && T.HoldsBorrow(part) {
			v.fail("the type " + v.name(x) + " holds a borrow")
		}
	}
	// A view is a value: a type that says what a function takes and returns may name it, and
	// so may an optional, a result, an array, a slice, a borrow and another view.
	bare := func(x types.Type, part types.Type) {
		if part != types.Invalid && T.IsBorrow(part) {
			v.fail("the type " + v.name(x) + " holds a borrow")
		}
	}
	// What a function type with a clause yields is the borrow, alone, in an optional or in a
	// result, as a function that lends does.
	yields := map[types.Type]bool{}
	for i := 0; i < T.NumTypes(); i++ {
		if _, ok := T.Borrows(types.Type(i)); ok && T.Count(T.Results(types.Type(i))) == 1 {
			yields[T.Results(types.Type(i))] = true
		}
	}
	for i := 0; i < T.NumTypes(); i++ {
		x := types.Type(i)
		switch T.Kind(x) {
		case types.KindPointer, types.KindRaw:
			refuse(x, T.Elem(x))
		case types.KindArray, types.KindSlice, types.KindBorrow:
			bare(x, T.Elem(x))
		case types.KindMap:
			refuse(x, T.Key(x))
			refuse(x, T.Elem(x))
		case types.KindNamed:
			bare(x, T.Underlying(x))
		case types.KindOptional:
			if T.Kind(T.Elem(x)) != types.KindBorrow {
				bare(x, T.Elem(x))
			}
		case types.KindResult:
			refuse(x, T.Err(x))
			if T.Kind(T.Value(x)) != types.KindBorrow {
				bare(x, T.Value(x))
			}
		case types.KindTuple:
			for k := 0; !yields[x] && k < T.Count(x); k++ {
				bare(x, T.At(x, k))
			}
		case types.KindFunc:
			for k := 0; k < T.Count(x); k++ {
				bare(x, T.At(x, k))
			}
		case types.KindInterface:
			for k := 0; k < T.NumMembers(x); k++ {
				refuse(x, T.Member(x, k))
			}
		case types.KindStruct:
			for k := 0; k < T.NumFields(x); k++ {
				part := T.Field(x, k).Type
				switch {
				case !T.IsView(x):
					refuse(x, part)
				case T.Kind(part) != types.KindBorrow:
					bare(x, part)
				}
			}
		}
	}
	for _, g := range v.p.Globals {
		if T.HoldsBorrow(g.Type) {
			v.fail("the package variable " + g.Name + " holds a borrow")
		}
	}
}

// fieldOfView reports whether a place is a field of a view.
func (v *verifier) fieldOfView(p Place) bool {
	return len(p.Proj) > 0 && p.Proj[len(p.Proj)-1].Kind == ProjField && v.p.Types.IsView(PlaceType(v.p, v.f, p.Holding()))
}

// holder checks a local whose type holds a borrow: it is a temporary or a result, and it
// has the value itself. One that holds a view is a local of any kind, and may stand for the
// place of another. A function literal that captures one reaches it where it is.
func (v *verifier) holder(local int32) {
	l := v.f.Locals[local]
	if !v.p.Types.IsBorrow(l.Type) {
		if l.Dependent && !l.Ref && v.p.Types.IsCopy(l.Type) || l.Carried || l.Holder != NotHolder {
			v.fail("_" + strconv.Itoa(int(local)) + " holds a view, and is marked as a local that does not have its value")
		}
		if v.f.Captured(local) && !l.Ref {
			v.fail("_" + strconv.Itoa(int(local)) + " holds a view, and is captured as a value of its own")
		}
		return
	}
	if l.Kind != LocalTemp && l.Kind != LocalResult {
		v.fail("_" + strconv.Itoa(int(local)) + " holds a borrow, and is neither a temporary nor a result")
	}
	if l.Ref || l.Dependent || l.Carried || l.Holder != NotHolder {
		v.fail("_" + strconv.Itoa(int(local)) + " holds a borrow, and is marked as a local that does not have its value")
	}
	if b := v.p.Types.Borrowed(l.Type); v.p.Types.HoldsBits(b) && v.kind(v.p.Types.Elem(b)) != types.KindSlice && v.kind(v.p.Types.Elem(b)) != types.KindMap {
		v.fail("_" + strconv.Itoa(int(local)) + " holds the bits of a value that is neither a slice nor a map")
	}
}

// through checks a statement that borrows what a borrow leads to. It reports whether that is a
// place, which the rules on every other borrow are about too.
func (v *verifier) through(s Stmt) bool {
	T := v.p.Types
	b := PlaceType(v.p, v.f, s.Base.Holding())
	if !T.IsBorrow(b) {
		// Everything that a view borrows, for the carrier of a function value: that is no
		// place, and what stands for it is given to carriers and to nothing else.
		if l := v.f.Locals[max(s.Dest.Root, 0)]; s.Mut || s.Flag || s.Dest.Global || len(s.Dest.Proj) > 0 || !l.Ref || l.Kind != LocalTemp {
			v.fail("what a view borrows is held by something else than a temporary that stands for it")
		} else if !v.onlyCarried(s.Dest.Root) {
			v.fail("what a view borrows is used otherwise than by the carrier of a function value")
		}
		return false
	}
	if s.Mut && !T.Writes(b) {
		v.fail("what a borrow for reading leads to is lent for writing")
	}
	if T.HoldsBits(b) && !s.Dest.Global && int(s.Dest.Root) < len(v.f.Locals) && v.f.Locals[s.Dest.Root].Ref {
		v.fail("a window that a call lends stands for a place")
	}
	return true
}

// onlyCarried reports whether a temporary is given what it stands for once, and is then named
// by nothing but carriers, as one of their sources, and by the end of its storage.
func (v *verifier) onlyCarried(local int32) bool {
	f, allowed := v.f, 1
	for _, block := range f.Blocks {
		for _, s := range block.Stmts {
			switch {
			case s.Kind == StmtEnd:
				for _, other := range s.Locals {
					if other == local {
						allowed++
					}
				}
			case s.Kind == StmtAssign && s.Rv == RvClosure && int(s.Func) >= 0 && int(s.Func) < len(v.p.Funcs) && v.p.Funcs[s.Func].Carrier:
				for k, arg := range s.Passed() {
					if k > 0 && arg.Pass == PassRef && arg.Value.Reads() && !arg.Value.Place.Global && arg.Value.Place.Root == local && len(arg.Value.Place.Proj) == 0 {
						allowed++
					}
				}
			}
		}
	}
	return timesNamed(f, local) == allowed
}

// borrowed checks a statement that makes a borrow which is a value: what the function
// returns. base and dest are the types of the two places.
func (v *verifier) borrowed(s Stmt, base types.Type, dest types.Type) {
	T := v.p.Types
	if T.Kind(dest) != types.KindBorrow || s.Dest.Global || len(s.Dest.Proj) > 0 {
		v.fail("a borrow is made in a part of what holds one")
		return
	}
	if !v.same(base, T.Elem(dest)) {
		v.fail("a " + v.name(dest) + " is made of a place of type " + v.name(base))
	}
	if s.Mut != T.Writes(dest) || s.Flag {
		v.fail("a " + v.name(dest) + " is made by a borrow of another kind")
	}
	if s.Mut && v.owned(s.Base) {
		v.fail("what an interface value holds is lent for writing, and not through a borrow of the interface value")
	}
	if !T.HoldsBits(dest) && v.f.Locals[s.Dest.Root].Kind == LocalResult && v.own(s.Base) && !(v.f.Locals[s.Base.Root].Kind == LocalParam && T.HoldsBorrow(v.f.Locals[s.Base.Root].Type)) {
		// The pass on borrows tells what a view parameter has itself from what it borrows.
		v.fail("a borrow is made of the storage of _" + strconv.Itoa(int(s.Base.Root)) + ", which ends with the function")
	}
}

// own reports whether a place lies in the storage that a function has for its locals: no
// step from a local that has its value itself leads out of it.
func (v *verifier) own(p Place) bool {
	T := v.p.Types
	if p.Global || v.f.Locals[p.Root].Ref {
		return false
	}
	t := v.f.Locals[p.Root].Type
	for _, step := range p.Proj {
		switch step.Kind {
		case ProjDeref, ProjConcrete:
			return false
		case ProjLent:
			return T.HoldsBits(t)
		case ProjIndex:
			if v.kind(t) == types.KindSlice {
				return false
			}
		}
		t = Step(T, t, step)
	}
	return true
}

// borrows checks a function, and its calls, against the rules on what a function lends its
// caller.
func (v *verifier) borrows() {
	f := v.f
	T := v.p.Types
	v.where = "signature"
	for _, r := range f.Results {
		if !T.HoldsBorrow(f.Locals[r].Type) {
			continue
		}
		if len(f.Results) != 1 || f.From < 1 || int(f.From) > len(f.Params) {
			v.fail("a function returns a borrow, and has no parameter that it borrows from")
			return
		}
		param := f.Locals[f.Params[f.From-1]]
		view := T.HoldsBorrow(param.Type)
		// What a view borrows is read, and so is what a view that is returned borrows.
		writes := param.Ref && !param.ReadOnly && !view && T.IsBorrow(f.Locals[r].Type)
		switch {
		case f.Captured(f.Params[f.From-1]):
			v.fail("a function returns a borrow from what it captured")
		case f.FromSelf && !(view && (param.Ref || param.Dependent && v.kind(param.Type) == types.KindSlice)):
			v.fail("a function returns a part of the view that it is lent, and has a copy of the view, or no view")
		case !param.Ref && !param.Dependent && !view:
			v.fail("a function returns a borrow from a parameter that it takes over")
		case (T.Borrowed(f.Locals[r].Type) != types.Invalid && T.Writes(T.Borrowed(f.Locals[r].Type))) != writes:
			v.fail("a function lends its caller a place for writing, and is itself lent it for reading, or the other way round")
		}
	}
	type position struct {
		block int
		stmt  int
	}
	said := map[position]bool{}
	for b, block := range f.Blocks {
		t := block.Term
		if t.Kind != TermCall && t.Kind != TermCallValue && t.Kind != TermCallMethod || len(t.Dests) != 1 || !T.HoldsBorrow(PlaceType(v.p, f, t.Dests[0])) {
			continue
		}
		v.where = "b" + strconv.Itoa(b) + " terminator"
		callee, ok := v.p.Yields(t)
		if !ok {
			v.fail("a call yields a borrow, and has no argument that it borrows from")
			continue
		}
		arg := t.Args[callee.Arg]
		at, stmt := v.after(int(t.Then), 0)
		if stmt >= len(f.Blocks[at].Stmts) || f.Blocks[at].Stmts[stmt].Kind != StmtHeld {
			v.fail("nothing says what the result of " + callee.Name + " borrows from")
			continue
		}
		s := f.Blocks[at].Stmts[stmt]
		said[position{block: at, stmt: stmt}] = true
		// The place that the argument is, or what the view in it borrows, which stays when
		// the view ends or is given another value.
		result, base := PlaceType(v.p, f, t.Dests[0]), arg.Value.Place
		view := callee.Viewed
		if view && !callee.Self {
			base = Lent(base)
		}
		// A function that takes a view over hands on what the view borrowed.
		over := view && arg.Pass == PassMove && arg.Value.Kind == OperandMove
		if !samePlace(s.Dest, t.Dests[0]) || arg.Value.Kind != OperandCopy && !over || !samePlace(s.Base, base) || s.Mut != (arg.Pass == PassInout && !view && T.IsBorrow(result)) {
			v.fail("the result of " + callee.Name + " is said to borrow from another place than the one that the call lends")
		}
	}
	for b, block := range f.Blocks {
		for j, s := range block.Stmts {
			if s.Kind == StmtHeld && !said[position{block: b, stmt: j}] {
				v.where = "b" + strconv.Itoa(b) + " statement " + strconv.Itoa(j)
				v.fail("a borrow is said to be held where no call has yielded one")
			}
		}
	}
}

// after returns where the first statement stands that lowering put at a position or after
// it: drop elaboration sets the flags of what a statement or a call gave a value first, in
// a block of its own where it is a call.
func (v *verifier) after(block int, stmt int) (int, int) {
	f := v.f
	for hops := 0; hops < 4; hops++ {
		for stmt < len(f.Blocks[block].Stmts) && v.setsFlag(f.Blocks[block].Stmts[stmt]) {
			stmt++
		}
		if stmt < len(f.Blocks[block].Stmts) || f.Blocks[block].Term.Kind != TermGoto {
			break
		}
		block, stmt = int(f.Blocks[block].Term.Then), 0
	}
	return block, stmt
}
