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
	return at.Kind == mir.LocalParam && at.Ref && ls.p.Types.IsBorrow(at.Type)
}

// fills reports whether a statement gives a slot another borrow.
func (ls *loans) fills(s mir.Stmt) bool {
	return s.Kind == mir.StmtAssign && s.Rv == mir.RvUse && !s.Dest.Global && len(s.Dest.Proj) == 0 && ls.slot(s.Dest.Root)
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
		place := ledTo(ls.p, ls.f, lead)
		slot := ls.f.Params[lead.Slot]
		ls.list = append(ls.list, loan{kind: kindOf(T.Writes(ls.f.Locals[slot].Type)), place: place, holder: slot, span: lead.Span, led: true, entry: leads(place)})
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
	st := ls.nothing()
	for b, block := range f.Blocks {
		if !ls.reached[b] {
			continue
		}
		st.load(ls.in[b])
		for j, s := range block.Stmts {
			for _, id := range ls.made[b][j] {
				if !ls.fills(s) {
					break
				}
				set := make([]uint64, ls.words)
				ls.reach(&st, set, id)
				for _, from := range ls.origins(set) {
					l := ls.list[from]
					k, captured := at[l.place.Root]
					if l.place.Global {
						k = int(l.place.Root)
					} else if !captured {
						continue // no place that the loop leaves there (see strays)
					}
					found = ledAlso(found, ls.leadOf(at[s.Dest.Root], k, l))
				}
			}
			ls.step(&st, b, j)
		}
	}
	// What a slot was given of another one may be what that one is given in the body.
	for changed := true; changed; {
		changed = false
		for _, lead := range found {
			if lead.Global || !ls.slot(f.Params[lead.From.At]) {
				continue
			}
			for _, other := range found {
				if other.Slot != lead.From.At {
					continue
				}
				before := len(found)
				more := other
				more.Slot = lead.Slot
				if now := ledAlso(found, more); len(now) != before || !sameLeads(now, found) {
					found, changed = now, true
				}
			}
		}
	}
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
			same = same || x.Slot == y.Slot && x.Global == y.Global && x.From.At == y.From.At && x.From.Self == y.From.Self && x.Within == y.Within && len(x.From.Path) == len(y.From.Path)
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
		l := ls.list[id]
		if l.entry && !l.place.Global && l.place.Root == slot {
			continue
		}
		named := false
		for _, lead := range ls.f.Leads {
			if ls.f.Params[lead.Slot] == slot {
				rel := relate(ledTo(ls.p, ls.f, lead), l.place)
				named = named || rel == same || rel == contains
			}
		}
		if !named {
			return id
		}
	}
	return -1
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
			if passed[lead.Slot].Value.Place.Root != holder {
				continue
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

// ledYield returns what the body of a loop says of what a StmtHeld after the loop is about.
func (ls *loans) ledYield(t mir.Term, held mir.Stmt) (mir.Yield, bool) {
	if !held.Flag || t.Kind != mir.TermCall && t.Kind != mir.TermCallValue && t.Kind != mir.TermCallMethod {
		return mir.Yield{}, false
	}
	for _, h := range ls.p.HeldAfter(ls.f, t) {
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
