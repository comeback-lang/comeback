package mir

import (
	"testing"

	"github.com/comeback-lang/comeback/internal/types"
)

// TestReachedForwards covers the functions that the compiler writes for the methods of an embedded interface:
// one that nothing reaches is given up, though the program's own functions are all kept.
func TestReachedForwards(t *testing.T) {
	p := Program{Types: types.New(), Funcs: []Func{
		{Name: "main.Named.Name", Forwards: true},
		{Name: "main.main"},
		{Name: "main.unused"},
	}}
	got := Reached(p, 1, nil)
	if len(got.Funcs) != 2 || got.Funcs[0].Name != "main.main" || got.Funcs[1].Name != "main.unused" {
		t.Errorf("%d functions are kept, want the two that the program declares", len(got.Funcs))
	}
}
