package mir

import (
	"strconv"

	"github.com/comeback-lang/comeback/internal/types"
)

// This file says what a call through any kind of callee yields that borrows: a function that
// the call names, a function value, whose type has the clause, or a method that an interface
// lists.

// A Yield says of one argument of a call that what the call yields borrows from it. A clause
// that names several parameters gives one for each.
type Yield struct {
	// Arg is an argument that the `from` clause names, by its place among Term.Args, and
	// Path leads from there to the part that the clause names.
	Arg  int
	Path []int32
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
}

// About reports whether result i of the callee borrows from the argument.
func (y Yield) About(i int) bool {
	return types.Source{Only: y.Only}.About(i)
}

// Named returns the place that the result of a call borrows from by a Yield of it: the
// argument, or the part of it that the clause names, or what the view there borrows, which
// stays when the view ends or is given another value.
func (y Yield) Named(t Term) Place {
	place := t.Args[y.Arg].Value.Place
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
			out = append(out, Yield{Arg: s.At, Path: s.Path, Param: param.Type, Viewed: T.HoldsBorrow(param.Type), Self: s.Self, Over: param.Carried, Whole: param.Ref && (param.ReadOnly || param.Whole), Only: s.Only, Name: f.Name})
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
			out = append(out, Yield{Arg: 0, Path: s.Path, Param: t.Args[0].Value.Type, Whole: true, Only: s.Only, Name: name})
			continue
		}
		if s.At < 0 || s.At+skipped >= len(t.Args) {
			return none
		}
		param := T.At(sig, s.At)
		out = append(out, Yield{
			Arg:    s.At + skipped,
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
}

// HeldAfter returns what a call yields that holds a borrow, in the order in which the
// statements after the call say what each of them borrows (StmtHeld): one statement for each
// argument that it borrows from, of which all but the first for one place have Flag.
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
