package mir

import (
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/types"
)

// reaching returns a program built by hand whose function main holds each of the
// operations that reach through a raw pointer, with the span each stands at:
//
//	func main.main()
//	    p := addr(x)
//	    r = pointee(p)    at 10..12
//	    r = 7
//	    v := read(p)      at 20..34
//	    w := raw slice(p, 1)   at 40..58
//
// The function has one `unsafe` block, from 5 to 60.
func reaching() Program {
	table := types.New()
	ptr := table.Raw(types.Int)
	ints := table.Slice(types.Int)
	main := Func{
		Name: "main.main",
		Locals: []Local{
			{Kind: LocalVar, Name: "x", Type: types.Int},
			{Kind: LocalVar, Name: "p", Type: ptr},
			{Kind: LocalTemp, Type: types.Int, Ref: true, Dependent: true},
			{Kind: LocalVar, Name: "v", Type: types.Int},
			{Kind: LocalTemp, Type: ints, Dependent: true},
		},
		UnsafeBlocks: []source.Span{{Start: 5, End: 60}},
		Blocks: []Block{{
			Stmts: []Stmt{
				{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(0), A: Int(1)},
				{Kind: StmtAssign, Rv: RvAddr, Dest: LocalPlace(1), Base: LocalPlace(0)},
				{Kind: StmtAssign, Rv: RvPointee, Dest: LocalPlace(2), A: Copy(LocalPlace(1), ptr), Mut: true, Span: source.Span{Start: 10, End: 12}},
				{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(2), A: Int(7), Drops: true},
				{Kind: StmtAssign, Rv: RvRead, Dest: LocalPlace(3), A: Copy(LocalPlace(1), ptr), Span: source.Span{Start: 20, End: 34}},
				{Kind: StmtAssign, Rv: RvRawSlice, Dest: LocalPlace(4), A: Copy(LocalPlace(1), ptr), B: Int(1), Mut: true, Span: source.Span{Start: 40, End: 58}},
			},
			Term: Term{Kind: TermReturn},
		}},
	}
	return Program{Types: table, Funcs: []Func{main}, Globals: []Global{}, Start: []int32{}, Main: 0}
}

// The three statements of reaching that reach through a raw pointer.
var reachingStmts = []int{2, 4, 5}

func TestReachingVerifies(t *testing.T) {
	if problems := Verify(reaching()); len(problems) != 0 {
		t.Fatalf("the program does not verify:\n%s", strings.Join(problems, "\n"))
	}
}

// TestVerifyFindsOperationsOutsideABlock is the second net of the `unsafe` block: the
// checker reports an operation outside a block from the tree, and the verifier, which
// knows nothing of that walk, holds every such statement to lie inside the span of a
// block of its function, with both of its ends.
func TestVerifyFindsOperationsOutsideABlock(t *testing.T) {
	const finding = "an operation that reaches through a raw pointer stands outside every `unsafe` block"
	for _, tc := range []struct {
		name   string
		change func(f *Func, at int)
	}{
		{"the function has no block", func(f *Func, at int) { f.UnsafeBlocks = []source.Span{} }},
		{"the statement stands before the block", func(f *Func, at int) { f.Blocks[0].Stmts[at].Span = source.Span{Start: 1, End: 4} }},
		{"the statement stands after the block", func(f *Func, at int) { f.Blocks[0].Stmts[at].Span = source.Span{Start: 61, End: 70} }},
		{"the statement starts before the block", func(f *Func, at int) { f.Blocks[0].Stmts[at].Span.Start = 3 }},
		{"the statement ends after the block", func(f *Func, at int) { f.Blocks[0].Stmts[at].Span.End = 61 }},
		{"the statement has no span", func(f *Func, at int) { f.Blocks[0].Stmts[at].Span = source.Span{} }},
		{"the statement has an empty span inside the block", func(f *Func, at int) { f.Blocks[0].Stmts[at].Span = source.Span{Start: 30, End: 30} }},
		{"the block is one of another place", func(f *Func, at int) { f.UnsafeBlocks = []source.Span{{Start: 100, End: 160}} }},
	} {
		for _, at := range reachingStmts {
			p := reaching()
			tc.change(&p.Funcs[0], at)
			problems := Verify(p)
			found := 0
			for _, problem := range problems {
				if strings.Contains(problem, finding) {
					found++
				}
			}
			if found == 0 {
				t.Errorf("%s, statement %d: the verifier found nothing; it said:\n%s", tc.name, at, strings.Join(problems, "\n"))
			}
		}
	}
}

// TestVerifyHoldsRawOperationsToTheirTypes checks the rules on what each operation
// reads and where its value goes.
func TestVerifyHoldsRawOperationsToTheirTypes(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(p *Program)
		want   string
	}{
		{"a place behind an untyped pointer", func(p *Program) {
			p.Funcs[0].Locals[1].Type = p.Types.Raw(types.Invalid)
			p.Funcs[0].Blocks[0].Stmts[1] = Stmt{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(1), A: Operand{Kind: OperandZero, Type: p.Funcs[0].Locals[1].Type}}
			for _, at := range reachingStmts {
				p.Funcs[0].Blocks[0].Stmts[at].A.Type = p.Funcs[0].Locals[1].Type
			}
		}, "the place behind a unsafe.Pointer"},
		{"a place that is no ref temporary", func(p *Program) { p.Funcs[0].Locals[2].Ref = false }, "is assigned to something that is not a ref temporary"},
		{"a place that cannot be written", func(p *Program) { p.Funcs[0].Blocks[0].Stmts[2].Mut = false }, "stands as a place that cannot be written"},
		{"a read as another type", func(p *Program) { p.Funcs[0].Locals[3].Type = types.String }, "is read as a string"},
		{"a window in a local that owns", func(p *Program) { p.Funcs[0].Locals[4].Dependent = false }, "goes to something that is not a dependent local"},
		{"a window whose length is no int", func(p *Program) {
			p.Funcs[0].Blocks[0].Stmts[5].B = Operand{Kind: OperandConst, Type: types.Uint8, Value: Int(1).Value}
		}, "the length of a window from a raw pointer has the type"},
	} {
		p := reaching()
		tc.change(&p)
		problems := strings.Join(Verify(p), "\n")
		if !strings.Contains(problems, tc.want) {
			t.Errorf("%s: want a finding with %q, got:\n%s", tc.name, tc.want, problems)
		}
	}
}

// calling returns a program built by hand in which main calls an `unsafe func` from
// inside its one `unsafe` block, which goes from 5 to 60:
//
//	unsafe func main.fill()
//	func main.main()
//	    call main.fill()    at 30..40
func calling() Program {
	table := types.New()
	fill := Func{
		Name:   "main.fill",
		Unsafe: true,
		Locals: []Local{},
		Blocks: []Block{{Stmts: []Stmt{}, Term: Term{Kind: TermReturn}}},
	}
	main := Func{
		Name: "main.main",
		Locals: []Local{
			{Kind: LocalTemp, Type: types.Int, Dependent: true},
			{Kind: LocalVar, Name: "f", Type: table.Func([]types.Type{}, []types.Mode{}, []bool{}, false, table.Tuple([]types.Type{}))},
		},
		UnsafeBlocks: []source.Span{{Start: 5, End: 60}},
		Blocks: []Block{
			{Stmts: []Stmt{}, Term: Term{Kind: TermCall, Func: 0, Args: []Arg{}, Dests: []Place{}, Then: 1, Span: source.Span{Start: 30, End: 40}}},
			{Stmts: []Stmt{}, Term: Term{Kind: TermReturn}},
		},
	}
	return Program{Types: table, Funcs: []Func{fill, main}, Globals: []Global{}, Start: []int32{}, Main: 1}
}

func TestCallingVerifies(t *testing.T) {
	if problems := Verify(calling()); len(problems) != 0 {
		t.Fatalf("the program does not verify:\n%s", strings.Join(problems, "\n"))
	}
}

// TestVerifyHoldsAnUnsafeFuncToItsCallers is the second net of `unsafe func`. The
// checker lets only an `unsafe` block call one, makes no value of one and refuses the
// word on a function that is called with no call written in the program; the verifier
// holds the program it is given to the same rules, from what MIR says alone.
func TestVerifyHoldsAnUnsafeFuncToItsCallers(t *testing.T) {
	later := func(span source.Span) Stmt {
		return Stmt{Kind: StmtAssign, Rv: RvDefer, Dest: LocalPlace(0), Func: 0, Args: []Operand{}, Passes: []PassKind{}, Span: span}
	}
	for _, tc := range []struct {
		name   string
		change func(p *Program)
		want   string
	}{
		{"the call stands before the block", func(p *Program) { p.Funcs[1].Blocks[0].Term.Span = source.Span{Start: 1, End: 4} }, "a call of main.fill, an `unsafe func`, stands outside every `unsafe` block"},
		{"the call ends after the block", func(p *Program) { p.Funcs[1].Blocks[0].Term.Span.End = 61 }, "a call of main.fill, an `unsafe func`, stands outside every `unsafe` block"},
		{"the call has no span", func(p *Program) { p.Funcs[1].Blocks[0].Term.Span = source.Span{} }, "a call of main.fill, an `unsafe func`, stands outside every `unsafe` block"},
		{"the function has no block", func(p *Program) { p.Funcs[1].UnsafeBlocks = []source.Span{} }, "a call of main.fill, an `unsafe func`, stands outside every `unsafe` block"},
		{"a deferred call outside the block", func(p *Program) {
			p.Funcs[1].Blocks[0].Stmts = []Stmt{later(source.Span{Start: 62, End: 70})}
		}, "a deferred call of main.fill, an `unsafe func`, stands outside every `unsafe` block"},
		{"a deferred call with no span", func(p *Program) {
			p.Funcs[1].Blocks[0].Stmts = []Stmt{later(source.Span{})}
		}, "a deferred call of main.fill, an `unsafe func`, stands outside every `unsafe` block"},
		{"a function value", func(p *Program) {
			p.Funcs[1].Blocks[0].Stmts = []Stmt{{Kind: StmtAssign, Rv: RvClosure, Dest: LocalPlace(1), Func: 0, Args: []Operand{}, Passes: []PassKind{}, Flag: true, Span: source.Span{Start: 10, End: 14}}}
		}, "a function value of main.fill, an `unsafe func`"},
		{"the program starts in one", func(p *Program) {
			p.Funcs[1].Unsafe = true
		}, "the program starts in an `unsafe func`"},
		{"one runs before main", func(p *Program) {
			p.Start = []int32{0}
		}, "an `unsafe func` runs before main"},
		{"a cleanup method", func(p *Program) {
			region := p.Types.NewNamed("Region", 0)
			p.Types.SetUnderlying(region, p.Types.Struct([]types.Field{}))
			p.Types.AddMethod(region, types.Method{Name: types.Cleanup, Mode: types.ModeInout, Func: 0})
			p.Funcs[0].Params = []int32{0}
			p.Funcs[0].Locals = []Local{{Kind: LocalParam, Name: "r", Type: region, Ref: true}}
		}, "a cleanup method is an `unsafe func`"},
	} {
		p := calling()
		tc.change(&p)
		problems := strings.Join(Verify(p), "\n")
		if !strings.Contains(problems, tc.want) {
			t.Errorf("%s: want a finding with %q, got:\n%s", tc.name, tc.want, problems)
		}
	}
	// A deferred call that stands in the block is fine: it runs when the function
	// returns, and the block around the statement answers for it.
	p := calling()
	p.Funcs[1].Blocks[0].Stmts = []Stmt{later(source.Span{Start: 10, End: 20})}
	if problems := strings.Join(Verify(p), "\n"); strings.Contains(problems, "unsafe") {
		t.Errorf("a deferred call inside the block is refused:\n%s", problems)
	}
}

// TestVerifyHoldsTheMarkOfNoPreemption checks where the mark of `//cb:nopreempt` may
// stand (decision 22 of milestone 6): on a function that a declaration with a body
// wrote. The parser refuses the directive anywhere else; the verifier holds MIR to the
// same, so that a pass which copies the mark to a function literal, to the function
// behind a method value or to a function of C is found.
func TestVerifyHoldsTheMarkOfNoPreemption(t *testing.T) {
	const finding = "the mark of `//cb:nopreempt` on a function that no declaration with a body wrote"
	marked := calling()
	marked.Funcs[0].NoPreempt = true
	marked.Funcs[1].NoPreempt = true
	if problems := Verify(marked); len(problems) != 0 {
		t.Fatalf("a function and an `unsafe func` with the mark do not verify:\n%s", strings.Join(problems, "\n"))
	}
	if text := Text(marked); !strings.Contains(text, "nopreempt unsafe func main.fill()") || !strings.Contains(text, "nopreempt func main.main()") {
		t.Errorf("the text form does not show the mark:\n%s", text)
	}
	for _, tc := range []struct {
		name   string
		change func(f *Func)
	}{
		{"a function of C", func(f *Func) { f.Extern = "fill" }},
		{"a function literal", func(f *Func) { f.Captures = 1 }},
		{"the function behind a method value", func(f *Func) { f.Bound = true }},
	} {
		p := calling()
		p.Funcs[0].NoPreempt = true
		tc.change(&p.Funcs[0])
		if problems := strings.Join(Verify(p), "\n"); !strings.Contains(problems, finding) {
			t.Errorf("%s: the verifier found nothing; it said:\n%s", tc.name, problems)
		}
	}
}

// TestVerifyHoldsACleanupMethodToValues is the second net of the rule that no type with views has
// a cleanup method: the method runs where the value ends, which counts as no use of what the
// views borrow. The checker refuses the declaration, and the verifier the function.
func TestVerifyHoldsACleanupMethodToValues(t *testing.T) {
	cleans := func(under func(T *types.Table) types.Type) string {
		p := calling()
		T := &p.Types
		value := T.NewNamed("Rows", 0)
		T.SetUnderlying(value, under(T))
		T.AddMethod(value, types.Method{Name: types.Cleanup, Mode: types.ModeInout, Func: 0})
		p.Funcs[0].Unsafe = false
		p.Funcs[0].Params = []int32{0}
		p.Funcs[0].Locals = []Local{{Kind: LocalParam, Name: "r", Type: value, Ref: true}}
		p.Funcs[1].Blocks[0].Term = Term{Kind: TermReturn}
		return strings.Join(Verify(p), "\n")
	}
	const finding = "a cleanup method of the type Rows, which holds a borrow"
	view := func(T *types.Table) types.Type {
		bytes := T.Slice(types.Uint8)
		return T.ViewStruct([]types.Field{{Name: "key", Type: bytes, By: bytes}})
	}
	for name, under := range map[string]func(T *types.Table) types.Type{
		"a view":              view,
		"a slice of views":    func(T *types.Table) types.Type { return T.Slice(view(T)) },
		"an array of views":   func(T *types.Table) types.Type { return T.Array(view(T), 2) },
		"an optional view":    func(T *types.Table) types.Type { return T.Optional(view(T)) },
		"a slice of the last": func(T *types.Table) types.Type { return T.Slice(T.Optional(view(T))) },
	} {
		if problems := cleans(under); !strings.Contains(problems, finding) {
			t.Errorf("a cleanup method of %s is accepted:\n%s", name, problems)
		}
	}
	if problems := cleans(func(T *types.Table) types.Type { return T.Slice(types.Int) }); strings.Contains(problems, "holds a borrow") {
		t.Errorf("a cleanup method of a slice of numbers is refused:\n%s", problems)
	}
}
