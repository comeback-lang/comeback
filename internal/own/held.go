package own

import "github.com/comeback-lang/comeback/internal/mir"

// held is what the holders of a function hold at one point of it: a set of loans for each.
//
// Nearly every holder is a temporary that holds something in one statement and nothing
// anywhere else, and a function has as many of them as it has statements that borrow. So
// what is done to every set is done to those that hold something, and what is kept for
// each block is kept for those alone (heldAt).
//
// A row is a set of one holder. Every holder has the row of its own number, and one that
// refers to views has another behind those (loans.beside). One that has several values
// together, of which each borrows from what its own clause says, has one more for each of
// them (loans.each): its own row holds what they borrow between them.
type held struct {
	words int      // how many words a set takes
	sets  []uint64 // by row: the sets, one after another
	some  []int32  // the rows that hold a loan, among them maybe some that hold none by now
	named []bool   // by row: it stands in some
}

// heldAt is the same for a point that is come back to: the sets that are not empty.
type heldAt struct {
	holders []int32
	sets    []uint64 // one set after another, in the order of holders
}

// nothing returns the state in which no holder holds a loan.
func (ls *loans) nothing() held {
	return held{words: ls.words, sets: make([]uint64, len(ls.owner)*ls.words), some: []int32{}, named: make([]bool, len(ls.owner))}
}

// copied returns a state of its own that says the same.
func (st *held) copied() held {
	out := held{words: st.words, sets: []uint64{}, some: []int32{}, named: []bool{}}
	out.sets = append(out.sets, st.sets...)
	out.some = append(out.some, st.some...)
	out.named = append(out.named, st.named...)
	return out
}

// clone returns a copy that shares nothing.
func (at heldAt) clone() heldAt {
	out := heldAt{holders: []int32{}, sets: []uint64{}}
	out.holders = append(out.holders, at.holders...)
	out.sets = append(out.sets, at.sets...)
	return out
}

// asks finds the holders whose loans are asked for later, where each block starts: those
// that are used again, that a loan is made through, or that are written through. What any
// other holder holds there is of no account.
func (ls *loans) asks() {
	refers := ls.views()
	leaves, slots := ls.leaves()
	// What the body gives a view of the function around the loop is there for the deferred calls of that
	// function, also where it returns.
	views := []bool{}
	for _, local := range ls.holders {
		views = append(views, ls.f.Loop && ls.p.LedView(ls.f, local))
	}
	for changed := true; changed; {
		changed = false
		for b := len(ls.f.Blocks) - 1; b >= 0; b-- {
			later := ls.askedAfter(b)
			for h, is := range slots {
				later[h] = later[h] || leaves[b] && (is || views[h])
			}
			for j := len(ls.f.Blocks[b].Stmts); j >= 0; j-- {
				ls.askedBefore(later, b, j)
			}
			ls.askedAlso(later, refers)
			for h, is := range later {
				if is && !ls.asked[b][h] {
					ls.asked[b][h] = true
					changed = true
					if ls.beside[h] >= 0 {
						ls.asked[b][ls.beside[h]] = true
					}
					for _, row := range ls.each[h] {
						ls.asked[b][row] = true
					}
				}
			}
		}
	}
}

// askedAfter returns the holders whose loans are asked for where a block has ended.
func (ls *loans) askedAfter(b int) []bool {
	later := make([]bool, len(ls.holders))
	for _, to := range succs(ls.f.Blocks[b].Term) {
		for h := range later {
			later[h] = later[h] || ls.asked[to][h]
		}
	}
	return later
}

// askedBefore goes from the holders whose loans are asked for behind a position of a block to
// those whose loans are asked for in front of it.
func (ls *loans) askedBefore(later []bool, b int, j int) {
	ls.back(later, b, j)
	if s, ok := ls.stmtAt(b, j); ok && s.Kind == mir.StmtAssign && s.Rv == mir.RvRunDefers {
		// What the views borrow that the deferred calls reach where they are.
		for _, l := range ls.list {
			if ls.keepsView(l) {
				later[ls.number[l.place.Root]] = true
			}
		}
	}
	for _, id := range ls.made[b][j] {
		l := ls.list[id]
		if h := ls.holder(l.place); h >= 0 {
			later[h] = true
		}
		if h := ls.number[l.holder]; l.adds && ls.beside[h] >= 0 {
			// What is given goes to the views that the holder refers to here (see foreign), also where nothing names the
			// holder again: the body of a loop gave it through a borrow of the function around the loop.
			later[h] = true
		}
	}
	for _, w := range ls.writes(b, j) {
		if h := ls.holder(w.place); h >= 0 {
			later[h] = true
		}
	}
}

// askedAlso adds the views that the holders among some refer to: what a view borrows is asked for
// with a borrow of it.
func (ls *loans) askedAlso(later []bool, views [][]int32) {
	for h := range views {
		for _, view := range views[h] {
			later[view] = later[view] || later[h]
		}
	}
}

// noPlace returns the storage that joined asks for.
func (ls *loans) noPlace() []int32 {
	place := make([]int32, len(ls.owner))
	for h := range place {
		place[h] = -1
	}
	return place
}

// has reports whether a holder holds a loan.
func (st *held) has(h int32, id int32) bool {
	return st.sets[int(h)*st.words+int(id)/64]&(1<<(uint(id)%64)) != 0
}

// word returns a part of the set of a holder.
func (st *held) word(h int32, i int) uint64 {
	return st.sets[int(h)*st.words+i]
}

// put gives a part of the set of a holder a value.
func (st *held) put(h int32, i int, word uint64) {
	st.sets[int(h)*st.words+i] = word
	if word != 0 && !st.named[h] {
		st.named[h] = true
		st.some = append(st.some, h)
	}
}

// end takes the loans of a set from every holder.
func (st *held) end(over []uint64) {
	for _, h := range st.some {
		for i, word := range over {
			st.sets[int(h)*st.words+i] &^= word
		}
	}
}

// load makes the state what was kept.
func (st *held) load(from heldAt) {
	for _, h := range st.some {
		for i := 0; i < st.words; i++ {
			st.sets[int(h)*st.words+i] = 0
		}
		st.named[h] = false
	}
	st.some = []int32{}
	for k, h := range from.holders {
		for i := 0; i < st.words; i++ {
			st.put(h, i, from.sets[k*st.words+i])
		}
	}
}

// joined returns what is kept with the loans of a state added to it, and whether that made
// a difference. Only the holders that are asked for count. place is storage for the call:
// a number for each holder, all of them -1.
func (st *held) joined(kept heldAt, asked []bool, place []int32) (heldAt, bool) {
	changed := false
	for k, h := range kept.holders {
		place[h] = int32(k)
	}
	for _, h := range st.some {
		if !asked[h] {
			continue
		}
		k := int(place[h])
		for i := 0; i < st.words; i++ {
			word := st.word(h, i)
			if word == 0 {
				continue
			}
			if k < 0 {
				k = len(kept.holders)
				kept.holders = append(kept.holders, h)
				kept.sets = append(kept.sets, make([]uint64, st.words)...)
			}
			if at := k*st.words + i; kept.sets[at]|word != kept.sets[at] {
				kept.sets[at] |= word
				changed = true
			}
		}
	}
	for _, h := range kept.holders {
		place[h] = -1
	}
	return kept, changed
}
