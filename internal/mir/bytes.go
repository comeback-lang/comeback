package mir

import (
	"github.com/comeback-lang/comeback/internal/types"
)

// `string(b)` copies the bytes of b: a string owns what it holds, and never changes.
// Where the copy is only compared or looked up as a key, and the bytes cannot change
// before that has happened, nobody can tell the copy from the bytes themselves. No copy
// is made there: the emitter lets the string stand for the bytes where they are, with no
// count, as a constant has none, so that freeing it does nothing.
//
// The MIR says nothing of this. It means a copy, the verifiers and the ownership checker
// see a copy, and whoever changes a pass has a copy in mind. ReadInPlace finds the
// strings whose copy can be left out in the MIR that the emitter gets, where every value
// that is freed has a statement of its own.

// ReadInPlace returns, for each local of a function, whether it is a string made of
// bytes that is read where the bytes are. It returns an empty list when there is none.
//
// Such a local is a temporary that is given its value by a conversion and nothing else,
// and is read by comparisons and by lookups in maps only. Between the conversion and the
// last of these nothing but harmless statements may stand (see harmless): no call,
// nothing that is freed, nothing that writes an element. A string type with a cleanup
// method is left out: the method is shown the string when it is freed, long after the
// comparison.
func ReadInPlace(p Program, f Func) []bool {
	made := []int32{}
	for _, b := range f.Blocks {
		for _, s := range b.Stmts {
			if !s.ofBytes(p.Types) {
				continue
			}
			l := f.Locals[s.Dest.Root]
			if l.Kind == LocalTemp && !l.Ref && !l.Dependent && p.Types.Kind(p.Types.Stored(l.Type)) == types.KindString && !p.Types.HasCleanup(l.Type) {
				made = append(made, s.Dest.Root)
			}
		}
	}
	if len(made) == 0 {
		return []bool{}
	}
	// uses counts what is done with each local, and reads the uses among them that a
	// string read in place allows, its one definition included.
	uses, reads := make([]int, len(f.Locals)), make([]int, len(f.Locals))
	where := make([][]readAt, len(f.Locals)) // the statements that compare a local or look for it
	before := make([][]int32, len(f.Blocks))
	for i, b := range f.Blocks {
		for k, s := range b.Stmts {
			s.mentions(uses)
			if s.ofBytes(p.Types) {
				reads[s.Dest.Root]++
			}
			for _, local := range s.looksAt() {
				reads[local]++
				where[local] = append(where[local], readAt{block: int32(i), stmt: k})
			}
		}
		b.Term.mentions(uses)
		if local := b.Term.looksFor(); local >= 0 {
			reads[local]++
			where[local] = append(where[local], readAt{block: int32(i), stmt: len(b.Stmts)})
		}
		for _, to := range b.Term.successors() {
			before[to] = append(before[to], int32(i))
		}
		if b.Term.Unwind != 0 {
			before[b.Term.Unwind] = append(before[b.Term.Unwind], int32(i))
		}
	}
	out := make([]bool, len(f.Locals))
	seen := make([]int32, len(f.Blocks))
	for i, local := range made {
		out[local] = uses[local] == reads[local] && stays(p.Types, f, local, where[local], before, seen, int32(i+1))
	}
	return out
}

// A readAt is where in a function something is read: a statement of a block, or its
// terminator, which comes after the last of them.
type readAt struct {
	block int32
	stmt  int
}

// ofBytes reports whether a statement converts a slice of bytes and stores the result in
// a whole local that holds nothing.
func (s Stmt) ofBytes(T types.Table) bool {
	if s.Kind != StmtAssign || s.Rv != RvConvert || s.Drops || s.Dest.Global || len(s.Dest.Proj) != 0 || s.A.Kind != OperandCopy {
		return false
	}
	from := T.Stored(s.A.Type)
	return T.Kind(from) == types.KindSlice && T.Kind(T.Stored(T.Elem(from))) == types.KindUint8
}

// looksAt returns the locals that a statement compares, or looks for in a map as the
// key: it reads them, and keeps nothing of them.
func (s Stmt) looksAt() []int32 {
	out := []int32{}
	if s.Kind != StmtAssign {
		return out
	}
	switch {
	case s.Rv == RvBinary && s.Op >= OpEq && s.Op <= OpGe:
		for _, o := range []Operand{s.A, s.B} {
			if local := wholeLocal(o); local >= 0 {
				out = append(out, local)
			}
		}
	case s.Rv == RvMapLookup:
		if local := wholeLocal(s.A); local >= 0 {
			out = append(out, local)
		}
	}
	return out
}

// looksFor returns the local that a terminator looks for in a map as the key, or -1.
func (t Term) looksFor() int32 {
	if t.Kind == TermFind {
		return wholeLocal(t.X)
	}
	return -1
}

// Counted returns, by local, whether it holds a slice for a loop or for a call (see StmtBorrow), and is asked for the length
// of the slice alone, as `for i := range xs` does: nothing reads an element through it.
func Counted(f Func) []bool {
	uses, held := make([]int, len(f.Locals)), make([]bool, len(f.Locals))
	for _, block := range f.Blocks {
		for _, s := range block.Stmts {
			s.mentions(uses)
			switch {
			case s.Flag && !s.Dest.Global && len(s.Dest.Proj) == 0 && (s.Kind == StmtBorrow || s.Kind == StmtAssign && s.Rv == RvUse):
				held[s.Dest.Root] = true
				uses[s.Dest.Root]--
			case s.Kind == StmtAssign && s.Rv == RvLen && wholeLocal(s.A) >= 0:
				uses[s.A.Place.Root]--
			}
		}
		block.Term.mentions(uses)
	}
	for i := range held {
		held[i] = held[i] && uses[i] == 0
	}
	return held
}

// mentions counts every place of a statement at the local it starts at or takes an index
// from. What only frees a local or ends its storage is not counted.
func (s Stmt) mentions(uses []int) {
	switch s.Kind {
	case StmtEnd:
		return
	case StmtDrop:
		if !s.Base.Global && len(s.Base.Proj) == 0 {
			return
		}
	}
	places := []Place{}
	if s.Kind == StmtAssign || s.Kind == StmtBorrow || s.Kind == StmtSwap {
		places = append(places, s.Dest)
	}
	if s.usesBase() {
		places = append(places, s.Base)
	}
	for _, o := range []Operand{s.A, s.B} {
		if o.Reads() {
			places = append(places, o.Place)
		}
	}
	for _, o := range s.Args {
		if o.Reads() {
			places = append(places, o.Place)
		}
	}
	for _, place := range places {
		place.mentions(uses)
	}
}

// mentions counts every place of a terminator as a statement's is counted.
func (t Term) mentions(uses []int) {
	for _, o := range []Operand{t.A, t.X, t.Y} {
		if o.Reads() {
			o.Place.mentions(uses)
		}
	}
	for _, arg := range t.Args {
		if arg.Value.Reads() {
			arg.Value.Place.mentions(uses)
		}
	}
	for _, dest := range t.Dests {
		dest.mentions(uses)
	}
}

// mentions counts the local a place starts at, and each that an index of it is read from.
func (p Place) mentions(uses []int) {
	if !p.Global {
		uses[p.Root]++
	}
	for _, step := range p.Proj {
		if step.Kind == ProjIndex && step.Local >= 0 {
			uses[step.Local]++
		}
	}
}

// stays reports whether the bytes that a string was made of stay as they are, and where
// they are, until the string was read for the last time. It goes back from each block
// that reads the string to the conversion, on every way there is. reads is where it is
// read, and before has the blocks that lead to each block. A block that was gone through
// from its end back has the number turn in seen: one list serves every string, since a
// function may compare thousands of them.
func stays(T types.Table, f Func, local int32, reads []readAt, before [][]int32, seen []int32, turn int32) bool {
	next := []int32{}
	// back goes up a block from a statement, which it leaves out, and reports whether
	// everything it met is harmless.
	back := func(block int32, from int) bool {
		b := f.Blocks[block]
		for i := from - 1; i >= 0; i-- {
			s := b.Stmts[i]
			if s.ofBytes(T) && s.Dest.Root == local {
				return true
			}
			if !s.harmless(T, f) {
				return false
			}
		}
		if block == 0 {
			return false
		}
		next = append(next, before[block]...)
		return true
	}
	for _, read := range reads {
		if !back(read.block, read.stmt) {
			return false
		}
	}
	for k := 0; k < len(next); k++ {
		block := next[k]
		if seen[block] == turn {
			continue
		}
		seen[block] = turn
		if !f.Blocks[block].Term.harmless() || !back(block, len(f.Blocks[block].Stmts)) {
			return false
		}
	}
	return true
}

// harmless reports whether a statement leaves every byte of the program as it is, but for
// the temporary it computes: it frees nothing, calls nothing and writes nowhere else.
// Such a temporary holds no array of bytes, so nothing is a window of it.
func (s Stmt) harmless(T types.Table, f Func) bool {
	switch s.Kind {
	case StmtBorrow:
		return true
	case StmtEnd:
		for _, local := range s.Locals {
			if !small(T, f.Locals[local]) {
				return false
			}
		}
		return true
	case StmtAssign:
		if s.Drops || s.Dest.Global || len(s.Dest.Proj) != 0 {
			return false
		}
		// What is stored in a local that stands for a place is written there.
		if l := f.Locals[s.Dest.Root]; l.Kind != LocalTemp || l.Ref || !small(T, l) {
			return false
		}
		switch s.Rv {
		case RvUse, RvUnary, RvBinary, RvConvert, RvLen, RvCap, RvDecode, RvTag, RvMapLookup:
			return true
		case RvWindow:
			return !s.Flag
		}
	}
	return false
}

// harmless reports whether a terminator only says where control goes. The checks among
// them end in a panic where they fail, and a string that was compared is only freed then.
func (t Term) harmless() bool {
	switch t.Kind {
	case TermGoto, TermBranch, TermSwitch, TermIs, TermFind:
		return true
	case TermAssert:
		return t.Panic != PanicDeferred && t.Panic != PanicInjected
	}
	return false
}

// small reports whether the storage of a local is no storage that bytes may lie in: a
// number, a boolean, a string or a slice, whose elements lie elsewhere, an optional of
// one of them, or a borrow.
func small(T types.Table, l Local) bool {
	if l.Ref {
		return true
	}
	t := T.Stored(l.Type)
	if T.Kind(t) == types.KindOptional {
		t = T.Stored(T.Elem(t))
	}
	return T.Kind(t) == types.KindBool || T.Kind(t) == types.KindString || T.Kind(t) == types.KindSlice || T.IsNumeric(t)
}
