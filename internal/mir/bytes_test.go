package mir

import (
	"testing"

	"github.com/comeback-lang/comeback/internal/constant"
	"github.com/comeback-lang/comeback/internal/types"
)

// The locals of the function that comparing builds.
const (
	cmpBytes  = 0 // a parameter of type []byte
	cmpString = 1 // the string that is made of it
	cmpSame   = 2 // whether it is equal to a constant
	cmpNumber = 3 // a temporary of type int
	cmpArray  = 4 // a temporary of type [4]byte
	cmpRef    = 5 // a temporary that stands for an int of another place
	cmpVar    = 6 // a variable of type int
	cmpSlice  = 7 // a temporary of type []byte
)

// comparing returns a program with one function, which makes a string of bytes in its
// first block, runs between, and compares the string in its second block. term ends the
// first block, and is a TermGoto where it is empty.
func comparing(between []Stmt, term Term) (Program, Func) {
	T := types.New()
	str := func(s string) Operand { return Const(constant.MakeString(s), types.String) }
	if term.Kind == TermNone {
		term = Term{Kind: TermGoto, Then: 1}
	}
	first := []Stmt{{Kind: StmtAssign, Rv: RvConvert, Dest: LocalPlace(cmpString), A: Copy(LocalPlace(cmpBytes), T.Slice(types.Uint8))}}
	first = append(first, between...)
	f := Func{
		Name:   "main.same",
		Params: []int32{cmpBytes},
		Locals: []Local{
			{Kind: LocalParam, Name: "b", Type: T.Slice(types.Uint8), Dependent: true},
			{Kind: LocalTemp, Type: types.String},
			{Kind: LocalTemp, Type: types.Bool},
			{Kind: LocalTemp, Type: types.Int},
			{Kind: LocalTemp, Type: T.Array(types.Uint8, 4)},
			{Kind: LocalTemp, Type: types.Int, Ref: true, Dependent: true},
			{Kind: LocalVar, Name: "n", Type: types.Int},
			{Kind: LocalTemp, Type: T.Slice(types.Uint8)},
		},
		Blocks: []Block{
			{Stmts: first, Term: term},
			{
				Stmts: []Stmt{
					{Kind: StmtAssign, Rv: RvBinary, Op: OpEq, Dest: LocalPlace(cmpSame), A: Copy(LocalPlace(cmpString), types.String), B: str("a")},
					{Kind: StmtDrop, Base: LocalPlace(cmpString)},
					{Kind: StmtEnd, Locals: []int32{cmpString}},
				},
				Term: Term{Kind: TermReturn},
			},
		},
	}
	return Program{Types: T, Funcs: []Func{f}}, f
}

// TestReadInPlace: a string is read where the bytes are only when nothing between the
// conversion and the last use can change them, whatever wrote the MIR.
func TestReadInPlace(t *testing.T) {
	number := func(rv RvalueKind, dest int32) Stmt {
		return Stmt{Kind: StmtAssign, Rv: rv, Dest: LocalPlace(dest), A: Int(1)}
	}
	zero := func(dest Place, of types.Type) Stmt {
		return Stmt{Kind: StmtAssign, Rv: RvUse, Dest: dest, A: Zero(of)}
	}
	text := Copy(LocalPlace(cmpString), types.String)
	cases := []struct {
		what    string
		between []Stmt
		term    Term
		want    bool
	}{
		{"nothing", nil, Term{}, true},
		{"a temporary is computed", []Stmt{number(RvUse, cmpNumber)}, Term{}, true},
		{"a check", nil, Term{Kind: TermAssert, Panic: PanicIndex, X: Int(0), Y: Int(1), Then: 1}, true},
		{"the end of a number", []Stmt{{Kind: StmtEnd, Locals: []int32{cmpNumber}}}, Term{}, true},
		{"a variable is written", []Stmt{number(RvUse, cmpVar)}, Term{}, false},
		{"an element is written", []Stmt{zero(Index(LocalPlace(cmpBytes), cmpNumber), types.Uint8)}, Term{}, false},
		{"an element of a temporary is written", []Stmt{zero(Index(LocalPlace(cmpSlice), cmpNumber), types.Uint8)}, Term{}, false},
		{"a place is written through a temporary", []Stmt{number(RvUse, cmpRef)}, Term{}, false},
		{"an array is written", []Stmt{zero(LocalPlace(cmpArray), types.Invalid)}, Term{}, false},
		{"the end of an array", []Stmt{{Kind: StmtEnd, Locals: []int32{cmpArray}}}, Term{}, false},
		{"something is freed", []Stmt{{Kind: StmtDrop, Base: LocalPlace(cmpBytes)}}, Term{}, false},
		{"what a temporary held is freed", []Stmt{{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(cmpNumber), A: Int(1), Drops: true}}, Term{}, false},
		{"bytes are cleared", []Stmt{{Kind: StmtClear, Base: LocalPlace(cmpBytes)}}, Term{}, false},
		{"bytes are copied", []Stmt{{Kind: StmtAssign, Rv: RvCopy, Dest: LocalPlace(cmpNumber), A: Copy(LocalPlace(cmpBytes), types.Invalid), B: Int(0)}}, Term{}, false},
		{"a call", nil, Term{Kind: TermCall, Then: 1}, false},
		{"deferred calls ran", nil, Term{Kind: TermAssert, Panic: PanicDeferred, Then: 1}, false},
		{"the string is copied", []Stmt{{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(cmpNumber), A: text}}, Term{}, false},
		{"the string is printed", []Stmt{{Kind: StmtPrint, Args: []Operand{text}}}, Term{}, false},
		{"the string is joined", []Stmt{{Kind: StmtAssign, Rv: RvBinary, Op: OpAdd, Dest: LocalPlace(cmpNumber), A: text, B: text}}, Term{}, false},
		{"the string is given a constant", []Stmt{{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(cmpString), A: Const(constant.MakeString("b"), types.String), Drops: true}}, Term{}, false},
	}
	for _, c := range cases {
		p, f := comparing(c.between, c.term)
		got := ReadInPlace(p, f)
		if len(got) != len(f.Locals) || got[cmpString] != c.want {
			t.Errorf("%s: the string is read in place: %v, want %v", c.what, len(got) > cmpString && got[cmpString], c.want)
		}
	}
}

// TestReadInPlaceGoesThroughLoops: what stands behind the comparison counts where control
// comes back to it with the same string.
func TestReadInPlaceGoesThroughLoops(t *testing.T) {
	for _, writes := range []bool{false, true} {
		p, f := comparing(nil, Term{})
		loop := Stmt{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(cmpNumber), A: Int(1)}
		if writes {
			loop.Dest = Index(LocalPlace(cmpBytes), cmpNumber)
		}
		f.Blocks[1].Stmts = []Stmt{f.Blocks[1].Stmts[0], loop}
		f.Blocks[1].Term = Term{Kind: TermBranch, A: Copy(LocalPlace(cmpSame), types.Bool), Then: 1, Else: 2}
		f.Blocks = append(f.Blocks, Block{Term: Term{Kind: TermReturn}})
		if got := ReadInPlace(p, f)[cmpString]; got == writes {
			t.Errorf("a loop that writes the bytes: %v, and the string is read in place: %v", writes, got)
		}
	}
}

// TestCounted: a loop holds a slice and counts by its length. It asks for nothing else of the slice where neither a
// statement nor the end of a block reads through what is held.
func TestCounted(t *testing.T) {
	const xs, held, count, x = 0, 1, 2, 3
	T := types.New()
	ints := T.Slice(types.Int)
	hold := Stmt{Kind: StmtBorrow, Flag: true, Dest: LocalPlace(held), Base: LocalPlace(xs)}
	length := Stmt{Kind: StmtAssign, Rv: RvLen, Dest: LocalPlace(count), A: Copy(LocalPlace(held), ints)}
	element := Copy(Index(LocalPlace(held), count), types.Int)
	for _, c := range []struct {
		name  string
		stmts []Stmt
		term  Term
		want  bool
	}{
		{"the length alone", []Stmt{hold, length}, Term{Kind: TermReturn}, true},
		{"the length of a copy of the window", []Stmt{{Kind: StmtAssign, Rv: RvUse, Flag: true, Dest: LocalPlace(held), A: Copy(LocalPlace(xs), ints)}, length}, Term{Kind: TermReturn}, true},
		{"nothing is held", []Stmt{{Kind: StmtBorrow, Dest: LocalPlace(held), Base: LocalPlace(xs)}, length}, Term{Kind: TermReturn}, false},
		{"an element", []Stmt{hold, length, {Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(x), A: element}}, Term{Kind: TermReturn}, false},
		{"an element, in a call", []Stmt{hold, length}, Term{Kind: TermCall, Args: []Arg{{Value: element, Pass: PassCopy}}, Dests: []Place{}}, false},
	} {
		f := Func{Name: "main.f", Params: []int32{xs}, Locals: []Local{
			{Kind: LocalParam, Name: "xs", Type: ints, Dependent: true},
			{Kind: LocalTemp, Type: ints, Dependent: true},
			{Kind: LocalTemp, Type: types.Int},
			{Kind: LocalVar, Name: "x", Type: types.Int},
		}, Blocks: []Block{{Stmts: c.stmts, Term: c.term}}}
		if got := Counted(f)[held]; got != c.want {
			t.Errorf("%s: got %v", c.name, got)
		}
	}
}
