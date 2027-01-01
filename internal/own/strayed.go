package own

import (
	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/types"
	"strings"
)

// This file holds what the messages say of a borrow that the body of a loop over a function gives another
// place, and that goes on past the turn: to the next one, or to what follows the loop.

// goesOn says why a borrow is in use where a turn ends, though the program does not name it there.
const goesOn = " is still in use here: the next turn, or what follows the loop, goes on with it"

// strayed reports that such a borrow is given a place that ends with the turn.
func (c *checker) strayed(ls loans, x clash) {
	l := ls.list[x.loan]
	name := "`" + c.madeFor(x.user) + "`"
	whose, what := c.source(l)
	d := diag.Diagnostic{
		Code:    diag.BorrowOutlives,
		Message: what + " does not live as long as the borrow of it",
		Primary: diag.Label{Span: x.acc.span, Text: name + " borrows " + what + " here"},
		Related: []diag.Label{},
	}
	if l.span.End > l.span.Start && (around(l.span, x.acc.span) || around(x.acc.span, l.span)) {
		d.Primary.Span = l.span
	} else if l.span.End > l.span.Start && !l.entry {
		d.Related = append(d.Related, diag.Label{Span: l.span, Text: what + " is borrowed here"})
	}
	turns := name + " is declared outside of the loop, and goes on from one turn to the next and to what follows the loop. The function that is ranged over calls the body once for each turn, and what the body has of its own ends when that call returns"
	here := "or declare " + name + " in the body of the loop, where it is not used past the turn"
	if at := l.place.Root; (whose == fromView || whose == fromParam) && !c.f.Captured(at) {
		c.itemKept(&d, name, what, at, types.Invalid)
		d.Primary.Text = name + " borrows " + what + " here"
		d.Help = append(d.Help, here)
		c.diags = append(c.diags, d)
		return
	}
	d.Notes = []string{"a borrow refers to a value where it is, so the value has to be there for as long as the borrow is used", turns}
	d.Help = []string{"declare " + what + " where " + name + " is declared, so that it lives as long", keepOwned, here}
	if c.p.LedView(c.f, x.user) {
		d.Help[1] = "or let the view own what it is given: a field that is marked `sink` takes the value over, and the view is then moved and not copied"
	}
	local := c.f.Locals[l.place.Root]
	ends, freed := c.endOf(l.place.Root)
	if freed {
		d.Related = append(d.Related, diag.Label{Span: ends, Text: what + " is freed here, where its scope ends"})
	}
	switch taken, is := c.fromSlot(l.place.Root); {
	case is:
		// A variable of the function around the loop, which the body gives away.
		d.Message = "the body of the loop gives " + what + " away, and " + name + " borrows it past the turn"
		d.Related = []diag.Label{{Span: taken, Text: what + " is given away here"}}
		d.Notes = []string{"the body of a loop over a function that gives " + what + " away takes it over while the loop runs: " + what + " has another place in each turn, and a borrow of it ends with the turn"}
		d.Help = []string{"leave the loop first, with `break`, and give " + what + " away after the loop", here}
	case local.Kind == mir.LocalParam:
		// What the loop itself declares, one for each turn.
		d.Help = []string{"declare a variable for the value where " + name + " is declared, give it " + what + " in the body, and borrow that", keepOwned, here}
	case local.Name == "":
		// An interface value that borrows, and lends what a method of it returns.
		d.Help[0] = "make it where " + name + " is declared, so that it lives as long"
	}
	if elem := c.gathered(mir.LocalPlace(l.place.Root)); elem != types.Invalid {
		// The slice for the values of a `...` parameter.
		d.Message = "the slice that the call makes for its `...` parameter does not live as long as the borrow of it"
		d.Primary.Text = name + " borrows from that slice here"
		d.Related = []diag.Label{{Span: ends, Text: "the slice is gone here, where the statement ends"}}
		d.Notes = []string{gatheredNote, turns}
		d.Help = []string{c.gatheredOwn("where "+name+" is declared a slice", elem), d.Help[2]}
	} else if as, copied := c.shownBy(l.place.Root); as >= 0 && copied != "" && c.text(l.span) == copied {
		// A number, a string or another value of a copy type.
		d.Message = "the copy of `" + copied + "` that is made for a call does not live as long as the borrow of it"
		d.Primary.Text = name + " borrows the copy of `" + copied + "` here"
		d.Related = []diag.Label{{Span: ends, Text: "the copy is gone here, where its statement ends"}}
		d.Notes = []string{copiedNote, turns}
		d.Help = []string{"give the interface value a name where " + name + " is declared, so that it lives as long: `var shown " + c.p.Types.String(c.f.Locals[as].Type) + " = " + copied + "`, and use `shown`", d.Help[2]}
	}
	d.Notes = append(d.Notes, c.windowNote(l)...)
	c.diags = append(c.diags, d)
}

// handsOver reports whether what breaks a loan is a statement that puts a borrow into a slot: where a loop
// over a function begins, or, with back, where a turn of it ends. It returns the variable of the borrow.
func (c *checker) handsOver(ls loans, x clash) (local int32, back bool, ok bool) {
	s, is := ls.stmtAt(int(x.block), int(x.stmt))
	if !is || s.Kind != mir.StmtBorrow || s.Dest.Global || len(s.Dest.Proj) > 0 || s.Base.Global {
		return 0, false, false
	}
	if next, is := ls.stmtAt(int(x.block), int(x.stmt)+1); is && ls.fills(next) && next.A.Reads() && next.A.Place.Root == s.Dest.Root {
		return s.Base.Root, true, true
	}
	for _, later := range c.f.Blocks[x.block].Stmts[x.stmt:] {
		if later.Kind != mir.StmtAssign || later.Rv != mir.RvClosure {
			continue
		}
		passed := later.Passed()
		for _, lead := range c.p.Funcs[later.Func].Leads {
			if o := passed[lead.Slot].Value; o.Reads() && !o.Place.Global && o.Place.Root == s.Dest.Root {
				return s.Base.Root, false, true
			}
		}
	}
	return 0, false, false
}

// goOn reports that a borrow which the body of a loop over a function gives another place goes through the
// loop, or past a turn of it, beside one that was made from it, where one of the two is for writing.
func (c *checker) goOn(x clash, l loan, variable int32, what string, maker string, holder string, back bool) {
	if back {
		c.ends[c.f.Locals[variable].Span.Start] = true
	} else {
		c.begins[len(c.diags)] = c.f.Locals[variable].Span.Start
	}
	other := "`" + holder + "`"
	d := diag.Diagnostic{
		Code:    diag.ChangedWhileBorrowed,
		Message: what + " is handed to the body of the loop while " + other + " borrows from it",
		Primary: diag.Label{Span: x.acc.span, Text: "the body of the loop gives " + what + " another place here"},
		Related: []diag.Label{{Span: l.span, Text: "`" + maker + "` borrows from " + what + " here"}},
		Notes: []string{
			"the function that is ranged over calls the body of the loop, which is handed " + what + " as it is where the loop begins, and hands it back at the end of each turn",
			"what is written through one borrow is not reached through another one meanwhile: of " + what + " and " + other + ", only one can go on",
		},
		Help: []string{"declare " + what + " in the body of the loop, where it is not used past the turn"},
	}
	if back {
		d.Message = what + " and " + other + " both go on past the turn, and " + other + " borrows from " + what
		d.Primary = diag.Label{Span: l.span, Text: "`" + maker + "` borrows from " + what + " here"}
		d.Related = []diag.Label{{Span: x.acc.span, Text: "both go on from here, to the next turn and to what follows the loop"}}
	} else if x.use.End > x.use.Start && !c.loopAt(x.use) {
		d.Related = append(d.Related, diag.Label{Span: x.use, Text: other + " is used here, after that"})
	}
	if l.kind == loanExcl {
		d.Code = diag.UsedWhileLent
		d.Message += " for writing"
	}
	if back {
		d.Help = append(d.Help, "or declare "+other+" there")
	} else {
		d.Help = append(d.Help, "or use "+other+" for the last time before the loop")
	}
	c.diags = append(c.diags, d)
}

// ledCrosswise reports whether a loan says of a borrow that the body of a loop over a function may have given it what
// another borrow of the function referred to when the loop began, where the body gives that one another place too. It
// is asked in that function and in the body, and returns where the body stands. A variable that is borrowed itself, a list
// for example, stays where it is, whatever it was given.
func (c *checker) ledCrosswise(ls loans, l loan) (int, bool) {
	if !l.led || l.place.Global || !c.p.Types.IsBorrow(c.f.Locals[l.place.Root].Type) && !leads(l.place) {
		return 0, false
	}
	if c.f.Loop && ls.slot(l.holder) && ls.slot(l.place.Root) {
		return c.f.Span.Start, true
	}
	for _, block := range c.f.Blocks {
		for _, s := range block.Stmts {
			if s.Kind != mir.StmtAssign || s.Rv != mir.RvClosure || !c.p.Funcs[s.Func].Loop {
				continue
			}
			passed, both := s.Passed(), [2]bool{}
			for _, lead := range c.p.Funcs[s.Func].Leads {
				at := passed[lead.Slot].Value.Place
				both[0] = both[0] || !at.Global && at.Root == l.holder
				both[1] = both[1] || !at.Global && at.Root == l.place.Root
			}
			if both[0] && both[1] {
				return c.p.Funcs[s.Func].Span.Start, true
			}
		}
	}
	return 0, false
}

// crosswise reports that two borrows are used past a turn of a loop over a function, or behind the loop, whose body may
// give one of them what the other one referred to. It is said once for a loop.
func (c *checker) crosswise(x clash, l loan, loop int, what string, holder string) {
	other, past := "`"+holder+"`", "the loop, and its body"
	if c.f.Loop {
		past = "the turn, and the body of the loop"
		c.ends[loop] = true
	} else {
		c.begins[len(c.diags)] = loop
	}
	d := diag.Diagnostic{
		Code:    diag.ChangedWhileBorrowed,
		Message: what + " and " + other + " both go on past " + past + " may give " + other + " what " + what + " refers to",
		Primary: diag.Label{Span: l.span, Text: "the body of the loop gives " + other + " another place here"},
		Notes: []string{
			"the body of a loop over a function says of each borrow what it may refer to when a turn has ended. That two of them have changed places is not known there: they may refer to one place",
			"what is written through one borrow is not reached through another one meanwhile: of " + what + " and " + other + ", only one can go on",
		},
		Help: []string{"let the body change two numbers that say which place is meant, and borrow the places after the loop", "or declare one of the two in the body of the loop, where it is not used past the turn"},
	}
	if l.kind == loanExcl {
		d.Code = diag.UsedWhileLent
	}
	if x.use.End > x.use.Start && (x.use.End <= l.span.Start || l.span.End <= x.use.Start) {
		used := other
		if name := c.madeFor(x.user); name != "" {
			used = "`" + name + "`"
		}
		d.Related = []diag.Label{{Span: x.use, Text: used + " is used here, after that"}}
	}
	c.diags = append(c.diags, d)
}

// handedBack reports whether a place lies in what the body of a loop took over of the function around the loop.
func (c *checker) handedBack(place mir.Place) bool {
	if place.Global {
		return false
	}
	_, is := c.fromSlot(place.Root)
	return is
}

// fromSlot reports whether a local is what the body of a loop took over of the function around the loop
// (see turn.go), and where the body gives it away.
func (c *checker) fromSlot(local int32) (source.Span, bool) {
	is := false
	for i := 0; i < int(c.f.Captures) && i < len(c.f.Params); i++ {
		is = is || c.f.Locals[c.f.Params[i]].Slot && takenOut(c.f, c.f.Params[i]).Root == local
	}
	if !is {
		return source.Span{}, false
	}
	at := c.f.Locals[local].Span
	first := func(moved source.Span) {
		if moved.End > moved.Start && (at == c.f.Locals[local].Span || moved.Start < at.Start) {
			at = moved
		}
	}
	for _, block := range c.f.Blocks {
		for _, s := range block.Stmts {
			if from, found := movedBy(s, mir.LocalPlace(local)); found && !c.endsTurn(s) {
				first(from.Span)
			}
		}
		for _, arg := range block.Term.Args {
			if arg.Value.Kind == mir.OperandMove && !arg.Value.Place.Global && arg.Value.Place.Root == local {
				first(arg.Value.Span)
			}
		}
	}
	return at, true
}

// turnGoesOn reports whether a span is where a turn ends of such a body, and the function around the loop goes on: a `break`,
// a `continue` or the end of the body, and no `return`.
func (c *checker) turnGoesOn(at source.Span) bool {
	return c.turnEnds(at) && !strings.HasPrefix(c.p.File.Slice(at), "return")
}

// goesPast reports whether a borrow that such a body gives another place is in use at a span because the function around the
// loop goes on with it, and not because a `return` lends it to the caller: where a turn ends, or where a statement gives several
// borrows a place each.
func (c *checker) goesPast(at source.Span) bool {
	return c.turnGoesOn(at) || len(c.f.Leads) > 0 && !strings.HasPrefix(c.p.File.Slice(at), "return") && !returning(c.p.File, at)
}

// turnEnds reports whether a span is where the body of a loop that is handed a borrow in a slot returns.
func (c *checker) turnEnds(at source.Span) bool {
	if len(c.f.Leads) == 0 || at.End <= at.Start {
		return false
	}
	for _, block := range c.f.Blocks {
		if block.Term.Kind == mir.TermReturn && block.Term.Span == at {
			return true
		}
	}
	return false
}

// loopAt reports whether a span is where the body of a loop over a function begins, for a loop of this
// function whose body is handed borrows in slots.
func (c *checker) loopAt(at source.Span) bool {
	for _, block := range c.f.Blocks {
		for _, s := range block.Stmts {
			if s.Kind == mir.StmtAssign && s.Rv == mir.RvClosure && s.Span == at && len(c.p.Funcs[s.Func].Leads) > 0 {
				return true
			}
		}
	}
	return false
}

// endOf returns where a local of the function ends, the last place in the file where several ways have one.
func (c *checker) endOf(local int32) (source.Span, bool) {
	at, found := source.Span{}, false
	for _, block := range c.f.Blocks {
		for _, s := range block.Stmts {
			if s.Kind != mir.StmtEnd || s.Span.End <= s.Span.Start || !ends(s, local) {
				continue
			}
			if !found || s.Span.Start > at.Start {
				at, found = s.Span, true
			}
		}
	}
	return at, found
}
