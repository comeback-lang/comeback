package mir

import (
	"testing"

	"github.com/comeback-lang/comeback/internal/types"
)

// TestDeferredCallKnowsWhatALiteralCaptured hands the verifier the two ways in which the function
// behind a `defer` statement gives a function literal what it captured: it calls the literal, or it
// makes the function value and lends that to the call. Both reach the variables of the function
// around them, and a method value, which is made of its receiver, does not.
func TestDeferredCallKnowsWhatALiteralCaptured(t *testing.T) {
	table := types.New()
	ints := table.Slice(types.Int)
	sig := table.Func([]types.Type{}, []types.Mode{}, []bool{}, false, table.Tuple([]types.Type{}))
	literal := Func{Name: "main.work.func1", Params: []int32{0}, Captures: 1, Locals: []Local{{Kind: LocalParam, Type: ints, Ref: true, Carried: true}}, Blocks: []Block{{Stmts: []Stmt{}, Term: Term{Kind: TermReturn}}}}
	method := literal
	method.Name, method.Bound = "main.List.Show", true
	method.Locals = []Local{{Kind: LocalParam, Type: ints, Ref: true}}
	run := Func{Name: "main.run", Params: []int32{0}, Locals: []Local{{Kind: LocalParam, Type: sig, Dependent: true}}, Blocks: []Block{{Stmts: []Stmt{}, Term: Term{Kind: TermReturn}}}}
	param := func() Local { return Local{Kind: LocalParam, Type: ints, Ref: true} }
	handed := []Arg{{Value: Copy(LocalPlace(1), ints), Pass: PassInout}}
	calls := func(fn int32, args []Arg) Term {
		return Term{Kind: TermCall, Func: fn, Args: args, Dests: []Place{}, Then: 1}
	}
	made := func(fn int32) Stmt {
		return Stmt{Kind: StmtAssign, Rv: RvClosure, Dest: LocalPlace(2), Func: fn, Args: []Operand{handed[0].Value}, Passes: []PassKind{handed[0].Pass}}
	}
	lent := []Arg{{Value: Copy(LocalPlace(0), ints), Pass: PassInout}, {Value: Copy(LocalPlace(2), sig), Pass: PassLend}}
	cases := []struct {
		name  string
		stmts []Stmt
		term  Term
		first bool // the first value that the statement holds is a capture
		other bool // and so is the second, which goes to the literal
	}{
		{"a literal that the statement calls", []Stmt{}, calls(0, handed), true, false},
		{"a literal that the call is lent, beside another value", []Stmt{made(0)}, calls(2, lent), false, true},
		{"a method value that the call is lent", []Stmt{made(1)}, calls(2, lent), false, false},
		{"a call with two values", []Stmt{}, calls(2, lent), false, false},
	}
	for _, c := range cases {
		thunk := Func{Name: "main.work.defer1", Made: true, Params: []int32{0, 1}, Locals: []Local{param(), param(), {Kind: LocalTemp, Type: sig, Dependent: true}}, Blocks: []Block{{Stmts: c.stmts, Term: c.term}, {Stmts: []Stmt{}, Term: Term{Kind: TermReturn}}}}
		held := Stmt{Kind: StmtAssign, Rv: RvDefer, Func: 3, Args: []Operand{Zero(ints), Zero(ints)}, Passes: []PassKind{PassInout, PassInout}}
		around := Func{Name: "main.work", Params: []int32{}, Locals: []Local{{Kind: LocalTemp, Type: types.Int}}, Blocks: []Block{{Stmts: []Stmt{held}, Term: Term{Kind: TermReturn}}}}
		p := Program{Types: table, Funcs: []Func{literal, method, run, thunk, around}}
		check := staleCheck{p: p}
		if got := check.literalCaptures(held); len(got) != 2 || got[0] != c.first || got[1] != c.other {
			t.Errorf("%s: the captures are %v, want %v and %v", c.name, got, c.first, c.other)
		}
		if got := carries(p)[3]; got[1] != (c.name == "a literal that the statement calls" || c.other) || got[0] {
			t.Errorf("%s: the variables that a literal captured are %v", c.name, got)
		}
		v := verifier{p: p}
		if got := v.handedToLiteral(3, 1); got != (c.name == "a literal that the statement calls" || c.other) {
			t.Errorf("%s: handedToLiteral says %v", c.name, got)
		}
	}
}
