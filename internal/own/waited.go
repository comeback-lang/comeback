package own

import (
	"github.com/comeback-lang/comeback/internal/mir"
)

// A deferred call that is lent a place through a borrow, as in `defer more(&p.it)`, and another
// borrow of that place, `q := &p.it`, meet where the call runs. The loans of both start at `p`, and
// are over where `p` is given another place: nothing tells from there on that they were of one
// place. So what they have in common is found where the later one of them is made, and is kept with
// the value of `q` for as long as it has it, and with what is made from that: but for a part of it
// that the call leaves alone, as `n.kids[0]` is where `n := &p` and the call changes `p.it`.

// A meeting says that a deferred call changes what a borrow refers to, or reads what the borrow
// has for itself.
type meeting struct {
	call int32 // the loan that the call keeps
	loan int32 // the loan of the borrow
}

// maxMeetings is how many meetings the pass follows in a function, and maxMet how many numbers it
// keeps for them. A function with more has them looked at by the second net alone.
//
// Of each meeting a holder has a row of bits, metRows in all. The first says that the call waits
// and that the holder has a value which it meets. The others say, also before there is a call, where
// that value lies: metAtLoan where the borrow leads, the ones behind it one step further on the way
// to what the call changes, and the last one in what the call changes, or that nothing is known.
const (
	maxMeetings = 1 << 10
	maxMet      = 6 << 20

	metRows   = 6
	metAtLoan = 1
	metInside = metRows - 1
)

// meetings returns what the deferred calls of the function and its borrows may have in common of
// the places that start at a borrow which is given more than one.
func (ls *loans) meetings() []meeting {
	out := []meeting{}
	given := []int{}
	for at, keep := range ls.list {
		if keep.kind != loanKeep || keep.literal || keep.where || keep.slot || keep.place.Global || leads(keep.place) || !ls.f.Locals[keep.place.Root].Ref {
			continue
		}
		if len(given) == 0 {
			given = ls.timesGiven()
		}
		if given[keep.place.Root] < 2 {
			continue // the loans are not over before the call runs
		}
		a := ls.keptAccess(keep)
		for id, l := range ls.list {
			if l.kind == loanKeep || l.via == viaDefer || l.place.Global || l.place.Root != keep.place.Root || l.holder == keep.place.Root || !conflicts(a, l) {
				continue
			}
			if len(out) == maxMeetings {
				return []meeting{}
			}
			out = append(out, meeting{call: int32(at), loan: int32(id)})
		}
	}
	if len(ls.f.Blocks)*len(ls.holders)*metRows*((len(out)+63)/64) > maxMet {
		return []meeting{}
	}
	return out
}

// keptAccess returns what a deferred call does, when it runs, with a place that it keeps.
func (ls *loans) keptAccess(keep loan) access {
	a := access{place: keep.place, how: accRead, span: keep.span, from: keep.made}
	if keep.mut {
		a.how = accWrite
	}
	return a
}

// timesGiven returns, by local, how many statements give it something to refer to.
func (ls *loans) timesGiven() []int {
	out := make([]int, len(ls.f.Locals))
	for b, block := range ls.f.Blocks {
		for j := 0; j <= len(block.Stmts); j++ {
			for _, local := range ls.defines(b, j) {
				out[local]++
			}
		}
	}
	return out
}

// met follows which values the borrows have that a deferred call meets, and returns by block and
// holder what is so where a block starts: metRows rows of bits, with one for each of the meetings.
func (ls *loans) met(list []meeting) [][][]uint64 {
	words := metRows * ((len(list) + 63) / 64)
	in := [][][]uint64{}
	for range ls.f.Blocks {
		in = append(in, ls.noMeeting(words))
	}
	st := ls.nothing()
	for changed := true; changed; {
		changed = false
		for b, block := range ls.f.Blocks {
			if !ls.reached[b] {
				continue
			}
			has := ls.noMeeting(words)
			for h := range has {
				copy(has[h], in[b][h])
			}
			st.load(ls.in[b])
			for j := 0; j <= len(block.Stmts); j++ {
				ls.meet(list, &st, has, b, j)
			}
			for _, to := range succs(block.Term) {
				for h := range has {
					for i, word := range has[h] {
						if word&^in[to][h][i] != 0 {
							in[to][h][i] |= word
							changed = true
						}
					}
				}
			}
		}
	}
	return in
}

// metAt returns the meetings of the values of the holders where a position of a block starts, out of
// what met has of the block.
func (ls *loans) metAt(list []meeting, in [][][]uint64, b int, j int) [][]uint64 {
	has := [][]uint64{}
	for _, row := range in[b] {
		own := make([]uint64, len(row))
		copy(own, row)
		has = append(has, own)
	}
	st := ls.nothing()
	st.load(ls.in[b])
	for k := 0; k < j; k++ {
		ls.meet(list, &st, has, b, k)
	}
	return has
}

// noMeeting returns the state in which no holder has a value that a deferred call meets.
func (ls *loans) noMeeting(words int) [][]uint64 {
	out := [][]uint64{}
	for range ls.holders {
		out = append(out, make([]uint64, words))
	}
	return out
}

// meet takes both states over a position of a block: the loans that the holders have, and the
// meetings of their values.
func (ls *loans) meet(list []meeting, st *held, has [][]uint64, b int, j int) {
	defs := ls.defines(b, j)
	// A value is made from that of the holder at which the place of its loan starts.
	fresh := [][]uint64{}
	for _, local := range defs {
		fresh = append(fresh, ls.metBy(list, has, local, b, j))
	}
	for k, local := range defs {
		has[ls.number[local]] = fresh[k]
	}
	for _, id := range ls.made[b][j] {
		// What a view is given beside what it has. Each borrow that leads to the view has it as well.
		if l := ls.list[id]; l.adds && ls.number[l.holder] >= 0 {
			more := ls.metBy(list, has, l.holder, b, j)
			for i := range more {
				has[ls.number[l.holder]][i] |= more[i]
			}
			for _, g := range ls.gifts(st, b, j) {
				for i := range more {
					has[ls.owner[g.row]][i] |= more[i]
				}
			}
		}
	}
	ls.step(st, b, j)
	if len(ls.made[b][j]) == 0 {
		return
	}
	words := (len(list) + 63) / 64
	for i, m := range list {
		here, bit := false, uint64(1)<<(uint(i)%64)
		for _, id := range ls.made[b][j] {
			here = here || id == m.call || id == m.loan
			if id == m.loan && ls.number[ls.list[id].holder] >= 0 {
				has[ls.number[ls.list[id].holder]][ls.metFrom(m)*words+i/64] |= bit
			}
		}
		if !here || !st.has(ls.number[ls.list[m.call].holder], m.call) {
			continue
		}
		for _, row := range st.some {
			if own := has[ls.owner[row]]; st.has(row, m.loan) {
				for at := metAtLoan; at < metRows; at++ {
					own[i/64] |= own[at*words+i/64] & bit
				}
			}
		}
	}
}

// metBy returns the meetings of the values that a holder is given something of at a position. What
// is made from a part that the call leaves alone has nothing in common with it.
func (ls *loans) metBy(list []meeting, has [][]uint64, local int32, b int, j int) []uint64 {
	out := make([]uint64, len(has[ls.number[local]]))
	words := len(out) / metRows
	for _, id := range ls.made[b][j] {
		l := ls.list[id]
		if l.holder != local || l.place.Global || ls.number[l.place.Root] < 0 {
			continue
		}
		from := has[ls.number[l.place.Root]]
		for i, m := range list {
			bit := uint64(1) << (uint(i) % 64)
			for at := metAtLoan; at < metRows; at++ {
				if from[at*words+i/64]&bit == 0 {
					continue
				}
				if to := ls.metOn(m, at, l.place); to > 0 {
					out[to*words+i/64] |= bit
					out[i/64] |= from[i/64] & bit
				}
			}
		}
	}
	return out
}

// metFrom returns the row for the borrow of a meeting itself.
func (ls *loans) metFrom(m meeting) int {
	keep, loan := ls.list[m.call].place, ls.list[m.loan].place
	if loan.Global || leads(loan) || len(loan.Proj) >= len(keep.Proj) {
		return metInside
	}
	return metAtLoan
}

// metOn returns the row for what a place refers to that starts at a value of the row at, and 0 where
// the call leaves it alone.
func (ls *loans) metOn(m meeting, at int, place mir.Place) int {
	if at == metInside || leads(place) || !ls.f.Locals[place.Root].Ref {
		return metInside
	}
	keep := ls.list[m.call].place
	whole, n := mir.LocalPlace(keep.Root), len(ls.list[m.loan].place.Proj)+at-metAtLoan
	for i := 0; i < n; i++ {
		whole.Proj = append(whole.Proj, keep.Proj[i])
	}
	whole.Proj = append(whole.Proj, place.Proj...)
	if relate(keep, whole) == apart {
		return 0
	}
	if len(whole.Proj) >= len(keep.Proj) {
		return metInside
	}
	return min(at+len(place.Proj), metInside)
}

// changedBehind adds what the deferred calls that run at a position do to a value that is used
// behind them, where the borrow that both were made through has been given another place since.
// live has the holders that are used again. What was found of a call at the same position is enough.
func (ls *loans) changedBehind(found []clash, list []meeting, has [][]uint64, st *held, live []bool, b int, j int) []clash {
	for i, m := range list {
		told := false
		for _, c := range found {
			told = told || (c.block == int32(b) && c.stmt == int32(j) && c.atReturn && c.acc.span == ls.list[m.call].span)
		}
		if told {
			continue
		}
		holds := make([]bool, len(ls.holders))
		any, waits := false, st.has(ls.number[ls.list[m.call].holder], m.call)
		for h := range ls.holders {
			// Where both have their loans still they are compared like any other.
			holds[h] = live[h] && has[h][i/64]&(1<<(uint(i)%64)) != 0 && !(waits && st.has(int32(h), m.loan))
			any = any || holds[h]
		}
		if !any {
			continue
		}
		c := clash{kind: clashLoan, acc: ls.keptAccess(ls.list[m.call]), loan: m.loan, block: int32(b), stmt: int32(j), user: -1, atReturn: true}
		c.use, c.user, _ = ls.follow(holds, b, j, false)
		if c.user < 0 {
			c.use, c.user, c.unwinds = ls.follow(holds, b, j, true)
		}
		if c.user >= 0 {
			found = append(found, c)
			break
		}
	}
	return found
}
