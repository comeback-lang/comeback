// Package target says what a program is built for: the machine cb runs on, or another
// that clang can build for. It holds what the compiler needs to know of a target: the
// width of a pointer, the most room one value may take, and how the program meets the
// system it runs on.
package target

import (
	"github.com/comeback-lang/comeback/internal/host"
	"github.com/comeback-lang/comeback/internal/types"
)

// Target is what a program is built for.
type Target struct {
	Name   string       // as written after --target; empty for the machine cb runs on
	Layout types.Layout // the width of a pointer, and the most bytes a value may take
	WASI   bool         // WebAssembly with WASI, the system interface of its modules
	Stack  int64        // the bytes of the stack, where the link sets them; 0 where the system does
	Memory int64        // the most bytes of memory the program may have; 0 for no cap
	// System and Processor name what the program runs on, in Go's words: "linux" or
	// "darwin" and "amd64" or "arm64" for the machine cb runs on, "wasi" and "wasm32"
	// for WebAssembly. The types of C and the way to `errno` follow from them.
	System    string
	Processor string
}

// CType is one type of C as the C compiler of a target lays it out: a number of so
// many bits, an integer with or without a sign, or a floating point number.
type CType struct {
	Name   string // as written after `c.`
	Bits   int
	Signed bool
	Float  bool
}

// CTypes lists the types of package `c` on a target. The widths are those of the C
// compilers cb links with: `int` has 32 bits everywhere, `long`, `size_t` and the types
// named after a pointer have the width of a pointer, and `long long` has 64 bits. A plain `char` has a sign but on
// Linux for arm64, where the system's C leaves it without one.
func (t Target) CTypes() []CType {
	word := int(t.Layout.Pointer) * 8
	plain := !(t.System == "linux" && t.Processor == "arm64")
	return []CType{
		{Name: "char", Bits: 8, Signed: plain},
		{Name: "schar", Bits: 8, Signed: true},
		{Name: "uchar", Bits: 8},
		{Name: "short", Bits: 16, Signed: true},
		{Name: "ushort", Bits: 16},
		{Name: "int", Bits: 32, Signed: true},
		{Name: "uint", Bits: 32},
		{Name: "long", Bits: word, Signed: true},
		{Name: "ulong", Bits: word},
		{Name: "longlong", Bits: 64, Signed: true},
		{Name: "ulonglong", Bits: 64},
		{Name: "size_t", Bits: word},
		{Name: "ssize_t", Bits: word, Signed: true},
		{Name: "intptr_t", Bits: word, Signed: true},
		{Name: "uintptr_t", Bits: word},
		{Name: "ptrdiff_t", Bits: word, Signed: true},
		{Name: "float", Bits: 32, Signed: true, Float: true},
		{Name: "double", Bits: 64, Signed: true, Float: true},
	}
}

// CWidens says whether the C of a target marks an integer of fewer than 32 bits, as an
// argument and as a result, with how it is widened to a register. Most targets do: the
// one who passes the value fills the register, and the one who gets it may rely on
// that. Linux for arm64 does not: there nobody fills the bits above the value, and
// whoever reads it widens it first. A result that carried the mark on that target
// would tell LLVM to trust bits that the function of C never set.
func (t Target) CWidens() bool {
	return !(t.System == "linux" && t.Processor == "arm64")
}

// Native is the machine cb runs on. Every system cb runs on has pointers of 8 bytes,
// and a value may take up to 1 TiB.
var Native = Target{Layout: types.Layout{Pointer: 8, Max: types.MaxSize}, System: host.OS(), Processor: host.Arch()}

// Wasm32 is WebAssembly with addresses of 32 bits and WASI, preview 1 (ruling of
// 2026-12-13, step 5d). A value, and one allocation, take at most 1 GiB: a size past
// what 32 bits hold would wrap, and the program would write past the room it was
// given. The stack lies first in memory, with 8 MiB as on the systems cb runs on, and
// memory is capped at 2 GiB, so that a stack pointer that runs past the low end of the
// stack wraps to an address that no memory reaches, and the module traps.
var Wasm32 = Target{
	Name:   "wasm32-wasip1",
	Layout: types.Layout{Pointer: 4, Max: 1 << 30},
	WASI:   true,
	Stack:  8 << 20,
	Memory: 2 << 30,

	System:    "wasi",
	Processor: "wasm32",
}

// BuildNames returns the names of the target's system and of its processor as the name
// of a file and a `//cb:build` line write them, which are Go's.
func (t Target) BuildNames() (string, string) {
	if t.WASI {
		return "wasip1", "wasm"
	}
	return t.System, t.Processor
}

// Lookup returns the target of a name, as written after --target.
func Lookup(name string) (Target, bool) {
	for _, t := range Others() {
		if t.Name == name {
			return t, true
		}
	}
	return Target{}, false
}

// Others lists the targets other than the machine cb runs on.
func Others() []Target {
	return []Target{Wasm32}
}

// Or returns t, or Native when t is the zero Target, as in options that name none.
func Or(t Target) Target {
	if t.Layout.Pointer == 0 {
		return Native
	}
	return t
}

// Shown is the name of a target in a message: its name, or "this machine".
func (t Target) Shown() string {
	if t.Name == "" {
		return "this machine"
	}
	return t.Name
}
