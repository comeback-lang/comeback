package spare

import (
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/types"
)

// This file is the other half: a copy that is let go while the value it was copied from lives on
// needs no owner of its own. The local keeps the bits of the value, as a local that borrows does,
// and nothing is counted. So a loop over the strings of a slice or of a map counts nothing for its
// variables, and neither does a part of a string that is only compared.
//
// It asks for a local x that is given its value by one statement, a copy of the place p, and is only
// read. On every way from there to where x ends, what p stands for must stay as it is: nothing on
// the way writes to p or to anything that p is reached through, moves it, frees it or lends it to
// be written. A function that borrows p for writing anywhere, or gives a function literal the right
// to write it, is left alone, since the borrow may be used on the way under another name. So is a
// place that is reached through a view, whose owner is not known here. A function with a raw pointer in
// its hands, or that calls one with such a pointer, does not come here: see wild.go.

// most is how many blocks lie at most between a copy and its end, and deep how many borrows a place
// is followed through.
const (
	most = 400
	deep = 8
)

// A lender goes through one function.
type lender struct {
	p mir.Program
	f mir.Func
	// from has, for a local that is given its value by one statement, the block and the number of
	// that statement, plus one, and none for every other local.
	from []spot
	// read says for each local that nothing does more than read it, and written that something may
	// write to it, or to a part of it, under another name.
	read    []bool
	written []bool
	// given is how often each local gets a value, where the result of a call counts for more.
	given []int
}

type spot struct{ block, stmt int32 }

// lend turns the copies of a function into borrows where they can be. gifts has the values that
// leave a local as it ends: such a local owns its value, which then needs no count where it goes,
// unless that is a local which can borrow it as well. It returns the function, and reports whether
// it changed anything.
func lend(p mir.Program, f mir.Func, gifts []gift) (mir.Func, bool) {
	T := p.Types
	list := []int32{}
	for i, l := range f.Locals {
		if (l.Kind == mir.LocalVar || l.Kind == mir.LocalTemp) && !l.Ref && !l.Dependent && !l.Slot && l.Holder == mir.NotHolder && T.IsCopy(l.Type) && T.NeedsDrop(l.Type) && !T.HoldsBorrow(l.Type) {
			list = append(list, int32(i))
		}
	}
	if len(list) == 0 {
		return f, false
	}
	b := looked(p, f)
	locals := []mir.Local{}
	locals = append(locals, f.Locals...)
	b.f.Locals = locals
	owns := make([]bool, len(f.Locals))
	changed := false
	for again := true; again; {
		again, changed = false, false
		for _, x := range list {
			b.f.Locals[x].Dependent = false
		}
		for _, x := range list {
			if !owns[x] && b.read[x] && b.from[x].stmt > 0 && b.stays(x) {
				b.f.Locals[x].Dependent = true
				changed = true
			}
		}
		for _, g := range gifts {
			if b.f.Locals[g.from].Dependent && (g.to < 0 || !b.f.Locals[g.to].Dependent) {
				owns[g.from], again = true, true
			}
		}
	}
	if !changed {
		return f, false
	}
	blocks := []mir.Block{}
	for _, block := range f.Blocks {
		stmts := []mir.Stmt{}
		for _, s := range block.Stmts {
			if s.Kind == mir.StmtDrop && !s.Base.Global && b.f.Locals[s.Base.Root].Dependent && !f.Locals[s.Base.Root].Dependent {
				continue
			}
			stmts = append(stmts, s)
		}
		block.Stmts = stmts
		blocks = append(blocks, block)
	}
	b.f.Blocks = blocks
	return b.f, true
}

// looked returns what goes through a function, once it knows what is done with every local.
func looked(p mir.Program, f mir.Func) lender {
	n := len(f.Locals)
	b := lender{p: p, f: f, from: make([]spot, n), read: make([]bool, n), written: make([]bool, n), given: make([]int, n)}
	b.look()
	return b
}

// look goes through the function once, and notes for every local where it gets its value and what
// is done with it.
func (b *lender) look() {
	for i := range b.read {
		b.read[i] = true
	}
	for _, list := range [][]int32{b.f.Results, b.f.Handed} {
		for _, at := range list {
			b.read[at] = false
		}
	}
	more := func(p mir.Place) { // something more than reading is done with a place
		if !p.Global {
			b.read[p.Root] = false
		}
	}
	writes := func(p mir.Place) { // a place can be written under another name
		if !p.Global {
			b.read[p.Root], b.written[p.Root] = false, true
		}
	}
	operand := func(o mir.Operand) {
		if o.Kind == mir.OperandMove {
			more(o.Place)
		}
	}
	for i, block := range b.f.Blocks {
		for j, s := range block.Stmts {
			operand(s.A)
			operand(s.B)
			for _, o := range s.Args {
				operand(o)
			}
			switch s.Kind {
			case mir.StmtBorrow, mir.StmtHeld:
				if s.Mut {
					writes(s.Base)
				}
			case mir.StmtSwap:
				more(s.Base)
				more(s.Dest)
				continue
			case mir.StmtDelete, mir.StmtClear:
				more(s.Base)
				continue
			case mir.StmtAssign:
				b.assigned(s, more, writes)
			default:
				continue
			}
			if at := whole(s.Dest); at >= 0 {
				b.given[at]++
				b.from[at] = spot{block: int32(i), stmt: int32(j) + 1}
			} else {
				more(s.Dest)
			}
		}
		t := block.Term
		for _, o := range []mir.Operand{t.A, t.X, t.Y} {
			operand(o)
		}
		if t.Kind == mir.TermFind && t.Mut && t.A.Reads() {
			writes(t.A.Place)
		}
		borrows := false
		for _, d := range t.Dests {
			more(d)
			borrows = borrows || !d.Global && borrower(b.p.Types, b.f.Locals[d.Root])
			if at := whole(d); at >= 0 {
				b.given[at] += 2 // the result of a call, which no copy is
			}
		}
		for _, arg := range t.Args {
			operand(arg.Value)
			if arg.Pass == mir.PassInout && arg.Value.Reads() {
				if more(arg.Value.Place); borrows {
					writes(arg.Value.Place)
				}
			}
		}
	}
	for i, n := range b.given {
		if n != 1 {
			b.from[i] = spot{}
		}
	}
	b.through(writes)
}

// through finds the places that are written to through a window: `copy(xs[:], ys)` cuts a window of
// xs that says nothing of it, and then writes to the elements of that.
func (b *lender) through(writes func(mir.Place)) {
	windows := []mir.Stmt{}
	for _, block := range b.f.Blocks {
		for _, s := range block.Stmts {
			if s.Kind != mir.StmtAssign || s.Dest.Global || !b.f.Locals[s.Dest.Root].Dependent || b.p.Types.Under(b.f.Locals[s.Dest.Root].Type) != types.KindSlice {
				continue
			}
			if s.Rv == mir.RvWindow || s.Rv == mir.RvUse && s.A.Reads() {
				windows = append(windows, s)
			}
		}
	}
	for again := true; again; {
		again = false
		for _, s := range windows {
			of := s.Base
			if s.Rv == mir.RvUse {
				of = s.A.Place
			}
			if !b.read[s.Dest.Root] && !of.Global && !b.written[of.Root] {
				writes(of)
				again = true
			}
		}
	}
}

// assigned notes what an assignment does with the places that it reads.
func (b *lender) assigned(s mir.Stmt, more func(mir.Place), writes func(mir.Place)) {
	if s.UsesBase() {
		switch s.Rv {
		case mir.RvWindow:
			if s.Mut {
				writes(s.Base)
			}
		case mir.RvTag, mir.RvMapLookup, mir.RvMapEnd, mir.RvMapNext, mir.RvMapKey:
		case mir.RvMapValue:
			if s.Mut || s.Flag {
				writes(s.Base)
			}
		case mir.RvReplace, mir.RvPop, mir.RvMapTake:
			more(s.Base)
		default: // an entry, an address
			writes(s.Base)
		}
	}
	if s.Rv == mir.RvClosure || s.Rv == mir.RvDefer {
		for _, arg := range s.Passed() {
			if arg.Value.Reads() && arg.Pass == mir.PassInout {
				writes(arg.Value.Place)
			} else if arg.Value.Reads() && arg.Pass != mir.PassCopy {
				more(arg.Value.Place)
			}
		}
	} else if s.Mut && s.A.Reads() {
		writes(s.A.Place)
	}
	if s.Rv == mir.RvBuild && s.Mut {
		for _, o := range s.Args {
			if o.Reads() {
				writes(o.Place)
			}
		}
	}
	if s.Rv == mir.RvCopy && s.A.Reads() {
		more(s.A.Place)
	}
}

// borrower reports whether a local may hold a borrow.
func borrower(T types.Table, l mir.Local) bool {
	return l.Ref || l.Dependent || l.Holder != mir.NotHolder || T.HoldsBorrow(l.Type)
}

// source returns the place whose value the statement that gives x its value copies.
func (b *lender) source(x int32) (mir.Place, bool) {
	at := b.from[x]
	s := b.f.Blocks[at.block].Stmts[at.stmt-1]
	if s.Kind != mir.StmtAssign || s.Drops {
		return mir.Place{}, false
	}
	switch s.Rv {
	case mir.RvUse:
		return s.A.Place, s.A.Kind == mir.OperandCopy && !s.Flag
	case mir.RvWindow:
		return s.Base, !s.Mut && b.p.Types.IsString(b.f.Locals[x].Type)
	case mir.RvMapKey, mir.RvMapValue, mir.RvMapLookup:
		return s.Base, !s.Flag && !s.Mut
	}
	return mir.Place{}, false
}

// owners adds to a list the locals that a place is reached through, beginning with its own: what it
// stands for stays as it is where none of them is written to, moved or freed. It reports whether
// all of them are known.
func (b *lender) owners(p mir.Place, list []int32, depth int) ([]int32, bool) {
	T := b.p.Types
	for _, step := range p.Proj {
		if step.Kind == mir.ProjLent {
			return list, false
		}
	}
	if p.Global {
		// A package variable stays as it is once the program has begun, and until then the functions
		// that give one its value write to them.
		return list, !b.starts()
	}
	l := b.f.Locals[p.Root]
	if depth == deep || T.HoldsBorrow(l.Type) || b.written[p.Root] {
		return list, false
	}
	list = append(list, p.Root)
	if !l.Ref && !l.Dependent || l.Kind == mir.LocalParam {
		return list, true
	}
	at := b.from[p.Root]
	if at.stmt == 0 {
		return list, false
	}
	s := b.f.Blocks[at.block].Stmts[at.stmt-1]
	switch {
	case s.Kind == mir.StmtBorrow:
		return b.owners(s.Base, list, depth+1)
	case s.Kind == mir.StmtAssign && s.Rv == mir.RvUse && s.A.Reads():
		return b.owners(s.A.Place, list, depth+1)
	case s.Kind == mir.StmtAssign && (s.Rv == mir.RvWindow || s.Rv == mir.RvMapKey || s.Rv == mir.RvMapValue || s.Rv == mir.RvMapLookup):
		return b.owners(s.Base, list, depth+1)
	}
	return list, false
}

// stays reports whether the place that x is a copy of stays as it is until x ends, on every way.
func (b *lender) stays(x int32) bool {
	p, ok := b.source(x)
	if !ok {
		return false
	}
	owners, ok := b.owners(p, []int32{}, 0)
	if !ok {
		return false
	}
	of := map[int32]bool{}
	captured := false
	for _, at := range owners {
		if at == x {
			return false
		}
		of[at] = true
		captured = captured || b.f.Captured(at)
	}
	at := b.from[x]
	seen := map[int32]bool{}
	next := []int32{at.block}
	first := int(at.stmt)
	for turn := 0; turn < len(next); turn++ {
		block := next[turn]
		ended := false
		stmts := b.f.Blocks[block].Stmts
		for _, s := range stmts[first:] {
			if lets(s, x) || s.Kind == mir.StmtEnd && names(s, x) {
				ended = true // with nothing in it, where only its storage ends
				break
			}
			if whole(s.Dest) == x && s.Kind == mir.StmtAssign || !b.leaves(s, of) {
				return false
			}
		}
		first = 0
		if ended {
			continue
		}
		t := b.f.Blocks[block].Term
		if t.Kind == mir.TermReturn || t.Kind == mir.TermResume || !b.passes(t, of, captured) {
			return false
		}
		for _, to := range nextOf(t) {
			if !seen[to] {
				seen[to] = true
				next = append(next, to)
			}
		}
		if len(seen) > most {
			return false
		}
	}
	return true
}

// starts reports whether the function is one that gives package variables their values.
func (b *lender) starts() bool {
	for _, at := range b.p.Start {
		if b.p.Funcs[at].Name == b.f.Name {
			return true
		}
	}
	return false
}

// leaves reports whether a statement leaves everything in a set of locals as it is.
func (b *lender) leaves(s mir.Stmt, of map[int32]bool) bool {
	in := func(p mir.Place) bool { return !p.Global && of[p.Root] }
	moves := func(o mir.Operand) bool { return o.Kind == mir.OperandMove && in(o.Place) }
	if moves(s.A) || moves(s.B) {
		return false
	}
	for _, o := range s.Args {
		if moves(o) {
			return false
		}
	}
	switch s.Kind {
	case mir.StmtPrint:
		return true
	case mir.StmtEnd:
		for _, local := range s.Locals {
			if l := b.f.Locals[local]; of[local] && !l.Ref && !l.Dependent {
				return false
			}
		}
		return true
	case mir.StmtBorrow, mir.StmtHeld:
		return !in(s.Dest) // one that writes is refused for the whole function
	case mir.StmtAssign:
		if in(s.Dest) || s.Rv == mir.RvCopy && s.A.Reads() && in(s.A.Place) {
			return false
		}
		switch s.Rv {
		case mir.RvReplace, mir.RvPop, mir.RvMapTake, mir.RvMapEntry, mir.RvAddr:
			return !in(s.Base)
		}
		return true
	case mir.StmtSwap:
		return !in(s.Base) && !in(s.Dest)
	case mir.StmtDrop:
		// One that borrows by now is let go no more.
		return !in(s.Base) || b.f.Locals[s.Base.Root].Dependent
	}
	return !in(s.Base)
}

// passes reports whether a terminator leaves everything in a set of locals as it is. captured is set
// where one of them belongs to the function around a literal: a function value that is called may
// then write to it, whoever holds that.
func (b *lender) passes(t mir.Term, of map[int32]bool, captured bool) bool {
	in := func(p mir.Place) bool { return !p.Global && of[p.Root] }
	for _, o := range []mir.Operand{t.A, t.X, t.Y} {
		if o.Kind == mir.OperandMove && in(o.Place) {
			return false
		}
	}
	for _, d := range t.Dests {
		if in(d) {
			return false
		}
	}
	calls := t.Kind == mir.TermCall || t.Kind == mir.TermCallMethod || t.Kind == mir.TermCallValue
	if captured && (t.Kind == mir.TermCallMethod || t.Kind == mir.TermCallValue) {
		return false
	}
	for _, arg := range t.Args {
		if arg.Value.Reads() && in(arg.Value.Place) && (arg.Pass == mir.PassInout || arg.Value.Kind == mir.OperandMove) {
			return false
		}
		if calls && captured && b.p.Types.ReachesCell(arg.Value.Type) {
			return false
		}
	}
	return true
}
