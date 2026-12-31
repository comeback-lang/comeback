package mir

import (
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/types"
)

// MarkCaptures sets Whole on what a function literal captured and gives another value, and on the
// parameter of a function that the compiler writes for a deferred call, where that function hands it
// on to such a literal (see Local). Without the mark a captured slice has its elements written, a
// captured map its entries, and a captured function value is called.
//
// It is run once, on a program whose functions are all there: that a literal gives a variable another
// value may show only in a literal inside of it. Both ownership passes believe the mark, so the verifier
// finds what is stored in a capture by itself (replaces), and refuses a program where a mark is missing.
func MarkCaptures(p Program) {
	m := newMarking(p)
	for i, f := range p.Funcs {
		for k := 0; k < int(f.Captures) && k < len(f.Params); k++ {
			if l := f.Locals[f.Params[k]]; marksWhole(p.Types, l) && m.gives(int32(i), k) {
				f.Locals[f.Params[k]].Whole = true
			}
		}
	}
	for i, k := range carries(p) {
		f := p.Funcs[i]
		for at, carried := range k {
			if l := f.Locals[f.Params[at]]; carried && marksWhole(p.Types, l) && m.gives(int32(i), at) {
				f.Locals[f.Params[at]].Whole = true
			}
		}
	}
}

// GivenAnew returns where a function gives the variable that its parameter i stands for another value,
// in the literal inside of it that does so where there is one, and whether the variable is lent to
// a call there. The span is empty where nothing gives it one.
func GivenAnew(p Program, fn int32, i int) (source.Span, bool) {
	if fn < 0 || int(fn) >= len(p.Funcs) || i < 0 || i >= len(p.Funcs[fn].Params) {
		return source.Span{}, false
	}
	m := newMarking(p)
	m.deeper = maxInside
	at := m.anew(p.Funcs[fn], p.Funcs[fn].Params[i])
	return at.span, at.lent
}

// marksWhole reports whether Whole says something about a local that stands for a place: the
// function may write the place, and it is a slice, a map, a function value or an interface value.
// Of a value of any other type a write to a part is a write to the value.
func marksWhole(T types.Table, l Local) bool {
	return l.Ref && !l.ReadOnly && (T.Under(l.Type) == types.KindSlice || T.Under(l.Type) == types.KindMap || T.LendsUnder(l.Type) || T.CalledUnder(l.Type))
}

// marking finds which functions give a variable that they were handed another value.
type marking struct {
	p Program
	// said has what was found of each parameter of each function: notAsked, keepsValue or givesValue.
	said [][]uint8
	// deeper is how many functions further in the statement is looked for that gives the variable the
	// other value, for a message.
	deeper int
}

func newMarking(p Program) marking {
	m := marking{p: p, said: make([][]uint8, len(p.Funcs))}
	for i, f := range p.Funcs {
		m.said[i] = make([]uint8, len(f.Params))
	}
	return m
}

// renewed says that a place is given another value, and where. lent is set where that is done by a call
// which the place is lent to.
type renewed struct {
	found bool
	span  source.Span
	lent  bool
}

// maxInside is how many literals, one inside the other, are looked through for the statement to show.
const maxInside = 16

const (
	notAsked = iota
	keepsValue
	givesValue
)

// gives reports whether a function may give the variable that its parameter i stands for another value.
// A declared function says so in its parameter, but for a map, which has no word for it. Of
// a function that the compiler wrote, and of what a literal captured, the body says it.
func (m marking) gives(fn int32, i int) bool {
	if fn < 0 || int(fn) >= len(m.p.Funcs) || i >= len(m.p.Funcs[fn].Params) {
		return true
	}
	f := m.p.Funcs[fn]
	param := f.Locals[f.Params[i]]
	if i >= int(f.Captures) && !f.Made {
		return param.Whole || m.p.Types.Under(param.Type) == types.KindMap
	}
	if m.said[fn][i] == notAsked {
		m.said[fn][i] = givesValue // what is asked of itself again is taken to
		if !m.anew(f, f.Params[i]).found {
			m.said[fn][i] = keepsValue
		}
	}
	return m.said[fn][i] == givesValue
}

// anew finds where a function stores a whole value in the place that a local stands for, by itself or
// through a function that it hands the place on to.
func (m marking) anew(f Func, local int32) renewed {
	T := m.p.Types
	stands := standsFor(m.p, f, local)
	is := func(p Place) bool {
		p = holder(m.p, f, p)
		return !p.Global && len(p.Proj) == 0 && stands[p.Root]
	}
	lent := func(arg Arg) bool {
		return arg.Pass == PassInout && arg.Value.Kind == OperandCopy && is(arg.Value.Place)
	}
	// within is the answer for a function that is handed the place as its parameter k: where that
	// one is a literal, or one that the compiler wrote, the statement in it.
	within := func(fn int32, k int, arg Arg, span source.Span) renewed {
		if fn >= 0 && int(fn) < len(m.p.Funcs) && k < len(m.p.Funcs[fn].Params) && (k < int(m.p.Funcs[fn].Captures) || m.p.Funcs[fn].Made) {
			if inner, g := m, m.p.Funcs[fn]; m.deeper > 0 {
				inner.deeper--
				if in := inner.anew(g, g.Params[k]); in.found {
					return in
				}
			}
		}
		if arg.Value.Span.End > arg.Value.Span.Start {
			span = arg.Value.Span
		}
		return renewed{found: true, span: span, lent: true}
	}
	for _, block := range f.Blocks {
		for _, s := range block.Stmts {
			switch s.Kind {
			case StmtSwap:
				if is(s.Dest) || is(s.Base) {
					return renewed{found: true, span: s.Span}
				}
			case StmtBorrow:
				// What the function lends its caller is the caller's to write.
				if t := PlaceType(m.p, f, s.Dest); is(s.Base) && T.Writes(t) && !T.HoldsBits(t) {
					return renewed{found: true, span: s.Span}
				}
			case StmtAssign:
				if is(s.Dest) && !s.Binds() || (s.Rv == RvReplace || s.Rv == RvPop) && is(s.Base) {
					return renewed{found: true, span: s.Span}
				}
				if s.Mut && (s.Rv == RvInterface || s.Rv == RvAs) && s.A.Kind == OperandCopy && is(s.A.Place) {
					// A method of a slice that gives it another length is listed as such.
					// Any method that writes a map may give it another value.
					if _, found := T.GrowsThrough(PlaceType(m.p, f, s.Dest)); found || T.Under(s.A.Type) == types.KindMap {
						return renewed{found: true, span: s.Span, lent: true}
					}
				}
				if s.Rv == RvClosure || s.Rv == RvDefer {
					for k, arg := range s.Passed() {
						if lent(arg) && m.gives(s.Func, k) {
							return within(s.Func, k, arg, s.Span)
						}
					}
				}
			}
		}
		t := block.Term
		for _, d := range t.Dests {
			if t.Kind != TermFind && is(d) {
				return renewed{found: true, span: t.Span}
			}
		}
		for k, arg := range t.Args {
			if !lent(arg) {
				continue
			}
			if t.Kind == TermCall && m.gives(t.Func, k) || t.Kind != TermCall && (takesWhole(m.p, t, k) || T.Under(arg.Value.Type) == types.KindMap) {
				return within(t.Func, k, arg, t.Span)
			}
		}
	}
	return renewed{}
}

// standsFor finds the locals that stand for the whole of the place that one of them stands for: that one,
// and each that a borrow of it was given to.
func standsFor(p Program, f Func, local int32) []bool {
	out := make([]bool, len(f.Locals))
	out[local] = true
	for changed := true; changed; {
		changed = false
		for _, block := range f.Blocks {
			for _, s := range block.Stmts {
				if s.Kind != StmtBorrow || s.Dest.Global || len(s.Dest.Proj) > 0 || !f.Locals[s.Dest.Root].Ref || out[s.Dest.Root] {
					continue
				}
				if from := holder(p, f, s.Base); !from.Global && len(from.Proj) == 0 && out[from.Root] {
					out[s.Dest.Root], changed = true, true
				}
			}
		}
	}
	return out
}
