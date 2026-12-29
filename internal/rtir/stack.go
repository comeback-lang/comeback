package rtir

import (
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/target"
)

// The stack that a program runs on.
//
// On a system the program makes it: a piece of address space of a fixed size, at an address
// that is a multiple of the size. Its lowest bytes are a guard, which no address in it can be
// read or written through. The bytes at its top are the record of the goroutine that runs on
// it, and hold the limit, the lowest address that a frame may start at, so a function finds
// both from the stack pointer alone. Memory is taken as the pages are touched, and what is
// never touched costs nothing.
//
// A function of C asks for nothing, so one that needs more than is left touches the guard. The
// system then calls a function of the program, on a stack of its own, which reports that as
// any other overflow. A fault at any other address ends the program as it would without this.
//
// In a program that starts goroutines the word at StackWalled says whether the stack has its guard. That of
// `main` always has. The code around a call of C looks at it, see guardGroup.
//
// WebAssembly has one stack, which the link places and sizes.

// StackRecord is the size in bytes of what the top of a stack holds: the record of the goroutine
// that runs on it (see sched.cb in the package `runtime`). The first frame starts below it. The
// limit is in the record, StackLimit bytes below the end of the stack.
//
// In a program that starts goroutines it stands there twice. The word at StackLimit is what the
// functions of the program compare with. Another thread writes a number into it that every
// comparison fails with, to ask the goroutine for its turn. The word at StackLeast always holds the
// limit, or 0 where whatever runs is to be let through. The package `runtime` compares with that one.
const (
	StackRecord = 256
	StackLimit  = 64
	StackLeast  = 32
)

// StackWalled is where in the record it stands whether the stack has a guard.
const StackWalled = StackRecord - StackLeast + 8

// StackAsks is where in the record a program with several threads notes which statement asks for
// memory: the address of the text of its position, and its length.
const StackAsks = 200

// StackNoted is where in the record the function notes which `go` statement it is at: the address
// of the record of the statement.
const StackNoted = StackAsks + 16

// StackErrno is where in the record the address stands at which the number of the last error of C is kept for the
// function of C that has called one of the program, or null.
const StackErrno = 160

// StackSystem is where in the record the address sanitizer keeps the low end and the size of the stack
// that the thread was on before this one.
const StackSystem = 128

// What the emitter knows of the record of a goroutine that waits at a channel, a `waiter` of the
// package `runtime`: how many words it takes, and where these are, behind the address of the
// channel. It writes one for each case of a `select`.
const (
	WaiterWords = 7
	WaiterValue = 8
	WaiterSends = 16
	WaiterDone  = 17
)

// PrefixType is the LLVM type of what stands before the first instruction of a function that
// a trace can show, and PrefixMark is its first number, which tells it from code. The second
// is the place of the function in the table `cb.functions`. It takes sixteen bytes, so that
// the first instruction stays where processors like it.
const (
	PrefixType = "{ i64, i64 }"
	PrefixMark = 0x43424c414e474653
)

// The numbers of the C library that the stack needs, for each system.
type mapping struct {
	flags  int // of mmap: private, of no file, and without a claim on swap space
	advise int // of madvise: no huge pages, which would take 2 MB at the first touch; -1: there are none

	// How C lays out what says which function a signal calls, and on which stack: how many
	// bytes the first takes, where its flags are and what they say (the function is told the
	// address of the fault, and runs on the stack for signals), where the size and the flags of
	// that stack are, and where the address of a fault is.
	action, flagsAt, says int
	sizeAt, stateAt       int
	without               int // the flag of that stack that says that there is none
	addressAt             int
	bus                   int // the signal for a fault that is no SIGSEGV
}

func mappingOf(on target.Target) mapping {
	if on.System == "darwin" {
		return mapping{flags: 0x1002, advise: -1, action: 16, flagsAt: 12, says: 0x41, sizeAt: 8, stateAt: 16, without: 4, addressAt: 24, bus: 10}
	}
	return mapping{flags: 0x4022, advise: 15, action: 152, flagsAt: 136, says: 0x08000004, sizeAt: 16, stateAt: 8, without: 2, addressAt: 16, bus: 7}
}

// stackGroup has the stack of the program: what makes it and starts the program there, what
// a function calls that is entered below the limit, and the question that a function with
// many variables asks before it makes its frame.
func stackGroup(on target.Target) Group {
	if on.WASI {
		return Group{
			Name:     "stack",
			Routines: []string{"cb.stack.room"},
			Needs:    []string{"out"},
			Declares: []string{declExit, "ptr @llvm.frameaddress.p0(i32)"},
			Text: `@cb.stack.limit = internal global i64 0
@cb.text.over = private unnamed_addr constant [13 x i8] c"fatal error: "

` + wasiStackStart + wasiStackRoom,
		}
	}
	g := Group{
		Name:     "stack",
		Routines: []string{"cb.stack.room", "cb.stack.over", "cb.stack.start", "cb.stack.region"},
		Needs:    []string{"out"},
		Calls:    []string{"overflowed"},
		Declares: []string{declExit, "ptr @llvm.frameaddress.p0(i32)", "ptr @mmap(ptr, i64, i32, i32, i32, i64)", "i32 @mprotect(ptr, i64, i32)"},

		Unwatched: true,
	}
	m := mappingOf(on)
	advice := ""
	if m.advise >= 0 {
		g.Declares = append(g.Declares, "i32 @madvise(ptr, i64, i32)")
		advice = "  %advised = call i32 @madvise(ptr %stack, i64 $size, i32 " + strconv.Itoa(m.advise) + ")\n"
	}
	before, after, begin := "  call void @cb.stack.listen()\n", "", stackRegion+stackListen
	if on.Watched {
		// A sanitizer reports a fault itself.
		before, begin = "", stackRegion
	} else {
		g.Declares = append(g.Declares, "i32 @sigaltstack(ptr, ptr)", "i32 @sigaction(i32, ptr, ptr)", "i32 @raise(i32)")
	}
	first := "%run"
	if on.Addresses() {
		// The address sanitizer keeps the bounds of the stack a thread runs on, and is
		// told of a change from both sides.
		g.Declares = append(g.Declares, "void @__sanitizer_start_switch_fiber(ptr, ptr, i64)", "void @__sanitizer_finish_switch_fiber(ptr, ptr, ptr)")
		before = "  store ptr %run, ptr @cb.stack.first\n  call void @__sanitizer_start_switch_fiber(ptr @cb.stack.fake, ptr %stack, i64 $size)\n"
		after = "  %fake = load ptr, ptr @cb.stack.fake\n  call void @__sanitizer_finish_switch_fiber(ptr %fake, ptr null, ptr null)\n"
		begin = stackRegion + watchedBegin
		first = "@cb.stack.begin"
	}
	known, asks := knownStack, ""
	open, shut := "  store i64 0, ptr %kept\n", "  store i64 %limit, ptr %cell\n"
	if on.Threads {
		known, asks = knownStacks, stackAsk(on)
		g.Routines = append(g.Routines, "cb.stack.ask")
		g.Calls = append(g.Calls, "answer")
		open = "  store atomic i64 0, ptr %kept monotonic, align 8\n  %leastat = getelementptr inbounds i8, ptr %kept, i64 $further\n  store i64 0, ptr %leastat\n"
		shut += "  %leastat = getelementptr inbounds i8, ptr %cell, i64 $further\n  store i64 %limit, ptr %leastat\n"
		shut += "  %walledat = getelementptr inbounds i8, ptr %top, i64 " + strconv.Itoa(StackWalled) + "\n  store i64 1, ptr %walledat\n"
	}
	text := strings.Replace(begin, "$known", known, 1) + stackEnter(on) + asks + strings.Replace(strings.Replace(strings.Replace(strings.Replace(stackText, "$advice", advice, 1), "$before", before, 1), "$after", after, 1), "$first", first, 1)
	refused := "fatal error: the system has no room for the stack of the program, which was built with `--stack-size=" + target.ShowSize(on.ShownStack()) + "`\nnote: `ulimit -v` and `ulimit -d` limit what the system gives to a program"
	text = strings.ReplaceAll(strings.ReplaceAll(text, "$letthrough", open), "$letrun", shut)
	text = strings.ReplaceAll(text, "$notext", strings.ReplaceAll(refused, "\n", "\\0A"))
	for _, number := range []struct {
		name  string
		value int64
	}{
		{"$nolen", int64(len(refused))},
		{"$action", int64(m.action)},
		{"$flagsat", int64(m.flagsAt)},
		{"$says", int64(m.says)},
		{"$sizeat", int64(m.sizeAt)},
		{"$stateat", int64(m.stateAt)},
		{"$without", int64(m.without)},
		{"$addressat", int64(m.addressAt)},
		{"$bus", int64(m.bus)},
		{"$flags", int64(m.flags)},
		{"$all", 2 * on.Stack},
		{"$open", on.Stack - on.Guard()},
		{"$usable", on.Stack - on.Guard() - on.Room() - StackRecord},
		{"$shown", on.ShownStack()},
		{"$forsignals", target.SmallestStack - on.Guard() - StackRecord},
		{"$signals", target.SmallestStack - on.Guard()},
		{"$ones", on.Stack - 1},
		{"$back", StackLimit - 1},
		{"$leastcell", on.Stack - StackLeast},
		{"$cell", on.Stack - StackLimit},
		{"$further", StackLimit - StackLeast},
		{"$top", on.Stack - StackRecord},
		{"$size", on.Stack},
		{"$guard", on.Guard()},
		{"$least", on.Guard() + on.Room()},
	} {
		text = strings.ReplaceAll(text, number.name, strconv.FormatInt(number.value, 10))
	}
	g.Text = text
	return g
}

// stackText is what is alike on every system.
const stackText = `
@cb.text.nostack = private unnamed_addr constant [$nolen x i8] c"$notext"
@cb.stack.from = internal global i64 0
@cb.stack.low = internal global i64 0

; Makes a stack of which the topmost bytes can be used, as many as are given, and returns its
; low end, or null where the system has no memory for it. The address space that is asked for
; holds a stack at a multiple of its size, wherever it lies.
define internal { ptr, i64 } @cb.stack.make(i64 %used) {
entry:
  %space = call ptr @mmap(ptr null, i64 $all, i32 0, i32 $flags, i32 -1, i64 0)
  %from = ptrtoint ptr %space to i64
  %refused = icmp eq i64 %from, -1
  br i1 %refused, label %none, label %given
given:
  %past = add i64 %from, $ones
  %low = and i64 %past, -$size
  %stack = inttoptr i64 %low to ptr
  %unused = sub i64 $size, %used
  %first = getelementptr inbounds i8, ptr %stack, i64 %unused
  %shut = call i32 @mprotect(ptr %first, i64 %used, i32 3)
  %closed = icmp ne i32 %shut, 0
  br i1 %closed, label %none, label %open
open:
$advice  %half = insertvalue { ptr, i64 } poison, ptr %stack, 0
  %made = insertvalue { ptr, i64 } %half, i64 %from, 1
  ret { ptr, i64 } %made
none:
  ret { ptr, i64 } { ptr null, i64 0 }
}

; Makes the stack of the program and runs a function on it.
define internal i32 @cb.stack.start(ptr %run) {
entry:
  %made = call { ptr, i64 } @cb.stack.make(i64 $open)
  %stack = extractvalue { ptr, i64 } %made, 0
  %absent = icmp eq ptr %stack, null
  br i1 %absent, label %none, label %open
open:
  %low = ptrtoint ptr %stack to i64
  %from = extractvalue { ptr, i64 } %made, 1
  store i64 %low, ptr @cb.stack.low
  store i64 %from, ptr @cb.stack.from
  %top = getelementptr inbounds i8, ptr %stack, i64 $top
  %cell = getelementptr inbounds i8, ptr %stack, i64 $cell
  %limit = add i64 %low, $least
$letrun$before  %status = call i32 @cb.stack.enter(ptr %top, ptr $first)
$after  ret i32 %status
none:
  call void @cb.out.error()
  call void @cb.out.bytes(ptr @cb.text.nostack, i64 $nolen)
  call void @cb.out.byte(i8 10)
  call void @cb.out.flush()
  call void @_exit(i32 2)
  unreachable
}

; Called by a function that was entered below the limit. The report may use the room under it,
; so the limit is taken away: whatever the report calls is let through. The number says which
; function it was.
define internal void @cb.stack.over(i64 %number) noinline cold noreturn {
entry:
  %fp = call ptr @llvm.frameaddress.p0(i32 0)
  %at = ptrtoint ptr %fp to i64
  %last = or i64 %at, $ones
  %cell = sub i64 %last, $back
  %kept = inttoptr i64 %cell to ptr
$letthrough  call void @runtime.overflowed(ptr null, i64 0, i64 0, i64 0, i64 %number, i64 $size, i64 $usable, i64 $shown, ptr null)
  unreachable
}

; Called before a function with many variables is entered: need is the room they take, and msg
; says who needs it, as does the number. The frame would start just below this one.
define internal void @cb.stack.room(i64 %need, ptr %msg, i64 %n, i64 %number) noinline {
entry:
  %fp = call ptr @llvm.frameaddress.p0(i32 0)
  %at = ptrtoint ptr %fp to i64
  %low = and i64 %at, -$size
  %limit = add i64 %low, $least
  %huge = icmp ugt i64 %need, $size
  br i1 %huge, label %over, label %fits
fits:
  %end = sub i64 %at, %need
  %bad = icmp ult i64 %end, %limit
  br i1 %bad, label %over, label %fine
fine:
  ret void
over:
  %last = or i64 %at, $ones
  %cell = sub i64 %last, $back
  %kept = inttoptr i64 %cell to ptr
$letthrough  %taken = sub i64 %last, %at
  call void @runtime.overflowed(ptr %msg, i64 %n, i64 %need, i64 %taken, i64 %number, i64 $size, i64 $usable, i64 $shown, ptr null)
  unreachable
}
`

// stackListen has the system call the program when an address is touched that cannot be. The
// stack for signals is made as any other, of which only the top is used: its limit is 0, as
// fresh memory is, so whatever the report calls is let through. A program for which one cannot
// be made runs without. A library of C may have asked for the same signals before the program
// starts, to report a crash: what it asked for is kept.
const stackListen = `@cb.stack.signals = internal global i64 0
@cb.stack.segv = internal global [$action x i8] zeroinitializer, align 8
@cb.stack.bus = internal global [$action x i8] zeroinitializer, align 8

; Has the system call the program at a fault of this thread on the stack whose usable bytes start at
; an address, or on none any more where the size is 0.
define internal void @cb.stack.aside(i64 %first, i64 %size) {
entry:
  %where = alloca [24 x i8], align 8
  store i64 %first, ptr %where
  %none = icmp eq i64 %size, 0
  %how = select i1 %none, i32 $without, i32 0
  %state = getelementptr inbounds i8, ptr %where, i64 $stateat
  store i64 0, ptr %state
  store i32 %how, ptr %state
  %sizeat = getelementptr inbounds i8, ptr %where, i64 $sizeat
  store i64 %size, ptr %sizeat
  %set = call i32 @sigaltstack(ptr %where, ptr null)
  ret void
}

define internal void @cb.stack.listen() {
entry:
  %made = call { ptr, i64 } @cb.stack.make(i64 $signals)
  %stack = extractvalue { ptr, i64 } %made, 0
  %absent = icmp eq ptr %stack, null
  br i1 %absent, label %done, label %open
open:
  %low = ptrtoint ptr %stack to i64
  store i64 %low, ptr @cb.stack.signals
  %top = add i64 %low, $size
  %first = sub i64 %top, $signals
  call void @cb.stack.aside(i64 %first, i64 $forsignals)
  %what = alloca [$action x i8], align 8
  store [$action x i8] zeroinitializer, ptr %what
  store ptr @cb.stack.fault, ptr %what
  %flags = getelementptr inbounds i8, ptr %what, i64 $flagsat
  store i32 $says, ptr %flags
  %segv = call i32 @sigaction(i32 11, ptr %what, ptr @cb.stack.segv)
  %bus = call i32 @sigaction(i32 $bus, ptr %what, ptr @cb.stack.bus)
  br label %done
done:
  ret void
}

; Called by the system at a fault. One at an address in the guard of a stack, or in what was
; left below the first one, is an overflow, and the report is told of the record of the stack,
; which is not the one it runs on. For any other the signal does what it did before the program
; listened: the
; instruction runs once more and faults again, so whoever looks at it, a handler of C or the
; system, finds the address and the instruction. A signal that somebody sent is sent again, by
; the program itself: the handler of C finds the program as the sender of that one. From then
; on the signal is no longer the program's, and a function of C that goes past the end of the
; stack ends the program by its signal. A report needs the stack that was made for it, and
; there is none where a library of C has put another one in its place. The function stays the one
; that is called while it runs, since another thread may fault meanwhile. A fault of its own ends
; the program, for the signal is held back on this thread.
define internal void @cb.stack.fault(i32 %signal, ptr %about, ptr %context) {
entry:
  %fp = call ptr @llvm.frameaddress.p0(i32 0)
  %here = ptrtoint ptr %fp to i64
  %base = and i64 %here, -$size
  %ours = load i64, ptr @cb.stack.signals
$known  %place = getelementptr inbounds i8, ptr %about, i64 $addressat
  %at = load i64, ptr %place
  %from = load i64, ptr @cb.stack.from
  %low = load atomic i64, ptr @cb.stack.low monotonic, align 8
  %least = add i64 %low, $guard
  %after = icmp uge i64 %at, %from
  %before = icmp ult i64 %at, %least
  %within = and i1 %after, %before
  %others = load atomic i64, ptr @cb.stack.region.low monotonic, align 8
  %many = load atomic i64, ptr @cb.stack.region.size monotonic, align 8
  %past = sub i64 %at, %others
  %among = icmp ult i64 %past, %many
  %above = and i64 %at, $ones
  %deep = icmp ult i64 %above, $guard
  %started = and i1 %among, %deep
  %hit = or i1 %within, %started
  %inside = and i1 %hit, %known
  br i1 %inside, label %over, label %other
over:
  %start = and i64 %at, -$size
  %stack = select i1 %within, i64 %low, i64 %start
  %top = add i64 %stack, $top
  %record = inttoptr i64 %top to ptr
  call void @runtime.overflowed(ptr null, i64 0, i64 0, i64 0, i64 -2, i64 $size, i64 $usable, i64 $shown, ptr %record)
  unreachable
other:
  %first = icmp eq i32 %signal, 11
  %old = select i1 %first, ptr @cb.stack.segv, ptr @cb.stack.bus
  %back = call i32 @sigaction(i32 %signal, ptr %old, ptr null)
  %codeat = getelementptr inbounds i8, ptr %about, i64 8
  %code = load i32, ptr %codeat
  %less = sub i32 %code, 1
  %fault = icmp ult i32 %less, 65535 ; what was sent has 0, less, or on macOS 65537 and more
  br i1 %fault, label %done, label %sent
sent:
  %raised = call i32 @raise(i32 %signal)
  br label %done
done:
  ret void
}

`

// knownStack asks whether a fault is handled on the stack that the program has made for that.
const knownStack = `  %known = icmp eq i64 %base, %ours
`

// knownStacks asks the same in a program with several threads. The stacks of the others are among
// those of the goroutines. The word at StackLeast is 0 there, and never is on that of a goroutine but
// while it reports an overflow. The other word may say what the monitor has asked the goroutine for that
// had the stack before.
const knownStacks = `  %main = icmp eq i64 %base, %ours
  %region = load atomic i64, ptr @cb.stack.region.low monotonic, align 8
  %extent = load atomic i64, ptr @cb.stack.region.size monotonic, align 8
  %off = sub i64 %base, %region
  %in = icmp ult i64 %off, %extent
  br i1 %in, label %ask, label %asked
ask:
  %limitat = add i64 %base, $leastcell
  %limitp = inttoptr i64 %limitat to ptr
  %limit = load i64, ptr %limitp
  %free = icmp eq i64 %limit, 0
  br label %asked
asked:
  %thread = phi i1 [ false, %entry ], [ %free, %ask ]
  %known = or i1 %main, %thread
`

// stackRegion keeps where the stacks of the goroutines are.
const stackRegion = `@cb.stack.region.low = internal global i64 0
@cb.stack.region.size = internal global i64 0

; Says where the stacks lie, side by side, that the goroutines of the program may have.
define internal void @cb.stack.region(ptr %low, i64 %size) {
entry:
  %at = ptrtoint ptr %low to i64
  store atomic i64 %at, ptr @cb.stack.region.low monotonic, align 8
  store atomic i64 %size, ptr @cb.stack.region.size monotonic, align 8
  ret void
}

`

// calledGroup has what a function of the program does first that C has called.
func calledGroup(on target.Target) Group {
	others, more := "astray", ""
	if on.Threads {
		others = "others"
		more = `others:
  %region = load atomic i64, ptr @cb.stack.region.low monotonic, align 8
  %extent = load atomic i64, ptr @cb.stack.region.size monotonic, align 8
  %off = sub i64 %at, %region
  %in = icmp ult i64 %off, %extent
  br i1 %in, label %ours, label %astray
`
	}
	return Group{
		Name:     "called",
		Routines: []string{"cb.called.here", "cb.called.astray"},
		Needs:    []string{"stack", "c.write"},
		Declares: []string{declExit, "ptr @llvm.frameaddress.p0(i32)", "i32 @usleep(i32)"},
		Text: `; Whether the function that C has called runs on the stack of a goroutine. On any other the program
; ends with a message.
define internal void @cb.called.here(ptr %text, i64 %n) alwaysinline {
entry:
  %fp = call ptr @llvm.frameaddress.p0(i32 0)
  %at = ptrtoint ptr %fp to i64
  %low = and i64 %at, -` + strconv.FormatInt(on.Stack, 10) + `
  %main = load atomic i64, ptr @cb.stack.low monotonic, align 8
  %first = icmp eq i64 %low, %main
  br i1 %first, label %ours, label %` + others + `
` + more + `astray:
  call void @cb.called.astray(ptr %text, i64 %n)
  unreachable
ours:
  ret void
}

; Ends the program where nothing of the package runtime can be called: the thread is not the program's. Where two
; threads come here at once, one report is written, and the other thread leaves it the time for that.
@cb.called.told = internal global i32 0

define internal void @cb.called.astray(ptr %text, i64 %n) noinline cold noreturn {
entry:
  %told = atomicrmw xchg ptr @cb.called.told, i32 1 monotonic
  %first = icmp eq i32 %told, 0
  br i1 %first, label %tells, label %waits
tells:
  %written = call i64 @cb.c.write(i32 2, ptr %text, i64 %n)
  br label %ends
waits:
  %slept = call i32 @usleep(i32 100000)
  br label %ends
ends:
  call void @_exit(i32 2)
  unreachable
}
`,
		Unwatched: true,
	}
}

// watchedBegin runs first on the stack of a program that is built with the address sanitizer.
const watchedBegin = `@cb.stack.first = internal global ptr null
@cb.stack.fake = internal global ptr null
@cb.stack.system = internal global ptr null
@cb.stack.system.size = internal global i64 0

define internal i32 @cb.stack.begin() {
entry:
  call void @__sanitizer_finish_switch_fiber(ptr null, ptr @cb.stack.system, ptr @cb.stack.system.size)
  %run = load ptr, ptr @cb.stack.first
  %status = call i32 %run()
  %back = load ptr, ptr @cb.stack.system
  %size = load i64, ptr @cb.stack.system.size
  call void @__sanitizer_start_switch_fiber(ptr null, ptr %back, i64 %size)
  ret i32 %status
}

`

// stackEnter returns the routine that calls a function on another stack, whose top it is
// given, and comes back with what the function returned. It is written for each processor.
// The unwinder finds the end of the stack at it: it says that its caller is not known.
func stackEnter(on target.Target) string {
	code := []string{".cfi_undefined rip", "push %rbp", "mov %rsp, %rbp", "mov %rdi, %rsp", "call *%rsi", "mov %rbp, %rsp", "pop %rbp", "ret"}
	if on.Processor == "arm64" {
		code = []string{".cfi_undefined x30", "stp x29, x30, [sp, #-16]!", "mov x29, sp", "mov sp, x0", "blr x1", "mov sp, x29", "ldp x29, x30, [sp], #16", "ret"}
	}
	return "; Calls a function of no parameters on the stack whose top is given.\n" +
		"define internal i32 @cb.stack.enter(ptr %top, ptr %run) naked noinline uwtable {\nentry:\n" +
		"  call void asm sideeffect \"" + strings.Join(code, "\\0A") + "\", \"\"()\n" +
		"  unreachable\n}\n"
}

// StackAsk returns the instruction with which a function of the program calls cb.stack.ask, given its
// number. For LLVM it is a piece of assembly that changes next to nothing, so that a loop keeps its
// values in registers around the check of a function that was put into it.
//
// The address sanitizer does not follow the frame of a function that holds a piece of assembly, and a
// use of a variable of a function that has returned would go unseen. For it this is a call.
func StackAsk(on target.Target, number string) string {
	if on.Addresses() {
		return "notail call void @cb.stack.asked(i64 " + number + ") noinline"
	}
	if on.Processor == "arm64" {
		// The number is written in halves: what does not fit one instruction would be read from behind
		// the code otherwise, which has to be near.
		n, _ := strconv.ParseInt(number, 10, 64)
		load := "movz w9, #" + strconv.FormatInt(n&0xffff, 10)
		if high := n >> 16 & 0xffff; high != 0 {
			load += "\\0Amovk w9, #" + strconv.FormatInt(high, 10) + ", lsl #16"
		}
		return `call void asm sideeffect "` + load + `\0Abl ${0:c}", "S,~{x9},~{x16},~{x17},~{lr},~{memory},~{cc}"(ptr @cb.stack.ask)`
	}
	return `call void asm sideeffect "movl $1, %eax\0Acall ${0:P}", "s,i,~{rax},~{memory},~{dirflag},~{fpsr},~{flags}"(ptr @cb.stack.ask, i64 ` + number + `)`
}

// stackAsk returns the routine that a function of the program calls where its check fails, in a
// program that starts goroutines. The stack is at its end, or the goroutine is asked for its turn.
// The caller knows nothing of a call, so every register is kept that it may have something in: those
// that a function may change as well, and all of those for floating point numbers. The caller has a
// frame pointer, which its check has compared. While the goroutine answers, the limit is taken away,
// since that is done in the room below it.
func stackAsk(on target.Target) string {
	mask := strconv.FormatInt(on.Stack-1, 10)
	code := []string{}
	add := func(lines ...string) { code = append(code, lines...) }
	constraint := "s,s,~{memory}"
	if on.Processor == "arm64" {
		constraint = "S,S,~{memory}"
		// x18 is a register like the others, but on systems that keep it for themselves.
		words := [][2]string{{"x0", "x1"}, {"x2", "x3"}, {"x4", "x5"}, {"x6", "x7"}, {"x8", "x10"}, {"x11", "x12"}, {"x13", "x14"}, {"x15", "x18"}}
		if on.System == "darwin" {
			words[7][1] = "xzr"
		}
		keeps := func(do string, last int) {
			for i, w := range words {
				if i < last {
					add(do + " " + w[0] + ", " + w[1] + ", [sp, #" + strconv.Itoa(16*i) + "]")
				}
			}
			for i := 0; i < 32; i += 2 {
				add(do + " q" + strconv.Itoa(i) + ", q" + strconv.Itoa(i+1) + ", [sp, #" + strconv.Itoa(128+16*i) + "]")
			}
		}
		add("stp x29, x30, [sp, #-16]!", ".cfi_def_cfa_offset 16", ".cfi_offset x30, -8", ".cfi_offset x29, -16", "mov x29, sp", ".cfi_def_cfa_register x29", "sub sp, sp, #640")
		keeps("stp", 8)
		add("ldr x16, [x29]", "orr x17, x16, #"+mask, "ldur x0, [x17, #-"+strconv.Itoa(StackLeast-1)+"]", "cmp x16, x0", "b.lo 1f",
			"stur xzr, [x17, #-"+strconv.Itoa(StackLeast-1)+"]", "bl ${0:c}")
		if on.System == "darwin" {
			words[7] = [2]string{"x15", "x16"} // nothing is loaded into xzr by a pair with itself
		}
		keeps("ldp", 8)
		add("mov sp, x29", "ldp x29, x30, [sp], #16", ".cfi_remember_state", ".cfi_def_cfa sp, 0", ".cfi_restore x30", ".cfi_restore x29", "ret",
			".cfi_restore_state", "1:", "sxtw x0, w9", "bl ${1:c}", "brk #1")
	} else {
		words := []string{"rcx", "rdx", "rsi", "rdi", "r8", "r9", "r10", "r11"}
		word := strconv.Itoa(1 - StackLeast)
		add("push %rbp", ".cfi_def_cfa_offset 16", ".cfi_offset %rbp, -16", "mov %rsp, %rbp", ".cfi_def_cfa_register %rbp", "and $$-16, %rsp", "sub $$320, %rsp")
		for i, w := range words {
			add("mov %" + w + ", " + strconv.Itoa(8*i) + "(%rsp)")
		}
		add("mov (%rbp), %r10", "movl $$"+mask+", %r11d", "or %r10, %r11", "mov "+word+"(%r11), %rdi", "cmp %rdi, %r10", "jb 1f")
		for i := range 16 {
			add("movaps %xmm" + strconv.Itoa(i) + ", " + strconv.Itoa(64+16*i) + "(%rsp)")
		}
		add("movq $$0, "+word+"(%r11)", "call ${0:P}")
		for i := range 16 {
			add("movaps " + strconv.Itoa(64+16*i) + "(%rsp), %xmm" + strconv.Itoa(i))
		}
		for i, w := range words {
			add("mov " + strconv.Itoa(8*i) + "(%rsp), %" + w)
		}
		add("mov %rbp, %rsp", "pop %rbp", ".cfi_remember_state", ".cfi_def_cfa %rsp, 8", ".cfi_restore %rbp", "ret",
			".cfi_restore_state", "1:", "movslq %eax, %rdi", "call ${1:P}", "ud2")
	}
	text := `; Called by a function of the program whose check has failed, with its number in one register. It
; comes back once the goroutine has its turn again.
define internal void @cb.stack.ask() naked noinline uwtable {
entry:
  call void asm sideeffect "` + strings.Join(code, "\\0A") + `", "` + constraint + `"(ptr @runtime.answer, ptr @cb.stack.over)
  unreachable
}
`
	if on.Addresses() {
		// It leaves the frame pointer as it is, which is that of the function that asks.
		jump, constraint := "movl %edi, %eax\\0Ajmp ${0:P}", "s"
		if on.Processor == "arm64" {
			jump, constraint = "mov w9, w0\\0Ab ${0:c}", "S"
		}
		text += `
; The same as a function like any other, which is given the number.
define internal void @cb.stack.asked(i64 %number) naked noinline uwtable {
entry:
  call void asm sideeffect "` + jump + `", "` + constraint + `,~{memory}"(ptr @cb.stack.ask)
  unreachable
}
`
	}
	return text
}

// wasiStackStart finds the limit of the stack on WASI. The link places the stack first in
// memory, below the data and the heap, sets its size, and names its low end
// __stack_low. A frame that runs past that end wraps the stack pointer to an address
// near 4 GiB, which the cap on memory keeps out of reach, and the module traps; the
// reserve keeps the frames that are asked about clear of it.
const wasiStackStart = `@__stack_low = external global i8

define internal void @cb.stack.init() {
entry:
  %low = ptrtoint ptr @__stack_low to i64
  %limit = add i64 %low, 262144
  store i64 %limit, ptr @cb.stack.limit
  ret void
}
`

// wasiStackRoom is the question asked before a large frame is made.
const wasiStackRoom = `; Called before a function with a large frame is entered: need is the room its
; variables take. The frame would start just below this one.
define internal void @cb.stack.room(i64 %need, ptr %msg, i64 %n, ptr %pos, i64 %posn) noinline {
entry:
  %fp = call ptr @llvm.frameaddress.p0(i32 0)
  %at = ptrtoint ptr %fp to i64
  %limit = load i64, ptr @cb.stack.limit
  %huge = icmp ugt i64 %need, %at
  br i1 %huge, label %over, label %fits
fits:
  %low = sub i64 %at, %need
  %bad = icmp ult i64 %low, %limit
  br i1 %bad, label %over, label %fine
fine:
  ret void
over:
  call void @cb.out.error()
  call void @cb.out.bytes(ptr @cb.text.over, i64 13)
  call void @cb.out.bytes(ptr %msg, i64 %n)
  call void @cb.out.byte(i8 10)
  call void @cb.out.bytes(ptr %pos, i64 %posn)
  call void @cb.out.flush()
  call void @_exit(i32 2)
  unreachable
}
`
