package own

import (
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/types"
	"strings"
)

// The second part of the ownership checker follows borrows. A local that is dependent
// and no parameter is a holder: it stands for a place, or holds the bits of a value
// that something else owns. So is one whose value is a borrow: what a call lends, or what
// the function lends its caller. Every statement that gives a holder something to hold
// makes a loan of the place it was taken from, and the holder keeps that loan, with
// the loans of the holder the place was reached through, until it is given something
// else. A loan matters while a holder that may hold it is used again later: from where
// it is made to there, every use of a place is compared with it.
//
// Places are compared as they are written. A place that starts at a holder is reached
// through it, and conflicts only with the loans of places that start at the same
// holder: the value behind it is guarded by the loans the holder carries, which stay
// with every borrow that is made through it. When a holder is given another place to
// stand for, the loans of the places that start at it name storage that it no longer
// leads to, and they end; what they guarded is still guarded by the loans that were
// carried along.

// loanKind says what a loan forbids.
type loanKind uint8

const (
	loanShared loanKind = iota // the place is read through the loan: it may be read, not changed
	loanExcl                   // the place is written through the loan: nothing else may reach it
	loanHold                   // a range loop walks the place: its elements may change, it may not
	// loanKeep is what a deferred call has of a variable it reaches where it is: the
	// variable may be read and written until the function returns, when the call
	// uses it, and it must still be there then: it is not moved from and not ended.
	loanKeep
)

// loan is one borrow of a place.
type loan struct {
	kind   loanKind
	place  mir.Place
	holder int32       // the local it was made into
	span   source.Span // where the borrow is written
	// mut is set for a loanKeep whose deferred call writes the place.
	mut bool
	// via says what the loan was made for, when that is not a borrow of the program:
	// a function literal that captures the place, or a deferred call.
	via uint8
	// made numbers the statement that made the loan, from 1.
	made int32
	// carrier is where a statement names the function value that carries the loan: a
	// deferred call is given a function value, and holds what that one captured.
	carrier source.Span
	// inside is where a function literal stands that a deferred call is lent and that uses the
	// place, or nothing.
	inside source.Span
	// shown is set for the loan of an argument that a call sees as an interface value, or
	// inside an optional: the temporary that holds that value has it.
	shown bool
	// called is set, with shown, for a function that the call is lent inside an optional in
	// order to call it.
	called bool
	// literal is set for what a deferred function literal uses of the function around
	// it: the words for it speak of the literal, not of a call that was lent a value.
	literal bool
	// loop is set for what the body of a `range` loop over a function uses of the
	// function around it: the words for it speak of the loop.
	loop bool
	// reach is set for a loanKeep of a borrow of the function, which a deferred call
	// reaches where it is: the borrow is not given another place while the call waits.
	reach bool
	// where is set for the loan of a variable that holds a window or a function
	// value, when a function value or a deferred call is given the address of the
	// variable: it reads what the variable holds when it runs, so the variable is not
	// given another value while the loan is in use. It is set too for a borrow of a
	// local that holds a view (mir.ViewIn).
	where bool
	// slot is set, with where, for the local that has a window, where what is borrowed is
	// the slice that is there and not its elements (see mir.WindowIn). A part that an argument
	// lends is held so too: the call takes it of the slice that is there then.
	slot bool
	// bits is set for a value that a function value or a deferred call is lent for reading:
	// it has the bytes for itself. Only a value with a cell is kept where it is.
	bits bool
	// within is set for a slice or a map that a function value has for writing and never gives
	// another value: it writes elements, or entries, as the body of a loop over the place may.
	within bool
	// lends is set, with viaResult, where what the call returned is a place that it lends,
	// and no function value.
	lends bool
	// byUse is set for a loan whose kind the program does not say where the loan is
	// made: a local borrow, a window, a variable that is given a window, what a `for`
	// or an `if` binds of a map. It is for writing when the function writes through a
	// holder while that holder holds the loan, and for reading otherwise (decide).
	byUse bool
	// adds is set for the loan of what a view is given while it goes on to hold what it
	// held: a field of it gets a new value. into is the place that gets it.
	adds bool
	into mir.Place
	// second is set for what the views at a place borrow, where the holder is a borrow of
	// the place.
	second bool
	// entry is set for the loan that a view parameter holds where the function starts: what
	// the caller gave the view to borrow. So is that of a slot (see led.go).
	entry bool
	// led is set for what the body of a loop gives a borrow of the function around the loop to
	// refer to: in the body, for what a slot holds where a turn starts, and in that function for
	// what it holds after the loop.
	led bool
	// part is set where a call that can fail lends several values, which stand together in the
	// one result that holds the loan: the number of the value that the loan is of, from 1.
	part int32
	// cut has the bounds of a window, where the place is that of the elements of the window.
	cut cut
}

// written is the write that makes a loan one for writing: where the function writes
// through a holder that may hold the loan then.
type written struct {
	found   bool
	span    source.Span // where the write is
	through int32       // the local that is written through
	// returned is set where the function returns the place for the caller to write to.
	returned bool
	// within is set where the function writes there itself, also where returned is set.
	within bool
}

const (
	viaBorrow  uint8 = iota
	viaClosure       // captured by a function value that borrows
	viaMethod        // the receiver of a method value that borrows
	viaDefer         // given to a deferred call
	// viaResult is the loan of what a function with a `from` clause was lent: the
	// function value, or the place, that it returned borrows the argument, for as long
	// as that is used. The carrier of the loan is the call.
	viaResult
)

// accessKind says what a statement does with a place.
type accessKind uint8

// The kinds of access. Those from accWrite on change the place or need it alone.
const (
	accRead      accessKind = iota // reads it
	accLend                        // lends it to a call, to be read
	accBorrow                      // borrows it into a local, to be read
	accWrite                       // assigns it, or changes it where it is
	accMove                        // moves the value out
	accLendMut                     // lends it to a call, to be written
	accBorrowMut                   // borrows it into a local, to be written through
	accFree                        // ends its storage
)

func (k accessKind) changes() bool {
	return k >= accWrite
}

// lends reports whether an access gives a place to a call to be written, at once or when a
// deferred call runs.
func (k accessKind) lends() bool {
	return k == accLendMut || k == accBorrowMut
}

// access is one use of a place by a statement.
type access struct {
	place mir.Place
	how   accessKind
	span  source.Span
	// late is set for what a call stores when it returns: the arguments are no longer
	// lent then.
	late bool
	// quiet is set for a place a deferred call will use when the function returns: it
	// is compared with the other operands of its statement, and with no loan.
	quiet bool
	// captured is set for a place that a function literal takes for its function
	// value: the words for it say so.
	captured bool
	// loop is set with captured when that literal is the body of a loop over a
	// function.
	loop bool
	// by is where the statement names a function value that makes the access when it
	// is called: the access itself is where that function value was made.
	by source.Span
	// from numbers the statement that made the loan an access of a deferred call
	// stands for, from 1.
	from int32
	// value is set for an argument that a call is given as a value of its own: a
	// read of a copy type with no cell, for a parameter in the default mode or a
	// `sink` parameter, which is given a copy as well. It is
	// computed before the call lends anything, so it overlaps nothing that the same
	// call is lent for writing.
	value bool
	// called is set for a function value that a call is lent in order to call it:
	// the call needs it alone, as what it is lent for writing, and the words for it
	// say what it is lent for.
	called bool
	// window is set for the end of a variable that has a window: the elements are another
	// value's, and stay.
	window bool
	// cut has the bounds of a window, where the place is that of the elements of the window.
	cut cut
	// length is set where only the length or the capacity of a slice is read, or where the slice is held
	// for a call and its elements are not, or for a loop that asks for no element. Who has a part of the slice cannot change either, for
	// writing as for reading: a window does not grow.
	length bool
}

// loans is what the analysis of borrows knows of one function.
type loans struct {
	p       mir.Program
	f       mir.Func
	number  []int32     // by local: its number among the holders, or -1
	holders []int32     // the holders, in the order of the locals
	list    []loan      // every loan of the function
	made    [][][]int32 // by block and statement, the terminator last: the loans made there
	words   int         // how many words a set of loans takes
	// beside is, by holder, the row of a second set for a holder that refers to views: what
	// the views borrow, where its own set has what it reaches them through; or -1.
	beside []int32
	// each has, by holder, the rows of the values that it has together, where each of these borrows
	// from what its own clause says, and nothing for any other holder.
	each    [][]int32
	owner   []int32    // by row: the holder whose set it is
	entry   heldAt     // what the view parameters hold where the function starts
	seats   []uint64   // the loans of the locals that hold views (mir.ViewIn)
	rooted  [][]uint64 // by holder: the loans of places that start at it
	in      []heldAt   // by block: what every holder may hold where the block starts
	reached []bool     // by block
	asked   [][]bool   // by block and holder: what it holds is asked for later, where the block starts
	live    [][]bool   // by block and holder: used later, where the block starts
	written []bool     // by local: the function writes through it
	wrote   []written  // by loan: the write that makes it a loan for writing
	parted  []int32    // the loans of one of several values that a call lends (loan.part)
	bounds  bounds     // what the bounds of windows and the indices of elements name
	asOne   bool       // the parts of a slice or array are not told apart, nor its length from them
	counted []bool     // by local: it holds a slice for a loop that asks for the length alone (mir.Counted), or empty
	onward  []onward   // where a borrow is bound again that the calls of a loop go on using
	carries []carried  // where a borrow is bound to a place in the one it had, which a deferred call has
}

// resultOf returns the call whose result borrows what a temporary stands for: a call
// of a function with a `from` clause. The carrier of the result holds the temporary
// (see mir.Func.Carrier), and has the span of the call. A function literal that such
// a function returns has a carrier too, and is no call.
func (ls *loans) resultOf(local int32) (source.Span, bool) {
	if l := ls.f.Locals[local]; l.Kind != mir.LocalTemp || !l.Ref {
		return source.Span{}, false
	}
	for _, block := range ls.f.Blocks {
		for _, s := range block.Stmts {
			if s.Kind != mir.StmtAssign || s.Rv != mir.RvClosure || int(s.Func) < 0 || int(s.Func) >= len(ls.p.Funcs) || !ls.p.Funcs[s.Func].Carrier {
				continue
			}
			for k := 1; k < len(s.Args); k++ {
				if o := s.Args[k]; o.Kind == mir.OperandCopy && !o.Place.Global && o.Place.Root == local {
					if strings.HasPrefix(ls.p.File.Slice(s.Span), "func") {
						return source.Span{}, false
					}
					return s.Span, true
				}
			}
		}
	}
	return source.Span{}, false
}

// receives reports whether a temporary stands for the receiver of a method value: one that a
// deferred call is given in a loop (see lentMethod in the lowering).
func (ls *loans) receives(local int32) bool {
	if l := ls.f.Locals[local]; l.Kind != mir.LocalTemp || !l.Ref {
		return false
	}
	for _, block := range ls.f.Blocks {
		for _, s := range block.Stmts {
			if s.Kind != mir.StmtAssign || s.Rv != mir.RvClosure || int(s.Func) < 0 || int(s.Func) >= len(ls.p.Funcs) || !ls.p.Funcs[s.Func].Bound {
				continue
			}
			if o := s.Args[0]; o.Reads() && !o.Place.Global && o.Place.Root == local && len(o.Place.Proj) == 0 {
				return true
			}
		}
	}
	return false
}

// elems returns the place of the elements of a slice or an array, or of the entries of
// a map: any of them. Which ones a window has stands beside its place (cut).
func elems(p mir.Place) mir.Place {
	proj := []mir.Proj{}
	proj = append(proj, p.Proj...)
	proj = append(proj, mir.Proj{Kind: mir.ProjIndex, Local: anyElement})
	return mir.Place{Global: p.Global, Root: p.Root, Proj: proj}
}

// The two parts of an entry of a map, as fields of the place of the entries: a borrow
// of the key of an entry and one of its value do not overlap, and a statement that
// adds or removes entries changes both.
const (
	partKey   = 0
	partValue = 1
)

// part returns the place of the keys, or of the values, of the entries of a map.
func part(m mir.Place, which int32) mir.Place {
	p := elems(m)
	proj := p.Proj
	proj = append(proj, mir.Proj{Kind: mir.ProjField, Field: which})
	return mir.Place{Global: p.Global, Root: p.Root, Proj: proj}
}

// The ways two places can lie to each other.
const (
	apart    = iota // no part of one is a part of the other
	same            // they are one place
	contains        // the second is a part of the first
	inside          // the first is a part of the second
)

// relate compares two places as they are written. Two fields of one struct are apart;
// two elements of one slice are not, whatever their indices: whether those show that the two are
// apart is asked where it matters (clearOf). What a borrow leads to is no part of the local that
// holds the borrow.
func relate(a mir.Place, b mir.Place) int {
	if a.Global != b.Global || a.Root != b.Root || leads(a) != leads(b) {
		return apart
	}
	for i := 0; i < len(a.Proj) && i < len(b.Proj); i++ {
		x, y := a.Proj[i], b.Proj[i]
		if x.Kind == mir.ProjField && y.Kind == mir.ProjField && x.Field != y.Field {
			return apart
		}
	}
	switch {
	case len(a.Proj) == len(b.Proj):
		return same
	case len(a.Proj) < len(b.Proj):
		return contains
	}
	return inside
}

// leads reports whether a place is one that a borrow leads to which is a value: it lies past
// the step from the local that holds the borrow.
func leads(p mir.Place) bool {
	for _, step := range p.Proj {
		if step.Kind == mir.ProjLent {
			return true
		}
	}
	return false
}

// conflicts reports whether an access breaks a loan.
func conflicts(a access, l loan) bool {
	rel := relate(a.place, l.place)
	if rel == apart || a.window && len(l.place.Proj) != 0 || a.length && rel == contains {
		return false
	}
	switch l.kind {
	case loanExcl:
		return true
	case loanShared:
		return a.how.changes()
	case loanHold:
		return a.how.changes() && (rel == same || rel == contains)
	case loanKeep:
		return a.how == accMove || a.how == accFree
	}
	return false
}

// outOfReach reports whether an access is the end of a variable that has a window or the handle of a map, and a loan is
// what something has of it that was given these bits for its own. The elements stay lent by the loans that the
// variable has itself.
func (ls *loans) outOfReach(a access, l loan) bool {
	at := l.place
	if a.how != accFree || !l.bits || at.Global || len(at.Proj) != 0 {
		return false
	}
	local := ls.f.Locals[at.Root]
	return local.Dependent && !local.Ref && mir.LentByBits(ls.p, local.Type)
}

// borrowsFor reports whether a statement gives a function value, or a deferred call, the
// places it borrows.
func borrowsFor(s mir.Stmt) bool {
	return s.Kind == mir.StmtAssign && (s.Rv == mir.RvClosure || s.Rv == mir.RvDefer)
}

// lendsToWrite reports whether a statement makes an interface value that is lent a
// place for writing.
func lendsToWrite(s mir.Stmt) bool {
	return s.Kind == mir.StmtAssign && (s.Rv == mir.RvInterface || s.Rv == mir.RvAs) && s.Mut
}

// stays reports whether a place is a variable, or a field of one through structs,
// that does not go away before the function returns unless a statement says so: it
// starts at a local that borrows nothing, a parameter or a package variable. So does what
// a deferred literal is handed through a holder: the holder is the place of the result
// there, and once it has a value it never loses it, since nothing is moved out of it and
// an assignment puts another one in the same place (ruling of 2026-12-16).
//
// A local that holds a view stays too: what it borrows then is guarded because the view is in
// use where the deferred calls run.
func (ls *loans) stays(p mir.Place) bool {
	if !p.Global && ls.number[p.Root] >= 0 && (!ls.view(p.Root) || ls.beside[ls.number[p.Root]] >= 0) {
		return false
	}
	for i, step := range p.Proj {
		held := i == 0 && step.Kind == mir.ProjPayload && step.Field == mir.AltPresent && !p.Global && ls.f.Locals[p.Root].Holder != mir.NotHolder
		if step.Kind != mir.ProjField && !held {
			return false
		}
	}
	return true
}

// staysBorrowed reports whether a place is a borrow of the function, or a field of
// what one refers to through structs: a variable that was declared with `&`. A
// deferred function literal reaches it where it is, as it reaches a variable that owns
// its value (ruling of 2026-12-13): the address it is given is where the borrow leads
// when the `defer` statement runs, which is where it leads when the function returns,
// since a borrow that a literal uses is never given another place. What the borrow
// refers to is guarded by the loans of the borrow, which the deferred call carries to
// the return of the function.
func (ls *loans) staysBorrowed(p mir.Place) bool {
	if p.Global || ls.number[p.Root] < 0 {
		return false
	}
	at := ls.f.Locals[p.Root]
	if at.Kind != mir.LocalVar || at.Name == "" {
		return false
	}
	if !at.Ref {
		// A variable that holds a window, as a whole: the deferred call reads what
		// the variable holds when it runs, and the variable is given no other window
		// until then (ruling of 2026-12-13).
		return ls.windowVar(p)
	}
	for _, step := range p.Proj {
		if step.Kind != mir.ProjField {
			return false
		}
	}
	return true
}

// declares reports whether a statement is the one that gives a local its first value:
// no statement before it in its block, and no other block, assigns the local.
func (ls *loans) declares(local int32, b int, j int) bool {
	count := 0
	for _, block := range ls.f.Blocks {
		for _, s := range block.Stmts {
			if (s.Kind == mir.StmtBorrow || s.Kind == mir.StmtAssign) && !s.Dest.Global && s.Dest.Root == local && len(s.Dest.Proj) == 0 {
				count++
			}
		}
	}
	return count == 1
}

// windowVar reports whether a place is a variable of the program that holds a window, or the handle of a map.
func (ls *loans) windowVar(p mir.Place) bool {
	if p.Global || len(p.Proj) != 0 {
		return false
	}
	at := ls.f.Locals[p.Root]
	return at.Kind == mir.LocalVar && at.Name != "" && at.Dependent && !at.Ref && mir.LentByBits(ls.p, at.Type)
}

// lent returns the loans of what a function value or a deferred call borrows: one for
// each place it is given to reach where it is, and one for each value it is lent.
func (ls *loans) lent(s mir.Stmt) []loan {
	out := []loan{}
	captured, inside := capturedBy(ls.p, s)
	for i, arg := range s.Passed() {
		o := arg.Value
		if o.Kind != mir.OperandCopy && !(o.Kind == mir.OperandMove && ls.viewed(o.Place)) {
			continue // what is moved, and is no view, borrows nothing
		}
		l := loan{kind: loanShared, place: o.Place, holder: s.Dest.Root, span: pick(o, s.Span), via: viaClosure, literal: i < len(captured) && captured[i]}
		if s.Rv == mir.RvDefer {
			l.via, l.inside = viaDefer, inside[i]
		} else if int(s.Func) >= 0 && int(s.Func) < len(ls.p.Funcs) && ls.p.Funcs[s.Func].Bound {
			l.via = viaMethod
		} else if int(s.Func) >= 0 && int(s.Func) < len(ls.p.Funcs) && ls.p.Funcs[s.Func].Loop {
			l.loop = true
		}
		// The address of a variable that holds a window or a function value: the
		// function reaches the variable where it is.
		l.where = (arg.Pass == mir.PassRef || arg.Pass == mir.PassInout) && !o.Place.Global && len(o.Place.Proj) == 0 && ls.f.Locals[o.Place.Root].Dependent && !ls.f.Locals[o.Place.Root].Ref
		switch arg.Pass {
		case mir.PassRef:
			l.bits = s.Rv == mir.RvClosure && mir.KeepsBits(ls.p, ls.f, s.Func, arg)
		case mir.PassInout:
			l.kind = loanExcl
			l.within = s.Rv == mir.RvClosure && (ls.isSlice(o.Place) || ls.isMap(o.Place)) && !mir.StoresWhole(ls.p, s.Func, i)
		case mir.PassLend:
			l.bits = !ls.p.Types.HoldsCell(ls.typeOf(o.Place))
			if mir.Mutates(ls.p, ls.f, o) && !mir.OnlyReadHeld(ls.p, s, i) {
				// A function that is lent is called, and one that may change what
				// it captured needs it alone. One that is lent to a parameter that
				// only reads it is not called, and is lent as any other value is.
				l.kind = loanExcl
			}
			if mir.LendsWindow(ls.p, s, i) {
				l.kind = loanExcl
			}
		default:
			// A copy, or a value that is moved, which is the function's own; a view borrows
			// what it did where it was.
			if ls.viewed(o.Place) {
				l.place = mir.Lent(o.Place)
				out = append(out, l)
			}
			continue
		}
		// A borrow of the function is reached where it is by a deferred function
		// literal that names it, and by a deferred call that is given it with `&`
		// (rulings of 2026-12-13).
		reached := (l.literal || arg.Pass == mir.PassInout) && ls.staysBorrowed(o.Place)
		if s.Rv == mir.RvDefer && arg.Pass != mir.PassLend && (ls.stays(o.Place) || reached) {
			l.mut = l.kind == loanExcl
			l.kind = loanKeep
			l.reach = reached
		}
		if ls.viewed(o.Place) && (l.kind != loanKeep || reached) {
			// The place of a view: the function reaches what the view borrows as well.
			more := l
			more.kind, more.place, more.mut, more.reach, more.where = loanShared, mir.Lent(o.Place), false, false, false
			out = append(out, more)
		}
		lit, _, _, held := mir.Stmt{}, 0, 0, false
		if s.Rv == mir.RvDefer && len(o.Place.Proj) == 0 && !o.Place.Global {
			lit, _, _, held = ls.literal(o.Place.Root)
		}
		if !held {
			out = append(out, l)
			continue
		}
		if arg.Pass != mir.PassLend || s.Rv == mir.RvDefer && ls.f.Loop {
			// A deferred literal that names the variable is given its address and calls
			// what it holds when the literal runs, so the variable has to be there then. In the
			// body of a loop over a function what the value captured lies in the frame of the
			// body, which is gone by then.
			l.kind = loanKeep
			l.reach = true
			out = append(out, l)
		}
		// A variable that holds a function literal, and is deferred. The deferred call
		// has the function value for itself, not the variable, and reaches what the
		// literal captured as a deferred literal would: where it is.
		for _, c := range lit.Passed() {
			if c.Value.Kind != mir.OperandCopy || (c.Pass != mir.PassRef && c.Pass != mir.PassInout) {
				continue
			}
			// A borrow of the function that the literal names is reached where it is
			// as well (ruling of 2026-12-13).
			reached := ls.staysBorrowed(c.Value.Place)
			if !ls.stays(c.Value.Place) && !reached {
				continue
			}
			keep := loan{kind: loanKeep, mut: c.Pass == mir.PassInout, place: c.Value.Place, holder: s.Dest.Root, span: pick(c.Value, lit.Span), via: viaDefer, carrier: pick(o, source.Span{}), reach: reached}
			if int(lit.Func) >= 0 && int(lit.Func) < len(ls.p.Funcs) && ls.p.Funcs[lit.Func].Bound && !keep.mut {
				// A method that reads its receiver: in Go its value holds the receiver as it
				// was where the value was made, so nothing may change it before the call runs.
				keep.kind, keep.reach = loanShared, false
				// It has the address of a variable that holds the handle of a map, which is given no other one until then.
				keep.where = ls.windowVar(keep.place)
				if ls.viewed(keep.place) {
					behind := keep
					behind.place = mir.Lent(keep.place)
					out = append(out, behind)
				}
			}
			out = append(out, keep)
		}
	}
	return out
}

// capturedBy says of each value that a `defer` statement holds whether a function literal uses
// it of the function around it. The statement defers a literal that is called where it is
// written, as `defer func() { ... }()`, which has the first of the values, or the function that
// cb wrote for the call makes a literal that the call is lent. For a value of the second kind it
// says as well where that literal stands.
func capturedBy(p mir.Program, s mir.Stmt) ([]bool, []source.Span) {
	out, lent := make([]bool, len(s.Args)), make([]source.Span, len(s.Args))
	if s.Rv != mir.RvDefer || int(s.Func) < 0 || int(s.Func) >= len(p.Funcs) {
		return out, lent
	}
	fn := p.Funcs[s.Func]
	for _, block := range fn.Blocks {
		t := block.Term
		if t.Kind != mir.TermCall || int(t.Func) < 0 || int(t.Func) >= len(p.Funcs) {
			continue
		}
		if callee := p.Funcs[t.Func]; !callee.Bound {
			for i := 0; i < int(callee.Captures) && i < len(out); i++ {
				out[i] = true
			}
			break
		}
	}
	for _, block := range fn.Blocks {
		for _, made := range block.Stmts {
			if made.Kind != mir.StmtAssign || made.Rv != mir.RvClosure || int(made.Func) < 0 || int(made.Func) >= len(p.Funcs) || p.Funcs[made.Func].Bound {
				continue
			}
			for _, held := range made.Args {
				for i, param := range fn.Params {
					if i < len(out) && whole(held) == param {
						out[i], lent[i] = true, made.Span
					}
				}
			}
		}
	}
	return out, lent
}

// literal returns the statement that makes the function value of a local, with its
// block and position, when the local is a variable that holds one function literal
// which borrows what it captured, or the temporary of a literal that is passed where it
// is written: such a local is given its value once.
func (ls *loans) literal(local int32) (mir.Stmt, int, int, bool) {
	temp := ls.f.Locals[local].Kind == mir.LocalTemp
	if !temp && ls.f.Locals[local].Kind != mir.LocalVar {
		return mir.Stmt{}, 0, 0, false
	}
	// The value is made in a temporary and copied to the variable.
	for step := 0; step < 4; step++ {
		at := ls.f.Locals[local]
		found, fb, fj, count := mir.Stmt{}, 0, 0, 0
		if at.Ref || !at.Dependent || at.Kind == mir.LocalParam || ls.p.Types.Under(at.Type) != types.KindFunc {
			return found, 0, 0, false
		}
		for b, block := range ls.f.Blocks {
			for j, s := range block.Stmts {
				if s.Kind == mir.StmtAssign && !s.Dest.Global && s.Dest.Root == local {
					found, fb, fj = s, b, j
					count++
				}
			}
			for _, d := range block.Term.Dests {
				if !d.Global && d.Root == local {
					count += 2
				}
			}
		}
		if count != 1 || len(found.Dest.Proj) != 0 {
			return found, 0, 0, false
		}
		if found.Rv == mir.RvClosure {
			return found, fb, fj, !temp || step == 0 && int(found.Func) >= 0 && int(found.Func) < len(ls.p.Funcs) && isLiteral(ls.p.Funcs[found.Func])
		}
		if found.Rv != mir.RvUse || found.A.Kind != mir.OperandCopy || found.A.Place.Global || len(found.A.Place.Proj) != 0 {
			return found, 0, 0, false
		}
		local = found.A.Place.Root
	}
	return mir.Stmt{}, 0, 0, false
}

// holder returns the number of a local among the holders, or -1.
func (ls *loans) holder(place mir.Place) int32 {
	if place.Global {
		return -1
	}
	return ls.number[place.Root]
}

// whole returns the holder that a place is the whole of, or -1.
func (ls *loans) whole(place mir.Place) int32 {
	if place.Global || len(place.Proj) > 0 {
		return -1
	}
	return ls.number[place.Root]
}

// lentWhole reports whether argument i of a call goes to a parameter that is declared
// `inout var`: the function is lent the variable that owns the slice, and may give it
// another length or another slice. It is read from what the call names: the function,
// the type of the function value, or the method the interface asks for.
func (ls *loans) lentWhole(t mir.Term, i int) bool {
	T := ls.p.Types
	switch t.Kind {
	case mir.TermCall:
		if int(t.Func) < 0 || int(t.Func) >= len(ls.p.Funcs) {
			return true // nothing is known of the function: it may do the most
		}
		callee := ls.p.Funcs[t.Func]
		return i < len(callee.Params) && callee.Locals[callee.Params[i]].Whole
	case mir.TermCallValue:
		sig := T.Underlying(t.A.Type)
		if T.Kind(sig) != types.KindFunc || i >= T.Count(sig) {
			return true
		}
		return T.ParamWhole(sig, i)
	case mir.TermCallMethod:
		if i == 0 {
			return false // the interface value itself
		}
		if len(t.Args) == 0 {
			return true
		}
		iface := T.Underlying(t.Args[0].Value.Type)
		if T.Kind(iface) != types.KindInterface || int(t.Slot) < 0 || int(t.Slot) >= T.NumIMethods(iface) {
			return true
		}
		sig := T.IMethod(iface, int(t.Slot)).Sig
		if i-1 >= T.Count(sig) {
			return true
		}
		return T.ParamWhole(sig, i-1)
	}
	return true
}

// givenAnew returns where a function literal gives the place of an access another value, for a statement
// that calls the literal or makes a function value of it, and whether that is a call which the place is
// lent to there. The span is empty where no literal does.
func (ls *loans) givenAnew(x clash) (source.Span, bool) {
	fn, args := int32(-1), []mir.Arg{}
	if s, found := ls.stmtAt(int(x.block), int(x.stmt)); found && borrowsFor(s) {
		fn, args = s.Func, s.Passed()
	} else if t := ls.f.Blocks[x.block].Term; !found && t.Kind == mir.TermCall {
		fn, args = t.Func, t.Args
	}
	if int(fn) < 0 || int(fn) >= len(ls.p.Funcs) {
		return source.Span{}, false
	}
	for i, arg := range args {
		if i < int(ls.p.Funcs[fn].Captures) && arg.Pass == mir.PassInout && arg.Value.Reads() && relate(arg.Value.Place, x.acc.place) == same {
			return mir.GivenAnew(ls.p, fn, i)
		}
	}
	return source.Span{}, false
}

// isMap reports whether a place holds a map.
func (ls *loans) isMap(place mir.Place) bool {
	return ls.p.Types.Under(mir.PlaceType(ls.p, ls.f, place)) == types.KindMap
}

// isSlice reports whether a place holds a slice.
func (ls *loans) isSlice(place mir.Place) bool {
	return ls.p.Types.Under(mir.PlaceType(ls.p, ls.f, place)) == types.KindSlice
}

// stmtAt returns the statement at a position of a block, and false for the position of
// the terminator.
func (ls *loans) stmtAt(b int, j int) (mir.Stmt, bool) {
	if j < len(ls.f.Blocks[b].Stmts) {
		return ls.f.Blocks[b].Stmts[j], true
	}
	return mir.Stmt{}, false
}

// pick returns the span of an operand when lowering kept it, and the span of the
// statement otherwise.
func pick(o mir.Operand, span source.Span) source.Span {
	if o.Span.End > o.Span.Start {
		return o.Span
	}
	return span
}

// kindOf returns the kind of a loan that is lent for writing or for reading.
func kindOf(mut bool) loanKind {
	if mut {
		return loanExcl
	}
	return loanShared
}

// cuts reports whether a statement shortens a slice of views where it is: the variable goes
// on to hold the views that it has, and what they borrow.
func (ls *loans) cuts(s mir.Stmt) bool {
	return s.Kind == mir.StmtAssign && s.Rv == mir.RvWindow && s.Flag && !s.Dest.Global && ls.view(s.Dest.Root) && !ls.refers(s.Dest.Root)
}

// definesHolder reports whether a statement gives its destination, a whole holder,
// something to hold. Every other statement that names a holder as its destination
// writes through it.
func (ls *loans) definesHolder(s mir.Stmt) bool {
	if s.Kind != mir.StmtBorrow && s.Kind != mir.StmtHeld && s.Kind != mir.StmtAssign {
		return false
	}
	if ls.whole(s.Dest) < 0 || ls.cuts(s) {
		return false
	}
	switch {
	case s.Kind == mir.StmtBorrow:
		return true
	case s.Kind == mir.StmtHeld:
		return !s.Flag // one with Flag adds to what the statement before it says
	case s.Kind != mir.StmtAssign:
		return false
	case !ls.elsewhere(s.Dest.Root):
		return true
	}
	return s.Binds() || ls.fills(s)
}

// elsewhere reports whether what a local stands for lies behind an address, so that an assignment to the local writes a
// place and is no definition of the local. The body of a loop over a function has the address of a view of
// the function around it as well, and says all that it gives it, so there the view counts as one of its own.
func (ls *loans) elsewhere(local int32) bool {
	return ls.f.Locals[local].Ref && !ls.p.LedView(ls.f, local)
}

// makes returns the loans a position of a block makes.
func (ls *loans) makes(b int, j int) []loan {
	if s, ok := ls.stmtAt(b, j); ok && s.Kind == mir.StmtHeld && !mir.HasViews(ls.p, ls.f, s.Base) && mir.ViewsLent(ls.p, ls.f, b, s) {
		// The views in what the call lends are those of another thing that it was lent.
		return ls.begins(b, j)
	}
	return ls.alongside(ls.begins(b, j))
}

// madeFor reports whether a place is an interface value that was made of a place to lend that
// to a field of a view: a temporary, to whose address the field refers. It borrows from the
// place, and is a value by itself, which ends with the function that made it.
func madeFor(p mir.Program, f mir.Func, place mir.Place) bool {
	if place.Global || len(place.Proj) > 0 {
		return false
	}
	l := f.Locals[place.Root]
	return l.Kind == mir.LocalTemp && l.Dependent && !l.Ref && p.Types.IsDynamic(l.Type)
}

// begins is makes for the loans that the statement says itself.
func (ls *loans) begins(b int, j int) []loan {
	out := []loan{}
	T := ls.p.Types
	s, ok := ls.stmtAt(b, j)
	if !ok {
		t := ls.f.Blocks[b].Term
		if t.Kind == mir.TermFind && len(t.Dests) == 1 && ls.whole(t.Dests[0]) >= 0 && t.A.Reads() {
			out = append(out, loan{kind: kindOf(t.Mut), place: part(t.A.Place, partValue), holder: t.Dests[0].Root, span: pick(t.A, t.Span), byUse: true})
		}
		return out
	}
	if s.Kind == mir.StmtHeld && ls.whole(s.Dest) >= 0 {
		if call, ahead := ls.f.AheadOf(b, j); ahead {
			// What the body of a loop lends a call that it puts off (see later.go). Where the call
			// writes it and another turn follows, the body is refused: the call of the turn before
			// has it still.
			if s.Mut && ls.p.PutsOffAgain(ls.f, call.Func) {
				return out
			}
			l := loan{kind: kindOf(s.Mut), place: s.Base, holder: s.Dest.Root, span: s.Span, via: viaDefer}
			if held := ls.typeOf(s.Base); mir.LentByBits(ls.p, held) {
				leads := ls.p.GivesAddress(call, held)
				l.bits = !leads && !T.HoldsCell(held)
				if at := mir.HasBits(ls.p, ls.f, s.Base); leads && at >= 0 {
					// The call has the address of the variable that has the window or the handle.
					out = append(out, loan{kind: loanShared, place: mir.LocalPlace(at), holder: l.holder, span: s.Span, via: viaDefer, where: true, slot: true})
				} else if leads {
					out = append(out, l) // and here that of the place in a view
				}
				if ls.isSlice(s.Base) || !s.Mut {
					l.place = elems(s.Base)
				}
			}
			out = append(out, l)
			return out
		}
		return ls.heldBy(b, s)
	}
	if !ls.definesHolder(s) {
		return ls.added(s)
	}
	dest := s.Dest.Root
	ref := ls.elsewhere(dest)
	if ls.fills(s) {
		out = append(out, ls.copied(s.A, dest, s.Span))
		return out
	}
	if s.Kind == mir.StmtBorrow && leads(s.Base) && !T.IsBorrow(ls.typeOf(s.Base.Holding())) {
		// What a view borrows, for the carrier of a function value that has a copy of the
		// view.
		l := loan{kind: loanShared, place: s.Base, holder: dest, span: s.Span}
		out = append(out, l)
		if ls.beside[ls.number[dest]] >= 0 {
			l.second = true
			out = append(out, l)
		}
		return out
	}
	if s.Kind == mir.StmtBorrow {
		l := loan{kind: kindOf(s.Mut), place: s.Base, holder: dest, span: s.Span, byUse: true}
		if call, ok := ls.resultOf(dest); ok {
			l.via, l.carrier = viaResult, call
		} else if ls.receives(dest) {
			l.via = viaMethod
		}
		switch {
		case s.Flag:
			l.kind = loanHold
		case s.HoldsPart():
			l.place, l.cut = elems(s.Base), partHeld(s)
		case !mir.LeadsInto(ls.p, ls.f, dest) && ls.isSlice(s.Base):
			// A window of a whole slice reaches its elements, and never its length.
			l.place = elems(s.Base)
		case !s.Mut && ls.isMap(s.Base) && mir.TakesBits(ls.p, ls.f, dest, 0, ls.typeOf(s.Base)):
			// The handle of a map leads to the entries, wherever the one that it was copied from is.
			l.place = elems(s.Base)
		}
		if view := mir.ViewIn(ls.p, ls.f, s.Base); view >= 0 && ref && !mir.LeavesView(ls.p, ls.f, s.Base) {
			// The borrow leads into the variable or the temporary that holds the view.
			if len(s.Base.Proj) == 0 {
				l.where = true
			} else {
				out = append(out, loan{kind: loanShared, place: mir.LocalPlace(view), holder: dest, span: s.Span, where: true})
			}
		}
		if madeFor(ls.p, ls.f, s.Base) {
			l.where = true // the same for the interface value that was made for a field of a view
		}
		if mir.WindowIn(ls.p, ls.f, s.Base, dest, 0) >= 0 {
			// The same for the local that has the window.
			l.where, l.slot = true, true
		}
		if at := s.Base; ls.f.Locals[dest].Lent && !at.Global && ls.f.Locals[at.Root].Ref && ls.number[at.Root] >= 0 {
			// An argument that a borrow leads to is the place where the borrow leads as the argument is written: a later
			// argument may not give the borrow another one (ruling of 2026-12-30). Both places are there all the while,
			// so this is a matter of what the call means and not of memory. Of a place that the call is lent whole for
			// writing, and of a function value, nothing else is asked.
			l.where, l.slot = true, true
			if s.Mut {
				l.kind = loanKeep
			}
		}
		out = append(out, l)
		out = append(out, ls.alsoLent(dest, s.Base, s.Span)...)
		return out
	}
	if s.Rv == mir.RvPointee || s.Rv == mir.RvRawSlice {
		// What a raw pointer points at has no owner that the compiler knows: no loan
		// protects it, and it conflicts with none.
		return out
	}
	if ref {
		// An entry of a map, or the key or the value at a position of it.
		which := int32(partValue)
		if s.Rv == mir.RvMapKey {
			which = partKey
		}
		// A statement that makes the entry writes the map where it stands.
		out = append(out, loan{kind: kindOf(s.Rv == mir.RvMapEntry || s.Mut), place: part(s.Base, which), holder: dest, span: s.Span, byUse: s.Rv != mir.RvMapEntry})
		return out
	}
	switch s.Rv {
	case mir.RvClosure, mir.RvDefer:
		return ls.lent(s)
	case mir.RvReplace, mir.RvPop:
		if T.HoldsBorrow(ls.typeOf(s.Dest)) {
			// The value that was in the place borrows what it borrowed there, and the
			// place is given another one.
			out = append(out, loan{kind: loanShared, place: mir.Lent(s.Base), holder: dest, span: s.Span})
			out = append(out, ls.added(s)...)
			return out
		}
	case mir.RvUse:
		if s.A.Kind == mir.OperandCopy || s.A.Kind == mir.OperandMove && T.HoldsBorrow(s.A.Type) {
			l := loan{kind: kindOf(ls.written[dest]), place: s.A.Place, holder: dest, span: pick(s.A, s.Span), byUse: true}
			if ls.refers(dest) {
				// A window of views refers to the elements, and holds what they borrow.
				l.place = elems(s.A.Place)
				out = append(out, ls.alsoLent(dest, s.A.Place, l.span)...)
			} else if T.HoldsBorrow(s.A.Type) {
				// A copy of a borrow leads where the borrow does.
				l = ls.copied(s.A, dest, s.Span)
				if ls.lendsViews(dest) {
					out = append(out, loan{kind: loanShared, place: mir.Lent(l.place), holder: dest, span: l.span, second: true})
				}
			}
			if s.Flag {
				l.kind = loanHold
			}
			out = append(out, l)
		}
		return out
	case mir.RvWindow:
		out = append(out, loan{kind: kindOf(s.Mut), place: elems(s.Base), cut: cutBy(s.A, s.B), holder: dest, span: s.Span, byUse: true})
		out = append(out, ls.alsoLent(dest, s.Base, s.Span)...)
		return out
	case mir.RvMapLookup, mir.RvMapKey, mir.RvMapValue:
		which := int32(partValue)
		if s.Rv == mir.RvMapKey {
			which = partKey
		}
		out = append(out, loan{kind: kindOf(s.Mut), place: part(s.Base, which), holder: dest, span: s.Span, byUse: true})
		return out
	}
	// shown is set for an interface value or an optional that a temporary holds: an
	// argument that a call sees as an interface value, or inside an optional.
	shown := (s.Rv == mir.RvInterface || s.Rv == mir.RvAs || s.Rv == mir.RvBuild) && ls.f.Locals[dest].Kind == mir.LocalTemp
	if lendsToWrite(s) {
		// An interface value that is lent a place for writing holds its address, of
		// whatever type the place is, and has it alone.
		if s.A.Kind == mir.OperandCopy {
			out = append(out, loan{kind: loanExcl, place: s.A.Place, holder: dest, span: pick(s.A, s.Span), shown: shown})
		}
		return out
	}
	// A value that is made to be looked at borrows what it is made of. An interface
	// value that is lent a place holds the address of the place, of whatever type the
	// place is: a copy type too is read where it is, for as long as the value is used.
	operands := []mir.Operand{s.A, s.B}
	operands = append(operands, s.Args...)
	for i, o := range operands {
		if o.Reads() && T.HoldsBorrow(o.Type) {
			// The optional or the result that holds a borrow leads where that does.
			l := ls.copied(o, dest, s.Span)
			if s.Rv == mir.RvBuild && s.Alt == mir.AltPresent && len(ls.each[ls.number[dest]]) > 0 {
				l.part = int32(i) - 1 // one of the values that stand together there: A and B come first
			}
			out = append(out, l)
			continue
		}
		// An array for the values of a `...` parameter has the bits of a copy that is counted, which
		// another local goes on to hold.
		lent := i == 0 && s.Rv == mir.RvInterface && s.Flag || mir.Gathers(ls.p, ls.f, s.Dest) >= 0 && T.NeedsDrop(o.Type)
		if o.Kind == mir.OperandCopy && (lent || !T.IsCopy(o.Type)) {
			// A function in the optional may be called by whoever has that, which needs the
			// function alone.
			called := s.Rv == mir.RvBuild && s.Mut && mir.Mutates(ls.p, ls.f, o)
			out = append(out, loan{kind: kindOf(called), place: o.Place, holder: dest, span: pick(o, s.Span), shown: shown, called: called})
		}
	}
	return out
}

// heldBy returns the loans of a result of a call, for one place that the call was lent. Where
// the call can fail, the several values that it lends stand together in one result, and each has
// loans of its own there, as each result of a call that cannot fail has: whoever takes one of
// them out goes on with the loans of that one (reach).
func (ls *loans) heldBy(b int, s mir.Stmt) []loan {
	T := ls.p.Types
	out := []loan{}
	several := ls.severalIn(s.Dest)
	if several == types.Invalid {
		return ls.heldFor(b, s)
	}
	for i := 0; i < T.Count(several); i++ {
		value := T.At(several, i)
		if !T.HoldsBorrow(value) || s.Part > 0 && s.Part != int32(i)+1 {
			continue // or the statement is about another of them
		}
		one := s
		one.Mut, one.Part = s.Mut && T.LentToWrite(value), int32(i)+1
		for _, l := range ls.heldFor(b, one) {
			l.part = int32(i) + 1
			out = append(out, l)
		}
	}
	return out
}

// severalIn returns the type of the several values that the local of a place has together, where
// it holds what a call that can fail returned, and the invalid type for any other place.
func (ls *loans) severalIn(place mir.Place) types.Type {
	if place.Global {
		return types.Invalid
	}
	return mir.Together(ls.p.Types, ls.f.Locals[place.Root].Type)
}

// partOf returns the number of the value, from 1, that a place leads to in a result that has
// several values which a call lends (loan.part), and 0 for any other place.
func (ls *loans) partOf(place mir.Place) int32 {
	if len(place.Proj) < 2 || ls.severalIn(place) == types.Invalid {
		return 0
	}
	if place.Proj[0].Kind != mir.ProjPayload || place.Proj[0].Field != mir.AltPresent || place.Proj[1].Kind != mir.ProjField {
		return 0
	}
	return place.Proj[1].Field + 1
}

// heldFor returns the loans of one value that a call lends, for one place that the call was
// lent: what the call lends is a part of that, whichever part, so all of it is borrowed.
func (ls *loans) heldFor(b int, s mir.Stmt) []loan {
	out := []loan{}
	T := ls.p.Types
	dest := s.Dest.Root
	l := loan{kind: kindOf(s.Mut), place: s.Base, holder: dest, span: s.Span, via: viaResult, lends: true, byUse: true}
	l.carrier, l.place, l.led = ls.calledFor(b, s)
	if l.led {
		// The body of a loop says which place that is: nothing there is more than a borrow.
		l.via, l.lends, l.carrier = viaBorrow, false, source.Span{}
		if ls.view(dest) {
			// The body gave the variable where it is another view, or something else for a part of one.
			l.adds, l.into = true, s.Dest
		} else if h := ls.number[dest]; ls.beside[h] >= 0 && s.Behind {
			// The borrow does not lead there: a view that it leads to by now borrows the place, to read it, and with it
			// what the views in the place borrow.
			l.kind = loanShared
			held := []loan{l}
			if !leads(l.place) && T.HoldsBorrow(ls.typeOf(l.place)) {
				more := l
				more.place = mir.Lent(l.place)
				held = append(held, more)
			}
			for _, one := range held {
				if ls.lendsViews(dest) {
					out = append(out, one) // see alsoLent
				}
				one.second = true
				out = append(out, one)
			}
			return out
		}
		if window := mir.WindowIn(ls.p, ls.f, s.Base, dest, s.Part); window >= 0 {
			// What the body gave the variable refers to the local that has the window, or the handle of a map.
			one := l
			one.kind, one.place, one.where, one.slot = loanShared, mir.LocalPlace(window), true, true
			out = append(out, one)
			l.place = elems(s.Base)
		}
		out = append(out, l)
		return out
	}
	if s.Mut && T.ReachesCell(ls.typeOf(s.Base)) {
		// The function had the place alone, so what it returns may lie behind a cell that
		// it did not go through, and whoever reads the place could go through the cell.
		l.byUse = false
	}
	if ls.lentAlone(b, s) {
		// The same for a result that is only read: a view is, and so is a place that may
		// lie in one of several sources of which another is lent for reading.
		l.kind, l.byUse = loanExcl, false
	}
	if ls.viewed(s.Base) {
		// The call was lent the variable that holds a view: the result may refer to
		// what the view borrows as well as to the view.
		out = append(out, loan{kind: loanShared, place: mir.Lent(s.Base), holder: dest, span: s.Span, via: viaResult, lends: true, carrier: l.carrier})
	}
	if view := mir.ViewIn(ls.p, ls.f, s.Base); view >= 0 && (mir.LeadsInto(ls.p, ls.f, dest) || !ls.isSlice(s.Base)) {
		// What the call lends may lie in the local that holds the view it was lent.
		out = append(out, loan{kind: loanShared, place: mir.LocalPlace(view), holder: dest, span: s.Span, via: viaResult, lends: true, carrier: l.carrier, where: true})
	}
	if window := mir.WindowIn(ls.p, ls.f, s.Base, dest, s.Part); window >= 0 {
		// The same for the local that has the window it was lent.
		// Who has the bits of the slice alone goes on when that local ends.
		out = append(out, loan{kind: loanShared, place: mir.LocalPlace(window), holder: dest, span: s.Span, via: viaResult, lends: true, carrier: l.carrier, where: true, slot: true})
		l.place = elems(s.Base)
	}
	out = append(out, l)
	if ls.lendsViews(dest) && mir.HasViews(ls.p, ls.f, s.Base) {
		// The views in what the call lends are some of those in what it was lent, and
		// a copy of one borrows what it does, and not the place where it was found.
		out = append(out, loan{kind: loanShared, place: mir.Lent(s.Base), holder: dest, span: s.Span, via: viaResult, lends: true, carrier: l.carrier, second: true})
	}
	return out
}

// copied returns the loan that a local gets with a copy of a borrow, or of a view: it leads where
// that does. What a view borrows is read and never written through, whatever is done with the
// view itself, so a copy leaves the view that it was made of free to change.
func (ls *loans) copied(o mir.Operand, holder int32, at source.Span) loan {
	l := loan{kind: loanExcl, place: mir.Lent(o.Place), holder: holder, span: pick(o, at), byUse: true}
	if ls.p.Types.Borrowed(o.Type) == types.Invalid {
		l.kind, l.byUse = loanShared, false
	}
	return l
}

// sameCall reports whether the function literal that a clash is about is an argument of the call for which a local holds what
// an earlier argument lends. It is not where it is an argument of a call that makes a later argument.
func (ls *loans) sameCall(holder int32, x clash) bool {
	s, is := ls.stmtAt(int(x.block), int(x.stmt))
	if !is || s.Dest.Global {
		return true
	}
	for _, block := range ls.f.Blocks {
		lent, waits := false, false
		for _, arg := range block.Term.Args {
			lent = lent || arg.Value.Reads() && !arg.Value.Place.Global && arg.Value.Place.Root == s.Dest.Root
		}
		for _, held := range block.Stmts {
			waits = waits || held.Kind == mir.StmtBorrow && !held.Base.Global && held.Base.Root == holder
		}
		if lent {
			return waits
		}
	}
	return true
}

// calledFor returns the call that yields what a StmtHeld is about, and the place that is
// borrowed for as long as its result is used: the one that the call was lent, or the
// elements of it where the call has the bits of a slice, or its result has nothing but the handle of a map
// that it reads. The last result says that the call is a loop,
// whose body gave a borrow that place.
func (ls *loans) calledFor(b int, held mir.Stmt) (source.Span, mir.Place, bool) {
	for _, block := range ls.f.Blocks {
		callee, ok := ls.yieldOf(block.Term, held)
		if !ok {
			callee, ok = ls.ledYield(block.Term, held)
		}
		if !ok {
			continue
		}
		if ls.isSlice(held.Base) && !callee.Whole || !held.Mut && ls.isMap(held.Base) && mir.TakesBits(ls.p, ls.f, held.Dest.Root, held.Part, ls.typeOf(held.Base)) {
			return block.Term.Span, elems(held.Base), callee.Arg < 0
		}
		return block.Term.Span, held.Base, callee.Arg < 0
	}
	return held.Span, held.Base, false
}

// yieldOf returns what a terminator says of the argument that a StmtHeld is about, and
// whether it is the call that fills the destination of the statement.
func (ls *loans) yieldOf(t mir.Term, held mir.Stmt) (mir.Yield, bool) {
	for i, d := range t.Dests {
		if relate(d, held.Dest) != same {
			continue
		}
		if held.Part > 0 {
			i = int(held.Part) - 1
		}
		for _, y := range ls.p.Yields(t) {
			if relate(y.Named(), held.Base) == same && (y.About(i) || held.Part == 0 && ls.severalIn(d) != types.Invalid) {
				return y, true
			}
		}
	}
	return mir.Yield{}, false
}

// at returns the loans a position of a block makes, as the analysis decided them: makes
// says what the statement asks for, and decide what the function does with it.
func (ls *loans) at(b int, j int) []loan {
	out := []loan{}
	for _, id := range ls.made[b][j] {
		out = append(out, ls.list[id])
	}
	return out
}

// through is one place a position of a block writes through.
type through struct {
	place mir.Place
	span  source.Span
}

// writes returns the places a position of a block writes through: it assigns a part
// of what the place leads to, changes it where it is, lends it for writing, or gives
// it to a function value or a deferred call that writes it when it runs. They are the
// statements mir.Written reads, one position at a time.
//
// A statement that only makes a borrow or a window for writing of a place is not among
// them: the holder it gives the borrow to carries the loans of the place it was made
// from, so a write through that holder, while it holds them, is found where it is
// made. A `range` loop over `&place` is: the loop is what writes.
func (ls *loans) writes(b int, j int) []through {
	out := []through{}
	f := ls.f
	called := func(arg mir.Arg) bool {
		return arg.Pass == mir.PassLend && arg.Value.Reads() && mir.Mutates(ls.p, f, arg.Value)
	}
	bits := func(p mir.Place) bool {
		return !p.Global && len(p.Proj) == 0 && f.Locals[p.Root].Dependent && !f.Locals[p.Root].Ref
	}
	s, ok := ls.stmtAt(b, j)
	if !ok {
		t := f.Blocks[b].Term
		for k, arg := range t.Args {
			if (arg.Pass == mir.PassInout && arg.Value.Reads()) || (called(arg) && !mir.OnlyRead(ls.p, t, k)) {
				out = append(out, through{place: arg.Value.Place, span: pick(arg.Value, t.Span)})
			}
		}
		for _, d := range t.Dests {
			if t.Kind != mir.TermFind && !ls.p.Types.HoldsBorrow(ls.typeOf(d)) {
				out = append(out, through{place: d, span: t.Span})
			}
		}
		if t.Kind == mir.TermFind && t.Mut && t.A.Reads() && !(len(t.Dests) == 1 && ls.whole(t.Dests[0]) >= 0) {
			out = append(out, through{place: t.A.Place, span: pick(t.A, t.Span)})
		}
		if t.Kind == mir.TermCallValue && t.A.Reads() && mir.Mutates(ls.p, f, t.A) {
			out = append(out, through{place: t.A.Place, span: pick(t.A, t.Span)})
		}
		if t.Kind == mir.TermReturn {
			// The caller may write through what it is lent for writing. Several values stand
			// together in the one result of a function that can fail, whose own storage is no
			// part of what they lead to.
			for _, r := range ls.lends() {
				if !ls.p.Types.LentToWrite(ls.f.Locals[r].Type) {
					continue
				}
				at := mir.LocalPlace(r)
				if ls.view(r) {
					at = mir.Lent(at)
				}
				out = append(out, through{place: at, span: t.Span})
			}
			for _, slot := range ls.slots() {
				if ls.p.Types.Writes(ls.f.Locals[slot].Type) {
					out = append(out, through{place: mir.LocalPlace(slot), span: t.Span})
				}
			}
			for _, ret := range ls.ledViews() {
				// So it may through what the body of a loop returns, which a variable holds on its way out.
				if ls.p.Types.LentToWrite(ls.f.Locals[ret].Type) {
					out = append(out, through{place: mir.LocalPlace(ret), span: t.Span})
				}
			}
		}
		return out
	}
	// carried says that the statement gives a holder what it makes: that holder has
	// the loans of the place from here on.
	carried := ls.definesHolder(s)
	switch s.Kind {
	case mir.StmtDelete:
		out = append(out, through{place: s.Base, span: s.Span})
	case mir.StmtClear:
		out = append(out, through{place: s.Base, span: s.Span}, through{place: mir.Filled(f, s.Base), span: s.Span})
	case mir.StmtSwap:
		out = append(out, through{place: s.Dest, span: s.Span}, through{place: s.Base, span: s.Span})
	case mir.StmtBorrow:
		if s.Mut && (s.Flag || !carried) {
			out = append(out, through{place: s.Base, span: s.Span})
		}
	case mir.StmtAssign:
		if !bits(s.Dest) && !(s.Binds() && len(s.Dest.Proj) == 0) && !ls.fills(s) {
			out = append(out, through{place: s.Dest, span: s.Span})
		}
		switch s.Rv {
		case mir.RvCopy:
			if s.A.Reads() {
				span := pick(s.A, s.Span)
				out = append(out, through{place: s.A.Place, span: span}, through{place: mir.Filled(f, s.A.Place), span: span})
			}
		case mir.RvReplace, mir.RvMapEntry, mir.RvMapTake, mir.RvPop:
			out = append(out, through{place: s.Base, span: s.Span})
		case mir.RvWindow, mir.RvMapKey, mir.RvMapValue:
			if s.Mut && !carried {
				out = append(out, through{place: s.Base, span: s.Span})
			}
		case mir.RvBuild:
			for _, o := range mir.LendsCalled(ls.p, f, s) {
				out = append(out, through{place: o.Place, span: pick(o, s.Span)})
			}
		case mir.RvInterface, mir.RvAs:
			if s.Mut && s.A.Reads() {
				out = append(out, through{place: s.A.Place, span: pick(s.A, s.Span)})
			}
		case mir.RvClosure, mir.RvDefer:
			for k, arg := range s.Passed() {
				if ls.p.Types.IsBorrow(arg.Value.Type) && !ls.writtenThrough(s.Func, k) {
					continue // the borrow in a slot is given another place, and what it leads to is read
				}
				if (arg.Pass == mir.PassInout && arg.Value.Reads()) || mir.LendsWindow(ls.p, s, k) || (called(arg) && !mir.OnlyReadHeld(ls.p, s, k)) {
					out = append(out, through{place: arg.Value.Place, span: pick(arg.Value, s.Span)})
				}
			}
		}
	}
	return out
}

// decide settles the kind of every loan that the program does not say the kind of
// (rulings of 2026-12-15, Places and borrows). A local borrow, and a variable that
// holds a window, borrow for writing when the function writes through them, and that
// is decided for each place they are given: the loan of a place is for writing when
// the function writes through a holder that holds the loan then, or that was made
// from a holder which held it when the one was made from the other. A write that may
// happen on some path counts. Every other such loan is for reading, whatever the
// function does through the same variable while it holds another place.
//
// What a holder was made from is more than what it holds. In a walk down a tree,
// `node := &cur or { ... }` and then `cur = &node.left`, the loan of the node ends
// where `cur` is given another place, because its place started at `cur`; `cur` was
// still made from `node`, and a write through `cur` later is a write into that node.
// So decide follows the holders once more, with a state in which no loan ends that way
// (advance), and each place a position writes through marks every loan its holder
// has there.
//
// It runs when what every holder may hold is known, and before anything compares a
// loan with an access. It only ever makes a loan for writing one for reading.
func (ls *loans) decide() {
	w := ls.words
	from := []heldAt{}
	for range ls.f.Blocks {
		from = append(from, heldAt{holders: []int32{}, sets: []uint64{}})
	}
	from[0] = ls.entry.clone()
	st := ls.nothing()
	place := ls.noPlace()
	for changed := true; changed; {
		changed = false
		for b, block := range ls.f.Blocks {
			if !ls.reached[b] {
				continue
			}
			st.load(from[b])
			for j := 0; j <= len(block.Stmts); j++ {
				ls.advance(&st, b, j, true)
			}
			for _, to := range succs(block.Term) {
				kept, more := st.joined(from[to], ls.asked[to], place)
				from[to] = kept
				changed = changed || more
			}
		}
	}
	for b, block := range ls.f.Blocks {
		if !ls.reached[b] {
			continue
		}
		st.load(from[b])
		for j := 0; j <= len(block.Stmts); j++ {
			for _, wr := range ls.writes(b, j) {
				h := ls.row(wr.place)
				if h < 0 {
					continue
				}
				for i := 0; i < w; i++ {
					word := st.word(h, i)
					for k := 0; word != 0; k++ {
						if word&1 != 0 {
							// The first write in the text is the one a message shows.
							id := i*64 + k
							returned := j == len(block.Stmts) && block.Term.Kind == mir.TermReturn
							within := ls.wrote[id].within || !returned
							if at := ls.wrote[id]; !at.found || wr.span.Start < at.span.Start {
								ls.wrote[id] = written{found: true, span: wr.span, through: wr.place.Root, returned: returned}
							}
							ls.wrote[id].within = within
						}
						word >>= 1
					}
				}
			}
			ls.advance(&st, b, j, true)
		}
	}
	for id, l := range ls.list {
		if l.byUse && l.kind == loanExcl && !ls.wrote[id].found {
			ls.list[id].kind = loanShared
		}
	}
}

// defines returns the holders a position of a block gives something to hold, or ends.
func (ls *loans) defines(b int, j int) []int32 {
	out := []int32{}
	s, ok := ls.stmtAt(b, j)
	if !ok {
		t := ls.f.Blocks[b].Term
		for _, d := range t.Dests {
			if ls.whole(d) >= 0 && (t.Kind == mir.TermFind || ls.p.Types.HoldsBorrow(ls.typeOf(d))) {
				out = append(out, d.Root)
			}
		}
		return out
	}
	if s.Kind == mir.StmtEnd {
		for _, local := range s.Locals {
			if ls.number[local] >= 0 {
				out = append(out, local)
			}
		}
		return out
	}
	if ls.definesHolder(s) && s.Rv != mir.RvDefer {
		// A `defer` statement adds to what its local holds: the calls it held back
		// before, in an earlier turn of a loop, are still to run.
		out = append(out, s.Dest.Root)
	}
	return out
}

// accesses returns what a position of a block does with places, in the order it does
// it.
func (ls *loans) accesses(b int, j int) []access {
	out := []access{}
	s, ok := ls.stmtAt(b, j)
	if !ok {
		return ls.termAccesses(b)
	}
	read := func(o mir.Operand) {
		switch o.Kind {
		case mir.OperandCopy:
			out = append(out, access{place: o.Place, how: accRead, span: pick(o, s.Span)})
		case mir.OperandMove:
			out = append(out, access{place: o.Place, how: accMove, span: pick(o, s.Span)})
		}
	}
	switch s.Kind {
	case mir.StmtHeld:
		// The call before it is what used the place.
		return out
	case mir.StmtPrint:
		for _, arg := range s.Args {
			read(arg)
		}
		return out
	case mir.StmtDelete:
		read(s.A)
		out = append(out, access{place: elems(s.Base), how: accWrite, span: s.Span})
		return out
	case mir.StmtClear:
		if ls.viewed(s.Base) {
			// The slice goes on to hold what its views borrowed: this uses it.
			out = append(out, access{place: mir.Lent(s.Base), how: accRead, span: s.Span})
		}
		into, low, high := mir.FilledFrom(ls.f, s.Base)
		out = append(out, access{place: elems(into), cut: cutBy(low, high), how: accWrite, span: s.Span})
		return out
	case mir.StmtSwap:
		if ls.viewed(s.Dest) || ls.viewed(s.Base) {
			// Each view goes on to borrow what the other did, which is a use of it.
			out = append(out, access{place: mir.Lent(s.Dest), how: accRead, span: s.Span})
			out = append(out, access{place: mir.Lent(s.Base), how: accRead, span: s.Span})
		}
		out = append(out, access{place: s.Dest, how: accWrite, span: s.Span})
		out = append(out, access{place: s.Base, how: accWrite, span: s.Span})
		return out
	case mir.StmtDrop:
		out = append(out, access{place: s.Base, how: accFree, span: s.Span})
		return out
	case mir.StmtEnd:
		for _, local := range s.Locals {
			if at := ls.f.Locals[local]; (!at.Dependent || at.Pinned) && !at.Ref {
				window := at.Dependent && mir.LentByBits(ls.p, at.Type)
				out = append(out, access{place: mir.LocalPlace(local), how: accFree, span: s.Span, window: window})
			}
		}
		return out
	}
	if borrowsFor(s) {
		// What the function is given for itself is read or moved; what it borrows is
		// lent to it, for as long as the value is used.
		for _, arg := range s.Passed() {
			if arg.Pass == mir.PassCopy || arg.Pass == mir.PassMove {
				read(arg.Value)
				if o := arg.Value; s.Rv == mir.RvDefer && arg.Pass == mir.PassCopy && o.Kind == mir.OperandCopy && ls.p.Types.IsCopy(o.Type) && !ls.p.Types.HoldsCell(o.Type) {
					// The deferred call gets the bytes, read where the statement
					// stands, before anything is lent to it.
					out[len(out)-1].value = true
				}
				continue
			}
			if o := arg.Value; s.Rv == mir.RvDefer && o.Kind == mir.OperandCopy && len(o.Place.Proj) == 0 && !o.Place.Global {
				if _, _, _, held := ls.literal(o.Place.Root); held {
					// A variable that holds a function literal, deferred as it is or
					// given to a deferred call among other values: the `defer`
					// statement takes the function value out of it, which is a use of
					// the variable, so what the literal borrows is borrowed up to here.
					read(o)
				}
			}
		}
		for _, l := range ls.lent(s) {
			a := access{place: l.place, how: accBorrow, span: l.span}
			if l.kind == loanExcl || l.mut {
				a.how = accBorrowMut
			}
			if l.within {
				a.place = elems(l.place)
			}
			a.quiet = l.kind == loanKeep
			a.captured = l.via == viaClosure
			a.loop = l.loop
			a.by = l.carrier
			if l.inside.End > l.inside.Start {
				a.by = l.inside
			}
			out = append(out, a)
		}
		if !ls.definesHolder(s) {
			out = append(out, access{place: s.Dest, how: accWrite, span: s.Span})
		}
		return out
	}
	if ls.definesHolder(s) {
		if ls.view(s.Dest.Root) && !ls.elsewhere(s.Dest.Root) && !ls.refers(s.Dest.Root) {
			// The storage of a view: its fields are read and written as those of any other
			// value, whatever they borrow.
			if s.Rv == mir.RvUse {
				read(s.A)
			}
			if s.Rv == mir.RvReplace || s.Rv == mir.RvPop {
				out = append(out, access{place: s.Base, how: accWrite, span: s.Span})
			}
			out = append(out, access{place: s.Dest, how: accWrite, span: s.Span})
		}
		// What the holder is given is borrowed: every loan is an access of its place.
		for _, l := range ls.at(b, j) {
			if l.kind == loanKeep && l.slot {
				continue // it asks that a borrow goes on to lead there, and nothing of what is there
			}
			how := accBorrow
			switch {
			case s.Kind == mir.StmtAssign && s.Rv == mir.RvMapEntry:
				// The map gets the entry when it has none: every entry may move.
				out = append(out, access{place: elems(s.Base), how: accWrite, span: l.span})
				continue
			case l.shown && l.kind == loanExcl:
				// An argument that a call sees as an interface value, or inside an optional,
				// is lent.
				how = accLendMut
			case l.shown:
				how = accLend
			case l.kind == loanExcl:
				how = accBorrowMut
			}
			// The hold of a slice for a call asks only for the slice that is there: a borrow of an
			// element goes on beside it, and what the call is lent is looked at where the call stands. A loop that
			// takes the index alone counts its turns by the length, which nobody who has a part of the slice can change.
			header := !ls.asOne && l.kind == loanHold && ls.isSlice(l.place) && (ls.f.Locals[s.Dest.Root].Lent || ls.counted[s.Dest.Root])
			out = append(out, access{place: l.place, cut: l.cut, how: how, span: l.span, length: header})
		}
		if s.Kind == mir.StmtAssign && s.Rv != mir.RvUse {
			// The operands that are not borrowed are read: the bounds of a window,
			// the key of an entry.
			operands := []mir.Operand{s.A, s.B}
			operands = append(operands, s.Args...)
			for _, o := range operands {
				if o.Reads() && !lendsToWrite(s) && (o.Kind == mir.OperandMove || ls.p.Types.IsCopy(o.Type) || ls.elsewhere(s.Dest.Root)) {
					read(o)
				}
			}
		}
		return out
	}
	inPlace := s.Rv == mir.RvGrow || s.Rv == mir.RvAppend
	switch {
	case s.Rv == mir.RvCopy:
		// The elements of the first slice are written: those of the slice behind it,
		// where it is a window that was made for the call.
		if s.A.Reads() {
			into, low, high := mir.FilledFrom(ls.f, s.A.Place)
			span := pick(s.A, s.Span)
			if ls.viewed(s.A.Place) {
				out = append(out, access{place: mir.Lent(s.A.Place), how: accRead, span: span})
			}
			out = append(out, access{place: elems(into), cut: cutBy(low, high), how: accWrite, span: span})
			if relate(into, s.A.Place) != same {
				// The window itself is used here too: what it borrows stays lent
				// while the second slice is computed, as in `copy(xs[1:], grow(&xs))`.
				out = append(out, access{place: elems(s.A.Place), how: accWrite, span: span})
			}
		}
	case inPlace && s.A.Reads() && relate(s.A.Place, s.Dest) == same:
		// The slice grows where it is: the write below is the use of it. One in a field of
		// a view goes on to hold what its views borrowed, which is a use of that.
		if ls.viewed(s.Dest) {
			out = append(out, access{place: mir.Lent(s.Dest), how: accRead, span: s.Span})
		}
	default:
		read(s.A)
		if !ls.asOne && (s.Rv == mir.RvLen || s.Rv == mir.RvCap) && s.A.Reads() && ls.isSlice(s.A.Place) {
			out[len(out)-1].length = true
		}
	}
	read(s.B)
	for _, arg := range s.Args {
		read(arg)
	}
	switch s.Rv {
	case mir.RvWindow:
		if !s.Flag {
			out = append(out, access{place: s.Base, how: accRead, span: s.Span})
		}
	case mir.RvMapEnd, mir.RvMapNext, mir.RvTag:
		out = append(out, access{place: s.Base, how: accRead, span: s.Span})
	case mir.RvAddr:
		// The place is named, and nothing is lent: but it is used, so a borrow that
		// it is reached through is alive here, and a place that another borrows to
		// write is not named behind its back.
		out = append(out, access{place: s.Base, how: accRead, span: s.Span})
	case mir.RvMapKey:
		out = append(out, access{place: part(s.Base, partKey), how: accRead, span: s.Span})
	case mir.RvMapValue, mir.RvMapLookup:
		out = append(out, access{place: part(s.Base, partValue), how: accRead, span: s.Span})
	case mir.RvMapTake:
		out = append(out, access{place: elems(s.Base), how: accWrite, span: s.Span})
	case mir.RvReplace, mir.RvPop:
		out = append(out, access{place: s.Base, how: accWrite, span: s.Span})
	}
	if ls.lentHeader(s.Dest) {
		// `p = p[1:]` on a slice parameter in the default mode: the header is the
		// function's own, and every window made from it refers to the slice of the
		// caller, which this does not touch.
		return out
	}
	out = append(out, access{place: s.Dest, how: accWrite, span: s.Span})
	return out
}

// lentHeader reports whether a place is the whole of a slice parameter in the default
// mode: a window of the caller's slice in a header that belongs to the function. The
// function may give it another window of the same slice. Nothing that was made from the
// parameter before is touched by that: it refers to the storage of the caller, which
// outlives the call and which nothing in the function can change.
func (ls *loans) lentHeader(place mir.Place) bool {
	if place.Global || len(place.Proj) != 0 {
		return false
	}
	local := ls.f.Locals[place.Root]
	return local.Kind == mir.LocalParam && local.Dependent && !local.Ref && ls.p.Types.Under(local.Type) == types.KindSlice
}

// termAccesses returns what the terminator of a block does with places.
func (ls *loans) termAccesses(b int) []access {
	out := []access{}
	t := ls.f.Blocks[b].Term
	read := func(o mir.Operand) {
		switch o.Kind {
		case mir.OperandCopy:
			out = append(out, access{place: o.Place, how: accRead, span: pick(o, t.Span)})
		case mir.OperandMove:
			out = append(out, access{place: o.Place, how: accMove, span: pick(o, t.Span)})
		}
	}
	switch t.Kind {
	case mir.TermCall, mir.TermCallMethod, mir.TermCallValue:
		captures := 0
		if t.Kind == mir.TermCall && int(t.Func) >= 0 && int(t.Func) < len(ls.p.Funcs) {
			captures = int(ls.p.Funcs[t.Func].Captures)
		}
		if t.Kind == mir.TermCallValue && t.A.Reads() {
			// A `mutating func` may change what it captured: the call needs it alone.
			// Any other function value is lent to the call to be read.
			how := accLend
			if mir.Mutates(ls.p, ls.f, t.A) {
				how = accLendMut
			}
			out = append(out, access{place: t.A.Place, how: how, span: pick(t.A, t.Span)})
		}
		for i, arg := range t.Args {
			o := arg.Value
			if !o.Reads() {
				continue
			}
			a := access{place: o.Place, how: accRead, span: pick(o, t.Span)}
			switch {
			case o.Kind == mir.OperandMove:
				a.how = accMove
			case arg.Pass == mir.PassCopy && ls.p.Types.IsCopy(o.Type) && !ls.p.Types.HoldsCell(o.Type):
				// The function gets the bytes, read before it is lent anything.
				a.value = true
			case arg.Pass == mir.PassLend && mir.Mutates(ls.p, ls.f, o) && !mir.OnlyRead(ls.p, t, i):
				// A function that is lent is called, and one that may change what it
				// captured needs it alone. One that is lent to a parameter which only
				// reads it is lent as any other value is.
				a.how = accLendMut
				a.called = true
			case arg.Pass == mir.PassLend || arg.Pass == mir.PassRef:
				a.how = accLend
			case arg.Pass == mir.PassInout:
				a.how = accLendMut
				if (ls.isSlice(o.Place) || i < captures && ls.isMap(o.Place)) && !ls.lentWhole(t, i) {
					// A slice that is lent for writing is a window for the function:
					// it writes elements, and cannot change the length. What a parameter
					// declared `inout var` is lent is the variable itself. So is one that a
					// function literal captured, and the mark on it says whether
					// the literal gives it another value or writes its elements alone.
					a.place = elems(o.Place)
				}
			}
			out = append(out, a)
		}
		for _, d := range t.Dests {
			if ls.p.Types.IsBorrow(ls.typeOf(d)) {
				continue // it is given a borrow to hold, as by a statement that defines it
			}
			out = append(out, access{place: d, how: accWrite, span: t.Span, late: true})
		}
	case mir.TermReturn:
		// What the function lends its caller is in use until it has returned, so what its
		// deferred calls do is held against it.
		for _, r := range ls.lends() {
			out = append(out, access{place: mir.LocalPlace(r), how: accRead, span: t.Span})
		}
		for _, slot := range ls.goingOn(b) {
			// The next turn, or the function around the loop, goes on with the borrow.
			out = append(out, access{place: mir.LocalPlace(slot), how: accRead, span: t.Span})
		}
		for _, r := range ls.handsOut(b) {
			// The function around the loop returns it.
			out = append(out, access{place: mir.LocalPlace(r), how: accRead, span: t.Span})
		}
	case mir.TermFind:
		read(t.X)
		for _, l := range ls.at(b, len(ls.f.Blocks[b].Stmts)) {
			how := accBorrow
			if l.kind == loanExcl {
				how = accBorrowMut
			}
			out = append(out, access{place: l.place, how: how, span: l.span})
		}
	case mir.TermCompare:
		read(t.X)
		read(t.Y)
		for _, d := range t.Dests {
			out = append(out, access{place: d, how: accWrite, span: t.Span, late: true})
		}
	case mir.TermAssert:
		if t.Panic == mir.PanicHeld && ls.f.Locals[t.X.Place.Root].Ref {
			// The check in a deferred literal that its holder has a value. It reads
			// whether there is one, which no borrow of the value can change, and
			// nothing of the value itself.
			return out
		}
		read(t.X)
		read(t.Y)
	default:
		read(t.A)
		read(t.X)
		read(t.Y)
	}
	return out
}

// lends returns the results of the function that hold a borrow: a place that it lends its
// caller.
func (ls *loans) lends() []int32 {
	out := []int32{}
	for _, r := range ls.f.Results {
		out = append(out, ls.lentAs(r)...)
	}
	return out
}

// lentAs returns the locals that hold what one result of the function borrows: the result itself, or
// the carriers of a function value.
func (ls *loans) lentAs(r int32) []int32 {
	out := []int32{}
	if ls.p.Types.HoldsBorrow(ls.f.Locals[r].Type) {
		out = append(out, r)
	}
	if ls.f.Locals[r].Carried {
		out = append(out, ls.carriersOf(r)...)
	}
	return out
}

// carriersOf returns the locals that hold what a function value borrows which another local
// owns: its carriers.
func (ls *loans) carriersOf(owner int32) []int32 {
	out := []int32{}
	for _, block := range ls.f.Blocks {
		for _, s := range block.Stmts {
			if s.Kind != mir.StmtAssign || s.Rv != mir.RvClosure || ls.whole(s.Dest) < 0 || int(s.Func) < 0 || int(s.Func) >= len(ls.p.Funcs) || !ls.p.Funcs[s.Func].Carrier {
				continue
			}
			if passed := s.Passed(); len(passed) > 0 && passed[0].Value.Reads() && !passed[0].Value.Place.Global && passed[0].Value.Place.Root == owner {
				out = append(out, s.Dest.Root)
			}
		}
	}
	return out
}

// typeOf returns the type of a place.
func (ls *loans) typeOf(p mir.Place) types.Type {
	return mir.PlaceType(ls.p, ls.f, p)
}

// together reports whether a position of a block uses its operands while it changes a
// place: a call has its arguments for as long as it runs, and a builtin that changes
// a map reads what it is given while it does. Every other statement has read its
// operands before it stores anything. `append` and `copy` are written for a source
// that is a part of the slice they change, as Go's are, so what they read is not in
// use while they write.
func (ls *loans) together(b int, j int) bool {
	s, ok := ls.stmtAt(b, j)
	if !ok {
		kind := ls.f.Blocks[b].Term.Kind
		return kind == mir.TermCall || kind == mir.TermCallMethod || kind == mir.TermCallValue
	}
	switch s.Kind {
	case mir.StmtDelete, mir.StmtSwap:
		return true
	case mir.StmtAssign:
		// The deferred calls run with everything they were lent. A function value, and
		// a call that is held back, reach everything they are given at once when they
		// run: what one of them borrows is in use beside the others.
		return s.Rv == mir.RvReplace || s.Rv == mir.RvMapTake || s.Rv == mir.RvRunDefers || s.Rv == mir.RvClosure || s.Rv == mir.RvDefer
	}
	return false
}

// keptUse is what a deferred call does, when it runs, with a variable it reaches where
// it is, and the holder of the `defer` statement that made the call.
type keptUse struct {
	acc    access
	holder int32
}

// heldBack returns the locals of the `defer` statements of the function, as the statements
// that run the deferred calls name them.
func (ls *loans) heldBack() []mir.Operand {
	out := []mir.Operand{}
	seen := make([]bool, len(ls.f.Locals))
	for _, block := range ls.f.Blocks {
		for _, s := range block.Stmts {
			if s.Kind != mir.StmtAssign || s.Rv != mir.RvRunDefers {
				continue
			}
			for _, arg := range s.Args {
				if arg.Reads() && !arg.Place.Global && !seen[arg.Place.Root] {
					seen[arg.Place.Root] = true
					out = append(out, arg)
				}
			}
		}
	}
	return out
}

// deferredPairs adds what the deferred calls that wait at a position do to what others of
// them were lent: calls names the `defer` statements, and st is what every holder holds
// there. With ended given, only the places that start at one of those locals count: the
// borrows that are given another place at this position.
func (ls *loans) deferredPairs(found []clash, st *held, calls []mir.Operand, ended []int32, b int, j int) []clash {
	held := make([]uint64, ls.words)
	for _, arg := range calls {
		if h := ls.whole(arg.Place); arg.Reads() && h >= 0 {
			for i := range held {
				held[i] |= st.word(h, i)
			}
		}
	}
	for _, k := range ls.kept(st, calls) {
		a := k.acc
		ends := len(ended) == 0
		for _, local := range ended {
			ends = ends || (!a.place.Global && a.place.Root == local)
		}
		if !ends {
			continue
		}
		for id, l := range ls.list {
			if held[id/64]&(uint64(1)<<(uint(id)%64)) == 0 || l.kind == loanKeep || !conflicts(a, l) {
				continue
			}
			if list := later(ls.f); l.led && list >= 0 && l.holder == list {
				continue // a call of an earlier turn has it: the function around the loop compares these
			}
			if a.from != 0 && (a.from == l.made || ls.oneToldCall(a.from, l.made)) {
				// One `defer` statement: its operands were compared there.
				continue
			}
			waits := ls.waiting(st, calls, k.holder, int32(id))
			if waits < 0 {
				continue
			}
			found = append(found, clash{kind: clashDeferred, acc: a, loan: int32(id), block: int32(b), stmt: int32(j), now: true, user: l.holder, runs: ls.holders[k.holder], waits: waits, kept: ls.keptBy(st, waits, int32(id))})
			break
		}
	}
	return found
}

// lentBehind adds what the deferred calls that run at a position do to a place that is lent on behind them:
// lent has those loans, and live the holders that are used again.
func (ls *loans) lentBehind(found []clash, st *held, calls []mir.Operand, lent []uint64, live []bool, b int, j int) []clash {
	said := map[[2]int]mir.Said{}
	if len(calls) > 0 {
		said = ls.p.SaidByBodies(ls.f)
	}
	for _, k := range ls.keptLong(st, calls) {
		for id, l := range ls.list {
			if lent[id/64]&(uint64(1)<<(uint(id)%64)) == 0 || l.kind == loanKeep || l.via == viaDefer || !conflicts(k.acc, l) || ls.agreed(said, k.acc.from, l.made) {
				continue
			}
			c := clash{kind: clashLoan, acc: k.acc, loan: int32(id), block: int32(b), stmt: int32(j), user: -1, atReturn: true}
			if ls.f.Loop {
				c.use, c.user = ls.handedAt(st, int32(id), b, j)
			} else {
				c.use, c.user, c.unwinds = ls.next(st, live, []int32{}, int32(id), b, j)
			}
			if at, is := ls.returnedIn(said, l); is {
				c.use = at
			}
			found = append(found, c)
			break
		}
	}
	return found
}

// returnedIn returns the `return` in the body of a loop that returns what a loan is of from the function around the loop,
// or in the body of a loop inside of that one.
func (ls *loans) returnedIn(said map[[2]int]mir.Said, l loan) (source.Span, bool) {
	x, is := said[[2]int{int(l.made-1) >> 16, int(l.made-1) & 0xffff}]
	if !is || l.made == 0 || x.Slot < 0 {
		return source.Span{}, false
	}
	bodies := []int32{x.Body}
	for i := 0; i < len(bodies); i++ {
		body := ls.p.Funcs[bodies[i]]
		for _, block := range body.Blocks {
			for _, s := range block.Stmts {
				if s.Kind != mir.StmtAssign || s.Dest.Global {
					continue
				}
				if body.Locals[s.Dest.Root].Out && s.Span.Start <= l.span.Start && l.span.End <= s.Span.End {
					return s.Span, true
				}
				if s.Rv == mir.RvClosure && s.Func >= 0 && ls.p.Funcs[s.Func].Loop {
					bodies = append(bodies, s.Func)
				}
			}
		}
	}
	return source.Span{}, false
}

// handsOut returns what the body of a loop returns for the function around it, where a turn ends in a block with that.
func (ls *loans) handsOut(b int) []int32 {
	out := []int32{}
	if !ls.f.Loop || !ls.f.Leaves(b) {
		return out
	}
	for _, local := range ls.holders {
		if ls.f.Locals[local].Out {
			out = append(out, local)
		}
	}
	return out
}

// handedAt returns where the body of a loop returns what has a loan at a position, for the function around it, and the
// result that has it.
func (ls *loans) handedAt(st *held, id int32, b int, j int) (source.Span, int32) {
	for at, block := range ls.f.Blocks {
		for i, s := range block.Stmts {
			for _, given := range ls.made[at][i] {
				to := ls.list[given].holder
				if h := ls.number[to]; ls.f.Locals[to].Out && h >= 0 && st.has(h, id) && ls.f.Reaches([2]int{at, i}, [2]int{b, j}) {
					return s.Span, to
				}
			}
		}
	}
	return source.Span{}, -1
}

// handedOn returns the loans of what the body of a loop returns for the function around it.
func (ls *loans) handedOn(st *held) []uint64 {
	lent := make([]uint64, ls.words)
	for h, local := range ls.holders {
		if !ls.f.Locals[local].Out {
			continue
		}
		for i := range lent {
			lent[i] |= st.word(int32(h), i)
		}
	}
	return lent
}

// kept returns what the deferred calls do, when they run, with the variables they
// reach where they are: calls names the `defer` statements, and st is what every holder
// holds there.
func (ls *loans) kept(st *held, calls []mir.Operand) []keptUse {
	out := []keptUse{}
	for _, arg := range calls {
		if !arg.Reads() {
			continue
		}
		h := ls.whole(arg.Place)
		if h < 0 {
			continue
		}
		for id, l := range ls.list {
			if l.kind != loanKeep || !st.has(h, int32(id)) {
				continue
			}
			a := access{place: l.place, how: accRead, span: l.span, from: l.made}
			if l.mut {
				a.how = accWrite
			}
			out = append(out, keptUse{acc: a, holder: h})
		}
	}
	return out
}

// keptLong is kept for the end of a turn of the body of a loop: with what the calls of earlier turns do that wait still.
// They reach a variable where it is, so no turn begins with that (see laterEntries), and it does not matter in which order
// the body has the two that meet.
func (ls *loans) keptLong(st *held, calls []mir.Operand) []keptUse {
	out := ls.kept(st, calls)
	for id := 0; ls.f.Loop && id < len(ls.list); id++ {
		l := ls.list[id]
		h := ls.number[l.holder]
		if l.kind != loanKeep || l.made == 0 || h < 0 || st.has(h, int32(id)) || !ls.f.KeepsWaiting(l.holder) {
			continue
		}
		a := access{place: l.place, how: accRead, span: l.span, from: l.made}
		if l.mut {
			a.how = accWrite
		}
		out = append(out, keptUse{acc: a, holder: h})
	}
	return out
}

// waiting returns the local of a `defer` statement whose calls hold a loan and may still
// be waiting to run when the calls of another `defer` statement run, the one whose
// holder is given; or -1 when the loan is over by then. The deferred calls run the last
// one first, and each is over before the next one begins: a loan is over when every
// other statement that holds it is deferred after this one on every way through the
// function, so that its calls have all run. A loan this statement holds itself is in
// use, and so is one of a statement that may be deferred before it, as one in a loop
// is in every turn but the last. A loan that no `defer` statement is found to hold is
// taken to be in use.
func (ls *loans) waiting(st *held, calls []mir.Operand, holder int32, id int32) int32 {
	own := ls.holders[holder]
	these := ls.deferredAt(own)
	held := false
	for _, arg := range calls {
		h := ls.whole(arg.Place)
		if h < 0 || !st.has(h, id) {
			continue
		}
		held = true
		// The loan ends where the borrow that its place starts at is given another place, so a
		// call that is held back after that does nothing to it. A view that the other call reaches
		// where it is has the loan now, whenever that borrow was given its place.
		starts := ls.holder(ls.list[id].place)
		if ls.keptBy(st, arg.Place.Root, id) >= 0 {
			starts = -1
		}
		others := ls.deferredAt(arg.Place.Root)
		if h == holder || len(these) == 0 || len(others) == 0 {
			return arg.Place.Root
		}
		for _, other := range others {
			for _, this := range these {
				if ls.leads(other, this, starts) {
					return arg.Place.Root
				}
			}
		}
	}
	if !held {
		return own
	}
	return -1
}

// deferredAt returns where the `defer` statements are that give a local its calls, as
// a block and a statement.
func (ls *loans) deferredAt(local int32) [][2]int {
	out := [][2]int{}
	for b, block := range ls.f.Blocks {
		for j, s := range block.Stmts {
			if s.Kind == mir.StmtAssign && s.Rv == mir.RvDefer && !s.Dest.Global && len(s.Dest.Proj) == 0 && s.Dest.Root == local {
				out = append(out, [2]int{b, j})
			}
		}
	}
	return out
}

// leads reports whether control may go from one statement to another: the second one
// is later in the same block, or in a block that a way out of the first one reaches,
// its own block too when a loop leads back to it. With a holder given, and not -1, only a
// way counts on which that holder is given nothing new.
func (ls *loans) leads(from [2]int, to [2]int, holder int32) bool {
	if from[0] == to[0] && to[1] > from[1] {
		return !ls.given(holder, from[0], from[1]+1, to[1])
	}
	if ls.given(holder, from[0], from[1]+1, len(ls.f.Blocks[from[0]].Stmts)+1) {
		return false
	}
	seen := make([]bool, len(ls.f.Blocks))
	work := succs(ls.f.Blocks[from[0]].Term)
	for next := 0; next < len(work); next++ {
		b := work[next]
		if int(b) < 0 || int(b) >= len(seen) || seen[b] {
			continue
		}
		seen[b] = true
		if int(b) == to[0] && !ls.given(holder, int(b), 0, to[1]) {
			return true
		}
		if !ls.given(holder, int(b), 0, len(ls.f.Blocks[b].Stmts)+1) {
			work = append(work, succs(ls.f.Blocks[b].Term)...)
		}
	}
	return false
}

// given reports whether a holder is given something at a position of a block from first on
// and before end. No holder, -1, is given nothing.
func (ls *loans) given(holder int32, b int, first int, end int) bool {
	for j := first; j < end && holder >= 0; j++ {
		for _, local := range ls.defines(b, j) {
			if local == ls.holders[holder] {
				return true
			}
		}
	}
	return false
}

// succs returns the blocks control can go to from a block.
func succs(t mir.Term) []int32 {
	out := []int32{}
	switch t.Kind {
	case mir.TermGoto:
		out = append(out, t.Then)
	case mir.TermBranch, mir.TermIs, mir.TermFind:
		out = append(out, t.Then, t.Else)
	case mir.TermSwitch:
		out = append(out, t.Targets...)
	case mir.TermCall, mir.TermCallMethod, mir.TermCallValue, mir.TermAssert, mir.TermCompare:
		out = append(out, t.Then)
	}
	switch t.Kind {
	case mir.TermCall, mir.TermCallMethod, mir.TermCallValue, mir.TermAssert, mir.TermCompare, mir.TermPanic:
		if t.Unwind != 0 {
			out = append(out, t.Unwind)
		}
	}
	return out
}

// step changes the state of the holders as a position of a block does.
func (ls *loans) step(st *held, b int, j int) {
	ls.advance(st, b, j, false)
}

// advance is step, and with lasting set it is step for the state decide keeps: what
// every holder holds or was made from. There the loans of the places that start at a
// holder do not end when the holder is given another place, so a holder still names
// every loan it was made through.
func (ls *loans) advance(st *held, b int, j int, lasting bool) {
	w := ls.words
	defs := ls.defines(b, j)
	gifts := ls.gifts(st, b, j)
	if len(defs) > 0 {
		// What every holder that is given something holds afterwards: the loans
		// made for it, and those of the holder each place was reached through.
		fresh := make([]uint64, len(defs)*w)
		second := make([]uint64, len(defs)*w)
		for k, local := range defs {
			for _, id := range ls.made[b][j] {
				l := ls.list[id]
				if l.holder != local || l.adds {
					continue
				}
				if lasting && ls.onlyLed(b, j, l) {
					fresh[k*w+int(id)/64] |= 1 << (uint(id) % 64)
				} else if l.second {
					ls.reach(st, second[k*w:(k+1)*w], id)
				} else {
					ls.reach(st, fresh[k*w:(k+1)*w], id)
				}
			}
		}
		for _, local := range defs {
			over := make([]uint64, w)
			if h := ls.number[local]; !lasting {
				over = ls.rooted[h]
			}
			ls.keepApart(st, ls.number[local], ls.made[b][j], false, over)
		}
		// The loans of the places that start at such a holder end.
		onward, further := ls.goOnAt(st, b, j), ls.carriedAt(st, b, j)
		for _, local := range defs {
			if !lasting {
				st.end(ls.rooted[ls.number[local]])
			}
		}
		for _, o := range onward {
			st.put(o.row, int(o.loan)/64, st.word(o.row, int(o.loan)/64)|1<<(uint(o.loan)%64))
		}
		for _, o := range further {
			st.put(o.row, int(o.to)/64, st.word(o.row, int(o.to)/64)|1<<(uint(o.to)%64))
		}
		for k, local := range defs {
			h := ls.number[local]
			dead := ls.rooted[h]
			for i := 0; i < w; i++ {
				word, beside := fresh[k*w+i], second[k*w+i]
				if !lasting {
					word &^= dead[i]
					beside &^= dead[i]
				}
				st.put(h, i, word)
				if ls.beside[h] >= 0 {
					st.put(ls.beside[h], i, beside)
				}
			}
		}
	}
	for _, g := range gifts {
		for i, word := range g.set {
			st.put(g.row, i, st.word(g.row, i)|word)
		}
	}
	if s, ok := ls.stmtAt(b, j); ok && s.Kind == mir.StmtHeld && s.Flag && ls.whole(s.Dest) >= 0 {
		// One more of the places that a call was lent, beside what the statement before
		// says of the same result.
		h := ls.number[s.Dest.Root]
		for _, id := range ls.made[b][j] {
			more, row := make([]uint64, w), h
			if ls.list[id].second && ls.beside[h] >= 0 {
				row = ls.beside[h]
			}
			ls.reach(st, more, id)
			for i, word := range more {
				st.put(row, i, st.word(row, i)|word)
			}
		}
		ls.keepApart(st, h, ls.made[b][j], true, make([]uint64, w))
	}
	if s, ok := ls.stmtAt(b, j); ok && s.Kind == mir.StmtAssign && s.Rv == mir.RvDefer && ls.whole(s.Dest) >= 0 {
		// The local of a `defer` statement holds what it held, and what this call
		// borrows, with the loans of the holders it was reached through.
		h := ls.number[s.Dest.Root]
		for _, id := range ls.made[b][j] {
			more := make([]uint64, w)
			ls.reach(st, more, id)
			for i, word := range more {
				st.put(h, i, st.word(h, i)|word)
			}
		}
		for _, arg := range s.Passed() {
			o := arg.Value
			if o.Kind != mir.OperandCopy || o.Place.Global || len(o.Place.Proj) != 0 || ls.number[o.Place.Root] < 0 {
				continue
			}
			// A literal held in a variable: the call holds what the literal borrows,
			// but for the variables that stay, which it reaches where they are.
			if _, lb, lj, ok := ls.literal(o.Place.Root); ok {
				held := ls.withoutViews(st, ls.number[o.Place.Root], ls.made[lb][lj])
				for i := 0; i < w; i++ {
					st.put(h, i, st.word(h, i)|held[i])
				}
				for _, own := range ls.made[lb][lj] {
					if ls.stays(ls.list[own].place) || ls.staysBorrowed(ls.list[own].place) {
						st.put(h, int(own)/64, st.word(h, int(own)/64)&^(1<<(uint(own)%64)))
					}
				}
			}
		}
	}
}

// seated reports whether a loan is of a local that holds a view.
func (ls *loans) seated(id int32) bool {
	return ls.seats[id/64]&(1<<(uint(id)%64)) != 0
}

// copiesOut reports whether a loan is of something that no longer lies in the value that
// its place starts at: an element of a slice, an entry of a map, what a pointer owns, the
// bits of a slice, which a window has of its own, or the two words of a view that is seen
// as another interface type. A window of an array leads to the array where it is.
func (ls *loans) copiesOut(l loan) bool {
	T := ls.p.Types
	if mir.LeavesView(ls.p, ls.f, l.place) {
		return true
	}
	if !mir.LeadsInto(ls.p, ls.f, l.place.Root) || ls.windowIn(l.place) {
		return false // a copy of a window leads where the window does
	}
	from, to := ls.typeOf(l.place), ls.f.Locals[l.holder].Type
	if (mir.LentByBits(ls.p, to) || T.HoldsBorrow(to)) && mir.TakesBits(ls.p, ls.f, l.holder, l.part, from) {
		return true
	}
	// Whoever has the bits of a view, or of a slice of views, has what these refer to.
	return !mir.LeadsInto(ls.p, ls.f, l.holder) && (l.bits && !T.HoldsBorrow(from) || T.IsDynamic(from) && T.IsDynamic(to))
}

// back takes the holders a position of a block gives something to hold out of a set,
// and adds those it uses: the liveness of the holders, one step backward.
func (ls *loans) back(live []bool, b int, j int) {
	for _, local := range ls.defines(b, j) {
		live[ls.number[local]] = false
	}
	for _, a := range ls.accesses(b, j) {
		if h := ls.used(a); h >= 0 {
			live[h] = true
		}
	}
}

// borrows follows the borrows of one function.
func borrows(p mir.Program, f mir.Func) loans {
	ls := loans{p: p, f: f, number: []int32{}, holders: []int32{}, list: []loan{}, made: [][][]int32{}, beside: []int32{}, each: [][]int32{}, owner: []int32{}, entry: heldAt{holders: []int32{}, sets: []uint64{}}, seats: []uint64{}, rooted: [][]uint64{}, in: []heldAt{}, reached: []bool{}, asked: [][]bool{}, live: [][]bool{}, wrote: []written{}, parted: []int32{}, onward: []onward{}, counted: []bool{}, bounds: bounds{copies: []copyAt{}, changes: [][][]int32{}, before: [][]int32{}, cuts: [][]cut{}}}
	ls.written = mir.Written(p, f)
	for i, local := range f.Locals {
		if (local.Dependent || local.Ref) && local.Kind != mir.LocalParam || p.Types.HoldsBorrow(local.Type) || int32(i) == later(f) {
			ls.number = append(ls.number, int32(len(ls.holders)))
			ls.holders = append(ls.holders, int32(i))
		} else {
			ls.number = append(ls.number, -1)
		}
	}
	ls.rows()
	ls.entries()
	ls.ledEntries()
	ls.laterEntries()
	for b, block := range f.Blocks {
		made := [][]int32{}
		for j := 0; j <= len(block.Stmts); j++ {
			ids := []int32{}
			for _, l := range ls.makes(b, j) {
				ids = append(ids, int32(len(ls.list)))
				l.made = int32(b)<<16 + int32(j) + 1
				ls.list = append(ls.list, l)
			}
			made = append(made, ids)
		}
		ls.made = append(ls.made, made)
	}
	ls.carries = ls.carry()
	ls.words = (len(ls.list) + 63) / 64
	w := ls.words
	ls.seats = append(ls.seats, make([]uint64, w)...)
	for range ls.holders {
		ls.rooted = append(ls.rooted, make([]uint64, w))
	}
	for h, local := range ls.holders {
		set, some := make([]uint64, w), false
		for id, l := range ls.list {
			if l.made > 0 {
				break // the loans that hold where the function starts come first
			}
			if l.holder == local && !l.second {
				set[id/64] |= 1 << (uint(id) % 64)
				some = true
			}
		}
		if some {
			ls.entry.holders = append(ls.entry.holders, int32(h))
			ls.entry.sets = append(ls.entry.sets, set...)
		}
	}
	for h, local := range ls.holders {
		set, some := make([]uint64, w), false
		for id, l := range ls.list {
			if l.made > 0 {
				break
			}
			if l.holder == local && l.second {
				set[id/64] |= 1 << (uint(id) % 64)
				some = true
			}
		}
		if some {
			ls.entry.holders = append(ls.entry.holders, ls.beside[h])
			ls.entry.sets = append(ls.entry.sets, set...)
		}
	}
	for id, l := range ls.list {
		if l.part > 0 {
			ls.parted = append(ls.parted, int32(id))
		}
		if l.kind == loanHold && len(ls.counted) == 0 {
			ls.counted = mir.Counted(f)
		}
		if l.where && (l.slot || mir.ViewIn(p, f, l.place) >= 0) {
			ls.seats[id/64] |= 1 << (uint(id) % 64)
		}
		if h := ls.holder(l.place); h >= 0 && !l.entry && !ls.inside(l) {
			ls.rooted[h][id/64] |= 1 << (uint(id) % 64)
		}
	}
	ls.onward = ls.boundAgain()
	for range f.Blocks {
		ls.in = append(ls.in, heldAt{holders: []int32{}, sets: []uint64{}})
		ls.reached = append(ls.reached, false)
		ls.asked = append(ls.asked, make([]bool, len(ls.owner)))
		ls.live = append(ls.live, make([]bool, len(ls.holders)))
	}
	for range ls.list {
		ls.wrote = append(ls.wrote, written{})
	}
	if len(ls.holders) == 0 || len(ls.list) == 0 {
		return ls
	}
	ls.asks()
	// Forward: what every holder may hold.
	ls.reached[0] = true
	ls.in[0] = ls.entry.clone()
	st := ls.nothing()
	place := ls.noPlace()
	for changed := true; changed; {
		changed = false
		for b, block := range f.Blocks {
			if !ls.reached[b] {
				continue
			}
			st.load(ls.in[b])
			for j := 0; j <= len(block.Stmts); j++ {
				ls.step(&st, b, j)
			}
			for _, to := range succs(block.Term) {
				if !ls.reached[to] {
					ls.reached[to] = true
					changed = true
				}
				kept, more := st.joined(ls.in[to], ls.asked[to], place)
				ls.in[to] = kept
				changed = changed || more
			}
		}
	}
	ls.decide()
	// Backward: which holders are used again.
	for changed := true; changed; {
		changed = false
		for b := len(f.Blocks) - 1; b >= 0; b-- {
			live := ls.after(b)
			for j := len(f.Blocks[b].Stmts); j >= 0; j-- {
				ls.back(live, b, j)
			}
			for h := range live {
				if live[h] && !ls.live[b][h] {
					ls.live[b][h] = true
					changed = true
				}
			}
		}
	}
	return ls
}

// after returns the holders that are used again where a block ends.
func (ls *loans) after(b int) []bool {
	live := make([]bool, len(ls.holders))
	for _, to := range succs(ls.f.Blocks[b].Term) {
		for h := range live {
			live[h] = live[h] || ls.live[to][h]
		}
	}
	return live
}

// The kinds of clash.
const (
	clashLoan     = iota // an access that breaks a loan
	clashPair            // two operands of one statement that reach the same value
	clashNamed           // a package variable lent for writing to a function that names it
	clashDeferred        // what a deferred call does when it runs breaks a loan of another deferred call
	clashForeign         // a borrow that leaves the function, and that its signature does not name
	clashRanged          // a borrow that the body of a loop gives another place, and that the function literal looped over uses
)

// clash is one thing the analysis of borrows found wrong.
type clash struct {
	kind  int
	acc   access
	other access    // clashPair: the second operand
	named lentNamed // clashNamed
	loan  int32
	block int32
	stmt  int32
	// now is set when the loan is in use by the statement itself, and not after it.
	now bool
	// beside is set for two operands of one call that stand in other, where the first is held
	// by a statement of its own.
	beside bool
	// use is where a holder of the loan is used later, and user that holder.
	use  source.Span
	user int32
	// again is set when a borrow is made to refer to another place while a function
	// literal that was written before still uses what it referred to.
	again bool
	// turned is set where the body of a loop over a function gives a borrow another place, and a function literal which has
	// the borrow is used while the loop runs. behind says what the body does with the literal then, if it does anything.
	turned bool
	behind mir.Behind
	// led is set for a view that a deferred call reaches where it is, and that the body of a loop gives something else to
	// borrow. The place of other is what the body changes of that. before is set where that is what another view borrowed
	// when the loop began: the number of its loan, from 1.
	led    bool
	before int32
	// unwinds is set when the use is that of the deferred calls on the way out of a
	// panic, and no other way leads to a use: use is then what may panic.
	unwinds bool
	// runs and waits are set for a clashDeferred: the locals of the `defer` statement
	// whose call does what the clash is about, and of the one whose call holds the
	// loan and may still be waiting to run.
	runs  int32
	waits int32
	// kept is set for a clashDeferred: where the loan is one of a view that the call which
	// waits reaches where it is, what that call has of the view, and -1 otherwise.
	kept int32
	// atReturn is set for a clashLoan whose access is what a deferred call does when
	// the function returns, while a borrow is still in use after that.
	atReturn bool
	// putOff is set for a clashForeign about what the body of a loop lends a call that it puts off.
	putOff bool
	// For a clashForeign user is the parameter that the clause names, or the local through
	// which a view is given what it does not borrow. returned is set for what the function
	// returns, given is the place that is given a value otherwise, and self is set where a
	// view would borrow storage of its own. mixed is set with returned where the result may
	// also borrow what the clause names, and held is the loan of the view that is given the
	// value through a borrow of it, or -1.
	// nth is the result, from 0, where each has a clause of its own, and -1 otherwise.
	returned bool
	nth      int32
	self     bool
	mixed    bool
	given    mir.Place
	held     int32
}

// pairs reports whether a position of a block names two places that must not overlap,
// and whether two elements of one slice are allowed: `swap` does nothing to an element
// that is exchanged with itself.
func (ls *loans) pairs(b int, j int) (bool, bool) {
	s, ok := ls.stmtAt(b, j)
	if !ok {
		kind := ls.f.Blocks[b].Term.Kind
		return kind == mir.TermCall || kind == mir.TermCallMethod || kind == mir.TermCallValue, false
	}
	switch {
	case s.Kind == mir.StmtSwap:
		return true, true
	case s.Kind == mir.StmtAssign && s.Rv == mir.RvReplace:
		return true, false
	case borrowsFor(s):
		// The function reaches all of them at once when it runs.
		return true, false
	}
	return false, false
}

// twoElements reports whether two places are written alike and go through an index:
// the same root and the same steps, with nothing but the indices to tell them apart.
// Two elements of one slice or array, the same part of two elements, and elements of
// two rows of a grid are such pairs: each is one place or two that do not overlap.
func twoElements(a mir.Place, b mir.Place) bool {
	if a.Global != b.Global || a.Root != b.Root || len(a.Proj) != len(b.Proj) {
		return false
	}
	indexed := false
	for i := range a.Proj {
		x, y := a.Proj[i], b.Proj[i]
		if x.Kind != y.Kind || (x.Kind != mir.ProjIndex && x != y) {
			return false
		}
		indexed = indexed || x.Kind == mir.ProjIndex
	}
	return indexed
}

// check compares every access of the function with the loans that matter where it is
// made, and returns what it finds.
func (ls *loans) check(names naming) []clash {
	found := []clash{}
	if len(ls.holders) == 0 || len(ls.list) == 0 {
		// No borrow is kept: only the operands of one statement can overlap.
		empty := ls.nothing()
		for b := range ls.f.Blocks {
			for j := 0; j <= len(ls.f.Blocks[b].Stmts); j++ {
				found = ls.pairwise(found, b, j, ls.accesses(b, j))
				for _, x := range ls.deferredAndNamed(names, b, j, &empty) {
					found = append(found, clash{kind: clashNamed, acc: x.acc, named: x, loan: -1, block: int32(b), stmt: int32(j), user: -1})
				}
			}
			for _, x := range ls.lentAndNamed(names, b, &empty) {
				found = append(found, clash{kind: clashNamed, acc: x.acc, named: x, loan: -1, block: int32(b), stmt: int32(len(ls.f.Blocks[b].Stmts)), user: -1})
			}
		}
		return found
	}
	calls := ls.heldBack()
	w := ls.words
	st := ls.nothing()
	meetings, met := []meeting{}, [][][]uint64{}
	if len(calls) > 0 && !ls.f.Loop {
		meetings = ls.meetings()
	}
	if len(meetings) > 0 {
		met = ls.met(meetings)
	}
	for b, block := range ls.f.Blocks {
		if !ls.reached[b] {
			continue
		}
		n := len(block.Stmts)
		// The holders that are used again after each position.
		later := make([][]bool, n+1)
		live := ls.after(b)
		for j := n; j >= 0; j-- {
			keep := make([]bool, len(live))
			copy(keep, live)
			later[j] = keep
			ls.back(live, b, j)
		}
		st.load(ls.in[b])
		for j := 0; j <= n; j++ {
			full := ls.withKept(&st)
			accs := ls.accesses(b, j)
			defs := ls.defines(b, j)
			across := make([]uint64, w)
			for _, row := range full.some {
				h := ls.owner[row]
				given := false
				for _, d := range defs {
					given = given || d == ls.holders[h]
				}
				if later[j][h] && !given {
					for i := 0; i < w; i++ {
						across[i] |= full.word(row, i)
					}
				}
			}
			during := make([]uint64, w)
			if ls.together(b, j) {
				for _, a := range accs {
					if h := ls.used(a); h >= 0 && !a.late {
						ls.both(&full, during, h)
					}
				}
			}
			// A value that is moved into a place reached through a borrow: the store
			// follows the move, so the borrow is in use when the value leaves. The
			// owner of the place moved into the place itself would be a value that
			// holds itself, which nothing ever frees.
			into := make([]uint64, w)
			if s, ok := ls.stmtAt(b, j); ok && s.Kind == mir.StmtAssign && !borrowsFor(s) && !ls.definesHolder(s) {
				if h := ls.row(s.Dest); h >= 0 {
					for i := 0; i < w; i++ {
						into[i] = full.word(h, i)
					}
				}
			}
			if s, ok := ls.stmtAt(b, j); ok && s.Kind == mir.StmtAssign && s.Rv == mir.RvRunDefers && ls.f.Loop {
				// Nothing runs where a turn ends: the function around the loop compares the calls. What two calls of
				// one turn do through one borrow is seen here, where both of them still name it.
				found = ls.outlived(found, &full, s, b, j)
				found = ls.deferredPairs(found, &full, s.Args, []int32{}, b, j)
				// So is what a call does to a place that this turn returns, named by the same borrow.
				found = ls.lentBehind(found, &full, s.Args, ls.handedOn(&full), later[j], b, j)
			} else if ok && s.Kind == mir.StmtAssign && s.Rv == mir.RvRunDefers {
				// What each deferred call does with a variable it reaches where it
				// is, against what the other deferred calls were lent.
				found = ls.deferredPairs(found, &full, s.Args, []int32{}, b, j)
				// And against the borrows that are still in use once the calls have
				// run: what a function with a `from` clause returns stays lent with
				// what it borrows from up to the return.
				found = ls.lentBehind(found, &full, s.Args, across, later[j], b, j)
				if len(meetings) > 0 {
					found = ls.changedBehind(found, meetings, ls.metAt(meetings, met, b, j), &full, later[j], b, j)
				}
			} else if ok && s.Kind == mir.StmtAssign && s.Rv == mir.RvDefer && ls.f.Loop {
				found = ls.framed(found, s, b, j)
			} else if len(defs) > 0 && !ls.f.Loop {
				// The loans of the places that start at a borrow end where the borrow is
				// given another place. The deferred calls that wait go on with the old
				// one, so what they do to each other there is compared now: when they
				// run, nothing says any more that they share it.
				found = ls.deferredPairs(found, &full, calls, defs, b, j)
			}
			for _, a := range accs {
				if a.quiet {
					continue
				}
				for id, l := range ls.list {
					bit := uint64(1) << (uint(id) % 64)
					held := across[id/64]&bit != 0
					used := !a.late && (during[id/64]&bit != 0 || (a.how == accMove && into[id/64]&bit != 0))
					if (!held && !used) || !conflicts(a, l) || ls.outOfReach(a, l) || ls.clearOfLoan(a, int32(id), b, j) || ls.ledThere(&full, later[j], defs, accs, a, int32(id), b, j) || ls.lentAhead(&full, later[j], a, int32(id), b, j) {
						continue
					}
					if a.value && l.kind == loanExcl && ls.temporary(l.holder) && (ls.passes(b, j, l.holder) || ls.passesInside(b, j, l.holder)) {
						// A value of its own beside a window, an interface value or a
						// function literal that was made for the same call, to be
						// written through: the value was read first, as in pairwise. A
						// borrow that the program named keeps its value to itself.
						continue
					}
					if first, second, ok := ls.twoArguments(b, j, a, l); ok {
						// Two arguments of one call: the loan is the other argument.
						found = append(found, clash{kind: clashPair, acc: first, other: second, loan: -1, block: int32(b), stmt: int32(n), user: -1})
						break
					}
					c := clash{kind: clashLoan, acc: a, loan: int32(id), block: int32(b), stmt: int32(j), now: !held, user: -1}
					if held {
						c.use, c.user, c.unwinds = ls.next(&full, later[j], defs, int32(id), b, j)
					} else {
						c.use, c.user = ls.here(&full, accs, int32(id))
					}
					found = append(found, c)
					break
				}
			}
			found = ls.pairwise(found, b, j, accs)
			found = ls.foreign(found, &full, b, j)
			if s, ok := ls.stmtAt(b, j); ok {
				// A variable that holds a window or a function value, and that a
				// function value or a deferred call reaches where it is: a new value
				// for it, or the end of its storage, changes what that one reaches,
				// and no loan of the new value was ever given to it.
				given, slots := defs, false
				if s.Kind == mir.StmtAssign && !s.Dest.Global && len(s.Dest.Proj) == 0 && ls.f.Locals[s.Dest.Root].Kind == mir.LocalParam && ls.f.Locals[s.Dest.Root].Dependent {
					// A slice parameter that is given another window. The caller has every
					// slice that it may be given until the function has returned, and a
					// function literal sees the parameter as it is when it runs. What
					// refers to the slice that was there would see another one.
					given, slots = []int32{s.Dest.Root}, true
				}
				for _, d := range given {
					for id, l := range ls.list {
						bit := uint64(1) << (uint(id) % 64)
						if !l.where || slots && !l.slot || l.place.Global || l.place.Root != d || len(l.place.Proj) != 0 && !l.slot || across[id/64]&bit == 0 || ls.goesOnAt(int32(id), b, j) {
							continue
						}
						a := access{place: mir.LocalPlace(d), how: accWrite, span: s.Span}
						if s.Kind == mir.StmtEnd {
							a.how = accFree
						}
						c := clash{kind: clashLoan, acc: a, loan: int32(id), block: int32(b), stmt: int32(j), user: -1}
						c.use, c.user, c.unwinds = ls.next(&full, later[j], defs, int32(id), b, j)
						found = append(found, c)
						break
					}
				}
			}
			if s, ok := ls.stmtAt(b, j); ok && s.Kind != mir.StmtEnd {
				// A borrow that is made to refer to another place while a function
				// literal still uses it (ruling of 2026-12-13). The literal borrows
				// what the borrow referred to where the literal is written, and would
				// go on with that place, where Go's literal sees the variable. The
				// loans of what was reached through the borrow are those that start
				// at it: they end where it is given a place, and where its block ends.
				for _, d := range defs {
					if (!ls.elsewhere(d) && !ls.windowVar(mir.LocalPlace(d))) || ls.f.Locals[d].Kind == mir.LocalTemp {
						continue
					}
					if !ls.f.Locals[d].Ref && ls.declares(d, b, j) {
						// The declaration of a window variable, reached again by a
						// loop: the variable ends with every turn, which the end of
						// its block reports.
						continue
					}
					for id, l := range ls.list {
						bit := uint64(1) << (uint(id) % 64)
						if (l.via != viaClosure && !l.literal && !l.reach) || l.place.Global || l.place.Root != d || across[id/64]&bit == 0 || ls.goesOnAt(int32(id), b, j) {
							continue
						}
						if !ls.f.Locals[d].Ref && !l.reach {
							// A window variable that a function value captured: what
							// it is given has its own words.
							continue
						}
						if ls.f.Locals[d].Ref && l.via == viaDefer && !l.mut && (l.kind == loanKeep || l.kind == loanShared) && mir.DeclaresBorrow(ls.f, d, s) {
							// A loop declares the borrow, so the one of this turn is another variable. The
							// deferred call has the place that the one of its own turn leads to, and carries the
							// loans that keep it (ruling of 2026-12-30).
							continue
						}
						if ls.f.Locals[d].Ref && l.reach && !l.literal && l.carrier.End == l.carrier.Start && !ls.declares(d, b, j) {
							// A deferred call that was given the borrow with `&` has
							// the place the borrow referred to there, as Go's call has
							// the pointer: the borrow may go on to another place, and
							// the loans that the call carries keep the first one. Only
							// a loop that makes the borrow anew is a mistake.
							continue
						}
						c := clash{kind: clashLoan, acc: access{place: mir.LocalPlace(d), how: accWrite, span: s.Span}, loan: int32(id), block: int32(b), stmt: int32(j), user: -1, again: true}
						c.use, c.user, c.unwinds = ls.next(&full, later[j], defs, int32(id), b, j)
						// One mistake, one message: the new place may also be one that
						// the literal holds, which is the same borrow against the same
						// literal.
						kept := []clash{}
						for _, other := range found {
							if other.kind != clashLoan || other.user != c.user || other.acc.span.Start < s.Span.Start || other.acc.span.End > s.Span.End {
								kept = append(kept, other)
							}
						}
						kept = append(kept, c)
						found = kept
						break
					}
				}
			}
			found = ls.lentBefore(found, &full, later[j], b, j)
			found = ls.ledWhileKept(found, &full, later[j], b, j)
			found = ls.ledWhileCaptured(found, &full, later[j], b, j)
			if j == n {
				for _, x := range ls.lentAndNamed(names, b, &full) {
					found = append(found, clash{kind: clashNamed, acc: x.acc, named: x, loan: -1, block: int32(b), stmt: int32(j), user: -1})
				}
			}
			for _, x := range ls.deferredAndNamed(names, b, j, &full) {
				found = append(found, clash{kind: clashNamed, acc: x.acc, named: x, loan: -1, block: int32(b), stmt: int32(j), user: -1})
			}
			ls.step(&st, b, j)
		}
	}
	return found
}

// passes reports whether a position of a block gives the whole of a local to a call as an
// argument: a `defer` statement, or the call that ends the block.
func (ls *loans) passes(b int, j int, local int32) bool {
	if s, ok := ls.stmtAt(b, j); ok {
		if s.Kind != mir.StmtAssign || s.Rv != mir.RvDefer {
			return false
		}
		for _, o := range s.Args {
			if o.Kind == mir.OperandCopy && !o.Place.Global && len(o.Place.Proj) == 0 && o.Place.Root == local {
				return true
			}
		}
		return false
	}
	t := ls.f.Blocks[b].Term
	if t.Kind != mir.TermCall && t.Kind != mir.TermCallMethod && t.Kind != mir.TermCallValue {
		return false
	}
	for _, arg := range t.Args {
		if o := arg.Value; o.Kind == mir.OperandCopy && !o.Place.Global && len(o.Place.Proj) == 0 && o.Place.Root == local {
			return true
		}
	}
	return false
}

// passesInside reports whether the call at a position of a block is given a local inside
// an optional that was made for it, as a function literal is given for a parameter whose
// type is an optional of a function.
func (ls *loans) passesInside(b int, j int, local int32) bool {
	for i, block := range ls.f.Blocks {
		for k, s := range block.Stmts {
			if s.Kind != mir.StmtAssign || s.Rv != mir.RvBuild || len(s.Args) != 1 || !ls.definesHolder(s) || !ls.temporary(s.Dest.Root) {
				continue
			}
			o := s.Args[0]
			if o.Kind != mir.OperandCopy || o.Place.Global || len(o.Place.Proj) != 0 || o.Place.Root != local {
				continue
			}
			if (i != b || k < j) && ls.passes(b, j, s.Dest.Root) {
				return true
			}
		}
	}
	return false
}

// temporary reports whether a local is one that cb made, to hold an operand: the
// program has no name for it.
func (ls *loans) temporary(local int32) bool {
	return local >= 0 && int(local) < len(ls.f.Locals) && ls.f.Locals[local].Name == ""
}

// twoArguments reports whether an access that conflicts with a loan is one argument of
// a call against another: the loan is that of an argument which the call sees as an
// interface value, or inside an optional, and the access is made by the call that ends
// the block, or by the statement that makes another such argument for it. It returns the
// two as the call is lent them, in the order they are written.
func (ls *loans) twoArguments(b int, j int, a access, l loan) (access, access, bool) {
	if !l.shown || !ls.passes(b, len(ls.f.Blocks[b].Stmts), l.holder) {
		return access{}, access{}, false
	}
	if s, ok := ls.stmtAt(b, j); ok {
		// The statement makes an argument of the same call.
		if s.Kind != mir.StmtAssign || (s.Rv != mir.RvInterface && s.Rv != mir.RvAs && s.Rv != mir.RvBuild) || ls.whole(s.Dest) < 0 || !ls.passes(b, len(ls.f.Blocks[b].Stmts), s.Dest.Root) {
			return access{}, access{}, false
		}
	}
	first := access{place: l.place, cut: l.cut, how: accLend, span: l.span, called: l.called}
	if l.kind == loanExcl {
		first.how = accLendMut
	}
	second := a
	if s, ok := ls.stmtAt(b, j); ok && len(mir.LendsCalled(ls.p, ls.f, s)) > 0 {
		second.called = true
	}
	switch a.how {
	case accBorrow:
		second.how = accLend
	case accBorrowMut:
		second.how = accLendMut
	}
	if second.span.Start < first.span.Start {
		first, second = second, first
	}
	return first, second, true
}

// pairwise adds the operands of one position that reach the same value where one of
// them needs it alone.
func (ls *loans) pairwise(found []clash, b int, j int, accs []access) []clash {
	must, elements := ls.pairs(b, j)
	if !must {
		return found
	}
	for x := 0; x < len(accs); x++ {
		for y := x + 1; y < len(accs); y++ {
			p, q := accs[x], accs[y]
			if p.late || q.late || (!p.how.changes() && !q.how.changes()) || relate(p.place, q.place) == apart || ls.clearOfOther(p, q, b, j) {
				continue
			}
			if elements && twoElements(p.place, q.place) {
				continue
			}
			if (p.value && q.how.lends()) || (q.value && p.how.lends()) {
				// A value of its own beside what the call is lent for writing: the
				// value was read first, and the function reaches the place one way.
				continue
			}
			found = append(found, clash{kind: clashPair, acc: p, other: q, loan: -1, block: int32(b), stmt: int32(j), user: -1})
			return found
		}
	}
	return found
}

// here returns the operand of the statement itself that carries a loan.
func (ls *loans) here(st *held, accs []access, id int32) (source.Span, int32) {
	for _, a := range accs {
		if h := ls.used(a); h >= 0 && !a.late && ls.holds(st, h, id) {
			return a.span, a.place.Root
		}
	}
	return source.Span{}, -1
}

// next finds where a loan is used after a position: the first statement on a way from
// there that uses a holder which holds the loan.
func (ls *loans) next(st *held, later []bool, defs []int32, id int32, b int, j int) (source.Span, int32, bool) {
	holds := make([]bool, len(ls.holders))
	for _, row := range st.some {
		h := ls.owner[row]
		given := false
		for _, d := range defs {
			given = given || d == ls.holders[h]
		}
		holds[h] = holds[h] || later[h] && !given && st.has(row, id)
	}
	// The use a reader looks for is on a way the program wrote: the way out of a call
	// that panics is followed only when no other way leads to a use.
	if span, user, _ := ls.follow(holds, b, j, false); user >= 0 {
		return span, user, false
	}
	return ls.follow(holds, b, j, true)
}

// follow looks for the first use of one of the holders after statement j of block b,
// with or without the ways that a panic takes. The deferred calls that run on such a
// way are written nowhere in the program: their use is given as the call or the
// `panic` that the way starts at, and the last result says so.
func (ls *loans) follow(held []bool, b int, j int, unwinding bool) (source.Span, int32, bool) {
	holds := make([]bool, len(held))
	copy(holds, held)
	seen := make([]bool, len(ls.f.Blocks))
	// via has, for a block on the way out of a panic, what may panic.
	via := make([]source.Span, len(ls.f.Blocks))
	out := make([]bool, len(ls.f.Blocks))
	queue := []int32{int32(b)}
	from := j + 1
	for at := 0; at < len(queue); at++ {
		block := int(queue[at])
		for k := from; k <= len(ls.f.Blocks[block].Stmts); k++ {
			if s, ok := ls.stmtAt(block, k); ok && s.Kind == mir.StmtAssign && s.Rv == mir.RvUse && s.A.Kind == mir.OperandCopy && ls.definesHolder(s) {
				// A borrow that goes from a temporary to the variable it was made
				// for is not a use the program wrote: the variable is followed.
				if from := ls.whole(s.A.Place); from >= 0 && holds[from] && ls.f.Locals[s.A.Place.Root].Kind == mir.LocalTemp {
					holds[ls.number[s.Dest.Root]] = true
					continue
				}
			}
			for _, a := range ls.accesses(block, k) {
				if h := ls.used(a); h >= 0 && holds[h] {
					if s, ok := ls.stmtAt(block, k); ok && out[block] && s.Kind == mir.StmtAssign && s.Rv == mir.RvRunDefers {
						return via[block], a.place.Root, true
					}
					return a.span, a.place.Root, false
				}
			}
		}
		from = 0
		term := ls.f.Blocks[block].Term
		for i, to := range succs(term) {
			if !unwinding && term.Unwind != 0 && to == term.Unwind && (i > 0 || term.Kind == mir.TermPanic) {
				continue
			}
			if !seen[to] {
				seen[to] = true
				queue = append(queue, to)
				if out[block] {
					out[to], via[to] = true, via[block]
				} else if term.Unwind != 0 && to == term.Unwind && (i > 0 || term.Kind == mir.TermPanic) {
					out[to], via[to] = true, term.Span
				}
			}
		}
	}
	return source.Span{}, -1, false
}
