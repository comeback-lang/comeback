package mir

import (
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/types"
)

// TestWhatGivesACapturedVariableAnotherValue holds both finders of what a literal gives another value to
// every way in which it can: the one that sets the mark, and the one by which the verifier asks for
// it. The program is one literal, whose parameter _0 is the variable that it captured: a slice, a map or
// a function value. Its _1 is a value of its own of the same type, and its _2 stands for a place.
func TestWhatGivesACapturedVariableAnotherValue(t *testing.T) {
	const (
		slice = 1 << iota
		dict
		function
		all = slice | dict | function
	)
	table := types.New()
	ints := table.Slice(types.Int)
	entries := table.Map(types.String, types.Int)
	calls := table.Func([]types.Type{}, []types.Mode{}, []bool{}, false, table.Tuple([]types.Type{}))
	empty := table.Interface([]types.IMethod{}, []types.Type{})
	g, own, ref := LocalPlace(0), LocalPlace(1), LocalPlace(2)
	element := Place{Root: 0, Proj: []Proj{{Kind: ProjIndex, Local: 1}}}
	through := func(s Stmt) []Stmt { return []Stmt{{Kind: StmtBorrow, Dest: ref, Base: g, Mut: true}, s} }
	for _, kind := range []struct {
		name string
		bit  int
		typ  types.Type
	}{{"a slice", slice, ints}, {"a map", dict, entries}, {"a function value", function, calls}} {
		read := Copy(g, kind.typ)
		lend := func(t TermKind, fn int32) Term {
			return Term{Kind: t, Func: fn, Args: []Arg{{Value: read, Pass: PassInout}}}
		}
		held := func(rv RvalueKind, fn int32) []Stmt {
			return []Stmt{{Kind: StmtAssign, Dest: LocalPlace(3), Rv: rv, Func: fn, Args: []Operand{read}, Passes: []PassKind{PassInout}}}
		}
		// The functions that the literal, function 0, may hand its variable on to.
		const (
			declared = iota + 1
			variable
			writes
			keeps
			hands
		)
		cases := []struct {
			name  string
			stmts []Stmt
			term  Term
			wants int
		}{
			{"nothing", []Stmt{}, Term{}, 0},
			{"a read", []Stmt{{Kind: StmtAssign, Dest: own, A: read}}, Term{}, 0},
			{"an element that is written", []Stmt{{Kind: StmtAssign, Dest: element}}, Term{}, 0},
			{"an assignment", []Stmt{{Kind: StmtAssign, Dest: g}}, Term{}, all},
			{"an exchange", []Stmt{{Kind: StmtSwap, Dest: own, Base: g}}, Term{}, all},
			{"an exchange the other way round", []Stmt{{Kind: StmtSwap, Dest: g, Base: own}}, Term{}, all},
			{"a value that is taken out", []Stmt{{Kind: StmtAssign, Dest: own, Rv: RvReplace, Base: g}}, Term{}, all},
			{"a last element that is taken out", []Stmt{{Kind: StmtAssign, Dest: LocalPlace(3), Rv: RvPop, Base: g}}, Term{}, all},
			{"a borrow", []Stmt{{Kind: StmtBorrow, Dest: ref, Base: g, Mut: true}}, Term{}, 0},
			{"an assignment through a borrow", through(Stmt{Kind: StmtAssign, Dest: ref}), Term{}, all},
			{"an exchange through a borrow", through(Stmt{Kind: StmtSwap, Dest: ref, Base: own}), Term{}, all},
			{"an address", []Stmt{{Kind: StmtAssign, Dest: LocalPlace(3), Rv: RvAddr, Base: g}}, Term{}, 0},
			{"an interface value to write through", []Stmt{{Kind: StmtAssign, Dest: LocalPlace(4), Rv: RvInterface, A: read, Flag: true, Mut: true}}, Term{}, dict},
			{"an interface value to read", []Stmt{{Kind: StmtAssign, Dest: LocalPlace(4), Rv: RvInterface, A: read, Flag: true}}, Term{}, 0},
			{"a call that yields it", []Stmt{}, Term{Kind: TermCall, Func: keeps, Dests: []Place{g}}, all},
			{"a map that is looked in", []Stmt{}, Term{Kind: TermFind, Dests: []Place{g}}, 0},
			{"a function that is lent it", []Stmt{}, lend(TermCall, declared), dict},
			{"a function that is lent the variable", []Stmt{}, lend(TermCall, variable), all},
			{"a function that does not exist", []Stmt{}, lend(TermCall, 99), all},
			{"a literal that gives it another value", []Stmt{}, lend(TermCall, writes), all},
			{"a literal that does not", []Stmt{}, lend(TermCall, keeps), 0},
			{"a literal that hands it on to one that does", []Stmt{}, lend(TermCall, hands), all},
			{"a function value that gives it another value", held(RvClosure, writes), Term{}, all},
			{"a function value that does not", held(RvClosure, keeps), Term{}, 0},
			{"a deferred call that gives it another value", held(RvDefer, hands), Term{}, all},
		}
		for _, c := range cases {
			body := func(captures int32, stmts []Stmt, term Term) Func {
				return Func{Captures: captures, Params: []int32{0}, Results: []int32{}, Locals: []Local{
					{Type: kind.typ, Ref: true, Dependent: true}, {Type: kind.typ}, {Type: kind.typ, Ref: true, Dependent: true}, {Type: types.Int}, {Type: empty, Dependent: true},
				}, Blocks: []Block{{Stmts: stmts, Term: term}}}
			}
			none := []Stmt{}
			p := Program{Types: table, Funcs: []Func{
				body(1, c.stmts, c.term), body(0, none, Term{}), body(0, none, Term{}),
				body(1, []Stmt{{Kind: StmtAssign, Dest: g}}, Term{}), body(1, none, Term{}), body(1, none, lend(TermCall, writes)),
			}}
			p.Funcs[variable].Locals[0].Whole = kind.bit != dict
			if kind.bit == dict && c.name == "a function that is lent the variable" {
				continue // no word says so of a map
			}
			want := c.wants&kind.bit != 0
			if got := replaces(p, carries(p))[0][0]; got != want {
				t.Errorf("%s, %s: the verifier finds %v, want %v", kind.name, c.name, got, want)
			}
			MarkCaptures(p)
			if got := p.Funcs[0].Locals[0].Whole; got != want {
				t.Errorf("%s, %s: the mark is %v, want %v", kind.name, c.name, got, want)
			}
		}
	}
}

// TestTheMarkOnACapture breaks the mark in a program where a literal gives a slice that it captured
// another length. Both ownership passes believe the mark, so the verifier must name each case.
func TestTheMarkOnACapture(t *testing.T) {
	missing := "main.put.func1, the parameters: a whole value is stored through _0, which a literal captured, and no mark says so"
	cases := []struct {
		name  string
		harm  func(f Func)
		wants string
	}{
		{"the mark", func(f Func) { f.Locals[0].Whole = true }, ""},
		{"no mark", func(f Func) {}, missing},
		{"a mark on what is only read", func(f Func) { f.Locals[0].Whole, f.Locals[0].ReadOnly = true, true }, "_0, which a literal captured, is marked as given another value"},
		{"a mark on a number", func(f Func) { f.Locals[0].Whole, f.Locals[0].Type, f.Locals[1].Type = true, types.Int, types.Int }, "_0, which a literal captured, is marked as given another value"},
	}
	for _, c := range cases {
		p, _ := growers()
		p.Funcs[growLiteral].Blocks[0].Stmts[0] = Stmt{Kind: StmtSwap, Dest: LocalPlace(0), Base: LocalPlace(1)}
		c.harm(p.Funcs[growLiteral])
		said := strings.Join(Verify(p), "\n")
		if c.wants != "" && !strings.Contains(said, c.wants) || c.wants == "" && strings.Contains(said, "which a literal captured") {
			t.Errorf("%s: the verifier says %q, want %q", c.name, said, c.wants)
		}
	}
}
