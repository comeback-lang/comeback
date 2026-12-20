package mir

import (
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/types"
)

// The ways the function literal of promiser uses what it captured.
const (
	litReads  = iota // it reads the number
	litWrites        // it assigns the number
	litCalls         // it calls the function value
	litLends         // it lends the function value to a call
)

// promiser returns a program in which main.main makes a function value of a literal
// that captured a number and a function value, and what the verifier says of it:
//
//	func main.run(f mutating func())        calls nothing; it is lent a function
//	func main.lit(n ref int, g ref G)       does what does says
//	func main.main()                        n := 0; g := ...; f := closure main.lit[n, g]
//
// marked gives the function value the type `mutating func()`, held says that the
// captured function value is of that type, and passes is how the literal is given the
// two values.
func promiser(marked bool, held bool, does int, passes []PassKind) []string {
	table := types.New()
	none := table.Tuple([]types.Type{})
	plain := table.Func([]types.Type{}, []types.Mode{}, []bool{}, false, none)
	changing := table.Mutating(plain)
	as, g := plain, plain
	if marked {
		as = changing
	}
	if held {
		g = changing
	}
	run := Func{
		Name:   "main.run",
		Params: []int32{0},
		Locals: []Local{{Kind: LocalParam, Name: "f", Type: changing, Dependent: true}},
		Blocks: []Block{{Term: Term{Kind: TermReturn}}},
	}
	lit := Func{
		Name:     "main.lit",
		Params:   []int32{0, 1},
		Captures: 2,
		Locals: []Local{
			{Kind: LocalParam, Name: "n", Type: types.Int, Ref: true, ReadOnly: does != litWrites},
			{Kind: LocalParam, Name: "g", Type: g, Ref: true, ReadOnly: !held || (does != litCalls && does != litLends)},
			{Kind: LocalTemp, Type: types.Int},
		},
		Blocks: []Block{{Term: Term{Kind: TermReturn}}, {Term: Term{Kind: TermReturn}}},
	}
	switch does {
	case litReads:
		lit.Blocks[0].Stmts = []Stmt{{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(2), A: Copy(LocalPlace(0), types.Int)}}
	case litWrites:
		lit.Blocks[0].Stmts = []Stmt{{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(0), A: Int(1)}}
	case litCalls:
		lit.Blocks[0].Term = Term{Kind: TermCallValue, A: Copy(LocalPlace(1), g), Args: []Arg{}, Dests: []Place{}, Then: 1}
	case litLends:
		lit.Blocks[0].Term = Term{Kind: TermCall, Func: 0, Args: []Arg{{Value: Copy(LocalPlace(1), changing), Pass: PassLend}}, Dests: []Place{}, Then: 1}
	}
	main := Func{
		Name: "main.main",
		Locals: []Local{
			{Kind: LocalVar, Name: "n", Type: types.Int},
			{Kind: LocalVar, Name: "g", Type: g},
			{Kind: LocalVar, Name: "f", Type: as, Dependent: true},
		},
		Blocks: []Block{{
			Stmts: []Stmt{
				{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(0), A: Int(0)},
				{Kind: StmtAssign, Rv: RvClosure, Dest: LocalPlace(1), Func: 0, Args: []Operand{}, Passes: []PassKind{}, Flag: true},
				{Kind: StmtAssign, Rv: RvClosure, Dest: LocalPlace(2), Func: 1, Args: []Operand{Copy(LocalPlace(0), types.Int), Copy(LocalPlace(1), g)}, Passes: passes},
			},
			Term: Term{Kind: TermReturn},
		}},
	}
	// The function value g is made of main.run, which captures nothing: its type is of
	// no concern here, only that the local holds a function.
	main.Blocks[0].Stmts[1].Func = 3
	free := Func{Name: "main.free", Blocks: []Block{{Term: Term{Kind: TermReturn}}}}
	return Verify(Program{Types: table, File: source.New("sample.cb", ""), Funcs: []Func{run, lit, main, free}, Main: 2})
}

// TestFunctionValueThatPromises holds the verifier to the rule on the two function
// types: a function value whose type promises that a call changes nothing it captured
// is made only of a function that writes through none of the values it was given. The
// checker decides the same thing from the syntax of the literal; here the body of the
// function is asked, so a mistake in either is found by the other.
func TestFunctionValueThatPromises(t *testing.T) {
	reads := []PassKind{PassRef, PassRef}
	fine := []struct {
		name   string
		marked bool
		held   bool
		does   int
		passes []PassKind
	}{
		{"a literal that reads, of a type that promises", false, false, litReads, reads},
		{"a literal that reads, of a mutating type", true, false, litReads, reads},
		{"a literal that writes, of a mutating type", true, false, litWrites, []PassKind{PassInout, PassRef}},
		{"a literal that calls a function that promises", false, false, litCalls, reads},
		{"a literal that lends a function that promises", false, false, litLends, reads},
		{"a literal that calls a mutating function, of a mutating type", true, true, litCalls, []PassKind{PassRef, PassInout}},
	}
	for _, c := range fine {
		if problems := promiser(c.marked, c.held, c.does, c.passes); len(problems) != 0 {
			t.Errorf("%s is refused:\n  %s", c.name, strings.Join(problems, "\n  "))
		}
	}
	wrong := []struct {
		name   string
		held   bool
		does   int
		passes []PassKind
		wants  string
	}{
		{"a literal that writes", false, litWrites, []PassKind{PassInout, PassRef}, "is made of main.lit, which writes through value 1"},
		{"a literal that writes what it was given to read", false, litWrites, reads, "is made of main.lit, which writes through value 1"},
		{"a literal that is given a value for writing", false, litReads, []PassKind{PassInout, PassRef}, "is made of main.lit, which writes through value 1"},
		{"a literal that calls a mutating function", true, litCalls, []PassKind{PassRef, PassInout}, "is made of main.lit, which writes through value 2"},
		{"a literal that calls a mutating function it was given to read", true, litCalls, reads, "is made of main.lit, which writes through value 2"},
		{"a literal that lends a mutating function to a call", true, litLends, reads, "is made of main.lit, which writes through value 2"},
	}
	for _, c := range wrong {
		problems := promiser(false, c.held, c.does, c.passes)
		found := false
		for _, p := range problems {
			if strings.Contains(p, "which promises to change nothing it captured") && strings.Contains(p, c.wants) {
				found = true
			}
		}
		if !found {
			t.Errorf("%s, of a type that promises: the verifier says %q, and should say %q", c.name, problems, c.wants)
		}
	}
}

// TestFunctionVariableLentAsItsType holds the verifier to the other half of the rule:
// a variable that holds a function which promises is not lent as the caller's variable
// of a `mutating func`, since a function that changes what it captured could then be
// stored where calls are taken for reads. A parameter without the mark only calls what
// it is lent, so the variable is lent to it; the other way round it never is.
func TestFunctionVariableLentAsItsType(t *testing.T) {
	build := func(held bool, variable bool, asked bool) []string {
		table := types.New()
		none := table.Tuple([]types.Type{})
		plain := table.Func([]types.Type{}, []types.Mode{}, []bool{}, false, none)
		changing := table.Mutating(plain)
		g := plain
		if held {
			g = changing
		}
		want := plain
		if asked {
			want = changing
		}
		set := Func{
			Name:   "main.set",
			Params: []int32{0},
			Locals: []Local{{Kind: LocalParam, Name: "dst", Type: want, Ref: true, Whole: variable}},
			Blocks: []Block{{Term: Term{Kind: TermReturn}}},
		}
		free := Func{Name: "main.free", Blocks: []Block{{Term: Term{Kind: TermReturn}}}}
		main := Func{
			Name:   "main.main",
			Locals: []Local{{Kind: LocalVar, Name: "g", Type: g}},
			Blocks: []Block{
				{
					Stmts: []Stmt{{Kind: StmtAssign, Rv: RvClosure, Dest: LocalPlace(0), Func: 1, Args: []Operand{}, Passes: []PassKind{}, Flag: true}},
					Term:  Term{Kind: TermCall, Func: 0, Args: []Arg{{Value: Copy(LocalPlace(0), want), Pass: PassInout}}, Dests: []Place{}, Then: 1},
				},
				{Term: Term{Kind: TermReturn}},
			},
		}
		return Verify(Program{Types: table, File: source.New("sample.cb", ""), Funcs: []Func{set, free, main}, Main: 2})
	}
	if problems := build(true, true, true); len(problems) != 0 {
		t.Errorf("a variable of a mutating type, lent for writing as what it is, is refused:\n  %s", strings.Join(problems, "\n  "))
	}
	if problems := build(false, false, true); len(problems) != 0 {
		t.Errorf("a variable of a type that promises, lent to be called as a mutating func, is refused:\n  %s", strings.Join(problems, "\n  "))
	}
	problems := build(false, true, true)
	found := false
	for _, p := range problems {
		if strings.Contains(p, "a place of type func() for writing as a mutating func()") {
			found = true
		}
	}
	if !found {
		t.Errorf("a variable of a type that promises, lent as the caller's variable of a mutating func: the verifier says %q", problems)
	}
	// A `mutating func` is never called through a type that promises, lent to be
	// called or not.
	for _, variable := range []bool{false, true} {
		problems := build(true, variable, false)
		if !strings.Contains(strings.Join(problems, "\n"), "a place of type mutating func() for writing as a func()") {
			t.Errorf("a variable of a mutating type, lent as one that promises (variable %v): the verifier says %q", variable, problems)
		}
	}
}

// TestMutatingFunctionIsNotStoredAsOneThatPromises holds the verifier to the direction
// of the rule between two places: a function that promises may be stored where a
// `mutating func` is kept, and a `mutating func` is never stored where the type
// promises, whatever type the operand that reads it claims.
func TestMutatingFunctionIsNotStoredAsOneThatPromises(t *testing.T) {
	build := func(from bool, to bool, claims bool) []string {
		table := types.New()
		none := table.Tuple([]types.Type{})
		plain := table.Func([]types.Type{}, []types.Mode{}, []bool{}, false, none)
		changing := table.Mutating(plain)
		pick := func(marked bool) types.Type {
			if marked {
				return changing
			}
			return plain
		}
		free := Func{Name: "main.free", Blocks: []Block{{Term: Term{Kind: TermReturn}}}}
		main := Func{
			Name:   "main.main",
			Locals: []Local{{Kind: LocalVar, Name: "a", Type: pick(from)}, {Kind: LocalVar, Name: "b", Type: pick(to)}},
			Blocks: []Block{{
				Stmts: []Stmt{
					{Kind: StmtAssign, Rv: RvClosure, Dest: LocalPlace(0), Func: 0, Args: []Operand{}, Passes: []PassKind{}, Flag: true},
					{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(1), A: Move(LocalPlace(0), pick(claims))},
				},
				Term: Term{Kind: TermReturn},
			}},
		}
		return Verify(Program{Types: table, File: source.New("sample.cb", ""), Funcs: []Func{free, main}, Main: 1})
	}
	for _, c := range []struct{ from, to, claims bool }{{false, false, false}, {true, true, true}, {false, true, true}} {
		if problems := build(c.from, c.to, c.claims); len(problems) != 0 {
			t.Errorf("from mutating %v, to mutating %v, read as mutating %v: a store that is fine is refused:\n  %s", c.from, c.to, c.claims, strings.Join(problems, "\n  "))
		}
	}
	for _, c := range []struct{ from, to, claims bool }{{true, false, true}, {true, false, false}} {
		if problems := build(c.from, c.to, c.claims); len(problems) == 0 {
			t.Errorf("from mutating %v, to mutating %v, read as mutating %v: a mutating func is stored where the type promises, and the verifier says nothing", c.from, c.to, c.claims)
		}
	}
}

// TestNoConversionOfFunctionValues holds the verifier to a rule of its own on the
// conversion: a function value goes from one function type to another as it is, where
// the rule on what is stored decides, and never through a conversion, which that rule
// would not look at.
func TestNoConversionOfFunctionValues(t *testing.T) {
	build := func(from bool, to bool) []string {
		table := types.New()
		none := table.Tuple([]types.Type{})
		plain := table.Func([]types.Type{}, []types.Mode{}, []bool{}, false, none)
		changing := table.Mutating(plain)
		pick := func(marked bool) types.Type {
			if marked {
				return changing
			}
			return plain
		}
		free := Func{Name: "main.free", Blocks: []Block{{Term: Term{Kind: TermReturn}}}}
		main := Func{
			Name:   "main.main",
			Locals: []Local{{Kind: LocalVar, Name: "a", Type: pick(from)}, {Kind: LocalVar, Name: "b", Type: pick(to)}},
			Blocks: []Block{{
				Stmts: []Stmt{
					{Kind: StmtAssign, Rv: RvClosure, Dest: LocalPlace(0), Func: 0, Args: []Operand{}, Passes: []PassKind{}, Flag: true},
					{Kind: StmtAssign, Rv: RvConvert, Dest: LocalPlace(1), A: Move(LocalPlace(0), pick(from))},
				},
				Term: Term{Kind: TermReturn},
			}},
		}
		return Verify(Program{Types: table, File: source.New("sample.cb", ""), Funcs: []Func{free, main}, Main: 1})
	}
	for _, c := range []struct{ from, to bool }{{true, false}, {false, true}, {false, false}, {true, true}} {
		found := false
		for _, p := range build(c.from, c.to) {
			if strings.Contains(p, "no conversion has a function type on either side") {
				found = true
			}
		}
		if !found {
			t.Errorf("from mutating %v, to mutating %v: a function value is converted, and the verifier does not say so", c.from, c.to)
		}
	}
}

// TestFunctionParameterIsNotLentOn holds the verifier to the rule on a function
// parameter in the default mode: the function around it may call it, which is why it
// counts as a place that can be written, and it is not lent on to a call for writing,
// where another function could be put in its place. A function variable of the same
// type is lent that way, and so is a parameter that the caller lent with `inout`.
func TestFunctionParameterIsNotLentOn(t *testing.T) {
	build := func(dependent bool, ref bool, param bool, captured bool) []string {
		table := types.New()
		none := table.Tuple([]types.Type{})
		plain := table.Func([]types.Type{}, []types.Mode{}, []bool{}, false, none)
		changing := table.Mutating(plain)
		set := Func{
			Name:   "main.set",
			Params: []int32{0},
			Locals: []Local{{Kind: LocalParam, Name: "dst", Type: changing, Ref: true}},
			Blocks: []Block{{Term: Term{Kind: TermReturn}}},
		}
		if captured {
			// The function that is called is a literal, and what it is handed is
			// what it captured.
			set.Captures = 1
		}
		free := Func{Name: "main.free", Blocks: []Block{{Term: Term{Kind: TermReturn}}}}
		via := Func{
			Name:   "main.via",
			Locals: []Local{{Kind: LocalVar, Name: "f", Type: changing}},
			Blocks: []Block{
				{Term: Term{Kind: TermCall, Func: 0, Args: []Arg{{Value: Copy(LocalPlace(0), changing), Pass: PassInout}}, Dests: []Place{}, Then: 1}},
				{Term: Term{Kind: TermReturn}},
			},
		}
		if param {
			via.Params = []int32{0}
			via.Locals[0] = Local{Kind: LocalParam, Name: "f", Type: changing, Dependent: dependent, Ref: ref}
		} else {
			via.Blocks[0].Stmts = []Stmt{{Kind: StmtAssign, Rv: RvClosure, Dest: LocalPlace(0), Func: 1, Args: []Operand{}, Passes: []PassKind{}, Flag: true}}
		}
		main := Func{Name: "main.main", Blocks: []Block{{Term: Term{Kind: TermReturn}}}}
		return Verify(Program{Types: table, File: source.New("sample.cb", ""), Funcs: []Func{set, free, via, main}, Main: 3})
	}
	if problems := build(false, false, false, false); len(problems) != 0 {
		t.Errorf("a function variable lent for writing is refused:\n  %s", strings.Join(problems, "\n  "))
	}
	if problems := build(false, true, true, false); len(problems) != 0 {
		t.Errorf("a function parameter that was lent with `inout`, lent on for writing, is refused:\n  %s", strings.Join(problems, "\n  "))
	}
	found := false
	problems := build(true, false, true, false)
	for _, p := range problems {
		if strings.Contains(p, "a function that was lent to be called, is lent on to a call for writing") {
			found = true
		}
	}
	if !found {
		t.Errorf("a function parameter in the default mode, lent on for writing: the verifier says %q", problems)
	}
	// A function literal that is called where it is written reaches the function in
	// order to call it, as a function value that captured it does.
	if problems := build(true, false, true, true); len(problems) != 0 {
		t.Errorf("a function parameter in the default mode, captured by a literal that is called where it is written, is refused:\n  %s", strings.Join(problems, "\n  "))
	}
}

// TestFunctionLentBesideWhatItReads holds the stale analysis to what a function value
// that is lent to be called does with what it captured: a function of a type that
// promises only reads it, so another argument of the same call may read it too,
// whether the parameter is of the type of the place or of one that asks for more. A
// function that writes what it captured is not lent beside a reader of that.
//
//	func main.both(g inout G, ks []int)   calls nothing; it is lent a function and a slice
//	func main.lit(ks ref []int)           reads ks, or writes an element of it
//	func main.outer(ks sink []int)        f := closure main.lit[ks]; both(&f, ks)
func TestFunctionLentBesideWhatItReads(t *testing.T) {
	build := func(writes bool, asked bool) []string {
		table := types.New()
		ints := table.Slice(types.Int)
		none := table.Tuple([]types.Type{})
		plain := table.Func([]types.Type{}, []types.Mode{}, []bool{}, false, none)
		changing := table.Mutating(plain)
		have, want := plain, plain
		if writes {
			have = changing
		}
		if asked {
			want = changing
		}
		both := Func{
			Name:   "main.both",
			Params: []int32{0, 1},
			Locals: []Local{
				{Kind: LocalParam, Name: "g", Type: want, Ref: true},
				{Kind: LocalParam, Name: "ks", Type: ints, Dependent: true},
			},
			Blocks: []Block{{Term: Term{Kind: TermReturn}}},
		}
		lit := Func{
			Name:     "main.lit",
			Params:   []int32{0},
			Captures: 1,
			Locals: []Local{
				{Kind: LocalParam, Name: "ks", Type: ints, Ref: true, ReadOnly: !writes},
				{Kind: LocalTemp, Type: types.Int},
			},
			Blocks: []Block{{
				Stmts: []Stmt{{Kind: StmtAssign, Rv: RvLen, Dest: LocalPlace(1), A: Copy(LocalPlace(0), ints)}},
				Term:  Term{Kind: TermReturn},
			}},
		}
		pass := PassRef
		if writes {
			lit.Blocks[0].Stmts = []Stmt{
				{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(1), A: Int(0)},
				{Kind: StmtAssign, Rv: RvUse, Dest: Index(LocalPlace(0), 1), A: Int(1)},
			}
			pass = PassInout
		}
		outer := Func{
			Name:   "main.outer",
			Params: []int32{0},
			Locals: []Local{
				{Kind: LocalParam, Name: "ks", Type: ints},
				{Kind: LocalVar, Name: "f", Type: have, Dependent: true},
			},
			Blocks: []Block{
				{
					Stmts: []Stmt{
						{Kind: StmtAssign, Rv: RvClosure, Dest: LocalPlace(1), Func: 1, Args: []Operand{Copy(LocalPlace(0), ints)}, Passes: []PassKind{pass}},
					},
					Term: Term{Kind: TermCall, Func: 0, Args: []Arg{{Value: Copy(LocalPlace(1), want), Pass: PassInout}, {Value: Copy(LocalPlace(0), ints), Pass: PassLend}}, Dests: []Place{}, Then: 1},
				},
				{Stmts: []Stmt{{Kind: StmtDrop, Base: LocalPlace(0), Flag: true}}, Term: Term{Kind: TermReturn}},
			},
		}
		main := Func{Name: "main.main", Locals: []Local{}, Blocks: []Block{{Term: Term{Kind: TermReturn}}}}
		p := Program{Types: table, File: source.New("sample.cb", ""), Funcs: []Func{both, lit, outer, main}, Main: 3}
		problems := Verify(p)
		problems = append(problems, VerifyBorrows(p)...)
		return problems
	}
	for _, asked := range []bool{false, true} {
		if problems := build(false, asked); len(problems) != 0 {
			t.Errorf("a function that promises, lent beside a reader of what it captured (a mutating parameter: %v), is refused:\n  %s", asked, strings.Join(problems, "\n  "))
		}
	}
	problems := build(true, true)
	if !strings.Contains(strings.Join(problems, "\n"), "reaches the same value") {
		t.Errorf("a function that writes what it captured, lent beside a reader of that: the verifier says %q", problems)
	}
}
