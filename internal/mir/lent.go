package mir

import (
	"strconv"

	"github.com/comeback-lang/comeback/internal/types"
)

// What an interface value lends is never replaced.
//
// A function that is lent a value for writing under an interface type gets a method
// table and the address of the caller's value: its parameter is an interface value
// that owns nothing, made for the call. The same holds for a local that sees what a
// value holds as an interface type, under `&`. Such an interface value can be used in
// every way but one: nothing may be stored in it as a whole. The caller's variable may
// be of a type that the new value is not, so the store has nowhere to go; and it
// would free, as the old value of an owner, what the caller still owns.
//
// The checker reports a program that tries. This part of the verifier holds every
// program cb compiles to the rule again, from MIR alone:
//
//  1. Nothing is stored as a whole through a parameter of an interface type that the
//     function is lent for writing, unless the parameter is declared `inout var`: it
//     is then the caller's variable, of the interface type itself, and what is lent
//     to it counts as stored as a whole, as in rule 4.
//  2. Nothing is stored as a whole through a local that stands for a dependent local
//     of an interface type, and such a local is itself never exchanged, replaced, or
//     lent to a parameter that is declared `inout var`.
//
// A store through a local that stands for another counts for that one, and a store
// that a function literal makes through a variable it captured counts for the
// variable, in the function that made the literal.
//
// A window is never replaced.
//
// The same holds for a slice that is only lent in part. A parameter that is lent a
// slice for writing is a window of the caller's slice, and so is a local that holds a
// window: its elements are written, and nothing is stored in it as a whole, since the
// length and the storage belong to another variable. One parameter is different: one
// that is declared `inout var` stands for a variable of the caller which owns its
// slice, and the function may give it another slice or another length. So:
//
//  3. Nothing is stored as a whole through a slice parameter that is lent for writing
//     and is not declared `inout var`, nor through a local that stands for a local
//     which holds a window.
//  4. What is lent to a parameter declared `inout var` counts as stored as a whole: it
//     is not a window, and not a parameter of the first kind.
//
// An interface type may list a method as `inout var`, and a call of it may give what
// the interface value holds another length. So:
//
//  5. What is lent for writing as an interface type that lists such a method counts as
//     stored as a whole, by rules 3 and 4: it is no window.
//  6. An interface value that is asked, to be written, whether what it holds has the
//     methods of such an interface type counts as stored as a whole, by rules 1 and 2:
//     a value that is only lent under an interface type may be a window, since the
//     interface type it was lent as may list no such method, and the test finds the
//     type of the slice with all its methods. An interface value that owns what it
//     holds never holds a window, and may be asked.
//
// A borrow may reach what an interface value holds as the type it has, as in
// `p := &a.(Stack)`. So:
//
//  7. A slice that is reached that way counts, for a store as a whole, as the interface
//     value it was reached through, by rules 1 and 2: `a` may be lent a window, and
//     `p` is then that window. So does a function value that is reached that way: `a`
//     may be lent one that is only lent to be called (rule 8).
//
// A function value that is lent to be called is never replaced.
//
// A parameter of a function type that is lent for writing is lent the caller's
// function value to call it: a call may change what the value captured, and the value
// stays where it is. The caller may have lent a function value that borrows, which
// lives beside the places it refers to; were another value put there, or that one
// taken out, it would be kept past those places. A parameter that is declared `inout
// var` is the caller's variable, and what holds a function value that borrows is not
// lent to it. So:
//
//  8. Nothing is stored as a whole through a parameter of a function type that is lent
//     for writing and is not declared `inout var`.
//  9. A dependent local of a function type, which holds a function value that borrows,
//     is never exchanged, replaced, or lent to a parameter that is declared `inout
//     var`, by itself, through a local that stands for it, or in a function literal
//     that captured it.
//
// What a function literal captured is the variable itself, and the literal may give it
// another value. Whoever asks what a call of the literal does to the variable reads that
// from a mark. So:
//
//  10. What a literal captured, or what a function written for a deferred call hands on
//     as such a capture, is marked as the variable itself where a whole value is stored
//     through it, if it is a slice, a map, a function value or an interface value.

// paramWhole reports whether parameter i of a function is declared `inout var`. A
// function that is not known is taken to be.
func paramWhole(p Program, fn int32, i int) bool {
	if fn < 0 || int(fn) >= len(p.Funcs) {
		return true
	}
	f := p.Funcs[fn]
	if i < 0 || i >= len(f.Params) {
		return true
	}
	return f.Locals[f.Params[i]].Whole
}

// StoresWhole reports whether a function may give what its parameter i stands for another value,
// where that is a slice, a map, a function value or an interface value.
func StoresWhole(p Program, fn int32, i int) bool { return paramWhole(p, fn, i) }

// takesWhole reports whether argument i of a call goes to a parameter that is declared
// `inout var`, by what the call names: the function, the type of the function value,
// or the method the interface asks for.
func takesWhole(p Program, t Term, i int) bool {
	T := p.Types
	switch t.Kind {
	case TermCall:
		return paramWhole(p, t.Func, i)
	case TermCallValue:
		sig := T.Underlying(t.A.Type)
		if T.Kind(sig) != types.KindFunc || i >= T.Count(sig) {
			return true
		}
		return T.ParamWhole(sig, i)
	case TermCallMethod:
		if i == 0 {
			return false // the interface value: rules 1 and 2 are about it
		}
		if len(t.Args) == 0 {
			return true
		}
		iface := T.Underlying(t.Args[0].Value.Type)
		if T.Kind(iface) != types.KindInterface || t.Slot < 0 || int(t.Slot) >= T.NumIMethods(iface) {
			return true
		}
		sig := T.IMethod(iface, int(t.Slot)).Sig
		if i-1 >= T.Count(sig) {
			return true
		}
		return T.ParamWhole(sig, i-1)
	}
	return false
}

// wholeRef returns the local that a place is the whole of, when that local stands for
// a place, and -1 otherwise.
func wholeRef(f Func, p Place) int32 {
	if p.Global || len(p.Proj) > 0 || int(p.Root) < 0 || int(p.Root) >= len(f.Locals) || !f.Locals[p.Root].Ref {
		return -1
	}
	return p.Root
}

// holder returns, for a place that is the slice or the function value an interface
// value holds, seen as the type it has (`_6.(Stack)` and nothing after it), the place
// of the interface value; and the place itself otherwise (rule 7).
func holder(p Program, f Func, place Place) Place {
	if place.Global || len(place.Proj) != 1 || place.Proj[0].Kind != ProjConcrete {
		return place
	}
	if int(place.Root) < 0 || int(place.Root) >= len(f.Locals) {
		return place
	}
	if t := PlaceType(p, f, place); p.Types.Under(t) != types.KindSlice && !p.Types.CalledUnder(t) {
		return place
	}
	return LocalPlace(place.Root)
}

// carries finds the parameters that stand for a variable which a function literal
// captured, in the functions the compiler writes for deferred calls: such a function
// takes the pieces of the call it holds back, and hands them on when it runs. A piece
// that it hands on as what a literal captured is the captured variable itself, as it
// is for the literal, and not a value that the function was lent as a parameter. It
// hands such a piece to a literal that it calls, or to one that it makes and lends to the
// call. The result is by function and by position among the parameters.
func carries(p Program) [][]bool {
	out := make([][]bool, len(p.Funcs))
	held := make([]bool, len(p.Funcs))
	for i, f := range p.Funcs {
		out[i] = make([]bool, len(f.Params))
		for _, block := range f.Blocks {
			for _, s := range block.Stmts {
				if s.Kind == StmtAssign && s.Rv == RvDefer && s.Func >= 0 && int(s.Func) < len(p.Funcs) {
					held[s.Func] = true
				}
			}
		}
	}
	for i, f := range p.Funcs {
		if !held[i] {
			continue
		}
		captured := func(callee int32, args []Arg) {
			if callee < 0 || int(callee) >= len(p.Funcs) {
				return
			}
			g := p.Funcs[callee]
			for k, arg := range args {
				if k >= int(g.Captures) {
					break
				}
				if arg.Value.Kind != OperandCopy || arg.Value.Place.Global || len(arg.Value.Place.Proj) > 0 {
					continue
				}
				for at, local := range f.Params {
					if local == arg.Value.Place.Root {
						out[i][at] = true
					}
				}
			}
		}
		for _, block := range f.Blocks {
			for _, s := range block.Stmts {
				// The receiver of a method value is lent as a parameter is.
				if s.Kind == StmtAssign && s.Rv == RvClosure && s.Func >= 0 && int(s.Func) < len(p.Funcs) && !p.Funcs[s.Func].Bound {
					captured(s.Func, s.Passed())
				}
			}
			if t := block.Term; t.Kind == TermCall {
				captured(t.Func, t.Args)
			}
		}
	}
	return out
}

// grows reports whether a statement makes, to be written through, an interface value
// of a type that lists a method as `inout var`, from a place it lends (rule 5) or from
// an interface value it asked (rule 6).
func grows(p Program, f Func, s Stmt) bool {
	if s.Kind != StmtAssign || !s.Mut || s.A.Kind != OperandCopy {
		return false
	}
	if !(s.Rv == RvInterface && s.Flag) && !(s.Rv == RvAs && s.Flag) {
		return false
	}
	_, found := p.Types.GrowsThrough(PlaceType(p, f, s.Dest))
	return found
}

// replaces finds, for every function of a program and each of its locals that stands
// for a place, whether the function stores a whole value through it: by an assignment,
// an exchange, a `replace`, a free or the result of a call, or by lending it to a
// parameter that is declared `inout var`; by itself, through a local that stands for
// the first, or in a function literal that captured it. A map has no windows, so a function
// that is lent one for writing may give it another value without that word.
func replaces(p Program, carried [][]bool) [][]bool {
	out := make([][]bool, len(p.Funcs))
	isMap := func(o Operand) bool { return p.Types.Under(o.Type) == types.KindMap }
	// follows reports whether what a function does with its parameter k is asked of its body,
	// below: the parameter stands for what a literal captured, or the compiler wrote the function.
	follows := func(fn int32, k int) bool {
		return fn >= 0 && int(fn) < len(p.Funcs) && k < len(p.Funcs[fn].Params) && (k < int(p.Funcs[fn].Captures) || carried[fn][k] || p.Funcs[fn].Made)
	}
	for i, f := range p.Funcs {
		out[i] = make([]bool, len(f.Locals))
		mark := func(place Place) {
			if r := wholeRef(f, holder(p, f, place)); r >= 0 {
				out[i][r] = true
			}
		}
		for _, block := range f.Blocks {
			for _, s := range block.Stmts {
				switch s.Kind {
				case StmtSwap:
					mark(s.Dest)
					mark(s.Base)
				case StmtBorrow:
					// The caller may give the place that it is lent another value.
					if t := PlaceType(p, f, s.Dest); p.Types.Writes(t) && !p.Types.HoldsBits(t) {
						mark(s.Base)
					}
				case StmtDrop:
					mark(s.Base)
				case StmtAssign:
					if !s.Binds() {
						mark(s.Dest)
					}
					if s.Rv == RvReplace || s.Rv == RvPop {
						mark(s.Base)
					}
					if grows(p, f, s) || s.Rv == RvInterface && s.Mut && s.A.Kind == OperandCopy && isMap(s.A) {
						mark(s.A.Place)
					}
					if s.Rv == RvClosure || s.Rv == RvDefer {
						for k, arg := range s.Passed() {
							if arg.Pass == PassInout && arg.Value.Kind == OperandCopy && (paramWhole(p, s.Func, k) || isMap(arg.Value) && !follows(s.Func, k)) {
								mark(arg.Value.Place)
							}
						}
					}
				}
			}
			if t := block.Term; t.Kind != TermFind {
				for _, d := range t.Dests {
					mark(d)
				}
			}
			if t := block.Term; t.Kind == TermCall || t.Kind == TermCallValue || t.Kind == TermCallMethod {
				for k, arg := range t.Args {
					if arg.Pass == PassInout && arg.Value.Kind == OperandCopy && (takesWhole(p, t, k) || isMap(arg.Value) && !(t.Kind == TermCall && follows(t.Func, k))) {
						mark(arg.Value.Place)
					}
				}
			}
		}
	}
	for changed := true; changed; {
		changed = false
		for i, f := range p.Funcs {
			set := func(place Place) {
				if r := wholeRef(f, holder(p, f, place)); r >= 0 && !out[i][r] {
					out[i][r] = true
					changed = true
				}
			}
			// captured follows what a function is given to reach where it is.
			captured := func(callee int32, args []Arg) {
				if int(callee) < 0 || int(callee) >= len(p.Funcs) {
					return
				}
				g := p.Funcs[callee]
				for k, arg := range args {
					if k >= len(g.Params) {
						break
					}
					if !follows(callee, k) || k >= int(g.Captures) && !carried[callee][k] && !isMap(arg.Value) {
						continue
					}
					if at := int(g.Params[k]); at < 0 || at >= len(out[callee]) || !out[callee][at] {
						continue
					}
					if arg.Pass == PassInout && arg.Value.Kind == OperandCopy {
						set(arg.Value.Place)
					}
				}
			}
			for _, block := range f.Blocks {
				for _, s := range block.Stmts {
					switch {
					case s.Kind == StmtBorrow:
						if d := wholeRef(f, s.Dest); d >= 0 && out[i][d] {
							set(s.Base)
						}
					case s.Kind == StmtAssign && (s.Rv == RvClosure || s.Rv == RvDefer):
						captured(s.Func, s.Passed())
					}
				}
				if t := block.Term; t.Kind == TermCall {
					captured(t.Func, t.Args)
				}
			}
		}
	}
	return out
}

// direct returns the places that a statement exchanges or replaces as a whole.
func direct(s Stmt) []Place {
	switch {
	case s.Kind == StmtSwap:
		return []Place{s.Dest, s.Base}
	case s.Kind == StmtAssign && s.Rv == RvReplace:
		return []Place{s.Base}
	}
	return []Place{}
}

// lends checks the rules above on one function.
func (v *verifier) lends(index int) {
	f := v.f
	T := v.p.Types
	if index >= len(v.replaced) {
		return
	}
	stored := v.replaced[index]
	v.where = "the parameters"
	for k, at := range f.Params {
		l := f.Locals[at]
		if k < int(f.Captures) || v.carried[index][k] {
			// The variable that a literal captured: the other rules are held where the
			// literal is made or called, and where the `defer` statement is.
			if l.Whole && !marksWhole(T, l) {
				v.fail("_" + strconv.Itoa(int(at)) + ", which a literal captured, is marked as given another value, and is no slice, map, function value or interface value that the literal may write")
			}
			if !l.Whole && marksWhole(T, l) && stored[at] {
				v.fail("a whole value is stored through _" + strconv.Itoa(int(at)) + ", which a literal captured, and no mark says so")
			}
			continue
		}
		if l.Ref && !l.ReadOnly && !l.Whole && T.IsDynamic(l.Type) && stored[at] {
			v.fail("a whole value is stored through _" + strconv.Itoa(int(at)) + ", an interface value that lends what the caller's value holds")
		}
		if l.Ref && !l.ReadOnly && !l.Whole && T.CalledUnder(l.Type) && stored[at] {
			v.fail("a whole value is stored through _" + strconv.Itoa(int(at)) + ", a function value that is lent to be called")
		}
		if l.Whole && (!marksWhole(T, l) || T.Under(l.Type) == types.KindMap) {
			v.fail("_" + strconv.Itoa(int(at)) + " is marked as the caller's variable, and is no parameter of a slice, an interface or a function type that is lent for writing")
		}
		if l.Ref && !l.ReadOnly && !l.Whole && T.Under(l.Type) == types.KindSlice && stored[at] {
			v.fail("the slice that _" + strconv.Itoa(int(at)) + " is a window of is replaced, given another length, or lent as the variable that owns it")
		}
	}
	for at, l := range f.Locals {
		if l.Whole && l.Kind != LocalParam {
			v.fail("_" + strconv.Itoa(at) + " is marked as the caller's variable, and is no parameter")
		}
	}
	// bits returns the dependent local that a place is the whole of, when the local
	// is an interface value, holds a window or holds a function value that borrows,
	// or -1.
	bits := func(place Place) int32 {
		place = holder(v.p, f, place)
		if place.Global || len(place.Proj) > 0 {
			return -1
		}
		if l := f.Locals[place.Root]; !l.Dependent || l.Ref || !(T.IsDynamic(l.Type) || T.Under(l.Type) == types.KindSlice || T.CalledUnder(l.Type)) {
			return -1
		}
		return place.Root
	}
	// what names what such a local lends, for a message.
	what := func(b int32) string {
		if T.IsDynamic(f.Locals[b].Type) {
			return "an interface value that lends what another value holds"
		}
		if T.CalledUnder(f.Locals[b].Type) {
			return "a function value that borrows"
		}
		return "a window of a slice that another variable owns"
	}
	// whole checks what is lent to a parameter declared `inout var`: not a window.
	whole := func(arg Arg, to string) {
		if arg.Pass != PassInout || arg.Value.Kind != OperandCopy {
			return
		}
		if b := bits(arg.Value.Place); b >= 0 && T.Under(f.Locals[b].Type) == types.KindSlice {
			v.fail("_" + strconv.Itoa(int(b)) + ", a window, is lent to " + to + " as the variable that owns the slice")
		} else if b >= 0 && len(arg.Value.Place.Proj) > 0 {
			v.fail("what _" + strconv.Itoa(int(b)) + ", " + what(b) + ", holds is lent to " + to + " as the variable that owns the slice")
		} else if b >= 0 {
			// An interface value that was made to lend a value of another type: the
			// function would store its new value there, and free what it finds.
			v.fail("_" + strconv.Itoa(int(b)) + ", " + what(b) + ", is lent to " + to + " as the caller's variable")
		}
	}
	captured := func(callee int32, args []Arg) {
		if int(callee) < 0 || int(callee) >= len(v.p.Funcs) || int(callee) >= len(v.replaced) {
			return
		}
		g := v.p.Funcs[callee]
		for k, arg := range args {
			if k >= len(g.Params) {
				break
			}
			if k >= int(g.Captures) && !v.carried[callee][k] {
				continue
			}
			if arg.Pass != PassInout || arg.Value.Kind != OperandCopy {
				continue
			}
			if b := bits(arg.Value.Place); b >= 0 && v.replaced[callee][g.Params[k]] {
				v.fail("a whole value is stored by " + g.Name + " through _" + strconv.Itoa(int(b)) + ", " + what(b))
			}
		}
	}
	for i, block := range f.Blocks {
		for j, s := range block.Stmts {
			v.where = "b" + strconv.Itoa(i) + " statement " + strconv.Itoa(j)
			// An interface value that lends what another value holds, written where
			// it is exchanged or replaced: no local stands for it, and it is stored
			// in as a whole all the same.
			for _, place := range direct(s) {
				if b := bits(place); b >= 0 && (T.IsDynamic(f.Locals[b].Type) || T.CalledUnder(f.Locals[b].Type)) {
					v.fail("a whole value is stored in _" + strconv.Itoa(int(b)) + ", " + what(b))
				}
			}
			switch {
			case s.Kind == StmtBorrow:
				b, d := bits(s.Base), wholeRef(f, s.Dest)
				if b >= 0 && d >= 0 && stored[d] {
					v.fail("a whole value is stored through _" + strconv.Itoa(int(d)) + ", which stands for _" + strconv.Itoa(int(b)) + ", " + what(b))
				}
			case s.Kind == StmtAssign && (s.Rv == RvClosure || s.Rv == RvDefer):
				captured(s.Func, s.Passed())
				for k, arg := range s.Passed() {
					if paramWhole(v.p, s.Func, k) {
						whole(arg, "a function value or a deferred call")
					}
				}
			case grows(v.p, f, s) && s.Rv == RvInterface:
				whole(Arg{Value: s.A, Pass: PassInout}, "an interface value whose methods may grow it")
			case grows(v.p, f, s):
				if b := bits(s.A.Place); b >= 0 {
					v.fail("_" + strconv.Itoa(int(b)) + ", " + what(b) + ", is asked for a method that may grow what it holds")
				}
			}
		}
		v.where = "b" + strconv.Itoa(i) + " terminator"
		if t := block.Term; t.Kind == TermCall {
			captured(t.Func, t.Args)
		}
		if t := block.Term; t.Kind == TermCall || t.Kind == TermCallValue || t.Kind == TermCallMethod {
			for k, arg := range t.Args {
				if takesWhole(v.p, t, k) {
					whole(arg, "a call")
				}
			}
		}
	}
}
