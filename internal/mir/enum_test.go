package mir

import (
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/constant"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/types"
)

// enumTypes returns a table with two closed enums: State, stored as an int with the
// members 0, 1 and 2, and Opcode, stored as a uint8 with the members 80 and 81, so
// with no zero value.
func enumTypes() (types.Table, types.Type, types.Type) {
	table := types.New()
	state := table.NewNamed("State", 0)
	table.SetUnderlying(state, table.Enum(types.Int, []types.EnumMember{{Name: "Idle", Value: 0}, {Name: "Running", Value: 1}, {Name: "Stopped", Value: 2}}))
	opcode := table.NewNamed("Opcode", 0)
	table.SetUnderlying(opcode, table.Enum(types.Uint8, []types.EnumMember{{Name: "Parse", Value: 80}, {Name: "Query", Value: 81}}))
	return table, state, opcode
}

// member returns a constant operand of an enum type.
func member(t types.Type, v int64) Operand {
	return Const(constant.MakeInt(constant.FromInt64(v)), t)
}

// stepping returns a program built by hand that does with a closed enum what a program
// may do:
//
//	func main.main()
//	    s := State(1)                      a member, as a constant
//	    m := member State?(n)              the checked conversion
//	    k := int(s)                        the number of a member
//	    same := s == State(2)
//	    o := Opcode(81)
//	    p := addr(s)
//	    s = atomic swap(p, State(0))       at 10..20
//	    trap s
//
// The function has one `unsafe` block, from 5 to 60.
func stepping() Program {
	table, state, opcode := enumTypes()
	maybe := table.Optional(state)
	ptr := table.Raw(state)
	main := Func{
		Name: "main.main",
		Locals: []Local{
			{Kind: LocalVar, Name: "s", Type: state},
			{Kind: LocalVar, Name: "n", Type: types.Int},
			{Kind: LocalVar, Name: "m", Type: maybe},
			{Kind: LocalVar, Name: "k", Type: types.Int},
			{Kind: LocalVar, Name: "same", Type: types.Bool},
			{Kind: LocalVar, Name: "o", Type: opcode},
			{Kind: LocalVar, Name: "p", Type: ptr},
		},
		UnsafeBlocks: []source.Span{{Start: 5, End: 60}},
		Blocks: []Block{{
			Stmts: []Stmt{
				{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(0), A: member(state, 1)},
				{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(1), A: Int(7)},
				{Kind: StmtAssign, Rv: RvMember, Dest: LocalPlace(2), A: Copy(LocalPlace(1), types.Int)},
				{Kind: StmtAssign, Rv: RvConvert, Dest: LocalPlace(3), A: Copy(LocalPlace(0), state)},
				{Kind: StmtAssign, Rv: RvBinary, Op: OpEq, Dest: LocalPlace(4), A: Copy(LocalPlace(0), state), B: member(state, 2)},
				{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(5), A: member(opcode, 81)},
				{Kind: StmtAssign, Rv: RvAddr, Dest: LocalPlace(6), Base: LocalPlace(0)},
				{Kind: StmtAssign, Rv: RvAtomic, Atomic: AtomicSwap, Dest: LocalPlace(0), A: Copy(LocalPlace(6), ptr), Args: []Operand{member(state, 0)}, Span: source.Span{Start: 10, End: 20}},
			},
			Term: Term{Kind: TermTrap, A: Copy(LocalPlace(0), state)},
		}},
	}
	return Program{Types: table, Funcs: []Func{main}, Globals: []Global{}, Start: []int32{}, Main: 0}
}

func TestSteppingVerifies(t *testing.T) {
	if problems := Verify(stepping()); len(problems) != 0 {
		t.Fatalf("the program does not verify:\n%s", strings.Join(problems, "\n"))
	}
}

// TestVerifyKeepsAnEnumClosed is the second net of a closed enum (decision 18 of the
// plan of step 6a). The checker refuses a program that could make a value outside the
// set. The verifier, which knows nothing of the checker's rules, holds the MIR it is
// given to the same line: a value of a closed enum comes from a member written as a
// constant, from the checked conversion, or from a place that holds one.
func TestVerifyKeepsAnEnumClosed(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(p *Program, state types.Type, opcode types.Type)
		want   string
	}{
		{"a constant that is no member", func(p *Program, state types.Type, opcode types.Type) {
			p.Funcs[0].Blocks[0].Stmts[0].A = member(state, 3)
		}, "the constant 3 is no member of State"},
		{"a constant below every member", func(p *Program, state types.Type, opcode types.Type) {
			p.Funcs[0].Blocks[0].Stmts[0].A = member(state, -1)
		}, "the constant -1 is no member of State"},
		{"a constant that the stored type cannot hold", func(p *Program, state types.Type, opcode types.Type) {
			// 337 is 81 in its low byte: the constant is taken as it stands.
			p.Funcs[0].Blocks[0].Stmts[5].A = member(opcode, 337)
		}, "the constant 337 is no member of Opcode"},
		{"a constant that is no member, in a comparison", func(p *Program, state types.Type, opcode types.Type) {
			p.Funcs[0].Blocks[0].Stmts[4].B = member(state, 9)
		}, "the constant 9 is no member of State"},
		{"a constant that is no member, stored in one step", func(p *Program, state types.Type, opcode types.Type) {
			p.Funcs[0].Blocks[0].Stmts[7].Args[0] = member(state, 5)
		}, "the constant 5 is no member of State"},
		{"a constant that is no integer", func(p *Program, state types.Type, opcode types.Type) {
			p.Funcs[0].Blocks[0].Stmts[0].A = Const(constant.MakeString("idle"), state)
		}, "cannot have the type State"},
		{"the zero value of an enum with no member 0", func(p *Program, state types.Type, opcode types.Type) {
			p.Funcs[0].Blocks[0].Stmts[5].A = Zero(opcode)
		}, "the zero value of Opcode, a closed enum with no member of the value 0"},
		{"a number converted without the test", func(p *Program, state types.Type, opcode types.Type) {
			p.Funcs[0].Blocks[0].Stmts[0] = Stmt{Kind: StmtAssign, Rv: RvConvert, Dest: LocalPlace(0), A: Int(1)}
		}, "a value of type int is converted to the closed enum State without the test of its members"},
		{"a member of another enum converted without the test", func(p *Program, state types.Type, opcode types.Type) {
			p.Funcs[0].Blocks[0].Stmts[5] = Stmt{Kind: StmtAssign, Rv: RvConvert, Dest: LocalPlace(5), A: Copy(LocalPlace(0), state)}
		}, "a value of type State is converted to the closed enum Opcode without the test of its members"},
		{"a number stored as a member", func(p *Program, state types.Type, opcode types.Type) {
			p.Funcs[0].Blocks[0].Stmts[0].A = Copy(LocalPlace(1), types.Int)
		}, "a value of type int is assigned to a place of type State"},
		{"a member of another enum stored as a member", func(p *Program, state types.Type, opcode types.Type) {
			p.Funcs[0].Blocks[0].Stmts[5].A = Copy(LocalPlace(0), state)
		}, "a value of type State is assigned to a place of type Opcode"},
		{"a member converted to a float", func(p *Program, state types.Type, opcode types.Type) {
			f := &p.Funcs[0]
			f.Locals[3].Type = types.Float64
		}, "a value of the closed enum State is converted to the type float64, which is no integer"},
		{"the test yields the enum itself", func(p *Program, state types.Type, opcode types.Type) {
			p.Funcs[0].Locals[2].Type = state
		}, "the test of the members of a closed enum is assigned to a place of type State"},
		{"the test yields an optional of a number", func(p *Program, state types.Type, opcode types.Type) {
			p.Funcs[0].Locals[2].Type = p.Types.Optional(types.Int)
		}, "the test of the members of a closed enum is assigned to a place of type int?"},
		{"the test of a float", func(p *Program, state types.Type, opcode types.Type) {
			f := &p.Funcs[0]
			f.Locals[1].Type = types.Float64
			f.Blocks[0].Stmts[1].A = Zero(types.Float64)
			f.Blocks[0].Stmts[2].A = Copy(LocalPlace(1), types.Float64)
		}, "a value of type float64, which is neither an integer nor a member of a closed enum, is tested for the members of one"},
		{"an addition", func(p *Program, state types.Type, opcode types.Type) {
			p.Funcs[0].Blocks[0].Stmts[0] = Stmt{Kind: StmtAssign, Rv: RvBinary, Op: OpAdd, Dest: LocalPlace(0), A: Copy(LocalPlace(0), state), B: member(state, 1)}
		}, "arithmetic on a value of the closed enum State"},
		{"a bitwise or", func(p *Program, state types.Type, opcode types.Type) {
			p.Funcs[0].Blocks[0].Stmts[0] = Stmt{Kind: StmtAssign, Rv: RvBinary, Op: OpOr, Dest: LocalPlace(0), A: Copy(LocalPlace(0), state), B: member(state, 2)}
		}, "arithmetic on a value of the closed enum State"},
		{"a remainder", func(p *Program, state types.Type, opcode types.Type) {
			p.Funcs[0].Blocks[0].Stmts[0] = Stmt{Kind: StmtAssign, Rv: RvBinary, Op: OpRem, Dest: LocalPlace(0), A: Copy(LocalPlace(0), state), B: member(state, 2)}
		}, "arithmetic on a value of the closed enum State"},
		{"a shift", func(p *Program, state types.Type, opcode types.Type) {
			p.Funcs[0].Blocks[0].Stmts[0] = Stmt{Kind: StmtAssign, Rv: RvBinary, Op: OpShl, Dest: LocalPlace(0), A: Copy(LocalPlace(0), state), B: Int(1)}
		}, "arithmetic on a value of the closed enum State"},
		{"a member as the count of a shift", func(p *Program, state types.Type, opcode types.Type) {
			p.Funcs[0].Blocks[0].Stmts[3] = Stmt{Kind: StmtAssign, Rv: RvBinary, Op: OpShl, Dest: LocalPlace(3), A: Copy(LocalPlace(1), types.Int), B: Copy(LocalPlace(0), state)}
		}, "a shift count of type State"},
		{"a sum of numbers stored as a member", func(p *Program, state types.Type, opcode types.Type) {
			p.Funcs[0].Blocks[0].Stmts[0] = Stmt{Kind: StmtAssign, Rv: RvBinary, Op: OpAdd, Dest: LocalPlace(0), A: Int(1), B: Int(1)}
		}, "arithmetic on a value of the closed enum State"},
		{"a negation", func(p *Program, state types.Type, opcode types.Type) {
			p.Funcs[0].Blocks[0].Stmts[0] = Stmt{Kind: StmtAssign, Rv: RvUnary, Op: OpNeg, Dest: LocalPlace(0), A: Copy(LocalPlace(0), state)}
		}, "arithmetic on a value of the closed enum State"},
		{"a complement", func(p *Program, state types.Type, opcode types.Type) {
			p.Funcs[0].Blocks[0].Stmts[0] = Stmt{Kind: StmtAssign, Rv: RvUnary, Op: OpCompl, Dest: LocalPlace(0), A: Copy(LocalPlace(0), state)}
		}, "arithmetic on a value of the closed enum State"},
		{"an atomic add", func(p *Program, state types.Type, opcode types.Type) {
			p.Funcs[0].Blocks[0].Stmts[7].Atomic = AtomicAdd
		}, "an atomic add on a State, a closed enum, could leave its members"},
		{"an atomic and", func(p *Program, state types.Type, opcode types.Type) {
			p.Funcs[0].Blocks[0].Stmts[7].Atomic = AtomicAnd
		}, "an atomic and on a State, a closed enum, could leave its members"},
		{"an atomic or", func(p *Program, state types.Type, opcode types.Type) {
			p.Funcs[0].Blocks[0].Stmts[7].Atomic = AtomicOr
		}, "an atomic or on a State, a closed enum, could leave its members"},
		{"an atomic store of a number", func(p *Program, state types.Type, opcode types.Type) {
			p.Funcs[0].Blocks[0].Stmts[7].Args[0] = Int(1)
		}, "an atomic swap on a State takes a int"},
		{"a trap for a number", func(p *Program, state types.Type, opcode types.Type) {
			p.Funcs[0].Blocks[0].Term.A = Copy(LocalPlace(1), types.Int)
		}, "the trap of a switch on a closed enum is given a value of type int"},
		{"a trap with a way to unwind", func(p *Program, state types.Type, opcode types.Type) {
			f := &p.Funcs[0]
			f.Blocks = append(f.Blocks, Block{Stmts: []Stmt{}, Term: Term{Kind: TermResume}})
			f.Blocks[0].Term.Unwind = 1
		}, "a terminator that cannot panic has a block to unwind to"},
	} {
		p := stepping()
		state := p.Funcs[0].Locals[0].Type
		opcode := p.Funcs[0].Locals[5].Type
		tc.change(&p, state, opcode)
		if problems := strings.Join(Verify(p), "\n"); !strings.Contains(problems, tc.want) {
			t.Errorf("%s: the verifier did not say %q; it said:\n%s", tc.name, tc.want, problems)
		}
	}
}

// TestVerifyLetsAnEnumBeCompared holds the other side: what a program may do with a
// closed enum verifies. The six comparisons, the smaller and the larger of two members,
// and the four atomic operations that read and write members.
func TestVerifyLetsAnEnumBeCompared(t *testing.T) {
	for _, op := range []Op{OpEq, OpNe, OpLt, OpLe, OpGt, OpGe} {
		p := stepping()
		p.Funcs[0].Blocks[0].Stmts[4].Op = op
		if problems := Verify(p); len(problems) != 0 {
			t.Errorf("the comparison %s does not verify:\n%s", opText[op], strings.Join(problems, "\n"))
		}
	}
	for _, op := range []Op{OpMin, OpMax} {
		p := stepping()
		state := p.Funcs[0].Locals[0].Type
		p.Funcs[0].Blocks[0].Stmts[0] = Stmt{Kind: StmtAssign, Rv: RvBinary, Op: op, Dest: LocalPlace(0), A: member(state, 1), B: member(state, 2)}
		if problems := Verify(p); len(problems) != 0 {
			t.Errorf("%s of two members does not verify:\n%s", opText[op], strings.Join(problems, "\n"))
		}
	}
	for _, atomic := range []AtomicOp{AtomicLoad, AtomicStore, AtomicCompareAndSwap} {
		p := stepping()
		f := &p.Funcs[0]
		state := f.Locals[0].Type
		s := &f.Blocks[0].Stmts[7]
		s.Atomic = atomic
		switch atomic {
		case AtomicLoad:
			s.Args = []Operand{}
		case AtomicStore:
			f.Locals = append(f.Locals, Local{Kind: LocalTemp, Type: types.Int})
			s.Dest = LocalPlace(int32(len(f.Locals) - 1))
		case AtomicCompareAndSwap:
			s.Args = []Operand{member(state, 0), member(state, 1)}
			s.Dest = LocalPlace(4)
		}
		if problems := Verify(p); len(problems) != 0 {
			t.Errorf("an atomic %s of a member does not verify:\n%s", atomic.String(), strings.Join(problems, "\n"))
		}
	}
}

// filling returns a program built by hand that fills slices and a map of closed enums:
//
//	func main.main()
//	    xs = make([]Opcode, 0, 0)          Opcode has no member 0
//	    ss = make([]State, 0, 0)
//	    raw = make([]uint8, 0, 0)
//	    m = make(map[string]Opcode)
//	    k = "key"
//
// Each test adds one statement to its end.
func filling() Program {
	table, state, opcode := enumTypes()
	main := Func{
		Name: "main.main",
		Locals: []Local{
			{Kind: LocalVar, Name: "xs", Type: table.Slice(opcode)},
			{Kind: LocalVar, Name: "ss", Type: table.Slice(state)},
			{Kind: LocalVar, Name: "raw", Type: table.Slice(types.Uint8)},
			{Kind: LocalVar, Name: "m", Type: table.Map(types.String, opcode)},
			{Kind: LocalVar, Name: "k", Type: types.String},
			{Kind: LocalVar, Name: "n", Type: types.Int},
			{Kind: LocalTemp, Type: opcode, Ref: true},
			{Kind: LocalVar, Name: "maybe", Type: table.Optional(opcode)},
		},
		Blocks: []Block{{
			Stmts: []Stmt{
				{Kind: StmtAssign, Rv: RvMakeSlice, Dest: LocalPlace(0), A: Int(0), B: Int(0)},
				{Kind: StmtAssign, Rv: RvMakeSlice, Dest: LocalPlace(1), A: Int(0), B: Int(0)},
				{Kind: StmtAssign, Rv: RvMakeSlice, Dest: LocalPlace(2), A: Int(0), B: Int(0)},
				{Kind: StmtAssign, Rv: RvMakeMap, Dest: LocalPlace(3)},
				{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(4), A: Const(constant.MakeString("key"), types.String)},
			},
			Term: Term{Kind: TermReturn},
		}},
	}
	return Program{Types: table, Funcs: []Func{main}, Globals: []Global{}, Start: []int32{}, Main: 0}
}

// TestVerifyKeepsWhatHoldsAnEnumClosed holds the statements that write many values at
// once to the same line as the ones that write one: an append and a copy move elements
// of the element type of the slice they go to, and nothing writes a zero where the type
// has none. The first two hold for every element type: elements of another type would
// become values of this one with no conversion.
func TestVerifyKeepsWhatHoldsAnEnumClosed(t *testing.T) {
	for _, tc := range []struct {
		name string
		add  func(p *Program) Stmt
		want string
	}{
		{"the program as it is", nil, ""},
		{"members appended to members", func(p *Program) Stmt {
			xs := p.Funcs[0].Locals[0].Type
			return Stmt{Kind: StmtAssign, Rv: RvAppend, Dest: LocalPlace(0), A: Move(LocalPlace(0), xs), B: Copy(LocalPlace(0), xs)}
		}, ""},
		{"numbers appended to members", func(p *Program) Stmt {
			xs, raw := p.Funcs[0].Locals[0].Type, p.Funcs[0].Locals[2].Type
			return Stmt{Kind: StmtAssign, Rv: RvAppend, Dest: LocalPlace(0), A: Move(LocalPlace(0), xs), B: Copy(LocalPlace(2), raw)}
		}, "the elements of a []uint8 are appended to a []Opcode"},
		{"members of another enum appended to members", func(p *Program) Stmt {
			xs, ss := p.Funcs[0].Locals[0].Type, p.Funcs[0].Locals[1].Type
			return Stmt{Kind: StmtAssign, Rv: RvAppend, Dest: LocalPlace(0), A: Move(LocalPlace(0), xs), B: Copy(LocalPlace(1), ss)}
		}, "the elements of a []State are appended to a []Opcode"},
		{"the bytes of a string appended to members", func(p *Program) Stmt {
			xs := p.Funcs[0].Locals[0].Type
			return Stmt{Kind: StmtAssign, Rv: RvAppend, Dest: LocalPlace(0), A: Move(LocalPlace(0), xs), B: Copy(LocalPlace(4), types.String)}
		}, "the bytes of a string are appended to a []Opcode"},
		{"the bytes of a string appended to bytes", func(p *Program) Stmt {
			raw := p.Funcs[0].Locals[2].Type
			return Stmt{Kind: StmtAssign, Rv: RvAppend, Dest: LocalPlace(2), A: Move(LocalPlace(2), raw), B: Copy(LocalPlace(4), types.String)}
		}, ""},
		{"members copied into members", func(p *Program) Stmt {
			xs := p.Funcs[0].Locals[0].Type
			return Stmt{Kind: StmtAssign, Rv: RvCopy, Dest: LocalPlace(5), A: Copy(LocalPlace(0), xs), B: Copy(LocalPlace(0), xs)}
		}, ""},
		{"numbers copied into members", func(p *Program) Stmt {
			xs, raw := p.Funcs[0].Locals[0].Type, p.Funcs[0].Locals[2].Type
			return Stmt{Kind: StmtAssign, Rv: RvCopy, Dest: LocalPlace(5), A: Copy(LocalPlace(0), xs), B: Copy(LocalPlace(2), raw)}
		}, "the elements of a []uint8 are copied into a []Opcode"},
		{"the bytes of a string copied into members", func(p *Program) Stmt {
			xs := p.Funcs[0].Locals[0].Type
			return Stmt{Kind: StmtAssign, Rv: RvCopy, Dest: LocalPlace(5), A: Copy(LocalPlace(0), xs), B: Copy(LocalPlace(4), types.String)}
		}, "the bytes of a string are copied into a []Opcode"},
		{"a slice of an enum with a zero value cleared", func(p *Program) Stmt {
			return Stmt{Kind: StmtClear, Base: LocalPlace(1)}
		}, ""},
		{"a slice of an enum with no zero value cleared", func(p *Program) Stmt {
			return Stmt{Kind: StmtClear, Base: LocalPlace(0)}
		}, "clear of a []Opcode, whose elements have no zero value"},
		{"a map entry that is made to be given its first value, which does not follow", func(p *Program) Stmt {
			return Stmt{Kind: StmtAssign, Rv: RvMapEntry, Flag: true, Dest: LocalPlace(6), Base: LocalPlace(3), A: Copy(LocalPlace(4), types.String)}
		}, "the statement that follows does not store its value"},
		{"a map entry made at zero", func(p *Program) Stmt {
			return Stmt{Kind: StmtAssign, Rv: RvMapEntry, Dest: LocalPlace(6), Base: LocalPlace(3), A: Copy(LocalPlace(4), types.String)}
		}, "an entry of a map[string]Opcode is made at zero, and its values have no zero value"},
		{"a number converted to an optional of an enum", func(p *Program) Stmt {
			return Stmt{Kind: StmtAssign, Rv: RvConvert, Dest: LocalPlace(7), A: Int(80)}
		}, "is converted to the closed enum Opcode? without the test of its members"},
	} {
		p := filling()
		if tc.add != nil {
			b := &p.Funcs[0].Blocks[0]
			b.Stmts = append(b.Stmts, tc.add(&p))
		}
		problems := strings.Join(Verify(p), "\n")
		switch {
		case tc.want == "" && problems != "":
			t.Errorf("%s does not verify:\n%s", tc.name, problems)
		case tc.want != "" && !strings.Contains(problems, tc.want):
			t.Errorf("%s: the verifier did not say %q; it said:\n%s", tc.name, tc.want, problems)
		}
	}
}

// TestVerifyChecksAMemberWhereverAConstantStands holds the check of a constant of a
// closed enum to every position an operand has, and to the edges of the integer type
// under the enum: a constant is taken as the number it is, never as its low bits.
func TestVerifyChecksAMemberWhereverAConstantStands(t *testing.T) {
	// Sign is stored in 8 bits with a sign and has the member -1; Big is stored in 64
	// bits without one and has the greatest of them.
	types2 := func() (types.Table, types.Type, types.Type) {
		table := types.New()
		sign := table.NewNamed("Sign", 0)
		table.SetUnderlying(sign, table.Enum(types.Int8, []types.EnumMember{{Name: "Neg", Value: -1}, {Name: "Zero", Value: 0}}))
		big := table.NewNamed("Big", 0)
		table.SetUnderlying(big, table.Enum(types.Uint64, []types.EnumMember{{Name: "Small", Value: 1}, {Name: "Huge", Value: -1}}))
		return table, sign, big
	}
	limit, _ := constant.Shl(constant.FromInt64(1), 64)
	most, _ := constant.Sub(limit, constant.FromInt64(1))
	for _, tc := range []struct {
		name  string
		value func(sign types.Type, big types.Type) Operand
		want  string
	}{
		{"the member -1", func(sign types.Type, big types.Type) Operand { return member(sign, -1) }, ""},
		{"255, whose low byte is that of -1", func(sign types.Type, big types.Type) Operand { return member(sign, 255) }, "the constant 255 is no member of Sign"},
		{"the greatest number of 64 bits, for a member -1", func(sign types.Type, big types.Type) Operand {
			return Const(constant.MakeInt(most), sign)
		}, "is no member of Sign"},
		{"the greatest number of 64 bits, which is a member", func(sign types.Type, big types.Type) Operand {
			return Const(constant.MakeInt(most), big)
		}, ""},
		{"-1 for an enum with no sign", func(sign types.Type, big types.Type) Operand { return member(big, -1) }, "the constant -1 is no member of Big"},
		{"a float", func(sign types.Type, big types.Type) Operand { return Const(constant.MakeFloat(1), big) }, "cannot have the type Big"},
		{"a boolean", func(sign types.Type, big types.Type) Operand { return Const(constant.MakeBool(true), big) }, "cannot have the type Big"},
		{"the zero value of an enum with a member 0", func(sign types.Type, big types.Type) Operand { return Zero(sign) }, ""},
		{"the zero value of an enum with no member 0", func(sign types.Type, big types.Type) Operand { return Zero(big) }, "the zero value of Big"},
	} {
		table, sign, big := types2()
		value := tc.value(sign, big)
		main := Func{
			Name:   "main.main",
			Locals: []Local{{Kind: LocalVar, Name: "x", Type: value.Type}},
			Blocks: []Block{{
				Stmts: []Stmt{{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(0), A: value}},
				Term:  Term{Kind: TermReturn},
			}},
		}
		problems := strings.Join(Verify(Program{Types: table, Funcs: []Func{main}, Globals: []Global{}, Start: []int32{}, Main: 0}), "\n")
		switch {
		case tc.want == "" && problems != "":
			t.Errorf("%s does not verify:\n%s", tc.name, problems)
		case tc.want != "" && !strings.Contains(problems, tc.want):
			t.Errorf("%s: the verifier did not say %q; it said:\n%s", tc.name, tc.want, problems)
		}
	}
	// The positions of an operand other than the plain use: the operand of the test,
	// of the trap, and the value an atomic compare and swap expects.
	for _, tc := range []struct {
		name   string
		change func(p *Program, state types.Type)
	}{
		{"the operand of the test of the members", func(p *Program, state types.Type) {
			p.Funcs[0].Blocks[0].Stmts[2].A = member(state, 9)
		}},
		{"the operand of the trap", func(p *Program, state types.Type) {
			p.Funcs[0].Blocks[0].Term.A = member(state, 9)
		}},
		{"the value a compare and swap expects", func(p *Program, state types.Type) {
			s := &p.Funcs[0].Blocks[0].Stmts[7]
			s.Atomic = AtomicCompareAndSwap
			s.Dest = LocalPlace(4)
			s.Args = []Operand{member(state, 9), member(state, 1)}
		}},
	} {
		p := stepping()
		tc.change(&p, p.Funcs[0].Locals[0].Type)
		if problems := strings.Join(Verify(p), "\n"); !strings.Contains(problems, "the constant 9 is no member of State") {
			t.Errorf("%s: the verifier did not refuse the constant 9; it said:\n%s", tc.name, problems)
		}
	}
}
