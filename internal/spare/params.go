package spare

import "github.com/comeback-lang/comeback/internal/mir"

// This file lends what a function is only given to read. A copied value is given to a function as a
// copy, which the function owns and lets go: for a string that is a count up at every call and a
// count down at every return, and a small function that compares two strings spends most of its time
// on them. A parameter which the function only reads becomes one that borrows instead, as a
// parameter of a moved type does by itself, and what is given for it stays with whoever calls.
//
// That changes how the function is called, so every call has to be known. A function that is named
// in any other way is left as it is: one that is kept in a function value, deferred, started by a
// `go`, given to C or called by it, one that the emitter calls by itself, and a method that an
// interface may list. So is a parameter that the function gives away as it ends, to what it returns
// or to another function that keeps it: the value then goes there without any count, and one more
// owner is what the caller has to make in any case.
//
// While the call runs, the place that it was given must stay as it is. A call that may write to the
// place, or whose place is not known well enough to tell, is given a copy, which lives until the function
// has come back. A function that is left alone because of raw pointers (see wild.go) is lent nothing, and
// each of its calls is given such a copy: what a pointer leads to may be handed over for writing by the
// same call, and no name says that it is the place.
//
// What a call returns may borrow from an argument. That is said by the first statements behind the
// call, and the verifiers want them there, so the copy ends behind them. No result borrows from the
// copy itself: a parameter that a `from` clause names is lent where it is.

// A keeper is a parameter that a function gives to another function as it ends: it owns its value
// where that one does.
type keeper struct{ f, param, to, at int32 }

// params returns the program with the parameters lent that may be, and says for each function
// whether it was changed. left has the functions that keep their form.
func params(p mir.Program, left []bool) (mir.Program, []bool) {
	changed := make([]bool, len(p.Funcs))
	lent := make([][]bool, len(p.Funcs)) // for each function that is changed, which parameters are
	known := called(p)
	keepers := []keeper{}
	any := false
	for i, f := range p.Funcs {
		if left[i] || !known[i] {
			continue
		}
		reads := readers(p, f)
		if !some(reads) {
			continue
		}
		s := prepared(p, f)
		for _, g := range s.gives() {
			for k, local := range f.Params {
				if local != g.from || !reads[k] {
					continue
				}
				if g.f >= 0 {
					keepers = append(keepers, keeper{f: int32(i), param: int32(k), to: g.f, at: g.at})
				} else {
					reads[k] = false
				}
			}
		}
		lent[i], any = reads, true
	}
	if !any {
		return p, changed
	}
	for again := true; again; {
		again = false
		for _, k := range keepers {
			if lent[k.f][k.param] && !(int(k.at) < len(lent[k.to]) && lent[k.to][k.at]) {
				lent[k.f][k.param], again = false, true
			}
		}
	}
	funcs := []mir.Func{}
	for i, f := range p.Funcs {
		if some(lent[i]) {
			f, changed[i] = borrowing(f, lent[i]), true
		}
		funcs = append(funcs, f)
	}
	for i, f := range funcs {
		if g, is := lending(p, f, lent, left[i]); is {
			funcs[i], changed[i] = g, true
		}
	}
	p.Funcs = funcs
	return p, changed
}

// called returns the functions of which every call is known: nothing but a call names them.
func called(p mir.Program) []bool {
	out := make([]bool, len(p.Funcs))
	for i, f := range p.Funcs {
		// The emitter calls functions of the package `runtime` where it writes a check or a panic.
		by := f.Pkg >= 0 && int(f.Pkg) < len(p.Packages) && p.Packages[f.Pkg].Held && p.Packages[f.Pkg].Prefix == "runtime"
		out[i] = !by && f.Extern == "" && !f.Called && f.Captures == 0 && !f.Recovers && len(f.Params) > 0 && len(f.Blocks) > 0
	}
	for _, at := range p.Start {
		out[at] = false
	}
	if p.Main >= 0 {
		out[p.Main] = false
	}
	for _, at := range p.Types.ListedFuncs() {
		if at >= 0 && int(at) < len(out) {
			out[at] = false
		}
	}
	for _, f := range p.Funcs {
		for _, b := range f.Blocks {
			for _, s := range b.Stmts {
				if s.NamesFunc() {
					out[s.Func] = false
				}
			}
			if b.Term.Kind != mir.TermCall {
				continue
			}
			for _, arg := range b.Term.Args {
				if arg.Pass == mir.PassCopy && arg.Value.Kind == mir.OperandMove {
					out[b.Term.Func] = false // what is given over has no owner left who could lend it
				}
			}
		}
	}
	return out
}

// readers says for each parameter of a function whether it is one of a counted type which the
// function owns and only reads. One whose end can run a cleanup method stays with the function,
// since the order of the cleanups is for the program to see.
func readers(p mir.Program, f mir.Func) []bool {
	T := p.Types
	out := make([]bool, len(f.Params))
	for k, local := range f.Params {
		l := f.Locals[local]
		out[k] = !l.Ref && !l.Dependent && !l.Slot && l.Holder == mir.NotHolder && T.IsCopy(l.Type) && T.NeedsDrop(l.Type) && !T.HoldsBorrow(l.Type) && T.EndsQuietly(l.Type)
	}
	if !some(out) {
		return out
	}
	b := looked(p, f)
	for k, local := range f.Params {
		out[k] = out[k] && b.read[local] && b.given[local] == 0
	}
	for _, block := range f.Blocks {
		for _, s := range block.Stmts {
			if s.Kind != mir.StmtDrop || s.Base.Global {
				continue
			}
			for k, local := range f.Params {
				if s.Base.Root == local && !lets(s, local) {
					out[k] = false
				}
			}
		}
	}
	return out
}

// borrowing returns a function whose parameters in a list borrow what they are given.
func borrowing(f mir.Func, lent []bool) mir.Func {
	locals := []mir.Local{}
	locals = append(locals, f.Locals...)
	is := map[int32]bool{}
	for k, local := range f.Params {
		if lent[k] {
			locals[local].Dependent = true
			is[local] = true
		}
	}
	f.Locals = locals
	blocks := []mir.Block{}
	for _, b := range f.Blocks {
		stmts := []mir.Stmt{}
		for _, s := range b.Stmts {
			if s.Kind == mir.StmtDrop && is[whole(s.Base)] {
				continue
			}
			stmts = append(stmts, s)
		}
		b.Stmts = stmts
		blocks = append(blocks, b)
	}
	f.Blocks = blocks
	return f
}

// lending returns a function whose calls lend what is lent now, and reports whether it has such a
// call. One that is left alone lends copies of its own and nothing else.
func lending(p mir.Program, f mir.Func, lent [][]bool, left bool) (mir.Func, bool) {
	calls := false
	for _, b := range f.Blocks {
		calls = calls || b.Term.Kind == mir.TermCall && some(lent[b.Term.Func])
	}
	if !calls {
		return f, false
	}
	b := looked(p, f)
	into := entered(f)
	blocks := []mir.Block{}
	blocks = append(blocks, f.Blocks...)
	locals := []mir.Local{}
	locals = append(locals, f.Locals...)
	for i := range f.Blocks {
		t := blocks[i].Term
		if t.Kind != mir.TermCall || !some(lent[t.Func]) {
			continue
		}
		args := []mir.Arg{}
		held := []int32{} // the copies that live until the function has come back
		stmts := []mir.Stmt{}
		stmts = append(stmts, blocks[i].Stmts...)
		for k, arg := range t.Args {
			if lent[t.Func][k] {
				arg.Pass = mir.PassLend
				if arg.Value.Kind == mir.OperandCopy && (left || !b.keeps(t, arg.Value.Place)) {
					at := int32(len(locals))
					locals = append(locals, mir.Local{Kind: mir.LocalTemp, Type: arg.Value.Type, Span: t.Span})
					made := mir.Stmt{Kind: mir.StmtAssign, Rv: mir.RvUse, Dest: mir.LocalPlace(at), A: arg.Value, Span: t.Span}
					stmts = between(stmts, ahead(stmts, arg.Value.Place), []mir.Stmt{made})
					arg.Value = mir.Copy(mir.LocalPlace(at), arg.Value.Type)
					held = append(held, at)
				}
			}
			args = append(args, arg)
		}
		t.Args = args
		if len(held) > 0 {
			ends := []mir.Stmt{}
			for k := len(held) - 1; k >= 0; k-- {
				ends = append(ends, mir.Stmt{Kind: mir.StmtDrop, Base: mir.LocalPlace(held[k]), Span: t.Span})
			}
			// Where a panic comes through, no local ends before the deferred calls have run.
			after := mir.Term{Kind: mir.TermResume, Span: t.Span}
			if t.Unwind != 0 {
				after = mir.Term{Kind: mir.TermGoto, Then: t.Unwind, Span: t.Span}
			}
			blocks = append(blocks, mir.Block{Stmts: ends, Term: after})
			t.Unwind = int32(len(blocks) - 1)
			back := []mir.Stmt{}
			back = append(back, ends...)
			back = append(back, mir.Stmt{Kind: mir.StmtEnd, Locals: held, Span: t.Span})
			if at, first := bound(p, f, blocks, into, t); at >= 0 {
				blocks[at].Stmts = between(blocks[at].Stmts, first, back)
			} else {
				blocks = append(blocks, mir.Block{Stmts: back, Term: mir.Term{Kind: mir.TermGoto, Then: t.Then, Span: t.Span}})
				t.Then = int32(len(blocks) - 1)
			}
		}
		blocks[i] = mir.Block{Stmts: stmts, Term: t}
	}
	f.Blocks, f.Locals = blocks, locals
	return f, true
}

// entered returns for each block of a function how many ways lead into it.
func entered(f mir.Func) []int {
	into := make([]int, len(f.Blocks))
	into[0] = 1
	for _, b := range f.Blocks {
		for _, next := range mir.Successors(b.Term) {
			into[next]++
		}
	}
	return into
}

// ahead returns where in the statements in front of a call a copy of a place is made for it: in front
// of the borrows that the last of them make. They may say what the result will borrow, and the
// verifiers want them right before the call. No borrow changes a value, and one that the place itself
// is reached through stays in front of the copy. (A flag stands there only where the call takes a
// value over, and lowering has given what is read beside that a temporary of its own.)
func ahead(stmts []mir.Stmt, p mir.Place) int {
	for at := len(stmts); at > 0; at-- {
		if s := stmts[at-1]; s.Kind != mir.StmtBorrow || uses([]mir.Place{p}, s.Dest.Root) > 0 {
			return at
		}
	}
	return 0
}

// bound returns where the statements end that say what the result of a call borrows from: the
// block, and the statement behind them. The block is -1 where the result borrows nothing. Drop
// elaboration may have put flags in front of them, in a block of its own.
func bound(p mir.Program, f mir.Func, blocks []mir.Block, into []int, t mir.Term) (int, int) {
	at, behind := -1, 0
	for next, hops := int(t.Then), 0; hops < 4 && next < len(into) && into[next] == 1; hops++ {
		for i, s := range blocks[next].Stmts {
			switch {
			case s.Kind == mir.StmtHeld, s.Kind == mir.StmtAssign && s.Rv == mir.RvClosure && p.Funcs[s.Func].Carrier:
				at, behind = next, i+1
				continue
			case s.Kind == mir.StmtBorrow, s.Kind == mir.StmtAssign && s.Rv == mir.RvUse && s.A.Kind == mir.OperandConst:
				continue // a part of an argument that the result borrows, or a flag
			}
			return at, behind
		}
		if blocks[next].Term.Kind != mir.TermGoto {
			break
		}
		next = int(blocks[next].Term.Then)
	}
	return at, behind
}

// between returns a list of statements with others put in front of the one at a position.
func between(list []mir.Stmt, at int, others []mir.Stmt) []mir.Stmt {
	out := []mir.Stmt{}
	for i, s := range list {
		if i == at {
			out = append(out, others...)
		}
		out = append(out, s)
	}
	if at == len(list) {
		out = append(out, others...)
	}
	return out
}

// keeps reports whether what a place stands for stays as it is while a call runs that is given it.
func (b *lender) keeps(t mir.Term, p mir.Place) bool {
	owners, ok := b.owners(p, []int32{}, 0)
	if !ok {
		return false
	}
	of := map[int32]bool{}
	captured := false
	for _, at := range owners {
		of[at] = true
		captured = captured || b.f.Captured(at)
	}
	return b.passes(t, of, captured)
}
