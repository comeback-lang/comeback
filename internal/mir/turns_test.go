package mir

import (
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/types"
)

// TestDeferredFunctionValueOfATurn: a function value that borrows, lent to a deferred call, is
// found where a later turn of a loop may write another place over what it holds, which an index and
// a borrow of the turn count as, whatever they are given.
func TestDeferredFunctionValueOfATurn(t *testing.T) {
	table := types.New()
	ints := table.Slice(types.Int)
	sig := table.Func([]types.Type{}, []types.Mode{}, []bool{}, false, table.Tuple([]types.Type{}))
	const (
		calls = 0 // the deferred calls
		xs    = 1 // the elements
		i     = 2 // the turn
		index = 3 // the index, copied from the turn
		made  = 4 // the function value
		say   = 5 // the variable that has it
		row   = 6 // a borrow of an element
		other = 7 // a variable that keeps its value
		more  = 8 // whether another turn follows
	)
	// round returns main: a loop whose body is the block 1.
	round := func(held Place, body ...Stmt) Func {
		stmts := append([]Stmt{}, body...)
		stmts = append(stmts,
			Stmt{Kind: StmtAssign, Rv: RvClosure, Dest: LocalPlace(made), Func: 1, Args: []Operand{Copy(held, types.Int)}, Passes: []PassKind{PassRef}},
			Stmt{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(say), A: Copy(LocalPlace(made), sig)},
			Stmt{Kind: StmtAssign, Rv: RvDefer, Dest: LocalPlace(calls), Func: 2, Args: []Operand{Copy(LocalPlace(say), sig)}, Passes: []PassKind{PassLend}, Flag: true},
			Stmt{Kind: StmtAssign, Rv: RvBinary, Op: OpAdd, Dest: LocalPlace(i), A: Copy(LocalPlace(i), types.Int), B: Int(1)})
		return Func{Name: "main.main",
			Locals: []Local{
				{Kind: LocalTemp, Type: types.Int, Dependent: true}, {Kind: LocalVar, Name: "xs", Type: ints}, {Kind: LocalVar, Name: "i", Type: types.Int},
				{Kind: LocalTemp, Type: types.Int}, {Kind: LocalTemp, Type: sig, Dependent: true}, {Kind: LocalVar, Name: "say", Type: sig, Dependent: true},
				{Kind: LocalVar, Name: "row", Type: types.Int, Ref: true, Dependent: true}, {Kind: LocalVar, Name: "other", Type: types.Int},
				{Kind: LocalVar, Name: "more", Type: types.Bool},
			},
			Blocks: []Block{
				{Stmts: []Stmt{{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(i), A: Int(0)}}, Term: Term{Kind: TermGoto, Then: 1}},
				{Stmts: stmts, Term: Term{Kind: TermGoto, Then: 1}},
			}}
	}
	copied := func(from int32) Stmt {
		return Stmt{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(index), A: Copy(LocalPlace(from), types.Int)}
	}
	borrowed := func(p Place) Stmt { return Stmt{Kind: StmtBorrow, Dest: LocalPlace(row), Base: p} }
	once := round(Index(LocalPlace(xs), index), copied(i))
	once.Blocks[1].Term.Then = 2
	once.Blocks = append(once.Blocks, Block{Term: Term{Kind: TermReturn}})
	before := round(LocalPlace(row))
	before.Blocks[0].Stmts = append(before.Blocks[0].Stmts, borrowed(IndexConst(LocalPlace(xs), 0)))
	behind := before
	behind.Blocks = append([]Block{}, before.Blocks...)
	behind.Blocks = append(behind.Blocks, Block{Stmts: []Stmt{borrowed(Index(LocalPlace(xs), i))}, Term: Term{Kind: TermReturn}})
	behind.Blocks[1].Term = Term{Kind: TermBranch, A: Copy(LocalPlace(more), types.Bool), Then: 1, Else: 2}
	cases := []struct {
		name  string
		f     Func
		wrong bool
	}{
		{"the element of the turn", round(Index(LocalPlace(xs), index), copied(i)), true},
		{"a borrow that every turn makes of its element", round(LocalPlace(row), copied(i), borrowed(Index(LocalPlace(xs), index))), true},
		{"one element in every turn", round(IndexConst(LocalPlace(xs), 0), copied(i)), false},
		{"the element of a variable that keeps its value", round(Index(LocalPlace(xs), other)), true},
		{"a borrow of one element that every turn makes", round(LocalPlace(row), borrowed(IndexConst(LocalPlace(xs), 0))), true},
		{"a borrow made before the loop", before, false},
		{"a temporary that every turn fills", round(LocalPlace(index), copied(i)), true},
		{"the borrow made anew behind the loop", behind, false},
		{"a variable that every turn changes", round(LocalPlace(other), Stmt{Kind: StmtAssign, Rv: RvBinary, Op: OpAdd, Dest: LocalPlace(other), A: Copy(LocalPlace(other), types.Int), B: Int(1)}), false},
		{"no loop", once, false},
	}
	for _, c := range cases {
		v := verifier{p: Program{Types: table}, f: c.f, problems: []string{}}
		v.turns()
		found := strings.Contains(strings.Join(v.problems, "\n"), "a deferred call is lent a function value in _5, and what that holds may be written over before the call runs")
		if found != c.wrong || len(v.problems) > 1 {
			t.Errorf("%s: the verifier says %q", c.name, v.problems)
		}
	}
}

// TestAgreed asks which two statements of the function around a loop the body of the loop has compared: a call that
// the body puts off with a borrow that the same body led on, and only where the body does not say that the call undoes it.
func TestAgreed(t *testing.T) {
	p := Program{Funcs: []Func{{}, {Loop: true, Undone: []int32{1}}, {Loop: true}}}
	call, other := Said{Body: 1, Slot: -1}, Said{Body: 2, Slot: -1}
	for _, c := range []struct {
		name string
		a, b Said
		want bool
	}{
		{"a call and a borrow of one body", call, Said{Body: 1, Slot: 0}, true},
		{"a borrow and a call of one body", Said{Body: 1, Slot: 0}, call, true},
		{"a borrow that the calls undo", call, Said{Body: 1, Slot: 1}, false},
		{"a call of one body and a borrow of another", call, Said{Body: 2, Slot: 0}, false},
		{"a call of another body, which undoes nothing", other, Said{Body: 1, Slot: 0}, false},
		{"two calls of one body", other, other, false},
		{"two borrows of one body", Said{Body: 2, Slot: 0}, Said{Body: 2, Slot: 1}, false},
	} {
		if got := p.Agreed(c.a, c.b); got != c.want {
			t.Errorf("%s: Agreed is %v, and should be %v", c.name, got, c.want)
		}
	}
}
