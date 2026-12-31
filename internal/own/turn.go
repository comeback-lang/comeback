package own

import (
	"strconv"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/types"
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

// staysPut reports a loop over a function that takes a variable over whose address was taken. The variable
// moves into its slot in front of the loop, out of it on every turn, and back behind the loop: an address
// that was taken before does not follow. Where the address went is not known, so one that is no longer used
// counts as well.
func (c *checker) staysPut(facts Facts) {
	for b, block := range c.f.Blocks {
		for i, s := range block.Stmts {
			slot := c.lentToLoop(s)
			if slot < 0 || !facts.reached[b] || len(s.Args) != 1 || !s.Args[0].Reads() {
				continue
			}
			place := s.Args[0].Place
			at, found := c.addressIn(c.f, place, func(block int, stmt int) bool {
				return block == b && stmt < i || c.reachedFrom(block)[b]
			})
			if !found {
				at, found = c.addressIn(c.f, mir.LocalPlace(slot), func(block int, stmt int) bool { return true })
			}
			name, _, _ := c.name(place)
			// The body of a loop around this one finds the same place, and is a function of its own.
			key := c.f.Inst + " " + strconv.Itoa(s.Args[0].Span.Start) + " " + strconv.Itoa(s.Args[0].Span.End)
			if !found || name == "" || c.moved[key] {
				continue
			}
			c.moved[key] = true
			name = "`" + name + "`"
			c.said["loop "+strconv.Itoa(int(slot))] = true
			c.diags = append(c.diags, diag.Diagnostic{
				Code:    diag.MovedWhileBorrowed,
				Message: name + " is given away in the body of a loop, though its address was taken",
				Primary: diag.Label{Span: s.Args[0].Span, Text: name + " is given away here, in the body of the loop"},
				Related: []diag.Label{{Span: at, Text: "the address is taken here"}},
				Notes: []string{
					"the body of a loop over a function that gives " + name + " away takes it over while the loop runs: " + name + " has another place in each turn, and the address no longer leads to it",
					"cb does not know how long a raw pointer is used, so it counts an address that is taken anywhere before the loop, or in its body",
				},
				Help: []string{
					"leave the loop first, with `break`, and give " + name + " away after the loop",
					"or make the value with `new`: what a pointer owns keeps its place when the pointer is given away",
				},
			})
		}
	}
}

// addressIn finds where a function takes the address of a place, or of a part that lies in it: by itself, or
// in a function literal that uses the place. counts says which statements of the function are asked.
func (c *checker) addressIn(f mir.Func, place mir.Place, counts func(block int, stmt int) bool) (source.Span, bool) {
	inside := func(fn int32, args []mir.Arg) (source.Span, bool) {
		if fn < 0 || int(fn) >= len(c.p.Funcs) {
			return source.Span{}, false
		}
		made := c.p.Funcs[fn]
		for i, arg := range args {
			if i >= int(made.Captures) || i >= len(made.Params) || !arg.Value.Reads() || relate(arg.Value.Place, place) == apart {
				continue
			}
			there := mir.LocalPlace(made.Params[i])
			if made.Loop && made.Locals[there.Root].Slot {
				there = takenOut(made, there.Root)
			}
			for k := len(arg.Value.Place.Proj); k < len(place.Proj); k++ {
				there.Proj = append(there.Proj, place.Proj[k])
			}
			if at, found := c.addressIn(made, there, func(block int, stmt int) bool { return true }); found {
				return at, true
			}
		}
		return source.Span{}, false
	}
	for b, block := range f.Blocks {
		for i, s := range block.Stmts {
			if s.Kind != mir.StmtAssign || !counts(b, i) {
				continue
			}
			if s.Rv == mir.RvAddr && c.liesIn(f, s.Base, place) {
				return s.Span, true
			}
			if s.Rv == mir.RvClosure {
				if at, found := inside(s.Func, s.Passed()); found {
					return at, true
				}
			}
		}
		if block.Term.Kind == mir.TermCall && counts(b, len(block.Stmts)) {
			if at, found := inside(block.Term.Func, block.Term.Args); found {
				return at, true
			}
		}
	}
	return source.Span{}, false
}

// takenOut returns the variable that the body of a loop takes out of a slot: what the slot held is put into
// a temporary, and out of that into the variable.
func takenOut(f mir.Func, slot int32) mir.Place {
	held := int32(-1)
	for _, b := range f.Blocks {
		for _, s := range b.Stmts {
			if s.Kind == mir.StmtAssign && s.Rv == mir.RvReplace && !s.Base.Global && s.Base.Root == slot && len(s.Base.Proj) == 0 {
				held = s.Dest.Root
			}
		}
	}
	for _, b := range f.Blocks {
		for _, s := range b.Stmts {
			if held >= 0 && s.Kind == mir.StmtAssign && s.Rv == mir.RvUse && s.A.Reads() && !s.A.Place.Global && s.A.Place.Root == held {
				return s.Dest
			}
		}
	}
	return mir.LocalPlace(slot)
}

// liesIn reports whether an address leads to a part of a place that moves with it: to no value behind a
// pointer, and to no element of a slice. A borrow leads to what it was made of.
func (c *checker) liesIn(f mir.Func, base mir.Place, place mir.Place) bool {
	for range f.Locals {
		if base.Global || !f.Locals[base.Root].Ref || base.Root == place.Root {
			break
		}
		of, found := borrowedPlace(f, base.Root)
		if !found {
			break
		}
		steps := []mir.Proj{}
		steps = append(steps, of.Proj...)
		steps = append(steps, base.Proj...)
		base = mir.Place{Root: of.Root, Global: of.Global, Proj: steps}
	}
	if relate(base, place) == apart {
		return false
	}
	t := f.Locals[base.Root].Type
	for _, step := range base.Proj {
		if step.Kind == mir.ProjDeref || step.Kind == mir.ProjShared || step.Kind == mir.ProjIndex && c.p.Types.Kind(c.p.Types.Underlying(t)) != types.KindArray {
			return false
		}
		t = mir.Step(c.p.Types, t, step)
	}
	return true
}

// borrowedPlace returns the place that a borrow in a function is made of, where there is one.
func borrowedPlace(f mir.Func, ref int32) (mir.Place, bool) {
	of, found := mir.Place{}, false
	for _, b := range f.Blocks {
		for _, s := range b.Stmts {
			if s.Kind == mir.StmtBorrow && !s.Dest.Global && s.Dest.Root == ref && len(s.Dest.Proj) == 0 {
				of, found = s.Base, !found
			}
		}
	}
	return of, found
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
