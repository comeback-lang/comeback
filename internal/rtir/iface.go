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
	return Group{
		Name:     "iface",
		Routines: []string{"cb.iface.value", "cb.iface.drop", "cb.iface.release"},
		Declares: []string{declFree},
		Text: filled(`; The address of the value that the interface value at v holds: its second word when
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
`),
	}
}

// filled returns a text with the types of descriptors, method tables and interface values
// in the place of their names.
func filled(body string) string {
	for _, pair := range [][]string{{"DESC", DescriptorType}, {"HEAD", TableHead}, {"IFACE", InterfaceType}} {
		body = strings.ReplaceAll(body, pair[0], pair[1])
	}
	return body
}

// compareGroup compares and hashes interface values. Two values of one type that cannot be
// compared raise a panic, and so does one that is the key of a map: the package `runtime`
// does that. The routines own nothing, and the panic passes them.
func compareGroup() Group {
	unset, unsetN := text("@cb.text.unset", UnsetText)
	body := unset + `
; A value of the type that the descriptor d is for was met, and that type cannot be
; compared: in a comparison, or where key is 1 as the key of a map.
define internal void @cb.iface.cannot(ptr %d, i8 %key) noreturn {
entry:
  %nameat = getelementptr inbounds DESC, ptr %d, i32 0, i32 6
  %name = load ptr, ptr %nameat
  %lenat = getelementptr inbounds DESC, ptr %d, i32 0, i32 7
  %len = load i64, ptr %lenat
  %s0 = insertvalue { ptr, i64, ptr } poison, ptr %name, 0
  %s1 = insertvalue { ptr, i64, ptr } %s0, i64 %len, 1
  %s2 = insertvalue { ptr, i64, ptr } %s1, ptr null, 2
  call void @runtime.uncomparable({ ptr, i64, ptr } %s2, i8 %key)
  unreachable
}

; a == b for two interface values: they hold values of one type, and the values are
; equal. Two values of one type that cannot be compared raise a panic.
define internal i1 @cb.iface.equal(ptr %a, ptr %b) {
entry:
  %ta = load ptr, ptr %a
  %tb = load ptr, ptr %b
  %na = icmp eq ptr %ta, null
  %nb = icmp eq ptr %tb, null
  %unset = or i1 %na, %nb
  br i1 %unset, label %broken, label %set
broken:
  call void @cb.mistake(ptr @cb.text.unset, i64 UNSETN)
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
  call void @cb.iface.cannot(ptr %da, i8 0)
  unreachable
compare:
  %pa = call ptr @cb.iface.value(ptr %a)
  %pb = call ptr @cb.iface.value(ptr %b)
  %r = call i1 %eq(ptr %pa, ptr %pb)
  ret i1 %r
}

; Mixes the interface value at p into a hash so far: the number of the type of what
; it holds, then the value. A value of a type that cannot be compared raises a panic.
define internal i64 @cb.iface.hash(ptr %p, i64 %h) {
entry:
  %t = load ptr, ptr %p
  %unset = icmp eq ptr %t, null
  br i1 %unset, label %broken, label %set
broken:
  call void @cb.mistake(ptr @cb.text.unset, i64 UNSETN)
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
  call void @cb.iface.cannot(ptr %d, i8 1)
  unreachable
mix:
  %v = call ptr @cb.iface.value(ptr %p)
  %r = call i64 %hash(ptr %v, i64 %h1)
  ret i64 %r
}
`
	return Group{
		Name:     "iface.compare",
		Routines: []string{"cb.iface.equal", "cb.iface.hash"},
		Needs:    []string{"iface", "mistake", "hash"},
		Calls:    []string{"uncomparable"},
		Text:     strings.ReplaceAll(filled(body), "UNSETN", unsetN),
	}
}

// exitGroup is for a program whose main returned an error: the text of the error on standard
// error, and the exit status 1. What C has gathered for its files is written, as at every other end
// of the program that is no fatal error.
func exitGroup() Group {
	return Group{
		Name:     "exit",
		Routines: []string{"cb.error.main", "cb.error.exit"},
		Needs:    []string{"out"},
		Declares: []string{"void @exit(i32) noreturn"},
		Text: `@cb.text.error = private unnamed_addr constant [7 x i8] c"error: "

; Writes what standard output still holds, then the error on standard error.
define internal void @cb.error.main(ptr %text, i64 %n) {
entry:
  call void @cb.out.error()
  call void @cb.out.bytes(ptr @cb.text.error, i64 7)
  call void @cb.out.bytes(ptr %text, i64 %n)
  call void @cb.out.byte(i8 10)
  call void @cb.out.flush()
  ret void
}

; Ends a program that has started no goroutine.
define internal void @cb.error.exit() noreturn {
entry:
  call void @exit(i32 1)
  unreachable
}
`,
	}
}
