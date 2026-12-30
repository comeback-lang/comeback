package mir

// Reached returns a program without the functions of one package that nothing can reach:
// the package `runtime`, which is compiled with every program, and of which a program
// keeps what it uses. What the program itself declares is kept whole, used or not, since
// the passes that follow have something to say about it.
//
// roots are the functions of the package that the emitter calls where it writes a check,
// a panic or the entry of the program, by their symbols. Once a function of the package is
// reached, so is every method of its types: which of them an interface value will call
// for is not told apart.
func Reached(p Program, pkg int32, roots []string) Program {
	reached := make([]bool, len(p.Funcs))
	pending := []int32{}
	reach := func(at int32) {
		if at >= 0 && int(at) < len(reached) && !reached[at] {
			reached[at] = true
			pending = append(pending, at)
		}
	}
	for i, f := range p.Funcs {
		if f.Pkg != pkg {
			reach(int32(i))
		}
		for _, root := range roots {
			if f.Name == root {
				reach(int32(i))
			}
		}
	}
	methods := false
	for next := 0; next < len(pending); next++ {
		f := p.Funcs[pending[next]]
		if f.Pkg == pkg && !methods {
			methods = true
			for _, m := range p.Types.MethodFuncs() {
				reach(m)
			}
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

// NamesFunc reports whether a statement names a function: the one a function value is made
// of, the one a deferred call calls, or the one of C whose address is taken.
func (s Stmt) NamesFunc() bool {
	return s.Kind == StmtAssign && (s.Rv == RvClosure || s.Rv == RvDefer || s.Rv == RvCode)
}
