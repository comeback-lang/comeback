package target

import (
	"testing"

	"github.com/comeback-lang/comeback/internal/types"
)

// TestCTypesHaveTheWidthsOfTheTargetsC holds the table of package `c` to numbers that
// are written here by hand, one line for each target: the widths that the C compiler
// of the target gives `long`, `unsigned long`, `size_t` and `ssize_t`, and whether its
// plain `char` has a sign. Every other type has one width and one sign everywhere.
//
// The test that reads the module of a program for each target takes its widths from
// the table, so it cannot tell a table that is wrong. This one can, and so can the
// test that asks clang (`TestCTypesAgreeWithClang`, in the golden suite).
func TestCTypesHaveTheWidthsOfTheTargetsC(t *testing.T) {
	wide := types.Layout{Pointer: 8, Max: types.MaxSize}
	targets := []struct {
		name     string
		on       Target
		word     int
		charSign bool
	}{
		{"linux amd64", Target{Layout: wide, System: "linux", Processor: "amd64"}, 64, true},
		{"linux arm64", Target{Layout: wide, System: "linux", Processor: "arm64"}, 64, false},
		{"darwin arm64", Target{Layout: wide, System: "darwin", Processor: "arm64"}, 64, true},
		{"darwin amd64", Target{Layout: wide, System: "darwin", Processor: "amd64"}, 64, true},
		{"wasm32-wasip1", Wasm32, 32, true},
	}
	type shape struct {
		bits   int
		signed bool
		float  bool
	}
	for _, tc := range targets {
		want := map[string]shape{
			"char":      {8, tc.charSign, false},
			"schar":     {8, true, false},
			"uchar":     {8, false, false},
			"short":     {16, true, false},
			"ushort":    {16, false, false},
			"int":       {32, true, false},
			"uint":      {32, false, false},
			"long":      {tc.word, true, false},
			"ulong":     {tc.word, false, false},
			"longlong":  {64, true, false},
			"ulonglong": {64, false, false},
			"size_t":    {tc.word, false, false},
			"ssize_t":   {tc.word, true, false},
			"intptr_t":  {tc.word, true, false},
			"uintptr_t": {tc.word, false, false},
			"ptrdiff_t": {tc.word, true, false},
			"float":     {32, true, true},
			"double":    {64, true, true},
		}
		got := tc.on.CTypes()
		if len(got) != len(want) {
			t.Errorf("%s: package `c` has %d types, want %d", tc.name, len(got), len(want))
		}
		for _, ct := range got {
			w, ok := want[ct.Name]
			if !ok {
				t.Errorf("%s: c.%s is a type this test does not know: give it its width here", tc.name, ct.Name)
				continue
			}
			if ct.Bits != w.bits || ct.Signed != w.signed || ct.Float != w.float {
				t.Errorf("%s: c.%s has %d bits, signed %v, floating point %v; want %d, %v, %v", tc.name, ct.Name, ct.Bits, ct.Signed, ct.Float, w.bits, w.signed, w.float)
			}
		}
	}
}
