package mir

import "testing"

// TestWhatGivesACapturedVariableAnotherValue holds the function `replaces` of the second net to
// every way in which a literal gives a variable another function value. The program is one literal,
// whose parameter _0 is the variable that it captured, and whose _1 is a function value of its own.
func TestWhatGivesACapturedVariableAnotherValue(t *testing.T) {
	g, own := Place{Root: 0}, Place{Root: 1}
	read := Operand{Kind: OperandCopy, Place: g}
	cases := []struct {
		name string
		stmt Stmt // left out where the terminator is given
		term Term
		want bool
	}{
		{name: "a call", term: Term{Kind: TermCallValue, A: read}},
		{name: "an assignment", stmt: Stmt{Kind: StmtAssign, Dest: g}, want: true},
		{name: "a read", stmt: Stmt{Kind: StmtAssign, Dest: own, A: read}},
		{name: "a swap", stmt: Stmt{Kind: StmtSwap, Dest: own, Base: g}, want: true},
		{name: "a value that is replaced", stmt: Stmt{Kind: StmtAssign, Dest: own, Rv: RvReplace, Base: g}, want: true},
		{name: "a borrow to write through", stmt: Stmt{Kind: StmtBorrow, Dest: own, Base: g, Mut: true}, want: true},
		{name: "a borrow to read through", stmt: Stmt{Kind: StmtBorrow, Dest: own, Base: g}},
		{name: "an address", stmt: Stmt{Kind: StmtAssign, Dest: own, Rv: RvAddr, Base: g}, want: true},
		{name: "an interface value to write through", stmt: Stmt{Kind: StmtAssign, Dest: own, Rv: RvInterface, A: read, Flag: true, Mut: true}, want: true},
		{name: "an interface value to read", stmt: Stmt{Kind: StmtAssign, Dest: own, Rv: RvInterface, A: read, Flag: true}},
		{name: "a function that is lent to be called", stmt: Stmt{Kind: StmtAssign, Dest: own, Rv: RvBuild, Args: []Operand{read}, Mut: true}},
		{name: "a literal that only calls it", stmt: Stmt{Kind: StmtAssign, Dest: own, Rv: RvClosure, Func: 1, Args: []Operand{read}, Passes: []PassKind{PassInout}}},
		{name: "a literal that has the variable", stmt: Stmt{Kind: StmtAssign, Dest: own, Rv: RvClosure, Func: 3, Args: []Operand{read}, Passes: []PassKind{PassInout}}, want: true},
		{name: "the result of a call", term: Term{Kind: TermCall, Func: 1, Dests: []Place{g}}, want: true},
		{name: "a call that is not known", term: Term{Kind: TermCallMethod, Args: []Arg{{Value: read, Pass: PassInout}}}, want: true},
		{name: "a function that only calls it", term: Term{Kind: TermCall, Func: 1, Args: []Arg{{Value: read, Pass: PassInout}}}},
		{name: "a function that has the variable", term: Term{Kind: TermCall, Func: 2, Args: []Arg{{Value: read, Pass: PassInout}}}, want: true},
	}
	for _, c := range cases {
		literal := Func{Captures: 1, Params: []int32{0}, Locals: []Local{{}, {}}, Blocks: []Block{{Stmts: []Stmt{c.stmt}, Term: c.term}}}
		if c.term.Kind != (Term{}).Kind {
			literal.Blocks[0].Stmts = []Stmt{}
		}
		called := Func{Params: []int32{0}, Locals: []Local{{Ref: true}}}
		whole := Func{Params: []int32{0}, Locals: []Local{{Ref: true, Whole: true}}}
		writes := Func{Captures: 1, Params: []int32{0}, Locals: []Local{{}}, Blocks: []Block{{Stmts: []Stmt{{Kind: StmtAssign, Dest: g}}}}}
		check := staleCheck{p: Program{Funcs: []Func{literal, called, whole, writes}}}
		if got := check.replaces(0, 0, 0); got != c.want {
			t.Errorf("%s: replaces gives %v, want %v", c.name, got, c.want)
		}
	}
}
