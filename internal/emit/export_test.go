package emit

import (
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/types"
)

// LLVMType returns the LLVM type the emitter gives a type of a table.
func LLVMType(table types.Table, t types.Type) string {
	e := emitter{p: mir.Program{Types: table}, tys: map[types.Type]string{}, sized: []types.Type{}}
	return e.ty(t)
}

// Layout returns the layout the emitter computes the room of alternatives with.
func Layout() types.Layout {
	return layout
}

// WithLayout runs f with an emitter that believes the target is laid out as l says.
func WithLayout(l types.Layout, f func()) {
	old := layout
	layout = l
	f()
	layout = old
}
