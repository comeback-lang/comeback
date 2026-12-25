package emit

import (
	"strconv"

	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/types"
)

// Shared values.
//
// A value of the type `shared T` is the address of a T on the heap, with the number of its
// owners in the eight bytes before it. A copy adds one to the number, the end of an owner takes
// one off, and the owner that takes the last one off frees what is there. Both change the
// number in one step, so owners may be made and ended by several threads at once. The null
// pointer is the none of `shared T?`, and a place that was set to zero.

// countBytes is how many bytes the number of the owners takes.
const countBytes = 8

// headroom returns how many bytes lie before a value that is shared: the number of its owners,
// and what aligns the value.
func (e *emitter) headroom(elem types.Type) string {
	return strconv.FormatInt(max(countBytes, e.p.Types.Align(elem, e.layout)), 10)
}

// share moves a value to the heap and returns the address of its first owner.
func (e *emitter) share(o mir.Operand) string {
	size := max(1, e.p.Types.Size(o.Type, e.layout)) // an address of its own for every value
	header := e.headroom(o.Type)
	room := e.def("call ptr " + e.rt("cb.alloc") + "(i64 " + e.def("add i64 "+header+", "+strconv.FormatInt(size, 10)) + ")")
	at := e.def("getelementptr inbounds i8, ptr " + room + ", i64 " + header)
	e.line("store i64 1, ptr " + e.def("getelementptr inbounds i8, ptr "+at+", i64 -"+strconv.Itoa(countBytes)))
	e.put(at, o)
	e.kept(o, at)
	return at
}

// lastOwner takes one owner off what lies at an address, and returns whether it was the last:
// what is there is then to be freed. The null pointer has no owner.
func (e *emitter) lastOwner(at string) string {
	return e.def("call i1 " + e.rt("cb.shared.drop") + "(ptr " + at + ")")
}

// unshare gives back the room of a shared value of a type that was freed.
func (e *emitter) unshare(at string, elem types.Type) {
	e.m.Declare("void @free(ptr)")
	e.line("call void @free(ptr " + e.def("getelementptr inbounds i8, ptr "+at+", i64 -"+e.headroom(elem)) + ")")
}
