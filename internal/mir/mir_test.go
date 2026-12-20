package mir

import (
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/types"
)

// sample returns a small program built by hand:
//
//	func main.pick(s []int, i int) int   returns s[i], checked
//	func main.main()                     calls it
func sample() Program {
	table := types.New()
	ints := table.Slice(types.Int)
	pick := Func{
		Name:    "main.pick",
		Params:  []int32{0, 1},
		Results: []int32{2},
		Locals: []Local{
			{Kind: LocalParam, Name: "s", Type: ints, Dependent: true},
			{Kind: LocalParam, Name: "i", Type: types.Int},
			{Kind: LocalResult, Type: types.Int},
			{Kind: LocalTemp, Type: types.Int},
			{Kind: LocalTemp, Type: types.Int},
		},
		Blocks: []Block{
			{
				Stmts: []Stmt{
					{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(3), A: Copy(LocalPlace(1), types.Int)},
					{Kind: StmtAssign, Rv: RvLen, Dest: LocalPlace(4), A: Copy(LocalPlace(0), ints)},
				},
				Term: Term{Kind: TermAssert, Panic: PanicIndex, X: Copy(LocalPlace(3), types.Int), Y: Copy(LocalPlace(4), types.Int), Then: 1},
			},
			{
				Stmts: []Stmt{
					{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(2), A: Copy(Index(LocalPlace(0), 3), types.Int)},
				},
				Term: Term{Kind: TermReturn},
			},
		},
	}
	main := Func{
		Name: "main.main",
		Locals: []Local{
			{Kind: LocalTemp, Type: ints},
			{Kind: LocalTemp, Type: types.Int},
		},
		Blocks: []Block{
			{
				Stmts: []Stmt{
					{Kind: StmtAssign, Rv: RvMakeSlice, Dest: LocalPlace(0), A: Int(2), B: Int(2)},
					{Kind: StmtAssign, Rv: RvUse, Dest: IndexConst(LocalPlace(0), 1), A: Int(7)},
				},
				Term: Term{Kind: TermCall, Func: 0, Args: []Arg{{Value: Copy(LocalPlace(0), ints), Pass: PassLend}, {Value: Int(1)}}, Dests: []Place{LocalPlace(1)}, Then: 1},
			},
			{
				Stmts: []Stmt{{Kind: StmtPrint, Args: []Operand{Copy(LocalPlace(1), types.Int)}, Flag: true}},
				Term:  Term{Kind: TermReturn},
			},
		},
	}
	return Program{Types: table, File: source.New("sample.cb", ""), Funcs: []Func{pick, main}, Main: 1}
}

func TestSampleVerifies(t *testing.T) {
	if problems := Verify(sample()); len(problems) != 0 {
		t.Fatalf("the sample program does not verify:\n  %s", strings.Join(problems, "\n  "))
	}
}

func TestText(t *testing.T) {
	want := `func main.pick(_0 s lent []int, _1 i int) (_2 int) {
    _3 int
    _4 int
b0:
    _3 = _1
    _4 = len(_0)
    check index _3 < _4 -> b1
b1:
    _2 = _0[_3]
    return
}

func main.main() {
    _0 []int
    _1 int
b0:
    _0 = make([]int, 2, 2)
    _0[1] = 7
    _1 = call main.pick(lend _0, 1) -> b1
b1:
    println(_1)
    return
}
`
	if got := Text(sample()); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

// TestVerifyFindsDefects breaks the sample program in one way at a time. Each is a
// mistake the passes before the emitter could make, and the verifier must name it.
func TestVerifyFindsDefects(t *testing.T) {
	cases := []struct {
		name  string
		harm  func(p *Program)
		wants string
	}{
		{"a block without a terminator", func(p *Program) {
			p.Funcs[0].Blocks[1].Term = Term{}
		}, "the block has no terminator"},
		{"a jump to nowhere", func(p *Program) {
			p.Funcs[0].Blocks[0].Term.Then = 9
		}, "a jump to a block that does not exist"},
		{"a local that does not exist", func(p *Program) {
			p.Funcs[0].Blocks[1].Stmts[0].Dest = LocalPlace(40)
		}, "no such local"},
		{"a value of the wrong type", func(p *Program) {
			p.Funcs[0].Blocks[1].Stmts[0].A = Copy(LocalPlace(0), p.Funcs[0].Locals[0].Type)
		}, "is assigned to a place of type int"},
		{"an operand that lies about its type", func(p *Program) {
			p.Funcs[0].Blocks[0].Stmts[0].A = Copy(LocalPlace(1), types.String)
		}, "copies a place of type int"},
		{"a field of something that has none", func(p *Program) {
			p.Funcs[0].Blocks[1].Stmts[0].A = Copy(Field(LocalPlace(1), 0), types.Int)
		}, "a projection does not apply to int"},
		{"a branch on a number", func(p *Program) {
			p.Funcs[0].Blocks[0].Term = Term{Kind: TermBranch, A: Copy(LocalPlace(1), types.Int), Then: 1, Else: 1}
		}, "a branch on a value of type int"},
		{"a call with too few arguments", func(p *Program) {
			p.Funcs[1].Blocks[0].Term.Args = p.Funcs[1].Blocks[0].Term.Args[:1]
		}, "a call of main.pick with 1 arguments"},
		{"a call with an argument of the wrong type", func(p *Program) {
			p.Funcs[1].Blocks[0].Term.Args[1] = Arg{Value: Copy(LocalPlace(0), p.Funcs[1].Locals[0].Type)}
		}, "argument 2 of main.pick has the type []int"},
		{"a result that goes nowhere", func(p *Program) {
			p.Funcs[1].Blocks[0].Term.Dests = []Place{}
		}, "with 0 places for its results"},
		{"a function that does not exist", func(p *Program) {
			p.Funcs[1].Blocks[0].Term.Func = 5
		}, "a call of a function that does not exist"},
		{"a constant of the wrong type", func(p *Program) {
			p.Funcs[1].Blocks[0].Stmts[1].A = Operand{Kind: OperandConst, Type: types.String, Value: Int(7).Value}
		}, "cannot have the type string"},
		{"no main function", func(p *Program) {
			p.Main = 7
		}, "the program has no main function"},
		{"an index that was never checked", func(p *Program) {
			// The check is replaced by a plain jump, and the same index is checked
			// elsewhere in the function, so it is one the program wrote.
			f := &p.Funcs[0]
			check := f.Blocks[0].Term
			f.Blocks[0].Term = Term{Kind: TermGoto, Then: 1}
			f.Blocks[1].Term = Term{Kind: TermGoto, Then: 2}
			f.Blocks = append(f.Blocks, Block{Term: Term{Kind: check.Kind, Panic: check.Panic, X: check.X, Y: check.Y, Then: 3}}, Block{Term: Term{Kind: TermReturn}})
		}, "the index _3 is used without a check since the last call"},
		{"an index that was checked before a call", func(p *Program) {
			// b0 checks and then calls; the element is read after the call, when the
			// callee may have made the slice shorter.
			f := &p.Funcs[0]
			f.Locals = append(f.Locals, Local{Kind: LocalTemp, Type: types.Int})
			use := f.Blocks[1]
			f.Blocks[1] = Block{Term: Term{Kind: TermCall, Func: 0, Args: []Arg{{Value: Copy(LocalPlace(0), f.Locals[0].Type)}, {Value: Int(0)}}, Dests: []Place{LocalPlace(5)}, Then: 2}}
			f.Blocks = append(f.Blocks, use)
		}, "the index _3 is used without a check since the last call"},
		{"a constant index that was never checked", func(p *Program) {
			p.Funcs[0].Blocks[1].Stmts[0].A = Copy(IndexConst(LocalPlace(0), 4), types.Int)
		}, "the index 4 is used without a check since the last call"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := sample()
			c.harm(&p)
			problems := Verify(p)
			if len(problems) == 0 {
				t.Fatalf("the verifier found nothing wrong")
			}
			if !strings.Contains(strings.Join(problems, "\n"), c.wants) {
				t.Errorf("got:\n  %s\nwant a finding with %q", strings.Join(problems, "\n  "), c.wants)
			}
		})
	}
}

// TestLibraryNeedsNoMain: a library, which cb check checks and nothing builds, need not
// have a function main; any other program must.
func TestLibraryNeedsNoMain(t *testing.T) {
	p := sample()
	p.Main = -1
	if problems := Verify(p); !strings.Contains(strings.Join(problems, "\n"), "the program has no main function") {
		t.Errorf("a program without main is not reported: %v", problems)
	}
	p.Library = true
	if problems := Verify(p); len(problems) != 0 {
		t.Errorf("a library without main is reported:\n  %s", strings.Join(problems, "\n  "))
	}
}

// TestCheckSurvivesWhatIsNotACall follows a check through a branch and a join: it
// still holds where both paths made it, and no longer where one did not.
func TestCheckSurvivesWhatIsNotACall(t *testing.T) {
	p := sample()
	f := &p.Funcs[0]
	read := f.Blocks[1]
	f.Locals = append(f.Locals, Local{Kind: LocalTemp, Type: types.Bool})
	f.Blocks[1] = Block{
		Stmts: []Stmt{{Kind: StmtAssign, Rv: RvBinary, Op: OpLt, Dest: LocalPlace(5), A: Copy(LocalPlace(1), types.Int), B: Int(3)}},
		Term:  Term{Kind: TermBranch, A: Copy(LocalPlace(5), types.Bool), Then: 2, Else: 3},
	}
	f.Blocks = append(f.Blocks, Block{Term: Term{Kind: TermGoto, Then: 4}}, Block{Term: Term{Kind: TermGoto, Then: 4}}, read)
	if problems := Verify(p); len(problems) != 0 {
		t.Fatalf("a check that holds on both paths is reported:\n  %s", strings.Join(problems, "\n  "))
	}
	// One of the two paths now calls a function.
	f.Locals = append(f.Locals, Local{Kind: LocalTemp, Type: types.Int})
	f.Blocks[3] = Block{Term: Term{Kind: TermCall, Func: 0, Args: []Arg{{Value: Copy(LocalPlace(0), f.Locals[0].Type)}, {Value: Int(0)}}, Dests: []Place{LocalPlace(6)}, Then: 4}}
	if problems := Verify(p); len(problems) == 0 {
		t.Fatalf("a check that one path loses to a call is not reported")
	}
}

// TestFunctionReadUnderAnotherType checks the one case in which an operand may have
// another type than the place it reads: a function that takes `inout` read as one that
// takes `inout var`. The other way round a caller could lend a window to a function
// that grows it.
func TestFunctionReadUnderAnotherType(t *testing.T) {
	build := func(from func(plain types.Type, whole types.Type) (types.Type, types.Type)) []string {
		table := types.New()
		ints := table.Slice(types.Int)
		none := table.Tuple([]types.Type{})
		plain := table.Func([]types.Type{ints}, []types.Mode{types.ModeInout}, []bool{false}, false, none)
		whole := table.Func([]types.Type{ints}, []types.Mode{types.ModeInout}, []bool{true}, false, none)
		have, want := from(plain, whole)
		// The function value is a parameter that the function takes over: a function
		// has no zero value to start a local with.
		move := Func{
			Name:   "main.move",
			Params: []int32{0},
			Locals: []Local{
				{Kind: LocalParam, Name: "f", Type: have},
				{Kind: LocalTemp, Type: want},
			},
			Blocks: []Block{{
				Stmts: []Stmt{
					{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(1), A: Move(LocalPlace(0), want)},
				},
				Term: Term{Kind: TermReturn},
			}},
		}
		main := Func{Name: "main.main", Locals: []Local{}, Blocks: []Block{{Term: Term{Kind: TermReturn}}}}
		return Verify(Program{Types: table, File: source.New("sample.cb", ""), Funcs: []Func{move, main}, Main: 1})
	}
	if problems := build(func(plain types.Type, whole types.Type) (types.Type, types.Type) { return plain, whole }); len(problems) != 0 {
		t.Errorf("a function that takes `inout` is not read as one that takes `inout var`:\n  %s", strings.Join(problems, "\n  "))
	}
	problems := build(func(plain types.Type, whole types.Type) (types.Type, types.Type) { return whole, plain })
	if !strings.Contains(strings.Join(problems, "\n"), "moves a place of type") {
		t.Errorf("a function that takes `inout var` is read as one that takes `inout`: %q", problems)
	}
}

// TestFunctionValueOfTypeThatLendsLess checks that a function that may grow its
// parameter is never made a value of a type that takes the parameter by `inout`: a
// caller through that type may lend a window. The other way round is the widening that
// the language allows.
func TestFunctionValueOfTypeThatLendsLess(t *testing.T) {
	build := func(grows bool, asked bool) []string {
		table := types.New()
		ints := table.Slice(types.Int)
		none := table.Tuple([]types.Type{})
		plain := table.Func([]types.Type{ints}, []types.Mode{types.ModeInout}, []bool{false}, false, none)
		whole := table.Func([]types.Type{ints}, []types.Mode{types.ModeInout}, []bool{true}, false, none)
		as := plain
		if asked {
			as = whole
		}
		fill := Func{
			Name:   "main.fill",
			Params: []int32{0},
			Locals: []Local{{Kind: LocalParam, Name: "dst", Type: ints, Ref: true, Whole: grows}},
			Blocks: []Block{{Term: Term{Kind: TermReturn}}},
		}
		main := Func{
			Name:   "main.main",
			Locals: []Local{{Kind: LocalVar, Name: "f", Type: as}},
			Blocks: []Block{{
				Stmts: []Stmt{{Kind: StmtAssign, Rv: RvClosure, Dest: LocalPlace(0), Func: 0, Args: []Operand{}, Passes: []PassKind{}, Flag: true}},
				Term:  Term{Kind: TermReturn},
			}},
		}
		return Verify(Program{Types: table, File: source.New("sample.cb", ""), Funcs: []Func{fill, main}, Main: 1})
	}
	for _, c := range []struct{ grows, asked bool }{{false, false}, {false, true}, {true, true}} {
		if problems := build(c.grows, c.asked); len(problems) != 0 {
			t.Errorf("grows %v, asked %v: a function value that is fine is refused:\n  %s", c.grows, c.asked, strings.Join(problems, "\n  "))
		}
	}
	problems := build(true, false)
	if !strings.Contains(strings.Join(problems, "\n"), "is the variable that owns a slice") {
		t.Errorf("a function that takes `inout var` is made a value of a type that takes `inout`: %q", problems)
	}
}

// TestFunctionPlaceNotWrittenUnderAnotherType checks that the place of a function that
// takes `inout` is not lent for writing as the place of one that takes `inout var`,
// where the parameter is the caller's variable: the callee could store there a
// function that grows its parameter, and through the place's own type a window may be
// lent. A parameter without the mark only calls what it is lent, and takes the place.
func TestFunctionPlaceNotWrittenUnderAnotherType(t *testing.T) {
	build := func(wider bool, pass PassKind, variable bool) []string {
		table := types.New()
		ints := table.Slice(types.Int)
		none := table.Tuple([]types.Type{})
		plain := table.Func([]types.Type{ints}, []types.Mode{types.ModeInout}, []bool{false}, false, none)
		whole := table.Func([]types.Type{ints}, []types.Mode{types.ModeInout}, []bool{true}, false, none)
		have := whole
		if wider {
			have = plain
		}
		param := Local{Kind: LocalParam, Name: "e", Type: whole, Ref: pass == PassInout, Dependent: pass == PassLend, Whole: variable}
		set := Func{
			Name:   "main.set",
			Params: []int32{0},
			Locals: []Local{param},
			Blocks: []Block{{Term: Term{Kind: TermReturn}}},
		}
		// The function value is a parameter that the function takes over: a function
		// has no zero value to start a local with.
		pass2 := Func{
			Name:   "main.pass",
			Params: []int32{0},
			Locals: []Local{{Kind: LocalParam, Name: "f", Type: have}},
			Blocks: []Block{
				{Term: Term{Kind: TermCall, Func: 0, Args: []Arg{{Value: Copy(LocalPlace(0), whole), Pass: pass}}, Dests: []Place{}, Then: 1}},
				{Term: Term{Kind: TermReturn}},
			},
		}
		main := Func{Name: "main.main", Locals: []Local{}, Blocks: []Block{{Term: Term{Kind: TermReturn}}}}
		return Verify(Program{Types: table, File: source.New("sample.cb", ""), Funcs: []Func{set, pass2, main}, Main: 2})
	}
	if problems := build(false, PassInout, true); len(problems) != 0 {
		t.Errorf("a place is not lent for writing under its own type:\n  %s", strings.Join(problems, "\n  "))
	}
	if problems := build(true, PassLend, false); len(problems) != 0 {
		t.Errorf("a function that takes `inout` is not lent for reading as one that takes `inout var`:\n  %s", strings.Join(problems, "\n  "))
	}
	if problems := build(true, PassInout, false); len(problems) != 0 {
		t.Errorf("a function that takes `inout` is not lent to be called as one that takes `inout var`:\n  %s", strings.Join(problems, "\n  "))
	}
	problems := build(true, PassInout, true)
	if !strings.Contains(strings.Join(problems, "\n"), "for writing as a") {
		t.Errorf("a function that takes `inout` is lent as the caller's variable of one that takes `inout var`: %q", problems)
	}
}
