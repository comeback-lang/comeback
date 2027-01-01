package own

import (
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/types"
)

// What the analysis of borrows found, in the words of the program.

// borrowed reports every use of a place that a borrow in use forbids.
func (c *checker) borrowed() {
	ls := borrows(c.p, c.f)
	ls.asOne = c.asOne
	found := ls.check(c.names)
	ls.undoing(func(x clash) {
		if use, is := c.usedBehind[lateResult{body: c.at, param: c.f.CapturedAs(x.user)}]; is {
			x.use = use
			found = append(found, x)
		}
	})
	// One statement of the program is several of MIR: the check of an index reads the
	// length before the element is written. One message for a line that breaks one
	// loan, and it speaks of the access that changes the most.
	kept := []clash{}
	keys := []string{}
	for _, x := range found {
		key := strconv.Itoa(x.kind) + " " + strconv.Itoa(int(x.loan)) + " " + strconv.Itoa(c.p.File.LineOf(x.acc.span.Start))
		if x.kind == clashLoan || x.kind == clashRanged {
			key += " " + strconv.Itoa(int(x.acc.place.Root)) + " " + strconv.FormatBool(x.acc.place.Global)
		}
		at := -1
		for i, k := range keys {
			if k == key {
				at = i
			}
		}
		switch {
		case at < 0:
			kept = append(kept, x)
			keys = append(keys, key)
		case x.acc.how == accFree && kept[at].acc.how != accFree && c.unnamed(x.acc.place):
			// A value that no variable holds, freed where its statement ends while a
			// borrow of it is in use: in a loop the next turn also fills the
			// temporary again, which says the same thing in words about the compiler.
			kept[at] = x
		case x.acc.how == accFree && kept[at].acc.how != accFree && c.declaredAt(kept[at].acc):
			// A turn of a loop that is written on one line declares a variable and ends it: the end is what
			// the borrow outlives, and the next turn declares the variable again.
			kept[at] = x
		case kept[at].acc.how == accFree && c.unnamed(kept[at].acc.place):
		case x.acc.how.changes() && !kept[at].acc.how.changes():
			kept[at] = x
		case x.acc.how == accBorrow && kept[at].acc.how == accRead:
			// A borrow for reading of an element, after the read of the length that
			// the check of its index makes: the borrow is what the program wrote.
			kept[at] = x
		}
	}
	// A loan that outlives its variable is reported where the variable is freed. When
	// the variable is one that a loop declares, the declaration is reached again with
	// the loan of the turn before still in use, which says the same thing less well.
	// So is the interface value made again that a call was given for a value which no variable holds.
	outlived, unheld := map[int32]bool{}, map[source.Span]bool{}
	for _, x := range kept {
		if x.kind == clashLoan && x.acc.how == accFree {
			outlived[x.loan] = true
			unheld[ls.list[x.loan].span] = c.unnamed(x.acc.place)
		}
	}
	// A deferred call that uses a borrow which a loop makes anew in every turn: the
	// statement that makes the borrow is reached again while the call has the one of
	// the turn before. What else the loop does to the value in the meantime follows
	// from that one mistake, and is said only if the mistake itself is not.
	// The view that the borrow was made of ends with the turn as the borrow does, and is
	// not told beside it.
	turned := map[int32]bool{}
	turn := func(x clash) bool {
		if ls.seated(x.loan) || ls.list[x.loan].led {
			return false // or a borrow of the function around the loop, which the body gives another place
		}
		return x.acc.span == ls.list[x.loan].span || (x.again && !x.acc.place.Global && c.placedOnce(x.acc.place.Root))
	}
	for _, x := range kept {
		if x.kind == clashLoan && x.user >= 0 && c.isDeferHolder(x.user) && turn(x) {
			turned[x.user] = true
		}
	}
	before := len(c.diags)
	follows := []clash{}
	// A statement whose operands overlap has one message for it: a function value
	// among them that is used there, and holds what another operand borrows, is that
	// same mistake.
	paired := map[[2]int32]bool{}
	for _, x := range kept {
		if x.kind == clashPair {
			paired[[2]int32{x.block, x.stmt}] = true
		}
	}
	// What one deferred call does to a value that another one was lent is said in
	// those words, and not again as a loan that the access breaks.
	type spot struct{ at, lent source.Span }
	deferred := map[spot]bool{}
	for _, x := range kept {
		if x.kind == clashDeferred {
			deferred[spot{x.acc.span, ls.list[x.loan].span}] = true
		}
	}
	// What leaves the function and is gone when it returns is told once, by what it leaves
	// with, and not again by the end of the storage.
	left, given := map[int32]bool{}, map[[3]int32]bool{}
	// What the body of a loop gives a view of the function around it is told of once, and not again where
	// the view is given a value that is made of the one it has.
	led := map[[2]int32]bool{}
	// A view that is given a borrow of itself is changed while it is borrowed, and that is
	// the one mistake. So is what is done to the view later, while it borrows from itself, and
	// what an `append` does to the slice that is given the view. What the body of a loop gives away
	// moves where a turn of it ends too, back to the function around the loop.
	itself, selves := map[source.Span]bool{}, map[[2]int32]bool{}
	strange := map[source.Span]bool{}
	foreign := []source.Span{}
	for _, x := range kept {
		if x.kind == clashForeign {
			foreign = append(foreign, ls.list[x.loan].span)
			left[x.loan] = true
			strange[ls.list[x.loan].span] = strange[ls.list[x.loan].span] || !x.returned
			if x.self {
				itself[x.acc.span] = true
				selves[[2]int32{x.loan, x.user}] = true
			}
		}
	}
	results := c.lateResults(kept)
	// What the body of a loop does to what a view borrowed is told of that view, and not again of
	// the one that is given its value.
	broken := map[int32]bool{}
	for _, x := range kept {
		broken[x.loan] = broken[x.loan] || x.kind == clashLoan && !x.led
	}
	// A borrow that an argument of a call lends, and that a later one gives another place: that place may be the
	// same as before, or lie in it, and it may hold what the call is lent besides, which is no second mistake.
	elsewhere := map[source.Span]bool{}
	for _, x := range kept {
		if x.kind != clashLoan {
			continue
		}
		if l := ls.list[x.loan]; l.holder >= 0 && int(l.holder) < len(c.f.Locals) && c.f.Locals[l.holder].Lent && c.ledElsewhere(x, l) {
			elsewhere[x.acc.span] = true
		}
	}
	// A borrow that the body of a loop gives another place, while the literal that is looped over writes through it, is lent
	// to both by the call that the loop is, to the body in a slot: that is the same mistake. What another variable borrows
	// through it, or the body writes itself, is one of its own.
	ranged := map[[2]int32]bool{}
	for _, x := range kept {
		if x.kind == clashRanged {
			ranged[[2]int32{x.block, x.acc.place.Root}] = true
		}
	}
	for _, x := range kept {
		if x.kind == clashLoan && int(x.stmt) == len(c.f.Blocks[x.block].Stmts) && !x.acc.place.Global && ranged[[2]int32{x.block, x.acc.place.Root}] {
			if l := ls.list[x.loan]; l.via == viaBorrow && x.user >= 0 && c.f.Locals[x.user].Kind == mir.LocalTemp {
				continue
			}
		}
		if x.kind == clashLoan && !c.ledElsewhere(x, ls.list[x.loan]) {
			if made := ls.list[x.loan].span; elsewhere[x.acc.span] || elsewhere[made] && x.acc.span.Start <= made.Start && made.End <= x.acc.span.End {
				continue
			}
		}
		if x.kind == clashLoan && (itself[x.acc.span] || selves[[2]int32{x.loan, x.user}]) || x.led && broken[x.before-1] {
			continue
		}
		if x.kind == clashLoan && strange[ls.list[x.loan].span] && x.acc.span == ls.list[x.loan].span {
			continue // what a view may not be given at all, beside itself
		}
		if at, is := results[x.user]; is && x.kind == clashLoan {
			c.onResult[len(c.diags)] = at
		} else if x.kind == clashLoan && x.atReturn && !c.f.Loop {
			c.onResult[len(c.diags)] = lateResult{call: x.acc.span}
		}
		if x.kind == clashLoan && left[x.loan] && (x.acc.how == accFree || x.acc.how == accMove && c.handedBack(x.acc.place)) {
			continue
		}
		if x.kind == clashLoan && deferred[spot{x.acc.span, ls.list[x.loan].span}] {
			continue
		}
		if x.kind == clashLoan && paired[[2]int32{x.block, x.stmt}] {
			if h := ls.list[x.loan].holder; h >= 0 && int(h) < len(c.f.Locals) && c.p.Types.Under(c.f.Locals[h].Type) == types.KindFunc {
				continue
			}
		}
		if x.kind == clashLoan && outlived[x.loan] && x.acc.how != accFree && c.declaredAt(x.acc) {
			continue
		}
		if x.kind == clashLoan && x.user >= 0 && x.acc.how != accFree && (turned[x.user] && !turn(x) || outlived[x.loan] && c.isDeferHolder(x.user)) {
			follows = append(follows, x)
			continue
		}
		if x.kind == clashLoan && x.acc.how == accFree && c.unnamed(x.acc.place) {
			// The slice for the values of a `...` parameter ends with what was made to stand in it, which
			// is one mistake; and what the function may not return of these values is told as that.
			made, again := c.intoGathered(x.acc.place.Root), false
			for _, y := range kept {
				again = again || made && y.kind == clashLoan && y.acc.how == accFree && c.gathered(y.acc.place) != types.Invalid
			}
			if made || c.gathered(x.acc.place) != types.Invalid {
				for _, at := range foreign {
					again = again || around(ls.list[x.loan].span, at)
				}
			}
			if again {
				follows = append(follows, x)
				continue
			}
		}
		if x.kind == clashLoan && x.acc.how == accFree && c.unnamed(x.acc.place) && c.toldWith(ls, kept, x) {
			follows = append(follows, x)
			continue
		}
		if x.kind == clashLoan && x.acc.how == accFree && c.panicEnds(x) {
			// The variable ends where the turn does, and where a panic leaves the body: that is one mistake.
			ends := false
			for _, y := range kept {
				ends = ends || y.kind == clashLoan && y.loan == x.loan && y.acc.how == accFree && !c.panicEnds(y)
			}
			if ends {
				follows = append(follows, x)
				continue
			}
		}
		if x.kind == clashLoan && x.acc.how == accFree && c.unnamed(x.acc.place) {
			// An interface value that is made for a call, and the variable that it shows: where both end
			// too early, the variable is the one that the program can do something about.
			if at, shown := c.shownIn(ls.list[x.loan]); shown {
				named := false
				for _, y := range kept {
					named = named || y.kind == clashLoan && y.acc.how == accFree && ls.list[y.loan].span == at && !c.unnamed(y.acc.place)
				}
				if named {
					follows = append(follows, x)
					continue
				}
			}
		}
		if x.kind == clashLoan && x.acc.how == accWrite {
			if at, shown := c.shownIn(ls.list[x.loan]); shown && unheld[at] {
				follows = append(follows, x)
				continue
			}
		}
		if x.kind == clashLoan && x.acc.captured && c.f.Locals[ls.list[x.loan].holder].Lent && ls.sameCall(ls.list[x.loan].holder, x) {
			// A function literal among the later arguments of a call, which captures
			// what an earlier argument lends: making the function value changes
			// nothing, and what the call may do with the two has its own message.
			// One that is an argument of a call inside of that argument has run by then.
			continue
		}
		switch x.kind {
		case clashLoan:
			c.breaks(ls, x)
		case clashPair:
			c.overlap(ls, x)
		case clashNamed:
			c.lentNamed(x)
		case clashRanged:
			c.ledWhileRanged(x)
		case clashDeferred:
			c.deferredClash(ls, x)
		case clashForeign:
			if !x.returned && ls.behindLed(x.loan) {
				// Told where it is given, and once more at the end of a turn only if it was not.
				at, again := [3]int32{x.block, x.stmt, -1}, false
				for _, y := range kept {
					again = again || y.kind == clashForeign && y.loan == x.loan && y.user == x.user && int(y.stmt) < len(c.f.Blocks[y.block].Stmts)
				}
				if atEnd := int(x.stmt) == len(c.f.Blocks[x.block].Stmts); given[at] || atEnd && (again || led[[2]int32{x.loan, x.user}]) {
					continue
				}
				given[at], led[[2]int32{x.loan, x.user}] = true, true
				c.takenFromBehind(ls, x)
				continue
			}
			if !x.returned && ls.slot(x.user) {
				c.strayed(ls, x)
				continue
			}
			if !x.returned && x.user >= 0 && c.f.Locals[x.user].Out {
				c.returnedInLoop(x, ls.list[x.loan])
				continue
			}
			if !x.returned && x.user >= 0 && c.p.LedView(c.f, x.user) {
				if again := [2]int32{x.loan, x.user}; led[again] {
					continue
				} else {
					led[again] = true
				}
			}
			// Two views that are exchanged are each given what the other borrows, by the
			// one statement.
			at := [3]int32{x.block, x.stmt, -1}
			if x.returned {
				at[2] = x.nth
			}
			if !given[at] {
				given[at] = true
				c.handedOut(ls, x)
			}
		}
	}
	if len(c.diags) == before {
		// Nothing was said: what was left out is said after all.
		for _, x := range follows {
			c.breaks(ls, x)
		}
	}
}

// declaredAt reports whether an access is the declaration of the variable that it is of.
func (c *checker) declaredAt(a access) bool {
	if a.place.Global || len(a.place.Proj) != 0 {
		return false
	}
	v := c.f.Locals[a.place.Root]
	return v.Name != "" && a.span == v.Span
}

// unnamed reports whether a place is a whole temporary of the compiler: a value that
// no variable of the program holds.
func (c *checker) unnamed(place mir.Place) bool {
	return !place.Global && len(place.Proj) == 0 && c.f.Locals[place.Root].Name == ""
}

// gathered returns the type of the values, where a place is the array that stands for the slice
// which a call makes for its `...` parameter, and the invalid type for any other place.
func (c *checker) gathered(place mir.Place) types.Type {
	T := c.p.Types
	if !c.unnamed(place) || c.f.Locals[place.Root].Kind != mir.LocalTemp || T.Under(c.f.Locals[place.Root].Type) != types.KindArray {
		return types.Invalid
	}
	for _, block := range c.f.Blocks {
		for _, s := range block.Stmts {
			if s.Kind == mir.StmtAssign && s.Rv == mir.RvWindow && !s.Base.Global && s.Base.Root == place.Root && len(s.Base.Proj) == 0 {
				return T.Elem(T.Underlying(c.f.Locals[place.Root].Type))
			}
		}
	}
	return types.Invalid
}

// intoGathered reports whether a local is one of the values that stand in such an array, or what an
// interface value or an optional among them was made of.
func (c *checker) intoGathered(local int32) bool {
	has := func(o mir.Operand) bool {
		return o.Reads() && !o.Place.Global && o.Place.Root == local
	}
	for _, block := range c.f.Blocks {
		for _, s := range block.Stmts {
			if s.Kind != mir.StmtAssign || s.Dest.Global || s.Dest.Root == local || s.Rv != mir.RvBuild && s.Rv != mir.RvInterface {
				continue
			}
			found := has(s.A)
			for _, arg := range s.Args {
				found = found || has(arg)
			}
			if found && (mir.Gathers(c.p, c.f, s.Dest) >= 0 || c.f.Locals[s.Dest.Root].Dependent && c.f.Locals[s.Dest.Root].Kind == mir.LocalTemp && c.intoGathered(s.Dest.Root)) {
				return true
			}
		}
	}
	return false
}

// toldWith reports whether a value that no variable holds ends too early together with another one, whose message
// says what can be done about both: a value that is shown by an interface value which ends as well, and the slice
// for the values of a `...` parameter where what the call returns is a value of its own.
func (c *checker) toldWith(ls loans, kept []clash, x clash) bool {
	slice := c.gathered(x.acc.place) != types.Invalid
	for _, y := range kept {
		if y.kind != clashLoan || y.acc.how != accFree || !c.unnamed(y.acc.place) || y.acc.place.Root == x.acc.place.Root {
			continue
		}
		if slice && y.use == x.use && ls.list[y.loan].span == ls.list[x.loan].span && c.gathered(y.acc.place) == types.Invalid && !c.intoGathered(y.acc.place.Root) {
			return true
		}
		if as, _ := c.shownBy(x.acc.place.Root); !slice && as == y.acc.place.Root {
			return true
		}
	}
	return false
}

// shownBy returns the interface value that is lent what a local holds, for a call, and -1 where there is none. copied
// is the variable, or the part of one, that the local has a copy of, and empty where it has none.
func (c *checker) shownBy(local int32) (as int32, copied string) {
	as = -1
	for _, block := range c.f.Blocks {
		for _, s := range block.Stmts {
			if s.Kind != mir.StmtAssign || s.Dest.Global || len(s.Dest.Proj) > 0 {
				continue
			}
			if s.Rv == mir.RvInterface && s.Flag && s.A.Reads() && !s.A.Place.Global && s.A.Place.Root == local {
				as = s.Dest.Root
			}
			if s.Rv == mir.RvUse && s.Dest.Root == local && s.A.Kind == mir.OperandCopy {
				if name, named := c.variable(s.A.Place); named {
					copied = name
					if at := s.A.Place.Proj; len(at) > 0 && at[len(at)-1].Kind == mir.ProjIndex {
						copied = c.text(pick(s.A, s.Span))
					}
				}
			}
		}
	}
	return as, copied
}

// gatheredGone gives a message its words where what ends too early is the slice that a call makes
// for its `...` parameter: elem is the type of the values, and maker the variable that borrows.
// used is the label on the last use of the borrow.
func (c *checker) gatheredGone(d *diag.Diagnostic, used *diag.Label, x clash, elem types.Type, maker string, deferred bool) {
	until, where := "as long as the borrow of it", "a slice"
	d.Primary.Text = "what this call returns borrows from that slice"
	if maker != "" {
		d.Primary.Text = "`" + maker + "` borrows from that slice here"
	}
	if deferred {
		until, where = "until the function returns, where a deferred call uses it", "in the outermost block of the function a slice"
		d.Primary.Text = "a deferred call is lent a part of that slice here, and the call runs when the function returns"
	}
	d.Message = "the slice that the call makes for its `...` parameter does not live " + until
	d.Related[0].Text = "the slice is gone here, where the statement ends"
	d.Notes = []string{gatheredNote}
	own := c.gatheredOwn(where, elem)
	d.Help = []string{own, keepOwned}
	if deferred {
		d.Help = []string{deferCalls, "or " + own}
	}
	if x.atReturn || c.returnsAt(x.use) {
		d.Related = []diag.Label{}
		used.Text = "it is returned here, and the slice is gone then"
		d.Help = []string{"return a value that owns what it holds: a slice, or a struct that is no `view struct`"}
	}
}

// gatheredNote says what such a slice is.
const gatheredNote = "the values for a `...` parameter are lent to the function in a slice that is made for the call: what the function returns may refer to it until the statement ends, or the loop that ranges over the result"

// copiedNote says why a value of a copy type is gone before the variable that it was copied from.
const copiedNote = "a value of a copy type, as a number or a string is one, is copied where an interface value is made of it, and the copy is there until its statement ends"

// gatheredOwn returns the help that puts a slice of the program in place of the one that a call makes. where says where it
// is declared.
func (c *checker) gatheredOwn(where string, elem types.Type) string {
	T := c.p.Types
	each := T.String(elem)
	if T.Kind(elem) == types.KindOptional {
		each = "(" + each + ")" // `[]int?` is an optional slice
	}
	own := "declare " + where + " that lives as long, `list := []" + each + "{...}`, and pass it with `...` behind it: `list...`"
	if !T.IsCopy(elem) {
		own += ". Such a slice owns its elements, so it takes the values over"
	}
	return own
}

// returnsAt reports whether a span is that of a `return` statement.
func (c *checker) returnsAt(span source.Span) bool {
	rest, is := strings.CutPrefix(c.p.File.Slice(span), "return")
	return is && (rest == "" || strings.ContainsAny(rest[:1], " \t\n(;"))
}

// text returns what the program wrote at a span, when that is short enough to quote.
func (c *checker) text(span source.Span) string {
	if span.End <= span.Start {
		return ""
	}
	text := c.p.File.Slice(span)
	if len(text) > 40 || strings.Contains(text, "\n") {
		return ""
	}
	return text
}

// asWritten returns the name of a place that stands at a span without the `*` in front, where the
// program left that out: a loop and the builtins that only read are given what a shared value
// leads to by its name alone.
func (c *checker) asWritten(name string, place mir.Place, span source.Span) string {
	n := len(place.Proj)
	if n == 0 || place.Proj[n-1].Kind != mir.ProjShared || strings.Contains(c.p.File.Slice(span), name) {
		return name
	}
	return strings.TrimPrefix(name, "*")
}

// elementText returns a place that lies in an element of a slice or an array as the program writes it, indices and all, and
// nothing for any other place, or where the text at the span is not that of the place alone.
func (c *checker) elementText(place mir.Place, span source.Span) string {
	inside := false
	for _, step := range place.Proj {
		inside = inside || step.Kind == mir.ProjIndex
	}
	name, named := c.variable(mir.Place{Root: place.Root, Global: place.Global})
	text := strings.TrimPrefix(c.text(span), "&")
	if !inside || !named || !strings.HasPrefix(text, name) || strings.ContainsAny(text, " (") {
		return ""
	}
	return "`" + text + "`"
}

// variable returns the name of a place for a message about borrows: the variable and
// the fields that lead to the part in question. An element is named by its slice, and
// what a pointer owns by the pointer, since a borrow of one holds the other. ok is
// false for a place in a temporary of the compiler.
func (c *checker) variable(place mir.Place) (string, bool) {
	if place.Global {
		name := c.p.Shown(c.p.Globals[place.Root].Name, c.f)
		return c.fields(name, c.p.Globals[place.Root].Type, place), true
	}
	local := c.f.Locals[place.Root]
	if local.Name == "" {
		if name := c.carrierOf(place.Root); name != "" && len(place.Proj) == 0 {
			return name, true
		}
		return "", false
	}
	return c.fields(local.Name, local.Type, place), true
}

// carrierOf returns the name of the variable that stands for an owner without a name:
// a variable that holds a function value which borrows is two locals, the owner of
// the value and its carrier, and the program knows both by the name of the carrier
// (see mir.Func.Carrier). Empty for every other local.
func (c *checker) carrierOf(owner int32) string {
	if l := c.f.Locals[owner]; !l.Carried || l.Kind != mir.LocalTemp {
		return ""
	}
	carrier, before := int32(-1), int32(-1)
	for _, block := range c.f.Blocks {
		for _, s := range block.Stmts {
			if s.Kind != mir.StmtAssign || s.Dest.Global || len(s.Dest.Proj) != 0 {
				continue
			}
			if s.Rv == mir.RvUse && s.Dest.Root == owner && s.A.Kind == mir.OperandMove && !s.A.Place.Global && len(s.A.Place.Proj) == 0 {
				before = s.A.Place.Root // a call used the variable up, and this is what it left with
			}
			switch {
			case s.Rv == mir.RvClosure && len(s.Args) > 0 && int(s.Func) >= 0 && int(s.Func) < len(c.p.Funcs) && c.p.Funcs[s.Func].Carrier:
				if o := s.Args[0]; o.Kind == mir.OperandCopy && !o.Place.Global && o.Place.Root == owner {
					carrier = s.Dest.Root
				}
			case s.Rv == mir.RvUse && carrier >= 0 && s.A.Kind == mir.OperandCopy && !s.A.Place.Global && s.A.Place.Root == carrier && len(s.A.Place.Proj) == 0:
				if name := c.f.Locals[s.Dest.Root].Name; name != "" {
					return name
				}
			}
		}
	}
	if before >= 0 && before != owner {
		return c.carrierOf(before)
	}
	return ""
}

// part returns the name of a place as `variable` gives it, with the fields of what a
// pointer owns too, as the program writes them: `p.a` for a field that is reached
// through the pointer `p`. The rule on the arguments of one call holds such a part
// apart from the other fields, so its messages name the part. ok is false for a place
// in a temporary of the compiler.
func (c *checker) part(place mir.Place) (string, bool) {
	T := c.p.Types
	name, t := "", types.Invalid
	if place.Global {
		name, t = c.p.Shown(c.p.Globals[place.Root].Name, c.f), c.p.Globals[place.Root].Type
	} else {
		name, t = c.f.Locals[place.Root].Name, c.f.Locals[place.Root].Type
		if name == "" {
			return "", false
		}
	}
	for i, step := range place.Proj {
		switch {
		case step.Kind == mir.ProjDeref && T.Under(t) == types.KindPointer, step.Kind == mir.ProjShared:
			if i == len(place.Proj)-1 {
				name = "*" + name
			}
		case step.Kind == mir.ProjField && T.IsCell(t):
			// What a cell holds has no name of its own: the cell is named.
			return name, true
		case step.Kind == mir.ProjField && T.Under(t) == types.KindStruct:
			name += "." + T.Field(T.Underlying(t), int(step.Field)).Name
		default:
			return name, true
		}
		t = mir.Step(T, t, step)
	}
	return name, true
}

// fields adds to a name the fields a place goes through before its first step of
// another kind.
func (c *checker) fields(name string, t types.Type, place mir.Place) string {
	T := c.p.Types
	for _, step := range place.Proj {
		if step.Kind != mir.ProjField || T.Under(t) != types.KindStruct || T.IsCell(t) {
			break
		}
		name += "." + T.Field(T.Underlying(t), int(step.Field)).Name
		t = mir.Step(T, t, step)
	}
	return name
}

// quoted returns how a message calls the place of an access: by its name, by what the
// program wrote there, or as "this value".
func (c *checker) quoted(place mir.Place, span source.Span) string {
	if name, ok := c.variable(place); ok {
		return "`" + name + "`"
	}
	if name := c.foundAs(place); name != "" {
		return "`" + name + "`"
	}
	if text := c.text(span); text != "" {
		return "`" + text + "`"
	}
	return "this value"
}

// foundAs returns the variable that stands for an interface value which a type assertion or a type switch
// found, as `r` does in `switch r := &x.(type)` and in `if r := &x.(Shape)`, where a place is that value, and
// nothing for any other place.
func (c *checker) foundAs(place mir.Place) string {
	if place.Global || len(place.Proj) > 0 || !madeFor(c.p, c.f, place) {
		return ""
	}
	for _, block := range c.f.Blocks {
		for _, s := range block.Stmts {
			if s.Kind == mir.StmtBorrow && !s.Dest.Global && !s.Base.Global && s.Base.Root == place.Root && len(s.Base.Proj) == 0 {
				return c.f.Locals[s.Dest.Root].Name
			}
		}
	}
	return ""
}

// oneCall reports whether one call of the function holds two spans: both are among
// its operands. A `defer` statement holds the operands of the call that it defers, and
// what `swap` and `replace` are given is held by a statement of their own.
func (c *checker) oneCall(a source.Span, b source.Span) bool {
	for _, block := range c.f.Blocks {
		for _, s := range block.Stmts {
			holds := s.Kind == mir.StmtSwap || (s.Kind == mir.StmtAssign && (s.Rv == mir.RvDefer || s.Rv == mir.RvReplace))
			if holds && s.Span.Start <= a.Start && a.End <= s.Span.End && s.Span.Start <= b.Start && b.End <= s.Span.End {
				return true
			}
		}
		t := block.Term
		if t.Kind != mir.TermCall && t.Kind != mir.TermCallMethod && t.Kind != mir.TermCallValue || !givenSome(t) {
			continue
		}
		if t.Span.Start <= a.Start && a.End <= t.Span.End && t.Span.Start <= b.Start && b.End <= t.Span.End {
			return true
		}
	}
	return false
}

// givenSome reports whether a call is given more than constants. The call that reports a broken rule of a loop over a
// function is not, and has the span of the loop.
func givenSome(t mir.Term) bool {
	some := t.Kind != mir.TermCall
	for _, arg := range t.Args {
		some = some || arg.Value.Reads()
	}
	return some
}

// operands reports whether two spans stand in what one call is given, where no other call has
// either of them.
func (c *checker) operands(a source.Span, b source.Span) bool {
	if b.Start < a.End && a.Start < b.End {
		return false // one is a part of the other
	}
	whole := source.Span{}
	for pass := 0; pass < 2; pass++ {
		for _, block := range c.f.Blocks {
			t := block.Term
			if t.Kind != mir.TermCall && t.Kind != mir.TermCallMethod && t.Kind != mir.TermCallValue || around(t.Span, c.f.Span) {
				continue // or one that cb makes for the whole of the body of a loop
			}
			switch first, second := around(t.Span, a), around(t.Span, b); {
			case pass == 0 && first && second && (whole.End == whole.Start || around(whole, t.Span)):
				whole = t.Span
			case pass == 1 && first != second && around(whole, t.Span):
				return false
			}
		}
	}
	return whole.End > whole.Start
}

// comesRound reports whether a loop leads from a block of the function back to it.
func (c *checker) comesRound(block int32) bool {
	seen := make([]bool, len(c.f.Blocks))
	list := []int32{block}
	for i := 0; i < len(list); i++ {
		for _, next := range succs(c.f.Blocks[list[i]].Term) {
			if next == block {
				return true
			}
			if !seen[next] {
				seen[next] = true
				list = append(list, next)
			}
		}
	}
	return false
}

// did says what an access does, after the name of its place.
func did(how accessKind) string {
	switch how {
	case accRead:
		return "is read"
	case accLend:
		return "is lent for reading"
	case accBorrow:
		return "is borrowed"
	case accWrite:
		return "is changed"
	case accMove:
		return "is moved"
	case accLendMut:
		return "is lent for writing"
	case accBorrowMut:
		return "is borrowed for writing"
	}
	return "is freed"
}

// walked says what a range loop walks: a slice or a map.
func (c *checker) walked(place mir.Place) string {
	if c.p.Types.Under(mir.PlaceType(c.p, c.f, place)) == types.KindMap {
		return "map"
	}
	return "slice"
}

// done says what an access does to its place, for a message.
func done(a access) string {
	switch {
	case a.captured && a.how == accBorrowMut:
		return "is captured by a function literal that writes it"
	case a.captured:
		return "is captured by a function literal"
	}
	return did(a.how)
}

// breaks reports an access that a loan in use forbids.
func (c *checker) breaks(ls loans, x clash) {
	l := ls.list[x.loan]
	if at, shown := c.shownIn(l); shown && around(l.span, at) {
		l.span = at // the argument, and not the call that lent it on
	}
	what := c.quoted(x.acc.place, x.acc.span)
	lent := c.quoted(l.place, l.span)
	// The borrow is named by the variable that holds it where it is used again, and
	// where it is made by the variable it was made for.
	maker := c.makerOf(ls, l)
	holder := maker
	if x.user >= 0 {
		if name := c.madeFor(x.user); name != "" {
			holder = name
		}
	}
	if maker == "" {
		maker = holder
	}
	deferred := x.user >= 0 && c.isDeferHolder(x.user)
	if deferred && maker != "" {
		// The deferred call was given the borrow the loan was made for, or one that
		// was made from it: that one is what is still in use.
		names, _ := c.deferredBorrows(x.user)
		known := false
		for _, name := range names {
			known = known || name == maker
		}
		if !known && len(names) == 1 {
			holder = names[0]
		}
	}
	unwrapped := false
	if deferred && maker == "" && l.via == viaBorrow {
		// The borrow was made for a variable by a form that unwraps it, as
		// `u := &o or { ... }` or `switch v := &s.(type)`, and the deferred call was
		// given that variable.
		if names, all := c.deferredBorrows(x.user); all && len(names) == 1 {
			maker, holder, unwrapped = names[0], names[0], true
		}
	}
	if x.acc.how == accMove && !l.place.Global && len(l.place.Proj) == 0 && c.carrierOf(l.place.Root) != "" && x.use.End > x.use.Start {
		// The variable of a function value that borrows is used after the value was
		// moved out of it: the loan is that of the carrier, which stayed behind.
		name := "`" + c.carrierOf(l.place.Root) + "`"
		c.diags = append(c.diags, diag.Diagnostic{
			Code:    diag.UsedAfterMove,
			Message: name + " is used after it was moved",
			Primary: diag.Label{Span: x.use, Text: name + " holds no value here"},
			Related: []diag.Label{{Span: x.acc.span, Text: name + " is moved here"}},
			Notes:   []string{"a function value is a move type: each value has one owner, and a value that is moved is no longer where it was"},
			Help:    []string{"every call of the function that returned the value makes a new one: call it again here, or use the variable that the value went to"},
		})
		return
	}
	if x.acc.how == accMove {
		if s, isStmt := ls.stmtAt(int(x.block), int(x.stmt)); isStmt && fills(c.f, s) {
			c.lentBeside(x, l, holder, deferred)
			return
		}
	}
	if s, isStmt := ls.stmtAt(int(x.block), int(x.stmt)); isStmt && x.acc.how == accWrite {
		if slot := c.backFromLoop(s); slot >= 0 && c.said["loop "+strconv.Itoa(int(slot))] {
			return // the borrow was in the way where the loop took the variable over
		}
	}
	if c.f.Locals[l.holder].Lent {
		c.heldForCall(x, l, what)
		return
	}
	if at, back, ok := c.handsOver(ls, x); ok && holder != "" && l.via == viaBorrow && !deferred {
		if key := "over " + strconv.Itoa(int(at)); !c.said[key] {
			c.said[key] = true
			c.goOn(x, l, at, what, maker, holder, back)
		}
		return
	}
	if loop, crossed := c.ledCrosswise(ls, l); crossed && holder != "" && !deferred {
		if key := "crosswise " + strconv.Itoa(loop); !c.said[key] {
			c.said[key] = true
			c.crosswise(x, l, loop, what, holder)
		}
		return
	}
	if l.kind == loanHold {
		if name, ok := c.part(l.place); ok {
			lent = "`" + c.asWritten(name, l.place, l.span) + "`" // also behind a pointer or a shared value: `s.cfg.hosts`
		}
		c.heldByLoop(ls, x, l, what, lent)
		return
	}
	if x.led {
		c.ledWhileKept(&ls, x, l, what)
		return
	}
	if l.via == viaDefer {
		c.heldByDefer(ls, x, l, what, lent)
		return
	}
	if x.user >= 0 && c.isDeferHolder(x.user) {
		key := "turn " + strconv.Itoa(int(x.user))
		if c.said[key] {
			// What a deferred call holds of a borrow that a loop makes was said.
			return
		}
		if x.acc.span == l.span && maker != "" && c.placedOnce(l.holder) {
			// The one statement that gives the borrow a place is its declaration,
			// which the loop reaches again. A borrow declared before the loop, and
			// given the same place again in it, is a second borrow of the place
			// while the deferred call of an earlier turn holds the first: the words
			// below say that.
			c.said[key] = true
			c.turnBorrowDeferred(ls, x, l, maker)
			return
		}
		if x.acc.span == l.span {
			c.said[key] = true
			c.againInLoop(ls, x, l, maker, what)
			return
		}
	}
	if holder == "" && x.acc.how != accMove && x.acc.how != accFree && (l.via == viaBorrow || l.via == viaResult) && c.operands(l.span, x.acc.span) {
		// Two operands of one call, which borrows that nobody named: neither of them comes
		// after the other for who wrote the call.
		other := access{place: l.place, cut: l.cut, span: l.span, how: accLend}
		if l.kind == loanExcl {
			other.how = accLendMut
		}
		x.other, x.beside = other, true
		switch x.acc.how {
		case accBorrow:
			x.acc.how = accLend
		case accBorrowMut:
			x.acc.how = accLendMut
		}
		c.overlap(ls, x)
		return
	}
	who, whose, it := "it is borrowed", "the borrow", "the borrow"
	if holder != "" {
		who, whose, it = "`"+holder+"` borrows from it", "`"+holder+"`", "`"+holder+"`"
	}
	d := diag.Diagnostic{}
	made := diag.Label{Span: l.span, Text: lent + " is borrowed here"}
	if maker != "" {
		made.Text = "`" + maker + "` borrows " + lent + " here"
		if what != lent && !(x.acc.how == accFree && c.unnamed(x.acc.place)) {
			made.Text = "`" + maker + "` borrows from " + what + " here"
		}
	}
	if l.kind == loanExcl {
		made.Text += ", to write through it"
		who += " for writing"
		if holder == "" {
			who = "it is borrowed for writing"
		}
	}
	if deferred && holder == "" && l.via == viaBorrow {
		who = strings.Replace(who, "it is borrowed", "a deferred call holds it", 1)
	}
	if l.via == viaClosure {
		// A function literal that borrows what it captures, for as long as the
		// function value is used.
		made.Text = "the function literal uses " + lent + " here"
		if l.kind == loanExcl {
			made.Text = "the function literal writes " + lent + " here"
			if c.p.Types.Under(mir.PlaceType(c.p, c.f, l.place)) == types.KindFunc && c.called(l) {
				made.Text = "the function literal calls " + lent + " here"
			}
		}
		if holder == "" {
			who, whose, it = "a function literal captures it", "the function literal", "the function literal"
			if l.kind == loanExcl {
				who = "a function literal captures it for writing"
			}
		} else {
			who = "`" + holder + "` captures it"
			if l.kind == loanExcl {
				who += " for writing"
			}
		}
	}
	if l.via == viaMethod {
		// A method value that borrows its receiver, for as long as the function
		// value is used.
		made.Text = "the method value borrows " + lent + " here"
		if l.kind == loanExcl {
			made.Text = "the method value borrows " + lent + " here, and its method changes it"
		}
		of := "it"
		if steps := l.place.Proj; what != lent {
			of = lent
		} else if len(steps) > 0 && steps[len(steps)-1].Kind == mir.ProjIndex {
			of = "an element of it"
		} else if len(steps) > 0 {
			of = "a part of it"
		}
		if holder == "" {
			who, whose, it = "a method value holds "+of+" as its receiver", "the method value", "the method value"
		} else {
			who = "`" + holder + "` holds " + of + " as its receiver"
		}
		if l.kind == loanExcl {
			who += " for writing"
		}
	}
	if l.via == viaResult {
		// The function value that a function with `from` returned borrows what the
		// function was lent, for as long as the value is used.
		result := "the result of the call"
		if call := c.text(l.carrier); call != "" {
			result = "the result of `" + call + "`"
		}
		made.Text = result + " borrows " + lent + " here"
		if l.kind == loanExcl && !(l.lends && !ls.wrote[x.loan].found) {
			made.Text += ", to write through it"
		}
		if holder == "" {
			who, whose, it = result+" borrows from it", result, result
			if l.kind == loanExcl {
				who += " for writing"
			}
		}
	}
	if l.lends && what != lent {
		// `g.size` is changed while a place of `g` is lent: which place, only the
		// function that lent it knows.
		who = strings.Replace(who, " borrows from it", " borrows from "+lent, 1)
	}
	used := diag.Label{Span: x.use, Text: it + " is used here, after that"}
	if x.now {
		used.Text = it + " is used here, by the same statement"
	}
	// A use that stands before the access is reached again by a loop, in the next
	// turn, unless one call has both: an argument that was made before the access
	// and is used when the call is made.
	before := !deferred && !x.now && x.use.End > x.use.Start && x.use.End <= x.acc.span.Start
	runs, inBody := c.inLoopBody(x)
	looped := before && !c.oneCall(x.use, x.acc.span) && (inBody || c.comesRound(x.block))
	if before && !looped {
		used.Text = it + " is used here, by the same statement"
	}
	if looped {
		used.Text = it + " is used here again, in the next turn of the loop"
	}
	if runs && !inBody {
		used.Text = "the loop uses " + it + " here, and runs its body from inside that use"
	}
	other, kind := "value", "window"
	if x.again {
		other, kind = "place", "borrow"
	}
	switch x.behind {
	case mir.BehindKept:
		used.Text = it + " is captured here, and cb does not follow when it is called from there"
	case mir.BehindDone:
		used.Text = it + " is used here, by the body that gives " + what + " another " + other
	}
	if c.turnEnds(x.use) {
		used.Text = it + goesOn
	}
	if deferred {
		used.Text = "a deferred call uses " + it + " here, when the function returns"
		if unwrapped {
			for _, other := range ls.list {
				if other.via == viaDefer && !other.place.Global && c.f.Locals[other.place.Root].Name == holder {
					used.Span = other.span
					break
				}
			}
		}
		if x.unwinds {
			used.Text = "a deferred call uses " + it + " if this panics: the deferred calls run before the function is left"
		}
	}
	switch {
	case x.acc.how == accFree:
		d.Code = diag.BorrowOutlives
		d.Message = what + " does not live as long as the borrow of it"
		d.Primary = diag.Label{Span: l.span, Text: made.Text}
		d.Related = []diag.Label{{Span: x.acc.span, Text: what + " is freed here, where its scope ends"}}
		if c.panicEnds(x) {
			d.Related[0].Text = "where this panics, the body of the loop is left, and " + what + " ends with it"
		}
		used.Text = "and " + it + " is used here, after that"
		d.Notes = []string{"a borrow refers to a value where it is, so the value has to be there for as long as the borrow is used; a variable is freed where the block that declares it ends"}
		d.Help = []string{"declare " + what + " where " + whose + " is declared, so that it lives as long", keepOwned}
		if deferred {
			// The borrow is still in use when the function returns.
			used.Text = "and a deferred call uses " + it + " here, when the function returns"
			if c.panicEnds(x) {
				used.Text = "and a deferred call uses " + it + " after that, before the function is left"
			}
			d.Notes = append(d.Notes, "a deferred call runs when the function returns, and what it uses has to be there until then")
			d.Help = []string{"declare " + what + " in the outermost block of the function, so that it lives until the deferred call has run", deferOwned}
		}
		if _, named := c.variable(x.acc.place); named {
			if l.slot {
				d.Notes = append(d.Notes, c.windowNote(l)...)
				d.Help[0] = "lend the place that has the slice, as `rows[0]` is one, and not the window that " + what + " has"
				if c.p.Types.Under(mir.PlaceType(c.p, c.f, l.place)) == types.KindMap {
					d.Help[0] = "lend the place that has the map, and not the handle that " + what + " has"
				}
			}
			if at := x.acc.place; !at.Global && deferred && c.f.Locals[at.Root].Kind == mir.LocalTemp && c.f.Locals[at.Root].Carried {
				// A `once func` that borrows, which the deferred call will use up.
				d.Message = what + " does not live until the function returns, where a deferred call uses it"
				d.Primary.Text = what + " is given to a deferred call here, and the call runs when the function returns"
				used.Text = "the deferred call runs here"
				d.Notes = []string{"a deferred call runs when the function returns, and what it uses has to be there until then; a variable is freed where the block that declares it ends"}
				d.Help = []string{d.Help[0]}
			}
		} else {
			// A value the statement made, which no variable holds.
			d.Message = "a value that no variable holds does not live as long as the borrow of it"
			d.Related[0].Text = "the value is freed here, where its statement ends"
			d.Notes = []string{"a borrow refers to a value where it is, so the value has to be there for as long as the borrow is used; a value that no variable holds is freed when its statement ends"}
			d.Help = []string{"give the value a name where " + whose + " is declared, so that it lives as long", keepOwned}
			d.Notes = append(d.Notes, c.windowNote(l)...)
			if x.user >= 0 && c.isDeferHolder(x.user) {
				// The borrow is an argument of a deferred call, which runs when the
				// function returns.
				d.Message = "a value that no variable holds does not live until the function returns, where a deferred call uses it"
				d.Primary.Text = lent + " is lent to a deferred call here, and the call runs when the function returns"
				used.Text = "the deferred call runs here"
				d.Notes = []string{"a deferred call runs when the function returns, and what it is lent has to be there until then; a value that no variable holds is freed when its statement ends"}
				d.Help = []string{deferCloned, "or give the value a name in the outermost block of the function, and defer the call with that variable"}
				if at, shown := c.shownIn(l); shown {
					// An interface value made for a call in the body of a loop over a function. What it shows
					// may well live as long as the function around the loop, and it does not.
					as, of := "`"+c.p.Types.String(c.f.Locals[l.place.Root].Type)+"`", "its argument"
					d.Message = "the " + as + " that is made for a call"
					if text := c.text(at); text != "" {
						of = "`" + text + "`"
						d.Message = "the " + as + " that is made of " + of
					}
					if key := "shown " + strconv.Itoa(int(l.holder)) + " " + d.Message; of != "its argument" && c.said[key] {
						return // the same value, lent twice to one call
					} else {
						c.said[key] = true
					}
					d.Message += " does not live until the function returns, where a deferred call uses it"
					d.Primary = diag.Label{Span: at, Text: "a call is lent " + of + " as " + as + " here, and what it returns is lent to a deferred call"}
					d.Related[0].Text = "the " + as + " is gone here, where the turn of the loop ends"
					d.Notes = []string{"a deferred call runs when the function returns, and what it is lent has to be there until then; the body of a loop over a function is a function of its own, and an interface value that is made for a call in it is there until the turn ends, also where what it shows lives longer"}
					d.Help = []string{deferCalls}
				} else if at := x.acc.place; mir.ViewIn(c.p, c.f, at) >= 0 && c.p.Types.Kind(c.f.Locals[at.Root].Type) != types.KindParam {
					if key := "found " + strconv.Itoa(int(at.Root)) + " " + strconv.Itoa(int(x.user)); c.said[key] {
						return // the same value, lent twice to one call
					} else {
						c.said[key] = true
					}
					c.foundGone(&ls, &d, x)
				}
			}
			if as, copied := c.shownBy(x.acc.place.Root); as >= 0 && copied != "" && c.text(l.span) == copied {
				// A number, a string or another value of a copy type, which the program sees as the variable.
				into := "`var shown " + c.p.Types.String(c.f.Locals[as].Type) + " = " + copied + "`"
				d.Message = "the copy of `" + copied + "` that is made for a call does not live as long as the borrow of it"
				d.Related[0].Text = "the copy is gone here, where its statement ends"
				d.Notes = []string{copiedNote}
				if x.user >= 0 && c.isDeferHolder(x.user) {
					d.Message = "the copy of `" + copied + "` that is made for a call does not live until the function returns, where a deferred call uses it"
					d.Help = []string{deferCalls, "or give the interface value a name in the outermost block of the function, " + into + ", and use that"}
				} else {
					d.Help[0] = "give the interface value a name where " + whose + " is declared, so that it lives as long: " + into + ", and use `shown`"
				}
			}
			if x.acc.window {
				// A window that something refers to stays as long as one with a name.
				until, block := "as long as the borrow of it", "the block that declares "+whose
				if deferred || x.user >= 0 && c.isDeferHolder(x.user) {
					if c.said["gone "+strconv.Itoa(int(x.acc.span.Start))] {
						return // with the function value that borrows it, which was told
					}
					until, block = "until the function returns, where a deferred call uses it", "the outermost block of the function"
				}
				what := "window"
				if c.p.Types.Under(c.f.Locals[x.acc.place.Root].Type) == types.KindMap {
					what = "handle of the map"
				}
				d.Message = "the " + what + " " + lent + " does not live " + until
				d.Related[0].Text = "the " + what + " is gone here, with the block that makes it"
				d.Notes = []string{"a borrow refers to a value where it is, so the value has to be there for as long as the borrow is used; a " + what + " that no variable holds is there until the block that makes it ends"}
				d.Notes = append(d.Notes, c.windowNote(l)...)
				d.Help[0] = "make the " + what + " in " + block + ", so that it lives as long"
				if what != "window" {
					d.Help[0] = "give the map a name in " + block + ", and lend it by that name, so that it lives as long"
				}
				if (maker == "" || x.use == x.acc.span) && !deferred && !(x.user >= 0 && c.isDeferHolder(x.user)) {
					// What borrows it has no name either, as in `return held(r.cells)`, or it leaves the function with
					// what is returned: no block has the window for long enough.
					d.Help[0] = "lend the place that has the slice, as `rows[0]` is one, and not the window " + lent
					if what != "window" {
						d.Help[0] = "lend the place that has the map, and not the handle " + lent
					}
				}
			}
			if elem := c.gathered(x.acc.place); elem != types.Invalid {
				c.gatheredGone(&d, &used, x, elem, maker, deferred || x.user >= 0 && c.isDeferHolder(x.user))
			}
		}
	case x.acc.how == accMove:
		d.Code = diag.MovedWhileBorrowed
		d.Message = what + " is moved while " + who
		d.Primary = diag.Label{Span: x.acc.span, Text: what + " is moved here"}
		d.Related = []diag.Label{made}
		d.Notes = []string{"a borrow refers to a value where it is; a value that is moved is no longer there, and the borrow would be left with storage that holds nothing"}
		d.Help = []string{"use " + whose + " for the last time before " + what + " is moved: a borrow ends where it is last used"}
		if t := c.madeForCase(int32(x.block), x.acc.span); t != types.Invalid && !deferred {
			// The place is left before the choice, and given its value back with every other case.
			into := c.p.Types.String(t)
			d.Message = what + " leaves its place before the `select` has chosen, while " + who
			d.Primary.Text = "the `" + into + "` that this case sends is made of " + what + " before the choice"
			d.Notes = []string{"a case that sends a variable as a value of another type has that value made before one of the cases is chosen. With every other case the variable gets its value back, and a borrow that was made before does not lead to it any more"}
			d.Help = []string{"borrow " + what + " in the body of the case that needs it", "or use " + whose + " for the last time before the `select`"}
			if x.use.End > x.use.Start && x.use != d.Primary.Span {
				d.Related = append(d.Related, used)
			}
			c.diags = append(c.diags, d)
			return
		}
		around := x.use.Start <= x.acc.span.Start && x.acc.span.End <= x.use.End && x.use.End > x.use.Start
		if t := mir.PlaceType(c.p, c.f, x.acc.place); (x.now || before && !looped || around) && !deferred && c.p.Types.Cloneable(t) {
			// One statement borrows the value and gives it away: no use comes before.
			used.Text = it + " is used here, by the same statement"
			d.Help = []string{"give one of the two a value of its own: a copy of " + what + ", as a `clone`"}
		}
		if s, isStmt := ls.stmtAt(int(x.block), int(x.stmt)); x.now && isStmt && s.Kind == mir.StmtAssign && !ls.together(int(x.block), int(x.stmt)) {
			// The value is stored through the borrow by the statement that moves it.
			used.Text = "the value is stored through " + it + " here, by the same statement"
			switch {
			case len(l.place.Proj) > len(x.acc.place.Proj):
				// The borrow reaches a part of the value: it would end up in a
				// place inside itself.
				d.Message = what + " is moved into a place that " + whose + " borrows from it"
				d.Notes = []string{"the place that " + whose + " refers to is part of " + what + ", and a value that is moved is no longer where it was: the value would be stored inside itself, where nothing reaches it and nothing ever frees it"}
				d.Help = []string{"store a value of its own there: a copy of " + what + ", as a `clone`, or a value made of other parts"}
			case len(l.place.Proj) == len(x.acc.place.Proj):
				// The borrow is of the value itself: the statement assigns the
				// place to itself.
				d.Message = what + " is moved into the place it is moved from, which " + whose + " borrows"
				d.Notes = []string{"where " + whose + " refers to " + what + ", the statement takes the value out of " + what + " and stores it in the place it left. A place that is assigned gives up the value it held, and here that is the value on its way in"}
				d.Help = []string{"remove the statement if " + whose + " always refers to " + what + " here: it would change nothing", "or store a value of its own: a copy of " + what + ", as a `clone`"}
			}
		}
	case l.kind == loanExcl:
		d.Code = diag.UsedWhileLent
		d.Message = what + " " + done(x.acc) + " while " + who
		d.Primary = diag.Label{Span: x.acc.span, Text: what + " " + done(x.acc) + " here"}
		d.Related = []diag.Label{made}
		if at := ls.wrote[x.loan]; l.byUse && at.found && x.use.End > x.use.Start && at.span.Start <= x.use.Start && x.use.End <= at.span.End && holder != "" && c.madeFor(at.through) == holder && used.Text == it+" is used here, after that" {
			// The write is the later use of the borrow: one label says both.
			used.Text = it + " is written through here, after that"
		} else if at.found && at.returned && !c.goesPast(x.use) {
			used.Text = it + " is returned here, and the caller may write through it"
		} else if l.byUse && at.found && at.span.End > at.span.Start && (at.span.End <= l.span.Start || l.span.End <= at.span.Start) && at.span != x.acc.span && at.span != x.use {
			// The write that makes the borrow one for writing: it is decided for each
			// place the variable is given, so the message shows which write it was. A
			// borrow that says so where it is made, as an interface value that is lent
			// a place to change, needs no second label there.
			wrote := diag.Label{Span: at.span, Text: "the borrow is written through here"}
			switch name := c.madeFor(at.through); {
			case name != "" && c.turnGoesOn(at.span):
				wrote.Text = "`" + name + "`" + goesOn
			case name != "" && name == maker:
				wrote.Text = "`" + name + "` is written through here, while it borrows " + lent
				if what != lent && l.lends {
					wrote.Text = "`" + name + "` is written through here, while it borrows from " + lent
				} else if what != lent {
					wrote.Text = "`" + name + "` is written through here, while it borrows from " + what
				}
			case name != "" && maker != "":
				wrote.Text = "`" + name + "` is written through here, and it was made from `" + maker + "`"
			case maker != "" && c.loopAt(at.span):
				wrote.Text = "`" + maker + "` is written through in the body of this loop"
			}
			d.Related = append(d.Related, wrote)
		}
		d.Notes = []string{"a borrow that is written through has its value to itself, from where it is made to where it is last used: until then, no other name reads or changes the value"}
		d.Help = []string{"use " + whose + " for the last time before this, or reach the value through " + whose + " until then"}
		if deferred {
			d.Help = c.deferredHelp(l, whose, "reach the value through "+whose+" from here to the end of the function: the deferred call uses "+whose+" when the function returns, so the borrow does not end before that")
		}
		if unwrapped {
			// What is changed may lie outside what the variable reaches, as the
			// optional that it was unwrapped from.
			d.Help = []string{"make the change before " + whose + " borrows " + lent + ": the deferred call uses " + whose + " when the function returns, so the borrow does not end before that", "or reach the value through " + whose + " from here to the end of the function"}
		}
	default:
		d.Code = diag.ChangedWhileBorrowed
		d.Message = what + " " + done(x.acc) + " while " + who
		d.Primary = diag.Label{Span: x.acc.span, Text: what + " " + done(x.acc) + " here"}
		if x.acc.how == accLendMut {
			d.Primary.Text += ": the call may change it"
		}
		d.Related = []diag.Label{made}
		d.Notes = []string{"while a borrow is in use, what it borrows from may be read, and may not be changed, moved or freed: the borrow would be left with storage that is gone, or that holds another value"}
		d.Help = []string{"use " + whose + " for the last time before this: a borrow ends where it is last used", "or borrow again after the change"}
		if deferred {
			first := "make the change before " + whose + " is declared: the deferred call uses " + whose + " when the function returns, so the borrow does not end before that"
			if x.acc.span.End <= l.span.Start && !x.acc.place.Global && x.acc.how != accLendMut {
				// The change stands in front of the borrow, so it is one of a later turn.
				d.Primary.Text += ", by a later turn of the loop"
				first = "make this change in a loop of its own before this one: the call that a turn defers uses " + whose + " when the function returns, and the turns after it come to the change"
				if c.closesTurn(x.acc.span) {
					d.Primary.Text = what + " " + done(x.acc) + " here, at the end of the turn"
					first = "take this change out of the loop: it runs at the end of every turn, and the call that the turn defers uses " + whose + " when the function returns"
				}
			}
			d.Help = c.deferredHelp(l, whose, first)
		}
		if t := c.f.Blocks[x.block].Term; l.lends && x.acc.how == accLendMut && int(x.stmt) >= len(c.f.Blocks[x.block].Stmts) && t.Kind == mir.TermCall && c.p.Funcs[t.Func].LendsPlace(c.p.Types) && !c.writtenThrough(t.Dests) && !deferred {
			// `a := t.At(0); b := t.At(1)`, where `At` may change `t`, and nothing does.
			d.Help = []string{"to look at two places at once, find them with a function that takes " + what + " in the default mode: the one that is called here takes it with `inout`, so the call may change " + what, "or use " + whose + " for the last time before this: a borrow ends where it is last used"}
		}
		if keep := c.keeping(l); keep != "" && !deferred {
			if l.span == x.acc.span {
				// The next turn of a loop makes the same call: there is one place, which goes on.
				d.Help = []string{keep, "or use " + whose + " for the last time before the call is made again: a borrow ends where it is last used"}
			} else if again := c.overRefs(x.use); again != "" {
				d.Help = append(d.Help, "or "+again)
			} else if t := c.usedType(l, x); c.isCursor(c.viewOf(t)) {
				d.Help = append(d.Help, "or "+keepRef)
			} else if c.hasOwn(c.viewOf(t)) {
				d.Help = append(d.Help, "or keep a value that owns its data, which the method `Own` of `"+c.p.Types.String(c.viewOf(t))+"` returns")
			} else if c.p.Types.Under(t) == types.KindSlice && !c.p.Types.HoldsBorrow(c.p.Types.Elem(c.p.Types.Underlying(t))) {
				d.Help = append(d.Help, "or keep a copy of the elements, which `clone` makes")
			}
		}
		if holder == "" && x.acc.span.Start <= l.span.Start && l.span.End <= x.acc.span.End {
			// One statement reads the value and changes it: no variable holds the
			// borrow, so there is no use of it to move.
			d.Help = []string{"do it in two statements: put what is read from " + lent + " in a variable of its own first, as a copy or a `clone`, and make the change after that"}
		}
	}
	if s, isStmt := ls.stmtAt(int(x.block), int(x.stmt)); isStmt && l.kind == loanExcl && x.acc.how != accFree && x.acc.how != accMove && s.Kind == mir.StmtBorrow && !s.Dest.Global && len(s.Dest.Proj) == 0 && c.f.Locals[s.Dest.Root].Lent && x.use.End > x.use.Start {
		// What an argument lends is held while the arguments after it are computed,
		// and one of those uses a borrow that the value can be changed through.
		d.Code = diag.ChangedWhileBorrowed
		d.Message = what + " may be changed through " + whose + " while an earlier argument of the same call lends it"
		d.Primary = diag.Label{Span: x.use, Text: whose + " is used here, before the call is made"}
		d.Related = []diag.Label{{Span: x.acc.span, Text: c.argument(x.acc.span) + " is lent to the call here, as it is at this point"}, made}
		d.Notes = []string{heldNote}
		if s.Flag && !c.f.Locals[s.Dest.Root].Part {
			d.Notes = []string{windowHeld, windowThrough}
		}
		d.Help = []string{"compute the later argument in a statement before the call, and pass the variable that holds the result"}
		if c.f.Locals[s.Dest.Root].Receiver {
			d.Message = what + " may be changed through " + whose + " while the same call has " + c.receiving(x.acc.span, what) + " as its receiver"
			d.Related[0].Text = "the method is called on " + c.argument(x.acc.span) + " here, as it is at this point"
			d.Notes = []string{c.receiverNote(s.Dest.Root, false)}
			if s.Flag && !c.f.Locals[s.Dest.Root].Part && c.changesReceiver(s.Dest.Root) {
				d.Notes = append(d.Notes, windowThrough)
			}
			d.Help = []string{"compute the argument in a statement before the call, and pass the variable that holds the result"}
		}
	}
	if at := l.place; l.where && x.acc.how == accWrite && !at.Global && len(at.Proj) == 0 && !x.acc.place.Global && x.acc.place.Root == at.Root && len(x.acc.place.Proj) == 0 && c.f.Locals[at.Root].Dependent && !c.f.Locals[at.Root].Ref {
		// A variable that holds a window or a function value is given another one
		// while a function value, or a deferred call, reaches the variable.
		d.Message = what + " is given another value while " + who
		d.Primary.Text = what + " is given another value here"
		d.Notes = []string{"a function literal, and a deferred call, reach a variable where it is, and borrow what the variable holds where they are written: what the variable is given later was never lent to them, and may be gone before they run"}
		d.Help = []string{"use " + whose + " for the last time before this", "or declare a second variable for the other value, and leave " + what + " as it is"}
		if l.slot {
			d.Notes = c.windowNote(l)
		}
		if mir.ViewIn(c.p, c.f, at) >= 0 {
			// The local holds what an assertion found, seen as an interface type, and the
			// same assertion is reached again.
			found := "what is found here"
			if maker != "" && maker != holder {
				found = "`" + maker + "`"
			}
			d.Message = found + " is given another value while " + who
			d.Primary.Text = found + " is given another value here"
			if x.acc.span.Start <= l.span.Start {
				d.Primary.Text = found + " is given another value here when the loop comes round"
			}
			d.Related = []diag.Label{}
			d.Notes = []string{"to see a value as an interface type, as `&x.(I)` does, is to make a value of its own: the methods that were found, and what they are called on. A borrow of it is good until the next one is made in its place"}
			d.Help = []string{"use " + whose + " for the last time before this", "or keep a borrow of the place that is asked, and ask it again where the methods are called"}
			if made := c.madeOf(l); made != "" {
				// It was made for a field of a view, whose place it is that the view refers to.
				d.Message = strings.Replace(d.Message, found, made, 1)
				d.Primary.Text = strings.Replace(d.Primary.Text, found+" is given another value", made+" is made again", 1)
				d.Notes = []string{"a field of an interface type refers to an interface value. Where the view is given a value of another type, one is made of it for the call, and it is there until the same statement makes the next one"}
				d.Help[1] = "or keep the interface values in a variable, as the elements of a slice, and make each view of one of them"
			}
		}
	}
	if x.again {
		// A borrow is made to refer to another place while a function literal that
		// was written before still uses it.
		d.Message = what + " is given another place while " + who
		d.Primary.Text = what + " is given another place here"
		d.Notes = []string{againNote}
		d.Help = []string{"use " + whose + " for the last time before this", "or declare a second variable for the other place, and leave " + what + " as it is"}
	}
	if x.behind == mir.BehindDone {
		d.Notes = []string{"a loop over a function has a " + kind + " that its body gives another " + other + " from where the loop begins to where it ends. What is written through " + what + ", there or after the loop, or by " + whose + ", needs the value alone, so " + whose + " cannot be used in that loop, not even before " + what + " is given the other " + other}
	}
	// A declaration of several borrows, as `a, b := &p, &q`, gives them to their variables at its
	// end: where the message shows a write through one of them, that is the use to tell of.
	declaring := len(d.Related) > 1 && l.span != x.acc.span && around(x.use, l.span) && around(x.use, x.acc.span)
	if x.use.End > x.use.Start && x.use != d.Primary.Span && !declaring {
		d.Related = append(d.Related, used)
	}
	if c.offered(l) {
		// No borrow is written: a case of a `select` is lent what it sends.
		sent := "`" + c.text(l.span) + "`"
		d.Message = what + " " + done(x.acc) + " before the `select` has chosen, and a case sends " + sent
		d.Related = []diag.Label{{Span: l.span, Text: "what " + sent + " holds is sent where this case is taken"}}
		d.Notes = []string{"every channel and every value of a `select` is worked out before one of its cases is chosen, and what a case sends stays in its place until that case is taken"}
		d.Help = []string{"do this before the `select`, or in the body of a case"}
		c.diags = append(c.diags, d)
		return
	}
	if maker != holder && holder != "" && maker != "" {
		d.Notes = append(d.Notes, c.between(ls, l, holder, maker)...)
	}
	if l.via == viaClosure && !(l.place.Root >= 0 && !l.place.Global && c.f.Locals[l.place.Root].Carried) {
		// The carrier of a function value that borrows is no literal of the program.
		d.Notes = append(d.Notes, "a function literal that is only called, or lent to a call, borrows the variables it uses from the function around it: from where the literal is written to the last use of the function value")
	}
	if l.via == viaMethod {
		d.Notes = append(d.Notes, "a method value that is only called, or lent to a call, borrows its receiver: from where it is written to the last use of the function value")
	}
	if l.via == viaResult {
		if l.lends {
			// One of several that the clause names is what the result may refer to.
			returns := "returns"
			for _, other := range ls.list {
				if other.via == viaResult && other.carrier == l.carrier && other.span != l.span && l.carrier.End > l.carrier.Start {
					returns = "may return"
					break
				}
			}
			held := c.f.Locals[l.holder].Type
			if l.part > 0 {
				held = c.p.Types.At(ls.severalIn(mir.LocalPlace(l.holder)), int(l.part)-1)
			}
			if c.p.Types.HoldsBorrow(held) && !c.p.Types.IsBorrow(held) {
				d.Notes = append(d.Notes, "the function that is called there "+returns+" a view of "+lent+", and what the view refers to is not known here, so that all of "+lent+" stays lent from the call to the last use of the view")
			} else {
				d.Notes = append(d.Notes, "the function that is called there is declared with a `from` clause: it "+returns+" a place of "+lent+", and which place is not known here, so that all of "+lent+" stays lent from the call to the last use of what is returned")
			}
			if l.kind == loanExcl && !ls.wrote[x.loan].found {
				d.Notes = append(d.Notes, c.heldAlone(l))
			}
			if help := c.narrowed(l, lent, x.acc.place); help != "" {
				d.Help = append(d.Help, help)
			}
		} else {
			from := "that argument"
			if name, ok := c.variable(l.place); ok && len(l.place.Proj) > 0 {
				from = "`" + name + "`" // a part of the argument, or a part that is the argument
			}
			d.Notes = append(d.Notes, "the function that is called there is declared with a `from` clause: the function value that it returns borrows from "+from+", which stays lent from the call to the last use of the function value")
		}
		if x.acc.captured && x.acc.loop && c.p.Types.Under(mir.PlaceType(c.p, c.f, l.place)) == types.KindMap {
			d.Notes = append(d.Notes, "Go lets the body of a loop insert and delete entries of the map that the loop ranges over; in comeback what a loop ranges over stays as it is until the loop has ended")
		}
		if x.acc.captured && x.acc.loop && x.acc.how != accFree && x.acc.how != accMove {
			d.Help = append(d.Help, "gather in a variable of its own what is to be changed, and change "+what+" after the loop")
		}
	}
	if looped {
		for i, help := range d.Help {
			switch {
			case help == "use "+whose+" for the last time before this":
				d.Help[i] = "do this after the loop, where " + whose + " is no longer used"
			case strings.HasPrefix(help, "use "+whose+" for the last time before this"):
				d.Help[i] = "do this after the loop, where " + whose + " is no longer used, or reach the value through " + whose + " in the loop"
			}
		}
	}
	if runs && (!inBody || x.behind == mir.BehindKept || x.behind == mir.BehindDone) && len(d.Help) == 2 {
		// The loop itself calls the literal, or something else has it that the body made, or it is done already: there is
		// no use of it that could come first.
		d.Help = []string{strings.TrimPrefix(d.Help[1], "or ")}
	}
	if (x.now || (before && !looped)) && l.via == viaClosure && holder == "" {
		// `xs.Each(func(v T) { xs.Push(v) })`: the literal is written in the call that
		// lends the value, so there is no earlier place to use it for the last time.
		for _, help := range d.Help {
			if strings.HasPrefix(help, "use "+whose+" for the last time before this") {
				// The other ways that the help lists are ways around a use that
				// could be moved, and this one cannot.
				d.Help = []string{"the call takes the function literal while " + what + " is lent to it, so the literal cannot use " + what + ": let it work on what the call hands it, gather in a variable of its own what is to be done, and do that to " + what + " after the call"}
				break
			}
		}
	}
	if at := x.acc.place; x.acc.how == accMove && !deferred && !at.Global && len(at.Proj) == 0 && c.isResult(at.Root) && returning(c.p.File, x.acc.span) && x.use.Start > x.acc.span.Start && c.p.File.LineOf(x.use.Start) == c.p.File.LineOf(x.acc.span.Start) {
		// `return out, f()`, where the function value has `out` for writing.
		d.Help = []string{computeFirst(what)}
	}
	if l.via == viaResult && l.lends && holder == "" && !looped && !x.again && (d.Code == diag.UsedWhileLent || d.Code == diag.ChangedWhileBorrowed) {
		d.Help = c.lentByCall(x, l, what, deferred)
		if x.use.End > x.use.Start && strings.HasPrefix(c.p.File.Text[x.use.Start:x.use.End], "for ") {
			// The result has no name, and the loop walks it to its end.
			for i, r := range d.Related {
				if r.Span == x.use {
					d.Related[i].Text = "the loop walks " + it + ", and needs it until its last turn"
				}
			}
			d.Help = []string{"gather in a variable of its own what is to be changed, and change " + what + " after the loop"}
		}
	}
	if at := ls.wrote[x.loan]; l.kind == loanExcl && d.Code == diag.UsedWhileLent && at.found && at.returned && !c.goesPast(x.use) && around(x.use, l.span) && around(x.use, x.acc.span) {
		// Two values of one `return`.
		one := c.oneResult(x.use, l.span, x.acc.span)
		if one || !x.acc.how.changes() || !c.lentResult(x.use, x.acc.span) {
			c.valueWords(&d, x, what, lent, l.span)
			if one {
				d.Notes = []string{"what the caller is lent is found from left to right, and a place that is lent for writing is left to the caller alone from there on: also what stands in brackets behind it uses `" + c.f.Locals[l.place.Root].Name + "` too late"}
			}
			if one || c.lentResult(x.use, x.acc.span) {
				d.Help = []string{"make this value before the `return`: hold it in a variable, and write the variable here"}
			}
			c.diags = append(c.diags, d)
			return
		}
		d.Message = "two of the places that are returned here may overlap, and the caller could write through both"
		d.Primary.Text = what + " is lent to the caller here, at the same time"
		d.Related = []diag.Label{{Span: l.span, Text: lent + " is lent to the caller here"}}
		x.use = source.Span{}
		d.Notes = []string{"the caller holds all the results at once, and may write through each of them, so they have to be places that share nothing, as two fields of a struct do"}
		d.Help = []string{"where the caller only reads the results, take the parameter in the default mode", "or return one place for each call, and let the caller use them one after the other"}
	}
	if d.Code == diag.UsedWhileLent || d.Code == diag.ChangedWhileBorrowed {
		c.meets(&d, ls, x.acc.place, x.acc.cut, x.acc.span, l.place, l.cut, l.span)
	}
	if at := ls.wrote[x.loan]; at.returned && l.kind == loanExcl && holder != "" && !deferred && d.Code == diag.UsedWhileLent {
		d.Help = []string{"do this before " + whose + " is bound to the place: what is returned stays lent up to the `return`"}
		if c.goesPast(x.use) {
			d.Help = []string{"do this before " + whose + " is given the place, which stays lent for as long as the loop, and what follows it, goes on with " + whose}
			if at := c.p.File.LineStart(c.p.File.LineOf(x.acc.span.Start)); strings.HasPrefix(strings.TrimLeft(c.p.File.Text[at:x.acc.span.Start], " \t"), "defer ") {
				d.Help = []string{"make the call before " + whose + " is given the place, in place of deferring it: a deferred call has what it is lent until the function returns"}
			}
		}
	}
	if deferred && holder != "" && x.acc.how != accFree && !x.again && (d.Code == diag.UsedWhileLent || d.Code == diag.ChangedWhileBorrowed) {
		c.deferredHolder(ls, &d, x, l, holder, maker, what, lent)
	}
	if s, isStmt := ls.stmtAt(int(x.block), int(x.stmt)); isStmt && x.acc.how == accMove {
		if slot := c.lentToLoop(s); slot >= 0 {
			said, stands := c.usedByLoop(x, whose, used.Text)
			for i, r := range d.Related {
				if r.Span == x.use && stands == standsInBody {
					d.Related[i].Text = said
				}
			}
			c.takenByLoop(&d, slot, what, stands != standsInBody && strings.HasSuffix(used.Text, "by the same statement"))
		}
	}
	if l.via == viaClosure && l.loop {
		c.loopWords(&d, l, what)
		if owner, name := c.sharedArgument(x.acc); owner != "" && x.acc.how == accLend {
			d.Help = []string{"let the loop have an owner of its own: `" + name + " := " + owner + "` before the loop, and `" + name + "` in place of `" + owner + "` after `range`; the copy costs a count, and what is shared is not copied"}
		}
	} else if x.acc.captured && x.acc.loop {
		c.bodyWords(&d, x, whose)
	}
	if (x.acc.captured && x.acc.how != accMove || l.via == viaClosure) && (d.Code == diag.UsedWhileLent || d.Code == diag.ChangedWhileBorrowed) {
		inside, other, where := c.windowAt(x.acc.span), c.windowAt(l.span), "the function literal"
		if !x.acc.captured {
			inside, other = other, inside
		}
		if x.acc.loop || l.loop {
			where = "the loop"
		}
		if inside != "" && other != "" && inside != other {
			d.Help = append(d.Help, "or, where the two parts of the slice do not overlap, make the window before "+where+", as in `part := &"+inside+"`, and use `part` in it")
		}
	}
	if x.atReturn && (c.f.LendsPlace(c.p.Types) || x.user >= 0 && (c.f.Locals[x.user].Out || c.f.CapturedAs(x.user) >= 0)) && (d.Code == diag.UsedWhileLent || d.Code == diag.ChangedWhileBorrowed) {
		c.placeWords(&d, x)
	}
	if c.carriesResult(x.use) && (d.Code == diag.UsedWhileLent || d.Code == diag.ChangedWhileBorrowed) {
		c.returnedWords(&d, x, whose)
	}
	d.Help = c.ownedForm(x, l, d.Help)
	c.diags = append(c.diags, d)
}

// The ways out that give what outlives a borrow a value of its own.
const (
	keepOwned   = "or keep a value of its own in place of the borrow: a copy, or a `clone`"
	deferOwned  = "or give the deferred call a value of its own in place of the borrow: a copy, or a `clone`"
	deferCopied = "or give the deferred call a value of its own: a copy, or a `clone`"
	deferCloned = "give the deferred call a value of its own, which it frees when it has run: a `clone` of what it is lent here"
	deferCalls  = "defer a function literal that makes all of the calls, as in `defer func() { ... }()`: what they are lent is then made when it runs"
	oneTurn     = "put what one turn of the loop does into a function of its own: a call that it defers runs when that function returns, at the end of the turn"
	deferItself = "defer the function literal itself, as in `defer func() { ... }()`: what it captured is then kept for the call until it has run"
	onceOutside = "do in the loop what does not have to wait, or defer one call outside the loop that goes through the values again"
	// What a deferred literal may do with a borrow that a turn declares, where it does more.
	readsInEachTurn = "a function literal that only reads through such a borrow may be deferred in every turn: the place that the borrow leads to stays lent until the calls have run. The calls of two turns may not both have one place for writing"

	deferWhole = "defer a function literal that makes the whole call, as in `defer func() { ... }()`: the function value is then made where it is used, when the function returns"
)

// ownedForm rewrites the ways out that a view does not have: a copy of one borrows what it
// does, and only a value that owns the parts is free of what they were taken from.
func (c *checker) ownedForm(x clash, l loan, help []string) []string {
	T := c.p.Types
	if at := mir.PlaceType(c.p, c.f, l.place); T.Under(at) == types.KindFunc && !l.place.Global && c.f.Locals[l.place.Root].Carried {
		// A function value that borrows has no clone. It can be made when it is needed.
		out := []string{}
		for _, h := range help {
			if h == deferCloned {
				h = deferWhole
			}
			out = append(out, h)
		}
		return out
	}
	views := func(t types.Type) bool { return T.HoldsBorrow(t) && !T.IsBorrow(t) }
	held, rows, cursor := false, false, false
	see := func(t types.Type) {
		held = held || views(t)
		rows = rows || views(t) && !T.IsView(t)
	}
	switch {
	case x.user < 0:
		see(c.f.Locals[l.holder].Type)
		cursor = c.isCursor(c.viewOf(c.f.Locals[l.holder].Type))
	case !c.isDeferHolder(x.user):
		see(c.f.Locals[x.user].Type)
		cursor = c.isCursor(c.viewOf(c.f.Locals[x.user].Type))
	default:
		for _, block := range c.f.Blocks {
			for _, s := range block.Stmts {
				if s.Kind == mir.StmtAssign && s.Rv == mir.RvDefer && !s.Dest.Global && s.Dest.Root == x.user {
					for _, arg := range s.Passed() {
						see(arg.Value.Type)
					}
				}
			}
		}
	}
	if !held || views(mir.PlaceType(c.p, c.f, l.place)) {
		// Where the views themselves are what is lent, a copy or a `clone` of them is
		// enough: what they borrow is another place.
		return help
	}
	form := "what the view refers to in a value that owns it: a struct with a `clone` of each part, as the method `Own` returns by convention"
	if rows {
		form = "what the views refer to in values that own it: structs with a `clone` of each part, as the method `Own` returns by convention"
	}
	out := []string{}
	for _, h := range help {
		switch h {
		case keepOwned:
			h = "or keep " + form
			if again := c.overRefs(x.use); again != "" {
				h = "or " + again
			} else if cursor {
				h = "or " + keepRef
			}
		case deferOwned, deferCopied:
			h = "or give the deferred call " + form
		case deferCloned:
			continue
		}
		if len(out) == 0 {
			h = strings.TrimPrefix(h, "or ")
		}
		out = append(out, h)
	}
	return out
}

// heldAlone returns the note on a place that stays lent for writing while what a call lends
// of it is only read: the way to the cell that is the reason.
func (c *checker) heldAlone(l loan) string {
	place := c.quoted(l.place, l.span)
	steps, end := c.p.Types.WayToCell(mir.PlaceType(c.p, c.f, l.place))
	way := ""
	if len(steps) > 0 {
		way = ", by " + strings.Join(steps, ", then ")
	}
	return "nothing is written through the result, and " + place + " is held alone all the same, since a cell can be reached from there" + way + ": " + end + ". What a cell guards changes through a borrow for reading, so what the function returned could change while it is read"
}

// carriesResult reports whether a use is the one that the carrier of the result of
// the function makes: what a function with a `from` clause returns stays lent, with
// what it borrows from, up to the return.
func (c *checker) carriesResult(use source.Span) bool {
	if use.End <= use.Start {
		return false
	}
	for _, b := range c.f.Blocks {
		for _, s := range b.Stmts {
			if s.Kind != mir.StmtAssign || s.Rv != mir.RvClosure || s.Span != use || len(s.Args) == 0 {
				continue
			}
			if int(s.Func) < 0 || int(s.Func) >= len(c.p.Funcs) || !c.p.Funcs[s.Func].Carrier {
				continue
			}
			if owner := s.Args[0]; owner.Reads() && !owner.Place.Global && c.f.Locals[owner.Place.Root].Kind == mir.LocalResult {
				return true
			}
		}
	}
	return false
}

// returnedWords gives a message about a loan that is broken the words of a function
// value that the function returns: whose names it. The use that keeps the loan is the
// return, so there is no earlier last use to offer.
func (c *checker) returnedWords(d *diag.Diagnostic, x clash, whose string) {
	for i, r := range d.Related {
		if r.Span == x.use && strings.Contains(r.Text, " is used here") {
			d.Related[i].Text = whose + " is returned here, and the caller uses it after that"
		}
	}
	if x.atReturn {
		d.Primary.Text += ", by a deferred call: it runs after the value to return was made"
	}
	help := []string{}
	for _, h := range d.Help {
		switch {
		case strings.HasPrefix(h, "use "+whose+" for the last time before this"), strings.HasPrefix(h, "do this after the loop"):
			if x.atReturn {
				help = append(help, "do this in the function itself, before "+whose+" is made: a deferred call runs when the value to return is already there")
			} else {
				help = append(help, "do this before "+whose+" is made, or make the function value after it")
			}
		case h == "or borrow again after the change":
		default:
			help = append(help, h)
		}
	}
	d.Help = help
	d.Notes = append(d.Notes, "what a function with a `from` clause returns stays lent, with what it borrows from, up to the `return`: the caller reads through it what is there then")
}

// valueWords gives a message about a value that a `return` makes, out of a place that it has
// lent to the caller before, or with a change of it, words that say so. lent names what the
// caller has, and at is where it is lent.
func (c *checker) valueWords(d *diag.Diagnostic, x clash, what string, lent string, at source.Span) {
	done := "is read"
	if x.acc.how.changes() {
		done = "is lent for writing"
	}
	d.Message = what + " " + done + " after " + lent + " was lent to the caller, in the same `return`"
	d.Primary.Text = what + " " + done + " here, after that"
	d.Related = []diag.Label{{Span: at, Text: lent + " is lent to the caller here, to be written"}}
	d.Notes = []string{"the values of a `return` are made from left to right, and a place that is lent for writing is left to the caller alone from there on"}
	d.Help = []string{"make this value before the `return`: hold it in a variable, and return the variable"}
}

// placeWords gives a message about a loan that a deferred call breaks the words of a place
// that the function lends its caller: the call runs when the place is already found.
func (c *checker) placeWords(d *diag.Diagnostic, x clash) {
	d.Primary.Text += ", by a deferred call: it runs after the place to return was found"
	for i, r := range d.Related {
		if r.Span == x.use {
			d.Related[i].Text = "the place is returned here, and the caller uses it after that"
		}
	}
	d.Notes = []string{"what a function with a `from` clause returns stays lent up to the `return`, and past the deferred calls, which run before the caller has it: until then no other name changes the value it is a place of"}
	d.Help = []string{"do this in the function itself, before the place is found: a deferred call runs when the place to return is already there"}
}

// bodyWords gives a message about a place that a function literal takes, while a
// loan of it is in use, the words of a `range` loop over a function where the literal
// is the body of such a loop. whose names what holds the loan.
func (c *checker) bodyWords(d *diag.Diagnostic, x clash, whose string) {
	reword := func(text string) string {
		for _, pair := range [][2]string{
			{" is captured by a function literal that writes it here", " is changed here, by the body of the loop"},
			{" is captured by a function literal here", " is used here, by the body of the loop"},
			{" is captured by a function literal that writes it", " is changed by the body of the loop"},
			{" is captured by a function literal", " is used by the body of the loop"},
		} {
			text = strings.ReplaceAll(text, pair[0], pair[1])
		}
		return text
	}
	d.Message, d.Primary.Text = reword(d.Message), reword(d.Primary.Text)
	stands := standsAfterRange
	for i, r := range d.Related {
		if r.Span == x.use && strings.Contains(r.Text, " is used here") {
			d.Related[i].Text, stands = c.usedByLoop(x, whose, r.Text)
		} else if r.Span == x.use {
			_, stands = c.usedByLoop(x, whose, r.Text)
		}
	}
	if at, ok := c.writtenAt(x); ok && strings.Contains(d.Primary.Text, " is changed here, by the body of the loop") {
		d.Primary.Span = at
	}
	d.Notes = append(d.Notes, "a loop over a function is one call of that function, which runs the body of the loop for every turn: the body borrows the variables it uses until the loop has ended")
	help := []string{}
	for _, h := range d.Help {
		switch {
		case strings.HasPrefix(h, "do this after the loop, where "+whose+" is no longer used"), strings.HasPrefix(h, "use "+whose+" for the last time before this"):
			if stands == standsBehind {
				help = append(help, "do this after the loop, behind the last use of "+whose, "or use "+whose+" for the last time before the loop")
				continue
			}
			help = append(help, "do this after the loop, where "+whose+" is no longer used")
		case h == "or borrow again after the change":
		default:
			help = append(help, reword(h))
		}
	}
	d.Help = help
}

// Where a use stands, seen from a loop over a function.
const (
	standsAfterRange = iota // in what the loop ranges over
	standsInBody
	standsBehind
	standsBefore
)

// usedByLoop says of the later use of what holds a loan where it stands, for a clash in the body of a loop over a function,
// and returns the words for it. said is what the message says of the use otherwise, and whose names what holds the loan.
func (c *checker) usedByLoop(x clash, whose string, said string) (string, int) {
	body, ok := c.bodyAround(x.acc.span)
	switch {
	case ok && body.End <= x.use.Start:
		return whose + " is used here, after the loop", standsBehind
	case ok && around(body, x.use):
		after := strings.TrimLeft(c.p.File.Text[x.use.End:body.End], " \t")
		if !strings.HasPrefix(after, "=") || strings.HasPrefix(after, "==") {
			return "the body of the loop uses " + whose + " here", standsInBody
		}
		next := "another value"
		if strings.HasPrefix(strings.TrimLeft(after[1:], " \t"), "&") {
			next = "another place"
		}
		return "the body of the loop gives " + whose + " " + next + " here, and what " + whose + " had when the loop began stays lent until the loop has ended", standsInBody
	case ok && x.use.End <= body.Start && strings.ContainsAny(c.p.File.Text[x.use.End:body.Start], "\n;{"):
		return said, standsBefore
	}
	// The loop is where the body is made, and where what holds the loan is used: by the call that the loop is.
	return "the loop uses " + whose + " here, and runs its body from inside that use", standsAfterRange
}

// windowAt returns the window that the program writes at a span, or behind the name of a slice that stands there: `xs[i:]`
// for the `xs` of it. It returns "" where there is none, or one of several lines.
func (c *checker) windowAt(at source.Span) string {
	text := c.p.File.Text[at.Start:]
	end := at.End - at.Start
	if from := strings.IndexByte(text[:end], '['); from >= 0 {
		end = from
	}
	depth, colon := 0, false
	for i := end; i < len(text) && text[i] != '\n'; i++ {
		switch text[i] {
		case '[', '(', '{':
			depth++
		case ':':
			colon = colon || depth == 1
		case ']', ')', '}':
			depth--
		}
		if depth == 0 {
			if text[i] == ']' && colon {
				return text[:i+1]
			}
			return ""
		}
	}
	return ""
}

// bodyAround returns where the body of a loop over a function stands that a span lies in, for a loop that the function
// itself makes, and not the body of one.
func (c *checker) bodyAround(at source.Span) (source.Span, bool) {
	out, found := source.Span{}, false
	for _, f := range c.p.Funcs {
		if f.Loop && f.File == c.f.File && f.Span != c.f.Span && around(c.f.Span, f.Span) && around(f.Span, at) && (!found || around(f.Span, out)) {
			out, found = f.Span, true
		}
	}
	return out, found
}

// writtenAt returns where the body of a loop over a function writes a variable for the first time, for a clash about what
// the body captured: what it captured is said to be where the body names it first, and there it may only be read.
func (c *checker) writtenAt(x clash) (source.Span, bool) {
	out, found := source.Span{}, false
	if int(x.stmt) >= len(c.f.Blocks[x.block].Stmts) {
		return out, false
	}
	s := c.f.Blocks[x.block].Stmts[x.stmt]
	if s.Kind != mir.StmtAssign || s.Rv != mir.RvClosure || s.Func < 0 {
		return out, false
	}
	body := c.p.Funcs[s.Func]
	for i, arg := range s.Passed() {
		if !arg.Value.Reads() || i >= len(body.Params) || arg.Value.Span != x.acc.span {
			continue
		}
		for _, w := range mir.Writes(c.p, body) {
			if w.Place.Global || w.Place.Root != body.Params[i] {
				continue
			}
			at := body.Blocks[w.Block].Term.Span
			if w.Stmt >= 0 {
				at = body.Blocks[w.Block].Stmts[w.Stmt].Span
			}
			if at.End > at.Start && (!found || at.Start < out.Start) {
				out, found = at, true
			}
		}
	}
	return out, found && !around(out, x.acc.span)
}

// called reports whether a function literal that needs a function value to itself
// has it called where it uses it, by a call, a loop or the function it passes it to,
// and does not assign it: the text after the name tells the two apart.
func (c *checker) called(l loan) bool {
	after := strings.TrimLeft(c.text(source.Span{Start: l.span.End, End: l.span.End + 3}), " ")
	return !strings.HasPrefix(after, "=") || strings.HasPrefix(after, "==")
}

// loopWords gives a message about what a function literal captured the words of a
// `range` loop over a function, where the literal is the body of such a loop: the
// program wrote a loop, and no literal. what is the place, as a message names it.
func (c *checker) loopWords(d *diag.Diagnostic, l loan, what string) {
	calls := c.p.Types.Under(mir.PlaceType(c.p, c.f, l.place)) == types.KindFunc && l.kind == loanExcl && c.called(l)
	does := "changes"
	if calls {
		does = "calls"
	}
	reword := func(text string) string {
		for _, pair := range [][2]string{
			{"a function literal captures it for writing", "the body of the loop " + does + " it"},
			{"a function literal captures it", "the body of the loop uses it"},
			{"the function literal writes ", "the body of the loop changes "},
			{"the function literal calls ", "the body of the loop calls "},
			{"the function literal uses ", "the body of the loop uses "},
			{"the function literal", "the body of the loop"},
		} {
			text = strings.ReplaceAll(text, pair[0], pair[1])
		}
		return text
	}
	d.Message, d.Primary.Text = reword(d.Message), reword(d.Primary.Text)
	switch {
	case calls && strings.HasSuffix(d.Primary.Text, " is lent for writing here"):
		d.Message = what + " is called by the loop for all its turns, and the body of the loop calls it too"
		d.Primary.Text = "the loop calls " + what + " here, and the call is over when the loop has ended"
	case strings.HasSuffix(d.Primary.Text, " is lent for reading here"), strings.HasSuffix(d.Primary.Text, " is lent for writing here"):
		d.Primary.Text += ", for the whole loop"
	}
	related := []diag.Label{}
	for _, r := range d.Related {
		if strings.HasPrefix(r.Text, "the function literal is used here") {
			// The loop is where the body is used: there is nothing more to show.
			continue
		}
		r.Text = reword(r.Text)
		related = append(related, r)
	}
	d.Related = related
	notes := []string{}
	for _, note := range d.Notes {
		if strings.HasPrefix(note, "a function literal that is only called, or lent to a call, borrows") {
			note = "a loop over a function is one call of that function, which runs the body of the loop for every turn: what the call is lent stays lent until the loop has ended, and the body borrows the variables it uses for as long"
		}
		notes = append(notes, reword(note))
	}
	if calls {
		notes = append(notes, "a call through a `mutating func` may change what the function captured, so it needs the function to itself for as long as it runs; a function parameter in the default mode is such a function, with the word or without it")
	}
	d.Notes = notes
	help := []string{}
	for _, h := range d.Help {
		if strings.HasPrefix(h, "the call takes the function literal while ") {
			h = "let the body work on what each turn hands it, gather in a variable that is declared before the loop what is to be done, and do that to " + what + " after the loop"
			if calls {
				h = "a function that is declared with a name, and one of a function type that is written without `mutating`, change nothing they captured: a loop over such a function may stand inside another loop over it"
			}
		}
		help = append(help, reword(h))
	}
	d.Help = help
}

// deferredHolder gives the words of a message about a loan that a deferred call
// keeps in use through a variable, where the variable does not say it well: a
// function value, which nothing is reached through, or a borrow that is given another
// place after the deferred call was given it.
func (c *checker) deferredHolder(ls loans, d *diag.Diagnostic, x clash, l loan, holder string, maker string, what string, lent string) {
	local := int32(-1)
	for i, at := range c.f.Locals {
		if at.Name == holder && at.Kind == mir.LocalVar {
			local = int32(i)
			break
		}
	}
	if local < 0 || l.via != viaBorrow {
		return
	}
	at := c.f.Locals[local]
	writes := l.kind == loanExcl
	switch {
	case c.p.Types.Under(at.Type) == types.KindFunc && maker != "" && maker != holder:
		// A function value that uses the borrow: nothing is reached through it.
		d.Message = what + " " + strings.TrimPrefix(d.Message, what+" ")
		if i := strings.Index(d.Message, " while "); i >= 0 {
			d.Message = d.Message[:i] + " while `" + holder + "` uses `" + maker + "`, which borrows from it"
			if writes {
				d.Message += " for writing"
			}
		}
		for i, note := range d.Notes {
			if strings.HasPrefix(note, "`"+holder+"` was made from") {
				d.Notes[i] = "`" + holder + "` uses `" + maker + "`: a function value that uses a borrow keeps in use what the borrow borrowed, for as long as the function value is used"
			}
		}
		d.Help = []string{
			"do this before `" + maker + "` borrows " + lent + ": `" + holder + "` is used when the function returns, so the borrow does not end before that",
			"or defer a function literal written in the `defer` statement, which names the variable that owns the value in place of `" + maker + "`: a deferred function literal reaches such a variable as it is when the function returns",
		}
		if st, ok := ls.stmtAt(int(x.block), int(x.stmt)); ok && st.Kind == mir.StmtBorrow && !st.Dest.Global && c.f.Locals[st.Dest.Root].Name == maker {
			// What is done is giving the borrow itself another place.
			d.Help = []string{"declare a second variable for the other place, and defer a function literal written in the `defer` statement, which names the variable that owns the value in place of `" + maker + "`: a deferred function literal reaches such a variable as it is when the function returns"}
		}
	case (at.Ref || at.Dependent) && c.placedAgain(local):
		// The borrow is given another place: the deferred call holds what it
		// referred to at the `defer` statement, and nothing is reached through the
		// variable any more.
		held := "holds it"
		if writes {
			held = "holds it for writing"
		}
		if i := strings.Index(d.Message, " while "); i >= 0 {
			d.Message = d.Message[:i] + " while a deferred call " + held
		}
		related := []diag.Label{}
		for _, label := range d.Related {
			if !strings.HasPrefix(label.Text, "a deferred call uses") {
				related = append(related, label)
			}
		}
		given := false
		for _, other := range ls.list {
			if other.via == viaDefer && !other.place.Global && c.f.Locals[other.place.Root].Name == holder {
				related = append(related, diag.Label{Span: other.span, Text: "a deferred call is given `" + holder + "` here, and holds " + lent + " through it until the function returns"})
				given = true
				break
			}
		}
		if !given {
			return
		}
		d.Related = related
		d.Notes = []string{"a deferred call that is given a borrow holds what the borrow refers to at the `defer` statement, until the function returns: giving `" + holder + "` another place later does not end that"}
		d.Help = []string{
			"do this before the `defer` statement: from there the deferred call holds " + lent + " until the function returns",
			"or let the deferred call name the variable that owns the value, in place of the borrow: a deferred function literal uses such a variable as it is when the function returns",
		}
	}
}

// deferredBorrows returns the names of the borrows and the windows of the program
// that the deferred calls of a function are given, and whether these are all: a call may also
// be given a view or a borrow that no variable of the program holds.
func (c *checker) deferredBorrows(holder int32) ([]string, bool) {
	names, all := []string{}, true
	for _, block := range c.f.Blocks {
		for _, s := range block.Stmts {
			if s.Kind != mir.StmtAssign || s.Rv != mir.RvDefer || s.Dest.Global || s.Dest.Root != holder {
				continue
			}
			for _, arg := range s.Passed() {
				o := arg.Value
				if o.Kind != mir.OperandCopy || o.Place.Global {
					continue
				}
				at := c.f.Locals[o.Place.Root]
				if at.Name == "" && c.p.Types.HoldsBorrow(at.Type) {
					all = false
				}
				if (!at.Dependent && !at.Ref) || at.Kind != mir.LocalVar || at.Name == "" {
					continue
				}
				known := false
				for _, name := range names {
					known = known || name == at.Name
				}
				if !known {
					names = append(names, at.Name)
				}
			}
		}
	}
	return names, all
}

// lentByCall returns the ways out where a value is reached while a call has lent a place
// of it that no variable is bound to: the place is used by the statement that makes the
// call, or by a deferred call.
func (c *checker) lentByCall(x clash, l loan, what string, deferred bool) []string {
	call := c.text(l.carrier)
	if deferred {
		makes := "makes the call itself"
		if call != "" {
			makes = "calls `" + call + "` itself"
		}
		first := "do this before the `defer` statement: the deferred call uses what it was lent when the function returns"
		if name, ok := c.variable(l.place); ok && l.slot && x.acc.how == accWrite {
			// A literal would reach the variable too, which is given no other window until then.
			return []string{first, "or declare a second variable for the other value, and leave `" + name + "` as it is"}
		}
		return []string{first, "or defer a function literal, `defer func() { ... }()`, which " + makes + " when the function returns"}
	}
	if t := c.f.Blocks[x.block].Term; call != "" && int(x.stmt) >= len(c.f.Blocks[x.block].Stmts) && t.Kind == mir.TermCall && c.p.File.Text[t.Span.Start:t.Span.End] == call && x.acc.span != l.span {
		// `a.At(k).list = append(a.At(k).list, v)`
		if kind := c.p.Types.Under(c.p.Funcs[t.Func].Locals[c.p.Funcs[t.Func].Results[0]].Type); kind == types.KindOptional || kind == types.KindResult {
			call += " or { ... }"
		}
		return []string{"make the call once, and bind a variable to what it lends: `v := &" + call + "`; then use `v` in both places"}
	}
	if t := c.f.Blocks[x.block].Term; l.kind == loanExcl && x.acc.how == accLendMut && int(x.stmt) >= len(c.f.Blocks[x.block].Stmts) && t.Kind == mir.TermCall && c.p.Funcs[t.Func].LendsPlace(c.p.Types) && c.writtenThrough(t.Dests) && x.use.Start <= l.carrier.Start && (t.Span.End <= x.use.End || x.use.End <= t.Span.Start) {
		// `swap(&a.At(0), &a.At(1))`, and `swap(&a.At(0).n, &a.At(1).n)`, where the use is
		// the place that the first call lends a part of
		return []string{"the caller cannot tell that the two calls lend two different places. Change both in one function that takes " + what + " with `inout`: there they are written as places of the parameter itself, as in `swap(&p.items[0], &p.items[1])`, and cb sees which places they are"}
	}
	if t := c.f.Blocks[x.block].Term; l.kind != loanExcl && x.acc.how == accLendMut && int(x.stmt) >= len(c.f.Blocks[x.block].Stmts) && t.Kind == mir.TermCall && c.p.Funcs[t.Func].LendsPlace(c.p.Types) {
		// `both(a.At(0), a.At(1))`, where `At` may change `a`.
		by := "`" + c.p.File.Text[t.Span.Start:t.Span.End] + "`"
		return []string{"to look at two places at once, call a function that takes " + what + " in the default mode: the one that is called by " + by + " takes it with `inout`, so the call may change " + what}
	}
	if t := c.f.Blocks[x.block].Term; call != "" && int(x.stmt) >= len(c.f.Blocks[x.block].Stmts) && t.Kind == mir.TermCall && t.Span.Start < l.carrier.Start && l.carrier.End <= t.Span.End {
		// `one(&xs, tail(xs))`: a variable for what the call lends would hold the same borrow.
		if c.isCursor(c.viewOf(c.heldBy(x, l))) {
			return []string{"let the function take the Ref of the place, which `arena.RefOf` returns of a cursor: it borrows nothing, and the function makes a cursor of it with `arena.CursorOf` where it reads"}
		}
		return []string{"give the call a value of its own in place of `" + call + "`: a copy or a `clone`, made before the call"}
	}
	if again := c.overRefs(x.use); again != "" {
		return []string{again}
	}
	if c.isCursor(c.itemOf(c.heldBy(x, l))) {
		return []string{"gather the Refs of the places in a loop of its own first, with `arena.RefOf`, which returns what borrows nothing, and make the change in a second loop, over those"}
	}
	return []string{"compute the value that needs " + what + " first, in a statement of its own, and use the variable that holds it in this one"}
}

// writtenThrough reports whether the function writes through what a call lent it, which the
// call put in dests.
func (c *checker) writtenThrough(dests []mir.Place) bool {
	if len(dests) != 1 || dests[0].Global {
		return false
	}
	for _, b := range c.f.Blocks {
		for _, s := range b.Stmts {
			if s.Kind == mir.StmtBorrow && s.Mut && !s.Base.Global && s.Base.Root == dests[0].Root {
				return true
			}
		}
	}
	return false
}

// deferredHelp returns the ways out where a borrow that a deferred call uses stands
// in the way of what the function does: the borrow does not end before the function
// returns, so "use it for the last time before this" is no way.
func (c *checker) deferredHelp(l loan, whose string, first string) []string {
	if l.via == viaClosure {
		// A function literal that a variable holds, and the variable is deferred.
		help := []string{"call " + whose + " where it is meant to run, in place of deferring it"}
		if at := l.place; at.Global || !c.f.Locals[at.Root].Dependent || c.f.Locals[at.Root].Ref {
			help = append(help, "or defer the function literal itself, as `defer func() { ... }()`: a deferred literal reaches a variable or a borrow where it is, so the function can go on using it")
		}
		return help
	}
	if l.via == viaMethod {
		if whose == "the method value" {
			first = "make the change before the `defer` statement"
		}
		return []string{first, "or defer a function literal that calls the method on " + c.quoted(l.place, l.span) + ": a literal uses the variable as it is when the function returns"}
	}
	if whose == "the borrow" {
		// What the deferred call was lent is its own argument, which no variable holds.
		return []string{"do this before the `defer` statement: the deferred call uses what it was lent when the function returns", deferCopied}
	}
	return []string{first, "or let the deferred call name the variable that owns the value, in place of the borrow: a deferred function literal uses such a variable as it is when the function returns"}
}

// heldForCall reports what a later argument of a call does to a value that an earlier
// argument of the same call lends: what an argument lends stays lent while the
// arguments after it are computed.
func (c *checker) heldForCall(x clash, l loan, what string) {
	if c.ledElsewhere(x, l) {
		c.ledBeforeCall(x, l)
		return
	}
	if name, ok := c.part(x.acc.place); ok {
		what = "`" + name + "`"
	}
	arg := c.argument(l.span)
	does := done(x.acc)
	d := diag.Diagnostic{
		Code:    diag.ChangedWhileBorrowed,
		Primary: diag.Label{Span: x.acc.span, Text: what + " " + does + " here, before the call is made"},
		Related: []diag.Label{{Span: l.span, Text: arg + " is lent to the call here, as it is at this point"}},
		Notes:   []string{heldNote},
		Help:    []string{"compute the later argument in a statement before the call, and pass the variable that holds the result"},
	}
	if x.acc.how == accLendMut && !x.acc.captured && c.p.Types.Under(mir.PlaceType(c.p, c.f, x.acc.place)) == types.KindFunc {
		// A function value is called: the call counts as a change of it.
		does = "is called"
		d.Primary.Text = what + " is called here, before the call is made: a call through a function value counts as a change of it, since the function may change what it holds"
	}
	d.Message = what + " " + does + " while an earlier argument of the same call lends it"
	if l.kind == loanHold {
		d.Notes = []string{windowHeld}
	}
	through := l.kind == loanHold && !c.f.Locals[l.holder].Part && len(x.acc.place.Proj) < len(l.place.Proj) && x.acc.how != accMove
	if through {
		// What is reached is more than the slice, and whether elements of it alone are written is not asked.
		d.Notes = append(d.Notes, windowThrough)
	}
	if c.f.Locals[l.holder].Part {
		// A part that is lent for writing, and what it is reached through is changed.
		through := c.quoted(l.place, l.span)
		if name, ok := c.part(l.place); ok {
			through = "`" + name + "`"
		}
		d.Message = what + " " + does + " while an earlier argument of the same call lends a part that is reached through " + through
		if through == what {
			d.Message = what + " " + does + " while an earlier argument of the same call lends a part that is reached through it"
		}
		d.Related[0].Text = arg + " is lent to the call here: the part that " + through + " leads to at this point"
		d.Notes = []string{"a part that is lent for writing is found through the slice or the pointer it lives in, and that one stays as it is while the arguments after it are computed: the call writes the part that the argument names where it is written. A later argument may change other parts, and may not replace, grow or move what the part is reached through"}
		if l.kind != loanHold {
			// The part lies behind more than one slice or pointer.
			d.Notes = []string{"a part that is lent for writing is found through the slices and the pointers it lives in, and those stay as they are while the arguments after it are computed: the call writes the part that the argument names where it is written. This part lies behind more than one of them, so nothing that is reached through " + through + " may change before the call is made"}
		}
	}
	if text := c.text(l.span); text != "" && !strings.HasPrefix(text, "&") && c.p.Types.Cloneable(c.f.Locals[l.holder].Type) {
		// A value of its own is a way out where the call only reads it, and where
		// `clone` can make one.
		d.Help = append(d.Help, "or lend the call a value of its own in place of "+arg+": a `clone`")
	}
	if c.f.Locals[l.holder].Receiver {
		// What is held is what the method is called on.
		d.Message = what + " " + does + " while the same call has " + c.receiving(l.span, what) + " as its receiver"
		d.Related[0].Text = "the method is called on " + arg + " here, as it is at this point"
		d.Notes = []string{c.receiverNote(l.holder, l.kind != loanHold)}
		if through && c.changesReceiver(l.holder) {
			d.Notes = append(d.Notes, windowThrough)
		}
		d.Help = []string{"compute the argument in a statement before the call, and pass the variable that holds the result"}
		if text := c.text(l.span); text != "" && !c.changesReceiver(l.holder) && c.p.Types.Cloneable(c.f.Locals[l.holder].Type) {
			d.Help = append(d.Help, "or call the method on a value of its own: a `clone` of "+arg+", made before the call, which does not have what the call changes")
		}
	}
	if x.acc.how == accMove {
		d.Code = diag.MovedWhileBorrowed
	}
	c.diags = append(c.diags, d)
}

// ledElsewhere reports whether what breaks a loan is that the borrow which its place starts at is given another place.
func (c *checker) ledElsewhere(x clash, l loan) bool {
	at := x.acc.place
	if x.acc.how != accWrite || at.Global || len(at.Proj) != 0 || at.Root != l.place.Root || !c.f.Locals[at.Root].Ref {
		return false
	}
	block := c.f.Blocks[x.block]
	if int(x.stmt) >= len(block.Stmts) {
		return true // the place that a call lends: a value that it returns is stored by a statement
	}
	s := block.Stmts[x.stmt]
	return s.Kind != mir.StmtAssign || s.Binds()
}

// ledBeforeCall reports a later argument of a call that gives a borrow another place, where an earlier argument or the receiver
// is what the borrow leads to (ruling of 2026-12-30).
func (c *checker) ledBeforeCall(x clash, l loan) {
	what, arg := c.quoted(x.acc.place, x.acc.span), c.argument(l.span)
	d := diag.Diagnostic{
		Code:    diag.ChangedWhileBorrowed,
		Message: what + " is given another place while an earlier argument of the same call lends what it leads to",
		Primary: diag.Label{Span: x.acc.span, Text: what + " is given another place here, before the call is made"},
		Related: []diag.Label{{Span: l.span, Text: arg + " is lent to the call here: the place that " + what + " leads to at this point"}},
		Notes:   []string{"a call is lent the place that an argument names where the argument is written, and a borrow names the one that it leads to there. A later argument may change what is in that place where the call writes it too, and may not have the borrow lead to another one"},
		Help:    []string{"compute the later argument in a statement before the call, and pass the variable that holds the result"},
	}
	if h := c.f.Locals[l.holder]; h.Receiver && h.Part && l.kind == loanKeep {
		d.Message = what + " is given another place by an argument of a call that calls what it leads to"
		d.Related[0].Text = "the function that is called here is " + arg + ", which " + what + " leads to at this point"
		if arg == what {
			d.Related[0].Text = "the function that is called here is the one that " + what + " leads to at this point"
		}
		d.Notes = []string{"a call calls the function that it names where it is written. An argument is computed before the call is made, and may not have a borrow that leads to the function lead to another one"}
		d.Help = []string{"compute the argument in a statement before the call, and pass the variable that holds the result"}
	} else if h.Receiver {
		d.Message = what + " is given another place while the same call has what it leads to as its receiver"
		d.Related[0].Text = "the method is called on " + arg + " here: the place that " + what + " leads to at this point"
		d.Help = []string{"compute the argument in a statement before the call, and pass the variable that holds the result"}
	}
	c.diags = append(c.diags, d)
}

// heldNote is the rule on the arguments of one call, as the messages give it.
const heldNote = "what an argument lends stays lent while the arguments after it are computed: the call sees the value as it is where the argument is written, so a later argument may read it, and may not change or move it"

// windowHeld is the same rule for a slice that a parameter declared `inout` takes.
const windowHeld = "a slice parameter declared `inout` without `var` is lent a window of the slice that is there where the argument is written. A later argument may change its elements, which the call sees, and may not grow or move the slice, or give the variable another one"

// windowThrough goes with it where such an argument reaches the slice by another name than its own.
const windowThrough = "what an argument does through a function value, or through a value that the slice is a part of, counts as a change of the slice itself, also where it writes an element alone"

// receiving returns the words for what a method is called on, where what names the value that
// an argument changes: "it" for the same value.
func (c *checker) receiving(span source.Span, what string) string {
	if text := c.argument(span); text != what && c.text(span) != "" {
		return text
	}
	return "it"
}

// receiverNote returns the rule by which holder holds what a method is called on while the
// arguments of the call are computed. deep is set where the receiver is a part that lies
// behind more than one slice or pointer.
func (c *checker) receiverNote(holder int32, deep bool) string {
	switch {
	case c.f.Locals[holder].Part && deep:
		return "a method that changes its receiver is called on the part that the call names where it is written. A part is found through the slices and the pointers it lives in, and this one lies behind more than one of them, so nothing that is reached through the first of them may change while the arguments of the call are computed"
	case c.f.Locals[holder].Part:
		return "a method that changes its receiver is called on the part that the call names where it is written. A part is found through the slice or the pointer it lives in, and that one stays as it is while the arguments of the call are computed: an argument may change other parts, and may not replace, grow or move what the part is reached through"
	case c.changesReceiver(holder) && deep:
		return "a slice receiver declared `inout` without `var` is a window of the slice that is there where the call is written. This slice is found through another one, so nothing that is reached through that one may change while the arguments of the call are computed"
	case c.changesReceiver(holder):
		return "a slice receiver declared `inout` without `var` is a window of the slice that is there where the call is written: an argument may change its elements, which the method sees, and may not grow or move the slice, or give the variable another one"
	}
	return "a receiver that is lent for reading stays lent while the arguments of the call are computed, as an argument does: the method sees the value as it is where the call is written, so an argument may read it, and may not change or move it"
}

// changesReceiver reports whether the method whose receiver holder holds is lent it for
// writing. The holder is used once more when every argument is computed, and the call follows.
func (c *checker) changesReceiver(holder int32) bool {
	for _, b := range c.f.Blocks {
		for _, s := range b.Stmts {
			if s.Kind != mir.StmtBorrow || s.Base.Global || s.Base.Root != holder {
				continue
			}
			t := b.Term
			for range c.f.Blocks {
				switch t.Kind {
				case mir.TermCall, mir.TermCallMethod:
					return len(t.Args) > 0 && t.Args[0].Pass == mir.PassInout
				case mir.TermSwitch, mir.TermIs:
					// A call through a union goes to the method of the member it holds.
					if len(t.Targets) == 0 {
						return false
					}
					t = c.f.Blocks[t.Targets[0]].Term
				default:
					if t.Then == 0 {
						return false
					}
					t = c.f.Blocks[t.Then].Term
				}
			}
		}
	}
	return false
}

// argument returns the words for an argument of a call, by its text in the program.
func (c *checker) argument(span source.Span) string {
	if text := c.text(span); text != "" {
		return "`" + text + "`"
	}
	return "this argument"
}

// againInLoop reports a borrow that a loop gives a place in some turn, where a deferred
// call of an earlier turn was given the borrow with `&` and holds what it referred to:
// the statement reached again borrows that place a second time, while the call holds
// it until the function returns.
func (c *checker) againInLoop(ls loans, x clash, l loan, name string, what string) {
	verb := "borrowed"
	if x.acc.how == accBorrowMut || l.kind == loanExcl {
		verb = "borrowed for writing"
	}
	d := diag.Diagnostic{
		Code:    diag.UsedWhileLent,
		Message: what + " is " + verb + " again in a later turn of the loop, while a deferred call of an earlier turn holds it",
		Primary: diag.Label{Span: x.acc.span, Text: "`" + name + "` borrows " + what + " here, and the loop may come back to this statement"},
	}
	if name == "" {
		// The `defer` statement borrows the place itself, in every turn.
		d.Primary.Text = "the deferred call of every turn borrows " + what + " here, and holds it until the function returns"
	}
	d.Notes = []string{"a deferred call that is given a borrow with `&` holds the place the borrow refers to until the function returns. Each turn of the loop that defers the call holds the place once more, and while one deferred call holds it, nothing else borrows it for writing"}
	d.Help = []string{"do in the loop what does not have to wait, or defer one call outside the loop that goes through the values again"}
	if made := c.madeOf(l); made != "" {
		d.Code = diag.BorrowOutlives
		d.Message = made + " does not live until the function returns, where a deferred call uses it"
		d.Primary.Text = "every turn of the loop makes another one in its place"
		d.Help = []string{deferCalls, "or do in the loop what does not have to wait"}
		d.Notes[0] = "a field of an interface type refers to an interface value. Where the view is given a value of another type, one is made of it for the call, and it is there until the same statement makes the next one"
		c.diags = append(c.diags, d)
		return
	}
	if name == "" {
		d.Notes[0] = "a deferred call holds what it is lent until the function returns. Each turn of the loop defers another call that is lent the same value, and while one deferred call holds it for writing, nothing else borrows it"
		c.diags = append(c.diags, d)
		return
	}
	for _, other := range ls.list {
		if other.via == viaDefer && !other.place.Global && other.place.Root == l.holder {
			d.Related = []diag.Label{{Span: other.span, Text: "a deferred call is given `" + name + "` here, and holds " + what + " through it until the function returns"}}
			break
		}
	}
	c.diags = append(c.diags, d)
}

// turnBorrowDeferred reports a deferred call that uses a borrow which a loop makes
// anew in every turn: the statement that makes the borrow runs again while the call
// still holds the one of the turn before.
func (c *checker) turnBorrowDeferred(ls loans, x clash, l loan, name string) {
	if c.turnWritten(ls, l, "`"+name+"`") || c.turnWrites(ls, x.loan, "`"+name+"`") {
		return
	}
	kind := "a borrow"
	for i, local := range c.f.Locals {
		if local.Name == name && int32(i) != l.holder && !local.Ref && local.Dependent {
			kind = "a window"
			if c.p.Types.Under(local.Type) == types.KindFunc {
				kind = "a function value"
			}
			break
		}
	}
	if h := c.f.Locals[l.holder]; h.Name == name && !h.Ref {
		kind = "a window"
		if c.p.Types.Under(h.Type) == types.KindFunc {
			kind = "a function value"
		}
	}
	d := diag.Diagnostic{
		Code:    diag.BorrowOutlives,
		Message: "`" + name + "` does not live until the function returns, where a deferred call uses it",
		Primary: diag.Label{Span: l.span, Text: "`" + name + "` is " + kind + " that the loop makes anew in every turn, and it ends with the turn"},
		Notes:   []string{"a deferred call runs when the function returns, and what it uses has to be there until then; a variable that a loop declares ends with every turn"},
		Help:    []string{"do in the loop what does not have to wait, or defer one call outside the loop that goes through the values again"},
	}
	// uses shows where the call was put off, and that it is a function literal.
	uses := func(other loan, of string) {
		d.Related = []diag.Label{{Span: other.span, Text: "a deferred call uses " + of + " here, and it runs when the function returns"}}
		if other.literal {
			d.Message = "`" + name + "` does not live until the function returns, where a deferred function literal uses it"
			d.Related[0].Text = "the deferred function literal uses " + of + " here, when the function returns"
		}
	}
	for _, other := range ls.list {
		if other.via == viaDefer && !other.place.Global && other.place.Root == l.holder {
			uses(other, "`"+name+"`")
			break
		}
	}
	for _, other := range ls.list {
		// The loan is held by a temporary that the variable was made from, as the
		// window of `w := &all[i:j]`: the deferred call is given the variable.
		if len(d.Related) == 0 && other.via == viaDefer && !other.place.Global && c.f.Locals[other.place.Root].Name == name {
			uses(other, "`"+name+"`")
		}
	}
	for _, other := range ls.list {
		// Or the call is given a borrow that was made from this one.
		if len(d.Related) > 0 || other.via != viaDefer || other.place.Global || c.f.Locals[other.place.Root].Name == "" {
			continue
		}
		if ls.madeFrom(other.place.Root, l.holder) {
			uses(other, "`"+c.f.Locals[other.place.Root].Name+"`, which was made from `"+name+"`,")
		}
	}
	c.diags = append(c.diags, d)
}

// turnWritten reports a deferred function literal that writes through a borrow of a turn. It returns false where there is none.
func (c *checker) turnWritten(ls loans, made loan, name string) bool {
	for _, other := range ls.list {
		if other.via != viaDefer || !other.literal || !other.mut || other.place.Global || other.place.Root != made.holder && !ls.madeFrom(other.place.Root, made.holder) {
			continue
		}
		if key := "written in " + strconv.Itoa(int(other.span.Start)); !c.said[key] {
			c.said[key] = true
			c.diags = append(c.diags, diag.Diagnostic{
				Code:    diag.BorrowOutlives,
				Message: name + " does not live until the function returns, where a deferred function literal writes through it",
				Primary: diag.Label{Span: made.span, Text: name + " is a borrow that the loop makes anew in every turn, and it ends with the turn"},
				Related: []diag.Label{{Span: other.span, Text: "the deferred function literal writes through " + c.derived(other.place.Root, name) + " here, when the function returns"}},
				Notes:   []string{"a deferred call runs when the function returns, and what it uses has to be there until then; a variable that a loop declares ends with every turn", readsInEachTurn},
				Help:    []string{onceOutside},
			})
		}
		return true
	}
	return false
}

// turnWrites reports a borrow of a turn that is written through, where a deferred function literal only reads through it:
// the calls of the other turns wait for what they are to read. It returns false where that is not the mistake.
func (c *checker) turnWrites(ls loans, id int32, name string) bool {
	l, at := ls.list[id], ls.wrote[id]
	if l.kind != loanExcl || !at.found || at.span.End <= at.span.Start || at.span == l.span {
		return false
	}
	reads, by := source.Span{}, int32(-1)
	for _, other := range ls.list {
		if other.via != viaDefer || other.place.Global || other.place.Root != l.holder && !ls.madeFrom(other.place.Root, l.holder) {
			continue
		}
		if !other.literal || other.mut {
			return false
		}
		if by < 0 {
			reads, by = other.span, other.place.Root
		}
	}
	if by < 0 {
		return false
	}
	lent, writer := c.lentAs(ls, l), name
	if through := c.madeFor(at.through); through != "" {
		writer = "`" + through + "`"
	}
	written := writer
	if writer != name {
		written = writer + ", which was made from " + name + ","
	}
	c.diags = append(c.diags, diag.Diagnostic{
		Code:    diag.ChangedWhileBorrowed,
		Message: lent + " may be changed through " + writer + " while a deferred function literal of an earlier turn uses it",
		Primary: diag.Label{Span: at.span, Text: written + " is written through here, in every turn of the loop"},
		Related: []diag.Label{{Span: l.span, Text: name + " borrows " + lent + " here"}, {Span: reads, Text: "the deferred function literal uses " + c.derived(by, name) + " here, when the function returns"}},
		Notes:   []string{"the calls that all turns defer run when the function returns, and what they use stays as it is until then: two turns may borrow one place, and the second would change what the call of the first reads"},
		Help:    []string{"write in a loop of its own before this one, so that the borrow of this loop only reads", deferCopied},
	})
	return true
}

// closesTurn reports whether a statement is the last part of the head of a `for`, which runs at the end of every turn.
func (c *checker) closesTurn(at source.Span) bool {
	const reach = 32 // blanks stand between the statement and the body
	behind := c.p.File.Slice(source.Span{Start: at.End, End: min(at.End+reach, c.f.Span.End)})
	return strings.HasPrefix(strings.TrimLeft(behind, " \t"), "{")
}

// derived returns how a message calls a borrow that was made from the one it calls name, or that one itself.
func (c *checker) derived(local int32, name string) string {
	if own := c.f.Locals[local].Name; own != "" && "`"+own+"`" != name {
		return "`" + own + "`, which was made from " + name + ","
	}
	return name
}

// lentAs returns how a message calls what a loan is of. Where a temporary leads there, as in a loop over `&xs`, that is what
// the temporary was lent.
func (c *checker) lentAs(ls loans, l loan) string {
	place := l.place
	for range ls.list {
		if _, named := c.variable(place); named || place.Global {
			break
		}
		next := place
		for _, other := range ls.list {
			if other.holder == place.Root {
				next = other.place
				break
			}
		}
		if next.Root == place.Root && !next.Global {
			break
		}
		place = next
	}
	return c.quoted(place, l.span)
}

// between returns the note on two variables, where a loan was made for the one, maker, and the use that keeps
// a loan alive is of the other, holder: how the one came to have what the other borrowed. There is none where
// the loans do not tell.
func (c *checker) between(ls loans, l loan, holder string, maker string) []string {
	h, m := "`"+holder+"`", "`"+maker+"`"
	switch {
	case c.cameOf(ls, holder, maker, false):
		return []string{h + " was made from " + m + ": a borrow that is made from another keeps in use what the first one borrowed"}
	case c.cameOf(ls, maker, holder, false):
		return []string{m + " was made from " + h + ", and leads to the same value: what the value is given through " + m + ", " + h + " finds there"}
	}
	for i, v := range c.f.Locals {
		// What the loan is of is no value that was given something through the one.
		if v.Name != "" && v.Name != holder && v.Name != maker && (l.place.Global || l.place.Root != int32(i)) && c.cameOf(ls, maker, v.Name, false) && c.cameOf(ls, holder, v.Name, false) {
			of := "`" + v.Name + "`"
			return []string{m + " and " + h + " were both made from " + of + ": what " + of + " is given through " + m + ", " + h + " keeps in use as well"}
		}
	}
	if c.cameOf(ls, holder, maker, true) {
		return []string{h + " was given what " + m + " holds, and keeps in use what " + m + " borrowed"}
	}
	for _, v := range c.f.Locals {
		if v.Name != "" && v.Name != holder && v.Name != maker && c.cameOf(ls, v.Name, holder, false) && c.cameOf(ls, v.Name, maker, true) {
			return []string{h + " was given what " + m + " holds through `" + v.Name + "`, and keeps in use what " + m + " borrowed"}
		}
	}
	return []string{}
}

// cameOf reports whether the variable with one name was made from the one with another, by way of others too: it
// borrows from it, or is a copy of it. With given it counts too that a view was given what another one holds.
func (c *checker) cameOf(ls loans, name string, from string, given bool) bool {
	ways := []int32{}
	for i := range c.f.Locals {
		if c.madeFor(int32(i)) == name {
			ways = append(ways, int32(i))
		}
	}
	for i := 0; i < len(ways); i++ {
		for _, l := range ls.list {
			if l.holder != ways[i] || l.place.Global || l.adds && !given {
				continue
			}
			if c.madeFor(l.place.Root) == from {
				return true
			}
			if !holdsLocal(ways, l.place.Root) {
				ways = append(ways, l.place.Root)
			}
		}
	}
	return false
}

// madeFrom reports whether a borrow was made from another one, by way of others too.
func (ls loans) madeFrom(local int32, from int32) bool {
	ways := []int32{local}
	for i := 0; i < len(ways); i++ {
		for _, l := range ls.list {
			if l.holder != ways[i] || l.place.Global {
				continue
			}
			if l.place.Root == from {
				return true
			}
			if !holdsLocal(ways, l.place.Root) {
				ways = append(ways, l.place.Root)
			}
		}
	}
	return false
}

// isDeferHolder reports whether a local stands for the calls a `defer` statement
// holds back.
func (c *checker) isDeferHolder(local int32) bool {
	l := c.f.Locals[local]
	return l.Dependent && !l.Ref && l.Name == "" && c.p.Types.Underlying(l.Type) == types.Int
}

// isDeferred reports whether what stands at a place in the program is the function that a
// `defer` statement calls: the word stands right before it.
func (c *checker) isDeferred(at source.Span) bool {
	const reach = 32 // blanks and an opening parenthesis may stand between the two
	from := source.Span{Start: max(at.Start-reach, 0), End: at.Start}
	return strings.HasSuffix(strings.TrimRight(c.p.File.Slice(from), " \t("), "defer")
}

// ledWhileKept tells of a view that the body of a loop over a function gives another value, where a deferred call reaches
// the view when the function returns, and the body changes what the view borrows.
//
// Where the body is refused for what it does itself, that is what is told.
func (c *checker) ledWhileKept(ls *loans, x clash, l loan, what string) {
	if s, ok := ls.stmtAt(int(x.block), int(x.stmt)); ok {
		c.begins[len(c.diags)] = refused(c.p.Funcs[s.Func])
	}
	changed := "what " + what + " borrows"
	if name, ok := c.part(x.other.place); ok {
		changed = "`" + name + "`"
	}
	who := "a deferred call"
	if l.literal {
		who = "a deferred function literal"
	}
	given := what
	if "`"+c.p.File.Slice(x.acc.span)+"`" != what {
		given = "what " + what + " is given" // by way of another variable
	}
	c.diags = append(c.diags, diag.Diagnostic{
		Code:    diag.ChangedWhileBorrowed,
		Message: what + " is given another value by the body of the loop while " + who + " uses it",
		Primary: diag.Label{Span: x.acc.span, Text: given + " borrows from " + changed + " here, which the body of the loop changes as well"},
		Related: []diag.Label{{Span: l.span, Text: who + " uses " + what + " when the function returns"}},
		Notes:   []string{"a panic may leave the loop anywhere in a turn, and the deferred call runs then: so nothing that " + what + " is given in the body may borrow from what the body changes"},
		Help:    []string{"write the `defer` statement behind the loop", "or call the function at the end, in place of deferring it"},
	})
}

// ledWhileRanged reports a borrow or a window that the body of a loop gives another place, where the function literal that the
// range clause writes uses it: the literal runs the turns, so it is in use from the first of them to the last.
func (c *checker) ledWhileRanged(x clash) {
	name := c.f.Locals[x.acc.place.Root].Name
	other, note := "place", "a function literal borrows what a borrow refers to where the literal is written, and goes on with that place whatever the borrow is given later. In Go the literal shares the variable itself and follows it, so cb refuses the program in place of giving it another meaning"
	if !c.f.Locals[x.acc.place.Root].Ref {
		other, note = "value", "a function literal reaches a variable where it is, and borrows what the variable holds where the literal is written: what the variable is given later was never lent to it"
	}
	c.diags = append(c.diags, diag.Diagnostic{
		Code:    diag.ChangedWhileBorrowed,
		Message: "`" + name + "` is given another " + other + " by the body of a loop, while the function literal that is looped over uses it",
		Primary: diag.Label{Span: x.acc.span, Text: "`" + name + "` is given another " + other + " here"},
		Related: []diag.Label{{Span: x.use, Text: "the loop runs its body from inside this function literal, which uses `" + name + "` here"}},
		Notes:   []string{note},
		Help:    []string{"declare a second variable for the other " + other + ", and leave `" + name + "` as it is"},
	})
}

// inLoopBody reports whether a clash is about what the body of a loop over a function gives a borrow while a function literal
// has it (see ledWhileCaptured), and whether the literal is used in that body.
func (c *checker) inLoopBody(x clash) (bool, bool) {
	stmts := c.f.Blocks[x.block].Stmts
	if !x.turned || int(x.stmt) >= len(stmts) {
		return false, false
	}
	body := c.p.Funcs[stmts[x.stmt].Func].Span
	return true, body.Start <= x.use.Start && x.use.End <= body.End
}

// panicEnds reports whether a variable of the body of a loop over a function ends where a panic leaves the body. The
// deferred calls run after that, when the function around the loop is left.
func (c *checker) panicEnds(x clash) bool {
	return c.f.Loop && x.acc.how == accFree && c.f.PanicComes(int(x.block))
}

// heldByDefer reports a use of a place that a deferred call forbids: the call holds
// what it was given until the function returns.
func (c *checker) heldByDefer(ls loans, x clash, l loan, what string, lent string) {
	if name := c.borrowOfTurn(x, l); name != "" {
		s := c.f.Blocks[x.block].Stmts[x.stmt]
		for id, made := range ls.list {
			if made.span == l.span && made.holder == s.Dest.Root && (c.turnWritten(ls, made, name) || c.turnWrites(ls, int32(id), name)) {
				return
			}
		}
	}
	if c.usedAndGiven(x, l, lent) {
		return
	}
	d := diag.Diagnostic{}
	runs := "the deferred call runs here"
	given := diag.Label{Span: l.span, Text: lent + " is lent to a deferred call here, until the function returns"}
	if l.kind == loanKeep {
		given.Text = "a deferred call uses " + lent + " here, and it runs when the function returns"
	}
	method := l.kind == loanShared && c.text(l.carrier) != "" // a method value that a variable holds
	if method {
		given.Text = "`" + c.text(l.carrier) + "` holds " + lent + " as its receiver from here on"
		runs = "a deferred call uses `" + c.text(l.carrier) + "` here, when the function returns"
	}
	if x.acc.how == accFree && !x.acc.place.Global && c.f.Locals[x.acc.place.Root].Slot {
		// The holder of a field that a deferred literal takes over ends with the variable.
		name, _, _ := strings.Cut(c.f.Locals[x.acc.place.Root].Name, ".")
		what = "`" + name + "`"
	}
	if x.acc.how == accFree && !x.acc.place.Global && c.f.Locals[x.acc.place.Root].Dependent {
		// One mistake, one message: a window or a borrow that a loop declares ends
		// with every turn, which may have been said where the loop makes it again.
		key := "turn " + strconv.Itoa(int(l.holder))
		if c.said[key] {
			return
		}
		c.said[key] = true
	}
	switch {
	case x.acc.how == accFree:
		c.said["gone "+strconv.Itoa(int(x.acc.span.Start))] = true
		// A `continue`, a `break`, a `return` and the end of the block all end the variable.
		// That is one mistake, and the last of these places is shown.
		key := "deferred " + strconv.Itoa(int(l.span.Start)) + " " + strconv.Itoa(int(x.acc.place.Root))
		turn := c.f.Loop || c.comesRound(x.block)
		_, named := c.variable(x.acc.place)
		if at, told := c.told[key]; told {
			if x.acc.span.Start > c.diags[at].Related[0].Span.Start && !c.panicEnds(x) {
				c.diags[at].Related[0].Span = x.acc.span
			}
			if named && turn {
				c.diags[at].Help = c.deferGone(l, what, method, true)
			}
			return
		}
		c.told[key] = len(c.diags)
		d.Code = diag.BorrowOutlives
		d.Message = what + " does not live until the function returns, where a deferred call uses it"
		d.Primary = given
		d.Related = []diag.Label{{Span: x.acc.span, Text: what + " is freed here, where its scope ends"}}
		d.Notes = []string{"a deferred call runs when the function returns, and what it uses has to be there until then; a variable is freed where the block that declares it ends, and a variable that a loop declares at the end of every turn"}
		if !x.acc.place.Global && c.f.Locals[x.acc.place.Root].Dependent {
			d.Related[0].Text = what + " ends here, with the block that declares it"
			d.Notes = []string{"a deferred call runs when the function returns, and what it uses has to be there until then; a variable ends where the block that declares it ends, and a variable that a loop declares at the end of every turn"}
			if c.f.Loop && mir.BoundTo(c.f, x.acc.place.Root) >= 0 {
				d.Related[0].Text = "the turn ends here, and the " + what + " that the body has in it"
				d.Notes = []string{"the body of a loop over a function that gives " + what + " another window has a variable of its own for it in each turn; a deferred call runs when the function returns, and what it uses has to be there until then"}
			}
		}
		if c.panicEnds(x) {
			d.Related[0].Text = "where this panics, the body of the loop is left, and " + what + " ends with it"
		}
		d.Help = c.deferGone(l, what, method, turn)
		if !named {
			// A value the statement made, which no variable holds, lent to be changed.
			d.Message = "a value that no variable holds does not live until the function returns, where a deferred call uses it"
			d.Primary.Text = "the deferred call is lent a value that no variable holds here, and it runs when the function returns"
			d.Related[0].Text = "the value is freed here, where its statement ends"
			if c.panicEnds(x) {
				d.Related[0].Text = "where this panics, the body of the loop is left, and the value ends with it"
			}
			d.Notes = []string{"a deferred call runs when the function returns, and what it is lent has to be there until then; a value that no variable holds is freed when its statement ends"}
			d.Help = []string{"give the value a name in the outermost block of the function, and defer the call with that variable"}
			if !x.acc.place.Global && c.f.Locals[x.acc.place.Root].Slot {
				d.Message = "what a function literal took over does not live until the function returns, where a deferred call uses it"
				d.Primary.Text = "this literal takes over what it gives away, and the deferred call runs when the function returns"
				d.Related[0].Text = "what the literal took over is freed here, where the scope of the literal ends"
				d.Notes = []string{"a deferred call runs when the function returns, and what it uses has to be there until then; what a function literal took over is freed with the literal, where the block that holds it ends"}
				d.Help = []string{"give the value to a deferred function literal as an argument, as in `defer func(v sink T) { ... }(v)`: each deferred call then owns what it was given", "or put what the block does into a function of its own: a call that it defers runs when that function returns"}
			}
		}
	case x.acc.how == accMove:
		d.Code = diag.MovedWhileBorrowed
		d.Message = what + " is moved while a deferred call still needs it"
		d.Primary = diag.Label{Span: x.acc.span, Text: what + " is moved here"}
		d.Related = []diag.Label{given}
		d.Notes = []string{"a deferred call runs when the function returns, and what it uses has to be there until then; a value that is moved is no longer there"}
		d.Help = []string{"give the deferred call a value of its own: a copy or a `clone`", "or give the value to the deferred call itself, through a parameter that is declared `sink`"}
		if !x.acc.place.Global && l.literal && c.f.Locals[x.acc.place.Root].Kind == mir.LocalResult && len(x.acc.place.Proj) == 0 {
			d.Help = append(d.Help, "or leave it where it is: a result is not moved by a `return` alone, nor by one that names it in its own position, where no value after it can change it: give the other results their values first")
		}
		if method {
			d.Notes = []string{"a method value is called on the receiver that it was made with, and a deferred call runs when the function returns: the receiver has to be there until then, and a value that is moved is no longer there"}
			d.Help = []string{"give the method value a receiver of its own: a variable that is declared for it, with a copy or a `clone` of " + lent}
		}
	default:
		d.Code = diag.ChangedWhileBorrowed
		note := "a deferred call holds what it was lent from the `defer` statement to the return of the function: until then the value may be read, and may not be changed, moved or freed"
		if l.kind == loanExcl || (l.kind == loanKeep && l.mut && l.where) {
			// Also a window variable that the deferred call writes through.
			d.Code = diag.UsedWhileLent
			given.Text += ", to be written"
			if l.kind == loanKeep {
				given.Text = "a deferred call writes through " + lent + " here, when the function returns"
			}
			note = "a deferred call that was lent a value for writing has it to itself from the `defer` statement to the return of the function: until then no other name reads or changes the value"
		}
		d.Message = what + " " + did(x.acc.how) + " while it is lent to a deferred call"
		d.Primary = diag.Label{Span: x.acc.span, Text: what + " " + did(x.acc.how) + " here"}
		d.Related = []diag.Label{given}
		d.Notes = []string{note}
		d.Help = []string{"give the deferred call a value of its own: a copy or a `clone`", "or defer a function literal that names " + lent + ": a literal uses the variable as it is when the function returns"}
		if t := mir.PlaceType(c.p, c.f, l.place); !c.p.Types.IsCopy(t) && !c.p.Types.Cloneable(t) {
			// A value with a cleanup method is neither copied nor cloned.
			d.Help = []string{"defer a function literal that names " + lent + ": a literal uses the variable as it is when the function returns", "or give the value to the deferred call itself, through a parameter that is declared `sink`, and keep the new value in a variable of its own"}
		}
		switch {
		case method:
			held := lent
			if what == lent {
				held = "it"
			}
			d.Message = what + " " + did(x.acc.how) + " while `" + c.text(l.carrier) + "` holds " + held + " as its receiver, for a deferred call"
			d.Notes = []string{"a method value is called on the receiver that it was made with, and a deferred call runs when the function returns: until then the receiver may be read, and may not be changed, moved or freed"}
			d.Help = []string{"make the change before the method value is made", "or defer a function literal that calls the method on " + lent + ": a literal uses the variable as it is when the function returns"}
			if t := mir.PlaceType(c.p, c.f, l.place); x.acc.span.End <= given.Span.Start && (c.p.Types.IsCopy(t) || c.p.Types.Cloneable(t)) {
				// The change of the next turn of a loop.
				d.Help[0] = "give the method value a receiver of its own in each turn of the loop: a variable that is declared for it there, with a copy or a `clone` of " + lent
			}
		case l.literal:
			// What a deferred function literal uses of the function around it. It
			// reaches where it is a variable that owns its value, and one that was
			// declared with `&` from a place; anything else that it borrows, as a
			// window, it holds from the `defer` statement on.
			held := lent
			if what == lent {
				held = "it"
			}
			runs = "the deferred function literal runs here"
			d.Message = what + " " + did(x.acc.how) + " while a deferred function literal holds " + held
			given.Text = "the deferred function literal uses " + lent + " here, when the function returns"
			d.Notes = []string{"a deferred function literal runs when the function returns. It reaches a variable where the variable is, when that one owns its value or was declared with `&` from one place; anything else that it borrows, as a window, it holds from the `defer` statement to the return of the function, and until then what is borrowed may be read, and may not be changed, moved or freed"}
			if l.kind == loanExcl {
				d.Message += " for writing"
				given.Text = "the deferred function literal writes through " + lent + " here, when the function returns"
				d.Notes = []string{"a deferred function literal runs when the function returns. It reaches a variable where the variable is, when that one owns its value or was declared with `&` from one place; anything else that it writes through, as a window, it holds from the `defer` statement to the return of the function, and until then no other name reads or changes what is borrowed"}
			}
			d.Related = []diag.Label{given}
			d.Help = []string{"use " + what + " for the last time before the `defer` statement", "or name in the literal the variable that owns the value, in place of the borrow: the literal then uses that variable as it is when the function returns"}
		case l.kind == loanExcl && c.p.Types.Under(mir.PlaceType(c.p, c.f, l.place)) == types.KindFunc:
			// A function value that a deferred call is made through, or is lent.
			verb := did(x.acc.how)
			if x.acc.how == accBorrowMut || x.acc.how == accLendMut {
				verb = "is called"
			}
			d.Message = what + " " + verb + " while a deferred call holds it"
			d.Primary.Text = what + " " + verb + " here"
			given.Text = lent + " is lent to a deferred call here, until the function returns: the call may call it"
			if c.isDeferred(l.span) {
				given.Text = lent + " is held for a deferred call here, until the function returns: the call is made through it"
			}
			d.Related = []diag.Label{given}
			d.Notes = []string{"a call through a function value needs the variable that holds the function to itself, since the function may change what it captured; a deferred call has the variable from the `defer` statement to the return of the function"}
			d.Help = []string{"defer a call of the function by its name where it has one: a function that is named is no variable, and nothing holds it", "or use " + what + " for the last time before the `defer` statement"}
			if x.acc.span == l.span {
				// The statement is reached again: a loop.
				d.Message = "a loop defers more than one call through " + lent
				d.Primary = diag.Label{Span: l.span, Text: "a call through " + lent + " is deferred here and holds " + lent + " until the function returns, and the next turn of the loop defers another"}
				d.Related = []diag.Label{}
				runs = "the deferred calls run here"
				d.Help = []string{"defer a call of the function by its name where it has one: a function that is named is no variable, and nothing holds it", "or defer one function literal after the loop, which makes the calls through " + lent + " when the function returns"}
			}
		}
		if at := l.place; l.where && x.acc.how == accWrite && !at.Global && len(at.Proj) == 0 && !x.acc.place.Global && x.acc.place.Root == at.Root && len(x.acc.place.Proj) == 0 && c.f.Locals[at.Root].Dependent && !c.f.Locals[at.Root].Ref {
			// A variable that holds a window or a function value is given another one
			// while a deferred call reaches the variable.
			d.Message = what + " is given another value while a deferred call reaches it"
			d.Primary.Text = what + " is given another value here"
			d.Notes = []string{"a deferred call reaches a variable where it is, and borrows what the variable holds where the `defer` statement stands: what the variable is given later was never lent to the call, and may be gone when the function returns"}
			d.Help = []string{"declare a second variable for the other value, and leave " + what + " as it is"}
			if !ls.givenBits(l.holder, c.f.Locals[at.Root].Type) {
				// Otherwise the program does so, beside an argument that refers to another variable.
				d.Help = append(d.Help, "or pass what "+what+" holds now to the deferred function as an argument that is only read")
			}
			if l.literal {
				d.Message = what + " is given another value while a deferred function literal reaches it"
				d.Notes = []string{"a deferred function literal reaches a variable where it is, and borrows what the variable holds where the `defer` statement stands: what the variable is given later was never lent to the literal, and may be gone when the function returns"}
			}
		}
		if x.again && !x.acc.place.Global && !c.f.Locals[x.acc.place.Root].Ref {
			// A variable that holds a window is given another one while a deferred
			// function literal reaches the variable: the words above say so.
		} else if x.again {
			// A borrow is made to refer to another place while a deferred function
			// literal uses it.
			d.Message = what + " is given another place while a deferred function literal uses it"
			d.Primary.Text = what + " is given another place here"
			d.Notes = []string{againNote, "a deferred function literal runs when the function returns, so it uses the borrow from the `defer` statement to the return of the function"}
			d.Help = []string{"declare a second variable for the other place, and leave " + what + " as it is", "or name in the literal the variable that owns the value, in place of the borrow: the literal then uses that variable as it is when the function returns"}
			uses := "a deferred function literal uses it"
			if !l.literal {
				// A deferred call that was given the borrow with `&`.
				uses = "a deferred call uses it"
				d.Message = what + " is given another place while a deferred call uses it"
				d.Notes = []string{"a deferred call that is given a borrow with `&` is given the place that the borrow refers to where the `defer` statement stands, and it reaches that place when the function returns. The function goes on using the borrow until then, and the borrow stays with that place"}
				d.Help = []string{"declare a second variable for the other place, and leave " + what + " as it is"}
				if l.carrier.End > l.carrier.Start {
					// A function literal that a variable holds, and that is deferred.
					d.Notes = []string{againNote, "the literal is deferred through the variable that holds it, so it uses the borrow from the `defer` statement to the return of the function"}
				}
			}
			if !x.acc.place.Global && c.placedOnce(x.acc.place.Root) {
				// The one statement that gives the borrow its place is its declaration,
				// which a loop reaches again: the borrow is that of a turn.
				d.Code = diag.BorrowOutlives
				d.Message = what + " does not live until the function returns, where " + uses
				d.Primary.Text = what + " is a borrow that the loop makes anew in every turn, and it ends with the turn"
				d.Notes = []string{"a deferred call runs when the function returns, and what it uses has to be there until then; a variable that a loop declares ends with every turn"}
				d.Help = []string{onceOutside}
				for _, made := range ls.list {
					if made.holder == x.acc.place.Root && made.span == x.acc.span && c.turnWritten(ls, made, what) {
						return
					}
				}
			}
		}
		if name := c.borrowOfTurn(x, l); name != "" {
			// The body of a loop over a function makes a borrow while the call of an earlier turn
			// has the one of that turn.
			d.Code = diag.BorrowOutlives
			d.Message = name + " does not live until the function returns, where a deferred call uses it"
			d.Primary.Text = name + " is a borrow that the loop makes anew in every turn, and it ends with the turn"
			d.Related = []diag.Label{}
			d.Notes = []string{"a deferred call runs when the function returns, and what it uses has to be there until then; a variable that a loop declares ends with every turn"}
			d.Help = []string{onceOutside}
		}
	}
	// A use that lies around the mistake is the way out of a call that panics, which
	// says nothing to the reader.
	around := x.use.Start <= d.Primary.Span.Start && d.Primary.Span.End <= x.use.End
	if x.use.End > x.use.Start && !around && x.acc.how != accFree {
		d.Related = append(d.Related, diag.Label{Span: x.use, Text: runs})
	}
	c.diags = append(c.diags, d)
}

// deferGone returns the ways out for a variable that ends before a deferred call that uses
// it has run. turn is set where a turn of a loop declares the variable.
func (c *checker) deferGone(l loan, what string, method bool, turn bool) []string {
	T, help := c.p.Types, []string{}
	t := mir.PlaceType(c.p, c.f, l.place)
	name := strings.Trim(what, "`")
	switch {
	case method:
		// The function value holds its receiver, and no other can be given to the call.
	case !l.literal && T.Under(t) == types.KindFunc && c.isDeferred(l.span):
		// It keeps what it captured in the frame of the function, or in that of the body of a
		// loop, which ends with the turn.
		help = append(help, deferItself)
	case !l.literal && T.Under(t) == types.KindFunc:
		help = append(help, deferWhole)
	case c.f.Locals[l.place.Root].Carried && l.literal:
		help = append(help, "make the function value in the deferred function literal: it is then made where it is used, when the function returns")
	case c.f.Locals[l.place.Root].Carried:
		// It borrows, and has no clone and cannot be given away.
		help = append(help, deferWhole)
	case l.literal || l.carrier.End > l.carrier.Start || c.f.Locals[l.place.Root].Dependent:
		// A function literal names the variable, the deferred one or one that a variable
		// holds, or the variable is a window.
		help = append(help, "to use the value it has now, pass it to the deferred function as an argument: an argument is computed where the `defer` statement stands, and a copy, a `clone` or a value that is given away belongs to the call")
	case l.kind == loanShared && T.Cloneable(t):
		help = append(help, deferCloned)
	case len(l.place.Proj) == 0:
		help = append(help, "defer a function literal that takes the value over, as in `defer func("+name+" sink "+T.String(t)+") { ... }("+name+")`: the value then belongs to the call, which frees it when it has run")
	}
	out := "declare " + what + " in the outermost block of the function, so that it lives until the function returns"
	if turn {
		out = oneTurn
	}
	if len(help) > 0 {
		out = "or " + out
	}
	help = append(help, out)
	return help
}

// borrowOfTurn returns the name of the borrow that the statement of a clash declares in the body of a loop over
// a function, where a call that an earlier turn put off holds what that turn borrowed there, or "".
func (c *checker) borrowOfTurn(x clash, l loan) string {
	if !c.f.Loop || x.acc.span != l.span || x.stmt < 0 || int(x.stmt) >= len(c.f.Blocks[x.block].Stmts) {
		return ""
	}
	s := c.f.Blocks[x.block].Stmts[x.stmt]
	if s.Kind != mir.StmtBorrow || s.Dest.Global || len(s.Dest.Proj) > 0 || !c.f.Locals[s.Dest.Root].Ref || !c.placedOnce(s.Dest.Root) {
		return ""
	}
	name, named := c.variable(s.Dest)
	if !named {
		return ""
	}
	return "`" + name + "`"
}

// placedOnce reports whether one statement of the function gives a borrow its place:
// its declaration.
func (c *checker) placedOnce(local int32) bool {
	count := 0
	for _, block := range c.f.Blocks {
		for _, s := range block.Stmts {
			if (s.Kind == mir.StmtBorrow || s.Kind == mir.StmtAssign) && !s.Dest.Global && s.Dest.Root == local && len(s.Dest.Proj) == 0 {
				count++
			}
		}
	}
	return count == 1
}

// placedAgain reports whether a borrow or a window is given a place by more than one
// statement: one that borrows, or that copies another borrow or window into it. An
// assignment of a value, as `names = append(names, 2)`, writes through the borrow and
// gives it no other place.
func (c *checker) placedAgain(local int32) bool {
	count := 0
	for _, block := range c.f.Blocks {
		for _, s := range block.Stmts {
			if s.Dest.Global || s.Dest.Root != local || len(s.Dest.Proj) > 0 {
				continue
			}
			switch {
			case s.Kind == mir.StmtBorrow:
				count++
			case s.Kind == mir.StmtAssign && s.Rv == mir.RvUse && (s.A.Kind == mir.OperandCopy || s.A.Kind == mir.OperandMove) && !s.A.Place.Global:
				if from := c.f.Locals[s.A.Place.Root]; from.Ref || from.Dependent {
					count++
				}
			}
		}
	}
	return count > 1
}

// againNote says why a borrow that a function literal uses is not given another place.
const againNote = "a function literal borrows what a borrow refers to where the literal is written, and goes on with that place whatever the borrow is given later. In Go the literal shares the variable itself and follows it, so cb refuses the program in place of giving it another meaning"

// deferredClash reports what one deferred call does, when it runs, to a value that
// another deferred call was lent.
func (c *checker) deferredClash(ls loans, x clash) {
	l := ls.list[x.loan]
	what := c.quoted(x.acc.place, x.acc.span)
	lent := c.quoted(l.place, l.span)
	verb := "reads"
	if x.acc.how == accWrite {
		verb = "changes"
	}
	d := diag.Diagnostic{
		Code:    diag.ChangedWhileBorrowed,
		Message: "a deferred call " + verb + " " + what + " while another deferred call has it lent",
		Primary: diag.Label{Span: x.acc.span, Text: "this deferred call " + verb + " " + what + " when it runs"},
		Related: []diag.Label{{Span: l.span, Text: lent + " is lent to this deferred call until the function returns"}},
		Notes:   []string{"the deferred calls of a function run when it returns, the last one deferred first, and each runs to its end before the next one begins: what a call was lent has to stay as it is until that call has run, so the calls deferred after it leave it alone"},
		Help:    []string{"give the call that was lent " + lent + " a value of its own: a copy or a `clone`", "or defer one function literal that does both, in the order that is meant"},
	}
	if x.runs == x.waits && x.acc.span != l.span {
		// One argument of a call is lent the value, and another one, or the literal that is
		// called, reaches it as well. Each turn of a loop defers another call, and this one is
		// wrong by itself.
		d.Message = "a deferred call " + verb + " " + what + ", which the same call is lent as well"
		d.Primary.Text = "the deferred call " + verb + " " + what + " here, when it runs"
		d.Related[0].Text = lent + " is lent to the same call here, until it has run"
		d.Notes = []string{"what a call is lent for writing, nothing else in it reaches until it has run, and what it is lent for reading, nothing in it changes"}
		d.Help = []string{"give the call " + lent + " once, and let it do both through that", "or give it a value of its own for what is only read: a copy or a `clone`"}
	}
	if x.kept >= 0 {
		c.keptView(ls, x, &d, what, lent, verb)
	} else if name := c.makerOf(ls, l); l.via != viaDefer && name != "" {
		// The loan is a borrow that a variable of the program holds, and the deferred
		// call was given the borrow, or something made from it: the label stands at
		// the borrow, not at a `defer` statement.
		d.Related[0].Text = "`" + name + "` borrows " + lent + " here, and a deferred call is lent that borrow until the function returns"
		same := false
		if x.acc.from != 0 {
			// The call that does this is given that borrow itself.
			if s, ok := ls.stmtAt(int(x.acc.from-1)>>16, int(x.acc.from-1)&0xffff); ok && s.Kind == mir.StmtAssign && s.Rv == mir.RvDefer {
				for _, arg := range s.Passed() {
					o := arg.Value
					same = same || (o.Kind == mir.OperandCopy && !o.Place.Global && c.f.Locals[o.Place.Root].Name == name)
				}
			}
		}
		if !same {
			// The deferred call that holds the borrow: where it uses it.
			literal := false
			for _, other := range ls.list {
				if other.via == viaDefer && !other.place.Global && c.f.Locals[other.place.Root].Name == name && other.span != x.acc.span {
					through := "reads"
					if other.mut || l.kind == loanExcl {
						through = "writes"
					}
					d.Related = append(d.Related, diag.Label{Span: other.span, Text: "a deferred call uses `" + name + "` here, and " + through + " " + lent + " through it when it runs"})
					literal = other.literal
					break
				}
			}
			if l.kind == loanExcl {
				// The call that holds the borrow writes through it: a copy of the
				// value would take the change away from where it is read.
				d.Help = []string{"or defer one function literal that does both, in the order that is meant, and reaches the value through " + lent + " alone"}
				if text := c.text(l.span); strings.HasPrefix(text, "&") && len(text) > 1 {
					owner := strings.TrimPrefix(text, "&")
					first := "let the deferred call that uses `" + name + "` write `" + owner + "` in place of `" + name + "`: a deferred function literal reaches the variable that owns the value as it is when the function returns, so no borrow is held until then"
					if !literal {
						// The deferred call is a function value that a variable holds,
						// and such a literal borrows from where it is written.
						first = "defer the function literal that uses `" + name + "` itself, as `defer func() { ... }()`, and write `" + owner + "` in it in place of `" + name + "`: a deferred function literal reaches the variable that owns the value as it is when the function returns, so no borrow is held until then"
					}
					help := []string{first}
					help = append(help, d.Help...)
					d.Help = help
				} else {
					d.Help[0] = strings.TrimPrefix(d.Help[0], "or ")
				}
			}
		}
		if same {
			d.Message = "a deferred call " + verb + " " + what + " while it uses `" + name + "`, which borrows from it"
			d.Primary.Text = "the deferred call " + verb + " " + what + " here, when it runs"
			d.Related[0].Text = "`" + name + "` borrows " + lent + " here, and the deferred call uses that borrow when it runs"
			d.Notes = []string{"a borrow that a deferred call uses lends its place until the call has run: until then the place is reached through the borrow, by the deferred call too"}
			d.Help = []string{"reach the value through `" + name + "` in the deferred call", "or leave `" + name + "` out of the deferred call and name only the variable that owns the value: a deferred function literal uses such a variable as it is when the function returns"}
		}
	}
	if x.runs != x.waits {
		meant := "that was lent " + lent
		if x.kept >= 0 {
			meant = "that uses " + c.quoted(ls.list[x.kept].place, ls.list[x.kept].span)
		}
		c.deferredOrder(ls, x, &d, meant)
	}
	if l.kind == loanExcl {
		d.Code = diag.UsedWhileLent
	}
	c.diags = append(c.diags, d)
}

// keptView words the message of a clash between what a deferred call does and a view that a
// deferred call uses, which is reached where it is: what the view borrows at the return is
// changed before the view is used, by another call or by the same one.
func (c *checker) keptView(ls loans, x clash, d *diag.Diagnostic, what string, lent string, verb string) {
	l, kept := ls.list[x.loan], ls.list[x.kept]
	view := c.quoted(kept.place, kept.span)
	d.Related = []diag.Label{{Span: l.span, Text: view + " borrows " + lent + " here"}}
	if x.runs == x.waits {
		d.Message = "a deferred call " + verb + " " + what + " while it uses " + view + ", which borrows from it"
		d.Primary.Text = "the deferred call " + verb + " " + what + " here, when it runs"
		d.Related[0].Text += ", and the deferred call uses that borrow when it runs"
		d.Notes = []string{"what a view borrows has to stay as it is until the deferred calls that use the view have run"}
		d.Help = []string{"defer a call of its own that uses " + view + ", after this one: the deferred calls run in the reverse order of their `defer` statements", "or leave " + view + " out of the deferred call"}
		return
	}
	d.Message = "a deferred call " + verb + " " + what + " while " + view + ", which another deferred call uses, borrows from it"
	d.Related = append(d.Related, diag.Label{Span: kept.span, Text: "this deferred call uses " + view + " when it runs, which is after that"})
	d.Notes = []string{"the deferred calls of a function run when it returns, the last one deferred first, and each runs to its end before the next one begins: what a view borrows has to stay as it is until the deferred calls that use the view have run"}
	d.Help = []string{}
}

// deferredOrder adds to the message of a clash between two deferred calls what the order
// they run in has to do with it. Two `defer` statements outside a loop may be written
// the other way round, so that the call that was lent the value runs first; a `defer`
// statement in a loop defers a call in every turn, and the calls of the turns take
// turns, so no order of two such statements helps. Where one of the two stands outside the
// loop, it can stand on the other side of the loop.
// meant says of the call that is still waiting which one it is.
func (c *checker) deferredOrder(ls loans, x clash, d *diag.Diagnostic, meant string) {
	runs, waits := ls.deferredAt(x.runs), ls.deferredAt(x.waits)
	if len(runs) != 1 || len(waits) != 1 {
		return
	}
	first := ls.f.Blocks[waits[0][0]].Stmts[waits[0][1]]
	second := ls.f.Blocks[runs[0][0]].Stmts[runs[0][1]]
	if first.Flag && second.Flag {
		d.Notes = append(d.Notes, "a `defer` statement in a loop defers a call in every turn, and the calls of a later turn run before those of an earlier one, which still wait: no order of the two `defer` statements in the loop lets the calls of one run after all those of the other")
		return
	}
	help := "if the call " + meant + " is meant to run first, write its `defer` statement after this one: the deferred calls run in the reverse order of their `defer` statements"
	switch {
	case first.Flag:
		help = "if the calls of the loop are meant to run first, write this `defer` statement before the loop: the deferred calls run in the reverse order of their `defer` statements"
	case second.Flag:
		help = "if the call " + meant + " is meant to run first, write its `defer` statement behind the loop: the deferred calls run in the reverse order of their `defer` statements"
	}
	if len(d.Help) > 0 {
		help = "or, " + help
	}
	d.Help = append(d.Help, help)
}

// offered reports whether a loan was made for a case of a `select`, which sends what is lent when
// it is taken.
func (c *checker) offered(l loan) bool {
	for _, block := range c.f.Blocks {
		if len(block.Stmts) == 0 {
			continue
		}
		s := block.Stmts[len(block.Stmts)-1]
		if s.Kind != mir.StmtAssign || s.Rv != mir.RvSelect {
			continue
		}
		for i := 1; i < len(s.Args); i += 2 {
			if at := s.Args[i]; at.Reads() && !at.Place.Global && at.Place.Root == l.holder && c.f.Locals[l.holder].Dependent {
				return true
			}
		}
		// What a case sends as a value of another type is lent until that value is made, which
		// a second borrow at the same place in the program says.
		for _, s := range block.Stmts {
			if s.Kind == mir.StmtBorrow && !s.Base.Global && s.Base.Root == l.holder && s.Span == l.span && c.f.Locals[l.holder].Dependent && c.madeFor(l.holder) == "" && !s.Dest.Global && c.f.Locals[s.Dest.Root].Dependent {
				return true
			}
		}
	}
	return false
}

// madeForCase returns the type of the value that a case of a `select` sends in place of a variable,
// where the statement stmt of a block moves the variable into it, and the invalid type otherwise.
func (c *checker) madeForCase(block int32, span source.Span) types.Type {
	stmts := c.f.Blocks[block].Stmts
	if len(stmts) == 0 {
		return types.Invalid
	}
	s := stmts[len(stmts)-1]
	if s.Kind != mir.StmtAssign || s.Rv != mir.RvSelect {
		return types.Invalid
	}
	for i := 1; i < len(s.Args); i += 2 {
		if at := s.Args[i]; at.Reads() && !at.Place.Global && len(at.Place.Proj) == 0 && c.f.Locals[at.Place.Root].Name == "" && c.f.Locals[at.Place.Root].Span == span {
			return at.Type
		}
	}
	return types.Invalid
}

// madeFor returns the name of the variable a holder is, or was made for: a borrow is
// often made in a temporary of the compiler and given to its variable next. It
// returns "" for a temporary that no variable takes.
func (c *checker) madeFor(local int32) string {
	return c.madeForAfter(local, []int32{})
}

// makerOf returns the name of the variable that the borrow of a loan was made for: that of the
// holder, and where the holder has several values that a call lent, that of the one which the
// loan is of.
func (c *checker) makerOf(ls loans, l loan) string {
	if l.part == 0 {
		return c.madeFor(l.holder)
	}
	for _, block := range c.f.Blocks {
		for _, s := range block.Stmts {
			if s.Kind != mir.StmtBorrow || s.Base.Global || s.Base.Root != l.holder || ls.partOf(s.Base) != l.part {
				continue
			}
			if name := c.madeFor(s.Dest.Root); name != "" {
				return name
			}
		}
	}
	return ""
}

// madeForAfter is madeFor for a holder that others led to, whose locals are given.
func (c *checker) madeForAfter(local int32, seen []int32) string {
	if name := c.f.Locals[local].Name; name != "" {
		return name
	}
	for _, other := range seen {
		if other == local {
			return ""
		}
	}
	seen = append(seen, local)
	for _, block := range c.f.Blocks {
		for _, s := range block.Stmts {
			from := mir.Place{Root: -1}
			switch {
			case s.Kind == mir.StmtBorrow:
				from = s.Base
			case s.Kind == mir.StmtAssign && s.Rv == mir.RvUse && s.A.Reads():
				from = s.A.Place
			}
			// What a call lent is held by a temporary, and a local is bound to what the
			// borrow in it leads to. A view is given what it borrows a field at a time, and
			// a view that a literal makes is a temporary of its own.
			view := !s.Dest.Global && c.p.Types.HoldsBorrow(c.f.Locals[s.Dest.Root].Type)
			if from.Global || from.Root != local || len(from.Proj) > 0 && !from.Leads() || s.Dest.Global || len(s.Dest.Proj) > 0 && !view || s.A.Kind == mir.OperandMove && !view {
				continue
			}
			if name := c.f.Locals[s.Dest.Root].Name; name != "" {
				return name
			}
			if from.Leads() || view || s.Kind == mir.StmtBorrow {
				if name := c.madeForAfter(s.Dest.Root, seen); name != "" {
					return name
				}
			}
		}
	}
	return ""
}

// heldByLoop reports a change to a slice or a map inside a loop that ranges over it.
func (c *checker) heldByLoop(ls loans, x clash, l loan, what string, lent string) {
	kind, whole := c.walked(l.place), what == lent
	if mine, walks := c.elementText(x.acc.place, x.acc.span), c.elementText(l.place, l.span); walks != "" {
		// The loop walks a slice of one element, which the indices tell from those of the others.
		whole, lent = mine != "" && len(x.acc.place.Proj) == len(l.place.Proj), walks
		if mine != "" {
			what = mine
		}
	}
	verb := "changed"
	would := "this would change the " + kind + " that the loop is walking"
	switch x.acc.how {
	case accMove:
		verb, would = "moved", "this would move the "+kind+" that the loop is walking"
	case accLendMut:
		verb, would = "lent for writing", "the call could replace the "+kind+" that the loop is walking"
	case accBorrowMut:
		verb, would = "borrowed for writing", "a write through this borrow could replace the "+kind+" that the loop is walking"
	}
	d := diag.Diagnostic{
		Code:    diag.HeldByLoop,
		Message: what + " cannot be " + verb + " inside a loop that ranges over it",
		Primary: diag.Label{Span: x.acc.span, Text: would},
		Related: []diag.Label{{Span: l.span, Text: "the loop holds " + lent + " until it ends"}},
	}
	if !whole {
		d.Message = what + " cannot be " + verb + " inside a loop that ranges over " + lent
		d.Primary.Text = "the " + kind + " that the loop is walking is part of this"
	}
	if kind == "map" {
		d.Notes = []string{"a `range` loop holds the map it ranges over while it runs: the body of the loop may assign, insert and delete entries, and may not replace the map"}
		d.Help = []string{"build the new map in another variable, and assign it after the loop"}
	} else {
		d.Notes = []string{"a `range` loop holds the slice it ranges over while it runs: the body of the loop may assign elements, and may not grow, shorten or replace the slice"}
		d.Help = []string{"a loop that counts, `for i := 0; i < len(" + strings.Trim(lent, "`") + "); i++`, holds nothing: its body may change " + lent + " freely"}
	}
	owner, name, through, shared := c.ownerOf(l.place)
	if shared {
		through = c.asWritten(through, l.place, l.span)
		// The loop reads what is shared: any owner keeps it, and nobody changes it.
		d.Primary.Text = "the " + kind + " that the loop is walking is reached through this"
		d.Notes = []string{"a `range` loop holds the " + kind + " it ranges over while it runs, and `" + owner + "` is the owner that it is reached through: were `" + owner + "` given another value, this one could end"}
		d.Help = []string{"let the loop have an owner of its own: `" + name + " := " + owner + "` before the loop, and `range " + through + "`; the copy costs a count, and what is shared is not copied"}
	}
	if at, call := ls.givenAnew(x); at.End > at.Start && whole && !shared {
		// A function literal that is called in the body of the loop, or the body of a loop inside of
		// it: what it does to an element or an entry is allowed, so this shows what is not.
		d.Message = what + " cannot be given another value inside a loop that ranges over it"
		d.Primary = diag.Label{Span: at, Text: "this would replace the " + kind + " that the loop is walking"}
		if call {
			d.Primary.Text = "the call could replace the " + kind + " that the loop is walking"
		}
	}
	c.diags = append(c.diags, d)
}

// overlap reports two operands of one statement that reach the same value, where one
// of them needs it alone.
func (c *checker) overlap(ls loans, x clash) {
	p, q := x.acc, x.other
	if !p.how.changes() {
		p, q = q, p
	}
	if x.beside && q.how.changes() && q.span.Start < p.span.Start {
		p, q = q, p // in the order of the text
	}
	first, second := c.quoted(p.place, p.span), c.quoted(q.place, q.span)
	said := func(a access) string {
		if a.called {
			return "is lent to be called"
		}
		return did(a.how)
	}
	one := "one call"
	s, isStmt := ls.stmtAt(int(x.block), int(x.stmt))
	builtin := ""
	if isStmt && !x.beside {
		one = "one statement"
		switch {
		case s.Kind == mir.StmtSwap:
			builtin = "swap"
		case s.Rv == mir.RvReplace:
			builtin = "replace"
		}
	}
	d := diag.Diagnostic{Code: diag.OperandsOverlap}
	switch {
	case first == second && p.how == q.how && p.called == q.called:
		d.Message = first + " " + said(p) + " twice by " + one
	case first == second:
		also := strings.TrimPrefix(said(q), "is ")
		if strings.HasPrefix(said(p), "is lent ") {
			also = strings.TrimPrefix(also, "lent ")
		}
		d.Message = first + " " + said(p) + " and " + also + " by " + one
	default:
		d.Message = first + " " + said(p) + " and " + second + " " + said(q) + " by " + one + ", and they overlap"
	}
	d.Primary = diag.Label{Span: p.span, Text: first + " " + said(p) + " here"}
	if q.span != p.span {
		d.Related = []diag.Label{{Span: q.span, Text: "and " + second + " " + said(q) + " here"}}
		if x.beside && q.span.Start < p.span.Start {
			d.Related[0].Text = second + " " + said(q) + " here"
		}
	}
	switch builtin {
	case "swap":
		d.Message = "`swap` is given " + first + " and " + second + ", which overlap"
		if first == second {
			d.Message = "`swap` is given " + first + " twice"
		}
		d.Primary.Text = first + " is lent for writing here"
		if len(d.Related) > 0 {
			d.Related[0].Text = "and " + second + " is lent for writing here"
		}
		d.Notes = []string{"`swap` exchanges the values of two places, and the two must not be one place or parts of each other; two places that are written alike and differ only in an index are allowed, as `swap(&a[i], &a[j])` and `swap(&a[i].name, &a[j].name)`"}
		d.Help = []string{"name two places that do not overlap"}
	case "replace":
		d.Message = "`replace` stores into " + first + " a value that is moved out of " + second
		if first == second {
			d.Message = "`replace` stores into " + first + " the value that it holds"
		}
		d.Primary.Text = first + " is given a new value here"
		if len(d.Related) > 0 {
			d.Related[0].Text = "and the new value is moved out of " + second + " here"
		}
		d.Notes = []string{"`replace` stores a value in a place and yields what the place held: the new value has to come from somewhere else"}
		d.Help = []string{"to take the value out and leave another behind, give `replace` the value to leave: `replace(&" + strings.Trim(first, "`") + ", ...)`"}
	default:
		d.Notes = []string{"what a call is lent for writing, or takes over, has to be the only way it reaches that value: the function could change or free the value while it still reads it through the other argument"}
		d.Help = []string{"give the call values that do not overlap: read or `clone` one of them into a variable before the call"}
		if owner, name := c.sharedArgument(q); owner != "" && p.how.changes() && !q.how.changes() {
			d.Help = []string{"give the call an owner of its own: `" + name + " := " + owner + "` before the call, and `" + name + "` in place of `" + owner + "`; the copy costs a count, and what is shared is not copied"}
		}
		of, unwraps := c.unwrapped(p.span)
		if other, _ := c.unwrapped(q.span); unwraps != "" && of == other {
			// Each `or` looks into the whole of the place, whatever part is asked of it.
			d.Help = []string{"unwrap `" + of + "` once, before the call, `v := &" + unwraps + "`, and give the call parts of `v`: two fields of one value do not overlap"}
		}
		if x.beside && c.cut(p.span) && c.cut(q.span) {
			d.Help = []string{"lend the slice once, with the index where its parts meet, and let the function work on one part after the other", "or give the call a value of its own for one of them, made with `clone` before the call"}
		}
		c.meets(&d, ls, q.place, q.cut, q.span, p.place, p.cut, p.span)
		if p.called || q.called {
			// A function value that the call is lent in order to call it.
			d.Notes = []string{"a `mutating func` may change what it captured each time it is called, so one that a call is lent has to be the only way the call reaches it, as what it is lent for writing has to be: the function could change or free the value through one argument while it still reads it through the other"}
			if first == second && p.called && q.called {
				d.Help = []string{"pass the function value once: the function may call one parameter as often as it needs"}
			}
			for _, at := range []mir.Place{p.place, q.place} {
				if at.Global || len(at.Proj) > 0 {
					continue
				}
				if l := c.f.Locals[at.Root]; l.Kind == mir.LocalParam && l.Dependent && !l.Ref && c.p.Types.IsMutating(l.Type) && l.Name != "" {
					// The parameter may have been written without the word.
					d.Notes = append(d.Notes, "`"+l.Name+"` is a `mutating func`: a parameter of a function type in the default mode is one, with the word or without it, since the function is lent for the call with nothing else reaching it")
					break
				}
			}
		}
		if p.by.End > p.by.Start && p.how.changes() {
			// A function value that the statement holds for a call, and that changes
			// what the statement also borrows.
			name := "the function value"
			if strings.HasPrefix(c.p.File.Slice(p.by), "func(") {
				name = "the function literal"
			} else if text := c.text(p.by); text != "" {
				name = "`" + text + "`"
			}
			also := second
			if first == second {
				also = "it"
			}
			d.Message = "calling " + name + " changes " + first + ", and " + also + " " + did(q.how) + " by the same statement"
			d.Primary = diag.Label{Span: p.by, Text: name + " is held here, to be called"}
			d.Related = []diag.Label{{Span: q.span, Text: "and " + second + " " + did(q.how) + " here"}, {Span: p.span, Text: name + " borrows " + first + " here, to write through it"}}
			d.Notes = []string{"what a call is lent for writing has to be the only way it reaches that value, and a function value that changes a value is such a way: the call could change the value through the one while it reads it through the other"}
			d.Help = []string{"give the call a value of its own in place of " + second + ": a copy or a `clone`", "or let the function work on what the call hands it, gather in a variable of its own what is to be done, and do that to " + first + " after the call"}
		}
	}
	c.diags = append(c.diags, d)
}

// unwrapped returns the text of what an `or` that is written on one line looks into, where
// an operand is such an `or` or stands right before its keyword, and "" for any other. In the
// first case it returns the text of the whole `or` too.
func (c *checker) unwrapped(span source.Span) (of string, whole string) {
	text := strings.TrimPrefix(c.p.File.Slice(span), "&")
	if strings.Contains(text, "\n") {
		return "", ""
	}
	// An `or` in an index, an argument, a block or a string is not the operand's own.
	depth, quote := 0, byte(0)
	for i := 0; i < len(text); i++ {
		switch b := text[i]; {
		case quote != 0:
			if b == '\\' && quote != '`' {
				i++
			} else if b == quote {
				quote = 0
			}
		case b == '"' || b == '\'' || b == '`':
			quote = b
		case b == '(' || b == '[' || b == '{':
			depth++
		case b == ')' || b == ']' || b == '}':
			depth--
		case depth == 0 && strings.HasPrefix(text[i:], " or "):
			return text[:i], text
		}
	}
	if strings.HasPrefix(c.p.File.Text[span.End:], " or ") {
		return text, ""
	}
	return "", ""
}

// cut reports whether the text of an operand cuts a window of something, as `&xs[1:]` does.
func (c *checker) cut(span source.Span) bool {
	text := c.p.File.Slice(span)
	open := strings.LastIndex(text, "[")
	return open > 0 && strings.HasSuffix(text, "]") && strings.Contains(text[open:], ":")
}

// lentNamed reports a package variable that is lent for writing to a function which
// also uses it by name.
func (c *checker) lentNamed(x clash) {
	name := c.p.Shown(c.p.Globals[x.named.global].Name, c.f)
	const (
		anyMethod = "a call through an interface value may run the method of any type that implements the interface, whether or not a value of that type is ever stored in one: the compiler does not follow which type the value holds"
		anyOf     = "a call through an interface value may run the method of any type that implements the interface, and a call through a function value any function that is used as a value: the compiler does not follow which one it runs"
		anyC      = "nobody can say which functions of the program a function of C calls, so every one counts that C can know: one that is given to C as a `c.Func`, and one that has a name for C, by `//cb:symbol`"
	)
	to, it, fix := "a call through an interface value, and a function that the call may run uses it by name", "", "reach the value through parameters alone in the functions that use `"+name+"` by name"
	loose, why := true, anyMethod
	if x.named.method != "" {
		method := c.p.Shown(x.named.method, c.f)
		to, it, fix = "a call through an interface value, and `"+method+"`, which the call may run, uses it by name", "`"+method+"`, or a function it calls,", "inside `"+method+"`, and in what it calls, reach the value through the parameter alone"
	} else if x.named.literal {
		to, it, fix = "a function literal that is deferred, and a function that the literal calls uses it by name", "a function that the literal calls", "in every function the literal calls, reach the value through what the function is lent alone"
		loose = false
	} else if x.named.value {
		to, it, fix = "a call through a function value, and a function that the call may run uses it by name", "a function that the call may run", "in every function the call may run, reach the value through what the function is lent alone"
		loose = false
	} else if x.named.callee >= 0 {
		loose = false
		callee := c.p.Shown(c.p.Funcs[x.named.callee].Name, c.f)
		to, it, fix = "`"+callee+"`, which also uses it by name", "`"+callee+"`, or a function it calls,", "inside `"+callee+"`, and in what it calls, reach the value through the parameter alone"
		if x.named.loose && !x.named.literal {
			to, it = "`"+callee+"`, which calls through an interface value or a function value, and a function that such a call may run uses it by name", ""
			fix = "reach the value through parameters alone in the functions that use `" + name + "` by name"
			loose, why = true, anyOf
			if ran := x.named.ran - 1; ran >= 0 && int(ran) < len(c.p.Funcs) {
				// The function that the call may run is known: the message names it.
				run, short := c.p.Shown(c.p.Funcs[ran].Name, c.f), ""
				through := "an interface value"
				if x.named.ranValue {
					through = "a function value"
				}
				run, short = "`"+run+"`", "`"+run+"`"
				if isLiteral(c.p.Funcs[ran]) {
					run, short = "a function literal", "the literal"
				}
				to = "`" + callee + "`, which may run " + run + " through " + through + ", and " + short + " uses it by name"
				it = short + ", or a function it calls,"
				if x.named.ranC {
					to = "`" + callee + "`, which calls a function of C, and C may call " + run + ", which uses it by name"
					fix = "call the function of C where `" + name + "` is not lent, or let " + run + " reach the value through what C hands to it, and not by name"
					why = anyC
				}
			}
		}
	}
	d := diag.Diagnostic{
		Code:    diag.LentAndNamed,
		Message: "`" + name + "` is lent for writing to " + to,
		Primary: diag.Label{Span: x.acc.span, Text: "`" + name + "` is lent for writing here"},
		Notes:   []string{"a package variable can be written while the program is initialized; a function that is lent one for writing must not reach it by its name as well: it could change the value through its parameter while it reads it through the name"},
		Help:    []string{fix},
	}
	if loose {
		d.Notes = append(d.Notes, why)
	}
	if x.named.where.End > x.named.where.Start {
		// The label stands in the code of another function, perhaps of another file,
		// which may know the package of the variable by another name.
		there := name
		for _, f := range c.p.Funcs {
			if f.Span.Start <= x.named.where.Start && x.named.where.End <= f.Span.End {
				there = c.p.Shown(c.p.Globals[x.named.global].Name, f)
			}
		}
		d.Related = []diag.Label{{Span: x.named.where, Text: it + " uses `" + there + "` by name here"}}
		if loose && it == "" {
			d.Related[0].Text = "`" + there + "` is used by name here, in a function that such a call may run"
		}
	}
	c.diags = append(c.diags, d)
}

// around reports whether one piece of the program lies inside another.
func around(whole source.Span, part source.Span) bool {
	return whole.Start <= part.Start && part.End <= whole.End
}
