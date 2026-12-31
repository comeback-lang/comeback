// Package needs says what the body of a function needs of its parameters: whether it only reads the
// place that a caller lends it for writing, writes a part of it, or gives it another value as a whole.
//
// The question is asked of the MIR of a program that the ownership checker has accepted. Everything that
// is reached through a parameter counts as the parameter: a borrow or a window made from it, what a call
// lent of it, a function value that captured it. No order of the statements is looked at. Where the MIR
// does not say whether something is written, the answer is that it is, so an answer that a body needs
// less than it is given can be relied on, and one that it needs all of it cannot.
package needs

import (
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/types"
)

// Need is what a body does with the place that a parameter stands for.
type Need uint8

// The needs, each of which has the one before it in it.
const (
	Reads  Need = iota // it reads the place, or leaves it alone
	Writes             // it writes a part of it, lends it for writing or hands it out
	Whole              // it gives the place another value: it assigns it, grows it, takes it out, or lends it as `inout var`
)

// use is one thing that a body does with a place: it has another local lead there, or it needs something of it.
type use struct {
	root int32
	to   int32 // the local that leads there from now on, or -1
	need Need
	// kind is set with Whole: the type of the place that is given another value. Where that is not the type of
	// the parameter, it is a part of the parameter which has another value now.
	kind types.Type
}

type body struct {
	p    mir.Program
	f    mir.Func
	uses []use
}

// Of returns what a function needs of its parameters, the receiver first, in the order of Func.Params.
func Of(p mir.Program, at int32) []Need {
	b := body{p: p, f: p.Funcs[at], uses: []use{}}
	for _, block := range b.f.Blocks {
		for _, s := range block.Stmts {
			b.stmt(s)
		}
		b.term(block.Term)
	}
	out := []Need{}
	for i, local := range b.f.Params {
		need := b.of(local)
		for _, from := range b.f.From {
			if int(from.At) == i {
				need = max(need, Writes) // what the caller is given may be written through
			}
		}
		out = append(out, need)
	}
	return out
}

// of returns what the body needs of one parameter: the most that it does with anything that leads there.
func (b *body) of(param int32) Need {
	leads := make([]bool, len(b.f.Locals))
	leads[param] = true
	for more := true; more; {
		more = false
		for _, u := range b.uses {
			if u.to >= 0 && leads[u.root] && !leads[u.to] {
				leads[u.to] = true
				more = true
			}
		}
	}
	table, need := b.p.Types, Reads
	for _, u := range b.uses {
		if u.to >= 0 || !leads[u.root] {
			continue
		}
		asked := u.need
		if asked == Whole && u.root != param && table.Underlying(u.kind) != table.Underlying(b.f.Locals[param].Type) {
			asked = Writes
		}
		need = max(need, asked)
	}
	return need
}

// lead notes that a local leads to a place from now on, or holds something that does.
func (b *body) lead(to mir.Place, from mir.Place) {
	if !to.Global && !from.Global {
		b.uses = append(b.uses, use{root: from.Root, to: to.Root})
	}
}

// write notes that a place is written, or lent to something that writes it: as a whole where the place is all
// that the local stands for.
func (b *body) write(place mir.Place) {
	if place.Global {
		return
	}
	if len(place.Proj) > 0 {
		b.uses = append(b.uses, use{root: place.Root, to: -1, need: Writes})
		return
	}
	b.uses = append(b.uses, use{root: place.Root, to: -1, need: Whole, kind: b.f.Locals[place.Root].Type})
}

// part notes that a part of a place is written, or that something is lent the place which writes parts of it alone.
func (b *body) part(place mir.Place) {
	if !place.Global {
		b.uses = append(b.uses, use{root: place.Root, to: -1, need: Writes})
	}
}

// outside reports whether a place is, or may be, one that the function does not own: a local that stands for a
// place, or what an element or a pointer leads to. A local of the function itself and its fields are not.
func (b *body) outside(place mir.Place) bool {
	if place.Global {
		return false
	}
	if b.f.Locals[place.Root].Ref {
		return true
	}
	for _, step := range place.Proj {
		if step.Kind != mir.ProjField {
			return true
		}
	}
	return false
}

// holds reports whether what is stored in a place may lead to a place that something else owns.
func (b *body) holds(place mir.Place) bool {
	if place.Global {
		return false
	}
	local := b.f.Locals[place.Root]
	return local.Dependent || local.Carried || local.Borrow != mir.BorrowNone || b.p.Types.HoldsBorrow(local.Type)
}

// value notes what a statement does with an operand, whose value goes to dest: one that is moved is taken out of its
// place, and one that leads somewhere has dest lead there.
func (b *body) value(dest mir.Place, held bool, o mir.Operand) {
	if o.Kind != mir.OperandCopy && o.Kind != mir.OperandMove {
		return
	}
	if o.Kind == mir.OperandMove && b.outside(o.Place) {
		b.write(o.Place)
	}
	if held {
		b.lead(dest, o.Place)
	}
}

func (b *body) stmt(s mir.Stmt) {
	switch s.Kind {
	case mir.StmtDelete, mir.StmtClear:
		b.part(s.Base)
		return
	case mir.StmtSwap:
		b.write(s.Dest)
		b.write(s.Base)
		return
	case mir.StmtBorrow:
		if s.Mut && !s.Dest.Global && (len(s.Dest.Proj) > 0 || b.p.Types.LentToWrite(b.f.Locals[s.Dest.Root].Type)) {
			b.part(s.Base) // what holds the borrow has a type that says it is written through
		}
		b.lead(s.Dest, s.Base)
		return
	case mir.StmtHeld:
		b.lead(s.Dest, s.Base)
		return
	case mir.StmtAssign:
	default:
		return
	}
	if s.Binds() {
		switch s.Rv {
		case mir.RvPointee:
			return // the place that a raw pointer leads to, which is no place of the function
		case mir.RvMapEntry:
			b.part(s.Base)
		}
		b.lead(s.Dest, s.Base)
		return
	}
	held, outside := b.holds(s.Dest), b.outside(s.Dest)
	if outside {
		b.write(s.Dest)
	}
	switch s.Rv {
	case mir.RvClosure, mir.RvDefer:
		b.captured(s)
		return
	case mir.RvCopy:
		b.part(s.A.Place)
	case mir.RvMapTake, mir.RvPop, mir.RvReplace, mir.RvAddr:
		b.write(s.Base)
	case mir.RvData:
		b.write(s.A.Place) // what is done with the address is out of sight
	case mir.RvWindow:
		if s.Mut && !s.Dest.Global && len(s.Dest.Proj) > 0 {
			b.part(s.Base) // a field that lends its elements for writing
		}
	case mir.RvInterface, mir.RvAs:
		if s.Mut {
			b.part(s.A.Place)
		}
	}
	if s.UsesBase() && held {
		b.lead(s.Dest, s.Base)
	}
	args := []mir.Operand{s.A, s.B}
	args = append(args, s.Args...)
	for _, o := range args {
		b.value(s.Dest, held, o)
		if o.Kind != mir.OperandCopy && o.Kind != mir.OperandMove {
			continue
		}
		if s.Rv == mir.RvBuild && s.Mut || outside && b.p.Types.HoldsBorrow(o.Type) {
			// A function that is lent to be called; or a borrow is stored where others can come to it.
			b.part(o.Place)
		}
	}
}

// captured notes what a function value, or a deferred call, is given of the places that it captured.
func (b *body) captured(s mir.Stmt) {
	made := b.p.Funcs[s.Func]
	for i, arg := range s.Passed() {
		b.pass(arg, i >= len(made.Params) || made.Locals[made.Params[i]].Whole)
		b.value(s.Dest, true, arg.Value)
		if made.Emptied && arg.Value.Kind == mir.OperandCopy {
			b.write(arg.Value.Place) // the statements that are left out of the body may do that
		}
		if len(made.Leads) == 0 || arg.Value.Kind != mir.OperandCopy || arg.Value.Place.Global {
			continue
		}
		// The body of a loop over a function has a borrow lead to something else that it captured.
		for _, other := range s.Args {
			if other.Kind == mir.OperandCopy {
				b.lead(arg.Value.Place, other.Place)
			}
		}
	}
}

// call notes that a function value is called, or lent to be called: it may change what it captured, which is written
// where it is held. What a function of this body captured is noted where it is made (see captured).
func (b *body) call(f mir.Operand) {
	if f.Kind == mir.OperandCopy && b.outside(f.Place) {
		b.part(f.Place)
	}
}

// pass notes what a call does with a place that it is lent. whole says that the place may be given another value
// there, as a parameter declared `inout var` may.
func (b *body) pass(arg mir.Arg, whole bool) {
	if arg.Pass == mir.PassLend && b.p.Types.HoldsMutating(arg.Value.Type) {
		b.call(arg.Value)
	}
	if arg.Pass != mir.PassInout || arg.Value.Kind != mir.OperandCopy {
		return
	}
	if whole {
		b.write(arg.Value.Place)
		return
	}
	b.part(arg.Value.Place)
}

// whole reports whether a call may give an argument that it is lent for writing another value as a whole.
func (b *body) whole(t mir.Term, i int) bool {
	T := b.p.Types
	switch {
	case t.Kind == mir.TermCall && i < len(b.p.Funcs[t.Func].Params):
		to := b.p.Funcs[t.Func]
		return to.Locals[to.Params[i]].Whole
	case t.Kind == mir.TermCallValue:
		return T.ParamWhole(T.Underlying(t.A.Type), i)
	case t.Kind == mir.TermCallMethod && i == 0:
		return false // the method changes the value that the interface holds
	case t.Kind == mir.TermCallMethod && T.IsInterface(t.Args[0].Value.Type):
		return T.ParamWhole(T.IMethod(t.Args[0].Value.Type, int(t.Slot)).Sig, i-1)
	}
	return true
}

func (b *body) term(t mir.Term) {
	switch t.Kind {
	case mir.TermFind:
		if len(t.Dests) > 0 {
			b.lead(t.Dests[0], t.A.Place)
		}
		return
	case mir.TermCallValue:
		if b.p.Types.IsMutating(t.A.Type) {
			b.call(t.A)
		}
	case mir.TermCall, mir.TermCallMethod:
	case mir.TermPanic:
		b.value(mir.Place{}, false, t.A)
		return
	default:
		return
	}
	for i, arg := range t.Args {
		b.pass(arg, b.whole(t, i))
		b.value(mir.Place{}, false, arg.Value)
		for _, dest := range t.Dests {
			if b.holds(dest) && arg.Value.Kind != mir.OperandConst && arg.Value.Kind != mir.OperandZero && arg.Value.Kind != mir.OperandNone {
				b.lead(dest, arg.Value.Place)
			}
		}
	}
}
