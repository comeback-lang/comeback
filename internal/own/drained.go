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
func (c *checker) drainedBy(move site) int32 {
	if move.stmt < 0 {
		return -1
	}
	if to := assigned(c.f.Blocks[move.block].Stmts[move.stmt]); to >= 0 && c.f.Locals[to].Drain {
		return to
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
func (c *checker) leftInPlace(d *diag.Diagnostic, drained int32, at source.Span, name string) {
	file := c.p.File
	what := "to keep `" + name + "`, borrow each " + strings.TrimPrefix(c.eachOf(drained), "an ") + " where it is"
	given := c.givenToTurns(drained)
	fits := file.Slice(at) == name
	for i, local := range given {
		l := c.f.Locals[i]
		fits = fits && (!local || l.Kind != mir.LocalVar || l.Span.Start < at.Start && file.LineOf(l.Span.Start) == file.LineOf(at.Start))
	}
	for _, b := range c.f.Blocks {
		for _, s := range b.Stmts {
			read := []mir.Operand{s.A, s.B}
			read = append(read, s.Args...)
			for _, o := range read {
				// The value may only go from the loop to its variable.
				fits = fits && !(o.Kind == mir.OperandMove && !o.Place.Global && given[o.Place.Root] && c.f.Locals[o.Place.Root].Kind == mir.LocalVar)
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
	d.Help = append(d.Help, what+": `range &"+name+"`; the loop then declares its variables with `:=` and gives none of them away")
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
