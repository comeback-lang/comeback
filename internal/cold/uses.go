package cold

import (
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/types"
)

// What a block does with the locals of its function, and the same block under other numbers.

// A use is one place where a statement or a terminator names a local.
type use struct {
	local int32
	// reads is set where the local, or a part of what it holds or stands for, is only read,
	// and is there afterwards as it was before.
	reads bool
	// known is set where what is named is what a value with alternatives, or an interface
	// value, holds: the function has found out before that it holds this one.
	known bool
}

// eachUse calls see for every local that a block names.
func eachUse(b mir.Block, see func(u use)) {
	at := func(p mir.Place, reads bool) {
		if !p.Global {
			known := len(p.Proj) > 0 && (p.Proj[0].Kind == mir.ProjPayload || p.Proj[0].Kind == mir.ProjConcrete)
			see(use{local: p.Root, reads: reads, known: known})
		}
		for _, step := range p.Proj {
			if step.Kind == mir.ProjIndex && step.Local >= 0 {
				see(use{local: step.Local, reads: true})
			}
		}
	}
	operand := func(o mir.Operand, reads bool) {
		if o.Reads() {
			at(o.Place, reads && o.Kind == mir.OperandCopy)
		}
	}
	argument := func(arg mir.Arg) {
		operand(arg.Value, arg.Pass != mir.PassInout && arg.Pass != mir.PassMove)
	}
	for _, s := range b.Stmts {
		switch s.Kind {
		case mir.StmtAssign:
			at(s.Dest, false)
			// These three write through the place that A reads.
			through := s.Rv == mir.RvCopy || (s.Rv == mir.RvInterface || s.Rv == mir.RvAs) && s.Mut
			operand(s.A, !through)
			operand(s.B, true)
			if s.UsesBase() {
				at(s.Base, looks(s))
			}
			if s.Rv == mir.RvClosure || s.Rv == mir.RvDefer {
				for _, arg := range s.Passed() {
					argument(arg)
				}
			} else {
				for _, arg := range s.Args {
					operand(arg, true)
				}
			}
		case mir.StmtPrint:
			for _, arg := range s.Args {
				operand(arg, true)
			}
		case mir.StmtDelete, mir.StmtClear, mir.StmtDrop:
			at(s.Base, false)
			operand(s.A, true)
		case mir.StmtBorrow, mir.StmtHeld:
			at(s.Dest, false)
			at(s.Base, !s.Mut)
		case mir.StmtSwap:
			at(s.Dest, false)
			at(s.Base, false)
		case mir.StmtEnd:
			for _, local := range s.Locals {
				see(use{local: local, reads: false})
			}
		}
	}
	t := b.Term
	operand(t.A, t.Kind != mir.TermCallValue && !(t.Kind == mir.TermFind && t.Mut))
	operand(t.X, true)
	operand(t.Y, true)
	for _, arg := range t.Args {
		argument(arg)
	}
	for _, d := range t.Dests {
		at(d, false)
	}
}

// looks reports whether a statement only reads its place Base.
func looks(s mir.Stmt) bool {
	switch s.Rv {
	case mir.RvMapLookup, mir.RvMapEnd, mir.RvMapNext, mir.RvTag:
		return true
	case mir.RvMapKey, mir.RvMapValue:
		return !s.Mut
	case mir.RvWindow:
		return !s.Mut && !s.Flag
	}
	return false
}

// given returns which locals of a function something else may have the address of: a borrow, a
// window of an array, the callee that one was lent to by its place, or a raw pointer, which each
// of these can become and which nothing follows.
func given(p mir.Program, f mir.Func) []bool {
	out := make([]bool, len(f.Locals))
	mark := func(at mir.Place) {
		if at.Global {
			return
		}
		if len(at.Proj) > 0 {
			switch p.Types.Under(f.Locals[at.Root].Type) {
			case types.KindSlice, types.KindMap, types.KindPointer:
				return // what it leads to is stored elsewhere
			}
		}
		out[at.Root] = true
	}
	lent := func(args []mir.Arg) {
		for _, arg := range args {
			if (arg.Pass == mir.PassInout || arg.Pass == mir.PassRef) && arg.Value.Reads() {
				mark(arg.Value.Place)
			}
		}
	}
	for _, b := range f.Blocks {
		for _, s := range b.Stmts {
			switch {
			case s.Kind == mir.StmtBorrow, s.Kind == mir.StmtHeld:
				mark(s.Base)
			case s.Kind != mir.StmtAssign:
			case s.Rv == mir.RvAddr:
				mark(s.Base)
			case s.Rv == mir.RvWindow:
				if p.Types.Under(mir.PlaceType(p, f, s.Base)) == types.KindArray {
					mark(s.Base)
				}
			case (s.Rv == mir.RvInterface || s.Rv == mir.RvAs) && s.Flag:
				if s.A.Reads() {
					mark(s.A.Place)
				}
			case s.Rv == mir.RvClosure, s.Rv == mir.RvDefer:
				lent(s.Passed())
			}
		}
		lent(b.Term.Args)
	}
	return out
}

// renamed returns a block with other numbers for the locals and for the blocks.
func renamed(b mir.Block, local []int32, block []int32) mir.Block {
	stmts := []mir.Stmt{}
	for _, s := range b.Stmts {
		switch s.Kind {
		case mir.StmtAssign, mir.StmtSwap, mir.StmtBorrow, mir.StmtHeld:
			s.Dest = renamedPlace(s.Dest, local)
		}
		if s.Kind != mir.StmtAssign && s.Kind != mir.StmtPrint && s.Kind != mir.StmtEnd || s.UsesBase() {
			s.Base = renamedPlace(s.Base, local)
		}
		s.A = renamedOperand(s.A, local)
		s.B = renamedOperand(s.B, local)
		args := []mir.Operand{}
		for _, arg := range s.Args {
			args = append(args, renamedOperand(arg, local))
		}
		s.Args = args
		s.Locals = renamedAll(s.Locals, local)
		stmts = append(stmts, s)
	}
	t := b.Term
	t.A, t.X, t.Y = renamedOperand(t.A, local), renamedOperand(t.X, local), renamedOperand(t.Y, local)
	args := []mir.Arg{}
	for _, arg := range t.Args {
		args = append(args, mir.Arg{Value: renamedOperand(arg.Value, local), Pass: arg.Pass})
	}
	dests := []mir.Place{}
	for _, d := range t.Dests {
		dests = append(dests, renamedPlace(d, local))
	}
	t.Args, t.Dests, t.Targets = args, dests, renamedAll(t.Targets, block)
	t.Then, t.Else = block[t.Then], block[t.Else]
	if t.Unwind != 0 {
		t.Unwind = block[t.Unwind]
	}
	return mir.Block{Stmts: stmts, Term: t}
}

func renamedOperand(o mir.Operand, local []int32) mir.Operand {
	if o.Reads() {
		o.Place = renamedPlace(o.Place, local)
	}
	return o
}

func renamedPlace(p mir.Place, local []int32) mir.Place {
	steps := []mir.Proj{}
	for _, step := range p.Proj {
		if step.Kind == mir.ProjIndex && step.Local >= 0 {
			step.Local = local[step.Local]
		}
		steps = append(steps, step)
	}
	if !p.Global {
		p.Root = local[p.Root]
	}
	p.Proj = steps
	return p
}

func renamedAll(numbers []int32, to []int32) []int32 {
	out := []int32{}
	for _, n := range numbers {
		out = append(out, to[n])
	}
	return out
}

// renamedFlags returns the drop flags whose local and place both have a new number.
func renamedFlags(flags []mir.Flag, local []int32) []mir.Flag {
	out := []mir.Flag{}
	for _, flag := range flags {
		if local[flag.Local] >= 0 && (flag.Place.Global || local[flag.Place.Root] >= 0) {
			out = append(out, mir.Flag{Local: local[flag.Local], Place: renamedPlace(flag.Place, local)})
		}
	}
	return out
}
