package rtir

import (
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/target"
)

// What goroutines need of the machine: to find the record of the one that runs, to give a new
// one its first frame, and to go from the stack of one to the stack of another. Who runs next
// is decided by the package `runtime` (see sched.cb there).

// ScheduleStorage is the size in bytes of the storage for the struct `scheduler` of the package
// `runtime`. A test holds the two to each other.
const ScheduleStorage = 2048

// ScheduleName is the name of that storage.
const ScheduleName = "cb.go.storage"

// WorkerAway is where in the struct `worker` of the package `runtime` a thread that ends says so, and
// workerGone is what it writes there, which is `gone` in the package.
const (
	WorkerAway = 104
	workerGone = 4
)

// aloneGroup has what a program knows of its one goroutine on a target that has no others.
func aloneGroup() Group {
	return Group{
		Name:     "alone",
		Routines: []string{"cb.go.pins"},
		Text: `@cb.go.pinned = internal global i64 0

; Where it stands how often the goroutine was pinned to its thread, and not yet let go.
define internal ptr @cb.go.pins() {
entry:
  ret ptr @cb.go.pinned
}
`,
	}
}

// routineGroup has what every program asks of its goroutines, also one that has only the first.
func routineGroup(on target.Target) Group {
	g := Group{
		Name:     "routine",
		Routines: []string{"cb.go.self", "cb.go.state", "cb.go.size", "cb.go.least", "cb.go.guard", "cb.go.watched", "cb.go.keepsto", "cb.go.waitslong", "cb.go.hasc", "cb.go.useserrno", "cb.go.root", "cb.go.leaks", "cb.go.leave", "cb.go.most", "cb.go.room", "cb.go.again", "cb.go.hush", "cb.go.pause", "cb.go.soon", "cb.go.inorder", "cb.go.drain", "cb.go.errno", "cb.go.fails", "cb.go.before", "cb.go.after", "cb.go.ready"},
		Declares: []string{"ptr @llvm.frameaddress.p0(i32)", ErrnoFunction(on)},

		Unwatched: true,
	}
	leave, ready, output, drain := "", "", "", "  ret i8 1\n"
	if on.Threads {
		g.Calls = append(g.Calls, "leave", "ready")
		leave = "  call void @runtime.leave(i32 %then)\n"
		ready = "  call void @runtime.ready(ptr %waiter)\n"
		name := "stdout"
		if on.System == "darwin" {
			name = "__stdoutp"
		}
		output = "@" + name + " = external global ptr\n"
		g.Declares = append(g.Declares, "i32 @ftrylockfile(ptr)", "i32 @fflush(ptr)", "void @funlockfile(ptr)")
		drain = strings.ReplaceAll(drainText, "$output", name)
	}
	pins, long, ofC, errno := "0", "0", "0", "0"
	if on.Pins {
		pins = "1"
	}
	if on.WaitsLong {
		long = "1"
	}
	if on.HasC {
		ofC = "1"
	}
	if on.UsesErrno {
		errno = "1"
	}
	root, leaks, watched := "", "", "0"
	if on.Addresses() {
		watched = "1"
		g.Declares = append(g.Declares, "void @__lsan_register_root_region(ptr, i64)", "void @__lsan_do_leak_check()")
		g.Declares = append(g.Declares, "ptr @__asan_addr_is_in_fake_stack(ptr, ptr, ptr, ptr)")
		root, leaks = rootText, "  call void @__lsan_do_leak_check()\n"
	}
	most, room, again, hush := int64(1)<<22, int64(1)<<42, "1", ""
	if on.Races != target.NoRaces {
		// It has room for 8128 threads and goroutines at a time, and for fewer addresses.
		most, room = 7<<10, 1<<38
	}
	if on.Races == target.ProgramRaces {
		again = "0"
		g.Declares = append(g.Declares, "void @AnnotateIgnoreSyncBegin(ptr, i32)", "void @AnnotateIgnoreSyncEnd(ptr, i32)", "void @AnnotateIgnoreReadsBegin(ptr, i32)", "void @AnnotateIgnoreReadsEnd(ptr, i32)", "void @AnnotateIgnoreWritesBegin(ptr, i32)", "void @AnnotateIgnoreWritesEnd(ptr, i32)")
		hush = hushText
	}
	before, after := "", ""
	if on.Races != target.NoRaces {
		g.Declares = append(g.Declares, "void @__tsan_acquire(ptr)", "void @__tsan_release(ptr)")
		before, after = "  call void @__tsan_release(ptr %p)\n", "  call void @__tsan_acquire(ptr %p)\n"
	}
	futex := ""
	if on.System == "linux" {
		g.Routines = append(g.Routines, "cb.go.futex", "cb.go.longest")
		longest := int64(1e6)
		if on.Races == target.AllRaces {
			longest = 1e11 // a wake that is lost, which the limit hides, makes the program stand still
		}
		futex = `
; Has this thread sleep as long as a word of memory is what it was, or wakes one that does. It is no
; call of a function of C: a program may declare the one that would do it, syscall, in its own way.
define internal i64 @cb.go.futex(ptr %word, i64 %what, i64 %value, ptr %until) {
entry:
  %result = call i64 ` + switchingOn(on).futex + `ptr %word, i64 %what, i64 %value, ptr %until)
  ret i64 %result
}

; For how many nanoseconds at most a thread sleeps that waits for a lock of the scheduler.
define internal i64 @cb.go.longest() {
entry:
  ret i64 ` + strconv.FormatInt(longest, 10) + `
}
`
	}
	number := func(n int64) string { return strconv.FormatInt(n, 10) }
	g.Text = output + `@` + ScheduleName + ` = internal global [` + strconv.Itoa(ScheduleStorage) + ` x i8] zeroinitializer, align 128

; What the package runtime knows of the goroutines of the program.
define internal ptr @cb.go.state() {
entry:
  ret ptr @cb.go.storage
}

; The record of the goroutine that runs, at the top of its stack.
define internal ptr @cb.go.self() {
entry:
  %fp = call ptr @llvm.frameaddress.p0(i32 0)
  %at = ptrtoint ptr %fp to i64
  %last = or i64 %at, ` + number(on.Stack-1) + `
  %low = sub i64 %last, ` + number(StackRecord-1) + `
  %record = inttoptr i64 %low to ptr
  ret ptr %record
}

; The size of a stack, how far above its low end the limit lies, and how much of that is the
; guard.
define internal i64 @cb.go.size() {
entry:
  ret i64 ` + number(on.Stack) + `
}

define internal i64 @cb.go.least() {
entry:
  ret i64 ` + number(on.Guard()+on.Room()) + `
}

define internal i64 @cb.go.guard() {
entry:
  ret i64 ` + number(on.Guard()) + `
}

; Gives the turn of this goroutine to another one, as leave of the package runtime does. A program
; without a go statement has no other, and does not contain what looks for one.
define internal void @cb.go.leave(i32 %then) {
entry:
` + leave + `  ret void
}

; Has a goroutine go on that waits, as ready of the package runtime does.
define internal void @cb.go.ready(ptr %waiter) {
entry:
` + ready + `  ret void
}

; Whether the program is built with the address sanitizer.
define internal i8 @cb.go.watched() {
entry:
  ret i8 ` + watched + `
}

; Whether a goroutine of the program may be kept on its thread, and whether it has functions of C
; that may wait.
define internal i8 @cb.go.keepsto() alwaysinline {
entry:
  ret i8 ` + pins + `
}

define internal i8 @cb.go.waitslong() alwaysinline {
entry:
  ret i8 ` + long + `
}

define internal i8 @cb.go.hasc() alwaysinline {
entry:
  ret i8 ` + ofC + `
}

define internal i8 @cb.go.useserrno() alwaysinline {
entry:
  ret i8 ` + errno + `
}

; For the address sanitizer, which looks for storage that nothing refers to when the program
; ends: what lies at these addresses refers to some.
define internal void @cb.go.root(ptr %from, i64 %n, ptr %fake) {
entry:
` + root + `  ret void
}

define internal void @cb.go.leaks() {
entry:
` + leaks + `  ret void
}

; How many stacks a program can have at most, and how many bytes of addresses for them.
define internal i64 @cb.go.most() {
entry:
  ret i64 ` + number(most) + `
}

define internal i64 @cb.go.room() {
entry:
  ret i64 ` + number(room) + `
}

; Whether the stack of a goroutine that has ended is to be used again before all others were. Where
; the thread sanitizer watches the program alone, the two goroutines that have it count as ordered.
define internal i8 @cb.go.again() {
entry:
  ret i8 ` + again + `
}

; Writes what C has gathered for its standard output, and returns 0 where another thread has that.
define internal i8 @cb.go.drain() {
entry:
` + drain + `}

; Has the thread sanitizer look away, or look again, where it watches the program alone: the locks
; of the scheduler, and that of the output, are not an order that the program could rely on.
define internal void @cb.go.hush(i8 %on) {
entry:
` + hush + `  ret void
}

; Tells the thread sanitizer that what was done here comes before what another goroutine does that
; asks for the same address, and that what is done from here on comes after what others did that
; named it.
define internal void @cb.go.before(ptr %p) alwaysinline {
entry:
` + before + `  ret void
}

define internal void @cb.go.after(ptr %p) alwaysinline {
entry:
` + after + `  ret void
}

; The number of the last error that a function of C reported on this thread, and what puts one there.
; A goroutine may have changed its thread between two calls, so they are never merged into one.
define internal i32 @cb.go.errno() noinline {
entry:
  %at = call ` + ErrnoFunction(on) + `
  %number = load i32, ptr %at
  ret i32 %number
}

define internal void @cb.go.fails(i32 %number) noinline {
entry:
  %at = call ` + ErrnoFunction(on) + `
  store i32 %number, ptr %at
  ret void
}

; Has the processor bring what lies at an address, which this thread is about to change soon. Nothing happens
; where the address leads nowhere.
define internal void @cb.go.soon(ptr %p) alwaysinline {
entry:
  call void asm sideeffect "` + switchingOn(on).soon + `", "r"(ptr %p)
  ret void
}

; For a thread that looks again and again at what another one is about to change.
define internal void @cb.go.pause() alwaysinline {
entry:
  call void asm sideeffect "` + switchingOn(on).pause + `", ""()
  ret void
}

define internal void @cb.go.inorder() alwaysinline {
entry:
  call void asm sideeffect "", "~{memory}"()
  ret void
}
` + futex
	return g
}

const drainText = `  %output = load ptr, ptr @$output
  %refused = call i32 @ftrylockfile(ptr %output)
  %free = icmp eq i32 %refused, 0
  br i1 %free, label %write, label %busy
write:
  %written = call i32 @fflush(ptr %output)
  call void @funlockfile(ptr %output)
  ret i8 1
busy:
  ret i8 0
`

const hushText = `  %begins = icmp ne i8 %on, 0
  br i1 %begins, label %begin, label %end
begin:
  call void @AnnotateIgnoreSyncBegin(ptr null, i32 0)
  call void @AnnotateIgnoreReadsBegin(ptr null, i32 0)
  call void @AnnotateIgnoreWritesBegin(ptr null, i32 0)
  ret void
end:
  call void @AnnotateIgnoreWritesEnd(ptr null, i32 0)
  call void @AnnotateIgnoreReadsEnd(ptr null, i32 0)
  call void @AnnotateIgnoreSyncEnd(ptr null, i32 0)
`

// rootText names a stack that a goroutine has left, and with it the frames that the sanitizer
// keeps apart to find a borrow of a frame that is gone. A function that has such a frame keeps
// its address on the stack, or in a register, which the switch has put there.
const rootText = `  %begin = alloca ptr
  %end = alloca ptr
  call void @__lsan_register_root_region(ptr %from, i64 %n)
  %none = icmp eq ptr %fake, null
  br i1 %none, label %out, label %loop
loop:
  %i = phi i64 [ 0, %entry ], [ %next, %on ]
  %more = icmp slt i64 %i, %n
  br i1 %more, label %look, label %out
look:
  %at = getelementptr inbounds i8, ptr %from, i64 %i
  %word = load ptr, ptr %at, !nosanitize !{}
  %real = call ptr @__asan_addr_is_in_fake_stack(ptr %fake, ptr %word, ptr %begin, ptr %end)
  %other = icmp eq ptr %real, null
  br i1 %other, label %on, label %frame
frame:
  %low = load ptr, ptr %begin
  %high = load ptr, ptr %end
  %from.at = ptrtoint ptr %low to i64
  %to.at = ptrtoint ptr %high to i64
  %size = sub i64 %to.at, %from.at
  call void @__lsan_register_root_region(ptr %low, i64 %size)
  br label %on
on:
  %next = add i64 %i, 8
  br label %loop
out:
`

// guardGroup has what stands around a call of a function of C in a program that starts goroutines: the stack
// that it runs on has to have a guard. The answer of the first is handed to the second.
func guardGroup(on target.Target) Group {
	return Group{
		Name:     "guard",
		Routines: []string{"cb.go.shuts", "cb.go.opens"},
		Calls:    []string{"shutsGuard", "opensGuard"},
		Declares: []string{"ptr @llvm.frameaddress.p0(i32)"},

		Unwatched: true,
		Text: `; Gives the stack a guard where it has none, and returns 1 where that is there for this one call.
define internal i8 @cb.go.shuts() alwaysinline {
entry:
  %fp = call ptr @llvm.frameaddress.p0(i32 0)
  %at = ptrtoint ptr %fp to i64
  %last = or i64 %at, ` + strconv.FormatInt(on.Stack-1, 10) + `
  %where = sub i64 %last, ` + strconv.FormatInt(StackRecord-StackWalled-1, 10) + `
  %walledat = inttoptr i64 %where to ptr
  %walled = load i64, ptr %walledat
  %has = icmp ne i64 %walled, 0
  br i1 %has, label %done, label %shut
shut:
  %once = call i8 @runtime.shutsGuard() cold noinline
  br label %done
done:
  %answer = phi i8 [ 0, %entry ], [ %once, %shut ]
  ret i8 %answer
}

define internal void @cb.go.opens(i8 %answer) alwaysinline {
entry:
  %stays = icmp eq i8 %answer, 0
  br i1 %stays, label %done, label %open
open:
  call void @runtime.opensGuard() cold noinline
  br label %done
done:
  ret void
}
`,
	}
}

// ThreadLocal is what LLVM has for the address of a variable of this thread.
const ThreadLocal = "ptr @llvm.threadlocal.address.p0(ptr)"

// goGroup starts goroutines, switches between them, and starts the threads that they run on.
func goGroup(on target.Target) Group {
	handle := "i64" // what C calls a pthread_t, as a program declares it that names these functions too
	if on.System == "darwin" {
		handle = "ptr"
	}
	g := Group{
		Name:     "go",
		Routines: []string{"cb.go.anew", "cb.go.first", "cb.go.switch", "cb.go.land", "cb.go.lift", "cb.go.thread", "cb.go.over"},
		Needs:    []string{"routine", "stack"},
		Declares: []string{"i32 @pthread_create(ptr, ptr, ptr, ptr)", handle + " @pthread_self()", "i32 @pthread_detach(" + handle + ")"},

		Unwatched: true,
	}
	before, after, clean, land, lift, over, own := "", "", "", "", "", "", ""
	// A fault on the thread is reported on a stack of its own (see stackListen).
	aside := `  %faultsat = getelementptr inbounds i8, ptr %places, i64 8
  %faults = load ptr, ptr %faultsat
  %top = ptrtoint ptr %faults to i64
  %least = add i64 %top, ` + strconv.FormatInt(StackRecord-on.Stack+on.Guard(), 10) + `
  call void @cb.stack.aside(i64 %least, i64 ` + strconv.FormatInt(on.Stack-on.Guard()-StackRecord, 10) + `)
`
	back := "  call void @cb.stack.aside(i64 0, i64 0)\n"
	if on.Addresses() {
		aside = `  %fake = alloca ptr
  %at = ptrtoint ptr %home to i64
  %low = and i64 %at, -$size
  %bottom = inttoptr i64 %low to ptr
  call void @__sanitizer_start_switch_fiber(ptr %fake, ptr %bottom, i64 $size)
`
		g.Declares = append(g.Declares, "void @__sanitizer_start_switch_fiber(ptr, ptr, i64)", "void @__sanitizer_finish_switch_fiber(ptr, ptr, ptr)", "void @__asan_unpoison_memory_region(ptr, i64)")
		before = `  %over = icmp ne i64 %ends, 0
  %kept = getelementptr inbounds i8, ptr %from, i64 8
  %save = select i1 %over, ptr null, ptr %kept
  %at = ptrtoint ptr %to to i64
  %low = and i64 %at, -$size
  %bottom = inttoptr i64 %low to ptr
  call void @__sanitizer_start_switch_fiber(ptr %save, ptr %bottom, i64 $size)
`
		after = `  %fake = load ptr, ptr %kept
  call void @__sanitizer_finish_switch_fiber(ptr %fake, ptr null, ptr null)
`
		// Where the stack before was that of the system, a thread may go back to it at its end.
		land = `  %record = call ptr @cb.go.self()
  %low = getelementptr inbounds i8, ptr %record, i64 $system
  %length = getelementptr inbounds i8, ptr %low, i64 8
  call void @__sanitizer_finish_switch_fiber(ptr null, ptr %low, ptr %length)
`
		lift = `  %record = call ptr @cb.go.self()
  %lowat = getelementptr inbounds i8, ptr %record, i64 $system
  %low = load ptr, ptr %lowat
  %lengthat = getelementptr inbounds i8, ptr %lowat, i64 8
  %length = load i64, ptr %lengthat
  call void @__sanitizer_start_switch_fiber(ptr null, ptr %low, i64 %length)
`
		back = `  %left = load ptr, ptr %fake
  call void @__sanitizer_finish_switch_fiber(ptr %left, ptr null, ptr null)
`
		// The last frames of the goroutine that had the stack before were never left.
		clean = `  %kept = getelementptr inbounds i8, ptr %record, i64 8
  store ptr null, ptr %kept
  %used = getelementptr inbounds i8, ptr %record, i64 -65536
  call void @__asan_unpoison_memory_region(ptr %used, i64 65536)
`
	}
	if on.Races != target.NoRaces {
		// Every goroutine is a fiber of the sanitizer, whose address the record holds. That one is made
		// by another orders the two, and so does it where a stack is used again.
		how := "1"
		if on.Races == target.AllRaces {
			how = "0"
		}
		g.Declares = append(g.Declares, "ptr @__tsan_get_current_fiber()", "ptr @__tsan_create_fiber(i32)", "void @__tsan_switch_to_fiber(ptr, i32)", "void @__tsan_destroy_fiber(ptr)", "void @__tsan_acquire(ptr)", "void @__tsan_release(ptr)")
		clean = `  %kept = getelementptr inbounds i8, ptr %record, i64 8
  %made = call ptr @__tsan_create_fiber(i32 0)
  store ptr %made, ptr %kept
`
		before = `  %over = icmp ne i64 %ends, 0
  br i1 %over, label %last, label %turn
last:
  call void @__tsan_release(ptr %from)
  br label %turn
turn:
  %mine = call ptr @__tsan_get_current_fiber()
  %kept = getelementptr inbounds i8, ptr %from, i64 8
  store ptr %mine, ptr %kept
  %theirs = getelementptr inbounds i8, ptr %to, i64 8
  %fiber = load ptr, ptr %theirs
  call void @__tsan_switch_to_fiber(ptr %fiber, i32 ` + how + `)
`
		land = `  %record = call ptr @cb.go.self()
  call void @__tsan_acquire(ptr %record)
`
		aside = `  %own = call ptr @__tsan_get_current_fiber()
  %kept = getelementptr inbounds i8, ptr %home, i64 8
  %fiber = load ptr, ptr %kept
  call void @__tsan_switch_to_fiber(ptr %fiber, i32 ` + how + `)
`
		// Another thread may have the stack of the home later, for the same worker.
		back = "  call void @__tsan_release(ptr %home)\n  call void @__tsan_switch_to_fiber(ptr %own, i32 " + how + ")\n  call void @__tsan_acquire(ptr %home)\n"
		over = `  %kept = getelementptr inbounds i8, ptr %record, i64 8
  %fiber = load ptr, ptr %kept
  call void @__tsan_destroy_fiber(ptr %fiber)
`
		if on.System == "darwin" {
			// Whoever finds a race asks for the block that holds what the thread has for itself (see racesOnMac in
			// the package emit). The system makes that block at the first use, which is not to come in the middle
			// of a report: so each thread uses it before it runs a goroutine, and so does whoever starts one.
			g.Declares = append(g.Declares, ThreadLocal)
			touch := `  %apart = call ptr @llvm.threadlocal.address.p0(ptr @cb.races.own)
  store volatile i8 0, ptr %apart
`
			clean, aside = touch+clean, touch+aside
			own = "\n@cb.races.own = internal thread_local global i8 0\n"
		}
	}
	p := switchingOn(on)
	text := own + strings.NewReplacer("$before", before, "$after", after, "$clean", clean, "$land", land, "$lift", lift, "$aside", aside, "$inside", back, "$over", over).Replace(goText)
	text = strings.NewReplacer("$handle", handle, "$system", strconv.Itoa(StackSystem), "$away", strconv.Itoa(WorkerAway), "$gone", strconv.Itoa(workerGone), "$size", strconv.FormatInt(on.Stack, 10), "$frame", strconv.Itoa(p.frame), "$back", strconv.Itoa(p.back), "$call", strconv.Itoa(p.call),
		"$change", strings.Join(p.change, "\\0A"), "$begin", strings.Join(p.begin, "\\0A")).Replace(text)
	g.Text = text
	return g
}

// A switching is how a goroutine leaves the processor and comes back. A function call saves most
// of the registers already: the others are kept on the stack, below everything else.
type switching struct {
	change []string // saves them, stores the stack pointer, takes the other one, and restores
	begin  []string // the first function of a goroutine, which calls what a kept register holds
	frame  int      // how many bytes below the record of a new goroutine its stack pointer is
	back   int      // where in these the address is that the switch returns to
	call   int      // and where the register is that begin calls
	pause  string   // the instruction for a thread that waits for another one for a moment
	soon   string   // the one that asks for memory which is changed soon. An older processor does nothing at it
	futex  string   // the call of the Linux kernel that has a thread sleep or wakes one
}

func switchingOn(on target.Target) switching {
	if on.Processor == "arm64" {
		return onArm64
	}
	return onX86
}

var onX86 = switching{
	change: []string{
		"push %rbp", ".cfi_adjust_cfa_offset 8", "push %rbx", ".cfi_adjust_cfa_offset 8", "push %r12", ".cfi_adjust_cfa_offset 8",
		"push %r13", ".cfi_adjust_cfa_offset 8", "push %r14", ".cfi_adjust_cfa_offset 8", "push %r15", ".cfi_adjust_cfa_offset 8",
		"mov %rsp, (%rdi)", "mov %rsi, %rsp",
		"pop %r15", ".cfi_adjust_cfa_offset -8", "pop %r14", ".cfi_adjust_cfa_offset -8", "pop %r13", ".cfi_adjust_cfa_offset -8",
		"pop %r12", ".cfi_adjust_cfa_offset -8", "pop %rbx", ".cfi_adjust_cfa_offset -8", "pop %rbp", ".cfi_adjust_cfa_offset -8", "ret",
	},
	// The stack pointer is a multiple of sixteen before a call.
	begin: []string{".cfi_undefined rip", "call *%rbx", "ud2"},
	frame: 72, back: 48, call: 32, pause: "pause", soon: "prefetchw ($0)",
	futex: `asm sideeffect "syscall", "={rax},{rax},{rdi},{rsi},{rdx},{r10},~{rcx},~{r11},~{memory},~{dirflag},~{fpsr},~{flags}"(i64 202, `,
}

var onArm64 = switching{
	change: []string{
		"sub sp, sp, #160", ".cfi_adjust_cfa_offset 160",
		"stp x19, x20, [sp]", "stp x21, x22, [sp, #16]", "stp x23, x24, [sp, #32]", "stp x25, x26, [sp, #48]", "stp x27, x28, [sp, #64]", "stp x29, x30, [sp, #80]",
		"stp d8, d9, [sp, #96]", "stp d10, d11, [sp, #112]", "stp d12, d13, [sp, #128]", "stp d14, d15, [sp, #144]",
		"mov x9, sp", "str x9, [x0]", "mov sp, x1",
		"ldp x19, x20, [sp]", "ldp x21, x22, [sp, #16]", "ldp x23, x24, [sp, #32]", "ldp x25, x26, [sp, #48]", "ldp x27, x28, [sp, #64]", "ldp x29, x30, [sp, #80]",
		"ldp d8, d9, [sp, #96]", "ldp d10, d11, [sp, #112]", "ldp d12, d13, [sp, #128]", "ldp d14, d15, [sp, #144]",
		"add sp, sp, #160", ".cfi_adjust_cfa_offset -160", "ret",
	},
	begin: []string{".cfi_undefined x30", "blr x19", "brk #1"},
	frame: 160, back: 88, call: 0, pause: "isb", soon: "prfm pstl1keep, [$0]",
	futex: `asm sideeffect "svc #0", "={x0},{x8},{x0},{x1},{x2},{x3},~{memory},~{cc}"(i64 98, `,
}

// goText is what is alike on every system.
const goText = `; What is done for a sanitizer before a goroutine begins on a stack, given its record, by the one that
; starts it.
define internal void @cb.go.anew(ptr %record) {
entry:
$clean  ret void
}

; Gives a new goroutine its first frame, given its record, and returns its stack pointer: a
; switch to it comes to the function that begins it. Every other register it finds is 0.
define internal ptr @cb.go.first(ptr %record) {
entry:
  %sp = getelementptr inbounds i8, ptr %record, i64 -$frame
  store [$frame x i8] zeroinitializer, ptr %sp, align 8
  %back = getelementptr inbounds i8, ptr %sp, i64 $back
  store ptr @cb.go.begin, ptr %back
  %call = getelementptr inbounds i8, ptr %sp, i64 $call
  store ptr @cb.go.enter, ptr %call
  ret ptr %sp
}

; Leaves the stack of the goroutine with the record from, and goes on with the goroutine whose
; record is to where that left its own. It returns when a switch leads back to from, which is
; never where ends is not 0. Other goroutines change what lies in memory meanwhile, so LLVM is
; to know nothing of the function.
define internal void @cb.go.switch(ptr %from, ptr %to, i64 %ends) noinline optnone {
entry:
$before  %sp = load ptr, ptr %to
  call void @cb.go.change(ptr %from, ptr %sp)
$after  ret void
}

; What a new goroutine does first, for the sanitizers: it is on its own stack now.
define internal void @cb.go.land() {
entry:
$land  ret void
}

; What a thread does last on the stack of its home where it ends, for the address sanitizer: it goes
; back to the stack that the system gave it.
define internal void @cb.go.lift() {
entry:
$lift  ret void
}

; What is done for a sanitizer once a goroutine that has ended has left its stack, given its record.
define internal void @cb.go.over(ptr %record) {
entry:
$over  ret void
}

; Starts a thread, given the addresses of two records: that of the stack where it looks for work,
; and that of the stack on which a fault is reported. It returns 0, or what is wrong. Nobody waits
; for the end of the thread.
define internal i32 @cb.go.thread(ptr %places) {
entry:
  %thread = alloca ptr
  %failed = call i32 @pthread_create(ptr %thread, ptr null, ptr @cb.stack.thread, ptr %places)
  ret i32 %failed
}

; What a thread runs. It leaves the stack that the system gave it, and comes back where it ends with a
; goroutine that was pinned to it. From its last word on another thread may have both stacks.
define internal ptr @cb.stack.thread(ptr %places) {
entry:
  %home = load ptr, ptr %places
$aside  %status = call i32 @cb.stack.enter(ptr %home, ptr @cb.go.enter)
$inside  %self = call $handle @pthread_self()
  %refused = call i32 @pthread_detach($handle %self)
  %away = getelementptr inbounds i8, ptr %places, i64 $away
  store atomic i32 $gone, ptr %away seq_cst, align 4
  ret ptr null
}

define internal void @cb.go.change(ptr %save, ptr %sp) naked noinline optnone uwtable {
entry:
  call void asm sideeffect "$change", "~{memory}"()
  unreachable
}

; The first function on the stack of a goroutine. The unwinder finds the end of the stack at it.
define internal void @cb.go.begin() naked noinline optnone uwtable {
entry:
  call void asm sideeffect "$begin", "~{memory}"()
  unreachable
}
`
