package own

import (
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/types"
	"strconv"
)

// naming says which package variables every function of a program uses by name,
// itself or through a function it calls. A function that is lent a package variable
// for writing, while the program is initialized, must not be one that also names it.
type naming struct {
	// uses is by function and package variable.
	uses [][]bool
	// where is by function and package variable: the place in the source where the
	// variable is named, in the function or in one it calls.
	where [][]source.Span
	// any is by package variable: some function that can be called names it. A call
	// through an interface value is taken to run any of them when the methods it can
	// run are not known.
	any      []bool
	anyWhere []source.Span
	// behind is by the interface type and the method of a call through an interface
	// value: the functions the call can run, or nothing when they are not known.
	behind map[string]implementers
	// value is by package variable: a function that some function value is made of
	// names it, itself or through a function it calls. A call through a function
	// value may run any of those.
	value      []bool
	valueWhere []source.Span
	// loose is by function and package variable: the function comes to the variable
	// through a call that may run more than one function, an interface method or a
	// function value, and not through calls that name what they call.
	loose [][]bool
	// ran is by function and package variable, where loose is set: one more than the
	// function that such a call may run and that comes to the variable, or 0 when it
	// is not known. ranValue says that the call goes through a function value.
	ran      [][]int32
	ranValue [][]bool
	// ranC says that the call is one of a function of C, which may call any function of the
	// program that it can know.
	ranC [][]bool
}

// named finds what every function of a program names.
func named(p mir.Program) naming {
	n := naming{uses: [][]bool{}, where: [][]source.Span{}, any: make([]bool, len(p.Globals)), anyWhere: make([]source.Span, len(p.Globals))}
	n.value, n.valueWhere = make([]bool, len(p.Globals)), make([]source.Span, len(p.Globals))
	n.behind = map[string]implementers{}
	starts := make([]bool, len(p.Funcs))
	for _, s := range p.Start {
		starts[s] = true
	}
	// The functions that function values are made of.
	values := []int32{}
	for _, f := range p.Funcs {
		for _, b := range f.Blocks {
			for _, s := range b.Stmts {
				if s.Kind == mir.StmtAssign && s.Rv == mir.RvClosure && int(s.Func) >= 0 && int(s.Func) < len(p.Funcs) {
					values = append(values, s.Func)
				}
			}
		}
	}
	for i, f := range p.Funcs {
		uses := make([]bool, len(p.Globals))
		where := make([]source.Span, len(p.Globals))
		note := func(place mir.Place, span source.Span) {
			if place.Global && !uses[place.Root] {
				uses[place.Root] = true
				where[place.Root] = span
			}
		}
		operand := func(o mir.Operand, span source.Span) {
			if o.Reads() {
				note(o.Place, pick(o, span))
			}
		}
		for _, b := range f.Blocks {
			for _, s := range b.Stmts {
				if s.Kind == mir.StmtEnd {
					continue
				}
				operand(s.A, s.Span)
				operand(s.B, s.Span)
				for _, arg := range s.Args {
					operand(arg, s.Span)
				}
				if s.Kind != mir.StmtPrint {
					note(s.Dest, s.Span)
				}
				if s.UsesBase() || s.Kind == mir.StmtBorrow || s.Kind == mir.StmtDelete || s.Kind == mir.StmtClear || s.Kind == mir.StmtSwap || s.Kind == mir.StmtDrop {
					note(s.Base, s.Span)
				}
			}
			t := b.Term
			operand(t.A, t.Span)
			operand(t.X, t.Span)
			operand(t.Y, t.Span)
			for _, arg := range t.Args {
				operand(arg.Value, t.Span)
			}
			for _, d := range t.Dests {
				note(d, t.Span)
			}
		}
		n.uses = append(n.uses, uses)
		n.where = append(n.where, where)
		n.loose = append(n.loose, make([]bool, len(p.Globals)))
		n.ran = append(n.ran, make([]int32, len(p.Globals)))
		n.ranValue = append(n.ranValue, make([]bool, len(p.Globals)))
		n.ranC = append(n.ranC, make([]bool, len(p.Globals)))
		if !starts[i] {
			for g := range uses {
				if uses[g] && !n.any[g] {
					n.any[g] = true
					n.anyWhere[g] = where[g]
				}
			}
		}
	}
	// What a function calls, it uses too.
	called := mir.CalledByC(p)
	for changed := true; changed; {
		changed = false
		for i, f := range p.Funcs {
			if mir.InC(p, f) {
				// Which functions of the program one of C calls nobody can say.
				for _, v := range called {
					for g := range n.uses[i] {
						if n.uses[v][g] && !n.uses[i][g] {
							n.uses[i][g] = true
							n.where[i][g] = n.where[v][g]
							n.loose[i][g], n.ran[i][g], n.ranC[i][g] = true, v+1, true
							changed = true
						}
					}
				}
			}
			for _, b := range f.Blocks {
				for _, s := range b.Stmts {
					// A call that is held back is made when the function returns.
					if s.Kind != mir.StmtAssign || s.Rv != mir.RvDefer || int(s.Func) < 0 || int(s.Func) >= len(p.Funcs) {
						continue
					}
					for g := range n.uses[i] {
						if n.uses[s.Func][g] && !n.uses[i][g] {
							n.uses[i][g] = true
							n.where[i][g] = n.where[s.Func][g]
							n.loose[i][g], n.ran[i][g], n.ranValue[i][g], n.ranC[i][g] = n.loose[s.Func][g], n.ran[s.Func][g], n.ranValue[s.Func][g], n.ranC[s.Func][g]
							changed = true
						}
					}
				}
				t := b.Term
				switch t.Kind {
				case mir.TermCall:
					if int(t.Func) < 0 || int(t.Func) >= len(p.Funcs) {
						continue
					}
					for g := range n.uses[i] {
						if n.uses[t.Func][g] && !n.uses[i][g] {
							n.uses[i][g] = true
							n.where[i][g] = n.where[t.Func][g]
							n.loose[i][g], n.ran[i][g], n.ranValue[i][g], n.ranC[i][g] = n.loose[t.Func][g], n.ran[t.Func][g], n.ranValue[t.Func][g], n.ranC[t.Func][g]
							changed = true
						}
					}
				case mir.TermCallMethod:
					// A call through an interface value runs the method of a type
					// that has the methods of the interface.
					run := n.through(p, t)
					for _, v := range run.funcs {
						for g := range n.uses[i] {
							if n.uses[v][g] && !n.uses[i][g] {
								n.uses[i][g] = true
								n.where[i][g] = n.where[v][g]
								n.loose[i][g], n.ran[i][g] = true, v+1
								changed = true
							}
						}
					}
					for g := range n.uses[i] {
						if !run.known && n.any[g] && !n.uses[i][g] {
							n.uses[i][g] = true
							n.where[i][g] = n.anyWhere[g]
							n.loose[i][g] = true
							changed = true
						}
					}
				case mir.TermCallValue:
					// A call through a function value runs a function that some
					// function value is made of.
					for _, v := range values {
						for g := range n.uses[i] {
							if n.uses[v][g] && !n.uses[i][g] {
								n.uses[i][g] = true
								n.where[i][g] = n.where[v][g]
								n.loose[i][g], n.ran[i][g], n.ranValue[i][g] = true, v+1, true
								changed = true
							}
						}
					}
				}
			}
		}
	}
	for _, v := range values {
		for g := range n.uses[v] {
			if n.uses[v][g] && !n.value[g] {
				n.value[g] = true
				n.valueWhere[g] = n.where[v][g]
			}
		}
	}
	return n
}

// lentNamed is a package variable that a call lends for writing to a function which
// names it.
type lentNamed struct {
	acc    access
	global int32
	callee int32       // the function, or -1 for a call through an interface value
	value  bool        // a call through a function value
	where  source.Span // where the variable is named
	// literal is set for a function literal that is deferred: it is lent the variable
	// until the function returns, and a function it calls names the variable.
	literal bool
	// loose is set when the function comes to the variable through a call that may
	// run more than one function.
	loose bool
	// method is the name of the method that a call through an interface value may
	// run and that comes to the variable, when the methods behind the call are known.
	method string
	// ran is set with loose: one more than the function that such a call may run and
	// that comes to the variable, or 0. ranValue says it is run through a function
	// value, and ranC by a function of C.
	ran      int32
	ranValue bool
	ranC     bool
}

// reaching returns the name of a method that a call through an interface value may
// run and that uses a package variable, or nothing when the methods behind the call
// are not known or none of them does.
func (n naming) reaching(p mir.Program, t mir.Term, g int32) string {
	run := n.through(p, t)
	if !run.known {
		return ""
	}
	for _, v := range run.funcs {
		if n.uses[v][g] {
			return p.Funcs[v].Name
		}
	}
	return ""
}

// lentAndNamed finds the calls of the function that lend a package variable for
// writing to a function which uses it by name. st is what every holder holds before
// the call, or nothing when the function keeps no borrow.
func (ls *loans) lentAndNamed(n naming, b int, st *held) []lentNamed {
	out := []lentNamed{}
	t := ls.f.Blocks[b].Term
	if t.Kind != mir.TermCall && t.Kind != mir.TermCallMethod && t.Kind != mir.TermCallValue {
		return out
	}
	callee := int32(-1)
	if t.Kind == mir.TermCall {
		callee = t.Func
	}
	value := t.Kind == mir.TermCallValue
	if value && t.A.Reads() && !t.A.Place.Global && len(t.A.Place.Proj) == 0 {
		// A variable that holds one function literal: the call runs that literal.
		if lit, _, _, ok := ls.literal(t.A.Place.Root); ok {
			callee = lit.Func
		}
	}
	for _, a := range ls.termAccesses(b) {
		if a.how != accLendMut || a.late {
			continue
		}
		globals := []int32{}
		if a.place.Global {
			globals = append(globals, a.place.Root)
		} else if h := ls.row(a.place); h >= 0 && st.words > 0 {
			// What is lent is reached through a borrow: of a package variable, when
			// one of the loans it carries is.
			for id, l := range ls.list {
				if l.place.Global && st.has(h, int32(id)) {
					globals = append(globals, l.place.Root)
				}
			}
		}
		for _, g := range globals {
			uses, where := false, source.Span{}
			switch {
			case value:
				uses, where = n.value[g], n.valueWhere[g]
			case t.Kind == mir.TermCallMethod:
				run := n.through(ls.p, t)
				if !run.known {
					uses, where = n.any[g], n.anyWhere[g]
				}
				for _, v := range run.funcs {
					if n.uses[v][g] && !uses {
						uses, where = true, n.where[v][g]
					}
				}
			}
			loose, ran, ranValue, ranC := false, int32(0), false, false
			if callee >= 0 {
				uses, where, loose = n.uses[callee][g], n.where[callee][g], n.loose[callee][g]
				ran, ranValue, ranC = n.ran[callee][g], n.ranValue[callee][g], n.ranC[callee][g]
			}
			if uses {
				found := lentNamed{acc: a, global: g, callee: callee, value: value, where: where, loose: loose, ran: ran, ranValue: ranValue, ranC: ranC}
				if callee < 0 && t.Kind == mir.TermCallMethod {
					found.method = n.reaching(ls.p, t, g)
				}
				out = append(out, found)
				break
			}
		}
	}
	return out
}

// globalsOf returns the package variables that a place stands for: the variable it
// names, or the ones that the borrow it starts at may hold. With written, only those
// that the holder may write count.
func (ls *loans) globalsOf(place mir.Place, st *held, written bool) []int32 {
	out := []int32{}
	if place.Global {
		out = append(out, place.Root)
		return out
	}
	h := ls.row(place)
	if h < 0 || st.words == 0 {
		return out
	}
	for id, l := range ls.list {
		if l.place.Global && st.has(h, int32(id)) && (!written || l.kind == loanExcl || l.mut) {
			out = append(out, l.place.Root)
		}
	}
	return out
}

// behind says what the function of a deferred call runs: the function it calls, or -1
// with value unset for a call through an interface value, or value for a call through
// a function value. A deferred function literal is its own function.
func (ls *loans) behind(deferred int32) (int32, bool) {
	callee, value, calls := deferred, false, 0
	for _, b := range ls.p.Funcs[deferred].Blocks {
		switch b.Term.Kind {
		case mir.TermCall:
			callee, value = b.Term.Func, false
			calls++
		case mir.TermCallMethod:
			callee, value = -1, false
			calls++
		case mir.TermCallValue:
			callee, value = -1, true
			calls++
		}
	}
	if calls != 1 {
		return deferred, false
	}
	return callee, value
}

// deferredAndNamed finds what a `defer` statement lends for writing that is a package
// variable which the deferred call uses by name. The call runs when the function
// returns, and holds what it was lent until then. st is what every holder holds before
// the statement.
func (ls *loans) deferredAndNamed(n naming, b int, j int, st *held) []lentNamed {
	out := []lentNamed{}
	s, ok := ls.stmtAt(b, j)
	if !ok || s.Kind != mir.StmtAssign || s.Rv != mir.RvDefer || int(s.Func) < 0 || int(s.Func) >= len(ls.p.Funcs) {
		return out
	}
	callee, value := ls.behind(s.Func)
	literal := false
	if callee >= 0 && int(callee) < len(ls.p.Funcs) {
		if f := ls.p.Funcs[callee]; f.Bound {
			// A method value: the call goes through a function value.
			callee, value = -1, true
		} else if isLiteral(f) {
			literal = true
		}
	}
	for _, arg := range s.Passed() {
		o := arg.Value
		if o.Kind != mir.OperandCopy {
			continue
		}
		acc := access{place: o.Place, how: accLendMut, span: pick(o, s.Span)}
		switch {
		case arg.Pass == mir.PassInout:
			for _, g := range ls.globalsOf(o.Place, st, false) {
				if n.uses[s.Func][g] {
					found := lentNamed{acc: acc, global: g, callee: callee, value: value, literal: literal, where: n.where[s.Func][g], loose: callee >= 0 && n.loose[s.Func][g]}
					if found.loose {
						found.ran, found.ranValue, found.ranC = n.ran[s.Func][g], n.ranValue[s.Func][g], n.ranC[s.Func][g]
					}
					if callee < 0 && !value {
						for _, b := range ls.p.Funcs[s.Func].Blocks {
							if b.Term.Kind == mir.TermCallMethod {
								found.method = n.reaching(ls.p, b.Term, g)
							}
						}
					}
					out = append(out, found)
					break
				}
			}
		case arg.Pass == mir.PassLend && ls.p.Types.Under(o.Type) == types.KindFunc:
			// A function value that is called when the function returns lends what
			// it was made to write.
			lit, held := mir.Stmt{}, false
			if len(o.Place.Proj) == 0 && !o.Place.Global {
				lit, _, _, held = ls.literal(o.Place.Root)
			}
			if held && int(lit.Func) >= 0 && int(lit.Func) < len(ls.p.Funcs) {
				for _, c := range lit.Passed() {
					if c.Value.Kind != mir.OperandCopy || c.Pass != mir.PassInout {
						continue
					}
					found := false
					for _, g := range ls.globalsOf(c.Value.Place, st, false) {
						if n.uses[lit.Func][g] {
							out = append(out, lentNamed{acc: acc, global: g, callee: lit.Func, value: true, where: n.where[lit.Func][g]})
							found = true
							break
						}
					}
					if found {
						break
					}
				}
				continue
			}
			for _, g := range ls.globalsOf(o.Place, st, true) {
				if n.value[g] {
					out = append(out, lentNamed{acc: acc, global: g, callee: -1, value: true, where: n.valueWhere[g]})
					break
				}
			}
		}
	}
	return out
}

// implementers is what a call of one method through an interface value can run.
type implementers struct {
	funcs []int32
	// known is false when the functions could not be listed: the call is then taken
	// to reach every function of the program.
	known bool
}

// through returns the functions a call through an interface value can run: the method
// of every type of the program that has the methods the interface type asks for,
// whether or not a value of that type is ever stored in such an interface value.
func (n naming) through(p mir.Program, t mir.Term) implementers {
	if len(t.Args) == 0 {
		return implementers{funcs: []int32{}}
	}
	iface := t.Args[0].Value.Type
	key := strconv.Itoa(int(iface)) + " " + strconv.Itoa(int(t.Slot))
	if found, ok := n.behind[key]; ok {
		return found
	}
	found := MethodsBehind(p, iface, t.Slot)
	n.behind[key] = found
	return found
}

// MethodsBehind lists the functions that a call of the method at a slot of an interface
// type can run. It is the list of the ownership checker; the third pass on MIR has one
// of its own, and a test compares the two with the method tables that are emitted.
func MethodsBehind(p mir.Program, iface types.Type, slot int32) implementers {
	T := p.Types
	out := implementers{funcs: []int32{}}
	if T.Under(iface) != types.KindInterface || slot < 0 || int(slot) >= T.NumIMethods(T.Underlying(iface)) {
		return out
	}
	name := T.IMethod(T.Underlying(iface), int(slot)).Name
	from := T.IMethod(T.Underlying(iface), int(slot)).Pkg
	for x := types.Type(0); int(x) < T.NumTypes(); x++ {
		if T.Under(x) == types.KindInterface || T.Kind(x) == types.KindParam || T.Implements(x, iface).Kind != types.NoFlaw {
			// A type parameter has the methods of its constraint and no function
			// behind them: no value of one exists in a program that is lowered,
			// where every function is written for its type arguments.
			continue
		}
		sel := T.MethodOf(x, name, from)
		if sel.Kind != types.MethodSel || sel.Method.Func < 0 || int(sel.Method.Func) >= len(p.Funcs) {
			return out // a type that has the method in a way this does not follow
		}
		seen := false
		for _, f := range out.funcs {
			seen = seen || f == sel.Method.Func
		}
		if !seen {
			out.funcs = append(out.funcs, sel.Method.Func)
		}
	}
	out.known = true
	return out
}

// Funcs returns the functions of the list, and whether the list is complete.
func (i implementers) Funcs() ([]int32, bool) {
	return i.funcs, i.known
}
