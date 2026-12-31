package own

import (
	"strings"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/types"
)

// This file holds the rules on a variable that a deferred call takes over: a function literal that
// gives the variable away (ruling of 2026-12-12), or a call that is given it, as `defer f.Close()` is
// (ruling of 2026-12-29). Such a call runs once, when the function returns. Until then the function has
// the variable:
//
//   - the variable has a value where the `defer` statement stands, and is not moved between
//     there and the return, as for every variable that a deferred call uses;
//   - the deferred calls run the last one first, so none that names the variable is deferred
//     before the one that takes it over: it would run later, and find nothing. That one is not
//     deferred twice either, by a loop;
//   - a variable that a call is given holds the value that it has at the `defer` statement until the
//     call runs. Go hands the call that value there, so another one would end up in the call in silence.
//     A function literal names the variable itself, and finds in it what it holds then, as in Go;
//   - a variable that is an argument of the call is not changed either: Go copies it at the `defer`
//     statement. What it leads to may change, the elements of a slice for example, which the copy
//     shares. The receiver of a method may, since Go's method that ends a value has a pointer to it.
//
// Lowering moves the variable into a holder where the function is left, and hands the
// deferred literals that. The holder of such a variable has the mark Slot, which that of a
// result has not. What is said here is read from the function: a literal that took the holder
// for full where it is empty would end the program, and read nothing that is not there.

// A handing is a `defer` statement whose call is handed the holder of a variable: where it stands,
// where the program names the variable first in it, and whether the call takes the variable over.
// given says that the variable is what the call is given, and no function literal names it. The whole
// statement is at whole, and its first word at at.
type handing struct {
	block int32
	stmt  int
	at    source.Span
	whole source.Span
	use   source.Span
	takes bool
	given bool
}

// away says what happens to a variable in the call that takes it over.
func (h handing) away(named string) string {
	if h.given {
		return named + " goes to a deferred call here"
	}
	return "a deferred function literal gives " + named + " away here"
}

// handings returns the `defer` statements that are handed a holder.
func (c *checker) handings(holder int32) []handing {
	out := []handing{}
	for i, b := range c.f.Blocks {
		for j, s := range b.Stmts {
			if s.Kind != mir.StmtAssign || s.Rv != mir.RvDefer {
				continue
			}
			for k, arg := range s.Args {
				if whole(arg) != holder {
					continue
				}
				at := source.Span{Start: s.Span.Start, End: s.Span.Start + len("defer")}
				takes, given := c.takesAt(s, k), c.givenItself(s, k)
				out = append(out, handing{block: int32(i), stmt: j, at: at, whole: s.Span, use: arg.Span, takes: takes, given: given})
			}
		}
	}
	return out
}

// takesAt reports whether the call of a `defer` statement takes over what it is handed as value k. A
// function literal has no holder for it then. A literal that the call is lent takes nothing out of a
// holder: what it gives away goes to the call at the statement.
func (c *checker) takesAt(s mir.Stmt, k int) bool {
	f := c.p.Funcs[s.Func]
	if k >= len(f.Params) {
		return false
	}
	param := f.Params[k]
	if !f.Made {
		return f.Locals[param].Holder == mir.NotHolder
	}
	if c.givenItself(s, k) {
		return true
	}
	for _, b := range f.Blocks {
		if b.Term.Kind != mir.TermCall {
			continue
		}
		callee := c.p.Funcs[b.Term.Func]
		for i, arg := range b.Term.Args {
			if whole(arg.Value) == param {
				return callee.Locals[callee.Params[i]].Holder == mir.NotHolder
			}
		}
	}
	return false
}

// givenItself reports whether value k of a `defer` statement is the holder of a variable that its call is
// given: the function behind the statement takes the variable out by itself, and hands it on.
func (c *checker) givenItself(s mir.Stmt, k int) bool {
	f := c.p.Funcs[s.Func]
	return k < len(f.Params) && len(f.Locals[f.Params[k]].Gives) > 0
}

// late holds a function to the rules on the variables that its deferred literals take over.
func (c *checker) late(facts Facts) {
	done := map[int32]bool{}
	for _, fill := range fillsOf(c.f) {
		h := assigned(fill)
		if !c.f.Locals[h].Slot || done[h] {
			continue
		}
		done[h] = true
		all := c.handings(h)
		for _, from := range all {
			if facts.reached[from.block] && c.lateFrom(from, all, h, fill.Args[0].Place) {
				break
			}
		}
	}
}

// lateFrom follows the function from a `defer` statement that is handed a holder to every
// point where the deferred calls run, and reports the first thing on the way that breaks a
// rule.
func (c *checker) lateFrom(from handing, all []handing, holder int32, place mir.Place) bool {
	if moved, found := movedBy(c.f.Blocks[from.block].Stmts[from.stmt], place); found {
		// The place was looked at for the literal, and an argument of the same call moves it.
		c.movedBefore(from, holder, place, moved, c.f.Blocks[from.block].Stmts[from.stmt].Span, c.runsAfter(from.block, from.stmt+1), true)
		return true
	}
	changes := c.changesFor(c.f.Blocks[from.block].Stmts[from.stmt], holder, place)
	if x, does := c.changedAt(changes, from.block, from.stmt); does {
		c.changedLate(from, holder, place, x) // by a function literal that the call is given as well
		return true
	}
	seen := make([]bool, len(c.f.Blocks))
	work := []int32{from.block}
	for next := 0; next < len(work); next++ {
		i := work[next]
		b := c.f.Blocks[i]
		first := 0
		if next == 0 {
			first = from.stmt + 1
		}
		runs := false
		for j := first; j < len(b.Stmts) && !runs; j++ {
			s := b.Stmts[j]
			if s.Kind == mir.StmtAssign && s.Rv == mir.RvRunDefers {
				runs = true
				break
			}
			if s.Kind == mir.StmtEnd && ends(s, place.Root) {
				runs = true // the end of the storage has a message of its own (E0813)
				break
			}
			for _, to := range all {
				if to.block == i && to.stmt == j && to.takes {
					c.tooLate(from, to, holder)
					return true
				}
			}
			if moved, found := movedBy(s, place); found && from.takes && s.Kind == mir.StmtAssign && s.Rv == mir.RvDefer && len(moved.Place.Proj) == len(place.Proj) {
				// Nothing needs the variable behind that statement, so its call has it at once.
				use := moved.Span
				if use.End == 0 {
					use = s.Span
				}
				at := source.Span{Start: s.Span.Start, End: s.Span.Start + len("defer")}
				c.tooLate(from, handing{block: i, stmt: j, at: at, whole: s.Span, use: use, takes: true, given: true}, holder)
				return true
			} else if found && !(fills(c.f, s) && assigned(s) == holder) {
				c.movedBefore(from, holder, place, moved, s.Span, c.runsAfter(i, j+1), false)
				return true
			}
			if x, does := c.changedAt(changes, i, j); does {
				c.changedLate(from, holder, place, x)
				return true
			}
		}
		if runs {
			continue
		}
		args := []mir.Arg{{Value: b.Term.A}, {Value: b.Term.X}, {Value: b.Term.Y}}
		args = append(args, b.Term.Args...)
		for _, arg := range args {
			if o := arg.Value; o.Kind == mir.OperandMove && meets(o.Place, place) {
				c.movedBefore(from, holder, place, o, b.Term.Span, c.runsAfter(b.Term.Then, 0), false)
				return true
			}
		}
		if x, does := c.changedAt(changes, i, -1); does {
			c.changedLate(from, holder, place, x)
			return true
		}
		for _, to := range succs(b.Term) {
			if !seen[to] {
				seen[to] = true
				work = append(work, to)
			}
		}
	}
	return false
}

// changesFor returns what may not happen to a variable while a deferred call waits for it (see changed.go). The call is
// given all of the place that moves into the holder as a rule, a field where the variable waits whole for several
// calls, or what a pointer points at, as in `defer p.Close()`, where `Close` has a receiver that is no pointer.
func (c *checker) changesFor(s mir.Stmt, holder int32, place mir.Place) []change {
	f := c.p.Funcs[s.Func]
	out := []change{}
	for k, arg := range s.Args {
		if whole(arg) != holder || k >= len(f.Params) {
			continue
		}
		for _, g := range f.Locals[f.Params[k]].Gives {
			out = append(out, c.changesOf(further(place, g.Steps), place, holder, g.Argument)...)
		}
	}
	return out
}

// partName returns how a message names a part of a variable that a deferred call is given, whose place moves into a
// holder: by the name of the variable, unless the part is a field of it.
func (c *checker) partName(holder int32, place mir.Place, of mir.Place) string {
	last := len(of.Proj)
	for last > len(place.Proj) && of.Proj[last-1].Kind == mir.ProjDeref {
		last--
	}
	if last > len(place.Proj) {
		steps := []mir.Proj{}
		for i, step := range of.Proj {
			if i < last {
				steps = append(steps, step)
			}
		}
		if name, _, known := c.name(mir.Place{Root: of.Root, Proj: steps}); known {
			return name
		}
	}
	return c.f.Locals[holder].Name
}

// within reports whether a place is another one, or a part of it.
func within(p mir.Place, of mir.Place) bool {
	return meets(p, of) && len(p.Proj) >= len(of.Proj)
}

// changedLate reports a change of a variable that a deferred call is given, before the call has run.
func (c *checker) changedLate(from handing, holder int32, place mir.Place, x change) {
	name := c.partName(holder, place, x.of)
	if x.anew {
		c.givenAnother(from, name, x)
	} else {
		c.changedAfter(from, holder, name, x)
	}
}

// givenAnother reports another value for a variable that a deferred call is given.
func (c *checker) givenAnother(from handing, name string, x change) {
	named := "`" + name + "`"
	d := diag.Diagnostic{
		Code:    diag.CopyHeldApart,
		Message: named + " is given another value while a deferred call waits that was given the first one",
		Primary: diag.Label{Span: x.at, Text: "the deferred call would find what " + named + " holds from here on"},
		Related: []diag.Label{{Span: from.use, Text: from.away(named) + ", which runs when the function returns"}},
		Notes: []string{
			"a deferred call that is given a variable takes it over when it runs, so that the function can use the variable until then",
			"in Go the call has the value that " + named + " holds at the `defer` statement, and this program would behave differently there: cb reports it in place of letting the difference pass in silence",
		},
		Help: []string{"give the other value a variable of its own, with a `defer` statement of its own where it has to be ended as well"},
	}
	if x.early(from) {
		d.Related = append(d.Related, x.borrowed(named))
	}
	literal, besides := "or, where the call is meant for the last value, defer a function literal that makes it", c.besides(from, named, x)
	if call, short := c.callOf(from.whole); short {
		literal += ": `defer func() { " + call + " }()`"
	}
	d.Help = append(d.Help, literal+besides)
	c.diags = append(c.diags, d)
}

// callOf returns the text of the call that a `defer` statement makes, and whether it is short enough
// to be written into a sentence.
func (c *checker) callOf(statement source.Span) (string, bool) {
	call := strings.TrimSpace(c.p.File.Slice(source.Span{Start: statement.Start + len("defer"), End: statement.End}))
	return call, len(call) <= 40 && !strings.Contains(call, "\n")
}

// ends reports whether a statement ends the storage of a local.
func ends(s mir.Stmt, local int32) bool {
	for _, other := range s.Locals {
		if other == local {
			return true
		}
	}
	return false
}

// meets reports whether one of two places is the other, or a part of it.
func meets(a mir.Place, b mir.Place) bool {
	if a.Global || b.Global || a.Root != b.Root {
		return false
	}
	for i := 0; i < len(a.Proj) && i < len(b.Proj); i++ {
		if a.Proj[i] != b.Proj[i] {
			return false
		}
	}
	return true
}

// movedBy returns the operand by which a statement moves a place, a part of it or what it is a
// part of, if it does. The operand says where, unless it is the whole of what the statement does.
func movedBy(s mir.Stmt, place mir.Place) (mir.Operand, bool) {
	read := []mir.Operand{s.A, s.B}
	read = append(read, s.Args...)
	for _, o := range read {
		if o.Kind == mir.OperandMove && meets(o.Place, place) {
			return o, true
		}
	}
	return mir.Operand{}, false
}

// runsAfter returns where the function returns, and runs its deferred calls, on the shortest
// way from a statement. There is no such place where the function only panics.
func (c *checker) runsAfter(block int32, stmt int) source.Span {
	seen := make([]bool, len(c.f.Blocks))
	work := []int32{block}
	for next := 0; next < len(work); next++ {
		b := c.f.Blocks[work[next]]
		for j, s := range b.Stmts {
			if (next > 0 || j >= stmt) && s.Kind == mir.StmtAssign && s.Rv == mir.RvRunDefers {
				return s.Span
			}
		}
		for _, to := range succs(b.Term) {
			if to != b.Term.Unwind && !seen[to] {
				seen[to] = true
				work = append(work, to)
			}
		}
	}
	return source.Span{}
}

// movedBefore reports a place that the function moves although a deferred literal needs it when
// the function returns. The operand that moves it may move what it is a part of, or a part of
// it. by is the statement that has the operand, and same is set where the literal itself is given
// the place as an argument.
func (c *checker) movedBefore(from handing, holder int32, place mir.Place, moved mir.Operand, by source.Span, runs source.Span, same bool) {
	T := c.p.Types
	whole, at := "", moved.Span
	if at.End > 0 {
		whole = c.text(at)
	} else {
		at = by // `v := *q`, where the program names the place by itself nowhere
	}
	h := c.f.Locals[holder]
	t := T.Elem(h.Type)
	named := "`" + h.Name + "`"
	d := diag.Diagnostic{
		Code:    diag.MovedWhileBorrowed,
		Message: named + " is moved while a deferred call still needs it",
		Primary: diag.Label{Span: at, Text: named + " is moved here"},
		Related: []diag.Label{{Span: from.use, Text: "a deferred call uses " + named + " here, and it runs when the function returns"}},
		Notes:   []string{"a deferred call runs when the function returns, and what it uses has to be there until then; a value that is moved is no longer there"},
	}
	if from.takes {
		d.Related[0].Text = from.away(named) + ", and it runs when the function returns"
		d.Notes = []string{"a deferred function literal takes over a variable that it gives away, and it does so when the function returns: until then the function uses the variable, and does not give it away itself"}
	}
	if from.given {
		d.Related[0].Text = from.away(named) + ", which runs when the function returns"
		d.Notes = []string{"a deferred call that is given a variable takes it over when it runs, and that is when the function returns: until then the function uses the variable, and does not give it away itself"}
	}
	if runs.End > 0 {
		d.Related = append(d.Related, diag.Label{Span: runs, Text: "the deferred call runs here"})
	}
	if T.IsOnce(t) {
		// A call uses the function up.
		d.Message = named + " is used up while a deferred call still needs it"
		d.Primary.Text = named + " is used up here"
		d.Related[0].Text = "a deferred function literal calls " + named + " here, or gives it to be called, when the function returns"
		d.Notes = []string{"a `once func` is called at most once, since the function may have given away what it captured"}
		d.Help = []string{"use " + named + " in one of the two places: here, or in the deferred function literal"}
		if from.given {
			d.Related[0].Text = from.away(named) + ", which runs when the function returns"
			d.Help = []string{"use " + named + " in one of the two places: here, or in the deferred call"}
		}
		c.diags = append(c.diags, d)
		return
	}
	if whole == "" {
		whole, _, _ = c.name(moved.Place)
	}
	more := len(moved.Place.Proj) < len(place.Proj)
	if len(moved.Place.Proj) > len(place.Proj) {
		c.partMoved(d, from, place, moved, h.Name, whole, same)
		return
	}
	if same {
		d.Primary.Text = named + " is moved here, into the deferred call"
		if more {
			d.Primary.Text = "`" + whole + "` is moved here, and " + named + " with it, into the deferred call"
			named = "`" + whole + "`"
		}
		d.Help = append(d.Help, "the function literal is given "+named+" as an argument: use the parameter that has it, and not "+named+" itself, or leave the argument out")
		c.diags = append(c.diags, d)
		return
	}
	declare := "declare it"
	if strings.Contains(h.Name, ".") {
		declare = "declare the field"
	}
	if more {
		d.Primary.Text = "`" + whole + "` is moved here, and " + named + " with it"
		d.Help = append(d.Help, "only "+named+" goes to the deferred call: the other fields of `"+whole+"` can be given away by name")
	} else if T.Cloneable(t) {
		d.Help = append(d.Help, "give a copy away here: `clone("+h.Name+")`")
	}
	if T.Under(t) == types.KindOptional {
		d.Help = append(d.Help, "or take the value out and leave none: `take(&"+h.Name+")`; the deferred call then finds none")
	} else {
		d.Help = append(d.Help, "where only some ways through the function give "+named+" away, "+declare+" as an optional, `"+T.String(t)+"?`: `take(&"+h.Name+")` takes the value out and leaves none, here as in the deferred call")
		if from.given {
			d.Help[len(d.Help)-1] = "where only some ways through the function give " + named + " away, " + declare + " as an optional, `" + T.String(t) + "?`: `take(&" + h.Name + ")` takes the value out and leaves none, and a deferred function literal takes what is left, `if v := take(&" + h.Name + ") { ... }`"
		}
	}
	if len(d.Help) == 1 {
		d.Help[0] = strings.TrimPrefix(d.Help[0], "or ")
	}
	c.diags = append(c.diags, d)
}

// partMoved is movedBefore for a part of the place, which the deferred literal needs whole, or
// is given whole since another literal names all of it. part is the name that the program gives
// the part.
func (c *checker) partMoved(d diag.Diagnostic, from handing, place mir.Place, moved mir.Operand, name string, part string, same bool) {
	T := c.p.Types
	t := moved.Type
	d.Message = "a part of `" + name + "` is moved while a deferred call still needs all of it"
	d.Primary.Text = "`" + part + "`, a part of `" + name + "`, is moved here"
	if only := len(moved.Place.Proj) == len(place.Proj)+1; only && moved.Place.Proj[len(place.Proj)].Kind == mir.ProjDeref {
		d.Message = "what `" + name + "` points at is moved while a deferred call still needs it"
		d.Primary.Text = "what `" + name + "` points at is moved here"
	}
	if same {
		d.Primary.Text += ", into the deferred call"
	}
	if all, ok := c.wholeLate(place, from.use, name); ok {
		d.Message = "a part of `" + name + "` is moved, and all of `" + name + "` goes to a deferred function literal"
		d.Related[0].Text = "this deferred function literal names a part of `" + name + "`, and is given `" + name + "` whole"
		if from.given {
			d.Related[0].Text = "a part of `" + name + "` goes to a deferred call here, and `" + name + "` waits for it whole"
		}
		d.Related = append(d.Related, diag.Label{Span: all.use, Text: "another deferred call uses all of `" + name + "`"})
		d.Notes = append(d.Notes, goesWhole)
		d.Help = []string{all.apart("`"+name+"`", "the other")}
		c.diags = append(c.diags, d)
		return
	}
	if T.Cloneable(t) {
		d.Help = append(d.Help, "give a copy away here: `clone("+part+")`")
	}
	last := moved.Place.Proj[len(moved.Place.Proj)-1].Kind
	if T.Under(t) == types.KindOptional {
		d.Help = append(d.Help, "or take the value out and leave none: `take(&"+part+")`; the deferred call then finds none there")
	} else if last == mir.ProjDeref {
		d.Help = append(d.Help, "or give all of `"+name+"` away in one place: here, or in the deferred call")
	} else {
		d.Help = append(d.Help, "or declare the field as an optional, `"+T.String(t)+"?`: `take(&"+part+")` takes the value out and leaves none, which the deferred call then finds there")
	}
	if len(d.Help) == 1 {
		d.Help[0] = strings.TrimPrefix(d.Help[0], "or ")
	}
	c.diags = append(c.diags, d)
}

// goesWhole says when a variable goes to the deferred literals whole.
const goesWhole = "a variable that a deferred call takes over goes to every deferred call that names it. A field goes by itself where they all name fields of the variable, and none the variable"

// wholeLate returns, for a use that a deferred literal makes of a place at the `defer`
// statement, where another one names all of that place, if the literal itself names only a
// part: the place goes to both whole. name is one way to write the place, and the holder has the
// other, where a part of it is an embedded struct.
func (c *checker) wholeLate(place mir.Place, at source.Span, name string) (handing, bool) {
	for _, fill := range fillsOf(c.f) {
		h := assigned(fill)
		if !c.f.Locals[h].Slot || !meets(fill.Args[0].Place, place) || len(fill.Args[0].Place.Proj) != len(place.Proj) {
			continue
		}
		all := c.handings(h)
		names := func(use source.Span) bool {
			text := c.p.File.Slice(use)
			return text == name || text == c.f.Locals[h].Name
		}
		for _, one := range all {
			if one.use != at || names(at) {
				continue
			}
			for _, other := range all {
				if names(other.use) {
					return other, true
				}
			}
		}
	}
	return handing{}, false
}

// apart says how a deferred call that names all of a variable leaves the fields of it to the others.
func (h handing) apart(named string, literal string) string {
	if h.given {
		return "let one deferred function literal do the work of both, since the other call is given " + named + " whole"
	}
	return "name the fields of " + named + " in " + literal + " function literal as well, in place of " + named
}

// tooLate reports a deferred literal that names a variable and runs after the one that takes
// the variable over: it is deferred before that one, or it is the same one in a loop.
func (c *checker) tooLate(from handing, to handing, holder int32) {
	named := "`" + c.f.Locals[holder].Name + "`"
	d := diag.Diagnostic{Code: diag.MovedWhileBorrowed}
	if from.block == to.block && from.stmt == to.stmt {
		d.Message = named + " is given away by a function literal that a loop defers more than once"
		d.Primary = diag.Label{Span: to.use, Text: named + " is given away here, when the function returns"}
		d.Related = []diag.Label{{Span: to.at, Text: "a later turn of the loop comes here again, and defers another call"}}
		d.Notes = []string{"every turn of the loop defers a call of its own, and they all run when the function returns: the first to run takes " + named + " over, and the next one would find nothing"}
		d.Help = []string{"defer the function literal once, outside of the loop"}
		if to.given {
			d.Message = named + " goes to a call that a loop defers more than once"
			d.Primary.Text = named + " goes to the deferred call here"
			d.Help = []string{"defer the call once, outside of the loop"}
		}
		c.diags = append(c.diags, d)
		return
	}
	d.Message = named + " is given away by a deferred call, and one that runs after it still needs it"
	d.Primary = diag.Label{Span: from.use, Text: "a deferred call uses " + named + " here, and it runs after the other one"}
	d.Related = []diag.Label{{Span: to.use, Text: to.away(named) + ", and it runs first"}}
	d.Notes = []string{"the deferred calls of a function run when it returns, the last one deferred first, and a function literal that gives a variable away takes it over when it runs"}
	once, gone := "the function literal that gives "+named+" away", named+" is given away"
	if to.given {
		d.Message = named + " goes to a deferred call, and one that runs after it still needs it"
		d.Related[0].Text = to.away(named) + ", which runs first"
		d.Notes[0] = "the deferred calls of a function run when it returns, the last one deferred first, and a call that is given a variable takes it over when it runs"
		once, gone = "the call that takes "+named+" over", "that one takes "+named+" over"
	}
	name := c.f.Locals[holder].Name
	if all, ok := c.wholeLate(c.filledFrom(holder), from.use, name); ok && from.takes {
		d.Related = append(d.Related, diag.Label{Span: all.use, Text: "another deferred call uses all of " + named})
		d.Notes = append(d.Notes, goesWhole)
		d.Help = []string{all.apart(named, "that")}
		c.diags = append(c.diags, d)
		return
	}
	switch {
	case from.takes && (from.given || to.given):
		d.Help = []string{"only one deferred call can take " + named + " over: let one function literal do the work of both"}
	case from.takes:
		d.Help = []string{"only one deferred call can give " + named + " away: let one function literal do the work of both"}
	case c.leadsTo(to, from) || c.leadsTo(from, from):
		d.Notes[0] += "; in a loop, a call that a later turn defers runs before those of the turns before it"
		d.Help = []string{"defer " + once + " once, before the loop: it then runs last"}
	default:
		d.Help = []string{"write the `defer` statement of this call below the other one: it then runs before " + gone}
	}
	c.diags = append(c.diags, d)
}

// leadsTo reports whether the function can come from one `defer` statement to another.
func (c *checker) leadsTo(from handing, to handing) bool {
	if from.block == to.block && from.stmt < to.stmt {
		return true
	}
	seen := make([]bool, len(c.f.Blocks))
	work := succs(c.f.Blocks[from.block].Term)
	for next := 0; next < len(work); next++ {
		i := work[next]
		if i == to.block {
			return true
		}
		if !seen[i] {
			seen[i] = true
			work = append(work, succs(c.f.Blocks[i].Term)...)
		}
	}
	return false
}

// filledFrom returns the place that a holder is filled from.
func (c *checker) filledFrom(holder int32) mir.Place {
	for _, fill := range fillsOf(c.f) {
		if assigned(fill) == holder {
			return fill.Args[0].Place
		}
	}
	return mir.Place{}
}

// besideLate reports a variable that a deferred literal takes over while something else still
// borrows it: the variable is not in its place while the deferred calls run. name is the
// variable that holds the borrow, if one does, and deferred is set when a deferred call does.
func (c *checker) besideLate(x clash, l loan, name string, deferred bool) {
	at := assigned(c.f.Blocks[x.block].Stmts[x.stmt])
	named := "`" + c.f.Locals[at].Name + "`"
	d := diag.Diagnostic{
		Code:    diag.MovedWhileBorrowed,
		Message: named + " is given away by a deferred function literal, and something else still borrows it then",
		Primary: diag.Label{Span: l.span, Text: named + " is borrowed here, until the function has returned"},
		Notes: []string{
			"when the function returns, " + named + " goes to the deferred function literals that name it, right before the deferred calls run, so nothing else has a borrow of it by then",
		},
		Help: []string{"name " + named + " itself in a deferred function literal that does this work, and write its `defer` statement below the one of the literal that gives " + named + " away: the last one deferred runs first"},
	}
	if !l.place.Global && len(l.place.Proj) < len(c.filledFrom(at).Proj) {
		// The borrow is of what the place is a part of, and the work may need another part.
		of, _, _ := c.name(l.place)
		d.Help[0] = "name the fields of `" + of + "` that this work needs in a deferred function literal of its own, and write its `defer` statement below the one of the literal that gives " + named + " away: the last one deferred runs first"
	}
	if h, found := c.givenAt(at); found {
		c.besideGiven(d, h, x, l, name, deferred, named)
		return
	}
	if l.via == viaDefer && c.putOffByBody(l.span) {
		d.Notes = append(d.Notes, notAmongThem)
		d.Help = helpNotAmongThem(named)
	}
	for _, h := range c.handings(at) {
		if h.takes && l.via == viaDefer && l.span.Start >= h.whole.Start && l.span.End <= h.whole.End {
			// The call that the literal belongs to borrows the variable itself.
			d.Message = named + " is given away by a deferred function literal, and the same call borrows it"
			d.Primary.Text = "the deferred call borrows " + named + " here, until it has run"
			d.Related = []diag.Label{{Span: h.use, Text: "and its function literal gives " + named + " away here"}}
			d.Help = []string{"use " + named + " itself in the function literal, above the line that gives it away, in place of what borrows it"}
			c.diags = append(c.diags, d)
			return
		}
	}
	switch {
	case l.via == viaDefer:
		d.Message = named + " is given away by a deferred function literal, and another deferred call borrows it"
		d.Primary.Text = "another deferred call uses " + named + " here, until it has run"
	case name != "":
		d.Message = named + " is given away by a deferred function literal, and `" + name + "` still borrows it then"
		d.Primary.Text = "`" + name + "` borrows " + named + " here"
		if l.via == viaClosure || l.via == viaMethod {
			d.Primary.Text = "`" + name + "` uses " + named + " here"
		}
		if x.use.End > x.use.Start && x.use != l.span {
			used := "and `" + name + "` is used here, after " + named + " was given away"
			if deferred {
				used = "and a deferred call uses `" + name + "`, when the function returns"
			}
			d.Related = append(d.Related, diag.Label{Span: x.use, Text: used})
		}
	}
	for _, h := range c.handings(at) {
		if h.takes {
			d.Related = append(d.Related, diag.Label{Span: h.use, Text: "a deferred function literal gives " + named + " away here, when the function returns"})
			break
		}
	}
	c.diags = append(c.diags, d)
}

// notAmongThem says why a call that the body of a loop puts off is none of those that a variable goes to.
const notAmongThem = "a deferred call in the body of a loop over a function is not one of them: it uses the variable where the loop found it"

// helpNotAmongThem says what is written in place of such a call.
func helpNotAmongThem(named string) []string {
	return []string{
		"give this call a copy of what it needs of " + named + " as an argument, which is computed where the `defer` statement stands",
		"or do both in one deferred function literal, outside of the loop",
	}
}

// putOffByBody reports whether a span lies in a call that the body of a loop over a function puts off.
func (c *checker) putOffByBody(at source.Span) bool {
	for _, b := range c.f.Blocks {
		for _, s := range b.Stmts {
			if s.Kind == mir.StmtAssign && s.Rv == mir.RvDefer && s.Mut && covers(s.Span, at) {
				return true
			}
		}
	}
	return false
}

// givenAt returns the `defer` statement whose call is given the variable of a holder, if there is one.
func (c *checker) givenAt(holder int32) (handing, bool) {
	for _, h := range c.handings(holder) {
		if h.takes {
			return h, h.given
		}
	}
	return handing{}, false
}

// besideGiven is besideLate where the variable is what a deferred call is given. d has the place of the
// borrow and nothing else that is said here.
func (c *checker) besideGiven(d diag.Diagnostic, h handing, x clash, l loan, name string, deferred bool, named string) {
	d.Message = named + " goes to a deferred call, and something else still borrows it then"
	d.Related = []diag.Label{{Span: h.use, Text: h.away(named) + ", which takes it over when the function returns"}}
	d.Notes = []string{"when the function returns, " + named + " goes to the deferred call that is given it, right before the deferred calls run, so nothing else has a borrow of it by then"}
	literal := "name " + named + " itself in a deferred function literal that does this work, and write its `defer` statement below the one of the call that takes " + named + " over: the last one deferred runs first"
	d.Help = []string{literal}
	switch {
	case l.via == viaDefer && c.putOffByBody(l.span):
		d.Message = named + " goes to a deferred call, and another deferred call borrows it"
		d.Primary.Text = "another deferred call uses " + named + " here, until it has run"
		d.Notes = append(d.Notes, "a deferred call in the body of a loop over a function uses the variable where the loop found it")
		d.Help = helpNotAmongThem(named)
	case l.via == viaDefer && covers(h.whole, l.span):
		d.Message = named + " goes to a deferred call, and the same call borrows it"
		d.Primary.Text = "the deferred call borrows " + named + " here, until it has run"
		d.Related[0].Text = "and takes " + named + " over here"
		d.Help = []string{}
		c.besideArgument(&d, problem{span: l.span, place: l.place}, true, false, strings.Trim(named, "`"), "")
	case l.via == viaDefer:
		d.Message = named + " goes to a deferred call, and another deferred call borrows it"
		d.Primary.Text = "another deferred call uses " + named + " here, until it has run"
		for _, b := range c.f.Blocks {
			for _, s := range b.Stmts {
				if s.Kind != mir.StmtAssign || s.Rv != mir.RvDefer || !covers(s.Span, l.span) || s.Span.Start < h.whole.Start || len(s.Args) != 1 || c.p.Funcs[s.Func].Recovers {
					continue
				}
				if call, _ := c.callOf(s.Span); !strings.Contains(call, "\n") {
					at := source.Span{Start: s.Span.End - len(call), End: s.Span.End}
					d.Help = []string{}
					d.Fixes = []diag.Fix{{Span: at, Replacement: "func() { " + call + " }()", Text: "defer a function literal that makes this call: it uses " + named + " when the function returns, before the other call takes it over", Choice: true}}
				}
			}
		}
	case name != "":
		d.Message = named + " goes to a deferred call, and `" + name + "` still borrows it then"
		d.Primary.Text = "`" + name + "` borrows " + named + " here"
		if l.via == viaClosure || l.via == viaMethod {
			d.Primary.Text = "`" + name + "` uses " + named + " here"
		}
		if x.use.End > x.use.Start && x.use != l.span {
			used := "and `" + name + "` is used here, after " + named + " has gone"
			if deferred {
				used = "and a deferred call uses `" + name + "`, when the function returns"
			}
			d.Related = append(d.Related, diag.Label{Span: x.use, Text: used})
		}
	}
	c.diags = append(c.diags, d)
}
