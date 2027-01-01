package mir

import (
	"strconv"

	"github.com/comeback-lang/comeback/internal/types"
)

// The third net under memory safety. A dependent local refers to storage that
// something else owns: a borrow, a window, the hold of a loop. This pass follows, for
// every such local, the places it may refer to, and marks it stale wherever one of
// those places is changed, moved from or freed. A stale local that is used is a
// dangling borrow.
//
// It runs after drop elaboration, so that it sees every free of the program as a
// statement, which the ownership checker does not. It is written apart from that
// checker and shares nothing with it. It asks one question only, whether what a borrow
// refers to is still there, and needs no liveness for it: a local that is stale and
// never used again is no mistake.
//
// The pass must never reject a program that is right, so it marks a local stale only
// when it is sure: where it no longer knows how far into a value a borrow reaches, a
// write to a part of that value marks nothing. What it finds is a defect of the
// compiler, never of the program.

// VerifyBorrows checks the borrows of a program that drop elaboration has been
// through. It returns one line for each problem found.
func VerifyBorrows(p Program) []string { return VerifyBorrowsBut(p, []bool{}) }

// VerifyBorrowsBut is VerifyBorrows without the functions that skip names.
func VerifyBorrowsBut(p Program, skip []bool) []string {
	problems := []string{}
	names := globalsNamed(p)
	for i, f := range p.Funcs {
		if left(skip, i) {
			continue
		}
		c := newStaleCheck(p, f)
		c.names = names
		c.run()
		if begun, marks := p.begunWith(f); len(marks) > 0 && len(c.problems) == 0 {
			c = newStaleCheck(p, begun)
			c.names, c.begun, c.marks = names, true, marks
			c.run()
		}
		problems = append(problems, c.problems...)
		v := verifier{p: p, f: f, problems: []string{}}
		v.keeping()
		v.turns()
		problems = append(problems, v.problems...)
	}
	return problems
}

// The limits of the pass. A borrow that is made through another, turn after turn of a
// loop, reaches ever further in. So the pass follows a place for maxReachDepth steps, or
// for as many as the function names itself, up to maxNamedDepth (see measure): past that it
// keeps the place it has and notes that the borrow reaches further. In the same way it
// keeps apart maxReach places of a local, or as many as the function gives it by name, up to
// maxNamed. A local that may refer to more gives up those that start at one owner: it keeps
// the place they all lie in, as a place that was not followed to its end, with what the
// borrows tell of each. It is not followed at all when the owners alone are too many, or the
// kinds of their places are more than maxKinds times maxReach, unless the owners past the
// limit are parameters that the caller lent for reading. Of one place a local keeps up to
// maxKnown reaches that differ in what the borrows tell of them.
const (
	maxReachDepth = 8
	maxNamedDepth = 32
	maxReach      = 16
	maxNamed      = 32
	maxKnown      = 16
	maxKinds      = 8
)

// maxWays is how many states the pass keeps apart where a block starts. Two ways into a
// block may leave two borrows in places that go together: on one way `x` borrows `a`
// and `y` borrows `b`, on the other `x` borrows `b` and `y` borrows `a`. One state for
// both would say that each may borrow either, and a write through `x` would then seem
// to change what `y` reads. So ways in that leave different states keep them apart,
// and the block is followed once from each. Past maxWays states, a way in that differs
// from a state only in how the borrows got to their places is kept in that state, and
// for any other way all states but the first become one.
//
// A function with very many blocks and very many borrows keeps fewer states apart: a
// state may say something of every borrow that is named in its block or after it. maxCells is
// how many of those a function may have, over all its blocks, and still keep maxWays
// states; one with more keeps fewer in proportion, down to one.
const (
	maxWays  = 8
	maxCells = 1 << 18
)

// maxRounds is how often the pass goes through a function before it gives up, and it
// allows roundsEach more for every borrow of the function. A function with loops inside
// loops settles in a few dozen rounds. A loop that hands what one borrow refers to on to
// the next, through a row of them, takes up to six rounds for each borrow of the row.
const (
	maxRounds  = 1000
	roundsEach = 8
)

// maxWork is how much work the pass may do in a function before it gives the function
// up: how many places it looks at, one at a time, where it puts a place among those a
// borrow refers to, takes a state over a way into a block, compares two states, or asks
// which borrows a write changes, or in which order two deferred calls run. A function
// is allowed workEach more for every borrow in every block. maxHeld is how many places
// the states of all blocks may keep, counted with the locals each borrow was made
// from, heldFrom of which count as one place, and heldEach more for every borrow in
// every block: most of what the pass takes of memory. Both are looked at when a block
// was followed to its end, so a function may go past them by what one block takes;
// the one statement that takes much alone, where the calls that were held back run,
// looks at the work itself. All of this is while the pass learns what the borrows
// refer to: a function that was followed to its end is judged in full, whatever that
// takes.
//
// The functions of the run cases of the test suite take less than a hundredth of
// either. A function with dozens of borrows that are given one another's places in a
// loop takes more than any limit, as does a row of some hundreds of borrows that are
// each made from the one before, over some thousands of blocks, and the pass says
// nothing of it: the ownership checker has accepted the function, and this pass is
// there to check that work a second time, where it can do so in a time and in a memory
// that the one who waits for cb can bear. A way to follow such a function with less
// work knows less of it, and what it would find are mostly places that it takes for one
// where they are two: a correct program that does not compile. A row of up to about a
// hundred borrows stays within what each borrow adds, and is checked over any number
// of blocks: what that takes grows with the length of the function.
const (
	maxWork  = 1 << 27
	workEach = 256
	maxHeld  = 1 << 20
	heldEach = 4
	heldFrom = 16
)

// reach is one place a dependent local may refer to. The place starts at an owner, a
// parameter or a package variable.
type reach struct {
	place Place
	// deep is set when the local refers to a part of the place that the pass did
	// not follow.
	deep bool
	// hold is set for the hold of a loop that copies its elements: the local stays
	// good while the place itself is not replaced, whatever is written inside it.
	hold bool
	// writes is set for a place that a function value, or a deferred call, writes
	// when it runs.
	writes bool
	// within is set, with writes, for a slice or a map whose elements alone are written.
	within bool
	// keep is set for a variable that a deferred call reaches where it is: the local
	// stays good while the variable is there, whatever is written to it.
	keep bool
	// then is set for what a function value needs as it was when the value was made,
	// whenever it is called: what it borrows from under a clause, the receiver of a
	// method value that only reads it, and what a view borrows that it reaches. A deferred
	// call that is given the value does not find such a place where it is. Where it writes
	// the place, by names the value, by which the program may write it until then.
	then bool
	// slot is set for a local that has a window, where what is borrowed is the slice that
	// is there and not its elements (see WindowIn).
	slot bool
	// all is set, with deep, for a place that the local gave up following into: it
	// refers to more places in it than the pass keeps apart. Every place of the local
	// that lies in it is kept in this one way.
	all bool
	// beyond is, for a place that was given up, how many of the steps it gave up went to what a borrow leads to. What a view
	// borrows is no part of the variable that holds the view, also where the pass has forgotten which view it is.
	beyond int32
	// any is set, with deep, for what a call lends: a part of the place that only the
	// function which was called knows. The local holds to all of the place, whichever part
	// it is, so a write to any part of it makes the local stale.
	any bool
	// behind is set for what a borrow of a view refers to because the view there borrows it: the borrow does not lead
	// there itself. That tells the two apart where the place has views of that type in it (see also Program.Behind).
	behind bool
	// sum is set for a reach that stands for more reaches of its place than the local
	// keeps apart. Its list has the borrows that tell the same of all of them, and every
	// reach of the place that comes after becomes one with it.
	sum bool
	// by is set for what a deferred function literal reaches through a borrow of the
	// function around it, where the borrow leads: one more than the number of that
	// borrow among the dependent locals. The local stays good when the place is
	// written through that borrow and the write leaves the place where it is (see
	// spared); a write by any other way makes it stale like every other reach.
	by int32
	// led is set for what a function literal reaches through a borrow of the function
	// around it, numbered as by is. It changes nothing while the function value is
	// called where it stands; a `defer` statement that is given the value makes it by,
	// and leaves led as it is.
	led int32
	// view is set for what a view borrows that a function value reaches where the view is:
	// one more than the number of the view among the dependent locals. A `defer` statement
	// that is given the function value leaves such a place out, since the deferred call finds
	// what the view borrows when it runs.
	view int32
	// turn is set for what the function around a loop says of the body of the loop: one more than the number of the body.
	// What a call that the body puts off writes, and what the body leads a borrow to that no such call changes, were
	// compared in the body, turn for turn (see Func.Undone). In a body it is ledBefore for what a slot led to before
	// the loop.
	turn int32
	// way is set beside turn for a place from before the loop: one more than the number of the local of the slot, or of the
	// view, that led there when the loop began. It is below zero for what is held by that slot itself (see compared).
	way int32
	// back is, where by or led is set, how many places that borrow was given since:
	// 0, 1, or maxBack for that many and more. A write through the borrow, or through
	// a local that was made from it, is a write through the borrow as it stood then
	// only if the counts agree.
	back int32
	// facts has what is known of the ways through the function that the place is met
	// on, six numbers for each borrow it says something of, the borrows in rising
	// order: the number of the borrow among the dependent locals; the fewest and the
	// most places that the borrow was given on such a way after its first one, the one
	// it was given when it referred to nothing, where maxGiven stands for that many
	// and for more; where the borrow was last given a place, as here makes it, or 0
	// where the ways differ in that; a number that stands for all the statements
	// that gave the borrow a place, in their order, or 0 where the ways differ in
	// that; and 1 where the count is one from the first place of the borrow on every
	// way, 0 where it is only the same in every fact about the borrow that is met on
	// one way. Two places whose facts cannot both hold are never met on one way,
	// whatever the places are.
	facts []int32
	// kin has the results by which the place was reached, of calls that return several places
	// of what they are lent, the first call first: two numbers for each of them, one that
	// stands for the call and the local that has the result. The function that was called
	// answers for it that the places it returns share nothing, so a write to one of them, or
	// to what was made from it, leaves what was made from another as it is. some is set where
	// more calls follow that the list does not name.
	kin  []int32
	some bool
	// part is set for what one of several values borrows that a local has together, each from
	// what its own clause says (Stmt.Part): the place of that value among them, from 1. It is
	// everyValue where one clause speaks of all of them.
	part int32
	// sides has the parts of slices and arrays that the place lies in (see parts.go).
	sides []side
	// made has the borrows the place was reached through, the nearest one last, with where
	// each of them stood then.
	made []stand
	// tail has, for a place that was not followed to its end, the steps that were
	// left off it. They mean something through made only: from what a listed borrow
	// referred to, the local refers to the steps of the place past that borrow's
	// place, if those are known, and then the steps of tail from off.
	tail []Proj
}

// reaches is what the pass knows of one dependent local at one point.
type reaches struct {
	reach []reach
	// from has the dependent locals the value was made through, by their numbers in
	// rising order: a write through the local is a write through each of them too, and
	// leaves them good. A local that was given something else to refer to since is
	// there by the number that earlier makes of it, and by the number that older
	// makes of it once that happened again: a write through this local is no longer
	// a write through that one, and it still is a write to what that one led to
	// then, which matters to what a deferred call reaches by it as it stood then.
	from []int32
	// stale is where what the local refers to was changed, moved or freed, as a
	// position that staleAt decodes, or 0.
	stale int32
	// lost is set when the pass gave up on the local.
	lost bool
	// many is set for a value that refers to several places at once, as a function
	// value does that captured two variables. A borrow or a window refers to one.
	many bool
	// parts is set for a function value or a deferred call that reaches a variable and what
	// the variable holds, both at once, and nothing else.
	parts bool
	// none is set where the state stands for a way on which the local refers to nothing
	// too, as a call does that is held back on some ways only.
	none bool
	// blind is set where the local may refer to something that the pass does not follow:
	// what a raw pointer points at, or the result of a call. Without it a local that
	// refers to nothing holds no elements.
	blind bool
	// spoiled is kept for a deferred call that is given a view where it is: the numbers of
	// the views it was given and that borrow something which was changed while the call was
	// held back, in rising order. A view that gets a new value is taken off the list. That
	// the view is stale does not tell: it may have become so on a way without the call.
	spoiled []int32
}

// maxMade is how many borrows a place remembers that it was reached through, and
// maxTail how many steps a place that was not followed to its end keeps beside it. A view
// that a literal makes takes three of the borrows: the window or the borrow that the field
// is given, the literal, and the variable.
const (
	maxMade = 16
	maxTail = 16
)

// stand is what the list of a reach has of one borrow that the place was reached through:
// which place the borrow referred to then, and what was done with the borrow since. A cursor
// that moves on through itself leaves what was made from it known by where it stood. The
// pass follows the borrow back so many places, and compares two places by a borrow only
// where it stood at one place both times.
type stand struct {
	// d is the number of the borrow among the dependent locals.
	d int32
	// stem is how many steps of the place are the place that the borrow referred to, or
	// minus one more than that where the borrow referred to a part of it which the pass
	// did not follow; off is where in the tail the steps from there begin.
	stem int32
	off  int32
	// back is how many places the borrow was given since: up to maxStands, farBack for
	// more than that, and unknownBack where the ways that the reach stands for differ.
	// Of a borrow with either of the last two, the other numbers are 0.
	back int32
	// gave has the statements that gave the borrow those places, as here makes them, the
	// last one first. What the lists of two reaches have there of one borrow is the same as
	// far as both go, or the two are never met on one way through the function.
	gave [maxStands]int32
	// old is set where the borrow referred to nothing for a time since. A fact about the
	// borrow counts its places from then on, and says nothing of a place before that.
	old bool
	// aside is set, with unknownBack, for a value that refers to several places at once, and
	// for what the list of a place in it said before the place was given up: a write to the
	// place is a write through the borrow. Two places are compared without it, by where they
	// lie, which is known as well as it is where the list has nothing.
	aside bool
}

// maxStands is how far the list of a reach counts the places a borrow was given since the
// place was reached through it. farBack and unknownBack stand for what is not a count.
const (
	maxStands   = maxGiven - 1
	farBack     = maxStands + 1
	unknownBack = maxStands + 2
)

// through returns the list of a place that was reached through one more borrow: it
// referred to a place of so many steps, or to a part of it that was not followed, and
// the steps from there begin at off in the tail.
func through(made []stand, d int32, stem int, deep bool, off int) []stand {
	out := make([]stand, 0, len(made)+1)
	out = append(out, made...)
	known := 0
	for _, b := range made {
		if !bare(b) {
			known++
		}
	}
	if known >= maxMade {
		out = withoutFirst(out)
	}
	if deep {
		stem = -stem - 1
	}
	out = append(out, stand{d: d, stem: int32(stem), off: int32(off)})
	return out
}

// withoutFirst returns a list that no longer says where the first of its borrows stood,
// of those it says that of. It says still that the place was reached through the borrow.
func withoutFirst(made []stand) []stand {
	out := []stand{}
	gone := false
	for _, b := range made {
		if gone || bare(b) {
			out = append(out, b)
			continue
		}
		gone = true
		out = withUnknown(out, b.d)
	}
	return out
}

// withUnknown returns a list that says of a borrow that the place was reached through it
// at a time that is not known.
func withUnknown(made []stand, d int32) []stand {
	unknown := stand{d: d, back: unknownBack}
	if !listed(made, unknown) {
		made = append(made, unknown)
	}
	return made
}

// byAny returns the list of a place that was reached through one more local, which refers to
// several places at once. Where the steps are not kept that the place gave up, the list no
// longer says where its borrows stood.
func byAny(r reach, gaveUp bool, d int32) []stand {
	if gaveUp {
		return withAside(onlyBy(r.made), d)
	}
	out := []stand{}
	out = append(out, r.made...)
	return withAside(out, d)
}

// onlyBy returns the list of a place whose steps are given up: the borrows that it was reached
// through as they stand, and nothing of where they stood.
func onlyBy(made []stand) []stand {
	out := []stand{}
	for _, b := range made {
		if b.back == 0 || bare(b) {
			out = withAside(out, b.d)
		}
	}
	return out
}

// withAside returns a list that says of a borrow that the place was reached through it, and
// nothing by which two places are compared.
func withAside(made []stand, d int32) []stand {
	aside := stand{d: d, back: unknownBack, aside: true}
	if !listed(made, aside) {
		made = append(made, aside)
	}
	return made
}

// further returns a tail with more steps, an index taken for any index, and whether
// that is still short enough to keep.
func further(tail []Proj, steps []Proj) ([]Proj, bool) {
	out := make([]Proj, 0, len(tail)+len(steps))
	out = append(out, tail...)
	for _, step := range steps {
		if step.Kind == ProjIndex {
			step = anyIndex()
		}
		out = append(out, step)
	}
	return out, len(out) <= maxTail
}

// start returns the place a borrow referred to when a place was reached through it,
// from the place and the second number of the borrow, and whether the borrow referred
// to a part of it that was not followed.
func start(place Place, stem int32) (Place, bool) {
	deep := stem < 0
	if deep {
		stem = -stem - 1
	}
	out := Place{Global: place.Global, Root: place.Root, Proj: []Proj{}}
	for k := 0; k < int(stem) && k < len(place.Proj); k++ {
		out.Proj = append(out.Proj, place.Proj[k])
	}
	return out, deep
}

// away returns the steps from what the borrow at k in the list of a reach referred to,
// to what the reach refers to.
func away(r reach, k int) []Proj {
	out := []Proj{}
	if stem := r.made[k].stem; stem >= 0 {
		for i := int(stem); i < len(r.place.Proj); i++ {
			out = append(out, r.place.Proj[i])
		}
	}
	for i := int(r.made[k].off); i < len(r.tail); i++ {
		out = append(out, r.tail[i])
	}
	return out
}

// inside reports whether a place is another one or a part of it, indices apart.
func inside(part Place, whole Place) bool {
	return part.Global == whole.Global && part.Root == whole.Root && alikeSteps(part, whole) == len(whole.Proj)
}

// sameSteps reports whether two lists of steps are written alike, indices apart.
func sameSteps(a []Proj, b []Proj) bool {
	return samePlaces(Place{Proj: a}, Place{Proj: b})
}

// earlier is the number a list has for what a borrow referred to before it was last
// given something else to refer to.
func earlier(d int32) int32 {
	return -d - 1
}

// maxLocals is more than the number of locals of any function.
const maxLocals = 1 << 24

// maxBack is how far the pass counts the places a borrow was given since a deferred
// call took what it led to, and since a local was made from it.
const maxBack = 2

// asThen is the number a list of the locals a value was made through has for a borrow
// as it stood so many places back: the borrow's own number for none, the number that
// earlier makes of it for one, and the number that older makes of it for more.
func asThen(d int32, back int32) int32 {
	switch back {
	case 0:
		return d
	case 1:
		return earlier(d)
	}
	return older(d)
}

// fromBefore returns a list of the locals a value was made through as it is once one of
// them is given something else to refer to: what was made through that local as it
// stood is made through it as it stood one place back, and so on.
func fromBefore(from []int32, d int32) []int32 {
	out := from
	if among(out, earlier(d)) {
		out = withOne(withoutOne(out, earlier(d)), older(d))
	}
	if among(out, d) {
		out = withOne(withoutOne(out, d), earlier(d))
	}
	return out
}

// older is the number such a list has for a local that was given something else to refer
// to more than once since.
func older(d int32) int32 {
	return -d - 1 - maxLocals
}

// bare reports whether the list of a reach says of a borrow only that the place was
// reached through it, and no longer where the borrow stood then.
func bare(b stand) bool {
	return b.back > maxStands
}

// maxGiven is how far the pass counts the places a borrow was given one after another,
// and maxFacts of how many borrows a place keeps a fact.
const (
	maxGiven = 8
	maxFacts = 16
)

// The facts of a place say on which ways through the function it is met. A cursor that
// goes down a list has its first place, then its second, and so on, and a borrow that
// was made from it at its second place is never met with the cursor at its second place
// once the cursor has gone on: the count tells the turns of a loop apart where the
// places alone are the same. Where a cursor is moved by one loop or by another, the
// statement that moved it last tells the two ways apart where the counts are the same.
//
// What makes the facts right: on one way through the function, at one point, every fact
// about a borrow says the same. A borrow gets its fact where it is given a place while
// it refers to nothing on every way there, and every place that is reached through it
// from then on takes the fact along. Each time the borrow is given another place, every
// fact about it in the state counts one more and names that statement, and the place it
// is given has a fact that agrees with every one of them: the fewest and the most that
// any fact about the borrow in the state says, counted on. Where the pass gave up on
// the borrow, or it holds several things, or a place of it has no fact about it, the
// new place says only that this statement gave it, and that it is not the first. A
// value that is copied whole, made of several parts or lent has no fact about itself
// on its places. When the borrow starts anew, every fact about it is dropped. So two facts
// about one borrow that cannot both hold come from two ways.
//
// A state may stand for several ways, and the facts about a borrow that it has are
// those of all of them: the places the borrow has are of some ways, and a place that
// was reached through the borrow may be of another, on which the borrow refers to
// nothing now. That is why the fact of a new place is taken from every fact about the
// borrow in the state, and not only from the places the borrow has. Its count is not
// one from the first place of the borrow on every way, and the lists of a way may
// still name the borrow as it was before. So such a fact is marked, and its count is never
// held against a list.

// factSize is how many numbers a fact has.
const factSize = 6

// factAt returns where the facts have one about a borrow, or -1.
func factAt(facts []int32, d int32) int {
	for i := 0; i+factSize <= len(facts); i += factSize {
		if facts[i] == d {
			return i
		}
	}
	return -1
}

// rowAfter returns the number that stands for the statements that gave a borrow its
// places, once one more statement did. Two rows of statements that differ have two
// numbers, but for chance, and chance only makes the pass know less. The number of no
// row is 0, which says that the row is not known.
func rowAfter(row int32, at int32) int32 {
	if row == 0 {
		return 0
	}
	next := (int64(row)*1000003 + int64(at)) % 2147483629
	return int32(next) + 1
}

// withFact returns facts with one more, about a borrow: the fewest and the most places
// it was given, where it was given the last, the number of the row of statements that
// gave it its places, and whether the count is one from its first place. Facts that are
// full, or have one about the borrow, take none.
func withFact(facts []int32, d int32, fewest int32, most int32, at int32, row int32, sure int32) []int32 {
	if factAt(facts, d) >= 0 || len(facts) >= factSize*maxFacts {
		return facts
	}
	out := []int32{}
	put := false
	for i := 0; i+factSize <= len(facts); i += factSize {
		if !put && facts[i] > d {
			out = append(out, d, fewest, most, at, row, sure)
			put = true
		}
		out = append(out, facts[i], facts[i+1], facts[i+2], facts[i+3], facts[i+4], facts[i+5])
	}
	if !put {
		out = append(out, d, fewest, most, at, row, sure)
	}
	return out
}

// onceMore returns a count of places with one more, as far as the pass counts.
func onceMore(count int32) int32 {
	if count < maxGiven {
		return count + 1
	}
	return count
}

// factsBefore returns facts as they are once a borrow was given another place at a
// statement, and whether they are others. anew is as for madeBefore: the fact about the
// borrow is of a time that is over, and is left out.
func factsBefore(facts []int32, d int32, anew bool, at int32) ([]int32, bool) {
	k := factAt(facts, d)
	if k < 0 {
		return facts, false
	}
	out := []int32{}
	for i := 0; i+factSize <= len(facts); i += factSize {
		if i != k {
			out = append(out, facts[i], facts[i+1], facts[i+2], facts[i+3], facts[i+4], facts[i+5])
			continue
		}
		if anew {
			continue
		}
		out = append(out, d, onceMore(facts[i+1]), onceMore(facts[i+2]), at, rowAfter(facts[i+4], at), facts[i+5])
	}
	return out, true
}

// bothFacts returns what the facts of two places both allow: the facts of a place that
// stands for the two. A borrow that only one of them has a fact about has none.
func bothFacts(a []int32, b []int32) []int32 {
	out := []int32{}
	for i := 0; i+factSize <= len(a); i += factSize {
		j := factAt(b, a[i])
		if j < 0 {
			continue
		}
		fewest, most, at, row, sure := a[i+1], a[i+2], a[i+3], a[i+4], a[i+5]
		if b[j+1] < fewest {
			fewest = b[j+1]
		}
		if b[j+2] > most {
			most = b[j+2]
		}
		if b[j+3] != at {
			at = 0
		}
		if b[j+4] != row {
			row = 0
		}
		if b[j+5] == 0 {
			sure = 0
		}
		out = append(out, a[i], fewest, most, at, row, sure)
	}
	return out
}

// sameFacts reports whether two lists of facts are the same.
func sameFacts(a []int32, b []int32) bool {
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

// apart reports whether what is known of two reaches says that they are never met on
// one way through the function: a fact of each about one borrow, and the two cannot
// both hold, by the count, by the last statement or by the row of statements; or the lists
// of both name a borrow, and other statements gave it its last places; or a fact of one and
// the list of the other cannot both hold, as since has it.
func apart(a reach, b reach) bool {
	for i := 0; i+factSize <= len(a.facts); i += factSize {
		j := factAt(b.facts, a.facts[i])
		if j < 0 {
			continue
		}
		if a.facts[i+2] < b.facts[j+1] || b.facts[j+2] < a.facts[i+1] {
			// maxGiven stands for more too, and is the most that fewest can be: a
			// count that is open at the top is below no other.
			return true
		}
		if a.facts[i+3] != 0 && b.facts[j+3] != 0 && a.facts[i+3] != b.facts[j+3] {
			return true
		}
		if a.facts[i+4] != 0 && b.facts[j+4] != 0 && a.facts[i+4] != b.facts[j+4] {
			return true
		}
	}
	for _, x := range a.made {
		for _, y := range b.made {
			for k := 0; x.d == y.d && k < maxStands && x.gave[k] != 0 && y.gave[k] != 0; k++ {
				if x.gave[k] != y.gave[k] {
					return true
				}
			}
		}
	}
	return since(a, b) || since(b, a)
}

// maxKin is how many calls the list of the results by which a place was reached names. In a
// loop the list ends where the ways into the loop part, so only calls that are written one
// after the other, each on what the one before lent, make a long one. Past the end of a list the
// pass takes two places for ones that may share nothing, and says nothing of them.
const maxKin = 32

// byResult returns a reach as one that was reached through a result of a call that returns
// several places.
func byResult(r reach, call int32, result int32) reach {
	if r.some || len(r.kin) >= 2*maxKin {
		r.some = true
		return r
	}
	kin := []int32{}
	kin = append(kin, r.kin...)
	kin = append(kin, call, result)
	r.kin = kin
	return r
}

// bothKin gives a reach the results that two reaches were both reached by.
func bothKin(one reach, other reach) reach {
	if sameKin(&one, &other) {
		return one
	}
	kin := []int32{}
	for i := 0; i < len(one.kin) && i < len(other.kin) && one.kin[i] == other.kin[i] && one.kin[i+1] == other.kin[i+1]; i += 2 {
		kin = append(kin, one.kin[i], one.kin[i+1])
	}
	one.kin, one.some = kin, true
	return one
}

// sameKin reports whether two reaches were reached by the same results.
func sameKin(a *reach, b *reach) bool {
	return a.some == b.some && sameFacts(a.kin, b.kin)
}

// besides reports whether two reaches were reached by two results of one call, or may have
// been, as far as the pass knows. The two are then of places that share nothing. The first
// call that is not the same for both decides: before it, both are of one place.
func besides(a reach, b reach) bool {
	for i := 0; ; i += 2 {
		if (i >= len(a.kin) && !a.some) || (i >= len(b.kin) && !b.some) {
			// One of them is what the other was made from, or was reached beside it.
			return false
		}
		if i >= len(a.kin) || i >= len(b.kin) {
			return true
		}
		if a.kin[i] != b.kin[i] {
			return false
		}
		if a.kin[i+1] != b.kin[i+1] {
			return true
		}
	}
}

// unsure reports whether two reaches were both reached through one borrow, and it is not
// known of one of them where the borrow stood then, or of both. Their places may be of two
// ways through the function, and do not tell that the two meet.
func unsure(a reach, b reach) bool {
	for _, x := range a.made {
		for _, y := range b.made {
			if x.d == y.d && !x.aside && !y.aside && (bare(x) || bare(y)) {
				return true
			}
		}
	}
	return false
}

// since reports whether a fact of one reach and the list of the other cannot both hold:
// the list says that its place was reached through the borrow, how many places the borrow
// was given since, and which statement gave it the last of them, and the fact says that
// another statement did, or that the borrow was given fewer places. Only a count from the
// first place of the borrow says the second: the facts know of no time before that.
func since(a reach, b reach) bool {
	for i := 0; i+factSize <= len(a.facts); i += factSize {
		d, most, last, sure := a.facts[i], a.facts[i+2], a.facts[i+3], a.facts[i+5] != 0
		for _, m := range b.made {
			if m.d != d || m.back == unknownBack {
				continue
			}
			// A count that is open at the top is maxGiven, and the list counts no more.
			if (last != 0 && m.gave[0] != 0 && m.gave[0] != last) || (sure && !m.old && m.back > most) {
				return true
			}
		}
	}
	return false
}

// madeBefore returns a list as it is once a borrow was given something else to refer
// to by the statement at, and whether that is another list. What the list told of the place
// through the borrow, it tells still, of what the borrow referred to one place further back.
// Past maxStands places back the list keeps that the place was reached through the borrow,
// and no longer where the borrow stood.
//
// anew is set as unmade says: the facts count the places of the borrow from here on. What
// the list has of it is of the time before, and is marked so. That is what makes since
// right: a count of places back that is not marked is of the time that the fact about the
// borrow is of.
func madeBefore(made []stand, d int32, anew bool, at int32) ([]stand, bool) {
	out := make([]stand, 0, len(made))
	other := false
	for _, b := range made {
		switch {
		case b.d == d && b.aside:
			other = true // a write to the place is no write through the borrow as it stands now
		case b.d != d || b.back == unknownBack:
			out = append(out, b)
		case b.back < maxStands:
			b.old = b.old || anew
			b.back++
			for k := maxStands - 1; k > 0; k-- {
				b.gave[k] = b.gave[k-1]
			}
			b.gave[0] = at
			out = append(out, b)
			other = true
		default:
			far := stand{d: d, back: farBack, old: b.old || anew}
			other = other || far != b
			if !listed(out, far) {
				out = append(out, far)
			}
		}
	}
	return out, other
}

// listed reports whether a list has a borrow with the same numbers.
func listed(made []stand, b stand) bool {
	for _, have := range made {
		if have == b {
			return true
		}
	}
	return false
}

// sameMade reports whether two lists have the same borrows.
func sameMade(a []stand, b []stand) bool {
	if len(a) != len(b) {
		return false
	}
	for _, m := range a {
		if !listed(b, m) {
			return false
		}
	}
	return true
}

// trimmed returns the list and the tail of a reach without the steps of the tail that
// no borrow of the list begins at any longer: they led from a borrow that was left out
// to the nearest one that is still listed. A tail that no borrow begins in means
// nothing and is dropped whole.
func trimmed(made []stand, tail []Proj) ([]stand, []Proj) {
	if len(made) == 0 || len(tail) == 0 {
		if len(made) == 0 {
			return []stand{}, []Proj{}
		}
		return made, tail
	}
	first := int32(len(tail))
	for _, b := range made {
		if !bare(b) && b.off < first {
			first = b.off
		}
	}
	if first == 0 {
		return made, tail
	}
	out := []stand{}
	for _, b := range made {
		if !bare(b) {
			b.off -= first
		}
		out = append(out, b)
	}
	rest := []Proj{}
	for i := int(first); i < len(tail); i++ {
		rest = append(rest, tail[i])
	}
	return out, rest
}

// among reports whether a rising list of numbers has one.
func among(list []int32, d int32) bool {
	for _, have := range list {
		if have == d {
			return true
		}
	}
	return false
}

// allAmong reports whether a rising list of numbers has all those of another one.
func allAmong(list []int32, more []int32) bool {
	at := 0
	for _, d := range more {
		for at < len(list) && list[at] < d {
			at++
		}
		if at == len(list) || list[at] != d {
			return false
		}
	}
	return true
}

// withAll returns a rising list of numbers with those of another one, and whether that
// added any.
func withAll(list []int32, more []int32) ([]int32, bool) {
	out := make([]int32, 0, len(list)+len(more))
	added := false
	i, j := 0, 0
	for i < len(list) || j < len(more) {
		switch {
		case j == len(more) || (i < len(list) && list[i] < more[j]):
			out = append(out, list[i])
			i++
		case i == len(list) || more[j] < list[i]:
			out = append(out, more[j])
			added = true
			j++
		default:
			out = append(out, list[i])
			i++
			j++
		}
	}
	return out, added
}

// withOne returns a rising list of numbers with one more.
func withOne(list []int32, d int32) []int32 {
	out, _ := withAll(list, []int32{d})
	return out
}

// withoutOne returns a rising list of numbers without one of them.
func withoutOne(list []int32, d int32) []int32 {
	if !among(list, d) {
		return list
	}
	out := []int32{}
	for _, have := range list {
		if have != d {
			out = append(out, have)
		}
	}
	return out
}

// along reports whether a write some steps away from a place changes what lies other
// steps away from the same place. hold is set for the hold of a loop, which a write to a part
// of what it holds leaves good. The step to what a call lends stands in such a list for steps
// that only the function knows.
func along(written []Proj, held []Proj, hold bool) bool {
	for i := 0; i < len(written) && i < len(held); i++ {
		if written[i].Kind == ProjLent || held[i].Kind == ProjLent {
			// From here on either is any part of the place. The part that is written may be
			// the slice that a loop holds, whole.
			return true
		}
		if written[i].Kind == ProjField && held[i].Kind == ProjField && written[i].Field != held[i].Field {
			return false
		}
	}
	if len(written) <= len(held) {
		return true
	}
	return !hold
}

// struck reports whether a write to a place changes what a reach refers to.
//
// Where both were reached through one borrow, that borrow decides. It refers to one
// place at a time and was given as many others since, so it referred to the same place both
// times. If the pass knows two different places for those two times, the write and the
// reach are met together only because the borrow may refer to either here: on no way
// through the function is the one written while the local refers to the other. If it
// knows one place, or does not know, the steps from that place tell: they are known
// even where the place itself was not followed to its end. Where the two share several
// borrows, each tells of the same two places, and the write changes the reach only if
// every one of them says so.
//
// Before all that, the facts and the lists of the two tell: a write and a reach that cannot
// both be on one way are never met either.
//
// Where the two were reached through one borrow, and it is not known of both where the
// borrow stood, nothing ties them together, and their places may be of two ways. The pass
// says nothing of them. It must never refuse a program that is right, and here it cannot
// tell.
//
// Otherwise the places themselves tell, as far as they were followed. A write to a
// place that was not followed to its end, or to a part of a place that the reach was
// not followed into, changes what the reach refers to only if a borrow says so: the
// pass does not know where either ends, and the ownership checker is the net there. What
// a call lends is another matter: whichever part of the place it is, the borrow holds all
// of the place.
func struck(target reach, r reach) bool {
	if (target.place.Root != r.place.Root || target.place.Global != r.place.Global) && (len(target.made) == 0 || len(r.made) == 0) {
		// Two owners and no borrow that ties them, as with most pairs: hits would say no at the end.
		return false
	}
	if apart(target, r) || lentSteps(&target) != lentSteps(&r) {
		// What a view of the caller borrows is no part of the view.
		return false
	}
	if besides(target, r) || sidesApart(&target, &r) {
		return false
	}
	shared := false
	for i, w := range target.made {
		for j, m := range r.made {
			if w.d != m.d || w.back != m.back || bare(w) {
				continue
			}
			a, aDeep := start(target.place, w.stem)
			b, bDeep := start(r.place, m.stem)
			same := samePlaces(a, b)
			switch {
			case aDeep && bDeep:
				same = inside(a, b) || inside(b, a)
			case aDeep:
				same = inside(b, a)
			case bDeep:
				same = inside(a, b)
			}
			if !same {
				return false
			}
			if !along(away(target, i), away(r, j), r.hold) {
				// By this borrow the write leaves the reach as it is. Every borrow
				// the two share tells of the same two places, so one that says so
				// is enough: where another says otherwise, the two lists are of two
				// ways through the function.
				return false
			}
			shared = true
		}
	}
	if shared {
		return true
	}
	if unsure(target, r) || partsLost(&target) || partsLost(&r) {
		return false
	}
	if (target.deep && !target.any) || (r.deep && !r.any && len(target.place.Proj) > len(r.place.Proj)) {
		// Nothing ties the two together, and one of them was not followed to its
		// end: the pass cannot tell whether they meet, and does not say that they do.
		return false
	}
	return hits(target, r)
}

// unmade is called when a dependent local is given something else to refer to. Every
// place that was reached through it is known from then on by what the local referred
// to before, and no longer by what it referred to before that, and every fact about
// the local counts one place more. No other local counts as made through it any
// longer: what was made through it refers to what it referred to before, and the list
// of the locals it was made through says so, as what a deferred call reaches by the
// local says how many places back the call took it. anew is set where the count of its
// places starts again: where its storage ended, or it took the result of a call, and by
// bind for a local that refers to nothing and that nothing in the state counts. A local
// that was given what a raw pointer points at refers to nothing the pass follows either,
// and is counted on as long as something was made from it.
func (c *staleCheck) unmade(d int32, anew bool) {
	for i := range c.st {
		c.st[i].from = fromBefore(c.st[i].from, d)
		c.work += len(c.st[i].reach)
		fewer := false
		for j, r := range c.st[i].reach {
			if (r.by == d+1 || r.led == d+1) && r.back < maxBack {
				// What a deferred call reaches by the local, it reaches by the local
				// as it stood one place further back.
				c.st[i].reach[j].back = r.back + 1
				fewer = true
			}
			if facts, other := factsBefore(r.facts, d, anew, c.here()); other {
				c.st[i].reach[j].facts = facts
			}
			if sides, other := sidesBefore(r.sides, d); other {
				c.st[i].reach[j].sides = sides
				fewer = true
			}
			named := false
			for k := 0; k < len(r.made) && !named; k++ {
				named = r.made[k].d == d
			}
			if !named {
				continue
			}
			if made, other := madeBefore(r.made, d, anew, c.here()); other {
				c.st[i].reach[j].made, c.st[i].reach[j].tail = trimmed(made, r.tail)
				fewer = true
			}
		}
		if fewer {
			c.oneOfEach(i)
		}
	}
}

// blockState is a state that is kept for a block: what it says of the dependent locals
// that refer to something, or did. deps has their numbers in rising order, and have what
// each of them refers to. Of any other local that the block sees, the state says that it
// refers to nothing.
type blockState struct {
	deps []int32
	have []reaches
	// equal has the temporaries that have the value of a variable (see parts.go).
	equal []int32
}

type staleCheck struct {
	p Program
	f Func
	// begun is set for the body of a loop that is asked once more, as begunWith returns it, and marks says of each of
	// its leads whether it holds for the first turn only because a borrow led there before the loop.
	begun bool
	marks []bool
	// runs is set while the calls run that were put off.
	runs   bool
	number []int32 // by local: its number among the dependent locals, or -1
	deps   []int32
	// calls has, by local, a number that stands for the call which gives the local one of
	// several results, or -1.
	calls []int32
	// beside is, by dependent local, the number that stands for what the views borrow
	// which the local refers to, or -1.
	beside []int32
	// waiters has, by dependent local, the locals of the `defer` statements that are given
	// it where it is, by their numbers: it is a view then.
	waiters [][]int32
	// in has the states a block starts in, by block: one for each way in while they
	// are few. A way in is a block that leads here together with the state of that
	// block it was followed from; origin has the ways in that were seen, by block, and
	// goes has the state each one is kept in.
	in     [][]blockState
	origin [][]int32
	goes   [][]int32
	// depth is how many steps of a place the pass follows (see maxReachDepth), and width how
	// many places of a local it keeps apart (see maxReach).
	depth int
	width int
	// dirty says, by block and state, whether the state got more since the block was
	// last followed from it: only then is it followed again.
	dirty [][]bool
	// later says, by block and dependent local, whether the local is named in the
	// block or in one that control may go to from it.
	later [][]bool
	// sees has, by block, the dependent locals that later says yes of.
	sees [][]int32
	// order has the blocks that control may reach, each after those that lead to it
	// by a way that does not go back.
	order []int32
	// ways is how many states a block of this function keeps apart: maxWays, or fewer
	// for a function that is very large.
	ways int
	// work counts the places the pass looked at, and limit is how many the function
	// is allowed before the pass gives it up. held counts the places that the states
	// of all blocks keep and the locals their borrows were made from, which is most
	// of what the pass takes of memory.
	work  int
	limit int
	held  int
	st    []reaches
	// parts is what the function says of the slices that it takes several parts of, and equal has the
	// temporaries that have the value of their variable where the walk stands, in rising order.
	parts  divided
	equal  []int32
	report bool
	// led has, by block, the slots that the call at its end leads elsewhere, and good those that it
	// does while what the call writes is followed (see stale_slots.go).
	led    [][]Holding
	saidBy map[[2]int]Said
	good   []ledSlot
	making int32 // the function that a function value is being made of, by its number and one more, or 0
	// gone is set while a change is followed that takes a value away: a move, or the
	// end of the storage.
	gone  bool
	block int
	stmt  int
	said  map[string]bool
	// defers has, by local, where the `defer` statements are that give the local its
	// calls, and before what deferredBefore found for two locals. leads has, by
	// block, the blocks that a way out of the block reaches, for the blocks that were
	// asked about.
	defers   [][][2]int
	before   map[int64]bool
	leads    [][]bool
	problems []string
	names    globalNames
}

// globalNames says which package variables each function names, itself or through a
// function it calls. byFunc is by function and package variable; anyFunc is by package
// variable, for a call through an interface value whose methods cannot be listed, which
// may run any function that is not one the program starts with; byValue is by package
// variable, for a call through a function value, which may run any function that a
// function value is made of.
type globalNames struct {
	byFunc  [][]bool
	anyFunc []bool
	byValue []bool
	values  []int32
	// behind keeps what Implementing found for a call: it looks at every type of the program, and a
	// program calls the same methods again and again.
	behind map[methodAt]implementers
}

// methodAt is a method of an interface type, by its slot.
type methodAt struct {
	iface types.Type
	slot  int32
}

// implementers is what Implementing returns.
type implementers struct {
	funcs []int32
	known bool
}

// Implementing returns the functions that a call through an interface value can run,
// for the method at a slot of the interface type: for every type that is no interface
// and has all the methods the interface type asks for, the function behind that
// method. The second result is false when one of those types has the method in a way
// that names no function; the call is then taken to run any function.
//
// This is the list of the third pass. The ownership checker has one of its own, and a
// test compares both with the method tables that are emitted.
func Implementing(p Program, iface types.Type, slot int32) ([]int32, bool) {
	T := p.Types
	funcs := []int32{}
	u := T.Underlying(iface)
	if T.Kind(u) != types.KindInterface {
		return funcs, false
	}
	count := T.NumIMethods(u)
	if slot < 0 || int(slot) >= count {
		return funcs, false
	}
	wanted := T.IMethod(u, int(slot)).Name
	for at := 0; at < T.NumTypes(); at++ {
		x := types.Type(at)
		if T.Kind(T.Underlying(x)) == types.KindInterface || T.Kind(x) == types.KindParam {
			// No value of a type parameter exists in MIR, so none is behind a call.
			continue
		}
		if T.IsShared(x) {
			continue // what it runs is a method of the type that is shared, which the table has too
		}
		fits := true
		behind := int32(-1)
		for m := 0; m < count && fits; m++ {
			asked := T.IMethod(u, m)
			sel := T.LookupFrom(x, asked.Name, asked.Pkg)
			if sel.Kind != types.MethodSel || !StandsOn(T, sel, asked.Sig) || sel.Method.Mode > asked.Mode || (sel.Method.Whole && !asked.Whole) {
				fits = false
			}
			if sel.Kind == types.MethodSel && (sel.Method.Unsafe || sel.Method.Own > 0) {
				// An `unsafe func` implements no method of an interface, and neither
				// does a method with type parameters of its own: no method table
				// holds it, so no call through an interface value reaches it.
				fits = false
			}
			if asked.Name == wanted {
				behind = sel.Method.Func
			}
		}
		if !fits {
			continue
		}
		if behind < 0 || int(behind) >= len(p.Funcs) {
			return funcs, false
		}
		have := false
		for _, f := range funcs {
			have = have || f == behind
		}
		if !have {
			funcs = append(funcs, behind)
		}
	}
	return funcs, true
}

// Stands reports whether a method with the signature have is the method that an
// interface type lists with the signature asked: the same signature, or one from which
// asked differs only in parameters that it takes by `inout var` and have by `inout`.
// Who calls through the interface then lends the variable itself, which a method that
// takes `inout` can always be given. The types package has the same rule for the
// checker; it is written here a second time, for the passes that check what it accepted.
func Stands(T types.Table, have types.Type, asked types.Type) bool {
	if have == asked {
		return true
	}
	if T.Kind(have) != types.KindFunc || T.Kind(asked) != types.KindFunc || T.IsMutating(have) != T.IsMutating(asked) {
		return false
	}
	if !T.SameLending(have, asked) {
		return false // who calls keeps in use what the listed clause names, and nothing else
	}
	if T.Count(have) != T.Count(asked) || T.Variadic(have) != T.Variadic(asked) || T.Results(have) != T.Results(asked) {
		return false
	}
	for i := 0; i < T.Count(have); i++ {
		if T.At(have, i) != T.At(asked, i) || T.ParamMode(have, i) != T.ParamMode(asked, i) || T.ParamReads(have, i) != T.ParamReads(asked, i) {
			return false
		}
		if T.ParamWhole(have, i) && !T.ParamWhole(asked, i) {
			return false
		}
	}
	return true
}

// StandsOn reports whether the method that was found on a type is the one that an interface
// type lists with the signature asked: one whose signature stands for it, or one of a type
// that is copied which returns a function value of its own, where asked has one that borrows
// from the receiver. The caller frees the function value in both cases, and holds the
// receiver for no reason. A type that is moved is held to its clause: whoever reads the
// method then knows what its result needs.
func StandsOn(T types.Table, sel types.Selection, asked types.Type) bool {
	if sel.Kind != types.MethodSel {
		return false
	}
	have := sel.Method.Sig
	if Stands(T, have, asked) {
		return true
	}
	if !T.IsCopy(sel.Recv) || T.Borrows(have) {
		return false
	}
	from := T.Sources(asked)
	if len(from) != 1 || from[0].At != -1 || from[0].Self || len(from[0].Path) > 0 {
		return false
	}
	gives := T.Results(have)
	if T.Count(gives) != 1 || T.Kind(T.Underlying(T.At(gives, 0))) != types.KindFunc || T.Lends(asked, 0) != 0 {
		return false // a place, or a view, which its caller reads where it lies
	}
	return Stands(T, have, T.Owning(asked))
}

// takenAs reports whether every method that an interface type asks for, and that the
// type x has as a method of its own, is one whose signature stands for the listed one.
// A method that takes a parameter by `inout var` where the interface lists `inout`
// would be called by one who lent a window, or a value seen under an interface, and
// could then grow or replace what is not the caller's variable.
func takenAs(T types.Table, x types.Type, iface types.Type) bool {
	u := T.Underlying(iface)
	for m := 0; m < T.NumIMethods(u); m++ {
		asked := T.IMethod(u, m)
		if sel := T.MethodOf(x, asked.Name, asked.Pkg); sel.Kind == types.MethodSel && !StandsOn(T, sel, asked.Sig) {
			return false
		}
	}
	return true
}

// methodNames returns the package variables that the functions behind a call through
// an interface value name.
func (n globalNames) methodNames(p Program, t Term) []bool {
	if len(t.Args) == 0 {
		return n.anyFunc
	}
	at := methodAt{iface: t.Args[0].Value.Type, slot: t.Slot}
	found, seen := n.behind[at]
	if !seen {
		found.funcs, found.known = Implementing(p, at.iface, at.slot)
		n.behind[at] = found
	}
	if !found.known {
		return n.anyFunc
	}
	uses := make([]bool, len(p.Globals))
	for _, f := range found.funcs {
		for g, is := range n.byFunc[f] {
			uses[g] = uses[g] || is
		}
	}
	return uses
}

// globalsNamed finds what every function of a program names.
func globalsNamed(p Program) globalNames {
	n := globalNames{byFunc: [][]bool{}, anyFunc: make([]bool, len(p.Globals)), byValue: make([]bool, len(p.Globals)), values: []int32{}, behind: map[methodAt]implementers{}}
	first := make([]bool, len(p.Funcs))
	for _, s := range p.Start {
		first[s] = true
	}
	for _, f := range p.Funcs {
		for _, b := range f.Blocks {
			for _, s := range b.Stmts {
				if s.Kind == StmtAssign && s.Rv == RvClosure && s.Func >= 0 && int(s.Func) < len(p.Funcs) {
					n.values = append(n.values, s.Func)
				}
			}
		}
	}
	// The functions that C may call: those it knows by a name, and those whose address is taken. The
	// list is made here and not shared with the ownership checker.
	known := make([]bool, len(p.Funcs))
	for i, f := range p.Funcs {
		known[i] = known[i] || f.Symbol != "" && len(f.Blocks) > 0
		uses := make([]bool, len(p.Globals))
		for _, b := range f.Blocks {
			for _, s := range b.Stmts {
				if s.Rv == RvCode && s.Func >= 0 && int(s.Func) < len(known) {
					known[s.Func] = true
				}
				places := []Place{s.Dest, s.Base, s.A.Place, s.B.Place}
				for _, arg := range s.Args {
					places = append(places, arg.Place)
				}
				for _, place := range places {
					if place.Global {
						uses[place.Root] = true
					}
				}
			}
			places := []Place{b.Term.A.Place, b.Term.X.Place, b.Term.Y.Place}
			places = append(places, b.Term.Dests...)
			for _, arg := range b.Term.Args {
				places = append(places, arg.Value.Place)
			}
			for _, place := range places {
				if place.Global {
					uses[place.Root] = true
				}
			}
		}
		n.byFunc = append(n.byFunc, uses)
		if !first[i] {
			for g, is := range uses {
				n.anyFunc[g] = n.anyFunc[g] || is
			}
		}
	}
	for changed := true; changed; {
		changed = false
		for i, f := range p.Funcs {
			if f.Extern != "" {
				// A function of C may call each of them.
				for v, is := range known {
					for g := range n.byFunc[i] {
						if is && n.byFunc[v][g] && !n.byFunc[i][g] {
							n.byFunc[i][g] = true
							changed = true
						}
					}
				}
			}
			for _, b := range f.Blocks {
				from := []bool{}
				switch {
				case b.Term.Kind == TermCall && b.Term.Func >= 0 && int(b.Term.Func) < len(p.Funcs):
					from = n.byFunc[b.Term.Func]
				case b.Term.Kind == TermCallMethod:
					from = n.methodNames(p, b.Term)
				case b.Term.Kind == TermCallValue:
					for _, v := range n.values {
						for g, is := range n.byFunc[v] {
							if is && !n.byFunc[i][g] {
								n.byFunc[i][g] = true
								changed = true
							}
						}
					}
				}
				for g, is := range from {
					if is && !n.byFunc[i][g] {
						n.byFunc[i][g] = true
						changed = true
					}
				}
				for _, s := range b.Stmts {
					// A call that is held back runs when the function returns.
					if s.Kind != StmtAssign || s.Rv != RvDefer || s.Func < 0 || int(s.Func) >= len(p.Funcs) {
						continue
					}
					for g, is := range n.byFunc[s.Func] {
						if is && !n.byFunc[i][g] {
							n.byFunc[i][g] = true
							changed = true
						}
					}
				}
			}
		}
	}
	for _, v := range n.values {
		for g, is := range n.byFunc[v] {
			n.byValue[g] = n.byValue[g] || is
		}
	}
	return n
}

// unnamed checks a call that lends a package variable to be written: the function
// that is called does not use the variable by its name as well, which no borrow of
// the caller would show. A function value that is called, or lent to the call, lends
// what it was made to write.
func (c *staleCheck) unnamed(t Term) {
	uses := c.names.anyFunc
	switch t.Kind {
	case TermCall:
		if t.Func < 0 || int(t.Func) >= len(c.names.byFunc) {
			return
		}
		uses = c.names.byFunc[t.Func]
	case TermCallMethod:
		uses = c.names.methodNames(c.p, t)
	case TermCallValue:
		uses = c.names.byValue
		if t.A.Reads() {
			// The function that is called names what it uses, and writes what it was
			// made to write.
			c.unnamedIn(-1, Arg{Value: t.A, Pass: PassLend}, c.names.byValue)
		}
	}
	for i, arg := range t.Args {
		c.unnamedIn(i, arg, uses)
	}
}

// readsArg reports whether argument i of a call goes to a parameter that only reads it,
// so that a function lent there is not called: the receiver of a method on a function
// type, or a parameter of an instance that its template wrote with a type parameter.
// The parameter of the function says so, or the type of the value that is called. The
// test is written here and not shared with the ownership checker, which decides the
// same thing: one mistake in either is found by the other. That the body keeps to it
// is checked where the body is followed (see lentToCall).
func (c *staleCheck) readsArg(t Term, i int) bool {
	T := c.p.Types
	switch t.Kind {
	case TermCall:
		if t.Func < 0 || int(t.Func) >= len(c.p.Funcs) {
			return false
		}
		callee := c.p.Funcs[t.Func]
		return i < len(callee.Params) && callee.Locals[callee.Params[i]].ReadOnly
	case TermCallMethod:
		if i == 0 || len(t.Args) == 0 || T.Under(t.Args[0].Value.Type) != types.KindInterface {
			return false
		}
		iface := T.Underlying(t.Args[0].Value.Type)
		if t.Slot < 0 || int(t.Slot) >= T.NumIMethods(iface) {
			return false
		}
		sig := T.IMethod(iface, int(t.Slot)).Sig
		return i-1 < T.Count(sig) && T.ParamReads(sig, i-1)
	case TermCallValue:
		sig := T.Underlying(t.A.Type)
		return T.Kind(sig) == types.KindFunc && i < T.Count(sig) && T.ParamReads(sig, i)
	}
	return false
}

// unnamedIn checks one argument of a call, or of a call that is held back, against
// the package variables that the function it goes to names.
func (c *staleCheck) unnamedIn(i int, arg Arg, uses []bool) {
	if arg.Value.Kind != OperandCopy {
		return
	}
	value := arg.Pass == PassLend && c.p.Types.Under(arg.Value.Type) == types.KindFunc
	if arg.Pass != PassInout && !value {
		return
	}
	lent := []reach{}
	if value {
		d := c.wholeDep(arg.Value.Place)
		if d < 0 || c.st[d].lost {
			return
		}
		for _, r := range c.st[d].reach {
			if r.writes {
				lent = append(lent, r)
			}
		}
	} else {
		made, _, ok := c.resolve(arg.Value.Place, []Proj{})
		if !ok {
			return
		}
		lent = made
	}
	for _, r := range lent {
		if r.place.Global && uses[r.place.Root] {
			which := "the function value that is called"
			if i >= 0 {
				which = "argument " + strconv.Itoa(i)
			}
			c.say("named", which+" lends the package variable "+c.p.Globals[r.place.Root].Name+" to be written, and the function that is called names it")
			return
		}
	}
}

func newStaleCheck(p Program, f Func) *staleCheck {
	c := &staleCheck{p: p, f: f, number: []int32{}, deps: []int32{}, calls: []int32{}, beside: []int32{}, waiters: [][]int32{}, in: [][]blockState{}, origin: [][]int32{}, goes: [][]int32{}, dirty: [][]bool{}, sees: [][]int32{}, said: map[string]bool{}, before: map[int64]bool{}, problems: []string{}, equal: []int32{}}
	for i, l := range f.Locals {
		if (l.Dependent || l.Ref) && l.Kind != LocalParam || p.Types.HoldsBorrow(l.Type) || int32(i) == f.later() {
			c.number = append(c.number, int32(len(c.deps)))
			c.deps = append(c.deps, int32(i))
		} else {
			c.number = append(c.number, -1)
		}
	}
	for range f.Locals {
		c.calls = append(c.calls, -1)
	}
	for _, b := range f.Blocks {
		if b.Term.Kind != TermCall && b.Term.Kind != TermCallMethod && b.Term.Kind != TermCallValue || len(b.Term.Dests) < 2 {
			continue
		}
		for _, dest := range b.Term.Dests {
			c.calls[dest.Root] = b.Term.Dests[0].Root
		}
	}
	first := int32(-1)
	for i, l := range f.Locals {
		if l.Out {
			// What the bodies of loops return is told apart by them, as by a call that returns several.
			if first < 0 {
				first = int32(i)
			}
			c.calls[i] = first
		}
	}
	for range c.deps {
		c.beside = append(c.beside, -1)
	}
	for i := range f.Locals {
		if d := c.number[i]; d >= 0 && (c.refersToViews(int32(i)) || c.lendsViews(int32(i))) {
			c.beside[d] = int32(len(c.deps))
			c.deps = append(c.deps, int32(i))
			c.beside = append(c.beside, -1)
		}
	}
	c.waiters = make([][]int32, len(c.deps))
	views, waiters := c.waitsFor()
	for i, view := range views {
		if v := c.number[view]; v >= 0 && waiters[i] >= 0 {
			c.waiters[v] = withOne(c.waiters[v], waiters[i])
		}
	}
	for range f.Blocks {
		c.in = append(c.in, []blockState{})
		c.origin = append(c.origin, []int32{})
		c.goes = append(c.goes, []int32{})
		c.dirty = append(c.dirty, []bool{})
	}
	c.order = c.flow()
	c.measure()
	c.later = c.named()
	cells := 0
	for _, later := range c.later {
		sees := []int32{}
		for d, is := range later {
			if is {
				sees = append(sees, int32(d))
			}
		}
		cells += len(sees)
		c.sees = append(c.sees, sees)
	}
	c.ways = maxWays
	if cells > maxCells {
		c.ways = maxWays * maxCells / cells
		if c.ways < 1 {
			c.ways = 1
		}
	}
	c.parts = c.divide()
	c.defers = c.deferAt()
	c.led = c.ledAfter()
	c.saidBy = p.SaidByBodies(f)
	c.limit = maxWork + workEach*len(f.Blocks)*len(c.deps)
	return c
}

// extent is what a function names itself of the places that its borrows lead to: for each
// local, how many steps the longest place has that it is given, and how many places it is
// given. What a borrow is made from is added to it, so a chain of borrows counts as the
// place that it leads to in the end.
type extent struct {
	deep []int
	wide []int
}

// measure sets how far the pass follows a place in this function, and how many places of a
// local it keeps apart: as far and as many as the function names without going round a loop,
// within limits of their own (see maxReachDepth). Each block is gone through once, in the
// order of the ways, so a borrow that is made from itself in a loop counts one turn of that.
func (c *staleCheck) measure() {
	e := extent{deep: make([]int, len(c.f.Locals)), wide: make([]int, len(c.f.Locals))}
	c.depth, c.width = maxReachDepth, maxReach
	if len(c.deps) == 0 {
		return // no borrow leads anywhere, and there may be no local at all
	}
	for _, b := range c.order {
		for _, s := range c.f.Blocks[b].Stmts {
			from := []Operand{s.A, s.B}
			from = append(from, s.Args...)
			deep, wide := e.of(from)
			deep = max(deep, e.steps(s.Base))
			if s.UsesBase() {
				wide += max(1, e.places(s.Base))
			}
			c.measured(&e, s.Dest, deep, wide)
		}
		t := c.f.Blocks[b].Term
		from := []Operand{t.A, t.X, t.Y}
		for _, arg := range t.Args {
			from = append(from, arg.Value)
		}
		deep, wide := e.of(from)
		for _, dest := range t.Dests {
			c.measured(&e, dest, deep, wide)
		}
	}
	c.depth, c.width = min(c.depth, maxNamedDepth), min(c.width, maxNamed)
}

// steps returns how many steps a place has, with those of what its local leads to.
func (e *extent) steps(place Place) int {
	if place.Global {
		return len(place.Proj)
	}
	return e.deep[place.Root] + len(place.Proj)
}

// places returns how many places the local of a place was given.
func (e *extent) places(place Place) int {
	if place.Global {
		return 0
	}
	return e.wide[place.Root]
}

// of returns what several operands have together: the steps of the longest, and the places of all.
func (e *extent) of(from []Operand) (int, int) {
	deep, wide := 0, 0
	for _, o := range from {
		if o.Reads() {
			deep = max(deep, e.steps(o.Place))
			wide += e.places(o.Place)
		}
	}
	return deep, wide
}

// measured notes that a place is given a value which leads as far, and to as many places, as is said.
func (c *staleCheck) measured(e *extent, dest Place, deep int, wide int) {
	c.depth = max(c.depth, deep, e.steps(dest))
	if c.dep(dest) < 0 || len(dest.Proj) > 0 {
		return
	}
	e.deep[dest.Root] = max(e.deep[dest.Root], deep)
	e.wide[dest.Root] = min(maxNamed, e.wide[dest.Root]+max(1, wide))
	c.width = max(c.width, e.wide[dest.Root])
}

// flow returns the blocks that control may reach from the first one, each after the
// blocks that lead to it, as far as no way goes back to an earlier one. A round that
// takes the blocks in this order brings what one block learned to all that follow it,
// and a function without loops is settled after one.
func (c *staleCheck) flow() []int32 {
	count := len(c.f.Blocks)
	if count == 0 {
		return []int32{}
	}
	// The blocks are left in the order in which nothing more leads on from them, each
	// after all that follow it: the order that is wanted, backwards.
	seen := make([]bool, count)
	path := make([]int32, count)
	next := make([]int, count)
	left := []int32{}
	depth := 0
	seen[0] = true
	for depth >= 0 {
		b := path[depth]
		to := ways(c.f.Blocks[b].Term)
		on := false
		for next[depth] < len(to) && !on {
			t := to[next[depth]]
			next[depth]++
			if int(t) >= 0 && int(t) < count && !seen[t] {
				seen[t] = true
				depth++
				path[depth] = t
				next[depth] = 0
				on = true
			}
		}
		if !on {
			left = append(left, b)
			depth--
		}
	}
	out := []int32{}
	for i := len(left) - 1; i >= 0; i-- {
		out = append(out, left[i])
	}
	return out
}

// named returns, by block and dependent local, whether the local is named in the block
// or in a block that control may go to from it, before it is given another value. A local
// that is not is never looked at again as it is: what it refers to there is of no account,
// and two ways into the block that differ in nothing else are one. In a loop that is what
// the temporaries of the turn before refer to, and the variables that the body declares.
//
// Every place and every local that a statement or a terminator holds counts, whatever
// it is there for, but for the local that anew says is given a value whatever it had, so a
// local is taken to be named too often and never too seldom.
func (c *staleCheck) named() [][]bool {
	// gone has what a block gives another value before its end, and then what its terminator
	// does as well, on the way to the block that comes after it.
	out, gone, then := [][]bool{}, [][]bool{}, [][]int32{}
	if len(c.deps) == 0 {
		for range c.f.Blocks {
			out = append(out, []bool{})
		}
		return out
	}
	waits, _ := c.waitsFor()
	for b, block := range c.f.Blocks {
		in, over := make([]bool, len(c.deps)), make([]bool, len(c.deps))
		number := func(d int32) {
			if d >= 0 && !over[d] {
				in[d] = true
			}
		}
		local := func(l int32) {
			if l >= 0 && int(l) < len(c.number) && c.number[l] >= 0 {
				number(c.number[l])
				number(c.beside[c.number[l]])
			}
		}
		place := func(p Place) {
			if !p.Global {
				local(p.Root)
			}
			for _, step := range p.Proj {
				local(step.Local)
			}
		}
		for _, s := range block.Stmts {
			d, beside := c.anew(s)
			if d < 0 {
				place(s.Dest)
			}
			place(s.A.Place)
			place(s.B.Place)
			place(s.Base)
			for _, arg := range s.Args {
				place(arg.Place)
			}
			for _, l := range s.Locals {
				if s.Kind != StmtEnd {
					local(l)
				} else if c.number[l] >= 0 {
					over[c.number[l]] = true
					if own := c.beside[c.number[l]]; own >= 0 {
						over[own] = true
					}
				}
			}
			if d >= 0 {
				if own := c.beside[d]; own >= 0 && beside {
					over[own] = true
				} else {
					number(own)
				}
				over[d] = true
			}
			if s.Kind == StmtAssign && s.Rv == RvRunDefers {
				for _, l := range waits {
					local(l)
				}
				for _, lead := range c.f.Leads {
					if view := c.f.Params[lead.Slot]; c.p.LedView(c.f, view) {
						local(view) // it is held against what the calls change (undoes)
					}
				}
			}
		}
		t := block.Term
		place(t.A.Place)
		place(t.X.Place)
		place(t.Y.Place)
		for _, arg := range t.Args {
			place(arg.Value.Place)
		}
		after := []int32{}
		for _, dest := range t.Dests {
			if d := c.wholeDep(dest); d >= 0 && c.givenByCall(t, dest) {
				after = append(after, d)
				number(c.beside[d])
			} else {
				place(dest)
			}
		}
		if t.Kind == TermReturn {
			// What the function returns is used by the caller, after its deferred calls.
			for _, r := range c.f.Results {
				local(r)
			}
			for _, slot := range c.goingOnFrom(b) {
				local(slot)
			}
		}
		out, gone, then = append(out, in), append(gone, over), append(then, after)
	}
	for changed := true; changed; {
		changed = false
		for i := len(c.order) - 1; i >= 0; i-- {
			b := int(c.order[i])
			for _, to := range ways(c.f.Blocks[b].Term) {
				if int(to) < 0 || int(to) >= len(out) {
					continue
				}
				for d, is := range out[to] {
					if is && !out[b][d] && !gone[b][d] && !(to == c.f.Blocks[b].Term.Then && among(then[b], int32(d))) {
						out[b][d] = true
						changed = true
					}
				}
			}
		}
	}
	return out
}

// anew returns the dependent local that a statement gives another value as a whole, by its
// number, whatever the local referred to before, and whether that holds of what the views
// borrow as well that it leads to. It is -1 where a statement does no such thing, or may
// not. A parameter is never one: what it had when the function began counts to the end.
func (c *staleCheck) anew(s Stmt) (int32, bool) {
	d := c.wholeDep(s.Dest)
	if d < 0 || c.f.Locals[s.Dest.Root].Kind == LocalParam {
		return -1, false
	}
	switch s.Kind {
	case StmtBorrow:
		return d, true
	case StmtHeld:
		if s.Flag {
			return -1, false // it borrows from one thing more
		}
		return d, false
	case StmtAssign:
	default:
		return -1, false
	}
	if !c.defines(s, d) {
		return -1, false
	}
	switch s.Rv {
	case RvDefer, RvRunDefers, RvGrow, RvAppend:
		return -1, false
	case RvUse:
		return d, s.A.Kind == OperandCopy || s.A.Reads() && c.p.Types.HoldsBorrow(s.A.Type)
	case RvWindow:
		if s.Flag {
			return -1, false // it is cut where it is
		}
		return d, true
	default:
		return d, false
	}
}

// defines reports whether an assignment makes something of the dependent local with the
// number d, its destination, and does not write where that leads.
func (c *staleCheck) defines(s Stmt, d int32) bool {
	return d >= 0 && (!c.f.Locals[s.Dest.Root].Ref || s.Binds() || c.slot(s.Dest.Root) || c.p.LedView(c.f, s.Dest.Root))
}

// givenByCall reports whether a local has another value, whatever it had, where the block
// begins that comes after a terminator, and only there.
func (c *staleCheck) givenByCall(t Term, dest Place) bool {
	if c.f.Locals[dest.Root].Kind == LocalParam || t.Then == t.Unwind || t.Then == t.Else {
		return false
	}
	switch t.Kind {
	case TermCall, TermCallMethod, TermCallValue, TermCompare:
		return !c.f.Locals[dest.Root].Ref
	case TermFind:
		return true
	default:
		return false
	}
}

// packed returns the state the walk is in as a block sees it.
func (c *staleCheck) packed(to int32) blockState {
	out := blockState{deps: []int32{}, have: []reaches{}, equal: c.equalAt(to)}
	for _, d := range c.sees[to] {
		if !empty(c.st[d]) {
			out.deps = append(out.deps, d)
			out.have = append(out.have, c.copied(c.st[d]))
		}
	}
	return out
}

// unpack makes a state that is kept for a block the state the walk is in.
func (c *staleCheck) unpack(state blockState) {
	for d, have := range c.st {
		if !empty(have) {
			c.st[d] = reaches{reach: []reach{}, from: []int32{}}
		}
	}
	for i, d := range state.deps {
		c.st[d] = c.copied(state.have[i])
	}
	c.equal = []int32{}
	c.equal = append(c.equal, state.equal...)
}

// empty reports whether a dependent local refers to nothing on any way, and never did.
func empty(b reaches) bool {
	return len(b.reach) == 0 && len(b.from) == 0 && b.stale == 0 && !b.lost && !b.many && !b.parts && !b.none && !b.blind && len(b.spoiled) == 0
}

// blank returns the state in which no dependent local refers to anything.
func (c *staleCheck) blank() []reaches {
	out := []reaches{}
	for range c.deps {
		out = append(out, reaches{reach: []reach{}, from: []int32{}})
	}
	return out
}

// copied returns what a local refers to, with lists of its own.
func (c *staleCheck) copied(b reaches) reaches {
	out := reaches{reach: []reach{}, from: []int32{}, stale: b.stale, lost: b.lost, many: b.many, parts: b.parts, none: b.none, blind: b.blind, spoiled: []int32{}}
	c.work += len(b.reach)
	out.reach = append(out.reach, b.reach...)
	out.from = append(out.from, b.from...)
	out.spoiled = append(out.spoiled, b.spoiled...)
	return out
}

// dep returns the number of the dependent local a place starts at, or -1.
func (c *staleCheck) dep(place Place) int32 {
	if place.Global {
		return -1
	}
	return c.number[place.Root]
}

// samePlaces reports whether two places are written alike, indices apart.
func samePlaces(a Place, b Place) bool {
	if a.Global != b.Global || a.Root != b.Root || len(a.Proj) != len(b.Proj) {
		return false
	}
	for i := range a.Proj {
		if a.Proj[i].Kind != b.Proj[i].Kind || a.Proj[i].Field != b.Proj[i].Field {
			return false
		}
		if a.Proj[i].Kind == ProjConcrete && a.Proj[i].Type != b.Proj[i].Type {
			return false
		}
	}
	return true
}

// lentSteps returns how many of the steps to a place go to what a borrow leads to, with those that the reach gave up.
func lentSteps(r *reach) int32 {
	return int32(crossings(r.place)) + r.beyond
}

// sameOwner reports whether two reaches start at one owner and are of one kind.
func sameOwner(a *reach, b *reach) bool {
	return a.place.Global == b.place.Global && a.place.Root == b.place.Root && a.hold == b.hold && a.keep == b.keep && a.then == b.then && a.by == b.by && a.led == b.led && a.view == b.view && a.back == b.back && a.slot == b.slot && a.behind == b.behind && a.turn == b.turn && a.way == b.way && lentSteps(a) == lentSteps(b)
}

// alikeSteps returns how many of their first steps two places of one owner have alike.
func alikeSteps(a Place, b Place) int {
	n := 0
	for n < len(a.Proj) && n < len(b.Proj) {
		x, y := a.Proj[n], b.Proj[n]
		if x.Kind != y.Kind || x.Field != y.Field || (x.Kind == ProjConcrete && x.Type != y.Type) {
			break
		}
		n++
	}
	return n
}

// loose returns a reach as a part, whichever, of the place its first k steps make. The
// rest of the place is given up, and what stays is what the borrows tell that it was
// reached through: the steps from what each of them referred to. A reach that no borrow
// tells anything of is known by the place alone, as every place is that was not
// followed to its end: a write to the place, or to what it is a part of, changes it,
// and of a write to a part of it the pass does not say that it does.
func loose(r reach, k int) reach {
	out := reach{place: Place{Global: r.place.Global, Root: r.place.Root, Proj: []Proj{}}, deep: true, hold: r.hold, writes: r.writes, within: r.within, keep: r.keep, then: r.then, slot: r.slot, all: true, sum: r.sum, by: r.by, led: r.led, view: r.view, back: r.back, behind: r.behind, turn: r.turn, way: r.way, facts: r.facts, kin: r.kin, some: r.some, part: r.part, sides: r.sides, made: []stand{}, tail: []Proj{}}
	for i := 0; i < k && i < len(r.place.Proj); i++ {
		out.place.Proj = append(out.place.Proj, r.place.Proj[i])
	}
	out.beyond = lentSteps(&r) - int32(crossings(out.place))
	if len(r.made) == 0 {
		return out
	}
	steps := int32(len(r.place.Proj))
	first := steps
	for _, b := range r.made {
		if bare(b) {
			continue
		}
		if b.stem >= 0 && b.stem < int32(k) {
			// A borrow that referred to a place the kept steps make: the steps from
			// it are those of the place that are kept, and all the others.
			b.stem = int32(k)
		}
		if b.stem >= int32(k) && b.stem < first {
			first = b.stem
		}
	}
	tail := []Proj{}
	for i := int(first); i < int(steps); i++ {
		tail = append(tail, r.place.Proj[i])
	}
	tail = append(tail, r.tail...)
	if len(tail) > maxTail {
		out.made = onlyBy(r.made)
		return out
	}
	made := []stand{}
	for _, b := range r.made {
		switch {
		case bare(b):
		case b.stem >= int32(k):
			b.stem, b.off = int32(-k-1), b.stem-first
		case b.stem >= 0:
			b.off = 0
		case -b.stem-1 > int32(k):
			b.stem, b.off = int32(-k-1), steps-first+b.off
		default:
			b.off = steps - first + b.off
		}
		made = append(made, b)
	}
	out.made, out.tail = trimmed(made, tail)
	return out
}

// told returns what the list of a reach tells that is so of another reach of the same
// place as well. A borrow that stood at the same place both times, with the same steps from
// there, is kept as it is. Of one that tells otherwise of the two, the list keeps that
// the place was reached through it, if it was both times.
func told(have reach, r reach) []stand {
	out := []stand{}
	for i, b := range have.made {
		switch {
		case tells(&have, i, &r):
			out = append(out, b)
		case lists(r.made, b.d):
			out = withUnknown(out, b.d)
		}
	}
	return out
}

// lists reports whether a list has a borrow at all.
func lists(made []stand, d int32) bool {
	for _, b := range made {
		if b.d == d {
			return true
		}
	}
	return false
}

// tells reports whether what the list of a reach says of the borrow at i is so of another
// reach of the same place.
func tells(have *reach, i int, r *reach) bool {
	b := have.made[i]
	if b.aside {
		return listed(r.made, b)
	}
	if b.back == unknownBack {
		return lists(r.made, b.d)
	}
	for j, m := range r.made {
		if b.d != m.d || b.back != m.back || b.gave != m.gave || (m.old && !b.old) {
			continue
		}
		if bare(b) {
			return true
		}
		if b.stem != m.stem {
			continue
		}
		// The two are of one place, so the steps that the place has are the same.
		if (int(b.off) == len(have.tail) && int(m.off) == len(r.tail)) || sameAway(have, i, r, j) {
			return true
		}
	}
	return false
}

// awayLen returns how many steps away gives, and awayStep the one at n: the two say what
// away says, and make no list.
func awayLen(r *reach, k int) int {
	n := len(r.tail) - int(r.made[k].off)
	if n < 0 {
		n = 0
	}
	if stem := int(r.made[k].stem); stem >= 0 && stem < len(r.place.Proj) {
		n += len(r.place.Proj) - stem
	}
	return n
}

func awayStep(r *reach, k int, n int) Proj {
	if stem := int(r.made[k].stem); stem >= 0 && stem < len(r.place.Proj) {
		if n < len(r.place.Proj)-stem {
			return r.place.Proj[stem+n]
		}
		n -= len(r.place.Proj) - stem
	}
	return r.tail[int(r.made[k].off)+n]
}

// sameAway reports whether the steps from what two listed borrows referred to are
// written alike, indices apart.
func sameAway(a *reach, i int, b *reach, j int) bool {
	n := awayLen(a, i)
	if n != awayLen(b, j) {
		return false
	}
	for k := 0; k < n; k++ {
		x, y := awayStep(a, i, k), awayStep(b, j, k)
		if x.Kind != y.Kind || x.Field != y.Field || (x.Kind == ProjConcrete && x.Type != y.Type) {
			return false
		}
	}
	return true
}

// onePlace reports whether two reaches are of one place and of one kind. Such reaches
// differ in what the borrows tell of them and in whether a function value writes them,
// and in nothing else.
func onePlace(a *reach, b *reach) bool {
	return a.deep == b.deep && a.any == b.any && a.part == b.part && oneSpot(a, b)
}

// oneSpot reports whether two reaches are of one place and of one kind, whether or not
// each was followed to its end: that is what counts as one place toward maxReach.
func oneSpot(a *reach, b *reach) bool {
	return a.all == b.all && sameOwner(a, b) && samePlaces(a.place, b.place)
}

// sameTold reports whether the borrows tell the same of two reaches of one place: each
// borrow in the list of one tells the same in the list of the other.
func sameTold(a *reach, b *reach) bool {
	if len(a.made) != len(b.made) {
		return false
	}
	for i := range a.made {
		if !tells(a, i, b) {
			return false
		}
	}
	for j := range b.made {
		if !tells(b, j, a) {
			return false
		}
	}
	return true
}

// same reports whether two reaches are the same in everything the pass keeps of them.
func same(a *reach, b *reach) bool {
	if a.writes != b.writes || a.within != b.within || a.sum != b.sum || len(a.made) != len(b.made) || len(a.tail) != len(b.tail) || !onePlace(a, b) || !sameKin(a, b) || !sameSides(a.sides, b.sides) || !sameFacts(a.facts, b.facts) {
		return false
	}
	for i := range a.made {
		if a.made[i] != b.made[i] {
			return false
		}
	}
	return sameSteps(a.tail, b.tail)
}

// both returns a reach that stands for itself and for another one of the same place,
// and whether it differs from what it was. It keeps what the borrows tell of both, and
// the facts that hold of both.
func both(one reach, other reach) (reach, bool) {
	made := told(one, other)
	facts := bothFacts(one.facts, other.facts)
	kin := bothKin(one, other)
	sides := bothSides(one.sides, other.sides)
	writes, within := bothWrite(&one, &other)
	changed := !one.sum || !sameMade(made, one.made) || writes != one.writes || within != one.within || !sameFacts(facts, one.facts) || !sameKin(&kin, &one) || !sameSides(sides, one.sides)
	one.kin, one.some = kin.kin, kin.some
	one.sides = sides
	one.facts = facts
	one.made, one.tail = trimmed(made, one.tail)
	one.writes, one.within = writes, within
	one.sum = true
	return one, changed
}

// bothWrite returns what two reaches of one place say together of writes to it: whether it is
// written, and whether that is done to its elements alone.
func bothWrite(a *reach, b *reach) (bool, bool) {
	writes := a.writes || b.writes
	return writes, writes && (!a.writes || a.within) && (!b.writes || b.within)
}

// places counts the places that the reaches of a local are of. For each owner and kind it
// returns the number of the first reach of it and how many places it has, and then how many
// places there are of all owners together. A place that was followed to its end on one way
// and not on another is one place.
func places(b *reaches) ([]int32, []int, int) {
	first, of, all := []int32{}, []int{}, 0
	next := make([]int32, len(b.reach)) // the reach before this one that is a place of the same owner, or -1
	last := []int32{}                   // that of each owner
	for i := range b.reach {
		at := 0
		for at < len(first) && !sameOwner(&b.reach[first[at]], &b.reach[i]) {
			at++
		}
		if at == len(first) {
			first, of, last = append(first, int32(i)), append(of, 0), append(last, -1)
		}
		known := false
		for j := last[at]; j >= 0 && !known; j = next[j] {
			known = b.reach[j].all == b.reach[i].all && samePlaces(b.reach[j].place, b.reach[i].place)
		}
		if !known {
			next[i], last[at] = last[at], int32(i)
			of[at]++
			all++
		}
	}
	return first, of, all
}

// tellsOfWrites reports whether what one reach says of writes to its place holds of another one of
// the place as well.
func tellsOfWrites(have *reach, r *reach) bool {
	writes, within := bothWrite(have, r)
	return writes == have.writes && within == have.within
}

// known adds a reach to those a local has of the same place and kind, where the local
// has it already or keeps that place in one reach, and reports whether it did, and
// whether that changed anything.
//
// Two reaches of one place are one only when the borrows tell the same of both, and
// the one they become has the facts that hold of both. What the borrows tell decides which writes change a reach, and it does so both ways: a
// borrow may say that a write changes the reach where the places alone would not say
// so, and it may say that the write is never met with the reach where the places alone
// would say that it changes it. So a reach that less is known of does not stand for one
// that more is known of, nor the other way round, and the local keeps them apart, up to
// maxKnown of one place.
//
// Past that, the place is kept in one reach for good, and sum says so. That reach has
// the borrows that tell the same of every reach that went into it: such a borrow decides
// for each of them as it did before. Of any other borrow that all of them were reached
// through, the list says that much and no more, and no write that was reached through it as
// well is held against the place. Where a write shares no borrow with the reach, the places
// alone tell, as they do for a reach that was never reached through a borrow.
func known(b *reaches, r reach) (bool, bool) {
	at, count, sum := -1, 0, r.sum
	for i := range b.reach {
		have := &b.reach[i]
		if !onePlace(have, &r) {
			continue
		}
		if !have.sum && !r.sum && sameKin(have, &r) && sameSides(have.sides, r.sides) && sameTold(have, &r) {
			facts := bothFacts(have.facts, r.facts)
			writes, within := bothWrite(have, &r)
			if writes != have.writes || within != have.within || !sameFacts(facts, have.facts) {
				have.writes, have.within = writes, within
				have.facts = facts
				return true, true
			}
			return true, false
		}
		if at < 0 {
			at = i
		}
		count++
		sum = sum || have.sum
	}
	if count == 0 || (!sum && count < maxKnown) {
		return false, false
	}
	if have := &b.reach[max(at, 0)]; count == 1 && have.sum && tellsOfWrites(have, &r) {
		// The place is kept in one reach already. Where every borrow of its list tells
		// the same of the new reach, it stays as it is.
		kin := bothKin(*have, r)
		kept := sameFacts(bothFacts(have.facts, r.facts), have.facts) && sameKin(&kin, have) && sameSides(bothSides(have.sides, r.sides), have.sides)
		for i := 0; i < len(have.made) && kept; i++ {
			kept = tells(have, i, &r)
		}
		if kept {
			return true, false
		}
	}
	one, changed := b.reach[at], count > 1
	rest := make([]reach, 0, len(b.reach))
	for i, have := range b.reach {
		if i != at && onePlace(&have, &r) {
			one, _ = both(one, have)
			continue
		}
		rest = append(rest, have)
	}
	one, other := both(one, r)
	// The first reach of the place is where it was: none before it was left out.
	rest[at] = one
	b.reach = rest
	return true, changed || other
}

// add puts a place among those a local may refer to, and reports whether that changed
// what the local is known to refer to.
//
// A local that may refer to more than maxReach places gives up those that start at one
// owner: it keeps the place they all lie in, and what the borrows tell of each. From
// then on every place that lies in it is kept that way. Reaches of one place that differ
// in what the borrows tell of them, or in whether the place was followed to its end,
// count as one place. The owner that gives up its places is the one the local has the
// most places of, so that the places of another owner stay known.
func (c *staleCheck) add(b *reaches, r reach) bool {
	c.work += 1 + len(b.reach)
	for i := 0; i < len(b.reach) && r.all; i++ {
		have := &b.reach[i]
		if sameOwner(have, &r) && inside(have.place, r.place) && !(have.all && samePlaces(have.place, r.place)) {
			// A place that is given up on one way in, and followed on another.
			return c.gather(b, r, len(r.place.Proj))
		}
	}
	for i := range b.reach {
		have := &b.reach[i]
		if have.all && sameOwner(have, &r) && inside(r.place, have.place) {
			r = loose(r, len(have.place.Proj))
			break
		}
	}
	if found, changed := known(b, r); found {
		return changed
	}
	fits := len(b.reach) < c.width
	for i := 0; i < len(b.reach) && !fits; i++ {
		fits = oneSpot(&b.reach[i], &r)
	}
	first, of, all := []int32{}, []int{}, 0
	if !fits {
		first, of, all = places(b)
	}
	if fits || all < c.width {
		b.reach = append(b.reach, r)
		return true
	}
	// One place too many. The owner that the local has the most places of gives them
	// up, the owner of the new place where it has as many as any other.
	most, at := 1, -1
	for i, f := range first {
		if sameOwner(&b.reach[f], &r) {
			most = of[i] + 1
		}
	}
	for i, f := range first {
		if of[i] > most {
			most, at = of[i], int(f)
		}
	}
	if at < 0 {
		k := len(r.place.Proj)
		for _, have := range b.reach {
			if n := alikeSteps(have.place, r.place); sameOwner(&have, &r) && n < k {
				k = n
			}
		}
		return c.gather(b, r, k)
	}
	whose := b.reach[at]
	k := len(whose.place.Proj)
	for _, have := range b.reach {
		if n := alikeSteps(have.place, whose.place); sameOwner(&have, &whose) && n < k {
			k = n
		}
	}
	c.gather(b, whose, k)
	c.add(b, r)
	return true
}

// gather is add for a place that the local gives up past its first k steps, with every
// place it has that lies in those. They all become reaches of that one place, which
// known keeps apart or makes one as it does for every place.
func (c *staleCheck) gather(b *reaches, r reach, k int) bool {
	whole := loose(r, k)
	kept := reaches{reach: []reach{}}
	part := reaches{reach: []reach{whole}}
	for _, have := range b.reach {
		if !sameOwner(&have, &r) || !inside(have.place, whole.place) {
			kept.reach = append(kept.reach, have)
			continue
		}
		l := loose(have, k)
		if found, _ := known(&part, l); !found {
			part.reach = append(part.reach, l)
		}
	}
	if c.crowded(&kept) && (r.place.Global || !c.callersValue(Place{Global: r.place.Global, Root: r.place.Root, Proj: []Proj{}})) {
		lost := b.lost
		b.lost = true
		return !lost
	}
	// What the caller lent for reading is there, unchanged, for the whole call: a
	// local may refer to as many such parameters as the function has, and the pass
	// keeps one place for each.
	kept.reach = append(kept.reach, part.reach...)
	b.reach = kept.reach
	return true
}

// crowded reports whether a local has so many owners that one more place is not followed. The reaches of one owner are of
// several kinds, as where the bodies of loops lead a view to it: they count as one owner, up to a limit of their own.
func (c *staleCheck) crowded(b *reaches) bool {
	if len(b.reach) < c.width {
		return false
	}
	_, _, all := places(b)
	if all < c.width {
		return false
	}
	owners := 0
	for i, r := range b.reach {
		first := true
		for j := 0; j < i && first; j++ {
			first = b.reach[j].place.Global != r.place.Global || b.reach[j].place.Root != r.place.Root
		}
		if first {
			owners++
		}
	}
	return owners >= c.width || all >= maxKinds*maxReach
}

// anyIndex is the step to an element, whichever: a place says nothing of its indices, and the sides
// beside it do (see parts.go).
func anyIndex() Proj {
	return Proj{Kind: ProjIndex, Local: -1}
}

// The parts of an entry of a map, as fields after the step to the entry: the key and
// the value of one entry do not overlap.
const (
	entryKey   = 0
	entryValue = 1
)

// extend returns the place a reach leads to by more steps. Past the depth the pass
// follows, the place has the steps that fit and is marked as reaching further.
func (c *staleCheck) extend(r reach, steps []Proj) reach {
	if r.deep || len(steps) == 0 {
		return r
	}
	proj := make([]Proj, 0, len(r.place.Proj)+len(steps))
	proj = append(proj, r.place.Proj...)
	for _, step := range steps {
		if len(proj) == c.depth {
			return reach{place: Place{Global: r.place.Global, Root: r.place.Root, Proj: proj}, deep: true, hold: r.hold}
		}
		if step.Kind == ProjIndex {
			step = anyIndex()
		}
		proj = append(proj, step)
	}
	return reach{place: Place{Global: r.place.Global, Root: r.place.Root, Proj: proj}, hold: r.hold}
}

// oneResult says of what a local borrows that takes one of several results of a call, that the
// place was reached by that result.
func (c *staleCheck) oneResult(local int32, made []reach) []reach {
	call := c.calls[local]
	if call < 0 {
		return made
	}
	out := []reach{}
	for _, r := range made {
		out = append(out, byResult(r, call, local))
	}
	return out
}

// lentSlice reports whether a local stands for a slice: its type is one, or its value is a
// borrow that leads to one.
func (c *staleCheck) lentSlice(local int32) bool {
	t := c.f.Locals[local].Type
	if b := c.p.Types.Borrowed(t); b != types.Invalid {
		t = c.p.Types.Elem(b)
	}
	return c.p.Types.Under(t) == types.KindSlice
}

// element says of a part that a call lent that it lies among the elements of the place, where
// that is a slice: a write to it leaves the slice where it is, as a loop over the slice asks.
// It is for a part that cannot be the slice itself.
func (c *staleCheck) element(r reach) reach {
	if r.deep && !r.any || len(r.place.Proj) == c.depth || c.p.Types.Under(PlaceType(c.p, c.f, r.place)) != types.KindSlice {
		return r
	}
	proj := []Proj{}
	proj = append(proj, r.place.Proj...)
	proj = append(proj, anyIndex())
	r.place.Proj = proj
	return r
}

// resolve returns the places that a place of the program names: itself when it starts
// at an owner, and what the dependent local it starts at refers to, taken further by
// its steps, otherwise. through is that local, or -1; ok is false when the pass does
// not know.
func (c *staleCheck) resolve(place Place, more []Proj) ([]reach, int32, bool) {
	steps := []Proj{}
	steps = append(steps, place.Proj...)
	steps = append(steps, more...)
	d, result := c.dep(place), int32(-1)
	if d >= 0 && c.holder(place) {
		result = c.resultIn(place.Root, steps)
		// What the borrow in it leads to begins past the step to that. Everything before
		// the step is storage of the local itself.
		at := 0
		for at < len(steps) && steps[at].Kind != ProjLent {
			at++
		}
		if at == len(steps) {
			d = -1
		} else {
			past := []Proj{}
			for i := at + 1; i < len(steps); i++ {
				if steps[i].Kind == ProjLent && c.beside[d] >= 0 {
					// Past a view that is found in what a call lent: what that borrows.
					past = []Proj{}
					past = append(past, steps[i+1:]...)
					d = c.beside[d]
					break
				}
				past = append(past, steps[i])
			}
			steps = past
		}
	} else if d >= 0 && c.beside[d] >= 0 {
		// The same for what the view borrows that the local refers to.
		for i, step := range steps {
			if step.Kind == ProjLent {
				past := []Proj{}
				past = append(past, steps[i+1:]...)
				d, steps = c.beside[d], past
				break
			}
		}
	}
	if d >= 0 && len(steps) > 0 && steps[0].Kind == ProjConcrete && !c.holder(place) {
		// What an interface value that borrows holds is the place which it was made from: to
		// look into it is no step of that place, whose fields are named without one
		// everywhere else.
		held := []Proj{}
		held = append(held, steps[1:]...)
		steps = held
	}
	if d < 0 {
		root := reach{place: Place{Global: place.Global, Root: place.Root, Proj: []Proj{}}}
		return c.takenBy([]reach{c.extend(root, steps)}, place, -1), -1, true
	}
	if c.st[d].lost {
		return []reach{}, d, false
	}
	whole := []Proj{}
	whole = append(whole, place.Proj...)
	whole = append(whole, more...)
	leaves := LeavesView(c.p, c.f, Place{Root: place.Root, Proj: whole})
	elements := d == c.dep(place) && len(steps) > 0 && steps[0].Kind == ProjIndex && c.lentSlice(place.Root)
	out := []reach{}
	views := d == c.dep(place) && len(steps) > 0 && c.lendsViews(place.Root)
	crossed := crosses(Place{Proj: steps})
	for _, r := range c.st[d].reach {
		if leaves && c.seat(r) {
			continue // the element of a slice that a view holds is not in the view
		}
		if views && (r.behind || !c.mayBe(r.place, c.lentType(place.Root))) {
			continue // what the view borrows, which has no part of the view
		}
		if crossed && !c.mayBe(r.place, types.Invalid) {
			continue // another field of the view borrows it: nothing in it borrows on
		}
		if result >= 0 && r.part > 0 && r.part != result+1 {
			continue // what another of the values borrows that stand together
		}
		if crossed {
			if on, ok := c.onward(r, steps); ok {
				for _, e := range on {
					if result < 0 {
						e.part = r.part
					}
					out = append(out, e)
				}
				continue
			}
		}
		// What is reached through the hold of a loop is a borrow like any other.
		e := c.extend(reach{place: r.place, deep: r.deep, any: r.any, slot: r.slot, behind: r.behind && len(steps) == 0, turn: r.turn, way: r.way, beyond: r.beyond}, steps)
		taken := len(e.place.Proj) - len(r.place.Proj)
		if r.any && elements {
			// Whichever window it is that a call lent of a slice, its elements are among
			// those of the slice.
			e = c.element(e)
		}
		// What is reached through a place is met on the ways the place is met on.
		e.facts = r.facts
		// What is made from one result of a call is no part of the others either.
		e.kin, e.some = r.kin, r.some
		if result < 0 {
			e.part = r.part
		}
		if keepsSteps(steps) {
			e.sides = r.sides
		}
		if c.st[d].many {
			// The local has several places at once: that this one was reached through it is
			// all that its list can say of it, and what the list has from before stays so.
			e.made = byAny(r, e.deep, d)
		} else if !e.deep {
			e.made = through(r.made, d, len(r.place.Proj), false, 0)
		} else {
			// The place is the one the local refers to, or a part of it, and the steps
			// are kept beside it.
			if tail, short := further(r.tail, steps[taken:]); short {
				e.made, e.tail = trimmed(through(r.made, d, len(r.place.Proj), r.deep, len(r.tail)), tail)
			} else {
				e.made = byAny(r, true, d)
			}
		}
		if result >= 0 && d == c.dep(place) {
			e = byResult(e, place.Root, result)
		}
		out = append(out, e)
	}
	if d == c.dep(place) {
		out = c.takenBy(out, place, d)
	}
	return out, d, true
}

// onward returns what lies past the step to what a borrow leads to, from a place in a variable of the function that holds
// views itself: what those borrow is what the variable refers to, as where the variable is named. ok is false for any other
// place, and where the pass has given up on the variable.
func (c *staleCheck) onward(r reach, steps []Proj) ([]reach, bool) {
	if r.place.Global || crosses(r.place) || !c.view(r.place.Root) || c.refersToViews(r.place.Root) {
		return []reach{}, false
	}
	d := c.number[r.place.Root]
	if d < 0 || c.st[d].lost {
		return []reach{}, false
	}
	at := 0
	for steps[at].Kind != ProjLent {
		at++
	}
	past := []Proj{}
	past = append(past, steps[at+1:]...)
	crossed := crosses(Place{Proj: past})
	out := []reach{}
	for _, q := range c.st[d].reach {
		if crossed && !c.mayBe(q.place, types.Invalid) {
			continue
		}
		e := c.extend(reach{place: q.place, deep: q.deep, any: q.any, slot: q.slot, turn: r.turn, way: r.way, beyond: q.beyond}, past)
		e.facts, e.kin, e.some = r.facts, q.kin, q.some
		if keepsSteps(past) {
			e.sides = q.sides
		}
		out = append(out, e)
	}
	return out, true
}

// resultIn returns which of several results a place leads to, where they stand together in the one
// that a function which can fail returns, and -1 for any other place. What is borrowed is said of
// all of them at once there, and each of them is lent a place of its own, as each result of a
// function that cannot fail is (see oneResult).
func (c *staleCheck) resultIn(local int32, steps []Proj) int32 {
	t := c.f.Locals[local].Type
	if len(steps) < 2 || c.p.Types.Kind(t) != types.KindResult || c.p.Types.Kind(c.p.Types.Value(t)) != types.KindTuple {
		return -1
	}
	if steps[0].Kind != ProjPayload || steps[0].Field != AltPresent || steps[1].Kind != ProjField {
		return -1
	}
	return steps[1].Field
}

// here returns the position of the statement the walk is at, as one number.
func (c *staleCheck) here() int32 {
	return int32(c.block)*65536 + int32(c.stmt) + 1
}

// staleAt returns a position as text.
func staleAt(at int32) string {
	at--
	return "b" + strconv.Itoa(int(at/65536)) + " statement " + strconv.Itoa(int(at%65536))
}

// use checks a place that a statement reads or writes: the dependent local it starts
// at still refers to something that is there.
func (c *staleCheck) use(place Place) {
	d := c.dep(place)
	if d < 0 || !c.report {
		return
	}
	lent := crosses(place) || c.p.Types.HoldsBorrow(PlaceType(c.p, c.f, place))
	if c.holder(place) && !lent {
		return // the error that a call returns in place of a borrow, or what a view has itself
	}
	c.fresh(d, place)
	if lent && c.beside[d] >= 0 {
		c.fresh(c.beside[d], place)
	}
}

// fresh checks that what a dependent local refers to is still there, for a place that is
// reached through it.
func (c *staleCheck) fresh(d int32, place Place) {
	if !c.report || c.st[d].stale == 0 || c.st[d].lost {
		return
	}
	c.say("use "+strconv.Itoa(int(d)), "_"+strconv.Itoa(int(place.Root))+" is used after what it borrows was changed, moved or freed in "+staleAt(c.st[d].stale))
}

func (c *staleCheck) operand(o Operand) {
	if o.Reads() {
		c.use(o.Place)
	}
}

// bind gives a dependent local what it refers to from here on.
func (c *staleCheck) bind(local int32, made []reach, through int32, ok bool, hold bool) {
	c.rebound(local)
	c.bindAt(c.number[local], made, through, ok, hold)
}

// bindAt is bind for the number of a dependent local.
func (c *staleCheck) bindAt(d int32, made []reach, through int32, ok bool, hold bool) {
	next := reaches{reach: []reach{}, from: []int32{}, lost: !ok}
	count := c.countOf(d)
	for _, r := range made {
		r.hold = hold
		c.add(&next, r)
	}
	if through >= 0 {
		next.from = withOne(c.st[through].from, through)
		next.lost = next.lost || c.st[through].lost
		next.parts, next.none, next.blind = c.st[through].parts, c.st[through].none, c.st[through].blind
	}
	if c.parts.moves && !next.lost {
		c.leaveApart(d, next.reach)
	}
	c.st[d] = next
	c.renewed(d)
	c.unmade(d, count.first)
	if c.parts.moves && !next.many {
		c.liesHere(d)
	}
	c.countOn(d, count)
}

// tally is what the state says of how many places a dependent local was given.
type tally struct {
	first  bool // it refers to nothing yet
	fewest int32
	most   int32
	row    int32
}

// countOf returns what the state says of how many places a dependent local was given, which is
// about to be given one more.
func (c *staleCheck) countOf(d int32) tally {
	// A local that refers to nothing on every way here: each place it is given has the
	// fact that it is the first, and is never met with one that was reached through
	// the local before.
	out := tally{first: len(c.st[d].reach) == 0 && !c.st[d].lost && !c.st[d].many && !c.counted(d), most: maxGiven}
	// Otherwise each place it is given has a fact that agrees with every fact about
	// the local in the state, counted on by unmade as they are: the fewest and the
	// most that any of them says, and the row of statements where they all have the
	// same. The facts of the places the local has are not enough: the state may stand
	// for a way on which the local refers to nothing and a place that was reached
	// through it is still there, with a count of its own. Where the pass gave up on
	// the local, or it holds several things, or a place of it has no fact about it,
	// the new place only says that this statement gave it, and that it is one place
	// after the first at least.
	known := !c.st[d].lost && !c.st[d].many
	for _, r := range c.st[d].reach {
		known = known && factAt(r.facts, d) >= 0
	}
	seen := false
	for i := 0; i < len(c.st) && known; i++ {
		for _, r := range c.st[i].reach {
			k := factAt(r.facts, d)
			if k < 0 {
				continue
			}
			if !seen {
				out.fewest, out.most, out.row = r.facts[k+1], r.facts[k+2], r.facts[k+4]
				seen = true
				continue
			}
			if r.facts[k+1] < out.fewest {
				out.fewest = r.facts[k+1]
			}
			if r.facts[k+2] > out.most {
				out.most = r.facts[k+2]
			}
			if r.facts[k+4] != out.row {
				out.row = 0
			}
		}
	}
	return out
}

// countOn gives the places that a dependent local was given the fact of how many it had before.
func (c *staleCheck) countOn(d int32, before tally) {
	at := c.here()
	for i, r := range c.st[d].reach {
		if before.first {
			c.st[d].reach[i].facts = withFact(r.facts, d, 0, 0, at, rowAfter(1, at), 1)
		} else {
			// A place that was reached through the local itself, or through one that
			// was made from it, has a fact about it already, which unmade counted on.
			c.st[d].reach[i].facts = withFact(r.facts, d, onceMore(before.fewest), onceMore(before.most), at, rowAfter(before.row, at), 0)
		}
	}
}

// counted reports whether the state still counts the places that a dependent local was
// given: a place has a fact about it, or was reached through it since it last started
// anew. A local that was given nothing the pass follows goes on from there when it is
// given a place again.
func (c *staleCheck) counted(d int32) bool {
	for _, b := range c.st {
		c.work += len(b.reach)
		for _, r := range b.reach {
			if factAt(r.facts, d) >= 0 {
				return true
			}
			for _, m := range r.made {
				if m.d == d && !m.old && m.back != unknownBack {
					return true
				}
			}
		}
	}
	return false
}

// also adds to what a dependent local refers to: a value that is made of several
// borrowed parts.
func (c *staleCheck) also(local int32, made []reach, through int32, ok bool) {
	c.alsoAt(c.number[local], made, through, ok)
}

// alsoAt is also for the number of a dependent local.
func (c *staleCheck) alsoAt(d int32, made []reach, through int32, ok bool) {
	// A value that is made of one borrowed part refers to one place, as a borrow
	// does. With a second part it may refer to several places at once, and nothing
	// that is reached through it is known by it.
	one := len(c.st[d].reach) == 0 && !c.st[d].many
	for _, r := range made {
		c.add(&c.st[d], r)
	}
	if !one {
		c.st[d].many = true
	}
	c.unmade(d, false)
	if !ok {
		c.st[d].lost = true
	}
	if through >= 0 && through != d {
		c.st[d].from, _ = withAll(withOne(c.st[d].from, through), c.st[through].from)
		c.st[d].lost = c.st[d].lost || c.st[through].lost
		c.st[d].none = c.st[d].none || c.st[through].none
		c.st[d].blind = c.st[d].blind || c.st[through].blind
	}
}

// hits reports whether a write to a place surely changes what a reach refers to.
func hits(target reach, r reach) bool {
	a, b := target.place, r.place
	if a.Global != b.Global || a.Root != b.Root {
		return false
	}
	for i := 0; i < len(a.Proj) && i < len(b.Proj); i++ {
		if a.Proj[i].Kind == ProjField && b.Proj[i].Kind == ProjField && a.Proj[i].Field != b.Proj[i].Field {
			return false
		}
	}
	if len(a.Proj) <= len(b.Proj) {
		// The place that is referred to, or something it is a part of, is written.
		return true
	}
	// A part of the place is written: that leaves the hold of a loop as it is. A place
	// that was not followed to its end may be the part that is written, and what a call lent
	// for the loop is some part of the place too.
	return !r.hold || r.any
}

// change marks stale every dependent local that refers to a place a statement changes,
// moves from or frees. skip is a local the statement gives something new to refer to,
// or -1.
func (c *staleCheck) change(place Place, more []Proj, skip int32) {
	targets, through, ok := c.resolve(place, more)
	if !ok {
		c.unequal(-1) // it may be any variable
		return
	}
	c.changed(reaches{reach: targets, none: c.nothing(through)}, through, skip)
}

// nothing reports whether a dependent local refers to nothing the pass follows on some of
// the ways the state stands for: no place, or one that a raw pointer points at. What is
// reached through it is not there on those ways either. -1 is no local.
func (c *staleCheck) nothing(d int32) bool {
	return d >= 0 && c.st[d].none
}

// left marks stale every dependent local that refers to a place whose value is gone:
// moved out, or ended with its storage. That ends what a deferred call reaches too.
func (c *staleCheck) left(place Place) {
	c.gone = true
	c.change(place, []Proj{}, -1)
	c.gone = false
}

// changed is change for places that are resolved: through is the dependent local
// they were reached through, or -1. The call of a function value changes several of them at
// once: there many is set.
func (c *staleCheck) changed(targets reaches, through int32, skip int32) {
	for _, t := range targets.reach {
		c.varies(t.place)
	}
	for d := range c.deps {
		if int32(d) == through || int32(d) == skip || c.st[d].stale != 0 && len(c.waiters[d]) == 0 {
			continue
		}
		// A write through a borrow is a write through what it was made from, on some way at
		// least. Where one value holds several things, as a function value does, nothing more
		// is known.
		from := through >= 0 && among(c.st[through].from, int32(d))
		if from && c.st[through].many {
			continue
		}
		c.work += len(targets.reach) * len(c.st[d].reach)
		for _, t := range targets.reach {
			found := false
			for _, r := range c.st[d].reach {
				if r.keep && !c.gone {
					continue // the variable is still there
				}
				if c.compared(t, r) {
					continue // the body of the loop has
				}
				if !c.gone && c.spared(t, r, through) || len(c.good) > 0 && c.ledThere(int32(d), r) {
					continue
				}
				if from && (c.st[d].none || oneOfSeveral(r, c.st[d])) {
					// The borrow may refer to it on those ways alone on which the write goes
					// through the borrow.
					continue
				}
				if !byWayOf(t.made, int32(d)) && struck(t, r) && onOneWay(t, targets, r, c.st[d]) {
					found = true
					break
				}
			}
			if found {
				if c.st[d].stale == 0 {
					c.st[d].stale = c.here()
				}
				c.spoil(int32(d), targets)
				break
			}
		}
	}
}

// spared reports whether a write through a local leaves good what a deferred call
// reaches by a borrow: the write goes through that borrow as it stood when the call
// took it, or through a local that was made from the borrow as it stood then, and it
// leaves the call's place where it is. What the borrow led to is where it was. A
// borrow that was given another place since leads elsewhere, and a write through it
// is a write by another way.
//
// A value that holds several things, as a function value does and a deferred call in
// a loop, was made through all of them, and the list of what it was made from says
// nothing of the way one write of it goes. There the place that is written tells, by
// the borrow it was reached by itself, or by its own list, where that has the borrow. When
// that was does not matter: the program writes through the borrow, and leaves tells by the
// places that the write changes nothing but what is in the call's place; or, where both are variables that hold a window
// and the call's place was followed to its end, by being the place of an element, as
// leaves has it for any such variable.
//
// The pass counts the places a borrow was given since only to maxBack, and a local
// that was made from a borrow on one way may refer to another place on another way.
// So the borrow alone does not decide: the two places do, wherever the pass followed
// the place that is written to its end, as leaves has it.
//
// What a function value needs as it was is written by a call of that value alone, or of one
// that was made from it: that leaves it good for the next call, whenever that is made.
func (c *staleCheck) spared(target reach, r reach, through int32) bool {
	if r.by == 0 || through < 0 {
		return false
	}
	if r.then {
		return r.back == 0 && through == r.by-1 || among(c.st[through].from, asThen(r.by-1, r.back))
	}
	if c.st[through].many {
		same := target.by == r.by || target.led == r.by || lists(target.made, r.by-1)
		return (same || (c.windowed(target) && !c.declared(r.by-1) && !r.deep)) && c.leaves(target, r)
	}
	if !(r.back == 0 && through == r.by-1) && !among(c.st[through].from, asThen(r.by-1, r.back)) {
		return false
	}
	// Where leaves says yes, the write frees nothing of the call's place. Its no says
	// little of a place that is written and was not followed to its end, whose length
	// is that of the part that was followed: there the borrow decides, while the count
	// tells one time from another.
	return c.leaves(target, r) || (target.deep && r.back < maxBack)
}

// leaves reports whether a write to a place leaves where it is what a deferred call
// reaches by a borrow. For a borrow that was declared with `&` the places decide, as
// inPlace has it for storage. A variable that holds a window refers to the elements,
// and what is written by such a variable is an element or a part of one: cb accepts no
// other write through a window. A write that goes as far as the call's place is then a
// write of an element, which frees none of them and moves none, when it was reached by
// the same variable. It is one too when it was reached by any other variable that holds
// a window, a window of that window among them, but only where the call's place was
// followed to its end. There the variable and the length decide, and the steps are not
// looked at. Any other write is held to what inPlace says of a local that holds what a
// place owns.
func (c *staleCheck) leaves(target reach, r reach) bool {
	if c.declared(r.by - 1) {
		return inPlace(target, r, true)
	}
	if len(target.place.Proj) == len(r.place.Proj) {
		if target.by == r.by || target.led == r.by {
			return true
		}
		if c.windowed(target) && !r.deep {
			return true
		}
	}
	return inPlace(target, r, false)
}

// windowed reports whether a place that is written was reached by a variable that holds a
// window: the borrow it was reached by itself, or the one that led to what reached it.
func (c *staleCheck) windowed(target reach) bool {
	by := target.by
	if by == 0 {
		by = target.led
	}
	return by != 0 && !c.declared(by-1)
}

// inPlace reports whether a write to a place leaves where it is what a local refers
// to. storage says that the local refers to the storage of the place and finds what is
// in it when it is used: a deferred call that reaches the place by a borrow that was
// declared with `&` does. A write to that place, to a part of it, or to a place beside
// it frees nothing of that storage. A write to a place that the call's place is a part
// of leaves it where it is only if nothing but fields lead from the one to the other:
// then the call's place is storage of the place that is written, and not something
// that place owns and a new value frees.
//
// That holds for the places of variables, fields and elements. An entry of a map is
// no such storage: a write to the map may move every entry, and the pass has no step
// that tells the write of one entry from one that adds an entry. A borrow of an entry
// is given the benefit here, as it was before this rule.
//
// Without storage the local holds what the place owns. What a call reaches by a
// variable that holds a window is the elements, which the slice owns: a new value for
// the slice, or for what the slice is a part of, frees them, and only a write to a
// part of them leaves them where they are.
//
// Where the call's place was not followed to its end, the steps the pass has tell as
// far as they go: a write to a place that owns one of them frees the rest too. Past
// them the pass cannot tell, and does not say that the write changes the place.
func inPlace(target reach, r reach, storage bool) bool {
	if !storage {
		return len(target.place.Proj) > len(r.place.Proj)
	}
	for i := len(target.place.Proj); i < len(r.place.Proj); i++ {
		if r.place.Proj[i].Kind != ProjField {
			return false
		}
	}
	return true
}

// declared reports whether a dependent local, by its number, is a borrow that was
// declared with `&`: it refers to the storage of a place, where a window holds the
// elements that a slice owns.
func (c *staleCheck) declared(d int32) bool {
	return d >= 0 && int(d) < len(c.deps) && c.f.Locals[c.deps[d]].Ref
}

// called marks what a call through a function value changes: the places the value
// writes when it runs. A value that owns what it captured changes nothing here, and
// one that a parameter holds is the caller's to answer for.
func (c *staleCheck) called(place Place) {
	d := c.dep(place)
	if d < 0 {
		return
	}
	if c.st[d].lost {
		c.unequal(-1)
	}
	written := []reach{}
	for _, r := range c.st[d].reach {
		if r.writes {
			place := r.place
			if r.within && !r.deep {
				place = c.anyOf(place)
			}
			written = append(written, reach{place: place, deep: r.deep, any: r.any, turn: r.turn, way: r.way, by: r.by, led: r.led, back: r.back, facts: r.facts, kin: r.kin, some: r.some, sides: r.sides, made: r.made, tail: r.tail})
		}
	}
	c.changed(reaches{reach: written, many: c.st[d].many, parts: c.st[d].parts, none: c.st[d].none}, d, -1)
}

// anyOf returns the place of the elements of a slice, or of the entries of a map: any of them.
func (c *staleCheck) anyOf(place Place) Place {
	proj := []Proj{}
	proj = append(proj, place.Proj...)
	proj = append(proj, anyIndex())
	return Place{Global: place.Global, Root: place.Root, Proj: proj}
}

// steady reports whether a place is there until something is moved out of it or freed: a
// variable or a field of one through structs. What a literal is handed through a holder is
// one too, since the verifier lets nothing empty such a holder (kept).
func (c *staleCheck) steady(p Place) bool {
	for i, step := range p.Proj {
		held := i == 0 && step.Kind == ProjPayload && step.Field == AltPresent && !p.Global && c.f.Locals[p.Root].Holder != NotHolder
		if step.Kind != ProjField && !held {
			return false
		}
	}
	return true
}

// lend adds to what a function value, or the local of a `defer` statement, refers to
// one thing it is given to reach or to look at. then is set for what a function value
// needs as it is now, bits for a slice that it has for itself (KeepsBits), and within for one
// whose elements alone it writes. window is set for a window that a deferred call has the bits of and writes.
func (c *staleCheck) lend(local int32, arg Arg, deferred bool, captured bool, then bool, bits bool, within bool, window bool) {
	o := arg.Value
	if !o.Reads() {
		return
	}
	view := c.viewed(o.Place)
	if o.Kind == OperandMove && !view {
		return // the function owns it, and it borrows nothing
	}
	if view && arg.Pass != PassRef && arg.Pass != PassInout && (o.Kind == OperandMove || c.p.Types.IsCopy(o.Type)) {
		// The function has the view for itself, and what the view borrows is lent to it.
		made, through, ok := c.behind(o)
		c.also(local, made, through, ok)
		return
	}
	if arg.Pass != PassRef && arg.Pass != PassInout && (arg.Pass != PassLend || c.p.Types.IsCopy(o.Type)) {
		return
	}
	d := c.number[local]
	if src := c.wholeDep(o.Place); src >= 0 && src != d && !c.f.Locals[o.Place.Root].Ref && !c.owner(o.Place) && (arg.Pass == PassLend || c.p.Types.Under(o.Type) == types.KindFunc) {
		// The bits of another dependent local: what that one refers to, as it does. A
		// function value that is reached where it is, to be called, is the same: a
		// call of it writes what the value writes, and nothing more.
		// A function value that is deferred reaches the variables it was given by
		// address where they are, as the deferred call of a literal does.
		still := deferred && c.p.Types.Under(o.Type) == types.KindFunc
		for _, r := range c.st[src].reach {
			if still && r.view > 0 && c.keptIn(c.st[src], r.view-1) {
				continue // the deferred call finds in the view what it borrows by then
			}
			if still && r.led == 0 && c.staysFor(r) {
				r.keep = true
			}
			r.writes = r.writes || window
			// What the other local keeps in one reach is one reach of this one.
			r.sum = false
			if still && r.writes && !r.keep && r.led == 0 && r.by == 0 {
				// A place that does not stay by itself, as an element, which the value
				// writes: it has to be there for the deferred call as it is now.
				r.then = true
			}
			if still && r.then {
				// Another call of the same value writes the place as this one does.
				r.by, r.led, r.back = 0, 0, 0
				if r.writes {
					r.by = src + 1
				}
			}
			if still && r.led != 0 {
				// What the literal reaches through a borrow that it names: the
				// deferred call reaches it there, as a deferred literal does, whether
				// the pass followed the place to its end or not. led stays, and says
				// that the value was made before the call was held back.
				r.by = r.led
			}
			c.add(&c.st[d], r)
		}
		c.st[d].many = true
		c.unmade(d, false)
		c.st[d].lost = c.st[d].lost || c.st[src].lost
		c.st[d].none = c.st[d].none || c.st[src].none
		c.st[d].blind = c.st[d].blind || c.st[src].blind
		c.st[d].from, _ = withAll(withOne(c.st[d].from, src), c.st[src].from)
		if arg.Pass != PassLend {
			// The variable itself too, which has to be there when it is called.
			c.add(&c.st[d], reach{place: LocalPlace(o.Place.Root), then: then})
		}
		if view {
			made, through, ok := c.behind(o)
			c.also(local, made, through, ok)
		}
		return
	}
	made, through, ok := c.resolve(o.Place, []Proj{})
	if (bits || arg.Pass == PassLend && !c.p.Types.HoldsCell(o.Type)) && through >= 0 && LeadsInto(c.p, c.f, c.deps[through]) {
		made = c.unseated(made) // it has the bytes for itself
	}
	keep := deferred && arg.Pass != PassLend && through < 0 && c.steady(o.Place)
	by := int32(0)
	if deferred && (captured || arg.Pass == PassInout) && arg.Pass != PassLend && through >= 0 && c.namedBorrow(o.Place) {
		by = through + 1
	}
	led := int32(0)
	if !deferred && arg.Pass != PassLend && through >= 0 && c.namedBorrow(o.Place) {
		led = through + 1
	}
	for i := range made {
		made[i].writes, made[i].within = window || arg.Pass == PassInout && !c.onlyReads(o), arg.Pass == PassInout && within
		made[i].keep = keep
		made[i].then = then
		// The borrow leads where it leads, whether the pass followed it to the end
		// or not.
		made[i].by = by
		made[i].led = led
	}
	c.also(local, made, through, ok)
	if src := c.wholeDep(o.Place); src >= 0 && src != d && !c.f.Locals[o.Place.Root].Ref && !c.owner(o.Place) && (arg.Pass == PassRef || arg.Pass == PassInout) {
		// The address of a variable that holds a window, also one of views, or a function
		// value: the function reaches the variable where it is, and reads what it holds when it
		// runs. A new value for the variable is a change of what the function reaches.
		c.add(&c.st[d], reach{place: LocalPlace(o.Place.Root)})
		c.st[d].parts = true
	}
	if view {
		if !keep {
			made, through, ok := c.behind(o)
			if at := c.number[o.Place.Root]; !deferred && arg.Pass != PassLend && c.holder(o.Place) {
				for i := range made {
					made[i].view = at + 1
				}
			}
			for i := range made {
				made[i].then = !deferred
			}
			c.also(local, made, through, ok)
		}
		return
	}
}

// takenThen reports whether a function value that is made of a function needs argument i
// as it is where the value is made. A function that lends its sources to the value needs
// each of them. A method value stands for a method that was given its receiver there, as in
// Go: a method that only reads the receiver finds in it what it was, while one that writes
// it finds the variable.
func (c *staleCheck) takenThen(fn int32, i int) bool {
	if fn < 0 || int(fn) >= len(c.p.Funcs) {
		return false
	}
	f := c.p.Funcs[fn]
	return f.Carrier || f.Bound && i == 0 && c.readsOf(fn, i)
}

// staysFor reports whether a place that a function value reaches is one that a deferred call
// of the value finds where it is: a variable, or a field of one. It is no variable that holds
// a window or a function value: what such a variable holds when the call runs is nothing that
// the call was lent. And it is none that the value needs as it was (then).
func (c *staleCheck) staysFor(r reach) bool {
	owned := r.place.Global || c.number[r.place.Root] < 0 || c.holder(r.place) && !crosses(r.place)
	return owned && !r.then && !r.deep && !r.hold && c.steady(r.place)
}

// keptIn reports whether a deferred call of a function value finds a view where it is.
func (c *staleCheck) keptIn(value reaches, view int32) bool {
	for _, r := range value.reach {
		if !r.place.Global && r.place.Root == c.deps[view] && c.staysFor(r) {
			return true
		}
	}
	return false
}

// namedBorrow reports whether a place is a variable of the program that was declared
// with `&`, or a field of what it refers to through structs.
func (c *staleCheck) namedBorrow(place Place) bool {
	if place.Global {
		return false
	}
	at := c.f.Locals[place.Root]
	if at.Kind != LocalVar || at.Name == "" {
		return false
	}
	if !at.Ref {
		// A variable that holds a window, or the handle of a map, as a whole.
		return len(place.Proj) == 0 && at.Dependent && LentByBits(c.p, at.Type)
	}
	for _, step := range place.Proj {
		if step.Kind != ProjField {
			return false
		}
	}
	return true
}

// literalCaptures says of each value that a `defer` statement holds whether a function literal
// uses it of the function around it. The function that is held back calls a literal, which is no
// method value and says how many of its parameters are captures, or it makes one of what it was
// given, to lend it to the call.
func (c *staleCheck) literalCaptures(s Stmt) []bool {
	out := make([]bool, len(s.Args))
	if s.Rv != RvDefer || s.Func < 0 || int(s.Func) >= len(c.p.Funcs) {
		return out
	}
	f, called := c.p.Funcs[s.Func], false
	for _, block := range f.Blocks {
		if t := block.Term; !called && t.Kind == TermCall && t.Func >= 0 && int(t.Func) < len(c.p.Funcs) && !c.p.Funcs[t.Func].Bound {
			called = true
			for i := range out {
				out[i] = i < int(c.p.Funcs[t.Func].Captures)
			}
		}
	}
	for _, block := range f.Blocks {
		for _, made := range block.Stmts {
			if made.Kind != StmtAssign || made.Rv != RvClosure || made.Func < 0 || int(made.Func) >= len(c.p.Funcs) || c.p.Funcs[made.Func].Bound {
				continue
			}
			for _, held := range made.Args {
				for i, param := range f.Params {
					if i < len(out) && wholeLocal(held) == param {
						out[i] = true
					}
				}
			}
		}
	}
	return out
}

// wholeOf reports whether parameter i of a function stands for a variable that the function may
// give another value, or another length: one of the caller which is declared `inout var`, or one that a
// function literal captured (rule 10 in lent.go). A function that is not known may.
func (c *staleCheck) wholeOf(fn int32, i int) bool {
	if fn < 0 || int(fn) >= len(c.p.Funcs) {
		return true
	}
	f := c.p.Funcs[fn]
	if i < 0 || i >= len(f.Params) {
		return true
	}
	return f.Locals[f.Params[i]].Whole
}

// elementsOnly reports whether what a function literal captured as its parameter i is a slice or a map
// whose elements it writes, and which it never gives another value.
func (c *staleCheck) elementsOnly(o Operand, fn int32, i int) bool {
	kind := c.p.Types.Under(o.Type)
	return (kind == types.KindSlice || kind == types.KindMap) && !c.wholeOf(fn, i)
}

// readsOf reports whether parameter i of a function only reads what it is lent, so
// that a function which is lent to it is not called. Written here, as readsArg is.
func (c *staleCheck) readsOf(fn int32, i int) bool {
	if fn < 0 || int(fn) >= len(c.p.Funcs) {
		return false
	}
	f := c.p.Funcs[fn]
	return i >= 0 && i < len(f.Params) && f.Locals[f.Params[i]].ReadOnly
}

// wholeArg reports the same of argument i of a call: by the function that is called,
// by the type of a function value, or by the method an interface asks for.
func (c *staleCheck) wholeArg(t Term, i int) bool {
	T := c.p.Types
	switch t.Kind {
	case TermCall:
		return c.wholeOf(t.Func, i)
	case TermCallValue:
		if sig := T.Underlying(t.A.Type); T.Kind(sig) == types.KindFunc && i < T.Count(sig) {
			return T.ParamWhole(sig, i)
		}
	case TermCallMethod:
		if i == 0 {
			return false // the interface value
		}
		if len(t.Args) > 0 {
			iface := T.Underlying(t.Args[0].Value.Type)
			if T.Kind(iface) == types.KindInterface && t.Slot >= 0 && int(t.Slot) < T.NumIMethods(iface) {
				if sig := T.IMethod(iface, int(t.Slot)).Sig; i-1 < T.Count(sig) {
					return T.ParamWhole(sig, i-1)
				}
			}
		}
	}
	return true
}

// callersWindow reports whether a place is a whole parameter that holds the bits of a
// slice the caller lent for reading. The parameter is a header of the function's own;
// the elements are the caller's.
func (c *staleCheck) callersWindow(place Place) bool {
	if place.Global || len(place.Proj) != 0 {
		return false
	}
	l := c.f.Locals[place.Root]
	return l.Kind == LocalParam && l.Dependent && !l.Ref && c.p.Types.Under(l.Type) == types.KindSlice
}

// callersValue reports whether a place is a whole parameter that the caller lent for
// reading, of whatever type: a slice, a struct that owns slices, a pointer. The parameter
// holds the bits of the value, or is the place that the caller has. The function can change
// nothing that is reached through it, and the caller keeps all of it until the function
// returns.
func (c *staleCheck) callersValue(place Place) bool {
	if place.Global || len(place.Proj) != 0 {
		return false
	}
	l := c.f.Locals[place.Root]
	return l.Kind == LocalParam && (l.Dependent && !l.Ref || l.Ref && l.ReadOnly) && !c.p.Types.IsCopy(l.Type) && !c.p.Types.IsMutating(l.Type)
}

// lentParam reports whether a place is a whole parameter that holds the bits of a value
// which the caller owns: what callersValue says, and a function value that is lent to be
// called.
func (c *staleCheck) lentParam(place Place) bool {
	if place.Global || len(place.Proj) != 0 {
		return false
	}
	l := c.f.Locals[place.Root]
	return l.Kind == LocalParam && l.Dependent && !l.Ref && !c.p.Types.IsCopy(l.Type)
}

// lentBits reports whether a place is a whole local that holds the bits of what something
// else owns: such a parameter, a window, or a function value that borrows.
func (c *staleCheck) lentBits(place Place) bool {
	return c.lentParam(place) || (c.wholeDep(place) >= 0 && !c.f.Locals[place.Root].Ref)
}

// ofCaller reports whether an assignment to a slice parameter that was lent for
// reading gives it elements that the caller lent for reading: the bits of such a
// parameter, or of a dependent local that refers to parameters that were lent for
// reading and to nothing else, which holds windows of slices reached through them
// (ruling of 2026-12-12), or no elements at all on a path where the local was given
// none. The caller keeps what it lent that way until the function returns,
// and the function can change none of it, under whichever parameter it reaches it. A
// slice that was lent for writing is not among them: the function may change its
// elements, and replace it when it was lent whole.
//
// A parameter that From names is given elements of its own slice and of no other: the
// callers keep that argument lent for as long as they use the result, and every other one
// until the function returns.
func (c *staleCheck) ofCaller(s Stmt) bool {
	if s.Kind != StmtAssign || s.Rv != RvUse || s.A.Kind != OperandCopy {
		return false
	}
	named := c.f.Names(s.Dest.Root)
	if c.callersWindow(s.A.Place) {
		return !named || s.A.Place.Root == s.Dest.Root
	}
	d := c.wholeDep(s.A.Place)
	if d < 0 || c.st[d].lost || c.st[d].blind || c.st[d].stale != 0 {
		return false
	}
	// A parameter refers to what the caller lent it, which the pass keeps no place
	// for. A variable of the function that refers to nothing holds no elements yet.
	if len(c.st[d].reach) == 0 && c.f.Locals[s.A.Place.Root].Kind == LocalParam {
		return false
	}
	for _, r := range c.st[d].reach {
		if r.place.Global || !c.callersValue(LocalPlace(r.place.Root)) || (named && r.place.Root != s.Dest.Root) {
			return false
		}
	}
	return true
}

// rebound marks what a new value for a dependent local, or the end of its storage,
// does to the function values and deferred calls that were given its address.
func (c *staleCheck) rebound(local int32) {
	c.changed(reaches{reach: []reach{{place: LocalPlace(local)}}}, -1, c.number[local])
}

// recut marks what a new window for a slice parameter that was lent for reading does to what
// refers to the slice that is there, and not to its elements.
func (c *staleCheck) recut(param int32) {
	for d := range c.deps {
		for _, r := range c.st[d].reach {
			if r.slot && !r.place.Global && r.place.Root == param {
				if c.st[d].stale == 0 {
					c.st[d].stale = c.here()
				}
				c.spoil(int32(d), reaches{})
				break
			}
		}
	}
}

// holds reports whether a place starts at the hold of a loop.
func (c *staleCheck) holds(place Place) bool {
	d := c.dep(place)
	if d < 0 {
		return false
	}
	for _, r := range c.st[d].reach {
		if r.hold {
			return true
		}
	}
	return false
}

// overlap reports whether two places of one statement surely share storage. An
// element of a slice is taken to be any element.
func (c *staleCheck) overlap(a Place, more []Proj, b Place) ([]reach, bool) {
	if c.holds(a) || c.holds(b) {
		return []reach{}, false
	}
	x, through, ok := c.resolve(a, more)
	if !ok {
		return []reach{}, false
	}
	return c.shares(reaches{reach: x, none: c.nothing(through)}, b)
}

// shares reports whether one of the places in x surely shares storage with the place b.
func (c *staleCheck) shares(x reaches, b Place) ([]reach, bool) {
	list, through, fine := c.resolve(b, []Proj{})
	if !fine {
		return []reach{}, false
	}
	y := reaches{reach: list, none: c.nothing(through)}
	if d := c.wholeDep(b); d >= 0 && c.st[d].many && !c.f.Locals[b.Root].Ref && !c.owner(b) {
		// A value that reaches several places at once: a function value is held to all of
		// them, on every way, and not to one or another of them.
		y = reaches{reach: c.st[d].reach, many: true, parts: c.st[d].parts, none: c.st[d].none}
	}
	return meeting(x, y)
}

// meeting returns a reach of one value and a reach of another that are one place, or of which
// one is a part of the other, on a way on which both values refer to them.
func meeting(x reaches, y reaches) ([]reach, bool) {
	for _, p := range x.reach {
		for _, q := range y.reach {
			if (p.deep && !p.any) || (q.deep && !q.any) {
				continue
			}
			if (struck(p, q) || struck(q, p)) && onOneWay(p, x, q, y) {
				return []reach{p, q}, true
			}
		}
	}
	return []reach{}, false
}

// say adds a problem at the statement the walk is at, once.
func (c *staleCheck) say(key string, text string) {
	if !c.report {
		return
	}
	key = key + " " + strconv.Itoa(c.block) + " " + strconv.Itoa(c.stmt)
	if c.said[key] {
		return
	}
	c.said[key] = true
	c.problems = append(c.problems, c.f.Name+", b"+strconv.Itoa(c.block)+" statement "+strconv.Itoa(c.stmt)+": "+text)
}

// alone checks the arguments of a call: what the function is given to write, or to
// take over, is reached through no other argument. The function has them all for as
// long as it runs. An argument that the function gets as a value of its own, a copy
// type with no cell that is passed as a copy, may read what the function is given to
// write: it is read before the function runs. A function value that is lent to be
// called writes what it was made to write, and only reads the rest of what it
// captured: another argument may read that too. The same holds for a variable of a
// function type that is lent to be written, as a function literal is lent the
// variable it calls: the callee calls the function value or gives the variable
// another one, and neither writes what the value only reads.
//
// reads says of an argument that the parameter it goes to only reads it: a function
// value that is lent there is not called, and is an argument like any other that is
// lent for reading.
//
// called says that the first of args is the function value that is called, and no
// argument: it is lent to be called for as long as it runs, so what it captured is
// reached through no argument that is written, and what it writes through none at all.
//
// later says that the function is held back until the return. A view that it reaches where it
// is may borrow something else by then, and viewsWait asks when the call runs.
func (c *staleCheck) alone(args []Arg, called bool, later bool, whole func(i int) bool, reads func(i int) bool) {
	name := func(i int) string {
		switch {
		case !called:
			return "argument " + strconv.Itoa(i)
		case i == 0:
			return "the function value that is called"
		}
		return "argument " + strconv.Itoa(i-1)
	}
	for i, arg := range args {
		if !arg.Value.Reads() {
			continue
		}
		gives := arg.Value.Kind == OperandMove && (c.wholeDep(arg.Value.Place) < 0 || c.owner(arg.Value.Place))
		calls := arg.Pass == PassLend && Mutates(c.p, c.f, arg.Value) && !reads(i)
		if arg.Pass != PassInout && !gives && !calls {
			continue
		}
		more := []Proj{}
		if arg.Pass == PassInout && c.isSlice(arg.Value.Place) && !whole(i) {
			more = append(more, anyIndex())
		}
		d := c.wholeDep(arg.Value.Place)
		// What a function value writes is known of the local that has the value. One that is
		// reached through a borrow of the place that holds it is held to as that place.
		byCall := calls && !gives && arg.Pass != PassInout && d >= 0 && !c.f.Locals[arg.Value.Place.Root].Ref && !c.st[d].lost && !c.holds(arg.Value.Place)
		// A place of a function type that promises is such a variable too: a call
		// through it writes nothing that the function captured.
		variable := arg.Pass == PassInout && !arg.Value.Place.Global && d >= 0 && !c.f.Locals[arg.Value.Place.Root].Ref && (Mutates(c.p, c.f, arg.Value) || c.p.Types.CalledUnder(PlaceType(c.p, c.f, arg.Value.Place)))
		if variable && !c.st[d].lost && !c.holds(arg.Value.Place) {
			byCall = true
		}
		written := reaches{reach: []reach{}}
		if byCall {
			written.many, written.parts, written.none = c.st[d].many, c.st[d].parts, c.st[d].none
			for _, r := range c.st[d].reach {
				if r.writes {
					written.reach = append(written.reach, reach{place: r.place, deep: r.deep, any: r.any, facts: r.facts, kin: r.kin, some: r.some, sides: r.sides, made: r.made})
				}
			}
		}
		for j, other := range args {
			if j == i || !other.Value.Reads() {
				continue
			}
			if (arg.Pass == PassInout || byCall) && !gives && other.Pass == PassCopy && other.Value.Kind == OperandCopy {
				// The function gets the bytes of the other argument, which are read
				// before it runs: a copy type with no cell refers to nothing, so the
				// function reaches what it writes through this argument alone. That
				// holds as well for what a function value writes when it is called.
				if t := other.Value.Type; c.p.Types.IsCopy(t) && !c.p.Types.HoldsCell(t) {
					if byCall && c.sharesBehind(written, other.Value) || !byCall && c.reachesBehind(arg.Value.Place, more, other.Value) {
						c.say("args", name(i)+" is given to be written or kept, and "+name(j)+" borrows from it")
						return
					}
					continue
				}
			}
			found := false
			waits := later && c.keptThere(other)
			if byCall {
				if !c.holds(other.Value.Place) {
					_, found = c.shares(written, other.Value.Place)
					found = found || !waits && c.sharesBehind(written, other.Value)
				}
				if variable && !other.Value.Place.Global && other.Value.Place.Root == arg.Value.Place.Root {
					found = true // the variable itself, named twice
				}
			} else {
				if !c.inSlot(j) {
					_, found = c.overlap(arg.Value.Place, more, other.Value.Place)
				}
				found = found || !waits && c.reachesBehind(arg.Value.Place, more, other.Value) && !c.ledThen(args, i, j)
			}
			if found {
				c.say("args", name(i)+" is given to be written or kept, and "+name(j)+" reaches the same value")
				return
			}
		}
	}
}

// aloneIn checks what a call is given: its arguments, and the function value it goes
// through where it names no function.
func (c *staleCheck) aloneIn(t Term) {
	whole := func(i int) bool { return c.wholeArg(t, i) }
	reads := func(i int) bool { return c.readsArg(t, i) }
	if t.Kind != TermCallValue {
		c.alone(t.Args, false, false, whole, reads)
		return
	}
	args := []Arg{{Value: t.A, Pass: PassLend}}
	args = append(args, t.Args...)
	c.alone(args, true, false, func(i int) bool { return i == 0 || whole(i-1) }, func(i int) bool { return i > 0 && reads(i-1) })
}

// moved marks what an operand moves out of its place. A dependent local that is
// handed on as a whole leaves what it refers to where it is.
func (c *staleCheck) moved(o Operand) {
	if o.Kind == OperandMove && (c.wholeDep(o.Place) < 0 || c.owner(o.Place)) {
		c.left(o.Place)
	}
}

// entries marks what a statement does to the entries of a map, or to the elements of
// a slice: an entry is added or removed, so that the entries may be somewhere else
// afterwards, which ends every borrow of one. The hold of a loop over the map stays: the
// loop goes by positions, and looks at each anew. skip is as in change.
func (c *staleCheck) entries(base Place, skip int32) {
	c.change(base, []Proj{anyIndex()}, skip)
}

// result gives the destination of a call its value.
func (c *staleCheck) result(place Place) {
	if d := c.wholeDep(place); d >= 0 && !c.f.Locals[place.Root].Ref {
		c.rebound(place.Root)
		c.st[d] = reaches{reach: []reach{}, from: []int32{}, blind: true}
		c.unmade(d, true)
		if beside := c.beside[d]; beside >= 0 && c.lendsViews(place.Root) {
			c.st[beside] = reaches{reach: []reach{}, from: []int32{}, blind: true}
			c.unmade(beside, true)
		}
		return
	}
	if c.lentParam(place) {
		c.say("parameter", "a parameter that was lent is given the result of a call")
	}
	c.use(place)
	c.change(place, []Proj{}, -1)
}

// seated adds to what a borrow refers to the local that holds the view it was made of: the
// borrow leads into that local, and is good while the local is there and holds that view.
func (c *staleCheck) seated(s Stmt) {
	d := c.wholeDep(s.Dest)
	seats := c.seatsOf(s)
	if d < 0 || len(seats) == 0 {
		return
	}
	for _, one := range c.forPart(s.Dest.Root, seats, s.Part) {
		c.add(&c.st[d], one)
	}
	c.st[d].parts = true
}

// seatsOf returns the local of a view or of a window that the destination of a statement refers to, or the one of
// several values there that the statement is about: none, or one.
func (c *staleCheck) seatsOf(s Stmt) []reach {
	if window := HasBits(c.p, c.f, s.Base); window >= 0 && c.hasAddress(s.Dest.Root, s.Part, c.f.Locals[window].Type) {
		// The local that has a window, for what refers to the slice that is there.
		return []reach{{place: LocalPlace(window), slot: true}}
	}
	view := ViewIn(c.p, c.f, s.Base)
	if view < 0 || LeavesView(c.p, c.f, s.Base) {
		return []reach{}
	}
	// Who has the bits of a slice or of a map is no longer led by the view, and a window of an array leads to the array.
	if from := PlaceType(c.p, c.f, s.Base); LeadsInto(c.p, c.f, s.Dest.Root) || !LentByBits(c.p, from) || c.hasAddress(s.Dest.Root, s.Part, from) {
		return []reach{{place: LocalPlace(view)}}
	}
	return []reach{}
}

// seat reports whether a reach is of a local that holds a view.
func (c *staleCheck) seat(r reach) bool {
	return r.slot || ViewIn(c.p, c.f, r.place) >= 0
}

// taken returns what a local refers to that is made of a place, which was reached through
// a borrow. A local that takes the bits found there, and not where they are, refers to no
// view that the place lies in: a window of a slice, and an interface value that is seen as
// another one. A window of an array leads to the array where it is. part is the one of several values of the
// local that is asked for, or 0.
func (c *staleCheck) taken(local int32, part int32, place Place, made []reach, through int32) []reach {
	if through < 0 || !LeadsInto(c.p, c.f, c.deps[through]) {
		return made
	}
	from := PlaceType(c.p, c.f, place)
	bits := LentByBits(c.p, from) && !c.p.Types.HoldsBorrow(from) && !c.hasAddress(local, part, from)
	if bits || c.p.Types.IsDynamic(from) && !LeadsInto(c.p, c.f, local) {
		return c.unseated(made)
	}
	return made
}

// hasAddress reports whether a local that the statement the walk is at gives a borrow may have the address of the place
// with a slice or a map of a type, and not the bits of that alone. Of the calls that the body of a loop puts off the
// call says so that the statement is about.
func (c *staleCheck) hasAddress(local int32, part int32, held types.Type) bool {
	if c.stmt < len(c.f.Blocks[c.block].Stmts) {
		if call, ahead := c.f.AheadOf(c.block, c.stmt); ahead && call.Dest.Root == local {
			return c.p.GivesAddress(call, held)
		}
	}
	return LeadsToBits(c.p, c.f, local, part, held)
}

// unseated leaves the locals that hold views out of a list of places.
func (c *staleCheck) unseated(made []reach) []reach {
	out := []reach{}
	for _, r := range made {
		if !c.seat(r) {
			out = append(out, r)
		}
	}
	return out
}

// unbound says that a statement makes something stand for a place that is no local which
// this pass follows: a parameter, which stands for what the caller lent, or an owner.
func (c *staleCheck) unbound() {
	c.say("unbound", "a parameter or an owner is made to stand for another place")
}

// holder reports whether a place starts at a local that holds a borrow as its value: the
// result of a call that lends a place, or of this function where it lends its caller one.
// So does a view. A local that refers to a place which holds a view is no such local.
func (c *staleCheck) holder(place Place) bool {
	return !place.Global && c.p.Types.HoldsBorrow(c.f.Locals[place.Root].Type) && !c.refersToViews(place.Root)
}

// lentOut checks what a local borrows that the function returns as its result nth: a place of
// what From names for that, and of nothing else. The caller holds that alone for as long as it
// uses the result. owner is the result where the local is the carrier of it, and -1 where the
// local is the result itself. A result that has several values together is asked of all that From
// names here, and of what it names for each where they are put together (see partsOut).
func (c *staleCheck) lentOut(local int32, owner int32, nth int) {
	d := c.number[local]
	f := c.f
	if Together(c.p.Types, f.Locals[c.f.Results[nth]].Type) == types.Invalid {
		f = f.Returning(nth)
	}
	named := f.Named()
	if d < 0 || c.st[d].lost || len(named) == 0 {
		return
	}
	// Storage behind a raw pointer has no owner that this pass knows: that it is part of what
	// the function was lent is what the `unsafe` block around it says.
	foreign := false
	for _, r := range c.st[d].reach {
		if owner >= 0 && !r.place.Global && r.place.Root == owner {
			continue
		}
		switch {
		case r.part > 0:
			// One of several values that are passed on together.
			foreign = foreign || !c.lentByClause(c.f.Returning(int(r.part)-1), r)
		case r.part == everyValue:
			// Each of them that borrows may borrow this.
			T, values := c.p.Types, Together(c.p.Types, f.Locals[c.f.Results[nth]].Type)
			for i := 0; values != types.Invalid && i < T.Count(values); i++ {
				foreign = foreign || T.HoldsBorrow(T.At(values, i)) && !c.lentByClause(c.f.Returning(i), r)
			}
		default:
			foreign = foreign || !c.lentByClause(f, r)
		}
	}
	if foreign {
		c.foreignOut(named)
	}
}

// foreignOut says that a result leads to what no parameter lent that the clause names.
func (c *staleCheck) foreignOut(named []int32) {
	names := ""
	for i, param := range named {
		if i > 0 {
			names += " and "
		}
		names += "_" + strconv.Itoa(int(param))
	}
	c.say("foreign", "the result leads to a place that "+names+" did not lend")
}

// partsOut is lentOut for the values that a function which can fail returns together, where each
// has a clause of its own: it is asked where they are put together.
func (c *staleCheck) partsOut(s Stmt) {
	if len(c.f.Results) != 1 || s.Dest.Global || s.Dest.Root != c.f.Results[0] || Together(c.p.Types, c.f.Locals[s.Dest.Root].Type) == types.Invalid || s.Alt != AltPresent {
		return
	}
	for i, one := range s.Args {
		if !one.Reads() || !c.p.Types.HoldsBorrow(one.Type) {
			continue
		}
		f, foreign := c.f.Returning(i), false
		made, _, ok := c.resolve(Lent(one.Place), []Proj{})
		for _, r := range made {
			foreign = foreign || !c.lentByClause(f, r)
		}
		if ok && foreign && len(f.From) > 0 {
			c.foreignOut(f.Named())
			return
		}
	}
}

// handsApart checks the results of a function against each other, where the caller may write
// through what it is lent: a write through one of them must leave the others as they are, and
// besides takes that from the function that was called. The function around a loop takes the same
// from the body, which returns for it (see Local.Out).
func (c *staleCheck) handsApart() {
	outs, writes := c.f.Results, []bool{}
	if c.f.Loop {
		outs = []int32{}
		for i := 0; i < int(c.f.Captures); i++ {
			if l := c.f.Locals[c.f.Params[i]]; l.Out {
				outs = append(outs, c.f.Params[i])
				writes = append(writes, c.p.Types.LentToWrite(l.Type))
			}
		}
	} else {
		for i := range outs {
			writes = append(writes, c.f.LendsToWrite(c.p.Types, i))
		}
	}
	for i, one := range outs {
		if !writes[i] || len(outs) < 2 {
			continue
		}
		a := c.number[one]
		if a < 0 || c.st[a].lost || !c.holder(LocalPlace(one)) || c.view(one) {
			continue // a value of its own, or one that nothing is written through
		}
		for j, other := range outs {
			b := c.number[other]
			if j == i || b < 0 || c.st[b].lost || !c.holder(LocalPlace(other)) {
				continue
			}
			if _, met := meeting(c.st[a], c.st[b]); met {
				c.say("results", "the caller may write through the result _"+strconv.Itoa(int(one))+", and the result _"+strconv.Itoa(int(other))+" reaches the same value")
				return
			}
		}
	}
}

// putApart is handsApart for a function that can fail. Its values are put together into the one
// result that it returns, and a caller that takes them out again is told the same of them (see
// resultIn): so it is asked where they are put together.
func (c *staleCheck) putApart(s Stmt) {
	T := c.p.Types
	for i, one := range s.Args {
		if !one.Reads() || !T.LentToWrite(one.Type) {
			continue // a value of its own, or one that nothing is written through
		}
		for j, other := range s.Args {
			if j == i || !other.Reads() || !T.HoldsBorrow(other.Type) {
				continue
			}
			if _, met := c.overlap(Lent(one.Place), []Proj{}, Lent(other.Place)); met {
				c.say("results", "the caller may write through value "+strconv.Itoa(i)+" of the result, and value "+strconv.Itoa(j)+" reaches the same place")
				return
			}
		}
	}
}

// lentByClause reports whether what a reach refers to is a part of what From names, for the function
// as one of its results is seen.
func (c *staleCheck) lentByClause(f Func, r reach) bool {
	// A slice that was lent by its bits lies in a local of the function.
	if r.place.Global || r.slot {
		return false
	}
	for _, s := range f.From {
		if s.At < 0 || s.At >= len(f.Params) || f.Params[s.At] != r.place.Root || !mayLie(r, s.Path) {
			continue
		}
		// A view lends what it borrows, and itself only where the clause says so.
		if s.Self || !c.view(r.place.Root) || crosses(r.place) || givenUp(r) {
			return true
		}
	}
	return false
}

// Under reports whether a place lies in the part of its local that a path of fields leads to.
func Under(place Place, path []int32) bool {
	for i, field := range path {
		if i >= len(place.Proj) || place.Proj[i].Kind != ProjField || place.Proj[i].Field != field {
			return false
		}
	}
	return true
}

// carriesOut is lentOut for a function value that borrows: its carrier, which is made before
// the function returns, holds what it borrows.
func (c *staleCheck) carriesOut(result int32) {
	for _, block := range c.f.Blocks {
		for _, s := range block.Stmts {
			if s.Kind != StmtAssign || s.Rv != RvClosure || s.Dest.Global || len(s.Dest.Proj) > 0 || int(s.Func) < 0 || int(s.Func) >= len(c.p.Funcs) || !c.p.Funcs[s.Func].Carrier {
				continue
			}
			if passed := s.Passed(); len(passed) == 0 || !passed[0].Value.Reads() || passed[0].Value.Place.Global || passed[0].Value.Place.Root != result {
				continue
			}
			c.lentOut(s.Dest.Root, result, 0)
		}
	}
}

// wholeDep returns the dependent local a place is the whole of, or -1.
func (c *staleCheck) wholeDep(place Place) int32 {
	if place.Global || len(place.Proj) > 0 {
		return -1
	}
	return c.number[place.Root]
}

func (c *staleCheck) isSlice(place Place) bool {
	return c.p.Types.Under(PlaceType(c.p, c.f, place)) == types.KindSlice
}

// stmtStep follows one statement.
func (c *staleCheck) stmtStep(s Stmt) {
	T := c.p.Types
	switch s.Kind {
	case StmtPrint:
		for _, arg := range s.Args {
			c.operand(arg)
		}
		return
	case StmtDelete:
		c.use(s.Base)
		c.operand(s.A)
		c.moved(s.A)
		c.entries(s.Base, -1)
		return
	case StmtClear:
		c.use(s.Base)
		c.entries(s.Base, -1)
		return
	case StmtSwap:
		c.use(s.Dest)
		c.use(s.Base)
		for _, place := range []Place{s.Dest, s.Base} {
			// The bits that a window or a borrow holds are given to another by an
			// assignment, which this pass follows. An exchange stores what two places
			// own.
			if c.lentBits(place) && !c.viewed(place) {
				c.say("swap window", "what a local refers to is exchanged with what another place holds")
			}
		}
		if pair, found := c.overlap(s.Dest, []Proj{}, s.Base); found {
			// Two elements of one slice, or the same part of two, are one place or
			// apart. The checker allows the first only: this pass asks what is safe.
			// In what a call lent, whichever part of the place it is, the steps from
			// there on say it.
			steps, same := pair[0].place.Proj, samePlaces(pair[0].place, pair[1].place)
			if pair[0].any || pair[1].any {
				steps, same = pair[0].tail, same && sameSteps(pair[0].tail, pair[1].tail)
			}
			indexed := false
			for _, step := range steps {
				indexed = indexed || step.Kind == ProjIndex
			}
			if !same || !indexed {
				c.say("swap", "the two places that are exchanged share storage")
			}
		}
		c.change(s.Dest, []Proj{}, -1)
		c.change(s.Base, []Proj{}, -1)
		if c.viewed(s.Dest) && c.viewed(s.Base) {
			// Each has what the other borrowed.
			first, through, ok := c.resolve(Lent(s.Dest), []Proj{})
			second, by, fine := c.resolve(Lent(s.Base), []Proj{})
			c.give(s.Dest, second, by, fine)
			c.give(s.Base, first, through, ok)
		}
		return
	case StmtDrop:
		if !c.holder(s.Base) {
			// Of what a call returned, the error alone is freed, and never what a borrow
			// leads to.
			c.use(s.Base)
		}
		c.change(s.Base, []Proj{}, -1)
		return
	case StmtEnd:
		for _, local := range s.Locals {
			if d := c.number[local]; d >= 0 {
				c.rebound(local)
			}
		}
		for _, local := range s.Locals {
			if d := c.number[local]; d >= 0 {
				c.st[d] = reaches{reach: []reach{}, from: []int32{}}
				c.unmade(d, true)
				if beside := c.beside[d]; beside >= 0 {
					c.st[beside] = reaches{reach: []reach{}, from: []int32{}}
					c.unmade(beside, true)
				}
			}
		}
		for _, local := range s.Locals {
			if c.number[local] < 0 || c.holder(LocalPlace(local)) {
				c.left(LocalPlace(local))
			}
		}
		return
	case StmtBorrow:
		c.use(s.Base)
		if c.wholeDep(s.Dest) < 0 {
			c.unbound()
			return
		}
		made, through, ok := c.resolve(s.Base, []Proj{})
		if s.HoldsPart() {
			made = c.cutOut(made, s, through)
		}
		if c.f.HoldsLead(s) {
			made = []reach{} // it says what the call means, and nothing is read or written through it
		}
		made = c.ofViews(s.Base, made)
		at := s.Base
		if at.Leads() && !T.IsBorrow(PlaceType(c.p, c.f, at.Holding())) {
			// What a view borrows, for the carrier of a function value that has a copy of
			// the view: the views there are those of the copy.
			at = at.Holding()
		}
		more := c.viewsAt(s.Dest.Root, at)
		c.bind(s.Dest.Root, c.taken(s.Dest.Root, s.Part, s.Base, made, through), through, ok, s.Flag)
		c.seated(s)
		c.withViews(s.Dest.Root, more)
		return
	case StmtHeld:
		if c.wholeDep(s.Dest) < 0 {
			c.unbound()
			return
		}
		// The borrow leads to a part of the place that the call was lent, whichever part.
		// A view that was lent holds the value, or a copy of it: what was lent of it may
		// lie in the local that holds the view.
		made, through, ok := c.resolve(s.Base, []Proj{})
		if LentByBits(c.p, PlaceType(c.p, c.f, s.Base)) {
			// The call was lent the bits of a slice or a map, or returns those: a slice that it returns has
			// left the window or the view where the borrow of it leads.
			made = c.taken(s.Dest.Root, s.Part, s.Base, made, through)
		}
		turn := c.turnOf()
		c.fromBefore(s, made, turn)
		if !c.lentSlice(s.Dest.Root) {
			// No slice, so it is no window of one either, and lies among the elements of a
			// slice that was lent.
			for i := range made {
				made[i] = c.element(made[i])
			}
		}
		if s.Mut && int(s.Dest.Root) < len(c.defers) && len(c.defers[s.Dest.Root]) > 0 {
			// A call that the body of a loop puts off writes there when it runs.
			for i := range made {
				made[i].writes = true
			}
		}
		writes := c.lendsViews(s.Dest.Root) && T.LentToWrite(c.f.Locals[s.Dest.Root].Type)
		if s.Behind {
			made = behindViews(made)
		}
		way := c.wayOf(s.Base, turn)
		c.saidTo(made, turn, way)
		more, by, fine := []reach{}, int32(-1), true
		if c.viewed(s.Base) {
			// The variable that holds a view was lent: the result may refer to what the
			// view borrows as well.
			more, by, fine = c.resolve(Lent(s.Base), []Proj{})
			said, loops := c.saidBy[[2]int{c.block, c.stmt}]
			loops = loops && said.Slot >= 0
			switch {
			case loops && !T.IsBorrow(c.f.Locals[s.Dest.Root].Type):
				// The body of a loop says of a view that it gives something to borrow all that this is, one by one: the
				// variable, and by itself what the views there borrow, which may have changed since the loop began.
				more, by, fine = []reach{}, -1, true
			case writes || loops:
				// A view only reads what it borrows; and where a body says that it leads a borrow into the variable, it
				// says of what the view there borrows by itself as well.
				more = behindViews(more)
			}
			c.saidTo(more, turn, way)
		}
		if s.Flag && c.view(s.Dest.Root) && (c.f.Locals[s.Dest.Root].Ref || c.beside[c.number[s.Dest.Root]] >= 0) {
			// The body of a loop gave it to a view that the function was handed itself, or has a borrow or a window of.
			given := c.oneResult(s.Dest.Root, anyPart(made))
			given = append(given, c.seatsOf(s)...)
			c.give(s.Dest, given, through, ok)
			if len(more) > 0 || !fine {
				c.give(s.Dest, c.oneResult(s.Dest.Root, anyPart(more)), by, fine)
			}
			return
		}
		if s.Flag {
			// The call borrows from this argument as well.
			c.also(s.Dest.Root, c.oneResult(s.Dest.Root, c.forPart(s.Dest.Root, anyPart(made), s.Part)), through, ok)
		} else {
			c.bind(s.Dest.Root, c.oneResult(s.Dest.Root, c.forPart(s.Dest.Root, anyPart(made), s.Part)), through, ok, false)
		}
		c.seated(s)
		if len(more) > 0 || !fine {
			c.also(s.Dest.Root, c.oneResult(s.Dest.Root, c.forPart(s.Dest.Root, anyPart(more), s.Part)), by, fine)
		}
		if !c.lendsViews(s.Dest.Root) {
			return
		}
		if s.Behind {
			// The view that the borrow leads to borrows the place itself, and what the views in the place do.
			beside := c.beside[c.wholeDep(s.Dest)]
			c.alsoAt(beside, c.oneResult(s.Dest.Root, anyPart(made)), through, ok)
			c.alsoAt(beside, c.oneResult(s.Dest.Root, anyPart(more)), by, fine)
			return
		}
		if !ViewsLent(c.p, c.f, c.block, s) {
			c.besideAll(s.Dest.Root)
			return
		}
		// The views in what the call lends are some of those in what it was lent. Where it was
		// lent several things, each of them that has views adds what those borrow, and one
		// that has none adds nothing.
		beside := c.beside[c.wholeDep(s.Dest)]
		has := HasViews(c.p, c.f, s.Base)
		views, from, known := []reach{}, int32(-1), true
		if has {
			views, from, known = c.resolve(Lent(s.Base), []Proj{})
			views = c.oneResult(s.Dest.Root, anyPart(views))
		}
		switch {
		case !s.Flag:
			c.bindAt(beside, views, from, known, false)
			c.st[beside].many = from >= 0 && c.st[from].many
		case has:
			c.alsoAt(beside, views, from, known)
		}
		return
	}
	// An assignment.
	c.operand(s.A)
	c.operand(s.B)
	for _, arg := range s.Args {
		c.operand(arg)
	}
	if s.UsesBase() {
		c.use(s.Base)
	}
	d := c.wholeDep(s.Dest)
	defines := c.defines(s, d)
	if !defines {
		c.assigned(s.Dest)
	}
	c.moved(s.A)
	c.moved(s.B)
	for _, arg := range s.Args {
		c.moved(arg)
	}
	if !defines {
		// The value is stored after the operands are moved: a borrow that the place
		// is reached through must still be good then. The owner of the place moved
		// into the place would hold itself.
		c.assigned(s.Dest)
	}
	entry := func(which int32) []Proj {
		return []Proj{anyIndex(), {Kind: ProjField, Field: which}}
	}
	switch s.Rv {
	case RvReplace, RvPop:
		if c.viewed(s.Base) {
			// The value that is taken out borrows what it borrowed there.
			made, through, ok := c.resolve(Lent(s.Base), []Proj{})
			many := through >= 0 && c.st[through].many
			c.change(s.Base, []Proj{}, -1)
			if s.Rv == RvReplace {
				if c.wholeDep(s.Base) >= 0 && (!c.f.Locals[s.Base.Root].Ref || c.p.LedView(c.f, s.Base.Root)) {
					c.bind(s.Base.Root, []reach{}, -1, true, false) // it holds nothing any more of what it held
				}
				c.store(s.Base, []Operand{s.A})
			}
			if !defines {
				c.change(s.Dest, []Proj{}, -1)
				c.give(s.Dest, made, through, ok)
				return
			}
			c.bind(s.Dest.Root, made, through, ok, false)
			c.st[d].many = many
			return
		}
		if c.lentBits(s.Base) {
			// The value that is taken out would have two owners, and the local a value
			// that nothing frees.
			c.say("replace window", "what a local refers to is taken out of it, as if the local owned it")
		}
		c.change(s.Base, []Proj{}, -1)
	case RvMapTake:
		c.entries(s.Base, -1)
	case RvMapEntry:
		// The map gets the entry when it has none, and its entries may move.
		c.entries(s.Base, d)
	case RvCopy:
		if s.A.Reads() {
			c.change(s.A.Place, []Proj{anyIndex()}, -1)
			if made, through, ok := c.behind(s.B); len(made) > 0 || !ok {
				// The elements are given the views of the other slice.
				c.give(Filled(c.f, s.A.Place), made, through, ok)
			}
		}
	case RvClosure, RvDefer:
		// The function reaches everything it is given at once when it runs.
		if s.Rv == RvClosure {
			c.making = s.Func + 1
		}
		c.alone(s.Passed(), false, s.Rv == RvDefer, func(i int) bool { return c.wholeOf(s.Func, i) }, func(i int) bool { return c.readsOf(s.Func, i) })
		c.making = 0
		if s.Rv == RvDefer && s.Func >= 0 && int(s.Func) < len(c.names.byFunc) {
			// A call that is held back lends what it is given until it runs.
			for i, arg := range s.Passed() {
				c.unnamedIn(i, arg, c.names.byFunc[s.Func])
			}
		}
		if defines {
			if s.Rv == RvClosure {
				c.bind(s.Dest.Root, []reach{}, -1, true, false)
			}
			if s.Rv == RvDefer && c.f.Loop {
				c.putOff(s)
			}
			if s.Rv == RvClosure {
				c.begins(s)
			}
			captures := c.literalCaptures(s)
			for i, arg := range s.Passed() {
				c.lend(s.Dest.Root, arg, s.Rv == RvDefer, i < len(captures) && captures[i], s.Rv == RvClosure && c.takenThen(s.Func, i), KeepsBits(c.p, c.f, s.Func, arg), s.Rv == RvClosure && c.elementsOnly(arg.Value, s.Func, i), LendsWindow(c.p, s, i))
			}
			if turn := c.turnOf(); turn != 0 {
				list := []reach{}
				for _, r := range c.st[d].reach {
					r.turn = turn
					list = append(list, r)
				}
				c.st[d].reach = list
			}
			return
		}
	case RvRunDefers:
		if c.f.Loop {
			c.outlived(s) // nothing runs here
		}
		c.pairs(s)
		for _, arg := range s.Args {
			c.keptViews(arg.Place)
		}
		c.viewsWait(s.Args)
		if c.f.Loop {
			c.undoes(s)
			break
		}
		c.runs = true
		for _, arg := range s.Args {
			c.called(arg.Place)
		}
		c.runs = false
	}
	if !defines {
		if s.Binds() {
			c.unbound()
			return
		}
		if c.callersWindow(s.Dest) {
			// A slice parameter that the caller lent for reading is given another
			// window. What refers to its elements refers to storage of the caller,
			// which is there for the whole call and which the function cannot
			// change: nothing goes stale. The window must be one of a slice the
			// caller lent for reading, this parameter or another: a window of
			// anything else could outlive what it refers to, and nothing here would
			// follow it. The checker saw to that; this pass does not take its word.
			if !c.ofCaller(s) {
				c.say("parameter", "a slice parameter that was lent for reading is given something else than a window of a slice the caller lent for reading, or, where `from` names it, of itself")
			}
			c.recut(s.Dest.Root)
			c.anotherSlice(s.Dest.Root)
			return
		}
		if c.lentParam(s.Dest) {
			// Of the parameters that hold the bits of what the caller owns, a slice alone
			// is given another value.
			c.say("parameter", "a parameter that was lent is given another value")
			return
		}
		c.change(s.Dest, []Proj{}, -1)
		operands := []Operand{s.A, s.B}
		operands = append(operands, s.Args...)
		c.store(s.Dest, operands)
		return
	}
	local := s.Dest.Root
	switch {
	case s.Rv == RvPointee || s.Rv == RvRawSlice:
		// What a raw pointer points at has no owner that this pass knows: the local
		// refers to nothing that can go stale here.
		c.bind(local, []reach{}, -1, true, false)
		c.st[d].blind = true
	case s.Binds():
		which := int32(entryValue)
		if s.Rv == RvMapKey {
			which = entryKey
		}
		made, through, ok := c.resolve(s.Base, entry(which))
		c.bind(local, made, through, ok, false)
	case s.Rv == RvUse:
		if s.A.Kind != OperandCopy && !(s.A.Reads() && T.HoldsBorrow(s.A.Type)) {
			c.bind(local, []reach{}, -1, true, false)
			return
		}
		from := s.A.Place
		if T.HoldsBorrow(s.A.Type) && !c.refersToViews(local) {
			from = Lent(from) // the copy of a borrow leads where the borrow does
		}
		made, through, ok := c.resolve(from, []Proj{})
		more := c.viewsAt(local, from)
		if through >= 0 && ok && !s.Flag && len(s.A.Place.Proj) == 0 {
			c.sameBits(local, s.A.Place, through)
			c.withViews(local, more)
			if c.slot(local) {
				c.strays(local)
			}
			return
		}
		made = c.taken(local, 0, s.A.Place, made, through)
		c.itself(local, made)
		c.bind(local, made, through, ok, s.Flag)
		c.withViews(local, more)
		if c.view(local) && through >= 0 {
			// Every field of a view borrows what it does, all at once.
			c.st[d].many = c.st[d].many || c.st[through].many
		}
	case s.Rv == RvWindow && s.Flag && c.view(local) && !c.refersToViews(local):
		// The slice is cut where it is, and goes on to hold the views that are left.
		c.change(s.Dest, []Proj{}, -1)
	case s.Rv == RvWindow:
		made, through, ok := c.resolve(s.Base, []Proj{})
		made = c.cutOut(made, s, through)
		made = c.taken(local, 0, s.Base, made, through)
		more := c.viewsAt(local, s.Base)
		c.bind(local, made, through, ok, false)
		c.withViews(local, more)
		if at := Gathers(c.p, c.f, s.Base); at >= 0 {
			// The window leads into the array that has the values of a `...` parameter.
			c.add(&c.st[d], reach{place: LocalPlace(at)})
			c.st[d].parts = true
		}
	case s.Rv == RvMapLookup || s.Rv == RvMapKey || s.Rv == RvMapValue:
		which := int32(entryValue)
		if s.Rv == RvMapKey {
			which = entryKey
		}
		made, through, ok := c.resolve(s.Base, entry(which))
		c.bind(local, made, through, ok, false)
	default:
		// A value that is made to be looked at refers to what it is made of.
		operands := []Operand{s.A, s.B}
		operands = append(operands, s.Args...)
		grows := s.Rv == RvGrow || s.Rv == RvAppend
		if grows && c.view(local) {
			// The slice goes on to hold the views that it has, and gets more.
			c.change(s.Dest, []Proj{}, -1)
			c.store(s.Dest, operands[1:])
			return
		}
		for _, o := range operands {
			if made, _, _ := c.behind(o); len(made) > 0 {
				c.itself(local, made)
			}
		}
		c.bind(local, []reach{}, -1, true, false)
		if s.Rv == RvBuild {
			c.putApart(s)
			c.partsOut(s)
		}
		// An interface value that is lent a place holds its address, of whatever type
		// the place is: for writing always, and for reading when it owns no box, which
		// is what the emitter makes of a statement with Flag.
		byAddress := ((s.Rv == RvInterface || s.Rv == RvAs) && s.Mut) || (s.Rv == RvInterface && s.Flag)
		lent := LendsCalled(c.p, c.f, s)
		if s.Rv == RvBuild && len(s.Args) == 1 && s.Args[0].Kind == OperandCopy && T.Under(s.Args[0].Type) == types.KindFunc {
			if from := c.wholeDep(s.Args[0].Place); from >= 0 && !c.f.Locals[s.Args[0].Place.Root].Ref && !c.st[from].lost {
				// An optional with a function value in it: it reaches what the function
				// captured, and whoever calls the function writes what that writes.
				c.sameBits(local, s.Args[0].Place, from)
				return
			}
		}
		for i, o := range operands {
			if o.Reads() && T.HoldsBorrow(o.Type) {
				made, through, ok := c.resolve(Lent(o.Place), []Proj{})
				if s.Rv == RvBuild && s.Alt == AltPresent && i > 1 {
					made = c.forPart(local, made, int32(i)-1) // A and B come first
				}
				c.also(local, made, through, ok)
				continue
			}
			if o.Kind == OperandCopy && ((byAddress && i == 0) || !T.IsCopy(o.Type) || T.NeedsDrop(o.Type) && Gathers(c.p, c.f, s.Dest) >= 0) {
				made, through, ok := c.resolve(o.Place, []Proj{})
				if s.Rv == RvAs {
					made = c.taken(local, 0, o.Place, made, through)
				}
				for k := 0; k < len(made) && len(lent) > 0; k++ {
					made[k].writes = true // the function may change what it holds
				}
				c.also(local, made, through, ok)
			}
		}
		c.besideAll(local)
	}
}

// sameBits gives a dependent local what the one with the number from refers to, holds
// included: it has the bits of the value that a place, the whole of that one, holds. A write
// through the one is a write through the other. Two places are not compared by that: they lie
// as they did.
func (c *staleCheck) sameBits(local int32, place Place, from int32) {
	made := []reach{}
	for _, r := range c.st[from].reach {
		r.made = byAny(r, false, from)
		made = append(made, r)
	}
	made = c.taken(local, 0, place, made, from)
	c.itself(local, made)
	next := reaches{reach: made, from: withOne(c.st[from].from, from), lost: c.st[from].lost, many: c.st[from].many, parts: c.st[from].parts, none: c.st[from].none, blind: c.st[from].blind}
	c.rebound(local)
	d := c.number[local]
	if !c.parts.moves {
		c.st[d] = next
		c.unmade(d, false)
		return
	}
	// Where a loop gives a borrow of a slice one place after the other, by way of a temporary, how
	// many it was given tells the ways apart that it may have gone.
	count := c.countOf(d)
	if !next.lost {
		c.leaveApart(d, made)
	}
	c.st[d] = next
	c.unmade(d, count.first)
	if !next.many {
		c.liesHere(d)
	}
	c.countOn(d, count)
}

// termStep follows the terminator of a block, and calls edge with the state on each
// way out.
func (c *staleCheck) termStep(t Term, edge func(to int32)) {
	c.operand(t.A)
	c.operand(t.X)
	c.operand(t.Y)
	for _, arg := range t.Args {
		c.operand(arg.Value)
	}
	switch t.Kind {
	case TermReturn:
		for i, r := range c.f.Results {
			if c.holder(LocalPlace(r)) {
				c.use(LocalPlace(r))
				c.lentOut(r, -1, i)
			}
			if c.f.Locals[r].Carried {
				c.carriesOut(r)
			}
		}
		for _, slot := range c.goingOnFrom(c.block) {
			c.use(LocalPlace(slot))
		}
		c.leftWith()
		c.handsApart()
	case TermGoto:
		edge(t.Then)
	case TermBranch, TermIs:
		edge(t.Then)
		edge(t.Else)
	case TermSwitch:
		for _, to := range t.Targets {
			edge(to)
		}
	case TermCall, TermCallMethod, TermCallValue:
		c.aloneIn(t)
		c.unnamed(t)
		c.good = c.leading()
		captures := 0
		if t.Kind == TermCall && t.Func >= 0 && int(t.Func) < len(c.p.Funcs) {
			captures = int(c.p.Funcs[t.Func].Captures)
		}
		if !c.panicked(t, captures, edge) {
			c.callWrites(t, captures)
			if t.Unwind != 0 {
				edge(t.Unwind)
			}
		} else {
			c.callWrites(t, captures)
		}
		c.good = []ledSlot{}
		for _, d := range t.Dests {
			c.result(d)
		}
		edge(t.Then)
	case TermAssert:
		if t.Unwind != 0 {
			edge(t.Unwind)
		}
		edge(t.Then)
	case TermPanic:
		c.moved(t.A)
		if t.Unwind != 0 {
			edge(t.Unwind)
		}
	case TermCompare:
		if t.Unwind != 0 {
			edge(t.Unwind)
		}
		for _, d := range t.Dests {
			c.result(d)
		}
		edge(t.Then)
	case TermFind:
		edge(t.Else)
		if len(t.Dests) == 1 && t.A.Reads() {
			if c.wholeDep(t.Dests[0]) < 0 {
				c.unbound()
			} else {
				made, through, ok := c.resolve(t.A.Place, []Proj{anyIndex(), {Kind: ProjField, Field: entryValue}})
				c.bind(t.Dests[0].Root, made, through, ok, false)
			}
		}
		edge(t.Then)
	}
}

// callWrites follows what a call may change: what it was lent for writing, and what the functions write that it may call.
func (c *staleCheck) callWrites(t Term, captures int) {
	if t.Kind == TermCallValue && t.A.Reads() && Mutates(c.p, c.f, t.A) {
		// The function may write what it captured.
		c.called(t.A.Place)
	}
	for i, arg := range t.Args {
		c.moved(arg.Value)
		if arg.Pass == PassLend && arg.Value.Reads() && Mutates(c.p, c.f, arg.Value) && !c.readsArg(t, i) {
			// A function that is lent may be called, unless the parameter it
			// goes to only reads it.
			c.called(arg.Value.Place)
		}
		if arg.Pass != PassInout || !arg.Value.Reads() {
			continue
		}
		// The function may write what it was lent: the elements of a slice,
		// and anything else as a whole. A variable that a function literal
		// captured is the variable itself, and a mark says whether the literal
		// gives it another value.
		if i >= captures && c.isSlice(arg.Value.Place) && !c.wholeArg(t, i) || i < captures && c.elementsOnly(arg.Value, t.Func, i) {
			c.change(arg.Value.Place, []Proj{anyIndex()}, -1)
		} else if i >= captures && c.p.Types.CalledUnder(arg.Value.Type) && !c.wholeArg(t, i) {
			// A function value that is lent to be called and never replaced
			// (the function that is called is held to that where its own
			// parameters are checked, in lends): a call of it writes what
			// the value writes, and nothing more.
			if Mutates(c.p, c.f, arg.Value) {
				c.called(arg.Value.Place)
			}
		} else if i < captures && c.p.Types.CalledUnder(arg.Value.Type) && c.wholeDep(arg.Value.Place) >= 0 && !c.wholeOf(t.Func, i) {
			// The same for one that a literal captured which is called where it stands: it
			// calls the value, or hands it on to be called, and puts no other one in its
			// place.
			if Mutates(c.p, c.f, arg.Value) {
				c.called(arg.Value.Place)
			}
		} else {
			c.change(arg.Value.Place, []Proj{}, -1)
		}
	}
}

// deferredBefore reports whether a `defer` statement that gives one local its calls may
// run before one that gives another local its calls, on some way through the function:
// a call of the first may then still be waiting when a call of the second runs. A
// local whose statement is not found may be anything.
//
// The answer for two locals is the same wherever it is asked, and is found once.
func (c *staleCheck) deferredBefore(first int32, second int32) bool {
	c.work++
	key := int64(first)<<32 | int64(second)
	if known, ok := c.before[key]; ok {
		return known
	}
	found := c.deferOrder(first, second)
	c.before[key] = found
	return found
}

// deferOrder is deferredBefore, found from the function.
func (c *staleCheck) deferOrder(first int32, second int32) bool {
	if int(first) >= len(c.defers) || int(second) >= len(c.defers) || first < 0 || second < 0 {
		return true
	}
	from, to := c.defers[first], c.defers[second]
	if len(from) == 0 || len(to) == 0 {
		return true
	}
	for _, a := range from {
		for _, b := range to {
			c.work++
			if c.leadsTo(a, b) {
				return true
			}
		}
	}
	return false
}

// pairs checks that what one deferred call writes, another was not lent, where the calls of a function run. They
// run the last one first, each to its end: a call that writes is harmless to one that was deferred after it on
// every way through the function, which has run by then. A call that was given the borrow another call reaches its
// place by, as that borrow stood then, or something that was made from it, writes through that borrow, as a
// statement of the function does. Two calls that reach their places by one borrow are the calls of a cursor that
// moved on between them, or stood still: there the places decide, whenever each call took the borrow. And two
// places whose facts cannot both hold are never met on one way: what one call took after one turn of a loop, and
// another after three. Of two calls in one loop, the places the borrow was given since say which was held back
// first (heldBefore), and where they do not, nothing is said.
//
// In the body of a loop over a function the calls of one turn are compared where the body returns. What the
// function around the loop says of two such calls is compared there only where the first of them still waits when
// a later turn puts the other off.
func (c *staleCheck) pairs(s Stmt) {
	for i, x := range s.Args {
		for j, y := range s.Args {
			if i == j || (!c.report && c.work > c.limit) || c.wholeDep(x.Place) < 0 || c.wholeDep(y.Place) < 0 || !c.deferredBefore(y.Place.Root, x.Place.Root) {
				// While the function settles, one that is past its limit is given
				// up when the block ends. When the pass reports, nothing is given
				// up any more, and no pair is left out.
				continue
			}
			writer, reader := c.st[c.wholeDep(x.Place)], c.st[c.wholeDep(y.Place)]
			told := c.saidOfBody(x.Place.Root, false) && c.saidOfBody(y.Place.Root, true)
			oneTurn := !c.waitsOn(y.Place.Root)
			for _, w := range writer.reach {
				for _, r := range reader.reach {
					c.work++
					if oneTurn && c.compared(w, r) {
						continue // the body has
					}
					if w.writes && (!w.deep || told && w.any) && !r.keep && !c.spared(w, r, c.wholeDep(x.Place)) && !(r.by != 0 && w.by == r.by && c.leaves(w, r)) && !heldBefore(w, r) && struck(w, r) && (onOneWay(w, writer, r, reader) || told && !oneOfSeveral(w, writer) && !oneOfSeveral(r, reader)) && !c.waitsAlone(w, r, x.Place.Root, y.Place.Root) {
						c.say("deferred", "a deferred call writes what another deferred call was lent")
					}
				}
			}
		}
	}
}

// onePlaceOf reports whether reaches are all of one place.
func onePlaceOf(list []reach) bool {
	for _, r := range list {
		if !samePlaces(r.place, list[0].place) || sidesApart(&r, &list[0]) {
			return false
		}
	}
	return true
}

// onOneWay reports whether two reaches are surely met on one way through the function,
// each of them one of what a local refers to.
//
// A state may stand for several ways. Two borrows that were given a pair of places on each
// of them, the one `&a` and the other `&b` here, and the other way round there, refer to
// either of the two in the state, and never to the same one. A call that is held back on
// some ways only is not there on the others, on which a borrow may refer to its place. So
// the places alone do not tell that the two are met, unless one of the two is there on
// every way, as the only place or beside others: it is met with each place of the other
// on some way. Where every place that either may refer to was reached through one borrow,
// which stood still for all of them, the two refer to what that borrow did on every way.
func onOneWay(a reach, ofA reaches, b reach, ofB reaches) bool {
	if (!ofA.none && !oneOfSeveral(a, ofA)) || (!ofB.none && !oneOfSeveral(b, ofB)) {
		return true
	}
	return !ofA.none && !ofB.none && tied(a, ofA, b, ofB)
}

// oneOfSeveral reports whether a reach of a local is one of several places that the local
// may refer to, of which it refers to one at a time. A value that refers to several places
// at once, which many and parts say, does so through several borrows or variables, or
// reaches several parts of one place: there eitherOf tells the places of which only one
// holds at a time.
func oneOfSeveral(r reach, all reaches) bool {
	if !all.many && !all.parts {
		return !onePlaceOf(all.reach)
	}
	for _, o := range all.reach {
		if !samePlaces(o.place, r.place) && eitherOf(o, r) {
			return true
		}
	}
	return false
}

// eitherOf reports whether two reaches of one value were reached through a borrow that stood at
// one place for the one and at another for the other, or may have. Through a borrow that
// stood still a value refers to several parts of one place at once.
func eitherOf(a reach, b reach) bool {
	for _, x := range a.made {
		for _, y := range b.made {
			if x.d != y.d || x.aside || y.aside {
				continue
			}
			if x.back != y.back || bare(x) {
				return true
			}
			one, deep := start(a.place, x.stem)
			other, far := start(b.place, y.stem)
			if deep || far || !samePlaces(one, other) {
				return true
			}
		}
	}
	return false
}

// tied reports whether two reaches, each of them one of a list, were reached through one
// borrow that stood at one place, on every way that the lists stand for. One reach alone
// does not tell that: one local may have been given its place through the borrow on one
// way, and the other on another.
func tied(a reach, ofA reaches, b reach, ofB reaches) bool {
	for _, x := range a.made {
		for _, y := range b.made {
			if x.d == y.d && x.back == y.back && !bare(x) && always(a, ofA, x) && always(b, ofB, x) {
				return true
			}
		}
	}
	return false
}

// always reports whether every place that a local may refer to in place of a reach, the
// reach among them, was reached through a borrow where it stood as s says.
func always(r reach, all reaches, s stand) bool {
	for _, o := range all.reach {
		if (all.many || all.parts) && !eitherOf(o, r) {
			continue // what the value refers to beside the place
		}
		found := false
		for _, m := range o.made {
			found = found || (m.d == s.d && m.back == s.back)
		}
		if !found {
			return false
		}
	}
	return true
}

// byWayOf reports whether a list says of a borrow that the place was reached through it as
// it stands, or at a time that is not known: what is written there is written through it.
func byWayOf(made []stand, d int32) bool {
	for _, b := range made {
		if b.d == d && (b.back == 0 || bare(b)) {
			return true
		}
	}
	return false
}

// heldBefore reports whether what is known of two deferred calls that reach their places by
// one borrow says that the first was held back before the second: the borrow was given
// more places since. The second has run by then, when the first runs. The first was given
// the borrow where its `defer` statement stands; of the second it is enough that its place
// was reached through the borrow, which was before it was held back. Of a first call that
// took a function value, which was made at some time before, the lists do not say when it
// was held back.
func heldBefore(first reach, second reach) bool {
	if first.by == 0 || first.led != 0 {
		return false
	}
	a, b := backOf(first.made, first.by-1), backOf(second.made, first.by-1)
	return a >= 0 && b >= 0 && a > b
}

// waitsAlone reports whether the call that reaches a place, held back by one local, is
// never held back before the call that writes, held back by another, on a way on which the
// two are met. The call that writes was given a borrow where its `defer` statement stands,
// and the list of the other says that it reached its place through that borrow while the
// borrow stood still. So the borrow was given no other place between the two statements. If
// every way from the statement of the second to the one of the first gives it one, the
// second was held back later: it has run by the time the first runs.
//
// A loop that defers a call for the node its cursor stands at, then one for a child, and
// then moves the cursor on under a condition, is such a program.
func (c *staleCheck) waitsAlone(w reach, r reach, writer int32, reader int32) bool {
	if w.by == 0 || w.led != 0 || int(w.by) > len(c.deps) {
		return false
	}
	a, b := backOf(w.made, w.by-1), backOf(r.made, w.by-1)
	if a < 0 || a != b || a > maxStands {
		return false
	}
	if int(writer) >= len(c.defers) || int(reader) >= len(c.defers) || writer < 0 || reader < 0 || len(c.defers[writer]) == 0 || len(c.defers[reader]) == 0 {
		return false
	}
	for _, from := range c.defers[reader] {
		for _, to := range c.defers[writer] {
			if c.leadsStill(from, to, c.deps[w.by-1]) {
				return false
			}
		}
	}
	return true
}

// leadsStill reports whether control may go from one statement to another on a way that
// gives a local no other place.
func (c *staleCheck) leadsStill(from [2]int, to [2]int, local int32) bool {
	// Whether the statements of a block from one on lead to the statement, and whether
	// they lead to the end of the block.
	walk := func(b int, first int) (bool, bool) {
		for j := first; j < len(c.f.Blocks[b].Stmts); j++ {
			c.work++
			if b == to[0] && j == to[1] {
				return true, false
			}
			if s := c.f.Blocks[b].Stmts[j]; (s.Kind == StmtBorrow || s.Kind == StmtAssign) && !s.Dest.Global && len(s.Dest.Proj) == 0 && s.Dest.Root == local {
				return false, false
			}
		}
		return false, true
	}
	found, on := walk(from[0], from[1]+1)
	if found || !on {
		return found
	}
	seen := make([]bool, len(c.f.Blocks))
	work := ways(c.f.Blocks[from[0]].Term)
	for next := 0; next < len(work); next++ {
		b := work[next]
		if int(b) < 0 || int(b) >= len(seen) || seen[b] {
			continue
		}
		seen[b] = true
		found, on = walk(int(b), 0)
		if found {
			return true
		}
		if on {
			work = append(work, ways(c.f.Blocks[b].Term)...)
		}
	}
	return false
}

// backOf returns how many places a borrow was given since the place of a list was reached
// through it the last time, or -1 where the list does not say.
func backOf(made []stand, d int32) int32 {
	back := int32(-1)
	for _, b := range made {
		if b.d == d && b.back != unknownBack && (back < 0 || b.back < back) {
			back = b.back
		}
	}
	return back
}

// deferAt returns, by local, where the `defer` statements are that give the local its
// calls, each as a block and a statement.
func (c *staleCheck) deferAt() [][][2]int {
	out := [][][2]int{}
	for range c.f.Locals {
		out = append(out, [][2]int{})
	}
	for b, block := range c.f.Blocks {
		for j, s := range block.Stmts {
			if s.Kind == StmtAssign && s.Rv == RvDefer && !s.Dest.Global && len(s.Dest.Proj) == 0 && s.Dest.Root >= 0 && int(s.Dest.Root) < len(out) {
				out[s.Dest.Root] = append(out[s.Dest.Root], [2]int{b, j})
			}
		}
	}
	return out
}

// leadsTo reports whether control may go from one statement to another: later in the
// same block, or in a block that a way out of the first one reaches. What a block
// reaches is found once. While a function settles, one that is past its work limit is
// given up when the block ends, and is told that the one may lead to the other.
func (c *staleCheck) leadsTo(from [2]int, to [2]int) bool {
	if from[0] == to[0] && to[1] > from[1] {
		return true
	}
	if from[0] < 0 || from[0] >= len(c.f.Blocks) || to[0] < 0 || to[0] >= len(c.f.Blocks) {
		return true
	}
	for len(c.leads) < len(c.f.Blocks) {
		c.leads = append(c.leads, []bool{})
	}
	if len(c.leads[from[0]]) == 0 {
		if !c.report && c.work > c.limit {
			return true
		}
		c.work += len(c.f.Blocks)
		seen := make([]bool, len(c.f.Blocks))
		work := ways(c.f.Blocks[from[0]].Term)
		for next := 0; next < len(work); next++ {
			b := work[next]
			if int(b) < 0 || int(b) >= len(seen) || seen[b] {
				continue
			}
			seen[b] = true
			work = append(work, ways(c.f.Blocks[b].Term)...)
		}
		c.leads[from[0]] = seen
	}
	return c.leads[from[0]][to[0]]
}

// ways returns the blocks a terminator may go to, the way of a panic among them.
func ways(t Term) []int32 {
	out := []int32{}
	switch t.Kind {
	case TermReturn, TermUnreachable, TermResume, TermNone, TermPanic, TermTrap:
	case TermGoto, TermCall, TermCallMethod, TermCallValue, TermAssert, TermCompare:
		out = append(out, t.Then)
	case TermBranch, TermIs, TermFind:
		out = append(out, t.Then, t.Else)
	case TermSwitch:
		out = append(out, t.Targets...)
	default:
		// A terminator this pass does not know may go anywhere it names.
		out = append(out, t.Then, t.Else)
		out = append(out, t.Targets...)
	}
	if t.Unwind != 0 {
		out = append(out, t.Unwind)
	}
	return out
}

// widen gives a state of a block an entry for every local that the block sees and that the
// state the walk is in says something of.
func (c *staleCheck) widen(to int32, state *blockState) {
	deps := []int32{}
	have := []reaches{}
	more := false
	i := 0
	for _, d := range c.sees[to] {
		switch {
		case i < len(state.deps) && state.deps[i] == d:
			have = append(have, state.have[i])
			i++
		case !empty(c.st[d]):
			have = append(have, reaches{reach: []reach{}, from: []int32{}})
			more = true
		default:
			continue
		}
		deps = append(deps, d)
	}
	if more {
		state.deps, state.have = deps, have
	}
}

// join adds the state the walk is in to a state a block starts in, and reports whether
// that changed anything.
func (c *staleCheck) join(to int32, state *blockState) bool {
	c.widen(to, state)
	changed := false
	if len(state.equal) > 0 {
		// What holds on every way.
		kept, now := []int32{}, c.equalAt(to)
		for _, t := range state.equal {
			if among(now, t) {
				kept = append(kept, t)
			}
		}
		changed = len(kept) != len(state.equal)
		state.equal = kept
	}
	for i, d := range state.deps {
		have := &state.have[i]
		from := c.st[d]
		if from.lost && !have.lost {
			have.lost = true
			changed = true
		}
		if from.many && !have.many {
			have.many = true
			changed = true
		}
		if from.parts && !have.parts {
			have.parts = true
			changed = true
		}
		if from.blind && !have.blind {
			have.blind = true
			changed = true
		}
		if !have.none && (from.none || (len(from.reach) == 0) != (len(have.reach) == 0)) {
			have.none = true
			changed = true
		}
		if from.stale != 0 && (have.stale == 0 || from.stale < have.stale) {
			have.stale = from.stale
			changed = true
		}
		if !allAmong(have.from, from.from) {
			have.from, _ = withAll(have.from, from.from)
			changed = true
		}
		for _, v := range from.spoiled {
			if !among(have.spoiled, v) {
				have.spoiled = withOne(have.spoiled, v)
				changed = true
			}
		}
		for k := range from.reach {
			r := &from.reach[k]
			c.work++
			held := false
			for i := 0; i < len(have.reach) && !held; i++ {
				c.work++
				held = same(&have.reach[i], r)
			}
			if held {
				// The state has this reach as it is: most of them, on most rounds.
				continue
			}
			before := have.lost
			if c.add(have, *r) && !(before && have.lost) {
				changed = true
			}
		}
	}
	return changed
}

// alike reports whether a state of a block says of every dependent local that the block
// sees what the state the walk is in says, no more and no less. Where the two only differ
// in where a local went stale, they are alike.
func (c *staleCheck) alike(to int32, state blockState) bool {
	return c.alikeBut(to, state, true)
}

// alikeBut is alike, with a word on whether the facts of the places count: two states
// that are alike but for the facts refer to the same places by the same borrows, on
// ways that differ in how the borrows got there.
func (c *staleCheck) alikeBut(to int32, state blockState, facts bool) bool {
	if !sameNumbers(state.equal, c.equalAt(to)) {
		return false
	}
	at := 0
	for _, d := range c.sees[to] {
		a, b := reaches{reach: []reach{}, from: []int32{}}, c.st[d]
		if at < len(state.deps) && state.deps[at] == d {
			a = state.have[at]
			at++
		}
		if a.lost != b.lost || a.many != b.many || a.parts != b.parts || a.none != b.none || a.blind != b.blind || (a.stale != 0) != (b.stale != 0) || len(a.reach) != len(b.reach) {
			return false
		}
		c.work += len(a.reach) * len(b.reach)
		if len(a.from) != len(b.from) || len(a.spoiled) != len(b.spoiled) {
			return false
		}
		for i := range a.spoiled {
			if a.spoiled[i] != b.spoiled[i] {
				return false
			}
		}
		for i := range a.from {
			if a.from[i] != b.from[i] {
				return false
			}
		}
		for i := range b.reach {
			r, found := &b.reach[i], false
			for j := 0; j < len(a.reach) && !found; j++ {
				o := &a.reach[j]
				found = (samePlaces(o.place, r.place) && o.deep == r.deep && o.hold == r.hold && o.writes == r.writes && o.within == r.within && o.keep == r.keep && o.then == r.then && o.slot == r.slot && o.behind == r.behind && o.all == r.all && o.beyond == r.beyond && o.sum == r.sum && o.by == r.by && o.led == r.led && o.view == r.view && o.turn == r.turn && o.way == r.way && o.back == r.back && o.part == r.part && sameKin(o, r) && sameSides(o.sides, r.sides) && (!facts || sameFacts(o.facts, r.facts)) && sameMade(o.made, r.made) && sameSteps(o.tail, r.tail))
			}
			if !found {
				return false
			}
		}
	}
	return true
}

// arrive takes the state the walk is in to a block, over the way in that key names,
// and reports whether the block learned anything. A way in that was seen before adds
// to the state it is kept in. A new one is kept in a state that is alike, where there
// is one, and in a state of its own otherwise. When that would be one state too many,
// a state that is alike but for the facts takes the way, and the first state is asked
// last; where there is none, the states of the block but the first become one, and
// there is room again. The first state is not made one with the others, unless the
// function keeps one state only: in a loop it is the way in from before the loop, so
// what holds only before the loop went round is mixed with what holds after only
// where the two are alike. What follows a block with many ways in starts from few
// states, and has its own ways kept apart.
func (c *staleCheck) arrive(to int32, key int32) bool {
	for i, seen := range c.origin[to] {
		if seen == key {
			return c.into(to, c.goes[to][i])
		}
	}
	for i, state := range c.in[to] {
		if c.alike(to, state) {
			c.origin[to] = append(c.origin[to], key)
			c.goes[to] = append(c.goes[to], int32(i))
			return false
		}
	}
	if len(c.in[to]) < c.ways {
		c.origin[to] = append(c.origin[to], key)
		c.goes[to] = append(c.goes[to], int32(len(c.in[to])))
		state := c.packed(to)
		c.in[to] = append(c.in[to], state)
		c.dirty[to] = append(c.dirty[to], true)
		c.held += placesHeld(state.have)
		return true
	}
	// No room for a state of its own. A state that has the same places by the same
	// borrows, on ways that differ in how the borrows got there, takes the way in, and
	// keeps the facts that hold of both. The first state is asked last: it takes the
	// way only where no other does, which is better than making the others one.
	taker := -1
	for i := 1; i < len(c.in[to]) && taker < 0; i++ {
		if c.alikeBut(to, c.in[to][i], false) {
			taker = i
		}
	}
	if taker < 0 && c.alikeBut(to, c.in[to][0], false) {
		taker = 0
	}
	if taker >= 0 {
		c.origin[to] = append(c.origin[to], key)
		c.goes[to] = append(c.goes[to], int32(taker))
		return c.into(to, int32(taker))
	}
	if len(c.in[to]) < 3 {
		// A function that keeps one state, or two: the last one takes every way in.
		last := int32(len(c.in[to]) - 1)
		c.origin[to] = append(c.origin[to], key)
		c.goes[to] = append(c.goes[to], last)
		return c.into(to, last)
	}
	// One state too many. The states but the first become one, the second, and the
	// ways in that they were kept in are kept in that one. The new way in has a state
	// of its own again, and so have those that come after, until the states are too
	// many once more.
	rest := c.in[to][1]
	now, equal := c.st, c.equal
	c.st = c.blank()
	c.held -= placesHeld(rest.have)
	for i := 2; i < len(c.in[to]); i++ {
		c.held -= placesHeld(c.in[to][i].have)
		c.unpack(c.in[to][i])
		c.join(to, &rest)
	}
	c.st, c.equal = now, equal
	state := c.packed(to)
	c.held += placesHeld(rest.have) + placesHeld(state.have)
	for i, kept := range c.goes[to] {
		if kept > 1 {
			c.goes[to][i] = 1
		}
	}
	c.in[to] = []blockState{c.in[to][0], rest, state}
	c.dirty[to] = []bool{c.dirty[to][0], true, true}
	c.origin[to] = append(c.origin[to], key)
	c.goes[to] = append(c.goes[to], 2)
	return true
}

// into adds the state the walk is in to one state of a block, and reports whether that
// changed it. A state that changed is followed again.
func (c *staleCheck) into(to int32, state int32) bool {
	before := placesHeld(c.in[to][state].have)
	changed := c.join(to, &c.in[to][state])
	// A state that was given up on may take a place and say that nothing changed.
	c.held += placesHeld(c.in[to][state].have) - before
	if !changed {
		return false
	}
	c.dirty[to][state] = true
	return true
}

// placesHeld returns how much a state keeps, over all its locals: the places, and the
// locals that each was made through, which a row of borrows that are made one from
// the other has more of than of places. Such a local is one number where a place is
// many, and heldFrom of them count as one place.
func placesHeld(state []reaches) int {
	n, lists := 0, 0
	for _, b := range state {
		n += len(b.reach)
		lists += len(b.from)
	}
	return n + lists/heldFrom
}

// settle follows the function until nothing more is learned. It reports whether it got
// there, and whether it said why not: a function that takes too much work is given up
// without a word.
func (c *staleCheck) settle() (bool, bool) {
	c.st = c.blank()
	c.lentAtEntry()
	c.slotsAtEntry()
	c.laterAtEntry()
	c.in[0] = append(c.in[0], c.packed(0))
	c.dirty[0] = append(c.dirty[0], true)
	rounds, limit := 0, maxRounds+roundsEach*len(c.deps)
	for changed := true; changed; {
		if rounds == limit {
			// Every round only adds to what the blocks start with, so the rounds end.
			// The limit is far more than any function was seen to need; if one gets
			// there, the pass says so and does not go on.
			c.problems = append(c.problems, c.f.Name+": what the borrows refer to did not settle in "+strconv.Itoa(limit)+" rounds")
			return false, true
		}
		rounds++
		changed = false
		for _, at := range c.order {
			b := int(at)
			// A block that leads to itself may add to its own states, or make them one.
			for i := 0; i < len(c.in[b]); i++ {
				if !c.dirty[b][i] {
					// What the block passes on from this state, it passed on already.
					continue
				}
				c.dirty[b][i] = false
				key := int32(b)*maxWays + int32(i)
				c.walk(b, c.in[b][i], func(to int32) {
					if c.arrive(to, key) {
						changed = true
					}
				})
				if c.work > c.limit || c.held > maxHeld+heldEach*len(c.f.Blocks)*len(c.deps) {
					return false, false
				}
			}
		}
	}
	return true, true
}

// walk follows one block from one of the states it starts in.
func (c *staleCheck) walk(b int, state blockState, edge func(to int32)) {
	c.unpack(state)
	c.block = b
	for j, s := range c.f.Blocks[b].Stmts {
		c.stmt = j
		c.stmtStep(s)
		if s.Kind == StmtAssign && !s.Dest.Global && len(s.Dest.Proj) == 0 && c.p.LedView(c.f, s.Dest.Root) {
			c.strays(s.Dest.Root)
		}
		c.follows(s)
	}
	c.stmt = len(c.f.Blocks[b].Stmts)
	c.termStep(c.f.Blocks[b].Term, edge)
}

// run follows the function until nothing more is learned, and then reports. Of a
// function that takes too much work to settle it reports nothing. The report goes
// through every block once more and is not given up: the limits are not looked at
// there, and no answer is cut short by them.
func (c *staleCheck) run() {
	if len(c.f.Blocks) == 0 {
		return
	}
	if settled, _ := c.settle(); !settled {
		return
	}
	c.report = true
	for b := range c.f.Blocks {
		for _, state := range c.in[b] {
			c.walk(b, state, func(to int32) {})
		}
	}
}
