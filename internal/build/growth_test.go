package build

import (
	"strconv"
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/load"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/target"
)

// longLiteral is a program whose function `build` writes an array of n pointers, each
// of them from a call that can fail and can panic. Every element is a value that must
// be freed when a later element does not come, so the function has one more way out
// for each element, and each of those ways frees what came before it.
func longLiteral(n int) string {
	var text strings.Builder
	text.WriteString("package main\n\nfunc ptr(ok bool, i int) *int? {\n\tif ok {\n\t\treturn new(i)\n\t}\n\treturn none\n}\n\n")
	text.WriteString("func build(ok bool) int {\n\ta := [" + strconv.Itoa(n) + "]*int{\n")
	for i := 0; i < n; i++ {
		text.WriteString("\t\tptr(ok, " + strconv.Itoa(i) + ") or { return -1 },\n")
	}
	text.WriteString("\t}\n\treturn *a[0] + *a[" + strconv.Itoa(n-1) + "]\n}\n\nfunc main() {\n\tprintln(build(true))\n}\n")
	return text.String()
}

// cleanupBlocks says of each block of a function whether a panic comes through it: a
// terminator that can panic names it, or such a block goes on in it.
func cleanupBlocks(f mir.Func) []bool {
	cleanup := make([]bool, len(f.Blocks))
	for _, b := range f.Blocks {
		if b.Term.Unwind != 0 {
			cleanup[b.Term.Unwind] = true
		}
	}
	for changed := true; changed; {
		changed = false
		for i, b := range f.Blocks {
			if cleanup[i] && b.Term.Kind == mir.TermGoto && !cleanup[b.Term.Then] {
				cleanup[b.Term.Then] = true
				changed = true
			}
		}
	}
	return cleanup
}

// TestTheCleanupOfALongLiteralGrowsWithItsLength pins what keeps `cb check` fast on a
// long literal: what a function does when a panic passes it grows with the number of
// its values, not with the square of it. Lowering once wrote one cleanup block for each
// set of values alive at a call, and each block named every value of its set, so a
// literal of twice the length had four times the cleanup, and every pass behind
// lowering paid for it. The cleanup blocks are chains now: a block ends one value and
// goes on with the block of the values below it, which the sets share.
//
// The test counts what the cleanup blocks name, in the MIR as lowering leaves it. It
// measures no time, so that it says the same on every machine.
func TestTheCleanupOfALongLiteralGrowsWithItsLength(t *testing.T) {
	size := func(n int) int {
		prog, found := load.Single(source.New("long.cb", longLiteral(n)), target.Native)
		program, _, diags := front(prog, found, target.Native, true, false, []string{})
		if len(diags) != 0 {
			t.Fatalf("%d elements: unexpected diagnostics: %+v", n, diags)
		}
		count := 0
		for _, f := range program.Funcs {
			for i, cleanup := range cleanupBlocks(f) {
				if !cleanup {
					continue
				}
				count++
				for _, s := range f.Blocks[i].Stmts {
					count += 1 + len(s.Locals)
				}
			}
		}
		return count
	}
	small, large := size(100), size(200)
	if small < 100 {
		t.Fatalf("a literal of 100 elements has a cleanup of %d blocks, statements and locals: the test counts nothing", small)
	}
	// Twice the elements is twice the cleanup. Growth with the square would give four
	// times.
	if large*10 > small*21 {
		t.Errorf("the cleanup of a literal of 200 elements counts %d blocks, statements and locals, and that of 100 elements %d: more than 2.1 times", large, small)
	}
}
