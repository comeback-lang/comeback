package mir

import (
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/types"
)

// TestBorrowedLocalsAreGivenAPlace hands the verifier programs that use a local which stands for a
// place, or holds the bits of one. In the first ones it was given a place on every way to its use. In
// the others it was not on some way, and the program would follow whatever the register held.
func TestBorrowedLocalsAreGivenAPlace(t *testing.T) {
	part := Stmt{Kind: StmtBorrow, Dest: LocalPlace(stE), Base: Field(LocalPlace(1), 1), Mut: true} // `&box.n`
	window := Stmt{Kind: StmtAssign, Rv: RvWindow, Dest: LocalPlace(stW), Base: LocalPlace(stNums), A: Int(0), B: Int(1)}
	read := Stmt{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(stN), A: Copy(LocalPlace(stE), types.Int)}
	store := Stmt{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(stE), A: Int(1)}
	over := Stmt{Kind: StmtEnd, Locals: []int32{stE}}
	length := func(p Program) Stmt {
		return Stmt{Kind: StmtAssign, Rv: RvLen, Dest: LocalPlace(stN), A: Copy(LocalPlace(stW), p.Funcs[stMain].Locals[stNums].Type)}
	}
	straight := func(stmts ...Stmt) func(p Program) []Block {
		return func(p Program) []Block {
			return []Block{{Stmts: stmts, Term: Term{Kind: TermReturn}}}
		}
	}
	// ways has a block for each side of a branch, and one where they meet.
	ways := func(then []Stmt, other []Stmt, after ...Stmt) func(p Program) []Block {
		return func(p Program) []Block {
			return []Block{
				{Term: Term{Kind: TermBranch, A: Copy(LocalPlace(stCond), types.Bool), Then: 1, Else: 2}},
				{Stmts: then, Term: Term{Kind: TermGoto, Then: 3}},
				{Stmts: other, Term: Term{Kind: TermGoto, Then: 3}},
				{Stmts: after, Term: Term{Kind: TermReturn}},
			}
		}
	}
	// found looks for an entry of the map, and uses it where one was found, or where none was.
	found := func(there bool) func(p Program) []Block {
		return func(p Program) []Block {
			use := Stmt{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(stN), A: Copy(LocalPlace(stValue), types.Int)}
			blocks := []Block{
				{Term: Term{Kind: TermFind, A: Copy(LocalPlace(stMap), p.Funcs[stMain].Locals[stMap].Type), X: Int(1), Dests: []Place{LocalPlace(stValue)}, Then: 1, Else: 2}},
				{Term: Term{Kind: TermReturn}},
				{Term: Term{Kind: TermReturn}},
			}
			at := 2
			if there {
				at = 1
			}
			blocks[at].Stmts = []Stmt{use}
			return blocks
		}
	}
	missing := "borrows, and is used where it was given nothing to borrow"
	cases := []struct {
		name   string
		blocks func(p Program) []Block
		wants  string
	}{
		{"read after it was borrowed", straight(part, read), ""},
		{"written through after it was borrowed", straight(part, store), ""},
		{"borrowed on both sides", ways([]Stmt{part}, []Stmt{part}, read), ""},
		{"borrowed again after its storage ended", straight(part, over, part, read), ""},
		{"a window that was cut", func(p Program) []Block { return straight(window, length(p))(p) }, ""},
		{"an entry that was found", found(true), ""},
		{"read before it was borrowed", straight(read), "_6 " + missing},
		{"written through before it was borrowed", straight(store), "_6 " + missing},
		{"borrowed after its use", straight(store, part), "_6 " + missing},
		{"borrowed on one side", ways([]Stmt{part}, []Stmt{}, read), "_6 " + missing},
		{"read after its storage ended", straight(part, over, read), "_6 " + missing},
		{"a window that was not cut", func(p Program) []Block { return straight(length(p))(p) }, "_4 " + missing},
		{"an entry that was not found", found(false), "_11 " + missing},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			p := lent([]Block{})
			p.Funcs[stMain].Blocks = tt.blocks(p)
			said := []string{}
			for _, problem := range Verify(p) {
				if strings.Contains(problem, missing) {
					said = append(said, problem)
				} else if tt.wants == "" {
					t.Errorf("the verifier says of a right program: %s", problem)
				}
			}
			switch {
			case tt.wants == "" && len(said) > 0:
				t.Errorf("the verifier says of a right program: %v", said)
			case tt.wants != "" && (len(said) != 1 || !strings.Contains(said[0], tt.wants)):
				t.Errorf("the verifier says %v, want one problem with %q", said, tt.wants)
			}
		})
	}
}
