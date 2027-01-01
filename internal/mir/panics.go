package mir

import (
	"strings"

	"github.com/comeback-lang/comeback/internal/types"
)

// What a panic may do with a function. The emitter asks, to write a call that a panic
// can come out of in another way than one it cannot, and the package `runtime` is held to
// it where a panic must not come out. Nothing else asks: to the ownership checker and the
// passes after it every call may panic, so no program is accepted or refused because of
// what the body of a function it calls holds today.

// Panics says what a panic may do with each function of a program, by its index.
type Panics struct {
	// Leaves is set where a panic may come out of the function: it holds a check, a
	// `panic` or a comparison of interface values, it calls through a function value or
	// an interface, it runs a deferred call or calls a function of which that is true,
	// or it is a function of C that unwinds.
	Leaves []bool
	// Crosses is set where the search for the frame that stops a panic may pass a frame
	// of the function: a panic may come out of it, or it frees a value whose cleanup
	// method the search may pass. A panic never comes out of a cleanup method, which is
	// a fatal error, and the trace of that error goes on through the frames that freed
	// the value. The same holds for a function that C calls: a panic that would leave it
	// is a fatal error, and the trace goes on through whoever called a function of C. And
	// where C calls functions of the program, one of C++ may send an exception through them.
	Crosses []bool
	// Why says what makes Leaves hold, for the message when a function of the package
	// `runtime` that may not panic can.
	Why []string
}

// PanicsOf finds what a panic may do with the functions of a program. It is asked after
// drop elaboration, when every free is written.
func PanicsOf(p Program) Panics {
	out := Panics{Leaves: make([]bool, len(p.Funcs)), Crosses: make([]bool, len(p.Funcs)), Why: make([]string, len(p.Funcs))}
	// callers has the functions that call a function, by their indices, and frees the
	// types of the values a function frees, each once.
	callers := make([][]int32, len(p.Funcs))
	frees := make([][]types.Type, len(p.Funcs))
	pending := []int32{}
	for i, f := range p.Funcs {
		leaves := func(why string) {
			if !out.Leaves[i] {
				out.Leaves[i] = true
				out.Why[i] = why
				pending = append(pending, int32(i))
			}
		}
		if f.Unwinds {
			leaves("unwinds")
		}
		calls := map[int32]bool{}
		call := func(to int32) {
			if !calls[to] {
				calls[to] = true
				callers[to] = append(callers[to], int32(i))
			}
		}
		freed := map[types.Type]bool{}
		free := func(t types.Type) {
			if p.Types.NeedsDrop(t) && !freed[t] {
				freed[t] = true
				frees[i] = append(frees[i], t)
			}
		}
		for _, b := range f.Blocks {
			for _, s := range b.Stmts {
				switch {
				case s.Kind == StmtDrop && !s.Flag, s.Kind == StmtDelete, s.Kind == StmtClear:
					free(PlaceType(p, f, s.Base))
				case s.Kind != StmtAssign:
				case s.Rv == RvDefer:
					if !f.Loop {
						call(s.Func) // what the body of a loop puts off runs in the function around the loop
					}
				case s.Rv == RvMapEntry, s.Rv == RvMapTake, s.Rv == RvWindow && s.Flag:
					// What a key that is there already, an entry that is taken or
					// given another value, and the elements past a cut leave over.
					free(PlaceType(p, f, s.Base))
				}
				if s.Kind == StmtAssign && s.Drops {
					free(PlaceType(p, f, s.Dest))
				}
			}
			switch b.Term.Kind {
			case TermCall:
				call(b.Term.Func)
			case TermAssert:
				// Whether a deferred call panics is read from the calls themselves.
				if b.Term.Panic != PanicDeferred && b.Term.MayPanic() {
					leaves("checks " + checked(b.Term.Panic))
				}
			case TermPanic:
				leaves("calls `panic`")
			case TermCompare:
				leaves("compares interface values")
			case TermCallMethod:
				leaves("calls a method through an interface")
			case TermCallValue:
				leaves("calls a function value")
			}
		}
	}
	for next := 0; next < len(pending); next++ {
		at := pending[next]
		for _, caller := range callers[at] {
			if !out.Leaves[caller] {
				out.Leaves[caller] = true
				out.Why[caller] = "calls " + p.Funcs[at].Name + ", which " + out.Why[at]
				pending = append(pending, caller)
			}
		}
	}

	// The search may pass whatever a panic may come out of. A cleanup method it may pass
	// adds the functions that free a value with that method, and whoever calls those.
	pending = []int32{}
	crosses := func(i int32) {
		if !out.Crosses[i] {
			out.Crosses[i] = true
			pending = append(pending, i)
		}
	}
	for i, f := range p.Funcs {
		if out.Leaves[i] {
			crosses(int32(i))
		}
		for _, b := range f.Blocks {
			if b.Term.Kind == TermTrap || b.Term.Kind == TermReturn && f.NoReturn {
				// No panic, but a fatal error whose trace is made by the same search.
				crosses(int32(i))
			}
		}
	}
	if len(CalledByC(p)) > 0 {
		// Which function of C calls one of the program nobody can say, so any may.
		for i, f := range p.Funcs {
			if InC(p, f) {
				crosses(int32(i))
			}
		}
	}
	for next := 0; ; {
		for ; next < len(pending); next++ {
			for _, caller := range callers[pending[next]] {
				crosses(caller)
			}
		}
		seen := Cleanups(p, out)
		for i := range p.Funcs {
			for _, t := range frees[i] {
				if !out.Crosses[i] && seen.Crossed(p, t) {
					crosses(int32(i))
				}
			}
		}
		if next == len(pending) {
			return out
		}
	}
}

// Crossing says of the types of a program whether freeing a value runs a cleanup method
// that the search for the frame that stops a panic may pass.
type Crossing struct {
	crossed []bool // of each type by itself: its own cleanup method
	// any is set when one type of the program has such a method. An interface value and
	// a function value may hold a value of any type.
	any bool
}

// Cleanups reads what PanicsOf has found so far of the cleanup methods of a program.
func Cleanups(p Program, found Panics) Crossing {
	out := Crossing{crossed: make([]bool, p.Types.NumTypes())}
	for t := 1; t < p.Types.NumTypes(); t++ {
		if !p.Types.HasCleanup(types.Type(t)) {
			continue
		}
		sel := p.Types.Lookup(types.Type(t), types.Cleanup)
		if sel.Kind == types.MethodSel && sel.Method.Func >= 0 && found.Crosses[sel.Method.Func] {
			out.crossed[t] = true
			out.any = true
		}
	}
	return out
}

// Crossed reports whether the search may pass the code that frees a value of a type.
func (c Crossing) Crossed(p Program, t types.Type) bool {
	return c.any && c.holds(p, t, map[types.Type]bool{})
}

func (c Crossing) holds(p Program, t types.Type, seen map[types.Type]bool) bool {
	if t == types.Invalid || seen[t] || !p.Types.NeedsDrop(t) {
		return false
	}
	seen[t] = true
	if c.crossed[t] {
		return true
	}
	u := p.Types.Stored(t)
	switch p.Types.Kind(u) {
	case types.KindFunc:
		return true
	case types.KindSlice, types.KindPointer, types.KindShared, types.KindChan, types.KindArray:
		// The last owner of a shared value frees it, and any owner may be the last. The
		// last handle of a channel frees the values that wait there.
		return c.holds(p, p.Types.Elem(u), seen)
	case types.KindMap:
		return c.holds(p, p.Types.Key(u), seen) || c.holds(p, p.Types.Elem(u), seen)
	case types.KindStruct:
		for i := 0; i < p.Types.NumFields(u); i++ {
			if c.holds(p, p.Types.Field(u, i).Type, seen) {
				return true
			}
		}
	case types.KindTuple:
		for i := 0; i < p.Types.Count(u); i++ {
			if c.holds(p, p.Types.At(u, i), seen) {
				return true
			}
		}
	case types.KindOptional, types.KindResult, types.KindInterface:
		if p.Types.IsDynamic(u) {
			return true
		}
		for alt := 0; alt < Alternatives(p.Types, u); alt++ {
			if c.holds(p, Holds(p.Types, u, alt), seen) {
				return true
			}
		}
	}
	return false
}

// checked says what a check looks at.
func checked(kind PanicKind) string {
	switch kind {
	case PanicIndex:
		return "an index"
	case PanicSliceHigh, PanicSliceLow:
		return "a bound"
	case PanicDivide:
		return "a divisor"
	case PanicShift:
		return "a shift count"
	case PanicMakeLen, PanicMakeCap:
		return "the size of a new slice"
	case PanicHash:
		return "a key"
	case PanicMakeChan:
		return "the size of a new channel"
	case PanicSend, PanicClose:
		return "whether a channel is closed"
	case PanicInjected:
		return "whether its turn has come"
	}
	return "something"
}

// Promised returns, for every function that promises that no panic comes out of it and
// cannot keep the promise, its name and why: a mistake in the package `runtime`, which is
// the one that may promise it.
func Promised(p Program, found Panics) []string {
	broken := []string{}
	for i, f := range p.Funcs {
		if f.NoPanic && found.Leaves[i] {
			broken = append(broken, strings.Join([]string{f.Name, found.Why[i]}, " "))
		}
	}
	return broken
}
