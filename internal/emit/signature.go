package emit

import (
	"strings"

	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/types"
)

// How a function is called is said here, and nowhere else. The definition of a function, a call that
// names it, the function behind a function value, the one in a method table, the one that runs a
// deferred call, and the entry of the program each ask for the signature, since LLVM does not notice
// where a call and the function that it reaches do not agree (see agree.go).
//
// A value goes to a function as itself, or as the address of a copy that whoever calls has made for it,
// or as the address of the place where it lies. What a function returns goes to addresses, which stand
// behind the parameters.

type manner int

const (
	asValue manner = iota // the value itself
	byCopy                // the address of a copy, which is the function's own
	byPlace               // the address of the place where the value lies
)

// A passed is how one value goes to a function, and the type that LLVM knows of it.
type passed struct {
	how manner
	ty  string
}

type signature struct {
	params  []passed
	results int
}

// goesAs returns how a value of a type goes to a function. place says that the function is given the
// place where it lies.
func (e *emitter) goesAs(t types.Type, place bool) passed {
	switch {
	case place:
		return passed{how: byPlace, ty: "ptr"}
	case e.inMemory(t):
		return passed{how: byCopy, ty: "ptr"}
	}
	return passed{how: asValue, ty: e.ty(t)}
}

// signature returns how a function of the program is called.
func (e *emitter) signature(f mir.Func) signature {
	s := signature{results: len(f.Results)}
	for _, local := range f.Params {
		s.params = append(s.params, e.goesAs(f.Locals[local].Type, f.Locals[local].Ref))
	}
	return s
}

// signatureOf returns how a function is called that a function type or a method of an interface stands
// for: without the environment and without the receiver.
func (e *emitter) signatureOf(t types.Type) signature {
	T := e.p.Types
	s := signature{results: T.Count(T.Results(t))}
	for i := range T.Count(t) {
		pass := mir.PassAt(T, t, i)
		s.params = append(s.params, e.goesAs(T.At(t, i), pass == mir.PassInout || pass == mir.PassRef))
	}
	return s
}

// standsFor reports whether a function is called, behind its first parameters, as a value of a function
// type is, or a method of an interface. Those are the captures and the receiver. A call through a pointer
// names no function that the call could be compared with.
func (e *emitter) standsFor(f mir.Func, first int, t types.Type) bool {
	has, asked := e.signature(f), e.signatureOf(t)
	count := len(has.params) - first
	if f.Recovers {
		count-- // the panic, of which a function value has none
	}
	if has.results != asked.results || count != len(asked.params) {
		return false
	}
	for i, p := range asked.params {
		if has.params[first+i] != p {
			return false
		}
	}
	return true
}

// A calling is what the emitter writes of a call: what stands in front of it, and the call itself.
type calling struct {
	into string
	text string
}

// calls writes the call of a function with a signature: name is what is called, args are its arguments
// with their types, and dests the addresses of the places for the results.
func (s signature) calls(name string, args []string, dests []string) calling {
	if len(dests) != s.results {
		broken("a call of " + name + " with another number of results than the function has")
	}
	list := []string{}
	list = append(list, args...)
	for _, d := range dests {
		list = append(list, "ptr "+d)
	}
	return calling{text: "void " + name + "(" + strings.Join(list, ", ") + ")"}
}

// alone returns the call of a function without parameters, whose results go to the addresses dests. One
// that calls `recover` is told of no panic, since only a deferred call has one.
func (e *emitter) alone(at int32, dests []string) string {
	args := []string{}
	if e.p.Funcs[at].Recovers {
		args = append(args, "ptr null")
	}
	return e.signature(e.p.Funcs[at]).calls(e.symbol(at), args, dests).text
}
