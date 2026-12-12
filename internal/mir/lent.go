package mir

import "strconv"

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
//     function is lent for writing.
//  2. Nothing is stored as a whole through a local that stands for a dependent local
//     of an interface type.
//
// A store through a local that stands for another counts for that one, and a store
// that a function literal makes through a variable it captured counts for the
// variable, in the function that made the literal.

// wholeRef returns the local that a place is the whole of, when that local stands for
// a place, and -1 otherwise.
func wholeRef(f Func, p Place) int32 {
	if p.Global || len(p.Proj) > 0 || int(p.Root) < 0 || int(p.Root) >= len(f.Locals) || !f.Locals[p.Root].Ref {
		return -1
	}
	return p.Root
}

// replaces finds, for every function of a program and each of its locals that stands
// for a place, whether the function stores a whole value through it: by an assignment,
// an exchange, a `replace`, a free or the result of a call, by itself, through a local
// that stands for the first, or in a function literal that captured it.
func replaces(p Program) [][]bool {
	out := make([][]bool, len(p.Funcs))
	for i, f := range p.Funcs {
		out[i] = make([]bool, len(f.Locals))
		mark := func(place Place) {
			if r := wholeRef(f, place); r >= 0 {
				out[i][r] = true
			}
		}
		for _, block := range f.Blocks {
			for _, s := range block.Stmts {
				switch s.Kind {
				case StmtSwap:
					mark(s.Dest)
					mark(s.Base)
				case StmtDrop:
					mark(s.Base)
				case StmtAssign:
					if !s.Binds() {
						mark(s.Dest)
					}
					if s.Rv == RvReplace {
						mark(s.Base)
					}
				}
			}
			if t := block.Term; t.Kind != TermFind {
				for _, d := range t.Dests {
					mark(d)
				}
			}
		}
	}
	for changed := true; changed; {
		changed = false
		for i, f := range p.Funcs {
			set := func(place Place) {
				if r := wholeRef(f, place); r >= 0 && !out[i][r] {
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
					if k >= int(g.Captures) || k >= len(g.Params) {
						break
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

// lends checks the two rules above on one function.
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
		if k >= int(f.Captures) && l.Ref && !l.ReadOnly && T.IsDynamic(l.Type) && stored[at] {
			v.fail("a whole value is stored through _" + strconv.Itoa(int(at)) + ", an interface value that lends what the caller's value holds")
		}
	}
	// bits returns the dependent local of an interface type that a place is the whole
	// of, or -1.
	bits := func(place Place) int32 {
		if place.Global || len(place.Proj) > 0 {
			return -1
		}
		if l := f.Locals[place.Root]; !l.Dependent || l.Ref || !T.IsDynamic(l.Type) {
			return -1
		}
		return place.Root
	}
	captured := func(callee int32, args []Arg) {
		if int(callee) < 0 || int(callee) >= len(v.p.Funcs) || int(callee) >= len(v.replaced) {
			return
		}
		g := v.p.Funcs[callee]
		for k, arg := range args {
			if k >= int(g.Captures) || k >= len(g.Params) {
				break
			}
			if arg.Pass != PassInout || arg.Value.Kind != OperandCopy {
				continue
			}
			if b := bits(arg.Value.Place); b >= 0 && v.replaced[callee][g.Params[k]] {
				v.fail("a whole value is stored by " + g.Name + " through _" + strconv.Itoa(int(b)) + ", an interface value that lends what another value holds")
			}
		}
	}
	for i, block := range f.Blocks {
		for j, s := range block.Stmts {
			v.where = "b" + strconv.Itoa(i) + " statement " + strconv.Itoa(j)
			switch {
			case s.Kind == StmtBorrow:
				b, d := bits(s.Base), wholeRef(f, s.Dest)
				if b >= 0 && d >= 0 && stored[d] {
					v.fail("a whole value is stored through _" + strconv.Itoa(int(d)) + ", which stands for _" + strconv.Itoa(int(b)) + ", an interface value that lends what another value holds")
				}
			case s.Kind == StmtAssign && (s.Rv == RvClosure || s.Rv == RvDefer):
				captured(s.Func, s.Passed())
			}
		}
		v.where = "b" + strconv.Itoa(i) + " terminator"
		if t := block.Term; t.Kind == TermCall {
			captured(t.Func, t.Args)
		}
	}
}
