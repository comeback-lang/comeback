package mir

import (
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/types"
)

// The functions of the program `lenders` builds.
const (
	lentReset   = 0
	lentLiteral = 1
	lentMain    = 2
)

// lenders returns a program built by hand, with the type `any`:
//
//	func main.reset(s inout any)      reads nothing and writes nothing
//	func main.reset.func1(s any)      a function literal of reset that captured s
//	func main.main()                  lends an int for writing as an `any`
//
// The locals of reset: _0 s, _1 a borrow of s, _2 an `any` of its own, _3 an int.
// The locals of main: _0 x, _1 the `any` that is lent x, _2 a borrow of _1, _3 an int.
func lenders() (Program, types.Type) {
	table := types.New()
	any := table.Interface([]types.IMethod{}, []types.Type{})
	spare := Stmt{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(3), A: Int(0)}
	reset := Func{
		Name:   "main.reset",
		Params: []int32{0},
		Locals: []Local{
			{Kind: LocalParam, Name: "s", Type: any, Ref: true, Dependent: true},
			{Kind: LocalTemp, Type: any, Ref: true, Dependent: true},
			{Kind: LocalVar, Name: "mine", Type: any},
			{Kind: LocalTemp, Type: types.Int},
		},
		Blocks: []Block{{
			Stmts: []Stmt{
				{Kind: StmtAssign, Rv: RvInterface, Dest: LocalPlace(2), A: Int(7)},
				{Kind: StmtBorrow, Dest: LocalPlace(1), Base: LocalPlace(0), Mut: true},
				spare,
				spare,
			},
			Term: Term{Kind: TermReturn},
		}},
	}
	literal := Func{
		Name:     "main.reset.func1",
		Params:   []int32{0},
		Captures: 1,
		Locals: []Local{
			{Kind: LocalParam, Name: "s", Type: any, Ref: true, Dependent: true},
			{Kind: LocalTemp, Type: any, Ref: true, Dependent: true},
			{Kind: LocalTemp, Type: any},
			{Kind: LocalTemp, Type: types.Int},
		},
		Blocks: []Block{{
			Stmts: []Stmt{spare},
			Term:  Term{Kind: TermReturn},
		}},
	}
	main := Func{
		Name: "main.main",
		Locals: []Local{
			{Kind: LocalVar, Name: "x", Type: types.Int},
			{Kind: LocalTemp, Type: any, Dependent: true},
			{Kind: LocalTemp, Type: any, Ref: true, Dependent: true},
			{Kind: LocalTemp, Type: types.Int},
		},
		Blocks: []Block{
			{
				Stmts: []Stmt{
					{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(0), A: Int(1)},
					{Kind: StmtAssign, Rv: RvInterface, Dest: LocalPlace(1), A: Copy(LocalPlace(0), types.Int), Flag: true, Mut: true},
					{Kind: StmtBorrow, Dest: LocalPlace(2), Base: LocalPlace(1), Mut: true},
					spare,
				},
				Term: Term{Kind: TermCall, Func: lentReset, Args: []Arg{{Value: Copy(LocalPlace(1), any), Pass: PassInout}}, Dests: []Place{}, Then: 1},
			},
			{Stmts: []Stmt{}, Term: Term{Kind: TermReturn}},
		},
	}
	return Program{Types: table, File: source.New("lenders.cb", ""), Funcs: []Func{reset, literal, main}, Globals: []Global{}, Start: []int32{}, Main: lentMain}, any
}

func TestLendersVerifies(t *testing.T) {
	p, _ := lenders()
	if problems := Verify(p); len(problems) != 0 {
		t.Fatalf("the program as it is: %q", problems)
	}
}

// TestLentInterfaceIsNeverReplaced breaks the program of lenders in one way at a time.
// Each stores a whole value in an interface value that only lends what it holds: the
// caller's variable is of another type, and the store would free what the caller owns.
// The checker reports such a program; the verifier must name each from MIR alone.
func TestLentInterfaceIsNeverReplaced(t *testing.T) {
	_, any := lenders()
	whole := func(local int32) Stmt {
		return Stmt{Kind: StmtAssign, Rv: RvInterface, Dest: LocalPlace(local), A: Int(2)}
	}
	// put replaces one of the last two statements of the first block of a function.
	put := func(f int, at int, s Stmt) func(p *Program) {
		return func(p *Program) {
			stmts := p.Funcs[f].Blocks[0].Stmts
			stmts[len(stmts)-2+at] = s
		}
	}
	parameter := "main.reset, the parameters: a whole value is stored through _0, an interface value that lends what the caller's value holds"
	cases := []struct {
		name  string
		harm  func(p *Program)
		wants string
	}{
		{"an assignment to the parameter", put(lentReset, 0, whole(0)), parameter},
		{"an assignment through a borrow of the parameter", put(lentReset, 0, whole(1)), parameter},
		{"an exchange with the parameter", put(lentReset, 0, Stmt{Kind: StmtSwap, Dest: LocalPlace(0), Base: LocalPlace(2)}), parameter},
		{"an exchange through a borrow of the parameter", put(lentReset, 0, Stmt{Kind: StmtSwap, Dest: LocalPlace(2), Base: LocalPlace(1)}), parameter},
		{"the old value of the parameter freed", put(lentReset, 0, Stmt{Kind: StmtDrop, Base: LocalPlace(0)}), parameter},
		{"an assignment by a function literal that captured the parameter", func(p *Program) {
			p.Funcs[lentLiteral].Blocks[0].Stmts[0] = whole(0)
			f := &p.Funcs[lentReset]
			f.Blocks = append(f.Blocks, Block{Stmts: []Stmt{}, Term: Term{Kind: TermReturn}})
			f.Blocks[0].Term = Term{Kind: TermCall, Func: lentLiteral, Args: []Arg{{Value: Copy(LocalPlace(0), any), Pass: PassInout}}, Dests: []Place{}, Then: 1}
		}, parameter},
		{"an assignment through a borrow of an interface value that is lent", put(lentMain, 1, whole(2)),
			"a whole value is stored through _2, which stands for _1, an interface value that lends what another value holds"},
		{"an assignment by a function literal that captured an interface value that is lent", func(p *Program) {
			p.Funcs[lentLiteral].Blocks[0].Stmts[0] = whole(0)
			p.Funcs[lentMain].Blocks[0].Term.Func = lentLiteral
		}, "a whole value is stored by main.reset.func1 through _1, an interface value that lends what another value holds"},
	}
	for _, c := range cases {
		p, _ := lenders()
		c.harm(&p)
		problems := Verify(p)
		found := false
		for _, problem := range problems {
			found = found || strings.Contains(problem, c.wants)
		}
		if !found {
			t.Errorf("%s: the verifier says %q, want %q", c.name, problems, c.wants)
		}
	}
}
