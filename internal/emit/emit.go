// Package emit turns MIR into LLVM IR.
//
// Every local of a function is a slot on the stack that statements load from and
// store to; LLVM's own passes turn the slots into registers. A boolean is a byte that
// holds 0 or 1. A string is a pointer, a length and the address of the count its bytes
// are shared under; a slice is a pointer, a length and a capacity. Structs, arrays, the
// values with alternatives and interface values live in
// memory and are copied as bytes: a function receives the address of a copy made for
// it, and returns its results through addresses the caller passes.
//
// The IR names no target triple and uses nothing that differs between the versions of
// LLVM that cb supports, so one text serves every version. What differs between
// targets comes from the target the program is built for: the width of a pointer, the
// name of the entry, the room a frame may take, and how the support routines call the
// C library.
package emit

import (
	"math"
	"path"
	"sort"
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/llvmir"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/rtir"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/target"
	"github.com/comeback-lang/comeback/internal/types"
)

// Options says how to emit.
type Options struct {
	Sanitize bool          // mark every function for AddressSanitizer
	Races    target.Races  // mark functions for ThreadSanitizer, and which
	Target   target.Target // what the program is built for; the zero Target is the machine cb runs on
	Lines    bool          // write debug line information: see lines.go
	Whole    bool          // LLVM is asked to leave the program as it is: see referenceNode
	// Frames holds the sizes of frames that turned out larger than was counted for them, by
	// the name of the function: see Larger.
	Frames map[string]int64
	// wrong, when set, is a layout other than the target's, which the tests give the
	// emitter to see the checks of the program catch it.
	wrong types.Layout
}

type emitter struct {
	p      mir.Program
	opts   Options
	on     target.Target // the target the program is built for
	layout types.Layout  // its e.layout, by which the emitter computes the room of a value
	m      llvmir.Module
	rarely string                // the node on a branch that is hardly ever taken, once there is one
	used   map[string]bool       // the support routines the program calls
	eqs    map[types.Type]string // the functions that compare two values of a type kept in memory
	hashes map[types.Type]string // the functions that hash a value of a type, for the keys of maps
	descs  map[types.Type]string // the descriptors of the map types
	clones map[types.Type]string // the functions that make the bytes of a value a copy of its own
	// keyDescs has the descriptors of the map types for an entry whose value left it.
	keyDescs map[types.Type]string
	made     []string            // helper functions generated on the way, in order
	absent   map[types.Type]bool // the optional types that the program has a constant `none` of
	// addressed has the types whose addresses the program can look at, and watched what that says of each
	// type asked for so far.
	addressed mir.Addressed
	watched   map[types.Type]bool
	tys       map[types.Type]string // the LLVM type of each type asked for so far
	drops     map[types.Type]string // the functions that free what a value of a type owns
	deletes   map[deletion]string   // the functions that delete from a map of a type
	keeps     map[types.Type]string // the functions that take a count for every string a value of a type holds
	sized     []types.Type          // the types with alternatives whose room the compiler computed itself, in order

	// Interface values: see iface.go.
	typeDescs  map[types.Type]string // the descriptors of the types an interface value may hold
	typeList   []types.Type          // those types, in the order of their numbers
	itabs      map[string]string     // the method tables, by type and interface type
	thunks     map[string]string     // the functions in the method tables, by type and method
	found      map[types.Type]string // the functions that find a method table, by interface type
	finderList []types.Type          // those interface types, in order
	fits       map[types.Type]bool   // the types whose values are kept in the second word
	twins      bool                  // the program lends a place for writing as an interface value: see iface.go
	entries    map[string]string     // the functions written for function values and deferred calls
	inlined    []types.Type          // those types, in order

	// The function being emitted.
	f      mir.Func
	head   []string // the entry block: the slots
	body   []string
	n      int      // numbers the values and labels of the function
	addr   []string // for each local, the address of its slot
	direct []string // for a Ref parameter, the address it stands for
	nears  []near   // the copies of what the loops read of large values that are lent
	loops  []bool   // the blocks that lie in loops, once that was asked for
	defers string   // the address of the list of deferred calls, when the function has one
	// putOff has the deferred calls of a function that needs no list of them, in the order in
	// which they are put off, and records what it keeps of each (see mir.PutOff).
	putOff []int32
	// block is the one being emitted, ways has the cases of each `select` of the function that
	// were met so far, by its block, and chose the block of the `select` for each target of one.
	block   int32
	ways    map[int32][]way
	chose   map[int32]int32
	records map[int32]record
	// asks is set when the statement being emitted calls a routine that may ask for
	// memory; allocating lists those routines.
	asks       bool
	allocating map[string]bool
	// ofC holds the functions of C that the module may declare for the support
	// routines and for the emitter's own code. A program that declares one of them
	// with `extern` shares that declaration: a module has one for a symbol.
	ofC map[string]rtir.CFunction
	// externs holds the declaration the module has for each function of C that the
	// program declares with `extern`, by symbol.
	externs map[string]string
	// onlyInC has the number of each function of C that is called through one that cb writes in C (see mir.ThroughC),
	// by its place among the functions of the program, and index the place of the function being emitted.
	onlyInC map[int32]int
	index   int32
	// calledInC has the number of each function that C calls through one that cb writes in C (see mir.CalledThroughC).
	calledInC map[int32]int
	// twoForms has the functions that C may have at two addresses (see mir.Program.TwoForms), and swaps is set once the
	// function is there that exchanges a pointer to one of them.
	twoForms  [][2]int32
	swaps     bool
	setsErrno []bool // by function, whether C may call it and it may come to `c.SetErrno`: see border
	// bordered has the names for C of the functions that the module defines: a header may declare one, and the program
	// call it by that.
	bordered map[string]bool
	// guarded is set when the function has a second check of an index, a bound, a
	// position or a tag: it then gets the block those checks leave to.
	guarded bool
	// frame is the room the slots of the function take, in bytes, and frames counts
	// the functions that were emitted in two parts because theirs is large.
	frame  int64
	frames int

	// Panics: see unwind.go. flight is what holds for the program, and the rest is the
	// function being emitted: its pads, the slot that keeps a panic, and whether a
	// panic leaves it (resumes). personal is set when it names the personality, sealed
	// when a panic passes it unseen, and hidden when the emitter wrote it, so that no
	// trace shows it.
	flight        flight
	awaits        mir.Awaited // what those wait for that C calls while the program begins
	personalities bool        // some function names the personality
	landings      bool        // some call has a pad
	pads          []string
	panicked      string
	resumes       bool
	personal      bool
	sealed        bool
	hidden        bool
	unwatched     bool        // the thread sanitizer watches it only where it watches everything
	apartly       bool        // the call being emitted is that of a part of the function
	first         bool        // the entry of the program calls it
	span          source.Span // the statement being emitted
	next          mir.Term    // how its block ends
	bitsOf        []bool      // the locals that hold the bits of an unsigned number: see unsigned
	noting        bool        // the function has the addresses that noted returns
	unmade        []bool      // the strings made of bytes that are read where the bytes are: see mir.ReadInPlace
	lines         lines       // the debug line information of the module: see lines.go

	// The records that describe the functions a trace can show, and the number of each in
	// their table: see announced.
	described     map[description]int
	describedList []description
	worked        map[string]work // what the functions do that cb made for types: see works
}

// Emit returns the LLVM IR of a program.
func Emit(p mir.Program, opts Options) string {
	e := emitter{p: p, opts: opts, used: map[string]bool{}, eqs: map[types.Type]string{}, hashes: map[types.Type]string{}, descs: map[types.Type]string{}, absent: map[types.Type]bool{}, made: []string{}}
	e.tys, e.sized = map[types.Type]string{}, []types.Type{}
	e.addressed, e.watched = mir.FindAddressed(p), map[types.Type]bool{}
	e.drops, e.keeps = map[types.Type]string{}, map[types.Type]string{}
	e.deletes, e.worked = map[deletion]string{}, map[string]work{}
	e.keyDescs = map[types.Type]string{}
	e.clones = map[types.Type]string{}
	e.typeDescs, e.typeList = map[types.Type]string{}, []types.Type{}
	e.itabs, e.thunks = map[string]string{}, map[string]string{}
	e.found, e.finderList = map[types.Type]string{}, []types.Type{}
	e.fits, e.inlined = map[types.Type]bool{}, []types.Type{}
	e.entries = map[string]string{}
	e.on = target.Or(opts.Target)
	if opts.Sanitize || opts.Races != target.NoRaces {
		e.on = e.on.Watch(opts.Races)
	}
	e.on.Threads = StartsGoroutines(p)
	e.on.Pins, e.on.WaitsLong, e.on.HasC = keepsToThreads(p), waitsInC(p), hasC(p)
	e.on.UsesErrno = e.on.HasC || usesErrno(p)
	e.setsErrno = mir.MayCome(p, "cb.errno.set")
	e.described, e.describedList = map[description]int{}, []description{}
	e.layout = e.on.Layout
	if opts.wrong.Pointer != 0 {
		e.layout = opts.wrong
	}
	e.twins = lendsForWriting(p)
	e.allocating = rtir.Allocating()
	e.ofC = rtir.CFunctions(e.on)
	e.externs = map[string]string{}
	e.onlyInC = map[int32]int{}
	for i, at := range mir.ThroughC(p) {
		e.onlyInC[at] = i + 1
	}
	e.bordered = map[string]bool{}
	for _, at := range mir.CalledByC(p) {
		e.bordered[p.Funcs[at].Symbol] = true
	}
	e.twoForms = p.TwoForms()
	e.calledInC = map[int32]int{}
	for i, at := range mir.CalledThroughC(p) {
		e.calledInC[at] = len(e.onlyInC) + i + 1
		e.bordered[p.Funcs[at].Symbol] = false // the module declares the one in C
	}
	e.m = llvmir.New(path.Base(strings.ReplaceAll(p.File.Path, "\\", "/")))
	e.begin(e.mainFile())
	for _, g := range p.Globals {
		e.m.Variable(global(g.Name) + " = internal global " + e.ty(g.Type) + " zeroinitializer" + e.globalNode(g))
	}
	e.prepare()
	e.awaits = mir.Awaits(p)
	if len(e.awaits.Stages) > 0 {
		e.m.Variable(begun + " = internal global i32 0")
	}
	functions := []string{}
	for i := range p.Funcs {
		// A function of the package `runtime` comes when something needs it.
		if p.Funcs[i].Pkg == e.flight.held {
			continue
		}
		if _, used := e.onlyInC[int32(i)]; p.OnlyInC(p.Funcs[i]) && !used {
			// Nobody calls it, and there is no function of C around it.
			continue
		}
		functions = append(functions, e.function(int32(i)))
	}
	for _, at := range mir.CalledByC(p) {
		functions = append(functions, e.border(at, e.awaits.For[at]))
	}
	entry := e.entryPoint()
	// What is written from here on may need more routines, and those more functions of
	// the package `runtime`, until nothing is missing.
	shim, show, first, seek, groups := "", "", "", "", []rtir.Group{}
	finders, rooms := []string{}, []string{}
	for settled := false; !settled; {
		settled = true
		groups = rtir.Select(e.used, e.on)
		for _, g := range groups {
			for _, name := range g.Calls {
				e.runtime(name)
			}
		}
		if first == "" && (e.used["cb.go.first"] || e.used["cb.go.switch"]) {
			first = e.goroutineEntry()
		}
		if seek == "" && e.used[seeks] {
			seek = e.seeker()
		}
		if shim == "" && e.asked() {
			shim = e.shim()
		}
		if e.used["cb.value.show"] {
			e.shows()
		}
		for len(e.flight.pending) > 0 {
			settled = false
			at := e.flight.pending[0]
			rest := []int32{}
			rest = append(rest, e.flight.pending[1:]...)
			e.flight.pending = rest
			functions = append(functions, e.function(at))
		}
		if !settled {
			continue
		}
		// These are written for every type that an interface value can hold, and for
		// every type whose room the program must check, as far as those are known. They
		// are written again if they brought something new.
		types, seen, routines := len(e.typeList), len(e.finderList), len(e.used)
		if e.used["cb.value.show"] {
			show = e.show()
		}
		finders, rooms = e.finders(), e.rooms()
		settled = len(e.flight.pending) == 0 && len(e.typeList) == types &&
			len(e.finderList) == seen && len(e.used) == routines && (shim != "" || !e.asked())
		if settled && !e.on.WASI && !e.used["cb.stack.over"] {
			// The first function that is deep brings the report of an overflow, and with it
			// functions of the package `runtime`. Whoever looks for the record of the goroutine
			// finds it on a stack that the program has made.
			if asks, _ := e.deepOf(groups, functions, finders, []string{show, shim, seek}); len(asks) > 0 || e.used["cb.stack.room"] || e.used["cb.go.self"] {
				e.rt("cb.stack.over")
				settled = false
			}
		}
	}
	asks, leaves := map[string]bool{}, map[string]bool{}
	if e.used["cb.stack.over"] {
		asks, leaves = e.deepOf(groups, functions, finders, []string{show, shim, seek})
		entry = e.onItsStack(entry)
	}
	for _, text := range finders {
		e.made = append(e.made, text)
	}
	if show != "" {
		e.made = append(e.made, show)
	}
	if shim != "" {
		e.made = append(e.made, shim)
	}
	if seek != "" {
		e.made = append(e.made, seek)
	}
	before := []string{}
	if e.on.WASI && e.used["cb.stack.room"] {
		// Where the stack ends is found before anything else runs.
		before = append(before, "  call void @cb.stack.init()")
	}
	for _, line := range rooms {
		before = append(before, line)
	}
	before = append(before, "")
	groups = rtir.Select(e.used, e.on)
	provided := map[string]bool{"cb.value.show": true, seeks: true}
	for _, g := range groups {
		for _, r := range g.Routines {
			provided[r] = true
		}
		for _, d := range g.Declares {
			e.m.Declare(d)
		}
		e.unwatched = g.Unwatched
		e.m.Variable(e.asking(e.marked(g.Text), asks, leaves))
	}
	if len(e.describedList) > 0 && shim != "" {
		e.m.Variable(e.descriptions())
	}
	for _, name := range sortedNames(e.used) {
		if !provided[name] {
			broken("a call of the support routine " + name + ", which does not exist")
		}
	}
	if len(e.flight.pending) > 0 {
		broken("a function of the package `runtime` that something needed too late")
	}
	define := func(text string) {
		if shim == "" {
			// Nothing in the module raises a panic and no call has a pad, so no frame is
			// ever asked.
			text = plain(strings.ReplaceAll(text, personality+" ", " "))
		}
		e.m.Define(e.asking(text, asks, leaves))
	}
	for _, text := range e.made {
		define(text)
	}
	for _, text := range functions {
		define(text)
	}
	if first != "" {
		define(first)
	}
	define(strings.Replace(entry, roomsHere+"\n", strings.Join(before, "\n"), 1))
	if e.on.Races != target.NoRaces {
		// The sanitizer asks for this before the program starts. A program ends at the first report,
		// as it does with the address sanitizer.
		switch {
		case e.on.System != "darwin":
			e.m.Variable(racesText(e.on))
		case !e.on.Threads:
			e.m.Variable(racesHow("halt_on_error=1:abort_on_error=0"))
		default:
			e.m.Declare(rtir.ErrnoFunction(e.on))
			e.m.Declare(rtir.ThreadLocal)
			e.m.Variable(racesHow("halt_on_error=1:abort_on_error=0") + racesOnMac)
		}
	}
	text := e.m.Text()
	if wrong := disagreement(text); wrong != "" {
		broken(wrong)
	}
	return e.locate(text)
}

// racesHow returns what the thread sanitizer asks a program first: how it is to run. On macOS it would end the program
// with a signal otherwise, and not with a status.
func racesHow(how string) string {
	return "@cb.races.how = private unnamed_addr constant [" + strconv.Itoa(len(how)+1) + ` x i8] c"` + how + `\00"

define ptr @__tsan_default_options() {
entry:
  ret ptr @cb.races.how
}
`
}

// racesText returns what the thread sanitizer asks a program on Linux: how it is to run, and whether a report is one.
//
// A race on a variable that C has for each thread (`_Thread_local`) is none where the thread that finds it is the one
// that the variable belongs to. The goroutines that come to it are on that thread, one after another, and the sanitizer
// knows them as threads of their own that nothing orders. It asks this function of its own, which is C++ and weak,
// before it writes a report; the place of such a variable is of the kind `tls`, and the threads of the report have the
// numbers of the system. Where another thread has the address of the variable, the race is one.
//
// The sanitizer keeps the two chains of calls of each race that it finds, and is silent about the next one between the
// same two, before it asks. So a race that is one can stay hidden behind one that is none, where the same calls of C
// write both places. Its option suppress_equal_stacks=0 lifts that. It is not set here: each place that is passed over
// then costs the time of a report, and a library that sets the number of the last error has many.
//
// On macOS such a place is of another kind, see racesOnMac.
func racesText(on target.Target) string {
	// The number that the system has for the thread that calls it.
	thread := `  %here = call i64 asm sideeffect "syscall", "={rax},{rax},~{rcx},~{r11},~{memory},~{dirflag},~{fpsr},~{flags}"(i64 186)
`
	if on.Processor == "arm64" {
		thread = `  %here = call i64 asm sideeffect "svc #0", "={x0},{x8},~{memory},~{cc}"(i64 178)
`
	}
	return racesHow("halt_on_error=1") + `
declare i32 @__tsan_get_report_data(ptr, ptr, ptr, ptr, ptr, ptr, ptr, ptr, ptr, ptr, i64)
declare i32 @__tsan_get_report_loc(ptr, i64, ptr, ptr, ptr, ptr, ptr, ptr, ptr, ptr, i64)
declare i32 @__tsan_get_report_thread(ptr, i64, ptr, ptr, ptr, ptr, ptr, ptr, i64)

define zeroext i1 @_ZN6__tsan8OnReportEPKNS_10ReportDescEb(ptr %report, i32 %known) {
entry:
  %kind = alloca ptr
  %places = alloca i32
  %threads = alloca i32
  %owner = alloca i32
  %one = alloca i32
  %number = alloca i64
  %other = alloca i64
  %mark = trunc i32 %known to i1
  call i32 @__tsan_get_report_data(ptr %report, ptr %kind, ptr %other, ptr %other, ptr %other, ptr %places, ptr %other, ptr %threads, ptr %other, ptr %other, i64 0)
  %n = load i32, ptr %places
  %any = icmp sgt i32 %n, 0
  br i1 %any, label %look, label %as
look:
  call i32 @__tsan_get_report_loc(ptr %report, i64 0, ptr %kind, ptr %other, ptr %other, ptr %other, ptr %owner, ptr %other, ptr %other, ptr %other, i64 0)
  %text = load ptr, ptr %kind
  %first = load i8, ptr %text
  %thread = icmp eq i8 %first, 116 ; 't', and no other kind begins with it
  br i1 %thread, label %whose, label %as
whose:
` + thread + `  %of = load i32, ptr %owner
  %all = load i32, ptr %threads
  br label %each
each:
  %i = phi i32 [ 0, %whose ], [ %next, %step ]
  %more = icmp slt i32 %i, %all
  br i1 %more, label %ask, label %as
ask:
  %at = sext i32 %i to i64
  store i64 0, ptr %number ; the system may have a number of 32 bits
  call i32 @__tsan_get_report_thread(ptr %report, i64 %at, ptr %one, ptr %number, ptr %other, ptr %kind, ptr %other, ptr %other, i64 0)
  %this = load i32, ptr %one
  %next = add i32 %i, 1
  %found = icmp eq i32 %this, %of
  br i1 %found, label %own, label %step
step:
  br label %each
own:
  %has = load i64, ptr %number
  %mine = icmp eq i64 %has, %here
  br i1 %mine, label %none, label %as
none:
  ret i1 1
as:
  ret i1 %mark
}
`
}

// racesOnMac says on macOS whether a report is one, as racesText does on Linux. What C has for each thread lies in
// two places there. The variables that are written `_Thread_local` are in a block of the heap, one for all that the
// program was linked from, which the sanitizer shows as any other block: it is the one of this thread where a variable
// of cb's own (see goGroup) is in it. The number of the last error is in what the system keeps of the thread.
const racesOnMac = `
declare i32 @__tsan_get_report_data(ptr, ptr, ptr, ptr, ptr, ptr, ptr, ptr, ptr, ptr, i64)
declare i32 @__tsan_get_report_loc(ptr, i64, ptr, ptr, ptr, ptr, ptr, ptr, ptr, ptr, i64)
declare i32 @__tsan_get_report_mop(ptr, i64, ptr, ptr, ptr, ptr, ptr, ptr, i64)

define zeroext i1 @_ZN6__tsan8OnReportEPKNS_10ReportDescEb(ptr %report, i32 %known) {
entry:
  %kind = alloca ptr
  %accesses = alloca i32
  %places = alloca i32
  %start = alloca i64
  %size = alloca i64
  %other = alloca i64
  %mark = trunc i32 %known to i1
  call i32 @__tsan_get_report_data(ptr %report, ptr %kind, ptr %other, ptr %other, ptr %accesses, ptr %places, ptr %other, ptr %other, ptr %other, ptr %other, i64 1)
  %m = load i32, ptr %accesses
  %used = icmp sgt i32 %m, 0
  br i1 %used, label %first, label %as
first:
  call i32 @__tsan_get_report_mop(ptr %report, i64 0, ptr %other, ptr %start, ptr %other, ptr %other, ptr %other, ptr %other, i64 1)
  %at = load i64, ptr %start
  %error = call ptr @__error()
  %errorat = ptrtoint ptr %error to i64
  %number = icmp eq i64 %at, %errorat
  br i1 %number, label %none, label %where
where:
  %n = load i32, ptr %places
  %any = icmp sgt i32 %n, 0
  br i1 %any, label %look, label %as
look:
  call i32 @__tsan_get_report_loc(ptr %report, i64 0, ptr %kind, ptr %other, ptr %start, ptr %size, ptr %other, ptr %other, ptr %other, ptr %other, i64 1)
  %text = load ptr, ptr %kind
  %letter = load i8, ptr %text
  %heap = icmp eq i8 %letter, 104 ; 'h', and no other kind begins with it
  br i1 %heap, label %whose, label %as
whose:
  %own = call ptr @llvm.threadlocal.address.p0(ptr @cb.races.own)
  %ownat = ptrtoint ptr %own to i64
  %low = load i64, ptr %start
  %bytes = load i64, ptr %size
  %far = sub i64 %ownat, %low
  %in = icmp ult i64 %far, %bytes
  br i1 %in, label %none, label %as
none:
  ret i1 1
as:
  ret i1 %mark
}
`

// probed makes a function touch every page of its frame on the way down, so that a
// frame of any size meets the guard below the stack and can never step over it into
// other memory. Every function of a program has it, the support routines too.
const probed = ` "probe-stack"="inline-asm"`

// walked has the stack of a program walked through every function, whether a panic
// comes out of it or not: each has an entry in the tables the unwinder reads, and keeps
// its frame pointer for the tools that follow those.
const walked = ` uwtable "frame-pointer"="all"`

// attributes returns what follows the parameter list of every function definition.
func (e *emitter) attributes() string {
	text := probed
	if !e.on.WASI {
		text += walked
	}
	if e.on.Threads && e.on.Processor == "amd64" {
		// A check may call what LLVM knows nothing of, and a call writes below the stack pointer.
		text += " noredzone"
	}
	if e.opts.Sanitize {
		text += " sanitize_address"
	}
	switch {
	case e.on.Races == target.NoRaces:
	case e.on.Races == target.ProgramRaces && e.unwatched:
		// Without this the atomic operations are watched all the same, and those of the scheduler
		// would put every goroutine in an order.
		text += " disable_sanitizer_instrumentation"
	default:
		text += " sanitize_thread"
	}
	return text
}

// marked returns the text of support routines with the attributes of this build on
// every definition.
func (e *emitter) marked(text string) string {
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		if strings.HasPrefix(line, "define ") && strings.HasSuffix(line, " {") && !strings.Contains(line, " naked ") {
			lines[i] = strings.TrimSuffix(line, " {") + e.attributes() + " {"
		}
	}
	return strings.Join(lines, "\n")
}

// neverEntered is the room for variables, in bytes, from which a function is not
// entered at all: 2 GiB. No stack cb knows holds it, and past 4 GiB the frames of some
// targets are no longer laid out right. On a target whose link sets the size of the
// stack, a frame of that size or more never fits.
func (e *emitter) neverEntered() int64 {
	if e.on.Stack > 0 && e.on.Stack < 1<<31 {
		return e.on.Stack
	}
	return 1 << 31
}

// takes adds to the room the slots of the function take. The sum is held at the
// largest number it can be, so it never wraps to a small one.
func (e *emitter) takes(size int64) {
	if size > math.MaxInt64-e.frame {
		e.frame = math.MaxInt64
		return
	}
	e.frame += size
}

// room adds a slot for a value of a type to the entry block and returns its address.
func (e *emitter) room(t types.Type) string {
	e.takes(e.p.Types.Size(t, e.layout))
	return e.slot(e.ty(t))
}

// A definition is a function whose entry block and body have been gathered.
type definition struct {
	comment string // the lines before it, if any
	name    string
	params  []string
	back    string      // the type of what it returns, or nothing
	lines   []string    // everything between `entry:` and the closing brace
	needs   string      // who needs the room of its frame, as a message starts: "`main.big` needs"
	span    source.Span // where the program has it, if it does
	says    string      // what it says of itself to a trace: see announced
	apart   bool        // it is not merged into its callers, whose frames would get its room
}

// define returns the definition of a function. One
// whose variables take LargeFrame bytes or more is emitted as two: the one under its
// name asks whether the stack has that room and stops the program with a message when
// it has not, and only then calls the one that holds the frame. The question has to be
// asked from outside, because a function has made its frame before its first
// instruction runs. A function whose variables take neverEntered bytes or more ends
// the program with that message whenever it is called, and the part that would hold
// its frame is not emitted.
func (e *emitter) define(d definition) string {
	out, name := []string{}, d.name
	if d.comment != "" {
		out = append(out, d.comment)
	}
	list, back := strings.Join(d.params, ", "), "void"
	if d.back != "" {
		back = d.back
	}
	if made := e.opts.Frames[strings.Trim(name[1:], "\"")]; made > e.frame {
		e.frame = made
	}
	if e.frame < e.on.LargeFrame() {
		inline := ""
		if e.hidden {
			// One that cb made for a type or for a call, while it wrote another function.
			if d.apart {
				inline = " noinline"
			}
		} else if e.f.Extern != "" {
			// The call of C stands where the program wrote it, in every build, and a
			// function of C that is declared and never called leaves no symbol for
			// the linker to look for.
			inline = " alwaysinline"
			if e.f.Extern == mir.ThroughPointer {
				// A call through a null pointer is made, and stops the program there. LLVM would take it for a
				// place that is never reached, and let the program run on into whatever stands behind it.
				inline += " null_pointer_is_valid"
			}
		} else if e.first {
			// A trace ends with this function, and one that was merged into the entry of the
			// program would be missing there.
			inline = " noinline"
		} else if e.f.Cold || e.f.Pkg == e.flight.held && reports[e.f.Name] {
			// It runs once at most, and what calls it stays small.
			inline = " noinline cold"
			if e.f.Made {
				inline += passing
			}
		} else if e.f.Made {
			inline = passing
		} else if e.f.Small {
			inline = " inlinehint"
		}
		out = append(out, "define internal "+back+" "+name+"("+list+")"+inline+e.mayBeAsked()+e.attributes()+d.says+e.personality()+e.entered()+" {", "entry:")
		out = append(out, d.lines...)
		out = append(out, "}")
		return strings.Join(out, "\n")
	}
	e.frames++
	inner := "@" + partPrefix + strconv.Itoa(e.frames)
	// Neither part is merged into another function: the frame would be made too early, and the
	// report would not show the function. The first asks for the room of both, and for nothing
	// more. It owns nothing, so a panic passes it by: it names no personality, which would look
	// for what to do at its call.
	entered, located := e.enteredFirst()
	out = append(out, "define internal "+back+" "+name+"("+list+") noinline"+passing+e.attributes()+d.says+entered+" {", "entry:")
	if e.frame >= e.neverEntered() {
		out = append(out, "  call void "+e.askRoom(d)+located, "  unreachable", "}")
		return strings.Join(out, "\n")
	}
	out = append(out, "  call void "+e.askRoom(d)+located)
	if d.back == "" {
		out = append(out, "  call void "+inner+"("+list+")"+located, "  ret void"+located, "}")
	} else {
		out = append(out, "  %v = call "+back+" "+inner+"("+list+")"+located, "  ret "+back+" %v"+located, "}")
	}
	out = append(out, "define internal "+back+" "+inner+"("+list+") noinline"+e.mayBeAsked()+e.attributes()+d.says+e.personality()+e.entered()+" {", "entry:")
	out = append(out, d.lines...)
	out = append(out, "}")
	return strings.Join(out, "\n")
}

// askRoom returns the call that asks whether the stack has the room that the variables of a
// function take, and ends the program when it has not.
func (e *emitter) askRoom(d definition) string {
	size := strconv.FormatInt(e.frame, 10)
	if !e.on.WASI {
		text := d.needs + " " + size + " bytes of stack"
		number := numberOf(d.says)
		return e.rt("cb.stack.room") + "(i64 " + size + ", ptr " + e.m.Constant(text) + ", i64 " + strconv.Itoa(len(text)) + ", i64 " + number + ")"
	}
	if e.frame >= e.neverEntered() {
		size = "-1" // the largest number there is: more than any stack has
	}
	text := "stack overflow: " + d.needs + " " + strconv.FormatInt(e.frame, 10) + " bytes of stack"
	pos, n := "null", "0" // what cb made has no place in the program
	if d.span.End > 0 {
		pos, n = e.position(d.span)
	}
	return e.rt("cb.stack.room") + "(i64 " + size + ", ptr " + e.m.Constant(text) + ", i64 " + strconv.Itoa(len(text)) + ", ptr " + pos + ", i64 " + n + ")"
}

// call records that a support routine is used and returns its IR name.
func (e *emitter) rt(name string) string {
	e.used[name] = true
	if e.allocating[name] {
		e.asks = true
	}
	return "@" + name
}

// sortedNames returns the names of a set in order.
func sortedNames(set map[string]bool) []string {
	names := []string{}
	for name := range set {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// global returns the IR name of a function or a variable of the program, given its own. The
// names that start with `cb.` are those of cb, and the path of a module may start so too: a
// slash, which no path starts with, keeps the two apart.
func global(name string) string {
	if strings.HasPrefix(name, "cb.") {
		name = "/" + name
	}
	return llvmir.Global(name)
}

func broken(what string) {
	panic("internal compiler error: the emitter met " + what)
}

// ---- Types

// under returns the type whose bits a value of t has. A closed enum is the integer type
// under it here: to the emitter it is a number, and no rule of the language is left to
// check.
func (e *emitter) under(t types.Type) types.Type {
	return e.p.Types.Stored(t)
}

func (e *emitter) kind(t types.Type) types.Kind {
	return e.p.Types.Kind(e.p.Types.Stored(t))
}

const (
	stringType = rtir.StringType
	sliceType  = "{ ptr, i64, i64 }"
)

// ty returns the LLVM type of a comeback type.
func (e *emitter) ty(t types.Type) string {
	u := e.p.Types.Stored(t)
	if text, ok := e.tys[u]; ok {
		return text
	}
	text := e.shape(u)
	e.tys[u] = text
	return text
}

// shape returns the LLVM type of a type that is not a named one.
func (e *emitter) shape(u types.Type) string {
	T := e.p.Types
	t := u
	switch T.Kind(u) {
	case types.KindBool:
		return "i8"
	case types.KindInt8, types.KindUint8:
		return "i8"
	case types.KindInt16, types.KindUint16:
		return "i16"
	case types.KindInt32, types.KindUint32:
		return "i32"
	case types.KindInt, types.KindInt64, types.KindUint, types.KindUint64, types.KindUintptr:
		return "i64"
	case types.KindFloat32:
		return "float"
	case types.KindFloat64:
		return "double"
	case types.KindString:
		return stringType
	case types.KindSlice:
		return sliceType
	case types.KindMap, types.KindPointer, types.KindShared, types.KindChan, types.KindRaw:
		return "ptr"
	case types.KindBorrow:
		if T.HoldsBits(u) {
			return e.ty(T.Elem(u))
		}
		return "ptr"
	case types.KindFunc:
		return funcType
	case types.KindNoCopy:
		return "{}" // a mark for the compiler: no bytes
	case types.KindArray:
		return "[" + strconv.FormatInt(T.Len(u), 10) + " x " + e.ty(T.Elem(u)) + "]"
	case types.KindStruct:
		fields := []string{}
		for i := 0; i < T.NumFields(u); i++ {
			fields = append(fields, e.ty(T.Field(u, i).Type))
		}
		if len(fields) == 0 {
			return "{}"
		}
		return "{ " + strings.Join(fields, ", ") + " }"
	case types.KindTuple:
		// The several values a result holds when it succeeds, or none.
		parts := []string{}
		for i := 0; i < T.Count(u); i++ {
			parts = append(parts, e.ty(T.At(u, i)))
		}
		if len(parts) == 0 {
			return "{}"
		}
		return "{ " + strings.Join(parts, ", ") + " }"
	case types.KindInterface:
		if T.IsDynamic(u) {
			return ifaceType
		}
		return e.alternatives(u)
	case types.KindOptional, types.KindResult:
		return e.alternatives(u)
	}
	broken("the type " + T.String(t))
	return ""
}

// inMemory reports whether values of a type are handled by their address: structs,
// arrays, the values with alternatives, which are optionals, results and unions, and
// interface values. The other types are values LLVM holds in registers.
func (e *emitter) inMemory(t types.Type) bool {
	switch e.kind(t) {
	case types.KindStruct, types.KindArray, types.KindOptional, types.KindResult, types.KindInterface:
		return true
	}
	return false
}

// size returns the size of a type in bytes, as a constant LLVM computes for the
// target, so that the IR itself holds no fact about a target.
func (e *emitter) size(t types.Type) string {
	return "ptrtoint (ptr getelementptr (" + e.ty(t) + ", ptr null, i32 1) to i64)"
}

func (e *emitter) isSigned(t types.Type) bool {
	return !e.p.Types.IsUnsigned(e.under(t))
}

func (e *emitter) isInt(t types.Type) bool {
	return e.p.Types.IsInteger(e.under(t))
}

func (e *emitter) isFloat(t types.Type) bool {
	return e.p.Types.IsFloat(e.under(t))
}

// ---- Building a function

func (e *emitter) tmp() string {
	e.n++
	return "%t" + strconv.Itoa(e.n)
}

func (e *emitter) label(prefix string) string {
	e.n++
	return prefix + strconv.Itoa(e.n)
}

func (e *emitter) line(text string) {
	e.body = append(e.body, "  "+text+e.located())
}

func (e *emitter) mark(label string) {
	e.body = append(e.body, label+":")
}

// def adds `%tN = text` and returns the name.
func (e *emitter) def(text string) string {
	name := e.tmp()
	e.line(name + " = " + text)
	return name
}

// slot adds a slot of a type to the entry block and returns its address.
func (e *emitter) slot(ty string) string {
	e.n++
	name := "%s" + strconv.Itoa(e.n)
	e.head = append(e.head, "  "+name+" = alloca "+ty)
	return name
}

func (e *emitter) function(at int32) string {
	f := e.p.Funcs[at]
	e.f, e.index = f, at
	e.head, e.body, e.n, e.guarded, e.frame = []string{}, []string{}, 0, false, 0
	e.pads, e.panicked, e.resumes, e.hidden, e.noting = []string{}, "", false, false, false
	e.sealed, e.unwatched = e.flight.bare[at], f.Pkg == e.flight.held
	e.personal = !e.sealed
	e.first = at == e.p.Main
	for _, start := range e.p.Start {
		e.first = e.first || at == start
	}
	e.bitsOf = e.unsigned(f)
	e.unmade = mir.ReadInPlace(e.p, f)
	e.defers, e.records = "", map[int32]record{}
	e.ways, e.chose = map[int32][]way{}, map[int32]int32{}
	e.putOff, _ = mir.PutOff(f)
	e.enter()
	e.addr = make([]string, len(f.Locals))
	e.direct = make([]string, len(f.Locals))
	e.nears, e.loops = []near{}, []bool{}
	params, sig := []string{}, e.signature(f)
	for k, local := range f.Params {
		l := f.Locals[local]
		name := "%p" + strconv.Itoa(k)
		params = append(params, sig.params[k].ty+" "+name)
		switch sig.params[k].how {
		case byPlace:
			if l.Ref {
				e.direct[local] = name
			} else {
				e.addr[local] = name // lent for reading: no function changes it
				if !e.p.Types.HoldsCell(l.Type) {
					e.draws(local)
				}
			}
		case byCopy:
			e.addr[local] = name
		case asValue:
			e.addr[local] = "%l" + strconv.Itoa(int(local))
			e.head = append(e.head, "  "+e.addr[local]+" = alloca "+e.ty(l.Type))
			e.takes(e.p.Types.Size(l.Type, e.layout))
			e.head = append(e.head, "  store "+e.ty(l.Type)+" "+name+", ptr "+e.addr[local])
		}
	}
	if sig.back == "" {
		places, dests := sig.resultsAt()
		params = append(params, places...)
		for k, local := range f.Results {
			e.addr[local] = dests[k]
		}
	}
	for i, l := range f.Locals {
		if e.addr[i] != "" || e.direct[i] != "" {
			continue
		}
		e.addr[i] = "%l" + strconv.Itoa(i)
		if l.Ref {
			e.head = append(e.head, "  "+e.addr[i]+" = alloca ptr")
			e.takes(e.layout.Pointer)
		} else {
			e.head = append(e.head, "  "+e.addr[i]+" = alloca "+e.ty(l.Type))
			e.takes(e.p.Types.Size(l.Type, e.layout))
			if l.Drain && e.kind(l.Type) != types.KindMap {
				e.head = append(e.head, "  "+e.gone(int32(i))+" = alloca i64")
				e.takes(8)
			}
		}
	}
	e.variables()
	begins := "" // where the first statement stands
	for i, block := range f.Blocks {
		e.mark("b" + strconv.Itoa(i))
		e.next, e.block = block.Term, int32(i)
		for k, s := range block.Stmts {
			e.span = s.Span
			e.at(s.Span)
			if i == 0 && k == 0 {
				begins = e.located()
			}
			// A statement that may ask for memory says where it is first, for the
			// message when there is none. Whether it may is known once it is
			// emitted, so its lines are gathered apart and added after the note.
			before := e.body
			e.body = []string{}
			e.asks = false
			e.stmt(s)
			if e.asks && f.Pkg != e.flight.held {
				pos, size := e.position(s.Span)
				at, length := e.noted()
				before = append(before, "  store ptr "+pos+", ptr "+at)
				before = append(before, "  store i64 "+size+", ptr "+length)
			}
			before = append(before, e.body...)
			e.body = before
			e.comesTo(mir.Stage{Func: e.index, Block: int32(i), Stmt: int32(k)})
		}
		e.at(block.Term.Span)
		e.term(block.Term)
	}
	e.at(source.Span{Start: f.Span.End - 1, End: f.Span.End})
	e.guard("cb made a mistake in " + f.Name + ": an index, a bound, a position, an alternative or an interface value is used without the check it needs; please report it")
	e.close()
	if e.sealed && e.flight.panics.Leaves[at] {
		e.apart()
	}
	lines := []string{}
	lines = append(lines, e.head...)
	// On arm64, clang without -O makes an instruction of this, and a debugger takes the place of the first
	// one that has a place for the end of what a function begins with.
	lines = append(lines, "  br label %b0"+begins)
	lines = append(lines, e.body...)
	return e.define(definition{name: global(f.Name), params: params, back: sig.back, lines: lines, needs: needs(written(f)), span: f.Span, says: e.announced()})
}

// written returns the name of a function, and for a part of one, which the compiler made a
// function of its own, the name of the function that the program wrote.
func written(f mir.Func) string {
	if f.Part != "" {
		return f.Part
	}
	return f.Name
}

// needs says who needs the room of a frame, for the message when the stack has not
// got it: the function by its name, or what the compiler made the function for.
func needs(name string) string {
	parts := strings.Split(name, ".")
	last := parts[len(parts)-1]
	switch {
	case last == "$init":
		return "setting the package variables needs"
	case len(parts) > 2 && parts[len(parts)-2] == "init" && last != "" && strings.Trim(last, "0123456789") == "":
		return "`" + strings.Join(parts[:len(parts)-1], ".") + "` needs"
	}
	return "`" + name + "` needs"
}

// ---- Places and operands

// Memory safety rests on one thing in this part of the compiler: every index into a
// slice, a string or an array, every bound of a window and every position of a map
// is inside what it addresses when it is used. Lowering checks each of them where
// the program wrote it and reports the mistake of the program there, with its
// position. A mistake of the compiler in that work, a check left out or made before
// code that can change the length, must not become a read or a write outside the
// buffer: so the emitter checks again, at the instruction that uses the address. This
// second check never fails in a correct compiler, and where the first one is in
// sight the optimizer removes it.

const guardBlock = "unchecked"

// within continues only when x is below n, both unsigned.
func (e *emitter) within(x string, n string) {
	e.proceed(e.def("icmp ult i64 " + x + ", " + n))
}

// atMost continues only when x is at most n, both unsigned.
func (e *emitter) atMost(x string, n string) {
	e.proceed(e.def("icmp ule i64 " + x + ", " + n))
}

func (e *emitter) proceed(ok string) {
	next := e.label("in")
	e.line("br i1 " + ok + ", label %" + next + ", label %" + guardBlock)
	e.mark(next)
	e.guarded = true
}

// guard ends the function under construction with the block its second checks leave
// to, when it has any: the program stops there with a message.
func (e *emitter) guard(text string) {
	if !e.guarded {
		return
	}
	e.mark(guardBlock)
	e.line("call void " + e.rt("cb.mistake") + "(ptr " + e.m.Constant(text) + ", i64 " + strconv.Itoa(len(text)) + ")")
	e.line("unreachable")
}

// address returns the address of a place and the type of what it holds.
func (e *emitter) address(place mir.Place) (string, types.Type) {
	if e.leadsOn(place) {
		// What a field leads to is the same through a copy of the field.
		if n, ok := e.nearest(place); ok {
			return e.steps(n.at, n.t, place.Proj, len(n.way))
		}
	}
	at := ""
	t := mir.RootType(e.p, e.f, place)
	switch {
	case place.Global:
		at = global(e.p.Globals[place.Root].Name)
	case e.direct[place.Root] != "":
		at = e.direct[place.Root]
	case e.f.Locals[place.Root].Ref:
		at = e.def("load ptr, ptr " + e.addr[place.Root])
	default:
		at = e.addr[place.Root]
	}
	return e.steps(at, t, place.Proj, 0)
}

// steps goes from the address of a value of a type to a part of it, or to what it leads to, by the steps
// from the one numbered first on, and returns the address and the type of what is there.
func (e *emitter) steps(at string, t types.Type, way []mir.Proj, first int) (string, types.Type) {
	T := e.p.Types
	for i := first; i < len(way); i++ {
		step := way[i]
		u := T.Underlying(t)
		switch step.Kind {
		case mir.ProjField:
			at = e.def("getelementptr inbounds " + e.ty(t) + ", ptr " + at + ", i32 0, i32 " + strconv.Itoa(int(step.Field)))
		case mir.ProjPayload:
			// The second check of the tag: see the note in alt.go.
			e.proceed(e.def("icmp eq i8 " + e.tag(at, t) + ", " + strconv.Itoa(int(step.Field))))
			at = e.payload(at, t)
		case mir.ProjDeref, mir.ProjShared:
			// A pointer is never null, nor is a shared value. The second check of that
			// costs one compare, and turns a mistake of the compiler into a stop, not a wild read.
			at = e.def("load ptr, ptr " + at)
			e.proceed(e.def("icmp ne ptr " + at + ", null"))
		case mir.ProjLent:
			// The borrow of a window is the window itself. Every other one is the address
			// of the place, which is never null: the second check is that of a pointer.
			// What the fields of a view lead to is no one place: whoever is given that
			// holds it for the ownership checker, and reads nothing there.
			if T.IsBorrow(u) && !T.HoldsBits(u) {
				at = e.def("load ptr, ptr " + at)
				e.proceed(e.def("icmp ne ptr " + at + ", null"))
			}
		case mir.ProjConcrete:
			at = e.concrete(at, step.Type)
		case mir.ProjIndex:
			index := strconv.FormatInt(step.Const, 10)
			if step.Local >= 0 {
				index = e.def("load i64, ptr " + e.addr[step.Local])
			}
			if T.Kind(u) == types.KindArray {
				if step.Local >= 0 {
					e.within(index, strconv.FormatInt(T.Len(u), 10))
				}
				at = e.def("getelementptr inbounds " + e.ty(t) + ", ptr " + at + ", i64 0, i64 " + index)
			} else {
				// A slice or a string: the pointer to its elements is its first field,
				// and its length the second.
				data := e.def("load ptr, ptr " + at)
				length := e.def("getelementptr inbounds " + stringType + ", ptr " + at + ", i32 0, i32 1")
				e.within(index, e.def("load i64, ptr "+length))
				at = e.def("getelementptr inbounds " + e.ty(mir.Step(T, t, step)) + ", ptr " + data + ", i64 " + index)
			}
		}
		t = mir.Step(T, t, step)
	}
	return at, t
}

// value returns an operand of a type LLVM holds in a register.
func (e *emitter) value(o mir.Operand) string {
	if e.inMemory(o.Type) {
		broken("a value of the type " + e.p.Types.String(o.Type) + " where a register is needed")
	}
	switch o.Kind {
	case mir.OperandConst:
		return e.constant(o)
	case mir.OperandZero:
		switch {
		case e.isFloat(o.Type):
			return "0.0"
		case e.isInt(o.Type) || e.kind(o.Type) == types.KindBool:
			return "0"
		case e.ty(o.Type) == "ptr" && e.kind(o.Type) != types.KindBorrow:
			return "null"
		case e.kind(o.Type) == types.KindBorrow && !e.p.Types.HoldsBits(o.Type):
			return e.none(e.p.Types.Elem(e.under(o.Type)))
		}
		return "zeroinitializer"
	case mir.OperandCopy, mir.OperandMove:
		at, _ := e.reads(o.Place)
		return e.def("load " + e.ty(o.Type) + ", ptr " + at)
	}
	broken("an operand without a value")
	return ""
}

// pointer returns the address of the value of an operand of a type kept in memory.
func (e *emitter) pointer(o mir.Operand) string {
	switch o.Kind {
	case mir.OperandCopy, mir.OperandMove:
		at, _ := e.address(o.Place)
		return at
	case mir.OperandZero:
		at := e.room(o.Type)
		e.zero(at, o.Type)
		return at
	}
	broken("a constant of a type kept in memory")
	return ""
}

// zero sets the value of a type at an address to zero.
func (e *emitter) zero(at string, t types.Type) {
	e.m.Declare("void @llvm.memset.p0.i64(ptr, i8, i64, i1)")
	e.line("call void @llvm.memset.p0.i64(ptr " + at + ", i8 0, i64 " + e.size(t) + ", i1 false)")
	e.nones(at, t)
}

// nones gives the fields of a view that borrow an optional, at the address of the view, their
// zero value, which is no null address.
func (e *emitter) nones(at string, t types.Type) {
	T := e.p.Types
	if !T.IsView(t) {
		return
	}
	for i := 0; i < T.NumFields(e.under(t)); i++ {
		ft := T.Field(e.under(t), i).Type
		if !T.IsView(ft) && !(e.kind(ft) == types.KindBorrow && T.HasZero(ft) && !T.HoldsBits(ft)) {
			continue
		}
		field := e.def("getelementptr inbounds " + e.ty(t) + ", ptr " + at + ", i32 0, i32 " + strconv.Itoa(i))
		if T.IsView(ft) {
			e.nones(field, ft)
			continue
		}
		e.line("store ptr " + e.none(T.Elem(e.under(ft))) + ", ptr " + field)
	}
}

// none returns the address of the zero value of an optional type, a constant of the program:
// what a borrow of one refers to where it was given nothing. A borrow is never null.
func (e *emitter) none(t types.Type) string {
	name := "@.none." + strconv.Itoa(int(t))
	if !e.absent[t] {
		e.absent[t] = true
		e.m.Variable(name + " = private unnamed_addr constant " + e.ty(t) + " zeroinitializer")
	}
	return name
}

// copy copies the value of a type kept in memory from one address to another.
func (e *emitter) copy(to string, from string, t types.Type) {
	e.m.Declare("void @llvm.memcpy.p0.p0.i64(ptr, ptr, i64, i1)")
	e.line("call void @llvm.memcpy.p0.p0.i64(ptr " + to + ", ptr " + from + ", i64 " + e.size(t) + ", i1 false)")
}

// put stores the value of an operand at an address.
func (e *emitter) put(at string, o mir.Operand) {
	if !e.inMemory(o.Type) {
		e.line("store " + e.ty(o.Type) + " " + e.value(o) + ", ptr " + at)
		return
	}
	if o.Kind == mir.OperandZero {
		e.zero(at, o.Type)
		return
	}
	e.copy(at, e.pointer(o), o.Type)
}

// position returns a constant that says where a span of the source is, for the
// message of a panic, and its length. The file is named as the loader named it for
// a built program, below the root of its module, so that no folder of the machine
// that built the program is written into it.
func (e *emitter) position(span source.Span) (string, string) {
	_, line, column := e.p.File.Where(span.Start)
	text := "  at " + e.fileName(span.Start) + ":" + strconv.Itoa(line) + ":" + strconv.Itoa(column) + ", in " + e.shownName() + "\n"
	return e.m.Constant(text), strconv.Itoa(len(text))
}

// fileName returns what the message of a panic calls the file that holds an offset.
// A program built by hand may name no file: the last element of its path is used.
func (e *emitter) fileName(offset int) string {
	if i := e.p.File.Index(offset); i < len(e.p.Files) && e.p.Files[i].Name != "" {
		return e.p.Files[i].Name
	}
	return path.Base(strings.ReplaceAll(e.p.File.Part(offset).Path, "\\", "/"))
}

// mainFile returns the name of the file that holds the function main of the program.
func (e *emitter) mainFile() string {
	if int(e.p.Main) < len(e.p.Funcs) {
		return e.fileName(e.p.Funcs[e.p.Main].Span.Start)
	}
	return e.fileName(0)
}

// part returns field i of a value of an aggregate register type: a string or a slice.
func (e *emitter) part(ty string, v string, i int) string {
	return e.def("extractvalue " + ty + " " + v + ", " + strconv.Itoa(i))
}

// pack builds a value of an aggregate register type from its fields, given with
// their types.
func (e *emitter) pack(ty string, fields []string) string {
	v := "poison"
	for i, f := range fields {
		v = e.def("insertvalue " + ty + " " + v + ", " + f + ", " + strconv.Itoa(i))
	}
	return v
}
