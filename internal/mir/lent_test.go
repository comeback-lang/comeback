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
		{"an interface value that is lent, lent on as the caller's variable", func(p *Program) {
			p.Funcs[lentReset].Locals[0].Whole = true
		}, "main.main, b0 terminator: _1, an interface value that lends what another value holds, is lent to a call as the caller's variable"},
		{"an exchange with an interface value that is lent", put(lentMain, 1, Stmt{Kind: StmtSwap, Dest: LocalPlace(1), Base: LocalPlace(1)}),
			"a whole value is stored in _1, an interface value that lends what another value holds"},
		{"an interface value that is lent, replaced", func(p *Program) {
			f := &p.Funcs[lentMain]
			f.Locals = append(f.Locals, Local{Kind: LocalTemp, Type: any}, Local{Kind: LocalTemp, Type: any})
			stmts := f.Blocks[0].Stmts
			stmts[len(stmts)-1] = Stmt{Kind: StmtAssign, Rv: RvInterface, Dest: LocalPlace(4), A: Int(2)}
			f.Blocks[0].Stmts = append(stmts, Stmt{Kind: StmtAssign, Rv: RvReplace, Dest: LocalPlace(5), Base: LocalPlace(1), A: Move(LocalPlace(4), any)})
		}, "a whole value is stored in _1, an interface value that lends what another value holds"},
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

// The functions of the program `growers` builds.
const (
	growFill    = 0
	growPut     = 1
	growLiteral = 2
	growThunk   = 3
	growMain    = 4
)

// growers returns a program built by hand, with the type `[]int`:
//
//	func main.fill(dst inout var []int)   gives dst another slice
//	func main.put(dst inout []int)        writes nothing
//	func main.put.func1(dst []int)        a function literal of put that captured dst
//	func main.put.defer1(dst []int)       what the compiler writes for `defer` of the literal
//	func main.main()                      lends its slice to fill, and a window of it to put
//
// The locals of fill and put: _0 dst, _1 a slice of its own, _2 an int, _3 a deferred
// call. The locals of main: _0 xs, _1 a window of xs, _2 an int.
func growers() (Program, types.Type) {
	table := types.New()
	ints := table.Slice(types.Int)
	return growersOf(table, ints)
}

// callers builds the program of growers with a function type in the place of the
// slice: fill takes its parameter by `inout var` and may replace the function value,
// put is lent one to call it, and the local _1 of main holds a function value that
// borrows.
func callers() (Program, types.Type) {
	table := types.New()
	gen := table.Mutating(table.Func([]types.Type{}, []types.Mode{}, []bool{}, false, table.Tuple([]types.Type{types.Int})))
	return growersOf(table, gen)
}

// growersOf builds the program of growers for one type of what is lent.
func growersOf(table types.Table, ints types.Type) (Program, types.Type) {
	spare := Stmt{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(2), A: Int(0)}
	body := func(name string, whole bool, captures int32) Func {
		return Func{
			Name:     name,
			Params:   []int32{0},
			Captures: captures,
			Locals: []Local{
				{Kind: LocalParam, Name: "dst", Type: ints, Ref: true, Whole: whole},
				{Kind: LocalVar, Name: "mine", Type: ints},
				{Kind: LocalTemp, Type: types.Int},
				{Kind: LocalTemp, Type: types.Int, Dependent: true},
			},
			Blocks: []Block{
				{Stmts: []Stmt{spare, spare}, Term: Term{Kind: TermGoto, Then: 1}},
				{Stmts: []Stmt{}, Term: Term{Kind: TermReturn}},
			},
		}
	}
	fill := body("main.fill", true, 0)
	fill.Blocks[0].Stmts[0] = Stmt{Kind: StmtSwap, Dest: LocalPlace(0), Base: LocalPlace(1)}
	lend := func(fn int32, local int32, then int32) Term {
		return Term{Kind: TermCall, Func: fn, Args: []Arg{{Value: Copy(LocalPlace(local), ints), Pass: PassInout}}, Dests: []Place{}, Then: then}
	}
	main := Func{
		Name: "main.main",
		Locals: []Local{
			{Kind: LocalVar, Name: "xs", Type: ints},
			{Kind: LocalTemp, Type: ints, Dependent: true},
			{Kind: LocalTemp, Type: types.Int},
		},
		Blocks: []Block{
			{Stmts: []Stmt{spare}, Term: lend(growFill, 0, 1)},
			{Stmts: []Stmt{spare, {Kind: StmtBorrow, Dest: LocalPlace(1), Base: LocalPlace(0), Mut: true}}, Term: lend(growPut, 1, 2)},
			{Stmts: []Stmt{}, Term: Term{Kind: TermReturn}},
		},
	}
	funcs := []Func{fill, body("main.put", false, 0), body("main.put.func1", false, 1), body("main.put.defer1", false, 0), main}
	return Program{Types: table, File: source.New("growers.cb", ""), Funcs: funcs, Globals: []Global{}, Start: []int32{}, Main: growMain}, ints
}

// TestWindowIsNeverReplaced breaks the program of growers in one way at a time. Each
// gives another slice or another length to something that is only a window of a slice
// which another variable owns: the store would free, or leave behind, storage that the
// owner still refers to. The checker reports such a program; the verifier must name
// each from MIR alone.
func TestWindowIsNeverReplaced(t *testing.T) {
	_, ints := growers()
	exchange := Stmt{Kind: StmtSwap, Dest: LocalPlace(0), Base: LocalPlace(1)}
	lend := func(fn int32, local int32) Term {
		return Term{Kind: TermCall, Func: fn, Args: []Arg{{Value: Copy(LocalPlace(local), ints), Pass: PassInout}}, Dests: []Place{}, Then: 1}
	}
	parameter := "main.put, the parameters: the slice that _0 is a window of is replaced, given another length, or lent as the variable that owns it"
	cases := []struct {
		name  string
		harm  func(p *Program)
		wants string
	}{
		{"an exchange with a parameter that is no `inout var`", func(p *Program) {
			p.Funcs[growPut].Blocks[0].Stmts[0] = exchange
		}, parameter},
		{"the old value of such a parameter freed", func(p *Program) {
			p.Funcs[growPut].Blocks[0].Stmts[0] = Stmt{Kind: StmtDrop, Base: LocalPlace(0)}
		}, parameter},
		{"such a parameter lent on to an `inout var` parameter", func(p *Program) {
			p.Funcs[growPut].Blocks[0].Term = lend(growFill, 0)
		}, parameter},
		{"an exchange by a function literal that captured such a parameter", func(p *Program) {
			p.Funcs[growLiteral].Blocks[0].Stmts[0] = exchange
			p.Funcs[growPut].Blocks[0].Term = lend(growLiteral, 0)
		}, parameter},
		{"an exchange by a deferred function literal that captured such a parameter", func(p *Program) {
			p.Funcs[growLiteral].Blocks[0].Stmts[0] = exchange
			p.Funcs[growThunk].Blocks[0].Term = lend(growLiteral, 0)
			p.Funcs[growPut].Blocks[0].Stmts[0] = Stmt{
				Kind: StmtAssign, Rv: RvDefer, Dest: LocalPlace(3), Func: growThunk,
				Args: []Operand{Copy(LocalPlace(0), ints)}, Passes: []PassKind{PassInout},
			}
		}, parameter},
		{"an exchange by a function literal that captured such a parameter, lent to a deferred call", func(p *Program) {
			p.Funcs[growLiteral].Blocks[0].Stmts[0] = exchange
			p.Funcs[growThunk].Blocks[0].Stmts[0] = Stmt{
				Kind: StmtAssign, Rv: RvClosure, Dest: LocalPlace(3), Func: growLiteral,
				Args: []Operand{Copy(LocalPlace(0), ints)}, Passes: []PassKind{PassInout},
			}
			p.Funcs[growPut].Blocks[0].Stmts[0] = Stmt{
				Kind: StmtAssign, Rv: RvDefer, Dest: LocalPlace(3), Func: growThunk,
				Args: []Operand{Copy(LocalPlace(0), ints)}, Passes: []PassKind{PassInout},
			}
		}, parameter},
		{"a window lent to an `inout var` parameter", func(p *Program) {
			p.Funcs[growMain].Blocks[1].Term.Func = growFill
		}, "_1, a window, is lent to a call as the variable that owns the slice"},
		{"an exchange by a function literal that captured a window", func(p *Program) {
			p.Funcs[growLiteral].Blocks[0].Stmts[0] = exchange
			p.Funcs[growMain].Blocks[1].Term.Func = growLiteral
		}, "a whole value is stored by main.put.func1 through _1, a window of a slice that another variable owns"},
		{"the mark of `inout var` on a parameter that is only read", func(p *Program) {
			p.Funcs[growFill].Locals[0].ReadOnly = true
		}, "_0 is marked as the caller's variable, and is no parameter of a slice, an interface or a function type that is lent for writing"},
		{"the mark of `inout var` on a local", func(p *Program) {
			p.Funcs[growFill].Locals[1].Whole = true
		}, "_1 is marked as the caller's variable, and is no parameter"},
	}
	for _, c := range cases {
		p, _ := growers()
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

// TestLentFunctionIsNeverReplaced breaks the program of callers in one way at a time.
// Each puts another function value in the place of one that is only lent to be called,
// or of one that borrows: the caller may have lent a function value that lives beside
// the places it refers to, and what replaces it, or takes it out, could keep it past
// them. The checker reports such a program; the verifier must name each from MIR alone.
func TestLentFunctionIsNeverReplaced(t *testing.T) {
	sound, gen := callers()
	if problems := Verify(sound); len(problems) != 0 {
		t.Fatalf("the program of callers does not verify: %q", problems)
	}
	exchange := Stmt{Kind: StmtSwap, Dest: LocalPlace(0), Base: LocalPlace(1)}
	lend := func(fn int32, local int32) Term {
		return Term{Kind: TermCall, Func: fn, Args: []Arg{{Value: Copy(LocalPlace(local), gen), Pass: PassInout}}, Dests: []Place{}, Then: 1}
	}
	parameter := "main.put, the parameters: a whole value is stored through _0, a function value that is lent to be called"
	cases := []struct {
		name  string
		harm  func(p *Program)
		wants string
	}{
		{"an exchange with a parameter that is no `inout var`", func(p *Program) {
			p.Funcs[growPut].Blocks[0].Stmts[0] = exchange
		}, parameter},
		{"the old value of such a parameter freed", func(p *Program) {
			p.Funcs[growPut].Blocks[0].Stmts[0] = Stmt{Kind: StmtDrop, Base: LocalPlace(0)}
		}, parameter},
		{"such a parameter lent on to an `inout var` parameter", func(p *Program) {
			p.Funcs[growPut].Blocks[0].Term = lend(growFill, 0)
		}, parameter},
		{"an exchange by a function literal that captured such a parameter", func(p *Program) {
			p.Funcs[growLiteral].Blocks[0].Stmts[0] = exchange
			p.Funcs[growPut].Blocks[0].Term = lend(growLiteral, 0)
		}, parameter},
		{"an exchange by a deferred function literal that captured such a parameter", func(p *Program) {
			p.Funcs[growLiteral].Blocks[0].Stmts[0] = exchange
			p.Funcs[growThunk].Blocks[0].Term = lend(growLiteral, 0)
			p.Funcs[growPut].Blocks[0].Stmts[0] = Stmt{
				Kind: StmtAssign, Rv: RvDefer, Dest: LocalPlace(3), Func: growThunk,
				Args: []Operand{Copy(LocalPlace(0), gen)}, Passes: []PassKind{PassInout},
			}
		}, parameter},
		{"an exchange by a function literal that captured such a parameter, lent to a deferred call", func(p *Program) {
			p.Funcs[growLiteral].Blocks[0].Stmts[0] = exchange
			p.Funcs[growThunk].Blocks[0].Stmts[0] = Stmt{
				Kind: StmtAssign, Rv: RvClosure, Dest: LocalPlace(3), Func: growLiteral,
				Args: []Operand{Copy(LocalPlace(0), gen)}, Passes: []PassKind{PassInout},
			}
			p.Funcs[growPut].Blocks[0].Stmts[0] = Stmt{
				Kind: StmtAssign, Rv: RvDefer, Dest: LocalPlace(3), Func: growThunk,
				Args: []Operand{Copy(LocalPlace(0), gen)}, Passes: []PassKind{PassInout},
			}
		}, parameter},
		{"a function value that borrows lent to an `inout var` parameter", func(p *Program) {
			p.Funcs[growMain].Blocks[1].Term.Func = growFill
		}, "_1, a function value that borrows, is lent to a call as the caller's variable"},
		{"an exchange by a function literal that captured a function value that borrows", func(p *Program) {
			p.Funcs[growLiteral].Blocks[0].Stmts[0] = exchange
			p.Funcs[growMain].Blocks[1].Term.Func = growLiteral
		}, "a whole value is stored by main.put.func1 through _1, a function value that borrows"},
		{"an exchange with a function value that borrows", func(p *Program) {
			p.Funcs[growMain].Blocks[1].Stmts[0] = Stmt{Kind: StmtSwap, Dest: LocalPlace(1), Base: LocalPlace(0)}
		}, "a whole value is stored in _1, a function value that borrows"},
	}
	for _, c := range cases {
		p, _ := callers()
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

// TestBorrowLentAsTheVariable is about a local that stands for a place, as the one
// `row := &grid[i]` declares: lent to a parameter declared `inout var`, it is the place
// it stands for. That is right when the place owns its slice, and the verifier must
// name it from MIR alone when the place is a window, or a parameter that is one.
func TestBorrowLentAsTheVariable(t *testing.T) {
	_, ints := growers()
	lend := func(fn int32, local int32) Term {
		return Term{Kind: TermCall, Func: fn, Args: []Arg{{Value: Copy(LocalPlace(local), ints), Pass: PassInout}}, Dests: []Place{}, Then: 1}
	}
	// stand adds a local that stands for another one to a function, and lends it to
	// fill in the first block.
	stand := func(p *Program, fn int32, of int32) {
		f := p.Funcs[fn]
		f.Locals = append(f.Locals, Local{Kind: LocalVar, Name: "row", Type: ints, Ref: true})
		row := int32(len(f.Locals) - 1)
		f.Blocks[0].Stmts[0] = Stmt{Kind: StmtBorrow, Dest: LocalPlace(row), Base: LocalPlace(of), Mut: true}
		f.Blocks[0].Term = lend(growFill, row)
		p.Funcs[fn] = f
	}
	p, _ := growers()
	stand(&p, growMain, 0)
	if problems := Verify(p); len(problems) != 0 {
		t.Errorf("a borrow of a variable that owns its slice, lent as that variable: %q", problems)
	}
	cases := []struct {
		name  string
		fn    int32
		of    int32
		wants string
	}{
		{"a borrow of a window lent as the variable", growMain, 1,
			"a whole value is stored through _3, which stands for _1, a window of a slice that another variable owns"},
		{"a borrow of a parameter that is no `inout var` lent as the variable", growPut, 0,
			"main.put, the parameters: the slice that _0 is a window of is replaced, given another length, or lent as the variable that owns it"},
	}
	for _, c := range cases {
		p, _ := growers()
		stand(&p, c.fn, c.of)
		found := false
		problems := Verify(p)
		for _, problem := range problems {
			found = found || strings.Contains(problem, c.wants)
		}
		if !found {
			t.Errorf("%s: the verifier says %q, want %q", c.name, problems, c.wants)
		}
	}
}

func TestGrowersVerifies(t *testing.T) {
	p, _ := growers()
	if problems := Verify(p); len(problems) != 0 {
		t.Fatalf("the program as it is: %q", problems)
	}
}

// The functions of the program `askers` builds.
const (
	askSneak = 0
	askMain  = 1
)

// askers returns a program built by hand, with the types `any` and `Pusher`, an
// interface type that lists one method as `inout var`:
//
//	func main.sneak(a inout any)   asks an `any` of its own whether it is a Pusher
//	func main.main()               lends an int for writing as an `any`
//
// The locals of sneak: _0 a, _1 an `any` of its own, _2 a borrow of _1, _3 what the
// test found, a Pusher that lends, _4 an int, _5 an `any` that lends an int, _6 a
// borrow of _5. The locals of main: _0 x, _1 the `any` that is lent x, _2 an int.
func askers() (Program, types.Type, types.Type) {
	table := types.New()
	any := table.Interface([]types.IMethod{}, []types.Type{})
	push := table.Func([]types.Type{types.Int}, []types.Mode{}, []bool{}, false, table.Tuple([]types.Type{}))
	pusher := table.Interface([]types.IMethod{{Name: "Push", Sig: push, Mode: types.ModeInout, Whole: true}}, []types.Type{})
	spare := Stmt{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(4), A: Int(0)}
	sneak := Func{
		Name:   "main.sneak",
		Params: []int32{0},
		Locals: []Local{
			{Kind: LocalParam, Name: "a", Type: any, Ref: true, Dependent: true},
			{Kind: LocalVar, Name: "mine", Type: any},
			{Kind: LocalTemp, Type: any, Ref: true, Dependent: true},
			{Kind: LocalTemp, Type: pusher, Dependent: true},
			{Kind: LocalTemp, Type: types.Int},
			{Kind: LocalTemp, Type: any, Dependent: true},
			{Kind: LocalTemp, Type: any, Ref: true, Dependent: true},
		},
		Blocks: []Block{
			{
				Stmts: []Stmt{
					{Kind: StmtAssign, Rv: RvInterface, Dest: LocalPlace(1), A: Int(7)},
					{Kind: StmtBorrow, Dest: LocalPlace(2), Base: LocalPlace(1), Mut: true},
					{Kind: StmtAssign, Rv: RvInterface, Dest: LocalPlace(5), A: Copy(LocalPlace(4), types.Int), Flag: true, Mut: true},
					{Kind: StmtBorrow, Dest: LocalPlace(6), Base: LocalPlace(5), Mut: true},
				},
				Term: Term{Kind: TermIs, A: Copy(LocalPlace(2), any), Type: pusher, Then: 1, Else: 2},
			},
			{
				Stmts: []Stmt{{Kind: StmtAssign, Rv: RvAs, Dest: LocalPlace(3), A: Copy(LocalPlace(2), any), Flag: true, Mut: true}},
				Term:  Term{Kind: TermGoto, Then: 2},
			},
			{Stmts: []Stmt{}, Term: Term{Kind: TermReturn}},
		},
	}
	sneak.Blocks[0].Stmts = append([]Stmt{spare}, sneak.Blocks[0].Stmts...)
	main := Func{
		Name: "main.main",
		Locals: []Local{
			{Kind: LocalVar, Name: "x", Type: types.Int},
			{Kind: LocalTemp, Type: any, Dependent: true},
			{Kind: LocalTemp, Type: types.Int},
		},
		Blocks: []Block{
			{
				Stmts: []Stmt{
					{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(0), A: Int(1)},
					{Kind: StmtAssign, Rv: RvInterface, Dest: LocalPlace(1), A: Copy(LocalPlace(0), types.Int), Flag: true, Mut: true},
				},
				Term: Term{Kind: TermCall, Func: askSneak, Args: []Arg{{Value: Copy(LocalPlace(1), any), Pass: PassInout}}, Dests: []Place{}, Then: 1},
			},
			{Stmts: []Stmt{}, Term: Term{Kind: TermReturn}},
		},
	}
	return Program{Types: table, File: source.New("askers.cb", ""), Funcs: []Func{sneak, main}, Globals: []Global{}, Start: []int32{}, Main: askMain}, any, pusher
}

func TestAskersVerifies(t *testing.T) {
	p, _, _ := askers()
	if problems := Verify(p); len(problems) != 0 {
		t.Fatalf("the program as it is: %q", problems)
	}
}

// TestLentInterfaceIsNeverAskedToGrow breaks the program of askers in one way at a
// time. Each asks an interface value that only lends what it holds for an interface
// type that lists a method as `inout var`: what it holds may be a window, and the
// method would give another length to a slice that another variable owns. The checker
// reports such a program; the verifier must name each from MIR alone.
func TestLentInterfaceIsNeverAskedToGrow(t *testing.T) {
	_, any, _ := askers()
	// ask puts the test and what stands behind it on the local `from`.
	ask := func(from int32) func(p *Program) {
		return func(p *Program) {
			f := &p.Funcs[askSneak]
			f.Blocks[0].Term.A = Copy(LocalPlace(from), any)
			f.Blocks[1].Stmts[0].A = Copy(LocalPlace(from), any)
		}
	}
	cases := []struct {
		name  string
		harm  func(p *Program)
		wants string
	}{
		{"the parameter is asked", ask(0),
			"main.sneak, the parameters: a whole value is stored through _0, an interface value that lends what the caller's value holds"},
		{"an interface value that lends is asked", ask(5),
			"_5, an interface value that lends what another value holds, is asked for a method that may grow what it holds"},
		{"a borrow of an interface value that lends is asked", ask(6),
			"a whole value is stored through _6, which stands for _5, an interface value that lends what another value holds"},
	}
	for _, c := range cases {
		p, _, _ := askers()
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

// TestSliceHeldByLentInterfaceIsNeverReplaced checks rule 7: a slice that a borrow
// reaches inside an interface value which only lends what it holds may be a window, so
// it is not lent as the variable that owns the slice. The same borrow of what an
// interface value owns is fine. A function value that is reached that way may be one
// that is only lent to be called, and is held to the same.
func TestSliceHeldByLentInterfaceIsNeverReplaced(t *testing.T) {
	build := func(lent bool, called bool) []string {
		table := types.New()
		ints := table.Slice(types.Int)
		if called {
			ints = table.Mutating(table.Func([]types.Type{}, []types.Mode{}, []bool{}, false, table.Tuple([]types.Type{types.Int})))
		}
		any := table.Interface([]types.IMethod{}, []types.Type{})
		fill := Func{
			Name:   "main.fill",
			Params: []int32{0},
			Locals: []Local{{Kind: LocalParam, Name: "dst", Type: ints, Ref: true, Whole: true}},
			Blocks: []Block{{Stmts: []Stmt{}, Term: Term{Kind: TermReturn}}},
		}
		held := Place{Root: 0, Proj: []Proj{{Kind: ProjConcrete, Type: ints}}}
		through := Func{
			Name: "main.through",
			Locals: []Local{
				{Kind: LocalVar, Name: "a", Type: any},
				{Kind: LocalVar, Name: "row", Type: ints, Ref: true},
			},
			Blocks: []Block{
				{
					Stmts: []Stmt{{Kind: StmtBorrow, Dest: LocalPlace(1), Base: held, Mut: true}},
					Term:  Term{Kind: TermCall, Func: 0, Args: []Arg{{Value: Copy(LocalPlace(1), ints), Pass: PassInout}}, Dests: []Place{}, Then: 1},
				},
				{Stmts: []Stmt{}, Term: Term{Kind: TermReturn}},
			},
		}
		if lent {
			through.Params = []int32{0}
			through.Locals[0] = Local{Kind: LocalParam, Name: "a", Type: any, Ref: true}
		}
		return Verify(Program{Types: table, File: source.New("held.cb", ""), Funcs: []Func{fill, through}, Globals: []Global{}, Start: []int32{}, Main: 1})
	}
	wants := "a whole value is stored through _0, an interface value that lends what the caller's value holds"
	for _, called := range []bool{false, true} {
		found := false
		for _, problem := range build(true, called) {
			found = found || strings.Contains(problem, wants)
		}
		if !found {
			t.Errorf("what a lent interface value holds is lent as the caller's variable (a function value: %v): the verifier says %q, want %q", called, build(true, called), wants)
		}
		for _, problem := range build(false, called) {
			if strings.Contains(problem, "an interface value that lends") {
				t.Errorf("what an interface value owns, lent as a variable (a function value: %v): %q", called, problem)
			}
		}
	}
}
