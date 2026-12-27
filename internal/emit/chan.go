package emit

import (
	"strconv"

	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/rtir"
	"github.com/comeback-lang/comeback/internal/types"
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
	case mir.RvSelect:
		e.choose(s, at)
	case mir.RvSent:
		took := e.taken(s)
		room := e.payload(at, dt)
		if s.A.Type == dt {
			e.put(at, s.A) // the optional that held it, as it is
		} else {
			e.put(room, s.A)
		}
		e.settled(at, room, e.def("load i8, ptr "+took.done), mir.AltAbsent, mir.AltPresent, s)
	case mir.RvReceived:
		took := e.taken(s)
		room := e.payload(at, dt)
		e.move(room, took.room, T.Elem(e.under(dt)))
		e.settled(at, room, e.def("load i8, ptr "+took.done), mir.AltPresent, mir.AltAbsent, s)
	}
}

// A way is a case of a `select`, as its target finds it in the frame.
type way struct {
	waiter string // the address of its record, which is a `waiter` of the package `runtime`
	room   string // where the value goes that it receives, or "" where it sends
	done   string // whether a value was given or taken; else the channel was closed
}

// waysOf returns the ways of each RvSelect of a function, by the block that it is in. They have
// their room in the frame, where the target of a case finds what the choice left there.
func (e *emitter) waysOf(at int32) []way {
	if out, ok := e.ways[at]; ok {
		return out
	}
	T := e.p.Types
	stmts := e.f.Blocks[at].Stmts
	s := stmts[len(stmts)-1]
	out := []way{}
	n := len(s.Args) / 2
	all := e.slot("[" + strconv.Itoa(max(n, 1)) + " x [" + strconv.Itoa(rtir.WaiterWords) + " x i64]]")
	e.takes(int64(max(n, 1)) * rtir.WaiterWords * 8)
	for i := 0; i < n; i++ {
		w := way{waiter: e.tmp()}
		w.done = w.waiter + ".done"
		e.head = append(e.head, "  "+w.waiter+" = getelementptr inbounds i8, ptr "+all+", i64 "+strconv.Itoa(i*rtir.WaiterWords*8))
		e.head = append(e.head, "  "+w.done+" = getelementptr inbounds i8, ptr "+w.waiter+", i64 "+strconv.Itoa(rtir.WaiterDone))
		if s.Args[2*i+1].Kind == mir.OperandNone {
			ch := s.Args[2*i].Type
			if T.Under(ch) == types.KindOptional {
				ch = T.Elem(e.under(ch))
			}
			w.room = e.room(T.Elem(e.under(ch)))
		}
		out = append(out, w)
	}
	e.ways[at] = out
	return out
}

// taken returns the way of the case whose target the block being emitted is.
func (e *emitter) taken(s mir.Stmt) way {
	if len(e.chose) == 0 {
		for i, b := range e.f.Blocks {
			if b.Term.Kind != mir.TermSwitch || len(b.Stmts) == 0 {
				continue
			}
			if last := b.Stmts[len(b.Stmts)-1]; last.Kind == mir.StmtAssign && last.Rv == mir.RvSelect {
				for _, to := range b.Term.Targets {
					e.chose[to] = int32(i)
				}
			}
		}
	}
	at, ok := e.chose[e.block]
	if !ok {
		broken("the target of a case without its `select`")
	}
	return e.waysOf(at)[s.Alt]
}

// choose emits an RvSelect: a record is written for each case, and the package `runtime` says which
// one was carried out.
func (e *emitter) choose(s mir.Stmt, dest string) {
	T := e.p.Types
	ways := e.waysOf(e.block)
	first := "null"
	for i, w := range ways {
		if i == 0 {
			first = w.waiter
		}
		at, _ := e.address(s.Args[2*i].Place)
		ch := e.def("load ptr, ptr " + at) // null where it is an optional that holds none
		room, sends := w.room, "0"
		if v := s.Args[2*i+1]; v.Kind != mir.OperandNone {
			from, vt := e.address(v.Place)
			room, sends = from, "1"
			ct := s.Args[2*i].Type
			if T.Under(ct) == types.KindOptional {
				ct = T.Elem(e.under(ct))
			}
			if T.Kind(vt) == types.KindOptional && T.Elem(vt) == T.Elem(e.under(ct)) {
				// The case is off where there is nothing to send.
				room = e.payload(from, vt)
				ch = e.def("select i1 " + e.def("icmp eq i8 "+e.tag(from, vt)+", "+strconv.Itoa(mir.AltPresent)) + ", ptr " + ch + ", ptr null")
			}
		}
		e.line("store ptr " + ch + ", ptr " + w.waiter)
		e.line("store ptr " + room + ", ptr " + e.def("getelementptr inbounds i8, ptr "+w.waiter+", i64 "+strconv.Itoa(rtir.WaiterValue)))
		e.line("store i8 " + sends + ", ptr " + e.def("getelementptr inbounds i8, ptr "+w.waiter+", i64 "+strconv.Itoa(rtir.WaiterSends)))
	}
	waits := "1"
	if s.Flag {
		waits = "0"
	}
	e.line("call void " + e.runtime("choose") + "(ptr " + first + ", i64 " + strconv.Itoa(len(ways)) + ", i8 " + waits + ", ptr " + e.site(s.Span, 0) + ", ptr " + dest + ")")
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
