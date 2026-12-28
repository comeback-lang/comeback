package mir

import (
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/types"
)

// foreign returns a program built by hand in which main calls a function of C from
// inside its one `unsafe` block, which goes from 5 to 60, and reads the number of the
// last error:
//
//	extern func main.abs(_0 int32) int32
//	    _1 = extern abs(_0)
//	func main.main()
//	    _0 = call main.abs(0)    at 30..40
//	    _0 = errno
func foreign() Program {
	table := types.New()
	abs := Func{
		Name:   "main.abs",
		Extern: "abs",
		Locals: []Local{
			{Kind: LocalParam, Name: "n", Type: types.Int32},
			{Kind: LocalResult, Type: types.Int32},
		},
		Params:       []int32{0},
		Results:      []int32{1},
		UnsafeBlocks: []source.Span{},
		Blocks: []Block{{
			Stmts: []Stmt{{Kind: StmtAssign, Rv: RvExtern, Dest: LocalPlace(1)}},
			Term:  Term{Kind: TermReturn},
		}},
	}
	zero := Arg{Value: Zero(types.Int32)}
	main := Func{
		Name: "main.main",
		Locals: []Local{
			{Kind: LocalTemp, Type: types.Int32},
			{Kind: LocalVar, Name: "f", Type: table.Func([]types.Type{types.Int32}, []types.Mode{types.ModeDefault}, []bool{false}, false, table.Tuple([]types.Type{types.Int32}))},
			{Kind: LocalTemp, Type: types.Int},
		},
		UnsafeBlocks: []source.Span{{Start: 5, End: 60}},
		Blocks: []Block{
			{Stmts: []Stmt{}, Term: Term{Kind: TermCall, Func: 0, Args: []Arg{zero}, Dests: []Place{LocalPlace(0)}, Then: 1, Span: source.Span{Start: 30, End: 40}}},
			{Stmts: []Stmt{{Kind: StmtAssign, Rv: RvErrno, Dest: LocalPlace(0)}}, Term: Term{Kind: TermReturn}},
		},
	}
	return Program{Types: table, Funcs: []Func{abs, main}, Globals: []Global{}, Start: []int32{}, Main: 1}
}

func TestForeignVerifies(t *testing.T) {
	if problems := Verify(foreign()); len(problems) != 0 {
		t.Fatalf("the program does not verify:\n%s", strings.Join(problems, "\n"))
	}
}

// TestVerifyHoldsAFunctionOfCToItsForm is the second net of `extern func`. The checker
// lets only an `unsafe` block call a function of C, makes no value of one and accepts
// in its signature only values that C has; the verifier holds the program it is given
// to the same rules, and holds the function that stands for the C function to the one
// form the emitter knows: one call, of its own parameters, into its own result.
func TestVerifyHoldsAFunctionOfCToItsForm(t *testing.T) {
	call := Stmt{Kind: StmtAssign, Rv: RvExtern, Dest: LocalPlace(0)}
	for _, tc := range []struct {
		name   string
		change func(p *Program)
		want   string
	}{
		{"the call stands before the block", func(p *Program) { p.Funcs[1].Blocks[0].Term.Span = source.Span{Start: 1, End: 4} }, "a call of main.abs, a function of C, stands outside every `unsafe` block"},
		{"the call has no span", func(p *Program) { p.Funcs[1].Blocks[0].Term.Span = source.Span{} }, "a call of main.abs, a function of C, stands outside every `unsafe` block"},
		{"the caller has no block", func(p *Program) { p.Funcs[1].UnsafeBlocks = []source.Span{} }, "a call of main.abs, a function of C, stands outside every `unsafe` block"},
		{"a deferred call outside the block", func(p *Program) {
			p.Funcs[1].Blocks[1].Stmts = []Stmt{{Kind: StmtAssign, Rv: RvDefer, Dest: LocalPlace(2), Func: 0, Args: []Operand{Zero(types.Int32)}, Passes: []PassKind{PassCopy}, Span: source.Span{Start: 62, End: 70}}}
		}, "a deferred call of main.abs, a function of C, stands outside every `unsafe` block"},
		{"a function value", func(p *Program) {
			p.Funcs[1].Blocks[1].Stmts = []Stmt{{Kind: StmtAssign, Rv: RvClosure, Dest: LocalPlace(1), Func: 0, Args: []Operand{}, Passes: []PassKind{}, Flag: true, Span: source.Span{Start: 10, End: 14}}}
		}, "a function value of main.abs, a function of C"},
		{"the program starts in one", func(p *Program) { p.Main = 0 }, "the program starts in"},
		{"one runs before main", func(p *Program) { p.Start = []int32{0} }, "runs before main"},
		{"a call of C in another function", func(p *Program) {
			p.Funcs[1].Blocks[1].Stmts = []Stmt{call}
		}, "a call of a function of C in a function that is not declared for one"},
		{"no call", func(p *Program) { p.Funcs[0].Blocks[0].Stmts = []Stmt{} }, "a function declared for the function abs of C that is not that one call"},
		{"two calls", func(p *Program) {
			p.Funcs[0].Blocks[0].Stmts = []Stmt{p.Funcs[0].Blocks[0].Stmts[0], p.Funcs[0].Blocks[0].Stmts[0]}
		}, "a function declared for the function abs of C that is not that one call"},
		{"a statement beside the call", func(p *Program) {
			p.Funcs[0].Blocks[0].Stmts = []Stmt{{Kind: StmtAssign, Rv: RvErrno, Dest: LocalPlace(1)}, p.Funcs[0].Blocks[0].Stmts[0]}
		}, "a function declared for the function abs of C that is not that one call"},
		{"a parameter that C has not", func(p *Program) { p.Funcs[0].Locals[0].Type = types.Int }, "parameter 1 of the function abs of C is no value that C has"},
		{"a string parameter", func(p *Program) { p.Funcs[0].Locals[0].Type = types.String }, "parameter 1 of the function abs of C is no value that C has"},
		{"a parameter that is lent", func(p *Program) { p.Funcs[0].Locals[0].Ref = true }, "parameter 1 of the function abs of C is no value that C has"},
		{"a result that C has not", func(p *Program) { p.Funcs[0].Locals[1].Type = types.Bool }, "the result of the function abs of C is no value that C has, or goes elsewhere"},
		{"the result goes to the parameter", func(p *Program) { p.Funcs[0].Blocks[0].Stmts[0].Dest = LocalPlace(0) }, "the result of the function abs of C is no value that C has, or goes elsewhere"},
		{"the result goes to no local", func(p *Program) { p.Funcs[0].Blocks[0].Stmts[0].Dest = LocalPlace(9) }, "the result of the function abs of C goes to something that is no local"},
		{"several results", func(p *Program) { p.Funcs[0].Results = []int32{1, 1} }, "a function declared for the function abs of C with captures or several results"},
		{"captures", func(p *Program) { p.Funcs[0].Captures = 1 }, "a function declared for the function abs of C with captures or several results"},
		{"no result and no temporary", func(p *Program) { p.Funcs[0].Results = []int32{} }, "the function abs of C returns nothing, and its call is assigned to something that is no temporary of type int"},
		{"the number of the last error as an int", func(p *Program) { p.Funcs[1].Blocks[1].Stmts[0].Dest = LocalPlace(2) }, "the number of the last error of C is assigned to a place of type int"},
	} {
		p := foreign()
		tc.change(&p)
		problems := strings.Join(Verify(p), "\n")
		if !strings.Contains(problems, tc.want) {
			t.Errorf("%s: want a finding with %q, got:\n%s", tc.name, tc.want, problems)
		}
	}
}

// TestVerifyHoldsACallOfCToWhatItTakesOver checks the second net of a `sink` parameter with a cleanup
// method: the call of C moves it, so that nothing cleans it up a second time, and moves nothing
// else.
func TestVerifyHoldsACallOfCToWhatItTakesOver(t *testing.T) {
	taken := func() Program {
		p := foreign()
		fd := p.Types.NewNamed("Fd", 0)
		p.Types.SetUnderlying(fd, types.Int32)
		p.Types.AddMethod(fd, types.Method{Name: types.Cleanup, Mode: types.ModeInout, Func: 1})
		p.Funcs[0].Locals[0].Type = fd
		p.Funcs[0].Blocks[0].Stmts[0].Args = []Operand{Move(LocalPlace(0), fd)}
		p.Funcs[1].Locals = append(p.Funcs[1].Locals, Local{Kind: LocalVar, Name: "fd", Type: fd})
		p.Funcs[1].Blocks[0].Term.Args = []Arg{{Value: Move(LocalPlace(3), fd), Pass: PassMove}}
		return p
	}
	if problems := Verify(taken()); len(problems) != 0 {
		t.Fatalf("the program does not verify:\n%s", strings.Join(problems, "\n"))
	}
	not := "parameter 1 of the function abs of C has a cleanup method, and the call does not take it over"
	other := "the call of the function abs of C takes over something that is no parameter with a cleanup method"
	for _, tc := range []struct {
		name   string
		change func(p *Program)
		want   string
	}{
		{"nothing is moved", func(p *Program) { p.Funcs[0].Blocks[0].Stmts[0].Args = []Operand{} }, not},
		{"the parameter is copied", func(p *Program) { p.Funcs[0].Blocks[0].Stmts[0].Args[0].Kind = OperandCopy }, not},
		{"another local is moved", func(p *Program) { p.Funcs[0].Blocks[0].Stmts[0].Args[0].Place.Root = 1 }, not},
		{"it is moved twice", func(p *Program) {
			s := p.Funcs[0].Blocks[0].Stmts
			s[0].Args = append(s[0].Args, s[0].Args[0])
		}, other},
		{"a number is moved", func(p *Program) { p.Funcs[0].Locals[0].Type = types.Int32 }, other},
		{"a parameter that is lent", func(p *Program) { p.Funcs[0].Locals[0].Ref = true }, "parameter 1 of the function abs of C is no value that C has"},
	} {
		p := taken()
		tc.change(&p)
		problems := strings.Join(Verify(p), "\n")
		if !strings.Contains(problems, tc.want) {
			t.Errorf("%s: want a finding with %q, got:\n%s", tc.name, tc.want, problems)
		}
	}
}
