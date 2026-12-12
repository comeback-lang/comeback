package own

import (
	"github.com/comeback-lang/comeback/internal/mir"
)

// What drop elaboration reads. It frees by the same facts the checker accepted the
// program by: which places hold a value at each point of a function.

// The states of a path, as the bits of what it may be. A path that holds a value on
// one way to a point and none on another has both Holds and Empty there.
const (
	Holds = holds // it holds a value
	Empty = empty // it holds none: it was never given one, or it was moved from
	Ended = ended // its storage ended with the scope that declared it
)

// Analyze follows the values of one function and returns what is known of them.
func Analyze(p mir.Program, f mir.Func) Facts {
	return analyze(p, f)
}

// Count returns how many paths the function has. The first are its locals, in their
// order: the path of a local has its index.
func (facts Facts) Count() int {
	return len(facts.paths.list)
}

// Place returns the place a path stands for.
func (facts Facts) Place(at int32) mir.Place {
	return facts.paths.place(at)
}

// Kids returns the parts of a path that have a path of their own, because some
// statement moves them on their own.
func (facts Facts) Kids(at int32) []int32 {
	return facts.paths.list[at].kids
}

// Find returns the longest path a place lies in, and whether the place is that path
// itself. A package variable lies in none: the answer is -1.
func (facts Facts) Find(place mir.Place) (int32, bool) {
	if place.Global {
		return -1, false
	}
	return facts.paths.find(place)
}

// Tracked reports whether a place is in a local that owns what it holds: the states
// of such a place are followed. What a borrow reaches and a package variable are not.
func (facts Facts) Tracked(place mir.Place) bool {
	return !place.Global && facts.tracked[place.Root]
}

// Reached reports whether control can come to a block.
func (facts Facts) Reached(block int32) bool {
	return facts.reached[block]
}

// Trace is the states of every path through one block. Before has them before each
// statement and, last, before the terminator. Mid has them between what a statement or
// the terminator reads and what it stores: a place that an operand moved from is empty
// there, and the destination is as it was. Then has them where a terminator that
// yields something continues.
type Trace struct {
	Before [][]uint8
	Mid    [][]uint8
	Then   []uint8
}

// Trace follows one block that control can come to.
func (facts Facts) Trace(block int32) Trace {
	fl := &flow{facts: facts, st: facts.in[block].clone(), block: block, next: facts.first[block], found: []problem{}, record: true, before: [][]uint8{}, mid: [][]uint8{}, then: []uint8{}}
	fl.walk(func(to int32, st state) {})
	return Trace{Before: fl.before, Mid: fl.mid, Then: fl.then}
}
