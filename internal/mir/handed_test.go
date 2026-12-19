package mir

import (
	"testing"

	"github.com/comeback-lang/comeback/internal/types"
)

// The blocks that taking adds to main.work of the program `stopping`.
const (
	workAsks  = 7 // the panic of main.main comes here: did the body of a loop return?
	workTakes = 8 // it did: what it handed over becomes the result
)

// taking returns the program `stopping` with what a loop over a function adds to the
// function that can stop a panic: a local that the body of the loop hands the value of
// its `return` in, and, where a panic leaves the loop, the blocks that take the value
// over as the result before the deferred call runs.
func taking() Program {
	p := stopping()
	work := p.Funcs[stopWork]
	opt := p.Types.Optional(types.Int)
	work.Locals = append(work.Locals, Local{Kind: LocalTemp, Type: opt}, Local{Kind: LocalTemp, Type: types.Int})
	work.Handed = []int32{4, 5}
	stmts := []Stmt{{Kind: StmtAssign, Rv: RvBuild, Dest: LocalPlace(4), Alt: AltAbsent, Args: []Operand{}}}
	stmts = append(stmts, work.Blocks[0].Stmts...)
	work.Blocks[0].Stmts = stmts
	work.Blocks[0].Term.Unwind = workAsks
	targets := make([]int32, 2)
	targets[AltPresent], targets[AltAbsent] = workTakes, workPanics
	work.Blocks = append(work.Blocks,
		Block{Term: Term{Kind: TermSwitch, A: Copy(LocalPlace(4), opt), Targets: targets}},
		Block{Stmts: []Stmt{
			{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(5), A: Copy(Payload(4, AltPresent), types.Int)},
			{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(0), A: Copy(LocalPlace(5), types.Int)},
		}, Term: Term{Kind: TermGoto, Then: workPanics}})
	p.Funcs[stopWork] = work
	return p
}

// TestTakingOver: where a panic leaves a loop over a function, the function that can
// stop the panic takes over what the body of the loop returned, before its deferred
// calls run and from the locals that are there for it, and does nothing else there.
func TestTakingOver(t *testing.T) {
	if problems := Verify(taking()); len(problems) != 0 {
		t.Fatalf("the program as it is: %q", problems)
	}
	const more = "a block that a panic comes through does more than end locals and go on unwinding"
	cases := []struct {
		name  string
		harm  func(p *Program)
		wants string
	}{
		{"a switch on a local that no body hands anything in", func(p *Program) {
			p.Funcs[stopWork].Handed = []int32{5}
		}, more},
		{"a value that comes from somewhere else", func(p *Program) {
			p.Funcs[stopWork].Blocks[workTakes].Stmts[1].A = Copy(LocalPlace(2), types.Int)
		}, more},
		{"a value taken over after the deferred calls have run", func(p *Program) {
			work := p.Funcs[stopWork]
			work.Blocks[0].Term.Unwind = workPanics
			work.Blocks[workPanics].Term.Then = workAsks
			targets := make([]int32, 2)
			targets[AltPresent], targets[AltAbsent] = workTakes, 4
			work.Blocks[workAsks].Term.Targets = targets
			work.Blocks[workTakes].Term.Then = 4
		}, more},
	}
	for _, c := range cases {
		p := taking()
		c.harm(&p)
		t.Run(c.name, func(t *testing.T) {
			named(t, p, c.wants)
		})
	}
}
