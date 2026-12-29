package mir

import (
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/types"
)

// lendsPage returns a program built by hand that lends a value which owns a slice:
//
//	type Page struct { rows []int; n int; hook mutating func() }
//
//	func main.look(p lent Page) int
//	    _1 = 1
//	func main.hand(p Page)          owns p
//	    q = call main.look(lend p)
//	func main.main()
func lendsPage() Program {
	table := types.New()
	hook := table.Func([]types.Type{}, []types.Mode{}, []bool{}, true, table.Tuple([]types.Type{}))
	page := table.Struct([]types.Field{{Name: "rows", Type: table.Slice(types.Int)}, {Name: "n", Type: types.Int}, {Name: "hook", Type: hook}})
	look := Func{
		Name:    "main.look",
		Params:  []int32{0},
		Results: []int32{1},
		Locals:  []Local{{Kind: LocalParam, Name: "p", Type: page, Dependent: true}, {Kind: LocalResult, Type: types.Int}},
		Blocks: []Block{{
			Stmts: []Stmt{{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(1), A: Int(1)}},
			Term:  Term{Kind: TermReturn},
		}},
	}
	hand := Func{
		Name:   "main.hand",
		Params: []int32{0},
		Locals: []Local{{Kind: LocalParam, Name: "p", Type: page}, {Kind: LocalVar, Name: "q", Type: types.Int}},
		Blocks: []Block{
			{
				Stmts: []Stmt{},
				Term:  Term{Kind: TermCall, Func: 0, Args: []Arg{{Value: Copy(LocalPlace(0), page), Pass: PassLend}}, Dests: []Place{LocalPlace(1)}, Then: 1},
			},
			{Stmts: []Stmt{{Kind: StmtDrop, Base: LocalPlace(0)}}, Term: Term{Kind: TermReturn}},
		},
	}
	main := Func{Name: "main.main", Locals: []Local{}, Blocks: []Block{{Stmts: []Stmt{}, Term: Term{Kind: TermReturn}}}}
	return Program{Types: table, File: source.New("lending.cb", ""), Funcs: []Func{look, hand, main}, Globals: []Global{}, Start: []int32{}, Main: 2}
}

// TestVerifyHoldsWhatIsLentToWhatItWas breaks the program of lendsPage in one way at a time. A function reads
// a large value that it is lent where it lies: a store in it would change the value of whoever calls, and a
// result that goes there would change what the function still reads.
func TestVerifyHoldsWhatIsLentToWhatItWas(t *testing.T) {
	if problems := Verify(lendsPage()); len(problems) != 0 {
		t.Fatalf("the program as it is: %q", problems)
	}
	n, hook := Field(LocalPlace(0), 1), Field(LocalPlace(0), 2)
	for _, tc := range []struct {
		what  string
		wreck func(p Program) Program
		want  string // in one of the problems, or nothing where there is none
	}{
		{"a field is stored", func(p Program) Program {
			p.Funcs[0].Blocks[0].Stmts = append(p.Funcs[0].Blocks[0].Stmts, Stmt{Kind: StmtAssign, Rv: RvUse, Dest: n, A: Int(2)})
			return p
		}, "_0, which is only lent, is given another value"},
		{"a field is borrowed to be written", func(p Program) Program {
			p.Funcs[0].Locals = append(p.Funcs[0].Locals, Local{Kind: LocalVar, Name: "m", Type: types.Int, Ref: true})
			p.Funcs[0].Blocks[0].Stmts = append(p.Funcs[0].Blocks[0].Stmts, Stmt{Kind: StmtBorrow, Dest: LocalPlace(2), Base: n, Mut: true})
			return p
		}, "_0, which is only lent, is given another value"},
		{"a function in it is exchanged", func(p Program) Program {
			p.Funcs[0].Blocks[0].Stmts = append(p.Funcs[0].Blocks[0].Stmts, Stmt{Kind: StmtAssign, Rv: RvUse, Dest: hook, A: Zero(p.Types.Field(p.Funcs[0].Locals[0].Type, 2).Type)})
			return p
		}, "_0, which is only lent, is given another value"},
		{"a function in it is called", func(p Program) Program {
			of := p.Types.Field(p.Funcs[0].Locals[0].Type, 2).Type
			p.Funcs[0].Blocks[0].Term = Term{Kind: TermCallValue, A: Copy(hook, of), Args: []Arg{}, Dests: []Place{}, Then: 1}
			p.Funcs[0].Blocks = append(p.Funcs[0].Blocks, Block{Stmts: []Stmt{}, Term: Term{Kind: TermReturn}})
			return p
		}, ""},
		{"a result goes to what is lent", func(p Program) Program {
			p.Funcs[1].Blocks[0].Term.Dests = []Place{n}
			return p
		}, "a result of main.look goes to a place that the call lends"},
	} {
		found := ""
		for _, problem := range Verify(tc.wreck(lendsPage())) {
			if tc.want == "" && strings.Contains(problem, "only lent") || tc.want != "" && strings.Contains(problem, tc.want) {
				found = problem
			}
		}
		if (found == "") != (tc.want == "") {
			t.Errorf("%s: found %q, want %q in one of: %q", tc.what, found, tc.want, Verify(tc.wreck(lendsPage())))
		}
	}
}
