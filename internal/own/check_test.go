package own

import (
	"testing"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/types"
)

// The locals of main.main in the program `built` makes.
const (
	tNums  = 0 // []int
	tOther = 1 // []int
	tN     = 2 // int
	tW     = 3 // a window of a slice
	tE     = 4 // stands for an int
	tCond  = 5 // bool
	tHold  = 6 // the hold of a loop over a slice
	tLate  = 7 // []int, never given a value by the function `built` starts with
)

// The functions of the program `built` makes.
const (
	tFill  = 0 // func main.fill(dst inout []int, src []int)
	tKeep  = 1 // func main.keep(xs sink []int)
	tReads = 2 // func main.reads(), which names main.cfg
	tSets  = 3 // func main.sets(s inout []int), which calls main.reads
	tMain  = 4
)

// built returns a program whose main.main has the blocks it is given, after a block
// that gives `nums` and `other` a value. The other functions are only called.
func built(blocks []mir.Block) (mir.Program, types.Type) {
	table := types.New()
	ints := table.Slice(types.Int)
	back := []mir.Block{{Stmts: []mir.Stmt{}, Term: mir.Term{Kind: mir.TermReturn}}}
	fill := mir.Func{
		Name:   "main.fill",
		Params: []int32{0, 1},
		Locals: []mir.Local{{Kind: mir.LocalParam, Name: "dst", Type: ints, Ref: true, Dependent: true}, {Kind: mir.LocalParam, Name: "src", Type: ints, Dependent: true}},
		Blocks: back,
	}
	keep := mir.Func{
		Name:   "main.keep",
		Params: []int32{0},
		Locals: []mir.Local{{Kind: mir.LocalParam, Name: "xs", Type: ints}},
		Blocks: []mir.Block{{Stmts: []mir.Stmt{{Kind: mir.StmtEnd, Locals: []int32{0}}}, Term: mir.Term{Kind: mir.TermReturn}}},
	}
	reads := mir.Func{
		Name:   "main.reads",
		Locals: []mir.Local{{Kind: mir.LocalTemp, Type: types.Int}},
		Blocks: []mir.Block{{
			Stmts: []mir.Stmt{{Kind: mir.StmtAssign, Rv: mir.RvLen, Dest: mir.LocalPlace(0), A: mir.Copy(mir.GlobalPlace(0), ints)}},
			Term:  mir.Term{Kind: mir.TermReturn},
		}},
	}
	sets := mir.Func{
		Name:   "main.sets",
		Params: []int32{0},
		Locals: []mir.Local{{Kind: mir.LocalParam, Name: "s", Type: ints, Ref: true, Dependent: true}},
		Blocks: []mir.Block{
			{Stmts: []mir.Stmt{}, Term: mir.Term{Kind: mir.TermCall, Func: tReads, Args: []mir.Arg{}, Dests: []mir.Place{}, Then: 1}},
			{Stmts: []mir.Stmt{}, Term: mir.Term{Kind: mir.TermReturn}},
		},
	}
	// The first block gives the two slices a value. The blocks of the case follow it,
	// and are numbered from 1.
	first := mir.Block{
		Stmts: []mir.Stmt{
			{Kind: mir.StmtAssign, Rv: mir.RvMakeSlice, Dest: mir.LocalPlace(tNums), A: mir.Int(2), B: mir.Int(2)},
			{Kind: mir.StmtAssign, Rv: mir.RvMakeSlice, Dest: mir.LocalPlace(tOther), A: mir.Int(2), B: mir.Int(2)},
			{Kind: mir.StmtAssign, Rv: mir.RvUse, Dest: mir.LocalPlace(tCond), A: mir.Int(1)},
		},
		Term: mir.Term{Kind: mir.TermGoto, Then: 1},
	}
	all := []mir.Block{first}
	all = append(all, blocks...)
	main := mir.Func{
		Name: "main.main",
		Locals: []mir.Local{
			{Kind: mir.LocalVar, Name: "nums", Type: ints},
			{Kind: mir.LocalVar, Name: "other", Type: ints},
			{Kind: mir.LocalTemp, Type: types.Int},
			{Kind: mir.LocalVar, Name: "w", Type: ints, Dependent: true},
			{Kind: mir.LocalVar, Name: "e", Type: types.Int, Ref: true, Dependent: true},
			{Kind: mir.LocalVar, Name: "cond", Type: types.Bool},
			{Kind: mir.LocalTemp, Type: ints, Dependent: true},
			{Kind: mir.LocalVar, Name: "late", Type: ints},
		},
		Blocks: all,
	}
	p := mir.Program{
		Types:   table,
		File:    source.New("built.cb", "package main\n"),
		Funcs:   []mir.Func{fill, keep, reads, sets, main},
		Globals: []mir.Global{{Name: "main.cfg", Type: ints}},
		Start:   []int32{},
		Main:    tMain,
	}
	return p, ints
}

// TestCheck hands the ownership checker functions that are right, and functions with
// each mistake it exists to find, and looks at the code of what it reports.
func TestCheck(t *testing.T) {
	_, ints := built([]mir.Block{})
	nums, other := mir.LocalPlace(tNums), mir.LocalPlace(tOther)
	window := func(dest int32, base mir.Place, mut bool) mir.Stmt {
		return mir.Stmt{Kind: mir.StmtAssign, Rv: mir.RvWindow, Dest: mir.LocalPlace(dest), Base: base, A: mir.Int(0), B: mir.Int(1), Mut: mut}
	}
	borrow := func(dest int32, base mir.Place, mut bool) mir.Stmt {
		return mir.Stmt{Kind: mir.StmtBorrow, Dest: mir.LocalPlace(dest), Base: base, Mut: mut}
	}
	hold := func(dest int32, base mir.Place) mir.Stmt {
		return mir.Stmt{Kind: mir.StmtBorrow, Dest: mir.LocalPlace(dest), Base: base, Flag: true}
	}
	length := func(local int32) mir.Stmt {
		return mir.Stmt{Kind: mir.StmtAssign, Rv: mir.RvLen, Dest: mir.LocalPlace(tN), A: mir.Copy(mir.LocalPlace(local), ints)}
	}
	read := func(place mir.Place) mir.Stmt {
		return mir.Stmt{Kind: mir.StmtAssign, Rv: mir.RvUse, Dest: mir.LocalPlace(tN), A: mir.Copy(place, types.Int)}
	}
	store := func(place mir.Place) mir.Stmt {
		return mir.Stmt{Kind: mir.StmtAssign, Rv: mir.RvUse, Dest: place, A: mir.Int(1)}
	}
	grow := mir.Stmt{Kind: mir.StmtAssign, Rv: mir.RvAppend, Dest: nums, A: mir.Copy(nums, ints), B: mir.Copy(other, ints)}
	give := mir.Stmt{Kind: mir.StmtAssign, Rv: mir.RvUse, Dest: other, A: mir.Move(nums, ints)}
	fresh := mir.Stmt{Kind: mir.StmtAssign, Rv: mir.RvMakeSlice, Dest: nums, A: mir.Int(1), B: mir.Int(1)}
	ends := func(locals ...int32) mir.Stmt {
		return mir.Stmt{Kind: mir.StmtEnd, Locals: locals}
	}
	one := func(stmts ...mir.Stmt) []mir.Block {
		return []mir.Block{{Stmts: stmts, Term: mir.Term{Kind: mir.TermReturn}}}
	}
	// A call that ends block 1, and goes on in block 2.
	call := func(before []mir.Stmt, fn int32, args []mir.Arg, after ...mir.Stmt) []mir.Block {
		return []mir.Block{
			{Stmts: before, Term: mir.Term{Kind: mir.TermCall, Func: fn, Args: args, Dests: []mir.Place{}, Then: 2}},
			{Stmts: after, Term: mir.Term{Kind: mir.TermReturn}},
		}
	}
	inout := func(place mir.Place) mir.Arg { return mir.Arg{Value: mir.Copy(place, ints), Pass: mir.PassInout} }
	lend := func(place mir.Place) mir.Arg { return mir.Arg{Value: mir.Copy(place, ints), Pass: mir.PassLend} }
	moved := func(place mir.Place) mir.Arg { return mir.Arg{Value: mir.Move(place, ints), Pass: mir.PassMove} }
	cond := mir.Copy(mir.LocalPlace(tCond), types.Bool)
	cases := []struct {
		name   string
		blocks []mir.Block
		want   string
	}{
		// Values: what is right.
		{"a value that is read and never moved", one(length(tNums)), ""},
		{"a value that is moved and given a new one before it is read", one(give, fresh, length(tNums)), ""},
		{"a value that is given away by a call and not used again", call([]mir.Stmt{}, tKeep, []mir.Arg{moved(nums)}), ""},
		{"a variable that is given its value before it is read", one(mir.Stmt{Kind: mir.StmtAssign, Rv: mir.RvMakeSlice, Dest: mir.LocalPlace(tLate), A: mir.Int(1), B: mir.Int(1)}, length(tLate)), ""},

		// Values: what is wrong.
		{"a value read after it moved", one(give, length(tNums)), diag.UsedAfterMove},
		{"a value read after a call took it over", call([]mir.Stmt{}, tKeep, []mir.Arg{moved(nums)}, length(tNums)), diag.UsedAfterMove},
		{"a value moved twice", call([]mir.Stmt{give}, tKeep, []mir.Arg{moved(nums)}), diag.UsedAfterMove},
		{"a value read where one way to it moved it", []mir.Block{
			{Stmts: []mir.Stmt{}, Term: mir.Term{Kind: mir.TermBranch, A: cond, Then: 2, Else: 3}},
			{Stmts: []mir.Stmt{give}, Term: mir.Term{Kind: mir.TermGoto, Then: 3}},
			{Stmts: []mir.Stmt{length(tNums)}, Term: mir.Term{Kind: mir.TermReturn}},
		}, diag.UsedAfterMove},
		{"a value moved in a loop that comes around again", []mir.Block{
			{Stmts: []mir.Stmt{give}, Term: mir.Term{Kind: mir.TermBranch, A: cond, Then: 1, Else: 2}},
			{Stmts: []mir.Stmt{}, Term: mir.Term{Kind: mir.TermReturn}},
		}, diag.UsedAfterMove},
		{"a variable read before it has a value", one(length(tLate)), diag.UsedBeforeValue},

		// Borrows: what is right.
		{"a window that is not used after the slice grows", one(window(tW, nums, false), length(tW), grow), ""},
		{"a window that is made again after the slice grows", one(window(tW, nums, false), grow, window(tW, nums, false), length(tW)), ""},
		{"a slice that is read while a window of it is in use", one(window(tW, nums, false), length(tNums), length(tW)), ""},
		{"an element written while a loop holds the slice", one(hold(tHold, nums), store(mir.IndexConst(nums, 0)), length(tHold)), ""},
		{"a slice lent for writing beside another", call([]mir.Stmt{}, tFill, []mir.Arg{inout(nums), lend(other)}), ""},
		{"a package variable lent to a function that does not name it", call([]mir.Stmt{}, tFill, []mir.Arg{inout(mir.GlobalPlace(0)), lend(other)}), ""},

		// Borrows: what is wrong.
		{"a window used after the slice grew", one(window(tW, nums, false), grow, length(tW)), diag.ChangedWhileBorrowed},
		{"a window used after the slice moved", one(window(tW, nums, false), give, length(tW)), diag.MovedWhileBorrowed},
		{"a window used after the scope of the slice", one(window(tW, nums, false), ends(tNums), length(tW)), diag.BorrowOutlives},
		{"an element read while a borrow that is written through holds one", one(borrow(tE, mir.IndexConst(nums, 0), true), store(mir.LocalPlace(tE)), read(mir.Index(nums, tCond)), read(mir.LocalPlace(tE))), diag.UsedWhileLent},
		{"a length read while a borrow that is written through holds an element", one(borrow(tE, mir.IndexConst(nums, 0), true), store(mir.LocalPlace(tE)), length(tNums), read(mir.LocalPlace(tE))), ""},
		{"a slice that grew while a loop held it", one(hold(tHold, nums), grow, length(tHold)), diag.HeldByLoop},
		{"a window used after the slice was lent for writing", call([]mir.Stmt{window(tW, nums, false)}, tFill, []mir.Arg{inout(nums), lend(other)}, length(tW)), diag.ChangedWhileBorrowed},
		{"a slice lent for writing and for reading by one call", call([]mir.Stmt{}, tFill, []mir.Arg{inout(nums), lend(nums)}), diag.OperandsOverlap},
		{"a package variable lent to a function that names it", call([]mir.Stmt{}, tSets, []mir.Arg{inout(mir.GlobalPlace(0))}), diag.LentAndNamed},
		{"a window used where one way to it grew the slice", []mir.Block{
			{Stmts: []mir.Stmt{window(tW, nums, false)}, Term: mir.Term{Kind: mir.TermBranch, A: cond, Then: 2, Else: 3}},
			{Stmts: []mir.Stmt{grow}, Term: mir.Term{Kind: mir.TermGoto, Then: 3}},
			{Stmts: []mir.Stmt{length(tW)}, Term: mir.Term{Kind: mir.TermReturn}},
		}, diag.ChangedWhileBorrowed},
	}
	for _, c := range cases {
		p, _ := built(c.blocks)
		found := Check(p)
		switch {
		case c.want == "" && len(found) > 0:
			t.Errorf("%s: the function is right, and the checker says %s: %s", c.name, found[0].Code, found[0].Message)
		case c.want != "" && len(found) == 0:
			t.Errorf("%s: the checker accepts the function, and should report %s", c.name, c.want)
		case c.want != "" && found[0].Code != c.want:
			t.Errorf("%s: the checker reports %s (%s), and should report %s", c.name, found[0].Code, found[0].Message, c.want)
		}
	}
}
