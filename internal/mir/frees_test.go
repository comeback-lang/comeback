package mir

import (
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/constant"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/types"
)

// The locals of main.main in the program `freed` builds.
const (
	frA      = 0  // []int, moved on one way only: it has a drop flag
	frB      = 1  // []int, moved into the box
	frBox    = 2  // struct { items []int; name string }, its field items moves out
	frPtr    = 3  // *[]int, what it owns moves out
	frCond   = 4  // bool
	frT      = 5  // []int, a temporary that takes what moves
	frFlag   = 6  // the drop flag of a
	frN      = 7  // int
	frWindow = 8  // a window of a
	frRef    = 9  // stands for the box
	frOpt    = 10 // []int?, its value moves out
)

// The statements of main.main that the tests harm.
const (
	frInit      = 0  // b0: flag = false
	frMakeB     = 3  // b0: b = make
	frStore     = 5  // b0: box.items = move b, old dropped
	frBorrow    = 6  // b0: ref = &mut box
	frWrite     = 7  // b0: ref.name = "", old dropped
	frWindowAt  = 12 // b0: window = a[0:1]
	frSpare     = 14 // b0: n = 0, for a test to put a statement in place of
	frClear     = 1  // b1: flag = false
	frSpare1    = 3  // b1: n = 0
	frTakeItems = 0  // b2: t = move box.items
	frTakeInner = 2  // b2: t = move ptr.*
	frShell     = 4  // b2: drop shell ptr
	frName      = 5  // b2: drop box.name
	frSpare2    = 8  // b2: n = 0
	frDropA     = 0  // b3: drop a
)

// freed returns a program built by hand as drop elaboration would leave it, with every
// kind of free: a value that is moved on one way only and freed by its flag, a struct
// that a field moved out of, a pointer whose value moved out, an optional that was
// unwrapped, an assignment that frees what it stores over.
//
//	func main.take(s sink []int)    frees s
//	func main.main()
func freed() Program {
	table := types.New()
	ints := table.Slice(types.Int)
	box := table.Struct([]types.Field{{Name: "items", Type: ints}, {Name: "name", Type: types.String}})
	ptr := table.Pointer(ints)
	opt := table.Optional(ints)
	take := Func{
		Name:   "main.take",
		Params: []int32{0},
		Locals: []Local{{Kind: LocalParam, Name: "s", Type: ints}},
		Blocks: []Block{{
			Stmts: []Stmt{{Kind: StmtDrop, Base: LocalPlace(0)}},
			Term:  Term{Kind: TermReturn},
		}},
	}
	make2 := func(local int32) Stmt {
		return Stmt{Kind: StmtAssign, Rv: RvMakeSlice, Dest: LocalPlace(local), A: Int(2), B: Int(2)}
	}
	flag := func(to bool) Stmt {
		return Stmt{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(frFlag), A: Const(constant.MakeBool(to), types.Bool)}
	}
	spare := Stmt{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(frN), A: Int(0)}
	drop := func(place Place) Stmt {
		return Stmt{Kind: StmtDrop, Base: place}
	}
	items := Field(LocalPlace(frBox), 0)
	main := Func{
		Name: "main.main",
		Locals: []Local{
			{Kind: LocalVar, Name: "a", Type: ints},
			{Kind: LocalVar, Name: "b", Type: ints},
			{Kind: LocalVar, Name: "box", Type: box},
			{Kind: LocalVar, Name: "ptr", Type: ptr},
			{Kind: LocalVar, Name: "cond", Type: types.Bool},
			{Kind: LocalTemp, Type: ints},
			{Kind: LocalTemp, Type: types.Bool},
			{Kind: LocalTemp, Type: types.Int},
			{Kind: LocalTemp, Type: ints, Dependent: true},
			{Kind: LocalTemp, Type: box, Ref: true, Dependent: true},
			{Kind: LocalVar, Name: "opt", Type: opt},
		},
		Flags: []Flag{{Local: frFlag, Place: LocalPlace(frA)}},
		Blocks: []Block{
			{
				Stmts: []Stmt{
					flag(false),
					make2(frA),
					flag(true),
					make2(frB),
					{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(frBox), A: Zero(box)},
					{Kind: StmtAssign, Rv: RvUse, Dest: items, A: Move(LocalPlace(frB), ints), Drops: true},
					{Kind: StmtBorrow, Dest: LocalPlace(frRef), Base: LocalPlace(frBox), Mut: true},
					{Kind: StmtAssign, Rv: RvUse, Dest: Field(LocalPlace(frRef), 1), A: Const(constant.MakeString(""), types.String), Drops: true},
					make2(frT),
					{Kind: StmtAssign, Rv: RvNew, Dest: LocalPlace(frPtr), A: Move(LocalPlace(frT), ints)},
					make2(frT),
					{Kind: StmtAssign, Rv: RvBuild, Dest: LocalPlace(frOpt), Alt: AltPresent, Args: []Operand{Move(LocalPlace(frT), ints)}},
					{Kind: StmtAssign, Rv: RvWindow, Dest: LocalPlace(frWindow), Base: LocalPlace(frA), A: Int(0), B: Int(1)},
					{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(frCond), A: Const(constant.MakeBool(true), types.Bool)},
					spare,
				},
				Term: Term{Kind: TermBranch, A: Copy(LocalPlace(frCond), types.Bool), Then: 1, Else: 2},
			},
			{
				Stmts: []Stmt{
					{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(frT), A: Move(LocalPlace(frA), ints)},
					flag(false),
					drop(LocalPlace(frT)),
					spare,
				},
				Term: Term{Kind: TermGoto, Then: 2},
			},
			{
				Stmts: []Stmt{
					{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(frT), A: Move(items, ints)},
					drop(LocalPlace(frT)),
					{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(frT), A: Move(Deref(LocalPlace(frPtr)), ints)},
					drop(LocalPlace(frT)),
					{Kind: StmtDrop, Base: LocalPlace(frPtr), Flag: true},
					drop(Field(LocalPlace(frBox), 1)),
					{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(frT), A: Move(Payload(frOpt, AltPresent), ints)},
					drop(LocalPlace(frT)),
					spare,
				},
				Term: Term{Kind: TermBranch, A: Copy(LocalPlace(frFlag), types.Bool), Then: 3, Else: 4},
			},
			{
				Stmts: []Stmt{drop(LocalPlace(frA))},
				Term:  Term{Kind: TermGoto, Then: 4},
			},
			{
				Stmts: []Stmt{{Kind: StmtEnd, Locals: []int32{frOpt, frT, frPtr, frBox, frB, frA}}},
				Term:  Term{Kind: TermReturn},
			},
		},
	}
	return Program{Types: table, File: source.New("freed.cb", ""), Funcs: []Func{take, main}, Globals: []Global{}, Start: []int32{}, Main: 1}
}

func TestFreesOfAProgramThatIsRight(t *testing.T) {
	if problems := VerifyFrees(freed()); len(problems) != 0 {
		t.Fatalf("the program as it is: %q", problems)
	}
}

// TestFrees hands the second pass a function with each mistake it exists to find.
func TestFrees(t *testing.T) {
	ints := func(p *Program) types.Type {
		return p.Funcs[1].Locals[frA].Type
	}
	set := func(p *Program, block int, stmt int, s Stmt) {
		p.Funcs[1].Blocks[block].Stmts[stmt] = s
	}
	length := func(p *Program, local int32) Stmt {
		return Stmt{Kind: StmtAssign, Rv: RvLen, Dest: LocalPlace(frN), A: Copy(LocalPlace(local), ints(p))}
	}
	spare := Stmt{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(frN), A: Int(0)}
	cases := []struct {
		name  string
		harm  func(p *Program)
		wants string
	}{
		{"a free that is left out", func(p *Program) {
			set(p, 3, frDropA, spare)
		}, "b4 statement 0: the storage of `_0` ends while it may still own a value"},
		{"a free that is done twice", func(p *Program) {
			set(p, 2, frSpare2, Stmt{Kind: StmtDrop, Base: LocalPlace(frT)})
		}, "b2 statement 8: `_5` is freed where it may hold no value"},
		{"a drop flag that is read backwards", func(p *Program) {
			term := p.Funcs[1].Blocks[2].Term
			term.Then, term.Else = term.Else, term.Then
			p.Funcs[1].Blocks[2].Term = term
		}, "b3 statement 0: `_0` is freed where it may hold no value"},
		{"a drop flag that is not cleared where the value moves", func(p *Program) {
			set(p, 1, frClear, spare)
		}, "b3 statement 0: `_0` is freed where it may hold no value"},
		{"a drop flag that is not set where the function starts", func(p *Program) {
			set(p, 0, frInit, spare)
		}, "the drop flag of `_0` is not set where the function starts"},
		{"a drop flag that is read as a value", func(p *Program) {
			set(p, 0, frSpare, Stmt{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(frCond), A: Copy(LocalPlace(frFlag), types.Bool)})
		}, "b0 statement 14: a drop flag is used as a value"},
		{"a drop flag that is given a value that is no constant", func(p *Program) {
			set(p, 0, frSpare, Stmt{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(frFlag), A: Copy(LocalPlace(frCond), types.Bool)})
		}, "b0 statement 14: a drop flag is given something else than a constant"},
		{"a value that is read before it is there", func(p *Program) {
			set(p, 0, frInit, length(p, frB))
		}, "b0 statement 0: `_1` is used where it may hold no value"},
		{"a value that is read after it moved", func(p *Program) {
			set(p, 0, frSpare, length(p, frB))
		}, "b0 statement 14: `_1` is used where it may hold no value"},
		{"a value that is read after it was freed", func(p *Program) {
			set(p, 1, frSpare1, length(p, frT))
		}, "b1 statement 3: `_5` is used where it may hold no value"},
		{"a value that is moved twice", func(p *Program) {
			set(p, 0, frSpare, Stmt{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(frT), A: Move(LocalPlace(frB), ints(p))})
		}, "b0 statement 14: `_1` is moved from where it may hold no value"},
		{"a struct that is read after a field moved out of it", func(p *Program) {
			set(p, 2, frSpare2, Stmt{Kind: StmtBorrow, Dest: LocalPlace(frRef), Base: LocalPlace(frBox)})
		}, "b2 statement 8: `_2` is used where it may hold no value"},
		{"an assignment over a value that does not free it", func(p *Program) {
			s := p.Funcs[1].Blocks[0].Stmts[frStore]
			s.Drops = false
			set(p, 0, frStore, s)
		}, "b0 statement 5: an assignment to `_2.items` does not free what it held"},
		{"an assignment that frees what is not there", func(p *Program) {
			s := p.Funcs[1].Blocks[0].Stmts[frMakeB]
			s.Drops = true
			set(p, 0, frMakeB, s)
		}, "b0 statement 3: an assignment frees `_1` where it may hold no value"},
		{"an assignment through a borrow that does not free what was there", func(p *Program) {
			s := p.Funcs[1].Blocks[0].Stmts[frWrite]
			s.Drops = false
			set(p, 0, frWrite, s)
		}, "b0 statement 7: an assignment to `_9.name` does not free what it held"},
		{"a window that is freed where it is assigned", func(p *Program) {
			s := p.Funcs[1].Blocks[0].Stmts[frWindowAt]
			s.Drops = true
			set(p, 0, frWindowAt, s)
		}, "b0 statement 12: an assignment frees `_8`, which owns nothing"},
		{"a slice that grows into another place", func(p *Program) {
			set(p, 0, frSpare, Stmt{Kind: StmtAssign, Rv: RvGrow, Dest: LocalPlace(frT), A: Copy(LocalPlace(frA), ints(p)), B: Int(1)})
		}, "b0 statement 14: a statement changes `_0` in place and stores it in `_5`"},
		{"an allocation that is freed with its value still in it", func(p *Program) {
			set(p, 2, frTakeInner, spare)
		}, "b2 statement 4: the allocation of `_3` is freed while it may still keep a value"},
		{"an allocation that is never freed", func(p *Program) {
			set(p, 2, frShell, spare)
		}, "b4 statement 0: the storage of `_3` ends while it may still own a value"},
		{"a struct that is freed whole after a field moved out", func(p *Program) {
			set(p, 2, frName, Stmt{Kind: StmtDrop, Base: LocalPlace(frBox)})
		}, "b2 statement 5: `_2` is freed where it may hold no value, or only a part of one"},
		{"a field that is left when the others moved", func(p *Program) {
			set(p, 2, frName, spare)
		}, "b4 statement 0: the storage of `_2` ends while it may still own a value"},
		{"a struct that keeps a field nobody freed", func(p *Program) {
			set(p, 2, frTakeItems, spare)
		}, "b4 statement 0: the storage of `_2` ends while it may still own a value"},
		{"an optional that is freed after its value moved out", func(p *Program) {
			set(p, 2, frSpare2, Stmt{Kind: StmtDrop, Base: LocalPlace(frOpt)})
		}, "b2 statement 8: `_10` is freed where it may hold no value, or only a part of one"},
		{"what a borrow reaches is freed", func(p *Program) {
			set(p, 0, frSpare, Stmt{Kind: StmtDrop, Base: LocalPlace(frRef)})
		}, "b0 statement 14: `_9` is freed, which no local of the function owns"},
		{"a parameter that is still owned where the function returns", func(p *Program) {
			p.Funcs[0].Blocks[0].Stmts = []Stmt{}
		}, "main.take, b0 terminator: `_0` may still own a value where the function returns"},
		{"a local that is still owned where a panic leaves the function", func(p *Program) {
			f := p.Funcs[1]
			f.Blocks = append(f.Blocks, Block{Stmts: []Stmt{}, Term: Term{Kind: TermResume}})
			f.Blocks[1].Term = Term{Kind: TermAssert, Panic: PanicDivide, X: Int(1), Then: 2, Unwind: int32(len(f.Blocks) - 1)}
			p.Funcs[1] = f
		}, "b5 terminator: `_2` may still own a value where a panic leaves the function"},
	}
	for _, c := range cases {
		p := freed()
		c.harm(&p)
		t.Run(c.name, func(t *testing.T) {
			problems := VerifyFrees(p)
			for _, problem := range problems {
				if strings.Contains(problem, c.wants) {
					return
				}
			}
			t.Errorf("the pass says %q, and nothing with %q", problems, c.wants)
		})
	}
}

// TestFreesGiveUp: a local with more places than a world has room for is not followed,
// and nothing is said of it.
func TestFreesGiveUp(t *testing.T) {
	table := types.New()
	ints := table.Slice(types.Int)
	fields := []types.Field{}
	for i := 0; i < 70; i++ {
		fields = append(fields, types.Field{Name: "f" + string(rune('a'+i%26)) + string(rune('a'+i/26)), Type: ints})
	}
	wide := table.Struct(fields)
	stmts := []Stmt{{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(0), A: Zero(wide)}}
	for i := 0; i < 70; i++ {
		stmts = append(stmts, Stmt{Kind: StmtDrop, Base: Field(LocalPlace(0), i)})
	}
	main := Func{
		Name:   "main.main",
		Locals: []Local{{Kind: LocalVar, Name: "w", Type: wide}},
		Blocks: []Block{{Stmts: stmts, Term: Term{Kind: TermReturn}}},
	}
	p := Program{Types: table, File: source.New("wide.cb", ""), Funcs: []Func{main}, Globals: []Global{}, Start: []int32{}, Main: 0}
	if problems := VerifyFrees(p); len(problems) != 0 {
		t.Fatalf("a local the pass gave up on: %q", problems)
	}
}
