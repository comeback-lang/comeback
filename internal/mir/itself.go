package mir

import "github.com/comeback-lang/comeback/internal/types"

// A view may be given again what it borrows already, and through a borrow of the view that is all that it may be given. Where
// the borrow may lead to several views, what each of them borrows is known by the variables that hold them, one at a time. That
// a part of what the view borrows is given back to that same view is seen in the code instead: `cur.rest = cur.rest[1:]`.

// taken follows what a statement gives a view back to where it was taken from.
type taken struct {
	p    Program
	f    Func
	by   int32   // the local that leads to the view
	want []int32 // the locals whose value is still to be followed
}

// FromItself reports whether all that a statement of a function gives the view behind a borrow is taken from what that view
// borrows, by the same borrow, which is given no other place in between. The local is the one that leads to the view. What is
// not followed to its end is not said to be.
func FromItself(p Program, f Func, b int, j int, by int32) bool {
	at := f.Locals[by]
	if j >= len(f.Blocks[b].Stmts) || at.Kind == LocalParam || !at.Ref && !at.Dependent || !p.Types.HoldsBorrow(at.Type) || p.Types.IsBorrow(at.Type) {
		return false
	}
	t := taken{p: p, f: f, by: by, want: []int32{}}
	if s := f.Blocks[b].Stmts[j]; s.Kind == StmtSwap {
		return !s.Dest.Global && !s.Base.Global && s.Dest.Root == by && s.Base.Root == by // two places of the view
	} else if !t.given(s) {
		return false
	}
	if !t.back(b, j) {
		return false
	}
	if len(t.want) == 0 {
		return true
	}
	// What is wanted is followed over every way that leads here, up to where each of the ways gives it a value.
	before, wanted, work, next := f.comesFrom(), make([][]int32, len(f.Blocks)), []int{}, 0
	from, want := b, t.want
	for {
		if from == 0 || len(before[from]) == 0 {
			return false // the function begins, and has it from elsewhere
		}
		for _, k := range before[from] {
			t.want = []int32{}
			t.want = append(t.want, want...)
			if !t.beforeCall(f.Blocks[k].Term) {
				return false
			}
			more := false
			for _, local := range t.want {
				if !among(wanted[k], local) {
					wanted[k] = append(wanted[k], local)
					more = true
				}
			}
			if more {
				work = append(work, int(k))
			}
		}
		want = []int32{}
		for len(want) == 0 {
			if next == len(work) {
				return true
			}
			from = work[next]
			next++
			t.want = []int32{}
			t.want = append(t.want, wanted[from]...)
			if !t.back(from, len(f.Blocks[from].Stmts)) {
				return false
			}
			want = t.want
		}
	}
}

// comesFrom returns the blocks from which control comes to each block of a function. It never comes to what stands behind a
// `return`.
func (f Func) comesFrom() [][]int32 {
	out, entered := make([][]int32, len(f.Blocks)), f.Entered()
	for i, block := range f.Blocks {
		if !entered[i] {
			continue
		}
		for _, to := range block.Term.successors() {
			out[to] = append(out[to], int32(i))
		}
	}
	return out
}

// back goes back over the statements of a block that stand in front of one of them, for as long as anything is wanted.
func (t *taken) back(b int, j int) bool {
	for j--; j >= 0 && len(t.want) > 0; j-- {
		if !t.before(t.f.Blocks[b].Stmts[j]) {
			return false
		}
	}
	return true
}

// found ends the search for the value of a local.
func (t *taken) found(local int32) {
	kept := []int32{}
	for _, x := range t.want {
		if x != local {
			kept = append(kept, x)
		}
	}
	t.want = kept
}

// before goes back over a statement, and reports whether what is wanted may still come from the view.
func (t *taken) before(s Stmt) bool {
	if t.changes(s) {
		return false // it held something else before
	}
	if s.Kind == StmtEnd || s.Dest.Global {
		return true
	}
	root := s.Dest.Root
	if root == t.by {
		return false // it led to another place before, or its view was given something
	}
	if !among(t.want, root) {
		return true
	}
	if s.Kind == StmtHeld {
		// The call before this one filled the local, or changed it in the body of a loop.
		return t.lent(s.Base)
	}
	if len(s.Dest.Proj) == 0 {
		t.found(root)
	}
	return t.given(s)
}

// changes reports whether a statement changes, or lends to be changed, what is wanted or the view itself, in another place
// than its destination.
func (t *taken) changes(s Stmt) bool {
	about := func(place Place) bool {
		return !place.Global && (place.Root == t.by || among(t.want, place.Root))
	}
	switch {
	case s.Kind == StmtSwap:
		return about(s.Base)
	case s.Kind == StmtBorrow:
		return s.Mut && !s.Base.Global && among(t.want, s.Base.Root)
	case s.Kind != StmtAssign:
		return false
	case s.Rv == RvReplace || s.Rv == RvPop:
		return about(s.Base)
	case s.Rv == RvInterface || s.Rv == RvAs:
		return s.Mut && s.A.Reads() && about(s.A.Place)
	}
	if s.Rv == RvClosure && s.Func >= 0 && int(s.Func) < len(t.p.Funcs) && t.p.Funcs[s.Func].Loop {
		return false // what the body of a loop gives stands behind the loop (StmtHeld)
	}
	for k, arg := range s.Passed() {
		// A function literal, or a call that is put off.
		if arg.Value.Reads() && about(arg.Value.Place) && (arg.Pass == PassInout || LendsWindow(t.p, s, k)) {
			return true
		}
	}
	return false
}

// given wants what a statement gives its destination to borrow.
func (t *taken) given(s Stmt) bool {
	switch {
	case s.Kind == StmtBorrow:
		return t.lent(s.Base)
	case s.Kind != StmtAssign || s.Rv != RvUse && s.Rv != RvBuild && s.Rv != RvWindow:
		return false
	}
	if s.Rv == RvWindow {
		return t.lent(s.Base) // the bounds are numbers
	}
	operands := []Operand{s.A, s.B}
	operands = append(operands, s.Args...)
	for _, o := range operands {
		if !t.value(o) {
			return false
		}
	}
	return true
}

// beforeCall is before for what ends a block. What a call yields may be a part of all that it is given.
func (t *taken) beforeCall(term Term) bool {
	yields := false
	for _, dest := range term.Dests {
		if dest.Global {
			continue
		}
		if dest.Root == t.by {
			return false
		}
		if among(t.want, dest.Root) {
			yields = true
			if len(dest.Proj) == 0 {
				t.found(dest.Root)
			}
		}
	}
	if !yields {
		return true
	}
	if term.Kind != TermCall {
		return false
	}
	for _, arg := range term.Args {
		if arg.Pass == PassInout || arg.Pass == PassRef {
			if !arg.Value.Reads() || !t.lent(arg.Value.Place) {
				return false
			}
		} else if !t.value(arg.Value) {
			return false
		}
	}
	return true
}

// value wants what an operand borrows, if its value may borrow at all.
func (t *taken) value(o Operand) bool {
	T := t.p.Types
	if !o.Reads() || !T.HoldsBorrow(o.Type) && (T.IsCopy(o.Type) || o.Kind == OperandMove) {
		return true
	}
	if o.Place.Global {
		return false
	}
	if o.Place.Root == t.by {
		whole := PlaceType(t.p, t.f, o.Place)
		return crosses(o.Place) || T.HoldsBorrow(whole) && !T.IsBorrow(whole) && T.Under(whole) != types.KindSlice
	}
	return t.wanted(o.Place, true)
}

// lent wants the place that a borrow is made of.
func (t *taken) lent(place Place) bool {
	if place.Global {
		return false
	}
	if place.Root == t.by {
		return crosses(place) // and no storage of the view itself
	}
	return t.wanted(place, false)
}

// wanted wants the local at which a place starts, unless the place is storage that the function has itself.
func (t *taken) wanted(place Place, value bool) bool {
	at := t.f.Locals[place.Root]
	if at.Kind == LocalParam || !value && !at.Dependent && !at.Ref && !crosses(place) {
		return false
	}
	if !among(t.want, place.Root) {
		t.want = append(t.want, place.Root)
	}
	return true
}
