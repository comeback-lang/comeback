package mir

import (
	"strconv"

	"github.com/comeback-lang/comeback/internal/types"
)

// This file says what a call through any kind of callee yields that borrows: a function that
// the call names, a function value, whose type has the clause, or a method that an interface
// lists.

// A Yield says which argument of a call the result borrows from.
type Yield struct {
	// Arg is the argument that the `from` clause names, by its place among Term.Args.
	Arg int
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
	// Name is what a message calls the callee.
	Name string
}

// Yields returns what a call says of its result, and false for a call whose result borrows
// nothing.
func (p *Program) Yields(t Term) (Yield, bool) {
	T := p.Types
	sig, skipped, name := types.Invalid, 0, ""
	switch t.Kind {
	case TermCall:
		if t.Func < 0 || int(t.Func) >= len(p.Funcs) {
			return Yield{}, false
		}
		f := p.Funcs[t.Func]
		if f.From < 1 || int(f.From) > len(f.Params) || int(f.From) > len(t.Args) {
			return Yield{}, false
		}
		param := f.Locals[f.Params[f.From-1]]
		return Yield{Arg: int(f.From) - 1, Param: param.Type, Viewed: T.HoldsBorrow(param.Type), Self: f.FromSelf, Over: param.Carried, Whole: param.Ref && (param.ReadOnly || param.Whole), Name: f.Name}, true
	case TermCallValue:
		sig, name = T.Underlying(t.A.Type), "a "+T.String(t.A.Type)
	case TermCallMethod:
		// The value that the method is called on comes first. It is lent where it is, and
		// what the method lends of it is a part of what that place holds.
		if len(t.Args) == 0 || !T.IsDynamic(t.Args[0].Value.Type) || t.Slot < 0 || int(t.Slot) >= T.NumIMethods(t.Args[0].Value.Type) {
			return Yield{}, false
		}
		on := t.Args[0].Value.Type
		m := T.IMethod(on, int(t.Slot))
		sig, skipped, name = m.Sig, 1, "("+T.String(on)+")."+m.Name
		if from, ok := T.Borrows(sig); ok && from < 0 {
			return Yield{Arg: 0, Param: on, Whole: true, Name: name}, true
		}
	default:
		return Yield{}, false
	}
	from, ok := T.Borrows(sig)
	if !ok || from < 0 || from+skipped >= len(t.Args) {
		return Yield{}, false
	}
	param := T.At(sig, from)
	return Yield{
		Arg:    from + skipped,
		Param:  param,
		Viewed: T.HoldsBorrow(param),
		Self:   T.Lends(sig)&types.LendsSelf != 0,
		Over:   T.ParamMode(sig, from) == types.ModeSink && T.Under(param) == types.KindFunc,
		Whole:  T.ParamWhole(sig, from) || PassAt(T, sig, from) == PassRef,
		Name:   name,
	}, true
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

// clause checks that a function which is made a value says of its result what the type of the
// value does: whoever calls the value knows the type alone. skipped is how many parameters
// the function has before those of the type: what the value captured.
func (v *verifier) clause(callee Func, sig types.Type, skipped int, dest types.Type) {
	T := v.p.Types
	from, borrows := T.Borrows(sig)
	at := int(callee.From) - 1 - skipped
	if borrows != (callee.From != 0) || borrows && (from != at || callee.FromSelf != (T.Lends(sig)&types.LendsSelf != 0)) {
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
