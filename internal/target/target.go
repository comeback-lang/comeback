// Package target says what a program is built for: the machine cb runs on, or another
// that clang can build for. It holds what the compiler needs to know of a target: the
// width of a pointer, the most room one value may take, and how the program meets the
// system it runs on.
package target

import (
	"strconv"

	"github.com/comeback-lang/comeback/internal/host"
	"github.com/comeback-lang/comeback/internal/types"
)

// Target is what a program is built for.
type Target struct {
	Name   string       // as written after --target; empty for the machine cb runs on
	Layout types.Layout // the width of a pointer, and the most bytes a value may take
	WASI   bool         // WebAssembly with WASI, the system interface of its modules
	Stack  int64        // the bytes of a stack: the one of a WebAssembly module, and that of a goroutine elsewhere
	Memory int64        // the most bytes of memory the program may have; 0 for no cap
	// System and Processor name what the program runs on, in Go's words: "linux" or
	// "darwin" and "amd64" or "arm64" for the machine cb runs on, "wasi" and "wasm32"
	// for WebAssembly. The types of C and the way to `errno` follow from them.
	System    string
	Processor string
	// Static is set for a program that is one file, with every library of C in it. On Linux its C
	// library is musl then. On macOS the libraries of the system stay apart from it, since Apple ships
	// none that could be linked in, and a module of WebAssembly is one file in any case.
	Static bool
	// Watched is set for a program that is built with a sanitizer, whose frames are larger, and
	// whose reports need much of a stack. Asked is the size that its stacks would have otherwise.
	Watched bool
	Asked   int64
	// Races says what the thread sanitizer watches. It watches nothing in a program that is built
	// without a sanitizer, or with the one for addresses.
	Races Races
	// Threads is set for a program that starts goroutines, whose code runs on several threads
	// at once.
	Threads bool
	// Pins is set for a program in which a goroutine may be kept on its thread, and WaitsLong for one
	// with functions of C that may wait. The scheduler has code for them only there.
	Pins, WaitsLong bool
	// HasC is set for a program with code of C beside that of the system which the runtime calls. Its stacks
	// have a guard. UsesErrno is set for one of these, and for one that asks for the number of the last error of C
	// or sets it, which then belongs to each goroutine.
	HasC, UsesErrno bool
}

// Races says what of a program the thread sanitizer watches. It reports two threads, or two
// goroutines, that use the same memory at once, where one of them writes and nothing says that one
// comes before the other.
type Races int

const (
	NoRaces Races = iota
	// ProgramRaces watches the program and not what runs its goroutines, which announces only the
	// order that the language gives them. Else two goroutines that run one after the other on the
	// same thread would count as ordered, and their race be hidden.
	ProgramRaces
	// AllRaces watches everything, for work on the package `runtime`. That a goroutine gives its
	// turn to another one orders what came before and after.
	AllRaces
)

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
var Native = Target{Layout: types.Layout{Pointer: 8, Max: types.MaxSize}, Stack: StackSize, System: host.OS(), Processor: host.Arch()}

// The sizes a stack may have: a power of two, 1 MB when the program is built without asking
// for another one. It is address space, and memory is taken as the stack grows into it.
const (
	StackSize     = 1 << 20
	SmallestStack = 256 << 10
	LargestStack  = 1 << 30
)

// ShowSize writes the size of a stack as it stands after --stack-size: "8MB".
func ShowSize(size int64) string {
	switch {
	case size >= 1<<30:
		return strconv.FormatInt(size>>30, 10) + "GB"
	case size >= 1<<20:
		return strconv.FormatInt(size>>20, 10) + "MB"
	}
	return strconv.FormatInt(size>>10, 10) + "KB"
}

// Room returns how many bytes lie below the limit of a stack, where no function starts a
// frame but those that are known to be small. It holds what a function takes that was entered
// right above the limit, the functions of C, and the report of an overflow. The unwinder of
// macOS takes 24 KB for that, and those of Linux 7.
func (t Target) Room() int64 {
	switch {
	case t.Races != NoRaces:
		return 128 << 10
	case t.Watched:
		return 512 << 10
	case t.System == "darwin":
		return 64 << 10
	}
	return 32 << 10
}

// Guard returns how many bytes below a stack no address can be used in. A function of C that
// was compiled without probes may step over less than its frame.
func (t Target) Guard() int64 { return 64 << 10 }

// LargeFrame returns the room for variables, in bytes, from which a function asks whether the
// stack has it before it is entered. A smaller frame fits the room that lies below the limit.
func (t Target) LargeFrame() int64 {
	switch {
	case t.WASI, t.Watched:
		return 64 << 10
	case t.System == "darwin":
		return 16 << 10
	}
	return 8 << 10
}

// Addresses reports whether a program is built with the address sanitizer.
func (t Target) Addresses() bool { return t.Watched && t.Races == NoRaces }

// Watch returns the target for a program that is built with the address sanitizer, or with the one
// for threads, which watches what is given: its stacks are sixteen times as large, and no larger
// than the largest. The one for threads makes the frames hardly larger, and has room for 65536
// calls on a stack, so its stacks are only twice as large, and 1 MB at least.
func (t Target) Watch(races Races) Target {
	t.Watched, t.Asked, t.Races = true, t.Stack, races
	size := t.Stack * 16
	if races != NoRaces {
		size = max(t.Stack*2, 1<<20)
	}
	t.Stack = min(size, LargestStack)
	return t
}

// ShownStack returns the size of a stack as the program was built with it, which is the one
// that a report names.
func (t Target) ShownStack() int64 {
	if t.Watched {
		return t.Asked
	}
	return t.Stack
}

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

// Musl reports whether a program is linked with musl by cb, which names each of its files.
func (t Target) Musl() bool { return t.Static && t.System == "linux" }

// Shown is the name of a target in a message: its name, or "this machine".
func (t Target) Shown() string {
	if t.Name == "" {
		return "this machine"
	}
	return t.Name
}
