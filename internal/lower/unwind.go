package lower

import (
	"strconv"

	"github.com/comeback-lang/comeback/internal/mir"
)

// Where a panic goes. A call, a check and a `panic` may not come back: the panic then
// leaves the function, and what the function still owns has to be freed on the way.
// Each such terminator gets a block to unwind to, which ends the locals that may hold
// a value at that point, the last made first, and then goes on unwinding in the caller.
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
// Nothing runs these blocks until a panic can be recovered from: until then a panic
// ends the program, and nothing is freed.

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
	// in has, for each block, the locals that may hold a value where it starts.
	in := [][]bool{}
	reached := []bool{}
	for i := 0; i < count; i++ {
		in = append(in, make([]bool, locals))
		reached = append(reached, false)
	}
	for _, p := range l.f.Params {
		in[0][p] = true
	}
	reached[0] = true
	// at has what in has, where the terminator of the block runs.
	at := [][]bool{}
	for i := 0; i < count; i++ {
		at = append(at, []bool{})
	}
	for changed := true; changed; {
		changed = false
		for i := 0; i < count; i++ {
			if !reached[i] {
				continue
			}
			b := l.f.Blocks[i]
			out := []bool{}
			out = append(out, in[i]...)
			for _, s := range b.Stmts {
				switch s.Kind {
				case mir.StmtAssign, mir.StmtBorrow:
					if !s.Dest.Global {
						out[s.Dest.Root] = true
					}
				case mir.StmtEnd:
					for _, local := range s.Locals {
						out[local] = false
					}
				}
			}
			at[i] = out
			flow := func(to int32, with []bool) {
				if !reached[to] {
					reached[to] = true
					changed = true
				}
				for k, set := range with {
					if set && !in[to][k] {
						in[to][k] = true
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
				with := []bool{}
				with = append(with, out...)
				for _, d := range t.Dests {
					if !d.Global {
						with[d.Root] = true
					}
				}
				flow(t.Then, with)
				if t.Kind == mir.TermFind {
					flow(t.Else, out)
				}
			}
		}
	}
	made := map[string]int32{}
	for i := 0; i < count; i++ {
		if !reached[i] || !panics(l.f.Blocks[i].Term.Kind) {
			continue
		}
		list := []int32{}
		key := ""
		any := false
		for k := locals - 1; k >= 0; k-- {
			if !at[i][k] || !owns[k] {
				continue
			}
			any = true
			if kind := l.f.Locals[k].Kind; kind == mir.LocalParam || kind == mir.LocalResult {
				continue
			}
			list = append(list, int32(k))
			key += strconv.Itoa(k) + " "
		}
		if !any && len(l.order) == 0 {
			continue // the panic leaves the function with nothing to do on the way
		}
		to, ok := made[key]
		if !ok {
			span := l.f.Blocks[i].Term.Span
			block := mir.Block{Stmts: []mir.Stmt{}, Term: mir.Term{Kind: mir.TermResume, Span: span}}
			if len(l.order) > 0 {
				deferred.Span = span
				block.Stmts = append(block.Stmts, deferred)
			}
			if len(list) > 0 {
				block.Stmts = append(block.Stmts, mir.Stmt{Kind: mir.StmtEnd, Locals: list, Span: span})
			}
			l.f.Blocks = append(l.f.Blocks, block)
			to = int32(len(l.f.Blocks) - 1)
			made[key] = to
		}
		l.f.Blocks[i].Term.Unwind = to
	}
}
