package own

import (
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/types"
)

// The body of a loop over a function may give a borrow of the function around the loop another place to
// refer to: `best` in `for i := range seq { best = &xs[i] }`. The borrow is handed to the body in a slot,
// which is a captured place whose type is that of a borrow (see mir.Lead).
//
// In the body a slot is a holder, as the result of a call is that lends a place. What it holds where
// the body starts is its entry loan, which says what the borrow referred to when the loop began, and
// beside that what the body itself leads the borrow to: a turn before this one may have done so. Where the
// body returns, the borrow in every slot is in use, since the next turn or the function around the loop
// goes on with it. What a slot is given lies in what the body captured, or was in a slot before.
//
// The function around the loop is told by the StmtHeld statements after the call. While the
// body runs, a write of it to a captured place breaks no loan of a slot that the body itself leads to
// that place: the check of the body saw to that.

// slot reports whether a local is a captured borrow that the body of a loop gives another place.
func (ls *loans) slot(local int32) bool {
	at := ls.f.Locals[local]
	return at.Kind == mir.LocalParam && at.Ref && ls.p.Types.Kind(at.Type) == types.KindBorrow
}

// fills reports whether a statement gives a slot another borrow.
func (ls *loans) fills(s mir.Stmt) bool {
	return s.Kind == mir.StmtAssign && s.Rv == mir.RvUse && !s.Dest.Global && len(s.Dest.Proj) == 0 && ls.slot(s.Dest.Root)
}

// ledViews returns the variables of the function around the loop that hold a view, and to which the body gives
// something else to borrow. The body has them where they are, and in no slot.
func (ls *loans) ledViews() []int32 {
	out := []int32{}
	for _, lead := range ls.f.Leads {
		p, known := ls.f.Params[lead.Slot], false
		for _, other := range out {
			known = known || other == p
		}
		if !known && ls.p.LedView(ls.f, p) {
			out = append(out, p)
		}
	}
	return out
}

// goingOn returns the slots and the ledViews: all that goes on past a turn with what the body gave it, where the turn
// ends in a block. Nothing does where the function around the loop returns then.
func (ls *loans) goingOn(b int) []int32 {
	out := ls.slots()
	if ls.f.Leaves(b) {
		return []int32{}
	}
	for _, p := range ls.ledViews() {
		out = append(out, p)
	}
	return out
}

// slots returns the slots of the function.
func (ls *loans) slots() []int32 {
	out := []int32{}
	for i := 0; i < int(ls.f.Captures) && i < len(ls.f.Params); i++ {
		if ls.slot(ls.f.Params[i]) {
			out = append(out, ls.f.Params[i])
		}
	}
	return out
}

// ledTo returns what the body of a loop leads a borrow to as a place of the body.
func ledTo(p mir.Program, f mir.Func, lead mir.Lead) mir.Place {
	place := lead.Root(f)
	viewed := !place.Global && p.Types.HoldsBorrow(f.Locals[place.Root].Type)
	for _, field := range lead.From.Path {
		place = mir.Field(place, int(field))
	}
	if viewed && !lead.From.Self {
		return mir.Lent(place)
	}
	if lead.Within {
		return elems(place)
	}
	return place
}

// ledEntries makes the loans that the slots of the function hold where it starts.
func (ls *loans) ledEntries() {
	T := ls.p.Types
	for _, slot := range ls.slots() {
		at := ls.f.Locals[slot]
		ls.list = append(ls.list, loan{kind: kindOf(T.Writes(at.Type)), place: mir.Lent(mir.LocalPlace(slot)), holder: slot, span: at.Span, entry: true})
	}
	for _, lead := range ls.f.Leads {
		if lead.Last {
			continue // no turn begins with that
		}
		place := ledTo(ls.p, ls.f, lead)
		slot := ls.f.Params[lead.Slot]
		ls.list = append(ls.list, loan{kind: kindOf(T.LentToWrite(ls.f.Locals[slot].Type)), place: place, holder: slot, span: lead.Span, led: true, entry: leads(place)})
	}
}

// Leads returns what the body of a loop leads the borrows to that it is handed in slots, in the order of
// the slots and then of what it captured. It returns beside it the slots that the body writes through
// before it leads them elsewhere.
func Leads(p mir.Program, f mir.Func) ([]mir.Lead, []int32) {
	ls := borrows(p, f)
	found, through := []mir.Lead{}, []int32{}
	if len(ls.list) == 0 {
		return found, through
	}
	at := map[int32]int{}
	for i := 0; i < int(f.Captures); i++ {
		at[f.Params[i]] = i
	}
	leaves, bound := ls.leaves()
	st := ls.nothing()
	// leadsTo adds what the origins of some loans say of a slot.
	leadsTo := func(slot int, set []uint64, last bool, returns bool) {
		for _, from := range ls.origins(set) {
			l := ls.list[from]
			k, captured := at[l.place.Root]
			if l.place.Global {
				k = int(l.place.Root)
			} else if !captured {
				continue // no place that the loop leaves there (see strays)
			}
			lead := ls.leadOf(slot, k, l)
			lead.Last, lead.Returns = last, returns
			found = ledAlso(found, lead)
		}
	}
	for b, block := range f.Blocks {
		if !ls.reached[b] {
			continue
		}
		st.load(ls.in[b])
		for j, s := range block.Stmts {
			for _, id := range ls.made[b][j] {
				to := ls.list[id].holder
				if !ls.fills(s) && !p.LedView(f, to) {
					continue
				}
				set := make([]uint64, ls.words)
				ls.reach(&st, set, id)
				last := !f.GoesOnWith(b, j, to)
				leadsTo(at[to], set, last, last && f.LeavesOnly(b))
			}
			ls.step(&st, b, j)
		}
		if len(leaves) == 0 || !leaves[b] {
			continue
		}
		// The function around the loop returns from here, and the body puts no borrow back into its slot. The calls
		// that it put off may use one all the same, as it is by now. And what the body writes to there, it has
		// to know from its start that a borrow may lead to it.
		for h, local := range ls.holders {
			if !bound[h] {
				continue
			}
			k := mir.BoundTo(f, local)
			set := make([]uint64, ls.words)
			for i := range set {
				set[i] = st.word(int32(h), i)
			}
			leadsTo(k, set, true, true)
		}
	}
	found = ls.ledOnward(found)
	for i, l := range ls.list {
		if k, slot := at[l.holder]; slot && l.entry && ls.slot(l.holder) && p.Types.Writes(f.Locals[l.holder].Type) && ls.wrote[i].within {
			through = append(through, int32(k))
		}
	}
	out := []mir.Lead{}
	for slot := 0; slot < int(f.Captures); slot++ {
		for k := 0; k < int(f.Captures); k++ {
			for _, lead := range found {
				if lead.Slot == slot && !lead.Global && lead.From.At == k && k != slot {
					out = append(out, lead)
				}
			}
		}
		for g := range p.Globals {
			for _, lead := range found {
				if lead.Slot == slot && lead.Global && lead.From.At == g {
					out = append(out, lead)
				}
			}
		}
	}
	return out, through
}

// ledOnward adds to a list what follows from it: what a slot was given of another one may be what that one is given in
// the body.
func (ls *loans) ledOnward(found []mir.Lead) []mir.Lead {
	for changed := true; changed; {
		changed = false
		for _, lead := range found {
			if lead.Global {
				continue
			}
			if from := ls.f.Params[lead.From.At]; !ls.slot(from) && !ls.p.LedView(ls.f, from) {
				continue
			}
			for _, other := range found {
				if other.Slot != lead.From.At || other.Last {
					continue
				}
				before := len(found)
				more := other
				more.Slot, more.Last, more.Returns = lead.Slot, lead.Last, lead.Returns
				if now := ledAlso(found, more); len(now) != before || !sameLeads(now, found) {
					found, changed = now, true
				}
			}
		}
	}
	return found
}

// Clashing returns the Leads of the body of a loop with a mark at each that is made in the last turn alone, where the body
// could not have the borrow lead there from its start (mir.Lead.Clashes). It is asked once the body says what it lends the
// calls that it puts off. The body is not held to that itself: only the function around the loop knows whether
// the borrow led there before (see ledThere). Several borrows may have led to such places before, so the leads without
// the mark are fine together, with all that follows from them in the turns after the first. A borrow that a call of the
// body undoes only where it led there before (see Undone) is one with the mark.
func Clashing(p mir.Program, f mir.Func) []mir.Lead {
	leads, lends := f.Leads, f.Lends
	asked, last := []bool{}, false
	for _, lead := range leads {
		// What the function around the loop returns is empty whenever a turn begins.
		one := lead.Last && !f.Locals[f.Params[lead.Slot]].Out
		asked, last = append(asked, one), last || one
	}
	if !last {
		return leads
	}
	known, undone := broken(p, f), Undone(p, f)
	begun := make([]bool, len(leads)) // those that the body may begin with
	out := []mir.Lead{}
	for i, lead := range leads {
		if asked[i] {
			from := []mir.Lead{}
			for k, other := range leads {
				other.Last = other.Last && k != i && !begun[k]
				from = append(from, other)
			}
			f.Leads, f.Lends = leads, lends
			ls := borrows(p, f)
			f.Leads = ls.ledOnward(from)
			f.Lends = f.LendsOnward()
			begun[i] = broken(p, f) == known && (holdsLocal(undone, int32(lead.Slot)) || !holdsLocal(Undone(p, f), int32(lead.Slot)))
			lead.Clashes = !begun[i]
		}
		out = append(out, lead)
	}
	return out
}

// broken returns how many loans a function breaks. What the body of a loop leads a slot to that it does not say is not
// counted: it says that of the body as it is (see Clashing).
func broken(p mir.Program, f mir.Func) int {
	ls, n := borrows(p, f), 0
	for _, x := range ls.check(naming{}) {
		if x.kind != clashForeign {
			n++
		}
	}
	return n
}

// writtenThrough reports whether the body of a loop writes what a slot leads to when a turn begins, for the
// slot that the body captured as number k.
func (ls *loans) writtenThrough(body int32, k int) bool {
	if body < 0 || int(body) >= len(ls.p.Funcs) {
		return false
	}
	for _, slot := range ls.p.Funcs[body].Through {
		if int(slot) == k {
			return true
		}
	}
	return false
}

// onlyLed reports whether a loan is that of a slot which a position hands to the body of a loop, and the
// body writes nothing that the slot leads to then: calling the body is no write there.
func (ls *loans) onlyLed(b int, j int, l loan) bool {
	s, ok := ls.stmtAt(b, j)
	if !ok || s.Kind != mir.StmtAssign || s.Rv != mir.RvClosure || l.place.Global || !ls.p.Types.IsBorrow(ls.f.Locals[l.place.Root].Type) {
		return false
	}
	for k, arg := range s.Passed() {
		if o := arg.Value; o.Reads() && !o.Place.Global && o.Place.Root == l.place.Root {
			return !ls.writtenThrough(s.Func, k)
		}
	}
	return false
}

// leadOf returns the lead of a slot to the place of a loan, which is one of what was captured as number k, or of
// the package variable with that number.
func (ls *loans) leadOf(slot int, k int, l loan) mir.Lead {
	lead := mir.Lead{Slot: slot, From: types.Source{At: k, Path: []int32{}, Only: []int32{}}, Global: l.place.Global, Span: l.span}
	if leads(l.place) {
		return lead // what a slot or a view was lent
	}
	t := mir.RootType(ls.p, ls.f, l.place)
	lead.From.Self = ls.p.Types.HoldsBorrow(t)
	for _, step := range l.place.Proj {
		if step.Kind != mir.ProjField || ls.p.Types.Under(t) == types.KindMap {
			lead.Within = step.Kind == mir.ProjIndex && ls.p.Types.Under(t) == types.KindSlice && !lead.From.Self
			break
		}
		lead.From.Path = append(lead.From.Path, step.Field)
		t = mir.Step(ls.p.Types, t, step)
	}
	return lead
}

// ledAlso adds a lead to a list. There is one for each slot and each captured place: two of them become
// one for the part of the place that both lie in.
func ledAlso(list []mir.Lead, more mir.Lead) []mir.Lead {
	out := []mir.Lead{}
	for _, lead := range list {
		if lead.Slot != more.Slot || lead.Global != more.Global || lead.From.At != more.From.At || lead.From.Self != more.From.Self {
			out = append(out, lead)
			continue
		}
		path := []int32{}
		for i := 0; i < len(lead.From.Path) && i < len(more.From.Path) && lead.From.Path[i] == more.From.Path[i]; i++ {
			path = append(path, lead.From.Path[i])
		}
		more.Within = lead.Within && more.Within && len(path) == len(lead.From.Path) && len(path) == len(more.From.Path)
		more.From.Path = path
		more.Last, more.Returns = lead.Last && more.Last, lead.Returns && more.Returns
		if lead.Span.Start < more.Span.Start || more.Span.End == more.Span.Start {
			more.Span = lead.Span
		}
	}
	out = append(out, more)
	return out
}

// sameLeads reports whether two lists say the same, whatever the order.
func sameLeads(a []mir.Lead, b []mir.Lead) bool {
	if len(a) != len(b) {
		return false
	}
	for _, x := range a {
		same := false
		for _, y := range b {
			same = same || x.Slot == y.Slot && x.Global == y.Global && x.From.At == y.From.At && x.From.Self == y.From.Self && x.Within == y.Within && x.Last == y.Last && x.Returns == y.Returns && x.Clashes == y.Clashes && len(x.From.Path) == len(y.From.Path)
		}
		if !same {
			return false
		}
	}
	return true
}

// strays returns the loan of what a slot is given that the function around the loop cannot go on with: a
// place of the body itself, or one that the Leads of the body do not name. It returns -1 where
// there is none.
func (ls *loans) strays(slot int32, set []uint64) int32 {
	for _, id := range ls.origins(set) {
		if !ls.saysOf(slot, id) {
			return id
		}
	}
	return -1
}

// saysOf reports whether a loan is of what a slot, or a variable that holds a view, referred to when the turn began,
// or of a place that the body of the loop says it leads that to.
func (ls *loans) saysOf(slot int32, id int32) bool {
	l := ls.list[id]
	if l.entry && !l.place.Global && l.place.Root == slot {
		return true
	}
	for _, lead := range ls.f.Leads {
		if ls.f.Params[lead.Slot] != slot {
			continue
		}
		if rel := relate(ledTo(ls.p, ls.f, lead), l.place); rel == same || rel == contains {
			return true
		}
	}
	return false
}

// leaves returns the blocks in which the body of a loop ends its turn and the function around the loop returns, and
// the holders of the body that are bound to what a slot leads to. See Leads.
func (ls *loans) leaves() ([]bool, []bool) {
	blocks, bound := []bool{}, []bool{}
	if !ls.f.Loop {
		return blocks, bound
	}
	for _, local := range ls.holders {
		k := mir.BoundTo(ls.f, local)
		bound = append(bound, k >= 0 && ls.slot(ls.f.Params[k]))
	}
	for b, block := range ls.f.Blocks {
		blocks = append(blocks, block.Term.Kind == mir.TermReturn && ls.f.Leaves(b))
	}
	return blocks, bound
}

// ledThere reports whether a loan that an access of the body of a loop breaks is held by slots alone of
// all that is in use then, and the body leads each of these to the place that the loan is of. The
// statement at the position makes the function value that the body is.
func (ls *loans) ledThere(full *held, later []bool, defs []int32, accs []access, a access, id int32, b int, j int) bool {
	s, ok := ls.stmtAt(b, j)
	if !ok || s.Kind != mir.StmtAssign || s.Rv != mir.RvClosure || !a.captured || len(ls.p.Funcs[s.Func].Leads) == 0 {
		return false
	}
	body, passed := ls.p.Funcs[s.Func], s.Passed()
	covered := func(holder int32) bool {
		for _, lead := range body.Leads {
			if passed[lead.Slot].Value.Place.Root != holder || lead.Clashes {
				continue // or the body may not be begun with the borrow there
			}
			from := lead.Root(body)
			if !lead.Global {
				from = passed[lead.From.At].Value.Place
			}
			for _, field := range lead.From.Path {
				from = mir.Field(from, int(field))
			}
			if rel := relate(from, ls.list[id].place); rel == same || rel == contains {
				return true
			}
		}
		return false
	}
	used := map[int32]bool{}
	for _, other := range accs {
		if h := ls.used(other); h >= 0 {
			used[h] = true
		}
	}
	for _, row := range full.some {
		h := ls.owner[row]
		given := false
		for _, d := range defs {
			given = given || d == ls.holders[h]
		}
		if full.word(row, int(id)/64)&(uint64(1)<<(uint(id)%64)) == 0 || !used[h] && (!later[h] || given) {
			continue
		}
		if !covered(ls.holders[h]) {
			return false
		}
	}
	return true
}

// ledWhileKept adds the views that the body of a loop gives something else to borrow which it changes as well, while a
// deferred call waits that reaches the view where it is. A panic may leave the loop between the two, and the call would
// read what is gone. The body knows nothing of the call, so it is refused where the loop begins.
func (ls *loans) ledWhileKept(found []clash, full *held, later []bool, b int, j int) []clash {
	s, ok := ls.stmtAt(b, j)
	if !ok || s.Kind != mir.StmtAssign || s.Rv != mir.RvClosure || !ls.p.Funcs[s.Func].Loop {
		return found
	}
	body, passed, told := ls.p.Funcs[s.Func], s.Passed(), map[int]bool{}
	for _, lead := range body.Leads {
		if told[lead.Slot] || !ls.p.LedView(body, body.Params[lead.Slot]) {
			continue
		}
		at := passed[lead.Slot].Value.Place
		changed, before, is := ls.changedBy(body, passed, lead, full)
		if !is {
			continue
		}
		for id, l := range ls.list {
			row := ls.number[l.holder]
			if l.kind != loanKeep || !full.has(row, int32(id)) || !later[row] || relate(l.place, at) == apart {
				continue
			}
			told[lead.Slot] = true
			c := clash{kind: clashLoan, acc: access{place: at, how: accWrite, span: lead.Span}, other: access{place: changed, how: accWrite, span: lead.Span}, loan: int32(id), block: int32(b), stmt: int32(j), user: -1, led: true, before: before}
			c.use, c.user, c.unwinds = ls.next(full, later, []int32{}, int32(id), b, j)
			found = append(found, c)
			break
		}
	}
	return found
}

// changedBy returns what the body of a loop changes of what it leads a view to. Where that is what another view or
// borrow of the function around the loop referred to when the loop began, it is that which counts, and not the view. A
// package variable that a body reaches by its name is changed by nothing: in an `init` function it is captured. It
// returns the number of the loan as well, from 1, by which the other one referred to that.
func (ls *loans) changedBy(body mir.Func, passed []mir.Arg, lead mir.Lead, full *held) (mir.Place, int32, bool) {
	if lead.Global {
		return lead.Root(body), 0, false
	}
	from, given := passed[lead.From.At].Value.Place, body.Params[lead.From.At]
	if lead.From.Self || !ls.p.Types.HoldsBorrow(body.Locals[given].Type) {
		return from, 0, passed[lead.From.At].Pass == mir.PassInout
	}
	row := ls.number[from.Root]
	for id, l := range ls.list {
		if row < 0 || !full.has(row, int32(id)) {
			continue
		}
		for _, arg := range passed {
			if arg.Pass == mir.PassInout && relate(arg.Value.Place, l.place) != apart {
				return l.place, int32(id) + 1, true
			}
		}
	}
	return from, 0, false
}

// ledYield returns what the body of a loop says of what a StmtHeld after the loop is about.
func (ls *loans) ledYield(t mir.Term, held mir.Stmt) (mir.Yield, bool) {
	if !held.Flag || t.Kind != mir.TermCall && t.Kind != mir.TermCallValue && t.Kind != mir.TermCallMethod {
		return mir.Yield{}, false
	}
	said := ls.p.HeldAfter(ls.f, t)
	said = append(said, ls.p.HeldReturning(ls.f, t)...)
	for _, h := range said {
		if !h.Adds || relate(h.Dest, held.Dest) != same {
			continue
		}
		for _, y := range h.From {
			if relate(y.Named(), held.Base) == same {
				return y, true
			}
		}
	}
	return mir.Yield{}, false
}

// ledSpan returns where the body gives a slot what a statement at the end of a turn puts there: the last
// borrow of a place of the program that led to it.
func (ls *loans) ledSpan(id int32, at source.Span) source.Span {
	if l := ls.list[id]; l.span.End > l.span.Start {
		return l.span
	}
	return at
}
