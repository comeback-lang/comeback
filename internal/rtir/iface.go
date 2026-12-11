package rtir

import (
	"strconv"
	"strings"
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
// the one that hashes one (each null for a type that cannot be compared), room for
// the function that will drop one, and the name of the type.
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

// ifaceGroup compares and hashes interface values.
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
		Routines: []string{"cb.iface.equal", "cb.iface.hash", "cb.iface.value", "cb.panic.where"},
		Needs:    []string{"out", "panic", "hash"},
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
