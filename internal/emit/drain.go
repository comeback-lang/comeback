package emit

import (
	"strconv"

	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/types"
)

// What a loop takes over.
//
// A loop such as `for _, f := range files`, whose elements are of a move type, owns what it ranges over and
// gives one element away on each turn (mir.Local.Drain). The elements stay where they are: beside the slice or
// the array there is a number that says how many of them have gone, and what is freed in the end are the
// elements behind those, and then the buffer. A map needs no such number of its own: it knows from where on there
// may be entries, and the ones that have left it lie in front of that.

// drains reports whether a place is a local that a loop has taken its operand over in.
func (e *emitter) drains(p mir.Place) bool {
	return !p.Global && len(p.Proj) == 0 && e.f.Locals[p.Root].Drain
}

// gone returns where the number of the elements that have left such a local is.
func (e *emitter) gone(local int32) string {
	return "%gone" + strconv.Itoa(int(local))
}

// elementsOf returns, for a slice or an array at an address, the address of its first element and how many it has.
func (e *emitter) elementsOf(at string, t types.Type) (string, string) {
	u := e.under(t)
	if e.p.Types.Kind(u) == types.KindArray {
		return at, strconv.FormatInt(e.p.Types.Len(u), 10)
	}
	v := e.def("load " + sliceType + ", ptr " + at)
	return e.part(sliceType, v, 0), e.part(sliceType, v, 1)
}

// takeFirst emits an RvPop with Flag: the destination, an optional, becomes the first element that is left, or
// nothing.
func (e *emitter) takeFirst(s mir.Stmt) {
	T := e.p.Types
	from, st := e.address(s.Base)
	u := e.under(st)
	at, dt := e.address(s.Dest)
	have, none, done := e.label("have"), e.label("none"), e.label("done")
	if T.Kind(u) == types.KindMap {
		m, _ := e.header(s.Base)
		used := e.def("load i64, ptr " + e.def("getelementptr inbounds "+mapType+", ptr "+m+", i32 0, i32 2"))
		found := e.def("call i64 " + e.rt("cb.map.next") + "(ptr " + m + ", i64 " + e.stride(st) + ", i64 0, i64 " + used + ")")
		e.line("br i1 " + e.def("icmp slt i64 "+found+", 0") + ", label %" + none + ", label %" + have)
		e.mark(have)
		entry, entries := e.entryType(st), e.def("load ptr, ptr "+m)
		part := func(field string) string {
			return e.def("getelementptr inbounds " + entry + ", ptr " + entries + ", i64 " + found + ", i32 " + field)
		}
		both := T.Elem(e.under(dt))
		e.setTag(at, dt, mir.AltPresent)
		room := e.payload(at, dt)
		e.move(e.def("getelementptr inbounds "+e.ty(both)+", ptr "+room+", i32 0, i32 0"), part("1"), T.Key(u))
		e.move(e.def("getelementptr inbounds "+e.ty(both)+", ptr "+room+", i32 0, i32 1"), part("2"), T.Elem(u))
		// The map has none in front of this one any more. That is all it has to know: the loop alone
		// goes to it now, and what frees it begins there too.
		e.line("store i64 " + e.def("add i64 "+found+", 1") + ", ptr " + e.def("getelementptr inbounds "+mapType+", ptr "+m+", i32 0, i32 5"))
	} else {
		data, length := e.elementsOf(from, st)
		gone := e.def("load i64, ptr " + e.gone(s.Base.Root))
		e.line("br i1 " + e.def("icmp ult i64 "+gone+", "+length) + ", label %" + have + ", label %" + none)
		e.mark(have)
		e.line("store i64 " + e.def("add i64 "+gone+", 1") + ", ptr " + e.gone(s.Base.Root))
		elem := T.Elem(u)
		e.setTag(at, dt, mir.AltPresent)
		e.move(e.payload(at, dt), e.def("getelementptr inbounds "+e.ty(elem)+", ptr "+data+", i64 "+gone), elem)
	}
	e.line("br label %" + done)
	e.mark(none)
	e.setTag(at, dt, mir.AltAbsent)
	e.line("br label %" + done)
	e.mark(done)
}

// dropRest frees what is left of what a loop has taken over: the elements that have not left it, and what it
// is kept in.
func (e *emitter) dropRest(local int32, at string, t types.Type) {
	T := e.p.Types
	u := e.under(t)
	if T.Kind(u) == types.KindMap {
		e.dropAt(at, t)
		return
	}
	data, length := e.elementsOf(at, t)
	if elem := T.Elem(u); T.NeedsDrop(elem) {
		e.each(data, e.def("load i64, ptr "+e.gone(local)), length, elem, func(at string) {
			e.dropAt(at, elem)
		})
	}
	if T.Kind(u) == types.KindSlice {
		e.m.Declare("void @free(ptr)")
		e.line("call void @free(ptr " + data + ")")
	}
}
