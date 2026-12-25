package mir

import (
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/constant"
	"github.com/comeback-lang/comeback/internal/types"
)

// built is what a hand built program of these tests is made of: the types, and the
// program itself.
type built struct {
	p      Program
	opcode types.Type // a closed enum with no member 0
	node   types.Type // struct { id int; kind Opcode; next Opcode }
	pair   types.Type // [2]Opcode
	list   types.Type // []Opcode
	table  types.Type // map[string]Opcode
}

// building returns a program built by hand that makes values at zero and fills them, as
// lowering does. `Opcode` is a closed enum with no member 0, so it has no zero value.
//
//	func main.main()
//	    _0 = zero Node                     a literal of a struct
//	    _0.0 = 7
//	    _0.1 = Opcode(80)
//	    _0.2 = Opcode(81)
//	    out = copy _0
//	    _2 = make []Opcode 2 2             a literal of a slice
//	    _2[0] = Opcode(80)
//	    _2[1] = Opcode(81)
//	    ys = move _2
//	    _4 = len(ys)
//	    ys = grow(ys, 2)                   append(ys, a, b)
//	    ys[_4] = Opcode(80)
//	    _5 = _4 + 1
//	    ys[_5] = Opcode(81)
//	    _6 = zero [2]Opcode                a literal of an array
//	    _6[0] = Opcode(80)
//	    _6[1] = Opcode(81)
//	    two = copy _6
//	    m = make map
//	    _10 = entry of m under k, fresh    m[k] = Opcode(80)
//	    _10 = Opcode(80)
func building() built {
	table, _, opcode := enumTypes()
	node := table.NewNamed("Node", 0)
	table.SetUnderlying(node, table.Struct([]types.Field{{Name: "id", Type: types.Int}, {Name: "kind", Type: opcode}, {Name: "next", Type: opcode}}))
	pair := table.Array(opcode, 2)
	list := table.Slice(opcode)
	entries := table.Map(types.String, opcode)
	op := func(v int64) Operand { return member(opcode, v) }
	fill := func(dest Place, v Operand) Stmt {
		return Stmt{Kind: StmtAssign, Rv: RvUse, Dest: dest, A: v, Fresh: true}
	}
	main := Func{
		Name: "main.main",
		Locals: []Local{
			{Kind: LocalTemp, Type: node},
			{Kind: LocalVar, Name: "out", Type: node},
			{Kind: LocalTemp, Type: list},
			{Kind: LocalVar, Name: "ys", Type: list},
			{Kind: LocalTemp, Type: types.Int},
			{Kind: LocalTemp, Type: types.Int},
			{Kind: LocalTemp, Type: pair},
			{Kind: LocalVar, Name: "two", Type: pair},
			{Kind: LocalVar, Name: "m", Type: entries},
			{Kind: LocalVar, Name: "k", Type: types.String},
			{Kind: LocalTemp, Type: opcode, Ref: true, Dependent: true},
			{Kind: LocalTemp, Type: node, Ref: true, Dependent: true},
			{Kind: LocalVar, Name: "nodes", Type: table.Array(node, 1)},
			{Kind: LocalTemp, Type: list, Ref: true, Dependent: true},
		},
		Blocks: []Block{{
			Stmts: []Stmt{
				{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(0), A: Zero(node)},
				fill(Field(LocalPlace(0), 0), Int(7)),
				fill(Field(LocalPlace(0), 1), op(80)),
				fill(Field(LocalPlace(0), 2), op(81)),
				{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(1), A: Copy(LocalPlace(0), node)},
				{Kind: StmtAssign, Rv: RvMakeSlice, Dest: LocalPlace(2), A: Int(2), B: Int(2)},
				fill(IndexConst(LocalPlace(2), 0), op(80)),
				fill(IndexConst(LocalPlace(2), 1), op(81)),
				{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(3), A: Move(LocalPlace(2), list)},
				{Kind: StmtAssign, Rv: RvLen, Dest: LocalPlace(4), A: Copy(LocalPlace(3), list)},
				{Kind: StmtAssign, Rv: RvGrow, Dest: LocalPlace(3), A: Copy(LocalPlace(3), list), B: Int(2)},
				fill(Index(LocalPlace(3), 4), op(80)),
				{Kind: StmtAssign, Rv: RvBinary, Op: OpAdd, Dest: LocalPlace(5), A: Copy(LocalPlace(4), types.Int), B: Int(1)},
				fill(Index(LocalPlace(3), 5), op(81)),
				{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(6), A: Zero(pair)},
				fill(IndexConst(LocalPlace(6), 0), op(80)),
				fill(IndexConst(LocalPlace(6), 1), op(81)),
				{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(7), A: Copy(LocalPlace(6), pair)},
				{Kind: StmtAssign, Rv: RvMakeMap, Dest: LocalPlace(8)},
				{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(9), A: Const(constant.MakeString("key"), types.String)},
				{Kind: StmtAssign, Rv: RvMapEntry, Flag: true, Dest: LocalPlace(10), Base: LocalPlace(8), A: Copy(LocalPlace(9), types.String)},
				fill(LocalPlace(10), op(80)),
			},
			Term: Term{Kind: TermReturn},
		}},
	}
	return built{
		p:      Program{Types: table, Funcs: []Func{main}, Globals: []Global{}, Start: []int32{}, Main: 0},
		opcode: opcode, node: node, pair: pair, list: list, table: entries,
	}
}

func TestBuildingVerifies(t *testing.T) {
	if problems := Verify(building().p); len(problems) != 0 {
		t.Fatalf("the program does not verify:\n%s", strings.Join(problems, "\n"))
	}
}

// without returns the statements of a block with the one at an index left out.
func without(stmts []Stmt, index int) []Stmt {
	out := []Stmt{}
	out = append(out, stmts[:index]...)
	return append(out, stmts[index+1:]...)
}

// TestVerifyFollowsAZeroToItsFirstValue is the second net under the rule that a type
// with no zero value is never read at zero. The checker refuses every program that
// leaves such a part out; here the mistake is planted in MIR, as a defect of lowering
// would write it, and the verifier has to find each one.
func TestVerifyFollowsAZeroToItsFirstValue(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(b *built, stmts *[]Stmt)
		want   string
	}{
		{"a field with no zero value that is never stored", func(b *built, stmts *[]Stmt) {
			*stmts = without(*stmts, 2)
		}, "_0 is read while field 1 of it has no value"},
		{"both fields with no zero value never stored", func(b *built, stmts *[]Stmt) {
			*stmts = without(without(*stmts, 3), 2)
		}, "_0 is read while field 1, field 2 of it has no value"},
		{"a field with a zero value that is never stored", func(b *built, stmts *[]Stmt) {
			*stmts = without(*stmts, 1)
		}, ""},
		{"the struct read between two of its fields", func(b *built, stmts *[]Stmt) {
			s := *stmts
			s[3], s[4] = s[4], s[3]
		}, "_0 is read while field 2 of it has no value"},
		{"the struct lent while a field is missing", func(b *built, stmts *[]Stmt) {
			(*stmts)[3] = Stmt{Kind: StmtBorrow, Dest: LocalPlace(11), Base: LocalPlace(0)}
		}, "_0 is used while field 2 of it has no value"},
		{"the struct ended while a field is missing", func(b *built, stmts *[]Stmt) {
			// A way out of the function between two parts: ending the local is no read.
			*stmts = []Stmt{(*stmts)[0], (*stmts)[1], {Kind: StmtEnd, Locals: []int32{0}}}
		}, ""},
		{"the zero of the struct stored into a place that is no whole local", func(b *built, stmts *[]Stmt) {
			(*stmts)[4] = Stmt{Kind: StmtAssign, Rv: RvUse, Dest: IndexConst(LocalPlace(12), 0), A: Zero(b.node), Fresh: true}
		}, "the zero value of Node, which has parts with no zero value, is stored where its parts cannot be followed"},
		{"the zero of a type that has none and no parts", func(b *built, stmts *[]Stmt) {
			(*stmts)[2] = Stmt{Kind: StmtAssign, Rv: RvUse, Dest: Field(LocalPlace(0), 1), A: Zero(b.opcode), Fresh: true}
		}, "the zero value of Opcode, a closed enum with no member of the value 0"},
		{"an element of the slice that is never stored", func(b *built, stmts *[]Stmt) {
			*stmts = without(*stmts, 7)
		}, "_2 is read while element 1 of it has no value"},
		{"an element stored at an index that is known only when the program runs", func(b *built, stmts *[]Stmt) {
			(*stmts)[7] = Stmt{Kind: StmtAssign, Rv: RvUse, Dest: Index(LocalPlace(2), 4), A: member(b.opcode, 81), Fresh: true}
		}, "_2 is written at a part that is known only when the program runs"},
		{"a slice made with a length that is known only when the program runs", func(b *built, stmts *[]Stmt) {
			(*stmts)[5].A = Copy(LocalPlace(4), types.Int)
		}, "a slice of Opcode, which has no zero value, is made with a length that is known only when the program runs"},
		{"a slice with room and no elements", func(b *built, stmts *[]Stmt) {
			s := *stmts
			s[5].A = Int(0)
			*stmts = without(without(s, 7), 6)
		}, ""},
		{"a new element of the slice that is never stored", func(b *built, stmts *[]Stmt) {
			*stmts = without(*stmts, 13)
		}, "grows by 2, and the statements that follow store 1 of the new elements"},
		{"two new elements stored at one index", func(b *built, stmts *[]Stmt) {
			(*stmts)[13].Dest = Index(LocalPlace(3), 4)
		}, "grows by 2, and the statements that follow store 1 of the new elements"},
		{"the slice read before its new elements are stored", func(b *built, stmts *[]Stmt) {
			s := *stmts
			s[12] = Stmt{Kind: StmtAssign, Rv: RvLen, Dest: LocalPlace(5), A: Copy(LocalPlace(3), b.list)}
		}, "grows by 2, and the statements that follow store 1 of the new elements"},
		{"a slice that grows by a number known only when the program runs", func(b *built, stmts *[]Stmt) {
			(*stmts)[10].B = Copy(LocalPlace(4), types.Int)
		}, "grows by a number of elements that is known only when the program runs"},
		{"an element of the array that is never stored", func(b *built, stmts *[]Stmt) {
			*stmts = without(*stmts, 15)
		}, "_6 is read while element 0 of it has no value"},
		{"a new element stored at the old length plus nothing, twice", func(b *built, stmts *[]Stmt) {
			(*stmts)[12].B = Int(0)
		}, "grows by 2, and the statements that follow store 1 of the new elements"},
		{"a new element stored below the old length", func(b *built, stmts *[]Stmt) {
			(*stmts)[12].Op = OpSub
		}, "grows by 2, and the statements that follow store 1 of the new elements"},
		{"a new element stored past the ones the slice grew by", func(b *built, stmts *[]Stmt) {
			(*stmts)[12].B = Int(2)
		}, "grows by 2, and the statements that follow store 1 of the new elements"},
		{"new elements stored from a length that is not the one of the slice", func(b *built, stmts *[]Stmt) {
			(*stmts)[9] = Stmt{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(4), A: Int(0)}
		}, "grows by 2, and the statements that follow store 0 of the new elements"},
		{"a field given its first value by a store that is no first one", func(b *built, stmts *[]Stmt) {
			(*stmts)[2].Fresh = false
		}, "_0 is given field 1 by a store that frees what was there, and nothing was"},
		{"a field given its first value by a store that frees", func(b *built, stmts *[]Stmt) {
			// A rule of every first value, which holds here before this one is asked.
			(*stmts)[3].Drops = true
		}, "b0 statement 3: a first value that is computed in place, or that frees what was there"},
		{"a field given its first value by a store that frees and is no first one", func(b *built, stmts *[]Stmt) {
			(*stmts)[3].Fresh, (*stmts)[3].Drops = false, true
		}, "_0 is given field 2 by a store that frees what was there, and nothing was"},
		{"the zero of the struct stored through a local that stands for a place", func(b *built, stmts *[]Stmt) {
			s := *stmts
			s[4] = Stmt{Kind: StmtBorrow, Dest: LocalPlace(11), Base: LocalPlace(1), Mut: true}
			*stmts = append(s[:5:5], Stmt{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(11), A: Zero(b.node)}, Stmt{Kind: StmtEnd, Locals: []int32{11}})
		}, "the zero value of Node, which has parts with no zero value, is stored where its parts cannot be followed"},
		{"a slice made through a local that stands for a place", func(b *built, stmts *[]Stmt) {
			(*stmts)[5].Dest = LocalPlace(13)
		}, "a slice of Opcode, which has no zero value, is made where its elements cannot be followed"},
		{"the array freed while an element is missing", func(b *built, stmts *[]Stmt) {
			// A way out of the function between two parts: the zero of a member frees
			// nothing.
			s := *stmts
			*stmts = append(s[:16:16], Stmt{Kind: StmtDrop, Base: LocalPlace(6)}, Stmt{Kind: StmtEnd, Locals: []int32{6}})
		}, ""},
		{"the array freed one element at a time while one is missing", func(b *built, stmts *[]Stmt) {
			// As above, where the elements are freed by themselves.
			s := *stmts
			*stmts = append(s[:16:16],
				Stmt{Kind: StmtDrop, Base: IndexConst(LocalPlace(6), 0)},
				Stmt{Kind: StmtDrop, Base: IndexConst(LocalPlace(6), 1)},
				Stmt{Kind: StmtEnd, Locals: []int32{6}})
		}, ""},
		{"the array read after an element that is missing was freed", func(b *built, stmts *[]Stmt) {
			s := *stmts
			s[16] = Stmt{Kind: StmtDrop, Base: IndexConst(LocalPlace(6), 1)}
		}, "_6 is read while element 1 of it has no value"},
		{"an element freed at an index that is known only when the program runs, while one is missing", func(b *built, stmts *[]Stmt) {
			s := *stmts
			*stmts = append(s[:16:16], Stmt{Kind: StmtDrop, Base: Index(LocalPlace(6), 4)}, Stmt{Kind: StmtEnd, Locals: []int32{6}})
		}, "_6 is freed in part while element 1 of it has no value"},
		{"an element freed by itself that is missing and that a cleanup method would be handed", func(b *built, stmts *[]Stmt) {
			b.p.Types.AddMethod(b.opcode, types.Method{Name: types.Cleanup, Mode: types.ModeInout, Func: 0})
			s := *stmts
			*stmts = append(s[:16:16], Stmt{Kind: StmtDrop, Base: IndexConst(LocalPlace(6), 1)}, Stmt{Kind: StmtEnd, Locals: []int32{6}})
		}, "_6 is freed in part while element 1 of it has no value"},
		{"the array freed while an element is missing that a cleanup method would be handed", func(b *built, stmts *[]Stmt) {
			b.p.Types.AddMethod(b.opcode, types.Method{Name: types.Cleanup, Mode: types.ModeInout, Func: 0})
			s := *stmts
			*stmts = append(s[:16:16], Stmt{Kind: StmtDrop, Base: LocalPlace(6)}, Stmt{Kind: StmtEnd, Locals: []int32{6}})
		}, "_6 is freed while element 1 of it has no value: a cleanup method would be called for a value that nothing made"},
		{"a value stored over the array while such an element is missing", func(b *built, stmts *[]Stmt) {
			b.p.Types.AddMethod(b.opcode, types.Method{Name: types.Cleanup, Mode: types.ModeInout, Func: 0})
			s := *stmts
			*stmts = append(s[:16:16], Stmt{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(6), A: Copy(LocalPlace(7), b.pair), Drops: true})
		}, "_6 is stored over while element 1 of it has no value: a cleanup method would be called for a value that nothing made"},
		{"the entry of the map read before it is stored", func(b *built, stmts *[]Stmt) {
			s := *stmts
			s[21] = Stmt{Kind: StmtAssign, Rv: RvLen, Dest: LocalPlace(4), A: Copy(LocalPlace(8), b.table)}
		}, "an entry of a map[string]Opcode is made, and the statement that follows does not store its value"},
	} {
		b := building()
		tc.change(&b, &b.p.Funcs[0].Blocks[0].Stmts)
		problems := strings.Join(Verify(b.p), "\n")
		switch {
		case tc.want == "" && problems != "":
			t.Errorf("%s does not verify:\n%s", tc.name, problems)
		case tc.want != "" && !strings.Contains(problems, tc.want):
			t.Errorf("%s: the verifier did not say %q; it said:\n%s", tc.name, tc.want, problems)
		}
	}
}

// branching returns a program in which a struct is made at zero, one field is stored
// on each of two ways, and the ways meet again before the struct is read:
//
//	b0: _0 = zero Node; _0.1 = Opcode(80); branch flag b1 b2
//	b1: _0.2 = Opcode(80); goto b3
//	b2: _0.2 = Opcode(81); goto b3
//	b3: out = copy _0; return
func branching() built {
	b := building()
	fill := func(dest Place, v Operand) Stmt {
		return Stmt{Kind: StmtAssign, Rv: RvUse, Dest: dest, A: v, Fresh: true}
	}
	f := &b.p.Funcs[0]
	f.Locals = []Local{
		{Kind: LocalTemp, Type: b.node},
		{Kind: LocalVar, Name: "out", Type: b.node},
		{Kind: LocalVar, Name: "flag", Type: types.Bool},
	}
	f.Blocks = []Block{
		{
			Stmts: []Stmt{
				{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(2), A: Const(constant.MakeBool(true), types.Bool)},
				{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(0), A: Zero(b.node)},
				fill(Field(LocalPlace(0), 1), member(b.opcode, 80)),
			},
			Term: Term{Kind: TermBranch, A: Copy(LocalPlace(2), types.Bool), Then: 1, Else: 2},
		},
		{Stmts: []Stmt{fill(Field(LocalPlace(0), 2), member(b.opcode, 80))}, Term: Term{Kind: TermGoto, Then: 3}},
		{Stmts: []Stmt{fill(Field(LocalPlace(0), 2), member(b.opcode, 81))}, Term: Term{Kind: TermGoto, Then: 3}},
		{Stmts: []Stmt{{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(1), A: Copy(LocalPlace(0), b.node)}}, Term: Term{Kind: TermReturn}},
	}
	return b
}

// TestVerifyFollowsAZeroAlongEveryWay holds a part to its first value on every way to
// the place that reads the whole, not on one of them.
func TestVerifyFollowsAZeroAlongEveryWay(t *testing.T) {
	if problems := Verify(branching().p); len(problems) != 0 {
		t.Fatalf("a field stored on both ways does not verify:\n%s", strings.Join(problems, "\n"))
	}
	b := branching()
	b.p.Funcs[0].Blocks[2].Stmts = []Stmt{}
	problems := strings.Join(Verify(b.p), "\n")
	if want := "b3 statement 0: _0 is read while field 2 of it has no value"; !strings.Contains(problems, want) {
		t.Errorf("a field stored on one way of two: the verifier did not say %q; it said:\n%s", want, problems)
	}
	// A way that leaves the function before the struct is whole reads nothing.
	b = branching()
	b.p.Funcs[0].Blocks[2] = Block{Stmts: []Stmt{{Kind: StmtEnd, Locals: []int32{0}}}, Term: Term{Kind: TermReturn}}
	if problems := Verify(b.p); len(problems) != 0 {
		t.Errorf("a way out before the struct is whole does not verify:\n%s", strings.Join(problems, "\n"))
	}
}

// starting returns a program with a package variable of a type with no zero value, and
// one function that runs before main and gives it its value:
//
//	var main.first Opcode
//	func main.init: main.first = Opcode(80); return
//	func main.main: return
func starting() built {
	b := building()
	start := Func{
		Name:   "main.init",
		Locals: []Local{{Kind: LocalVar, Name: "seen", Type: b.opcode}, {Kind: LocalVar, Name: "flag", Type: types.Bool}},
		Blocks: []Block{{
			Stmts: []Stmt{{Kind: StmtAssign, Rv: RvUse, Dest: GlobalPlace(0), A: member(b.opcode, 80), Fresh: true}},
			Term:  Term{Kind: TermReturn},
		}},
	}
	main := Func{Name: "main.main", Locals: []Local{}, Blocks: []Block{{Term: Term{Kind: TermReturn}}}}
	b.p = Program{Types: b.p.Types, Funcs: []Func{start, main}, Globals: []Global{{Name: "main.first", Type: b.opcode}}, Start: []int32{0}, Main: 1}
	return b
}

// TestVerifyFollowsAPackageVariableToItsValue holds a package variable of a type with
// no zero value to its declaration: the functions that run before main give it a value
// on every way, and none of them reads it before.
func TestVerifyFollowsAPackageVariableToItsValue(t *testing.T) {
	if problems := Verify(starting().p); len(problems) != 0 {
		t.Fatalf("the program does not verify:\n%s", strings.Join(problems, "\n"))
	}
	for _, tc := range []struct {
		name   string
		change func(b *built)
		want   string
	}{
		{"a variable that is given no value", func(b *built) {
			b.p.Funcs[0].Blocks[0].Stmts = []Stmt{}
		}, "the package variable main.first is given no value before main, and Opcode has no zero value"},
		{"a variable that no function runs for", func(b *built) {
			b.p.Start = []int32{}
		}, "the package variable main.first is given no value before main"},
		{"a variable read before its value", func(b *built) {
			read := Stmt{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(0), A: Copy(GlobalPlace(0), b.opcode)}
			b.p.Funcs[0].Blocks[0].Stmts = []Stmt{read, b.p.Funcs[0].Blocks[0].Stmts[0]}
		}, "the package variable main.first is read before it is given its value, and Opcode has no zero value"},
		{"a variable given its value on one way of two", func(b *built) {
			f := &b.p.Funcs[0]
			store := f.Blocks[0].Stmts[0]
			f.Blocks = []Block{
				{
					Stmts: []Stmt{{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(1), A: Const(constant.MakeBool(true), types.Bool)}},
					Term:  Term{Kind: TermBranch, A: Copy(LocalPlace(1), types.Bool), Then: 1, Else: 2},
				},
				{Stmts: []Stmt{store}, Term: Term{Kind: TermGoto, Then: 2}},
				{Term: Term{Kind: TermReturn}},
			}
		}, "the package variable main.first is given no value before main"},
		{"a variable read after its value", func(b *built) {
			read := Stmt{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(0), A: Copy(GlobalPlace(0), b.opcode)}
			b.p.Funcs[0].Blocks[0].Stmts = append(b.p.Funcs[0].Blocks[0].Stmts, read)
		}, ""},
		{"a package that is only checked", func(b *built) {
			b.p.Funcs[0].Blocks[0].Stmts = []Stmt{}
			b.p.Library = true
		}, ""},
	} {
		b := starting()
		tc.change(&b)
		problems := strings.Join(Verify(b.p), "\n")
		switch {
		case tc.want == "" && problems != "":
			t.Errorf("%s does not verify:\n%s", tc.name, problems)
		case tc.want != "" && !strings.Contains(problems, tc.want):
			t.Errorf("%s: the verifier did not say %q; it said:\n%s", tc.name, tc.want, problems)
		}
	}
}
