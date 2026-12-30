package own

import (
	"github.com/comeback-lang/comeback/internal/constant"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/types"
)

// This file tells two parts of one slice or array apart where their bounds show that they share
// no element. A part goes from one bound up to another: a window has the two that stand in its
// brackets, and an element is the part that its index begins and that ends right behind it. Two
// parts share nothing where one of them ends at a number that is no larger than the one at which
// the other begins, or at the variable at which the other begins.
//
// A variable tells something only while it keeps its value: from where the first of the two parts
// read it up to where the second one did, on every way through the function. So a loan whose
// bounds name a variable is good for that as long as nothing changes the variable while the loan
// is held, as if the part had the variable for reading. A change is no mistake of its own. It only
// means that the two parts are compared as any two are.
//
// Two bounds that name one variable are equal then, and nothing is computed: `xs[i]` and
// `xs[i+1:]` are taken to overlap.

// endKind says what is known of a bound.
type endKind uint8

const (
	endAny endKind = iota // nothing
	endAt                 // it is the number num
	endVar                // it is what the local has
)

// end is a bound of a part.
type end struct {
	kind  endKind
	num   int64
	local int32
	// past is set where the bound lies one behind the value of the local: the end of an element
	// whose index is the local.
	past bool
}

// cut is a part of a slice or an array: what lies from one bound up to the other.
type cut struct {
	from end
	to   end
}

// anyElement stands in the place of the index in a step to an element, whichever.
const anyElement int32 = -2

// endOf returns the bound that an operand gives.
func endOf(o mir.Operand) end {
	if o.Kind == mir.OperandCopy && !o.Place.Global && len(o.Place.Proj) == 0 {
		return end{kind: endVar, local: o.Place.Root}
	}
	if o.Kind == mir.OperandConst {
		if x, ok := constant.ToInt(o.Value); ok && x.Fits(63, true) {
			return end{kind: endAt, num: int64(x.Uint64())}
		}
	}
	return end{}
}

// cutBy returns the part that two bounds in brackets give.
func cutBy(low mir.Operand, high mir.Operand) cut {
	return cut{from: endOf(low), to: endOf(high)}
}

// elementCut returns the part that a step of a place leads to.
func elementCut(step mir.Proj) cut {
	switch {
	case step.Kind != mir.ProjIndex || step.Local == anyElement:
		return cut{}
	case step.Local >= 0:
		return cut{from: end{kind: endVar, local: step.Local}, to: end{kind: endVar, local: step.Local, past: true}}
	}
	return cut{from: end{kind: endAt, num: step.Const}, to: end{kind: endAt, num: step.Const + 1}}
}

// endsBefore reports whether a part that ends at the first bound shares nothing with one that
// begins at the second. A local that both name has one value.
func endsBefore(to end, from end) bool {
	if to.kind == endAt && from.kind == endAt {
		return to.num <= from.num
	}
	return to.kind == endVar && from.kind == endVar && to.local == from.local && !to.past
}

// clear reports whether two parts of one slice or array share no element.
func (a cut) clear(b cut) bool {
	return endsBefore(a.to, b.from) || endsBefore(b.to, a.from)
}

// clearOf reports whether two places that start at one variable share nothing because of the parts
// that they go through: what is known of those stands beside each, by the number of the step. The
// two are written alike up to there, so they lead through one value or through two that lie apart.
// What a borrow or a shared value leads to is no part of the value it is found in, and two of them
// may lead to one place.
func clearOf(p mir.Place, ofP []cut, q mir.Place, ofQ []cut) bool {
	if p.Global != q.Global || p.Root != q.Root || !ownsItsParts(p) || !ownsItsParts(q) {
		return false
	}
	for i := 0; i < len(p.Proj) && i < len(q.Proj); i++ {
		x, y := p.Proj[i], q.Proj[i]
		if x.Kind != y.Kind {
			return false
		}
		if x.Kind == mir.ProjIndex {
			if ofP[i].clear(ofQ[i]) {
				return true
			}
			continue
		}
		if x.Field != y.Field || x.Type != y.Type {
			return false
		}
	}
	return false
}

// ownsItsParts reports whether every step of a place goes to something that is owned by what the
// step goes from.
func ownsItsParts(p mir.Place) bool {
	for _, step := range p.Proj {
		if step.Kind == mir.ProjLent || step.Kind == mir.ProjShared {
			return false
		}
	}
	return true
}

// copyAt says which variable a temporary has the value of, and the statement that gives it that.
type copyAt struct {
	of    int32 // the variable, or -1
	block int
	stmt  int
}

// bounds is what is known of the variables that the bounds of the function name. It is found
// where the first two places ask for it that overlap otherwise.
type bounds struct {
	known   bool
	copies  []copyAt    // by local
	changes [][][]int32 // by block and statement, the terminator last: the variables of copies that it may change
	before  [][]int32   // by block: the blocks that lead to it
	cuts    [][]cut     // by loan and step of its place, for as long as the loan is held
}

// settled reports whether a local is a variable whose value cb can follow: an integer that the
// function changes by its name alone, or by lending it to a call. A deferred call that changes it
// does so when it runs, and through an address any function may.
func (ls *loans) settled(local int32) bool {
	at := ls.f.Locals[local]
	if at.Kind == mir.LocalTemp || at.Ref && at.Kind != mir.LocalParam || !ls.p.Types.IsInteger(at.Type) {
		return false
	}
	for _, l := range ls.list {
		if l.kind == loanKeep && l.mut && !l.place.Global && l.place.Root == local {
			return false
		}
	}
	for _, block := range ls.f.Blocks {
		for _, s := range block.Stmts {
			if s.Kind == mir.StmtAssign && s.Rv == mir.RvAddr && !s.Base.Global && s.Base.Root == local {
				return false
			}
		}
	}
	return true
}

// readBounds finds which variables the temporaries of the function have the values of, and where
// those variables change.
func (ls *loans) readBounds() {
	ls.bounds.known = true
	n := len(ls.f.Locals)
	given := make([]int, n)
	for range ls.f.Locals {
		ls.bounds.copies = append(ls.bounds.copies, copyAt{of: -1})
	}
	for b, block := range ls.f.Blocks {
		ls.bounds.before = append(ls.bounds.before, []int32{})
		for j, s := range block.Stmts {
			if (s.Kind != mir.StmtAssign && s.Kind != mir.StmtBorrow && s.Kind != mir.StmtSwap) || s.Dest.Global {
				continue
			}
			at := s.Dest.Root
			given[at]++
			if s.Kind != mir.StmtAssign || s.Rv != mir.RvUse && s.Rv != mir.RvConvert || s.A.Kind != mir.OperandCopy || s.A.Place.Global || len(s.A.Place.Proj) != 0 || len(s.Dest.Proj) != 0 {
				continue
			}
			if ls.f.Locals[at].Kind == mir.LocalTemp && ls.f.Locals[at].Type == types.Int {
				ls.bounds.copies[at] = copyAt{of: s.A.Place.Root, block: b, stmt: j}
			}
		}
		for _, d := range block.Term.Dests {
			if !d.Global {
				given[d.Root]++
			}
		}
	}
	for b, block := range ls.f.Blocks {
		for _, to := range succs(block.Term) {
			ls.bounds.before[to] = append(ls.bounds.before[to], int32(b))
		}
	}
	asked, settled := make([]bool, n), make([]bool, n)
	for t := range ls.bounds.copies {
		of := ls.bounds.copies[t].of
		if of < 0 {
			continue
		}
		if !asked[of] {
			asked[of], settled[of] = true, ls.settled(of)
		}
		if given[t] != 1 || !settled[of] {
			ls.bounds.copies[t].of = -1
		}
	}
	for b, block := range ls.f.Blocks {
		changes := [][]int32{}
		for j := 0; j <= len(block.Stmts); j++ {
			changes = append(changes, ls.changesOf(settled, b, j))
		}
		ls.bounds.changes = append(ls.bounds.changes, changes)
	}
}

// changesOf returns the variables among some that a position of a block may change.
func (ls *loans) changesOf(among []bool, b int, j int) []int32 {
	out := []int32{}
	add := func(p mir.Place) {
		if !p.Global && among[p.Root] {
			out = append(out, p.Root)
		}
	}
	for _, a := range ls.accesses(b, j) {
		if a.how.changes() {
			add(a.place)
		}
	}
	if s, ok := ls.stmtAt(b, j); ok {
		if s.Kind == mir.StmtAssign || s.Kind == mir.StmtBorrow || s.Kind == mir.StmtSwap {
			add(s.Dest)
		}
		return out
	}
	t := ls.f.Blocks[b].Term
	for _, d := range t.Dests {
		add(d)
	}
	for _, arg := range t.Args {
		if arg.Pass == mir.PassInout && arg.Value.Reads() {
			add(arg.Value.Place)
		}
	}
	return out
}

// fresh reports whether a temporary has, where a position of a block starts, the value that the
// variable it was made from has there: nothing changed the variable since, on any way.
func (ls *loans) fresh(t int32, b int, j int) bool {
	at := ls.bounds.copies[t]
	seen := make([]bool, len(ls.f.Blocks))
	work := [][2]int{{b, j}}
	for i := 0; i < len(work); i++ {
		from := work[i]
		made := false
		for k := from[1] - 1; k >= 0 && !made; k-- {
			made = from[0] == at.block && k == at.stmt
			for _, v := range ls.bounds.changes[from[0]][k] {
				if v == at.of && !made {
					return false
				}
			}
		}
		if made {
			continue
		}
		if from[0] == 0 {
			return false
		}
		for _, before := range ls.bounds.before[from[0]] {
			if !seen[before] {
				seen[before] = true
				work = append(work, [2]int{int(before), len(ls.f.Blocks[before].Stmts) + 1})
			}
		}
	}
	return true
}

// named returns a bound with the variable in the place of the temporary that has its value, where
// a position of a block starts, or a bound of which nothing is known.
func (ls *loans) named(e end, b int, j int) end {
	if e.kind != endVar {
		return e
	}
	if ls.bounds.copies[e.local].of < 0 || !ls.fresh(e.local, b, j) {
		return end{}
	}
	return end{kind: endVar, local: ls.bounds.copies[e.local].of, past: e.past}
}

// cutsOf returns what is known of each step of a place where a position of a block starts. The
// place may end with the elements of a window, and window has the bounds of that one then.
func (ls *loans) cutsOf(p mir.Place, window cut, b int, j int) []cut {
	out := []cut{}
	for _, step := range p.Proj {
		c := elementCut(step)
		if step.Kind == mir.ProjIndex && step.Local == anyElement {
			c = window
		}
		out = append(out, cut{from: ls.named(c.from, b, j), to: ls.named(c.to, b, j)})
	}
	return out
}

// names reports whether a part has a variable among its bounds.
func (c cut) names(v int32) bool {
	return c.from.kind == endVar && c.from.local == v || c.to.kind == endVar && c.to.local == v
}

// settle finds what the bounds of every loan tell for as long as the loan is held.
func (ls *loans) settle() {
	ls.readBounds()
	for _, l := range ls.list {
		none := []cut{}
		for range l.place.Proj {
			none = append(none, cut{})
		}
		ls.bounds.cuts = append(ls.bounds.cuts, none)
	}
	variable := false
	for b := range ls.f.Blocks {
		if !ls.reached[b] {
			continue
		}
		for j := range ls.made[b] {
			for _, id := range ls.made[b][j] {
				cuts := ls.cutsOf(ls.list[id].place, ls.list[id].cut, b, j)
				for _, c := range cuts {
					variable = variable || c.from.kind == endVar || c.to.kind == endVar
				}
				ls.bounds.cuts[id] = cuts
			}
		}
	}
	if !variable {
		return
	}
	// A variable that is changed while a loan is held whose bounds name it.
	views := ls.views()
	st := ls.nothing()
	for b, block := range ls.f.Blocks {
		if !ls.reached[b] {
			continue
		}
		n := len(block.Stmts)
		later := make([][]bool, n+1)
		asked := ls.askedAfter(b)
		for j := n; j >= 0; j-- {
			ls.askedAlso(asked, views)
			keep := make([]bool, len(asked))
			copy(keep, asked)
			later[j] = keep
			ls.askedBefore(asked, b, j)
		}
		st.load(ls.in[b])
		for j := 0; j <= n; j++ {
			if changes := ls.bounds.changes[b][j]; len(changes) > 0 {
				ls.unsettle(ls.heldAcross(&st, later[j], b, j), changes)
			}
			ls.step(&st, b, j)
		}
	}
}

// heldAcross returns the loans that are held behind a position of a block of those that were held
// in front of it, and those that the position makes. later has the holders that are asked for.
func (ls *loans) heldAcross(st *held, later []bool, b int, j int) []uint64 {
	set := make([]uint64, ls.words)
	full := ls.withKept(st)
	defs := ls.defines(b, j)
	for _, row := range full.some {
		h := ls.owner[row]
		given := !later[h]
		for _, d := range defs {
			given = given || d == ls.holders[h]
		}
		if !given {
			for i := range set {
				set[i] |= full.word(row, i)
			}
		}
	}
	for _, id := range ls.made[b][j] {
		ls.reach(&full, set, id)
	}
	return set
}

// unsettle takes out of the bounds of the loans of a set what they say of some variables.
func (ls *loans) unsettle(set []uint64, changed []int32) {
	for id := range ls.list {
		if set[id/64]&(uint64(1)<<(uint(id)%64)) == 0 {
			continue
		}
		for i, c := range ls.bounds.cuts[id] {
			for _, v := range changed {
				if c.names(v) {
					ls.bounds.cuts[id][i] = cut{}
				}
			}
		}
	}
}

// clearOfLoan reports whether an access that overlaps the place of a loan as the two are written
// shares nothing with it. The access is made at a position of a block, where the loan is held.
func (ls *loans) clearOfLoan(a access, id int32, b int, j int) bool {
	if ls.asOne || !indexed(a.place) || !indexed(ls.list[id].place) {
		return false
	}
	if !ls.bounds.known {
		ls.settle()
	}
	return clearOf(a.place, ls.cutsFor(a, b, j), ls.list[id].place, ls.bounds.cuts[id])
}

// clearOfOther is the same for two accesses that one position makes.
func (ls *loans) clearOfOther(a access, other access, b int, j int) bool {
	if ls.asOne || !indexed(a.place) || !indexed(other.place) {
		return false
	}
	if !ls.bounds.known {
		ls.settle()
	}
	return clearOf(a.place, ls.cutsFor(a, b, j), other.place, ls.cutsFor(other, b, j))
}

// cutsFor returns what is known of each step of the place of an access. What a call stores when it
// returns is stored behind whatever the call did to a variable.
func (ls *loans) cutsFor(a access, b int, j int) []cut {
	cuts := ls.cutsOf(a.place, a.cut, b, j)
	if a.late {
		for i, c := range cuts {
			if c.from.kind == endVar || c.to.kind == endVar {
				cuts[i] = cut{}
			}
		}
	}
	return cuts
}

// indexed reports whether a place goes through an index.
func indexed(p mir.Place) bool {
	for _, step := range p.Proj {
		if step.Kind == mir.ProjIndex {
			return true
		}
	}
	return false
}

// lengthsForBounds finds the lengths that the function reads only to compare an index or a bound
// with, or to end a window at. No borrow of an element changes the length of a slice, and nothing
// of an element is read there.
func lengthsForBounds(f mir.Func) []bool {
	bound, other := make([]bool, len(f.Locals)), make([]bool, len(f.Locals))
	read := func(o mir.Operand, compared bool) {
		if !o.Reads() || o.Place.Global {
			return
		}
		if compared {
			bound[o.Place.Root] = true
		} else {
			other[o.Place.Root] = true
		}
	}
	for _, block := range f.Blocks {
		for _, s := range block.Stmts {
			window := s.Kind == mir.StmtAssign && s.Rv == mir.RvWindow
			read(s.A, window)
			read(s.B, window)
			for _, o := range s.Args {
				read(o, false)
			}
		}
		t := block.Term
		compared := t.Kind == mir.TermAssert && (t.Panic == mir.PanicIndex || t.Panic == mir.PanicSliceHigh || t.Panic == mir.PanicSliceLow)
		read(t.A, false)
		read(t.X, compared)
		read(t.Y, compared)
		for _, arg := range t.Args {
			read(arg.Value, false)
		}
	}
	out := []bool{}
	for i, l := range f.Locals {
		out = append(out, l.Kind == mir.LocalTemp && bound[i] && !other[i])
	}
	return out
}
