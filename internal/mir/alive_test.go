package mir

import (
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/types"
)

// Types of the program `choices` builds.
type choiceTypes struct {
	opt   types.Type // int?
	pair  types.Type // struct { o int? }
	union types.Type // int | string
	ints  types.Type // map[string]int
}

// choices returns a small program built by hand, with its types:
//
//	func main.unwrap(o int?) int   returns what o holds, or 0
//	func main.main()               calls it with some(7)
func choices() (Program, choiceTypes) {
	table := types.New()
	ct := choiceTypes{opt: table.Optional(types.Int)}
	ct.pair = table.Struct([]types.Field{{Name: "o", Type: ct.opt}})
	ct.union = table.Interface([]types.IMethod{}, []types.Type{types.Int, types.String})
	ct.ints = table.Map(types.String, types.Int)
	unwrap := Func{
		Name:    "main.unwrap",
		Params:  []int32{0},
		Results: []int32{1},
		Locals: []Local{
			{Kind: LocalParam, Name: "o", Type: ct.opt},
			{Kind: LocalResult, Type: types.Int},
			{Kind: LocalTemp, Type: ct.opt},
			{Kind: LocalTemp, Type: ct.pair},
			{Kind: LocalTemp, Type: ct.union},
			{Kind: LocalTemp, Type: ct.ints},
			{Kind: LocalTemp, Type: types.Int},
		},
		Blocks: []Block{
			{
				Stmts: []Stmt{{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(2), A: Copy(LocalPlace(0), ct.opt)}},
				Term:  Term{Kind: TermSwitch, A: Copy(LocalPlace(2), ct.opt), Targets: []int32{1, 2}},
			},
			{
				Stmts: []Stmt{{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(1), A: Int(0)}},
				Term:  Term{Kind: TermGoto, Then: 3},
			},
			{
				Stmts: []Stmt{{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(1), A: Copy(Payload(2, AltPresent), types.Int)}},
				Term:  Term{Kind: TermGoto, Then: 3},
			},
			{Stmts: []Stmt{}, Term: Term{Kind: TermReturn}},
		},
	}
	main := Func{
		Name: "main.main",
		Locals: []Local{
			{Kind: LocalTemp, Type: ct.opt},
			{Kind: LocalTemp, Type: types.Int},
		},
		Blocks: []Block{
			{
				Stmts: []Stmt{{Kind: StmtAssign, Rv: RvBuild, Dest: LocalPlace(0), Alt: AltPresent, Args: []Operand{Int(7)}}},
				Term:  Term{Kind: TermCall, Func: 0, Args: []Arg{{Value: Copy(LocalPlace(0), ct.opt)}}, Dests: []Place{LocalPlace(1)}, Then: 1},
			},
			{
				Stmts: []Stmt{{Kind: StmtPrint, Args: []Operand{Copy(LocalPlace(1), types.Int)}, Flag: true}},
				Term:  Term{Kind: TermReturn},
			},
		},
	}
	return Program{Types: table, File: source.New("choices.cb", ""), Funcs: []Func{unwrap, main}, Main: 1}, ct
}

func TestChoicesVerify(t *testing.T) {
	p, _ := choices()
	if problems := Verify(p); len(problems) != 0 {
		t.Fatalf("the program does not verify:\n  %s", strings.Join(problems, "\n  "))
	}
	want := `func main.unwrap(_0 o int?) (_1 int) {
    _2 int?
    _3 struct{ o int? }
    _4 interface{ int | string }
    _5 map[string]int
    _6 int
b0:
    _2 = _0
    switch _2 [none: b1, some: b2]
b1:
    _1 = 0
    goto b3
b2:
    _1 = _2.some
    goto b3
b3:
    return
}
`
	if got := FuncText(p, p.Funcs[0]); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

// TestVerifyFindsWrongAlternatives breaks the program in one way at a time. Each is a
// way of reading what a value does not hold, or of building a value that is not one,
// and the verifier must name it.
func TestVerifyFindsWrongAlternatives(t *testing.T) {
	read := func(alt int) Stmt {
		return Stmt{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(1), A: Copy(Payload(2, alt), types.Int)}
	}
	cases := []struct {
		name  string
		harm  func(p *Program, ct choiceTypes)
		wants string
	}{
		{"what it holds, read where it holds nothing", func(p *Program, ct choiceTypes) {
			p.Funcs[0].Blocks[1].Stmts[0] = read(AltPresent)
		}, "_2 is used as its alternative some, which it is not known to hold here"},
		{"read before the switch", func(p *Program, ct choiceTypes) {
			f := &p.Funcs[0]
			f.Blocks[0].Stmts = append(f.Blocks[0].Stmts, read(AltPresent))
		}, "_2 is used as its alternative some"},
		{"read where two paths meet", func(p *Program, ct choiceTypes) {
			p.Funcs[0].Blocks[3].Stmts = []Stmt{read(AltPresent)}
		}, "_2 is used as its alternative some"},
		{"read after the local was assigned again", func(p *Program, ct choiceTypes) {
			f := &p.Funcs[0]
			f.Blocks[2].Stmts = []Stmt{{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(2), A: Copy(LocalPlace(0), ct.opt)}, read(AltPresent)}
		}, "_2 is used as its alternative some"},
		{"read after the local was built as nothing", func(p *Program, ct choiceTypes) {
			f := &p.Funcs[0]
			f.Blocks[2].Stmts = []Stmt{{Kind: StmtAssign, Rv: RvBuild, Dest: LocalPlace(2), Alt: AltAbsent, Args: []Operand{}}, read(AltPresent)}
		}, "_2 is used as its alternative some"},
		{"read after a call put its result in the local", func(p *Program, ct choiceTypes) {
			// b2 calls a function whose result goes to the local, and b4 reads.
			p.Funcs = append(p.Funcs, Func{Name: "main.give", Results: []int32{0}, Locals: []Local{{Kind: LocalResult, Type: ct.opt}}, Blocks: []Block{{Stmts: []Stmt{{Kind: StmtAssign, Rv: RvBuild, Dest: LocalPlace(0), Alt: AltAbsent, Args: []Operand{}}}, Term: Term{Kind: TermReturn}}}})
			f := &p.Funcs[0]
			f.Blocks[2] = Block{Stmts: []Stmt{}, Term: Term{Kind: TermCall, Func: 2, Args: []Arg{}, Dests: []Place{LocalPlace(2)}, Then: 4}}
			f.Blocks = append(f.Blocks, Block{Stmts: []Stmt{read(AltPresent)}, Term: Term{Kind: TermGoto, Then: 3}})
		}, "_2 is used as its alternative some"},
		{"a switch with too few targets", func(p *Program, ct choiceTypes) {
			p.Funcs[0].Blocks[0].Term.Targets = []int32{1}
		}, "a switch with 1 targets on a value of type int?"},
		{"a switch on a number", func(p *Program, ct choiceTypes) {
			p.Funcs[0].Blocks[0].Term.A = Copy(LocalPlace(6), types.Int)
		}, "a switch with 2 targets on a value of type int"},
		{"a switch on a part of a local", func(p *Program, ct choiceTypes) {
			p.Funcs[0].Blocks[0].Term.A = Copy(Field(LocalPlace(3), 0), ct.opt)
		}, "a switch on something that is not a plain local"},
		{"a switch to a block that does not exist", func(p *Program, ct choiceTypes) {
			p.Funcs[0].Blocks[0].Term.Targets = []int32{1, 9}
		}, "a jump to a block that does not exist"},
		{"what a field holds, read in place", func(p *Program, ct choiceTypes) {
			place := Field(LocalPlace(3), 0)
			place.Proj = append(place.Proj, Proj{Kind: ProjPayload, Field: AltPresent})
			p.Funcs[0].Blocks[2].Stmts[0].A = Copy(place, types.Int)
		}, "what an alternative holds is reached through something that is not a plain local"},
		{"nothing, read as a value", func(p *Program, ct choiceTypes) {
			p.Funcs[0].Blocks[1].Stmts[0] = read(AltAbsent)
		}, "a projection does not apply to int?"},
		{"an alternative that does not exist", func(p *Program, ct choiceTypes) {
			p.Funcs[1].Blocks[0].Stmts[0].Alt = 2
		}, "a int? is built as an alternative it does not have"},
		{"a value of the wrong type inside", func(p *Program, ct choiceTypes) {
			p.Funcs[1].Blocks[0].Stmts[0].Args = []Operand{{Kind: OperandZero, Type: types.Bool}}
		}, "the alternative some of int? is built from a value of type bool"},
		{"nothing, built from a value", func(p *Program, ct choiceTypes) {
			p.Funcs[1].Blocks[0].Stmts[0].Alt = AltAbsent
		}, "the alternative none of int? is built from 1 values"},
		{"a member built without its value", func(p *Program, ct choiceTypes) {
			f := &p.Funcs[0]
			f.Blocks[1].Stmts = append(f.Blocks[1].Stmts, Stmt{Kind: StmtAssign, Rv: RvBuild, Dest: LocalPlace(4), Alt: 1, Args: []Operand{}})
		}, "the alternative string of interface{ int | string } is built from 0 values"},
		{"a value built from a part of itself", func(p *Program, ct choiceTypes) {
			p.Funcs[0].Blocks[2].Stmts[0] = Stmt{Kind: StmtAssign, Rv: RvBuild, Dest: LocalPlace(2), Alt: AltPresent, Args: []Operand{Copy(Payload(2, AltPresent), types.Int)}}
		}, "is built from a part of the place it is assigned to"},
		{"the tag of a number", func(p *Program, ct choiceTypes) {
			p.Funcs[0].Blocks[1].Stmts[0] = Stmt{Kind: StmtAssign, Rv: RvTag, Dest: LocalPlace(1), Base: LocalPlace(6)}
		}, "the tag of a int"},
		{"a lookup that yields a plain value", func(p *Program, ct choiceTypes) {
			p.Funcs[0].Blocks[1].Stmts[0] = Stmt{Kind: StmtAssign, Rv: RvMapLookup, Dest: LocalPlace(1), Base: LocalPlace(5), A: Operand{Kind: OperandZero, Type: types.String}}
		}, "what a map[string]int holds under a key is assigned to a place of type int"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p, ct := choices()
			c.harm(&p, ct)
			problems := Verify(p)
			if len(problems) == 0 {
				t.Fatalf("the verifier found nothing wrong")
			}
			if !strings.Contains(strings.Join(problems, "\n"), c.wants) {
				t.Errorf("got:\n  %s\nwant a finding with %q", strings.Join(problems, "\n  "), c.wants)
			}
		})
	}
}

// TestAlternativeIsKnownAfterABuild reads what a local holds right after it was built
// as that alternative, with no switch: the build is knowledge enough. A call that
// gets the local to work on takes the knowledge away.
func TestAlternativeIsKnownAfterABuild(t *testing.T) {
	p, _ := choices()
	f := &p.Funcs[0]
	f.Blocks[1].Stmts = []Stmt{
		{Kind: StmtAssign, Rv: RvBuild, Dest: LocalPlace(2), Alt: AltPresent, Args: []Operand{Int(3)}},
		{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(1), A: Copy(Payload(2, AltPresent), types.Int)},
	}
	if problems := Verify(p); len(problems) != 0 {
		t.Fatalf("a read after a build is reported:\n  %s", strings.Join(problems, "\n  "))
	}
	// Writing into what the alternative holds changes no tag.
	f.Blocks[2].Stmts = []Stmt{
		{Kind: StmtAssign, Rv: RvUse, Dest: Payload(2, AltPresent), A: Int(4)},
		{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(1), A: Copy(Payload(2, AltPresent), types.Int)},
	}
	if problems := Verify(p); len(problems) != 0 {
		t.Fatalf("a write into what an alternative holds is reported:\n  %s", strings.Join(problems, "\n  "))
	}
}
