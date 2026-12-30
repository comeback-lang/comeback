package mir

import (
	"strconv"

	"github.com/comeback-lang/comeback/internal/types"
)

// This file checks what is done with a local that has Local.Drain set: the temporary in which a loop owns
// what it ranges over, and which gives one element away on each turn.

// first checks the statement by which a loop takes the next element: an RvPop with Flag of the type u, whose
// optional has the type dest.
func (v *verifier) first(s Stmt, u types.Type, dest types.Type) {
	T := v.p.Types
	if s.Base.Global || len(s.Base.Proj) > 0 || !v.f.Locals[s.Base.Root].Drain {
		v.fail("the first element is taken out of what no loop has taken over")
		return
	}
	if v.kind(dest) != types.KindOptional {
		v.fail("the first element of a " + v.name(u) + " is assigned to a place of type " + v.name(dest))
		return
	}
	holds, right := T.Elem(dest), false
	switch v.kind(u) {
	case types.KindSlice, types.KindArray:
		right = v.same(holds, T.Elem(u))
	case types.KindMap:
		right = T.Kind(holds) == types.KindTuple && T.Count(holds) == 2 && v.same(T.At(holds, 0), T.Key(u)) && v.same(T.At(holds, 1), T.Elem(u))
	}
	if !right {
		v.fail("the first element of a " + v.name(u) + " is assigned to a place of type " + v.name(dest))
	}
	if !s.Dest.Global && s.Base.Root == s.Dest.Root {
		v.fail("the first element of what a loop has taken over goes to a part of it")
	}
}

// drains checks that nothing but the loop that took its operand over does something with it: the local is
// given its value by a move, its first element leaves it, and it is freed.
func (v *verifier) drains() {
	T := v.p.Types
	any := false
	for i, l := range v.f.Locals {
		if !l.Drain {
			continue
		}
		any = true
		v.where = "_" + strconv.Itoa(i)
		kind := v.kind(T.Underlying(l.Type))
		switch {
		case l.Kind != LocalTemp || l.Ref || l.Dependent || l.Holder != NotHolder || l.Carried || l.Slot:
			v.fail("a loop has taken over what is no value of its own")
		case kind != types.KindSlice && kind != types.KindArray && kind != types.KindMap, T.IsCopy(l.Type), T.HasCleanup(l.Type):
			v.fail("a loop has taken over a " + v.name(l.Type) + ", whose elements it cannot give away")
		}
	}
	if !any {
		return
	}
	named := func(p Place) bool { return !p.Global && v.f.Locals[p.Root].Drain }
	refuse := func(places []Place) {
		for _, p := range places {
			if named(p) {
				v.fail("what a loop has taken over is used by something else than the loop")
			}
		}
	}
	for b, block := range v.f.Blocks {
		for j, s := range block.Stmts {
			v.where = "b" + strconv.Itoa(b) + " statement " + strconv.Itoa(j)
			switch {
			case s.Kind == StmtDrop && len(s.Base.Proj) == 0 && !s.Flag:
			case s.Kind == StmtAssign && s.Rv == RvPop && s.Flag:
				refuse([]Place{s.Dest})
			case s.Kind == StmtAssign && s.Rv == RvUse && len(s.Dest.Proj) == 0 && s.A.Kind == OperandMove && !s.Drops:
				refuse(ReadBy(s))
			case s.Kind == StmtHeld:
				refuse([]Place{s.Base, s.Dest})
			default:
				refuse(ReadBy(s))
				if s.Kind == StmtAssign || s.Kind == StmtBorrow || s.Kind == StmtSwap {
					refuse([]Place{s.Dest})
				}
			}
		}
		v.where = "b" + strconv.Itoa(b) + " terminator"
		refuse(ReadByTerm(block.Term))
		refuse(block.Term.Dests)
	}
}
