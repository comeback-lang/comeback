package own

import (
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/types"
)

// A view is a value that borrows: a `view struct`, or an optional, a result or a tuple
// that may hold one. A local that holds one is a holder as every borrow is, with two
// differences.
//
// It has storage of its own, where its fields lie. A place with no step to what a borrow
// leads to (mir.ProjLent) is a part of that storage: it is written, borrowed and freed as
// that of any other local, and what the view borrows does not guard it. Past such a step
// the place is one that the view borrows, and the loans that the view holds guard it.
//
// And it is given something to hold a field at a time: `l.rest = buf` adds the loans of
// `buf` to those of `l`, and only a new value for the whole of `l` ends them.
//
// A local that refers to a place which holds a view, as `n` does after `n := &l.next`, has
// two sets of loans: what it reaches the view through, which is `l.next`, and what the view
// borrows. A copy of the view has the second alone. So does a local whose value is a borrow
// of such a place, as the window is that a call lends: there the first set has all of it, and
// the second serves the copies of its views.
//
// What the caller gave a view parameter to borrow is one loan that the parameter holds from
// the start, its entry loan: nothing in the function ends it.

// view reports whether a local has the type of a view, or of a value that may hold one.
func (ls *loans) view(local int32) bool {
	T := ls.p.Types
	return T.HoldsBorrow(ls.f.Locals[local].Type) && !T.IsBorrow(ls.f.Locals[local].Type)
}

// viewed reports whether a place holds a view: the bits of it are the view itself, and
// not what one borrows.
func (ls *loans) viewed(p mir.Place) bool {
	if p.Global || !ls.view(p.Root) || leads(p) {
		return false
	}
	T, t := ls.p.Types, ls.typeOf(p)
	return T.HoldsBorrow(t) && !T.IsBorrow(t)
}

// refers reports whether a local stands for a place that holds a view, or is a window of
// some: it is no parameter, whose views are those of the caller.
func (ls *loans) refers(local int32) bool {
	at := ls.f.Locals[local]
	return at.Kind != mir.LocalParam && (at.Ref || at.Dependent) && ls.view(local)
}

// lendsViews reports whether the value of a local is a borrow of a place that holds views,
// as the window is that `l.rows()` lends.
func (ls *loans) lendsViews(local int32) bool {
	T := ls.p.Types
	b := T.Borrowed(ls.f.Locals[local].Type)
	return b != types.Invalid && T.HoldsBorrow(T.Elem(b))
}

// row returns the set of loans that a place is reached through, or -1 where nothing guards
// it but the loans of the place itself: a local that borrows nothing, and the storage of a
// view.
func (ls *loans) row(p mir.Place) int32 {
	h := ls.holder(p)
	if h < 0 {
		return h
	}
	if part := ls.partOf(p); part > 0 && len(ls.each[h]) > 0 {
		return ls.each[h][part-1]
	}
	if !ls.view(p.Root) {
		steps := 0
		for _, step := range p.Proj {
			if step.Kind == mir.ProjLent {
				steps++
			}
		}
		if ls.beside[h] >= 0 && steps > 1 {
			return ls.beside[h] // past the window, and past a view that is found there
		}
		return h
	}
	switch past := leads(p); {
	case ls.beside[h] >= 0 && past:
		return ls.beside[h]
	case ls.beside[h] < 0 && !past:
		return -1
	}
	return h
}

// alsoLent returns the loan of what the views at a place borrow, for a local that is given a
// borrow of the place. One that stands for the place holds it apart, and a value that is a
// borrow has it among its own as well.
func (ls *loans) alsoLent(local int32, place mir.Place, span source.Span) []loan {
	out := []loan{}
	l := loan{kind: loanShared, place: mir.Lent(place), holder: local, span: span}
	if ls.lendsViews(local) {
		out = append(out, l)
	}
	if ls.beside[ls.number[local]] >= 0 {
		l.second = true
		out = append(out, l)
	}
	return out
}

// alongside adds to the loans that a statement makes for a local whose value is a borrow of a
// place with views what those views borrow, in the set that the copies of them have. Where
// the statement did not say it, that may be anything that the local borrows.
func (ls *loans) alongside(made []loan) []loan {
	said := false
	for _, l := range made {
		said = said || l.second
	}
	if said || len(made) == 0 || !ls.lendsViews(made[0].holder) {
		return made
	}
	out := made
	for _, l := range made {
		if !l.adds {
			if !leads(l.place) && ls.p.Types.HoldsBorrow(ls.typeOf(l.place)) {
				l.place = mir.Lent(l.place) // the views at a place do not borrow the place where they are
			}
			l.second = true
			out = append(out, l)
		}
	}
	return out
}

// addsTo reports whether a statement gives a part of a view, or a view that is reached
// through a borrow, a value that may hold a borrow. The local that the place starts at goes
// on to hold what it held.
func (ls *loans) addsTo(s mir.Stmt) bool {
	return s.Kind == mir.StmtAssign && !s.Dest.Global && ls.view(s.Dest.Root) && !ls.definesHolder(s) && ls.p.Types.HoldsBorrow(ls.typeOf(s.Dest))
}

// added returns the loans that a statement adds to what a view holds.
func (ls *loans) added(s mir.Stmt) []loan {
	out := []loan{}
	add := func(to mir.Place, from mir.Operand) {
		if from.Reads() && ls.p.Types.HoldsBorrow(from.Type) {
			out = append(out, loan{kind: loanShared, place: mir.Lent(from.Place), holder: to.Root, span: pick(from, s.Span), adds: true, into: to})
		}
	}
	whole := func(p mir.Place) mir.Operand { return mir.Copy(p, ls.typeOf(p)) }
	switch {
	case s.Kind == mir.StmtSwap:
		if ls.viewed(s.Dest) || ls.viewed(s.Base) {
			add(s.Dest, whole(s.Base))
			add(s.Base, whole(s.Dest))
		}
	case s.Kind == mir.StmtAssign && s.Rv == mir.RvReplace:
		if ls.viewed(s.Base) {
			add(s.Base, s.A)
		}
	case s.Kind == mir.StmtAssign && s.Rv == mir.RvCopy:
		// The elements of the one slice are given the views of the other.
		if s.A.Reads() && ls.p.Types.HoldsBorrow(s.A.Type) {
			add(mir.Filled(ls.f, s.A.Place), s.B)
		}
	case ls.addsTo(s):
		add(s.Dest, s.A)
		add(s.Dest, s.B)
		for _, o := range s.Args {
			add(s.Dest, o)
		}
	}
	return out
}

// gift is what a view is given while it goes on to hold what it held: the loans, and the row
// that they are added to.
type gift struct {
	row int32
	set []uint64
}

// gifts returns what a position of a block adds to views, as things stand before it.
func (ls *loans) gifts(st *held, b int, j int) []gift {
	out := []gift{}
	for _, id := range ls.made[b][j] {
		if !ls.list[id].adds {
			continue
		}
		g := gift{row: ls.number[ls.list[id].holder], set: make([]uint64, ls.words)}
		ls.reach(st, g.set, id)
		if beside := ls.beside[g.row]; beside >= 0 {
			if ls.lendsViews(ls.list[id].holder) {
				out = append(out, g)
			}
			// The view that the borrow leads to has it now, and so do the borrows that this one was made from: they lead
			// to the view as well.
			given, from := ls.viewGiven(ls.list[id].into), ls.origins(g.set)
			for at, l := range ls.list {
				h := ls.holder(l.place)
				if h < 0 || h == g.row || !st.has(g.row, int32(at)) || !ls.view(l.place.Root) || !ls.mayBe(l.place, given) {
					continue
				}
				allowed := true
				if ls.beside[h] >= 0 {
					h = ls.beside[h]
				} else {
					// A view that may not be given this (see foreign) does not have it in the next turn of a loop either.
					for _, origin := range from {
						allowed = allowed && ls.borrowsAlready(st, l.place, origin)
					}
				}
				if allowed {
					out = append(out, gift{row: h, set: g.set})
				}
			}
			g.row = beside
		}
		out = append(out, g)
	}
	return out
}

// reach adds to a set the loan with a number and the loans that its place is reached
// through.
func (ls *loans) reach(st *held, set []uint64, id int32) {
	if l := ls.list[id]; l.kind == loanKeep && l.slot {
		// It asks that a borrow goes on to lead where it does, and nothing of the place there.
		set[id/64] |= 1 << (uint(id) % 64)
		return
	}
	set[id/64] |= 1 << (uint(id) % 64)
	through := ls.row(ls.list[id].place)
	if through < 0 {
		return
	}
	copied := ls.copiesOut(ls.list[id])
	others := []uint64{}
	if part := ls.partOf(ls.list[id].place); part > 0 && len(ls.each[ls.number[ls.list[id].place.Root]]) == 0 {
		// One of several values that a call lent: the loans of the others stay with them. The
		// loans that the result has through another holder are those of every value.
		others = append(others, make([]uint64, len(set))...)
		for _, one := range ls.parted {
			if l := ls.list[one]; l.part != part && l.holder == ls.list[id].place.Root {
				others[one/64] |= 1 << (uint(one) % 64)
			}
		}
	}
	for i := range set {
		held := st.word(through, i)
		if copied {
			held &^= ls.seats[i]
		}
		if len(others) > 0 {
			held &^= others[i]
		}
		set[i] |= held
	}
}

// both adds everything that a holder holds to a set: what it is reached through, and what
// the views there borrow.
func (ls *loans) both(st *held, set []uint64, h int32) {
	for i := range set {
		set[i] |= st.word(h, i)
		if b := ls.beside[h]; b >= 0 {
			set[i] |= st.word(b, i)
		}
	}
}

// keepsView reports whether a loan is what a deferred call has of a view that it reaches
// where it is.
func (ls *loans) keepsView(l loan) bool {
	return l.kind == loanKeep && ls.viewed(l.place)
}

// withKept returns a state in which every deferred call that waits, and that reaches a view
// where it is, also holds what the view borrows as things stand. The view may be given
// something else to borrow until the call runs, so no loan of the `defer` statement tells
// that. Where no call reaches a view so, the state itself is returned.
func (ls *loans) withKept(st *held) held {
	out := *st
	copied := false
	for id, l := range ls.list {
		if !ls.keepsView(l) || !st.has(ls.number[l.holder], int32(id)) {
			continue
		}
		if !copied {
			out = st.copied()
			copied = true
		}
		h, view := ls.number[l.holder], ls.number[l.place.Root]
		if ls.beside[view] >= 0 {
			view = ls.beside[view]
		}
		for i := range st.words {
			out.put(h, i, out.word(h, i)|st.word(view, i))
		}
	}
	return out
}

// withoutViews returns the loans of a variable that holds a function literal, for a deferred
// call of the value: all of them but for what the views borrow that stay where they are. The
// call finds in such a view what it borrows by then (withKept). made has the loans that the
// literal took. No view that it captured was given another value since: the variable is used
// here.
func (ls *loans) withoutViews(st *held, h int32, made []int32) []uint64 {
	out := make([]uint64, ls.words)
	for i := range out {
		out[i] = st.word(h, i)
	}
	rest := make([]uint64, ls.words)
	found := false
	for _, id := range made {
		p := ls.list[id].place
		if n := len(p.Proj); n > 0 && p.Proj[n-1].Kind == mir.ProjLent && !p.Global && ls.stays(p.Holding()) {
			view := ls.number[p.Root]
			for i := range out {
				out[i] &^= st.word(view, i)
			}
			out[id/64] &^= 1 << (uint(id) % 64)
			found = true
			continue
		}
		ls.reach(st, rest, id)
	}
	for i := range out {
		if found {
			out[i] |= rest[i]
		}
	}
	return out
}

// keptBy returns the loan by which the local of a `defer` statement reaches a view where it
// is that holds a loan, or -1 where no view it reaches so holds it.
func (ls *loans) keptBy(st *held, waits int32, id int32) int32 {
	for k, l := range ls.list {
		if l.holder == waits && ls.keepsView(l) && st.has(ls.number[waits], int32(k)) && ls.holds(st, ls.number[l.place.Root], id) {
			return int32(k)
		}
	}
	return -1
}

// holds reports whether a holder holds a loan in one of its sets.
func (ls *loans) holds(st *held, h int32, id int32) bool {
	return st.has(h, id) || ls.beside[h] >= 0 && st.has(ls.beside[h], id)
}

// views returns, for every holder that refers to views, the holders of the views that it
// may refer to.
func (ls *loans) views() [][]int32 {
	out := make([][]int32, len(ls.holders))
	for changed := true; changed; {
		changed = false
		for _, l := range ls.list {
			if l.place.Global || l.second || ls.number[l.holder] < 0 || ls.number[l.place.Root] < 0 {
				continue
			}
			h, at := ls.number[l.holder], ls.number[l.place.Root]
			if ls.beside[h] < 0 || leads(l.place) && ls.beside[at] < 0 {
				continue
			}
			more := []int32{at}
			if ls.beside[at] >= 0 {
				more = out[at]
			}
			for _, one := range more {
				known := false
				for _, k := range out[h] {
					known = known || k == one
				}
				if !known {
					out[h] = append(out[h], one)
					changed = true
				}
			}
		}
	}
	return out
}

// origin reports whether a loan is of a place that no other loan of the same set says more
// of: a place of a local that borrows nothing, of a package variable, of the storage of a
// view, or what the caller gave a parameter to borrow. The place of any other loan is
// reached through a borrow, whose loans were carried along.
func (ls *loans) origin(id int32) bool {
	l := ls.list[id]
	return l.entry || l.place.Global || ls.number[l.place.Root] < 0 || ls.seated(id) || ls.inside(l) || mir.Gathers(ls.p, ls.f, l.place) >= 0 && !leads(l.place)
}

// inside reports whether a loan is of the storage of a view, and of nothing that the view
// borrows. Such a loan lasts as one of any other variable does: it does not end when the
// view is given another value, which is an access that breaks it.
func (ls *loans) inside(l loan) bool {
	return !l.place.Global && ls.view(l.place.Root) && ls.beside[ls.number[l.place.Root]] < 0 && !leads(l.place)
}

// origins returns the loans of a set that say where what it borrows lies.
func (ls *loans) origins(set []uint64) []int32 {
	out := []int32{}
	for id := range ls.list {
		if set[id/64]&(uint64(1)<<(uint(id)%64)) != 0 && ls.origin(int32(id)) {
			out = append(out, int32(id))
		}
	}
	return out
}

// lentBy reports whether a loan is of something that a parameter lent the function: a part
// of it, or, for a view, what the caller gave it to borrow. With self the storage of the
// view counts too. A slice that was lent by its bits lies in a local of the function, and a
// borrow of that is of nothing that the caller has.
func (ls *loans) lentBy(id int32, param int32, self bool) bool {
	l := ls.list[id]
	if l.place.Global || l.place.Root != param || l.slot {
		return false
	}
	return l.entry || self || !ls.view(param)
}

// lentByClause reports whether a loan is of what the clause of a function names, which is the one
// that is looked at, or that one as a result of it is seen: of a parameter there, or of the part
// of one that the clause names alone.
func (ls *loans) lentByClause(f mir.Func, id int32) bool {
	for _, s := range f.From {
		if s.At >= 0 && s.At < len(f.Params) && ls.lentBy(id, f.Params[s.At], s.Self) && mir.Under(ls.list[id].place, s.Path) {
			return true
		}
	}
	return false
}

// within reports whether a loan is of the storage of a local that holds a view.
func (ls *loans) within(id int32, local int32) bool {
	l := ls.list[id]
	return !l.entry && !l.place.Global && l.place.Root == local
}

// notLent adds what result nth of the function borrows, whose loans are given, and that is not lent
// by what the signature names for that result. x is the conflict as far as it is known.
func (ls *loans) notLent(found []clash, set []uint64, x clash, nth int) []clash {
	f := ls.f.Returning(nth)
	named := f.Named()
	if len(named) == 0 {
		return found
	}
	x.loan, x.user = -1, named[0]
	for _, id := range ls.origins(set) {
		if p := ls.list[id].place; !p.Global && f.Locals[p.Root].Kind == mir.LocalResult && f.Locals[p.Root].Carried {
			continue // the function value itself, which its carrier calls
		}
		if ls.lentByClause(f, id) {
			x.mixed = true
		} else if x.loan < 0 {
			x.loan = id
		}
	}
	if x.loan < 0 {
		return found
	}
	x.acc.place = ls.list[x.loan].place
	if p := x.acc.place; !p.Global && f.Names(p.Root) {
		x.user = p.Root // a part of it that the clause does not lend
	}
	x.nth = -1
	if len(ls.f.Each) > 0 {
		x.nth = int32(nth)
	}
	found = append(found, x)
	return found
}

// returnedAt returns the place of the value that a local was given in the block that returns it,
// where the results have clauses of their own, and that of the statement, at, for any other
// function. Of several values that the local has together it is the one with the number nth.
func (ls *loans) returnedAt(b int, r int32, nth int, at source.Span) source.Span {
	if len(ls.f.Each) == 0 {
		return at
	}
	within := func(s source.Span) bool {
		return s.End > s.Start && at.Start <= s.Start && s.End <= at.End
	}
	list := ls.f.Blocks[b].Stmts
	for j := len(list) - 1; j >= 0; j-- {
		s := list[j]
		if s.Kind != mir.StmtBorrow && s.Kind != mir.StmtAssign || ls.whole(s.Dest) < 0 || s.Dest.Root != r {
			continue
		}
		if within(s.Span) {
			at = s.Span
		}
		from := s.A
		if s.Rv == mir.RvBuild && nth < len(s.Args) && ls.severalIn(s.Dest) != types.Invalid {
			from = s.Args[nth]
		}
		if s.Kind != mir.StmtAssign || s.Rv != mir.RvUse && s.Rv != mir.RvBuild || !from.Reads() || ls.whole(from.Place) < 0 {
			break
		}
		if within(from.Span) {
			at = from.Span
		}
		r = from.Place.Root // where that was made
	}
	if made := ls.f.Locals[r]; made.Kind == mir.LocalTemp && within(made.Span) {
		at = made.Span
	}
	return at
}

// foreign adds what leaves the function and is not lent by what its signature names: what
// it returns, and what it stores into a view of its caller. It adds, too, a view that is
// given a borrow of its own storage.
func (ls *loans) foreign(found []clash, st *held, b int, j int) []clash {
	if j == len(ls.f.Blocks[b].Stmts) {
		t := ls.f.Blocks[b].Term
		if t.Kind != mir.TermReturn {
			return found
		}
		found = ls.leftWith(found, st, b, j)
		at := clash{kind: clashForeign, block: int32(b), stmt: int32(j), returned: true, held: -1}
		for i, r := range ls.f.Results {
			if h := ls.number[r]; h >= 0 && len(ls.each[h]) > 0 {
				for k, row := range ls.each[h] {
					set := make([]uint64, ls.words)
					for w := range set {
						set[w] = st.word(row, w)
					}
					at.acc.span = ls.returnedAt(b, r, k, t.Span)
					found = ls.notLent(found, set, at, k)
				}
				continue
			}
			for _, holder := range ls.lentAs(r) {
				set := make([]uint64, ls.words)
				ls.both(st, set, ls.number[holder])
				at.acc.span = ls.returnedAt(b, holder, 0, t.Span)
				found = ls.notLent(found, set, at, i)
			}
		}
		return found
	}
	if s := ls.f.Blocks[b].Stmts[j]; ls.fills(s) {
		first, second := ls.put(st, b, j)
		for i, set := range [][]uint64{first, second} {
			if id := ls.strays(s.Dest.Root, set, i == 1); id >= 0 {
				found = append(found, clash{kind: clashForeign, acc: access{place: ls.list[id].place, span: ls.ledSpan(id, s.Span)}, loan: id, block: int32(b), stmt: int32(j), user: s.Dest.Root, given: s.Dest, held: -1})
				break
			}
		}
		return found
	}
	for _, local := range ls.defines(b, j) {
		// A view that is given another value as a whole, which borrows from the one it had.
		if !ls.view(local) || ls.beside[ls.number[local]] >= 0 {
			continue
		}
		set := make([]uint64, ls.words)
		span := source.Span{}
		for _, id := range ls.made[b][j] {
			if l := ls.list[id]; l.holder == local && !l.adds && !l.second {
				ls.reach(st, set, id)
				span = l.span
			}
		}
		led := ls.p.LedView(ls.f, local)
		for _, at := range ls.origins(set) {
			// A view of the function around a loop is given nothing that the body does not say (see saysOf).
			if l, self := ls.list[at], ls.within(at, local); self || led && !ls.saysOf(local, at, false) {
				if l.holder == local {
					span = l.span
				}
				found = append(found, clash{kind: clashForeign, acc: access{place: l.place, span: span}, loan: at, block: int32(b), stmt: int32(j), user: local, self: self, given: mir.LocalPlace(local), held: -1})
				break
			}
		}
	}
	for _, id := range ls.made[b][j] {
		l := ls.list[id]
		if !l.adds {
			continue
		}
		views, from := ls.givenThrough(st, id)
		tell := func(id int32, view int32, self bool) {
			found = append(found, clash{kind: clashForeign, acc: access{place: ls.list[id].place, span: l.span}, loan: id, block: int32(b), stmt: int32(j), user: l.holder, self: self, given: l.into, held: view})
		}
		h := ls.number[l.holder]
		if ls.beside[h] < 0 {
			// The view itself, or a parameter that stands for one of the caller.
			callers, led := ls.f.Locals[l.holder].Ref, ls.p.LedView(ls.f, l.holder)
			for _, at := range from {
				if own := ls.within(at, l.holder); own || callers && !ls.lentBy(at, l.holder, false) && !(led && ls.saysOf(l.holder, at, false)) {
					tell(at, -1, own)
					break
				}
			}
			continue
		}
		if mir.FromItself(ls.p, ls.f, b, j, l.into.Root) {
			continue
		}
		told := false
		for _, view := range views {
			for _, at := range from {
				if told || ls.borrowsAlready(st, ls.list[view].place, at) {
					continue
				}
				// A part of the view that is given it, or of the one which that is a part of.
				own := !ls.list[at].entry && (relate(ls.list[at].place, ls.list[view].place) != apart || !ls.list[view].place.Global && ls.within(at, ls.list[view].place.Root) && ls.view(ls.list[view].place.Root))
				tell(at, view, own)
				told = true
			}
		}
	}
	return found
}

// givenThrough returns, for the loan of what a view is given, the loans that say which views may be meant, where it is
// given through a borrow, and those of what it is given.
func (ls *loans) givenThrough(st *held, id int32) ([]int32, []int32) {
	l := ls.list[id]
	set := make([]uint64, ls.words)
	ls.reach(st, set, id)
	from := ls.origins(set)
	h := ls.number[l.holder]
	if ls.beside[h] < 0 {
		return []int32{}, from
	}
	set = make([]uint64, ls.words)
	for i := range set {
		set[i] = st.word(h, i)
	}
	return ls.whereLed(set, ls.viewGiven(l.into)), from
}

// whereLed returns the loans of a set that say where a borrow leads through which a view of a type is given something. A
// borrow that the body of a loop led on has there what the views borrow too. No such view may lie in that, or it is lent
// for reading, while the view was lent for writing.
func (ls *loans) whereLed(set []uint64, given types.Type) []int32 {
	out, writes := []int32{}, false
	for _, id := range ls.origins(set) {
		l := ls.list[id]
		if !ls.mayBe(l.place, given) || writes && l.kind != loanExcl {
			continue
		}
		if l.kind == loanExcl && !writes {
			out, writes = []int32{}, true
		}
		out = append(out, id)
	}
	return out
}

// viewGiven returns the type of the view that is given what goes into a place: the one of which a
// field there borrows, or what lies at the place.
func (ls *loans) viewGiven(into mir.Place) types.Type {
	T, at, given := ls.p.Types, mir.RootType(ls.p, ls.f, into), types.Invalid
	for _, step := range into.Proj {
		if step.Kind == mir.ProjField && T.IsView(at) && T.IsBorrow(mir.Step(T, at, step)) {
			given = at
		}
		at = mir.Step(T, at, step)
	}
	if given == types.Invalid {
		return at
	}
	return given
}

// borrowsAlready reports whether the view at a place borrows what a loan is of, so that it
// may be given another borrow of it through a borrow of the view.
func (ls *loans) borrowsAlready(st *held, view mir.Place, id int32) bool {
	h := ls.holder(view)
	if h < 0 || ls.beside[h] >= 0 {
		return false
	}
	if st.has(h, id) {
		return true
	}
	l := ls.list[id]
	for i, other := range ls.list {
		if l.entry || other.entry || !st.has(h, int32(i)) || !ls.origin(int32(i)) || l.kind == loanExcl && other.kind != loanExcl {
			continue
		}
		if rel := relate(other.place, l.place); rel == same || rel == contains {
			return true
		}
	}
	return false
}

// rows gives every holder its row, and a second to one that refers to views or borrows some.
func (ls *loans) rows() {
	for h := range ls.holders {
		ls.owner = append(ls.owner, int32(h))
	}
	for h, local := range ls.holders {
		at := int32(-1)
		if ls.refers(local) || ls.lendsViews(local) {
			at = int32(len(ls.owner))
			ls.owner = append(ls.owner, int32(h))
		}
		ls.beside = append(ls.beside, at)
		each := []int32{}
		if ls.severalIn(mir.LocalPlace(local)) != types.Invalid && (len(ls.f.Each) > 0 || ls.f.Loop || ls.apartIn(local)) {
			for range ls.p.Types.Count(ls.severalIn(mir.LocalPlace(local))) {
				each = append(each, int32(len(ls.owner)))
				ls.owner = append(ls.owner, int32(h))
			}
		}
		ls.each = append(ls.each, each)
	}
}

// eachAt returns the rows of the several values that a place has together, or nothing for a place
// that has none, or that leads to one of them.
func (ls *loans) eachAt(p mir.Place) []int32 {
	if h := ls.holder(p); h >= 0 && ls.partOf(p) == 0 && ls.whole(p.Holding()) == h {
		return ls.each[h]
	}
	return []int32{}
}

// apartIn reports whether a call yields several values together in a local, of which each borrows
// from what its own clause says.
func (ls *loans) apartIn(local int32) bool {
	for _, block := range ls.f.Blocks {
		for _, s := range block.Stmts {
			if s.Kind == mir.StmtHeld && s.Part > 0 && !s.Dest.Global && s.Dest.Root == local {
				return true
			}
		}
	}
	return false
}

// keepApart gives the rows of the several values that a holder has together what a position of a
// block makes for each. more says that they go on to hold what they held, and dead has the loans
// that end there.
func (ls *loans) keepApart(st *held, h int32, made []int32, more bool, dead []uint64) {
	for i, row := range ls.each[h] {
		set := make([]uint64, ls.words)
		for _, id := range made {
			l := ls.list[id]
			if l.holder != ls.holders[h] || l.part > 0 && l.part != int32(i)+1 {
				continue
			}
			if from := ls.eachAt(l.place); i < len(from) {
				// All of the values are handed on together, and each keeps what it holds.
				set[id/64] |= 1 << (uint(id) % 64)
				for k := range set {
					set[k] |= st.word(from[i], k)
				}
				continue
			}
			ls.reach(st, set, id)
		}
		for k, word := range set {
			if more {
				word |= st.word(row, k)
			}
			st.put(row, k, word&^dead[k])
		}
	}
}

// entries makes the loans that the view parameters of the function hold where it starts.
func (ls *loans) entries() {
	for _, param := range ls.f.Params {
		if ls.view(param) {
			ls.list = append(ls.list, loan{kind: loanShared, place: mir.Lent(mir.LocalPlace(param)), holder: param, span: ls.f.Locals[param].Span, entry: true})
		}
	}
}

// used returns the holder whose loans have to be good for an access, or -1. The end of the
// storage of a holder is no use of what it holds. A field of a view that borrows nothing is
// read without what the others borrow, and a field that is given another value is not read.
func (ls *loans) used(a access) int32 {
	h := ls.holder(a.place)
	if h < 0 || a.how == accFree {
		return -1
	}
	if ls.row(a.place) >= 0 || a.how != accWrite && ls.p.Types.HoldsBorrow(ls.typeOf(a.place)) {
		return h
	}
	return -1
}

// windowIn reports whether a place is a window that a view holds, or its elements: what is
// borrowed there lies where the window leads, wherever the view is.
func (ls *loans) windowIn(p mir.Place) bool {
	T := ls.p.Types
	if !ls.view(p.Root) {
		return false
	}
	t := ls.f.Locals[p.Root].Type
	for i, step := range p.Proj {
		if step.Kind == mir.ProjLent {
			rest := p.Proj[i+1:]
			return T.HoldsBits(T.Borrowed(t)) && (len(rest) == 0 || len(rest) == 1 && rest[0].Kind == mir.ProjIndex)
		}
		t = mir.Step(T, t, step)
	}
	return false
}

// lentAlone reports whether a call needed the place alone whose part it returned, in a way
// that whoever reads the place could go around: the function was lent it for writing, and a
// cell can be reached from there.
func (ls *loans) lentAlone(b int, held mir.Stmt) bool {
	for _, block := range ls.f.Blocks {
		t := block.Term
		if int(t.Then) != b {
			continue
		}
		callee, ok := ls.yieldOf(t, held)
		if !ok {
			continue
		}
		return callee.Given.Pass == mir.PassInout && !leads(held.Base) && ls.p.Types.ReachesCell(ls.typeOf(held.Base))
	}
	return false
}
