package emit

import (
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/types"
)

// Values with alternatives: optionals, results and unions.
//
// In memory such a value is a tag of one byte, which says which alternative it is, and
// after it the room for what that alternative holds. An optional `T?` is `{ i8, T }`.
// Two optionals are denser: a pointer is never null, so `*T?` is one word, and the null
// pointer is `none`; and the number in an `arena.Ref` is never 0, so an optional of it is
// that number, and 0 is `none` (see `dense`).
// A result or a union has alternatives of several types, so its room is an array of
// integers: as aligned as its most aligned alternative, and as large as its largest.
// What an alternative holds is read and written through the address of the room.
//
// These values live in memory and are copied as memory, never loaded as a whole: the
// bytes past a small alternative hold nothing, and no instruction ever looks at them.
// Equality and hashing go by the tag and touch only the alternative that is there.
//
// Where the tag is and where the room starts is known to the three functions `tag`,
// `setTag` and `payload` and to nothing else, so a denser layout for some type changes
// these and no other code.
//
// Memory safety rests on two things here. What one alternative holds must never be
// read as another: lowering reaches it only behind the switch that found it, the
// verifier of MIR checks that on every program, and the emitter compares the tag once
// more at every use (ProjPayload in `address`). And the room must be large enough for
// every alternative: the compiler computes it with the rules LLVM lays out types by,
// and the program compares it with LLVM's own answer before it runs anything else
// (`rooms`). Neither second check ever fails in a correct compiler, and the optimizer
// removes both.

// The room is computed with the layout of the target (e.layout); `rooms` catches a
// layout that is wrong.

// dense reports whether a type is an optional of what is never 0, an address or the number of
// a Ref, which is kept in the room of that alone: null, or 0, when it holds nothing. The
// package types lays it out the same way.
func (e *emitter) dense(t types.Type) bool {
	return e.p.Types.Null(t)
}

// whether returns the LLVM type of what tells whether a dense optional holds something, and the
// value of it that says none.
func (e *emitter) whether(t types.Type) (string, string) {
	T := e.p.Types
	if held := T.Elem(e.under(t)); T.IsFilled(held) {
		return e.ty(T.Field(held, 0).Type), "0"
	}
	return "ptr", "null"
}

// alternatives returns the LLVM type of an optional, a result or a union.
func (e *emitter) alternatives(u types.Type) string {
	T := e.p.Types
	if e.dense(u) {
		return e.ty(T.Elem(u))
	}
	if T.Kind(u) == types.KindOptional {
		return "{ i8, " + e.ty(T.Elem(u)) + " }"
	}
	if T.IsDynamic(u) {
		broken("an interface value laid out as a value with alternatives")
	}
	if mir.Alternatives(T, u) > mir.MaxAlternatives {
		// Two alternatives would share a tag, and one would be read as the other.
		broken("a value with more alternatives than its tag can tell apart")
	}
	size, align := T.Payload(u, e.layout)
	e.sized = append(e.sized, u)
	return "{ i8, [" + strconv.FormatInt(size/align, 10) + " x i" + strconv.FormatInt(8*align, 10) + "] }"
}

// tag returns the tag of the value of type t, one with alternatives, at an address.
func (e *emitter) tag(at string, t types.Type) string {
	if e.dense(t) {
		ty, none := e.whether(t)
		return e.def("zext i1 " + e.def("icmp ne "+ty+" "+e.def("load "+ty+", ptr "+at)+", "+none) + " to i8")
	}
	return e.def("load i8, ptr " + at)
}

// setTag makes the value of type t at an address the alternative alt. What the
// alternative holds is stored after it.
func (e *emitter) setTag(at string, t types.Type, alt int) {
	if e.dense(t) {
		// What is stored next is the tag, and it is never null, or 0.
		if alt == mir.AltAbsent {
			ty, none := e.whether(t)
			e.line("store " + ty + " " + none + ", ptr " + at)
		}
		return
	}
	e.line("store i8 " + strconv.Itoa(alt) + ", ptr " + at)
}

// payload returns the address of what the value of type t at an address holds.
func (e *emitter) payload(at string, t types.Type) string {
	if e.dense(t) {
		return at
	}
	return e.def("getelementptr inbounds " + e.ty(t) + ", ptr " + at + ", i32 0, i32 1")
}

// rooms returns the instructions that compare, as the program starts, the room each
// result and union type was given with what its alternatives need on the target, and
// the room of a word with what each type kept in the second word of an interface value
// needs.
func (e *emitter) rooms() []string {
	T := e.p.Types
	lines := []string{}
	n := 0
	ok := ""
	holds := func(text string) {
		n++
		name := "%room." + strconv.Itoa(n)
		lines = append(lines, "  "+name+" = "+text)
		if ok != "" {
			n++
			both := "%room." + strconv.Itoa(n)
			lines = append(lines, "  "+both+" = and i1 "+ok+", "+name)
			name = both
		}
		ok = name
	}
	// settle ends one row of comparisons: the program goes on at a label when all of
	// them hold, and stops with a message otherwise.
	settle := func(text string, small string, next string) {
		if ok == "" {
			return
		}
		lines = append(lines, "  br i1 "+ok+", label %"+next+", label %"+small)
		lines = append(lines, small+":")
		lines = append(lines, "  call void "+e.rt("cb.mistake")+"(ptr "+e.m.Constant(text)+", i64 "+strconv.Itoa(len(text))+")")
		lines = append(lines, "  unreachable")
		lines = append(lines, next+":")
		ok = ""
	}
	sizeOf := func(ty string) string {
		return "ptrtoint (ptr getelementptr (" + ty + ", ptr null, i32 1) to i64)"
	}
	alignOf := func(ty string) string {
		return "ptrtoint (ptr getelementptr ({ i8, " + ty + " }, ptr null, i32 0, i32 1) to i64)"
	}
	// Asking for the type of an alternative may meet a type that was not needed
	// before, which is then checked too.
	for i := 0; i < len(e.sized); i++ {
		u := e.sized[i]
		size, align := T.Payload(u, e.layout)
		for alt := 0; alt < mir.Alternatives(T, u); alt++ {
			ty := e.ty(mir.Holds(T, u, alt))
			holds("icmp ule i64 " + sizeOf(ty) + ", " + strconv.FormatInt(size, 10))
			holds("icmp ule i64 " + alignOf(ty) + ", " + strconv.FormatInt(align, 10))
		}
	}
	settle("cb made a mistake: a value with alternatives has less room than one of its alternatives needs on this target; please report it", "room.small", "start")
	for _, t := range e.inlined {
		ty := e.ty(t)
		holds("icmp ule i64 " + sizeOf(ty) + ", " + sizeOf("ptr"))
		holds("icmp ule i64 " + alignOf(ty) + ", " + alignOf("ptr"))
	}
	settle("cb made a mistake: an interface value keeps in a word a value that needs more room on this target; please report it", "word.small", "ready")
	return lines
}

// build emits an RvBuild: the destination becomes one alternative, holding the
// operands.
func (e *emitter) build(s mir.Stmt, owns bool) {
	T := e.p.Types
	at, t := e.address(s.Dest)
	if T.Under(t) == types.KindArray {
		for i, arg := range s.Args {
			e.put(e.def("getelementptr inbounds "+e.ty(t)+", ptr "+at+", i32 0, i64 "+strconv.Itoa(i)), arg)
		}
		return
	}
	e.setTag(at, t, int(s.Alt))
	if len(s.Args) == 0 {
		return
	}
	room := e.payload(at, t)
	holds := mir.Holds(T, t, int(s.Alt))
	if T.Kind(holds) != types.KindTuple {
		e.put(room, s.Args[0])
		if owns {
			e.kept(s.Args[0], room)
		}
		return
	}
	// The several values of a result that succeeds.
	for i, arg := range s.Args {
		at := e.def("getelementptr inbounds " + e.ty(holds) + ", ptr " + room + ", i32 0, i32 " + strconv.Itoa(i))
		e.put(at, arg)
		if owns {
			e.kept(arg, at)
		}
	}
}

// branchOnTag emits a TermSwitch. A tag that names no alternative cannot be: it would
// be a mistake of the compiler, and leaves through the block of the second checks.
func (e *emitter) branchOnTag(t mir.Term) {
	at, vt := e.address(t.A.Place)
	ty, tag := "i64", ""
	if mir.Alternatives(e.p.Types, vt) > 0 {
		ty, tag = "i8", e.tag(at, vt)
	} else {
		tag = e.def("load i64, ptr " + at) // the index of a case of a `select`
	}
	cases := []string{}
	for alt, target := range t.Targets {
		cases = append(cases, ty+" "+strconv.Itoa(alt)+", label %b"+strconv.Itoa(int(target)))
	}
	e.line("switch " + ty + " " + tag + ", label %" + guardBlock + " [ " + strings.Join(cases, " ") + " ]")
	e.guarded = true
}

// mapLookup emits RvMapLookup and RvMapTake: the destination, an optional, becomes the
// value the map holds under a key, or nothing.
func (e *emitter) mapLookup(s mir.Stmt, owns bool) {
	T := e.p.Types
	m, mt := e.header(s.Base)
	elem := T.Elem(e.under(mt))
	key := e.held(s.A)
	desc := e.descriptor(mt)
	found := e.def("call ptr " + e.rt("cb.map.lookup") + "(ptr " + m + ", ptr " + desc + ", ptr " + key + ")")
	at, dt := e.address(s.Dest)
	have, none, done := e.label("have"), e.label("none"), e.label("done")
	e.line("br i1 " + e.def("icmp ne ptr "+found+", null") + ", label %" + have + ", label %" + none)
	e.mark(have)
	value := e.def("getelementptr inbounds " + e.entryType(mt) + ", ptr " + found + ", i32 0, i32 2")
	e.setTag(at, dt, mir.AltPresent)
	room := e.payload(at, dt)
	e.move(room, value, elem)
	if s.Rv == mir.RvMapTake {
		// The value leaves the map: the entry is removed, and only its key is freed
		// with it.
		e.takeOut(m, mt, key, false)
	} else if owns {
		// A copy of what the map holds, with its own counts.
		e.keepAt(room, elem)
	}
	e.line("br label %" + done)
	e.mark(none)
	e.setTag(at, dt, mir.AltAbsent)
	e.line("br label %" + done)
	e.mark(done)
}

// pop emits RvPop: the destination, an optional, becomes the last element of a slice,
// which is shorter by one then, or nothing where the slice is empty. The element leaves
// its place with everything it owns, and nothing reads or frees that place again: it is
// past the end of the slice, where the next element to come is stored as a first value.
func (e *emitter) pop(s mir.Stmt) {
	T := e.p.Types
	from, st := e.address(s.Base)
	elem := T.Elem(e.under(st))
	at, dt := e.address(s.Dest)
	held := e.def("load " + sliceType + ", ptr " + from)
	data, length := e.part(sliceType, held, 0), e.part(sliceType, held, 1)
	have, none, done := e.label("have"), e.label("none"), e.label("done")
	e.line("br i1 " + e.def("icmp eq i64 "+length+", 0") + ", label %" + none + ", label %" + have)
	e.mark(have)
	left := e.def("sub i64 " + length + ", 1")
	e.line("store i64 " + left + ", ptr " + e.def("getelementptr inbounds "+sliceType+", ptr "+from+", i32 0, i32 1"))
	e.setTag(at, dt, mir.AltPresent)
	e.move(e.payload(at, dt), e.def("getelementptr inbounds "+e.ty(elem)+", ptr "+data+", i64 "+left), elem)
	if e.opts.Sanitize {
		e.spare(e.def("load "+sliceType+", ptr "+from), elem, true)
	}
	e.line("br label %" + done)
	e.mark(none)
	e.setTag(at, dt, mir.AltAbsent)
	e.line("br label %" + done)
	e.mark(done)
}

// equalAlternatives emits the body of the function that compares two values of an
// optional or a union type at %a and %b: they are equal when they are the same
// alternative and hold equal values.
func (e *emitter) equalAlternatives(u types.Type) {
	T := e.p.Types
	tag := e.tag("%a", u)
	e.line("br i1 " + e.def("icmp eq i8 "+tag+", "+e.tag("%b", u)) + ", label %tags, label %differ")
	e.mark("tags")
	cases := []string{}
	for alt := 0; alt < mir.Alternatives(T, u); alt++ {
		if mir.Holds(T, u, alt) != types.Invalid {
			cases = append(cases, "i8 "+strconv.Itoa(alt)+", label %alt"+strconv.Itoa(alt))
		}
	}
	e.line("switch i8 " + tag + ", label %equal [ " + strings.Join(cases, " ") + " ]")
	for alt := 0; alt < mir.Alternatives(T, u); alt++ {
		holds := mir.Holds(T, u, alt)
		if holds == types.Invalid {
			continue
		}
		e.mark("alt" + strconv.Itoa(alt))
		e.line("ret i1 " + e.equalAt(holds, e.payload("%a", u), e.payload("%b", u)))
	}
	e.mark("equal")
	e.line("ret i1 true")
	e.mark("differ")
	e.line("ret i1 false")
}

// hashAlternatives emits the body of the function that mixes a value of an optional
// or a union type at %p into the hash %h: the tag, then what the alternative holds.
func (e *emitter) hashAlternatives(u types.Type) {
	T := e.p.Types
	tag := e.tag("%p", u)
	h := e.def("call i64 " + e.rt("cb.hash.word") + "(i64 " + e.def("zext i8 "+tag+" to i64") + ", i64 %h)")
	cases := []string{}
	for alt := 0; alt < mir.Alternatives(T, u); alt++ {
		if mir.Holds(T, u, alt) != types.Invalid {
			cases = append(cases, "i8 "+strconv.Itoa(alt)+", label %alt"+strconv.Itoa(alt))
		}
	}
	e.line("switch i8 " + tag + ", label %plain [ " + strings.Join(cases, " ") + " ]")
	for alt := 0; alt < mir.Alternatives(T, u); alt++ {
		holds := mir.Holds(T, u, alt)
		if holds == types.Invalid {
			continue
		}
		e.mark("alt" + strconv.Itoa(alt))
		e.line("ret i64 " + e.hashAt(holds, e.payload("%p", u), h))
	}
	e.mark("plain")
	e.line("ret i64 " + h)
}
