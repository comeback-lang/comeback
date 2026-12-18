package mir

import (
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/types"
)

// passer builds a function that is lent a `mutating func` for reading and lends it on
// to a function value, and returns what the verifier says of it:
//
//	func main.pass(x Step, g func(Step))    g(x)
//	func main.main()
//
// marked gives the type of g the mark "lent for reading only" on its parameter, which
// is what an instance has where its template wrote `func(A)` and A stands for Step.
func passer(marked bool) []string {
	table := types.New()
	none := table.Tuple([]types.Type{})
	step := table.Mutating(table.Func([]types.Type{}, []types.Mode{}, []bool{}, false, none))
	sig := table.Func([]types.Type{step}, []types.Mode{types.ModeDefault}, []bool{false}, false, none)
	if marked {
		sig = table.Reading(sig, []bool{true})
	}
	pass := Func{
		Name:   "main.pass",
		Params: []int32{0, 1},
		Locals: []Local{
			{Kind: LocalParam, Name: "x", Type: step, Dependent: true, ReadOnly: true},
			{Kind: LocalParam, Name: "g", Type: sig, Dependent: true},
		},
		Blocks: []Block{
			{Term: Term{Kind: TermCallValue, A: Copy(LocalPlace(1), sig), Args: []Arg{{Value: Copy(LocalPlace(0), step), Pass: PassLend}}, Dests: []Place{}, Then: 1}},
			{Term: Term{Kind: TermReturn}},
		},
	}
	main := Func{Name: "main.main", Blocks: []Block{{Term: Term{Kind: TermReturn}}}}
	return Verify(Program{Types: table, File: source.New("sample.cb", ""), Funcs: []Func{pass, main}, Main: 1})
}

// TestCallThroughValueThatOnlyReads holds the verifier to the rule on a function that
// was lent for reading: it is not lent on to be called. A call through a function
// value lends its argument to be called unless the type of the value says that the
// parameter is only read, which the types of an instance say where the template wrote
// a type parameter. The checker decides the same from the types; a lowering that lost
// the mark, or a rule that stopped reading it, is found here.
func TestCallThroughValueThatOnlyReads(t *testing.T) {
	if problems := passer(true); len(problems) > 0 {
		t.Errorf("a function that only reads its parameter is not lent a function that was lent for reading:\n  %s", strings.Join(problems, "\n  "))
	}
	problems := passer(false)
	for _, p := range problems {
		if strings.Contains(p, "to be called, a function that was lent for reading") {
			return
		}
	}
	t.Errorf("a function that may call its parameter is lent a function that was lent for reading: %v", problems)
}

// valued builds a function value made of a function that takes a `mutating func`, kept
// in a local of a function type, and returns what the verifier says of it:
//
//	func main.take(s Step)       calls says whether it may call s
//	func main.main()             g := main.take
//
// marked gives the type of g the mark "lent for reading only" on its parameter.
func valued(calls bool, marked bool) []string {
	table := types.New()
	none := table.Tuple([]types.Type{})
	step := table.Mutating(table.Func([]types.Type{}, []types.Mode{}, []bool{}, false, none))
	sig := table.Func([]types.Type{step}, []types.Mode{types.ModeDefault}, []bool{false}, false, none)
	if marked {
		sig = table.Reading(sig, []bool{true})
	}
	take := Func{
		Name:   "main.take",
		Params: []int32{0},
		Locals: []Local{{Kind: LocalParam, Name: "s", Type: step, Dependent: true, ReadOnly: !calls}},
		Blocks: []Block{{Term: Term{Kind: TermReturn}}},
	}
	main := Func{
		Name:   "main.main",
		Locals: []Local{{Kind: LocalVar, Name: "g", Type: sig}},
		Blocks: []Block{{
			Stmts: []Stmt{{Kind: StmtAssign, Rv: RvClosure, Dest: LocalPlace(0), Func: 0, Args: []Operand{}, Passes: []PassKind{}, Flag: true}},
			Term:  Term{Kind: TermReturn},
		}},
	}
	return Verify(Program{Types: table, File: source.New("sample.cb", ""), Funcs: []Func{take, main}, Main: 1})
}

// TestFunctionValueOfTypeThatOnlyReads holds the verifier to the other half of the
// rule: a function that may call the function it is lent is no value of a type that
// says the parameter is only read, since whoever calls through that type lends a
// function that others reach. The checker refuses the same by the types.
func TestFunctionValueOfTypeThatOnlyReads(t *testing.T) {
	for _, c := range []struct {
		calls, marked bool
	}{{false, true}, {false, false}, {true, false}} {
		if problems := valued(c.calls, c.marked); len(problems) > 0 {
			t.Errorf("a function that may call (%v) as a value of a type with the mark (%v) is refused:\n  %s", c.calls, c.marked, strings.Join(problems, "\n  "))
		}
	}
	problems := valued(true, true)
	for _, p := range problems {
		if strings.Contains(p, "may call the function it is lent") {
			return
		}
	}
	t.Errorf("a function that may call what it is lent is made a value of a type that lends it for reading only: %v", problems)
}

// TestReadingMarkWidens holds the verifier's own test of which function type may be
// read as which to the mark: a function that only reads stands where one that may call
// is asked for, and never the other way round, also inside an optional and beside the
// word `mutating`.
func TestReadingMarkWidens(t *testing.T) {
	table := types.New()
	none := table.Tuple([]types.Type{})
	step := table.Mutating(table.Func([]types.Type{}, []types.Mode{}, []bool{}, false, none))
	written := table.Func([]types.Type{step}, []types.Mode{types.ModeDefault}, []bool{false}, false, none)
	marked := table.Reading(written, []bool{true})
	cases := []struct {
		name     string
		from, to types.Type
		want     bool
	}{
		{"only reads, where one that may call is asked for", marked, written, true},
		{"may call, where one that only reads is asked for", written, marked, false},
		{"the same type", marked, marked, false},
		{"only reads, in an optional", table.Optional(marked), table.Optional(written), true},
		{"may call, in an optional", table.Optional(written), table.Optional(marked), false},
		{"only reads, as a `mutating func` that may call", marked, table.Mutating(written), true},
		{"may call, as a `mutating func` that only reads", written, table.Mutating(marked), false},
	}
	v := verifier{p: Program{Types: table}}
	for _, c := range cases {
		if got := v.asksMore(c.from, c.to); got != c.want {
			t.Errorf("%s: asksMore says %v, want %v", c.name, got, c.want)
		}
	}
}

// TestOnlyRead covers what the ownership checker asks of a call: whether a function
// that is lent to an argument is called by the one that takes it.
func TestOnlyRead(t *testing.T) {
	table := types.New()
	none := table.Tuple([]types.Type{})
	step := table.Mutating(table.Func([]types.Type{}, []types.Mode{}, []bool{}, false, none))
	written := table.Func([]types.Type{step, step}, []types.Mode{types.ModeDefault, types.ModeDefault}, []bool{false, false}, false, none)
	marked := table.Reading(written, []bool{false, true})
	callee := Func{
		Name:   "main.callee",
		Params: []int32{0, 1},
		Locals: []Local{
			{Kind: LocalParam, Name: "a", Type: step, Dependent: true},
			{Kind: LocalParam, Name: "b", Type: step, Dependent: true, ReadOnly: true},
		},
	}
	p := Program{Types: table, Funcs: []Func{callee}}
	args := []Arg{{Value: Copy(LocalPlace(0), step), Pass: PassLend}, {Value: Copy(LocalPlace(1), step), Pass: PassLend}}
	direct := Term{Kind: TermCall, Func: 0, Args: args}
	if OnlyRead(p, direct, 0) || !OnlyRead(p, direct, 1) {
		t.Errorf("a call of a function: %v and %v, want false and true", OnlyRead(p, direct, 0), OnlyRead(p, direct, 1))
	}
	if OnlyRead(p, Term{Kind: TermCall, Func: 7, Args: args}, 1) || OnlyRead(p, direct, 2) {
		t.Errorf("a call that names no function, or an argument past the parameters, is said to be only read")
	}
	// A function value or a deferred call is given its values by a statement: the
	// function behind it says which of them it only reads.
	held := Stmt{Kind: StmtAssign, Rv: RvDefer, Func: 0}
	if OnlyReadHeld(p, held, 0) || !OnlyReadHeld(p, held, 1) || OnlyReadHeld(p, held, 2) || OnlyReadHeld(p, Stmt{Kind: StmtAssign, Rv: RvDefer, Func: 7}, 1) {
		t.Errorf("a deferred call: its values are said to be only read where the function behind it does not say so, or the other way round")
	}
	for _, c := range []struct {
		sig  types.Type
		want []bool
	}{{written, []bool{false, false}}, {marked, []bool{false, true}}} {
		through := Term{Kind: TermCallValue, A: Copy(LocalPlace(2), c.sig), Args: args}
		for k, want := range c.want {
			if got := OnlyRead(p, through, k); got != want {
				t.Errorf("a call through `%s`, argument %d: %v, want %v", table.String(c.sig), k, got, want)
			}
		}
	}
}
