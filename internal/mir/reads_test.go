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
	plain := table.Func([]types.Type{}, []types.Mode{}, []bool{}, false, none)
	step := table.Mutating(plain)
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
		{"only reads, two optionals deep", table.Optional(table.Optional(marked)), table.Optional(table.Optional(written)), true},
		{"may call, two optionals deep", table.Optional(table.Optional(written)), table.Optional(table.Optional(marked)), false},
		{"only reads, at two depths", table.Optional(marked), table.Optional(table.Optional(written)), false},
		{"only reads, as a `mutating func` that may call", marked, table.Mutating(written), true},
		{"may call, as a `mutating func` that only reads", written, table.Mutating(marked), false},
		{"a function that promises, as a `once func`", plain, table.Once(plain), true},
		{"a `mutating func`, as a `once func`", step, table.Once(plain), true},
		{"a `once func`, as a `mutating func`", table.Once(plain), step, false},
		{"a `once func`, as a function that promises", table.Once(plain), plain, false},
		{"only reads, as a `once func` that may call", marked, table.Once(written), true},
		{"may call, as a `once func` that only reads", written, table.Once(marked), false},
	}
	v := verifier{p: Program{Types: table}}
	for _, c := range cases {
		if got := v.asksMore(c.from, c.to); got != c.want {
			t.Errorf("%s: asksMore says %v, want %v", c.name, got, c.want)
		}
	}
}

// TestMethodOfACopiedTypeStands holds the rule on a method that is listed with `from receiver`: a type
// that is copied has it without the clause where it returns a function value, and no other type has. The
// rule of the checker is asked beside that of the third pass, and says the same.
func TestMethodOfACopiedTypeStands(t *testing.T) {
	table := types.New()
	ints := table.Slice(types.Int)
	act := table.Func([]types.Type{}, []types.Mode{}, []bool{}, false, table.Tuple([]types.Type{types.Int}))
	gives := func(results ...types.Type) types.Type {
		return table.Func([]types.Type{ints}, []types.Mode{types.ModeInout}, []bool{false}, false, table.Tuple(results))
	}
	whole := table.Func([]types.Type{ints}, []types.Mode{types.ModeInout}, []bool{true}, false, table.Tuple([]types.Type{act}))
	from := func(x types.Type, how types.Lending, sources ...types.Source) types.Type {
		return table.Borrowing(x, types.Clause{Sources: sources, Lends: []types.Lending{how, how}})
	}
	receiver := types.Source{At: -1}
	kind := func(name string, fields []types.Field) types.Type {
		n := table.NewNamed(name, 0)
		table.SetUnderlying(n, table.Struct(fields))
		return n
	}
	copied, moved := kind("Copied", []types.Field{{Name: "n", Type: types.Int}}), kind("Moved", []types.Field{{Name: "xs", Type: ints}})
	for _, c := range []struct {
		name        string
		on          types.Type
		have, asked types.Type
		want        bool
	}{
		{"a copied type", copied, gives(act), from(gives(act), 0, receiver), true},
		{"with a parameter that is listed as `inout var`", copied, gives(act), from(whole, 0, receiver), true},
		{"with one that is listed as `inout`", copied, whole, from(gives(act), 0, receiver), false},
		{"a type that is moved", moved, gives(act), from(gives(act), 0, receiver), false},
		{"a type that is moved, with the clause", moved, from(gives(act), 0, receiver), from(gives(act), 0, receiver), true},
		{"a clause that names a parameter", copied, gives(act), from(gives(act), 0, types.Source{At: 0}), false},
		{"one that names a parameter beside the receiver", copied, gives(act), from(gives(act), 0, receiver, types.Source{At: 0}), false},
		{"one that names the variable of a view", copied, gives(act), from(gives(act), 0, types.Source{At: -1, Self: true}), false},
		{"a clause of the method that names a parameter", copied, from(gives(act), 0, types.Source{At: 0}), from(gives(act), 0, receiver), false},
		{"another result", copied, gives(types.Int), from(gives(act), 0, receiver), false},
		{"a result that is a place", copied, gives(types.Int), from(gives(types.Int), 0, receiver), false},
		{"the place of a function value", copied, gives(act), from(gives(act), types.LendsWhole, receiver), false},
		{"two results", copied, gives(act, act), from(gives(act, act), 0, receiver), false},
	} {
		sel := types.Selection{Kind: types.MethodSel, Recv: c.on, Method: types.Method{Name: "Do", Sig: c.have}}
		if got := StandsOn(table, sel, c.asked); got != c.want {
			t.Errorf("%s: the third pass says %v, want %v", c.name, got, c.want)
		}
		if got := c.have == c.asked || table.WidensWhole(c.have, c.asked) || table.StandsUnborrowed(c.on, c.have, c.asked); got != c.want {
			t.Errorf("%s: the checker says %v, want %v", c.name, got, c.want)
		}
	}
}

// TestMethodStandsForListedOne holds the third pass's own rule on which method is the
// one an interface lists: the same signature, or one that takes by `inout` a parameter
// that is listed as `inout var`, and never the other way round. A type that has the
// method the wrong way is found where its value is stored as the interface.
func TestMethodStandsForListedOne(t *testing.T) {
	table := types.New()
	none := table.Tuple([]types.Type{})
	ints := table.Slice(types.Int)
	sig := func(wholes []bool) types.Type {
		params, modes := []types.Type{}, []types.Mode{}
		for i := 0; i < len(wholes); i++ {
			params = append(params, ints)
			modes = append(modes, types.ModeInout)
		}
		return table.Func(params, modes, wholes, false, none)
	}
	plain, whole := sig([]bool{false}), sig([]bool{true})
	read := table.Func([]types.Type{ints}, []types.Mode{types.ModeDefault}, []bool{false}, false, none)
	given := table.Func([]types.Type{ints, ints}, []types.Mode{types.ModeDefault, types.ModeDefault}, []bool{false, false}, false, table.Tuple([]types.Type{ints}))
	lends := func(sources ...types.Source) types.Type {
		return table.Borrowing(given, types.Clause{Sources: sources, Lends: []types.Lending{0}})
	}
	cases := []struct {
		name        string
		have, asked types.Type
		want        bool
	}{
		{"the same signature", plain, plain, true},
		{"`inout`, listed as `inout var`", plain, whole, true},
		{"`inout var`, listed as `inout`", whole, plain, false},
		{"one parameter each way", sig([]bool{false, true}), sig([]bool{true, false}), false},
		{"both parameters widened", sig([]bool{false, false}), sig([]bool{true, true}), true},
		{"another mode", read, whole, false},
		{"another count", plain, sig([]bool{false, false}), false},
		{"with the word `mutating`", plain, table.Mutating(whole), false},
		{"with a clause", lends(types.Source{At: 0}), lends(types.Source{At: 0}), true},
		{"with a clause, listed without one", lends(types.Source{At: 0}), given, false},
		{"without a clause, listed with one", given, lends(types.Source{At: 0}), false},
		{"with a clause that names another parameter", lends(types.Source{At: 1}), lends(types.Source{At: 0}), false},
		{"with a clause that names one parameter more", lends(types.Source{At: 0}, types.Source{At: 1}), lends(types.Source{At: 0}), false},
	}
	for _, c := range cases {
		if got := Stands(table, c.have, c.asked); got != c.want {
			t.Errorf("%s: stands says %v, want %v", c.name, got, c.want)
		}
	}
	iface := func(name string, s types.Type) types.Type {
		n := table.NewNamed(name, 0)
		table.SetUnderlying(n, table.Interface([]types.IMethod{{Name: "Edit", Sig: s}}, []types.Type{}))
		return n
	}
	with := func(name string, s types.Type) types.Type {
		n := table.NewNamed(name, 0)
		table.SetUnderlying(n, table.Struct([]types.Field{}))
		table.AddMethod(n, types.Method{Name: "Edit", Sig: s})
		return n
	}
	gentle, editor := iface("Gentle", plain), iface("Editor", whole)
	bump, reset := with("Bump", plain), with("Reset", whole)
	if !takenAs(table, bump, gentle) || !takenAs(table, bump, editor) || !takenAs(table, reset, editor) {
		t.Error("a method that is lent no less than it asks for is refused")
	}
	if takenAs(table, reset, gentle) {
		t.Error("a method that takes `inout var` is taken for one that is listed as `inout`")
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

// TestClauseOfAFunctionValue pins that a function says what the type of its value does: the same
// parameters, each by the same fields and with the same mark, behind what the value captured.
func TestClauseOfAFunctionValue(t *testing.T) {
	table := types.New()
	ints := table.Slice(types.Int)
	node := table.NewNamed("Node", 0)
	table.SetUnderlying(node, table.Struct([]types.Field{{Name: "a", Type: ints}, {Name: "b", Type: ints}}))
	plain := table.Func([]types.Type{node, node}, []types.Mode{types.ModeDefault, types.ModeDefault}, []bool{false, false}, false, table.Tuple([]types.Type{ints}))
	sig := table.Borrowing(plain, types.Clause{Sources: []types.Source{{At: 0, Path: []int32{1}}, {At: 1}}, Lends: []types.Lending{0}})
	for _, c := range []struct {
		name string
		from []types.Source
		want bool
	}{
		{"the same", []types.Source{{At: 1, Path: []int32{1}}, {At: 2}}, true},
		{"another field", []types.Source{{At: 1, Path: []int32{0}}, {At: 2}}, false},
		{"the whole of the parameter", []types.Source{{At: 1}, {At: 2}}, false},
		{"a field of the second as well", []types.Source{{At: 1, Path: []int32{1}}, {At: 2, Path: []int32{1}}}, false},
		{"one parameter alone", []types.Source{{At: 1, Path: []int32{1}}}, false},
		{"the variable itself", []types.Source{{At: 1, Path: []int32{1}}, {At: 2, Self: true}}, false},
		{"other parameters", []types.Source{{At: 0, Path: []int32{1}}, {At: 1}}, false},
	} {
		if got := ClauseFits(table, Func{From: c.from}, sig, 1); got != c.want {
			t.Errorf("%s: the clause fits: %v, want %v", c.name, got, c.want)
		}
	}
}
