// Package target says what a program is built for: the machine cb runs on, or another
// that clang can build for. It holds what the compiler needs to know of a target: the
// width of a pointer, the most room one value may take, and how the program meets the
// system it runs on.
package target

import "github.com/comeback-lang/comeback/internal/types"

// Target is what a program is built for.
type Target struct {
	Name   string       // as written after --target; empty for the machine cb runs on
	Layout types.Layout // the width of a pointer, and the most bytes a value may take
	WASI   bool         // WebAssembly with WASI, the system interface of its modules
	Stack  int64        // the bytes of the stack, where the link sets them; 0 where the system does
	Memory int64        // the most bytes of memory the program may have; 0 for no cap
}

// Native is the machine cb runs on. Every system cb runs on has pointers of 8 bytes,
// and a value may take up to 1 TiB.
var Native = Target{Layout: types.Layout{Pointer: 8, Max: types.MaxSize}}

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
