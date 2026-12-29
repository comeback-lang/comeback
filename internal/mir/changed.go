package mir

import (
	"strconv"

	"github.com/comeback-lang/comeback/internal/types"
)

// unchanged checks that a function leaves what it is lent as it is. A value that is lent goes to the
// function as the place where it lies, unless it is small, so a store in it would change the value of
// whoever calls. What the value leads to is not part of it: the elements of a slice, and what a pointer, a
// borrow or a shared value stands for. A function in the value may be called, and borrowed for that, which
// needs its place as a write does, since a call may change what the function captured. It leaves the bytes
// of the value as they are.
func (v *verifier) unchanged() {
	T := v.p.Types
	lent := func(p Place) bool {
		if p.Global {
			return false
		}
		l := v.f.Locals[p.Root]
		if l.Kind != LocalParam || !l.Dependent || l.Ref {
			return false
		}
		switch T.Under(l.Type) {
		case types.KindStruct, types.KindArray, types.KindOptional, types.KindResult, types.KindInterface:
			return ofItself(v.p, v.f, p)
		}
		return false
	}
	changed := func(block int, stmt int, p Place) {
		v.where = "b" + strconv.Itoa(block) + " statement " + strconv.Itoa(stmt)
		if stmt < 0 {
			v.where = "b" + strconv.Itoa(block) + " terminator"
		}
		v.fail("_" + strconv.Itoa(int(p.Root)) + ", which is only lent, is given another value, or a part of it is")
	}
	eachWrite(v.p, v.f, func(w Write) {
		if lent(w.Place) && !T.HoldsMutating(PlaceType(v.p, v.f, w.Place)) {
			changed(w.Block, w.Stmt, w.Place)
		}
	})
	for i, block := range v.f.Blocks {
		for j, s := range block.Stmts {
			if (s.Kind == StmtAssign || s.Kind == StmtBorrow) && lent(s.Dest) {
				changed(i, j, s.Dest)
			}
		}
	}
}

// ofItself reports whether a place lies in the bytes of its variable.
func ofItself(p Program, f Func, place Place) bool {
	T := p.Types
	t := f.Locals[place.Root].Type
	for _, step := range place.Proj {
		switch step.Kind {
		case ProjDeref, ProjLent, ProjShared, ProjConcrete:
			return false
		case ProjIndex:
			if T.Under(t) != types.KindArray {
				return false
			}
		}
		t = Step(T, t, step)
	}
	return true
}
