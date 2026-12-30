package own

import (
	"strings"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/types"
)

// This file words what is told of a loop that took over what it ranges over, `for _, f := range files`
// with elements of a move type (mir.Local.Drain), where the program uses the operand once more.

// drainedBy returns the local in which a loop took over what a move gave it, or -1 for any other move.
// What an `or` takes out of an optional is on its way to the loop in temporaries.
func (c *checker) drainedBy(move site) int32 {
	if move.stmt < 0 {
		return -1
	}
	to := assigned(c.f.Blocks[move.block].Stmts[move.stmt])
	for hops := 0; to >= 0 && hops < 8; hops++ {
		if c.f.Locals[to].Drain {
			return to
		}
		if c.f.Locals[to].Kind != mir.LocalTemp {
			return -1
		}
		next := int32(-1)
		for _, b := range c.f.Blocks {
			for _, s := range b.Stmts {
				if s.Kind == mir.StmtAssign && s.Rv == mir.RvUse && s.A.Kind == mir.OperandMove && !s.A.Place.Global && s.A.Place.Root == to {
					next = assigned(s)
				}
			}
		}
		to = next
	}
	return -1
}

// eachOf says what a turn of such a loop takes out of a local.
func (c *checker) eachOf(drained int32) string {
	if c.p.Types.Under(c.f.Locals[drained].Type) == types.KindMap {
		return "an entry"
	}
	return "an element"
}

// leftInPlace offers the loop that lends each element in place of giving it away: the operand is still there
// after it. That is a fix where the loop declares its variables and gives none of them away.
func (c *checker) leftInPlace(d *diag.Diagnostic, drained int32, at source.Span, name string, gone mir.Place) {
	file := c.p.File
	what := "to keep `" + name + "`, borrow each " + strings.TrimPrefix(c.eachOf(drained), "an ") + " where it is"
	given := c.givenToTurns(drained)
	line := file.LineOf(at.Start)
	before := file.Slice(source.Span{Start: file.LineStart(line), End: at.Start})
	fits := file.Slice(at) == name && strings.HasSuffix(before, "range ") && !c.changedInLoop(drained, gone)
	for i, local := range given {
		l := c.f.Locals[i]
		fits = fits && (!local || l.Kind != mir.LocalVar || l.Span.Start < at.Start && file.LineOf(l.Span.Start) == file.LineOf(at.Start))
	}
	for _, b := range c.f.Blocks {
		for _, s := range b.Stmts {
			read := []mir.Operand{s.A, s.B}
			read = append(read, s.Args...)
			for _, o := range read {
				// The value may only go from the loop to its variable, and a function value that
				// owns what it uses can have no part of a value that the loop borrows.
				if !o.Reads() || o.Place.Global || !given[o.Place.Root] || c.f.Locals[o.Place.Root].Kind != mir.LocalVar {
					continue
				}
				fits = fits && o.Kind != mir.OperandMove && !(s.Kind == mir.StmtAssign && s.Rv == mir.RvClosure && s.Flag)
			}
		}
		for _, arg := range b.Term.Args {
			fits = fits && !(arg.Value.Kind == mir.OperandMove && !arg.Value.Place.Global && given[arg.Value.Place.Root])
		}
	}
	if fits {
		d.Fixes = append(d.Fixes, diag.Fix{Span: source.Span{Start: at.Start, End: at.Start}, Replacement: "&", Text: what})
		return
	}
	d.Help = append(d.Help, what+": `range &"+name+"`; the loop then declares its variables with `:=`, gives none of them away, and leaves `"+name+"` as it is")
}

// changedInLoop reports whether the loop that empties a local changes the variable from which it took
// what it ranges over: with a borrow of the elements that would be refused.
func (c *checker) changedInLoop(drained int32, gone mir.Place) bool {
	if gone.Global {
		return true
	}
	turn := -1 // the block that takes something out
	for i, b := range c.f.Blocks {
		for _, s := range b.Stmts {
			if s.Kind == mir.StmtAssign && s.Rv == mir.RvPop && s.Flag && s.Base.Root == drained {
				turn = i
			}
		}
	}
	if turn < 0 {
		return true
	}
	after := c.reachedFrom(turn)
	at := func(p mir.Place) bool { return !p.Global && p.Root == gone.Root }
	for i, b := range c.f.Blocks {
		if !after[i] || !c.reachedFrom(i)[turn] {
			continue // not in the loop
		}
		for _, s := range b.Stmts {
			if (s.Kind == mir.StmtAssign || s.Kind == mir.StmtDelete || s.Kind == mir.StmtClear || s.Kind == mir.StmtSwap) && at(s.Dest) || s.Kind == mir.StmtBorrow && s.Mut && at(s.Base) {
				return true
			}
			for _, arg := range s.Passed() {
				if arg.Pass == mir.PassInout && at(arg.Value.Place) {
					return true
				}
			}
		}
		for _, arg := range b.Term.Args {
			if arg.Value.Reads() && arg.Pass == mir.PassInout && at(arg.Value.Place) {
				return true
			}
		}
		for _, d := range b.Term.Dests {
			if at(d) {
				return true
			}
		}
	}
	return false
}

// reachedFrom returns the blocks that a way from a block leads to.
func (c *checker) reachedFrom(from int) []bool {
	seen := make([]bool, len(c.f.Blocks))
	list := []int{from}
	for i := 0; i < len(list); i++ {
		for _, to := range succs(c.f.Blocks[list[i]].Term) {
			if int(to) < len(seen) && !seen[to] {
				seen[to] = true
				list = append(list, int(to))
			}
		}
	}
	return seen
}

// givenToTurns returns the locals that a loop gives what it takes out: the temporaries on the way, and the
// variables of the loop.
func (c *checker) givenToTurns(drained int32) []bool {
	given := make([]bool, len(c.f.Locals))
	for again := true; again; {
		again = false
		for _, b := range c.f.Blocks {
			for _, s := range b.Stmts {
				to := assigned(s)
				if to < 0 || given[to] || s.Kind != mir.StmtAssign {
					continue
				}
				from := s.Rv == mir.RvPop && s.Flag && s.Base.Root == drained
				if s.Rv == mir.RvUse && s.A.Kind == mir.OperandMove && !s.A.Place.Global {
					at := s.A.Place.Root
					from = given[at] && c.f.Locals[at].Kind == mir.LocalTemp
				}
				if from {
					given[to], again = true, true
				}
			}
		}
	}
	return given
}
