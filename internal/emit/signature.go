package emit

import (
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/types"
)

// How a function is called is said here, and nowhere else. The definition of a function, a call that
// names it, the function behind a function value, the one in a method table, the one that runs a
// deferred call, and the entry of the program each ask for the signature, since LLVM does not notice
// where a call and the function that it reaches do not agree (see agree.go).
//
// A small value goes to a function as itself, also one that the emitter keeps in memory, as a struct or
// an optional: LLVM takes it apart into registers. A larger one goes as the address of a copy that
// whoever calls has made for it, or as the address of the place where it lies. What a function returns
// comes back as a value where all its results together are small, and whoever calls stores it. Otherwise
// the function is given the addresses of the places for them, which stand behind the parameters.

// inRegisters is the largest size of what goes to a function, or comes back, as a value. It holds an
// `int ! error`, the result that most functions have which can fail. LLVM knows how many registers a
// target has, and makes an address of its own where they are too few.
const inRegisters = 24

// inPieces is the largest number of scalars that such a value may have. LLVM passes each by itself, so an
// array of 16 bytes would be 16 parameters, most of them in memory. An amd64 has six registers for them.
const inPieces = 6

type manner int

const (
	asValue manner = iota // the value itself
	byCopy                // the address of a copy, which is the function's own
	byPlace               // the address of the place where the value lies, which the function does not own
)

// A passed is how one value goes to a function, and the type that LLVM knows of it.
type passed struct {
	how manner
	ty  string
}

type signature struct {
	params  []passed
	results []string // the type of each result
	back    string   // the type of what the function returns, or nothing where it is given addresses
}

// goesAs returns how a value of a type goes to a function. What is lent for reading does not change until
// the function has returned, so a large value is not copied for that. One that holds a cell never is: what
// the function writes through the cell is written in the value of whoever calls, and what another writes
// there meanwhile is seen by the function.
func (e *emitter) goesAs(t types.Type, pass mir.PassKind) passed {
	switch {
	case pass == mir.PassInout || pass == mir.PassRef:
		return passed{how: byPlace, ty: "ptr"}
	case !e.inMemory(t) || e.small(t):
		return passed{how: asValue, ty: e.ty(t)}
	case pass == mir.PassLend:
		return passed{how: byPlace, ty: "ptr"}
	}
	return passed{how: byCopy, ty: "ptr"}
}

// small reports whether a value of a type that is kept in memory goes to a function as itself. One that
// holds a cell stays in its place, and one without a size has nothing that could go.
func (e *emitter) small(t types.Type) bool {
	size := e.p.Types.Size(t, e.layout)
	return size > 0 && size <= inRegisters && e.scalars(t) <= inPieces && !e.p.Types.HoldsCell(t)
}

// from returns the argument for a value that lies at an address, which is the function's own where it
// goes there by its address.
func (e *emitter) from(p passed, at string) string {
	if p.how == asValue {
		return p.ty + " " + e.def("load "+p.ty+", ptr "+at)
	}
	return "ptr " + at
}

// scalars returns how many numbers and addresses LLVM takes a small value apart into.
func (e *emitter) scalars(t types.Type) int64 {
	T := e.p.Types
	u := T.Stored(t)
	switch T.Kind(u) {
	case types.KindString, types.KindSlice:
		return 3
	case types.KindFunc:
		return 2
	case types.KindNoCopy:
		return 0
	case types.KindBorrow:
		if T.HoldsBits(u) {
			return e.scalars(T.Elem(u))
		}
	case types.KindArray:
		return T.Len(u) * e.scalars(T.Elem(u))
	case types.KindStruct:
		n := int64(0)
		for i := 0; i < T.NumFields(u); i++ {
			n += e.scalars(T.Field(u, i).Type)
		}
		return n
	case types.KindOptional, types.KindResult, types.KindInterface:
		switch {
		case T.IsDynamic(u):
			return 2
		case e.dense(u):
			return e.scalars(T.Elem(u))
		case T.Kind(u) == types.KindOptional:
			return 1 + e.scalars(T.Elem(u))
		}
		size, align := T.Payload(u, e.layout)
		return 1 + size/align
	}
	return 1
}

// comesBack returns the types of the results of a function, and the type of the value that it returns,
// which is a struct of LLVM for several results, or nothing where the results go to addresses. A value
// that holds a cell stays in one place, as it does where it is passed.
func (e *emitter) comesBack(results []types.Type) ([]string, string) {
	list, size, pieces, small := []string{}, int64(0), int64(0), true
	for _, t := range results {
		list = append(list, e.ty(t))
		size += e.p.Types.Size(t, e.layout)
		small = small && !e.p.Types.HoldsCell(t)
		if size <= inRegisters {
			pieces += e.scalars(t)
		}
	}
	switch {
	case !small || size == 0 || size > inRegisters || pieces > inPieces:
		return list, ""
	case len(list) == 1:
		return list, list[0]
	}
	return list, "{ " + strings.Join(list, ", ") + " }"
}

// signature returns how a function of the program is called.
func (e *emitter) signature(f mir.Func) signature {
	s, results := signature{}, []types.Type{}
	for _, local := range f.Params {
		s.params = append(s.params, e.goesAs(f.Locals[local].Type, mir.PassOf(e.p.Types, f.Locals[local])))
	}
	for _, local := range f.Results {
		results = append(results, f.Locals[local].Type)
	}
	s.results, s.back = e.comesBack(results)
	return s
}

// signatureOf returns how a function is called that a function type or a method of an interface stands
// for: without the environment and without the receiver.
func (e *emitter) signatureOf(t types.Type) signature {
	T := e.p.Types
	s, results := signature{}, []types.Type{}
	for i := range T.Count(T.Results(t)) {
		results = append(results, T.At(T.Results(t), i))
	}
	s.results, s.back = e.comesBack(results)
	for i := range T.Count(t) {
		s.params = append(s.params, e.goesAs(T.At(t, i), mir.PassAt(T, t, i)))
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
	if has.back != asked.back || len(has.results) != len(asked.results) || count != len(asked.params) {
		return false
	}
	for i, ty := range asked.results {
		if has.results[i] != ty {
			return false
		}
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
	into  string
	text  string
	value string // what the call returns, or nothing
	sig   signature
	dests []string
}

// calls writes the call of a function with a signature: name is what is called, args are its arguments
// with their types, and dests the addresses of the places for the results. lands has to follow behind
// the call.
func (e *emitter) calls(s signature, name string, args []string, dests []string) calling {
	if len(dests) != len(s.results) {
		broken("a call of " + name + " with another number of results than the function has")
	}
	c := calling{sig: s, dests: dests}
	if s.back != "" {
		c.value = e.tmp()
		c.into, c.text = c.value+" = ", s.back+" "+name+"("+strings.Join(args, ", ")+")"
		return c
	}
	list := []string{}
	list = append(list, args...)
	for _, d := range dests {
		list = append(list, "ptr "+d)
	}
	c.text = "void " + name + "(" + strings.Join(list, ", ") + ")"
	return c
}

// lands stores what a call returned in the places for the results.
func (e *emitter) lands(c calling) {
	if c.value == "" {
		return
	}
	if len(c.dests) == 1 {
		e.line("store " + c.sig.back + " " + c.value + ", ptr " + c.dests[0])
		return
	}
	for i, d := range c.dests {
		e.line("store " + c.sig.results[i] + " " + e.def("extractvalue "+c.sig.back+" "+c.value+", "+strconv.Itoa(i)) + ", ptr " + d)
	}
}

// handsOn ends a function that has the signature of the one it has called with what that returned.
func (e *emitter) handsOn(c calling) {
	if c.value == "" {
		e.line("ret void")
		return
	}
	e.line("ret " + c.sig.back + " " + c.value)
}

// returns ends the function under construction, whose results are in their slots.
func (e *emitter) returns() {
	s := e.signature(e.f)
	switch {
	case s.back == "":
		e.line("ret void")
	case len(s.results) == 1:
		e.line("ret " + s.back + " " + e.def("load "+s.back+", ptr "+e.addr[e.f.Results[0]]))
	default:
		all := "poison"
		for i, ty := range s.results {
			all = e.def("insertvalue " + s.back + " " + all + ", " + ty + " " + e.def("load "+ty+", ptr "+e.addr[e.f.Results[i]]) + ", " + strconv.Itoa(i))
		}
		e.line("ret " + s.back + " " + all)
	}
}

// resultsAt returns the parameters and the names that a function has for the places of its results.
func (s signature) resultsAt() ([]string, []string) {
	params, dests := []string{}, []string{}
	for i := range s.results {
		at := "%r" + strconv.Itoa(i)
		if s.back == "" {
			params = append(params, "ptr "+at)
		}
		dests = append(dests, at)
	}
	return params, dests
}

// supports writes the call of a function of the package `runtime` that has a result, which goes to an
// address.
func (e *emitter) supports(name string, args []string, dest string) {
	c := e.calls(e.signature(e.p.Funcs[e.flight.at[name]]), e.runtime(name), args, []string{dest})
	e.line(c.into + "call " + c.text)
	e.lands(c)
}

// alone returns the call of a function without parameters, whose results go to the addresses dests. One
// that calls `recover` is told of no panic, since only a deferred call has one.
func (e *emitter) alone(at int32, dests []string) calling {
	args := []string{}
	if e.p.Funcs[at].Recovers {
		args = append(args, "ptr null")
	}
	return e.calls(e.signature(e.p.Funcs[at]), e.symbol(at), args, dests)
}
