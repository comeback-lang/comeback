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
		at, place := ls.f.Locals[slot], mir.Lent(mir.LocalPlace(slot))
		ls.list = append(ls.list, loan{kind: kindOf(T.Writes(at.Type)), place: place, holder: slot, span: at.Span, entry: true})
		if ls.beside[ls.number[slot]] >= 0 {
			ls.list = append(ls.list, loan{kind: loanShared, place: mir.Lent(place), holder: slot, span: at.Span, entry: true, second: true})
		}
	}
	for _, lead := range ls.f.Leads {
		if lead.Last {
			continue // no turn begins with that
		}
		place := ledTo(ls.p, ls.f, lead)
		slot := ls.f.Params[lead.Slot]
		views := ls.beside[ls.number[slot]] >= 0 && ls.slot(slot)
		if !views || !lead.Behind {
			ls.list = append(ls.list, loan{kind: kindOf(T.LentToWrite(ls.f.Locals[slot].Type)), place: place, holder: slot, span: lead.Span, led: true, entry: leads(place)})
		}
		if views {
			// What the views there borrow: of a variable that holds one, all that the variable does. What the view
			// behind the slot borrows it does by itself, and may have views in it that borrow further things.
			if lead.Behind {
				ls.list = append(ls.list, loan{kind: loanShared, place: place, holder: slot, span: lead.Span, led: true, entry: leads(place), second: true})
			}
			if ls.slot(place.Root) || !leads(place) && T.HoldsBorrow(mir.PlaceType(ls.p, ls.f, place)) {
				place = mir.Lent(place)
			} else if lead.Behind {
				continue
			}
			ls.list = append(ls.list, loan{kind: loanShared, place: place, holder: slot, span: lead.Span, led: true, entry: leads(place), second: true})
		}
	}
}

// mayBe reports whether a borrow of a view of the given type may lead to a place that the body of a loop leads it to, or into
// it. The body names with the place what the view there borrows as well, and that may be bytes.
func (ls *loans) mayBe(place mir.Place, view types.Type) bool {
	T := ls.p.Types
	if place.Global || ls.slot(place.Root) {
		return true
	}
	if leads(place) {
		return T.MayLend(ls.f.Locals[place.Root].Type, view, false)
	}
	return T.MayLend(mir.PlaceType(ls.p, ls.f, place), view, true)
}

// neverThere reports whether a slot of views cannot be led itself to the place of a lead, which is what the view there borrows.
func (ls *loans) neverThere(lead mir.Lead) bool {
	T := ls.p.Types
	return ls.p.OfViews(ls.f, lead.Slot) && (ls.p.NeverThere(ls.f, lead) || !ls.mayBe(ledTo(ls.p, ls.f, lead), T.Elem(T.Borrowed(ls.f.Locals[ls.f.Params[lead.Slot]].Type))))
}

// put returns what a slot is given by the statement that fills it: where it is led, and what the views there borrow. The two
// are told apart where the borrow is one of what a variable of the body leads to, as it is at the end of a turn. Elsewhere
// both may be anything that the slot is given.
func (ls *loans) put(st *held, b int, j int) ([]uint64, []uint64) {
	first, second := make([]uint64, ls.words), make([]uint64, ls.words)
	from := ls.f.Blocks[b].Stmts[j].A.Place
	for i := j - 1; i >= 0 && !from.Global && len(from.Proj) == 0; i-- {
		made := ls.f.Blocks[b].Stmts[i]
		if made.Dest.Global || made.Dest.Root != from.Root {
			continue
		}
		if made.Kind != mir.StmtBorrow || len(made.Dest.Proj) > 0 || made.Base.Global {
			break
		}
		h := ls.number[made.Base.Root]
		if h < 0 || ls.beside[h] < 0 || ls.f.Locals[made.Base.Root].Kind == mir.LocalParam {
			break
		}
		behind := false
		for _, step := range made.Base.Proj {
			behind = behind || step.Kind == mir.ProjLent
		}
		for w := range first {
			first[w], second[w] = st.word(h, w), st.word(ls.beside[h], w)
			if behind {
				first[w] = second[w]
			}
		}
		return first, second
	}
	for _, id := range ls.made[b][j] {
		ls.reach(st, first, id)
	}
	if ls.beside[ls.number[ls.f.Blocks[b].Stmts[j].Dest.Root]] >= 0 {
		second = []uint64{}
		second = append(second, first...)
	}
	return first, second
}

// behindLed reports whether a loan is of what the view borrowed to which a slot led when the turn began. The body does not
// know which view that is, and has no name for it, so it can give that to nothing that goes on past the turn, but for the
// view itself (see mir.FromItself).
func (ls *loans) behindLed(id int32) bool {
	l := ls.list[id]
	return l.entry && !l.place.Global && len(l.place.Proj) == 2 && ls.slot(l.place.Root) && leads(l.place)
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
	// leadsTo adds what the origins of some loans say of a slot, or, with behind, of the views that it is led to.
	leadsTo := func(slot int, set []uint64, behind bool, last bool, returns bool) {
		for _, from := range ls.origins(set) {
			l := ls.list[from]
			if ls.behindLed(from) {
				continue // which cannot be said (see strays), and goes with the view where the slot is led to that
			}
			k, captured := at[l.place.Root]
			if l.place.Global {
				k = int(l.place.Root)
			} else if !captured {
				continue // no place that the loop leaves there (see strays)
			}
			lead := ls.leadOf(slot, k, l)
			lead.Last, lead.Returns = last, returns
			lead.Behind = behind || ls.neverThere(lead)
			found = ledAlso(found, lead)
		}
	}
	for b, block := range f.Blocks {
		if !ls.reached[b] {
			continue
		}
		st.load(ls.in[b])
		for j, s := range block.Stmts {
			if to := s.Dest.Root; ls.fills(s) {
				last := !f.GoesOnWith(b, j, to)
				first, second := ls.put(&st, b, j)
				leadsTo(at[to], first, false, last, last && f.LeavesOnly(b))
				leadsTo(at[to], second, true, last, last && f.LeavesOnly(b))
			}
			for _, id := range ls.made[b][j] {
				to := ls.list[id].holder
				if ls.fills(s) || !p.LedView(f, to) {
					continue
				}
				set := make([]uint64, ls.words)
				ls.reach(&st, set, id)
				last := !f.GoesOnWith(b, j, to)
				leadsTo(at[to], set, false, last, last && f.LeavesOnly(b))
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
			set, views := make([]uint64, ls.words), make([]uint64, ls.words)
			for i := range set {
				set[i] = st.word(int32(h), i)
				if ls.beside[h] >= 0 {
					views[i] = st.word(ls.beside[h], i)
				}
			}
			leadsTo(k, set, false, true, true)
			leadsTo(k, views, true, true, true)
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
			if lead.From.Self && !ls.p.Types.HoldsBorrow(mir.PlaceType(ls.p, ls.f, ledTo(ls.p, ls.f, lead))) {
				continue // a part of the view that is its own, and borrows nothing
			}
			for _, other := range found {
				if other.Slot != lead.From.At || other.Last {
					continue
				}
				for _, more := range ls.p.Onward(ls.f, lead, other) {
					more.Behind = more.Behind || ls.neverThere(more)
					if now := ledAlso(found, more); len(now) != len(found) || !sameLeads(now, found) {
						found, changed = now, true
					}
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
	asked := []int{}
	for i, lead := range f.Leads {
		// What the function around the loop returns is empty whenever a turn begins.
		if lead.Last && !f.Locals[f.Params[lead.Slot]].Out {
			asked = append(asked, i)
		}
	}
	if len(asked) == 0 {
		return f.Leads
	}
	as := borrows(p, f)
	begun := as.beginning(make([]bool, len(f.Leads)), asked, len(asked)/8, as.broken(), as.undone())
	out := []mir.Lead{}
	out = append(out, f.Leads...)
	for _, i := range asked {
		out[i].Clashes = !begun[i]
	}
	return out
}

// beginning adds to the leads that the body of a loop may begin with those of a group that go with them. More leads never
// break less, so what is fine together is fine one by one: a group is asked at once, and in parts only where one of them does
// not go with the ones before it. A part with no more than a few is asked one by one then, since each question costs a pass
// over the body, and where nothing goes with anything the halves of halves would only be asked in vain.
func (ls *loans) beginning(begun []bool, group []int, few int, known int, undone []int32) []bool {
	with := []bool{}
	with = append(with, begun...)
	for _, i := range group {
		with[i] = true
	}
	if ls.beginsWith(with, known, undone) {
		return with
	}
	if len(group) == 1 {
		return begun
	}
	if len(group) <= few {
		for _, i := range group {
			begun = ls.beginning(begun, []int{i}, few, known, undone)
		}
		return begun
	}
	first, second := []int{}, []int{}
	for k, i := range group {
		if k < len(group)/2 {
			first = append(first, i)
		} else {
			second = append(second, i)
		}
	}
	return ls.beginning(ls.beginning(begun, first, few, known, undone), second, few, known, undone)
}

// beginsWith reports whether the body of a loop may begin with its borrows where the chosen leads have them: that breaks no
// more loans than the known ones, and no call of the body undoes a borrow that it does not undo without them, one of the leads
// or one that is given what they lead to.
func (ls *loans) beginsWith(chosen []bool, known int, undone []int32) bool {
	from := []mir.Lead{}
	for k, lead := range ls.f.Leads {
		lead.Last = lead.Last && !chosen[k]
		from = append(from, lead)
	}
	f := ls.f
	f.Leads = ls.ledOnward(from)
	f.Lends = f.LendsOnward()
	begun := borrows(ls.p, f)
	if begun.broken() != known {
		return false
	}
	for _, slot := range begun.undone() {
		if !holdsLocal(undone, slot) {
			return false
		}
	}
	return true
}

// broken returns how many loans a function breaks. What the body of a loop leads a slot to that it does not say is not
// counted: it says that of the body as it is (see Clashing).
func (ls *loans) broken() int {
	n := 0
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

// ledAlso adds a lead to a list. There is one for each slot and each captured place, and one more for the views behind the
// slot: two of them become one for the part of the place that both lie in.
func ledAlso(list []mir.Lead, more mir.Lead) []mir.Lead {
	out := []mir.Lead{}
	for _, lead := range list {
		if lead.Slot != more.Slot || lead.Global != more.Global || lead.From.At != more.From.At || lead.From.Self != more.From.Self || lead.Behind != more.Behind {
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
			same = same || x.Slot == y.Slot && x.Global == y.Global && x.From.At == y.From.At && x.From.Self == y.From.Self && x.Behind == y.Behind && x.Within == y.Within && x.Last == y.Last && x.Returns == y.Returns && x.Clashes == y.Clashes && len(x.From.Path) == len(y.From.Path)
		}
		if !same {
			return false
		}
	}
	return true
}

// strays returns the loan of what a slot is given that the function around the loop cannot go on with: a
// place of the body itself, or one that the Leads of the body do not name. It returns -1 where
// there is none. With second it is asked of what the views borrow to which the slot is led: that goes with the views.
func (ls *loans) strays(slot int32, set []uint64, second bool) int32 {
	for _, id := range ls.origins(set) {
		if ls.behindLed(id) && (second || !ls.mayHave(ls.list[id].place.Root, slot)) {
			continue
		}
		if !ls.saysOf(slot, id, second) {
			return id
		}
	}
	return -1
}

// mayHave reports whether what the view behind one slot borrows may be, or have in it, what the other slot leads to. A slot
// of a view that the body has back from a loop of its own holds what the views there borrow among its places too, and that
// is asked of what it holds of the views.
func (ls *loans) mayHave(from int32, to int32) bool {
	T := ls.p.Types
	if ls.beside[ls.number[to]] < 0 {
		return true
	}
	return T.MayLend(T.Elem(T.Borrowed(ls.f.Locals[from].Type)), T.Elem(T.Borrowed(ls.f.Locals[to].Type)), false)
}

// leftWith adds what goes on past a turn that ends in a block, a variable of the function around the loop or its result,
// with what the view borrowed behind a slot. It is looked for in what these hold by then, whichever way they were given it.
func (ls *loans) leftWith(found []clash, st *held, b int, j int) []clash {
	for _, p := range ls.f.Params[:ls.f.Captures] {
		h := ls.number[p]
		if h < 0 || !ls.p.LedView(ls.f, p) {
			continue // a slot is given all by one statement at the end (see strays)
		}
		set := make([]uint64, ls.words)
		for w := range set {
			set[w] = st.word(h, w)
		}
		for _, id := range ls.origins(set) {
			if ls.behindLed(id) {
				found = append(found, clash{kind: clashForeign, acc: access{place: ls.list[id].place, span: ls.givenAt(h, id)}, loan: id, block: int32(b), stmt: int32(j), user: p, given: mir.LocalPlace(p), held: -1})
				break
			}
		}
	}
	return found
}

// givenAt returns where a holder is first given what a loan is of.
func (ls *loans) givenAt(h int32, id int32) source.Span {
	st := ls.nothing()
	for b, block := range ls.f.Blocks {
		if !ls.reached[b] {
			continue
		}
		st.load(ls.in[b])
		for j, s := range block.Stmts {
			before := st.has(h, id)
			ls.step(&st, b, j)
			if !before && st.has(h, id) && s.Span.End > s.Span.Start {
				return s.Span
			}
		}
	}
	return ls.f.Span
}

// saysOf reports whether a loan is of what a slot, or a variable that holds a view, referred to when the turn began,
// or of a place that the body of the loop says it leads that to. With behind it is asked of what the views borrow to which
// the slot is led. A slot that the body has back from a loop of its own has that among its places too.
func (ls *loans) saysOf(slot int32, id int32, behind bool) bool {
	l := ls.list[id]
	if ls.behindLed(id) {
		return false
	}
	if l.entry && !l.place.Global && l.place.Root == slot {
		return true
	}
	for _, lead := range ls.f.Leads {
		if ls.f.Params[lead.Slot] != slot {
			continue
		}
		place := ledTo(ls.p, ls.f, lead)
		if behind && !lead.Behind && !leads(place) {
			place = mir.Lent(place) // what lies there is borrowed by the views there, and not the place
		}
		if rel := relate(place, l.place); (rel == same || rel == contains) && (behind || !lead.Behind || ls.neverThere(lead)) {
			return true
		}
		if l.led && l.second && lead.From.Self {
			// What the view there borrowed when the turn began goes with the place.
			if rel := relate(mir.Lent(place), l.place); rel == same || rel == contains {
				return true
			}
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
	T, body, passed := ls.p.Types, ls.p.Funcs[s.Func], s.Passed()
	covered := func(holder int32, second bool) bool {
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
			at := lead.Root(body)
			if !at.Global && !lead.From.Self && T.HoldsBorrow(body.Locals[at.Root].Type) {
				from = mir.Lent(from) // what the variable borrows, and nothing of its own
			}
			if h := ls.number[holder]; h >= 0 && ls.beside[h] >= 0 && T.IsBorrow(ls.f.Locals[holder].Type) {
				// A turn begins with the borrow at the place, and beside it with what the views there borrow (see
				// ledEntries): each is asked for itself.
				if !second && lead.Behind {
					continue
				}
				if second && !lead.Behind && (!at.Global && T.IsBorrow(body.Locals[at.Root].Type) || !leads(from) && T.HoldsBorrow(mir.PlaceType(ls.p, ls.f, from))) {
					from = mir.Lent(from)
				}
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
		if !covered(ls.holders[h], row == ls.beside[h]) {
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

// ledWhileCaptured adds the borrows and the windows that the body of a loop gives another place while a function literal has
// them, which the body uses or the function that is looped over calls. The literal goes on with the place that it captured,
// where Go's literal sees the variable. A literal that is used behind the loop alone is met where the borrow comes back.
func (ls *loans) ledWhileCaptured(found []clash, full *held, later []bool, b int, j int) []clash {
	s, ok := ls.stmtAt(b, j)
	if !ok || s.Kind != mir.StmtAssign || s.Rv != mir.RvClosure || !ls.p.Funcs[s.Func].Loop {
		return found
	}
	body := ls.p.Funcs[s.Func]
	for k, arg := range s.Passed() {
		at, span := ls.inSlot(arg.Value.Place, b, j)
		if at < 0 {
			continue
		}
		for _, lead := range body.Leads {
			// The body may also lead it on from where it is alone, as `w = &w[1:]` does.
			if lead.Slot == k {
				span = lead.Span
				break
			}
		}
		told := false
		for id, l := range ls.list {
			if l.via != viaClosure || l.loop || l.place.Global || l.place.Root != at || !ls.f.Locals[at].Ref && !l.where {
				continue
			}
			use, user, behind := ls.duringLoop(s, k, full, int32(id), b)
			if general := ls.handedWhole(found, arg.Value.Place.Root, int32(id), b); general >= 0 {
				if user < 0 {
					// The literal is done by then, and one of the two writes: both have the place while the loop runs.
					use, user = ls.capturedBy(s, full, int32(id))
					behind = mir.BehindDone
				}
				if user >= 0 {
					found = without(found, general)
				}
			}
			if user < 0 {
				continue
			}
			found = append(found, clash{kind: clashLoan, acc: access{place: mir.LocalPlace(at), how: accWrite, span: span}, loan: int32(id), block: int32(b), stmt: int32(j), use: use, user: user, again: ls.f.Locals[at].Ref, turned: true, behind: behind})
			told = true
			break
		}
		if use, is := ls.rangedOver(b, at); is && !told {
			found = append(found, clash{kind: clashRanged, acc: access{place: mir.LocalPlace(at), how: accWrite, span: span}, loan: -1, block: int32(b), stmt: int32(j), use: use, user: -1})
		}
	}
	return found
}

// handedWhole returns the number of a clash of a block, or -1: that a borrow or a window is lent to the body of a loop, in a
// slot, while a loan of what it leads to is in use.
func (ls *loans) handedWhole(found []clash, slot int32, id int32, b int) int {
	for i, x := range found {
		if x.kind != clashLoan || x.loan != id || x.block != int32(b) || x.turned {
			continue
		}
		if s, ok := ls.stmtAt(b, int(x.stmt)); ok && s.Kind == mir.StmtBorrow && !s.Dest.Global && s.Dest.Root == slot {
			return i
		}
	}
	return -1
}

// without returns a list of clashes that one of them is left out of.
func without(found []clash, at int) []clash {
	out := []clash{}
	for i, x := range found {
		if i != at {
			out = append(out, x)
		}
	}
	return out
}

// capturedBy returns the function value with a loan that the body of a loop has captured, and where the body uses it first.
func (ls *loans) capturedBy(body mir.Stmt, full *held, id int32) (source.Span, int32) {
	for _, arg := range body.Passed() {
		if o := arg.Value; o.Reads() && !o.Place.Global {
			if row := ls.number[o.Place.Root]; row >= 0 && full.has(row, id) {
				return o.Span, o.Place.Root
			}
		}
	}
	return source.Span{}, -1
}

// rangedOver reports whether the call that ends a block, which a loop over a function is, calls a function literal that the
// range clause itself writes and that captures a variable, and where the literal uses the variable. No function value is made
// of such a literal, so it holds no loan.
func (ls *loans) rangedOver(b int, local int32) (source.Span, bool) {
	t := ls.f.Blocks[b].Term
	if t.Kind != mir.TermCall || t.Func < 0 || int(t.Func) >= len(ls.p.Funcs) {
		return source.Span{}, false
	}
	for i, arg := range t.Args {
		if o := arg.Value; i < int(ls.p.Funcs[t.Func].Captures) && o.Reads() && !o.Place.Global && o.Place.Root == local {
			return pick(o, t.Span), true
		}
	}
	return source.Span{}, false
}

// inSlot returns the variable whose borrow or window stands in a slot that the body of a loop is handed at a position, or
// -1 where the place is none, and where the body gives it another place first.
func (ls *loans) inSlot(slot mir.Place, b int, j int) (int32, source.Span) {
	if slot.Global || ls.f.Locals[slot.Root].Kind != mir.LocalTemp || !ls.p.Types.IsBorrow(ls.f.Locals[slot.Root].Type) {
		return -1, source.Span{}
	}
	for k := j - 1; k >= 0; k-- {
		s := ls.f.Blocks[b].Stmts[k]
		if s.Kind == mir.StmtBorrow && !s.Dest.Global && !s.Base.Global && s.Dest.Root == slot.Root {
			return s.Base.Root, s.Span
		}
	}
	return -1, source.Span{}
}

// duringLoop finds a function value with a loan that is used while a loop over a function runs, and where: by the body,
// which has captured it and is not done with it when it gives the slot another borrow, or by the call that the loop is. It says
// what the body does with it then.
func (ls *loans) duringLoop(body mir.Stmt, slot int, full *held, id int32, b int) (source.Span, int32, mir.Behind) {
	for i, arg := range body.Passed() {
		if o := arg.Value; o.Reads() && !o.Place.Global {
			if row := ls.number[o.Place.Root]; row >= 0 && full.has(row, id) {
				switch behind, at := ls.p.UsedBehind(body.Func, i, slot); behind {
				case mir.BehindNothing:
				case mir.BehindTurn:
					return o.Span, o.Place.Root, behind
				default:
					return at, o.Place.Root, behind
				}
			}
		}
	}
	for _, a := range ls.accesses(b, len(ls.f.Blocks[b].Stmts)) {
		if h := ls.used(a); h >= 0 && !a.place.Global && full.has(ls.number[a.place.Root], id) {
			return a.span, a.place.Root, mir.BehindNothing
		}
	}
	return source.Span{}, -1, mir.BehindNothing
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
			if y.Behind == held.Behind && relate(y.Named(), held.Base) == same {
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
