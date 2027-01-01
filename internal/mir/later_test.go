package mir

import (
	"testing"

	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/types"
)

// TestWhatABodyHasBehindALead checks UsedBehind: what the body of a loop over a function does with a literal that it captured,
// once it has led a borrow on. The body has the literal in local 0 and the slot of the borrow in local 1. Its variable for the
// borrow is local 2, and local 3 is what the slot is given back.
func TestWhatABodyHasBehindALead(t *testing.T) {
	const (
		lit   = 0
		slot  = 1
		cur   = 2
		back  = 3
		inner = 4 // the body of a loop inside of this one
		more  = 5
		n     = 6
	)
	table := types.New()
	at := table.Borrow(types.Int, true, false)
	fn := table.Func([]types.Type{}, []types.Mode{}, []bool{}, false, table.Tuple([]types.Type{}))
	ret := Term{Kind: TermReturn}
	lead := Stmt{Kind: StmtBorrow, Dest: LocalPlace(cur), Base: LocalPlace(n)}
	holds := Stmt{Kind: StmtBorrow, Dest: LocalPlace(back), Base: LocalPlace(cur)}
	gives := Stmt{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(slot), A: Copy(LocalPlace(back), at)}
	makes := func(f int32) Stmt {
		return Stmt{Kind: StmtAssign, Rv: RvClosure, Dest: LocalPlace(inner), Func: f, Args: []Operand{Copy(LocalPlace(lit), fn)}}
	}
	call := Term{Kind: TermCallValue, A: Copy(LocalPlace(lit), fn), Args: []Arg{}, Dests: []Place{}, Then: 1}
	hands := Stmt{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(more), A: Copy(LocalPlace(inner), fn)}
	last := Block{Stmts: []Stmt{holds, gives}, Term: ret}
	byCall := Term{Kind: TermCall, Func: 3, Args: []Arg{}, Dests: []Place{LocalPlace(cur)}, Then: 1}
	for _, tc := range []struct {
		name   string
		blocks []Block
		want   Behind
	}{
		{"nothing", []Block{{Stmts: []Stmt{lead}, Term: Term{Kind: TermGoto, Then: 1}}, last}, BehindNothing},
		{"a call before it", []Block{{Stmts: []Stmt{}, Term: call}, {Stmts: []Stmt{lead, holds, gives}, Term: ret}}, BehindNothing},
		{"a call", []Block{{Stmts: []Stmt{lead}, Term: call}, last}, BehindCall},
		{"a call behind a borrow that another call gave", []Block{{Stmts: []Stmt{}, Term: byCall}, {Stmts: []Stmt{}, Term: Term{Kind: TermCallValue, A: call.A, Args: []Arg{}, Dests: []Place{}, Then: 2}}, last}, BehindCall},
		{"the body of an inner loop", []Block{{Stmts: []Stmt{makes(1), lead}, Term: Term{Kind: TermGoto, Then: 1}}, last}, BehindNothing},
		{"the body of an inner loop that is made behind it", []Block{{Stmts: []Stmt{lead, makes(1)}, Term: Term{Kind: TermGoto, Then: 1}}, last}, BehindCall},
		{"the body of an inner loop that keeps the literal", []Block{{Stmts: []Stmt{makes(2), lead}, Term: Term{Kind: TermGoto, Then: 1}}, last}, BehindKept},
		{"the body of an inner loop that something else has", []Block{{Stmts: []Stmt{makes(1), hands, lead}, Term: Term{Kind: TermGoto, Then: 1}}, last}, BehindKept},
		{"another literal that has it", []Block{{Stmts: []Stmt{makes(3), lead}, Term: Term{Kind: TermGoto, Then: 1}}, last}, BehindKept},
	} {
		body := Func{
			Name: "main.body", Loop: true, Params: []int32{lit, slot}, Captures: 2,
			Locals: []Local{
				{Kind: LocalParam, Name: "lit", Type: fn},
				{Kind: LocalParam, Name: "cur", Type: at, Ref: true},
				{Kind: LocalVar, Name: "cur", Type: types.Int, Ref: true, Dependent: true},
				{Kind: LocalTemp, Type: at},
				{Kind: LocalTemp, Type: fn},
				{Kind: LocalTemp, Type: fn},
				{Kind: LocalVar, Name: "n", Type: types.Int},
			},
			Blocks: tc.blocks,
		}
		of := func(name string, loop bool, stmts ...Stmt) Func {
			return Func{Name: name, Loop: loop, Params: []int32{0}, Captures: 1, Locals: []Local{{Kind: LocalParam, Name: "lit", Type: fn}, {Kind: LocalTemp, Type: fn}}, Blocks: []Block{{Stmts: stmts, Term: ret}}}
		}
		calls := of("main.calls", true)
		keeps := of("main.keeps", true, Stmt{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(1), A: Copy(LocalPlace(0), fn)})
		p := Program{Types: table, File: source.New("later.cb", ""), Funcs: []Func{body, calls, keeps, of("main.plain", false)}, Globals: []Global{}, Start: []int32{}}
		if got, _ := p.UsedBehind(0, 0, 1); got != tc.want {
			t.Errorf("%s: %d, want %d", tc.name, got, tc.want)
		}
	}
}
