package own

import (
	"github.com/comeback-lang/comeback/internal/mir"
)

// A deferred call that is lent a place through a borrow, as `defer more(&p.it)`, goes on with
// that place when the borrow is given another one. Where the new place lies in the one before,
// as a cursor has it that walks down a tree, `p = &p.kids[0]`, what the call does is known of
// the new place too: it changes all of it, a part of it, or nothing.

// A carried says that a statement binds a borrow to a place in the one that it had, and what a
// deferred call, which was lent something through the borrow before, has of the new place.
type carried struct {
	block   int
	stmt    int
	row     int32 // the holder of the loan, by its number
	loan    int32 // what the call has while the borrow stands where it was
	to      int32 // what it has after the statement
	through int32 // the holder by which the statement reaches the borrow, or -1
	by      int32 // the loan of the borrow that this one has then
}

// A step says that a statement binds a borrow to a place that lies some steps from the one
// which the borrow, or another one that is named with it, led to.
type step struct {
	block   int
	stmt    int
	borrow  int32
	steps   []mir.Proj
	through int32
	by      int32
}

// stepsOn returns the statements that bind a borrow to a place in the one it had.
func (ls *loans) stepsOn() []step {
	out := []step{}
	for b, block := range ls.f.Blocks {
		for j, s := range block.Stmts {
			if s.Kind != mir.StmtBorrow || s.Dest.Global || len(s.Dest.Proj) > 0 || s.Base.Global || !ls.f.Locals[s.Dest.Root].Ref {
				continue
			}
			if s.Base.Root == s.Dest.Root {
				out = append(out, step{block: b, stmt: j, borrow: s.Dest.Root, steps: s.Base.Proj, through: -1})
				continue
			}
			beyond := s.Base.Proj
			if s.Base.Leads() {
				beyond = []mir.Proj{} // the slot of a loop over a function, which leads to the borrow itself
			}
			for id, l := range ls.list {
				if l.holder != s.Base.Root || l.place.Global || l.place.Root != s.Dest.Root || l.kind == loanKeep || l.made == 0 || ls.number[l.holder] < 0 {
					continue
				}
				steps := []mir.Proj{}
				steps = append(steps, l.place.Proj...)
				steps = append(steps, beyond...)
				out = append(out, step{block: b, stmt: j, borrow: s.Dest.Root, steps: steps, through: ls.number[l.holder], by: int32(id)})
			}
		}
	}
	return out
}

// carry adds the loans that deferred calls have of a borrow after a statement which binds it to a
// place in the one it had, and returns where they begin.
func (ls *loans) carry() []carried {
	out := []carried{}
	on := ls.stepsOn()
	for id := 0; id < len(ls.list) && len(on) > 0; id++ {
		l := ls.list[id]
		if l.kind != loanKeep || !l.reach || l.literal || l.where || l.slot || l.place.Global || l.made == 0 || leads(l.place) {
			continue
		}
		for _, s := range on {
			now := mir.Place{Root: s.borrow, Proj: s.steps}
			if s.borrow != l.place.Root || leads(now) {
				continue
			}
			rest := mir.LocalPlace(s.borrow)
			switch relate(l.place, now) {
			case apart:
				continue
			case inside:
				rest.Proj = append(rest.Proj, l.place.Proj[len(now.Proj):]...)
			}
			o := carried{block: s.block, stmt: s.stmt, row: ls.number[l.holder], loan: int32(id), to: -1, through: s.through, by: s.by}
			for at, other := range ls.list {
				if other.kind == loanKeep && other.holder == l.holder && other.made == l.made && other.mut == l.mut && other.span == l.span && relate(other.place, rest) == same {
					o.to = int32(at)
				}
			}
			if o.to < 0 {
				o.to = int32(len(ls.list))
				k := l
				k.place = rest
				ls.list = append(ls.list, k)
			}
			out = append(out, o)
		}
	}
	return out
}

// carriedAt returns what deferred calls have of a borrow after a statement that binds it anew.
func (ls *loans) carriedAt(st *held, b int, j int) []carried {
	out := []carried{}
	for _, o := range ls.carries {
		if o.block == b && o.stmt == j && st.has(o.row, o.loan) && (o.through < 0 || st.has(o.through, o.by)) {
			out = append(out, o)
		}
	}
	return out
}
