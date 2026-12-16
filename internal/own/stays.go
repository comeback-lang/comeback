package own

import (
	"github.com/comeback-lang/comeback/internal/mir"
)

// A Point is a place in a function: before a statement of a block, or before its
// terminator.
type Point struct {
	Block int32
	Stmt  int32
}

// A Wait is the ways from one point of a function to a later one, and a result that is to
// keep its value on them.
type Wait struct {
	Result int32
	From   Point
	To     Point
}

// Unchanged reports for each wait whether nothing can change its result meanwhile. Lowering
// asks this of `return r, f(x)`: the value of `r` is the one from before the call, so `r`
// stays in its place only where the call cannot change it.
//
// Two things can: a statement between the points that writes the result, moves it or a part
// of it, or lends it to be written; and a borrow for writing that is there already and is
// used later on, by a variable or by a function value. The deferred calls do not count:
// they run when the function has computed its results, and change what it returns.
func Unchanged(p mir.Program, f mir.Func, waits []Wait) []bool {
	ls := borrows(p, f)
	c := checker{p: p, f: f}
	out := []bool{}
	for _, w := range waits {
		out = append(out, ls.unchanged(&c, w))
	}
	return out
}

func (ls *loans) unchanged(c *checker, w Wait) bool {
	if ls.heldToWrite(c, w.Result, w.From) {
		return false
	}
	for _, b := range between(ls.f, w.From, w.To) {
		first, last := 0, len(ls.f.Blocks[b].Stmts)
		if b == w.From.Block {
			first = int(w.From.Stmt)
		}
		if b == w.To.Block {
			last = int(w.To.Stmt) - 1
		}
		for j := first; j <= last; j++ {
			for _, a := range ls.accesses(int(b), j) {
				if !a.place.Global && a.place.Root == w.Result && a.how.changes() {
					return false
				}
			}
		}
	}
	return true
}

// heldToWrite reports whether something other than a deferred call has a local, or a part
// of it, for writing at a point, and is used from there on.
func (ls *loans) heldToWrite(c *checker, local int32, at Point) bool {
	b := int(at.Block)
	if len(ls.holders) == 0 || len(ls.list) == 0 || !ls.reached[b] {
		return false
	}
	st := make([]uint64, len(ls.holders)*ls.words)
	copy(st, ls.in[b])
	for j := 0; j < int(at.Stmt); j++ {
		ls.step(st, b, j)
	}
	live := ls.after(b)
	for j := len(ls.f.Blocks[b].Stmts); j >= int(at.Stmt); j-- {
		ls.back(live, b, j)
	}
	for h, holder := range ls.holders {
		if !live[h] || c.isDeferHolder(holder) {
			continue
		}
		for id, l := range ls.list {
			if l.kind == loanExcl && !l.place.Global && l.place.Root == local && ls.has(st, int32(h), int32(id)) {
				return true
			}
		}
	}
	return false
}

// between returns the blocks on the ways from one point to another, with those of the two
// points. A way that leaves the function, by a panic or by a `return` in the block of an
// `or`, is none of them.
func between(f mir.Func, from Point, to Point) []int32 {
	next := func(b int32) []int32 {
		out := []int32{}
		t := f.Blocks[b].Term
		for _, s := range succs(t) {
			if s != t.Unwind || t.Unwind == 0 {
				out = append(out, s)
			}
		}
		return out
	}
	// The ways on from the first point are few, where the whole function can be large.
	seen := make([]bool, len(f.Blocks))
	seen[from.Block] = true
	on := []int32{from.Block}
	for i := 0; i < len(on); i++ {
		if on[i] == to.Block {
			continue
		}
		for _, s := range next(on[i]) {
			if !seen[s] {
				seen[s] = true
				on = append(on, s)
			}
		}
	}
	leads := make([]bool, len(f.Blocks))
	leads[to.Block] = true
	for changed := true; changed; {
		changed = false
		for i := len(on) - 1; i >= 0; i-- {
			for _, s := range next(on[i]) {
				if leads[s] && !leads[on[i]] {
					leads[on[i]] = true
					changed = true
				}
			}
		}
	}
	out := []int32{}
	for _, b := range on {
		if leads[b] {
			out = append(out, b)
		}
	}
	return out
}
