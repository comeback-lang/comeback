package mir

import (
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/types"
)

// The locals of main.main in the program that `gathering` builds.
const (
	gaA     = 0 // []int
	gaB     = 1 // []int
	gaArray = 2 // the two of them beside each other, lent
	gaAll   = 3 // a window of the array
	gaN     = 4 // int
	gaOwned = 5 // [2][]int
)

// The statements of its first block that the tests change.
const (
	gaBuild = 2
	gaSpare = 4
)

// gathering returns a program that lends two slices to a `...` parameter:
//
//	func main.count(lists ...[]int)
//	func main.main() {
//		a, b := make([]int, 1), make([]int, 1)
//		count(a, b)
//	}
func gathering() Program {
	table := types.New()
	ints := table.Slice(types.Int)
	pair := table.Array(ints, 2)
	lists := table.Slice(ints)
	count := Func{
		Name:   "main.count",
		Params: []int32{0},
		Locals: []Local{{Kind: LocalParam, Name: "lists", Type: lists, Dependent: true, ReadOnly: true}},
		Blocks: []Block{{Term: Term{Kind: TermReturn}}},
	}
	main := Func{
		Name: "main.main",
		Locals: []Local{
			{Kind: LocalVar, Name: "a", Type: ints},
			{Kind: LocalVar, Name: "b", Type: ints},
			{Kind: LocalTemp, Type: pair, Dependent: true, Pinned: true},
			{Kind: LocalTemp, Type: lists, Dependent: true},
			{Kind: LocalTemp, Type: types.Int},
			{Kind: LocalTemp, Type: pair},
		},
		Blocks: []Block{
			{
				Stmts: []Stmt{
					{Kind: StmtAssign, Rv: RvMakeSlice, Dest: LocalPlace(gaA), A: Int(1), B: Int(1)},
					{Kind: StmtAssign, Rv: RvMakeSlice, Dest: LocalPlace(gaB), A: Int(1), B: Int(1)},
					{Kind: StmtAssign, Rv: RvBuild, Dest: LocalPlace(gaArray), Args: []Operand{Copy(LocalPlace(gaA), ints), Copy(LocalPlace(gaB), ints)}},
					{Kind: StmtAssign, Rv: RvWindow, Dest: LocalPlace(gaAll), Base: LocalPlace(gaArray), A: Int(0), B: Int(2)},
					{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(gaN), A: Int(0)},
				},
				Term: Term{Kind: TermCall, Func: 0, Args: []Arg{{Value: Copy(LocalPlace(gaAll), lists), Pass: PassLend}}, Then: 1},
			},
			{
				Stmts: []Stmt{
					{Kind: StmtDrop, Base: LocalPlace(gaB)},
					{Kind: StmtDrop, Base: LocalPlace(gaA)},
					{Kind: StmtEnd, Locals: []int32{gaB, gaA}},
				},
				Term: Term{Kind: TermReturn},
			},
		},
	}
	return Program{Types: table, File: source.New("gathering.cb", ""), Funcs: []Func{count, main}, Globals: []Global{}, Start: []int32{}, Main: 1}
}

// TestCopiesBesideEachOther does the same with two strings. A string is copied, and the array has the
// bits of each copy and no count of its own: the one that a local holds stays until the call is made.
func TestCopiesBesideEachOther(t *testing.T) {
	text := func() Program {
		p := gathering()
		T, main := &p.Types, &p.Funcs[1]
		for i, l := range map[int]types.Type{gaA: types.String, gaB: types.String, gaArray: T.Array(types.String, 2), gaAll: T.Slice(types.String), gaOwned: T.Array(types.String, 2)} {
			main.Locals[i].Type = l
		}
		p.Funcs[0].Locals[0].Type = main.Locals[gaAll].Type
		stmts := main.Blocks[0].Stmts
		for i, local := range []int32{gaA, gaB} {
			stmts[i] = Stmt{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(local), A: Zero(types.String)}
			stmts[gaBuild].Args[i].Type = types.String
		}
		main.Blocks[0].Term.Args[0].Value.Type = main.Locals[gaAll].Type
		return p
	}
	says := func(p Program) string {
		return strings.Join(append(append(Verify(p), VerifyBorrows(p)...), VerifyFrees(p)...), "\n")
	}
	if problems := says(text()); problems != "" {
		t.Fatalf("the program as it is: %q", problems)
	}
	p := text()
	p.Funcs[1].Blocks[0].Stmts[gaSpare] = Stmt{Kind: StmtDrop, Base: LocalPlace(gaB)}
	if problems := says(p); !strings.Contains(problems, "_3 is used after what it borrows was changed, moved or freed in b0 statement 4") {
		t.Errorf("a string that is freed before the call: the passes say %q", problems)
	}
}

// TestValuesBesideEachOther hands the passes an array of values that are lent, with each mistake
// that they exist to find: in how the array is made, and in what becomes of a value while the array
// has its bits.
func TestValuesBesideEachOther(t *testing.T) {
	says := func(p Program) []string {
		return append(append(Verify(p), VerifyBorrows(p)...), VerifyFrees(p)...)
	}
	if problems := says(gathering()); len(problems) != 0 {
		t.Fatalf("the program as it is: %q", problems)
	}
	built := func(p *Program) *Stmt { return &p.Funcs[1].Blocks[0].Stmts[gaBuild] }
	spare := func(p *Program) *Stmt { return &p.Funcs[1].Blocks[0].Stmts[gaSpare] }
	ints := func(p *Program) types.Type { return p.Funcs[1].Locals[gaA].Type }
	const changed = "_3 is used after what it borrows was changed, moved or freed in b0 statement 4"
	for _, c := range []struct {
		name  string
		harm  func(p *Program)
		wants string
	}{
		{"an array that owns what it is built of", func(p *Program) {
			built(p).Dest = LocalPlace(gaOwned)
		}, "is built from values that are lent, and not in a dependent local with an end"},
		{"an array without an end", func(p *Program) {
			p.Funcs[1].Locals[gaArray].Pinned = false
		}, "is built from values that are lent, and not in a dependent local with an end"},
		{"a value too few", func(p *Program) {
			built(p).Args = built(p).Args[:1]
		}, "is built from 1 values, or as one of several alternatives"},
		{"an array with an alternative", func(p *Program) {
			built(p).Alt = 1
		}, "is built from 2 values, or as one of several alternatives"},
		{"a value that is moved", func(p *Program) {
			built(p).Args[1] = Move(LocalPlace(gaB), ints(p))
		}, "is not lent"},
		{"a value of another type", func(p *Program) {
			built(p).Args[1] = Int(1)
		}, "is built from a value of type int"},
		{"an element that is built of the array", func(p *Program) {
			built(p).Args[1] = Copy(IndexConst(LocalPlace(gaArray), 0), ints(p))
		}, "is built from a part of the place it is assigned to"},
		{"a value freed before the call", func(p *Program) {
			*spare(p) = Stmt{Kind: StmtDrop, Base: LocalPlace(gaB)}
		}, changed},
		{"a value moved before the call", func(p *Program) {
			*spare(p) = Stmt{Kind: StmtAssign, Rv: RvUse, Dest: IndexConst(LocalPlace(gaOwned), 0), A: Move(LocalPlace(gaA), ints(p))}
		}, changed},
		{"a value grown before the call", func(p *Program) {
			*spare(p) = Stmt{Kind: StmtAssign, Rv: RvGrow, Dest: LocalPlace(gaA), A: Move(LocalPlace(gaA), ints(p)), B: Int(1)}
		}, changed},
		{"an array that ends before the call", func(p *Program) {
			*spare(p) = Stmt{Kind: StmtEnd, Locals: []int32{gaArray}}
		}, changed},
		{"an array that is given other values before the call", func(p *Program) {
			*spare(p) = Stmt{Kind: StmtAssign, Rv: RvBuild, Dest: LocalPlace(gaArray), Args: []Operand{Copy(LocalPlace(gaB), ints(p)), Copy(LocalPlace(gaB), ints(p))}}
		}, changed},
		{"an array that is freed", func(p *Program) {
			*spare(p) = Stmt{Kind: StmtDrop, Base: LocalPlace(gaArray)}
		}, "b0 statement 4"},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := gathering()
			c.harm(&p)
			problems := says(p)
			if !strings.Contains(strings.Join(problems, "\n"), c.wants) {
				t.Errorf("the passes say %q, and nothing with %q", problems, c.wants)
			}
		})
	}
}
