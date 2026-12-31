package own

import (
	"strconv"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/source"
)

// This file holds what the messages say of a loop over a function whose body gives a variable away. The
// loop takes the variable over while it runs: it moves into a slot in front of the loop, each turn takes
// it out and puts it back, and the function around the loop takes it back when the loop is left (see
// lower/turn.go). None of these statements is written in the program.

// loopFor returns the call or the function value for which a local is the slot of a place that the body of
// a loop over a function gives away: where the loop is, and whether the local is such a slot.
func (c *checker) loopFor(slot int32) (source.Span, bool) {
	l := c.f.Locals[slot]
	if !l.Slot || l.Ref || l.Holder != mir.NotHolder {
		return source.Span{}, false
	}
	given := func(fn int32, args []mir.Arg) bool {
		if fn < 0 || int(fn) >= len(c.p.Funcs) || !c.p.Funcs[fn].Loop {
			return false
		}
		for _, arg := range args {
			if arg.Value.Reads() && !arg.Value.Place.Global && arg.Value.Place.Root == slot {
				return true
			}
		}
		return false
	}
	for _, b := range c.f.Blocks {
		for _, s := range b.Stmts {
			if s.Kind == mir.StmtAssign && s.Rv == mir.RvClosure && given(s.Func, s.Passed()) {
				return s.Span, true
			}
		}
		if b.Term.Kind == mir.TermCall && given(b.Term.Func, b.Term.Args) {
			return b.Term.Span, true
		}
	}
	return source.Span{}, false
}

// lentToLoop returns the slot that a statement moves a place into for the body of a loop over a
// function, or -1.
func (c *checker) lentToLoop(s mir.Stmt) int32 {
	if s.Kind != mir.StmtAssign || s.Rv != mir.RvBuild || s.Dest.Global || len(s.Dest.Proj) > 0 {
		return -1
	}
	if _, is := c.loopFor(s.Dest.Root); !is {
		return -1
	}
	return s.Dest.Root
}

// backFromLoop returns the slot out of which a statement takes a variable back when a loop over a function
// was left, or -1. What comes back is what the variable held.
func (c *checker) backFromLoop(s mir.Stmt) int32 {
	if s.Kind != mir.StmtAssign || s.Rv != mir.RvUse || !s.A.Reads() || s.A.Place.Global || len(s.A.Place.Proj) != 1 || s.A.Place.Proj[0].Kind != mir.ProjPayload {
		return -1
	}
	if _, is := c.loopFor(s.A.Place.Root); !is {
		return -1
	}
	return s.A.Place.Root
}

// endsTurn reports whether a statement of the body of a loop over a function puts a variable back for
// the next turn.
func (c *checker) endsTurn(s mir.Stmt) bool {
	return c.f.Loop && s.Kind == mir.StmtAssign && s.Rv == mir.RvBuild && !s.Flag && !s.Dest.Global && c.f.Locals[s.Dest.Root].Slot && c.f.Locals[s.Dest.Root].Ref
}

// nextTurn makes of the message on a variable that is not there where a turn ends one on the turn
// that gives it away. label says where that is, and gone is the name of what is given away.
func (c *checker) nextTurn(d *diag.Diagnostic, label diag.Label, at source.Span, gone string, cloned bool) {
	name := "`" + gone + "`"
	d.Message = name + " is given away in a turn of the loop, and the next turn would find nothing"
	d.Primary = label
	goes := "the loop goes on here, with a turn that needs " + name
	if c.p.File.Slice(at) == "}" {
		goes = "the turn ends here, and the loop goes on"
	}
	d.Related = []diag.Label{{Span: at, Text: goes}}
	d.Notes = append(d.Notes, "the body of a loop over a function is called for every turn. It may give away a variable of the function around the loop where it leaves the loop, with a `return` or a `break`")
	d.Help = []string{"leave the loop once " + name + " is given away, or give " + name + " a new value before the turn ends"}
	if cloned {
		d.Help = append(d.Help, "or give away a copy: `clone("+gone+")`")
	}
}

// takenByLoop adds to a message on a borrow that the loop at a slot takes the variable over while it runs.
// l is the loan, and used says that the function that makes the turns has the borrow itself.
func (c *checker) takenByLoop(d *diag.Diagnostic, slot int32, what string, used bool) {
	c.said["loop "+strconv.Itoa(int(slot))] = true
	if !used {
		d.Notes = append(d.Notes, "the body of a loop over a function that gives "+what+" away takes it over while the loop runs, so what borrows from "+what+" is used for the last time before the loop")
		return
	}
	d.Message = what + " is given away in the body of a loop over what borrows from it"
	d.Notes = append(d.Notes, "the body of a loop over a function runs while that function does, which goes on using what it borrowed")
	help := []string{"leave the loop first, with `break`, and give " + what + " away after the loop"}
	help = append(help, d.Help...)
	d.Help = help
}
