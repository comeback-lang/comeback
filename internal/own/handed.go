package own

import (
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/types"
)

// What a function hands out, a result that borrows or a borrow that it stores in a view of its
// caller, borrows only what the signature says: the caller goes by that and by nothing else.

// handedOut reports what leaves the function and borrows something else.
func (c *checker) handedOut(ls loans, x clash) {
	switch {
	case x.returned && x.nth >= 0:
		// Each result has a clause of its own, and this is about that of one.
		f := c.f
		c.f, c.nth = f.Returning(int(x.nth)), x.nth
		c.returnedElse(ls, x)
		c.f, c.nth = f, -1
	case x.returned:
		c.returnedElse(ls, x)
	case x.self:
		c.borrowsItself(ls, x)
	default:
		c.givenElse(ls, x)
	}
}

// lentFrom says whose a place is that a borrow leads to.
type lentFrom uint8

const (
	fromOwn    lentFrom = iota // a value that belongs to the function, and is gone when it returns
	fromParam                  // what the caller lent by a parameter
	fromView                   // what a view borrows that is a parameter
	fromGlobal                 // a package variable
)

// source says whose the place of a loan is, and names it for a message.
func (c *checker) source(l loan) (lentFrom, string) {
	if l.place.Global {
		return fromGlobal, "the package variable " + c.quoted(l.place, l.span)
	}
	local := c.f.Locals[l.place.Root]
	switch {
	case l.entry:
		return fromView, "what `" + local.Name + "` borrows"
	case local.Kind == mir.LocalParam && (local.Ref || local.Dependent):
		return fromParam, c.quoted(l.place, l.span)
	}
	if made := c.madeOf(l); made != "" {
		return fromOwn, made
	}
	return fromOwn, c.quoted(l.place, l.span)
}

// madeOf names the interface value that a statement makes of a place to lend it to a field of a
// view, where that is what a loan is of, and returns "" for every other loan.
func (c *checker) madeOf(l loan) string {
	if l.place.Global || len(l.place.Proj) > 0 || !l.where || !madeFor(c.p, c.f, l.place) {
		return ""
	}
	for _, block := range c.f.Blocks {
		for _, s := range block.Stmts {
			if s.Kind == mir.StmtAssign && s.Rv == mir.RvAs && s.Flag && !s.Dest.Global && s.Dest.Root == l.place.Root {
				return "" // what a type assertion found, which has messages of its own
			}
		}
	}
	made := "the `" + c.p.Types.String(c.f.Locals[l.place.Root].Type) + "` that is made"
	from := l.span
	if at, shown := c.shownIn(l); shown {
		from = at // and not the call that is lent the interface value
	}
	if text := c.text(from); text != "" {
		made += " of `" + text + "`"
	}
	return made
}

// shownIn returns where the program writes the value of which an interface value was made for a call,
// where a loan is of that interface value and there is one such place.
func (c *checker) shownIn(l loan) (source.Span, bool) {
	at, found := source.Span{}, false
	if l.place.Global || !madeFor(c.p, c.f, l.place) {
		return at, false
	}
	for _, block := range c.f.Blocks {
		for _, s := range block.Stmts {
			if s.Kind != mir.StmtAssign || s.Dest.Global || s.Dest.Root != l.place.Root || len(s.Dest.Proj) > 0 {
				continue
			}
			if found || s.Rv != mir.RvInterface && s.Rv != mir.RvAs || s.Flag != (s.Rv == mir.RvInterface) {
				return at, false
			}
			at, found = pick(s.A, s.Span), true
		}
	}
	return at, found
}

// shown returns the name of the function for a message, as its declaration has it: one with
// type parameters is checked for several lists of type arguments, and has one message.
func (c *checker) shown() string {
	if isLiteral(c.f) {
		return "a function literal"
	}
	return c.shownAs(c.f)
}

// shownAs returns the name of a declared function for a message of the function that is
// checked.
func (c *checker) shownAs(f mir.Func) string {
	name := c.p.Shown(f.Name, c.f)
	short, depth := "", 0
	for i := 0; i < len(name) && (name[i] != '$' || depth > 0); i++ {
		switch {
		case name[i] == '[':
			depth++
		case name[i] == ']':
			depth--
		case depth == 0:
			short += name[i : i+1]
		}
	}
	return "`" + short + "`"
}

// isLiteral reports whether a function is a literal, which has its name from the function that
// it is written in.
func isLiteral(f mir.Func) bool {
	dot := strings.LastIndex(f.Name, ".func")
	return dot >= 0 && !strings.Contains(f.Name[dot+1:], ".")
}

// windowNote says why a borrow of a slice or a map is a borrow of the local that has a window or
// the handle, for a loan of that local, or nothing for any other loan.
func (c *checker) windowNote(l loan) []string {
	if !l.slot {
		return []string{}
	}
	name, there := "`"+c.f.Locals[l.place.Root].Name+"`", "`"+c.f.Locals[l.place.Root].Name+"` itself"
	isMap := c.p.Types.Under(c.f.Locals[l.place.Root].Type) == types.KindMap
	if c.f.Locals[l.place.Root].Name == "" {
		name, there = "this", "the window, which has no name,"
		if isMap {
			there = "the handle, which has no name,"
		}
	}
	if isMap {
		return []string{name + " is the handle of a map, a small value of its own that leads to the entries. A field that a view declares with a type parameter refers to the place of its value: here that is " + there + " and not the entries alone. A field that is declared as a map, `map[K]V`, refers to the entries"}
	}
	if at := c.f.Locals[l.holder]; at.Ref && !c.p.Types.HoldsBorrow(at.Type) || c.p.Types.Under(at.Type) == types.KindFunc {
		return []string{name + " is a window, with a start and a length of its own. A function value that borrows a slice for writing refers to the place that has the slice: here that is " + there + " and not the elements alone"}
	}
	return []string{name + " is a window, with a start and a length of its own. A field that a view declares with a type parameter refers to the place of its value: here that is " + there + " and not the elements alone. A field that is declared as a slice, `[]T`, refers to the elements"}
}

// borrowedAt returns the label for where a borrow was made, unless the message points there
// already.
func (c *checker) borrowedAt(l loan, at source.Span) []diag.Label {
	if l.entry || l.span.End <= l.span.Start || at.Start <= l.span.Start && l.span.End <= at.End {
		return []diag.Label{}
	}
	return []diag.Label{{Span: l.span, Text: c.quoted(l.place, l.span) + " is borrowed here"}}
}

// lender returns the label that shows what a result borrows from by the signature.
func (c *checker) lender(param int32) diag.Label {
	if c.clauseWritten() {
		return diag.Label{Span: c.f.Clause, Text: c.theResult() + " borrows from " + c.lenders("and")}
	}
	return diag.Label{Span: c.f.Locals[param].Span, Text: "with no `from` clause, the result borrows from `" + c.f.Locals[param].Name + "`, the one parameter that it can borrow from"}
}

// itsResult is theResult behind the name of the function.
func (c *checker) itsResult() string {
	if c.nth < 0 {
		return "its result"
	}
	return "its result " + strconv.Itoa(int(c.nth)+1)
}

// theResult is what a message calls the result that it is about: by its number where each result has
// a clause of its own.
func (c *checker) theResult() string {
	if c.nth < 0 {
		return "the result"
	}
	return "result " + strconv.Itoa(int(c.nth)+1)
}

// lenders names what the signature says that the result borrows from, with a word before the
// last of several.
func (c *checker) lenders(word string) string {
	text := ""
	for i, s := range c.f.From {
		switch {
		case i > 0 && i == len(c.f.From)-1:
			text += " " + word + " "
		case i > 0:
			text += ", "
		}
		text += "`" + c.sourceName(s) + "`"
	}
	return text
}

// sourceName writes what a clause names as a program does: "r", or "r.buf".
func (c *checker) sourceName(s types.Source) string {
	local := c.f.Locals[c.f.Params[s.At]]
	return local.Name + c.p.Types.PathText(local.Type, s.Path)
}

// returnsOnce reports whether the function has one `return` statement alone.
func (c *checker) returnsOnce() bool {
	count := 0
	for _, block := range c.f.Blocks {
		if block.Term.Kind == mir.TermReturn {
			count++
		}
	}
	return count == 1
}

// besideSource returns the field of a parameter that a place lies in, as a clause would name it
// beside those that the clause of the function names, or nothing where the place leads into no
// field, or is what one of those lies in.
func (c *checker) besideSource(place mir.Place) string {
	T := c.p.Types
	most := 0
	for _, s := range c.f.From {
		if c.f.Params[s.At] == place.Root {
			most = max(most, len(s.Path))
		}
	}
	path, t := []int32{}, c.f.Locals[place.Root].Type
	for i := 0; i < len(place.Proj) && i < most && place.Proj[i].Kind == mir.ProjField && T.Under(t) == types.KindStruct; i++ {
		field := T.Field(t, int(place.Proj[i].Field))
		if !T.Reaches(c.f.Pkg, field.Name, field.Pkg) {
			break // the field cannot be named here
		}
		path = append(path, place.Proj[i].Field)
		t = field.Type
	}
	if len(path) == 0 {
		return ""
	}
	for _, s := range c.f.From {
		inside := c.f.Params[s.At] == place.Root
		for i := 0; i < len(path) && inside; i++ {
			inside = i < len(s.Path) && path[i] == s.Path[i]
		}
		if inside {
			return ""
		}
	}
	return c.sourceName(types.Source{At: c.sourceIndex(place.Root), Path: path})
}

// sourceIndex returns the place of a parameter among those of the function.
func (c *checker) sourceIndex(param int32) int {
	for i, p := range c.f.Params {
		if p == param {
			return i
		}
	}
	return -1
}

// clauseNames writes what a clause names: what that of the function does, with more after it
// where that is not empty. The parameter lent, where it is one of them, is lent by its
// variable. A window of views lends each slice of views that is named alike.
func (c *checker) clauseNames(lent int32, more string) string {
	T, names, count := c.p.Types, "", 0
	window := lent >= 0 && !T.IsView(c.f.Locals[lent].Type)
	for _, s := range c.f.From {
		param := c.f.Params[s.At]
		if count > 0 {
			names += ", "
		}
		if s.Self || param == lent && len(s.Path) == 0 || window && T.HoldsBorrow(c.f.Locals[param].Type) {
			names += "&"
		}
		names += c.sourceName(s)
		count++
	}
	if more != "" {
		names += ", " + more
		count++
	}
	if count == 1 {
		return names
	}
	return "(" + names + ")"
}

// widened returns the change that makes the clause name the parameter other as well, or nothing
// where it can not: a function stands alone.
func (c *checker) widened(other int32) []diag.Fix {
	T, local := c.p.Types, c.f.Locals[other]
	if local.Kind != mir.LocalParam || local.Name == "" || local.Name == "_" || c.f.Captured(other) || T.Under(local.Type) == types.KindFunc {
		return []diag.Fix{}
	}
	each := "both"
	for _, param := range c.f.Named() {
		if l := c.f.Locals[param]; T.Under(l.Type) == types.KindFunc {
			return []diag.Fix{}
		}
	}
	if len(c.f.Named()) > 1 {
		each = "all of them"
	}
	return c.clauseFix(c.clauseNames(-1, local.Name), "say that "+c.theResult()+" borrows from `"+local.Name+"` as well: the caller then keeps "+each+" in use for as long as it uses the result")
}

// borrowsReturned reports whether the function returns a function value that borrows.
func (c *checker) borrowsReturned() bool {
	return len(c.f.Results) == 1 && c.f.Locals[c.f.Results[0]].Carried
}

// usedIn returns the label for where a function literal that is returned uses a view that
// holds a loan: the view is a parameter, or a local that borrows the place.
func (c *checker) usedIn(l loan, at source.Span) []diag.Label {
	for _, block := range c.f.Blocks {
		for j, s := range block.Stmts {
			if s.Kind != mir.StmtBorrow || !leads(s.Base) || s.Base.Global || s.Span.Start < at.Start || s.Span.End > at.End {
				continue
			}
			if !captures(block, j) {
				continue // for the result of a call
			}
			view := s.Base.Root
			if held := mir.PlaceType(c.p, c.f, s.Base.Holding()); c.p.Types.IsBorrow(held) || c.f.Locals[view].Name == "" {
				continue
			}
			name := "`" + c.f.Locals[view].Name + "`"
			if l.entry && l.place.Root == view {
				return []diag.Label{{Span: s.Span, Text: "the function literal holds " + name + ", and with it what " + name + " borrows"}}
			}
			if !l.entry && l.holder == view {
				return []diag.Label{{Span: s.Span, Text: "the function literal holds " + name + ", which borrows " + c.quoted(l.place, l.span)}}
			}
		}
	}
	return []diag.Label{}
}

// captures reports whether the borrow that a block makes at index i is one of those that a
// function literal captures: they stand in a row in front of it.
func captures(block mir.Block, i int) bool {
	for i < len(block.Stmts) && block.Stmts[i].Kind == mir.StmtBorrow {
		i++
	}
	return i < len(block.Stmts) && block.Stmts[i].Kind == mir.StmtAssign && block.Stmts[i].Rv == mir.RvClosure
}

// ofLiteral reports whether a loan is of a place that a function literal captures, and not of
// one that a call is lent.
func (c *checker) ofLiteral(l loan) bool {
	for _, block := range c.f.Blocks {
		for i, s := range block.Stmts {
			if s.Kind == mir.StmtBorrow && s.Span == l.span && captures(block, i) {
				return true
			}
		}
	}
	return false
}

// clauseWritten reports whether the function has its `from` clause in the source.
func (c *checker) clauseWritten() bool {
	return c.f.Clause.End > c.f.Clause.Start
}

// clauseFix returns the change that makes the clause name something else.
func (c *checker) clauseFix(names string, text string) []diag.Fix {
	if c.f.Clause == (source.Span{}) {
		return []diag.Fix{}
	}
	clause := "from " + names
	if !c.clauseWritten() {
		clause = " " + clause
	}
	return []diag.Fix{{Span: c.f.Clause, Replacement: clause, Text: text}}
}

// returnedElse reports a result that borrows something that the clause does not name.
func (c *checker) returnedElse(ls loans, x clash) {
	l := ls.list[x.loan]
	if at, inLoop := c.returnInLoop(l); inLoop {
		x.acc.span = at
	}
	param := c.f.Locals[x.user]
	name, fn := "`"+param.Name+"`", c.shown()
	named, whole := c.lenders("and"), c.clauseNames(x.user, "")
	whose, what := c.source(l)
	related := c.borrowedAt(l, x.acc.span)
	related = append(related, c.lender(x.user))
	d := diag.Diagnostic{
		Code:    diag.ReturnNotLent,
		Message: fn + " returns a borrow of " + what + ", and " + c.itsResult() + " borrows from " + named + " alone",
		Primary: diag.Label{Span: x.acc.span, Text: "this may refer to " + what},
		Related: related,
	}
	other := ""
	if !l.place.Global {
		other = c.f.Locals[l.place.Root].Name
	}
	switch {
	case l.slot && !l.place.Global && c.f.Locals[l.place.Root].Kind == mir.LocalParam:
		d.Message = fn + " returns a borrow of the window " + what + ", which is gone when the function returns"
		d.Notes = c.windowNote(l)
		if c.p.Types.Under(c.f.Locals[l.place.Root].Type) == types.KindMap {
			d.Message = fn + " returns a borrow of the handle " + what + ", which is gone when the function returns"
			d.Notes = append(d.Notes, "a map that is only read is passed by its handle: the caller keeps the entries, and the handle that "+what+" has is the function's own")
		} else {
			d.Notes = append(d.Notes, "a slice is passed as a window too: the caller keeps the elements, and the start and the length that "+what+" has are the function's own")
		}
		d.Help = []string{"make the view in the function literal that is returned: the literal has " + what + " for itself"}
	case !l.place.Global && l.place.Root == x.user && !ls.view(x.user):
		// Another part of a parameter of which the clause names one.
		d.Notes = []string{"a clause that names a field lends that alone: the caller may change the rest of " + name + " while it uses the result"}
		if part := c.besideSource(l.place); part != "" {
			more, text := c.clauseNames(-1, part), "name `"+part+"` as well"
			if !x.mixed && len(c.f.From) == 1 && c.returnsOnce() {
				more, text = part, "name `"+part+"`"
			}
			d.Fixes = c.clauseFix(more, text)
		} else if len(c.f.From) == 1 {
			d.Fixes = c.clauseFix(param.Name, "lend the whole of "+name+": the caller then leaves all of it alone for as long as it uses the result")
			if len(l.place.Proj) == 0 && len(c.f.From[0].Path) > 0 && !c.borrowsReturned() {
				d.Help = []string{"return " + named + " by that name: what is reached through a borrow of the whole of " + name + " counts as any part of it"}
			}
			break
		}
		d.Help = []string{"to lend the whole of " + name + ", write `from " + param.Name + "`: the caller then leaves all of it alone for as long as it uses the result"}
	case !l.place.Global && l.place.Root == x.user:
		d.Message = fn + " returns a borrow of " + what + ", which the view " + name + " holds itself, and " + c.itsResult() + " borrows what " + name + " borrows"
		d.Notes = []string{"a view may be copied, moved or gone while what it borrows is still there: a result `from " + param.Name + "` may be used for as long as that is there, and so it cannot refer to the view"}
		if c.p.Types.IsView(param.Type) && len(l.place.Proj) == 0 {
			d.Message = fn + " returns a borrow of " + what + " itself, and " + c.itsResult() + " borrows what " + name + " borrows"
		}
		if !c.p.Types.IsView(param.Type) {
			d.Message = fn + " returns a borrow of " + what + " itself, and " + c.itsResult() + " borrows what the views in " + name + " borrow"
			d.Notes = []string{"the views in " + name + " refer to values that may still be there when " + name + " is gone: a result `from " + param.Name + "` may be used for as long as they are, and so it cannot refer to " + name}
		}
		if !param.Ref && !param.Dependent && !c.p.Types.IsCopy(param.Type) {
			// The function was given the view: what that holds itself is gone when it returns.
			d.Notes = []string{name + " is declared `sink`: it belongs to " + fn + ", and what it holds itself is gone when the function returns"}
			d.Help = []string{"to lend the caller a part of " + name + ", take it in the default mode, or with `inout`, and name it with `&` in the clause: `from " + whole + "`", "or let what is returned own its part: a field that is marked `sink` takes the value over"}
			break
		}
		lent := "the view"
		if !c.p.Types.IsView(param.Type) {
			lent = name
		}
		d.Fixes = c.clauseFix(whole, "lend "+lent+" itself as well: the caller then keeps "+name+" where it is for as long as it uses the result")
		for i, r := range c.f.DeclaredResults(c.p.Types) {
			if c.nth >= 0 && int(c.nth) != i {
				continue
			}
			// A value that is copied anyway need not be lent.
			if held := c.p.Types.Borrowed(r); c.clauseWritten() && held != types.Invalid && c.p.Types.IsCopy(c.p.Types.Elem(held)) {
				d.Help = []string{"leave out the clause where a copy will do: the caller then gets a value of its own"}
			}
		}
	case whose == fromOwn:
		d.Message = fn + " returns a borrow of " + what + ", which is gone when the function returns"
		d.Notes = []string{"what is returned is lent by " + c.lenders("or") + " and not given: it refers to what the caller has already"}
		d.Notes = append(d.Notes, c.windowNote(l)...)
		if local := c.f.Locals[l.place.Root]; local.Kind == mir.LocalParam && c.p.Types.IsCopy(local.Type) {
			d.Notes = append(d.Notes, "`"+local.Name+"` is of a type that is copied: the function has a copy of its own, which nothing outside refers to")
			break
		}
		d.Help = []string{"to hand out a value that the function makes, return one that owns what it holds: a slice, or a struct that is no `view struct`"}
		if c.isView(x) {
			d.Help = append(d.Help, "or let the view own it: a field that is marked `sink` takes the value over, and the view is then moved and not copied")
		}
	case x.mixed:
		d.Notes = []string{"the caller keeps what the result borrows in use for as long as it uses the result, and it goes by the signature: here that is " + named + " and nothing else"}
		if l.place.Global {
			d.Help = []string{"return what refers to " + named + " alone, or a value that owns what it holds, made with `clone`"}
			break
		}
		d.Fixes = c.widened(l.place.Root)
		d.Help = []string{"return a value that owns what it holds, made with `clone`"}
	case whose == fromGlobal:
		d.Notes = []string{"the caller keeps what the result borrows in use for as long as it uses the result, and it goes by the signature: nothing there would keep the program from changing the package variable in the meantime"}
		d.Help = []string{"return what refers to " + named + " alone"}
	default:
		d.Notes = []string{"the caller keeps what the result borrows in use for as long as it uses the result, and it goes by the signature: here that is " + named + " and nothing else"}
		if !l.place.Global && c.f.Captured(l.place.Root) {
			d.Notes = append(d.Notes, "`"+other+"` belongs to the function around the literal: whoever calls the literal knows what it passes, and nothing of what the literal captures")
			d.Help = []string{"give the literal a parameter that `" + other + "` is passed to, and name that one in the clause", "or return a value that owns what it holds, made with `clone`"}
			break
		}
		if !l.place.Global && (len(c.f.Named()) > 1 || !c.returnsOnce()) {
			d.Fixes = c.widened(l.place.Root)
			if len(d.Fixes) > 0 || len(c.f.Named()) > 1 {
				break
			}
			if other != "" && other != "_" {
				d.Help = []string{"where every `return` borrows from `" + other + "`, name that in the clause: `from " + other + "`"}
			}
			break
		}
		if other != "" && other != "_" {
			d.Fixes = c.clauseFix(other, "say that "+c.theResult()+" borrows from `"+other+"`, if that is what is meant")
			for i := range d.Fixes {
				d.Fixes[i].Choice = true
			}
		}
	}
	if c.borrowsReturned() {
		d.Message = strings.Replace(d.Message, " returns a borrow of ", " returns a function value that borrows ", 1)
		d.Related = append(d.Related, c.usedIn(l, x.acc.span)...)
		if within := l.span; !l.entry && within.End > within.Start && within != x.acc.span && x.acc.span.Start <= within.Start && within.End <= x.acc.span.End && !l.place.Global && l.place.Root == x.user && !ls.view(x.user) && c.ofLiteral(l) {
			d.Related = append(d.Related, diag.Label{Span: within, Text: "the function literal uses " + c.quoted(l.place, l.span) + " here"})
		}
		switch {
		case l.place.Root == x.user && len(d.Help) == 2:
			d.Help[1] = "or return a function literal that uses " + name + " itself: the literal then takes it over"
		case l.slot && l.place.Root == x.user:
		case whose == fromOwn && len(d.Help) > 0 && l.place.Root != x.user:
			d.Help = []string{"to hand out what the function makes, let a function literal own it: capture " + c.quoted(l.place, l.span) + " in the literal that is returned, and make the view of it there"}
		case x.mixed && l.place.Root != x.user:
			d.Help = []string{"gather what is needed of " + what + " into a value of its own before the literal, with `clone`, and let the literal use that"}
		}
	}
	c.diags = append(c.diags, d)
}

// takenFromBehind reports what goes on past a turn of a loop over a function and is taken from what the view borrows behind
// a borrow that the body gives another place.
func (c *checker) takenFromBehind(ls loans, x clash) {
	slot := ls.list[x.loan].place.Root
	from, led := "a borrow", source.Span{}
	for i, local := range c.f.Locals {
		if k := mir.BoundTo(c.f, int32(i)); k >= 0 && c.f.Params[k] == slot && local.Name != "" {
			from = "`" + local.Name + "`"
		}
	}
	for _, lead := range c.f.Leads {
		if c.f.Params[lead.Slot] == slot && lead.Span.End > lead.Span.Start && (led.End == led.Start || lead.Span.Start < led.Start) {
			led = lead.Span
		}
	}
	name := c.madeFor(x.user)
	if k := mir.BoundTo(c.f, x.user); name == "" && ls.slot(x.user) {
		for i, local := range c.f.Locals {
			if to := mir.BoundTo(c.f, int32(i)); to >= 0 && c.f.Params[to] == x.user {
				name = local.Name
			}
		}
	} else if name == "" && k >= 0 {
		name = c.f.Locals[x.user].Name
	}
	what := "what the view behind " + from + " borrows"
	d := diag.Diagnostic{
		Code:    diag.ViewGiven,
		Message: "`" + name + "` is given " + what + ", and the body of the loop does not know what that is",
		Primary: diag.Label{Span: x.acc.span, Text: "this may refer to " + what},
		Related: []diag.Label{},
		Notes: []string{
			"the function that is ranged over calls the body once for each turn. What goes on past the turn is known to the function around the loop by the name of what it borrows, and the view behind " + from + " may be another one in each turn",
		},
		Help: []string{"take it from the view by the name of the variable that holds it, and not through " + from},
	}
	switch {
	case x.putOff:
		d.Message = "a call that the body of the loop puts off is lent " + what + ", and the body does not know what that is"
		d.Primary.Text = "this call runs when the function returns, and may use " + what
		d.Help = append(d.Help, "or make the call in the body, without `defer`")
	case name == "" || c.f.Locals[x.user].Out:
		d.Message = c.aroundLoop() + " returns " + what + ", and the body of the loop does not know what that is"
		d.Help = append(d.Help, "or leave the loop with `break`, and return it after the loop")
	default:
		d.Help = append(d.Help, "or declare `"+name+"` in the body of the loop, where it is not used past the turn")
	}
	if led.End > led.Start {
		d.Related = append(d.Related, diag.Label{Span: led, Text: "the body gives " + from + " another place here"})
	}
	c.diags = append(c.diags, d)
}

// givenElse reports a view of the caller, or one that is reached through a borrow, that is
// given a borrow of something that it did not borrow before.
func (c *checker) givenElse(ls loans, x clash) {
	l := ls.list[x.loan]
	name := "`" + c.f.Locals[x.user].Name + "`"
	whose, what := c.source(l)
	if whose == fromOwn {
		// The body of a loop may give a view what the function around it has, and nothing of the turn.
		view := x
		if x.held >= 0 && !ls.list[x.held].place.Global {
			view.user = ls.list[x.held].place.Root
		}
		if c.p.LedView(c.f, view.user) {
			c.strayed(ls, view)
			return
		}
	}
	d := diag.Diagnostic{
		Code:    diag.ViewGiven,
		Primary: diag.Label{Span: x.acc.span, Text: "this may refer to " + what},
		Related: c.borrowedAt(l, x.acc.span),
	}
	if x.held >= 0 && (!c.ofCaller(ls.list[x.held].place) || c.p.LedView(c.f, ls.list[x.held].place.Root)) {
		// A view that the function holds, given something through a borrow of it.
		view := ls.list[x.held].place
		held := c.quoted(view, ls.list[x.held].span)
		d.Message = name + " gives " + held + " a borrow of " + what + ", which " + held + " did not borrow before"
		if by := c.f.Locals[ls.list[x.held].holder].Name; by != "" {
			d.Related = append(d.Related, diag.Label{Span: ls.list[x.held].span, Text: "`" + by + "` refers to " + held})
		}
		d.Notes = []string{"what a view borrows is known by the variable that holds it: through a borrow of the view it can be given only what it borrows already"}
		if path, ok := c.sameField(x, view); ok && ls.list[x.held].holder == x.user {
			d.Help = []string{"give it by the name of the variable that holds the view: `" + path + "`"}
		} else {
			d.Help = []string{"give it by the name of the variable that holds the view"}
		}
		c.diags = append(c.diags, d)
		return
	}
	if c.f.Loop && mir.BoundTo(c.f, x.user) >= 0 {
		// The body of a loop has a borrow of a view that the function around the loop holds.
		d.Message = name + " gives the view that it refers to a borrow of " + what + ", and the body of the loop does not know whether that view borrows it already"
		d.Notes = []string{"what a view borrows is known by the variable that holds it: through a borrow of the view it can be given only what it borrows already", "the body gives " + name + " another place too, so the view behind it may be another one in each turn: all that is known to be borrowed there is what is taken from " + name + " itself"}
		d.Help = []string{"give it by the name of the variable that holds the view, or take it from the view that " + name + " refers to"}
		c.diags = append(c.diags, d)
		return
	}
	d.Message = c.shown() + " stores a borrow of " + what + " in " + name + ", and nothing tells the caller of it"
	if whose == fromOwn {
		d.Message = c.shown() + " stores a borrow of " + what + " in " + name + ", and it is gone when the function returns"
	}
	d.Notes = []string{"the caller holds the view that " + name + " stands for, and it goes by the signature, where no word says that the view borrows more after the call: what is stored in the view refers to what it borrows already"}
	d.Help = []string{"return what is to be stored, and let the caller store it: a view may be given any borrow where a variable holds it"}
	if !c.p.Types.IsView(c.f.Locals[x.user].Type) {
		d.Notes = []string{"the caller holds the views that " + name + " stands for, and it goes by the signature, where no word says that they borrow more after the call: what is stored beside them refers to what they borrow already"}
		d.Help = []string{"return what is to be stored, and let the caller store it: views may be given any borrow where a variable holds them"}
	}
	item := false
	if c.f.Captured(x.user) || x.held >= 0 && c.f.Captured(ls.list[x.held].place.Root) {
		c.givenInLiteral(&d, name, what, whose == fromOwn)
		if whose != fromOwn {
			if help := c.filledByMethod(c.f.Locals[x.user].Type, l); help != "" {
				d.Help = append(d.Help, help)
			}
		}
		if at := l.place.Root; (whose == fromView || whose == fromParam) && !c.f.Captured(at) {
			item = true
			c.itemKept(&d, name, what, at, c.viewOf(c.f.Locals[x.user].Type))
		}
	}
	if whose == fromOwn {
		d.Help = []string{"let the view own what it is given: a field that is marked `sink` takes the value over, and the view is then moved and not copied"}
	} else if of := c.fieldLike(c.f.Locals[x.user].Type, l); of != "" && !(item && c.f.Loop) {
		d.Help = append(d.Help, "or build it from what "+name+" borrows already, which is a part of `"+c.f.Locals[x.user].Name+"."+of+"`")
	}
	c.diags = append(c.diags, d)
}

// returnedInLoop reports a `return` in the body of a loop over a function whose value borrows what the
// turn has: a value of its own, or an item that the function which is ranged over lent it.
func (c *checker) returnedInLoop(x clash, l loan) {
	whose, what := c.source(l)
	home, at := c.aroundLoop(), returnedPart(c.p.File, x.acc.span)
	d := diag.Diagnostic{
		Code:    diag.ReturnNotLent,
		Message: home + " returns a borrow of " + what + ", which is gone when the turn of the loop ends",
		Primary: diag.Label{Span: at, Text: "this may refer to " + what},
		Related: c.borrowedAt(l, at),
		Notes:   []string{"what is returned is lent by what the caller passed, and not given: it refers to what the caller has already"},
		Help:    []string{"to hand out a value that the function makes, return one that owns what it holds: a slice, or a struct that is no `view struct`"},
	}
	if c.isView(x) {
		d.Help = append(d.Help, "or let the view own it: a field that is marked `sink` takes the value over, and the view is then moved and not copied")
	}
	if at := l.place.Root; whose != fromOwn && !l.place.Global && !c.f.Captured(at) {
		c.itemKept(&d, "the result", what, at, types.Invalid)
		item := "`" + c.f.Locals[at].Name + "`"
		if item == "``" {
			item, what = "the item", "what the item borrows"
		}
		d.Message = home + " returns " + what + ", and an item of a loop over a function is lent for one turn"
		if at := c.f.Locals[at].Span; at != d.Primary.Span {
			d.Related = append(d.Related, diag.Label{Span: at, Text: item + " is an item of the loop"})
		}
		d.Help = append(d.Help, "or find it again in what the function was lent, by something that outlives the turn, such as its number, and return that")
	}
	c.diags = append(c.diags, d)
}

// returnInLoop returns where the value is given that a result borrows from a place which the body of a loop
// over a function led it to: in a `return` of that body. It is the one that l was made in, or the first
// one in the text.
func (c *checker) returnInLoop(l loan) (source.Span, bool) {
	found, at := false, source.Span{}
	for _, f := range c.p.Funcs {
		if !l.led || !f.Loop || f.File != c.f.File || !around(c.f.Span, f.Span) {
			continue
		}
		for _, block := range f.Blocks {
			for _, s := range block.Stmts {
				if s.Kind != mir.StmtAssign || s.Dest.Global || !f.Locals[s.Dest.Root].Out || s.Rv == mir.RvBuild && s.Alt == mir.AltAbsent {
					continue
				}
				here := around(s.Span, l.span)
				if !found || here && !around(at, l.span) || here == around(at, l.span) && s.Span.Start < at.Start {
					found, at = true, s.Span
				}
			}
		}
	}
	at = returnedPart(c.p.File, at)
	if c.nth < 0 {
		return at, found
	}
	// One of several values.
	text, start, end := c.p.File.Slice(at), -1, 0
	for i := 0; i < len(text); i++ {
		if k, _ := valueAt(text, i); k == int(c.nth) {
			if start < 0 && text[i] != ' ' && text[i] != '\t' {
				start = i
			}
			end = i + 1
		}
	}
	if start < 0 {
		return at, found
	}
	part := strings.TrimRight(text[start:end], ", \t")
	return source.Span{Start: at.Start + start, End: at.Start + start + len(part)}, found
}

// returnedPart returns where the values of a `return` statement stand.
func returnedPart(file source.File, at source.Span) source.Span {
	text := file.Slice(at)
	if rest := strings.TrimLeft(strings.TrimPrefix(text, "return"), " \t"); len(rest) < len(text) && rest != "" {
		at.Start = at.End - len(rest)
	}
	return at
}

// aroundLoop returns the name of the function that a `return` in the body of a loop over a function
// leaves, for a message: the one around the loop, and around every such loop that this one stands in.
func (c *checker) aroundLoop() string {
	name := c.f.Name
	for i := 0; i < len(c.p.Funcs); i++ {
		if f := c.p.Funcs[i]; f.Name == name {
			if !f.Loop {
				if isLiteral(f) {
					return "a function literal"
				}
				return c.shownAs(f)
			}
			name, i = name[:strings.LastIndex(name, ".func")], -1
		}
	}
	return "the function"
}

// fieldLike returns the name of a field that a view borrows, from which a value could be
// built in place of one that refers to what the loan l names: a field of the type that is
// lent there, or of a type that the view which came with the loan refers to.
func (c *checker) fieldLike(view types.Type, l loan) string {
	T := c.p.Types
	if !T.IsView(view) || l.place.Global {
		return ""
	}
	given := c.f.Locals[l.place.Root].Type
	for i := range T.NumFields(view) {
		f := T.Field(view, i)
		held := T.Borrowed(f.Type)
		if held == types.Invalid || T.HoldsBorrow(T.Elem(held)) {
			continue // the view owns it, or it holds views
		}
		if T.Elem(held) == given {
			return f.Name
		}
		for T.Under(given) == types.KindSlice || T.Under(given) == types.KindArray || T.Under(given) == types.KindOptional {
			given = T.Elem(T.Underlying(given))
		}
		for k := 0; T.IsView(given) && k < T.NumFields(given); k++ {
			if T.Field(given, k).Type == f.Type {
				return f.Name
			}
		}
	}
	return ""
}

// givenInLiteral words the message about a view of the function around a literal, which the
// literal gives something new to borrow. own is set where that belongs to the literal. The
// body of a `range` loop over a function gives a view more than that (see mir.Program.LedView).
func (c *checker) givenInLiteral(d *diag.Diagnostic, name string, what string, own bool) {
	d.Message = "a function literal stores a borrow of " + what + " in " + name + ", which belongs to the function around it"
	if own {
		d.Message = "a function literal stores a borrow of " + what + " in " + name + ", and it is gone when the literal returns"
	}
	d.Notes = []string{"the function around a literal is told nothing of what the literal stores: in a view of that function it stores only what it takes from the view itself, such as another item of a list"}
	d.Help = []string{"store it outside of the literal, where " + name + " is declared; the literal may keep what tells the value, such as its number"}
}

// filledByMethod returns the help that puts a list of views, of type list, and what a literal
// stores a borrow of into one view, which a method then fills: its receiver is a view that
// borrows the text already. "" where the list is none, or what is borrowed has no type to name.
func (c *checker) filledByMethod(list types.Type, l loan) string {
	T := c.p.Types
	if b := T.Borrowed(list); b != types.Invalid {
		list = T.Elem(b)
	}
	if T.Kind(list) != types.KindSlice || !T.HoldsBorrow(T.Elem(list)) || l.place.Global {
		return ""
	}
	of := c.f.Locals[l.place.Root].Type
	if b := T.Borrowed(of); b != types.Invalid {
		of = T.Elem(b)
	}
	if T.HoldsBorrow(of) {
		return ""
	}
	text := T.String(of)
	if T.Kind(of) == types.KindSlice && T.IsByte(T.Elem(of)) {
		text = "[]byte"
	}
	return "or give what is borrowed and the list to one view, `type Filled view struct { from " + text + "; list sink " + T.String(list) + " }`, and write a method with an `inout` receiver in place of the literal: it may store in the list what `from` refers to"
}

// itemKept words the message about a view of the function around a literal in which the
// literal keeps what it is given itself: an item of a loop, where it is the body of one. at
// is the parameter that stands for the item, what says what is kept of it, and kept is the
// view that keeps it.
func (c *checker) itemKept(d *diag.Diagnostic, name string, what string, at int32, kept types.Type) {
	item := c.f.Locals[at]
	text := "`" + item.Name + "`"
	if item.Name == "" {
		text, what = "the item", "what the item borrows"
	}
	d.Primary.Text = "this may refer to " + what
	d.Message = "a function literal keeps what it is given, " + text + ", in " + name + ", which belongs to the function around it"
	d.Notes = []string{"what a function literal is given is lent for the length of one call: whoever calls it may free that as soon as it returns"}
	d.Help = []string{}
	if c.f.Loop {
		d.Message = "an item of a loop over a function is kept in " + name + " after its turn"
		d.Notes = []string{"the function that is ranged over lends each item to the loop for one turn. What the item borrows may be gone in the next one: the type of the function does not say how long it is there"}
		if places := c.byPlace(pickName(item.Name, "k")); places != "" {
			d.Help = append(d.Help, places)
		} else if next, on := c.oneAtATime(item.Type); next != "" {
			d.Help = append(d.Help, "loop over the items that `"+next+"` gives one at a time, `for "+pickName(item.Name, "x")+" := "+on+"."+next+"() { ... }`: its signature says what they borrow from, and they may be kept for as long as that is there")
		} else {
			d.Help = append(d.Help, "loop over something that is no function: a slice, or a method that gives one item at a time, `for "+pickName(item.Name, "x")+" := it.next() { ... }`, whose signature says what the item borrows from")
		}
	}
	view := item.Type
	if b := c.p.Types.Borrowed(view); b != types.Invalid {
		view = c.p.Types.Elem(b)
	}
	if c.isCursor(view) {
		d.Help = append(d.Help, keepRef)
	} else if c.hasOwn(view) && item.Name != "" {
		d.Help = append(d.Help, "keep a value that owns its data: `"+item.Name+".Own()`")
	} else if c.hasOwn(kept) {
		d.Help = append(d.Help, "keep a value that owns its data, which the method `Own` of `"+c.p.Types.String(kept)+"` returns")
	} else if c.p.Types.HoldsBorrow(view) {
		d.Help = append(d.Help, "keep a value that owns its data: a struct that is no `view struct`, which a method of `"+c.p.Types.String(c.viewOf(view))+"` returns, `Own` by convention, with a `clone` of what the view borrows")
	} else {
		d.Help = append(d.Help, "keep a value that owns its data, which `clone` makes of "+what)
	}
}

// keeping returns the help that names a value which owns its data, for a variable that holds
// what a function lends past a change, or "" where the variable holds nothing of the kind.
func (c *checker) keeping(l loan) string {
	T := c.p.Types
	if l.holder < 0 || !l.lends {
		return ""
	}
	t := c.f.Locals[l.holder].Type
	switch view := c.viewOf(t); {
	case c.isCursor(view):
		return "to come back to the place past this, " + keepRef
	case c.hasOwn(view):
		return "to keep the data past this, keep a value that owns it, which the method `Own` of `" + T.String(view) + "` returns"
	case T.HoldsBorrow(t) && T.IsView(view):
		return "to keep the data past this, keep a value that owns it: a struct that is no `view struct`, which a method of `" + T.String(view) + "` returns, `Own` by convention, with a `clone` of what the view borrows"
	case T.Under(t) == types.KindSlice:
		return "to keep the elements past this, keep a copy of them, which `clone` makes"
	}
	return ""
}

// usedType returns the type of the variable that is used past a change: the one that holds what
// the function lent, or one that was made from it, as `tags` is by `tags := n.Tags()`.
func (c *checker) usedType(l loan, x clash) types.Type {
	if x.user >= 0 && c.f.Locals[x.user].Name != "" {
		return c.f.Locals[x.user].Type
	}
	return c.f.Locals[l.holder].Type
}

// hasOwn reports whether a type is a view with the method `Own`, which returns, by
// convention, a value that owns what the view borrows.
func (c *checker) hasOwn(view types.Type) bool {
	if !c.p.Types.IsView(view) {
		return false
	}
	for _, m := range c.p.Types.Methods(view) {
		if _, ok := c.p.Types.OwnedForm(m.Sig); ok && m.Name == "Own" {
			return true
		}
	}
	return false
}

// keepRef is the help for a cursor of package `arena` that is kept for too long.
const keepRef = "keep the Ref of the place, which `arena.RefOf` returns of a cursor: it borrows nothing, and `arena.CursorOf` makes a cursor of it again"

// isCursor reports whether a type is a cursor of package `arena`.
func (c *checker) isCursor(t types.Type) bool {
	T := c.p.Types
	if !T.IsView(t) || T.Origin(t) == types.Invalid || T.Name(T.Origin(t)) != "Cursor" {
		return false
	}
	pkg := T.Package(t)
	return pkg >= 0 && int(pkg) < len(T.Packages()) && T.Packages()[pkg] == "arena"
}

// listLooped returns how the program writes the list, of what a cursor reads as one, over whose
// `All` a loop ranges: `n.kids` for `n.kids.All()`, which stands at a span of the function f. It
// returns "" for every other expression, and reports whether the list has links.
func (c *checker) listLooped(f mir.Func, at source.Span) (string, bool) {
	for _, block := range f.Blocks {
		t := block.Term
		if t.Kind != mir.TermCall || t.Span != at || t.Func < 0 || int(t.Func) >= len(c.p.Funcs) {
			continue
		}
		name, text := c.p.Funcs[t.Func].Name, c.p.File.Text[at.Start:at.End]
		items, links := strings.HasPrefix(name, "arena.Items["), strings.HasPrefix(name, "arena.Links[")
		if (items || links) && strings.HasSuffix(name, ".All") && strings.HasSuffix(text, ".All()") {
			return strings.TrimSuffix(text, ".All()"), links
		}
	}
	return "", false
}

// overRefs says how a loop over the values of a Span, which are read through a cursor, is
// written for a body that changes the graph: over the Refs, which borrow nothing. use is what
// the loop ranges over. It returns "" for a loop over anything else, also over such a list that a
// function returns or that a field holds, which does not say what Span it was read from.
func (c *checker) overRefs(use source.Span) string {
	list, links := c.listLooped(c.f, use)
	at := strings.LastIndex(list, ".")
	if links || at <= 0 || !c.readsLink(source.Span{Start: use.Start, End: use.Start + len(list)}) {
		return ""
	}
	name := list[at+1:]
	return "loop over the Refs, which borrow nothing: `" + name + " := (*" + list[:at] + ")." + name + "` before the loop, and `for r := range " + name + ".Refs() { ... }`, with a cursor made in each turn, by `arena.CursorOf`"
}

// readsLink reports whether what stands at a span of the function reads a Span through a cursor:
// a call of `items` of package `arena`, which the program does not write.
func (c *checker) readsLink(at source.Span) bool {
	for _, block := range c.f.Blocks {
		if t := block.Term; t.Kind == mir.TermCall && t.Span == at && t.Func >= 0 && int(t.Func) < len(c.p.Funcs) && strings.HasPrefix(c.p.Funcs[t.Func].Name, "arena.items[") {
			return true
		}
	}
	return false
}

// byPlace says how the cursors of a loop over the `All` of a list are kept past their turn: they
// are taken from the list by their place. The function that is checked is the body of the loop,
// and item how it names what it is given. It returns "" for a loop over anything else.
func (c *checker) byPlace(item string) string {
	for _, f := range c.p.Funcs {
		for _, block := range f.Blocks {
			t := block.Term
			if len(t.Args) == 0 || !c.givesBody(f, t.Args[len(t.Args)-1].Value) {
				continue
			}
			for _, made := range f.Blocks {
				if at := made.Term.Span; made.Term.Kind != mir.TermCall || at.Start < t.Span.Start || t.Span.End < at.End {
					continue // not what the loop ranges over
				}
				if list, _ := c.listLooped(f, made.Term.Span); list != "" {
					return "loop over the places, and take each cursor with `Get`, which borrows from the graph and not from the turn: `for i := range " + list + ".Len() { " + item + " := " + list + ".Get(i) ... }`"
				}
			}
		}
	}
	return ""
}

// heldBy returns the type of what a borrow is held in where it meets something else: of the
// local that uses it there, or else of the one that it was made for.
func (c *checker) heldBy(x clash, l loan) types.Type {
	switch {
	case x.user >= 0:
		return c.f.Locals[x.user].Type
	case l.holder >= 0:
		return c.f.Locals[l.holder].Type
	}
	return types.Invalid
}

// itemOf returns the type of the last thing that a function over which a loop ranges gives the
// body for each turn, or Invalid where a type is no such function.
func (c *checker) itemOf(t types.Type) types.Type {
	T := c.p.Types
	if T.Under(t) != types.KindFunc || T.Count(T.Underlying(t)) != 1 {
		return types.Invalid
	}
	body := T.Underlying(T.At(T.Underlying(t), 0))
	if T.Kind(body) != types.KindFunc || T.Count(body) == 0 {
		return types.Invalid
	}
	return T.At(body, T.Count(body)-1)
}

// viewOf returns the view that a type is, or that a value of the type may hold.
func (c *checker) viewOf(t types.Type) types.Type {
	T := c.p.Types
	for depth := 0; depth < 64 && !T.IsView(t); depth++ {
		switch T.Under(t) {
		case types.KindSlice, types.KindArray, types.KindOptional:
			t = T.Elem(T.Underlying(t))
		default:
			return t
		}
	}
	return t
}

// pickName returns a name, or what stands for one where there is none.
func pickName(name string, other string) string {
	if name == "" {
		return other
	}
	return name
}

// oneAtATime returns the method that gives the items of a loop one at a time, as in
// `Next() Row? from s`, for a loop over another method of the same value, and how the program
// names the value; "" where there is none. item is the type of what the loop is given.
func (c *checker) oneAtATime(item types.Type) (string, string) {
	T := c.p.Types
	for _, f := range c.p.Funcs {
		for _, block := range f.Blocks {
			t := block.Term
			if t.Kind != mir.TermCall || len(t.Args) < 2 || int(t.Func) < 0 || int(t.Func) >= len(c.p.Funcs) || !c.givesBody(f, t.Args[len(t.Args)-1].Value) {
				continue
			}
			method := c.p.Funcs[t.Func].Name
			owner := method[:strings.LastIndex(method, ".")+1]
			for _, other := range c.p.Funcs {
				if !strings.HasPrefix(other.Name, owner) || strings.Contains(other.Name[len(owner):], ".") || len(other.From) != 1 || other.From[0].At != 0 || len(other.Params) != 1 || len(other.Results) != 1 {
					continue
				}
				if r := other.Locals[other.Results[0]].Type; T.Under(r) == types.KindOptional && T.Elem(T.Underlying(r)) == item {
					on := "x"
					if o := t.Args[0].Value; o.Reads() {
						around := *c
						around.f = f
						if name, ok := around.variable(o.Place); ok {
							on = name
						}
					}
					return other.Name[len(owner):], on
				}
			}
		}
	}
	return "", ""
}

// givesBody reports whether an operand of a function is the function value of the literal
// that is checked.
func (c *checker) givesBody(f mir.Func, o mir.Operand) bool {
	if !o.Reads() || o.Place.Global || len(o.Place.Proj) > 0 {
		return false
	}
	for _, block := range f.Blocks {
		for _, s := range block.Stmts {
			if s.Kind == mir.StmtAssign && s.Rv == mir.RvClosure && !s.Dest.Global && s.Dest.Root == o.Place.Root && s.Func >= 0 && int(s.Func) < len(c.p.Funcs) && c.p.Funcs[s.Func].Name == c.f.Name {
				return true
			}
		}
	}
	return false
}

// isView reports whether what the function returns is a view, or a value that may hold one.
func (c *checker) isView(x clash) bool {
	for i, t := range c.f.DeclaredResults(c.p.Types) {
		if x.returned && (c.nth < 0 || int(c.nth) == i) && c.p.Types.HoldsBorrow(t) && c.p.Types.Borrowed(t) == types.Invalid {
			return true
		}
	}
	return false
}

// ofCaller reports whether a place is one that the caller holds.
func (c *checker) ofCaller(p mir.Place) bool {
	return !p.Global && c.f.Locals[p.Root].Kind == mir.LocalParam && c.f.Locals[p.Root].Ref
}

// sameField returns the place that a view was given a value at, by the name of the variable
// that holds the view.
func (c *checker) sameField(x clash, view mir.Place) (string, bool) {
	held, ok := c.variable(view)
	at, known := c.variable(x.given)
	name := c.f.Locals[x.user].Name
	if !ok || !known || name == "" || !strings.HasPrefix(at, name) {
		return "", false
	}
	rest := at[len(name):]
	if rest != "" && rest[0] != '.' && rest[0] != '[' {
		return "", false
	}
	return held + rest, true
}

// borrowsItself reports a view that is given a borrow of its own storage.
func (c *checker) borrowsItself(ls loans, x clash) {
	l := ls.list[x.loan]
	what, part := c.quoted(l.place, l.span), "a part of the view itself"
	help := "keep the positions of the part in the view, as numbers, and slice " + what + " where the part is used"
	if len(l.place.Proj) == 0 {
		part = "the view itself"
		help = "hold the new value in a variable of its own, and leave " + what + " as it is while that one is used"
	}
	c.diags = append(c.diags, diag.Diagnostic{
		Code:    diag.ViewOfItself,
		Message: "a view cannot borrow " + what + ", which is " + part,
		Primary: diag.Label{Span: x.acc.span, Text: "this may refer to storage of the view"},
		Related: c.borrowedAt(l, x.acc.span),
		Notes:   []string{"a view is copied and moved as any other value is, and its storage goes with it: the borrow would go on to refer to where the view was"},
		Help:    []string{help},
	})
}
