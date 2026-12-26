package mir

import "strconv"

// This file is the second net of `once func`: a function value of such a type is called, or
// lent on, at most once. The first net are the rules on moves (see the package `own`), and
// what lowering gives them to look at.

// once follows the function values of a function whose type is a `once func`, along every way
// through it. Each has one use to give: it is called, or lent on, and has none left.
//
// A value that the function owns has its use from where it is assigned, and a parameter that
// it owns from the start. One that it is only lent gets it from a temporary that stands for
// the one call (Local.Once), and that is given away before each use. Such a temporary has a
// value from one statement, at the start of the function, so the rules on moves, which let
// nothing be given away twice, let it give one use. The uses are counted here, since the
// arguments of one call may give it away twice before the call uses the parameter twice: that
// is a mistake of the program, which the rules on moves tell.
//
// A function that the compiler made for a deferred call, or for a value under another type,
// hands on what it was given and has no temporary.
func (v *verifier) once() {
	T := v.p.Types
	v.where = "signature"
	followed := false
	for _, l := range v.f.Locals {
		followed = followed || l.Once != 0 || T.IsOnce(l.Type)
	}
	for _, block := range v.f.Blocks {
		followed = followed || block.Term.Kind == TermCallValue && block.Term.A.Reads() && T.IsOnce(PlaceType(v.p, v.f, block.Term.A.Place))
	}
	if v.f.Made || !followed || !v.stands() {
		return
	}
	first := make([]int, len(v.f.Locals))
	for i, l := range v.f.Locals {
		if l.Kind == LocalParam && T.IsOnce(l.Type) && !l.Ref && !l.Dependent {
			first[i] = 1
		}
	}
	// A block is entered with the uses that are left on every way that leads to it.
	in, entered := make([][]int, len(v.f.Blocks)), make([]bool, len(v.f.Blocks))
	in[0], entered[0] = first, true
	work := []int32{0}
	for next := 0; next < len(work); next++ {
		at := work[next]
		left := v.uses(at, in[at], false)
		for _, to := range v.f.Blocks[at].Term.successors() {
			if !entered[to] {
				in[to], entered[to] = copyOf(left), true
				work = append(work, to)
				continue
			}
			less := false
			for i := range left {
				if in[to][i] > left[i] {
					in[to][i], less = left[i], true
				}
			}
			if less {
				work = append(work, to)
			}
		}
	}
	for i := range v.f.Blocks {
		if entered[i] {
			v.uses(int32(i), in[i], true)
		}
	}
}

// stands checks the temporaries that stand for the one call of a parameter, and reports
// whether they are right: each parameter has one, of a move type, which gets its value once
// and before anything can come back to it.
func (v *verifier) stands() bool {
	T := v.p.Types
	seen := make([]bool, len(v.f.Locals))
	for i, l := range v.f.Locals {
		if l.Once == 0 {
			continue
		}
		at := int(l.Once) - 1
		if at < 0 || at >= len(v.f.Locals) || T.IsCopy(l.Type) || !v.lentOnce(at) {
			v.fail("local _" + strconv.Itoa(i) + " stands for the one call of a parameter that is no `once func`")
			return false
		}
		if seen[at] {
			v.fail("two locals stand for the one call of parameter _" + strconv.Itoa(at))
			return false
		}
		seen[at] = true
	}
	for i, block := range v.f.Blocks {
		for _, to := range block.Term.successors() {
			for i, l := range v.f.Locals {
				if to == 0 && l.Once != 0 {
					v.fail("the one call of parameter _" + strconv.Itoa(int(l.Once)-1) + " is given back, since _" + strconv.Itoa(i) + " gets its value again")
					return false
				}
			}
		}
		for j, s := range block.Stmts {
			if s.Kind != StmtAssign || s.Dest.Global || int(s.Dest.Root) < 0 || int(s.Dest.Root) >= len(v.f.Locals) {
				continue
			}
			of := v.f.Locals[s.Dest.Root].Once
			if of == 0 {
				continue
			}
			if i != 0 || !seen[of-1] {
				v.where = "b" + strconv.Itoa(i) + " statement " + strconv.Itoa(j)
				v.fail("the one call of parameter _" + strconv.Itoa(int(of)-1) + " is given back")
				return false
			}
			seen[of-1] = false
		}
	}
	return true
}

// lentOnce reports whether a local is a parameter whose type is a `once func`, and that the
// function is only lent.
func (v *verifier) lentOnce(at int) bool {
	l := v.f.Locals[at]
	return l.Kind == LocalParam && (l.Ref || l.Dependent) && v.p.Types.IsOnce(l.Type)
}

// copyOf returns a slice of its own with the same elements.
func copyOf(xs []int) []int {
	out := make([]int, len(xs))
	copy(out, xs)
	return out
}

// uses goes through a block with the uses that each function value has left when it is
// entered, and returns those that are left at its end. A use that is not there is a mistake,
// and is reported where say is set. So is one of a value that lies inside another: nothing
// follows such a value, and lowering makes none.
func (v *verifier) uses(at int32, left []int, say bool) []int {
	T := v.p.Types
	left = copyOf(left)
	whole := func(p Place) bool {
		return !p.Global && len(p.Proj) == 0 && int(p.Root) >= 0 && int(p.Root) < len(left)
	}
	use := func(o Operand) {
		if o.Kind != OperandCopy && o.Kind != OperandMove || !T.IsOnce(PlaceType(v.p, v.f, o.Place)) {
			return // another function that is given for a `once func` can be called again
		}
		if !whole(o.Place) {
			if say {
				v.fail("a `once func` that lies inside another value is called or lent on, where nothing counts its calls")
			}
			return
		}
		if o.Kind == OperandCopy && left[o.Place.Root] == 0 && say {
			v.fail("_" + strconv.Itoa(int(o.Place.Root)) + " is a `once func`, and is called or lent on where its one call may be gone")
		}
		if left[o.Place.Root] > 0 {
			left[o.Place.Root]--
		}
	}
	block := v.f.Blocks[at]
	for j, s := range block.Stmts {
		v.where = "b" + strconv.Itoa(int(at)) + " statement " + strconv.Itoa(j)
		for _, arg := range s.Passed() {
			use(arg.Value)
		}
		if s.Kind != StmtAssign {
			continue
		}
		if s.Rv == RvUse && s.A.Kind == OperandCopy {
			use(s.A) // what is copied is called or lent on as the copy
		}
		if s.Rv == RvUse && s.A.Kind == OperandMove && whole(s.A.Place) {
			if of := v.f.Locals[s.A.Place.Root].Once; of != 0 {
				left[of-1]++
			}
			left[s.A.Place.Root] = 0
		}
		if whole(s.Dest) && T.IsOnce(v.f.Locals[s.Dest.Root].Type) {
			left[s.Dest.Root] = 1
		}
	}
	v.where = "b" + strconv.Itoa(int(at)) + " terminator"
	if block.Term.Kind == TermCallValue {
		use(block.Term.A)
	}
	for _, arg := range block.Term.Args {
		use(arg.Value)
	}
	return left
}
