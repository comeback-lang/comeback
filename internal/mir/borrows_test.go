package mir

import (
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/constant"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/types"
)

// The functions of the program that `lending` builds.
const (
	ldAt    = 0
	ldFirst = 1
	ldMain  = 2
)

// The locals of main.main in that program.
const (
	ldBox   = 0 // box
	ldOther = 1 // box
	ldAtOf  = 2 // what main.At returns
	ldR     = 3 // stands for the element that main.At lends
	ldOneOf = 4 // what main.First returns
	ldF     = 5 // stands for the element that main.First lends
	ldN     = 6 // int
	ldW     = 7 // a window of a slice
)

// lendingTypes are the types of the program that `lending` builds.
type lendingTypes struct {
	ints, box, writes, reads, maybe types.Type
}

// lending returns a program with two functions that lend their caller a place:
//
//	func main.At(b inout box) int from b { return b.items[0] }
//	func main.First(b box, any bool) int? from b     returns b.items[0] or none
//	func main.main() {
//		var b, other box
//		r := &At(&b)
//		r = 5
//		if f := &First(b, true) {
//			n = f
//		}
//	}
func lending() (Program, lendingTypes) {
	table := types.New()
	lt := lendingTypes{ints: table.Slice(types.Int)}
	lt.box = table.Struct([]types.Field{{Name: "items", Type: lt.ints}, {Name: "n", Type: types.Int}})
	lt.writes = table.Borrow(types.Int, true, false)
	lt.reads = table.Borrow(types.Int, false, false)
	lt.maybe = table.Optional(lt.reads)
	element := IndexConst(Field(LocalPlace(0), 0), 0)
	// checked compares the index 0 with the length of the slice, in the local n, and goes on
	// in the block then.
	checked := func(n int32, then int32) ([]Stmt, Term) {
		return []Stmt{{Kind: StmtAssign, Rv: RvLen, Dest: LocalPlace(n), A: Copy(Field(LocalPlace(0), 0), lt.ints)}},
			Term{Kind: TermAssert, Panic: PanicIndex, X: Int(0), Y: Copy(LocalPlace(n), types.Int), Then: then}
	}
	measureAt, checkAt := checked(3, 1)
	measureFirst, checkFirst := checked(4, 3)
	at := Func{
		Name:    "main.At",
		From:    []types.Source{{At: 0}},
		Params:  []int32{0},
		Results: []int32{1},
		Locals: []Local{
			{Kind: LocalParam, Name: "b", Type: lt.box, Ref: true, Dependent: true},
			{Kind: LocalResult, Type: lt.writes},
			{Kind: LocalVar, Name: "own", Type: lt.box},
			{Kind: LocalTemp, Type: types.Int},
		},
		Blocks: []Block{
			{Stmts: measureAt, Term: checkAt},
			{
				Stmts: []Stmt{
					{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(2), A: Zero(lt.box)},
					{Kind: StmtBorrow, Dest: LocalPlace(1), Base: element, Mut: true},
					{Kind: StmtDrop, Base: LocalPlace(2)},
				},
				Term: Term{Kind: TermReturn},
			},
		},
	}
	first := Func{
		Name:    "main.First",
		From:    []types.Source{{At: 0}},
		Params:  []int32{0, 1},
		Results: []int32{2},
		Locals: []Local{
			{Kind: LocalParam, Name: "b", Type: lt.box, Ref: true, Dependent: true, ReadOnly: true},
			{Kind: LocalParam, Name: "any", Type: types.Bool},
			{Kind: LocalResult, Type: lt.maybe},
			{Kind: LocalTemp, Type: lt.reads},
			{Kind: LocalTemp, Type: types.Int},
		},
		Blocks: []Block{
			{Term: Term{Kind: TermBranch, A: Copy(LocalPlace(1), types.Bool), Then: 1, Else: 2}},
			{Stmts: measureFirst, Term: checkFirst},
			{
				Stmts: []Stmt{{Kind: StmtAssign, Rv: RvBuild, Dest: LocalPlace(2), Args: []Operand{}}},
				Term:  Term{Kind: TermReturn},
			},
			{
				Stmts: []Stmt{
					{Kind: StmtBorrow, Dest: LocalPlace(3), Base: element},
					{Kind: StmtAssign, Rv: RvBuild, Dest: LocalPlace(2), Alt: AltPresent, Args: []Operand{Copy(LocalPlace(3), lt.reads)}},
				},
				Term: Term{Kind: TermReturn},
			},
		},
	}
	main := Func{
		Name: "main.main",
		Locals: []Local{
			{Kind: LocalVar, Name: "b", Type: lt.box},
			{Kind: LocalVar, Name: "other", Type: lt.box},
			{Kind: LocalTemp, Type: lt.writes},
			{Kind: LocalVar, Name: "r", Type: types.Int, Ref: true, Dependent: true},
			{Kind: LocalTemp, Type: lt.maybe},
			{Kind: LocalVar, Name: "f", Type: types.Int, Ref: true, Dependent: true},
			{Kind: LocalVar, Name: "n", Type: types.Int},
			{Kind: LocalTemp, Type: lt.ints, Dependent: true},
		},
		Blocks: []Block{
			{
				Stmts: []Stmt{
					{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(ldBox), A: Zero(lt.box)},
					{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(ldOther), A: Zero(lt.box)},
				},
				Term: Term{Kind: TermCall, Func: ldAt, Args: []Arg{{Value: Copy(LocalPlace(ldBox), lt.box), Pass: PassInout}}, Dests: []Place{LocalPlace(ldAtOf)}, Then: 1, Unwind: 5},
			},
			{
				Stmts: []Stmt{
					{Kind: StmtHeld, Dest: LocalPlace(ldAtOf), Base: LocalPlace(ldBox), Mut: true},
					{Kind: StmtBorrow, Dest: LocalPlace(ldR), Base: Lent(LocalPlace(ldAtOf)), Mut: true},
					{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(ldR), A: Int(5)},
				},
				Term: Term{Kind: TermCall, Func: ldFirst, Args: []Arg{{Value: Copy(LocalPlace(ldBox), lt.box), Pass: PassRef}, {Pass: PassCopy}}, Dests: []Place{LocalPlace(ldOneOf)}, Then: 2, Unwind: 5},
			},
			{
				Stmts: []Stmt{{Kind: StmtHeld, Dest: LocalPlace(ldOneOf), Base: LocalPlace(ldBox)}},
				Term:  Term{Kind: TermSwitch, A: Copy(LocalPlace(ldOneOf), lt.maybe), Targets: []int32{4, 3}},
			},
			{
				Stmts: []Stmt{
					{Kind: StmtBorrow, Dest: LocalPlace(ldF), Base: Lent(Payload(ldOneOf, AltPresent))},
					{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(ldN), A: Copy(LocalPlace(ldF), types.Int)},
				},
				Term: Term{Kind: TermGoto, Then: 4},
			},
			{
				Stmts: []Stmt{{Kind: StmtDrop, Base: LocalPlace(ldBox)}, {Kind: StmtDrop, Base: LocalPlace(ldOther)}},
				Term:  Term{Kind: TermReturn},
			},
			{
				Stmts: []Stmt{{Kind: StmtDrop, Base: LocalPlace(ldBox)}, {Kind: StmtDrop, Base: LocalPlace(ldOther)}},
				Term:  Term{Kind: TermResume},
			},
		},
	}
	main.Blocks[1].Term.Args[1].Value = Const(constant.MakeBool(true), types.Bool)
	return Program{Types: table, File: source.New("lending.cb", ""), Funcs: []Func{at, first, main}, Globals: []Global{}, Start: []int32{}, Main: ldMain}, lt
}

// TestLentPlacesAreHeld hands the verifier the program of lending, which every pass takes,
// and then the same program with one mistake at a time. Each mistake would let a borrow
// outlive or miss what it leads to, or be written through where the place was lent for
// reading; the verifier must name it from MIR alone.
func TestLentPlacesAreHeld(t *testing.T) {
	good, _ := lending()
	for _, pass := range []struct {
		name string
		says []string
	}{{"Verify", Verify(good)}, {"VerifyBorrows", VerifyBorrows(good)}, {"VerifyFrees", VerifyFrees(good)}} {
		if len(pass.says) > 0 {
			t.Fatalf("the program as it is, %s: %s", pass.name, strings.Join(pass.says, "\n"))
		}
	}
	const (
		first  = 0 // Verify is asked
		stale  = 1 // VerifyBorrows is asked
		struck = "is used after what it borrows was changed, moved or freed"
	)
	// use is a statement that reads through a local which stands for an int.
	use := func(local int32) Stmt {
		return Stmt{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(ldN), A: Copy(LocalPlace(local), types.Int)}
	}
	cases := []struct {
		name  string
		pass  int
		wants string
		harm  func(p *Program, lt lendingTypes)
	}{
		// What a borrow may be part of.
		{"a variable that holds a borrow", first, "_2 holds a borrow, and is neither a temporary nor a result", func(p *Program, lt lendingTypes) {
			p.Funcs[ldMain].Locals[ldAtOf].Kind = LocalVar
		}},
		{"a package variable that holds a borrow", first, "the package variable main.g holds a borrow", func(p *Program, lt lendingTypes) {
			p.Globals = []Global{{Name: "main.g", Type: lt.maybe}}
		}},
		{"a struct with a borrow in it", first, "holds a borrow", func(p *Program, lt lendingTypes) {
			p.Types.Struct([]types.Field{{Name: "r", Type: lt.reads}})
		}},
		{"a slice of borrows", first, "holds a borrow", func(p *Program, lt lendingTypes) {
			p.Types.Slice(lt.maybe)
		}},
		{"an optional in an optional", first, "holds a borrow", func(p *Program, lt lendingTypes) {
			p.Types.Optional(lt.maybe)
		}},

		// What a function lends.
		{"no parameter that is borrowed from", first, "has no parameter that it borrows from", func(p *Program, lt lendingTypes) {
			p.Funcs[ldAt].From = []types.Source{}
		}},
		{"a parameter that the function takes over", first, "a function returns a borrow from a parameter that it takes over", func(p *Program, lt lendingTypes) {
			p.Funcs[ldAt].Locals[0].Ref, p.Funcs[ldAt].Locals[0].Dependent = false, false
		}},
		{"a parameter that is only read, lent for writing", first, "a function lends its caller a place for writing, and is itself lent it for reading", func(p *Program, lt lendingTypes) {
			p.Funcs[ldAt].Locals[0].ReadOnly = true
		}},
		{"a borrow for reading that is made as one for writing", first, "is made by a borrow of another kind", func(p *Program, lt lendingTypes) {
			p.Funcs[ldAt].Blocks[1].Stmts[1].Mut = false
		}},
		{"a borrow of a place of another type", first, "is made of a place of type", func(p *Program, lt lendingTypes) {
			p.Funcs[ldAt].Blocks[1].Stmts[1].Base = Field(LocalPlace(0), 0)
		}},
		{"a borrow of a local of the function", first, "a borrow is made of the storage of _2, which ends with the function", func(p *Program, lt lendingTypes) {
			p.Funcs[ldAt].Blocks[1].Stmts[1].Base = Field(LocalPlace(2), 1)
		}},
		{"a borrow of what a local of the function owns", stale, "the result leads to a place that _0 did not lend", func(p *Program, lt lendingTypes) {
			p.Funcs[ldAt].Blocks[1].Stmts[1].Base = IndexConst(Field(LocalPlace(2), 0), 0)
		}},

		// What the caller makes of it.
		{"nothing says what the result borrows from", first, "nothing says what the result of main.At borrows from", func(p *Program, lt lendingTypes) {
			p.Funcs[ldMain].Blocks[1].Stmts[0] = Stmt{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(ldN), A: Int(0)}
		}},
		{"another place is said to be borrowed", first, "is said to borrow from another place than the one that the call lends", func(p *Program, lt lendingTypes) {
			p.Funcs[ldMain].Blocks[1].Stmts[0].Base = LocalPlace(ldOther)
		}},
		{"a place that is lent for writing is said to be read", first, "is said to borrow from another place than the one that the call lends", func(p *Program, lt lendingTypes) {
			p.Funcs[ldMain].Blocks[1].Stmts[0].Mut = false
		}},
		{"a borrow is said to be held where no call yielded one", first, "a borrow is said to be held where no call has yielded one", func(p *Program, lt lendingTypes) {
			b := &p.Funcs[ldMain].Blocks[3]
			b.Stmts = append(b.Stmts, Stmt{Kind: StmtHeld, Dest: LocalPlace(ldOneOf), Base: LocalPlace(ldOther)})
		}},
		{"a write through what is lent for reading", first, "what a borrow for reading leads to is lent for writing", func(p *Program, lt lendingTypes) {
			p.Funcs[ldMain].Blocks[3].Stmts[0].Mut = true
		}},
		{"what is lent for reading, written through its local", first, "a write through _5, which was not lent for writing", func(p *Program, lt lendingTypes) {
			b := &p.Funcs[ldMain].Blocks[3]
			b.Stmts[1] = Stmt{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(ldF), A: Int(1)}
		}},
		{"a value that is read out of a borrow without a local for it", first, "what a borrow leads to is named by something other than the statement that borrows it again", func(p *Program, lt lendingTypes) {
			b := &p.Funcs[ldMain].Blocks[3]
			b.Stmts[1].A = Copy(Lent(Payload(ldOneOf, AltPresent)), types.Int)
		}},
		{"a borrow that is passed to a call", first, "which holds a borrow", func(p *Program, lt lendingTypes) {
			b := &p.Funcs[ldMain].Blocks[1]
			b.Term.Args[0] = Arg{Value: Copy(LocalPlace(ldAtOf), lt.writes), Pass: PassCopy}
		}},
		{"the borrow of an optional that may hold none", first, "which it is not known to hold here", func(p *Program, lt lendingTypes) {
			b := &p.Funcs[ldMain].Blocks[2]
			b.Term = Term{Kind: TermGoto, Then: 3}
		}},

		// What is done to the place while it is lent.
		{"the slice is given another value", stale, struck, func(p *Program, lt lendingTypes) {
			b := &p.Funcs[ldMain].Blocks[1]
			b.Stmts[2] = Stmt{Kind: StmtAssign, Rv: RvUse, Dest: Field(LocalPlace(ldBox), 0), A: Zero(lt.ints), Drops: true}
			b.Stmts = append(b.Stmts, use(ldR))
		}},
		{"another field is written, which only the callee knows to be another", stale, struck, func(p *Program, lt lendingTypes) {
			b := &p.Funcs[ldMain].Blocks[1]
			b.Stmts[2] = Stmt{Kind: StmtAssign, Rv: RvUse, Dest: Field(LocalPlace(ldBox), 1), A: Int(1)}
			b.Stmts = append(b.Stmts, use(ldR))
		}},
		{"what is lent is freed", stale, struck, func(p *Program, lt lendingTypes) {
			b := &p.Funcs[ldMain].Blocks[3]
			b.Stmts = []Stmt{b.Stmts[0], {Kind: StmtDrop, Base: LocalPlace(ldBox)}, b.Stmts[1]}
		}},
		{"what is lent is given another value before a local is bound to it", stale, struck, func(p *Program, lt lendingTypes) {
			b := &p.Funcs[ldMain].Blocks[3]
			b.Stmts = []Stmt{{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(ldBox), A: Zero(lt.box), Drops: true}, b.Stmts[0], b.Stmts[1]}
		}},
		{"what is lent for writing is lent again while it is in use", stale, struck, func(p *Program, lt lendingTypes) {
			b := &p.Funcs[ldMain].Blocks[1]
			b.Term.Func, b.Term.Args, b.Term.Dests, b.Term.Then = ldAt, []Arg{{Value: Copy(LocalPlace(ldBox), lt.box), Pass: PassInout}}, []Place{LocalPlace(ldAtOf)}, 2
			p.Funcs[ldMain].Blocks[2] = Block{
				Stmts: []Stmt{{Kind: StmtHeld, Dest: LocalPlace(ldAtOf), Base: LocalPlace(ldBox), Mut: true}, use(ldR)},
				Term:  Term{Kind: TermGoto, Then: 4},
			}
		}},
		{"another variable is written while the first is lent", stale, "", func(p *Program, lt lendingTypes) {
			b := &p.Funcs[ldMain].Blocks[1]
			b.Stmts[2] = Stmt{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(ldOther), A: Zero(lt.box), Drops: true}
			b.Stmts = append(b.Stmts, use(ldR))
		}},
	}
	for _, c := range cases {
		p, lt := lending()
		c.harm(&p, lt)
		says := Verify(p)
		if c.pass == stale {
			if len(says) > 0 {
				t.Errorf("%s: the first pass already says: %s", c.name, strings.Join(says, "\n"))
			}
			says = VerifyBorrows(p)
		}
		text := strings.Join(says, "\n")
		switch {
		case c.wants == "" && len(says) > 0:
			t.Errorf("%s: the program is right, and the verifier says: %s", c.name, text)
		case c.wants != "" && !strings.Contains(text, c.wants):
			t.Errorf("%s: the verifier says %q, and should say: %s", c.name, text, c.wants)
		}
	}
}

// TestLentWindows holds the rules on a borrow that is the bits of a slice: it is made of
// any place that holds a slice, and what is bound to it holds a window and stands for no
// place.
func TestLentWindows(t *testing.T) {
	// windows changes the program of lending: main.At returns b.items as a window.
	windows := func() (Program, lendingTypes) {
		p, lt := lending()
		bits := p.Types.Borrow(lt.ints, true, true)
		at, main := &p.Funcs[ldAt], &p.Funcs[ldMain]
		at.Locals[1].Type = bits
		at.Blocks[1].Stmts[1].Base = Field(LocalPlace(0), 0)
		main.Locals[ldAtOf].Type = bits
		b := &main.Blocks[1]
		b.Stmts[1] = Stmt{Kind: StmtBorrow, Dest: LocalPlace(ldW), Base: Lent(LocalPlace(ldAtOf)), Mut: true}
		b.Stmts[2] = Stmt{Kind: StmtAssign, Rv: RvUse, Dest: IndexConst(LocalPlace(ldW), 0), A: Int(5)}
		return p, lt
	}
	good, _ := windows()
	if says := append(append(Verify(good), VerifyBorrows(good)...), VerifyFrees(good)...); len(says) > 0 {
		t.Fatalf("the program as it is: %s", strings.Join(says, "\n"))
	}
	p, _ := windows()
	p.Funcs[ldMain].Locals[ldW].Ref = true
	if text := strings.Join(Verify(p), "\n"); !strings.Contains(text, "a window that a call lends stands for a place") {
		t.Errorf("a window that stands for a place: the verifier says %q", text)
	}
	p, _ = windows()
	p.Types.Borrow(types.Int, true, true)
	p.Funcs[ldAt].Locals[1].Type = p.Types.Borrow(types.Int, true, true)
	if text := strings.Join(Verify(p), "\n"); !strings.Contains(text, "_1 holds the bits of a value that is neither a slice nor a map") {
		t.Errorf("the bits of an int: the verifier says %q", text)
	}
}
