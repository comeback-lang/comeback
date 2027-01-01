// Package drop is drop elaboration: it writes into MIR every free the program needs.
//
// Lowering says where the storage of each local ends, and the ownership checker knows
// which places hold a value at each point of a function. From the two this pass spells
// out what dies where:
//
//   - where the storage of an owner ends, what it still holds is freed;
//   - where a function returns, what its parameters still hold is freed, and where it
//     goes on unwinding, what its results hold as well;
//   - an assignment to a place that holds a value frees that value, once the new one
//     is computed.
//
// A place that holds a value on every way to such a point is freed there, and one that
// holds none on any way is left alone. One that holds a value on some ways only gets a
// drop flag: a hidden boolean that is set wherever the place is given a value and
// cleared wherever it loses it, and the free is done only when the flag is set.
//
// A value that was moved from in part is freed part by part: the fields of a struct
// that are still there, the allocation of a pointer whose value has left it, the box of
// an interface value that was unwrapped. What an optional, a result or a union held
// leaves it as a whole, and nothing is left to free then.
//
// The pass decides nothing about the program: every state it reads is one the checker
// computed and accepted. What it writes is checked again, by a pass of the verifier
// that knows neither this package nor the checker.
package drop

import (
	"github.com/comeback-lang/comeback/internal/constant"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/own"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/types"
)

// Elaborate returns a program with its frees written out.
func Elaborate(p mir.Program) mir.Program {
	funcs := []mir.Func{}
	for _, f := range p.Funcs {
		funcs = append(funcs, elaborate(p, f))
	}
	p.Funcs = funcs
	return p
}

func broken(what string) {
	panic("internal compiler error: drop elaboration met " + what)
}

type builder struct {
	p     mir.Program
	f     mir.Func  // the function as lowering left it
	facts own.Facts // what the checker knows of its values
	out   mir.Func  // the function with its frees
	// flags has, for a path that needs one, the local that is its drop flag, and
	// flagged has those paths in order.
	flags   map[int32]int32
	flagged []int32
	// late has, for a path that deferred function literals take over, the holder that it
	// moves into, and alone has the holders that no statement ends, which are freed with the
	// parameters.
	late  map[int32]mir.Place
	alone []int32
	cur   int32   // the block statements are added to
	st    []uint8 // the states the free being written is decided by
}

// maybe reports whether a path holds a value on some ways only.
func maybe(bits uint8) bool {
	return bits&own.Holds != 0 && bits != own.Holds
}

func elaborate(p mir.Program, f mir.Func) mir.Func {
	b := builder{p: p, f: f, facts: own.Analyze(p, f), flags: map[int32]int32{}, flagged: []int32{}, late: map[int32]mir.Place{}, alone: []int32{}}
	b.out = mir.Func{Pkg: f.Pkg, File: f.File, Name: f.Name, Inst: f.Inst, Asked: f.Asked, Stood: f.Stood, Unread: f.Unread, Forwards: f.Forwards, Span: f.Span, Kept: f.Kept, Gave: f.Gave, Unsafe: f.Unsafe, NoPreempt: f.NoPreempt, Unwinds: f.Unwinds, NoPanic: f.NoPanic, Noted: f.Noted, Made: f.Made, Loop: f.Loop, Later: f.Later, Lends: f.Lends, Undone: f.Undone, Once: f.Once, Started: f.Started, Emptied: f.Emptied, Shipped: f.Shipped, Handed: []int32{}, Recovers: f.Recovers, Stops: f.Stops, Extern: f.Extern, Blocking: f.Blocking, Called: f.Called, Symbol: f.Symbol, NoReturn: f.NoReturn, Given: f.Given, Dots: f.Dots, UnsafeBlocks: f.UnsafeBlocks, Scopes: f.Scopes, Params: f.Params, Results: f.Results, Captures: f.Captures, Bound: f.Bound, From: f.From, Clause: f.Clause, Each: f.Each, Leads: f.Leads, Through: f.Through, Carrier: f.Carrier, Cold: f.Cold, Part: f.Part, Small: f.Small, Locals: []mir.Local{}, Blocks: []mir.Block{}, Flags: []mir.Flag{}}
	// Elaboration adds to the list: it gets one of its own.
	b.out.Handed = append(b.out.Handed, f.Handed...)
	b.out.Locals = append(b.out.Locals, f.Locals...)
	traces := []own.Trace{}
	for i := range f.Blocks {
		if b.facts.Reached(int32(i)) {
			traces = append(traces, b.facts.Trace(int32(i)))
		} else {
			traces = append(traces, own.Trace{})
		}
	}

	b.holders()

	// First, the places that need a flag: those that hold a value on some ways only
	// at a point where they would be freed.
	for i, block := range f.Blocks {
		if !b.facts.Reached(int32(i)) {
			continue
		}
		tr := traces[i]
		for j, s := range block.Stmts {
			switch s.Kind {
			case mir.StmtEnd:
				for _, local := range s.Locals {
					if p.Types.NeedsDrop(f.Locals[local].Type) { // the end of a number frees nothing on any way
						b.wants(local, tr.Before[j])
					}
				}
			case mir.StmtAssign:
				if s.Rv == mir.RvBuild && s.Flag {
					b.wants(b.source(s), tr.Before[j])
				}
				if b.replaces(s) && b.facts.Tracked(s.Dest) {
					if at, exact := b.facts.Find(s.Dest); exact {
						b.wants(at, tr.Mid[j])
					}
				}
			}
		}
		last := tr.Before[len(block.Stmts)]
		switch block.Term.Kind {
		case mir.TermReturn:
			for _, param := range f.Params {
				b.wants(param, last)
			}
		case mir.TermResume:
			for _, param := range f.Params {
				b.wants(param, last)
			}
			for _, result := range f.Results {
				b.wants(result, last)
			}
		}
	}

	// Then the function again, with its frees.
	for range f.Blocks {
		b.out.Blocks = append(b.out.Blocks, mir.Block{Stmts: []mir.Stmt{}})
	}
	for i, block := range f.Blocks {
		b.cur = int32(i)
		if !b.facts.Reached(int32(i)) {
			// Control never comes here: nothing holds a value, and nothing is freed.
			b.out.Blocks[i] = block
			continue
		}
		if i == 0 {
			b.start()
		}
		tr := traces[i]
		for j, s := range block.Stmts {
			switch {
			case s.Kind == mir.StmtEnd:
				b.st = tr.Before[j]
				for _, local := range s.Locals {
					b.drop(local, s.Span)
				}
				b.emit(s)
			case s.Kind == mir.StmtAssign && s.Rv == mir.RvBuild && s.Flag:
				b.st = tr.Before[j]
				b.hand(s)
				if b.f.Locals[s.Dest.Root].Slot {
					continue // it has brought the flags along
				}
			case b.replaces(s):
				b.assign(s, tr.Mid[j])
			default:
				b.emit(s)
			}
			b.sync(tr.Before[j], tr.Before[j+1], s.Span)
		}
		t := block.Term
		last := len(block.Stmts)
		b.st = tr.Before[last]
		// What the terminator takes over has left its place when it runs, also where
		// it does not come back.
		b.sync(tr.Before[last], tr.Mid[last], t.Span)
		switch t.Kind {
		case mir.TermReturn:
			// The parameters the function owns die with it, the last first.
			b.params(t.Span)
		case mir.TermResume:
			for k := len(f.Results) - 1; k >= 0; k-- {
				b.drop(f.Results[k], t.Span)
			}
			b.params(t.Span)
		case mir.TermCall, mir.TermCallMethod, mir.TermCallValue, mir.TermCompare:
			// What the terminator yields is there only where it continues, and the
			// place for it holds nothing before.
			for _, d := range t.Dests {
				if b.facts.Tracked(d) && b.p.Types.NeedsDrop(mir.PlaceType(p, f, d)) {
					if at, _ := b.facts.Find(d); tr.Mid[last][at]&own.Holds != 0 {
						broken("a call whose result goes to a place that holds a value")
					}
				}
			}
			if sets := b.changes(tr.Mid[last], tr.Then, t.Span); len(sets) > 0 {
				b.out.Blocks = append(b.out.Blocks, mir.Block{Stmts: sets, Term: mir.Term{Kind: mir.TermGoto, Then: t.Then, Span: t.Span}})
				t.Then = int32(len(b.out.Blocks) - 1)
			}
		}
		b.out.Blocks[b.cur].Term = t
	}
	return b.out
}

// holders finds the holders of the places that deferred function literals take over.
func (b *builder) holders() {
	ended := map[int32]bool{}
	for i, block := range b.f.Blocks {
		for _, s := range block.Stmts {
			switch {
			case s.Kind == mir.StmtEnd:
				for _, local := range s.Locals {
					ended[local] = true
				}
			case b.facts.Reached(int32(i)) && s.Kind == mir.StmtAssign && s.Rv == mir.RvBuild && s.Flag && b.f.Locals[s.Dest.Root].Slot && !b.f.Locals[s.Dest.Root].Ref:
				b.late[b.source(s)] = s.Dest
			}
		}
	}
	for i, local := range b.f.Locals {
		if local.Slot && local.Holder == mir.HolderOpen && !ended[int32(i)] {
			b.alone = append(b.alone, int32(i))
		}
	}
}

// source returns the path that a statement which fills a holder moves into it.
func (b *builder) source(s mir.Stmt) int32 {
	at, exact := b.facts.Find(s.Args[0].Place)
	if !exact {
		broken("a holder that is filled from a place which never moves")
	}
	return at
}

// params frees what the parameters still hold, the last first.
func (b *builder) params(span source.Span) {
	for k := len(b.f.Params) - 1; k >= 0; k-- {
		b.drop(b.f.Params[k], span)
	}
	for _, holder := range b.alone {
		b.drop(holder, span)
	}
}

// wants gives a flag to every path at or under a path that holds a value on some ways
// only.
func (b *builder) wants(at int32, st []uint8) {
	if !b.facts.Tracked(b.facts.Place(at)) {
		return
	}
	if _, has := b.flags[at]; !has && maybe(st[at]) {
		place := b.facts.Place(at)
		b.out.Locals = append(b.out.Locals, mir.Local{Kind: mir.LocalTemp, Type: types.Bool, Span: b.f.Locals[place.Root].Span})
		local := int32(len(b.out.Locals) - 1)
		b.flags[at] = local
		b.flagged = append(b.flagged, at)
		b.out.Flags = append(b.out.Flags, mir.Flag{Local: local, Place: place})
	}
	for _, kid := range b.facts.Kids(at) {
		b.wants(kid, st)
	}
}

// set returns the statement that sets or clears a flag.
func (b *builder) set(at int32, to bool, span source.Span) mir.Stmt {
	return mir.Stmt{Kind: mir.StmtAssign, Rv: mir.RvUse, Dest: mir.LocalPlace(b.flags[at]), A: mir.Const(constant.MakeBool(to), types.Bool), Span: span}
}

// start sets every flag where the function starts: a parameter holds a value there,
// and nothing else does.
func (b *builder) start() {
	isParam := map[int32]bool{}
	for _, param := range b.f.Params {
		isParam[param] = true
	}
	for _, at := range b.flagged {
		b.emit(b.set(at, isParam[b.facts.Place(at).Root], b.f.Span))
	}
}

// changes returns the statements that bring the flags from one state of the paths to
// another: a path that was given a value has its flag set, one that lost its value has
// it cleared. A statement that touches a path leaves it in one state on every way, so
// a path whose state did not change needs nothing: its flag is right already.
func (b *builder) changes(from []uint8, to []uint8, span source.Span) []mir.Stmt {
	out := []mir.Stmt{}
	for _, at := range b.flagged {
		if from[at] == to[at] {
			continue
		}
		switch {
		case to[at] == own.Holds:
			out = append(out, b.set(at, true, span))
		case to[at]&own.Holds == 0:
			out = append(out, b.set(at, false, span))
		default:
			broken("a statement that leaves a place with a value on some ways only")
		}
	}
	return out
}

func (b *builder) sync(from []uint8, to []uint8, span source.Span) {
	for _, s := range b.changes(from, to, span) {
		b.emit(s)
	}
}

func (b *builder) emit(s mir.Stmt) {
	stmts := b.out.Blocks[b.cur].Stmts
	stmts = append(stmts, s)
	b.out.Blocks[b.cur].Stmts = stmts
}

// block adds an empty block and returns its index.
func (b *builder) block() int32 {
	b.out.Blocks = append(b.out.Blocks, mir.Block{Stmts: []mir.Stmt{}})
	return int32(len(b.out.Blocks) - 1)
}

// when ends the current block with a branch on the flag of a path, and goes on in the
// block for a flag that is set. It returns the block for one that is not.
func (b *builder) when(at int32, span source.Span) int32 {
	flag, has := b.flags[at]
	if !has {
		broken("a place that holds a value on some ways only, without a flag")
	}
	yes, no := b.block(), b.block()
	b.out.Blocks[b.cur].Term = mir.Term{Kind: mir.TermBranch, A: mir.Copy(mir.LocalPlace(flag), types.Bool), Then: yes, Else: no, Span: span}
	b.cur = yes
	return no
}

// join ends the current block with a jump, and goes on where it leads.
func (b *builder) join(to int32, span source.Span) {
	b.out.Blocks[b.cur].Term = mir.Term{Kind: mir.TermGoto, Then: to, Span: span}
	b.cur = to
}

// whole reports whether a path and every part of it surely hold a value.
func (b *builder) whole(at int32) bool {
	if b.st[at] != own.Holds {
		return false
	}
	for _, kid := range b.facts.Kids(at) {
		if !b.whole(kid) {
			return false
		}
	}
	return true
}

// unsure adds to a list the paths at and under a path that hold a value on some ways
// only.
func (b *builder) unsure(at int32, list []int32) []int32 {
	if maybe(b.st[at]) {
		list = append(list, at)
	}
	for _, kid := range b.facts.Kids(at) {
		list = b.unsure(kid, list)
	}
	return list
}

// gone reports whether a path, or a part of it, holds no value on any way.
func (b *builder) gone(at int32) bool {
	if b.st[at]&own.Holds == 0 {
		return true
	}
	for _, kid := range b.facts.Kids(at) {
		if b.gone(kid) {
			return true
		}
	}
	return false
}

// free adds the statement that frees a place, or only what its value is kept in.
func (b *builder) free(place mir.Place, shell bool, span source.Span) {
	b.emit(mir.Stmt{Kind: mir.StmtDrop, Base: place, Flag: shell, Span: span})
}

// drop frees what a path still holds, by the states in b.st.
func (b *builder) drop(at int32, span source.Span) {
	place := b.facts.Place(at)
	if !b.facts.Tracked(place) {
		return
	}
	t := mir.PlaceType(b.p, b.f, place)
	if holder, ok := b.late[at]; ok && b.st[at] != own.Holds {
		// The place has moved into its holder, on some ways at least, and no deferred
		// literal may have taken it over: it is freed now, in its turn.
		b.emit(mir.Stmt{Kind: mir.StmtAssign, Rv: mir.RvUse, Dest: holder, A: mir.Zero(mir.PlaceType(b.p, b.f, holder)), Drops: true, Span: span})
	}
	if !b.p.Types.NeedsDrop(t) || b.st[at]&own.Holds == 0 {
		return
	}
	if b.whole(at) {
		b.free(place, false, span)
		return
	}
	after := int32(-1)
	if maybe(b.st[at]) {
		after = b.when(at, span)
	}
	if kids := b.facts.Kids(at); len(kids) == 0 {
		b.free(place, false, span)
	} else {
		b.open(at, place, t, kids, span)
	}
	if after >= 0 {
		b.join(after, span)
	}
}

// hand writes out what filling a holder comes to, where the function is left: the place that
// it is filled from goes into the holder where it holds a whole value, and the holder is empty
// where it does not. What is left of a result that a part was moved out of is freed: the
// function returns no part of a value. What is left of a variable that a deferred literal takes
// over stays with it, and is freed in its turn. It is the same with a variable that the body of a loop
// took out of its slot: where it is gone nothing is put back, since the slot is empty since then.
func (b *builder) hand(s mir.Stmt) {
	at := b.source(s)
	stays := b.f.Locals[s.Dest.Root].Slot
	holder := mir.PlaceType(b.p, b.f, s.Dest)
	s.Flag, s.Drops = false, b.p.Types.NeedsDrop(holder)
	none := mir.Stmt{Kind: mir.StmtAssign, Rv: mir.RvUse, Dest: s.Dest, A: mir.Zero(holder), Drops: s.Drops, Span: s.Span}
	empty := func() {
		if !b.f.Locals[s.Dest.Root].Ref {
			b.emit(none)
		}
	}
	switch {
	case b.gone(at):
		empty()
		if !stays {
			b.drop(at, s.Span)
		}
	case b.whole(at):
		b.emit(s)
		if stays {
			b.clear(at, s.Span)
		}
	default:
		less, done := b.block(), b.block()
		for _, part := range b.unsure(at, []int32{}) {
			no := b.when(part, s.Span)
			b.out.Blocks[no].Term = mir.Term{Kind: mir.TermGoto, Then: less, Span: s.Span}
		}
		b.emit(s)
		if stays {
			b.clear(at, s.Span)
		}
		b.out.Blocks[b.cur].Term = mir.Term{Kind: mir.TermGoto, Then: done, Span: s.Span}
		b.cur = less
		empty()
		if !stays {
			b.drop(at, s.Span)
		}
		b.join(done, s.Span)
	}
}

// clear clears the flags of a path and of every part of it: the value has left.
func (b *builder) clear(at int32, span source.Span) {
	if _, has := b.flags[at]; has {
		b.emit(b.set(at, false, span))
	}
	for _, kid := range b.facts.Kids(at) {
		b.clear(kid, span)
	}
}

// open frees a value that holds something, part by part: some part of it has a state
// of its own.
func (b *builder) open(at int32, place mir.Place, t types.Type, kids []int32, span source.Span) {
	T := b.p.Types
	last := func(kid int32) mir.Proj {
		proj := b.facts.Place(kid).Proj
		return proj[len(proj)-1]
	}
	switch last(kids[0]).Kind {
	case mir.ProjField:
		if T.HasCleanup(t) {
			broken("a value with a cleanup method that a part was moved out of")
		}
		// The fields in their order: one with a state of its own by that state, and
		// any other as a whole.
		u := T.Underlying(t)
		count := T.Count(u)
		if T.Kind(u) == types.KindStruct {
			count = T.NumFields(u)
		}
		for i := 0; i < count; i++ {
			part := int32(-1)
			for _, kid := range kids {
				if int(last(kid).Field) == i {
					part = kid
				}
			}
			field := mir.Field(place, i)
			switch {
			case part >= 0:
				b.drop(part, span)
			case T.NeedsDrop(mir.PlaceType(b.p, b.f, field)):
				b.free(field, false, span)
			}
		}
	case mir.ProjShared:
		// Nothing is ever taken out of what a shared value leads to (mir/shares.go).
		b.free(place, false, span)
	case mir.ProjDeref:
		// What the pointer owns, as far as it is still there, and then the allocation.
		b.drop(kids[0], span)
		b.free(place, true, span)
	case mir.ProjPayload, mir.ProjConcrete:
		// A value that nothing was taken out of is freed as it is. One that was
		// unwrapped is the alternative that was taken out, whichever the others are:
		// what is left of that alternative is freed, and of an interface value the
		// box. What was taken out is the whole of what the value held, but for a
		// result with several values, which leave one by one.
		boxed := last(kids[0]).Kind == mir.ProjConcrete
		rest := func(kid int32) {
			switch {
			case boxed:
				b.free(place, true, span)
			case len(b.facts.Kids(kid)) > 0:
				b.drop(kid, span)
			}
		}
		done := int32(-1)
		for _, kid := range kids {
			if b.whole(kid) {
				continue
			}
			unsure := b.unsure(kid, []int32{})
			if len(unsure) == 0 || b.gone(kid) {
				// Something left it on every way here.
				rest(kid)
				if done >= 0 {
					b.join(done, span)
				}
				return
			}
			// Something left it on some ways: the flags say whether this is one.
			taken := b.block()
			for _, part := range unsure {
				no := b.when(part, span)
				b.out.Blocks[no].Term = mir.Term{Kind: mir.TermGoto, Then: taken, Span: span}
			}
			intact := b.cur
			if done < 0 {
				done = b.block()
			}
			b.cur = taken
			rest(kid)
			b.out.Blocks[b.cur].Term = mir.Term{Kind: mir.TermGoto, Then: done, Span: span}
			b.cur = intact
		}
		b.free(place, false, span)
		if done >= 0 {
			b.join(done, span)
		}
	default:
		broken("an element that moved out of what holds it")
	}
}

// replaces reports whether an assignment puts a value where another may be, which is
// then freed: the destination is a place that owns what it holds, and the statement
// neither changes the value in place, nor makes a local stand for another place, nor
// stores the first value of a place.
func (b *builder) replaces(s mir.Stmt) bool {
	if s.Kind != mir.StmtAssign || s.InPlace() || s.Binds() || s.Fresh {
		return false
	}
	if !s.Dest.Global && len(s.Dest.Proj) == 0 {
		if local := b.f.Locals[s.Dest.Root]; local.Dependent && !local.Ref {
			return false // the bits of a value that another owns
		}
	}
	return b.p.Types.NeedsDrop(mir.PlaceType(b.p, b.f, s.Dest))
}

// handed reports whether a local is one of Handed.
func (b *builder) handed(local int32) bool {
	for _, h := range b.out.Handed {
		if h == local {
			return true
		}
	}
	return false
}

// assign writes an assignment that may replace a value. mid has the states between
// what the statement reads and what it stores.
func (b *builder) assign(s mir.Stmt, mid []uint8) {
	at, exact := int32(-1), false
	if b.facts.Tracked(s.Dest) {
		at, exact = b.facts.Find(s.Dest)
	}
	b.st = mid
	switch {
	case at < 0 || !exact || b.whole(at):
		// What a borrow reaches, a package variable, an element and a part that never
		// moves on its own always hold a value.
		if at >= 0 && mid[at] != own.Holds {
			broken("an assignment to a part of a place that may hold no value")
		}
		s.Drops = true
		b.emit(s)
	case mid[at]&own.Holds == 0:
		b.emit(s)
	default:
		// The place holds a part of a value, or one on some ways only. The new value
		// is computed first, into a place of its own: what is left of the old one is
		// freed after that, and may be what the new one was made of.
		dest := s.Dest
		b.out.Locals = append(b.out.Locals, mir.Local{Kind: mir.LocalTemp, Type: mir.PlaceType(b.p, b.f, dest), Span: s.Span})
		held := mir.LocalPlace(int32(len(b.out.Locals) - 1))
		if s.Rv == mir.RvUse && (s.A.Kind == mir.OperandCopy || s.A.Kind == mir.OperandMove) && !s.A.Place.Global && b.handed(s.A.Place.Root) {
			// What the body of a loop over a function handed over goes on through
			// this local, on the way of a panic (see mir.Func.Handed).
			b.out.Handed = append(b.out.Handed, held.Root)
		}
		s.Dest = held
		b.emit(s)
		b.drop(at, s.Span)
		b.emit(mir.Stmt{Kind: mir.StmtAssign, Rv: mir.RvUse, Dest: dest, A: mir.Move(held, b.out.Locals[held.Root].Type), Span: s.Span})
	}
}
