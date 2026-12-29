package mir

// InLoops finds the blocks of a function that may run more than once in one call: those from which
// control comes back to them. What only a panic leads to is not followed. It is a search in depth that
// finds the blocks which reach each other: a block that is left with a lower number than its own
// belongs to a loop with those that are held above it.
func InLoops(f Func) []bool {
	n := len(f.Blocks)
	out := make([]bool, n)
	if n == 0 {
		return out
	}
	next := make([][]int32, n)
	order, low, open := make([]int, n), make([]int, n), make([]bool, n)
	// The way that led to a block, with the successor each is at, and the blocks whose loop is not
	// known yet. Each block is on either at most once.
	way, at, held := make([]int, n), make([]int, n), make([]int, n)
	count, deepest, holds := 1, 1, 0
	for deepest > 0 {
		i := way[deepest-1]
		if order[i] == 0 {
			order[i], low[i], open[i] = count, count, true
			count++
			held[holds] = i
			holds++
			next[i] = f.Blocks[i].Term.successors()
		}
		entered := false
		for !entered && at[i] < len(next[i]) {
			j := int(next[i][at[i]])
			at[i]++
			switch {
			case order[j] == 0:
				way[deepest] = j
				deepest++
				entered = true
			case open[j]:
				low[i] = min(low[i], order[j])
				out[i] = out[i] || i == j
			}
		}
		if entered {
			continue
		}
		if low[i] == order[i] {
			alone := held[holds-1] == i
			for found := false; !found; {
				holds--
				j := held[holds]
				open[j] = false
				out[j] = out[j] || !alone
				found = j == i
			}
		}
		deepest--
		if deepest > 0 {
			up := way[deepest-1]
			low[up] = min(low[up], low[i])
		}
	}
	return out
}

// ReadInLoops calls see for each field of a parameter that the loops of a function read, with the way to
// it from the parameter, which is empty for the parameter itself: where the value is read as it is, and
// where what it leads to is reached through it, as the elements of a slice are. lent is set where the
// value is lent to a call, and where a borrow of it, or of a part of it, is read by a loop. A call counts
// where merged says so of its terminator: another one needs the place that it is lent, and reads it once.
// loops is what InLoops has found.
func ReadInLoops(f Func, loops []bool, param int32, merged func(t Term) bool, see func(way []Proj, lent bool)) {
	// The locals that borrow a part of the parameter, also through each other.
	behind := make([]bool, len(f.Locals))
	for changed := true; changed; {
		changed = false
		for _, b := range f.Blocks {
			for _, s := range b.Stmts {
				if s.Kind == StmtBorrow && !s.Mut && !s.Base.Global && (s.Base.Root == param || behind[s.Base.Root]) && !behind[s.Dest.Root] {
					behind[s.Dest.Root], changed = true, true
				}
			}
		}
	}
	borrowed := false
	read := func(place Place, lent bool) {
		borrowed = borrowed || !place.Global && behind[place.Root]
		if place.Global || place.Root != param {
			return
		}
		n := Fields(place)
		if n < len(place.Proj) && !LeadsOn(place.Proj[n]) {
			return // a part of what lies in the value itself
		}
		see(place.Proj[:n], lent && n == len(place.Proj))
	}
	operand := func(o Operand) {
		if o.Kind == OperandCopy {
			read(o.Place, false)
		}
	}
	argument := func(arg Arg, near bool) {
		if arg.Value.Kind == OperandCopy && (near || arg.Pass != PassRef) {
			read(arg.Value.Place, near && (arg.Pass == PassLend || arg.Pass == PassRef))
		}
	}
	for i, b := range f.Blocks {
		if !loops[i] {
			continue
		}
		for _, s := range b.Stmts {
			operand(s.A)
			operand(s.B)
			for _, o := range s.Args {
				operand(o)
			}
			if s.UsesBase() {
				read(s.Base, false)
			}
			if len(s.Dest.Proj) > Fields(s.Dest) {
				read(s.Dest, false)
			}
		}
		operand(b.Term.A)
		operand(b.Term.X)
		operand(b.Term.Y)
		for _, arg := range b.Term.Args {
			argument(arg, merged(b.Term))
		}
	}
	if !borrowed {
		return
	}
	for _, b := range f.Blocks {
		for _, s := range b.Stmts {
			if s.Kind == StmtBorrow && !s.Mut && !s.Base.Global && s.Base.Root == param {
				see(s.Base.Proj[:Fields(s.Base)], true)
			}
		}
	}
}

// Fields returns how many steps of a place go to fields before any other step.
func Fields(place Place) int {
	n := 0
	for n < len(place.Proj) && place.Proj[n].Kind == ProjField {
		n++
	}
	return n
}

// LeadsOn reports whether a step may go to what a value leads to, and not to a part of it.
func LeadsOn(step Proj) bool {
	return step.Kind == ProjIndex || step.Kind == ProjDeref || step.Kind == ProjShared
}
