package mir

import (
	"strconv"

	"github.com/comeback-lang/comeback/internal/types"
)

// This file holds each function to the rule of shared values, which is what makes it safe
// for a value to have several owners: what a shared value leads to is only read. No
// statement stores in such a place, changes it where it is, lends it to be written or moves
// anything out of it, and it is freed by the last of its owners alone. Every owner may then
// read it at any time, and a borrow of a part of it is good for as long as the owner that it
// was reached through.
//
// The rule is about the places that are named with a step to what is shared (ProjShared). A
// local that borrows such a place without the mark to write it is held by the rule on what
// a local may be written through (Writable), and a function that is lent one to read, by the
// mode of its parameter. What stands behind a cell or a raw pointer in a shared value is
// reached through an address, in an `unsafe` block, and is for the author of that to get right.

// sharing reports whether a program has shared values at all.
func sharing(T types.Table) bool { return holdsKind(T, types.KindShared) }

// holdsKind reports whether a program has a type of a kind at all.
func holdsKind(T types.Table, kind types.Kind) bool {
	for i := 0; i < T.NumTypes(); i++ {
		if T.Kind(types.Type(i)) == kind {
			return true
		}
	}
	return false
}

// shares holds a function to the rule. That nothing is moved out of a shared value is held
// where each operand is looked at.
func (v *verifier) shares() {
	at := func(block int, stmt int) {
		v.where = "b" + strconv.Itoa(block) + " statement " + strconv.Itoa(stmt)
		if stmt < 0 {
			v.where = "b" + strconv.Itoa(block) + " terminator"
		}
	}
	eachWrite(v.p, v.f, func(w Write) {
		block, stmt, place := w.Block, w.Stmt, w.Place
		if place.IsShared() {
			at(block, stmt)
			v.fail("what a shared value leads to is written, or is lent to be written")
		}
	})
	for i, block := range v.f.Blocks {
		for j, s := range block.Stmts {
			if s.Kind == StmtDrop && s.Base.IsShared() {
				at(i, j)
				v.fail("what a shared value leads to is freed apart from its owners")
			}
		}
	}
}
