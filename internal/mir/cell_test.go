package mir

import (
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/types"
)

// counting returns a program built by hand that makes a counter with a cell, takes the
// address of what the cell holds, counts through it with the atomic operations and
// lends the counter:
//
//	type Counter struct { n unsafe.Cell[int64] }
//
//	func main.look(c lent Counter)
//	func main.main()
//	    _1 = zero unsafe.Cell[int64]
//	    _1.held = 41, first value
//	    c = zero Counter
//	    c.n = move _1
//	    p = addr(c.n.held)
//	    v = atomic load(p)                         at 10..20
//	    _5 = atomic store(p, 1)                    at 21..30
//	    ok = atomic compare and swap(p, 1, 2)      at 31..40
//	    v = atomic add(p, v)                       at 41..50
//	    call main.look(lend c)
//
// The function has one `unsafe` block, from 5 to 60.
func counting() Program {
	table := types.New()
	cell := table.Cell(types.Int64)
	counter := table.Struct([]types.Field{{Name: "n", Type: cell}})
	ptr := table.Raw(types.Int64)
	one := Operand{Kind: OperandConst, Type: types.Int64, Value: Int(1).Value}
	two := Operand{Kind: OperandConst, Type: types.Int64, Value: Int(2).Value}
	look := Func{
		Name:   "main.look",
		Params: []int32{0},
		Locals: []Local{{Kind: LocalParam, Name: "c", Type: counter, Dependent: true}},
		Blocks: []Block{{Stmts: []Stmt{}, Term: Term{Kind: TermReturn}}},
	}
	p := Copy(LocalPlace(2), ptr)
	main := Func{
		Name: "main.main",
		Locals: []Local{
			{Kind: LocalVar, Name: "c", Type: counter},
			{Kind: LocalTemp, Type: cell},
			{Kind: LocalVar, Name: "p", Type: ptr},
			{Kind: LocalVar, Name: "v", Type: types.Int64},
			{Kind: LocalVar, Name: "ok", Type: types.Bool},
			{Kind: LocalTemp, Type: types.Int},
		},
		UnsafeBlocks: []source.Span{{Start: 5, End: 60}},
		Blocks: []Block{
			{
				Stmts: []Stmt{
					{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(1), A: Zero(cell)},
					{Kind: StmtAssign, Rv: RvUse, Dest: Field(LocalPlace(1), 0), A: Operand{Kind: OperandConst, Type: types.Int64, Value: Int(41).Value}, Fresh: true},
					{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(0), A: Zero(counter)},
					{Kind: StmtAssign, Rv: RvUse, Dest: Field(LocalPlace(0), 0), A: Move(LocalPlace(1), cell), Fresh: true},
					{Kind: StmtAssign, Rv: RvAddr, Dest: LocalPlace(2), Base: Field(Field(LocalPlace(0), 0), 0)},
					{Kind: StmtAssign, Rv: RvAtomic, Atomic: AtomicLoad, Dest: LocalPlace(3), A: p, Args: []Operand{}, Span: source.Span{Start: 10, End: 20}},
					{Kind: StmtAssign, Rv: RvAtomic, Atomic: AtomicStore, Dest: LocalPlace(5), A: p, Args: []Operand{one}, Span: source.Span{Start: 21, End: 30}},
					{Kind: StmtAssign, Rv: RvAtomic, Atomic: AtomicCompareAndSwap, Dest: LocalPlace(4), A: p, Args: []Operand{one, two}, Span: source.Span{Start: 31, End: 40}},
					{Kind: StmtAssign, Rv: RvAtomic, Atomic: AtomicAdd, Dest: LocalPlace(3), A: p, Args: []Operand{Copy(LocalPlace(3), types.Int64)}, Span: source.Span{Start: 41, End: 50}},
				},
				Term: Term{Kind: TermCall, Func: 0, Args: []Arg{{Value: Copy(LocalPlace(0), counter), Pass: PassLend}}, Dests: []Place{}, Then: 1},
			},
			{Stmts: []Stmt{}, Term: Term{Kind: TermReturn}},
		},
	}
	return Program{Types: table, Funcs: []Func{look, main}, Globals: []Global{}, Start: []int32{}, Main: 1}
}

// The four atomic statements of counting.
var countingAtomics = []int{5, 6, 7, 8}

func TestCountingVerifies(t *testing.T) {
	if problems := Verify(counting()); len(problems) != 0 {
		t.Fatalf("the program does not verify:\n%s", strings.Join(problems, "\n"))
	}
}

// TestVerifyKeepsACellClosed is the second net of the cell (decision 14 and the
// critique, findings 1, 3 and 4). The checker lets nothing read or write what a cell
// holds but `unsafe.CellData`, and the lowering never copies a value that holds a cell
// while it is lent; the verifier holds the program it is given to both, from what MIR
// says alone.
func TestVerifyKeepsACellClosed(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(p *Program)
		want   string
	}{
		{"what a cell holds is read", func(p *Program) {
			main := &p.Funcs[1]
			main.Blocks[0].Stmts[5] = Stmt{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(3), A: Copy(Field(Field(LocalPlace(0), 0), 0), types.Int64)}
		}, "what a cell holds is named by something other than the taking of its address"},
		{"what a cell holds is written after its first value", func(p *Program) {
			main := &p.Funcs[1]
			main.Blocks[0].Stmts[5] = Stmt{Kind: StmtAssign, Rv: RvUse, Dest: Field(Field(LocalPlace(0), 0), 0), A: Int(1), Drops: true}
		}, "what a cell holds is named by something other than the taking of its address"},
		{"the address of a part of what a cell holds", func(p *Program) {
			pair := p.Types.Struct([]types.Field{{Name: "a", Type: types.Int64}, {Name: "b", Type: types.Int64}})
			cell := p.Types.Cell(pair)
			main := &p.Funcs[1]
			main.Locals = append(main.Locals, Local{Kind: LocalVar, Name: "d", Type: cell})
			main.Blocks[0].Stmts = append(main.Blocks[0].Stmts,
				Stmt{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(6), A: Zero(cell)},
				Stmt{Kind: StmtAssign, Rv: RvAddr, Dest: LocalPlace(2), Base: Field(Field(LocalPlace(6), 0), 1)})
		}, "what a cell holds is named by something other than the taking of its address"},
		{"a value that holds a cell is copied", func(p *Program) {
			main := &p.Funcs[1]
			counter := main.Locals[0].Type
			main.Locals = append(main.Locals, Local{Kind: LocalVar, Name: "d", Type: counter})
			main.Blocks[0].Stmts = append(main.Blocks[0].Stmts, Stmt{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(6), A: Copy(LocalPlace(0), counter)})
		}, "which holds a cell, is copied"},
		{"a local holds the bits of a value that holds a cell", func(p *Program) {
			main := &p.Funcs[1]
			main.Locals = append(main.Locals, Local{Kind: LocalTemp, Type: main.Locals[0].Type, Dependent: true})
		}, "holds a copy of a value of type struct{ n unsafe.Cell[int64] }, which holds a cell, while the value is lent"},
		{"a call is lent a value that lives in no place", func(p *Program) {
			main := &p.Funcs[1]
			main.Blocks[0].Term.Args[0].Value = Zero(main.Locals[0].Type)
		}, "which holds a cell, and the value lives in no place"},
		{"two values that hold a cell are compared", func(p *Program) {
			main := &p.Funcs[1]
			counter := main.Locals[0].Type
			main.Blocks[0].Stmts = append(main.Blocks[0].Stmts, Stmt{Kind: StmtAssign, Rv: RvBinary, Op: OpEq, Dest: LocalPlace(4), A: Copy(LocalPlace(0), counter), B: Copy(LocalPlace(0), counter)})
		}, "a comparison of two struct{ n unsafe.Cell[int64] }, which holds a cell"},
		{"two cells are compared", func(p *Program) {
			main := &p.Funcs[1]
			cell := main.Locals[1].Type
			main.Blocks[0].Stmts = append(main.Blocks[0].Stmts, Stmt{Kind: StmtAssign, Rv: RvBinary, Op: OpNe, Dest: LocalPlace(4), A: Copy(Field(LocalPlace(0), 0), cell), B: Copy(Field(LocalPlace(0), 0), cell)})
		}, "a comparison of two unsafe.Cell[int64], which holds a cell"},
		{"a map whose keys hold a cell", func(p *Program) {
			main := &p.Funcs[1]
			m := p.Types.Map(main.Locals[0].Type, types.Int)
			main.Locals = append(main.Locals, Local{Kind: LocalVar, Name: "m", Type: m})
			main.Blocks[0].Stmts = append(main.Blocks[0].Stmts, Stmt{Kind: StmtAssign, Rv: RvMakeMap, Dest: LocalPlace(6), A: Int(0)})
		}, "whose keys hold a cell"},
		{"a deferred call is lent a value that lives in no place", func(p *Program) {
			main := &p.Funcs[1]
			counter := main.Locals[0].Type
			main.Locals = append(main.Locals, Local{Kind: LocalTemp, Type: types.Int, Dependent: true})
			main.Blocks[0].Stmts = append(main.Blocks[0].Stmts, Stmt{Kind: StmtAssign, Rv: RvDefer, Dest: LocalPlace(6), Func: 0, Args: []Operand{Zero(counter)}, Passes: []PassKind{PassLend}})
		}, "which holds a cell, and the value lives in no place"},
	} {
		p := counting()
		tc.change(&p)
		problems := strings.Join(Verify(p), "\n")
		if !strings.Contains(problems, tc.want) {
			t.Errorf("%s: want a finding with %q, got:\n%s", tc.name, tc.want, problems)
		}
	}
}

// TestVerifyFindsAtomicOperationsOutsideABlock holds each atomic operation to lie
// inside the span of an `unsafe` block, as every operation that reaches through a raw
// pointer does.
func TestVerifyFindsAtomicOperationsOutsideABlock(t *testing.T) {
	const finding = "an operation that reaches through a raw pointer stands outside every `unsafe` block"
	for _, tc := range []struct {
		name   string
		change func(f *Func, at int)
	}{
		{"the function has no block", func(f *Func, at int) { f.UnsafeBlocks = []source.Span{} }},
		{"the statement stands before the block", func(f *Func, at int) { f.Blocks[0].Stmts[at].Span = source.Span{Start: 1, End: 4} }},
		{"the statement ends after the block", func(f *Func, at int) { f.Blocks[0].Stmts[at].Span.End = 61 }},
		{"the statement has no span", func(f *Func, at int) { f.Blocks[0].Stmts[at].Span = source.Span{} }},
	} {
		for _, at := range countingAtomics {
			p := counting()
			tc.change(&p.Funcs[1], at)
			if problems := strings.Join(Verify(p), "\n"); !strings.Contains(problems, finding) {
				t.Errorf("%s, statement %d: the verifier found nothing; it said:\n%s", tc.name, at, problems)
			}
		}
	}
}

// TestVerifyHoldsAnAtomicOperationToItsForm checks the rules on what an atomic
// operation works on, what it takes and where its value goes (decision 15).
func TestVerifyHoldsAnAtomicOperationToItsForm(t *testing.T) {
	storage := func(p *Program, elem types.Type) {
		// p points at an elem, and every operation works on it.
		main := &p.Funcs[1]
		ptr := p.Types.Raw(elem)
		main.Locals[2].Type = ptr
		main.Blocks[0].Stmts[4] = Stmt{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(2), A: Zero(ptr)}
		main.Locals[3].Type = elem
		for _, at := range countingAtomics {
			s := &main.Blocks[0].Stmts[at]
			s.A.Type = ptr
			for i := range s.Args {
				s.Args[i] = Zero(elem)
			}
		}
	}
	for _, tc := range []struct {
		name   string
		change func(p *Program)
		want   string
	}{
		{"an operation that is none", func(p *Program) { p.Funcs[1].Blocks[0].Stmts[5].Atomic = AtomicNone }, "an atomic operation that is none of the seven"},
		{"an operation past the last", func(p *Program) { p.Funcs[1].Blocks[0].Stmts[5].Atomic = AtomicOr + 1 }, "an atomic operation that is none of the seven"},
		{"a load with a value", func(p *Program) { p.Funcs[1].Blocks[0].Stmts[5].Args = []Operand{Int(1)} }, "an atomic load with 1 values"},
		{"a store with no value", func(p *Program) { p.Funcs[1].Blocks[0].Stmts[6].Args = []Operand{} }, "an atomic store with 0 values"},
		{"a compare and swap with one value", func(p *Program) {
			s := &p.Funcs[1].Blocks[0].Stmts[7]
			s.Args = s.Args[:1]
		}, "an atomic compare and swap with 1 values"},
		{"an untyped pointer", func(p *Program) {
			main := &p.Funcs[1]
			any := p.Types.Raw(types.Invalid)
			main.Locals[2].Type = any
			main.Blocks[0].Stmts[4] = Stmt{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(2), A: Zero(any)}
			for _, at := range countingAtomics {
				main.Blocks[0].Stmts[at].A.Type = any
			}
		}, "an atomic load through a unsafe.Pointer"},
		{"a bool", func(p *Program) { storage(p, types.Bool) }, "an atomic load on a bool, which is neither an integer of a copy type nor a raw pointer"},
		{"a float", func(p *Program) { storage(p, types.Float64) }, "an atomic load on a float64, which is neither an integer of a copy type nor a raw pointer"},
		{"a string", func(p *Program) { storage(p, types.String) }, "an atomic store on a string, which is neither an integer of a copy type nor a raw pointer"},
		{"an integer with a cleanup method", func(p *Program) {
			handle := p.Types.NewNamed("Handle", 0)
			p.Types.SetUnderlying(handle, types.Int64)
			p.Types.AddMethod(handle, types.Method{Name: types.Cleanup, Mode: types.ModeInout, Func: 0})
			storage(p, handle)
		}, "which is neither an integer of a copy type nor a raw pointer"},
		{"a sum of pointers", func(p *Program) { storage(p, p.Types.Raw(types.Int)) }, "an atomic add on a unsafe.Ptr[int], which is no integer"},
		{"a value of another type", func(p *Program) {
			p.Funcs[1].Blocks[0].Stmts[6].Args[0] = Operand{Kind: OperandConst, Type: types.Int32, Value: Int(1).Value}
		}, "an atomic store on a int64 takes a int32"},
		{"a load into another type", func(p *Program) {
			p.Funcs[1].Blocks[0].Stmts[5].Dest = LocalPlace(5)
		}, "an atomic load on a int64 is assigned to a place of type int"},
		{"a store into something that is read", func(p *Program) {
			p.Funcs[1].Blocks[0].Stmts[6].Dest = LocalPlace(3)
		}, "an atomic store is assigned to a place of type int64"},
		{"a compare and swap that yields a number", func(p *Program) {
			p.Funcs[1].Blocks[0].Stmts[7].Dest = LocalPlace(3)
		}, "an atomic compare and swap is assigned to a place of type int64"},
	} {
		p := counting()
		tc.change(&p)
		problems := strings.Join(Verify(p), "\n")
		if !strings.Contains(problems, tc.want) {
			t.Errorf("%s: want a finding with %q, got:\n%s", tc.name, tc.want, problems)
		}
	}
	// What the rules allow: a pointer is loaded, stored, exchanged and compared.
	p := counting()
	main := &p.Funcs[1]
	main.Blocks[0].Stmts[8].Atomic = AtomicSwap
	storage(&p, p.Types.Raw(types.Int))
	if problems := Verify(p); len(problems) != 0 {
		t.Errorf("the atomic operations on a raw pointer do not verify:\n%s", strings.Join(problems, "\n"))
	}
}
