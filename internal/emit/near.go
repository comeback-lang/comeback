package emit

import (
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/types"
)

// A large value that is lent goes to a function by the address where it lies. LLVM does not know that
// nobody changes it meanwhile: it reads a field again after every store that a loop makes, and does not
// compute several elements at a time. So a function copies what its loops read of such a value, once, when
// it begins: the fields that are small, and up to a size the whole of what a loop reads through a borrow or
// lends to a function that LLVM merges into this one. A call that stays one is lent the place itself. So
// LLVM keeps the copies in registers, and leaves out what is not used.
//
// A place has one address. Where the program can look at that of a value of the type, or of a part of it
// (see mir.Addressed), nothing is lent and borrowed but the place itself, and a copy serves for reading
// fields alone. Otherwise a borrow that ends with the function may be one of the copy: what the function
// gives back a part of came by the place itself (mir.PassRef).

// lentOnce is the largest size of a value that is copied since a loop lends it to a call.
const lentOnce = 128

// A near is the copy of a part of a parameter: the parameter, the fields that lead to the part, its type
// and the address of the copy. lent is set where the copy may be lent in the place of the part.
type near struct {
	param int32
	way   []mir.Proj
	t     types.Type
	at    string
	lent  bool
}

// draws makes the copies for a parameter whose value lies elsewhere.
func (e *emitter) draws(param int32) {
	if len(e.loops) == 0 {
		e.loops = mir.InLoops(e.f)
	}
	ways, kinds := [][]mir.Proj{}, []types.Type{}
	mir.ReadInLoops(e.f, e.loops, param, e.merges, func(way []mir.Proj, lent bool) {
		for _, other := range ways {
			if leads(other, way) {
				return // it is found already, or lies in what is
			}
		}
		t := e.f.Locals[param].Type
		for _, step := range way {
			t = mir.Step(e.p.Types, t, step)
		}
		if e.small(t) || lent && e.inMemory(t) && e.p.Types.Size(t, e.layout) <= lentOnce && !e.p.Types.HoldsCell(t) && !e.lookedAt(t) {
			ways, kinds = append(ways, way), append(kinds, t)
		}
	})
	for i, way := range ways {
		within := false
		for _, other := range ways {
			within = within || len(other) < len(way) && leads(other, way) // found after the part of it
		}
		if within {
			continue
		}
		from := mir.Place{Root: param, Proj: way}
		at := e.room(kinds[i])
		e.put(at, mir.Copy(from, kinds[i]))
		e.nears = append(e.nears, near{param: param, way: way, t: kinds[i], at: at, lent: !e.lookedAt(kinds[i])})
	}
	e.head, e.body = append(e.head, e.body...), []string{}
}

// merges reports whether a terminator is a call that LLVM most likely puts the body of the function in the
// place of: a small one that does not call itself.
func (e *emitter) merges(t mir.Term) bool {
	if t.Kind != mir.TermCall || !e.p.Funcs[t.Func].Small {
		return false
	}
	for _, b := range e.p.Funcs[t.Func].Blocks {
		if b.Term.Kind == mir.TermCall && b.Term.Func == t.Func {
			return false
		}
	}
	return true
}

// lookedAt reports whether the program can look at the address of a value of a type, or of a part of it.
func (e *emitter) lookedAt(t types.Type) bool {
	is, known := e.watched[t]
	if !known {
		is = e.addressed.In(e.p.Types, t)
		e.watched[t] = is
	}
	return is
}

// leads reports whether a way to a field goes through the other, or is the same.
func leads(first []mir.Proj, way []mir.Proj) bool {
	if len(first) > len(way) {
		return false
	}
	for i, step := range first {
		if way[i].Kind != mir.ProjField || way[i].Field != step.Field {
			return false
		}
	}
	return true
}

// nearest returns the copy that holds the value of a place, or what leads to it, and whether there is one.
func (e *emitter) nearest(place mir.Place) (near, bool) {
	if !place.Global {
		for _, n := range e.nears {
			if n.param == place.Root && leads(n.way, place.Proj) {
				return n, true
			}
		}
	}
	return near{}, false
}

// leadsOn reports whether a place lies in what a field leads to, as an element of a slice does, and not in
// the value that has the field, as one of an array.
func (e *emitter) leadsOn(place mir.Place) bool {
	n := mir.Fields(place)
	if n == len(place.Proj) || !mir.LeadsOn(place.Proj[n]) {
		return false
	}
	t := mir.RootType(e.p, e.f, place)
	for i := 0; i < n; i++ {
		t = mir.Step(e.p.Types, t, place.Proj[i])
	}
	return e.kind(t) != types.KindArray
}

// reads returns an address where the value of a place is read, and its type. It may be that of a copy, and
// nothing is given it: the value is read there and then.
func (e *emitter) reads(place mir.Place) (string, types.Type) {
	if n, ok := e.nearest(place); ok {
		return e.steps(n.at, n.t, place.Proj, len(n.way))
	}
	return e.address(place)
}

// lends returns the address by which a place is borrowed for reading, or lent to a function that is merged
// into this one, and its type. It may be that of a copy where nothing can tell the two apart.
func (e *emitter) lends(place mir.Place) (string, types.Type) {
	if n, ok := e.nearest(place); ok && n.lent {
		return e.steps(n.at, n.t, place.Proj, len(n.way))
	}
	return e.address(place)
}
