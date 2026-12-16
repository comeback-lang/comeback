package mir

import (
	"testing"

	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/types"
)

// The functions of the program `stopping` builds.
const (
	stopCatch = 0 // calls `recover`
	stopThunk = 1 // runs the deferred call of catch
	stopWork  = 2 // may stop a panic
	stopMain  = 3
)

// The blocks of main.work.
const (
	workReturns = 1 // the call of catch is run, and the function returns
	workPanics  = 3 // the panic of main.main comes here: the deferred call is run
	workBack    = 5 // it was recovered
)

// stopping returns a program built by hand in which one function can stop a panic:
//
//	func main.catch(from unsafe.Pointer)         what a deferred call of it is handed
//	func main.work.defer1(from unsafe.Pointer)   hands the panic on to main.catch
//	func main.work() (out int)                   defers main.catch and calls main.main
//	func main.main()                             calls main.catch, with no panic to hand on
func stopping() Program {
	table := types.New()
	raw := table.Raw(types.Invalid)
	from := Local{Kind: LocalParam, Type: raw}
	catch := Func{Name: "main.catch", Recovers: true, Params: []int32{0}, Locals: []Local{from},
		Blocks: []Block{{Term: Term{Kind: TermReturn}}}}
	thunk := Func{Name: "main.work.defer1", Recovers: true, Made: true, Params: []int32{0}, Locals: []Local{from},
		Blocks: []Block{
			{Term: Term{Kind: TermCall, Func: stopCatch, Args: []Arg{{Value: Copy(LocalPlace(0), raw), Pass: PassCopy}}, Dests: []Place{}, Then: 1}},
			{Term: Term{Kind: TermReturn}},
		}}
	run := func(dest int32) Stmt {
		return Stmt{Kind: StmtAssign, Rv: RvRunDefers, Dest: LocalPlace(dest), Args: []Operand{Copy(LocalPlace(1), types.Int)}}
	}
	work := Func{Name: "main.work", Stops: true, Results: []int32{0},
		Locals: []Local{
			{Kind: LocalResult, Name: "out", Type: types.Int},
			{Kind: LocalTemp, Type: types.Int, Dependent: true},
			{Kind: LocalTemp, Type: types.Int},
			{Kind: LocalTemp, Type: types.Bool},
		},
		Blocks: []Block{
			{Stmts: []Stmt{
				{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(1), A: Int(0)},
				{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(0), A: Zero(types.Int)},
				{Kind: StmtAssign, Rv: RvDefer, Dest: LocalPlace(1), Func: stopThunk},
			}, Term: Term{Kind: TermCall, Func: stopMain, Args: []Arg{}, Dests: []Place{}, Then: workReturns, Unwind: workPanics}},
			{Stmts: []Stmt{run(2)}, Term: Term{Kind: TermAssert, Panic: PanicDeferred, Then: 2, Unwind: 6}},
			{Term: Term{Kind: TermReturn}},
			{Stmts: []Stmt{run(3)}, Term: Term{Kind: TermGoto, Then: 4}},
			{Term: Term{Kind: TermBranch, A: Copy(LocalPlace(3), types.Bool), Then: workBack, Else: 6}},
			{Term: Term{Kind: TermReturn}},
			{Term: Term{Kind: TermResume}},
		}}
	main := Func{Name: "main.main",
		Blocks: []Block{
			{Term: Term{Kind: TermCall, Func: stopCatch, Args: []Arg{{Value: Zero(raw), Pass: PassCopy}}, Dests: []Place{}, Then: 1}},
			{Term: Term{Kind: TermReturn}},
		}}
	return Program{Types: table, File: source.New("stopping.cb", ""), Funcs: []Func{catch, thunk, work, main}, Main: stopMain}
}

// TestRecovery: a panic is handed to a deferred call and to nothing else, and a function
// that stopped one returns.
func TestRecovery(t *testing.T) {
	if problems := Verify(stopping()); len(problems) != 0 {
		t.Fatalf("the program as it is: %q", problems)
	}
	cases := []struct {
		name  string
		harm  func(p *Program)
		wants string
	}{
		{"a parameter that is not there", func(p *Program) {
			p.Funcs[stopCatch].Params = []int32{}
		}, "a function that recovers without a parameter for the panic"},
		{"a parameter of another type", func(p *Program) {
			p.Funcs[stopCatch].Locals[0].Type = types.Int
		}, "a function that recovers without a parameter for the panic"},
		{"a parameter that the program names", func(p *Program) {
			p.Funcs[stopCatch].Locals[0].Name = "from"
		}, "a function that recovers without a parameter for the panic"},
		{"a panic handed on by a function of the program", func(p *Program) {
			p.Funcs[stopThunk].Made = false
		}, "a call of main.catch is given a panic to recover"},
		{"a deferred call that can recover where nothing stops a panic", func(p *Program) {
			p.Funcs[stopWork].Stops = false
		}, "a deferred call of main.work.defer1, which can recover, in a function that stops no panic"},
		{"a function that goes on after the panic it stopped", func(p *Program) {
			p.Funcs[stopWork].Blocks[workBack].Term = Term{Kind: TermCall, Func: stopMain, Args: []Arg{}, Dests: []Place{}, Then: 2, Unwind: 6}
		}, "a function that stopped a panic does more than return"},
		{"a function that returns where nobody asked", func(p *Program) {
			p.Funcs[stopWork].Blocks[4].Term = Term{Kind: TermReturn}
		}, "a block that a panic comes through does more than end locals and go on unwinding"},
		{"an answer that is not the one of the deferred calls", func(p *Program) {
			p.Funcs[stopWork].Blocks[4].Term.A = Zero(types.Bool)
		}, "a block that a panic comes through does more than end locals and go on unwinding"},
	}
	for _, c := range cases {
		p := stopping()
		c.harm(&p)
		t.Run(c.name, func(t *testing.T) {
			named(t, p, c.wants)
		})
	}
}
