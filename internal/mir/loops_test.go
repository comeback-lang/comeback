package mir

import (
	"slices"
	"testing"
)

// TestInLoops finds the blocks that control may come back to in graphs written by hand. Each block lists
// where control continues.
func TestInLoops(t *testing.T) {
	for _, tc := range []struct {
		what string
		next [][]int32
		want []int // the blocks in loops
	}{
		{"nothing", [][]int32{}, []int{}},
		{"one block", [][]int32{{}}, []int{}},
		{"a branch that joins", [][]int32{{1, 2}, {3}, {3}, {}}, []int{}},
		{"a block that leads to itself", [][]int32{{1}, {1, 2}, {}}, []int{1}},
		{"a loop with a branch in it", [][]int32{{1}, {2, 5}, {3, 4}, {1}, {1}, {}}, []int{1, 2, 3, 4}},
		{"a way out of the middle", [][]int32{{1}, {2, 4}, {3, 1}, {4}, {}}, []int{1, 2}},
		{"a loop in a loop", [][]int32{{1}, {2, 4}, {3}, {2, 1}, {}}, []int{1, 2, 3}},
		{"two loops, and what lies between", [][]int32{{1}, {1, 2}, {3}, {4}, {3, 5}, {}}, []int{1, 3, 4}},
		{"a loop with two ways in", [][]int32{{1, 2}, {2}, {1, 3}, {}}, []int{1, 2}},
		{"a loop that nothing leads to", [][]int32{{2}, {1}, {}}, []int{}},
	} {
		f := Func{Name: "main.f"}
		for _, next := range tc.next {
			term := Term{Kind: TermReturn}
			switch len(next) {
			case 1:
				term = Term{Kind: TermGoto, Then: next[0]}
			case 2:
				term = Term{Kind: TermBranch, Then: next[0], Else: next[1]}
			}
			f.Blocks = append(f.Blocks, Block{Stmts: []Stmt{}, Term: term})
		}
		got := []int{}
		for i, in := range InLoops(f) {
			if in {
				got = append(got, i)
			}
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: blocks %v lie in loops, want %v", tc.what, got, tc.want)
		}
	}
}
