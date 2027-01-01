package emit

import (
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/rtir"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/types"
)

// Unwinding.
//
// A call that a panic can come out of is an `invoke` with a pad of its own. The pad keeps
// the panic in a slot of the function and goes on to the block that MIR names for it,
// which ends in going on with the unwinding. What finds the pads is the function
// `personality` of the package `runtime`, which is written in comeback like the rest of
// what a panic does on its way; the notes there say how a panic travels.
//
// Each pad names a record: constant data that says where the call is. The records make
// the trace of a panic, and they say what happens to a panic at the call: a barrier stops
// it where a cleanup method was called, and the entry of the program stops every panic.
// To LLVM a record is the type of what the pad catches, so it goes wherever the
// optimizer takes the call. A pad that does nothing but go on unwinding is kept for its
// record, and the record says so (markEmpty, see empty): the unwinder then leaves the
// frame without entering the pad.
//
// Which calls those are is for mir.PanicsOf to say. A call it takes for one that no panic
// leaves is a plain `call`, and where it is wrong the frame would be left with nothing
// done: so every function of the program names the personality, with pads or without, and
// the search for the frame that stops a panic ends the program when it comes to a call
// that has no record.
//
// Two kinds of functions have no pad and no personality, and a panic passes them unseen.
// The functions that the emitter writes do, where they have nothing to free when a panic
// passes. And so do the functions of the package `runtime` that raise a panic and those
// it calls on its way, which may own nothing there (bare).
//
// On a target where nothing unwinds there are no pads: a call is a call, and the function
// that raises a panic ends the program.

// The marks of a record: what happens to a panic at the call. The file unwind.cb of the
// package `runtime` has the same numbers.
const (
	markHidden   = 1
	markDeferred = 2
	markBarrier  = 4
	markReport   = 8
	markEntry    = 16
	markStops    = 32
	markEmpty    = 64
	markWhole    = 128
	markValue    = 256
	markCalled   = 512
)

// What the package `runtime` is told that a method of the program is called for at its end.
// The file unwind.cb has the same numbers.
const (
	forPanic  = 1
	forError  = 2
	forFailed = 4
)

// padType is what a pad is given: the panic, and a number that nothing reads.
const padType = "{ ptr, i32 }"

// siteType is the LLVM type of a record: the offsets of two texts, the line, the column
// and the marks.
const siteType = "{ i32, i32, i32, i32, i32 }"

// flight is what the emitter knows of the panics of a program.
type flight struct {
	unwinds bool // the target unwinds
	// held is the place of the package `runtime` among the packages, or -1, and at the
	// place of each of its functions by its name there.
	held     int32
	at       map[string]int32
	panics   mir.Panics
	crossing mir.Crossing
	bare     []bool // the functions a panic passes unseen
	records  map[string]string
	// wanted has the functions of the package that the module needs so far, and pending
	// those of them that are still to be emitted.
	wanted  map[int32]bool
	pending []int32
	// turns is set in a build whose checks fail in turn, for tests.
	turns bool
	// throughC has the symbols of the functions of C that may call one of the program, which are all of
	// them where C knows one. The search for the trace of a fatal error goes on through the call of the
	// function of C, and so does an exception of C++; LLVM leaves the call without a record where it
	// takes the function for one that never unwinds. A function that the package `runtime` calls
	// too is not among them: a module has one declaration of it.
	throughC map[string]bool
}

// panicClass tells a panic from what other languages send up the stack: "CBLANG" and two zeros. The
// package `runtime` has the same number.
const panicClass = 0x43424c414e470000

// inC stands among those symbols for the functions that cb writes in C around others.
const inC = "in C"

// prepare finds what the panics of the program do.
func (e *emitter) prepare() {
	p := e.p
	fl := flight{unwinds: !e.on.WASI, held: -1, at: map[string]int32{}, records: map[string]string{}, wanted: map[int32]bool{}, pending: []int32{}}
	for i, pkg := range p.Packages {
		if pkg.Held {
			fl.held = int32(i)
		}
	}
	fl.panics = mir.PanicsOf(p)
	if broke := mir.Promised(p, fl.panics); len(broke) > 0 {
		broken("a function that must be one no panic comes out of, and is not: " + strings.Join(broke, "; "))
	}
	fl.crossing = mir.Cleanups(p, fl.panics)
	fl.throughC = map[string]bool{}
	for i, f := range p.Funcs {
		if f.Extern != "" && f.Pkg != fl.held && fl.panics.Crosses[i] {
			fl.throughC[f.Extern], fl.throughC[inC] = true, true
		}
	}
	for _, f := range p.Funcs {
		if f.Extern != "" && f.Pkg == fl.held {
			fl.throughC[f.Extern] = false
		}
	}
	fl.bare = make([]bool, len(p.Funcs))
	for i, f := range p.Funcs {
		for _, b := range f.Blocks {
			if b.Term.Kind == mir.TermAssert && b.Term.Panic == mir.PanicInjected {
				fl.turns = true
			}
		}
		if f.Extern != "" || f.Pkg == fl.held && f.NoPanic {
			fl.bare[i] = true
		}
		if f.Pkg == fl.held {
			name := strings.TrimPrefix(f.Name, p.Packages[f.Pkg].Prefix+".")
			fl.at[name] = int32(i)
		}
	}
	// The functions of the package that raise: they call the function of the unwinder
	// that does, or one another.
	for changed := true; changed; {
		changed = false
		for i, f := range p.Funcs {
			if f.Pkg != fl.held || fl.bare[i] {
				continue
			}
			for _, b := range f.Blocks {
				if b.Term.Kind == mir.TermCall && fl.bare[b.Term.Func] && fl.panics.Leaves[b.Term.Func] {
					fl.bare[i] = true
					changed = true
				}
			}
		}
	}
	e.flight = fl
	for i := range p.Funcs {
		if fl.bare[i] && fl.unwinds {
			e.ownsNothing(int32(i))
		}
	}
}

// StartsGoroutines reports whether a program has a `go` statement: it then keeps the function of the
// package `runtime` that the statement calls.
func StartsGoroutines(p mir.Program) bool {
	for _, f := range p.Funcs {
		if p.Packages[f.Pkg].Held && f.Name == p.Packages[f.Pkg].Prefix+".start" {
			return true
		}
	}
	return false
}

// keepsToThreads reports whether a goroutine of the program may be kept on its thread: by a call of
// `runtime.Pin`, which the program holds only then, or because C calls a function of it.
func keepsToThreads(p mir.Program) bool {
	for _, f := range p.Funcs {
		if p.Packages[f.Pkg].Held && f.Name == p.Packages[f.Pkg].Prefix+".Pin" {
			return true
		}
	}
	return len(mir.CalledByC(p)) > 0
}

// waitsInC reports whether the program declares a function of C that may wait for long.
func waitsInC(p mir.Program) bool {
	for _, f := range p.Funcs {
		if f.Blocking {
			return true
		}
	}
	return false
}

// hasC reports whether the program has code of C beside what the runtime calls: it declares a function of C,
// names a library or has a C file. Such code runs on the stacks of the program without asking for room. It does so
// also where no goroutine calls it: a library may install a handler of a signal before `main`.
func hasC(p mir.Program) bool {
	for _, f := range p.Funcs {
		own := p.Packages[f.Pkg].Held && p.Packages[f.Pkg].Prefix == "runtime"
		if f.Extern != "" && !strings.Contains(f.Extern, ".") && !own {
			return true
		}
	}
	return len(p.CFiles) > 0 || len(p.Libraries) > 0
}

// usesErrno reports whether the program asks for the number of the last error of C, or sets it.
func usesErrno(p mir.Program) bool {
	for _, f := range p.Funcs {
		if f.Extern == "cb.errno.set" {
			return true
		}
		for _, b := range f.Blocks {
			for _, s := range b.Stmts {
				if s.Kind == mir.StmtAssign && s.Rv == mir.RvErrno {
					return true
				}
			}
		}
	}
	return false
}

// ownsNothing holds a function that a panic passes unseen to own nothing where one
// leaves it: nothing would free it. What it holds of a copy type are strings, and those are
// the texts of the program and of the package, which no one counts or frees; a function of the
// package `runtime` makes no shared value.
func (e *emitter) ownsNothing(at int32) {
	f := e.p.Funcs[at]
	for _, b := range f.Blocks {
		if b.Term.Unwind == 0 || b.Term.Kind == mir.TermCall && !e.flight.panics.Leaves[b.Term.Func] {
			continue
		}
		seen := map[int32]bool{b.Term.Unwind: true}
		work := []int32{b.Term.Unwind}
		for next := 0; next < len(work); next++ {
			for _, s := range f.Blocks[work[next]].Stmts {
				owns := s.Kind == mir.StmtDrop && !e.p.Types.IsCopy(mir.PlaceType(e.p, f, s.Base))
				if owns || s.Kind == mir.StmtAssign && s.Rv == mir.RvRunDefers {
					broken("the function " + f.Name + " of the package `runtime`, which a panic leaves while it owns something")
				}
			}
			t := f.Blocks[work[next]].Term
			to := []int32{}
			switch t.Kind {
			case mir.TermGoto:
				to = append(to, t.Then)
			case mir.TermBranch:
				to = append(to, t.Then, t.Else)
			}
			for _, b := range to {
				if !seen[b] {
					seen[b] = true
					work = append(work, b)
				}
			}
		}
	}
}

// reports has the functions of the package `runtime` that end the program with a report. Merged into the small steps of
// the scheduler that call them, they would make each of these a call of its own.
var reports = map[string]bool{"runtime.mistaken": true, "runtime.noGuard": true, "runtime.noStack": true, "runtime.noThread": true, "runtime.strayed": true, "runtime.tooSoon": true, "runtime.cameBack": true}

// symbol returns the name of a function of the program in the module. One of the package
// `runtime` is emitted when something names it.
func (e *emitter) symbol(at int32) string {
	if e.p.Funcs[at].Pkg == e.flight.held && !e.flight.wanted[at] {
		e.flight.wanted[at] = true
		e.flight.pending = append(e.flight.pending, at)
	}
	return global(e.p.Funcs[at].Name)
}

// nothing returns what a call that the emitter writes passes for the panic to a function
// that calls `recover`: none, since only a deferred call has one.
func (e *emitter) nothing(at int32) string {
	if e.p.Funcs[at].Recovers {
		return ", ptr null"
	}
	return ""
}

// runtime returns the name of a function of the package `runtime` that the emitter calls.
func (e *emitter) runtime(name string) string {
	at, ok := e.flight.at[name]
	if !ok {
		broken("a program without the function `" + name + "` of the package `runtime`")
	}
	return e.symbol(at)
}

// Roots returns the functions of the package `runtime` that the emitter may call in a program: the program
// keeps them, and its module has those it needs. What only goroutines ask for is kept where one of its functions
// has a `go` statement, and what only channels ask for where it has a channel or a `select`, so that no pass
// spends time on it elsewhere. A function of an imported package counts, whether it is called or not.
func Roots(p mir.Program) []mir.Root {
	roots := []mir.Root{}
	for _, name := range []string{"failed", "uncomparable", "raise", "exhausted", "overflowed", "strayed", "replaced", "again", "unrecovered", "personality", "foreign", "alone", "asks", "answered", "quit", "tooSoon", "cameBack"} {
		roots = append(roots, mir.Root{Name: "runtime." + name})
	}
	for _, name := range []string{"begun", "begin", "returned", "finish", "enter", "outOfGoroutine", "leave", "ready", "answer", "comesFromC", "goesToC", "waitsInC", "backFromC", "shutsGuard", "opensGuard"} {
		roots = append(roots, mir.Root{Name: "runtime." + name, With: "runtime.start"}) // see StartsGoroutines
	}
	if hasChannels(p) {
		for _, name := range []string{"newChannel", "nextLeft", "freeChannel", "send", "receive", "shut", "choose", "waitIn", "roomOf"} {
			roots = append(roots, mir.Root{Name: "runtime." + name})
		}
	}
	return roots
}

// hasChannels reports whether a program has what the package `runtime` does for channels: a type of channels,
// without which no value is one, or a `select`, which may be one without a case that waits for ever.
func hasChannels(p mir.Program) bool {
	for t := 0; t < p.Types.NumTypes(); t++ {
		if p.Types.Kind(types.Type(t)) == types.KindChan {
			return true
		}
	}
	for _, f := range p.Funcs {
		for _, b := range f.Blocks {
			for _, s := range b.Stmts {
				if s.Kind == mir.StmtAssign && s.Rv == mir.RvSelect {
					return true
				}
			}
		}
	}
	return false
}

// ---- Records

// counted returns a constant that holds a text with its length before it, in four bytes.
func (e *emitter) counted(text string) string {
	n := len(text)
	return e.m.Constant(string([]byte{byte(n), byte(n >> 8), byte(n >> 16), byte(n >> 24)}) + text)
}

// site returns the record of a call of the function being emitted, written at span.
func (e *emitter) site(span source.Span, marks int) string {
	if e.hidden || e.apartly || e.f.Made || e.f.Pkg == e.flight.held || forCursor(written(e.f)) {
		return e.record("", "", 0, 0, marks|markHidden)
	}
	return e.placed(span, marks)
}

// forCursor reports whether a function is one of package `arena` that only cb calls, to read a
// value through a cursor: the program wrote the name of a field, and never that of the function.
func forCursor(name string) bool {
	private, ok := strings.CutPrefix(name, "arena.")
	if !ok {
		return false
	}
	private, _, _ = strings.Cut(private, "[")
	switch private {
	case "element", "field", "link", "linkMaybe", "items", "links":
		return true
	}
	return false
}

// placed is site for a call that a trace shows whatever the function is.
//
// The search for the frame that stops a panic ends at every call of a function that can
// stop one.
func (e *emitter) placed(span source.Span, marks int) string {
	if e.f.Stops && !e.hidden {
		marks |= markStops
	}
	_, line, column := e.p.File.Where(span.Start)
	return e.record(e.shownName(), e.fileName(span.Start), line, column, marks)
}

// record returns the name of a record. It names its texts by how far from itself they
// lie, so that it is the same wherever the program is loaded and lies in memory that is
// only read.
func (e *emitter) record(function string, file string, line int, column int, marks int) string {
	if !e.flight.unwinds {
		return "" // and no pad names one
	}
	key := strings.Join([]string{function, file, strconv.Itoa(line), strconv.Itoa(column), strconv.Itoa(marks)}, "\x00")
	if name, ok := e.flight.records[key]; ok {
		return name
	}
	name := "@cb.at." + strconv.Itoa(len(e.flight.records)+1)
	e.flight.records[key] = name
	offset := func(text string) string {
		return "i32 trunc (i64 sub (i64 ptrtoint (ptr " + e.counted(text) + " to i64), i64 ptrtoint (ptr " + name + " to i64)) to i32)"
	}
	e.m.Variable(name + " = internal constant " + siteType + " { " + offset(function) + ", " + offset(file) + ", i32 " + strconv.Itoa(line) + ", i32 " + strconv.Itoa(column) + ", i32 " + strconv.Itoa(marks) + " }")
	return name
}

// shownName returns what a trace calls the function being emitted: the name the program
// gives it.
func (e *emitter) shownName() string {
	name := written(e.f)
	if within, ok := e.madeFor(); ok {
		return within
	}
	parts := strings.Split(name, ".")
	last := len(parts) - 1
	switch {
	case parts[last] == "$init":
		return strings.Join(parts[:last], ".") + ", setting its package variables"
	case last > 1 && parts[last-1] == "init" && parts[last] != "" && strings.Trim(parts[last], "0123456789") == "":
		return strings.Join(parts[:last], ".") // the first, the second `init` of a package
	}
	return name
}

// madeFor returns the name of the function in which the `defer` or the `go` statement stands that
// the function being emitted was made for, if it was made for one.
func (e *emitter) madeFor() (string, bool) {
	name := written(e.f)
	for _, statement := range []string{".defer", ".go"} {
		at := strings.LastIndex(name, statement)
		if !e.f.Made || at <= 0 {
			continue
		}
		if number := name[at+len(statement):]; number != "" && number[0] >= '0' && number[0] <= '9' {
			return name[:at], true
		}
	}
	return "", false
}

// ---- Pads

// invoke emits a call that a panic may come out of. into is what stands before the call,
// for one that yields something. pad emits what happens with the panic, which is given to
// it, and ends the block it stands in.
//
// The pad is reached from this call alone, so no value is chosen in it by where the panic
// comes from: a `phi` at the start of a pad may be given by LLVM what is written only
// after the call has returned (issue 240379 of llvm-project).
func (e *emitter) invoke(into string, call string, record string, pad func(panicked string)) {
	next, landing := e.label("ok"), e.label("pad")
	e.line(into + "invoke " + call + " to label %" + next + " unwind label %" + landing)
	e.mark(next)
	e.behind(func() {
		e.mark(landing)
		e.landings = true
		got := e.def("landingpad " + padType + " cleanup catch ptr " + record)
		pad(e.def("extractvalue " + padType + " " + got + ", 0"))
	})
	e.personal = true
}

// behind has blocks stand behind all others of the function, where only a panic leads to.
func (e *emitter) behind(blocks func()) {
	body := e.body
	e.body = []string{}
	blocks()
	e.pads = append(e.pads, e.body...)
	e.body = body
}

// slotOfPanic returns the slot that keeps the panic while the function unwinds.
func (e *emitter) slotOfPanic() string {
	if e.panicked == "" {
		e.panicked = "%panicked"
		e.head = append(e.head, "  %panicked = alloca ptr")
		if e.f.Stops {
			// The deferred calls look here for a panic to recover at a return too.
			e.head = append(e.head, "  store ptr null, ptr %panicked")
		}
		e.takes(e.layout.Pointer)
	}
	return e.panicked
}

// onward keeps a panic, unless it is kept already (""), and goes to the block that MIR
// names for it, or out of the function when there is none.
func (e *emitter) onward(panicked string, to int32) {
	if panicked != "" {
		e.line("store ptr " + panicked + ", ptr " + e.slotOfPanic())
	}
	if to != 0 {
		e.line("br label %b" + strconv.Itoa(int(to)))
		return
	}
	e.resumes = true
	e.line("br label %resume")
}

// resume goes on with the unwinding. It is a call, and one that unwinds: once the
// function is inlined, what it unwinds to is the pad of the call it was inlined at.
//
// A function that can stop a panic is where the search for it ended, so the panic is
// raised once more there when no deferred call recovered it. The search goes on from the
// call, whose pad leads out of the function.
func (e *emitter) resume(panicked string) {
	if e.f.Stops && !e.hidden {
		e.invoke("", "void "+e.runtime("again")+"(ptr "+panicked+")", e.record("", "", 0, 0, markHidden|markEmpty), e.onwards)
		e.line("unreachable")
		return
	}
	e.onwards(panicked)
}

// onwards has the unwinder go on with a panic whose search went past this function.
func (e *emitter) onwards(panicked string) {
	e.m.Declare("void @_Unwind_Resume(ptr)")
	e.line("call void @_Unwind_Resume(ptr " + panicked + ")")
	e.line("unreachable")
}

// apart keeps the calls of the function under construction as calls, for a function that
// raises a panic. A function takes over the personality of what is inlined into it, and
// the search would then stop at the calls here, which have no record.
func (e *emitter) apart() {
	for i, line := range e.body {
		call := strings.HasPrefix(line, "  call ") || strings.HasPrefix(line, "  %") && strings.Contains(line, " = call ")
		if call && !strings.Contains(line, " @llvm.") {
			text, at, found := strings.Cut(line, ", !dbg ")
			e.body[i] = text + " noinline"
			if found {
				e.body[i] += ", !dbg " + at
			}
		}
	}
}

// leaving emits a call after which the function goes on, and which a panic may leave for
// the block to: plain where no panic can pass it.
func (e *emitter) leaving(may bool, into string, call string, span source.Span, to int32) {
	if !may || !e.flight.unwinds || e.sealed {
		e.line(into + "call " + call)
		return
	}
	e.invoke(into, call, e.site(span, e.empty(to)), func(panicked string) {
		e.onward(panicked, to)
	})
}

// empty returns markEmpty for the record of a call whose pad does nothing but go on with
// the unwinding, the panic going to the block to: the unwinder then leaves the frame
// without entering the pad, which spares it a stop and a start again for every such frame
// a panic passes. The pad keeps the panic in the slot of the function, which nothing reads
// in a function that cannot stop a panic, and goes on. So it is empty where MIR names no
// block for the panic, or a block that only goes on unwinding, with nothing in it on the
// way, in a function that cannot stop a panic: one that can raises it once more instead.
// In a build for the sanitizer the block takes the marks off the frame as well, so there
// the pad is empty only in a function that sets none.
func (e *emitter) empty(to int32) int {
	if !e.flight.unwinds || e.sealed || e.f.Stops && !e.hidden {
		return 0
	}
	if to == 0 {
		return markEmpty // the pad goes straight to %resume, which takes no marks off
	}
	if e.opts.Sanitize && e.marking() {
		return 0
	}
	seen := map[int32]bool{}
	for !seen[to] {
		seen[to] = true
		b := e.f.Blocks[to]
		if len(b.Stmts) != 0 {
			return 0
		}
		switch b.Term.Kind {
		case mir.TermResume:
			return markEmpty
		case mir.TermGoto:
			to = b.Term.Then
		default:
			return 0
		}
	}
	return 0
}

// marking reports whether the function under construction sets marks on its frame, in a
// build for the sanitizer, that unmark takes off where it returns or unwinds.
func (e *emitter) marking() bool {
	for _, b := range e.f.Blocks {
		for _, s := range b.Stmts {
			if len(leaves(s)) > 0 {
				return true
			}
		}
		if len(gives(b.Term)) > 0 {
			return true
		}
	}
	return false
}

// freeing emits a call that frees a value of a type. A panic never comes out of one: a
// cleanup method it would leave is a barrier. But the search for the frame that stops the
// panic goes on past the barrier, for the trace of the fatal error that it becomes, so
// the call has a record where the method can panic.
func (e *emitter) freeing(t types.Type, into string, call string) {
	if !e.flight.unwinds || e.sealed || !e.flight.crossing.Crossed(e.p, t) {
		e.line(into + "call " + call)
		return
	}
	e.invoke(into, call, e.site(e.span, 0), func(string) {
		e.mistaken("a panic came out of the code that frees a value")
	})
}

// cleaning emits the call of the cleanup method of a type, behind a barrier where it can
// panic.
func (e *emitter) cleaning(method int32, t types.Type) {
	call := "void " + e.symbol(method) + "(ptr %p" + e.nothing(method) + ")"
	if !e.flight.unwinds || !e.flight.panics.Crosses[method] {
		e.line("call " + call)
		return
	}
	name := e.p.Types.String(t)
	freed := strings.TrimSuffix(article(name), name) + "`" + name + "`"
	barrier := e.record(e.p.Funcs[method].Name, freed, 0, 0, markBarrier|markHidden)
	e.invoke("", call, barrier, func(string) {
		e.mistaken("a panic came out of a cleanup method")
	})
}

// mistaken ends the block with the end of the program, for a mistake of the compiler.
func (e *emitter) mistaken(what string) {
	text := "cb made a mistake: " + what + "; please report it"
	e.line("call void " + e.rt("cb.mistake") + "(ptr " + e.m.Constant(text) + ", i64 " + strconv.Itoa(len(text)) + ")")
	e.line("unreachable")
}

// close ends the blocks of the function under construction: the pads come last, and after
// them the block that leaves the function.
func (e *emitter) close() {
	e.body = append(e.body, e.pads...)
	e.pads = []string{}
	if e.resumes {
		e.mark("resume")
		e.resume(e.def("load ptr, ptr " + e.slotOfPanic()))
		e.body = append(e.body, e.pads...)
		e.pads = []string{}
	}
}

// personality returns what the definition of the function under construction ends with.
func (e *emitter) personality() string {
	if !e.personal || !e.flight.unwinds {
		return ""
	}
	e.personalities = true
	return personality
}

// personality names the function that the unwinder asks about a frame.
const personality = " personality ptr @cb.personality"

// asked reports whether the module needs the personality: something in it raises a panic,
// or a call has a pad, which LLVM accepts only in a function that names one. A program
// that raises none has pads all the same where it calls through an interface.
func (e *emitter) asked() bool {
	return e.personalities && (e.landings || e.raises())
}

// raises reports whether the module has a function that raises a panic, or that starts the
// search of a fatal error.
func (e *emitter) raises() bool {
	for i := range e.p.Funcs {
		if e.flight.bare[i] && e.flight.wanted[int32(i)] && e.p.Funcs[i].Extern == "" && e.flight.panics.Leaves[i] {
			return true
		}
	}
	return false
}

// shim returns the function that the unwinder calls for every frame: it calls the one in
// the package `runtime` the way functions of comeback are called. What goes up the stack may
// come from another language, and there is another function for that.
func (e *emitter) shim() string {
	return "; what the unwinder of the system asks about every frame\n" +
		"define internal i32 @cb.personality(i32 %version, i32 %actions, i64 %class, ptr %panicked, ptr %context)" + e.attributes() + " {\nentry:\n" +
		"  %own = icmp eq i64 %class, " + strconv.Itoa(panicClass) + "\n" +
		"  br i1 %own, label %ours, label %other\n" +
		"ours:\n" +
		"  %reason = call i32 " + e.runtime("personality") + "(i32 %actions, ptr %panicked, ptr %context)\n" +
		"  ret i32 %reason\n" +
		"other:\n" +
		"  %others = call i32 " + e.runtime("foreign") + "(i32 %actions, ptr %context)\n" +
		"  ret i32 %others\n}"
}

// ---- What raises a panic

// raising emits a call of a function of the package `runtime` that does not come back: it
// raises a panic, which leaves the function for the block to. The call has the record.
func (e *emitter) raising(call string, record string, span source.Span, to int32) {
	// The panic is made of memory: where there is none, the message says where it was
	// asked for.
	e.requests(span)
	e.where(span)
	if !e.flight.unwinds || e.sealed {
		e.line("call " + call)
	} else {
		e.invoke("", call, record, func(panicked string) {
			e.onward(panicked, to)
		})
	}
	e.line("unreachable")
}

// requests notes where in the program the statement is that may ask for memory now.
func (e *emitter) requests(span source.Span) {
	pos, size := e.position(span)
	e.rt("cb.alloc")
	at, length := e.noted()
	e.line("store ptr " + pos + ", ptr " + at)
	e.line("store i64 " + size + ", ptr " + length)
}

// noted returns the two addresses where a function notes which statement asks for memory: those
// of the address and of the length of a text. Where several threads run the program, they are in
// the record of the goroutine, which stays where it is while the function runs.
func (e *emitter) noted() (at string, length string) {
	if !e.on.Threads {
		return "@cb.alloc.at", "@cb.alloc.at.n"
	}
	if !e.noting {
		e.noting = true
		e.head = append(e.head, "  %cb.self = call ptr "+e.rt("cb.go.self")+"()"+e.located())
		e.head = append(e.head, "  %cb.asks = getelementptr inbounds i8, ptr %cb.self, i64 "+strconv.Itoa(rtir.StackAsks))
		e.head = append(e.head, "  %cb.asks.n = getelementptr inbounds i8, ptr %cb.self, i64 "+strconv.Itoa(rtir.StackAsks+8))
	}
	return "%cb.asks", "%cb.asks.n"
}

// notes writes the record of the `go` statement that is about to start a goroutine, or of the call
// of a function that does or that waits, where a report finds it: see mir.Func.Noted.
func (e *emitter) notes(record string) {
	e.noted()
	at := e.def("getelementptr inbounds i8, ptr %cb.self, i64 " + strconv.Itoa(rtir.StackNoted))
	e.line("store ptr " + record + ", ptr " + at)
}

// where notes where in the program the statement is that may panic now, on a target where
// a panic has no trace to say it.
func (e *emitter) where(span source.Span) {
	if e.flight.unwinds {
		return
	}
	pos, size := e.position(span)
	e.line("call void " + e.rt("cb.panic.where") + "(ptr " + pos + ", i64 " + size + ")")
}

// panicWith emits TermPanic: the value becomes an interface value that the panic owns.
func (e *emitter) panicWith(t mir.Term) {
	raise := e.runtime("raise")
	f := e.p.Funcs[e.flight.at["raise"]]
	holder := f.Locals[f.Params[0]].Type
	at := ""
	if e.p.Types.IsDynamic(t.A.Type) {
		at = e.pointer(t.A)
	} else {
		e.requests(t.Span)
		at = e.room(holder)
		e.holding(at, holder, t.A)
	}
	record := ""
	if marks := e.empty(t.Unwind); e.f.Pkg == e.flight.held {
		record = e.site(t.Span, marks) // the trace starts at the call that led to the package
	} else {
		record = e.placed(t.Span, marks)
	}
	e.raising("void "+raise+"("+e.from(e.signature(f).params[0], at)+")", record, t.Span, t.Unwind)
}

// holding makes the interface value at an address one that owns an operand.
func (e *emitter) holding(at string, dt types.Type, o mir.Operand) {
	word := e.word(at)
	if e.inline(o.Type) {
		// The bytes of the word that the value does not fill are zero.
		e.line("store ptr null, ptr " + word)
		e.put(word, o)
		e.kept(o, word)
	} else {
		box := e.def("call ptr " + e.rt("cb.alloc") + "(i64 " + e.size(o.Type) + ")")
		e.put(box, o)
		e.kept(o, box)
		e.line("store ptr " + box + ", ptr " + word)
	}
	e.line("store ptr " + e.itab(o.Type, dt) + ", ptr " + at)
}

// turned returns the test that a check holds, in a build whose checks fail in turn: it
// holds unless its turn has come. The second result is the kind of the check that failed.
func (e *emitter) turned(ok string, kind mir.PanicKind) (string, string) {
	number := strconv.Itoa(int(kind))
	if !e.flight.turns || e.f.Pkg == e.flight.held {
		return ok, number
	}
	turn := e.def("call i1 " + e.rt("cb.inject.turn") + "()")
	which := e.def("select i1 " + turn + ", i64 " + strconv.Itoa(int(mir.PanicInjected)) + ", i64 " + number)
	return e.def("and i1 " + ok + ", " + e.def("xor i1 "+turn+", true")), which
}

// failing emits a check that raises a panic when it does not hold: x and y are the numbers
// it compared, as 64 bits, and above says that the one that is wrong is the bits of an
// unsigned number.
func (e *emitter) failing(t mir.Term, ok string, x string, above bool, y string) {
	ok, kind := e.turned(ok, t.Panic)
	fail := e.label("fail")
	e.line("br i1 " + ok + ", label %b" + strconv.Itoa(int(t.Then)) + ", label %" + fail)
	e.mark(fail)
	bits := "0"
	if above {
		bits = "1"
	}
	e.raising("void "+e.runtime("failed")+"(i64 "+kind+", i64 "+x+", i8 "+bits+", i64 "+y+")", e.site(t.Span, e.empty(t.Unwind)), t.Span, t.Unwind)
}

// wide reports whether a type is an unsigned integer type of 64 bits.
func (e *emitter) wide(t types.Type) bool {
	return t != types.Invalid && e.isInt(t) && !e.isSigned(t) && e.ty(t) == "i64"
}

// unsigned finds, for each local of a function, whether it holds the bits of an unsigned
// number of 64 bits: an index of such a type is kept as an `int`, and a panic about it
// says the number that the program has.
func (e *emitter) unsigned(f mir.Func) []bool {
	out := make([]bool, len(f.Locals))
	for _, b := range f.Blocks {
		for _, s := range b.Stmts {
			if s.Kind == mir.StmtAssign && s.Rv == mir.RvConvert && !s.Dest.Global && len(s.Dest.Proj) == 0 && e.wide(s.A.Type) {
				out[s.Dest.Root] = true
			}
		}
	}
	return out
}

// above reports whether an operand is the bits of an unsigned number of 64 bits.
func (e *emitter) above(o mir.Operand) bool {
	if o.Reads() && !o.Place.Global && len(o.Place.Proj) == 0 && e.bitsOf[o.Place.Root] {
		return true
	}
	return e.wide(o.Type)
}

// ---- The value of a panic in a report

// texted reports whether a type has the method `Error() string`.
func (e *emitter) texted(t types.Type) bool {
	T := e.p.Types
	sel := T.Lookup(t, "Error")
	if sel.Kind != types.MethodSel || sel.Method.Unsafe || sel.Method.Mode == types.ModeInout || sel.Method.Mode == types.ModeSink || sel.Method.Func < 0 {
		return false
	}
	sig := sel.Method.Sig
	return T.Count(sig) == 0 && T.Count(T.Results(sig)) == 1 && T.At(T.Results(sig), 0) == types.String
}

// shows writes, for every type that an interface value may hold and that has a text of
// its own, the function that the report calls for it.
func (e *emitter) shows() {
	for i := 0; i < len(e.typeList); i++ {
		if e.texted(e.typeList[i]) {
			e.thunk(e.typeList[i], "Error", -1, false)
		}
	}
}

// show returns the function that writes the value of a panic, the interface value at p,
// into a report: its text when its type has a method `Error`, the value itself when it is
// a string, a number or a boolean, and the name of its type otherwise. It returns 1 when
// the value has a text. The method is called behind a barrier: a panic that leaves it is a
// fatal error.
func (e *emitter) show() string {
	T := e.p.Types
	state := e.aside()
	d := e.def("load ptr, ptr " + e.table("%p"))
	number := e.def("load i64, ptr " + d)
	value := e.def("call ptr " + e.rt("cb.iface.value") + "(ptr %p)")
	// The line starts once the method has returned, which may write lines of its own.
	prefix := func() {
		e.line("call void " + e.rt("cb.out.bytes") + "(ptr " + e.m.Constant("panic: ") + ", i64 7)")
	}
	cases, at := []string{}, len(e.body)
	e.line("") // the switch, once its cases are known
	for i := 0; i < len(e.typeList); i++ {
		t := e.typeList[i]
		if !e.texted(t) && !T.IsBasic(e.under(t)) {
			continue
		}
		label := "type" + strconv.Itoa(i+1)
		cases = append(cases, "i64 "+strconv.Itoa(i+1)+", label %"+label)
		e.mark(label)
		if !e.texted(t) {
			prefix()
			e.printed(e.def("load "+e.ty(t)+", ptr "+value), t)
			e.line("ret i32 1")
			continue
		}
		method := T.Lookup(t, "Error").Method.Func
		text := e.slot(stringType)
		// What the method itself writes goes where the output of the program goes.
		e.line("call void " + e.rt("cb.out.normal") + "()")
		thunk := e.thunk(t, "Error", -1, false)
		call := e.calls(e.signature(e.p.Funcs[method]), thunk, []string{"ptr " + value}, []string{text})
		if e.flight.unwinds {
			e.line("call void " + e.runtime("asks") + "(i64 " + strconv.Itoa(forPanic) + ")")
		}
		if e.flight.unwinds && e.flight.panics.Crosses[method] {
			e.invoke(call.into, call.text, e.record(e.p.Funcs[method].Name, T.String(t), 0, 0, markReport|markHidden), func(string) {
				e.mistaken("a panic came out of the method `Error` of a value that a panic holds")
			})
		} else {
			if !e.flight.unwinds {
				name := e.p.Funcs[method].Name
				e.line("call void " + e.rt("cb.panic.asks") + "(ptr " + e.m.Constant(name) + ", i64 " + strconv.Itoa(len(name)) + ")")
			}
			e.line(call.into + "call " + call.text)
		}
		e.lands(call)
		if e.flight.unwinds {
			e.line("call void " + e.runtime("answered") + "()")
		}
		e.line("call void " + e.rt("cb.out.error") + "()")
		prefix()
		e.printed(e.def("load "+stringType+", ptr "+text), types.String)
		e.dropAt(text, types.String)
		e.line("ret i32 1")
	}
	e.body[at] = "  switch i64 " + number + ", label %other [ " + strings.Join(cases, " ") + " ]"
	e.mark("other")
	name := e.def("load ptr, ptr " + e.def("getelementptr inbounds "+rtir.DescriptorType+", ptr "+d+", i32 0, i32 "+strconv.Itoa(rtir.DescName)))
	size := e.def("load i64, ptr " + e.def("getelementptr inbounds "+rtir.DescriptorType+", ptr "+d+", i32 0, i32 "+strconv.Itoa(rtir.DescNameLen)))
	prefix()
	e.line("call void " + e.rt("cb.out.byte") + "(i8 40)")
	e.line("call void " + e.rt("cb.out.bytes") + "(ptr " + name + ", i64 " + size + ")")
	e.line("call void " + e.rt("cb.out.byte") + "(i8 41)")
	e.line("ret i32 0")
	e.guard("cb made a mistake: a panic holds no value; please report it")
	e.close()
	lines := []string{"; writes the value of a panic, and returns 1 when it has a text", "define internal i32 @cb.value.show(ptr %p)" + e.attributes() + e.personality() + " {", "entry:"}
	lines = append(lines, e.head...)
	lines = append(lines, e.body...)
	lines = append(lines, "}")
	e.back(state)
	return strings.Join(lines, "\n")
}
