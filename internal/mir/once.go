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
// nothing be given away twice, let it give one use. So has a variable that borrows what a
// literal captured: its temporary gets a value wherever the variable gets another literal, whose
// own use is gone with that. The uses are counted here, since the
// arguments of one call may give it away twice before the call uses the parameter twice: that
// is a mistake of the program, which the rules on moves tell.
//
// A function that the compiler made for a deferred call, or for a value under another type,
// hands on what it was given and has no temporary.
//
// A value that borrows is called through its carrier (see borrowing.go). Both stand for one
// function, so the use stays with the owner when the carrier is made, and is gone from both once
// the carrier is called or lent on.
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
	first, lent := make([]int, len(v.f.Locals)), make([]bool, len(v.f.Locals))
	for i, l := range v.f.Locals {
		if l.Once != 0 {
			lent[l.Once-1] = true
		}
		if l.Kind == LocalParam && T.IsOnce(l.Type) && !l.Ref && !l.Dependent {
			first[i] = 1
		} else if !v.lentOnce(i) {
			first[i] = moved
		}
	}
	owners := v.owners()
	// A block is entered with the uses that are left on every way that leads to it.
	in, entered := make([][]int, len(v.f.Blocks)), make([]bool, len(v.f.Blocks))
	in[0], entered[0] = first, true
	work := []int32{0}
	for next := 0; next < len(work); next++ {
		at := work[next]
		left := v.uses(at, in[at], lent, owners, false)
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
			v.uses(int32(i), in[i], lent, owners, true)
		}
	}
}

// owners returns, for each local, the local that owns the function value which it carries, or -1.
func (v *verifier) owners() []int32 {
	out := make([]int32, len(v.f.Locals))
	for i := range out {
		out[i] = -1
	}
	for again := true; again; {
		again = false
		for _, block := range v.f.Blocks {
			for _, s := range block.Stmts {
				if s.Kind != StmtAssign || s.Dest.Global || len(s.Dest.Proj) != 0 {
					continue
				}
				owner := int32(-1)
				if v.makesCarrier(s) {
					owner = s.Args[0].Place.Root
				} else if s.Rv == RvUse && s.A.Kind == OperandCopy && !s.A.Place.Global && len(s.A.Place.Proj) == 0 {
					owner = out[s.A.Place.Root]
				}
				if owner >= 0 && out[s.Dest.Root] != owner {
					if out[s.Dest.Root] >= 0 {
						v.fail("_" + strconv.Itoa(int(s.Dest.Root)) + " carries the function values of two owners")
						return out
					}
					out[s.Dest.Root], again = owner, true
				}
			}
		}
	}
	return out
}

// makesCarrier reports whether a statement makes the carrier of a function value that a local owns.
func (v *verifier) makesCarrier(s Stmt) bool {
	return s.Kind == StmtAssign && s.Rv == RvClosure && int(s.Func) >= 0 && int(s.Func) < len(v.p.Funcs) && v.p.Funcs[s.Func].Carrier &&
		len(s.Args) > 0 && s.Args[0].Reads() && !s.Args[0].Place.Global && len(s.Args[0].Place.Proj) == 0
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
			v.fail("local _" + strconv.Itoa(i) + " stands for the one call of a local that borrows no `once func`")
			return false
		}
		if seen[at] {
			v.fail("two locals stand for the one call of _" + strconv.Itoa(at))
			return false
		}
		seen[at] = true
	}
	for i, block := range v.f.Blocks {
		for _, to := range block.Term.successors() {
			for i, l := range v.f.Locals {
				if to == 0 && l.Once != 0 && v.f.Locals[l.Once-1].Kind == LocalParam {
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
			if v.f.Locals[of-1].Kind != LocalParam {
				// A variable gets another function each time, and one call with it.
				if j == 0 || !v.gets(block.Stmts[j-1], of-1) {
					v.where = "b" + strconv.Itoa(i) + " statement " + strconv.Itoa(j)
					v.fail("the one call of _" + strconv.Itoa(int(of)-1) + " is given back without another function")
					return false
				}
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

// lentOnce reports whether a local holds a `once func` that it does not own: a parameter that
// the function is only lent, or a variable with a function that borrows what it captured.
func (v *verifier) lentOnce(at int) bool {
	l := v.f.Locals[at]
	return (l.Kind == LocalParam && (l.Ref || l.Dependent) || l.Kind == LocalVar && l.Dependent && !l.Ref) && v.p.Types.IsOnce(l.Type)
}

// gets reports whether a statement gives a local another value as a whole. Whatever value that
// is has lost its own use by it: see uses.
func (v *verifier) gets(s Stmt, local int32) bool {
	return s.Kind == StmtAssign && s.Rv == RvUse && s.A.Reads() && !s.Dest.Global && s.Dest.Root == local && len(s.Dest.Proj) == 0
}

// copyOf returns a slice of its own with the same elements.
func copyOf(xs []int) []int {
	out := make([]int, len(xs))
	copy(out, xs)
	return out
}

// holdsToRead reports whether value k that a function value or a deferred call is given goes to
// a parameter that only reads it, so that a function which is lent there is not called.
func (v *verifier) holdsToRead(s Stmt, k int) bool {
	if s.Kind != StmtAssign || s.Rv != RvClosure && s.Rv != RvDefer || int(s.Func) < 0 || int(s.Func) >= len(v.p.Funcs) {
		return false
	}
	callee := v.p.Funcs[s.Func]
	return k < len(callee.Params) && callee.Locals[callee.Params[k]].ReadOnly
}

// callsHeld reports whether a function calls the function value that is lent to its parameter k to
// be written. One that the compiler made hands on what it is given, to a function that may call it,
// and a literal that calls one which it captured has a temporary that stands for the one call. deep
// says how many functions have handed the value on.
func (v *verifier) callsHeld(index int32, k int, deep int) bool {
	if int(index) < 0 || int(index) >= len(v.p.Funcs) || k >= len(v.p.Funcs[index].Params) || deep > 4 {
		return true
	}
	callee := v.p.Funcs[index]
	param := callee.Params[k]
	for _, l := range callee.Locals {
		if l.Once == param+1 {
			return true
		}
	}
	if !callee.Made {
		return false
	}
	here := func(o Operand) bool { return o.Reads() && !o.Place.Global && o.Place.Root == param }
	for _, block := range callee.Blocks {
		for _, s := range block.Stmts {
			for i, arg := range s.Passed() {
				if here(arg.Value) && (arg.Pass != PassInout || v.callsHeld(s.Func, i, deep+1)) {
					return true
				}
			}
		}
		if block.Term.Kind == TermCallValue && here(block.Term.A) {
			return true
		}
		for i, arg := range block.Term.Args {
			if here(arg.Value) && (arg.Pass != PassInout || block.Term.Kind != TermCall || v.callsHeld(block.Term.Func, i, deep+1)) {
				return true
			}
		}
	}
	return false
}

// moved is written for a local that holds no function value, in the place of the uses that the
// value has left: it was moved, or the local has no value yet.
const moved = 1 << 20

// uses goes through a block with the uses that each function value has left when it is
// entered, and returns those that are left at its end. A use that is not there is a mistake,
// and is reported where say is set. So is one of a value that lies inside another: nothing
// follows such a value, and lowering makes none. lent has the locals that own nothing, and get
// their use from another one, and owners the local that owns what each one carries, or -1.
func (v *verifier) uses(at int32, left []int, lent []bool, owners []int32, say bool) []int {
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
			// One that is moved out of the other value goes to another owner.
			if say && o.Kind == OperandCopy {
				v.fail("a `once func` that lies inside another value is called or lent on, where nothing counts its calls")
			}
			return
		}
		if o.Kind == OperandCopy && left[o.Place.Root] == 0 && say {
			v.fail("_" + strconv.Itoa(int(o.Place.Root)) + " is a `once func`, and is called or lent on where its one call may be gone")
		}
		for _, at := range []int32{o.Place.Root, owners[o.Place.Root]} {
			if at >= 0 && left[at] > 0 && left[at] < moved {
				left[at]--
			}
		}
	}
	// given is one that is moved. The new owner may call it, so its one call must be left. What
	// uses the local after that uses what was moved, which the rules on moves tell.
	given := func(o Operand) {
		if o.Kind != OperandMove || !whole(o.Place) || !T.IsOnce(v.f.Locals[o.Place.Root].Type) {
			return
		}
		if left[o.Place.Root] == 0 && say {
			v.fail("_" + strconv.Itoa(int(o.Place.Root)) + " is a `once func`, and is moved where its one call may be gone")
		}
		left[o.Place.Root] = moved
	}
	// passed is one that a call or a function value is given. One that is lent to be written gets
	// another value there and is called by nobody, but for a function value that has its one call.
	passed := func(arg Arg, calls bool) {
		if arg.Value.Kind == OperandMove {
			given(arg.Value)
		} else if arg.Pass != PassInout || calls {
			use(arg.Value)
		}
	}
	fill := func(p Place) {
		if whole(p) && T.IsOnce(v.f.Locals[p.Root].Type) {
			left[p.Root] = 1
			if lent[p.Root] {
				left[p.Root] = 0 // it has its use from the local that stands for the call
			}
		}
	}
	block := v.f.Blocks[at]
	for j, s := range block.Stmts {
		v.where = "b" + strconv.Itoa(int(at)) + " statement " + strconv.Itoa(j)
		for k, arg := range s.Passed() {
			// What a case of a `select` offers is moved where the case was chosen: see RvSent.
			if !v.holdsToRead(s, k) && (k != 0 || !v.makesCarrier(s)) && s.Rv != RvSelect {
				passed(arg, s.Kind == StmtAssign && v.callsHeld(s.Func, k, 0))
			}
		}
		if s.Kind == StmtEnd {
			for _, at := range s.Locals {
				if !lent[at] && !v.lentOnce(int(at)) {
					left[at] = moved
				}
			}
		}
		if s.Kind != StmtAssign {
			continue
		}
		carried := s.Rv == RvUse && s.A.Kind == OperandCopy && whole(s.A.Place) && owners[s.A.Place.Root] >= 0
		if s.Rv == RvUse && s.A.Kind == OperandCopy && !carried {
			use(s.A) // what is copied is called or lent on as the copy
		}
		if s.Rv == RvUse && s.A.Kind == OperandMove && whole(s.A.Place) {
			if of := v.f.Locals[s.A.Place.Root].Once; of != 0 {
				left[of-1]++
			}
		}
		given(s.A)
		given(s.B)
		if len(s.Passes) == 0 {
			for _, o := range s.Args {
				given(o)
			}
		}
		fill(s.Dest)
		if (carried || v.makesCarrier(s)) && whole(s.Dest) && T.IsOnce(v.f.Locals[s.Dest.Root].Type) {
			left[s.Dest.Root] = left[owners[s.Dest.Root]] // the one use that both have
		}
	}
	v.where = "b" + strconv.Itoa(int(at)) + " terminator"
	if block.Term.Kind == TermCallValue {
		use(block.Term.A)
	}
	for k, arg := range block.Term.Args {
		if !(&staleCheck{p: v.p}).readsArg(block.Term, k) {
			passed(arg, block.Term.Kind == TermCall && v.callsHeld(block.Term.Func, k, 0))
		}
	}
	for _, dest := range block.Term.Dests {
		fill(dest)
	}
	return left
}
