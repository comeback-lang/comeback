package own

import (
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/types"
)

// This file finds what changes a variable that a deferred call takes over when it runs, between the `defer`
// statement and the call (see late.go). In Go the call has the value that the variable holds at the statement, so
// another value would reach the call here and not there. An argument is copied at the statement as well: the call has
// its fields as they were then, and shares what they lead to, the elements of a slice, the entries of a map and what
// a pointer points at. The receiver of a method may change in place, as it may in Go behind a pointer.

// A change is a statement that changes a variable itself, or what ends a block, with -1 for the position,
// and where the program says so. made is the first borrow or function literal in the program through which the
// change goes, if it goes through one.
type change struct {
	block int
	stmt  int
	at    source.Span
	of    mir.Place // what is changed
	anew  bool      // it is given another value, and not changed where it is
	made  source.Span
}

// A storing is a place that is written. inside is what mir.Write says of the write, and anew is set where the place is
// given another value by its name. made is the first borrow or function literal through which the write goes.
type storing struct {
	place  mir.Place
	inside bool
	anew   bool
	made   source.Span
}

// A following is what the search for changes reads of a function: what is written in it, and the statements that give a
// local something to stand for, by the local.
type following struct {
	f      mir.Func
	writes []mir.Write
	gives  map[int32][]position
}

// A position is that of a statement, or with -1 that of what ends a block.
type position struct {
	block int
	stmt  int
}

// here stands for the function that is checked where another one is named by its number.
const here int32 = -1

// follows returns what is known of a function.
func (c *checker) follows(fn int32) following {
	if in, known := c.followed[fn]; known {
		return in
	}
	in := following{f: c.f, gives: map[int32][]position{}}
	if fn != here {
		in.f = c.p.Funcs[fn]
	}
	in.writes = mir.Writes(c.p, in.f)
	for i, b := range in.f.Blocks {
		for j, s := range b.Stmts {
			if (s.Kind == mir.StmtBorrow || s.Kind == mir.StmtAssign) && !s.Dest.Global && len(s.Dest.Proj) == 0 {
				in.gives[s.Dest.Root] = append(in.gives[s.Dest.Root], position{block: i, stmt: j})
			}
		}
		for _, d := range b.Term.Dests {
			if !d.Global && len(d.Proj) == 0 {
				in.gives[d.Root] = append(in.gives[d.Root], position{block: i, stmt: -1})
			}
		}
	}
	c.followed[fn] = in
	return in
}

// first returns the one of two places in the program that stands before the other. One of length zero is none.
func first(a source.Span, b source.Span) source.Span {
	if a.End == 0 || b.End > 0 && b.Start < a.Start {
		return b
	}
	return a
}

// changedAt returns the change that a statement makes, if it is one of these.
func (c *checker) changedAt(changes []change, block int32, stmt int) (change, bool) {
	for _, x := range changes {
		if x.block == int(block) && x.stmt == stmt {
			return x, true
		}
	}
	return change{}, false
}

// changesOf returns the statements of the function that give a place another value, wherever they stand, and with
// argument also those that change it where it is. from is the place that moves into the holder for the deferred
// calls, which is this one or has it as a part: a function literal that is deferred as well reaches it through
// the holder.
func (c *checker) changesOf(place mir.Place, from mir.Place, holder int32, argument bool) []change {
	out := []change{}
	in, most := c.follows(here), c.ledAway(c.f, place)+1
	for _, i := range c.writersOf(place.Root, holder, most) {
		w := in.writes[i]
		at, found := source.Span{}, c.writtenHere(i, most)
		if w.Stmt < 0 {
			t := c.f.Blocks[w.Block].Term
			at = t.Span
			if w.Arg >= 0 && w.Arg < len(t.Args) && t.Args[w.Arg].Value.Span.End > 0 {
				at = t.Args[w.Arg].Value.Span
			}
		} else {
			s := c.f.Blocks[w.Block].Stmts[w.Stmt]
			at = s.Span
			if s.Kind == mir.StmtAssign && s.Rv == mir.RvDefer && w.Arg >= 0 {
				arg := s.Args[w.Arg]
				if arg.Span.End > 0 {
					at = arg.Span
				}
				if whole(arg) == holder {
					if c.takesAt(s, w.Arg) {
						continue // it is the call itself, or one that takes the variable over as well
					}
					found = c.standsFor(in, c.literalWrites(s.Func, w.Arg, from, 1, most), most)
				}
			}
		}
		does, anew, made := false, false, source.Span{}
		for _, x := range found {
			if x.inside {
				continue
			}
			another := x.anew && within(place, x.place)
			if another || argument && meets(x.place, place) && !c.leadsAway(c.f, x.place, len(place.Proj)) {
				does, anew, made = true, anew || another, first(made, x.made)
			}
		}
		if does {
			out = append(out, change{block: w.Block, stmt: w.Stmt, at: at, of: place, anew: anew, made: made})
		}
	}
	return out
}

// stored returns what a write of the function f stores. A place has another value where the program assigns it, and
// where it is swapped or replaced. The elements of an array are a part of it, and those of a slice are not.
func (c *checker) stored(f mir.Func, w mir.Write) storing {
	out := storing{place: w.Place, inside: w.Inside && !c.isArray(f, w.Place)}
	if w.Arg >= 0 || w.Inside {
		return out
	}
	if w.Stmt < 0 {
		for _, d := range f.Blocks[w.Block].Term.Dests {
			out.anew = out.anew || within(d, w.Place) && within(w.Place, d)
		}
		return out
	}
	s := f.Blocks[w.Block].Stmts[w.Stmt]
	assigned := s.Kind == mir.StmtAssign && within(s.Dest, w.Place) && within(w.Place, s.Dest)
	out.anew = s.Kind == mir.StmtSwap || assigned || s.Kind == mir.StmtAssign && s.Rv == mir.RvReplace
	return out
}

// isArray reports whether a place holds an array.
func (c *checker) isArray(f mir.Func, p mir.Place) bool {
	return c.p.Types.Under(mir.PlaceType(c.p, f, p)) == types.KindArray
}

// writersOf returns which writes of the function that is checked write a local or what one of the other has moved into,
// a holder: their numbers in the list of all. There may be as many deferred calls as there are statements.
func (c *checker) writersOf(root int32, holder int32, most int) []int {
	const built = -1 // no local has this number
	if _, known := c.writers[[2]int{built, most}]; !known {
		c.writers[[2]int{built, most}] = []int{}
		for i, w := range c.follows(here).writes {
			if w.Stmt >= 0 && lends(c.f.Blocks[w.Block].Stmts[w.Stmt]) {
				continue // the place is changed where the borrow is written through, or where the function runs
			}
			c.writes(w.Place, i, most)
			for _, x := range c.writtenHere(i, most) {
				c.writes(x.place, i, most)
			}
		}
	}
	of, held, out := c.writers[[2]int{int(root), most}], c.writers[[2]int{int(holder), most}], []int{}
	for i, j := 0, 0; i < len(of) || j < len(held); {
		switch {
		case j == len(held) || i < len(of) && of[i] < held[j]:
			out = append(out, of[i])
			i++
		case i == len(of) || held[j] < of[i]:
			out = append(out, held[j])
			j++
		default:
			i++ // it is in both lists
		}
	}
	return out
}

// writes notes that write i of the function writes to a place.
func (c *checker) writes(place mir.Place, i int, most int) {
	key := [2]int{int(place.Root), most}
	list := c.writers[key]
	if !place.Global && (len(list) == 0 || list[len(list)-1] != i) {
		list = append(list, i)
		c.writers[key] = list
	}
}

// writtenHere returns the places that a write of the function that is checked writes, which stands at i in the list of
// all.
func (c *checker) writtenHere(i int, most int) []storing {
	key := [2]int{i, most}
	found, known := c.wrote[key]
	if !known {
		in := c.follows(here)
		found = c.writtenBy(in, in.writes[i], most)
		c.wrote[key] = found
	}
	return found
}

// standsFor returns the places that some writes write: the places themselves, and where one begins at a
// borrow, or at a function value that is called, what the borrow or the function was made of. A write that
// goes to the elements of a slice, or behind a pointer, is one inside of the place that holds these.
//
// A variable may be made to stand for a part of what it stands for, again and again: `p = &p.next`, `w = &w[1:]`. So
// each place is followed once, and most says how far one leads into the memory of a program: see shortened.
func (c *checker) standsFor(in following, writes []storing, most int) []storing {
	out, at, work := []storing{}, map[string]int{}, []int{}
	add := func(x storing) {
		x.place = c.shortened(in.f, x.place, most)
		key := x.key()
		i, seen := at[key]
		if !seen {
			at[key] = len(out)
			work = append(work, len(out))
			out = append(out, x)
		} else if made := first(out[i].made, x.made); made != out[i].made {
			out[i].made = made
			work = append(work, i)
		}
	}
	for _, x := range writes {
		add(x)
	}
	for next := 0; next < len(work); next++ {
		x := out[work[next]]
		if x.place.Global {
			continue
		}
		if local := in.f.Locals[x.place.Root]; !local.Ref && !local.Dependent && c.p.Types.Under(local.Type) != types.KindFunc {
			continue
		}
		steps := []mir.Proj{}
		for _, step := range x.place.Proj {
			if step.Kind != mir.ProjLent {
				steps = append(steps, step)
			}
		}
		for _, given := range in.gives[x.place.Root] {
			b := in.f.Blocks[given.block]
			if given.stmt < 0 {
				// The place that a call lends lies somewhere in what the call was lent.
				for _, arg := range b.Term.Args {
					if (arg.Pass == mir.PassInout || arg.Pass == mir.PassRef) && arg.Value.Reads() {
						add(storing{place: arg.Value.Place, inside: x.inside || c.leadsAway(in.f, x.place, 0), made: first(x.made, b.Term.Span)})
					}
				}
				continue
			}
			s := b.Stmts[given.stmt]
			switch {
			case s.Kind == mir.StmtBorrow:
				add(storing{place: further(s.Base, steps), inside: x.inside, made: first(x.made, s.Span)})
			case s.Rv == mir.RvWindow && !s.Flag && (x.inside || len(steps) > 0):
				// What is written through a window are elements of what it was made of.
				inside := x.inside && (len(steps) > 0 || !c.isArray(in.f, s.Base))
				add(storing{place: further(s.Base, steps), inside: inside, made: first(x.made, s.Span)})
			case s.Rv == mir.RvUse && s.A.Reads():
				add(storing{place: further(s.A.Place, steps), inside: x.inside, made: x.made})
			case s.Rv == mir.RvClosure:
				for k, arg := range s.Passed() {
					if arg.Pass == mir.PassInout && arg.Value.Reads() {
						for _, y := range c.literalWrites(s.Func, k, arg.Value.Place, 0, most) {
							y.made = first(first(x.made, s.Span), y.made)
							add(y)
						}
					}
				}
			}
		}
	}
	return out
}

// literalWrites returns the places of a function that a literal in it writes through what the literal is given as
// value k, which stands for a place of the function. The first steps of a place in the literal, skipped of them, lead
// through a holder to that place. The literal names the variable itself, so an assignment in it gives that another value.
func (c *checker) literalWrites(fn int32, k int, given mir.Place, skipped int, most int) []storing {
	out := []storing{}
	if fn < 0 || int(fn) >= len(c.p.Funcs) || k >= len(c.p.Funcs[fn].Params) {
		return out
	}
	param := c.p.Funcs[fn].Params[k]
	for _, x := range c.allWrites(fn, most+skipped) {
		if x.place.Global || x.place.Root != param {
			continue // an assignment to all of the place writes the holder itself, and has no step
		}
		steps := []mir.Proj{}
		for i, step := range x.place.Proj {
			if i >= skipped {
				steps = append(steps, step)
			}
		}
		out = append(out, storing{place: further(given, steps), inside: x.inside, anew: x.anew, made: x.made})
	}
	return out
}

// allWrites returns the places that the writes of a function literal write, by its own locals.
func (c *checker) allWrites(fn int32, most int) []storing {
	key := [2]int{int(fn), most}
	out, known := c.writing[key]
	if known {
		return out
	}
	in := c.follows(fn)
	for _, w := range in.writes {
		if w.Stmt < 0 || !lends(in.f.Blocks[w.Block].Stmts[w.Stmt]) {
			out = append(out, c.writtenBy(in, w, most)...)
		}
	}
	c.writing[key] = out
	return out
}

// writtenBy is standsFor for one write of a function. A function literal that is called where it stands, or by a `defer`,
// writes what its body does, and every other function may write all that it is lent for that.
func (c *checker) writtenBy(in following, w mir.Write, most int) []storing {
	b, fn := in.f.Blocks[w.Block], int32(-1)
	switch {
	case w.Arg < 0:
	case w.Stmt >= 0 && b.Stmts[w.Stmt].Kind == mir.StmtAssign && b.Stmts[w.Stmt].Rv == mir.RvDefer:
		fn = b.Stmts[w.Stmt].Func
	case w.Stmt < 0 && b.Term.Kind == mir.TermCall && isLiteral(c.p.Funcs[b.Term.Func]):
		fn = b.Term.Func
	}
	if fn >= 0 {
		return c.standsFor(in, c.literalWrites(fn, w.Arg, w.Place, 0, most), most)
	}
	return c.standsFor(in, []storing{c.stored(in.f, w)}, most)
}

// key tells two writes apart, but for where they are made.
func (x storing) key() string {
	parts := []string{strconv.Itoa(int(x.place.Root)), strconv.FormatBool(x.place.Global), strconv.FormatBool(x.inside), strconv.FormatBool(x.anew)}
	for _, step := range x.place.Proj {
		parts = append(parts, strconv.Itoa(int(step.Kind)), strconv.Itoa(int(step.Field)), strconv.Itoa(int(step.Local)), strconv.FormatInt(step.Const, 10), strconv.Itoa(int(step.Type)))
	}
	return strings.Join(parts, " ")
}

// lends reports whether a statement only makes something that a place is written through later. A window that keeps the
// room of its slice makes none: `xs = xs[:n]` gives `xs` another value.
func lends(s mir.Stmt) bool {
	return s.Kind == mir.StmtBorrow || s.Kind == mir.StmtAssign && (s.Rv == mir.RvClosure || s.Rv == mir.RvWindow && !s.Flag)
}

// further returns the place that some steps lead to from another one.
func further(from mir.Place, steps []mir.Proj) mir.Place {
	all := []mir.Proj{}
	all = append(all, from.Proj...)
	all = append(all, steps...)
	return mir.Place{Global: from.Global, Root: from.Root, Proj: all}
}

// leadsAway reports whether a place lies behind what another one leads to, whose steps are the first ones of it:
// behind a pointer or a shared value, or among the elements of a slice.
func (c *checker) leadsAway(f mir.Func, p mir.Place, first int) bool {
	for i, away := range c.awaySteps(f, p) {
		if away && i >= first {
			return true
		}
	}
	return false
}

// ledAway returns how many steps of a place lead away in this sense.
func (c *checker) ledAway(f mir.Func, p mir.Place) int {
	n := 0
	for _, away := range c.awaySteps(f, p) {
		if away {
			n++
		}
	}
	return n
}

// shortened returns a place without what stands behind the step by which it has led away more than most times. For a
// variable that a deferred call waits for, and that leads away less often itself, the rest says nothing: whatever is
// written there is no part of the variable. One step more is kept, since an element of a window is no such step where the
// window is one over an array. A place that is very long without all that is shortened too, and then a change of more
// than the program changes is found. Which element an index means says nothing either, as no element is ever moved out,
// so that all of them count as one.
func (c *checker) shortened(f mir.Func, p mir.Place, most int) mir.Place {
	const long = 40
	n, steps := 0, []mir.Proj{}
	for i, away := range c.awaySteps(f, p) {
		if n > most || i == long {
			break
		}
		if away {
			n++
		}
		step := p.Proj[i]
		if step.Kind == mir.ProjIndex {
			step.Local, step.Const = -1, 0
		}
		steps = append(steps, step)
	}
	return mir.Place{Global: p.Global, Root: p.Root, Proj: steps}
}

// awaySteps says of each step of a place whether it leads away from what was there before.
func (c *checker) awaySteps(f mir.Func, p mir.Place) []bool {
	out := []bool{}
	at := mir.Place{Global: p.Global, Root: p.Root}
	for _, step := range p.Proj {
		switch step.Kind {
		case mir.ProjDeref, mir.ProjShared:
			out = append(out, true)
		case mir.ProjIndex:
			out = append(out, c.p.Types.Under(mir.PlaceType(c.p, f, at)) != types.KindArray)
		default:
			out = append(out, false)
		}
		steps := []mir.Proj{}
		steps = append(steps, at.Proj...)
		steps = append(steps, step)
		at.Proj = steps
	}
	return out
}

// changedAfter reports a change of a variable that a deferred call is given as an argument.
func (c *checker) changedAfter(from handing, holder int32, name string, x change) {
	at := x.at
	named := "`" + name + "`"
	d := diag.Diagnostic{
		Code:    diag.CopyHeldApart,
		Message: named + " is changed while a deferred call waits that was given it",
		Primary: diag.Label{Span: at, Text: "the deferred call would find this change"},
		Related: []diag.Label{{Span: from.use, Text: from.away(named) + ", which runs when the function returns"}},
		Notes: []string{
			"a deferred call that is given a variable takes it over when it runs, so that the function can use the variable until then",
			"in Go the call has a copy of " + named + " that is made at the `defer` statement, and this program would behave differently there: cb reports it in place of letting the difference pass in silence",
		},
	}
	call, _ := c.callOf(from.whole)
	alone := false // whether the call has nothing else that is computed at the statement
	for _, b := range c.f.Blocks {
		for _, s := range b.Stmts {
			alone = alone || s.Kind == mir.StmtAssign && s.Rv == mir.RvDefer && s.Span == from.whole && len(s.Args) == 1 && !c.p.Funcs[s.Func].Recovers
		}
	}
	made := "where the call is meant to find the change, defer a function literal that makes it"
	early := x.early(from)
	if early {
		d.Related = append(d.Related, x.borrowed(named))
	}
	if besides := c.besides(from, named, x); besides != "" {
		d.Help = append(d.Help, made+besides)
	} else if alone && !strings.Contains(call, "\n") {
		at := source.Span{Start: from.whole.End - len(call), End: from.whole.End}
		d.Fixes = append(d.Fixes, diag.Fix{Span: at, Replacement: "func() { " + call + " }()", Text: made, Choice: true})
	} else {
		d.Help = append(d.Help, made+": `defer func() { ... }()`")
	}
	if t := c.p.Types.Elem(c.f.Locals[holder].Type); c.p.Types.Cloneable(t) && early {
		d.Help = append(d.Help, "where the call is meant to have "+named+" as it is at the `defer` statement, give it a copy, `clone("+name+")`, and borrow "+named+" again below that statement as well")
	} else if c.p.Types.Cloneable(t) {
		d.Help = append(d.Help, "where the call is meant to have "+named+" as it is at the `defer` statement, give it a copy: `clone("+name+")`")
	} else {
		d.Help = append(d.Help, "where the call is meant to have "+named+" as it is at the `defer` statement, make the change to another variable")
	}
	c.diags = append(c.diags, d)
}

// early reports whether a change goes through a borrow or a function literal that was made before the `defer` statement.
func (x change) early(from handing) bool { return x.made.End > 0 && x.made.Start < from.whole.Start }

// borrowed is what a message says of that one.
func (x change) borrowed(named string) diag.Label {
	return diag.Label{Span: x.made, Text: named + " is borrowed here, before the `defer` statement"}
}

// besides returns what else has to be written where a deferred function literal is to make the call, since that takes
// the variable over: nothing as a rule.
func (c *checker) besides(from handing, named string, x change) string {
	if x.stmt >= 0 && c.f.Blocks[x.block].Stmts[x.stmt].Rv == mir.RvDefer {
		// Both calls name the variable then, and neither has a borrow of it from its statement on.
		return ", and make this change in a deferred function literal as well, which names " + named
	}
	if x.early(from) {
		return ", and borrow " + named + " again below that statement: a function literal takes it over, and no borrow of it lasts across that"
	}
	return ""
}
