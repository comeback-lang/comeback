package mir

import (
	"github.com/comeback-lang/comeback/internal/constant"
	"github.com/comeback-lang/comeback/internal/types"
)

// This file lets the second check of the borrows tell two parts of one slice or array apart. The
// check knows the place of a borrow without its indices. Beside that it keeps, for each time that
// an index or the bounds of a window led to the place, which part of the elements was taken there:
// a side. What is made from a borrow lies in every part that the borrow lies in, so it has all the
// sides of it.
//
// Two places that have a side of one and the same slice share nothing where one side ends at a
// number that is no larger than the one at which the other begins, or at the variable at which
// the other begins. A side says of a variable that it has the value which it has where the walk
// stands. When the variable is changed, the side no longer says anything of it.
//
// A loop gives a borrow another place as often as it likes, and a side counts only so many of
// them. So of a function that gives a borrow of a slice more than one place, the check also keeps
// what a place shares with what the borrow refers to now: nothing, or no more than one part of it.
// Both stay as they are while the borrow goes on into another part, however often it does.

// edge is one end of a side: a number, or the value that a variable has.
type edge struct {
	known bool
	local int32 // the variable, or -1 for the number
	num   int64
	past  bool // one more than the value of the variable: where an element ends
}

// side is the part of a slice or an array that a place lies in.
type side struct {
	// base says from where the slice was reached: the number of a dependent local, as it stood
	// back places before, or -1 for the variable that the place starts at. at counts the steps
	// from there to the slice.
	base int32
	back int32
	at   int32
	low  edge
	high edge
	// says is what is known of the part.
	says int8
}

// What a side says.
const (
	// The place lies in the part. Where neither end is known, the part is all that the borrow
	// base refers to.
	partHeld int8 = iota
	// What the place shares with the slice that the borrow base refers to lies in the part.
	partShared
	// The place shares nothing with what the borrow base refers to.
	partNone
	// The place shares nothing with what the borrow base is given next: see leaveApart.
	partSoon
	// The place is one of several that were made one, and more was known of some of them. No
	// borrow is named, and no part.
	partLost
)

// maxSides is how many sides a place keeps that say where it lies, and how many that say what it
// shares. One that has more shares nothing with fewer others than it could.
const maxSides = 16

// addSide returns a list with one side more. A list that is full gives up the side that is needed
// least: the one of a borrow that has been given the most places since, and of those the first.
func addSide(list []side, s side) []side {
	n, least := 0, -1
	for i, have := range list {
		if (have.says == partHeld) != (s.says == partHeld) || have.base < 0 {
			continue
		}
		n++
		if least < 0 || have.back > list[least].back {
			least = i
		}
	}
	out := []side{}
	for i, have := range list {
		if n < maxSides || i != least {
			out = append(out, have)
		}
	}
	out = append(out, s)
	return out
}

// before reports whether a side that ends at one edge ends where one that begins at another
// begins, or in front of it.
func before(high edge, low edge) bool {
	if !high.known || !low.known || (high.local < 0) != (low.local < 0) {
		return false
	}
	if high.local < 0 {
		return high.num <= low.num
	}
	return high.local == low.local && !high.past
}

// sidesApart reports whether two places lie in two sides of one slice that share nothing.
func sidesApart(a *reach, b *reach) bool {
	for _, x := range a.sides {
		for _, y := range b.sides {
			if x.base != y.base || x.back != y.back || x.says != partHeld && y.says != partHeld || x.says == partLost || y.says == partLost {
				continue
			}
			if x.says == partNone || y.says == partNone {
				return true
			}
			if x.at != y.at || x.says == partSoon || y.says == partSoon {
				continue
			}
			if x.base < 0 && (a.place.Global != b.place.Global || a.place.Root != b.place.Root) {
				continue
			}
			if before(x.high, y.low) || before(y.high, x.low) {
				return true
			}
		}
	}
	return false
}

// hasSide reports whether a list has a side.
func hasSide(list []side, s side) bool {
	for _, have := range list {
		if have == s {
			return true
		}
	}
	return false
}

// sameSides reports whether two lists have the same sides.
func sameSides(a []side, b []side) bool {
	if len(a) != len(b) {
		return false
	}
	for _, s := range a {
		if !hasSide(b, s) {
			return false
		}
	}
	return true
}

// bothSides returns the sides that two lists have, and of what one of them says of a borrow, as much
// as the other says too: a place that lies in a part of what the borrow refers to shares no more
// with it than that part, and one that shares nothing with it does neither.
func bothSides(a []side, b []side) []side {
	out := []side{}
	for _, s := range a {
		if hasSide(b, s) {
			out = append(out, s)
		}
	}
	for _, s := range a {
		if m, ok := toldBy(s); ok && allows(b, m) && !allows(out, m) {
			out = append(out, m)
		}
	}
	for _, s := range b {
		if m, ok := toldBy(s); ok && allows(a, m) && !allows(out, m) {
			out = append(out, m)
		}
	}
	if lost := (side{base: -1, says: partLost}); !hasSide(out, lost) && (tellsMore(a, b) || tellsMore(b, a)) {
		out = append(out, lost)
	}
	return out
}

// tellsMore reports whether a list has a side that another one does not have. That the place lies
// in all that a borrow refers to does not count.
func tellsMore(a []side, b []side) bool {
	for _, s := range a {
		if (s.says != partHeld || s.low.known || s.high.known) && !hasSide(b, s) {
			return true
		}
	}
	return false
}

// partsLost reports whether a place was made one with others of which more was known. Where nothing
// else ties it to a write, the two may be of two ways through the function, or of two parts that
// share nothing.
func partsLost(r *reach) bool {
	return hasSide(r.sides, side{base: -1, says: partLost})
}

// toldBy returns what a side says of what the place shares with the slice that a borrow refers to
// now, if it says that.
func toldBy(s side) (side, bool) {
	if s.base < 0 || s.back != 0 || s.at != 0 || s.says == partHeld && !s.low.known && !s.high.known {
		return s, false
	}
	if s.says == partHeld {
		s.says = partShared
	}
	return s, true
}

// allows reports whether a list says what another side says of what a place shares with a slice, or
// more than that.
func allows(list []side, m side) bool {
	for _, have := range list {
		s, ok := toldBy(have)
		if ok && s.base == m.base && (s == m || s.says == partNone) {
			return true
		}
	}
	return false
}

// sidesBefore returns the sides of a place as they are once a borrow was given another place, and
// whether that is another list: the slice was reached from what the borrow led to one place
// further back. What the place shares with what the borrow referred to says nothing of what it
// refers to now, except where leaveApart has found that.
func sidesBefore(sides []side, d int32) ([]side, bool) {
	other := false
	for _, s := range sides {
		other = other || s.base == d
	}
	if !other {
		return sides, false
	}
	out := []side{}
	for _, s := range sides {
		if s.base != d {
			out = append(out, s)
			continue
		}
		if s.says == partSoon {
			s.says = partNone
			out = append(out, s)
			continue
		}
		s.back++
		if s.says == partHeld && s.back <= maxStands && (s.low.known || s.high.known) {
			out = append(out, s)
		}
	}
	return out, true
}

// sameNumbers reports whether two lists of numbers are the same.
func sameNumbers(a []int32, b []int32) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// divided is what a function says of the slices and arrays that it takes several parts of.
type divided struct {
	// roots has the variables that two such parts start at which share nothing if every variable
	// keeps its value: a local has its number, and a package variable minus one more than its own.
	// Where there is none, no side is kept.
	roots []int32
	// copies has, by local, the variable that a temporary was given the value of, or -1.
	copies []int32
	// needs has, by block, the temporaries of copies that the block or one behind it takes a part
	// with, and that have their values where the block starts.
	needs [][]int32
	// moves is set where a borrow of a slice that is divided is given a place by more than one
	// statement.
	moves bool
}

// taking is one part that a statement takes, as the program writes it.
type taking struct {
	root  int32 // as in divided
	at    int32
	low   edge
	high  edge
	lends bool // something goes on to refer to the part
}

// divide finds what the function takes several parts of.
func (c *staleCheck) divide() divided {
	out := divided{roots: []int32{}, copies: []int32{}, needs: [][]int32{}}
	copies, at := c.copiesOf()
	edgeFor := func(local int32) edge {
		if copies[local] < 0 {
			return edge{}
		}
		return edge{known: true, local: copies[local]}
	}
	list := []taking{}
	used := [][]int32{} // by block: the temporaries that it takes a part with
	take := func(place Place, lends bool) {
		root := place.Root
		if place.Global {
			root = -place.Root - 1
		}
		for i, step := range place.Proj {
			if step.Kind == ProjLent || step.Kind == ProjShared {
				return
			}
			if step.Kind != ProjIndex {
				continue
			}
			t := taking{root: root, at: int32(i), lends: lends}
			if step.Local >= 0 {
				t.low, t.high = edgeFor(step.Local), edgeFor(step.Local)
				t.high.past = true
				used[len(used)-1] = append(used[len(used)-1], step.Local)
			} else {
				t.low, t.high = edge{known: true, local: -1, num: step.Const}, edge{known: true, local: -1, num: step.Const + 1}
			}
			list = append(list, t)
		}
	}
	window := func(s Stmt) {
		t := taking{root: s.Base.Root, at: int32(len(s.Base.Proj)), lends: true}
		if s.Base.Global {
			t.root = -s.Base.Root - 1
		}
		for i, o := range []Operand{s.A, s.B} {
			e := numbered(o)
			if o.Kind == OperandCopy && !o.Place.Global && len(o.Place.Proj) == 0 {
				e = edgeFor(o.Place.Root)
				used[len(used)-1] = append(used[len(used)-1], o.Place.Root)
			}
			if i == 0 {
				t.low = e
			} else {
				t.high = e
			}
		}
		list = append(list, t)
	}
	for _, block := range c.f.Blocks {
		used = append(used, []int32{})
		for _, s := range block.Stmts {
			keeps := s.Kind == StmtBorrow || s.Kind == StmtHeld || s.Kind == StmtAssign && s.Rv != RvUse
			take(s.Dest, false)
			if s.Kind == StmtHeld || s.usesBase() {
				take(s.Base, keeps)
			}
			for _, o := range []Operand{s.A, s.B} {
				if o.Reads() {
					take(o.Place, keeps)
				}
			}
			for _, o := range s.Args {
				if o.Reads() {
					take(o.Place, keeps)
				}
			}
			if s.Kind == StmtAssign && s.Rv == RvWindow {
				window(s) // a part that is held for a call is taken again when the call is made
			}
		}
		t := block.Term
		for _, o := range []Operand{t.A, t.X, t.Y} {
			if o.Reads() {
				take(o.Place, false)
			}
		}
		for _, arg := range t.Args {
			if arg.Value.Reads() {
				take(arg.Value.Place, arg.Pass != PassCopy && arg.Pass != PassMove)
			}
		}
		for _, d := range t.Dests {
			take(d, false)
		}
	}
	out.roots = rootsOf(list)
	if len(out.roots) == 0 {
		return out
	}
	out.copies = copies
	out.needs = c.needed(copies, at, used)
	out.moves = c.movesOn(out.roots)
	return out
}

// movesOn reports whether one of the variables, a borrow, is given a place by more than one
// statement.
func (c *staleCheck) movesOn(roots []int32) bool {
	given := make([]int32, len(c.f.Locals))
	for _, block := range c.f.Blocks {
		for _, s := range block.Stmts {
			if (s.Kind == StmtAssign || s.Kind == StmtBorrow) && !s.Dest.Global && len(s.Dest.Proj) == 0 {
				given[s.Dest.Root]++
			}
		}
		for _, d := range block.Term.Dests {
			if !d.Global {
				given[d.Root]++
			}
		}
	}
	for _, root := range roots {
		if root >= 0 && c.number[root] >= 0 && given[root] > 1 {
			return true
		}
	}
	return false
}

// leaveApart is called when a borrow is about to be given places. It marks every place that shares
// nothing with any of them: once the borrow has them, that is known of it by its number, and stays
// known while it goes on into parts of what it has.
func (c *staleCheck) leaveApart(d int32, made []reach) {
	if len(made) == 0 {
		return
	}
	for i := range c.st {
		if int32(i) == d {
			continue
		}
		c.work += len(c.st[i].reach) * len(made)
		for j := range c.st[i].reach {
			r := &c.st[i].reach[j]
			clear := true
			for k := 0; k < len(made) && clear; k++ {
				clear = apart(made[k], *r) || sidesApart(&made[k], r)
			}
			if !clear {
				continue
			}
			r.sides = addSide(r.sides, side{base: d, says: partSoon})
		}
	}
}

// liesHere says of each place that a borrow was given that it lies in what the borrow refers to.
func (c *staleCheck) liesHere(d int32) {
	for i := range c.st[d].reach {
		r := &c.st[d].reach[i]
		r.sides = addSide(r.sides, side{base: d})
	}
}

// numbered returns the edge that an operand gives which is a constant, and one that nothing is
// known of for every other.
func numbered(o Operand) edge {
	if o.Kind != OperandConst {
		return edge{}
	}
	x, ok := constant.ToInt(o.Value)
	if !ok || !x.Fits(63, true) {
		return edge{}
	}
	return edge{known: true, local: -1, num: int64(x.Uint64())}
}

// maxPairs is how many pairs of parts rootsOf compares. In a function that takes more, every slice
// counts as one that is divided.
const maxPairs = 1 << 22

// rootsOf returns the variables of which two parts are taken that share nothing, the one of them to
// be referred to.
func rootsOf(list []taking) []int32 {
	out := []int32{}
	lent := 0
	for _, t := range list {
		if t.lends {
			lent++
		}
	}
	all := int64(lent)*int64(len(list)) > maxPairs
	for _, x := range list {
		if !x.lends {
			continue
		}
		found := all
		for i := 0; i < len(out) && !found; i++ {
			found = out[i] == x.root && !all
		}
		if found && !all {
			continue
		}
		for i := 0; i < len(list) && !found; i++ {
			y := list[i]
			found = x.root == y.root && x.at == y.at && (before(x.high, y.low) || before(y.high, x.low))
			if found {
				out = append(out, x.root)
			}
		}
		if all && !listedRoot(out, x.root) {
			out = append(out, x.root)
		}
	}
	return out
}

func listedRoot(list []int32, root int32) bool {
	for _, have := range list {
		if have == root {
			return true
		}
	}
	return false
}

// copiesOf returns, by local, the variable that a temporary is given the value of by the one
// statement that gives it any, or -1, and the block of that statement. The variable is an integer
// that no raw pointer leads to: such a pointer may change it and say nothing.
func (c *staleCheck) copiesOf() ([]int32, []int32) {
	copies, at, given := []int32{}, []int32{}, make([]int32, len(c.f.Locals))
	for range c.f.Locals {
		copies = append(copies, -1)
		at = append(at, -1)
	}
	named := make([]bool, len(c.f.Locals))
	for b, block := range c.f.Blocks {
		for _, s := range block.Stmts {
			if s.Kind == StmtAssign && s.Rv == RvAddr && !s.Base.Global {
				named[s.Base.Root] = true
			}
			if s.Kind != StmtAssign && s.Kind != StmtBorrow && s.Kind != StmtSwap && s.Kind != StmtHeld || s.Dest.Global {
				continue
			}
			t := s.Dest.Root
			given[t]++
			whole := len(s.Dest.Proj) == 0 && s.A.Kind == OperandCopy && !s.A.Place.Global && len(s.A.Place.Proj) == 0
			if s.Kind != StmtAssign || s.Rv != RvUse && s.Rv != RvConvert || !whole || c.f.Locals[t].Kind != LocalTemp || c.number[t] >= 0 || c.f.Locals[t].Type != types.Int {
				continue
			}
			if v := c.f.Locals[s.A.Place.Root]; v.Kind != LocalTemp && c.number[s.A.Place.Root] < 0 && c.p.Types.IsInteger(v.Type) {
				copies[t], at[t] = s.A.Place.Root, int32(b)
			}
		}
		for _, d := range block.Term.Dests {
			if !d.Global {
				given[d.Root]++
			}
		}
	}
	for t, v := range copies {
		if v >= 0 && (given[t] != 1 || named[v]) {
			copies[t] = -1
		}
	}
	return copies, at
}

// needed returns, by block, the temporaries that have to have their values where the block starts.
// used has, by block, those that it takes a part with, and at where each gets its value.
func (c *staleCheck) needed(copies []int32, at []int32, used [][]int32) [][]int32 {
	before, out := [][]int32{}, [][]int32{}
	for range c.f.Blocks {
		before = append(before, []int32{})
		out = append(out, []int32{})
	}
	for b, block := range c.f.Blocks {
		for _, to := range ways(block.Term) {
			before[to] = append(before[to], int32(b))
		}
	}
	for b := range c.f.Blocks {
		for _, t := range used[b] {
			if copies[t] < 0 {
				continue
			}
			work := []int32{int32(b)}
			for i := 0; i < len(work); i++ {
				one := work[i]
				if one == at[t] || among(out[one], t) {
					continue
				}
				out[one] = withOne(out[one], t)
				work = append(work, before[one]...)
			}
		}
	}
	return out
}

// dividedAt reports whether the function takes parts that share nothing of what a place starts at.
func (c *staleCheck) dividedAt(place Place) bool {
	if len(c.parts.roots) == 0 {
		return false
	}
	if place.Global {
		return listedRoot(c.parts.roots, -place.Root-1)
	}
	return listedRoot(c.parts.roots, place.Root)
}

// edgeAt returns the edge that a local gives where the walk stands: the value of a variable, while
// the variable still has it.
func (c *staleCheck) edgeAt(local int32) edge {
	if v := c.parts.copies[local]; v >= 0 && among(c.equal, local) {
		return edge{known: true, local: v}
	}
	return edge{}
}

// sideAt returns the side of an element, from the index in a step.
func (c *staleCheck) sideAt(step Proj) (edge, edge) {
	if step.Local < 0 {
		return edge{known: true, local: -1, num: step.Const}, edge{known: true, local: -1, num: step.Const + 1}
	}
	low := c.edgeAt(step.Local)
	high := low
	high.past = true
	return low, high
}

// withSide returns places with one side more.
func withSide(made []reach, s side) []reach {
	if !s.low.known && !s.high.known {
		return made
	}
	out := []reach{}
	for _, r := range made {
		if !hasSide(r.sides, s) {
			r.sides = addSide(r.sides, s)
		}
		out = append(out, r)
	}
	return out
}

// takenBy gives places the sides that the indices of a place of the program say, from which they
// were found. base is what the place starts at, as a side has it.
func (c *staleCheck) takenBy(made []reach, place Place, base int32) []reach {
	if !c.dividedAt(place) || !keepsParts(place) || base >= 0 && c.st[base].many {
		return made
	}
	for i, step := range place.Proj {
		if step.Kind == ProjIndex {
			low, high := c.sideAt(step)
			made = withSide(made, side{base: base, at: int32(i), low: low, high: high})
		}
	}
	return made
}

// cutOut gives the places that a window was made of the side that its bounds say. A window of a slice that a local owns is a
// part of the local itself, also where the elements are views, so that the local has a number.
func (c *staleCheck) cutOut(made []reach, s Stmt, through int32) []reach {
	if !c.dividedAt(s.Base) || !keepsParts(s.Base) || through >= 0 && (through != c.dep(s.Base) || c.st[through].many) {
		return made
	}
	ends := [2]edge{}
	low, high, past := partTaken(s)
	for i, o := range []Operand{low, high} {
		ends[i] = numbered(o)
		if o.Kind == OperandCopy && !o.Place.Global && len(o.Place.Proj) == 0 {
			ends[i] = c.edgeAt(o.Place.Root)
		}
	}
	return withSide(made, side{base: through, at: int32(len(s.Base.Proj)), low: ends[0], high: edgeEnd(ends[1], past)})
}

// partTaken returns the bounds of the part that a window is made of, or that is held for a call. past is
// set for one element: the part ends one behind the second bound.
func partTaken(s Stmt) (Operand, Operand, bool) {
	if s.Kind == StmtBorrow && len(s.Args) != 0 {
		return s.Args[0], s.Args[0], true
	}
	return s.A, s.B, false
}

// edgeEnd returns an edge, or with past the one that lies one behind it.
func edgeEnd(e edge, past bool) edge {
	if past && e.known && e.local < 0 {
		e.num++
	} else if past {
		e.past = true
	}
	return e
}

// keepsParts reports whether everything that the steps of a place lead to is a part of what the
// step before leads to, and of nothing else. What a borrow or a shared value leads to may be
// found in two places.
func keepsParts(place Place) bool {
	return keepsSteps(place.Proj)
}

func keepsSteps(steps []Proj) bool {
	for _, step := range steps {
		if step.Kind == ProjLent || step.Kind == ProjShared {
			return false
		}
	}
	return true
}

// follows says what a statement does to the temporaries that have the value of a variable.
func (c *staleCheck) follows(s Stmt) {
	if len(c.parts.roots) == 0 || s.Kind != StmtAssign || s.Dest.Global || len(s.Dest.Proj) != 0 {
		return
	}
	if t := s.Dest.Root; c.parts.copies[t] >= 0 {
		c.equal = withOne(c.equal, t)
	}
}

// varies says that a variable is changed: what was known by its value is known no longer.
func (c *staleCheck) varies(place Place) {
	if len(c.parts.roots) == 0 || place.Global || len(place.Proj) != 0 || !c.p.Types.IsInteger(c.f.Locals[place.Root].Type) {
		return
	}
	c.unequal(place.Root)
}

// unequal is varies for one local, or for every one with -1.
func (c *staleCheck) unequal(v int32) {
	if len(c.parts.roots) == 0 {
		return
	}
	kept := []int32{}
	for _, t := range c.equal {
		if v >= 0 && c.parts.copies[t] != v {
			kept = append(kept, t)
		}
	}
	c.equal = kept
	is := func(e edge) bool { return e.known && e.local >= 0 && (v < 0 || e.local == v) }
	for i := range c.st {
		fewer := false
		for j, r := range c.st[i].reach {
			named := false
			for _, s := range r.sides {
				named = named || is(s.low) || is(s.high)
			}
			if !named {
				continue
			}
			sides := []side{}
			for _, s := range r.sides {
				other := is(s.low) || is(s.high)
				if is(s.low) {
					s.low = edge{}
				}
				if is(s.high) {
					s.high = edge{}
				}
				if !other || (s.low.known || s.high.known) && !hasSide(sides, s) {
					sides = append(sides, s)
				}
			}
			c.st[i].reach[j].sides = sides
			fewer = true
		}
		if fewer {
			c.oneOfEach(i)
		}
	}
}

// anotherSlice says that a parameter which was lent a slice for reading is given another window:
// where the parts of the one that was there lie in the new one is not known.
func (c *staleCheck) anotherSlice(param int32) {
	for i := range c.st {
		fewer := false
		for j, r := range c.st[i].reach {
			if len(r.sides) == 0 || r.place.Global || r.place.Root != param {
				continue
			}
			sides := []side{}
			for _, s := range r.sides {
				if s.base >= 0 || s.says == partLost {
					sides = append(sides, s)
				}
			}
			fewer = fewer || len(sides) != len(r.sides)
			c.st[i].reach[j].sides = sides
		}
		if fewer {
			c.oneOfEach(i)
		}
	}
}

// oneOfEach makes one of the reaches of a dependent local that are known alike now.
func (c *staleCheck) oneOfEach(i int) {
	old := c.st[i].reach
	c.st[i].reach = make([]reach, 0, len(old))
	for _, r := range old {
		c.add(&c.st[i], r)
	}
}

// equalAt returns the temporaries that have the value of their variable, of those that a block has
// to know that of.
func (c *staleCheck) equalAt(to int32) []int32 {
	out := []int32{}
	if len(c.parts.roots) == 0 {
		return out
	}
	for _, t := range c.equal {
		if among(c.parts.needs[to], t) {
			out = append(out, t)
		}
	}
	return out
}
