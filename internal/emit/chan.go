package emit

import (
	"strconv"

	"github.com/comeback-lang/comeback/internal/mir"
)

// Channels.
//
// A value of a channel type is the address of the record of a channel, with the number of the
// handles in the eight bytes before it, as for a shared value: the same routines count both. What
// is done with a channel is done by the package `runtime` (chan.cb there), which copies the bytes
// of a value and knows nothing else of it. A value goes from the room of one optional to that of
// another, or waits in the channel in between. The null pointer is the none of `(chan T)?`.

// channel emits an operation on a channel.
func (e *emitter) channel(s mir.Stmt) {
	T := e.p.Types
	at, dt := e.address(s.Dest)
	switch s.Rv {
	case mir.RvMakeChan:
		e.requests(s.Span)
		e.line("call void " + e.runtime("newChannel") + "(i64 " + e.size(T.Elem(e.under(dt))) + ", i64 " + e.value(s.A) + ", ptr " + at + ")")
	case mir.RvClose:
		e.line("call void " + e.runtime("shut") + "(ptr " + e.value(s.A) + ", ptr " + at + ")")
	case mir.RvSend:
		// The value goes to the room of the optional first, and leaves it with the bytes.
		ch := e.value(s.A)
		room := e.payload(at, dt)
		e.put(room, s.B)
		e.kept(s.B, room)
		sent := e.passes(s, "send", ch, room)
		e.settled(at, room, sent, mir.AltAbsent, mir.AltPresent, s)
	case mir.RvReceive:
		room := e.payload(at, dt)
		came := e.passes(s, "receive", e.value(s.A), room)
		e.settled(at, room, came, mir.AltPresent, mir.AltAbsent, s)
	}
}

// passes calls a function of the package `runtime` that gives a value to a channel or takes one out
// of it, at an address, and returns whether it did.
func (e *emitter) passes(s mir.Stmt, name string, ch string, room string) string {
	done, at := e.slot("i8"), "null" // nobody waits where goroutines are not supported
	if !e.on.WASI {
		at = e.site(s.Span, 0)
	}
	e.takes(1)
	e.line("call void " + e.runtime(name) + "(ptr " + ch + ", ptr " + room + ", ptr " + at + ", ptr " + done + ")")
	return e.def("load i8, ptr " + done)
}

// settled makes the optional at an address say what it holds once a value has gone to a channel, or
// has come from one: the first alternative where done is set, and the second where it is not. The
// value is in its place already.
func (e *emitter) settled(at string, room string, done string, first int, second int, s mir.Stmt) {
	t := mir.PlaceType(e.p, e.f, s.Dest)
	if e.dense(t) {
		// The room is the tag. It keeps what is there where a value is, and is emptied else.
		ty, none := e.whether(t)
		here := e.def("icmp " + map[bool]string{true: "ne", false: "eq"}[first == mir.AltPresent] + " i8 " + done + ", 0")
		e.line("store " + ty + " " + e.def("select i1 "+here+", "+ty+" "+e.def("load "+ty+", ptr "+room)+", "+ty+" "+none) + ", ptr " + at)
		return
	}
	e.line("store i8 " + e.def("select i1 "+e.def("icmp ne i8 "+done+", 0")+", i8 "+strconv.Itoa(first)+", i8 "+strconv.Itoa(second)) + ", ptr " + at)
}
