package mir

import (
	"strings"

	"github.com/comeback-lang/comeback/internal/types"
)

// CalledByC returns the functions of the program that C may call, by their places in Funcs: those with
// a name for C, and those whose address the program takes.
func CalledByC(p Program) []int32 {
	given := make([]bool, len(p.Funcs))
	for _, f := range p.Funcs {
		for _, b := range f.Blocks {
			for _, s := range b.Stmts {
				if s.Kind == StmtAssign && s.Rv == RvCode && int(s.Func) >= 0 && int(s.Func) < len(given) {
					given[s.Func] = true
				}
			}
		}
	}
	list := []int32{}
	for i, f := range p.Funcs {
		if f.Called && (given[i] || f.Symbol != "") {
			list = append(list, int32(i))
		}
	}
	return list
}

// TakenByC returns the parameters of a function that a caller in C knows of: all but the one for the panic that the
// function could recover, of which C has none.
func (f Func) TakenByC() []int32 {
	list := []int32{}
	for i, param := range f.Params {
		if !f.Recovers || i < len(f.Params)-1 {
			list = append(list, param)
		}
	}
	return list
}

// MayCome says of each function of the program that C may call whether it may come to one that is declared for the routine
// named, itself or through what it calls. It says so of every one that calls a function value, which may be any.
func MayCome(p Program, routine string) []bool {
	may, to := make([]bool, len(p.Funcs)), -1
	for i, f := range p.Funcs {
		if f.Extern == routine {
			to = i
		}
	}
	if to < 0 {
		return may
	}
	runs := p.whatRuns()
	for _, at := range CalledByC(p) {
		for i, is := range runs.from([]int32{at}, true) {
			may[at] = may[at] || is && (i == to || p.Funcs[i].callsValue())
		}
	}
	return may
}

// callsValue reports whether a function calls what a variable holds.
func (f Func) callsValue() bool {
	for _, b := range f.Blocks {
		if b.Term.Kind == TermCallValue {
			return true
		}
	}
	return false
}

// A Stage is a place that the program comes to while it begins: a statement that has given a package
// variable its value, or, with a Block below 0, the end of a function of Start.
type Stage struct {
	Func  int32
	Block int32
	Stmt  int32
}

// Awaited says what the functions that C may call wait for while the program begins.
type Awaited struct {
	// Stages has the places that one of them waits for, in the order in which the program comes to them.
	Stages []Stage
	// For has, by function, how many of the stages have to be done before C calls it: with the last of them each package
	// variable that it uses, itself or through what it calls, has its value. It is 0 for one that waits for nothing.
	For []int32
}

// Awaits finds that for a program.
//
// The checker puts the variables of a package in order by the names that each value uses. A function whose address is
// taken is used by the one that takes it, so what it uses in its own package, and in those that this one
// imports, has its value before C knows the function: it waits for none of these. A function that has a name for C may
// be called as soon as any function of C is, and so may one whose address it gives away.
func Awaits(p Program) Awaited {
	out := Awaited{Stages: []Stage{}, For: make([]int32, len(p.Funcs))}
	called := CalledByC(p)
	if len(called) == 0 {
		return out
	}
	stages, by := p.givesValues()
	runs := p.whatRuns()
	named := []int32{}
	for _, at := range called {
		if p.Funcs[at].Symbol != "" {
			named = append(named, at)
		}
	}
	early := runs.from(named, true)
	last := make([]int32, len(p.Funcs)) // for each function, the last stage that it waits for
	needed := make([]bool, len(stages)+1)
	for _, at := range called {
		reached := runs.from([]int32{at}, false)
		for i, is := range reached {
			if !is {
				continue
			}
			p.Funcs[i].globals(func(g int32) {
				if int(g) < len(by) && by[g] > last[at] && (early[at] || p.Funcs[stages[by[g]-1].Func].Pkg > p.Funcs[at].Pkg) {
					last[at] = by[g]
				}
			})
		}
		needed[last[at]] = true
	}
	number := make([]int32, len(stages)+1)
	for i, stage := range stages {
		if needed[i+1] {
			out.Stages = append(out.Stages, stage)
			number[i+1] = int32(len(out.Stages))
		}
	}
	for _, at := range called {
		out.For[at] = number[last[at]]
	}
	return out
}

// initializes is what the name of the function ends with that gives the variables of a package their values.
const initializes = ".$init"

// givesValues returns the stages at which the package variables have their values, one after the other, and by package
// variable the number of the stage, counted from 1. That is 0 where the zero value is all it is given.
//
// A value is stored by one statement as a rule. Where it is not, the variable counts as given at the end of the
// function.
func (p Program) givesValues() ([]Stage, []int32) {
	stages, by := []Stage{}, make([]int32, len(p.Globals))
	for _, start := range p.Start {
		f := p.Funcs[start]
		if !strings.HasSuffix(f.Name, initializes) {
			continue
		}
		stores := make([]int, len(p.Globals))
		stored := func(place Place, n int) {
			if place.Global && int(place.Root) < len(stores) {
				stores[place.Root] += n
			}
		}
		for i, part := range p.Funcs {
			each := 1
			if int32(i) != start {
				if part.Part != f.Name {
					continue
				}
				each = 2 // a part that is a function of its own is at no known place
			}
			for _, b := range part.Blocks {
				for _, s := range b.Stmts {
					stored(s.Dest, each)
				}
				for _, d := range b.Term.Dests {
					stored(d, 2)
				}
			}
		}
		for _, at := range f.forward() {
			for i, s := range f.Blocks[at].Stmts {
				if g := s.Dest.Root; s.Kind == StmtAssign && s.Fresh && s.Dest.Global && len(s.Dest.Proj) == 0 && int(g) < len(stores) && stores[g] == 1 {
					stages = append(stages, Stage{Func: start, Block: at, Stmt: int32(i)})
					by[g] = int32(len(stages))
				}
			}
		}
		late := false
		for g, n := range stores {
			if n > 0 && by[g] == 0 {
				by[g] = int32(len(stages)) + 1
				late = true
			}
		}
		if late {
			stages = append(stages, Stage{Func: start, Block: -1})
		}
	}
	return stages, by
}

// forward returns the blocks that a function comes to where nothing panics, each behind all of those that are
// on every way to it.
func (f Func) forward() []int32 {
	seen := make([]bool, len(f.Blocks))
	left := []int32{} // the blocks whose followers are all left, the last one first
	type way struct {
		block int32
		next  []int32
		gone  int // how many of next have been looked at
	}
	open, depth := make([]way, len(f.Blocks)), 1 // the way to the block that is looked at, which has each once
	open[0] = way{block: 0, next: f.Blocks[0].Term.successors()}
	seen[0] = true
	for depth > 0 {
		at := open[depth-1]
		if at.gone == len(at.next) {
			left = append(left, at.block)
			depth--
			continue
		}
		open[depth-1].gone++
		if to := at.next[at.gone]; !seen[to] {
			seen[to] = true
			open[depth] = way{block: to, next: f.Blocks[to].Term.successors()}
			depth++
		}
	}
	out := make([]int32, len(left))
	for i, at := range left {
		out[len(left)-1-i] = at
	}
	return out
}

// globals visits each package variable that a function names, as often as it does.
func (f Func) globals(visit func(g int32)) {
	place := func(at Place) {
		if at.Global {
			visit(at.Root)
		}
	}
	for _, b := range f.Blocks {
		for _, s := range b.Stmts {
			place(s.Dest)
			place(s.Base)
			place(s.A.Place)
			place(s.B.Place)
			for _, arg := range s.Args {
				place(arg.Place)
			}
		}
		place(b.Term.A.Place)
		place(b.Term.X.Place)
		place(b.Term.Y.Place)
		for _, d := range b.Term.Dests {
			place(d)
		}
		for _, arg := range b.Term.Args {
			place(arg.Value.Place)
		}
	}
}

// running says which functions of a program may run while one does. No function that C may call in between is
// among them: that one waits for what it uses itself.
//
// Nor is what a function value runs that another function has made. A declaration counts what its literals name
// among what it uses itself, so there is no such value before the variables that it needs have theirs.
type running struct {
	p       Program
	cleanup []int32                // the cleanup methods
	behind  map[methodAt][]int32   // those that a call through an interface may run
	frees   map[types.Type][]int32 // the cleanup methods that may run where a value of the type is freed
}

// whatRuns prepares the search.
func (p Program) whatRuns() running {
	r := running{p: p, cleanup: []int32{}, behind: map[methodAt][]int32{}, frees: map[types.Type][]int32{}}
	for t := 1; t < p.Types.NumTypes(); t++ {
		if at := r.cleans(types.Type(t)); at >= 0 {
			r.cleanup = append(r.cleanup, at)
		}
	}
	return r
}

// cleans returns the cleanup method of a type, or -1.
func (r running) cleans(t types.Type) int32 {
	if r.p.Types.HasCleanup(t) {
		if sel := r.p.Types.Lookup(t, types.Cleanup); sel.Kind == types.MethodSel && int(sel.Method.Func) < len(r.p.Funcs) {
			return sel.Method.Func
		}
	}
	return -1
}

// from returns the functions that may run while one of those in starts does, these included. With addresses
// a function also counts whose address one of them gives away.
func (r running) from(starts []int32, addresses bool) []bool {
	reached, open := make([]bool, len(r.p.Funcs)), []int32{}
	reach := func(at int32) {
		if at >= 0 && int(at) < len(reached) && !reached[at] {
			reached[at] = true
			open = append(open, at)
		}
	}
	all := func(list []int32) {
		for _, at := range list {
			reach(at)
		}
	}
	all(starts)
	for next := 0; next < len(open); next++ {
		f := r.p.Funcs[open[next]]
		// Whatever it frees is in one of its locals before, in what one of them owns or stands for, or in a package variable.
		for _, l := range f.Locals {
			all(r.freed(l.Type))
		}
		f.globals(func(g int32) { all(r.freed(r.p.Globals[g].Type)) })
		for _, b := range f.Blocks {
			for _, s := range b.Stmts {
				if s.Kind == StmtAssign && (s.Rv == RvDefer || s.Rv == RvClosure || addresses && s.Rv == RvCode) {
					reach(s.Func)
				}
			}
			switch t := b.Term; t.Kind {
			case TermCall:
				reach(t.Func)
			case TermCallMethod:
				all(r.implementing(t))
			}
		}
	}
	return reached
}

// implementing returns the functions that a call through an interface may run.
func (r running) implementing(t Term) []int32 {
	at := methodAt{iface: types.Invalid, slot: t.Slot}
	if len(t.Args) > 0 {
		at.iface = t.Args[0].Value.Type
	}
	list, seen := r.behind[at]
	if !seen {
		funcs, known := Implementing(r.p, at.iface, at.slot)
		if !known {
			funcs = []int32{}
			for i := range r.p.Funcs {
				funcs = append(funcs, int32(i))
			}
		}
		list = funcs
		r.behind[at] = list
	}
	return list
}

// freed returns the cleanup methods that may run where a value of a type is freed.
func (r running) freed(t types.Type) []int32 {
	list, seen := r.frees[t]
	if !seen {
		found := []int32{}
		if !r.within(t, map[types.Type]bool{}, &found) {
			found = r.cleanup
		}
		list = found
		r.frees[t] = list
	}
	return list
}

// within adds the cleanup methods of what a value of a type owns, and returns false where the type does not say
// what that is: a function value, or a value behind an interface.
func (r running) within(t types.Type, seen map[types.Type]bool, found *[]int32) bool {
	T := r.p.Types
	if t == types.Invalid || seen[t] || !T.NeedsDrop(t) {
		return true
	}
	seen[t] = true
	if at := r.cleans(t); at >= 0 {
		*found = append(*found, at)
	}
	parts := []types.Type{}
	u := T.Stored(t)
	switch T.Kind(u) {
	case types.KindFunc:
		return false
	case types.KindSlice, types.KindPointer, types.KindShared, types.KindChan, types.KindArray:
		parts = append(parts, T.Elem(u))
	case types.KindMap:
		parts = append(parts, T.Key(u), T.Elem(u))
	case types.KindStruct:
		for i := 0; i < T.NumFields(u); i++ {
			parts = append(parts, T.Field(u, i).Type)
		}
	case types.KindTuple:
		for i := 0; i < T.Count(u); i++ {
			parts = append(parts, T.At(u, i))
		}
	case types.KindOptional, types.KindResult, types.KindInterface:
		if T.IsDynamic(u) {
			return false
		}
		for alt := 0; alt < Alternatives(T, u); alt++ {
			parts = append(parts, Holds(T, u, alt))
		}
	}
	for _, part := range parts {
		if !r.within(part, seen, found) {
			return false
		}
	}
	return true
}

// InC reports whether a function is one of C that may call a function of the program: it is declared
// with `extern` and has no body, or is what a `c.Func` points at. Those that the package `runtime`
// declares call none.
func InC(p Program, f Func) bool {
	return f.Extern != "" && !(int(f.Pkg) < len(p.Packages) && p.Packages[f.Pkg].Held)
}
