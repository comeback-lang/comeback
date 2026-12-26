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
const ScheduleStorage = 256

// routineGroup has what every program asks of its goroutines, also one that has only the first.
func routineGroup(on target.Target) Group {
	g := Group{
		Name:     "routine",
		Routines: []string{"cb.go.self", "cb.go.state", "cb.go.size", "cb.go.least", "cb.go.guard", "cb.go.root", "cb.go.leaks"},
		Declares: []string{"ptr @llvm.frameaddress.p0(i32)"},
	}
	root, leaks := "", ""
	if on.Watched {
		g.Declares = append(g.Declares, "void @__lsan_register_root_region(ptr, i64)", "void @__lsan_do_leak_check()")
		g.Declares = append(g.Declares, "ptr @__asan_addr_is_in_fake_stack(ptr, ptr, ptr, ptr)")
		root, leaks = rootText, "  call void @__lsan_do_leak_check()\n"
	}
	number := func(n int64) string { return strconv.FormatInt(n, 10) }
	g.Text = `@cb.go.storage = internal global [` + strconv.Itoa(ScheduleStorage) + ` x i8] zeroinitializer, align 16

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
`
	return g
}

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

// goGroup starts goroutines and switches between them.
func goGroup(on target.Target) Group {
	g := Group{
		Name:     "go",
		Routines: []string{"cb.go.first", "cb.go.switch", "cb.go.land"},
		Needs:    []string{"routine"},
		Declares: []string{},
	}
	before, after, clean, land := "", "", "", ""
	if on.Watched {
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
		land = "  call void @__sanitizer_finish_switch_fiber(ptr null, ptr null, ptr null)\n"
		// The last frames of the goroutine that had the stack before were never left.
		clean = `  %used = getelementptr inbounds i8, ptr %record, i64 -65536
  call void @__asan_unpoison_memory_region(ptr %used, i64 65536)
`
	}
	p := onX86
	if on.Processor == "arm64" {
		p = onArm64
	}
	text := strings.NewReplacer("$before", before, "$after", after, "$clean", clean, "$land", land).Replace(goText)
	text = strings.NewReplacer("$size", strconv.FormatInt(on.Stack, 10), "$frame", strconv.Itoa(p.frame), "$back", strconv.Itoa(p.back), "$call", strconv.Itoa(p.call),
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
	frame: 72, back: 48, call: 32,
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
	frame: 160, back: 88, call: 0,
}

// goText is what is alike on every system.
const goText = `; Gives a new goroutine its first frame, given its record, and returns its stack pointer: a
; switch to it comes to the function that begins it. Every other register it finds is 0.
define internal ptr @cb.go.first(ptr %record) {
entry:
$clean  %sp = getelementptr inbounds i8, ptr %record, i64 -$frame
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

; What a new goroutine does first, for the address sanitizer: it is on its own stack now.
define internal void @cb.go.land() {
entry:
$land  ret void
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
