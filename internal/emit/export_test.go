package emit

import (
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/target"
	"github.com/comeback-lang/comeback/internal/types"
)

// LLVMType returns the LLVM type the emitter gives a type of a table.
func LLVMType(table types.Table, t types.Type) string {
	e := emitter{p: mir.Program{Types: table}, tys: map[types.Type]string{}, sized: []types.Type{}, layout: target.Native.Layout}
	return e.ty(t)
}

// Layout returns the layout the emitter computes the room of alternatives with, on the
// machine cb runs on.
func Layout() types.Layout {
	return target.Native.Layout
}

// WrongLayout returns the options of an emitter that believes the machine cb runs on is
// laid out as l says.
func WrongLayout(l types.Layout) Options {
	return Options{wrong: l}
}
