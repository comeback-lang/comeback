package mir

import (
	"strconv"

	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/types"
)

// This file says what a call through any kind of callee yields that borrows: a function that
// the call names, a function value, whose type has the clause, or a method that an interface
// lists. It says too what a borrow may refer to after a loop over a function whose body gives it
// another place.

// A Yield says of one argument of a call that what the call yields borrows from it. A clause
// that names several parameters gives one for each.
type Yield struct {
	// Arg is an argument that the `from` clause names, by its place among Term.Args, and
	// Given is that argument. Path leads from there to the part that the clause names. For what
	// the body of a loop leads a borrow to, Given is what the body captured, and Arg is -1.
	Arg   int
	Given Arg
	Path  []int32
	// Param is the type of the parameter, and Viewed is set where it holds a borrow: the
	// result borrows what the argument borrows. With Self it borrows from the place of the
	// argument as well.
	Param  types.Type
	Viewed bool
	Self   bool
	// Over is set where the parameter takes a function value over: the result borrows from
	// what that borrowed from.
	Over bool
	// Whole is set where the parameter is the place of the argument, and not the bits that
	// a slice is made of: the result may be a part of the place.
	Whole bool
	// Only has the results that borrow from the argument, where the results of the callee have
	// clauses of their own (see types.Source).
	Only []int32
	// Name is what a message calls the callee.
	Name string
	// Span is where the body of a loop gives a borrow the place, for what it leads one to, and Returns is set where the
	// function around the loop returns then (see Lead.Returns).
	Span    source.Span
	Returns bool
	// Behind is set where the body of a loop leads a slot to a view that borrows the place (see Lead.Behind).
	Behind bool
}

// About reports whether result i of the callee borrows from the argument.
func (y Yield) About(i int) bool {
	return types.Source{Only: y.Only}.About(i)
}

// Named returns the place that the result of a call borrows from by a Yield of it: the
// argument, or the part of it that the clause names, or what the view there borrows, which
// stays when the view ends or is given another value.
func (y Yield) Named() Place {
	place := y.Given.Value.Place
	for _, field := range y.Path {
		place = Field(place, int(field))
	}
	if y.Viewed && !y.Self {
		return Lent(place)
	}
	return place
}

// Yields returns what a call says of its results, and nothing for a call whose results borrow
// nothing.
func (p *Program) Yields(t Term) []Yield {
	T := p.Types
	none := []Yield{}
	sig, skipped, name := types.Invalid, 0, ""
	switch t.Kind {
	case TermCall:
		if t.Func < 0 || int(t.Func) >= len(p.Funcs) {
			return none
		}
		f := p.Funcs[t.Func]
		out := []Yield{}
		for _, s := range f.From {
			if s.At < 0 || s.At >= len(f.Params) || s.At >= len(t.Args) {
				return none
			}
			param := f.Locals[f.Params[s.At]]
			out = append(out, Yield{Arg: s.At, Given: t.Args[s.At], Path: s.Path, Param: param.Type, Viewed: T.HoldsBorrow(param.Type), Self: s.Self, Over: param.Carried, Whole: param.Ref && (param.ReadOnly || param.Whole), Only: s.Only, Name: f.Name})
		}
		return out
	case TermCallValue:
		sig, name = T.Underlying(t.A.Type), "a "+T.String(t.A.Type)
	case TermCallMethod:
		// The value that the method is called on comes first. It is lent where it is, and
		// what the method lends of it is a part of what that place holds.
		if len(t.Args) == 0 || !T.IsDynamic(t.Args[0].Value.Type) || t.Slot < 0 || int(t.Slot) >= T.NumIMethods(t.Args[0].Value.Type) {
			return none
		}
		on := t.Args[0].Value.Type
		m := T.IMethod(on, int(t.Slot))
		sig, skipped, name = m.Sig, 1, "("+T.String(on)+")."+m.Name
	default:
		return none
	}
	out := []Yield{}
	for _, s := range T.Sources(sig) {
		if s.At < 0 && skipped > 0 {
			out = append(out, Yield{Arg: 0, Given: t.Args[0], Path: s.Path, Param: t.Args[0].Value.Type, Whole: true, Only: s.Only, Name: name})
			continue
		}
		if s.At < 0 || s.At+skipped >= len(t.Args) {
			return none
		}
		param := T.At(sig, s.At)
		out = append(out, Yield{
			Arg:    s.At + skipped,
			Given:  t.Args[s.At+skipped],
			Path:   s.Path,
			Param:  param,
			Viewed: T.HoldsBorrow(param),
			Self:   s.Self,
			Over:   T.ParamMode(sig, s.At) == types.ModeSink && T.Under(param) == types.KindFunc,
			Whole:  T.ParamWhole(sig, s.At) || PassAt(T, sig, s.At) == PassRef,
			Only:   s.Only,
			Name:   name,
		})
	}
	return out
}

// A Holding is a value that a call yields and that holds a borrow.
type Holding struct {
	// Dest is the place that the result of the call is put in, and Part, from 1, the value there
	// which this is about, where several stand together and each borrows from what its own
	// clause says. Type is the type of the value.
	Dest Place
	Part int32
	Type types.Type
	// From has the arguments that it borrows from.
	From []Yield
	// Adds is set for a borrow that the call may have given another place: it may refer to that, or
	// go on to refer to what it did.
	Adds bool
}

// A Lead says that the body of a loop over a function gives a borrow, or a window, of the function
// around the loop another place to refer to.
//
// The borrow is handed to the body in a slot: a temporary of the function around the loop whose value
// is the borrow, and which the body has as a captured place. Where a turn begins the body binds a
// variable of its own to what the borrow in the slot leads to, and where the turn ends it puts the
// borrow back that the variable is by then. After the call that the loop is, StmtHeld statements say of
// each slot what else it may refer to now, one for each Lead, and the function takes the borrow back.
//
// A variable that holds a view, or a slice of them, needs no slot: its address is what the body has. The body
// gives it another value where it is, and says the same of what that borrows (see LedView).
type Lead struct {
	// Slot is the slot, or the variable that holds a view, by its place among Func.Params.
	Slot int
	// From is what the body may lead the borrow to: a part of the captured place with the
	// number From.At among Func.Params. Where that is a slot, or holds a view, it is what the
	// borrow there led to when the loop began, or, with Self, a part of the view.
	From types.Source
	// Global is set where that is a package variable, which the body reaches by its name: From.At is then its
	// number among Program.Globals. In an `init` function the body captures it as any other place.
	Global bool
	// Within is set where the place is a slice, and only elements of it are borrowed.
	Within bool
	// Behind is set for a slot of a borrow of a view, where the borrow does not lead to the place: the view that it leads to
	// borrows it. A list of the view's own type may be the one as well as the other, and has a lead for each then.
	Behind bool
	// Last is set where the loop has no other turn with what the body gave the borrow, or the view: no turn begins with
	// it, but for the first one where the borrow led there before the loop. Clashes is set beside it where the body
	// does something to the place that it could not do then, as long as it uses what the borrow led to.
	Last    bool
	Clashes bool
	// Returns is set beside Last where the function around the loop returns in every turn that gives the borrow that place.
	// It is said where that function has seen that it returns, and nowhere else behind the loop.
	Returns bool
	// Mut is set in Func.Lends, for a call that writes what it is lent.
	Mut bool
	// Span is where the body gives the borrow that place.
	Span source.Span
}

// Root returns the place that a borrow is led to a part of, in the body of a loop: a parameter of it, or a
// package variable.
func (l Lead) Root(f Func) Place {
	if l.Global {
		return Place{Global: true, Root: int32(l.From.At), Proj: []Proj{}}
	}
	return LocalPlace(f.Params[l.From.At])
}

// LedView reports whether a local is a variable of the function around a loop over a function that holds a
// view, and to which the body of the loop may give another one: f is the body. So is a variable that
// holds a borrow which the body returns, on its way out of the body.
func (p *Program) LedView(f Func, local int32) bool {
	at := f.Locals[local]
	return f.Loop && at.Kind == LocalParam && at.Ref && !at.ReadOnly && p.Types.HoldsBorrow(at.Type) && p.Types.Kind(at.Type) != types.KindBorrow && f.Captured(local)
}

// OfViews reports whether the body of a loop is handed a borrow of a view, or a window of views, as the parameter with a
// number: what the views there borrow is told apart from where the borrow leads (see Lead.Behind).
func (p *Program) OfViews(f Func, slot int) bool {
	T, t := p.Types, f.Locals[f.Params[slot]].Type
	return T.IsBorrow(t) && T.HoldsBorrow(T.Elem(T.Borrowed(t)))
}

// NeverThere reports whether the body of a loop cannot lead a slot of views itself to the place of a lead: the slot is for
// writing, and the body only reads the place, or that is what a variable borrows to read it.
func (p *Program) NeverThere(f Func, lead Lead) bool {
	T := p.Types
	if lead.Global || !p.OfViews(f, lead.Slot) || !T.LentToWrite(f.Locals[f.Params[lead.Slot]].Type) {
		return false
	}
	from := f.Locals[f.Params[lead.From.At]]
	if lead.From.Self || !T.HoldsBorrow(from.Type) {
		return from.ReadOnly
	}
	return !T.IsBorrow(from.Type) && !T.LentToWrite(from.Type)
}

// Onward returns what follows from two leads of the body of a loop where the second one gives something to the slot, or the
// variable, that the first one names: the slot of the first one may lead there as well, or the view behind it borrow that.
func (p *Program) Onward(f Func, lead Lead, next Lead) []Lead {
	from := f.Locals[f.Params[lead.From.At]].Type
	next.Slot, next.Last, next.Returns = lead.Slot, lead.Last, lead.Returns
	if !p.OfViews(f, lead.Slot) {
		next.Behind = false
		return []Lead{next}
	}
	// The view in a variable to which the slot is led borrows what the variable is given.
	next.Behind = next.Behind || lead.Behind || lead.From.Self
	if next.Behind || p.Types.IsBorrow(from) {
		return []Lead{next}
	}
	// The slot is led to something that a variable borrows, which may be what the variable is given, or lie further on.
	behind := next
	behind.Behind = true
	return []Lead{next, behind}
}

// ledBy returns what the borrows that an argument of a call is lent in slots may refer to after the
// call, where the argument is the body of a loop over a function that leads them elsewhere.
func (p *Program) ledBy(f Func, arg Arg) []Holding {
	s, ok := p.madeFor(f, arg)
	if !ok {
		return []Holding{}
	}
	out := p.Led(s)
	for _, h := range out {
		for i, y := range h.From {
			// The body cannot tell a window of views from a slice that a variable owns. Where the variable has a window,
			// what is borrowed are the elements, wherever they are, and not the variable.
			h.From[i].Whole = y.Whole && !(y.Self && windowOfViews(*p, f, y.Given.Value.Place))
		}
	}
	return out
}

// windowOfViews reports whether a place is the whole of a local that has a slice of views which something else owns: a
// window, or a parameter in the default mode.
func windowOfViews(p Program, f Func, place Place) bool {
	if place.Global || len(place.Proj) > 0 {
		return false
	}
	at := f.Locals[place.Root]
	return at.Dependent && !at.Ref && p.Types.Under(at.Type) == types.KindSlice && p.Types.HoldsBorrow(at.Type)
}

// madeFor returns the statement that makes the function value which an argument of a call is, where a temporary holds one.
func (p *Program) madeFor(f Func, arg Arg) (Stmt, bool) {
	at := arg.Value.Place
	if !arg.Value.Reads() || at.Global || len(at.Proj) > 0 || f.Locals[at.Root].Kind != LocalTemp || p.Types.Under(f.Locals[at.Root].Type) != types.KindFunc {
		return Stmt{}, false
	}
	for _, block := range f.Blocks {
		for _, s := range block.Stmts {
			if s.Kind != StmtAssign || s.Rv != RvClosure || s.Dest.Global || s.Dest.Root != at.Root || s.Func < 0 || int(s.Func) >= len(p.Funcs) {
				continue
			}
			return s, true
		}
	}
	return Stmt{}, false
}

// Led returns what the borrows that a function value was handed in slots may refer to once it has been
// called: s is the statement that makes the value. There is one Holding for each slot that the function
// leads elsewhere, in the order of the slots.
func (p *Program) Led(s Stmt) []Holding {
	out := []Holding{}
	body := p.Funcs[s.Func]
	if len(body.Leads) == 0 {
		return out
	}
	held := s.Passed()
	for slot := 0; slot < int(body.Captures) && slot < len(held); slot++ {
		h := Holding{Dest: held[slot].Value.Place, Type: body.Locals[body.Params[slot]].Type, From: []Yield{}, Adds: true}
		for _, lead := range body.Leads {
			if lead.Slot != slot || lead.From.At < 0 || !lead.Global && (lead.From.At >= len(held) || lead.From.At >= len(body.Params)) || lead.Global && lead.From.At >= len(p.Globals) {
				continue
			}
			from, given := types.Invalid, Arg{Pass: PassRef}
			if lead.Global {
				from = p.Globals[lead.From.At].Type
				given.Value = Copy(lead.Root(body), from)
			} else {
				from, given = body.Locals[body.Params[lead.From.At]].Type, held[lead.From.At]
			}
			h.From = append(h.From, Yield{Arg: -1, Given: given, Path: lead.From.Path, Param: from, Viewed: p.Types.HoldsBorrow(from), Self: lead.From.Self, Whole: !lead.Within, Name: body.Name, Span: lead.Span, Returns: lead.Returns, Behind: lead.Behind})
		}
		if len(h.From) > 0 {
			out = append(out, h)
		}
	}
	return out
}

// HeldAfter returns what a call yields that holds a borrow, in the order in which the
// statements after the call say what each of them borrows (StmtHeld): one statement for each
// argument that it borrows from, of which all but the first for one place have Flag. The borrows that
// the body of a loop gives another place come last, and all of their statements have Flag.
func (p *Program) HeldAfter(f Func, t Term) []Holding {
	out := []Holding{}
	if t.Kind != TermCall && t.Kind != TermCallValue && t.Kind != TermCallMethod {
		return out
	}
	yields := p.Yields(t)
	about := func(i int) []Yield {
		list := []Yield{}
		for _, y := range yields {
			if y.About(i) {
				list = append(list, y)
			}
		}
		return list
	}
	each := false
	for _, y := range yields {
		each = each || len(y.Only) > 0
	}
	for i, d := range t.Dests {
		held := PlaceType(*p, f, d)
		if !p.Types.HoldsBorrow(held) {
			continue
		}
		all := Together(p.Types, held)
		if !each || all == types.Invalid {
			out = append(out, Holding{Dest: d, Type: held, From: about(i)})
			continue
		}
		for k := 0; k < p.Types.Count(all); k++ {
			if one := p.Types.At(all, k); p.Types.HoldsBorrow(one) {
				out = append(out, Holding{Dest: d, Part: int32(k) + 1, Type: one, From: about(k)})
			}
		}
	}
	for _, arg := range t.Args {
		out = append(out, ledWhere(p.ledBy(f, arg), false)...)
	}
	return out
}

// HeldReturning returns what the slots refer to beside that where the function around a loop returns, because the body did:
// t is the call that the loop is. The statements that say it stand where the function has seen that (see
// ReturnsBehind), and each of them has Flag.
func (p *Program) HeldReturning(f Func, t Term) []Holding {
	out := []Holding{}
	if t.Kind != TermCall && t.Kind != TermCallValue && t.Kind != TermCallMethod {
		return out
	}
	for _, arg := range t.Args {
		out = append(out, ledWhere(p.ledBy(f, arg), true)...)
	}
	return out
}

// ledWhere returns the part of what the body of a loop leads its slots to that holds on the ways out by which the function
// around the loop returns alone, or the rest.
func ledWhere(led []Holding, returns bool) []Holding {
	out := []Holding{}
	for _, h := range led {
		from := []Yield{}
		for _, y := range h.From {
			if y.Returns == returns {
				from = append(from, y)
			}
		}
		if h.From = from; len(from) > 0 {
			out = append(out, h)
		}
	}
	return out
}

// PassAt returns how a value goes to parameter i of a function type.
func PassAt(T types.Table, sig types.Type, i int) PassKind {
	t := T.At(sig, i)
	switch mode := T.ParamMode(sig, i); {
	case mode == types.ModeInout:
		return PassInout
	case T.ParamLentWhole(sig, i):
		return PassRef
	case T.IsCopy(t):
		return PassCopy
	case mode == types.ModeSink:
		return PassMove
	}
	return PassLend
}

// ClauseFits reports whether a function says of its results what a function type does, where
// the function has skipped parameters before those of the type.
func ClauseFits(T types.Table, f Func, sig types.Type, skipped int) bool {
	said := T.Sources(sig)
	if len(said) != len(f.From) {
		return false
	}
	for i, s := range said {
		o := f.From[i]
		if s.At+skipped != o.At || s.Self != o.Self || len(s.Path) != len(o.Path) || len(s.Only) != len(o.Only) {
			return false
		}
		for k := range s.Only {
			if s.Only[k] != o.Only[k] {
				return false
			}
		}
		for k := range s.Path {
			if s.Path[k] != o.Path[k] {
				return false
			}
		}
	}
	return true
}

// clause checks that a function which is made a value says of its result what the type of the
// value does: whoever calls the value knows the type alone. skipped is how many parameters
// the function has before those of the type: what the value captured.
func (v *verifier) clause(callee Func, sig types.Type, skipped int, dest types.Type) {
	T := v.p.Types
	if !ClauseFits(T, callee, sig, skipped) {
		v.fail("a function value of " + callee.Name + ", whose result borrows from another parameter than " + v.name(dest) + " says")
		return
	}
	for i := 0; i < T.Count(sig) && skipped+i < len(callee.Params); i++ {
		param := callee.Locals[callee.Params[skipped+i]]
		if T.ParamMode(sig, i) == types.ModeInout {
			continue
		}
		if (PassAt(T, sig, i) == PassRef) != (param.Ref && param.ReadOnly) {
			v.fail("parameter " + strconv.Itoa(i+1) + " of " + callee.Name + " as a " + v.name(dest) + ", which passes it another way")
		}
	}
}
