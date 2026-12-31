package mir

import "github.com/comeback-lang/comeback/internal/source"

// neverEnds is what the name of the second form of a function ends with that NeverBack makes. No function of the program
// has such a name.
const neverEnds = "$never"

// NeverBack returns a program in which C gets a function of its own where it has nothing behind a call: for each function
// that is given for a pointer of which a header says so (see RvCode), and that may return, a second form which ends the
// program there with a report, as Func.NoReturn says. The first form stays for all other calls. A function that
// never returns costs nothing. The pass runs behind the verifiers.
func NeverBack(p Program) Program {
	is := false
	for _, f := range p.Funcs {
		is = is || p.givesNever(f)
	}
	if !is {
		return p
	}
	funcs := []Func{}
	funcs = append(funcs, p.Funcs...)
	made := map[int32]int32{}
	for i := 0; i < len(funcs); i++ {
		// A second form may give functions in its turn.
		if !p.givesNever(funcs[i]) {
			continue
		}
		blocks := []Block{}
		for _, b := range funcs[i].Blocks {
			stmts := []Stmt{}
			for _, s := range b.Stmts {
				if p.comesBack(s) {
					if made[s.Func] == 0 {
						made[s.Func] = int32(len(funcs))
						form := p.Funcs[s.Func]
						form.Name, form.Part, form.Symbol, form.NoReturn, form.Given = form.Name+neverEnds, form.Name, "", true, []source.Span{}
						funcs = append(funcs, form)
					}
					s.Func = made[s.Func]
					funcs[s.Func].Given = withPlace(funcs[s.Func].Given, s.Span)
				}
				stmts = append(stmts, s)
			}
			b.Stmts = stmts
			blocks = append(blocks, b)
		}
		funcs[i].Blocks = blocks
	}
	p.Funcs = funcs
	return p
}

// withPlace adds a place in the text to a list in the order of the text, once.
func withPlace(list []source.Span, at source.Span) []source.Span {
	out, is := []source.Span{}, false
	for _, other := range list {
		if !is && at.Start <= other.Start {
			out, is = append(out, at), true
		}
		if other != at {
			out = append(out, other)
		}
	}
	if !is {
		out = append(out, at)
	}
	return out
}

// TwoForms returns the functions that a pointer to a function of C may lead to in two forms, the first form and the second one
// of each, by their places in Funcs. For the program the two are one function, though C has them at two addresses, so
// whatever compares such pointers or hashes one goes by the first form (see the emitter). There is no pair where the
// first form is given nowhere as a pointer: nothing can be compared with it then.
func (p Program) TwoForms() [][2]int32 {
	out, first := [][2]int32{}, map[string]int32{}
	for _, at := range CalledByC(p) {
		first[p.Funcs[at].Name] = at
	}
	for i, f := range p.Funcs {
		if at, is := first[f.Part]; is && len(f.Given) > 0 {
			out = append(out, [2]int32{at, int32(i)})
		}
	}
	return out
}

// givesNever reports whether a function has such a statement.
func (p Program) givesNever(f Func) bool {
	for _, b := range f.Blocks {
		for _, s := range b.Stmts {
			if p.comesBack(s) {
				return true
			}
		}
	}
	return false
}

// comesBack reports whether a statement takes the address of a function of the program for such a pointer, and the
// function may return.
func (p Program) comesBack(s Stmt) bool {
	if s.Kind != StmtAssign || s.Rv != RvCode || !s.Flag || !p.Funcs[s.Func].Called || p.Funcs[s.Func].NoReturn {
		return false
	}
	ways := behind(p.Funcs[s.Func], 0)
	for i, b := range p.Funcs[s.Func].Blocks {
		if b.Term.Kind == TermReturn && (i == 0 || ways[i]) {
			return true
		}
	}
	return false
}
