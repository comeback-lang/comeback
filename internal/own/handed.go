package own

import (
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
	return fromOwn, c.quoted(l.place, l.span)
}

// shown returns the name of the function for a message, as its declaration has it: one with
// type parameters is checked for several lists of type arguments, and has one message.
func (c *checker) shown() string {
	if isLiteral(c.f) {
		return "a function literal"
	}
	name := c.p.Shown(c.f.Name, c.f)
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

// windowNote says why a borrow of a slice is a borrow of the local that has a window, for a loan
// of that local, or nothing for any other loan.
func (c *checker) windowNote(l loan) []string {
	if !l.slot {
		return []string{}
	}
	name, there := "`"+c.f.Locals[l.place.Root].Name+"`", "`"+c.f.Locals[l.place.Root].Name+"` itself"
	if c.f.Locals[l.place.Root].Name == "" {
		name, there = "this", "the window, which has no name,"
	}
	if at := c.f.Locals[l.holder]; at.Ref || c.p.Types.Under(at.Type) == types.KindFunc {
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
	name := "`" + c.f.Locals[param].Name + "`"
	if c.clauseWritten() {
		return diag.Label{Span: c.f.Clause, Text: "the result borrows from " + name}
	}
	return diag.Label{Span: c.f.Locals[param].Span, Text: "with no `from` clause, the result borrows from " + name + ", the one parameter that it can borrow from"}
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
			next := j + 1
			for next < len(block.Stmts) && block.Stmts[next].Kind == mir.StmtBorrow {
				next++
			}
			if next == len(block.Stmts) || block.Stmts[next].Kind != mir.StmtAssign || block.Stmts[next].Rv != mir.RvClosure {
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
	param := c.f.Locals[x.user]
	name, fn := "`"+param.Name+"`", c.shown()
	whose, what := c.source(l)
	related := c.borrowedAt(l, x.acc.span)
	related = append(related, c.lender(x.user))
	d := diag.Diagnostic{
		Code:    diag.ReturnNotLent,
		Message: fn + " returns a borrow of " + what + ", and its result borrows from " + name + " alone",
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
		d.Notes = append(d.Notes, "a slice is passed as a window too: the caller keeps the elements, and the start and the length that "+what+" has are the function's own")
		d.Help = []string{"make the view in the function literal that is returned: the literal has " + what + " for itself"}
	case !l.place.Global && l.place.Root == x.user:
		d.Message = fn + " returns a borrow of " + what + ", which the view " + name + " holds itself, and its result borrows what " + name + " borrows"
		d.Notes = []string{"a view may be copied, moved or gone while what it borrows is still there: a result `from " + param.Name + "` may be used for as long as that is there, and so it cannot refer to the view"}
		if c.p.Types.IsView(param.Type) && len(l.place.Proj) == 0 {
			d.Message = fn + " returns a borrow of " + what + " itself, and its result borrows what " + name + " borrows"
		}
		if !c.p.Types.IsView(param.Type) {
			d.Message = fn + " returns a borrow of " + what + " itself, and its result borrows what the views in " + name + " borrow"
			d.Notes = []string{"the views in " + name + " refer to values that may still be there when " + name + " is gone: a result `from " + param.Name + "` may be used for as long as they are, and so it cannot refer to " + name}
		}
		if !param.Ref && !param.Dependent && !c.p.Types.IsCopy(param.Type) {
			// The function was given the view: what that holds itself is gone when it returns.
			d.Notes = []string{name + " is declared `sink`: it belongs to " + fn + ", and what it holds itself is gone when the function returns"}
			d.Help = []string{"to lend the caller a part of " + name + ", take it in the default mode, or with `inout`, and name it with `&` in the clause: `from &" + param.Name + "`", "or let what is returned own its part: a field that is marked `sink` takes the value over"}
			break
		}
		lent := "the view"
		if !c.p.Types.IsView(param.Type) {
			lent = name
		}
		d.Fixes = c.clauseFix("&"+param.Name, "lend "+lent+" itself as well: the caller then keeps "+name+" where it is for as long as it uses the result")
		for _, r := range c.f.Results {
			// A value that is copied anyway need not be lent.
			if held := c.p.Types.Borrowed(c.f.Locals[r].Type); c.clauseWritten() && held != types.Invalid && c.p.Types.IsCopy(c.p.Types.Elem(held)) {
				d.Help = []string{"leave out the clause where a copy will do: the caller then gets a value of its own"}
			}
		}
	case whose == fromOwn:
		d.Message = fn + " returns a borrow of " + what + ", which is gone when the function returns"
		d.Notes = []string{"what is returned is lent by " + name + " and not given: it refers to what the caller has already"}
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
		d.Notes = []string{"the caller keeps what the result borrows in use for as long as it uses the result, and it goes by the signature: here that is " + name + " and nothing else"}
		d.Help = []string{"a result borrows from one parameter: where it may refer to one of two, return a value that owns what it holds, made with `clone`"}
	case whose == fromGlobal:
		d.Notes = []string{"the caller keeps what the result borrows in use for as long as it uses the result, and it goes by the signature: nothing there would keep the program from changing the package variable in the meantime"}
		d.Help = []string{"return what refers to " + name + " alone"}
	default:
		d.Notes = []string{"the caller keeps what the result borrows in use for as long as it uses the result, and it goes by the signature: here that is " + name + " and nothing else"}
		if !l.place.Global && c.f.Captured(l.place.Root) {
			d.Notes = append(d.Notes, "`"+other+"` belongs to the function around the literal: whoever calls the literal knows what it passes, and nothing of what the literal captures")
			d.Help = []string{"give the literal a parameter that `" + other + "` is passed to, and name that one in the clause", "or return a value that owns what it holds, made with `clone`"}
			break
		}
		if other != "" && other != "_" {
			d.Fixes = c.clauseFix(other, "say that the result borrows from `"+other+"`, if that is what is meant")
		}
	}
	if c.borrowsReturned() {
		d.Message = strings.Replace(d.Message, " returns a borrow of ", " returns a function value that borrows ", 1)
		d.Related = append(d.Related, c.usedIn(l, x.acc.span)...)
		switch {
		case l.place.Root == x.user && len(d.Help) == 2:
			d.Help[1] = "or return a function literal that uses " + name + " itself: the literal then takes it over"
		case l.slot && l.place.Root == x.user:
		case whose == fromOwn && len(d.Help) > 0 && l.place.Root != x.user:
			d.Help = []string{"to hand out what the function makes, let a function literal own it: capture " + c.quoted(l.place, l.span) + " in the literal that is returned, and make the view of it there"}
		case x.mixed && l.place.Root != x.user:
			d.Help = []string{"a result borrows from one parameter: gather what is needed of the other one into a value of its own before the literal, with `clone`, and let the literal use that"}
		}
	}
	c.diags = append(c.diags, d)
}

// givenElse reports a view of the caller, or one that is reached through a borrow, that is
// given a borrow of something that it did not borrow before.
func (c *checker) givenElse(ls loans, x clash) {
	l := ls.list[x.loan]
	name := "`" + c.f.Locals[x.user].Name + "`"
	whose, what := c.source(l)
	d := diag.Diagnostic{
		Code:    diag.ViewGiven,
		Primary: diag.Label{Span: x.acc.span, Text: "this may refer to " + what},
		Related: c.borrowedAt(l, x.acc.span),
	}
	if x.held >= 0 && !c.ofCaller(ls.list[x.held].place) {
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
		if at := l.place.Root; (whose == fromView || whose == fromParam) && !c.f.Captured(at) {
			item = true
			c.itemKept(&d, name, what, at)
		}
	}
	if whose == fromOwn {
		d.Help = []string{"let the view own what it is given: a field that is marked `sink` takes the value over, and the view is then moved and not copied"}
	} else if of := c.fieldLike(c.f.Locals[x.user].Type, l); of != "" && !(item && c.f.Loop) {
		d.Help = append(d.Help, "or build it from what "+name+" borrows already, which is a part of `"+c.f.Locals[x.user].Name+"."+of+"`")
	}
	c.diags = append(c.diags, d)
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
// body of a `range` loop over a function is such a literal.
func (c *checker) givenInLiteral(d *diag.Diagnostic, name string, what string, own bool) {
	if c.f.Loop {
		d.Message = "the body of a loop over a function stores a borrow of " + what + " in " + name + ", which is declared outside of the loop"
		if own {
			d.Message = "the body of a loop over a function stores a borrow of " + what + " in " + name + ", and it is gone when the turn ends"
		}
		d.Notes = []string{"such a body is a function literal, which the function that is ranged over calls for each item. A literal is given nothing that the function around it does not know of, so what it stores in a view of that function refers to what the view borrows already"}
		d.Help = []string{"keep in the loop what tells the value, such as its number, and store the borrow after the loop", "or loop over something that is no function, such as a slice, or a method that gives an item at a time: `for x := it.next() { ... }`"}
		return
	}
	d.Message = "a function literal stores a borrow of " + what + " in " + name + ", which belongs to the function around it"
	if own {
		d.Message = "a function literal stores a borrow of " + what + " in " + name + ", and it is gone when the literal returns"
	}
	d.Notes = []string{"the function around a literal is told nothing of what the literal stores: in a view of that function it stores what refers to something that the view borrows already"}
	d.Help = []string{"store it outside of the literal, where " + name + " is declared; the literal may keep what tells the value, such as its number"}
}

// itemKept words the message about a view of the function around a literal in which the
// literal keeps what it is given itself: an item of a loop, where it is the body of one. at
// is the parameter that it is given it by, and what says what is kept of it.
func (c *checker) itemKept(d *diag.Diagnostic, name string, what string, at int32) {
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
		if next, on := c.oneAtATime(item.Type); next != "" {
			d.Help = append(d.Help, "loop over the items that `"+next+"` gives one at a time, `for "+pickName(item.Name, "x")+" := "+on+"."+next+"() { ... }`: its signature says what they borrow from, and they may be kept for as long as that is there")
		} else {
			d.Help = append(d.Help, "loop over something that is no function: a slice, or a method that gives one item at a time, `for "+pickName(item.Name, "x")+" := it.next() { ... }`, whose signature says what the item borrows from")
		}
	}
	view := item.Type
	if b := c.p.Types.Borrowed(view); b != types.Invalid {
		view = c.p.Types.Elem(b)
	}
	owns := false
	if c.p.Types.IsView(view) {
		for _, m := range c.p.Types.Methods(view) {
			owns = owns || m.Name == "Own"
		}
	}
	if owns && item.Name != "" {
		d.Help = append(d.Help, "keep a value that owns its data: `"+item.Name+".Own()`")
	} else if c.p.Types.HoldsBorrow(view) {
		d.Help = append(d.Help, "keep a value that owns its data: a struct that is no `view struct`, which a method of `"+c.p.Types.String(c.viewOf(view))+"` returns, `Own` by convention, with a `clone` of what the view borrows")
	} else {
		d.Help = append(d.Help, "keep a value that owns its data, which `clone` makes of "+what)
	}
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
				if !strings.HasPrefix(other.Name, owner) || strings.Contains(other.Name[len(owner):], ".") || other.From != 1 || len(other.Params) != 1 || len(other.Results) != 1 {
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
	for _, r := range c.f.Results {
		if t := c.f.Locals[r].Type; x.returned && c.p.Types.HoldsBorrow(t) && c.p.Types.Borrowed(t) == types.Invalid {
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
