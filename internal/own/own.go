package own

import (
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/types"
)

// Check runs the ownership checker on a program that the verifier found well formed,
// and returns what is wrong with it, in the order of the source.
func Check(p mir.Program) []diag.Diagnostic {
	return CheckBut(p, []bool{})
}

// CheckBut is Check for a program in which the verifier found functions that cb
// itself compiled wrong, all of them well formed: skip says which. Those are left
// out, and what is wrong with the others is still reported, so that a mistake of cb
// in one function does not hide the mistakes of the program in the rest. A finding
// that would be a mistake of cb is left out too: the verifier has reported one.
func CheckBut(p mir.Program, skip []bool) []diag.Diagnostic {
	return shown(p, followed(p, skip, len(skip) == 0, false))
}

// CheckAsOne is CheckBut where two parts of one slice or array count as one, whatever their
// brackets show, and where a slice is read whole when its length is read or when it is held for a
// call. The model in which the rules of ownership are proved knows of no brackets and of no length
// apart from the elements, and this is what it is compared with.
func CheckAsOne(p mir.Program, skip []bool) []diag.Diagnostic {
	return shown(p, followed(p, skip, len(skip) == 0, true))
}

// CheckNew is Check without the functions that are known to pass, see mir.Program.Known.
func CheckNew(p mir.Program, known []bool) []diag.Diagnostic {
	return shown(p, followed(p, known, true, false))
}

// shown adds to each message what the program hides where it stands.
func shown(p mir.Program, diags []diag.Diagnostic) []diag.Diagnostic {
	for i, d := range diags {
		at := d.Primary.Span.Start
		if d.HelpAt.End > 0 {
			at = d.HelpAt.Start
		}
		diags[i].SeeHidden(p.File, hiddenAt(p.Hides, at))
	}
	return diags
}

// repeats reports whether a message says the same as an earlier one, at the same places: a mistake that a function comes
// to by several ways, or that the body of a loop shows and the function around it too, is told once.
func repeats(earlier []diag.Diagnostic, d diag.Diagnostic) bool {
	for _, other := range earlier {
		same := other.Code == d.Code && other.Message == d.Message && other.Primary == d.Primary && len(other.Related) == len(d.Related)
		for k := 0; same && k < len(d.Related); k++ {
			same = other.Related[k] == d.Related[k]
		}
		if same {
			return true
		}
	}
	return false
}

// hiddenAt returns the predeclared functions that are hidden at a place of the source. The
// innermost declaration of a name is the one that the name means there.
func hiddenAt(hides []diag.Hidden, at int) []diag.Hidden {
	out := []diag.Hidden{}
	for _, h := range hides {
		if at < h.In.Start || h.In.End < at {
			continue
		}
		known := false
		for i, o := range out {
			if o.Name != h.Name {
				continue
			}
			known = true
			if h.In.End-h.In.Start < o.In.End-o.In.Start {
				out[i] = h
			}
		}
		if !known {
			out = append(out, h)
		}
	}
	return out
}

// followed follows every function that is not left out, and returns what is wrong. ours says that a
// finding which would be a mistake of cb is reported as well, and asOne that the parts of a slice
// or array are not told apart.
func followed(p mir.Program, skip []bool, ours bool, asOne bool) []diag.Diagnostic {
	diags := []diag.Diagnostic{}
	made := map[string]int{}
	found := []inInstances{}
	names := named(p)
	again := runAgain(p)
	copied, moved := map[usedIn][]kept{}, map[string]bool{}
	begins, ends := map[int]int{}, map[int]bool{}
	onResult, returnedLate, behind := map[int]lateResult{}, map[lateResult]bool{}, usedBehind(p)
	for i := range p.Funcs {
		if i < len(skip) && skip[i] {
			continue
		}
		c := &checker{p: p, f: p.Funcs[i], names: names, nth: -1, asOne: asOne, said: map[string]bool{}, told: map[string]int{}, begins: map[int]int{}, ends: ends, at: i, onResult: map[int]lateResult{}, returnedLate: returnedLate, usedBehind: behind, again: again[i], copied: copied, moved: moved, followed: map[int32]following{}, wrote: map[[2]int][]storing{}, writers: map[[2]int][]int{}, writing: map[[2]int][]storing{}}
		// The messages on a function name types as its package does, and those of
		// another package as its file does.
		c.p.Types.View(c.f.Pkg)
		c.p.Types.SetPackages(shownIn(p, c.f))
		c.values()
		if len(c.diags) == 0 {
			// A value that is used after it moved is one mistake, and what follows
			// from it for the borrows would be a second message about it.
			c.borrowed()
		}
		if len(c.diags) == 0 {
			c.turns()
		}
		if len(c.diags) == 0 {
			c.copies()
		}
		for i, d := range c.diags {
			if !ours && d.Code == diag.InternalError || repeats(c.diags[:i], d) {
				continue
			}
			if c.f.Inst == "" && repeats(diags, d) {
				// The one that stands says it for both, so it is not left out for the other.
				for j, e := range diags {
					if repeats([]diag.Diagnostic{e}, d) {
						delete(begins, j)
						delete(onResult, j)
					}
				}
				continue
			}
			at, handed := c.begins[i]
			if handed {
				begins[len(diags)] = at
			}
			result, returned := c.onResult[i]
			if returned {
				onResult[len(diags)] = result
			}
			if c.f.Loop && !handed && !returned {
				ends[refused(c.f)] = true
			}
			if c.f.Inst == "" {
				diags = append(diags, d)
				continue
			}
			// A function with type parameters is followed once for each list of type
			// arguments: a mistake that several of them make is one message, which
			// names them.
			key := d.Code + " " + strconv.Itoa(d.Primary.Span.Start) + " " + strconv.Itoa(d.Primary.Span.End) + " " + d.Message
			if k, seen := made[key]; seen {
				known := false
				for _, name := range found[k].insts {
					known = known || name == c.f.Inst
				}
				if !known {
					found[k].insts = append(found[k].insts, c.f.Inst)
				}
				continue
			}
			made[key] = len(found)
			found = append(found, inInstances{at: len(diags), insts: []string{c.f.Inst}, asked: c.f.Asked, stood: c.f.Stood})
			diags = append(diags, d)
		}
	}
	for _, in := range found {
		d := diags[in.at]
		names := []string{}
		for _, name := range in.insts {
			names = append(names, "`"+name+"`")
		}
		where := names[0] + ", the function that is made for these type arguments"
		if len(names) > 1 {
			where = strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1] + ", the functions that are made for these type arguments"
		}
		if in.stood {
			// The body was followed once for every type that its type parameters
			// admit, and nothing was found: what an instance shows beyond that, cb
			// failed to see there. The program is refused all the same, and the
			// message says whose mistake it is.
			m := diag.Diagnostic{
				Code:    diag.InternalError,
				Message: "cb made a mistake while checking a function with type parameters",
				Primary: d.Primary,
				Related: d.Related,
				Notes: []string{
					"cb follows the body of a function with type parameters once, for every type that its type parameters admit, and it found nothing wrong there",
					"in " + where + ", it then found this: " + d.Message,
					"a function that passes the first check should pass for every list of type arguments, so the first check missed something; the program is refused, since cb cannot tell which of the two is right",
				},
				Help: []string{"please report this as a defect in cb, with the program"},
			}
			if in.asked.End > in.asked.Start {
				m.Related = append(m.Related, diag.Label{Span: in.asked, Text: names[0] + " is asked for here"})
			}
			diags[in.at] = m
			continue
		}
		d.Notes = append(d.Notes, "this was found in "+where+": this version of cb follows the values of a function with type parameters once for each list of type arguments that the program uses")
		if in.asked.End > in.asked.Start {
			d.Related = append(d.Related, diag.Label{Span: in.asked, Text: names[0] + " is asked for here"})
		}
		diags[in.at] = d
	}
	kept := []diag.Diagnostic{}
	for i, d := range diags {
		at, is := begins[i]
		if result, returned := onResult[i]; is && ends[at] || returned && returnedLate[result] {
			continue
		}
		kept = append(kept, d)
	}
	diag.Sort(kept)
	return kept
}

// refused is the key among the ends of a checker that says of the body of a loop over a function that
// a message about it stands. No variable is declared there.
func refused(body mir.Func) int { return -1 - body.Span.Start }

// inInstances is a message about a function that is made of a function with type
// parameters: where it stands in the list, the instances it was found in, and the
// list of type arguments that asked for the first of them.
type inInstances struct {
	at    int
	stood bool // the body of the function was followed on stand in types
	insts []string
	asked source.Span
}

type checker struct {
	p     mir.Program
	f     mir.Func
	names naming
	diags []diag.Diagnostic
	// nth is set while a message is about one result of the function, where each has a clause of
	// its own: its place among them, from 0. It is -1 otherwise.
	nth int32
	// asOne is set where the parts of a slice or array are not told apart (CheckAsOne).
	asOne bool
	// said has the mistakes that were reported: one message for a value that is used
	// several times after one move.
	said map[string]bool
	// told has where in diags the message on a variable stands that ends before a deferred
	// call has run: the variable may end at several places, and the message is one.
	told map[string]int
	// begins has the messages of diags on a borrow that is handed to the body of a loop over a function (see
	// goOn), by where its variable is declared, and ends the borrows of which one of the program says that
	// they go on past a turn: it says of the same mistake where it is made.
	begins map[int]int
	ends   map[int]bool
	// at is the number of the function. returnedLate has the results that the body of a loop returns for the function
	// around it and that a deferred call was found to change there, and onResult the messages of diags that the function
	// around the loop has on such a result: the body says of the same mistake where it is made.
	at           int
	onResult     map[int]lateResult
	returnedLate map[lateResult]bool
	// usedBehind has where the function around a loop uses what the body led a borrow to and a deferred call undoes.
	usedBehind map[lateResult]source.Span
	// again is set for a function literal that is held as a value: it may run more
	// than once, and what it captured is the same on every run.
	again bool
	// copied has what within found in the functions of the program so far. A literal is looked
	// into for each place that it uses, and so is every one around it.
	copied map[usedIn][]kept
	// moved has the places given away in the body of a loop over a function for which a message says that
	// their address was taken.
	moved map[string]bool
	// followed, wrote, writers and writing have what the search for changes has found so far (see changed.go): what it
	// reads of a function, the places that a write of this one writes, which writes write a local, and the places that
	// all writes of another function write.
	followed map[int32]following
	wrote    map[[2]int][]storing
	writers  map[[2]int][]int
	writing  map[[2]int][]storing
}

// runAgain finds the functions that a statement makes a function value of, but for the
// literals that are called at most once.
func runAgain(p mir.Program) []bool {
	out := make([]bool, len(p.Funcs))
	for _, f := range p.Funcs {
		for _, block := range f.Blocks {
			for _, s := range block.Stmts {
				if s.Kind == mir.StmtAssign && s.Rv == mir.RvClosure && s.Func >= 0 && int(s.Func) < len(out) && !p.Funcs[s.Func].Once {
					out[s.Func] = true
				}
			}
		}
	}
	return out
}

// values reports every use of a place that may hold no value.
func (c *checker) values() {
	facts := analyze(c.p, c.f)
	for i := range c.f.Blocks {
		if !facts.reached[i] {
			continue
		}
		fl := &flow{facts: facts, st: facts.in[i].clone(), block: int32(i), next: facts.first[i], collect: true, found: []problem{}}
		fl.walk(func(to int32, st state) {})
		for _, pr := range fl.found {
			c.noValue(facts, pr)
		}
	}
	c.unpaid(facts)
	c.rescues()
	c.late(facts)
	c.staysPut(facts)
}

// name returns a place as the program writes it, and what is left to say when the
// program has no way to write it: held is set for what a value with alternatives or an
// interface value holds, which is named by the value. ok is false for a place in a
// temporary of the compiler.
func (c *checker) name(place mir.Place) (string, bool, bool) {
	T := c.p.Types
	local := c.f.Locals[place.Root]
	if local.Name == "" {
		return "", false, false
	}
	text := local.Name
	t := local.Type
	for i, step := range place.Proj {
		switch step.Kind {
		case mir.ProjField:
			if T.Under(t) != types.KindStruct {
				return text, true, true
			}
			if T.IsCell(t) {
				// What a cell holds has no name of its own: the cell is named.
				return text, false, true
			}
			text += "." + T.Field(T.Underlying(t), int(step.Field)).Name
		case mir.ProjDeref, mir.ProjShared:
			// A field of what a pointer owns, or of what is shared, is written as a field
			// of the pointer or of the shared value.
			if i == len(place.Proj)-1 {
				text = "*" + text
			}
		case mir.ProjIndex:
			text += "[...]"
		default:
			return text, true, true
		}
		t = mir.Step(T, t, step)
	}
	return text, false, true
}

// internal reports a finding that no program can cause: a temporary of the compiler
// that is used without a value.
func (c *checker) internal(what string) {
	c.diags = append(c.diags, diag.Diagnostic{
		Code:      diag.InternalError,
		Message:   "cb made a mistake while compiling this program",
		Unlocated: true,
		Notes:     []string{"the program is correct as far as cb can tell; the fault is in cb's own middle representation of it", "the ownership checker found: " + c.f.Name + ", " + what},
		Help:      []string{"please report this as a defect in cb, with the program"},
	})
}

// lentBefore reports whether a use is what an argument of a call lends, and the move
// at a span stands in a later argument of the same call.
func (c *checker) lentBefore(pr problem, move source.Span) bool {
	t := c.f.Blocks[pr.block].Term
	if t.Kind != mir.TermCall && t.Kind != mir.TermCallMethod && t.Kind != mir.TermCallValue {
		return false
	}
	if move.Start < t.Span.Start || move.End > t.Span.End {
		return false
	}
	for _, a := range t.Args {
		if a.Pass == mir.PassLend && a.Value.Span == pr.span {
			return true
		}
	}
	return false
}

// movedByName is how the program names a place where it is moved: as gone says, or the struct alone where the place is
// an interface that the struct embeds and a method is called on it. The program may not see that field.
func (c *checker) movedByName(gone string, at source.Span) string {
	if written := c.p.File.Slice(at); strings.HasPrefix(gone, written+".") && strings.HasPrefix(c.p.File.Text[at.End:], ".") {
		return written
	}
	return gone
}

// noValue reports one use of a place that may hold no value.
func (c *checker) noValue(facts Facts, pr problem) {
	T := c.p.Types
	gone := facts.paths.place(pr.at)
	goneName, goneHeld, ok := c.name(gone)
	usedName, _, _ := c.name(pr.place)
	usedName = c.asWritten(usedName, pr.place, pr.span)
	if !ok && !gone.Global && len(gone.Proj) == 0 {
		// The owner of a function value that borrows has no name: the variable that
		// the program wrote is its carrier.
		if carrier := c.carrierOf(gone.Root); carrier != "" {
			goneName, ok = carrier, true
			if !pr.place.Global && pr.place.Root == gone.Root && len(pr.place.Proj) == 0 {
				usedName = carrier
			}
		}
	}
	if pr.bits&empty == 0 || !ok {
		// Its storage ended, or it is a temporary: lowering used a local it should not.
		c.internal("_" + strconv.Itoa(int(gone.Root)) + " is used in b" + strconv.Itoa(int(pr.block)) + " where it holds no value")
		return
	}
	if stopped(c.f, pr.block) {
		c.acrossPanic(facts, pr)
		return
	}
	key := strconv.Itoa(int(gone.Root)) + " " + strconv.Itoa(int(pr.from))
	if c.said[key] {
		return
	}
	c.said[key] = true
	local := c.f.Locals[gone.Root]
	root := "`" + local.Name + "`"
	maybe := pr.bits&holds != 0
	if pr.from == noSite {
		c.diags = append(c.diags, c.neverGiven(pr, local, root, maybe))
		return
	}
	move := facts.sites[pr.from]
	t := mir.PlaceType(c.p, c.f, gone)
	// The move is the use itself, or stands after it in the source: the way from the
	// one to the other goes around a loop. A move that is written inside the use is
	// an operand of it, which was worked out first: `replace(&x, x)`.
	after := move.span.Start > pr.span.Start && move.span.End > pr.span.End
	again := pr.here == pr.from || (after && c.around(move.block))
	// A call that used up a function which lies in the value that is used now is no second call.
	called := T.IsOnce(t) && !goneHeld && c.usedUp(move)
	if local.Once != 0 || called && len(gone.Proj) <= len(pr.place.Proj) {
		c.calledTwice(facts, pr, "`"+goneName+"`", again, maybe)
		return
	}
	// Without a loop, the move is an operand of the statement that uses the place: it
	// is written later and done sooner.
	inside := after && !again
	d := diag.Diagnostic{Code: diag.UsedAfterMove}
	whole := len(gone.Proj) <= len(pr.place.Proj)
	label := diag.Label{Span: move.span}
	switch {
	case pr.how == howPart:
		d.Message = "`" + usedName + "` is assigned after `" + goneName + "` was moved"
		d.Primary = diag.Label{Span: pr.span, Text: "`" + goneName + "` holds no value to store a part in"}
		label.Text = "`" + goneName + "` is moved here"
	case whole && goneName == usedName:
		d.Message = "`" + usedName + "` is used after it was moved"
		d.Primary = diag.Label{Span: pr.span, Text: "`" + usedName + "` holds no value here"}
		label.Text = "`" + goneName + "` is moved here"
	case whole:
		d.Message = "`" + usedName + "` is used after `" + goneName + "` was moved"
		d.Primary = diag.Label{Span: pr.span, Text: "`" + goneName + "` holds no value here"}
		label.Text = "`" + goneName + "` is moved here"
	case goneHeld:
		d.Message = "`" + usedName + "` is used after what it held was moved out"
		d.Primary = diag.Label{Span: pr.span, Text: "`" + usedName + "` holds no value here"}
		label.Text = "what `" + goneName + "` held is moved out here"
	default:
		d.Message = "`" + usedName + "` is used after a part of it, `" + goneName + "`, was moved"
		d.Primary = diag.Label{Span: pr.span, Text: "`" + usedName + "` is not whole here"}
		label.Text = "`" + goneName + "` is moved here"
		if called {
			d.Message = "`" + usedName + "` is used after a part of it, `" + goneName + "`, was used up"
			label.Text = "`" + goneName + "` is used up here: a `once func` is called at most once"
		}
	}
	among := false // a cell, which the slice for a `...` parameter is not lent
	if move.stmt >= 0 && len(gone.Proj) == 0 {
		// A value that is wrapped on its way moves into what is built around it,
		// which the program does not show.
		if s := c.f.Blocks[move.block].Stmts[move.stmt]; s.Kind == mir.StmtAssign && (s.Rv == mir.RvBuild || s.Rv == mir.RvInterface) {
			label.Text = "`" + goneName + "` is moved here, into the `" + T.String(mir.PlaceType(c.p, c.f, s.Dest)) + "` that is made of it"
		}
		if c.amongValues(move) {
			label.Text = "`" + goneName + "` is moved here, into the slice that the call makes for its `...` parameter"
			among = T.HoldsCell(t)
		}
	}
	if move.stmt >= 0 && !goneHeld {
		if s := c.f.Blocks[move.block].Stmts[move.stmt]; s.Kind == mir.StmtAssign && (s.Rv == mir.RvSend || s.Rv == mir.RvSent) {
			label.Text = "`" + goneName + "` is sent here, and belongs to the goroutine that receives it"
		}
	}
	drained := c.drainedBy(move)
	if drained >= 0 {
		label.Text = "this loop takes `" + goneName + "` over: each turn takes " + c.eachOf(drained) + " out of it"
		if T.Under(t) != T.Under(c.f.Locals[drained].Type) {
			label.Text = "this loop takes over what `" + goneName + "` holds: each turn takes " + c.eachOf(drained) + " out of that"
		}
	}
	slot, value, by := false, "", ""
	itself := false     // a deferred literal takes it over, whose variable may end before the function does
	waits := deferral{} // the deferred call that took it over
	if move.stmt >= 0 {
		// A function literal that is called at most once takes over what its body gives away.
		if s := c.f.Blocks[move.block].Stmts[move.stmt]; s.Kind == mir.StmtAssign && s.Rv == mir.RvBuild && !s.Dest.Global && c.f.Locals[s.Dest.Root].Slot {
			slot = true
			label.Text = "`" + goneName + "` is given away here, by a function literal that takes it over"
			if value, by = c.valueOver(move, s.Dest.Root); by != "" {
				slot = false
				label.Text = "`" + goneName + "` is given away here, by a method value that takes it over"
				if value != "" {
					label.Text = "`" + goneName + "` is given away here: the method value `" + value + "` takes it over"
				}
			}
			if on, ok := c.waitsWith(s.Dest.Root); ok {
				waits = deferral{by: on, is: true}
			}
			if waits.is && slot {
				if _, itself = c.literalOf(waits.by, s.Dest.Root); itself {
					label.Text = "the literal gives `" + goneName + "` away here, so the deferred call takes it over at the `defer` statement"
				}
			}
			if _, turns := c.loopFor(s.Dest.Root); turns {
				slot = false
				label.Text = "`" + goneName + "` is given away here, in the body of the loop"
				all, _, _ := c.name(s.Args[0].Place) // what the loop took over, of which the use may name a part
				if part := c.p.File.Slice(move.span); all != "" && strings.HasPrefix(part, all+".") {
					label.Text = "`" + part + "` is given away here, in the body of a loop that uses all of `" + all + "`, and so takes all of it over"
				}
			}
		}
	}
	taken, ships, shipped, changed := false, false, source.Span{}, false
	if move.stmt >= 0 {
		// A function value that is kept owns what it captured.
		if s := c.f.Blocks[move.block].Stmts[move.stmt]; s.Kind == mir.StmtAssign && s.Rv == mir.RvClosure && s.Func >= 0 && int(s.Func) < len(c.p.Funcs) {
			taken = !c.p.Funcs[s.Func].Bound
			into := "method value"
			if taken {
				into = "function literal"
			}
			label.Text = "`" + goneName + "` is moved here, into the " + into + ", which may be called later and so owns what it holds"
			if callee := c.p.Funcs[s.Func]; callee.Shipped {
				label.Text = "`" + goneName + "` is moved here, into the function literal: a goroutine is given the literal, which therefore owns what it holds"
				ships, shipped, changed = true, callee.Kept, c.changedBy(s, gone)
			}
		}
	}
	// The value went into the call of a method that an interface lists as `sink`.
	method, consumed := c.givenTo(move, gone)
	if consumed && !goneHeld {
		label.Text = "`" + goneName + "` is consumed here: `" + T.String(t) + "` lists `" + method + "` as `sink`"
	}
	// The value went into a deferred call, which takes it where the `defer` statement
	// stands and not where the call runs.
	if move.stmt >= 0 && !consumed && !goneHeld {
		if s := c.f.Blocks[move.block].Stmts[move.stmt]; s.Kind == mir.StmtAssign && s.Rv == mir.RvDefer {
			waits = deferral{by: s, is: true, plain: true}
			label.Text = "`" + goneName + "` is given to the deferred call here, which holds it until the function returns"
		}
	}
	// The value went to a goroutine: as a part of its call, or with the literal that it runs.
	as, changes := c.startedWith(move, gone)
	started := as != startedNot
	if ships {
		as, changes = startedHeld, changed
	}
	if started {
		slot, taken = false, false
		label.Text = "`" + goneName + "` is moved into the goroutine here"
		if as == startedLiteral {
			label.Text += ", whose function uses it"
			label.Span = c.word(label.Span)
		}
	}
	if maybe && pr.how != howPart && pr.here != pr.from {
		d.Primary.Text = "`" + goneName + "` may hold no value here"
	}
	if again {
		d.Message += " in an earlier turn of the loop"
	}
	if pr.here == pr.from {
		d.Primary.Text = "`" + goneName + "` is moved here, and a later turn of the loop comes here again"
		if goneHeld {
			d.Primary.Text = "what `" + goneName + "` holds is moved out here, and a later turn of the loop comes here again"
		}
	} else {
		d.Related = []diag.Label{label}
		if shipped.End > shipped.Start && shipped != pr.span {
			d.Related = append(d.Related, diag.Label{Span: shipped, Text: "the goroutine is given the function here"})
		}
		d.HelpAt = move.span // what keeps the value is written where it is moved
	}
	d.Notes = []string{T.WhyMoves(t) + ": each value has one owner, and a value that is moved is no longer where it was"}
	if among {
		d.Notes = append(d.Notes, "the slice that a call makes for a `...` parameter has the bytes of each value a second time: a write through the cell would reach one of the two, so the slice takes a value with a cell over, and is only lent every other one. A parameter whose elements are of an interface type, as those of `...any` are, is lent such a value too, by its address")
	}
	if c.spread(move) {
		d.Notes = append(d.Notes, "`append` with `...` takes over a slice whose elements are moved; it only reads one whose elements are copied")
	}
	if started || ships {
		d.Notes = append(d.Notes, diag.GoGives)
	}
	if itself {
		d.Notes = append(d.Notes, "a deferred call runs when the function returns, and the block that declares `"+c.f.Locals[gone.Root].Name+"` may end before that: the call then owns what its literal gives away, from the `defer` statement on")
	} else if slot {
		d.Notes = append(d.Notes, "a function literal that is given for a `once func` may give away what it captured. It takes that over where it is written, whether it is called or not")
	}
	if by != "" && !started && !ships {
		d.Notes = append(d.Notes, "`"+by+"` consumes its receiver, so the method value owns `"+goneName+"` from where it is written, whether it is called or not")
	}
	if slot && c.refilled(move, goneName) {
		d.Notes = append(d.Notes, "the literal gives `"+goneName+"` a new value, and that is a variable of its own then: what it stores there does not come back to the function around it")
	}
	if taken && T.HasCleanup(t) {
		d.Notes = append(d.Notes, "a function literal that escapes takes a value with a cleanup method whole, also where it uses only a part of it: the value is then cleaned up with the literal, and not while the literal can still be called")
	}
	if maybe && !again {
		d.Notes = append(d.Notes, "the move is on one of the ways that lead here, and one is enough: the compiler follows every way through the function")
	}
	if inside && c.lentBefore(pr, move.span) {
		d.Notes = append(d.Notes, "the move is written after the use, in a later argument of the same call, and is done before the call is made: what an argument lends stays lent while the arguments after it are computed, so a later argument cannot move it")
	} else if inside {
		d.Notes = append(d.Notes, "the move is written after the use and is done before it: every operand of a statement is worked out before the statement uses any of them")
	}
	switch {
	case again && pr.here == pr.from && whileThere(c.header(move.span)):
		d.Notes = append(d.Notes, "a loop that runs while `"+goneName+"` holds a value takes the value out before each turn, so each turn has to leave in `"+goneName+"` what the next one finds")
		d.Help = []string{"give `" + goneName + "` a new value before the turn ends, or `none` to end the loop"}
	case again && (started || ships):
		d.Help = c.forGoroutine(goneName, t, as, changes, c.isParam(pr.place))
	case again && drained >= 0:
		c.leftInPlace(&d, drained, move.span, goneName, gone)
		d.Help = append(d.Help, "give `"+goneName+"` a new value before the turn ends")
	case again && waits.is && !waits.plain:
		d.Help = []string{"defer the call once, outside of the loop"}
	case again:
		d.Help = []string{"give `" + goneName + "` a new value before the turn ends, or move it once, outside the loop"}
	case !goneHeld && whole && whileThere(c.header(move.span)):
		d.Notes = append(d.Notes, "a loop that runs while `"+goneName+"` holds a value takes the value out before each turn, and ends when there is none: after the loop `"+goneName+"` holds nothing")
		d.Help = []string{"give `" + goneName + "` a value after the loop, before it is used"}
	case goneHeld:
		d.Help = []string{"to look at what `" + goneName + "` holds and leave it there, borrow it: write `&" + goneName + "` where it is taken out"}
	case !whole:
		d.Help = []string{"the parts of `" + usedName + "` that were not moved can still be used by name, and `" + usedName + "` is whole again once `" + goneName + "` is given a value"}
		if all, ok := c.wholeLate(pr.place, pr.span, usedName); ok {
			d.Message = "`" + usedName + "` goes to a deferred call after a part of it, `" + goneName + "`, was moved"
			d.Primary.Text = "this names only a part, and `" + usedName + "` goes to the call whole: `" + goneName + "` is missing here"
			d.Related = append(d.Related, diag.Label{Span: all.use, Text: "another deferred call uses all of `" + usedName + "`"})
			d.Notes = append(d.Notes, goesWhole)
			d.Help = []string{all.apart("`"+usedName+"`", "the other")}
		} else if waits.is {
			d.Help = []string{"the parts of `" + usedName + "` that were not moved can still be used by name"}
			c.afterDefer(&d, pr, move, waits, itself, usedName, goneName)
		}
	case started || ships:
		d.Help = c.forGoroutine(goneName, t, as, changes, c.isParam(pr.place))
		named := "`" + c.movedByName(goneName, move.span) + "`"
		use := "use " + named + " before the goroutine is started"
		if ships {
			use = "use " + named + " before the function literal is made"
		} else if c.p.File.LineOf(pr.span.Start) == c.p.File.LineOf(move.span.Start) {
			use = "use " + named + " in a statement of its own, before the one that starts the goroutine"
		}
		if len(d.Help) > 0 {
			use = "or " + use
		}
		d.Help = append(d.Help, use)
	default:
		more := c.moreOwners(pr, move, goneName, t)
		if strings.HasPrefix(more, "`shared(") {
			// One value was meant, and it is shared already.
			d.Help = []string{more}
			break
		}
		if by, asked := c.changedApart(move); whole && by != mir.TermReturn {
			// `(o or { return }).Grow()`: what was changed is not what the variable held.
			changed, call := "a method that changes its receiver is called on a value of its own there", "call the method on `v`"
			if by == mir.TermCallValue {
				changed, call = "a function that changes what it captured is a value of its own there", "call `v`"
			}
			d.Notes = append(d.Notes, changed+": the `or` takes it out of `"+goneName+"`, and leaves nothing behind")
			from := goneName
			if asked != types.Invalid {
				from += ".(" + T.String(asked) + ")"
			}
			d.Help = []string{"to change what `" + goneName + "` holds, borrow it first, `v := &" + from + " or { ... }`, and " + call}
			break
		}
		if drained >= 0 {
			c.leftInPlace(&d, drained, move.span, goneName, gone)
			break
		}
		if T.Cloneable(t) {
			d.Help = append(d.Help, "to keep `"+goneName+"`, move a copy of it: `clone("+goneName+")`")
		}
		if more != "" {
			d.Help = append(d.Help, more)
		}
		if before := c.header(move.span); before != "" {
			// The value was taken out by a statement that unwraps it.
			d.Help = append(d.Help, "to look at what `"+goneName+"` holds and leave it there, borrow it where it is unwrapped: `"+before+"&"+c.p.File.Slice(move.span)+c.restOfHeader(move.span)+"`")
		}
		if consumed {
			d.Help = append(d.Help, "a method that an interface lists as `sink` takes over the value it is called on, so the call is the last use of `"+goneName+"`: read what is needed from `"+goneName+"` before `"+method+"` is called")
		} else if waits.is {
			c.afterDefer(&d, pr, move, waits, itself, goneName, goneName)
		} else if kind := c.f.Blocks[move.block].Term.Kind; move.stmt < 0 && (kind == mir.TermCall || kind == mir.TermCallMethod || kind == mir.TermCallValue) {
			d.Help = append(d.Help, "a function that only reads a value borrows it: a parameter without `sink` leaves `"+goneName+"` with its caller")
		} else if pr.how == howRead && c.isResult(gone.Root) && returning(c.p.File, move.span) && pr.span.Start > move.span.Start && c.p.File.LineOf(pr.span.Start) == c.p.File.LineOf(move.span.Start) {
			// `return out, f(&out)`: what follows the result in the statement changes it.
			d.Help = append(d.Help, computeFirst("`"+goneName+"`"))
		} else {
			before := "`" + goneName + "` before it"
			if named := c.movedByName(goneName, move.span); named != goneName {
				before = "`" + named + "` before `" + goneName + "`"
			}
			d.Help = append(d.Help, "use "+before+" is moved, or read the value afterwards from where it went")
		}
		if p := T.StandInFor(t); p != types.Invalid && !T.Cloneable(t) {
			// A type parameter whose constraint could say more.
			if constraint := T.ParamConstraint(p); constraint == types.Invalid || T.NumTerms(constraint) == 0 {
				name := T.String(p)
				d.Help = append(d.Help, "or let the constraint say what the function needs: with `"+name+" copyable` "+T.A(p)+" is copied, and with `"+name+" cloneable` a second value is made by `clone("+goneName+")`")
			}
		}
	}
	if pr.here >= 0 && pr.here != noSite && pr.here != pr.from {
		if end := facts.sites[pr.here]; end.stmt >= 0 && c.endsTurn(c.f.Blocks[end.block].Stmts[end.stmt]) {
			c.nextTurn(&d, label, pr.span, goneName, T.Cloneable(t) && !goneHeld)
		}
	}
	if whole && !again && pr.how == howRead && c.givenInBody(pr.span) {
		d.Message = "`" + usedName + "` is given a value in the body of a loop over a function, and may hold none where the loop starts"
		d.Primary.Text = "the body assigns `" + usedName + "` here"
		d.Notes = append(d.Notes, "the body of a loop over a function has the variables it uses for the whole loop, also one that it only assigns: `"+goneName+"` has to hold a value where the loop starts")
		d.Help = []string{"give `" + goneName + "` a value before the loop"}
	}
	c.diags = append(c.diags, d)
}

// givenInBody reports whether the use of a place is an assignment to it in the body of a loop over a
// function: the function around the loop hands the place to the body where the loop starts.
func (c *checker) givenInBody(use source.Span) bool {
	inside := false
	for _, block := range c.f.Blocks {
		for _, s := range block.Stmts {
			if s.Kind == mir.StmtAssign && s.Rv == mir.RvClosure && s.Span.Start <= use.Start && use.End <= s.Span.End {
				inside = inside || int(s.Func) < len(c.p.Funcs) && s.Func >= 0 && c.p.Funcs[s.Func].Loop
			}
		}
	}
	rest := strings.TrimLeft(c.p.File.Slice(source.Span{Start: use.End, End: min(use.End+3, len(c.p.File.Text))}), " ")
	return inside && strings.HasPrefix(rest, "=") && !strings.HasPrefix(rest, "==")
}

// usedUp reports whether a move takes a `once func` to where it is called, or lent to a
// function that calls it, and not to another owner.
func (c *checker) usedUp(move site) bool {
	if move.stmt < 0 {
		return false
	}
	to := assigned(c.f.Blocks[move.block].Stmts[move.stmt])
	if to < 0 || c.f.Locals[to].Kind != mir.LocalTemp {
		return false
	}
	for _, b := range c.f.Blocks {
		for _, s := range b.Stmts {
			for _, arg := range s.Passed() {
				if arg.Pass == mir.PassLend && arg.Value.Reads() && whole(arg.Value) == to {
					return true
				}
			}
		}
		if t := b.Term; t.Kind == mir.TermCallValue && t.A.Reads() && whole(t.A) == to {
			return true
		}
		for _, arg := range b.Term.Args {
			if arg.Pass == mir.PassLend && arg.Value.Reads() && whole(arg.Value) == to {
				return true
			}
		}
	}
	return false
}

// changedApart reports whether a move takes a value to a place of its own, out of which an `or`
// unwraps what a method or a call of a function value then changes: it returns the kind of that
// call, and mir.TermReturn where there is none. Where the `or` follows a type assertion, the
// type that is asked for is returned as well.
func (c *checker) changedApart(move site) (mir.TermKind, types.Type) {
	asked := types.Invalid
	if move.stmt < 0 {
		return mir.TermReturn, asked
	}
	out := func(from mir.Operand, at int32) bool {
		return from.Kind == mir.OperandMove && !from.Place.Global && from.Place.Root == at && len(from.Place.Proj) > 0
	}
	at := assigned(c.f.Blocks[move.block].Stmts[move.stmt])
	unwrapped := false
	for steps := 0; at >= 0 && steps < len(c.f.Locals) && c.f.Locals[at].Kind == mir.LocalTemp; steps++ {
		next := int32(-1)
		for _, b := range c.f.Blocks {
			for _, s := range b.Stmts {
				switch {
				case s.Kind != mir.StmtAssign:
				case s.Rv == mir.RvUse && out(s.A, at):
					next, unwrapped = assigned(s), true
				case s.Rv == mir.RvBuild && len(s.Args) == 1 && out(s.Args[0], at):
					next, asked = assigned(s), mir.PlaceType(c.p, c.f, s.Args[0].Place) // what an assertion finds, as an optional
				}
			}
			t := b.Term
			for i, arg := range t.Args {
				if i == 0 && unwrapped && arg.Pass == mir.PassInout && arg.Value.Reads() && !arg.Value.Place.Global && arg.Value.Place.Root == at {
					return t.Kind, asked
				}
			}
			if t.Kind == mir.TermCallValue && unwrapped && t.A.Reads() && !t.A.Place.Global && t.A.Place.Root == at && mir.Mutates(c.p, c.f, t.A) {
				return t.Kind, asked
			}
		}
		at = next
	}
	return mir.TermReturn, asked
}

// changesAt reports whether a use lends the place to be changed and not called, as a function
// literal is lent a variable that it only assigns.
func (c *checker) changesAt(pr problem) bool {
	is := func(args []mir.Arg, to int32) bool {
		for i, a := range args {
			if a.Value.Span == pr.span && a.Pass == mir.PassInout {
				return !c.mayCall(to, i)
			}
		}
		return false
	}
	b := c.f.Blocks[pr.block]
	for _, s := range b.Stmts {
		if s.Kind == mir.StmtAssign && is(s.Passed(), s.Func) {
			return true
		}
	}
	return b.Term.Kind == mir.TermCall && is(b.Term.Args, b.Term.Func)
}

// mayCall reports whether a function may call the `once func` that is its parameter k: a literal
// that does so has a local that stands for the one call, and one that the compiler made hands
// what it is given on.
func (c *checker) mayCall(index int32, k int) bool {
	if index < 0 || int(index) >= len(c.p.Funcs) || k >= len(c.p.Funcs[index].Params) || c.p.Funcs[index].Made {
		return true
	}
	fn := c.p.Funcs[index]
	for _, l := range fn.Locals {
		if l.Once == fn.Params[k]+1 {
			return true
		}
	}
	return false
}

// calledTwice reports a second use of a `once func` whose first use was a call of it, or an
// argument for a parameter that is a `once func` as well. The second is mostly another one,
// and may give the function away. again says that the way from the one to the other goes
// around a loop, and maybe that the first is on some of the ways that lead to the second.
func (c *checker) calledTwice(facts Facts, pr problem, name string, again bool, maybe bool) {
	move := facts.sites[pr.from]
	kept := pr.here >= 0 && pr.here != noSite && c.f.Locals[move.place.Root].Once == 0 && !c.usedUp(facts.sites[pr.here])
	calls := func(span source.Span) bool {
		text := strings.TrimLeft(c.p.File.Text[span.End:], " \t)")
		return strings.HasPrefix(text, "(")
	}
	d := diag.Diagnostic{
		Code:    diag.UsedAfterMove,
		Message: name + " is called a second time, and a `once func` is called at most once",
		Primary: diag.Label{Span: pr.span, Text: "this calls " + name + " again"},
		Notes:   []string{"a call of a `once func` uses it up: the function may have given away what it captured, so a second call would find nothing"},
	}
	if maybe {
		d.Message = name + " may be called a second time, and a `once func` is called at most once"
	}
	switch {
	case c.changesAt(pr):
		d.Message = name + " is used after it was called, and a `once func` is called at most once"
		if maybe {
			d.Message = name + " is used where it may have been called, and a `once func` is called at most once"
		}
		d.Primary.Text = "this is lent " + name + " to change it, and it holds no function here"
	case !calls(pr.span):
		d.Primary.Text = "the function that " + name + " is given to here calls it again"
	}
	if kept {
		d.Message = name + " is given away after it was called, and a `once func` is called at most once"
		if maybe {
			d.Message = name + " is given away where it may have been called, and a `once func` is called at most once"
		}
		d.Primary.Text = "whoever has " + name + " from here on could not call it"
	}
	gives, keep := c.gaveIn(move.place)
	if pr.here == pr.from {
		d.Message = name + " is called again in a later turn of the loop, and a `once func` is called at most once"
		d.Primary.Text = "a later turn of the loop comes here again, and would call " + name + " again"
		d.Related = gives
		d.Help = []string{"call " + name + " outside the loop, or leave the loop right after the call"}
		d.Help = append(d.Help, keep...)
		c.diags = append(c.diags, d)
		return
	}
	first := name + " is called here"
	if !calls(move.span) {
		first = name + " is given here to a function that calls it"
	}
	d.Related = []diag.Label{{Span: move.span, Text: first}}
	d.Related = append(d.Related, gives...)
	switch {
	case again && !kept:
		d.Message = name + " is called again after an earlier turn of the loop, and a `once func` is called at most once"
		d.Help = []string{"call " + name + " outside the loop, or leave the loop right after the call"}
	case maybe:
		d.Notes = append(d.Notes, "the first call is on one of the ways that lead here, and one is enough: the compiler follows every way through the function")
		d.Help = []string{"return after the first call, or call " + name + " in one place that every way leads to"}
	case kept:
		d.Help = []string{"give " + name + " away, or call it, and not both"}
	case c.changesAt(pr):
		d.Help = []string{"give " + name + " its next function in the function that declares it: `" + strings.Trim(name, "`") + " = ...`"}
	case len(gives) > 0:
		d.Help = []string{"remove one of the two calls"}
	default:
		// The function is one that a parameter, a variable or a field holds, also seen from a literal.
		d.Help = []string{"remove one of the two calls, or leave `once` out of the type where the function has to be called more than once: what is given for it then gives away nothing that it captured"}
	}
	d.Help = append(d.Help, keep...)
	c.diags = append(c.diags, d)
}

// gaveIn returns, for a variable that holds a function literal of this function and nothing
// else, the label on what the literal gives away of what it captured, and the help that has it
// keep that. Both are empty for any other place.
func (c *checker) gaveIn(p mir.Place) ([]diag.Label, []string) {
	labels, help := []diag.Label{}, []string{}
	if p.Global || len(p.Proj) > 0 {
		return labels, help
	}
	made, at := int32(-1), p.Root
	if once := c.f.Locals[at].Once; once != 0 {
		at = once - 1 // the variable lends the function, and has the one call of it apart
	}
	for step := 0; made < 0; step++ {
		from, times := int32(-1), 0
		for _, b := range c.f.Blocks {
			for _, s := range b.Stmts {
				if assigned(s) != at {
					continue
				}
				times++
				if s.Rv == mir.RvClosure {
					made = s.Func
				} else if s.Rv == mir.RvUse {
					from = whole(s.A)
				}
			}
		}
		if times != 1 || made < 0 && from < 0 || step > 3 {
			return labels, help
		}
		at = from
	}
	if int(made) >= len(c.p.Funcs) || c.p.Funcs[made].Gave.End == 0 {
		return labels, help
	}
	lit := c.p.Funcs[made]
	text := c.text(lit.Gave)
	if text == "" {
		return labels, help
	}
	copied := true
	for i := range lit.Captures {
		if local := lit.Locals[lit.Params[i]]; local.Name == "" || local.Name == text {
			copied = copied && c.p.Types.Cloneable(local.Type)
		}
	}
	name := "`" + c.f.Locals[p.Root].Name + "`"
	keep := "to call " + name + " more than once, have the function literal keep `" + text + "`"
	if copied {
		keep += ", and give a copy away: `clone(" + text + ")`"
	}
	labels = append(labels, diag.Label{Span: lit.Gave, Text: "`" + text + "` is given away here, by the function literal that " + name + " holds"})
	help = append(help, keep)
	return labels, help
}

// spread reports whether a move gives a slice to an `append` with `...`: into the temporary
// that holds it until the slice grows.
func (c *checker) spread(move site) bool {
	if move.stmt < 0 {
		return false
	}
	temp := assigned(c.f.Blocks[move.block].Stmts[move.stmt])
	if temp < 0 || c.f.Locals[temp].Kind != mir.LocalTemp {
		return false
	}
	for _, b := range c.f.Blocks {
		for _, s := range b.Stmts {
			if s.Kind == mir.StmtAssign && s.Rv == mir.RvAppend && s.B.Kind == mir.OperandMove && whole(s.B) == temp {
				return true
			}
		}
	}
	return false
}

// givenTo reports whether a move gives a value to the call of a method that an
// interface lists as `sink`, and names the method: the value is what the call is made
// on, moved into the call itself or into the temporary that holds it for the call.
func (c *checker) givenTo(move site, gone mir.Place) (string, bool) {
	T := c.p.Types
	if move.stmt < 0 {
		t := c.f.Blocks[move.block].Term
		if t.Kind != mir.TermCallMethod || len(t.Args) == 0 || t.Args[0].Pass != mir.PassMove {
			return "", false
		}
		on := t.Args[0].Value
		if on.Kind != mir.OperandMove || on.Place.Global != gone.Global || on.Place.Root != gone.Root || len(on.Place.Proj) != len(gone.Proj) {
			return "", false // another argument of the call
		}
		if !T.IsDynamic(on.Type) || int(t.Slot) < 0 || int(t.Slot) >= T.NumIMethods(on.Type) {
			return "", false
		}
		return T.IMethod(on.Type, int(t.Slot)).Name, true
	}
	s := c.f.Blocks[move.block].Stmts[move.stmt]
	if s.Kind != mir.StmtAssign || s.Rv != mir.RvUse || s.Dest.Global || len(s.Dest.Proj) > 0 {
		return "", false
	}
	name := c.f.Locals[s.Dest.Root].Given
	return name, name != ""
}

// valueOver returns, for the statement that moves a place into a slot, the method value that is handed
// the slot, as the program writes it, and the name of its method. The first is "" where the value is long,
// and both are where the slot is that of a function literal.
func (c *checker) valueOver(at site, slot int32) (string, string) {
	for _, s := range c.f.Blocks[at.block].Stmts[at.stmt:] {
		if s.Kind != mir.StmtAssign || s.Rv != mir.RvClosure || s.Func < 0 || int(s.Func) >= len(c.p.Funcs) || len(s.Args) == 0 {
			continue
		}
		if o := s.Args[0]; o.Kind == mir.OperandMove && !o.Place.Global && o.Place.Root == slot && c.p.Funcs[s.Func].Bound {
			return c.text(s.Span), methodOf(c.p.Funcs[s.Func].Name)
		}
	}
	return "", ""
}

// header returns what stands before a span on its line when that is the start of a
// statement which unwraps a value into a new variable, as `if v := `, `for v := ` and
// `switch v := `, and "" otherwise.
func (c *checker) header(span source.Span) string {
	if span.End <= span.Start {
		return ""
	}
	line := c.p.File.LineOf(span.Start)
	before := strings.TrimLeft(c.p.File.Line(line), " \t")
	start := c.p.File.LineStart(line)
	cut := len(c.p.File.Line(line)) - len(before)
	if span.Start-start-cut < 0 || span.Start-start-cut > len(before) {
		return ""
	}
	before = before[:span.Start-start-cut]
	if !strings.HasSuffix(before, ":= ") || strings.ContainsAny(before, ";{") {
		return "" // not what a header declares: after a `{` the span stands in the block
	}
	if strings.HasPrefix(before, "if ") || strings.HasPrefix(before, "switch ") || strings.HasPrefix(before, "} else if ") {
		return before
	}
	if strings.HasPrefix(before, "for ") {
		// `for v := x {` runs while `x` holds a value; `for v := x; ...; ... {` is a
		// loop with three clauses, whose first statement is a plain declaration.
		rest := c.p.File.Line(line)[cut+len(before):]
		if open := strings.Index(rest, "{"); open >= 0 && !strings.Contains(rest[:open], ";") {
			return before
		}
	}
	return ""
}

// whileThere reports whether what header returned is the start of a loop that runs
// while an optional holds a value, `for v := `.
func whileThere(before string) bool {
	return strings.HasPrefix(before, "for ")
}

// restOfHeader returns what follows a span in the header of its statement, up to the
// brace that opens the block: the `.(type)` of a type switch.
func (c *checker) restOfHeader(span source.Span) string {
	line := c.p.File.LineOf(span.End)
	text := c.p.File.Line(line)
	from := span.End - c.p.File.LineStart(line)
	if from < 0 || from > len(text) {
		return ""
	}
	rest := text[from:]
	if brace := strings.Index(rest, " {"); brace >= 0 {
		return rest[:brace]
	}
	return ""
}

// around reports whether a block lies on a way that comes back to it: in a loop.
func (c *checker) around(block int32) bool {
	seen := make([]bool, len(c.f.Blocks))
	queue := []int32{block}
	for at := 0; at < len(queue); at++ {
		for _, to := range succs(c.f.Blocks[queue[at]].Term) {
			if to == block {
				return true
			}
			if !seen[to] {
				seen[to] = true
				queue = append(queue, to)
			}
		}
	}
	return false
}

// neverGiven reports a use of a variable or a result that was never assigned.
func (c *checker) neverGiven(pr problem, local mir.Local, root string, maybe bool) diag.Diagnostic {
	T := c.p.Types
	d := diag.Diagnostic{Code: diag.UsedBeforeValue}
	typeName := "`" + T.String(local.Type) + "`"
	result := local.Kind == mir.LocalResult
	used, _, _ := c.name(pr.place)
	switch {
	case pr.how == howPart:
		d.Message = "`" + used + "` is assigned before " + root + " has a value"
		d.Primary = diag.Label{Span: pr.span, Text: root + " holds no value to store a part in"}
	case pr.how == howReturn && maybe:
		d.Message = "the result " + root + " may have no value where the function returns"
		d.Primary = diag.Label{Span: pr.span, Text: root + " has no value on some of the ways to this point"}
	case pr.how == howReturn:
		d.Message = "the result " + root + " has no value where the function returns"
		d.Primary = diag.Label{Span: pr.span, Text: "the function returns here, and " + root + " was never assigned"}
	case maybe:
		d.Message = root + " is used where it may have no value yet"
		d.Primary = diag.Label{Span: pr.span, Text: root + " has no value on some of the ways to this point"}
	default:
		d.Message = root + " is used before it has a value"
		d.Primary = diag.Label{Span: pr.span, Text: root + " has no value here"}
	}
	if local.Span.End > local.Span.Start {
		d.Related = []diag.Label{{Span: local.Span, Text: root + " is declared here without a value"}}
	}
	d.Notes = []string{typeName + " has no zero value, so " + root + " holds nothing until it is assigned"}
	if T.StandInFor(local.Type) != types.Invalid {
		// A type parameter, in the body that is followed for every type.
		d.Notes = []string{
			typeName + " stands for any type its constraint admits, and not every type has a zero value, so " + root + " holds nothing until it is assigned",
			"where a value may be missing, an optional says so: `" + T.String(local.Type) + "?` has the zero value `none`",
		}
	} else if p := T.HoldsStandIn(local.Type); p != types.Invalid && !T.HasCleanup(local.Type) {
		// A type that is built from a type parameter.
		d.Notes = []string{
			typeName + " holds " + T.A(p) + ", which stands for any type its constraint admits, and not every type has a zero value, so " + root + " holds nothing until it is assigned",
			"where a value may be missing, an optional says so: an optional of " + typeName + " has the zero value `none`",
		}
	} else if T.HasCleanup(local.Type) {
		d.Notes = []string{typeName + " has a cleanup method, which only ever sees a value that the program made: the type has no zero value, so " + root + " holds nothing until it is assigned"}
	} else if T.IsCell(local.Type) {
		d.Notes = []string{typeName + " has no zero value: a cell starts as the zero value of what it holds, and " + T.A(T.CellElem(local.Type)) + " has none. So " + root + " holds nothing until it is assigned"}
	} else if T.IsEnum(local.Type) {
		d.Notes = []string{typeName + " has no zero value: the zero value of a closed enum is the member with the value 0, and " + typeName + " has none. So " + root + " holds nothing until it is assigned"}
	} else if T.IsFilled(local.Type) {
		// A Ref: what a search declares before it has found anything.
		d.Notes = []string{
			typeName + " always names a value of a Log and has no zero value, so " + root + " holds nothing until it is assigned",
			"where there may be none, an optional says so: `" + T.String(local.Type) + "?` starts as `none`, and takes no more room",
		}
	} else if T.Under(local.Type) == types.KindStruct {
		// A struct has no zero value through a field: the message names it.
		for i := 0; i < T.NumFields(local.Type); i++ {
			field := T.Field(local.Type, i)
			if T.HasZero(field.Type) {
				continue
			}
			why := T.A(field.Type) + ", which has no zero value"
			if T.IsBorrow(field.Type) {
				d.Notes = []string{typeName + " has no zero value: its field `" + field.Name + "` borrows " + T.A(T.Elem(field.Type)) + ", and there is none that it could refer to. So " + root + " holds nothing until it is assigned"}
				break
			}
			if T.HasCleanup(field.Type) {
				why = T.A(field.Type) + ", which has a cleanup method: such a method only ever sees a value that the program made"
			} else if T.IsEnum(field.Type) {
				why = T.A(field.Type) + ", a closed enum with no member of the value 0, which would be its zero value"
			}
			d.Notes = []string{typeName + " has no zero value: its field `" + field.Name + "` is " + why + ". So " + root + " holds nothing until it is assigned"}
			if pr.how == howPart {
				d.Notes[0] += ", and a part of it cannot be stored before the whole"
			}
			break
		}
	}
	where := " a value where it is declared"
	if T.IsChan(local.Type) {
		d.Notes[0] += ". In Go it would be a nil channel, on which every send and every receive waits for ever"
		made := T.String(local.Type)
		if T.Kind(local.Type) == types.KindChan {
			made = "chan " + T.String(T.Elem(local.Type))
		}
		where += ", as in `" + local.Name + " := make(" + made + ")`"
	}
	if maybe {
		d.Notes = append(d.Notes, "the compiler follows every way through the function, and one that leaves "+root+" without a value is enough")
	}
	captured, loop := false, false
	for _, block := range c.f.Blocks {
		for _, s := range block.Stmts {
			if s.Kind == mir.StmtAssign && s.Rv == mir.RvClosure && s.Span.Start <= pr.span.Start && pr.span.End <= s.Span.End {
				captured = true
				loop = loop || (int(s.Func) < len(c.p.Funcs) && c.p.Funcs[s.Func].Loop)
			}
		}
	}
	if captured && pr.how == howRead && !result {
		// The use is a function literal that captures the variable, which it may
		// only assign: the literal borrows it where it is written.
		d.Message = root + " is captured by a function literal before it has a value"
		d.Primary.Text = "the function literal uses " + root + " here, and " + root + " has no value yet"
		d.Notes = append(d.Notes, "a function literal borrows the variables it uses where it is written, also one that it only assigns: the variable has to hold a value there")
		d.Help = []string{"give " + root + where + ", or let the function literal return the value and assign " + root + " from the call"}
		if loop {
			d.Message = root + " is used by the body of a loop over a function before it has a value"
			d.Primary.Text = "the body of the loop uses " + root + " here, and " + root + " has no value yet"
			d.Notes[len(d.Notes)-1] = "the body of a loop over a function borrows the variables it uses for the whole loop, also one that it only assigns: the variable has to hold a value where the loop starts"
			d.Help = []string{"give " + root + where}
		}
		return d
	}
	switch {
	case pr.how == howPart:
		d.Help = []string{"give " + root + " a whole value first, with every part in it: `" + local.Name + " = " + T.String(local.Type) + "{...}`"}
	case result && captured && loop && pr.how == howRead && local.Name != "_":
		// The body of a loop assigns a result that holds nothing where the loop starts.
		d.Message = root + " is used by the body of a loop over a function before it has a value"
		d.Primary.Text = "the body of the loop uses " + root + " here, and " + root + " has no value where the loop starts"
		d.Notes = append(d.Notes, "the body of a loop over a function borrows the variables it uses for the whole loop, also one that it only assigns: the variable has to hold a value where the loop starts")
		d.Help = []string{"name the value where the body returns, as in `return " + T.String(local.Type) + "{...}`, or assign " + root + " before the loop"}
	case result && local.Name == "_":
		d.Help = []string{"give the value in every `return`, or give the result a name: nothing can be assigned to `_`"}
	case result:
		d.Help = []string{"assign " + root + " on every way to a `return`, or name the value there: `return ...`"}
	default:
		d.Help = []string{"assign " + root + " on every way that leads here, or give it" + where}
	}
	return d
}

// shownIn returns, for each package of the program, the name that the file of a
// function writes a type of it with: the name the file imports the package under, and
// the name of the package where the file does not import it.
func shownIn(p mir.Program, f mir.Func) []string {
	all := p.Types.Packages()
	names := make([]string, len(all))
	copy(names, all)
	if f.File < 0 || int(f.File) >= len(p.Files) {
		return names
	}
	for _, im := range p.Files[f.File].Imports {
		if im.Pkg >= 0 && int(im.Pkg) < len(names) && im.Name != "_" {
			names[im.Pkg] = im.Name
		}
	}
	return names
}
