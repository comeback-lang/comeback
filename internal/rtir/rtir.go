// Package rtir holds the support routines a compiled program needs at run time:
// printing, panics, strings, slices and maps.
//
// They are written by hand in LLVM IR and call only the C library. They are emitted
// into the module of the program in groups, and only the groups the program uses.
// From milestone 6 on they are replaced, one by one, by comeback code.
package rtir

import (
	"sort"
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/target"
)

// Group is a set of routines that are emitted together.
type Group struct {
	Name     string
	Routines []string // the functions other code may call, by their IR names
	Needs    []string // the groups its routines call
	Calls    []string // the functions of the package `runtime` it calls, by their names there
	Declares []string // the functions of the C library and of LLVM it calls
	Text     string   // the definitions, in LLVM IR
	// Unwatched is set where the thread sanitizer is to see nothing of what the routines do, unless
	// it watches everything: see target.Races.
	Unwatched bool
}

// Groups returns every group for a target, in the order they are emitted. Some differ
// between targets: the calls of the C library (cGroups), the start of the stack
// (stackGroup), and what goroutines need (routineGroup and goGroup, or aloneGroup where there
// is one alone). Some differ where the program runs on several threads: the output, and where a
// request for memory is noted.
func Groups(on target.Target) []Group {
	groups := cGroups(on)
	groups = append(groups, errnoGroup(on), outGroup(on), printGroup(), floatGroup(), mistakeGroup(on), whereGroup(), allocGroup(on), fatalGroup(), stringGroup(), sharedGroup(), sliceGroup(), utf8Group(), hashGroup(), mapGroup(), ifaceGroup(), compareGroup(), exitGroup(), stackGroup(on), injectGroup())
	if on.WASI {
		groups = append(groups, aloneGroup())
	} else {
		groups = append(groups, routineGroup(on), goGroup(on), calledGroup(on), guardGroup(on))
	}
	return groups
}

// Select returns the groups a program built for a target needs, given the routines it
// calls, with the groups those depend on.
func Select(used map[string]bool, on target.Target) []Group {
	all := Groups(target.Or(on))
	wanted := map[string]bool{}
	for _, g := range all {
		for _, r := range g.Routines {
			if used[r] {
				wanted[g.Name] = true
			}
		}
	}
	// A group may need a group that comes before or after it, so the needs are
	// followed until nothing changes.
	for changed := true; changed; {
		changed = false
		for _, g := range all {
			if !wanted[g.Name] {
				continue
			}
			for _, need := range g.Needs {
				if !wanted[need] {
					wanted[need] = true
					changed = true
				}
			}
		}
	}
	result := []Group{}
	for _, g := range all {
		if wanted[g.Name] {
			result = append(result, g)
		}
	}
	return result
}

// Allocating returns the routines that may ask for memory, themselves or through a
// routine they call. The emitter tells them, before each call, where in the program
// the call is, for the message when no memory is left.
func Allocating() map[string]bool {
	// What each function calls, read from the text of the groups.
	calls := map[string][]string{}
	for _, g := range Groups(target.Native) {
		current := ""
		for _, line := range strings.Split(g.Text, "\n") {
			if strings.HasPrefix(line, "define ") {
				at := strings.Index(line, "@")
				current = line[at+1 : at+strings.Index(line[at:], "(")]
				calls[current] = []string{}
				continue
			}
			rest := line
			for current != "" {
				at := strings.Index(rest, "@cb.")
				if at < 0 {
					break
				}
				end := at + 1
				for end < len(rest) && (rest[end] == '.' || rest[end] >= 'a' && rest[end] <= 'z' || rest[end] >= '0' && rest[end] <= '9') {
					end++
				}
				calls[current] = append(calls[current], rest[at+1:end])
				rest = rest[end:]
			}
		}
	}
	names := []string{}
	for name := range calls {
		names = append(names, name)
	}
	sort.Strings(names)
	result := map[string]bool{"cb.alloc": true}
	for changed := true; changed; {
		changed = false
		for _, name := range names {
			if result[name] {
				continue
			}
			for _, callee := range calls[name] {
				if result[callee] {
					result[name] = true
					changed = true
					break
				}
			}
		}
	}
	return result
}

const (
	declWrite  = "i64 @write(i32, ptr, i64)"
	declExit   = "void @_exit(i32) noreturn"
	declCalloc = "ptr @calloc(i64, i64)"
	declFree   = "void @free(ptr)"
	declMemcmp = "i32 @memcmp(ptr, ptr, i64)"
	declMemcpy = "void @llvm.memcpy.p0.p0.i64(ptr, ptr, i64, i1)"
	declUmin   = "i64 @llvm.umin.i64(i64, i64)"
)

// outGroup writes to standard output. What a statement prints is gathered and written
// when the statement is done, so that one `println` is one write.
func outGroup(on target.Target) Group {
	if on.Threads {
		return sharedOutGroup(on)
	}
	return Group{
		Name:     "out",
		Routines: []string{"cb.out.flush", "cb.out.bytes", "cb.out.byte", "cb.out.error", "cb.out.normal"},
		Needs:    []string{"c.write"},
		Declares: []string{declMemcpy},
		Text: `@cb.out.buf = internal global [4096 x i8] zeroinitializer
@cb.out.len = internal global i64 0
@cb.out.fd = internal global i32 1

; Writes n bytes to the current output, however many calls of write that takes. An
; error ends it: there is nowhere to report it.
define internal void @cb.out.write(ptr %p, i64 %n) {
entry:
  %fd = load i32, ptr @cb.out.fd
  br label %loop
loop:
  %done = phi i64 [ 0, %entry ], [ %next, %sent ]
  %more = icmp slt i64 %done, %n
  br i1 %more, label %send, label %out
send:
  %at = getelementptr inbounds i8, ptr %p, i64 %done
  %left = sub i64 %n, %done
  %w = call i64 @cb.c.write(i32 %fd, ptr %at, i64 %left)
  %ok = icmp sgt i64 %w, 0
  br i1 %ok, label %sent, label %out
sent:
  %next = add i64 %done, %w
  br label %loop
out:
  ret void
}

; Writes what has been gathered.
define internal void @cb.out.flush() {
entry:
  %n = load i64, ptr @cb.out.len
  call void @cb.out.write(ptr @cb.out.buf, i64 %n)
  store i64 0, ptr @cb.out.len
  ret void
}

; Adds n bytes to what has been gathered.
define internal void @cb.out.bytes(ptr %p, i64 %n) {
entry:
  %len = load i64, ptr @cb.out.len
  %end = add i64 %len, %n
  %fits = icmp ule i64 %end, 4096
  br i1 %fits, label %copy, label %spill
copy:
  %at = getelementptr inbounds i8, ptr @cb.out.buf, i64 %len
  call void @llvm.memcpy.p0.p0.i64(ptr %at, ptr %p, i64 %n, i1 false)
  store i64 %end, ptr @cb.out.len
  ret void
spill:
  call void @cb.out.flush()
  %small = icmp ule i64 %n, 4096
  br i1 %small, label %again, label %direct
again:
  call void @llvm.memcpy.p0.p0.i64(ptr @cb.out.buf, ptr %p, i64 %n, i1 false)
  store i64 %n, ptr @cb.out.len
  ret void
direct:
  call void @cb.out.write(ptr %p, i64 %n)
  ret void
}

; Writes what has been gathered, and turns to standard error.
define internal void @cb.out.error() {
entry:
  call void @cb.out.flush()
  store i32 2, ptr @cb.out.fd
  ret void
}

; Writes what has been gathered, and turns back to standard output.
define internal void @cb.out.normal() {
entry:
  call void @cb.out.flush()
  store i32 1, ptr @cb.out.fd
  ret void
}

; Adds one byte to what has been gathered.
define internal void @cb.out.byte(i8 %c) {
entry:
  %slot = alloca i8
  store i8 %c, ptr %slot
  call void @cb.out.bytes(ptr %slot, i64 1)
  ret void
}
`,
	}
}

// lockSize is the room in bytes for a lock of the C library. The largest one is that of macOS,
// with 64.
const lockSize = 64

// sharedOutGroup is outGroup for a program that runs on several threads. A statement that prints
// takes the lock before its first value and gives it back when all is written, so no line is mixed
// with another one. The goroutine that ends the program with a report gathers that apart: the
// others go on while it is written, since the report may call a method that waits for one of them.
func sharedOutGroup(on target.Target) Group {
	lock := "[" + strconv.Itoa(lockSize) + " x i8] zeroinitializer"
	if on.System == "darwin" {
		lock = "{ i64, [" + strconv.Itoa(lockSize-8) + " x i8] } { i64 " + strconv.Itoa(0x32aaaba7) + ", [" + strconv.Itoa(lockSize-8) + " x i8] zeroinitializer }"
	}
	return Group{
		Name:     "out",
		Routines: []string{"cb.out.flush", "cb.out.bytes", "cb.out.byte", "cb.out.error", "cb.out.normal", "cb.out.take", "cb.out.give"},
		Needs:    []string{"c.write", "routine"},
		Declares: []string{declMemcpy, "i32 @pthread_mutex_lock(ptr)", "i32 @pthread_mutex_unlock(ptr)"},
		Text:     strings.ReplaceAll(sharedOut, "$lock", lock),

		Unwatched: true,
	}
}

const sharedOut = `@cb.out.buf = internal global [4096 x i8] zeroinitializer
@cb.out.len = internal global i64 0
@cb.out.lock = internal global $lock, align 16
@cb.out.report.buf = internal global [4096 x i8] zeroinitializer
@cb.out.report.len = internal global i64 0
@cb.out.reporter = internal global ptr null

; Whether the goroutine that runs is the one that writes a report now.
define internal i1 @cb.out.reports() {
entry:
  %self = call ptr @cb.go.self()
  %who = load atomic ptr, ptr @cb.out.reporter acquire, align 8
  %same = icmp eq ptr %self, %who
  ret i1 %same
}

; Has the others that print wait until this statement is done.
define internal void @cb.out.take() {
entry:
  %mine = call i1 @cb.out.reports()
  br i1 %mine, label %out, label %lock
lock:
  call void @cb.go.hush(i8 1)
  %taken = call i32 @pthread_mutex_lock(ptr @cb.out.lock)
  br label %out
out:
  ret void
}

; Writes what the statement has gathered, and lets the others print.
define internal void @cb.out.give() {
entry:
  call void @cb.out.flush()
  %mine = call i1 @cb.out.reports()
  br i1 %mine, label %out, label %unlock
unlock:
  %given = call i32 @pthread_mutex_unlock(ptr @cb.out.lock)
  call void @cb.go.hush(i8 0)
  br label %out
out:
  ret void
}

; Writes n bytes to an output, however many calls of write that takes. An error ends it: there is
; nowhere to report it.
define internal void @cb.out.write(i32 %fd, ptr %p, i64 %n) {
entry:
  br label %loop
loop:
  %done = phi i64 [ 0, %entry ], [ %next, %sent ]
  %more = icmp slt i64 %done, %n
  br i1 %more, label %send, label %out
send:
  %at = getelementptr inbounds i8, ptr %p, i64 %done
  %left = sub i64 %n, %done
  %w = call i64 @cb.c.write(i32 %fd, ptr %at, i64 %left)
  %ok = icmp sgt i64 %w, 0
  br i1 %ok, label %sent, label %out
sent:
  %next = add i64 %done, %w
  br label %loop
out:
  ret void
}

; Writes what has been gathered.
define internal void @cb.out.flush() {
entry:
  %mine = call i1 @cb.out.reports()
  %buf = select i1 %mine, ptr @cb.out.report.buf, ptr @cb.out.buf
  %count = select i1 %mine, ptr @cb.out.report.len, ptr @cb.out.len
  %fd = select i1 %mine, i32 2, i32 1
  %n = load i64, ptr %count
  call void @cb.out.write(i32 %fd, ptr %buf, i64 %n)
  store i64 0, ptr %count
  ret void
}

; Adds n bytes to what has been gathered.
define internal void @cb.out.bytes(ptr %p, i64 %n) {
entry:
  %mine = call i1 @cb.out.reports()
  %buf = select i1 %mine, ptr @cb.out.report.buf, ptr @cb.out.buf
  %count = select i1 %mine, ptr @cb.out.report.len, ptr @cb.out.len
  %fd = select i1 %mine, i32 2, i32 1
  %len = load i64, ptr %count
  %end = add i64 %len, %n
  %fits = icmp ule i64 %end, 4096
  br i1 %fits, label %copy, label %spill
copy:
  %at = getelementptr inbounds i8, ptr %buf, i64 %len
  call void @llvm.memcpy.p0.p0.i64(ptr %at, ptr %p, i64 %n, i1 false)
  store i64 %end, ptr %count
  ret void
spill:
  call void @cb.out.write(i32 %fd, ptr %buf, i64 %len)
  store i64 0, ptr %count
  %small = icmp ule i64 %n, 4096
  br i1 %small, label %again, label %direct
again:
  call void @llvm.memcpy.p0.p0.i64(ptr %buf, ptr %p, i64 %n, i1 false)
  store i64 %n, ptr %count
  ret void
direct:
  call void @cb.out.write(i32 %fd, ptr %p, i64 %n)
  ret void
}

; Has what this goroutine writes from here on go to standard error, as a part of its report.
define internal void @cb.out.error() {
entry:
  %self = call ptr @cb.go.self()
  store atomic ptr %self, ptr @cb.out.reporter release, align 8
  call void @cb.out.flush()
  ret void
}

; Writes what the report has gathered, and has what follows go to standard output again.
define internal void @cb.out.normal() {
entry:
  %mine = call i1 @cb.out.reports()
  br i1 %mine, label %back, label %out
back:
  call void @cb.out.flush()
  store atomic ptr null, ptr @cb.out.reporter release, align 8
  br label %out
out:
  ret void
}

; Adds one byte to what has been gathered.
define internal void @cb.out.byte(i8 %c) {
entry:
  %slot = alloca i8
  store i8 %c, ptr %slot
  call void @cb.out.bytes(ptr %slot, i64 1)
  ret void
}
`

// printGroup formats the values `print` and `println` take, except floats.
func printGroup() Group {
	return Group{
		Name:     "print",
		Routines: []string{"cb.print.string", "cb.print.bool", "cb.print.int", "cb.print.uint", "cb.print.space", "cb.print.line"},
		Needs:    []string{"out"},
		Text: `@cb.text.true = private unnamed_addr constant [4 x i8] c"true"
@cb.text.false = private unnamed_addr constant [5 x i8] c"false"

define internal void @cb.print.string(ptr %p, i64 %n) {
entry:
  call void @cb.out.bytes(ptr %p, i64 %n)
  ret void
}

define internal void @cb.print.bool(i8 %b) {
entry:
  %set = icmp ne i8 %b, 0
  br i1 %set, label %yes, label %no
yes:
  call void @cb.out.bytes(ptr @cb.text.true, i64 4)
  ret void
no:
  call void @cb.out.bytes(ptr @cb.text.false, i64 5)
  ret void
}

; Writes an unsigned number in decimal: the digits are produced from the last one
; back into the end of a buffer that holds the 20 digits of the largest value.
define internal void @cb.print.uint(i64 %v) {
entry:
  %buf = alloca [20 x i8]
  br label %loop
loop:
  %x = phi i64 [ %v, %entry ], [ %q, %loop ]
  %i = phi i64 [ 20, %entry ], [ %j, %loop ]
  %q = udiv i64 %x, 10
  %r = urem i64 %x, 10
  %c = trunc i64 %r to i8
  %ch = add i8 %c, 48
  %j = sub i64 %i, 1
  %at = getelementptr inbounds [20 x i8], ptr %buf, i64 0, i64 %j
  store i8 %ch, ptr %at
  %more = icmp ne i64 %q, 0
  br i1 %more, label %loop, label %done
done:
  %n = sub i64 20, %j
  call void @cb.out.bytes(ptr %at, i64 %n)
  ret void
}

; Writes a signed number in decimal. Negating the smallest value wraps to itself, and
; its bits read as unsigned are its magnitude, so it needs no case of its own.
define internal void @cb.print.int(i64 %v) {
entry:
  %neg = icmp slt i64 %v, 0
  br i1 %neg, label %minus, label %plain
minus:
  call void @cb.out.byte(i8 45)
  %m = sub i64 0, %v
  call void @cb.print.uint(i64 %m)
  ret void
plain:
  call void @cb.print.uint(i64 %v)
  ret void
}

define internal void @cb.print.space() {
entry:
  call void @cb.out.byte(i8 32)
  ret void
}

define internal void @cb.print.line() {
entry:
  call void @cb.out.byte(i8 10)
  ret void
}
`,
	}
}

// mistakeGroup ends the program with a message on standard error and the exit status 2: a
// check that only a mistake of the compiler can fail has failed. Nothing is unwound.
//
// Where the program has several threads, it is ended by one goroutine: any other that would do so
// too stands still.
func mistakeGroup(on target.Target) Group {
	calls, alone := []string{}, ""
	if on.Threads {
		calls, alone = []string{"alone"}, "  call void @runtime.alone()\n"
	}
	return Group{
		Name:     "mistake",
		Routines: []string{"cb.mistake"},
		Needs:    []string{"out"},
		Calls:    calls,
		Declares: []string{declExit},
		Text: `@cb.text.fatal = private unnamed_addr constant [13 x i8] c"fatal error: "

define internal void @cb.mistake(ptr %msg, i64 %n) noreturn {
entry:
` + alone + `  call void @cb.out.error()
  call void @cb.out.bytes(ptr @cb.text.fatal, i64 13)
  call void @cb.out.bytes(ptr %msg, i64 %n)
  call void @cb.out.byte(i8 10)
  call void @cb.out.flush()
  call void @_exit(i32 2)
  unreachable
}
`,
	}
}

// whereGroup keeps where in the program the statement is that may panic now: the text of
// its position, which a program sets before it raises a panic on a target where a panic
// has no trace to say it.
func whereGroup() Group {
	return Group{
		Name:     "where",
		Routines: []string{"cb.panic.where", "cb.panic.begin", "cb.panic.place", "cb.panic.asks", "cb.panic.method"},
		Needs:    []string{"out"},
		Text: `@cb.panic.at = internal global ptr null
@cb.panic.at.n = internal global i64 0
@cb.panic.begun = internal global i32 0
@cb.panic.kept = internal global [3 x { ptr, i64 }] zeroinitializer
@cb.panic.asked = internal global ptr null
@cb.panic.asked.n = internal global i64 0

define internal void @cb.panic.where(ptr %pos, i64 %n) {
entry:
  store ptr %pos, ptr @cb.panic.at
  store i64 %n, ptr @cb.panic.at.n
  ret void
}

; Begins a report: it keeps the text, which a method that the report calls can
; replace, and returns the number of the report, 0 for the first one. A panic in such a
; method begins another, and there are never more than three.
define internal i32 @cb.panic.begin() {
entry:
  %begun = load i32, ptr @cb.panic.begun
  %after = add i32 %begun, 1
  store i32 %after, ptr @cb.panic.begun
  %slot = getelementptr inbounds [3 x { ptr, i64 }], ptr @cb.panic.kept, i32 0, i32 %begun
  %slotn = getelementptr inbounds { ptr, i64 }, ptr %slot, i32 0, i32 1
  %pos = load ptr, ptr @cb.panic.at
  %posn = load i64, ptr @cb.panic.at.n
  store ptr %pos, ptr %slot
  store i64 %posn, ptr %slotn
  ret i32 %begun
}

; Writes the text that a report kept.
define internal void @cb.panic.place(i32 %report) {
entry:
  %slot = getelementptr inbounds [3 x { ptr, i64 }], ptr @cb.panic.kept, i32 0, i32 %report
  %slotn = getelementptr inbounds { ptr, i64 }, ptr %slot, i32 0, i32 1
  %pos = load ptr, ptr %slot
  %posn = load i64, ptr %slotn
  call void @cb.out.bytes(ptr %pos, i64 %posn)
  ret void
}

; Notes the name of the method that a report calls now.
define internal void @cb.panic.asks(ptr %name, i64 %n) {
entry:
  store ptr %name, ptr @cb.panic.asked
  store i64 %n, ptr @cb.panic.asked.n
  ret void
}

; Writes that name.
define internal void @cb.panic.method() {
entry:
  %name = load ptr, ptr @cb.panic.asked
  %n = load i64, ptr @cb.panic.asked.n
  call void @cb.out.bytes(ptr %name, i64 %n)
  ret void
}
`,
	}
}

// fatalGroup has what the report of a fatal error needs of the machine: storage that is
// there when no memory is left, and the table of the functions that a trace can show.
func fatalGroup() Group {
	return Group{
		Name:     "fatal",
		Routines: []string{"cb.fatal.spare", "cb.code.functions"},
		Text: `@cb.fatal.storage = internal global [` + strconv.Itoa(SpareStorage) + ` x i8] zeroinitializer, align 16

define internal ptr @cb.fatal.spare() {
entry:
  ret ptr @cb.fatal.storage
}

; The table of the records that say which function a frame is of. The module has it.
define internal ptr @cb.code.functions() {
entry:
  ret ptr @cb.functions
}
`,
	}
}

// SpareStorage is the size in bytes of the storage for the report of a fatal error. What
// is kept in it is the struct `panicking` of the package `runtime`, and a test holds the
// two to each other.
const SpareStorage = 2048

// injectGroup counts the checks of a program built for tests, and says which of them
// fails: the one whose number the environment gives as CB_PANIC_AT, counted from 1 as the
// program meets them. Without that number none does.
func injectGroup() Group {
	return Group{
		Name:     "inject",
		Routines: []string{"cb.inject.turn"},
		Declares: []string{"ptr @getenv(ptr)"},
		Text: `@cb.inject.left = internal global i64 -1
@cb.inject.name = private unnamed_addr constant [12 x i8] c"CB_PANIC_AT\00"

define internal i1 @cb.inject.turn() {
entry:
  br label %look
look:
  %left = load atomic i64, ptr @cb.inject.left monotonic, align 8
  %new = icmp eq i64 %left, -1
  br i1 %new, label %ask, label %count
ask:
  %text = call ptr @getenv(ptr @cb.inject.name)
  %none = icmp eq ptr %text, null
  br i1 %none, label %never, label %given
given:
  %i = phi i64 [ 0, %ask ], [ %i1, %digit ]
  %n = phi i64 [ 0, %ask ], [ %n1, %digit ]
  %at = getelementptr inbounds i8, ptr %text, i64 %i
  %c = load i8, ptr %at
  %end = icmp eq i8 %c, 0
  br i1 %end, label %count, label %digit
digit:
  %d = sub i8 %c, 48
  %d64 = zext i8 %d to i64
  %tens = mul i64 %n, 10
  %n1 = add i64 %tens, %d64
  %i1 = add i64 %i, 1
  br label %given
never:
  store atomic i64 0, ptr @cb.inject.left monotonic, align 8
  ret i1 false
count:
  %now = phi i64 [ %left, %look ], [ %n, %given ]
  %over = icmp eq i64 %now, 0
  br i1 %over, label %done, label %step
step:
  %rest = sub i64 %now, 1
  %pair = cmpxchg ptr @cb.inject.left, i64 %left, i64 %rest monotonic monotonic
  %taken = extractvalue { i64, i1 } %pair, 1
  br i1 %taken, label %mine, label %look
mine:
  %turn = icmp eq i64 %rest, 0
  ret i1 %turn
done:
  ret i1 false
}
`,
	}
}

// allocGroup gets memory. What is freed goes straight back to the C library.
//
// Where in the program the statement is that asks for memory now is noted before a call of a
// routine that may ask, for the message when there is none: the text of its position. A program
// that runs on several threads notes it in the record of the goroutine.
func allocGroup(on target.Target) Group {
	needs, place := []string{"out", "c.calloc"}, `@cb.alloc.at = internal global ptr null
@cb.alloc.at.n = internal global i64 0

; Writes where the statement is that asked for memory last.
define internal void @cb.alloc.place() {
entry:
  %pos = load ptr, ptr @cb.alloc.at
  %posn = load i64, ptr @cb.alloc.at.n
`
	if on.Threads {
		needs = append(needs, "routine")
		place = `; Writes where the statement is that asked for memory last.
define internal void @cb.alloc.place() {
entry:
  %self = call ptr @cb.go.self()
  %at = getelementptr inbounds i8, ptr %self, i64 ` + strconv.Itoa(StackAsks) + `
  %pos = load ptr, ptr %at
  %atn = getelementptr inbounds i8, ptr %self, i64 ` + strconv.Itoa(StackAsks+8) + `
  %posn = load i64, ptr %atn
`
	}
	return Group{
		Name:     "alloc",
		Routines: []string{"cb.alloc", "cb.alloc.place"},
		Needs:    needs,
		Calls:    []string{"exhausted"},
		Declares: []string{},
		Text: place + `  call void @cb.out.bytes(ptr %pos, i64 %posn)
  ret void
}

; Returns n bytes, all zero. Nothing is a null pointer; no one reads through it.
; An optimizer knows what calloc does and may drop a request whose memory the
; program never uses, together with the test for its failure: a program can then
; run optimized where it would stop for lack of memory otherwise.
define internal ptr @cb.alloc(i64 %n) {
entry:
  %none = icmp eq i64 %n, 0
  br i1 %none, label %empty, label %get
empty:
  ret ptr null
get:
  %p = call ptr @cb.c.calloc(i64 %n)
  %failed = icmp eq ptr %p, null
  br i1 %failed, label %oom, label %ok
oom:
  ; The package runtime ends the program.
  call void @runtime.exhausted()
  unreachable
ok:
  ret ptr %p
}
`,
	}
}

// StringType is the LLVM type of a string: the address of its bytes, their count, and
// the address of what the bytes are kept in, which starts with the count of the strings
// that share them. A string whose bytes are part of the program, or that has none,
// shares nothing: its third word is null.
const StringType = "{ ptr, i64, ptr }"

// sharedGroup counts the owners of shared values.
func sharedGroup() Group {
	return Group{
		Name:     "shared",
		Routines: []string{"cb.shared.keep", "cb.shared.drop"},
		Text: `; One more owner of the shared value at p: the number of the owners lies in the eight bytes
; before it. The number changes in one step, so owners may be made on several threads.
define internal void @cb.shared.keep(ptr %p) {
entry:
  %none = icmp eq ptr %p, null
  br i1 %none, label %done, label %count
count:
  %c = getelementptr inbounds i8, ptr %p, i64 -8
  %old = atomicrmw add ptr %c, i64 1 monotonic
  br label %done
done:
  ret void
}

; One owner less of the shared value at p, and whether it was the last: what every owner did
; to the value is then done, and the caller frees it. The null pointer has no owner. Where
; there is one owner, nobody else can change the number: it is only read then, which takes
; far less time than to change it in one step.
define internal i1 @cb.shared.drop(ptr %p) {
entry:
  %none = icmp eq ptr %p, null
  br i1 %none, label %done, label %look
look:
  %c = getelementptr inbounds i8, ptr %p, i64 -8
  %n = load atomic i64, ptr %c acquire, align 8
  %only = icmp eq i64 %n, 1
  br i1 %only, label %free, label %count
count:
  %old = atomicrmw sub ptr %c, i64 1 acq_rel
  %last = icmp eq i64 %old, 1
  ret i1 %last
free:
  ret i1 true
done:
  ret i1 false
}
`,
	}
}

// stringGroup makes, shares, joins and compares strings.
func stringGroup() Group {
	return Group{
		Name:     "string",
		Routines: []string{"cb.string.new", "cb.string.keep", "cb.string.drop", "cb.string.concat", "cb.string.equal", "cb.string.compare"},
		Needs:    []string{"alloc", "c.memcmp"},
		Declares: []string{declMemcpy, declUmin, declFree},
		Text: `; Room for the n bytes of a new string, which one string has so far: the address of
; the count. The bytes follow it.
define internal ptr @cb.string.new(i64 %n) {
entry:
  %room = add i64 %n, 8
  %o = call ptr @cb.alloc(i64 %room)
  store i64 1, ptr %o
  ret ptr %o
}

; One more string shares the bytes. The count changes in one step, so that strings can
; be copied from several threads at once.
define internal void @cb.string.keep(ptr %o) {
entry:
  %none = icmp eq ptr %o, null
  br i1 %none, label %done, label %count
count:
  %old = atomicrmw add ptr %o, i64 1 monotonic
  br label %done
done:
  ret void
}

; One string less shares the bytes: the last one gives them back. Where there is one, the
; count is only read, since nobody else can change it, and that takes far less time.
define internal void @cb.string.drop(ptr %o) {
entry:
  %none = icmp eq ptr %o, null
  br i1 %none, label %done, label %look
look:
  %n = load atomic i64, ptr %o acquire, align 8
  %only = icmp eq i64 %n, 1
  br i1 %only, label %free, label %count
count:
  %old = atomicrmw sub ptr %o, i64 1 acq_rel
  %last = icmp eq i64 %old, 1
  br i1 %last, label %free, label %done
free:
  call void @free(ptr %o)
  br label %done
done:
  ret void
}

; a + b. A string is never changed, so when one side is empty the other is the result,
; and shares its bytes.
define internal { ptr, i64, ptr } @cb.string.concat(ptr %a, i64 %an, ptr %ao, ptr %b, i64 %bn, ptr %bo) {
entry:
  %noa = icmp eq i64 %an, 0
  br i1 %noa, label %onlyb, label %hasa
onlyb:
  call void @cb.string.keep(ptr %bo)
  %b0 = insertvalue { ptr, i64, ptr } poison, ptr %b, 0
  %b1 = insertvalue { ptr, i64, ptr } %b0, i64 %bn, 1
  %b2 = insertvalue { ptr, i64, ptr } %b1, ptr %bo, 2
  ret { ptr, i64, ptr } %b2
hasa:
  %nob = icmp eq i64 %bn, 0
  br i1 %nob, label %onlya, label %both
onlya:
  call void @cb.string.keep(ptr %ao)
  %a0 = insertvalue { ptr, i64, ptr } poison, ptr %a, 0
  %a1 = insertvalue { ptr, i64, ptr } %a0, i64 %an, 1
  %a2 = insertvalue { ptr, i64, ptr } %a1, ptr %ao, 2
  ret { ptr, i64, ptr } %a2
both:
  %n = add i64 %an, %bn
  %o = call ptr @cb.string.new(i64 %n)
  %p = getelementptr inbounds i8, ptr %o, i64 8
  call void @llvm.memcpy.p0.p0.i64(ptr %p, ptr %a, i64 %an, i1 false)
  %q = getelementptr inbounds i8, ptr %p, i64 %an
  call void @llvm.memcpy.p0.p0.i64(ptr %q, ptr %b, i64 %bn, i1 false)
  %s0 = insertvalue { ptr, i64, ptr } poison, ptr %p, 0
  %s1 = insertvalue { ptr, i64, ptr } %s0, i64 %n, 1
  %s2 = insertvalue { ptr, i64, ptr } %s1, ptr %o, 2
  ret { ptr, i64, ptr } %s2
}

; a == b
define internal i1 @cb.string.equal(ptr %a, i64 %an, ptr %b, i64 %bn) {
entry:
  %same = icmp eq i64 %an, %bn
  %some = icmp ne i64 %an, 0
  %look = and i1 %same, %some
  br i1 %look, label %bytes, label %done
bytes:
  %c = call i32 @cb.c.memcmp(ptr %a, ptr %b, i64 %an)
  %eq = icmp eq i32 %c, 0
  ret i1 %eq
done:
  ret i1 %same
}

; Negative when a sorts before b, zero when they are equal, positive when a sorts
; after b: by bytes, and when one is the start of the other, the shorter first.
define internal i32 @cb.string.compare(ptr %a, i64 %an, ptr %b, i64 %bn) {
entry:
  %n = call i64 @llvm.umin.i64(i64 %an, i64 %bn)
  %some = icmp ne i64 %n, 0
  br i1 %some, label %bytes, label %lengths
bytes:
  %c = call i32 @cb.c.memcmp(ptr %a, ptr %b, i64 %n)
  %differ = icmp ne i32 %c, 0
  br i1 %differ, label %decided, label %lengths
decided:
  ret i32 %c
lengths:
  %lt = icmp ult i64 %an, %bn
  %gt = icmp ugt i64 %an, %bn
  %up = zext i1 %gt to i32
  %r = select i1 %lt, i32 -1, i32 %up
  ret i32 %r
}
`,
	}
}
