package mir

import (
	"testing"

	"github.com/comeback-lang/comeback/internal/types"
)

// TestWhoHasTheAddressOfBits pins which locals may have the address of the place where a slice or a map is, and which have
// the bits of it alone and go on when that place ends.
func TestWhoHasTheAddressOfBits(t *testing.T) {
	table := types.New()
	ints, counts := table.Slice(types.Int), table.Map(types.String, types.Int)
	param := table.NewParam("T", 0)
	row := table.ViewStruct([]types.Field{{Name: "cells", Type: ints, By: ints}})
	held := table.ViewStruct([]types.Field{{Name: "held", Type: ints, By: param}})
	heldMap := table.ViewStruct([]types.Field{{Name: "held", Type: counts, By: param}})
	rows := table.Slice(row)
	several := table.Result(table.Tuple([]types.Type{row, held}), types.Int)
	for _, k := range []struct {
		name string
		at   Local
		part int32
		bits types.Type
		want bool
	}{
		{"a window", Local{Type: ints}, 0, ints, false},
		{"a borrow of a slice", Local{Type: ints, Ref: true}, 0, ints, true},
		{"a view with a field that is a slice", Local{Type: row}, 0, ints, false},
		{"a borrow of it, through which it is given one", Local{Type: row, Ref: true}, 0, ints, false},
		{"a view with a field of a type parameter", Local{Type: held}, 0, ints, true},
		{"a borrow of it", Local{Type: held, Ref: true}, 0, ints, true},
		{"the same for a map", Local{Type: heldMap}, 0, counts, true},
		{"a view that holds another kind of bits", Local{Type: heldMap}, 0, ints, false},
		{"a window of views", Local{Type: rows}, 0, rows, false},
		{"a borrow of a slice of views", Local{Type: rows, Ref: true}, 0, rows, true},
		{"several results", Local{Type: several}, 0, ints, true},
		{"the first of them", Local{Type: several}, 1, ints, false},
		{"the second of them", Local{Type: several}, 2, ints, true},
	} {
		p, f := Program{Types: table}, Func{Locals: []Local{k.at}}
		if got := LeadsToBits(p, f, 0, k.part, k.bits); got != k.want {
			t.Errorf("%s: %v, want %v", k.name, got, k.want)
		}
	}
}
