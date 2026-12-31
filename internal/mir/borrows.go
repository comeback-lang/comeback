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
//     and nothing that a function value captures, but for a slot (see below);
//   - a value that holds a borrow is given to a whole local and to nothing else: by a
//     call, by a copy or a move of another, by the statement that builds an optional or a
//     result, and by a StmtBorrow. It is never passed on, stored or borrowed;
//   - what a borrow leads to is named by a StmtBorrow alone, which binds a local to it that
//     the other rules know: one that stands for a place, or one that holds a window;
//   - nothing is lent for writing through a borrow that was made for reading;
//   - a function that returns a borrow has From, which names parameters that are lent, and
//     what it returns is written through exactly where each of them is;
//   - right after a call whose results hold a borrow stands the StmtHeld that says what each
//     borrow is a part of: the place that the argument for the parameter of From lends, or
//     one after the other where From names several. No StmtHeld stands anywhere else;
//   - a borrow is not made of the storage of a local of the function itself.
//
// The body of a loop over a function may give a borrow of the function around the loop another place.
// It is handed the borrow in a slot (see Lead): a temporary of the function around the loop, whose
// address the body has as a captured place. So:
//
//   - only the body of a loop has a captured place of the type of a borrow, and every slot that it
//     gives another borrow is named by its Leads. It lends what it borrows from as the type of
//     the slot says: for writing, where the slot is one for writing;
//   - a function value that is made of such a body is held by a temporary, and given to one call, whose
//     StmtHeld statements say after it what each slot may refer to by then, and what a slot was given where the body
//     returned is said where the function has seen that it did (see Lead.Returns). All of them have Flag:
//     where the body made no turn, the slot refers to what it did;
//   - a variable that holds a view is no slot, and the body has it where it is. What the body gives it is
//     said in the same way.
//
// A view is a value whose fields may be borrows, made for reading. It is held by locals of
// every kind, by optionals, results, arrays, slices and other views, and by nothing that
// could outlive a function: no pointer, no map and no package variable. A field that borrows
// is given a borrow, or the zero value of one, and is read through a StmtBorrow like any other.
// Where a view is what From names, the result leads to what the fields of the view lead to,
// which Lent writes; with Self it may lead to the view as well.
//
// That what is returned is a place of what From names is held by the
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
	// result, as a function that lends does. Several results stand one beside the other, or
	// together in the result of a function that can fail.
	yields := map[types.Type]bool{}
	for i := 0; i < T.NumTypes(); i++ {
		if !T.Borrows(types.Type(i)) {
			continue
		}
		results := T.Results(types.Type(i))
		yields[results] = true
		if T.Count(results) == 1 && T.Kind(T.At(results, 0)) == types.KindResult {
			if value := T.Value(T.At(results, 0)); T.Kind(value) == types.KindTuple {
				yields[value] = true
			}
		}
	}
	// What the body of a loop returns is held in an optional on its way out, whatever it is.
	out := map[types.Type]bool{}
	for _, f := range v.p.Funcs {
		for _, l := range f.Locals {
			if l.Out {
				out[l.Type] = true
			}
		}
	}
	for i := 0; i < T.NumTypes(); i++ {
		x := types.Type(i)
		switch T.Kind(x) {
		case types.KindPointer, types.KindShared, types.KindChan, types.KindRaw:
			refuse(x, T.Elem(x))
		case types.KindArray, types.KindSlice, types.KindBorrow:
			bare(x, T.Elem(x))
		case types.KindMap:
			refuse(x, T.Key(x))
			refuse(x, T.Elem(x))
		case types.KindNamed:
			bare(x, T.Underlying(x))
		case types.KindOptional:
			if of := T.Kind(T.Elem(x)); of != types.KindBorrow && !(out[x] && (of == types.KindOptional || of == types.KindResult)) {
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
		if l.Dependent && !l.Ref && v.p.Types.IsCopy(l.Type) || l.Carried {
			v.fail("_" + strconv.Itoa(int(local)) + " holds a view, and is marked as a local that does not have its value")
		}
		if v.f.Captured(local) && !l.Ref {
			v.fail("_" + strconv.Itoa(int(local)) + " holds a view, and is captured as a value of its own")
		}
		return
	}
	slot := v.f.Loop && v.f.Captured(local) && (l.Out || v.p.Types.Kind(l.Type) == types.KindBorrow)
	if l.Kind != LocalTemp && l.Kind != LocalResult && !slot && !l.Out {
		v.fail("_" + strconv.Itoa(int(local)) + " holds a borrow, and is neither a temporary nor a result")
	}
	if l.Ref != slot || l.Dependent || l.Carried || l.Holder != NotHolder {
		v.fail("_" + strconv.Itoa(int(local)) + " holds a borrow, and is marked as a local that does not have its value")
	}
	for _, b := range v.p.Types.BorrowsOf(l.Type) {
		if v.p.Types.HoldsBits(b) && v.kind(v.p.Types.Elem(b)) != types.KindSlice && v.kind(v.p.Types.Elem(b)) != types.KindMap {
			v.fail("_" + strconv.Itoa(int(local)) + " holds the bits of a value that is neither a slice nor a map")
		}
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
		case ProjDeref, ProjShared, ProjConcrete:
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
	if v.returnsBorrow() {
		// What a view borrows is read, and so is what a view that is returned borrows.
		for _, s := range f.From {
			if s.At < 0 || s.At >= len(f.Params) {
				v.fail("a function returns a borrow, and has no parameter that it borrows from")
				return
			}
			param := f.Locals[f.Params[s.At]]
			view := T.HoldsBorrow(param.Type)
			switch {
			case f.Captured(f.Params[s.At]):
				v.fail("a function returns a borrow from what it captured")
			case s.Self && !(view && (param.Ref || param.Dependent && v.kind(param.Type) == types.KindSlice)):
				v.fail("a function returns a part of the view that it is lent, and has a copy of the view, or no view")
			case !param.Ref && !param.Dependent && !view:
				v.fail("a function returns a borrow from a parameter that it takes over")
			}
		}
		for i, r := range f.DeclaredResults(T) {
			if T.HoldsBorrow(r) && len(types.SourcesOf(f.From, i)) == 0 {
				v.fail("a function returns a borrow, and has no parameter that it borrows from")
				return
			}
			for _, b := range T.BorrowsOf(r) {
				if T.Writes(b) != f.LendsToWrite(T, i) {
					v.fail("a function lends its caller a place for writing, and is itself lent it for reading, or the other way round")
				}
			}
		}
	}
	type position struct {
		block int
		stmt  int
	}
	said := map[position]bool{}
	// follow checks that a block begins with the statements that say what a call yields.
	follow := func(b int, to int, held []Holding) {
		v.where = "b" + strconv.Itoa(b) + " terminator"
		at, stmt := v.after(to, 0)
		// What is said, in the order in which it is.
		type saying struct {
			of     Holding
			callee Yield
			writes bool
			again  bool
		}
		says := []saying{}
		for i, h := range held {
			if len(h.From) == 0 {
				v.fail("a call yields a borrow, and has no argument that it borrows from")
			}
			// What is lent can be written through where every argument was lent for that.
			writes := len(T.BorrowsOf(h.Type)) > 0
			for _, callee := range h.From {
				writes = writes && callee.Given.Pass == PassInout && !callee.Viewed
			}
			if h.Adds {
				writes = T.LentToWrite(h.Type) // see ledElsewhere
			}
			for k, callee := range h.From {
				says = append(says, saying{of: h, callee: callee, writes: writes && !callee.Behind, again: k > 0 || h.Adds || i > 0 && samePlace(held[i-1].Dest, h.Dest)})
			}
		}
		for _, say := range says {
			callee := say.callee
			if stmt >= len(f.Blocks[at].Stmts) || f.Blocks[at].Stmts[stmt].Kind != StmtHeld {
				v.fail("nothing says what the result of " + callee.Name + " borrows from")
				break
			}
			s := f.Blocks[at].Stmts[stmt]
			said[position{block: at, stmt: stmt}] = true
			// A function that takes a view over hands on what the view borrowed.
			arg := callee.Given
			over := callee.Viewed && arg.Pass == PassMove && arg.Value.Kind == OperandMove
			if !samePlace(s.Dest, say.of.Dest) || s.Part != say.of.Part || arg.Value.Kind != OperandCopy && !over || !samePlace(s.Base, callee.Named()) || s.Flag != say.again || s.Mut != say.writes || s.Behind != callee.Behind {
				v.fail("the result of " + callee.Name + " is said to borrow from another place than the one that the call lends")
			}
			stmt++
		}
	}
	for b, block := range f.Blocks {
		if held := v.p.HeldAfter(f, block.Term); len(held) > 0 {
			follow(b, int(block.Term.Then), held)
		}
		returning := v.p.HeldReturning(f, block.Term)
		if len(returning) == 0 {
			continue
		}
		if !v.p.asksOfReturns(f, b) {
			v.where = "b" + strconv.Itoa(b) + " terminator"
			v.fail("nothing asks behind a loop whether its body returned")
		}
		for _, to := range f.ReturnsBehind(b) {
			follow(b, int(to), returning)
		}
	}
	for b, block := range f.Blocks {
		for j, s := range block.Stmts {
			if _, ahead := f.AheadOf(b, j); s.Kind == StmtHeld && !said[position{block: b, stmt: j}] && !ahead {
				v.where = "b" + strconv.Itoa(b) + " statement " + strconv.Itoa(j)
				v.fail("a borrow is said to be held where no call has yielded one")
			}
		}
	}
}

// ledElsewhere checks what the body of a loop says of the slots that it gives another borrow, and that the
// function around a loop hands such a body to one call, after which it says the same.
func (v *verifier) ledElsewhere() {
	f, T := v.f, v.p.Types
	v.where = "signature"
	for _, slot := range f.Through {
		if !f.Loop || slot < 0 || slot >= f.Captures || T.Kind(f.Locals[f.Params[slot]].Type) != types.KindBorrow || !T.Writes(f.Locals[f.Params[slot]].Type) {
			v.fail("something is written through that is no borrow for writing in a slot")
			return
		}
	}
	for _, slot := range f.Undone {
		if f.Later == 0 || slot < 0 || slot >= f.Captures {
			v.fail("something is undone by the calls of a body that puts none off")
			return
		}
	}
	for _, lead := range f.Leads {
		if lead.Slot < 0 || lead.Slot >= int(f.Captures) || lead.From.At < 0 || !lead.Global && lead.From.At >= int(f.Captures) || lead.Global && lead.From.At >= len(v.p.Globals) {
			v.fail("a borrow is led to something that the body of a loop did not capture")
			return
		}
		slot, from := f.Locals[f.Params[lead.Slot]], Local{ReadOnly: true}
		if lead.Global {
			from.Type = v.p.Globals[lead.From.At].Type
		} else {
			from = f.Locals[f.Params[lead.From.At]]
		}
		if !f.Loop || T.Kind(slot.Type) != types.KindBorrow && !v.p.LedView(f, f.Params[lead.Slot]) {
			v.fail("a borrow is led elsewhere, and is not handed to the body of a loop in a slot")
		}
		viewed := T.HoldsBorrow(from.Type)
		t := from.Type
		for _, field := range lead.From.Path {
			if t != types.Invalid {
				t = Step(T, t, Proj{Kind: ProjField, Field: field})
			}
		}
		if t == types.Invalid || lead.From.Self && !(viewed && !T.IsBorrow(from.Type)) || lead.Within && (viewed || v.kind(t) != types.KindSlice) {
			v.fail("a borrow is led to a part of what has none")
		}
		// A place that has no such view in it is what a view was given, which the ownership checker tells.
		inView := !slot.Out && T.IsBorrow(slot.Type) && T.HoldsBorrow(T.Elem(T.Underlying(slot.Type))) && !T.MayLend(t, T.Elem(T.Underlying(slot.Type)), true)
		inView = inView || !slot.Out && lead.Behind
		if lead.Behind && !v.p.OfViews(f, lead.Slot) {
			v.fail("a borrow of no view is said to lead to one that borrows something")
		}
		if T.LentToWrite(slot.Type) && !inView && !v.ledToWrite(slot, from, viewed && !lead.From.Self) {
			v.fail("a borrow for writing is led to what the body of a loop only reads")
		}
	}
	for b, block := range f.Blocks {
		for j, s := range block.Stmts {
			if s.Kind != StmtAssign || s.Rv != RvClosure && s.Rv != RvDefer || s.Func < 0 || int(s.Func) >= len(v.p.Funcs) || len(v.p.Funcs[s.Func].Leads) == 0 {
				continue
			}
			v.where = "b" + strconv.Itoa(b) + " statement " + strconv.Itoa(j)
			if s.Rv != RvClosure || s.Flag || s.Dest.Global || len(s.Dest.Proj) > 0 || f.Locals[s.Dest.Root].Kind != LocalTemp || !v.givenOnce(s.Dest.Root) {
				v.fail("the body of a loop that leads a borrow elsewhere is not handed to one call alone")
			}
		}
	}
}

// ledToWrite reports whether a slot for writing may be led to what the body of a loop captured, or, with lent,
// to what that was lent. A slot of a view also names what the view borrows, and writes nothing there.
func (v *verifier) ledToWrite(slot Local, from Local, lent bool) bool {
	T := v.p.Types
	if !lent {
		return !from.ReadOnly
	}
	return T.LentToWrite(from.Type) || T.HoldsBorrow(T.Elem(T.Borrowed(slot.Type)))
}

// givenOnce reports whether a temporary that holds a function value is made once, given to one call, and
// named by nothing else but the end of its storage.
func (v *verifier) givenOnce(local int32) bool {
	calls, ends := 0, 0
	for _, block := range v.f.Blocks {
		for _, s := range block.Stmts {
			for _, other := range s.Locals {
				if s.Kind == StmtEnd && other == local {
					ends++
				}
			}
		}
		for _, arg := range block.Term.Args {
			if arg.Value.Reads() && !arg.Value.Place.Global && arg.Value.Place.Root == local && len(arg.Value.Place.Proj) == 0 {
				calls++
			}
		}
	}
	return calls == 1 && timesNamed(v.f, local) == 2+ends
}

// returnsBorrow reports whether a result of the function holds a borrow.
func (v *verifier) returnsBorrow() bool {
	for _, r := range v.f.Results {
		if v.p.Types.HoldsBorrow(v.f.Locals[r].Type) {
			return true
		}
	}
	return false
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
