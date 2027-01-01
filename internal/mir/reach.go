package mir

import "github.com/comeback-lang/comeback/internal/types"

// A Root is a function of the package `runtime` that the emitter calls, by its symbol. Where With is not
// empty, it does so only in a program that reaches the function With of the package.
type Root struct {
	Name string
	With string
}

// Reached returns a program without the functions of one package that nothing can reach:
// `runtime`, or another that comes with cb and is read on demand, of which a program
// keeps what it uses. What the program itself declares is kept whole, used or not, since
// the passes that follow have something to say about it.
//
// roots are the functions of the package that the emitter calls where it writes a check,
// a panic or the entry of the program. A method is reached where a function calls it, and where a value of its
// type is stored in an interface value, which may call it: what a panic is given is stored in one too, and its
// report asks for a text. So it is where a function looks for a value of its type in an interface value, since
// what stands there for the type has its methods. A cleanup method is reached where the program has a value of its type: the calls of cleanup
// methods are written later, by the pass drop and by the emitter.
func Reached(p Program, pkg int32, roots []Root) Program {
	reached := make([]bool, len(p.Funcs))
	pending := []int32{}
	reach := func(at int32) {
		if at >= 0 && int(at) < len(reached) && !reached[at] {
			reached[at] = true
			pending = append(pending, at)
		}
	}
	named := map[string]int32{}
	for i, f := range p.Funcs {
		if f.Pkg == pkg {
			named[f.Name] = int32(i)
		} else if !f.Forwards {
			reach(int32(i))
		}
	}
	with := map[int32][]int32{} // the roots that come with a function
	for _, root := range roots {
		f, ok := named[root.Name]
		if !ok {
			continue // the package has it for other systems alone
		}
		if root.With == "" {
			reach(f)
		} else if first, ok := named[root.With]; ok {
			list := with[first]
			list = append(list, f)
			with[first] = list
		}
	}
	for _, f := range p.Start {
		reach(f)
	}
	asked := unnamed{stored: map[types.Type]bool{}, owned: map[types.Type]bool{}}
	for _, g := range p.Globals {
		for _, m := range asked.cleanups(p, g.Type, []int32{}) {
			reach(m)
		}
	}
	for next := 0; next < len(pending); next++ {
		for _, root := range with[pending[next]] {
			reach(root)
		}
		f := p.Funcs[pending[next]]
		for _, m := range asked.methods(p, f) {
			reach(m)
		}
		for _, b := range f.Blocks {
			for _, s := range b.Stmts {
				if s.NamesFunc() {
					reach(s.Func)
				}
			}
			if b.Term.Kind == TermCall {
				reach(b.Term.Func)
			}
		}
	}
	if len(pending) == len(p.Funcs) {
		return p
	}

	// The functions that stay keep their order, and whatever names one by its index is
	// given the new one.
	at := make([]int32, len(p.Funcs))
	funcs := []Func{}
	for i, f := range p.Funcs {
		at[i] = -1
		if reached[i] {
			at[i] = int32(len(funcs))
			funcs = append(funcs, f)
		}
	}
	for i := range funcs {
		blocks := []Block{}
		for _, b := range funcs[i].Blocks {
			stmts := []Stmt{}
			for _, s := range b.Stmts {
				if s.NamesFunc() {
					s.Func = at[s.Func]
				}
				stmts = append(stmts, s)
			}
			b.Stmts = stmts
			if b.Term.Kind == TermCall {
				b.Term.Func = at[b.Term.Func]
			}
			blocks = append(blocks, b)
		}
		funcs[i].Blocks = blocks
	}
	p.Funcs = funcs
	start := []int32{}
	for _, s := range p.Start {
		start = append(start, at[s])
	}
	p.Start = start
	if p.Main >= 0 {
		p.Main = at[p.Main]
	}
	p.Types = p.Types.Renumbered(at)
	return p
}

// unnamed has the types that were looked at for the methods that a program calls and no function names.
type unnamed struct {
	stored map[types.Type]bool
	owned  map[types.Type]bool
}

// methods returns those that one function adds: the methods of a type whose value it stores in an interface value or
// looks for in one, and the cleanup methods of what its locals hold.
func (l unnamed) methods(p Program, f Func) []int32 {
	found := []int32{}
	if f.Unread {
		return found // it has a signature and no body: nothing of what it names there is ever made
	}
	for _, local := range f.Locals {
		found = l.cleanups(p, local.Type, found)
	}
	for _, b := range f.Blocks {
		for _, s := range b.Stmts {
			if s.Kind == StmtAssign && s.Rv == RvInterface {
				found = l.inValue(p, s.A.Type, found)
			}
		}
		switch b.Term.Kind {
		case TermPanic:
			found = l.inValue(p, b.Term.A.Type, found)
		case TermIs:
			found = l.inValue(p, b.Term.Type, found)
		}
	}
	return found
}

// cleanups adds to a list the cleanup methods that run when a value of a type dies.
func (l unnamed) cleanups(p Program, t types.Type, found []int32) []int32 {
	T := p.Types
	for _, of := range T.Cleaned(t, true, l.owned, []types.Type{}) {
		if sel := T.Lookup(of, types.Cleanup); sel.Kind == types.MethodSel {
			found = append(found, sel.Method.Func)
		}
	}
	return found
}

// inValue adds to a list the methods of a type whose value an interface value holds, also those that it has through a
// pointer, a shared value or an embedded field.
func (l unnamed) inValue(p Program, t types.Type, found []int32) []int32 {
	T := p.Types
	if t == types.Invalid || l.stored[t] {
		return found
	}
	l.stored[t] = true
	found = l.cleanups(p, t, found)
	for _, m := range T.Methods(t) {
		found = append(found, m.Func)
	}
	switch T.Under(t) {
	case types.KindPointer, types.KindShared:
		found = l.inValue(p, T.Elem(t), found)
	case types.KindStruct:
		for i := 0; i < T.NumFields(t) && !T.IsCell(t); i++ {
			f := T.Field(t, i)
			if !f.Embedded {
				continue
			}
			found = append(found, T.Forwards(f.Type)...)
			found = l.inValue(p, f.Type, found)
		}
	}
	return found
}

// Unread returns what is wrong with a program from which Reached has taken what nothing reaches: each function that
// is still there without the body that the checker left out. The checker did not see what reaches it.
func Unread(p Program) []string {
	out := []string{}
	for _, f := range p.Funcs {
		if f.Unread {
			out = append(out, "the program reaches `"+f.Name+"`, whose body was left out as one that nothing reaches")
		}
	}
	return out
}

// NamesFunc reports whether a statement names a function: the one a function value is made
// of, the one a deferred call calls, or the one of C whose address is taken.
func (s Stmt) NamesFunc() bool {
	return s.Kind == StmtAssign && (s.Rv == RvClosure || s.Rv == RvDefer || s.Rv == RvCode)
}
