package lower

import (
	"strconv"

	"github.com/comeback-lang/comeback/internal/check"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/types"
)

// Where a panic goes. A call, a check and a `panic` may not come back: the panic then
// leaves the function, and what the function still owns has to be freed on the way.
// Each such terminator gets a block to unwind to, which ends the locals that may hold
// a value at that point, the last made first, and then goes on unwinding in the caller.
//
// The blocks form chains: the block of a list of locals ends the first of them and goes
// on with the block of the rest, which other lists share. A function that makes a
// thousand values one after the other, each of which may panic on its way, has a
// thousand lists, of one to a thousand locals; written out one by one they took room
// and time that grew with the square of their number, in every pass after this one.
//
// The blocks are built once the function is whole, from the function itself and not
// from the scopes lowering had open: a local may hold a value from the first statement
// that writes it to the statement that ends it, on some path. That is more than the
// scopes say in two cases, a temporary that is ended by hand and a variable that is
// given its value on the way to its block, and it can never be less. Whether a local
// holds a value on every path, on none or on some is for drop elaboration to say: a
// local that was moved from is ended here like any other, and has nothing to free.
//
// The storage of a parameter or of a result does not end inside the function, so they
// are in no list: a function that goes on unwinding frees what it still owns of them,
// as one that returns frees its parameters.
//
// A function of the package `runtime` that raises a panic runs none of these blocks, and
// neither does any function on a target where nothing unwinds: there a panic ends the
// program.

// thrown returns the value that `panic` takes. The panic holds an `any`, and a value of a
// type that is no interface is made one where the panic is raised: until then it is
// itself, so that `panic("text")` needs nothing here but the text.
func (l *lowerer) thrown(node int32) mir.Operand {
	if at := l.info.Conv[node]; at != 0 {
		step := l.info.Convs[at]
		if step.Kind == check.ConvInterface && step.Next == 0 && l.under(l.typeOf(node)) != types.KindInterface {
			return l.give(l.plain(node, types.Invalid))
		}
	}
	return l.give(l.value(node, l.info.Any))
}

// panics reports whether a terminator may panic.
func panics(k mir.TermKind) bool {
	return k == mir.TermCall || k == mir.TermCallMethod || k == mir.TermCallValue || k == mir.TermCompare || k == mir.TermAssert || k == mir.TermPanic
}

// unwinds gives every terminator of the function that may panic its block to unwind
// to, when the function owns anything there.
func (l *lowerer) unwinds() {
	count := len(l.f.Blocks)
	// A panic that leaves the function runs its deferred calls first.
	deferred := mir.Stmt{}
	if len(l.order) > 0 {
		deferred = l.running(l.f.Span)
	}
	locals := len(l.f.Locals)
	// owns has the locals that may own something: not one that stands for a place or
	// holds the bits of what another owns, and not a number or a boolean.
	owns := []bool{}
	for _, local := range l.f.Locals {
		owns = append(owns, !local.Dependent && !local.Ref && l.marked(local.Type))
	}
	// in has, for each block, the locals that may hold a value where it starts, one bit
	// a local.
	words := (locals + 63) / 64
	in := [][]uint64{}
	reached := []bool{}
	for i := 0; i < count; i++ {
		in = append(in, make([]uint64, words))
		reached = append(reached, false)
	}
	for _, p := range l.f.Params {
		in[0][p/64] |= uint64(1) << uint(p%64)
	}
	reached[0] = true
	// at has what in has, where the terminator of the block runs.
	at := [][]uint64{}
	for i := 0; i < count; i++ {
		at = append(at, []uint64{})
	}
	for changed := true; changed; {
		changed = false
		for i := 0; i < count; i++ {
			if !reached[i] {
				continue
			}
			b := l.f.Blocks[i]
			out := []uint64{}
			out = append(out, in[i]...)
			for _, s := range b.Stmts {
				switch s.Kind {
				case mir.StmtAssign, mir.StmtBorrow:
					if !s.Dest.Global {
						out[s.Dest.Root/64] |= uint64(1) << uint(s.Dest.Root%64)
					}
				case mir.StmtEnd:
					for _, local := range s.Locals {
						out[local/64] &^= uint64(1) << uint(local%64)
					}
				}
			}
			at[i] = out
			flow := func(to int32, with []uint64) {
				if !reached[to] {
					reached[to] = true
					changed = true
				}
				for k, word := range with {
					if word&^in[to][k] != 0 {
						in[to][k] |= word
						changed = true
					}
				}
			}
			t := b.Term
			switch t.Kind {
			case mir.TermGoto, mir.TermAssert:
				flow(t.Then, out)
			case mir.TermBranch, mir.TermIs:
				flow(t.Then, out)
				flow(t.Else, out)
			case mir.TermSwitch:
				for _, target := range t.Targets {
					flow(target, out)
				}
			case mir.TermCall, mir.TermCallMethod, mir.TermCallValue, mir.TermCompare, mir.TermFind:
				// What the terminator yields is there only where it continues.
				with := []uint64{}
				with = append(with, out...)
				for _, d := range t.Dests {
					if !d.Global {
						with[d.Root/64] |= uint64(1) << uint(d.Root%64)
					}
				}
				flow(t.Then, with)
				if t.Kind == mir.TermFind {
					flow(t.Else, out)
				}
			}
		}
	}
	// rest has the block that ends a local and goes on with the block of the locals
	// below it: its key is the local and that block, 0 for none. first has the block a
	// panic comes to when the function has deferred calls, which run before anything
	// is ended: its key is the block of the whole list.
	rest := map[string]int32{}
	first := map[int32]int32{}
	last := int32(0) // the block that ends nothing, when there is one
	for i := 0; i < count; i++ {
		if !reached[i] || !panics(l.f.Blocks[i].Term.Kind) {
			continue
		}
		span := l.f.Blocks[i].Term.Span
		any := false
		to := int32(0)
		for k := 0; k < locals; k++ {
			if at[i][k/64]&(uint64(1)<<uint(k%64)) == 0 || !owns[k] {
				continue
			}
			any = true
			if kind := l.f.Locals[k].Kind; kind == mir.LocalParam || kind == mir.LocalResult {
				continue
			}
			key := strconv.Itoa(k) + " " + strconv.Itoa(int(to))
			next, ok := rest[key]
			if !ok {
				block := mir.Block{Stmts: []mir.Stmt{{Kind: mir.StmtEnd, Locals: []int32{int32(k)}, Span: span}}, Term: mir.Term{Kind: mir.TermResume, Span: span}}
				if to != 0 {
					block.Term = mir.Term{Kind: mir.TermGoto, Then: to, Span: span}
				}
				l.f.Blocks = append(l.f.Blocks, block)
				next = int32(len(l.f.Blocks) - 1)
				rest[key] = next
			}
			to = next
		}
		// The deferred calls have run where one of them panicked at a return.
		defers := len(l.order) > 0 && !(l.f.Blocks[i].Term.Kind == mir.TermAssert && l.f.Blocks[i].Term.Panic == mir.PanicDeferred)
		if !any && !defers {
			continue // the panic leaves the function with nothing to do on the way
		}
		if defers {
			start, ok := first[to]
			if !ok {
				deferred.Span = span
				block := mir.Block{Stmts: []mir.Stmt{deferred}, Term: mir.Term{Kind: mir.TermResume, Span: span}}
				if to != 0 {
					block.Term = mir.Term{Kind: mir.TermGoto, Then: to, Span: span}
				}
				l.f.Blocks = append(l.f.Blocks, block)
				start = int32(len(l.f.Blocks) - 1)
				first[to] = start
			}
			to = start
		} else if to == 0 {
			// Only parameters and results hold a value: the block frees them where it
			// goes on unwinding.
			if last == 0 {
				l.f.Blocks = append(l.f.Blocks, mir.Block{Stmts: []mir.Stmt{}, Term: mir.Term{Kind: mir.TermResume, Span: span}})
				last = int32(len(l.f.Blocks) - 1)
			}
			to = last
		}
		l.f.Blocks[i].Term.Unwind = to
	}
	// A chain was made from its far end, so each block came before the one that leads to
	// it. The passes after this one go through the blocks in their order until nothing
	// changes, and what they know travels along a chain: against the order, that takes a
	// round for every block of the chain. The new blocks are put in the other order.
	total := len(l.f.Blocks)
	turned := func(b int32) int32 {
		if int(b) < count {
			return b
		}
		return int32(count + total - 1 - int(b))
	}
	blocks := []mir.Block{}
	for i := 0; i < count; i++ {
		b := l.f.Blocks[i]
		b.Term.Unwind = turned(b.Term.Unwind)
		blocks = append(blocks, b)
	}
	for i := total - 1; i >= count; i-- {
		b := l.f.Blocks[i]
		if b.Term.Kind == mir.TermGoto {
			b.Term.Then = turned(b.Term.Then)
		}
		blocks = append(blocks, b)
	}
	l.f.Blocks = blocks
}
