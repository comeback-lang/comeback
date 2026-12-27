package mir

import (
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/types"
)

// The locals of main.serve in the program `serving` builds.
const (
	chJobs   = 0  // chan []int
	chText   = 1  // (chan int)?
	chJob    = 2  // []int, which it is given
	chNext   = 3  // []int?, a variable
	chIndex  = 4  // the case that was taken
	chLeft   = 5  // []int?, what a send left
	chCame   = 6  // int?, what was received
	chEmpty  = 7  // []int?, a none
	chOut    = 8  // []int?, what was in next
	chLeft2  = 9  // []int?
	chRef    = 10 // stands for job
	chOpen   = 11 // whether a channel was open
	chOther  = 12 // []int, a variable
	chNumber = 13 // an int
	chNone   = 14 // []int?, a temporary
)

type servingTypes struct {
	ints, maybe, jobs, number types.Type
}

// serving returns a program built by hand that keeps every rule of channels. Its function serve is
// given a channel, one that may be absent, and a job:
//
//	select {
//	case jobs <- job:
//	case <-text:
//	case jobs <- next:	// an optional, which is left empty
//	default:
//	}
//
// Each case has a block of its own, 1 to 4, and the checks of the two that send go on at 5.
func serving() (Program, servingTypes) {
	table := types.New()
	ints := table.Slice(types.Int)
	maybe, number := table.Optional(ints), table.Optional(types.Int)
	jobs, text := table.Chan(ints, types.ChanBoth), table.Optional(table.Chan(types.Int, types.ChanReceives))
	assign := func(local int32, s Stmt) Stmt {
		s.Kind, s.Dest = StmtAssign, LocalPlace(local)
		return s
	}
	sent := func(left int32) Term {
		return Term{Kind: TermAssert, Panic: PanicSend, X: Copy(LocalPlace(left), maybe), Then: 5}
	}
	ending := func(b Block) Block {
		b.Stmts = append(b.Stmts, Stmt{Kind: StmtEnd, Locals: []int32{chNext, chNone}})
		return b
	}
	back := Term{Kind: TermReturn}
	serve := Func{
		Name:   "main.serve",
		Params: []int32{chJobs, chText, chJob},
		Locals: []Local{
			{Kind: LocalParam, Name: "jobs", Type: jobs},
			{Kind: LocalParam, Name: "text", Type: text},
			{Kind: LocalParam, Name: "job", Type: ints},
			{Kind: LocalVar, Name: "next", Type: maybe},
			{Kind: LocalTemp, Type: types.Int},
			{Kind: LocalTemp, Type: maybe},
			{Kind: LocalTemp, Type: number},
			{Kind: LocalTemp, Type: maybe},
			{Kind: LocalTemp, Type: maybe},
			{Kind: LocalTemp, Type: maybe},
			{Kind: LocalTemp, Type: ints, Ref: true, Dependent: true},
			{Kind: LocalTemp, Type: types.Bool},
			{Kind: LocalVar, Name: "other", Type: ints},
			{Kind: LocalVar, Name: "n", Type: types.Int},
			{Kind: LocalTemp, Type: maybe},
		},
		Blocks: []Block{
			{Stmts: []Stmt{
				assign(chNext, Stmt{Rv: RvBuild, Alt: AltAbsent, Args: []Operand{}}),
				assign(chIndex, Stmt{Rv: RvSelect, Flag: true, Args: []Operand{
					Copy(LocalPlace(chJobs), jobs), Copy(LocalPlace(chJob), ints),
					Copy(LocalPlace(chText), text), {},
					Copy(LocalPlace(chJobs), jobs), Copy(LocalPlace(chNext), maybe),
				}}),
			}, Term: Term{Kind: TermSwitch, A: Copy(LocalPlace(chIndex), types.Int), Targets: []int32{1, 2, 3, 4}}},
			{Stmts: []Stmt{assign(chLeft, Stmt{Rv: RvSent, Alt: 0, A: Move(LocalPlace(chJob), ints)})}, Term: sent(chLeft)},
			{Stmts: []Stmt{assign(chCame, Stmt{Rv: RvReceived, Alt: 1})}, Term: back},
			{Stmts: []Stmt{
				assign(chEmpty, Stmt{Rv: RvBuild, Alt: AltAbsent, Args: []Operand{}}),
				assign(chOut, Stmt{Rv: RvReplace, Base: LocalPlace(chNext), A: Move(LocalPlace(chEmpty), maybe)}),
				assign(chLeft2, Stmt{Rv: RvSent, Alt: 2, A: Move(LocalPlace(chOut), maybe)}),
			}, Term: sent(chLeft2)},
			{Stmts: []Stmt{}, Term: back},
			{Stmts: []Stmt{}, Term: back},
		},
	}
	serve.Blocks[2], serve.Blocks[4], serve.Blocks[5] = ending(serve.Blocks[2]), ending(serve.Blocks[4]), ending(serve.Blocks[5])
	main := Func{Name: "main.main", Blocks: []Block{{Stmts: []Stmt{}, Term: back}}}
	return Program{Types: table, File: source.New("serve.cb", ""), Funcs: []Func{serve, main}, Start: []int32{}, Main: 1}, servingTypes{ints, maybe, jobs, number}
}

// TestSelectGivesEachValueAwayOnce hands the verifier the program above, which is right, and then
// others in which one thing is wrong. What a `select` has sent belongs to another goroutine: a
// value that stays with its owner as well, or that leaves it in a case that did not send it, would
// be freed twice, or never.
func TestSelectGivesEachValueAwayOnce(t *testing.T) {
	right := func(p Program) {
		t.Helper()
		if problems := Verify(p); len(problems) > 0 {
			t.Errorf("the verifier found %v", problems)
		}
	}
	probe, st := serving()
	right(probe)
	lent, _ := serving()
	b := &lent.Funcs[0].Blocks[0]
	b.Stmts = []Stmt{b.Stmts[0], {Kind: StmtBorrow, Dest: LocalPlace(chRef), Base: LocalPlace(chJob)}, b.Stmts[1]}
	b.Stmts[2].Args[1] = Copy(LocalPlace(chRef), st.ints)
	right(lent) // the value is looked at through what stands for it
	forever, _ := serving()
	forever.Funcs[0].Blocks = []Block{{Stmts: []Stmt{{Kind: StmtAssign, Dest: LocalPlace(chIndex), Rv: RvSelect, Args: []Operand{}}}, Term: Term{Kind: TermUnreachable}}}
	right(forever)

	for _, test := range []struct {
		name   string
		change func(blocks []Block)
		want   string
	}{
		{"what was sent stays", func(b []Block) {
			b[1] = Block{Stmts: b[5].Stmts, Term: b[5].Term}
		}, "a case of a `select` does something before it says what became of its value"},
		{"the target of a case that sent does nothing", func(b []Block) {
			b[1] = Block{Stmts: []Stmt{}, Term: b[5].Term}
		}, "a case of a `select` does not say what became of its value"},
		{"another value leaves", func(b []Block) {
			b[0].Stmts[0] = Stmt{Kind: StmtAssign, Dest: LocalPlace(chNext), Rv: RvBuild, Alt: AltAbsent, Args: []Operand{}}
			b[1].Stmts[0].A = Move(LocalPlace(chOther), b[1].Stmts[0].A.Type)
		}, "a case of a `select` gives away another value than the one that was sent"},
		{"the value of another type leaves", func(b []Block) {
			b[1].Stmts[0].A = Move(LocalPlace(chNext), b[3].Stmts[2].A.Type)
		}, "a case of a `select` gives away a value of type []int?, and one of type []int was sent"},
		{"the optional is not emptied", func(b []Block) {
			b[3].Stmts = b[3].Stmts[2:]
		}, "a case of a `select` gives away another value than the one that was sent"},
		{"another optional is emptied", func(b []Block) {
			b[3].Stmts[1].Base = LocalPlace(chNone)
		}, "a case of a `select` does something before it says what became of its value"},
		{"the wrong case", func(b []Block) {
			b[1].Stmts[0].Alt = 2
		}, "a case of a `select` does something before it says what became of its value"},
		{"a case that receives sends", func(b []Block) {
			b[0].Term.Targets = []int32{2, 1, 3, 4}
		}, "a case of a `select` does something before it says what became of its value"},
		{"the value stays where it was", func(b []Block) {
			b[1].Stmts[0].A.Kind = OperandCopy
		}, "a value that a case of a `select` has sent stays where it was"},
		{"the default gives a value away", func(b []Block) {
			b[4] = Block{Stmts: b[1].Stmts, Term: b[1].Term}
		}, "what a case of a `select` sent or received is asked for where no such case was taken"},
		{"twice", func(b []Block) {
			b[2].Stmts = append([]Stmt{b[2].Stmts[0]}, b[2].Stmts...)
		}, "what a case of a `select` sent or received is asked for where no such case was taken"},
		{"two ways lead to a case", func(b []Block) {
			b[4].Term = Term{Kind: TermGoto, Then: 2}
		}, "what a case of a `select` does is reached in another way as well"},
		{"two cases with one target", func(b []Block) {
			b[0].Term.Targets = []int32{1, 2, 3, 2}
		}, "what a case of a `select` does is reached in another way as well"},
		{"a way is missing", func(b []Block) {
			b[0].Term.Targets = []int32{1, 2, 3}
		}, "a `select` with 4 ways out does not end in a switch on them"},
		{"no switch follows", func(b []Block) {
			b[0].Term = Term{Kind: TermGoto, Then: 4}
		}, "a `select` with 4 ways out does not end in a switch on them"},
		{"a switch on another number", func(b []Block) {
			b[0].Stmts = b[0].Stmts[:1]
			b[0].Stmts = append(b[0].Stmts, Stmt{Kind: StmtAssign, Dest: LocalPlace(chIndex), Rv: RvUse, A: Int(1)})
		}, "a switch on a number that is not the index of a case"},
		{"something between the choice and the switch", func(b []Block) {
			b[0].Stmts = append(b[0].Stmts, Stmt{Kind: StmtAssign, Dest: LocalPlace(chNumber), Rv: RvUse, A: Int(1)})
		}, "something is done between the choice of a `select` and what follows from it"},
		{"the program goes on after one that waits for ever", func(b []Block) {
			b[0].Stmts[1].Args, b[0].Stmts[1].Flag = []Operand{}, false
			b[0].Term = Term{Kind: TermGoto, Then: 4}
		}, "the program goes on after a `select` that waits for ever"},
		{"nobody looks at what a case sent", func(b []Block) {
			b[1].Term = Term{Kind: TermGoto, Then: 5}
		}, "nothing looks at whether a channel was closed right after a value was sent to it"},
		{"the value of a case has another type", func(b []Block) {
			b[0].Stmts[1].Args[1] = Copy(LocalPlace(chNumber), types.Int)
		}, "a value of type int is sent to a channel of []int"},
		{"a value without a place", func(b []Block) {
			b[0].Stmts[1].Args[1] = Zero(b[0].Stmts[1].Args[1].Type)
		}, "a case of a `select` sends something that no place holds"},
		{"a channel that only receives", func(b []Block) {
			b[0].Stmts[1].Args[3] = Copy(LocalPlace(chNumber), types.Int)
		}, "a channel of type <-chan int is sent to"},
		{"no channel", func(b []Block) {
			b[0].Stmts[1].Args[2] = Copy(LocalPlace(chNumber), types.Int)
		}, "a value of type int, which is no channel, is received from"},
		{"what came has another type", func(b []Block) {
			b[2].Stmts[0].Dest = LocalPlace(chNone)
		}, "what is received from a channel of int is assigned to a place of type []int?"},
		{"what was not sent has another type", func(b []Block) {
			b[1].Stmts[0].Dest = LocalPlace(chCame)
		}, "what is left of a value of type []int is assigned to a place of type int?"},
		{"a channel without a place", func(b []Block) {
			b[0].Stmts[1].Args[0] = Zero(b[0].Stmts[1].Args[0].Type)
		}, "a case of a `select` waits for a channel that no place holds"},
		{"something is left in the place", func(b []Block) {
			b[3].Stmts[1].A = Move(LocalPlace(chNone), b[3].Stmts[1].A.Type)
		}, "a case of a `select` leaves something in the place whose value it sent"},
		{"half a case", func(b []Block) {
			b[0].Stmts[1].Args = b[0].Stmts[1].Args[:5]
		}, "a `select` with half a case"},
	} {
		p, _ := serving()
		test.change(p.Funcs[0].Blocks)
		problems := strings.Join(Verify(p), "\n")
		if !strings.Contains(problems, test.want) {
			t.Errorf("%s: the verifier found\n%s\nand not %q", test.name, problems, test.want)
		}
	}
}

// TestSelectSendsAnOptional is about a channel of optionals. What a send leaves is an optional of
// what the channel carries, and here that has two of them, one in the other.
func TestSelectSendsAnOptional(t *testing.T) {
	program := func() Program {
		p, st := serving()
		only := p.Types.Chan(st.maybe, types.ChanBoth)
		p.Funcs[0].Locals[chJobs].Type = only
		b := p.Funcs[0].Blocks
		b[0].Stmts[1].Args = []Operand{Copy(LocalPlace(chJobs), only), b[0].Stmts[1].Args[5]}
		b[0].Term.Targets = []int32{3, 4}
		b[3].Stmts = []Stmt{{Kind: StmtAssign, Dest: LocalPlace(chLeft2), Rv: RvSent, Alt: 0, A: Move(LocalPlace(chNext), st.maybe)}}
		b[1], b[2] = b[5], b[5]
		return p
	}
	p := program()
	if problems := strings.Join(Verify(p), "\n"); !strings.Contains(problems, "what was not sent to a channel of []int? is assigned to a place of type []int?") {
		t.Errorf("the verifier found\n%s", problems)
	}
	p = program()
	left := p.Types.Optional(p.Funcs[0].Locals[chLeft2].Type)
	p.Funcs[0].Locals[chLeft2].Type = left
	p.Funcs[0].Blocks[3].Term.X.Type = left
	if problems := Verify(p); len(problems) > 0 {
		t.Errorf("the verifier found %v", problems)
	}
}

// TestSelectFindsItsPlaceAgain hands the last look at the borrows a `select` whose case is lent
// what it sends, with something done between the loan and the choice. The case finds the place
// again once it is taken: nothing that leads there may have got another value.
func TestSelectFindsItsPlaceAgain(t *testing.T) {
	program := func(sent Place, between Stmt) Program {
		p, st := serving()
		b := p.Funcs[0].Blocks
		choice := b[0].Stmts[1]
		choice.Args[1] = Copy(LocalPlace(chRef), st.ints)
		b[1].Stmts[0].A = Move(sent, st.ints)
		// The turn that the loan is made in, one that may be left out, and the choice.
		b[0].Stmts = []Stmt{b[0].Stmts[0], {Kind: StmtBorrow, Dest: LocalPlace(chRef), Base: sent}}
		b = append(b, Block{Stmts: []Stmt{between}, Term: Term{Kind: TermGoto, Then: 7}}, Block{Stmts: []Stmt{choice}, Term: b[0].Term})
		b[0].Term = Term{Kind: TermBranch, A: Copy(LocalPlace(chOpen), types.Bool), Then: 6, Else: 7}
		p.Funcs[0].Blocks = b
		return p
	}
	const found = "what a case of a `select` sends is found in another place before the choice"
	number := func(local int32) Stmt {
		return Stmt{Kind: StmtAssign, Dest: LocalPlace(local), Rv: RvUse, A: Int(1)}
	}
	element := Place{Root: chJobs, Proj: []Proj{{Kind: ProjIndex, Local: chNumber}}}
	for _, test := range []struct {
		name    string
		sent    Place
		between Stmt
		wrong   bool
	}{
		{"another number", LocalPlace(chJob), number(chNumber), false},
		{"the variable", LocalPlace(chJob), Stmt{Kind: StmtAssign, Dest: LocalPlace(chJob), Rv: RvBuild, Args: []Operand{}}, true},
		{"the borrow that leads there", LocalPlace(chJob), Stmt{Kind: StmtBorrow, Dest: LocalPlace(chJob), Base: LocalPlace(chOther)}, true},
		{"the index of the element", element, number(chNumber), true},
		{"another index", element, number(chIndex), false},
		{"what the element is in", element, Stmt{Kind: StmtAssign, Dest: LocalPlace(chJobs), Rv: RvMakeChan, A: Int(1)}, true},
	} {
		problems := strings.Join(VerifyBorrows(program(test.sent, test.between)), "\n")
		if strings.Contains(problems, found) != test.wrong {
			t.Errorf("%s: the verifier found\n%s", test.name, problems)
		}
	}
	// The loan is made again in every turn, after what the turn before it changed.
	p := program(LocalPlace(chJob), number(chNumber))
	b := p.Funcs[0].Blocks
	b[2].Stmts = append(b[2].Stmts, Stmt{Kind: StmtAssign, Dest: LocalPlace(chJob), Rv: RvBuild, Args: []Operand{}})
	b[2].Term = Term{Kind: TermGoto, Then: 0}
	if problems := strings.Join(VerifyBorrows(p), "\n"); strings.Contains(problems, found) {
		t.Errorf("a loan of every turn: the verifier found\n%s", problems)
	}
}

// TestSendsAreLookedAt does the same for a send, a `close` and a receive that stand by themselves.
func TestSendsAreLookedAt(t *testing.T) {
	program := func() (Program, []Block, servingTypes) {
		p, st := serving()
		job := Stmt{Kind: StmtAssign, Dest: LocalPlace(chLeft), Rv: RvSend, A: Copy(LocalPlace(chJobs), st.jobs), B: Move(LocalPlace(chJob), st.ints)}
		shut := Stmt{Kind: StmtAssign, Dest: LocalPlace(chOpen), Rv: RvClose, A: Copy(LocalPlace(chJobs), st.jobs)}
		came := Stmt{Kind: StmtAssign, Dest: LocalPlace(chNone), Rv: RvReceive, A: Copy(LocalPlace(chJobs), st.jobs)}
		p.Funcs[0].Blocks = []Block{
			{Stmts: []Stmt{job}, Term: Term{Kind: TermAssert, Panic: PanicSend, X: Copy(LocalPlace(chLeft), st.maybe), Then: 1}},
			{Stmts: []Stmt{shut}, Term: Term{Kind: TermAssert, Panic: PanicClose, X: Copy(LocalPlace(chOpen), types.Bool), Then: 2}},
			{Stmts: []Stmt{came, {Kind: StmtEnd, Locals: []int32{chNone}}}, Term: Term{Kind: TermReturn}},
		}
		return p, p.Funcs[0].Blocks, st
	}
	p, _, _ := program()
	if problems := Verify(p); len(problems) > 0 {
		t.Errorf("the verifier found %v", problems)
	}
	for _, test := range []struct {
		name   string
		change func(p *Program, b []Block, st servingTypes)
		want   string
	}{
		{"nobody looks at a send", func(p *Program, b []Block, st servingTypes) {
			b[0].Term = Term{Kind: TermGoto, Then: 1}
		}, "nothing looks at whether a channel was closed right after a value was sent to it"},
		{"nobody looks at a `close`", func(p *Program, b []Block, st servingTypes) {
			b[1].Term = Term{Kind: TermGoto, Then: 2}
		}, "nothing looks at whether a channel was closed right after a value was sent to it, or after it was closed"},
		{"something in between", func(p *Program, b []Block, st servingTypes) {
			b[0].Stmts = append(b[0].Stmts, Stmt{Kind: StmtAssign, Dest: LocalPlace(chNumber), Rv: RvBinary, Op: OpAdd, A: Int(1), B: Int(2)})
		}, "nothing looks at whether a channel was closed right after a value was sent to it"},
		{"a check without a send", func(p *Program, b []Block, st servingTypes) {
			b[0].Stmts[0] = Stmt{Kind: StmtAssign, Dest: LocalPlace(chLeft), Rv: RvBuild, Alt: AltAbsent, Args: []Operand{}}
		}, "a check of what a send or a `close` said does not come right after it"},
		{"the check of a send after a `close`", func(p *Program, b []Block, st servingTypes) {
			b[1].Term.Panic, b[1].Term.X = PanicSend, Copy(LocalPlace(chNext), st.maybe)
		}, "nothing looks at whether a channel was closed right after a value was sent to it, or after it was closed"},
		{"what was sent stays", func(p *Program, b []Block, st servingTypes) {
			b[0].Stmts[0].B.Kind = OperandCopy
		}, "is copied, not moved, where it is stored in a channel"},
		{"another type is sent", func(p *Program, b []Block, st servingTypes) {
			b[0].Stmts[0].B = Copy(LocalPlace(chNumber), types.Int)
		}, "a value of type int is sent to a channel of []int"},
		{"a channel that only receives is closed", func(p *Program, b []Block, st servingTypes) {
			only := p.Types.Chan(st.ints, types.ChanReceives)
			p.Funcs[0].Locals[chJobs].Type = only
			b[0].Stmts[0].A.Type, b[1].Stmts[0].A.Type, b[2].Stmts[0].A.Type = only, only, only
		}, "a channel of type <-chan []int is closed"},
		{"a channel that only sends is received from", func(p *Program, b []Block, st servingTypes) {
			only := p.Types.Chan(st.ints, types.ChanSends)
			p.Funcs[0].Locals[chJobs].Type = only
			b[0].Stmts[0].A.Type, b[1].Stmts[0].A.Type, b[2].Stmts[0].A.Type = only, only, only
		}, "a channel of type chan<- []int is received from"},
		{"what comes goes to another type", func(p *Program, b []Block, st servingTypes) {
			b[2].Stmts[0].Dest = LocalPlace(chCame)
		}, "what is received from a channel of []int is assigned to a place of type int?"},
	} {
		p, b, st := program()
		test.change(&p, b, st)
		problems := strings.Join(Verify(p), "\n")
		if !strings.Contains(problems, test.want) {
			t.Errorf("%s: the verifier found\n%s\nand not %q", test.name, problems, test.want)
		}
	}
}
