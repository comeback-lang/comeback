// Package rtir holds the support routines a compiled program needs at run time:
// printing, panics, strings, slices and maps.
//
// They are written by hand in LLVM IR and call only the C library. They are emitted
// into the module of the program in groups, and only the groups the program uses.
// From milestone 6 on they are replaced, one by one, by comeback code.
package rtir

import (
	"sort"
	"strings"

	"github.com/comeback-lang/comeback/internal/target"
)

// Group is a set of routines that are emitted together.
type Group struct {
	Name     string
	Routines []string // the functions other code may call, by their IR names
	Needs    []string // the groups its routines call
	Declares []string // the functions of the C library and of LLVM it calls
	Text     string   // the definitions, in LLVM IR
}

// Groups returns every group for a target, in the order they are emitted. Some differ
// between targets: the calls of the C library (cGroups) and the start of the stack
// (stackGroup).
func Groups(on target.Target) []Group {
	groups := cGroups(on)
	groups = append(groups, outGroup(), printGroup(), floatGroup(), panicGroup(), allocGroup(), stringGroup(), sliceGroup(), utf8Group(), hashGroup(), mapGroup(), ifaceGroup(), exitGroup(), stackGroup(on))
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
func outGroup() Group {
	return Group{
		Name:     "out",
		Routines: []string{"cb.out.flush", "cb.out.bytes", "cb.out.byte"},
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

// panicGroup ends the program with a message on standard error and the exit status 2.
func panicGroup() Group {
	return Group{
		Name:     "panic",
		Routines: []string{"cb.panic.message", "cb.panic.check", "cb.trap.member"},
		Needs:    []string{"out", "print"},
		Declares: []string{declExit},
		Text: `@cb.text.panic = private unnamed_addr constant [7 x i8] c"panic: "
@cb.text.index = private unnamed_addr constant [20 x i8] c"index out of range ["
@cb.text.length = private unnamed_addr constant [14 x i8] c"] with length "
@cb.text.bounds = private unnamed_addr constant [27 x i8] c"slice bounds out of range ["
@cb.text.divide = private unnamed_addr constant [22 x i8] c"integer divide by zero"
@cb.text.shift = private unnamed_addr constant [21 x i8] c"negative shift amount"
@cb.text.makelen = private unnamed_addr constant [13 x i8] c"make: length "
@cb.text.range = private unnamed_addr constant [13 x i8] c" out of range"
@cb.text.makecap = private unnamed_addr constant [15 x i8] c"make: capacity "
@cb.text.less = private unnamed_addr constant [25 x i8] c" is less than the length "

; Writes what standard output still holds, then turns to standard error.
define internal void @cb.panic.begin() {
entry:
  call void @cb.out.flush()
  store i32 2, ptr @cb.out.fd
  call void @cb.out.bytes(ptr @cb.text.panic, i64 7)
  ret void
}

; Ends the message with the place in the source, and the program with status 2.
define internal void @cb.panic.end(ptr %pos, i64 %posn) noreturn {
entry:
  call void @cb.out.byte(i8 10)
  call void @cb.out.bytes(ptr %pos, i64 %posn)
  call void @cb.out.flush()
  call void @_exit(i32 2)
  unreachable
}

; A value of a closed enum that is no member reached a switch that names every member.
; msg is the message up to the number, v the number as the type stores it. This is a
; fatal error and no panic: nothing is unwound, and nothing can recover from it.
define internal void @cb.trap.member(ptr %msg, i64 %n, i64 %v, i1 %unsigned, ptr %pos, i64 %posn) noreturn {
entry:
  call void @cb.out.flush()
  store i32 2, ptr @cb.out.fd
  call void @cb.out.bytes(ptr %msg, i64 %n)
  br i1 %unsigned, label %without, label %with
without:
  call void @cb.print.uint(i64 %v)
  br label %done
with:
  call void @cb.print.int(i64 %v)
  br label %done
done:
  call void @cb.out.byte(i8 41)
  call void @cb.panic.end(ptr %pos, i64 %posn)
  unreachable
}

; panic(message)
define internal void @cb.panic.message(ptr %msg, i64 %n, ptr %pos, i64 %posn) noreturn {
entry:
  call void @cb.panic.begin()
  call void @cb.out.bytes(ptr %msg, i64 %n)
  call void @cb.panic.end(ptr %pos, i64 %posn)
  unreachable
}

; A check the compiler added has failed. kind says which, x and y are its values.
define internal void @cb.panic.check(i32 %kind, i64 %x, i64 %y, ptr %pos, i64 %posn) noreturn {
entry:
  call void @cb.panic.begin()
  switch i32 %kind, label %done [
    i32 1, label %index
    i32 2, label %high
    i32 3, label %low
    i32 4, label %divide
    i32 5, label %shift
    i32 6, label %makelen
    i32 7, label %makecap
  ]
index:
  call void @cb.out.bytes(ptr @cb.text.index, i64 20)
  call void @cb.print.int(i64 %x)
  call void @cb.out.bytes(ptr @cb.text.length, i64 14)
  call void @cb.print.int(i64 %y)
  br label %done
high:
  call void @cb.out.bytes(ptr @cb.text.bounds, i64 27)
  call void @cb.out.byte(i8 58)
  call void @cb.print.int(i64 %x)
  call void @cb.out.bytes(ptr @cb.text.length, i64 14)
  call void @cb.print.int(i64 %y)
  br label %done
low:
  call void @cb.out.bytes(ptr @cb.text.bounds, i64 27)
  call void @cb.print.int(i64 %x)
  call void @cb.out.byte(i8 58)
  call void @cb.print.int(i64 %y)
  call void @cb.out.byte(i8 93)
  br label %done
divide:
  call void @cb.out.bytes(ptr @cb.text.divide, i64 22)
  br label %done
shift:
  call void @cb.out.bytes(ptr @cb.text.shift, i64 21)
  br label %done
makelen:
  call void @cb.out.bytes(ptr @cb.text.makelen, i64 13)
  call void @cb.print.int(i64 %x)
  call void @cb.out.bytes(ptr @cb.text.range, i64 13)
  br label %done
makecap:
  call void @cb.out.bytes(ptr @cb.text.makecap, i64 15)
  call void @cb.print.int(i64 %y)
  call void @cb.out.bytes(ptr @cb.text.less, i64 25)
  call void @cb.print.int(i64 %x)
  br label %done
done:
  call void @cb.panic.end(ptr %pos, i64 %posn)
  unreachable
}
`,
	}
}

// allocGroup gets memory. What is freed goes straight back to the C library.
func allocGroup() Group {
	return Group{
		Name:     "alloc",
		Routines: []string{"cb.alloc"},
		Needs:    []string{"panic", "c.calloc"},
		Declares: []string{},
		Text: `@cb.text.memory = private unnamed_addr constant [13 x i8] c"out of memory"

; Where in the program the statement is that asks for memory now: the text of its
; position, for the message when there is none. The program sets it before a call of
; a routine that may ask.
@cb.alloc.at = internal global ptr null
@cb.alloc.at.n = internal global i64 0

; Stops the program: no memory is left for what a statement asked for.
define internal void @cb.alloc.none() noreturn {
entry:
  %pos = load ptr, ptr @cb.alloc.at
  %posn = load i64, ptr @cb.alloc.at.n
  call void @cb.panic.message(ptr @cb.text.memory, i64 13, ptr %pos, i64 %posn)
  unreachable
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
  call void @cb.alloc.none()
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

; One string less shares the bytes: the last one gives them back.
define internal void @cb.string.drop(ptr %o) {
entry:
  %none = icmp eq ptr %o, null
  br i1 %none, label %done, label %count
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
