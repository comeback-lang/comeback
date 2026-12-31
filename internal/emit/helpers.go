package emit

import (
	"math"
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/rtir"
	"github.com/comeback-lang/comeback/internal/types"
)

// saved is the state of the function under construction, set aside while a helper
// function is generated.
type saved struct {
	head    []string
	body    []string
	n       int
	guarded bool
	frame   int64

	pads     []string
	panicked string
	resumes  bool
	personal bool
	sealed   bool
	hidden   bool
	noting   bool

	unwatched bool
}

func (e *emitter) aside() saved {
	s := saved{head: e.head, body: e.body, n: e.n, guarded: e.guarded, frame: e.frame, pads: e.pads, panicked: e.panicked, resumes: e.resumes, personal: e.personal, sealed: e.sealed, hidden: e.hidden, noting: e.noting, unwatched: e.unwatched}
	e.head, e.body, e.n, e.guarded, e.frame = []string{}, []string{}, 0, false, 0
	e.pads, e.panicked, e.resumes, e.personal, e.sealed, e.hidden, e.noting = []string{}, "", false, false, false, true, false
	e.unwatched = false
	return s
}

func (e *emitter) back(s saved) {
	e.head, e.body, e.n, e.guarded, e.frame = s.head, s.body, s.n, s.guarded, s.frame
	e.pads, e.panicked, e.resumes, e.personal, e.sealed, e.hidden, e.noting = s.pads, s.panicked, s.resumes, s.personal, s.sealed, s.hidden, s.noting
	e.unwatched = s.unwatched
}

// equalAt returns the i1 that says whether the values of a type at two addresses are
// equal.
func (e *emitter) equalAt(t types.Type, a string, b string) string {
	if e.inMemory(t) {
		return e.def("call i1 " + e.equality(t) + "(ptr " + a + ", ptr " + b + ")")
	}
	ty := e.ty(t)
	x := e.def("load " + ty + ", ptr " + a)
	y := e.def("load " + ty + ", ptr " + b)
	return e.compare(mir.OpEq, t, x, y)
}

// equality returns the name of the function that compares two values of a type, given
// their addresses. The function is generated when first asked for.
func (e *emitter) equality(t types.Type) string {
	T := e.p.Types
	u := T.Stored(t)
	if T.IsDynamic(u) {
		// One routine compares the interface values of every type: what they hold
		// says how.
		return e.rt("cb.iface.equal")
	}
	if name, ok := e.eqs[u]; ok {
		return e.again(name, t)
	}
	name := "@cb.eq." + strconv.Itoa(len(e.eqs))
	e.eqs[u] = name
	says := e.compares(name, t)
	state := e.aside()
	ty := e.ty(u)
	lines := []string{"; " + T.String(t), "define internal i1 " + name + "(ptr %a, ptr %b)" + e.attributes() + says + " {", "entry:"}
	switch T.Kind(u) {
	case types.KindOptional, types.KindInterface:
		e.equalAlternatives(u)
	case types.KindStruct:
		for i := 0; i < T.NumFields(u); i++ {
			if T.Field(u, i).Name == "_" {
				continue // a field without a name takes no part in a comparison
			}
			field := strconv.Itoa(i)
			fa := e.def("getelementptr inbounds " + ty + ", ptr %a, i32 0, i32 " + field)
			fb := e.def("getelementptr inbounds " + ty + ", ptr %b, i32 0, i32 " + field)
			same := e.equalAt(T.Field(u, i).Type, fa, fb)
			next := e.label("field")
			e.line("br i1 " + same + ", label %" + next + ", label %differ")
			e.mark(next)
		}
		e.line("ret i1 true")
	case types.KindArray:
		e.line("br label %loop")
		e.mark("loop")
		e.line("%i = phi i64 [ 0, %entry ], [ %next, %step ]")
		e.line("%more = icmp ult i64 %i, " + strconv.FormatInt(T.Len(u), 10))
		e.line("br i1 %more, label %element, label %equal")
		e.mark("element")
		ea := e.def("getelementptr inbounds " + ty + ", ptr %a, i64 0, i64 %i")
		eb := e.def("getelementptr inbounds " + ty + ", ptr %b, i64 0, i64 %i")
		same := e.equalAt(T.Elem(u), ea, eb)
		e.line("br i1 " + same + ", label %step, label %differ")
		e.mark("step")
		e.line("%next = add i64 %i, 1")
		e.line("br label %loop")
		e.mark("equal")
		e.line("ret i1 true")
	default:
		// A type LLVM holds in a register: the keys of a map are compared through
		// a function whatever their type.
		same := e.equalAt(t, "%a", "%b")
		e.line("ret i1 " + same)
	}
	if T.Kind(u) == types.KindStruct || T.Kind(u) == types.KindArray {
		e.mark("differ")
		e.line("ret i1 false")
	}
	lines = append(lines, e.body...)
	lines = append(lines, "}")
	e.back(state)
	e.made = append(e.made, strings.Join(lines, "\n"))
	return name
}

// ---- Maps

const descriptorType = rtir.MapDescriptorType

// entryType returns the LLVM type of an entry of a map type: the hash, the key and
// the value.
func (e *emitter) entryType(m types.Type) string {
	T := e.p.Types
	u := T.Underlying(m)
	return "{ i64, " + e.ty(T.Key(u)) + ", " + e.ty(T.Elem(u)) + " }"
}

// stride returns the size of an entry of a map type in bytes.
func (e *emitter) stride(m types.Type) string {
	return "ptrtoint (ptr getelementptr (" + e.entryType(m) + ", ptr null, i32 1) to i64)"
}

// descriptor returns the name of the constant that tells the map routines what
// differs between map types. It is emitted when first asked for.
func (e *emitter) descriptor(m types.Type) string {
	return e.describe(m, true)
}

// describe returns the descriptor of a map type. Without values it is the one for an
// entry whose value has left it: only the key of such an entry is freed.
func (e *emitter) describe(m types.Type, values bool) string {
	T := e.p.Types
	u := T.Underlying(m)
	known := e.descs
	if !values {
		known = e.keyDescs
	}
	if name, ok := known[u]; ok {
		return name
	}
	name := "@cb.map.type." + strconv.Itoa(len(e.descs))
	if !values {
		name = "@cb.map.keys." + strconv.Itoa(len(e.keyDescs))
	}
	known[u] = name
	key, value := T.Key(u), T.Elem(u)
	keyAt := "ptrtoint (ptr getelementptr (" + e.entryType(m) + ", ptr null, i32 0, i32 1) to i64)"
	valueAt := "ptrtoint (ptr getelementptr (" + e.entryType(m) + ", ptr null, i32 0, i32 2) to i64)"
	// The functions that free what a key and a value own, for an entry that is removed
	// and for the map when it dies.
	keyDrop, valueDrop := "null", "null"
	if T.NeedsDrop(key) {
		keyDrop = e.dropping(key)
	}
	if values && T.NeedsDrop(value) {
		valueDrop = e.dropping(value)
	}
	e.m.Variable("; " + T.String(u) + "\n" + name + " = internal constant " + descriptorType + " { i64 " + e.stride(m) + ", i64 " + keyAt + ", i64 " + e.size(key) + ", ptr " + e.hashing(key) + ", ptr " + e.equality(key) + ", ptr " + keyDrop + ", ptr " + valueDrop + ", i64 " + valueAt + " }")
	return name
}

// hashAt mixes the value of a type at an address into a hash so far and returns the
// new hash. Values that are equal must hash alike: the two zeros of a float do.
func (e *emitter) hashAt(t types.Type, at string, h string) string {
	T := e.p.Types
	u := T.Stored(t)
	ty := e.ty(t)
	switch {
	case e.inMemory(t):
		return e.def("call i64 " + e.hashing(t) + "(ptr " + at + ", i64 " + h + ")")
	case T.IsString(u):
		v := e.def("load " + stringType + ", ptr " + at)
		return e.def("call i64 " + e.rt("cb.hash.bytes") + "(ptr " + e.part(stringType, v, 0) + ", i64 " + e.part(stringType, v, 1) + ", i64 " + h + ")")
	case T.IsFloat(u):
		// Widening a float32 keeps what is equal equal, the two zeros included.
		v := e.def("load " + ty + ", ptr " + at)
		if ty == "float" {
			v = e.def("fpext float " + v + " to double")
		}
		return e.def("call i64 " + e.rt("cb.hash.float") + "(double " + v + ", i64 " + h + ")")
	}
	word := e.def("load " + ty + ", ptr " + at)
	switch {
	case e.kind(t) == types.KindBool:
		// What is equal hashes alike (see compare).
		word = e.def("zext i1 " + e.def("icmp ne i8 "+word+", 0") + " to i64")
	case ty == "ptr":
		// A raw pointer hashes as the address it is.
		word = e.def("ptrtoint ptr " + e.firstForm(t, word) + " to i64")
	case ty != "i64":
		word = e.def("zext " + ty + " " + word + " to i64")
	}
	return e.def("call i64 " + e.rt("cb.hash.word") + "(i64 " + word + ", i64 " + h + ")")
}

// hashing returns the name of the function that mixes a value of a type, given its
// address, into a hash so far. The function is generated when first asked for.
func (e *emitter) hashing(t types.Type) string {
	T := e.p.Types
	u := T.Stored(t)
	if T.IsDynamic(u) {
		return e.rt("cb.iface.hash")
	}
	if name, ok := e.hashes[u]; ok {
		return e.again(name, t)
	}
	name := "@cb.hash." + strconv.Itoa(len(e.hashes))
	e.hashes[u] = name
	says := e.mixes(name, t)
	state := e.aside()
	ty := e.ty(u)
	lines := []string{"; " + T.String(t), "define internal i64 " + name + "(ptr %p, i64 %h)" + e.attributes() + says + " {", "entry:"}
	switch T.Kind(u) {
	case types.KindOptional, types.KindInterface:
		e.hashAlternatives(u)
	case types.KindStruct:
		h := "%h"
		for i := 0; i < T.NumFields(u); i++ {
			if T.Field(u, i).Name == "_" {
				continue // nor in a hash, then: values that are equal must hash alike
			}
			at := e.def("getelementptr inbounds " + ty + ", ptr %p, i32 0, i32 " + strconv.Itoa(i))
			h = e.hashAt(T.Field(u, i).Type, at, h)
		}
		e.line("ret i64 " + h)
	case types.KindArray:
		e.line("br label %loop")
		e.mark("loop")
		e.line("%i = phi i64 [ 0, %entry ], [ %next, %element ]")
		e.line("%sofar = phi i64 [ %h, %entry ], [ %mixed, %element ]")
		e.line("%more = icmp ult i64 %i, " + strconv.FormatInt(T.Len(u), 10))
		e.line("br i1 %more, label %element, label %done")
		e.mark("element")
		at := e.def("getelementptr inbounds " + ty + ", ptr %p, i64 0, i64 %i")
		mixed := e.hashAt(T.Elem(u), at, "%sofar")
		e.line("%mixed = add i64 " + mixed + ", 0")
		e.line("%next = add i64 %i, 1")
		e.line("br label %loop")
		e.mark("done")
		e.line("ret i64 %sofar")
	default:
		e.line("ret i64 " + e.hashAt(t, "%p", "%h"))
	}
	lines = append(lines, e.body...)
	lines = append(lines, "}")
	e.back(state)
	e.made = append(e.made, strings.Join(lines, "\n"))
	return name
}

// held returns the address of the value of an operand of any type: where it is, or
// a slot it is put in.
func (e *emitter) held(o mir.Operand) string {
	if e.inMemory(o.Type) {
		return e.pointer(o)
	}
	at := e.room(o.Type)
	e.line("store " + e.ty(o.Type) + " " + e.value(o) + ", ptr " + at)
	return at
}

// header returns the header of the map at a place, to read from, and the type of
// the map. A map that never held an entry reads as the empty one.
func (e *emitter) header(p mir.Place) (string, types.Type) {
	at, t := e.reads(p)
	held := e.def("load ptr, ptr " + at)
	return e.def("call ptr " + e.rt("cb.map.view") + "(ptr " + held + ")"), t
}

// takeOut emits the call that takes the entry under a key out of a map, given their addresses,
// and frees what the entry owns. Without values the value has left it already.
func (e *emitter) takeOut(m string, mt types.Type, key string, values bool) {
	T := e.p.Types
	u := T.Underlying(mt)
	if !T.NeedsDrop(T.Key(u)) && !(values && T.NeedsDrop(T.Elem(u))) {
		e.line("call void " + e.rt("cb.map.delete") + "(ptr " + m + ", ptr " + e.describe(mt, values) + ", ptr " + key + ", ptr null)")
		return
	}
	e.freeing(mt, "", "void "+e.deleting(mt, values)+"(ptr "+m+", ptr "+key+")")
}

// A deletion is what a function that deletes from a map is written for: see takeOut.
type deletion struct {
	of     types.Type
	values bool
}

// deleting returns the name of the function that takes the entry under a key out of a map of a
// type, sets it aside, and frees what it owns. The room for an entry is in the frame of this
// function alone, which is there for as long as the deletion takes. In the frame of the
// function that deletes, each call of one that calls itself would take that room.
func (e *emitter) deleting(m types.Type, values bool) string {
	T := e.p.Types
	u := T.Underlying(m)
	of := deletion{of: u, values: values}
	if name, ok := e.deletes[of]; ok {
		return name
	}
	name := "@cb.delete." + strconv.Itoa(len(e.deletes))
	e.deletes[of] = name
	state := e.aside()
	e.takes(e.roomOfEntry(u))
	e.freeing(m, "", "void "+e.rt("cb.map.delete")+"(ptr %m, ptr "+e.describe(m, values)+", ptr %key, ptr "+e.slot(e.entryType(m))+")")
	e.finish(state, definition{comment: "; takes an entry out of a `" + T.String(u) + "`", name: name, params: []string{"ptr %m", "ptr %key"}, apart: true, needs: "deleting an entry of a `" + T.String(u) + "` needs", says: e.takesOut(name, u)})
	return name
}

// roomOfEntry returns the bytes that an entry of a map takes, or a few more: the hash, the
// key and the value, each where its type may lie.
func (e *emitter) roomOfEntry(m types.Type) int64 {
	T := e.p.Types
	const hash, padding = 8, 16
	key, value := T.Size(T.Key(m), e.layout), T.Size(T.Elem(m), e.layout)
	if key > math.MaxInt64-value-hash-padding {
		return math.MaxInt64
	}
	return hash + padding + key + value
}

// mapDelete emits the deletion of the entry under a key, if there is one. Where an entry is
// large it is looked for first, so that a deletion that finds nothing does not ask for its
// room.
func (e *emitter) mapDelete(s mir.Stmt) {
	m, mt := e.header(s.Base)
	key := e.held(s.A)
	if e.roomOfEntry(e.p.Types.Underlying(mt)) < e.on.LargeFrame() {
		e.takeOut(m, mt, key, true)
		return
	}
	found := e.def("call ptr " + e.rt("cb.map.lookup") + "(ptr " + m + ", ptr " + e.descriptor(mt) + ", ptr " + key + ")")
	have, done := e.label("have"), e.label("done")
	e.line("br i1 " + e.def("icmp ne ptr "+found+", null") + ", label %" + have + ", label %" + done)
	e.mark(have)
	e.takeOut(m, mt, key, true)
	e.line("br label %" + done)
	e.mark(done)
}

func (e *emitter) mapRvalue(s mir.Stmt, owns bool) {
	T := e.p.Types
	m, mt := "", types.Invalid
	if s.Rv == mir.RvMapEntry {
		// The one operation that writes: the map gets its header now if it has none.
		at, t := e.address(s.Base)
		m, mt = e.def("call ptr "+e.rt("cb.map.own")+"(ptr "+at+")"), t
	} else {
		m, mt = e.header(s.Base)
	}
	u := T.Underlying(mt)
	entry := e.entryType(mt)
	// set stores a number in the destination.
	set := func(v string) {
		at, _ := e.address(s.Dest)
		e.line("store i64 " + v + ", ptr " + at)
	}
	// give copies what is at an address to the destination: a value of its own there,
	// with its own counts, unless the destination only looks at what the map owns.
	give := func(from string, t types.Type) {
		at, _ := e.address(s.Dest)
		e.move(at, from, t)
		if owns {
			e.keepAt(at, t)
		}
	}
	// part returns the address of a field of the entry at a position.
	part := func(field string) string {
		used := e.def("getelementptr inbounds " + mapType + ", ptr " + m + ", i32 0, i32 2")
		e.within(e.value(s.A), e.def("load i64, ptr "+used))
		entries := e.def("load ptr, ptr " + m)
		return e.def("getelementptr inbounds " + entry + ", ptr " + entries + ", i64 " + e.value(s.A) + ", i32 " + field)
	}
	switch s.Rv {
	case mir.RvMapEntry:
		made := e.slot("i8")
		e.takes(1)
		key := e.held(s.A)
		found := e.def("call ptr " + e.rt("cb.map.entry") + "(ptr " + m + ", ptr " + e.descriptor(mt) + ", ptr " + key + ", ptr " + made + ")")
		value := e.def("getelementptr inbounds " + entry + ", ptr " + found + ", i32 0, i32 2")
		// The destination stands for the value of the entry from here on.
		e.line("store ptr " + value + ", ptr " + e.addr[s.Dest.Root])
		// A new entry holds the key. A key that was copied into it takes its counts
		// there; one that was moved to the map and found an entry in its place is
		// freed, since nothing holds it any longer.
		kt := T.Key(u)
		copied := s.A.Kind == mir.OperandCopy && e.shared(kt)
		moved := s.A.Kind == mir.OperandMove && T.NeedsDrop(kt)
		// The value of an entry that was there is freed when the statement gives it
		// up: another is stored in its place next.
		gives := s.Flag && T.NeedsDrop(T.Elem(u))
		if copied || moved || gives {
			fresh := e.def("icmp ne i8 " + e.def("load i8, ptr "+made) + ", 0")
			yes, no, next := e.label("made"), e.label("found"), e.label("entered")
			e.line("br i1 " + fresh + ", label %" + yes + ", label %" + no)
			e.mark(yes)
			if copied {
				e.keepAt(e.def("getelementptr inbounds "+entry+", ptr "+found+", i32 0, i32 1"), kt)
			}
			e.line("br label %" + next)
			e.mark(no)
			if moved {
				e.dropAt(key, kt)
			}
			if gives {
				// The map does not show the entry while its value is freed: freeing
				// can run a cleanup method of the program, and a method that reads
				// the map must not find the value that is being freed. An entry whose
				// hash is zero is one that no search and no loop comes to.
				hash := e.def("load i64, ptr " + found)
				livep := e.def("getelementptr inbounds " + mapType + ", ptr " + m + ", i32 0, i32 3")
				e.line("store i64 0, ptr " + found)
				e.line("store i64 " + e.def("sub i64 "+e.def("load i64, ptr "+livep)+", 1") + ", ptr " + livep)
				e.dropAt(value, T.Elem(u))
				e.line("store i64 " + hash + ", ptr " + found)
				e.line("store i64 " + e.def("add i64 "+e.def("load i64, ptr "+livep)+", 1") + ", ptr " + livep)
			}
			e.line("br label %" + next)
			e.mark(next)
		}
	case mir.RvMapEnd:
		used := e.def("getelementptr inbounds " + mapType + ", ptr " + m + ", i32 0, i32 2")
		set(e.def("load i64, ptr " + used))
	case mir.RvMapNext:
		set(e.def("call i64 " + e.rt("cb.map.next") + "(ptr " + m + ", i64 " + e.stride(mt) + ", i64 " + e.value(s.A) + ", i64 " + e.value(s.B) + ")"))
	case mir.RvMapKey, mir.RvMapValue:
		field, t := "1", T.Key(u)
		if s.Rv == mir.RvMapValue {
			field, t = "2", T.Elem(u)
		}
		if s.Flag {
			// The destination stands for the part of the entry from here on.
			e.line("store ptr " + part(field) + ", ptr " + e.addr[s.Dest.Root])
		} else {
			give(part(field), t)
		}
	}
}
