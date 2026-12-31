package mir

import (
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/constant"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/types"
)

// Types of the program `owners` builds.
type ownerTypes struct {
	ints  types.Type // []int
	grid  types.Type // [][]int
	box   types.Type // struct { items []int }
	opt   types.Type // []int?
	ptr   types.Type // *[]int
	table types.Type // map[string][]int
}

// The locals of main.main in the program `owners` builds.
const (
	ownA      = 0 // []int, an owner
	ownB      = 1 // []int, an owner
	ownBox    = 2 // struct { items []int }
	ownRef    = 3 // stands for box, lent for writing
	ownWindow = 4 // a window of a, for reading
	ownOpt    = 5 // []int?
	ownInt    = 6
	ownC      = 7  // []int, an owner
	ownD      = 8  // []int, an owner
	ownGrid   = 9  // [][]int
	ownPtr    = 10 // *[]int
	ownTable  = 11 // map[string][]int
	ownE      = 12 // []int, an owner
	ownF      = 13 // []int, an owner
	ownOther  = 14 // struct { items []int }
)

// The statements of main.main, block 0.
const (
	stmtStore  = 9  // box.items = move b
	stmtBorrow = 10 // ref = &mut box
	stmtWrite  = 11 // ref.items = move f
	stmtWindow = 12 // window = a[0:1]
	stmtBuild  = 14 // opt = some(move c)
	stmtNew    = 15 // ptr = new(move e)
	stmtSpare  = 16 // n = 0, for a test to put a statement in place of
)

// owners returns a program built by hand that keeps every rule on who owns what, with
// its types:
//
//	var main.total int
//	var main.names struct { items []int }
//	func main.keep(s sink []int, r Box, w inout Box, n int)   stores s through w
//	func main.main()      owners, a borrow, a window, a move into each kind of place
//	func main.init()      gives the package variables their values
func owners() (Program, ownerTypes) {
	table := types.New()
	ot := ownerTypes{ints: table.Slice(types.Int)}
	ot.grid = table.Slice(ot.ints)
	ot.box = table.Struct([]types.Field{{Name: "items", Type: ot.ints}})
	ot.opt = table.Optional(ot.ints)
	ot.ptr = table.Pointer(ot.ints)
	ot.table = table.Map(types.String, ot.ints)
	keep := Func{
		Name:   "main.keep",
		Params: []int32{0, 1, 2, 3},
		Locals: []Local{
			{Kind: LocalParam, Name: "s", Type: ot.ints},
			{Kind: LocalParam, Name: "r", Type: ot.box, Dependent: true},
			{Kind: LocalParam, Name: "w", Type: ot.box, Ref: true, Dependent: true},
			{Kind: LocalParam, Name: "n", Type: types.Int},
		},
		Blocks: []Block{{
			Stmts: []Stmt{
				{Kind: StmtAssign, Rv: RvUse, Dest: Field(LocalPlace(2), 0), A: Move(LocalPlace(0), ot.ints)},
			},
			Term: Term{Kind: TermReturn},
		}},
	}
	make2 := func(local int32) Stmt {
		return Stmt{Kind: StmtAssign, Rv: RvMakeSlice, Dest: LocalPlace(local), A: Int(2), B: Int(2)}
	}
	main := Func{
		Name: "main.main",
		Locals: []Local{
			{Kind: LocalVar, Name: "a", Type: ot.ints},
			{Kind: LocalVar, Name: "b", Type: ot.ints},
			{Kind: LocalVar, Name: "box", Type: ot.box},
			{Kind: LocalTemp, Type: ot.box, Ref: true, Dependent: true},
			{Kind: LocalTemp, Type: ot.ints, Dependent: true},
			{Kind: LocalTemp, Type: ot.opt},
			{Kind: LocalTemp, Type: types.Int},
			{Kind: LocalVar, Name: "c", Type: ot.ints},
			{Kind: LocalVar, Name: "d", Type: ot.ints},
			{Kind: LocalVar, Name: "grid", Type: ot.grid},
			{Kind: LocalTemp, Type: ot.ptr},
			{Kind: LocalVar, Name: "table", Type: ot.table},
			{Kind: LocalVar, Name: "e", Type: ot.ints},
			{Kind: LocalVar, Name: "f", Type: ot.ints},
			{Kind: LocalVar, Name: "other", Type: ot.box},
		},
		Blocks: []Block{
			{
				Stmts: []Stmt{
					make2(ownA),
					make2(ownB),
					make2(ownC),
					make2(ownD),
					make2(ownE),
					make2(ownF),
					make2(ownGrid),
					{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(ownTable), A: Zero(ot.table)},
					{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(ownOther), A: Zero(ot.box)},
					{Kind: StmtAssign, Rv: RvUse, Dest: Field(LocalPlace(ownBox), 0), A: Move(LocalPlace(ownB), ot.ints)},
					{Kind: StmtBorrow, Dest: LocalPlace(ownRef), Base: LocalPlace(ownBox), Mut: true},
					{Kind: StmtAssign, Rv: RvUse, Dest: Field(LocalPlace(ownRef), 0), A: Move(LocalPlace(ownF), ot.ints)},
					{Kind: StmtAssign, Rv: RvWindow, Dest: LocalPlace(ownWindow), Base: LocalPlace(ownA), A: Int(0), B: Int(1)},
					{Kind: StmtAssign, Rv: RvLen, Dest: LocalPlace(ownInt), A: Copy(LocalPlace(ownWindow), ot.ints)},
					{Kind: StmtAssign, Rv: RvBuild, Dest: LocalPlace(ownOpt), Alt: AltPresent, Args: []Operand{Move(LocalPlace(ownC), ot.ints)}},
					{Kind: StmtAssign, Rv: RvNew, Dest: LocalPlace(ownPtr), A: Move(LocalPlace(ownE), ot.ints)},
					{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(ownInt), A: Int(0)},
				},
				Term: Term{Kind: TermCall, Func: 0, Args: []Arg{
					{Value: Move(LocalPlace(ownD), ot.ints), Pass: PassMove},
					{Value: Copy(LocalPlace(ownOther), ot.box), Pass: PassLend},
					{Value: Copy(LocalPlace(ownBox), ot.box), Pass: PassInout},
					{Value: Int(1), Pass: PassCopy},
				}, Dests: []Place{}, Then: 1},
			},
			{Stmts: []Stmt{}, Term: Term{Kind: TermReturn}},
		},
	}
	start := Func{
		Name: "main.init",
		Blocks: []Block{{
			Stmts: []Stmt{
				{Kind: StmtAssign, Rv: RvUse, Dest: GlobalPlace(0), A: Int(1)},
				{Kind: StmtAssign, Rv: RvUse, Dest: GlobalPlace(1), A: Zero(ot.box)},
			},
			Term: Term{Kind: TermReturn},
		}},
	}
	globals := []Global{{Name: "main.total", Type: types.Int}, {Name: "main.names", Type: ot.box}}
	return Program{Types: table, File: source.New("owners.cb", ""), Funcs: []Func{keep, main, start}, Globals: globals, Start: []int32{2}, Main: 1}, ot
}

// TestUnwindingBlocks: the blocks a panic comes through are kept apart from the rest
// of the function.
func TestUnwindingBlocks(t *testing.T) {
	// with adds to the program of owners a block that ends a local and goes on
	// unwinding, which the call of main.main unwinds to, and returns its index.
	with := func(p *Program) int32 {
		f := &p.Funcs[1]
		f.Blocks = append(f.Blocks, Block{Stmts: []Stmt{{Kind: StmtEnd, Locals: []int32{ownA}}}, Term: Term{Kind: TermResume}})
		to := int32(len(f.Blocks) - 1)
		f.Blocks[0].Term.Unwind = to
		return to
	}
	p, _ := owners()
	with(&p)
	if problems := Verify(p); len(problems) != 0 {
		t.Fatalf("the program as it is: %q", problems)
	}
	cases := []struct {
		name  string
		harm  func(p *Program, to int32)
		wants string
	}{
		{"a jump into a block a panic comes through", func(p *Program, to int32) {
			p.Funcs[1].Blocks[1].Term = Term{Kind: TermGoto, Then: to}
		}, "a jump into b2, which a panic comes through"},
		{"a block a panic comes through that returns", func(p *Program, to int32) {
			p.Funcs[1].Blocks[to].Term = Term{Kind: TermReturn}
		}, "a block that a panic comes through does more than end locals and go on unwinding"},
		{"a block a panic comes through that assigns", func(p *Program, to int32) {
			p.Funcs[1].Blocks[to].Stmts[0] = Stmt{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(ownInt), A: Int(1)}
		}, "a block that a panic comes through does more than end locals and go on unwinding"},
		{"unwinding that starts nowhere", func(p *Program, to int32) {
			p.Funcs[1].Blocks[1].Term = Term{Kind: TermResume}
		}, "a block that no panic comes through goes on unwinding"},
		{"a block to unwind to for what cannot panic", func(p *Program, to int32) {
			p.Funcs[1].Blocks[0].Term.Unwind = 0
			p.Funcs[1].Blocks[1].Term.Unwind = to
		}, "a terminator that cannot panic has a block to unwind to"},
	}
	for _, c := range cases {
		p, _ := owners()
		c.harm(&p, with(&p))
		t.Run(c.name, func(t *testing.T) {
			named(t, p, c.wants)
		})
	}
}

func TestOwnersVerifies(t *testing.T) {
	p, _ := owners()
	if problems := Verify(p); len(problems) != 0 {
		t.Fatalf("the program as it is: %q", problems)
	}
}

// TestOwnershipRules breaks the program of owners in one way at a time. Each is a
// mistake that would give a value two owners, let a loan outlive what the checker saw
// of it, or write where the program may only read; the verifier must name each.
func TestOwnershipRules(t *testing.T) {
	_, ot := owners()
	// put replaces one statement of main.main.
	put := func(at int, s Stmt) func(p *Program) {
		return func(p *Program) {
			p.Funcs[1].Blocks[0].Stmts[at] = s
		}
	}
	use := func(dest Place, a Operand) Stmt {
		return Stmt{Kind: StmtAssign, Rv: RvUse, Dest: dest, A: a}
	}
	items := Field(LocalPlace(ownBox), 0)
	cases := []struct {
		name  string
		harm  func(p *Program)
		wants string
	}{
		// A value of a move type is never copied where it is stored.
		{"a copy stored in a place", put(stmtStore, use(items, Copy(LocalPlace(ownB), ot.ints))),
			"a value of the move type []int is copied, not moved, where it is stored in a place"},
		{"a copy stored in a value with alternatives", put(stmtBuild, Stmt{Kind: StmtAssign, Rv: RvBuild, Dest: LocalPlace(ownOpt), Alt: AltPresent, Args: []Operand{Copy(LocalPlace(ownC), ot.ints)}}),
			"is copied, not moved, where it is stored in a value with alternatives"},
		{"a copy stored on the heap", put(stmtNew, Stmt{Kind: StmtAssign, Rv: RvNew, Dest: LocalPlace(ownPtr), A: Copy(LocalPlace(ownE), ot.ints)}),
			"is copied, not moved, where it is stored on the heap"},
		{"a copy for a parameter that takes the value over", func(p *Program) {
			p.Funcs[1].Blocks[0].Term.Args[0].Value = Copy(LocalPlace(ownD), ot.ints)
		}, "is copied, not moved, where it is stored in argument 1 of main.keep"},
		{"what a map holds copied out of it", put(stmtSpare, Stmt{Kind: StmtAssign, Rv: RvMapLookup, Dest: LocalPlace(ownOpt), Base: LocalPlace(ownTable), A: Zero(types.String)}),
			"what a map holds is copied out of it"},
		{"a window in a place that owns", put(stmtSpare, Stmt{Kind: StmtAssign, Rv: RvWindow, Dest: LocalPlace(ownB), Base: LocalPlace(ownA), A: Int(0), B: Int(1)}),
			"a window goes to a place that owns what it holds"},
		{"a slice made shorter into another place", put(stmtSpare, Stmt{Kind: StmtAssign, Rv: RvWindow, Dest: LocalPlace(ownB), Base: LocalPlace(ownA), A: Int(0), B: Int(1), Flag: true}),
			"a slice is made shorter into another place than the one that holds it"},
		{"a slice that grows into another place", put(stmtSpare, Stmt{Kind: StmtAssign, Rv: RvGrow, Dest: LocalPlace(ownB), A: Copy(LocalPlace(ownA), ot.ints), B: Int(1)}),
			"a slice grows into another place than the one that holds it"},
		{"elements of a move type added to a slice, and kept where they are", put(stmtSpare, Stmt{Kind: StmtAssign, Rv: RvAppend, Dest: LocalPlace(ownGrid), A: Copy(LocalPlace(ownGrid), ot.grid), B: Copy(LocalPlace(ownGrid), ot.grid)}),
			"elements of the move type []int are added to a slice, and the slice they come from keeps them"},
		{"elements of a copy type added to a slice, and their slice given over", put(stmtSpare, Stmt{Kind: StmtAssign, Rv: RvAppend, Dest: LocalPlace(ownA), A: Copy(LocalPlace(ownA), ot.ints), B: Move(LocalPlace(ownB), ot.ints)}),
			"a value is moved where it is only read to be added to a slice"},
		{"elements added to a slice and taken from a window", func(p *Program) {
			f := &p.Funcs[1]
			f.Locals = append(f.Locals, Local{Kind: LocalTemp, Type: ot.grid, Dependent: true})
			window := LocalPlace(int32(len(f.Locals) - 1))
			f.Blocks[0].Stmts[stmtSpare] = Stmt{Kind: StmtAssign, Rv: RvAppend, Dest: LocalPlace(ownGrid), A: Copy(LocalPlace(ownGrid), ot.grid), B: Move(window, ot.grid)}
		}, "which only borrows it"},

		// A value that is only lent stays lent.
		{"a move out of a package variable", put(stmtStore, use(items, Move(Field(GlobalPlace(1), 0), ot.ints))),
			"a value is moved out of a package variable"},
		{"a move out of a borrow", put(stmtStore, use(items, Move(Field(LocalPlace(ownRef), 0), ot.ints))),
			"a value is moved out of _3, which only borrows it"},
		{"a move out of a window", put(stmtStore, use(items, Move(LocalPlace(ownWindow), ot.ints))),
			"a value is moved out of _4, which only borrows it"},
		{"a move out of an element", put(stmtStore, use(items, Move(IndexConst(LocalPlace(ownGrid), 0), ot.ints))),
			"a value is moved out of an element"},
		{"what is borrowed stored in a place", put(stmtStore, use(items, Copy(LocalPlace(ownWindow), ot.ints))),
			"a value that _4 only borrows is stored in a place"},
		{"what is borrowed given to a function that takes it over", func(p *Program) {
			p.Funcs[1].Blocks[0].Term.Args[0].Value = Copy(LocalPlace(ownWindow), ot.ints)
		}, "a value that _4 only borrows is stored in argument 1 of main.keep"},
		{"the bits of an owner taken without a borrow", put(stmtWindow, use(LocalPlace(ownWindow), Copy(LocalPlace(ownA), ot.ints))),
			"_4 takes the bits of what an owner holds without a borrow"},
		{"a move into a local that owns nothing", put(stmtWindow, use(LocalPlace(ownWindow), Move(LocalPlace(ownA), ot.ints))),
			"a value moves into _4, which owns nothing"},
		{"a move where the value is lent", func(p *Program) {
			p.Funcs[1].Blocks[0].Term.Args[1].Value = Move(LocalPlace(ownOther), ot.box)
		}, "a value is moved where it is only lent to argument 2 of main.keep"},

		// Nothing is written through a borrow that was made for reading.
		{"a write through a borrow for reading", func(p *Program) {
			p.Funcs[1].Blocks[0].Stmts[stmtBorrow].Mut = false
		}, "a write through _3, which was not lent for writing"},
		{"a write through a window for reading", put(stmtSpare, use(IndexConst(LocalPlace(ownWindow), 0), Int(1))),
			"a write through _4, which was not lent for writing"},
		{"a write through a parameter that is lent for reading", func(p *Program) {
			p.Funcs[0].Blocks[0].Stmts[0].Dest = Field(LocalPlace(1), 0)
		}, "a write through _1, which was not lent for writing"},
		{"a borrow for reading lent on for writing", func(p *Program) {
			p.Funcs[1].Blocks[0].Stmts[stmtBorrow].Mut = false
			p.Funcs[1].Blocks[0].Stmts[stmtWrite] = use(LocalPlace(ownInt), Int(0))
			p.Funcs[1].Blocks[0].Term.Args[2].Value = Copy(LocalPlace(ownRef), ot.box)
		}, "a write through _3, which was not lent for writing"},
		{"a window for writing cut from one for reading", func(p *Program) {
			f := &p.Funcs[1]
			f.Locals = append(f.Locals, Local{Kind: LocalTemp, Type: ot.ints, Dependent: true})
			f.Blocks[0].Stmts[stmtSpare] = Stmt{Kind: StmtAssign, Rv: RvWindow, Dest: LocalPlace(int32(len(f.Locals) - 1)), Base: LocalPlace(ownWindow), A: Int(0), B: Int(1), Mut: true}
		}, "a write through _4, which was not lent for writing"},
		{"a window for reading that takes the place of one for writing", func(p *Program) {
			// The local held a window for writing, and is written through once it was given
			// one that may only be read.
			f := &p.Funcs[1]
			f.Blocks[0].Stmts[stmtWindow].Mut = true
			f.Blocks[0].Stmts[stmtWindow+1] = Stmt{Kind: StmtAssign, Rv: RvWindow, Dest: LocalPlace(ownWindow), Base: LocalPlace(ownA), A: Int(0), B: Int(1)}
			f.Blocks[0].Stmts[stmtSpare] = use(IndexConst(LocalPlace(ownWindow), 0), Int(1))
		}, "a write through _4, which was not lent for writing"},

		{"a window of nothing does not make a window writable", func(p *Program) {
			f := &p.Funcs[1]
			f.Blocks[0].Stmts[stmtWindow+1] = use(LocalPlace(ownWindow), Zero(ot.ints))
			f.Blocks[0].Stmts[stmtSpare] = use(IndexConst(LocalPlace(ownWindow), 0), Int(1))
		}, "a write through _4, which was not lent for writing"},

		// The hold of a loop is for reading, and is the bits of what the loop walks.
		{"the hold of a loop lent for writing", put(stmtBorrow, Stmt{Kind: StmtBorrow, Dest: LocalPlace(ownRef), Base: LocalPlace(ownBox), Mut: true, Flag: true}),
			"the hold of a loop is lent for writing"},
		{"the hold of a loop in a place that owns", put(stmtSpare, Stmt{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(ownB), A: Copy(LocalPlace(ownA), ot.ints), Flag: true}),
			"the hold of a loop goes to something that does not hold the bits of a value"},

		// What asks for a call that a borrow goes on to lead where it does is no way to write there.
		{"what holds a borrow for a call is written through", func(p *Program) {
			f := &p.Funcs[1]
			f.Locals = append(f.Locals, Local{Kind: LocalTemp, Type: ot.ints, Ref: true, Dependent: true, Lent: true})
			held := LocalPlace(int32(len(f.Locals) - 1))
			f.Blocks[0].Stmts[stmtWindow+1] = Stmt{Kind: StmtBorrow, Dest: held, Base: LocalPlace(ownA), Mut: true}
			f.Blocks[0].Stmts[stmtSpare] = use(IndexConst(held, 0), Int(1))
		}, "a write through _15, which was not lent for writing"},

		// What is held of an argument for a call may be a part of a slice, for reading.
		{"a part that is held for writing", func(p *Program) {
			f := &p.Funcs[1]
			f.Locals = append(f.Locals, Local{Kind: LocalTemp, Type: ot.ints, Ref: true, Dependent: true})
			f.Blocks[0].Stmts[stmtSpare] = Stmt{Kind: StmtBorrow, Dest: LocalPlace(int32(len(f.Locals) - 1)), Base: LocalPlace(ownA), A: Int(0), Mut: true}
		}, "a part of a []int is held for a call"},
		{"a part of what has none is held", func(p *Program) {
			f := &p.Funcs[1]
			f.Blocks[0].Stmts[stmtBorrow].Mut = false
			f.Blocks[0].Stmts[stmtBorrow].Args = []Operand{Int(0)}
			f.Blocks[0].Stmts[stmtWrite] = use(LocalPlace(ownInt), Int(0))
		}, "is held for a call"},
		{"a part that a truth value bounds is held", func(p *Program) {
			f := &p.Funcs[1]
			f.Locals = append(f.Locals, Local{Kind: LocalTemp, Type: ot.ints, Ref: true, Dependent: true})
			f.Blocks[0].Stmts[stmtSpare] = Stmt{Kind: StmtBorrow, Dest: LocalPlace(int32(len(f.Locals) - 1)), Base: LocalPlace(ownA), Args: []Operand{Zero(types.Bool)}}
		}, "the index of an element that is held"},

		// A part of an entry of a map is lent to a local that stands for it, and a key
		// is never lent to be written: the map finds the entry by it.
		{"the value of an entry lent to a place that owns", put(stmtSpare, Stmt{Kind: StmtAssign, Rv: RvMapValue, Dest: LocalPlace(ownB), Base: LocalPlace(ownTable), A: Int(0), Flag: true}),
			"a part of a map entry is lent to something that is not a ref local"},
		{"the key of an entry lent for writing", func(p *Program) {
			f := &p.Funcs[1]
			f.Locals = append(f.Locals, Local{Kind: LocalTemp, Type: types.String, Ref: true, Dependent: true})
			f.Blocks[0].Stmts[stmtSpare] = Stmt{Kind: StmtAssign, Rv: RvMapKey, Dest: LocalPlace(int32(len(f.Locals) - 1)), Base: LocalPlace(ownTable), A: Int(0), Flag: true, Mut: true}
		}, "the key of a map entry is lent for writing"},

		// A parameter that is lent a slice for writing is a window of it: the function
		// writes elements, and never puts another slice in its place.
		{"a slice that is lent for writing replaced as a whole", func(p *Program) {
			f := &p.Funcs[0]
			f.Locals[2].Type = ot.ints
			f.Blocks[0].Stmts[0] = use(LocalPlace(2), Move(LocalPlace(0), ot.ints))
		}, "the slice that _2 is a window of is replaced or given another length"},
		{"a slice that is lent for writing made longer", func(p *Program) {
			f := &p.Funcs[0]
			f.Locals[2].Type = ot.ints
			f.Blocks[0].Stmts[0] = Stmt{Kind: StmtAssign, Rv: RvGrow, Dest: LocalPlace(2), A: Copy(LocalPlace(2), ot.ints), B: Int(1)}
		}, "the slice that _2 is a window of is replaced or given another length"},

		// Arguments are passed the way the function declares.
		{"a value of a move type copied to a function that takes it over", func(p *Program) {
			p.Funcs[1].Blocks[0].Term.Args[0].Pass = PassCopy
		}, "argument 1 of main.keep is passed the wrong way"},
		{"a value moved to a parameter that borrows it", func(p *Program) {
			p.Funcs[1].Blocks[0].Term.Args[1].Pass = PassMove
		}, "argument 2 of main.keep is passed the wrong way"},
		{"a value lent for reading to a parameter that writes", func(p *Program) {
			p.Funcs[1].Blocks[0].Term.Args[2].Pass = PassLend
		}, "argument 3 of main.keep is passed the wrong way"},
		{"a number lent", func(p *Program) {
			p.Funcs[1].Blocks[0].Term.Args[3].Pass = PassLend
		}, "argument 4 of main.keep is passed the wrong way"},

		// A package variable is written only before main runs.
		{"a package variable written after initialization", put(stmtSpare, use(GlobalPlace(0), Int(2))),
			"the package variable main.total is written after the program is initialized"},
		{"a package variable lent for writing after initialization", func(p *Program) {
			p.Funcs[1].Blocks[0].Term.Args[2].Value = Copy(GlobalPlace(1), ot.box)
		}, "the package variable main.names is written after the program is initialized"},
		{"a package variable borrowed for writing after initialization", put(stmtBorrow, Stmt{Kind: StmtBorrow, Dest: LocalPlace(ownRef), Base: GlobalPlace(1), Mut: true}),
			"the package variable main.names is written after the program is initialized"},
	}
	for _, c := range cases {
		p, _ := owners()
		c.harm(&p)
		t.Run(c.name, func(t *testing.T) {
			named(t, p, c.wants)
		})
	}
}

// TestWindowWrittenThroughWhereItIsForWriting: a local that is given windows for writing and for reading is
// written through where every way to the write gave it one for writing last.
func TestWindowWrittenThroughWhereItIsForWriting(t *testing.T) {
	const a, w, other, yes = 0, 1, 2, 3
	table := types.New()
	ints := table.Slice(types.Int)
	window := func(dest int32, mut bool) Stmt {
		return Stmt{Kind: StmtAssign, Rv: RvWindow, Dest: LocalPlace(dest), Base: LocalPlace(a), A: Int(0), B: Int(1), Mut: mut}
	}
	made := Stmt{Kind: StmtAssign, Rv: RvMakeSlice, Dest: LocalPlace(a), A: Int(2), B: Int(2)}
	nothing := func(dest int32) Stmt {
		return Stmt{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(dest), A: Zero(ints)}
	}
	write := func(through int32) Stmt {
		return Stmt{Kind: StmtAssign, Rv: RvUse, Dest: IndexConst(LocalPlace(through), 0), A: Int(1)}
	}
	same := Stmt{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(other), A: Copy(LocalPlace(w), ints)}
	goes := func(to int32, list ...Stmt) Block {
		return Block{Stmts: list, Term: Term{Kind: TermGoto, Then: to}}
	}
	either := func(then int32, els int32, list ...Stmt) Block {
		return Block{Stmts: list, Term: Term{Kind: TermBranch, A: Copy(LocalPlace(yes), types.Bool), Then: then, Else: els}}
	}
	ends := func(list ...Stmt) Block {
		return Block{Stmts: list, Term: Term{Kind: TermReturn}}
	}
	refused := "a write through _1, which was not lent for writing"
	for _, c := range []struct {
		name   string
		blocks []Block
		wants  string
	}{
		{"the window for reading comes after the write", []Block{ends(made, window(w, true), write(w), window(w, false))}, ""},
		{"the window for writing comes after the one for reading", []Block{ends(made, window(w, false), window(w, true), write(w))}, ""},
		{"the window for reading comes before the write", []Block{ends(made, window(w, true), window(w, false), write(w))}, refused},
		{"only a window of nothing comes after the one for reading", []Block{ends(made, window(w, false), nothing(w), write(w))}, refused},
		{"the first of two ways has the window for reading", []Block{either(1, 2, made, window(w, true)), goes(3, window(w, false)), goes(3), ends(write(w))}, refused},
		{"the second of two ways has the window for reading", []Block{either(1, 2, made, window(w, true)), goes(3), goes(3, window(w, false)), ends(write(w))}, refused},
		{"both ways have a window for writing again", []Block{either(1, 2, made, window(w, false)), goes(3, window(w, true)), goes(3, window(w, true)), ends(write(w))}, ""},
		{"a turn of a loop leaves a window for reading to the next one", []Block{goes(1, made, window(w, true)), either(2, 3), goes(1, write(w), window(w, false)), ends()}, refused},
		{"every turn of a loop begins with a window for writing", []Block{goes(1, made, window(w, false)), either(2, 3), goes(1, window(w, true), write(w), window(w, false)), ends()}, ""},
		{"a copy of the window is for writing where the window was", []Block{ends(made, window(w, true), same, window(w, false), write(other))}, ""},
		{"a copy of the window is for reading where the window was", []Block{ends(made, window(w, true), window(w, false), same, write(other))}, "a write through _2, which was not lent for writing"},
	} {
		main := Func{Name: "main.main", Locals: []Local{
			{Kind: LocalVar, Name: "a", Type: ints},
			{Kind: LocalVar, Name: "w", Type: ints, Dependent: true},
			{Kind: LocalVar, Name: "other", Type: ints, Dependent: true},
			{Kind: LocalTemp, Type: types.Bool},
		}, Blocks: c.blocks}
		first := main.Blocks[0]
		first.Stmts = append([]Stmt{{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(yes), A: Const(constant.MakeBool(true), types.Bool)}, nothing(other)}, first.Stmts...)
		main.Blocks[0] = first
		found := strings.Join(Verify(Program{Types: table, File: source.New("windows.cb", ""), Funcs: []Func{main}, Start: []int32{}, Main: 0}), "\n")
		if c.wants == "" && strings.Contains(found, "not lent for writing") || !strings.Contains(found, c.wants) {
			t.Errorf("%s: the verifier says %q, want %q", c.name, found, c.wants)
		}
	}
}

// TestFunctionLentForReadingIsNotCalledLater: a function that a parameter holds for
// reading only is lent to no deferred call and to no function value that may call it,
// as it is lent to no call that may. The deferred call that only reads it is right.
func TestFunctionLentForReadingIsNotCalledLater(t *testing.T) {
	const wants = "to be called, a function that was lent for reading"
	build := func(reads bool) Program {
		table := types.New()
		step := table.Mutating(table.Func([]types.Type{}, []types.Mode{}, []bool{}, false, table.Tuple([]types.Type{types.Int})))
		later := Func{
			Name:   "main.run.defer1",
			Params: []int32{0},
			Locals: []Local{
				{Kind: LocalParam, Name: "s", Type: step, Dependent: true, ReadOnly: reads},
				{Kind: LocalTemp, Type: types.Int},
			},
			Blocks: []Block{{Stmts: []Stmt{}, Term: Term{Kind: TermReturn}}},
		}
		run := Func{
			Name:   "main.run",
			Params: []int32{0},
			Locals: []Local{
				{Kind: LocalParam, Name: "s", Type: step, Dependent: true, ReadOnly: true},
				{Kind: LocalTemp, Type: types.Int, Dependent: true},
			},
			Blocks: []Block{{
				Stmts: []Stmt{
					{Kind: StmtAssign, Rv: RvDefer, Dest: LocalPlace(1), Func: 0, Args: []Operand{Copy(LocalPlace(0), step)}, Passes: []PassKind{PassLend}},
				},
				Term: Term{Kind: TermReturn},
			}},
		}
		return Program{Types: table, File: source.New("later.cb", ""), Funcs: []Func{later, run}, Globals: []Global{}, Start: []int32{}, Main: 1}
	}
	found := func(p Program) bool {
		for _, problem := range Verify(p) {
			if strings.Contains(problem, wants) {
				return true
			}
		}
		return false
	}
	if !found(build(false)) {
		t.Error("a deferred call that may call a function is lent one that was lent for reading, and the verifier does not say so")
	}
	if found(build(true)) {
		t.Error("a deferred call that only reads a function is refused the one that was lent for reading")
	}
}
