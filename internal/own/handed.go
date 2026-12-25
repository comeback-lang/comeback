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
		if other != "" && other != "_" {
			d.Fixes = c.clauseFix(other, "say that the result borrows from `"+other+"`, if that is what is meant")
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
	if whose == fromOwn {
		d.Help = []string{"let the view own what it is given: a field that is marked `sink` takes the value over, and the view is then moved and not copied"}
	} else if of := c.fieldLike(c.f.Locals[x.user].Type, l); of != "" {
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
