package spare

import "github.com/comeback-lang/comeback/internal/mir"

// This file finds the functions that the pass leaves as they are, because of raw pointers.
//
// What the pass does rests on the rules of safe code: whatever changes a value has it to itself, and
// what a local holds is reached by the name of the local. A raw pointer is under no such rule. A list
// may keep the address of its last node beside the node's owner, and a function that is given the
// address writes to the node while a part of it has been copied. A copy of that part is the owner of
// its own value by the rules of the language, so it has to stay as it was. The address of a variable,
// and that of a text's bytes, may be kept as well, and is good for as long as the variable lives.
//
// A function is wild here where it has a raw pointer in its hands. What it does with it is not asked,
// nor what the pointer leads to, since a value can be exchanged word by word. C is wild as well, and
// so is a function that calls a wild one. Which function a function value or a method of an interface
// value stands for is not known, so such a call is wild where any that it could stand for is, and so
// is a function in which a value may end whose cleanup method is one. Another goroutine may do it as
// well, once this one has let it go on: what sends, receives, locks or uses an atomic operation is
// wild in a program with a wild function.
//
// A wild function keeps every copy that it makes, and takes over a copy of whatever it is given. In
// any other function nothing runs, from where it is called to where it returns, that has a raw pointer
// in its hands.
//
// What a wild function gives to such a one may still be reached in two ways. A value of a copied type
// is given as a copy that the wild function makes for it, and keeps until the call has come back:
// `l.last.rename(l.first.name)` may write the very name that it was given. Two places that are lent by
// one call may be one place, as in `join(&*p, &*q)`, and only the author of that call knows whether the
// function minds. So a function that is given two things that lead to storage is left alone as well,
// where a wild one calls it or makes a function value of it, and so is one that such a function calls
// in its turn. Where it is given one thing at most, all that it reaches lies in that one or is its own,
// and the rules of safe code hold for it.
//
// A program without raw pointers has no wild function, and C has no address of anything in it. The
// packages that come with cb are taken at their word: what they write through a raw pointer is
// storage of their own, or storage that they were lent to write. Those of their functions that have
// one in their hands are left as they are, and whoever calls them is not.

// alone returns the functions that are left as they are.
func alone(p mir.Program) []bool {
	near := make([]bool, len(p.Funcs)) // those with a raw pointer in their hands
	any := false                       // whether one of them does not come with cb
	for i, f := range p.Funcs {
		near[i] = raw(p, f)
		any = any || near[i] && !held(p, f)
	}
	if !any {
		return near
	}
	r := reach{wild: make([]bool, len(p.Funcs))}
	loud := make([]bool, len(p.Funcs))
	named := make([]bool, len(p.Funcs)) // what a function value or a method table may hold
	for _, at := range p.Types.ListedFuncs() {
		if at >= 0 && int(at) < len(named) {
			named[at] = true
		}
	}
	cleans := make([]bool, len(p.Funcs)) // the cleanup methods
	for _, at := range p.Types.CleanupFuncs() {
		if at >= 0 && int(at) < len(cleans) {
			cleans[at] = true
		}
	}
	for i, f := range p.Funcs {
		r.wild[i] = near[i] && !held(p, f) || f.Extern != "" || waits(f)
		loud[i] = ends(p, f)
		for _, b := range f.Blocks {
			for _, s := range b.Stmts {
				if s.NamesFunc() {
					named[s.Func] = true
				}
			}
		}
	}
	quiet := true // while no cleanup method is wild
	for again := true; again; {
		again = false
		for i, f := range p.Funcs {
			if r.wild[i] && named[i] && !r.open {
				r.open, again = true, true
			}
			if r.wild[i] && cleans[i] && quiet {
				quiet, again = false, true
			}
			if !r.wild[i] && (!quiet && loud[i] || r.calls(f)) {
				r.wild[i], again = true, true
			}
		}
	}
	twice := r.crowded(p, named, cleans)
	for i := range near {
		near[i] = near[i] || r.wild[i] || twice[i]
	}
	return near
}

// crowded returns the functions that are given two things or more which lead to storage, by a wild
// function or by another that is returned. named has the functions that a function value or a method
// table may hold, and cleans the cleanup methods.
func (r reach) crowded(p mir.Program, named, cleans []bool) []bool {
	out := make([]bool, len(p.Funcs))
	two := make([]bool, len(p.Funcs))
	next := []int32{} // the functions to look through: the wild ones, and those that are returned
	mark := func(at int32) {
		if two[at] && !out[at] && !r.wild[at] {
			out[at] = true
			next = append(next, at)
		}
	}
	// A package variable stays as it is once `main` runs. Before that, a wild function may lend a part
	// of one, and nobody says so to a function that knows it by its name.
	early := false
	for _, at := range p.Start {
		early = early || r.wild[at]
	}
	for i, f := range p.Funcs {
		n := things(p, f)
		two[i] = n > 1 || n > 0 && early && global(f)
		if r.wild[i] {
			next = append(next, int32(i))
		}
	}
	for i, f := range p.Funcs {
		if f.Called || cleans[i] || early && global(f) {
			mark(int32(i)) // by C, where any value ends, or by whoever was lent the part
		}
	}
	values := false // whether one of them calls a function value or a method of an interface value
	for at := 0; at < len(next); at++ {
		for _, b := range p.Funcs[next[at]].Blocks {
			for _, s := range b.Stmts {
				if s.NamesFunc() {
					mark(s.Func)
				}
			}
			switch b.Term.Kind {
			case mir.TermCall:
				mark(b.Term.Func)
			case mir.TermCallMethod, mir.TermCallValue:
				if !values {
					values = true
					for i := range named {
						if named[i] {
							mark(int32(i))
						}
					}
				}
			}
		}
	}
	return out
}

// things counts what a function is given that leads to storage: what is lent to it, and what it takes
// over that owns something elsewhere. A value that may hold borrows counts for two of them. What a
// copied value shares with others is never written, so it does not count.
func things(p mir.Program, f mir.Func) int {
	n := 0
	for _, at := range f.Params {
		l := f.Locals[at]
		if l.Ref || l.Dependent || !p.Types.IsCopy(l.Type) {
			n++
		}
		if p.Types.HoldsBorrow(l.Type) {
			n += 2
		}
	}
	return n
}

// global reports whether a function names a package variable.
func global(f mir.Func) bool {
	is := func(places []mir.Place) bool {
		for _, at := range places {
			if at.Global {
				return true
			}
		}
		return false
	}
	for _, b := range f.Blocks {
		for _, s := range b.Stmts {
			if is(mir.ReadBy(s)) || is([]mir.Place{s.Dest, s.Base}) {
				return true
			}
		}
		if is(mir.ReadByTerm(b.Term)) || is(b.Term.Dests) {
			return true
		}
	}
	return false
}

// A reach says which functions are wild, and in open whether a function value or a method of an
// interface value may stand for one.
type reach struct {
	wild []bool
	open bool
}

// held reports whether a function belongs to a package that comes with cb.
func held(p mir.Program, f mir.Func) bool {
	return f.Pkg >= 0 && int(f.Pkg) < len(p.Packages) && p.Packages[f.Pkg].Held
}

// raw reports whether a function itself has a raw pointer in its hands: in a local, or in a part of
// something else that it names. Two that cb makes by itself are none: the parameter by which a function
// that calls `recover` finds the panic, and the addresses that `same` compares.
func raw(p mir.Program, f mir.Func) bool {
	if f.Extern != "" {
		return false // C comes to nothing of the program but by an address that one of its functions had
	}
	compared := compares(p, f)
	for i, l := range f.Locals {
		if p.Types.IsRaw(l.Type) && !compared[i] && !(f.Recovers && len(f.Params) > 0 && f.Params[len(f.Params)-1] == int32(i)) {
			return true
		}
	}
	is := func(places []mir.Place) bool {
		for _, at := range places {
			if (at.Global || len(at.Proj) > 0) && p.Types.IsRaw(mir.PlaceType(p, f, at)) {
				return true
			}
		}
		return false
	}
	for _, b := range f.Blocks {
		for _, s := range b.Stmts {
			if s.Crosses() || is(mir.ReadBy(s)) || is([]mir.Place{s.Dest, s.Base}) {
				return true
			}
		}
		if is(mir.ReadByTerm(b.Term)) || is(b.Term.Dests) {
			return true
		}
	}
	return false
}

// compares returns the locals of a function that hold the address of what a shared value leads to, and
// are only compared with each other: what `same(a, b)` makes.
func compares(p mir.Program, f mir.Func) []bool {
	out := make([]bool, len(f.Locals))
	for i, l := range f.Locals {
		out[i] = l.Kind == mir.LocalTemp && p.Types.IsRaw(l.Type)
	}
	if !some(out) {
		return out
	}
	not := func(places []mir.Place) {
		for _, at := range places {
			if !at.Global {
				out[at.Root] = false
			}
		}
	}
	for _, b := range f.Blocks {
		for _, s := range b.Stmts {
			if s.Kind == mir.StmtEnd {
				continue
			}
			if s.Kind != mir.StmtAssign || s.Rv != mir.RvBinary || s.Op != mir.OpEq && s.Op != mir.OpNe {
				not(mir.ReadBy(s))
			}
			last := len(s.Base.Proj) - 1
			if s.Kind != mir.StmtAssign || s.Rv != mir.RvAddr || last < 0 || s.Base.Proj[last].Kind != mir.ProjShared {
				not([]mir.Place{s.Dest, s.Base})
			}
		}
		not(mir.ReadByTerm(b.Term))
		not(b.Term.Dests)
	}
	return out
}

// ends reports whether a value may end in a function that has a cleanup method: one that a local of
// it leads to, or a package variable that it names.
func ends(p mir.Program, f mir.Func) bool {
	for _, l := range f.Locals {
		if !p.Types.EndsQuietly(l.Type) {
			return true
		}
	}
	is := func(at mir.Place) bool {
		return at.Global && !p.Types.EndsQuietly(mir.PlaceType(p, f, mir.Place{Global: true, Root: at.Root}))
	}
	for _, b := range f.Blocks {
		for _, s := range b.Stmts {
			if is(s.Dest) || is(s.Base) {
				return true
			}
		}
		for _, at := range b.Term.Dests {
			if is(at) {
				return true
			}
		}
	}
	return false
}

// waits reports whether a function itself lets another goroutine go on, or waits for one.
func waits(f mir.Func) bool {
	for _, b := range f.Blocks {
		for _, s := range b.Stmts {
			if meets(s) {
				return true
			}
		}
	}
	return false
}

// meets reports whether a statement is one by which goroutines wait for each other.
func meets(s mir.Stmt) bool {
	if s.Kind != mir.StmtAssign {
		return false
	}
	switch s.Rv {
	case mir.RvSend, mir.RvReceive, mir.RvSelect, mir.RvSent, mir.RvReceived, mir.RvClose, mir.RvAtomic:
		return true
	}
	return false
}

// calls reports whether a function calls a wild one, or puts off a call of one.
func (r reach) calls(f mir.Func) bool {
	for _, b := range f.Blocks {
		for _, s := range b.Stmts {
			if s.Kind == mir.StmtAssign && s.Rv == mir.RvDefer && r.wild[s.Func] {
				return true
			}
		}
		if r.called(b.Term) {
			return true
		}
	}
	return false
}

// called reports whether a terminator calls a wild function.
func (r reach) called(t mir.Term) bool {
	switch t.Kind {
	case mir.TermCall:
		return r.wild[t.Func]
	case mir.TermCallMethod, mir.TermCallValue:
		return r.open
	}
	return false
}
