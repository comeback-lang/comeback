package mir

import (
	"testing"

	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/types"
)

// The functions of the program `handing` builds.
const (
	handLiteral = 0 // the deferred literal, which reads the result
	handThunk   = 1 // runs the deferred call of it
	handLoad    = 2 // makes the result
	handWork    = 3 // hands its result to the literal
	handMain    = 4
)

// handing returns a program built by hand in which a deferred literal is handed a result
// through a holder:
//
//	func main.work.func1(out inout (*int)?, from unsafe.Pointer)   claims that the holder is full
//	func main.work.defer1(out inout (*int)?, from unsafe.Pointer)  calls it
//	func main.load() *int
//	func main.work() (out *int)     defers the literal and calls main.load
//	func main.main()
func handing() Program {
	table := types.New()
	raw := table.Raw(types.Invalid)
	pointer := table.Pointer(types.Int)
	optional := table.Optional(pointer)
	from := Local{Kind: LocalParam, Type: raw}
	literal := Func{Name: "main.work.func1", Recovers: true, Captures: 1, Params: []int32{0, 1},
		Locals: []Local{{Kind: LocalParam, Name: "out", Type: optional, Ref: true, Holder: HolderReturned}, from},
		Blocks: []Block{
			{Term: Term{Kind: TermAssert, Panic: PanicHeld, X: Copy(LocalPlace(0), optional), Then: 1}},
			{Term: Term{Kind: TermReturn}},
		}}
	thunk := Func{Name: "main.work.defer1", Recovers: true, Made: true, Captures: 1, Params: []int32{0, 1},
		Locals: []Local{{Kind: LocalParam, Type: optional, Ref: true}, from},
		Blocks: []Block{
			{Term: Term{Kind: TermCall, Func: handLiteral, Args: []Arg{
				{Value: Copy(LocalPlace(0), optional), Pass: PassInout}, {Value: Copy(LocalPlace(1), raw), Pass: PassCopy}},
				Dests: []Place{}, Then: 1}},
			{Term: Term{Kind: TermReturn}},
		}}
	load := Func{Name: "main.load", Results: []int32{0}, Locals: []Local{{Kind: LocalResult, Type: pointer}},
		Blocks: []Block{
			{Stmts: []Stmt{{Kind: StmtAssign, Rv: RvNew, Dest: LocalPlace(0), A: Int(1)}}, Term: Term{Kind: TermReturn}},
		}}
	run := func(dest int32) Stmt {
		return Stmt{Kind: StmtAssign, Rv: RvRunDefers, Dest: LocalPlace(dest), Args: []Operand{Copy(LocalPlace(1), types.Int)}}
	}
	fill := Stmt{Kind: StmtAssign, Rv: RvBuild, Alt: AltPresent, Dest: LocalPlace(2), Args: []Operand{Move(LocalPlace(0), pointer)}}
	perhaps := fill
	perhaps.Flag = true
	perhaps.Args = []Operand{Move(LocalPlace(0), pointer)}
	back := []Stmt{{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(0), A: Move(Payload(2, AltPresent), pointer)}, {Kind: StmtEnd, Locals: []int32{2}}}
	full := Term{Kind: TermAssert, Panic: PanicHeld, X: Copy(LocalPlace(2), optional)}
	after := func(t Term, then int32) Term {
		t.Then = then
		return t
	}
	work := Func{Name: "main.work", Stops: true, Results: []int32{0},
		Locals: []Local{
			{Kind: LocalResult, Name: "out", Type: pointer},
			{Kind: LocalTemp, Type: types.Int, Dependent: true},
			{Kind: LocalTemp, Name: "out", Type: optional, Holder: HolderOpen},
			{Kind: LocalTemp, Type: types.Int},
			{Kind: LocalTemp, Type: types.Bool},
		},
		Blocks: []Block{
			{Stmts: []Stmt{
				{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(1), A: Int(0)},
				{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(2), A: Zero(optional)},
				{Kind: StmtAssign, Rv: RvDefer, Dest: LocalPlace(1), Func: handThunk, Args: []Operand{Copy(LocalPlace(2), optional)}, Passes: []PassKind{PassInout}},
			}, Term: Term{Kind: TermCall, Func: handLoad, Args: []Arg{}, Dests: []Place{LocalPlace(0)}, Then: 1, Unwind: 4}},
			{Stmts: []Stmt{fill, run(3)}, Term: Term{Kind: TermAssert, Panic: PanicDeferred, Then: 2, Unwind: 8}},
			{Term: after(full, 3)},
			{Stmts: back, Term: Term{Kind: TermReturn}},
			{Stmts: []Stmt{perhaps, run(4)}, Term: Term{Kind: TermGoto, Then: 5}},
			{Term: Term{Kind: TermBranch, A: Copy(LocalPlace(4), types.Bool), Then: 6, Else: 8}},
			{Term: after(full, 7)},
			{Stmts: back, Term: Term{Kind: TermReturn}},
			{Stmts: []Stmt{{Kind: StmtEnd, Locals: []int32{2}}}, Term: Term{Kind: TermResume}},
		}}
	main := Func{Name: "main.main", Blocks: []Block{{Term: Term{Kind: TermReturn}}}}
	return Program{Types: table, File: source.New("handing.cb", ""), Funcs: []Func{literal, thunk, load, work, main}, Main: handMain}
}

// TestHolders: a holder is an optional that stands for a result, filled by the function and
// handed to a literal, and nothing else is built or checked as one.
func TestHolders(t *testing.T) {
	if problems := Verify(handing()); len(problems) != 0 {
		t.Fatalf("the program as it is: %q", problems)
	}
	const (
		noHolder = "a holder of a result that is no optional with the name of the result"
		notOwn   = "a holder of a result that is neither captured nor the function's own"
		perhaps  = "a value that is built only if what it is built from is there, and that is no holder of a result"
		unheld   = "a check that something holds a value which is no holder"
		lost     = "a holder that a literal was handed may lose its value"
	)
	cases := []struct {
		name  string
		harm  func(p *Program)
		wants string
	}{
		{"a holder that is no optional", func(p *Program) {
			p.Funcs[handWork].Locals[3].Holder = HolderOpen
			p.Funcs[handWork].Locals[3].Name = "n"
		}, noHolder},
		{"a holder without the name of its result", func(p *Program) {
			p.Funcs[handWork].Locals[2].Name = ""
		}, noHolder},
		{"a holder that a literal is not lent", func(p *Program) {
			p.Funcs[handLiteral].Captures = 0
		}, notOwn},
		{"a holder of a function that says what only a literal knows", func(p *Program) {
			p.Funcs[handWork].Locals[2].Holder = HolderFull
		}, notOwn},
		{"a local that is filled perhaps, and is no holder", func(p *Program) {
			p.Funcs[handWork].Locals[2].Holder = NotHolder
		}, perhaps},
		{"a holder filled perhaps with a copy", func(p *Program) {
			p.Funcs[handWork].Blocks[4].Stmts[0].Args[0].Kind = OperandCopy
		}, perhaps},
		{"a holder that is made empty perhaps", func(p *Program) {
			s := &p.Funcs[handWork].Blocks[4].Stmts[0]
			s.Alt, s.Args = AltAbsent, []Operand{}
		}, perhaps},
		{"a literal that empties its holder", func(p *Program) {
			f := &p.Funcs[handLiteral]
			f.Blocks[1].Stmts = []Stmt{{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(0), A: Zero(f.Locals[0].Type)}}
		}, lost},
		{"a literal that builds none in its holder", func(p *Program) {
			p.Funcs[handLiteral].Blocks[1].Stmts = []Stmt{{Kind: StmtAssign, Rv: RvBuild, Alt: AltAbsent, Dest: LocalPlace(0), Args: []Operand{}}}
		}, lost},
		{"a literal that frees what its holder holds", func(p *Program) {
			p.Funcs[handLiteral].Blocks[1].Stmts = []Stmt{{Kind: StmtDrop, Base: LocalPlace(0)}}
		}, lost},
		{"a literal that lends its holder as a whole to be written", func(p *Program) {
			f := &p.Funcs[handLiteral]
			f.Blocks[0].Term = p.Funcs[handThunk].Blocks[0].Term
		}, lost},
		{"a claim about what is no holder", func(p *Program) {
			p.Funcs[handLiteral].Locals[0].Holder = NotHolder
		}, unheld},
	}
	for _, c := range cases {
		p := handing()
		c.harm(&p)
		t.Run(c.name, func(t *testing.T) {
			named(t, p, c.wants)
		})
	}
}
