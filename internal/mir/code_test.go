package mir

import (
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/types"
)

// pointed returns the program of foreign with a third function, which calls a function of C through
// its address, and a main that takes the address, shows it as an `unsafe.Pointer` and calls it:
//
//	extern func c.Func(_0 c.Func[func(int32) int32], _1 int32) int32
//	    _2 = extern *(_0, _1)
//	func main.main()
//	    _3 = code main.abs           at 10..13
//	    _4 = convert(_3)             at 14..20
//	    _0 = call c.Func(_3, 0)      at 30..40
func pointed() Program {
	p := foreign()
	T := p.Types
	code := T.CFunc(p.Funcs[1].Locals[1].Type)
	p.Funcs = append(p.Funcs, Func{
		Name:   "c.Func",
		Extern: ThroughPointer,
		Locals: []Local{
			{Kind: LocalParam, Type: code},
			{Kind: LocalParam, Type: types.Int32},
			{Kind: LocalResult, Type: types.Int32},
		},
		Params:       []int32{0, 1},
		Results:      []int32{2},
		UnsafeBlocks: []source.Span{},
		Blocks: []Block{{
			Stmts: []Stmt{{Kind: StmtAssign, Rv: RvExtern, Dest: LocalPlace(2)}},
			Term:  Term{Kind: TermReturn},
		}},
	})
	p.Funcs[1].Locals = append(p.Funcs[1].Locals, Local{Kind: LocalVar, Name: "f", Type: code}, Local{Kind: LocalVar, Name: "p", Type: T.Raw(types.Invalid)})
	p.Funcs[1].Blocks[0] = Block{
		Stmts: []Stmt{
			{Kind: StmtAssign, Rv: RvCode, Func: 0, Dest: LocalPlace(3), Span: source.Span{Start: 10, End: 13}},
			{Kind: StmtAssign, Rv: RvConvert, A: Copy(LocalPlace(3), code), Dest: LocalPlace(4), Span: source.Span{Start: 14, End: 20}},
		},
		Term: Term{Kind: TermCall, Func: 2, Args: []Arg{{Value: Copy(LocalPlace(3), code)}, {Value: Zero(types.Int32)}}, Dests: []Place{LocalPlace(0)}, Then: 1, Span: source.Span{Start: 30, End: 40}},
	}
	p.Types = T
	return p
}

func TestPointedVerifies(t *testing.T) {
	p := pointed()
	if problems := Verify(p); len(problems) != 0 {
		t.Fatalf("the program does not verify:\n%s", strings.Join(problems, "\n"))
	}
	// An address is taken anywhere, and only what is said of it is not.
	p.Funcs[1].Blocks[0].Stmts[0].Span = source.Span{Start: 1, End: 4}
	if problems := Verify(p); len(problems) != 0 {
		t.Fatalf("the program does not verify with the address taken outside of the block:\n%s", strings.Join(problems, "\n"))
	}
	text := Text(p)
	for _, want := range []string{"_3 = code main.abs", "extern *(_0, _1)"} {
		if !strings.Contains(text, want) {
			t.Errorf("the text of the program does not have %q:\n%s", want, text)
		}
	}
}

// TestVerifyHoldsAPointerToAFunctionOfC is the second net of `c.Func`. The checker has the name of an
// `extern` function be a value of the type that its signature gives, has only an `unsafe` block call one
// or say something else of the address, and lets nothing reach through it.
func TestVerifyHoldsAPointerToAFunctionOfC(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(p *Program)
		want   string
	}{
		{"the call stands before the block", func(p *Program) { p.Funcs[1].Blocks[0].Term.Span = source.Span{Start: 1, End: 4} }, "a call of c.Func, a function of C, stands outside every `unsafe` block"},
		{"the conversion stands before the block", func(p *Program) { p.Funcs[1].Blocks[0].Stmts[1].Span = source.Span{Start: 1, End: 4} }, "is converted to the type unsafe.Pointer outside every `unsafe` block"},
		{"the conversion has no span", func(p *Program) { p.Funcs[1].Blocks[0].Stmts[1].Span = source.Span{} }, "is converted to the type unsafe.Pointer outside every `unsafe` block"},
		{"a conversion to a pointer to a value", func(p *Program) { p.Funcs[1].Locals[4].Type = p.Types.Raw(types.Int32) }, "code and what is no code"},
		{"a conversion to a number", func(p *Program) { p.Funcs[1].Locals[4].Type = types.Uintptr }, "code and what is no code"},
		{"an address that is moved", func(p *Program) {
			s := p.Funcs[1].Blocks[0].Stmts
			s[1] = Stmt{Kind: StmtAssign, Rv: RvOffset, A: s[1].A, B: Int(1), Dest: LocalPlace(3), Span: s[1].Span}
		}, "an offset from a c.Func"},
		{"a place behind the address", func(p *Program) {
			s := p.Funcs[1].Blocks[0].Stmts
			s[1].Rv, s[1].Dest = RvRead, LocalPlace(0)
		}, "a read through a c.Func"},
		{"the address of a function of comeback", func(p *Program) { p.Funcs[1].Blocks[0].Stmts[0].Func = 1 }, "the address of main.main, which is no function of C"},
		{"the address of a call through a pointer", func(p *Program) { p.Funcs[1].Blocks[0].Stmts[0].Func = 2 }, "the address of c.Func, which is no function of C"},
		{"the address of no function", func(p *Program) { p.Funcs[1].Blocks[0].Stmts[0].Func = 7 }, "the address of a function that does not exist"},
		{"the address as an `unsafe.Pointer`", func(p *Program) { p.Funcs[1].Blocks[0].Stmts[0].Dest = LocalPlace(4) }, "the address of main.abs as a unsafe.Pointer"},
		{"a function with another parameter", func(p *Program) { p.Funcs[0].Locals[0].Type = types.Int64 }, "parameter 1 of main.abs as a c.Func"},
		{"a function with another result", func(p *Program) { p.Funcs[0].Locals[1].Type = types.Int64 }, "the result of main.abs as a c.Func"},
		{"a function with one parameter less", func(p *Program) {
			p.Funcs[0].Params = []int32{}
		}, "the address of main.abs as a c.Func"},
		{"a call without the address", func(p *Program) { p.Funcs[2].Params = []int32{} }, "a call through the address of a function of C without the address"},
		{"a call through something else", func(p *Program) { p.Funcs[2].Locals[0].Type = p.Types.Raw(types.Invalid) }, "a call through the address of a function of C without the address"},
		{"a call with a parameter of another type", func(p *Program) { p.Funcs[2].Locals[1].Type = types.Int64 }, "with a parameter 1 of type int64"},
		{"a call with a parameter less", func(p *Program) { p.Funcs[2].Params = []int32{0} }, "with other parameters or results"},
		{"a call with a result of another type", func(p *Program) { p.Funcs[2].Locals[2].Type = types.Int64 }, "with a result of type int64"},
		{"a statement beside the call", func(p *Program) {
			p.Funcs[2].Blocks[0].Stmts = append(p.Funcs[2].Blocks[0].Stmts, p.Funcs[2].Blocks[0].Stmts[0])
		}, "a function declared for the function * of C that is not that one call"},
	} {
		p := pointed()
		tc.change(&p)
		problems := strings.Join(Verify(p), "\n")
		if !strings.Contains(problems, tc.want) {
			t.Errorf("%s: want a finding with %q, got:\n%s", tc.name, tc.want, problems)
		}
	}
}

// TestJSONMarksAPointerToAFunctionOfC holds the JSON of a program to say of a `c.Func` that what it
// points at is code: its element is the function type, as that of a raw pointer is what lies there.
func TestJSONMarksAPointerToAFunctionOfC(t *testing.T) {
	text := JSON(pointed())
	if !strings.Contains(text, ",\"code\":true}") {
		t.Errorf("no raw pointer type is marked as the address of code")
	}
	if !strings.Contains(text, "\"rv\":\"code\"") || !strings.Contains(text, "\"extern\":\"*\"") {
		t.Errorf("the address that is taken, or the call through it, is not written")
	}
	if strings.Contains(JSON(foreign()), "\"code\":true") {
		t.Errorf("a program without a pointer to a function of C has a type that is marked as one")
	}
}
