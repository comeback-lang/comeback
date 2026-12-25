package build

import (
	"runtime"
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/own"
)

// TestNetsOnManyBorrows holds both nets to what they may allocate for a function with very
// many borrows, each of which is over with its statement: the states of the blocks keep what
// is still asked for, and not every borrow of the function. Kept for every block, the states
// would take room that grows with the cube of the length of the function.
func TestNetsOnManyBorrows(t *testing.T) {
	const head = `package main

type row struct{ n int }

type box struct {
	rows []row
	last row?
}

func (b inout box) At(i int) row from b { return b.rows[i] }

func (b inout box) Last() row? from b { return b.last }

func look(xs []row) {}

func main() {
	b := box{rows: []row{row{}}, last: none}
`
	for name, line := range map[string]string{
		"a call that lends":              "\tb.At(0).n++\n",
		"a call that may lend":           "\tif r := &b.Last() { r.n++ }\n",
		"a window given to a call":       "\tlook(b.rows[1:])\n",
		"a borrow in a block of its own": "\tif r := &b.last { r.n++ }\n",
	} {
		p := loweredText(t, head+strings.Repeat(line, 400)+"}\n")
		first := allocated(func() {
			if d := own.Check(p); len(d) > 0 {
				t.Errorf("%s: %s", name, d[0].Message)
			}
		})
		second := allocated(func() {
			if d := mir.VerifyBorrows(p); len(d) > 0 {
				t.Errorf("%s: %s", name, d[0])
			}
		})
		if first > 150 || second > 40 {
			t.Errorf("%s, 400 times: the first net allocates %d MB and the second %d MB", name, first, second)
		}
		t.Logf("%s, 400 times: %d MB and %d MB", name, first, second)
	}
}

// allocated returns how many megabytes a function allocates.
func allocated(f func()) uint64 {
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	f()
	runtime.ReadMemStats(&after)
	return (after.TotalAlloc - before.TotalAlloc) >> 20
}
