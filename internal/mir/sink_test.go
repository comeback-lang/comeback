package mir

import (
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/types"
)

// closing returns a program built by hand that calls, through an interface value, a
// method which the interface lists as `sink` and one it lists without a mode:
//
//	type Closer interface { sink Close(); Name() }
//	type Pair struct { a Closer; b Closer }
//
//	func main.shut(c Closer)          owns c
//	    call (Closer).Close(move c)
//	func main.peek(c lent Closer)     is lent c
//	    call (Closer).Name(lend c)
//	func main.second(p Pair)          owns p
//	    _1 = move p.b
//	    call (Closer).Close(move _1)
//	    drop p.a
func closing() (Program, types.Type) {
	table := types.New()
	sig := table.Func([]types.Type{}, []types.Mode{}, []bool{}, false, table.Tuple([]types.Type{}))
	closer := table.Interface([]types.IMethod{{Name: "Close", Sig: sig, Mode: types.ModeSink}, {Name: "Name", Sig: sig}}, []types.Type{})
	pair := table.Struct([]types.Field{{Name: "a", Type: closer}, {Name: "b", Type: closer}})
	shut := Func{
		Name:   "main.shut",
		Params: []int32{0},
		Locals: []Local{{Kind: LocalParam, Name: "c", Type: closer}},
		Blocks: []Block{
			{Stmts: []Stmt{}, Term: Term{Kind: TermCallMethod, Slot: 0, Args: []Arg{{Value: Move(LocalPlace(0), closer), Pass: PassMove}}, Dests: []Place{}, Then: 1}},
			{Stmts: []Stmt{}, Term: Term{Kind: TermReturn}},
		},
	}
	peek := Func{
		Name:   "main.peek",
		Params: []int32{0},
		Locals: []Local{{Kind: LocalParam, Name: "c", Type: closer, Dependent: true}},
		Blocks: []Block{
			{Stmts: []Stmt{}, Term: Term{Kind: TermCallMethod, Slot: 1, Args: []Arg{{Value: Copy(LocalPlace(0), closer), Pass: PassLend}}, Dests: []Place{}, Then: 1}},
			{Stmts: []Stmt{}, Term: Term{Kind: TermReturn}},
		},
	}
	second := Func{
		Name:   "main.second",
		Params: []int32{0},
		Locals: []Local{{Kind: LocalParam, Name: "p", Type: pair}, {Kind: LocalTemp, Type: closer, Given: "Close"}},
		Blocks: []Block{
			{
				Stmts: []Stmt{{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(1), A: Move(Field(LocalPlace(0), 1), closer)}},
				Term:  Term{Kind: TermCallMethod, Slot: 0, Args: []Arg{{Value: Move(LocalPlace(1), closer), Pass: PassMove}}, Dests: []Place{}, Then: 1},
			},
			{
				Stmts: []Stmt{{Kind: StmtEnd, Base: LocalPlace(1)}, {Kind: StmtDrop, Base: Field(LocalPlace(0), 0)}},
				Term:  Term{Kind: TermReturn},
			},
		},
	}
	main := Func{Name: "main.main", Locals: []Local{}, Blocks: []Block{{Stmts: []Stmt{}, Term: Term{Kind: TermReturn}}}}
	return Program{Types: table, File: source.New("closing.cb", ""), Funcs: []Func{shut, peek, second, main}, Globals: []Global{}, Start: []int32{}, Main: 3}, closer
}

func TestClosingVerifies(t *testing.T) {
	p, _ := closing()
	if problems := Verify(p); len(problems) != 0 {
		t.Fatalf("the program as it is: %q", problems)
	}
	if problems := VerifyFrees(p); len(problems) != 0 {
		t.Fatalf("the frees of the program as it is: %q", problems)
	}
}

// TestVerifyHoldsAConsumingCallToItsForm breaks the program of closing in one way at a
// time. The entry of a method that an interface lists as `sink` frees what the value
// holds, and the call frees the box: a call that only lends the value would leave its
// owner with a value that was freed, and one made on a value that the function does
// not own, or on a part of one, would free what another still uses. The entry of any
// other method frees nothing: a call that gives it the value would lose the value. The
// checker lets no program write any of these; the verifier must name each from MIR.
func TestVerifyHoldsAConsumingCallToItsForm(t *testing.T) {
	_, closer := closing()
	const shut, peek, second = 0, 1, 2
	on := func(fn int, arg Arg) func(p *Program) {
		return func(p *Program) {
			p.Funcs[fn].Blocks[0].Term.Args[0] = arg
		}
	}
	cases := []struct {
		name  string
		harm  func(p *Program)
		wants string
	}{
		{"the value is only lent to a method that consumes it", on(shut, Arg{Value: Copy(LocalPlace(0), closer), Pass: PassLend}),
			"a call of (interface{ sink Close(); Name() }).Close, which consumes the value, that is not given the value"},
		{"the value is moved and said to be lent", on(shut, Arg{Value: Move(LocalPlace(0), closer), Pass: PassLend}),
			"a call of (interface{ sink Close(); Name() }).Close, which consumes the value, that is not given the value"},
		{"the value is said to be given and is not moved", on(shut, Arg{Value: Copy(LocalPlace(0), closer), Pass: PassMove}),
			"a call of (interface{ sink Close(); Name() }).Close, which consumes the value, that is not given the value"},
		{"a value that is only lent is consumed", func(p *Program) {
			p.Funcs[peek].Blocks[0].Term.Slot = 0
			p.Funcs[peek].Blocks[0].Term.Args[0] = Arg{Value: Move(LocalPlace(0), closer), Pass: PassMove}
		}, "a call of (interface{ sink Close(); Name() }).Close, which consumes the value, on a value that is no local of its own"},
		{"a field is consumed where it is", func(p *Program) {
			p.Funcs[second].Blocks[0].Stmts = []Stmt{}
			p.Funcs[second].Blocks[0].Term.Args[0] = Arg{Value: Move(Field(LocalPlace(0), 1), closer), Pass: PassMove}
		}, "a call of (interface{ sink Close(); Name() }).Close, which consumes the value, on a value that is no local of its own"},
		{"a method that is lent the value is given it", on(peek, Arg{Value: Move(LocalPlace(0), closer), Pass: PassLend}),
			"a call of (interface{ sink Close(); Name() }).Name, which is lent the value, that takes the value over"},
		{"a method that is lent the value is passed it to keep", on(peek, Arg{Value: Copy(LocalPlace(0), closer), Pass: PassMove}),
			"the value of a call of (interface{ sink Close(); Name() }).Name is passed the wrong way"},
	}
	for _, c := range cases {
		p, _ := closing()
		c.harm(&p)
		problems := Verify(p)
		found := false
		for _, problem := range problems {
			found = found || strings.Contains(problem, c.wants)
		}
		if !found {
			t.Errorf("%s: the verifier says %q, want %q", c.name, problems, c.wants)
		}
	}
}

// TestAConsumedValueIsGone holds the frees to a call that consumes: the value it was
// given is nowhere afterwards. A second call through it, a free of it and a field that
// is left behind are each found by the pass that follows the frees.
func TestAConsumedValueIsGone(t *testing.T) {
	_, closer := closing()
	const shut, second = 0, 2
	cases := []struct {
		name  string
		harm  func(p *Program)
		wants string
	}{
		{"the value is used after the call", func(p *Program) {
			f := &p.Funcs[shut]
			f.Blocks[1] = Block{Stmts: []Stmt{}, Term: Term{Kind: TermCallMethod, Slot: 1, Args: []Arg{{Value: Copy(LocalPlace(0), closer), Pass: PassLend}}, Dests: []Place{}, Then: 2}}
			f.Blocks = append(f.Blocks, Block{Stmts: []Stmt{}, Term: Term{Kind: TermReturn}})
		}, "`_0` is used where it may hold no value"},
		{"the value is consumed twice", func(p *Program) {
			f := &p.Funcs[shut]
			f.Blocks[1] = f.Blocks[0]
			f.Blocks[1].Term.Then = 2
			f.Blocks = append(f.Blocks, Block{Stmts: []Stmt{}, Term: Term{Kind: TermReturn}})
		}, "`_0` is moved from where it may hold no value"},
		{"the value is freed after the call", func(p *Program) {
			f := &p.Funcs[shut]
			f.Blocks[1].Stmts = []Stmt{{Kind: StmtDrop, Base: LocalPlace(0)}}
		}, "`_0` is freed where it may hold no value, or only a part of one"},
		{"the box is freed after the call", func(p *Program) {
			f := &p.Funcs[shut]
			f.Blocks[1].Stmts = []Stmt{{Kind: StmtDrop, Base: LocalPlace(0), Flag: true}}
		}, "the allocation of `_0` is freed where it may hold no value"},
		{"the other field is left behind", func(p *Program) {
			f := &p.Funcs[second]
			f.Blocks[1].Stmts = f.Blocks[1].Stmts[:1]
		}, "`_0` may still own a value where the function returns"},
		{"the field that was consumed is freed", func(p *Program) {
			f := &p.Funcs[second]
			f.Blocks[1].Stmts = append(f.Blocks[1].Stmts, Stmt{Kind: StmtDrop, Base: Field(LocalPlace(0), 1)})
		}, "`_0.b` is freed where it may hold no value, or only a part of one"},
	}
	for _, c := range cases {
		p, _ := closing()
		c.harm(&p)
		problems := VerifyFrees(p)
		found := false
		for _, problem := range problems {
			found = found || strings.Contains(problem, c.wants)
		}
		if !found {
			t.Errorf("%s: the verifier says %q, want %q", c.name, problems, c.wants)
		}
	}
}
