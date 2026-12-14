package rtir

import (
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/target"
)

// An interface value is two words: the address of a method table, and the value it
// holds or, when the value does not fit a word, the address of the box that holds it.
//
// A method table is made for one type seen as one interface type. It starts with the
// address of the descriptor of the type and a word that says how the value is held,
// and goes on with one function for each method the interface asks for.
//
// The descriptor of a type has a number that no other type of the program has, the
// size and the alignment of its values, the function that compares two of them and
// the one that hashes one (each null for a type that cannot be compared), the function
// that frees what one owns (null for a type whose values own nothing), and the name of
// the type.
//
// The emitter builds all three; the routines here read them.
const (
	// DescriptorType is the LLVM type of the descriptor of a type.
	DescriptorType = "{ i64, i64, i64, ptr, ptr, ptr, ptr, i64 }"
	// TableHead is the LLVM type of the start of a method table.
	TableHead = "{ ptr, i64 }"
	// InterfaceType is the LLVM type of an interface value.
	InterfaceType = "{ ptr, ptr }"
	// HeldInline and HeldBoxed are what the second word of a method table says.
	HeldInline = 0
	HeldBoxed  = 1
)

// The fields of a descriptor.
const (
	DescNumber  = 0
	DescSize    = 1
	DescAlign   = 2
	DescEqual   = 3
	DescHash    = 4
	DescDrop    = 5
	DescName    = 6
	DescNameLen = 7
)

// text returns the definition of a constant that holds a text, and its length.
func text(name string, s string) (string, string) {
	n := strconv.Itoa(len(s))
	return name + " = private unnamed_addr constant [" + n + " x i8] c\"" + s + "\"\n", n
}

// UnsetText is the message for an interface value that was read before it was given a
// value. The checker lets no program do that, so it is a mistake of the compiler.
const UnsetText = "cb made a mistake: an interface value is used before it has a value; please report it"

// ifaceGroup compares, hashes and frees interface values.
func ifaceGroup() Group {
	unset, unsetN := text("@cb.text.unset", UnsetText)
	comparing, comparingN := text("@cb.text.comparing", "comparing two values of the type ")
	cannot, cannotN := text("@cb.text.cannot", ", which cannot be compared")
	keyed, keyedN := text("@cb.text.keyed", "a value of the type ")
	asKey, asKeyN := text("@cb.text.askey", ", which cannot be compared, is used as the key of a map")
	body := unset + comparing + cannot + keyed + asKey + `
; Where in the program the comparison or the map operation is that runs now: the text
; of its position, for the message when it meets a type that cannot be compared. The
; program sets it before each of them.
@cb.panic.at = internal global ptr null
@cb.panic.at.n = internal global i64 0

define internal void @cb.panic.where(ptr %pos, i64 %n) {
entry:
  store ptr %pos, ptr @cb.panic.at
  store i64 %n, ptr @cb.panic.at.n
  ret void
}

; Ends the program: a comparison, or a map that looked at a key, met a value of the
; type the descriptor d is for, and that type cannot be compared.
define internal void @cb.panic.type(ptr %d, ptr %before, i64 %beforen, ptr %after, i64 %aftern) noreturn {
entry:
  %nameat = getelementptr inbounds DESC, ptr %d, i32 0, i32 6
  %name = load ptr, ptr %nameat
  %lenat = getelementptr inbounds DESC, ptr %d, i32 0, i32 7
  %len = load i64, ptr %lenat
  call void @cb.panic.begin()
  call void @cb.out.bytes(ptr %before, i64 %beforen)
  call void @cb.out.bytes(ptr %name, i64 %len)
  call void @cb.out.bytes(ptr %after, i64 %aftern)
  %pos = load ptr, ptr @cb.panic.at
  %posn = load i64, ptr @cb.panic.at.n
  call void @cb.panic.end(ptr %pos, i64 %posn)
  unreachable
}

; The address of the value that the interface value at v holds: its second word when
; the value is kept there, and what that word points to when the value is in a box.
; The method table, which is not null, says which.
define internal ptr @cb.iface.value(ptr %v) {
entry:
  %t = load ptr, ptr %v
  %howat = getelementptr inbounds HEAD, ptr %t, i32 0, i32 1
  %how = load i64, ptr %howat
  %wordat = getelementptr inbounds IFACE, ptr %v, i32 0, i32 1
  %inline = icmp eq i64 %how, 0
  br i1 %inline, label %here, label %boxed
here:
  ret ptr %wordat
boxed:
  %box = load ptr, ptr %wordat
  ret ptr %box
}

; Frees the box of the interface value at v, when its value is kept in one, and not
; the value: that has left it, or was freed.
define internal void @cb.iface.release(ptr %v) {
entry:
  %t = load ptr, ptr %v
  %unset = icmp eq ptr %t, null
  br i1 %unset, label %done, label %set
set:
  %howat = getelementptr inbounds HEAD, ptr %t, i32 0, i32 1
  %how = load i64, ptr %howat
  %inline = icmp eq i64 %how, 0
  br i1 %inline, label %done, label %boxed
boxed:
  %wordat = getelementptr inbounds IFACE, ptr %v, i32 0, i32 1
  %box = load ptr, ptr %wordat
  call void @free(ptr %box)
  br label %done
done:
  ret void
}

; Frees what the interface value at v owns: what the value it holds owns, by the
; function its type has for that, and the box the value is kept in. An interface value
; of zero bytes holds nothing.
define internal void @cb.iface.drop(ptr %v) {
entry:
  %t = load ptr, ptr %v
  %unset = icmp eq ptr %t, null
  br i1 %unset, label %done, label %set
set:
  %d = load ptr, ptr %t
  %dropat = getelementptr inbounds DESC, ptr %d, i32 0, i32 5
  %drop = load ptr, ptr %dropat
  %plain = icmp eq ptr %drop, null
  br i1 %plain, label %box, label %value
value:
  %p = call ptr @cb.iface.value(ptr %v)
  call void %drop(ptr %p)
  br label %box
box:
  call void @cb.iface.release(ptr %v)
  br label %done
done:
  ret void
}

; a == b for two interface values: they hold values of one type, and the values are
; equal. Two values of one type that cannot be compared end the program.
define internal i1 @cb.iface.equal(ptr %a, ptr %b) {
entry:
  %ta = load ptr, ptr %a
  %tb = load ptr, ptr %b
  %na = icmp eq ptr %ta, null
  %nb = icmp eq ptr %tb, null
  %unset = or i1 %na, %nb
  br i1 %unset, label %broken, label %set
broken:
  call void @cb.panic.message(ptr @cb.text.unset, i64 UNSETN, ptr null, i64 0)
  unreachable
set:
  %da = load ptr, ptr %ta
  %db = load ptr, ptr %tb
  %same = icmp eq ptr %da, %db
  br i1 %same, label %values, label %differ
differ:
  ret i1 false
values:
  %eqat = getelementptr inbounds DESC, ptr %da, i32 0, i32 3
  %eq = load ptr, ptr %eqat
  %none = icmp eq ptr %eq, null
  br i1 %none, label %cannot, label %compare
cannot:
  call void @cb.panic.type(ptr %da, ptr @cb.text.comparing, i64 COMPARINGN, ptr @cb.text.cannot, i64 CANNOTN)
  unreachable
compare:
  %pa = call ptr @cb.iface.value(ptr %a)
  %pb = call ptr @cb.iface.value(ptr %b)
  %r = call i1 %eq(ptr %pa, ptr %pb)
  ret i1 %r
}

; Mixes the interface value at p into a hash so far: the number of the type of what
; it holds, then the value. A value of a type that cannot be compared ends the program.
define internal i64 @cb.iface.hash(ptr %p, i64 %h) {
entry:
  %t = load ptr, ptr %p
  %unset = icmp eq ptr %t, null
  br i1 %unset, label %broken, label %set
broken:
  call void @cb.panic.message(ptr @cb.text.unset, i64 UNSETN, ptr null, i64 0)
  unreachable
set:
  %d = load ptr, ptr %t
  %number = load i64, ptr %d
  %h1 = call i64 @cb.hash.word(i64 %number, i64 %h)
  %hashat = getelementptr inbounds DESC, ptr %d, i32 0, i32 4
  %hash = load ptr, ptr %hashat
  %none = icmp eq ptr %hash, null
  br i1 %none, label %cannot, label %mix
cannot:
  call void @cb.panic.type(ptr %d, ptr @cb.text.keyed, i64 KEYEDN, ptr @cb.text.askey, i64 ASKEYN)
  unreachable
mix:
  %v = call ptr @cb.iface.value(ptr %p)
  %r = call i64 %hash(ptr %v, i64 %h1)
  ret i64 %r
}
`
	for _, pair := range [][]string{
		{"DESC", DescriptorType}, {"HEAD", TableHead}, {"IFACE", InterfaceType},
		{"UNSETN", unsetN}, {"COMPARINGN", comparingN}, {"CANNOTN", cannotN}, {"KEYEDN", keyedN}, {"ASKEYN", asKeyN},
	} {
		body = strings.ReplaceAll(body, pair[0], pair[1])
	}
	return Group{
		Name:     "iface",
		Routines: []string{"cb.iface.equal", "cb.iface.hash", "cb.iface.value", "cb.iface.drop", "cb.iface.release", "cb.panic.where"},
		Needs:    []string{"out", "panic", "hash"},
		Declares: []string{declFree},
		Text:     body,
	}
}

// exitGroup ends a program whose main returned an error: the text of the error on
// standard error, and the exit status 1.
func exitGroup() Group {
	return Group{
		Name:     "exit",
		Routines: []string{"cb.exit.error"},
		Needs:    []string{"out"},
		Declares: []string{declExit},
		Text: `@cb.text.error = private unnamed_addr constant [7 x i8] c"error: "

; Writes what standard output still holds, then the error on standard error.
define internal void @cb.exit.error(ptr %text, i64 %n) noreturn {
entry:
  call void @cb.out.flush()
  store i32 2, ptr @cb.out.fd
  call void @cb.out.bytes(ptr @cb.text.error, i64 7)
  call void @cb.out.bytes(ptr %text, i64 %n)
  call void @cb.out.byte(i8 10)
  call void @cb.out.flush()
  call void @_exit(i32 1)
  unreachable
}
`,
	}
}

// stackGroup asks, for a function whose variables take much room, whether the stack
// still has that room, and ends the program with a message when it has not. Every
// function probes its frame, so a frame that does not fit can never reach other
// memory; this group is what turns the largest of them into a message. It knows the
// stack of the thread the program starts on: from the limit the system reports, or on
// WASI from the link, which places the stack. The checks at every function entry, and
// the stacks of goroutines, arrive with the runtime.
func stackGroup(on target.Target) Group {
	g := Group{
		Name:     "stack",
		Routines: []string{"cb.stack.room"},
		Needs:    []string{"out", "panic"},
		Declares: []string{"i32 @getrlimit(i32, ptr)", "ptr @llvm.frameaddress.p0(i32)", "i64 @strlen(ptr)"},
	}
	start := systemStackStart
	if on.WASI {
		g.Declares = []string{"ptr @llvm.frameaddress.p0(i32)"}
		start = wasiStackStart
	}
	g.Text = `@cb.stack.limit = internal global i64 0
@cb.text.fatal = private unnamed_addr constant [13 x i8] c"fatal error: "

` + start + stackRoom
	return g
}

// systemStackStart finds the limit of the stack from what the system reports.
const systemStackStart = `@environ = external global ptr

; Finds the lowest address a frame may reach: the top of the stack, less the size the
; system gives the stack, plus a reserve for the frames that are not asked about. The
; system counts that size from the top, above the arguments and the environment of the
; program, which can be large; so the top is taken to be where the last string of the
; environment ends, and where main stands when there is none. When the system names
; no limit the address stays 0, and every frame is let through to the probes.
define internal void @cb.stack.init() {
entry:
  %r = alloca [2 x i64]
  %rc = call i32 @getrlimit(i32 3, ptr %r)
  %failed = icmp ne i32 %rc, 0
  br i1 %failed, label %done, label %known
known:
  %size = load i64, ptr %r
  %open = icmp ugt i64 %size, 1099511627776
  br i1 %open, label %done, label %bounded
bounded:
  %fp = call ptr @llvm.frameaddress.p0(i32 0)
  %base = ptrtoint ptr %fp to i64
  %env = load ptr, ptr @environ
  %bare = icmp eq ptr %env, null
  br i1 %bare, label %topped, label %scan
scan:
  %i = phi i64 [ 0, %bounded ], [ %i1, %measure ]
  %high = phi i64 [ %base, %bounded ], [ %high1, %measure ]
  %slot = getelementptr inbounds ptr, ptr %env, i64 %i
  %s = load ptr, ptr %slot
  %last = icmp eq ptr %s, null
  br i1 %last, label %topped, label %measure
measure:
  ; A string counts when it ends above what was found so far and lies on the stack:
  ; less than the size of the stack above main.
  %n = call i64 @strlen(ptr %s)
  %start = ptrtoint ptr %s to i64
  %body = add i64 %start, %n
  %end = add i64 %body, 1
  %above = icmp ugt i64 %end, %high
  %span = sub i64 %end, %base
  %near = icmp ult i64 %span, %size
  %take = and i1 %above, %near
  %high1 = select i1 %take, i64 %end, i64 %high
  %i1 = add i64 %i, 1
  br label %scan
topped:
  %top = phi i64 [ %base, %bounded ], [ %high, %scan ]
  %half = lshr i64 %size, 1
  %small = icmp ult i64 %half, 262144
  %reserve = select i1 %small, i64 %half, i64 262144
  %usable = sub i64 %size, %reserve
  %under = icmp ult i64 %top, %usable
  br i1 %under, label %done, label %set
set:
  %limit = sub i64 %top, %usable
  store i64 %limit, ptr @cb.stack.limit
  br label %done
done:
  ret void
}

`

// wasiStackStart finds the limit of the stack on WASI. The link places the stack first in
// memory, below the data and the heap, sets its size, and names its low end
// __stack_low. A frame that runs past that end wraps the stack pointer to an address
// near 4 GiB, which the cap on memory keeps out of reach, and the module traps; the
// reserve keeps the frames that are asked about clear of it, as on other systems.
const wasiStackStart = `@__stack_low = external global i8

define internal void @cb.stack.init() {
entry:
  %low = ptrtoint ptr @__stack_low to i64
  %limit = add i64 %low, 262144
  store i64 %limit, ptr @cb.stack.limit
  ret void
}
`

// stackRoom is the question asked before a large frame is made.
const stackRoom = `; Called before a function with a large frame is entered: need is the room its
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
  call void @cb.out.flush()
  store i32 2, ptr @cb.out.fd
  call void @cb.out.bytes(ptr @cb.text.fatal, i64 13)
  call void @cb.out.bytes(ptr %msg, i64 %n)
  call void @cb.panic.end(ptr %pos, i64 %posn)
  unreachable
}
`
