package mir

import (
	"strconv"
)

// A local that stands for a place holds the address of it, and one that borrows holds the bits of
// what it borrows. Neither owns anything, so the pass that follows what is freed looks at neither,
// and to the pass on borrows one that was never given a place borrows nothing, which breaks no
// rule of it. But a program that reads through such a local, or stores through it, follows whatever
// was in the register. This part of the verifier checks that every one of them has been given what
// it stands for before it is used, on every way there: by a borrow, by an assignment that binds it
// (Stmt.Binds), by the search for the entry of a map, or, where the local holds bits, by an
// assignment to the whole of it.
//
// An assignment to a local that stands for a place gives it nothing: it stores into the place, and is
// a use like any other.

// bound follows the locals that borrow through one function.
func (v *verifier) bound() {
	f := v.f
	bits, count := make([]int32, len(f.Locals)), int32(0)
	for i, l := range f.Locals {
		bits[i] = -1
		if (l.Ref || l.Dependent) && l.Kind != LocalParam {
			bits[i] = count
			count++
		}
	}
	if count == 0 {
		return
	}
	words := int(count+63) / 64
	w := boundWalk{f: f, bits: bits, now: make([]uint64, words), unbound: []unbound{}}
	in, entered := make([][]uint64, len(f.Blocks)), make([]bool, len(f.Blocks))
	in[0], entered[0] = make([]uint64, words), true
	work := []int32{0}
	reach := func(to int32) {
		if !entered[to] {
			in[to], entered[to] = make([]uint64, words), true
			copy(in[to], w.now)
			work = append(work, to)
			return
		}
		less := false
		for i, known := range w.now {
			if in[to][i]&^known != 0 {
				in[to][i], less = in[to][i]&known, true
			}
		}
		if less {
			work = append(work, to)
		}
	}
	for next := 0; next < len(work); next++ {
		w.block(work[next], in[work[next]], reach)
	}
	w.say = true
	for i := range f.Blocks {
		if entered[i] {
			w.block(int32(i), in[i], func(int32) {})
		}
	}
	for _, use := range w.unbound {
		v.where = use.where
		v.fail("_" + strconv.Itoa(int(use.local)) + " borrows, and is used where it was given nothing to borrow")
	}
}

// unbound is a use of a local that was given nothing to stand for.
type unbound struct {
	where string
	local int32
}

// boundWalk is one walk of bound over a block.
type boundWalk struct {
	f       Func
	bits    []int32 // by local: its bit, or -1 for one that is not followed
	now     []uint64
	say     bool // the last walk, which notes what is wrong
	where   string
	unbound []unbound
}

// block follows one block from what is known at its start, and tells reach of each block that
// comes next.
func (w *boundWalk) block(at int32, start []uint64, reach func(to int32)) {
	copy(w.now, start)
	b := w.f.Blocks[at]
	for i, s := range b.Stmts {
		if w.say {
			w.where = "b" + strconv.Itoa(int(at)) + " statement " + strconv.Itoa(i)
		}
		w.stmt(s)
	}
	if w.say {
		w.where = "b" + strconv.Itoa(int(at)) + " terminator"
	}
	t := b.Term
	for _, o := range []Operand{t.A, t.X, t.Y} {
		w.operand(o)
	}
	for _, arg := range t.Args {
		w.operand(arg.Value)
	}
	// What a call returns is there where it returns, and not where it panics; and an entry is
	// there where one was found.
	if t.Unwind != 0 {
		reach(t.Unwind)
	}
	if t.Kind == TermFind {
		reach(t.Else)
	}
	for _, d := range t.Dests {
		w.dest(d, t.Kind == TermFind)
	}
	for _, to := range t.successors() {
		if (t.Unwind == 0 || to != t.Unwind) && (t.Kind != TermFind || to != t.Else) {
			reach(to)
		}
	}
}

func (w *boundWalk) stmt(s Stmt) {
	if s.Kind == StmtEnd {
		for _, local := range s.Locals {
			w.set(local, false)
		}
		return
	}
	if s.usesBase() {
		w.place(s.Base)
	}
	w.operand(s.A)
	w.operand(s.B)
	for _, arg := range s.Args {
		w.operand(arg)
	}
	switch s.Kind {
	case StmtAssign, StmtBorrow:
		w.dest(s.Dest, s.Kind == StmtBorrow || s.Binds())
	case StmtSwap, StmtHeld:
		w.place(s.Dest)
	}
}

// dest follows what is stored in a place. binds says that a local which stands for a place is made
// to stand for one.
func (w *boundWalk) dest(p Place, binds bool) {
	if p.Global || len(p.Proj) > 0 || w.f.Locals[p.Root].Ref && !binds {
		w.place(p)
		return
	}
	w.set(p.Root, true)
}

func (w *boundWalk) operand(o Operand) {
	if o.Reads() {
		w.place(o.Place)
	}
}

// place follows a use of a place.
func (w *boundWalk) place(p Place) {
	if !p.Global {
		w.use(p.Root)
	}
	for _, step := range p.Proj {
		if step.Kind == ProjIndex && step.Local >= 0 {
			w.use(step.Local)
		}
	}
}

func (w *boundWalk) use(local int32) {
	if bit := w.bits[local]; w.say && bit >= 0 && w.now[bit/64]&(uint64(1)<<(bit%64)) == 0 {
		w.unbound = append(w.unbound, unbound{where: w.where, local: local})
	}
}

func (w *boundWalk) set(local int32, given bool) {
	bit := w.bits[local]
	if bit < 0 {
		return
	}
	if given {
		w.now[bit/64] |= uint64(1) << (bit % 64)
	} else {
		w.now[bit/64] &^= uint64(1) << (bit % 64)
	}
}
