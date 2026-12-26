package mir

import (
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/types"
)

// lentInside builds a program that lends one function twice, each time inside an optional:
//
//	func main.both(f (mutating func())?, g (mutating func())?)
//	func main.pass(x mutating func())    both(x, y)
//	func main.main()                     n := 0; inc := func() { n = 1 }; both(inc, inc)
//
// called says whether each of the two optionals of main.pass is lent to be called, and twice
// whether both hold x: the second is empty otherwise. reads says that main.pass was lent x for
// reading, and only that main.both only reads what it is lent. Without literal main.main is
// empty.
func lentInside(called [2]bool, twice bool, reads bool, only bool, literal bool) Program {
	table := types.New()
	step := table.Mutating(table.Func([]types.Type{}, []types.Mode{}, []bool{}, false, table.Tuple([]types.Type{})))
	maybe := table.Optional(step)
	back := []Block{{Stmts: []Stmt{}, Term: Term{Kind: TermReturn}}}
	both := Func{
		Name:   "main.both",
		Params: []int32{0, 1},
		Locals: []Local{{Kind: LocalParam, Name: "f", Type: maybe, Dependent: true, ReadOnly: only}, {Kind: LocalParam, Name: "g", Type: maybe, Dependent: true, ReadOnly: only}},
		Blocks: back,
	}
	made := func(dest int32, from int32, mut bool) Stmt {
		return Stmt{Kind: StmtAssign, Rv: RvBuild, Alt: AltPresent, Dest: LocalPlace(dest), Args: []Operand{Copy(LocalPlace(from), step)}, Mut: mut}
	}
	lends := func(first int32) []Block {
		args := []Arg{{Value: Copy(LocalPlace(first), maybe), Pass: PassLend}, {Value: Copy(LocalPlace(first+1), maybe), Pass: PassLend}}
		return []Block{{Term: Term{Kind: TermCall, Func: 0, Args: args, Dests: []Place{}, Then: 1}}, {Stmts: []Stmt{}, Term: Term{Kind: TermReturn}}}
	}
	pass := Func{
		Name:   "main.pass",
		Params: []int32{0},
		Locals: []Local{{Kind: LocalParam, Name: "x", Type: step, Dependent: true, ReadOnly: reads}, {Kind: LocalTemp, Type: maybe, Dependent: true}, {Kind: LocalTemp, Type: maybe, Dependent: true}},
		Blocks: lends(1),
	}
	pass.Blocks[0].Stmts = []Stmt{made(1, 0, called[0]), made(2, 0, called[1])}
	if !twice {
		pass.Blocks[0].Stmts[1] = Stmt{Kind: StmtAssign, Rv: RvBuild, Alt: AltAbsent, Dest: LocalPlace(2), Args: []Operand{}}
	}
	one := Func{
		Name:     "main.main.func1",
		Captures: 1,
		Params:   []int32{0},
		Locals:   []Local{{Kind: LocalParam, Name: "n", Type: types.Int, Ref: true, Dependent: true}},
		Blocks:   []Block{{Stmts: []Stmt{{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(0), A: Int(1)}}, Term: Term{Kind: TermReturn}}},
	}
	main := Func{Name: "main.main", Locals: []Local{}, Blocks: back}
	if literal {
		main.Locals = []Local{{Kind: LocalVar, Name: "n", Type: types.Int}, {Kind: LocalVar, Name: "inc", Type: step, Dependent: true}, {Kind: LocalTemp, Type: maybe, Dependent: true}, {Kind: LocalTemp, Type: maybe, Dependent: true}}
		main.Blocks = lends(2)
		main.Blocks[0].Stmts = []Stmt{
			{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(0), A: Int(0)},
			{Kind: StmtAssign, Rv: RvClosure, Dest: LocalPlace(1), Func: 2, Args: []Operand{Copy(LocalPlace(0), types.Int)}, Passes: []PassKind{PassInout}},
			made(2, 1, true),
			made(3, 1, true),
		}
	}
	return Program{Types: table, File: source.New("inside.cb", ""), Funcs: []Func{both, pass, one, main}, Globals: []Global{}, Start: []int32{}, Main: 3}
}

// TestFunctionLentInsideAnOptional holds the verifier to what an optional does that is made for
// a call and borrows the function in it: whoever has it may call the function, where the
// statement that makes it says so, and then nothing else that the call is lent reaches it.
func TestFunctionLentInsideAnOptional(t *testing.T) {
	yes, no := [2]bool{true, true}, [2]bool{}
	for _, c := range []struct {
		name  string
		p     Program
		wants string // a part of what is said, or nothing for a program that is right
	}{
		{"one function, to be called", lentInside(yes, false, false, false, false), ""},
		{"one function twice, to be read", lentInside(no, true, true, true, false), ""},
		{"lent for reading, and lent on to be called", lentInside(yes, false, true, false, false), "to be called, a function that was lent for reading"},
		{"lent for reading, and the call may call it", lentInside(no, false, true, false, false), "a write through _1, which was not lent for writing"},
		{"one function twice, to be called", lentInside(yes, true, false, false, false), "reaches the same value"},
		{"one literal twice, to be called", lentInside(yes, false, false, false, true), "reaches the same value"},
	} {
		said := append(Verify(c.p), VerifyBorrows(c.p)...)
		found := false
		for _, problem := range said {
			found = found || c.wants != "" && strings.Contains(problem, c.wants)
		}
		if c.wants == "" && len(said) > 0 || c.wants != "" && !found {
			t.Errorf("%s: the verifier says %q, want %q", c.name, said, c.wants)
		}
	}
}
