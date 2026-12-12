package mir

import (
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/types"
)

// The locals of main.main in the program `lent` builds.
const (
	stNums  = 0  // []int
	stBox   = 1  // struct { items []int; n int; name string }
	stMap   = 2  // map[int]int
	stN     = 3  // int
	stW     = 4  // a window of nums
	stR     = 5  // stands for box
	stE     = 6  // stands for an int
	stW2    = 7  // another window
	stOther = 8  // []int
	stHold  = 9  // the hold of a loop over a slice
	stWalk  = 10 // the hold of a loop over m
	stValue = 11 // stands for the value of an entry of m
	stCond  = 12 // bool
	stDefer = 13 // the calls that `defer` statements put off
)

// The functions of the program `lent` builds.
const (
	stFill  = 0 // func main.fill(dst inout []int, src []int)
	stPoke  = 1 // func main.poke(b inout box)
	stReads = 2 // func main.reads(), which names main.cfg
	stSets  = 3 // func main.sets(s inout []int), which calls main.reads
	stMain  = 4
)

// lent returns a program whose main.main has the blocks it is given. The other
// functions are only called.
func lent(blocks []Block) Program {
	table := types.New()
	ints := table.Slice(types.Int)
	box := table.Struct([]types.Field{{Name: "items", Type: ints}, {Name: "n", Type: types.Int}, {Name: "name", Type: types.String}})
	counts := table.Map(types.Int, types.Int)
	back := []Block{{Stmts: []Stmt{}, Term: Term{Kind: TermReturn}}}
	fill := Func{
		Name:   "main.fill",
		Params: []int32{0, 1},
		Locals: []Local{{Kind: LocalParam, Name: "dst", Type: ints, Ref: true, Dependent: true}, {Kind: LocalParam, Name: "src", Type: ints, Dependent: true}},
		Blocks: back,
	}
	poke := Func{
		Name:   "main.poke",
		Params: []int32{0},
		Locals: []Local{{Kind: LocalParam, Name: "b", Type: box, Ref: true, Dependent: true}},
		Blocks: back,
	}
	reads := Func{
		Name:   "main.reads",
		Locals: []Local{{Kind: LocalTemp, Type: types.Int}},
		Blocks: []Block{{
			Stmts: []Stmt{{Kind: StmtAssign, Rv: RvLen, Dest: LocalPlace(0), A: Copy(GlobalPlace(0), ints)}},
			Term:  Term{Kind: TermReturn},
		}},
	}
	sets := Func{
		Name:   "main.sets",
		Params: []int32{0},
		Locals: []Local{{Kind: LocalParam, Name: "s", Type: ints, Ref: true, Dependent: true}},
		Blocks: []Block{
			{Stmts: []Stmt{}, Term: Term{Kind: TermCall, Func: stReads, Args: []Arg{}, Dests: []Place{}, Then: 1}},
			{Stmts: []Stmt{}, Term: Term{Kind: TermReturn}},
		},
	}
	main := Func{
		Name: "main.main",
		Locals: []Local{
			{Kind: LocalVar, Name: "nums", Type: ints},
			{Kind: LocalVar, Name: "box", Type: box},
			{Kind: LocalVar, Name: "m", Type: counts},
			{Kind: LocalTemp, Type: types.Int},
			{Kind: LocalVar, Name: "w", Type: ints, Dependent: true},
			{Kind: LocalVar, Name: "r", Type: box, Ref: true, Dependent: true},
			{Kind: LocalVar, Name: "e", Type: types.Int, Ref: true, Dependent: true},
			{Kind: LocalVar, Name: "w2", Type: ints, Dependent: true},
			{Kind: LocalVar, Name: "other", Type: ints},
			{Kind: LocalTemp, Type: ints, Dependent: true},
			{Kind: LocalTemp, Type: counts, Ref: true, Dependent: true},
			{Kind: LocalTemp, Type: types.Int, Ref: true, Dependent: true},
			{Kind: LocalVar, Name: "cond", Type: types.Bool},
			{Kind: LocalTemp, Type: types.Int, Dependent: true},
		},
		Blocks: blocks,
	}
	return Program{
		Types:   table,
		File:    source.New("lent.cb", ""),
		Funcs:   []Func{fill, poke, reads, sets, main},
		Globals: []Global{{Name: "main.cfg", Type: ints}},
		Start:   []int32{},
		Main:    stMain,
	}
}

// TestBorrows hands the third pass functions that are right, and functions with each
// mistake it exists to find.
func TestBorrows(t *testing.T) {
	// The type of a slice of int, as the table of `lent` numbers it.
	ints := lent([]Block{}).Funcs[stMain].Locals[stNums].Type
	nums, box, counts := LocalPlace(stNums), LocalPlace(stBox), LocalPlace(stMap)
	items, count, name := Field(box, 0), Field(box, 1), Field(box, 2)
	// What the statements below are made of.
	window := func(dest int32, base Place, mut bool) Stmt {
		return Stmt{Kind: StmtAssign, Rv: RvWindow, Dest: LocalPlace(dest), Base: base, A: Int(0), B: Int(1), Mut: mut}
	}
	borrow := func(dest int32, base Place, mut bool) Stmt {
		return Stmt{Kind: StmtBorrow, Dest: LocalPlace(dest), Base: base, Mut: mut}
	}
	hold := func(dest int32, base Place) Stmt {
		return Stmt{Kind: StmtBorrow, Dest: LocalPlace(dest), Base: base, Flag: true}
	}
	length := func(local int32) Stmt {
		return Stmt{Kind: StmtAssign, Rv: RvLen, Dest: LocalPlace(stN), A: Copy(LocalPlace(local), ints)}
	}
	read := func(place Place) Stmt {
		return Stmt{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(stN), A: Copy(place, types.Int)}
	}
	store := func(place Place) Stmt {
		return Stmt{Kind: StmtAssign, Rv: RvUse, Dest: place, A: Int(1)}
	}
	grow := Stmt{Kind: StmtAssign, Rv: RvAppend, Dest: nums, A: Copy(nums, ints), B: Copy(LocalPlace(stOther), ints)}
	insert := Stmt{Kind: StmtAssign, Rv: RvMapEntry, Dest: LocalPlace(stValue), Base: counts, A: Int(7)}
	value := func(dest int32) Stmt {
		return Stmt{Kind: StmtAssign, Rv: RvMapValue, Dest: LocalPlace(dest), Base: LocalPlace(stWalk), A: Int(0), Flag: true}
	}
	end := Stmt{Kind: StmtAssign, Rv: RvMapEnd, Dest: LocalPlace(stN), Base: LocalPlace(stWalk)}
	one := func(stmts []Stmt) []Block {
		return []Block{{Stmts: stmts, Term: Term{Kind: TermReturn}}}
	}
	call := func(stmts []Stmt, fn int32, args []Arg, after []Stmt) []Block {
		return []Block{
			{Stmts: stmts, Term: Term{Kind: TermCall, Func: fn, Args: args, Dests: []Place{}, Then: 1}},
			{Stmts: after, Term: Term{Kind: TermReturn}},
		}
	}
	inout := func(place Place, t types.Type) Arg {
		return Arg{Value: Copy(place, t), Pass: PassInout}
	}
	lend := func(place Place) Arg {
		return Arg{Value: Copy(place, ints), Pass: PassLend}
	}
	// A call of a function that is put off until main returns, and the statement that
	// runs what was put off.
	later := func(fn int32, args []Arg) Stmt {
		s := Stmt{Kind: StmtAssign, Rv: RvDefer, Dest: LocalPlace(stDefer), Func: fn, Args: []Operand{}, Passes: []PassKind{}}
		for _, arg := range args {
			s.Args = append(s.Args, arg.Value)
			s.Passes = append(s.Passes, arg.Pass)
		}
		return s
	}
	runLater := Stmt{Kind: StmtAssign, Rv: RvRunDefers, Dest: LocalPlace(stN), Args: []Operand{Copy(LocalPlace(stDefer), types.Int)}}
	stale := "is used after what it borrows was changed, moved or freed"
	cases := []struct {
		name   string
		blocks []Block
		wants  string
	}{
		// What is right.
		{"a window that is not used after the slice grows", one([]Stmt{window(stW, nums, false), length(stW), grow}), ""},
		{"a window that is made again after the slice grows", one([]Stmt{window(stW, nums, false), grow, window(stW, nums, false), length(stW)}), ""},
		{"a borrow of one field and a write to another", one([]Stmt{borrow(stE, count, false), store(name), read(LocalPlace(stE))}), ""},
		{"a write through a borrow, and the borrow it was made from", one([]Stmt{borrow(stR, box, true), borrow(stE, Field(LocalPlace(stR), 1), true), store(LocalPlace(stE)), read(Field(LocalPlace(stR), 1))}), ""},
		{"an element written while a loop holds the slice", one([]Stmt{hold(stHold, nums), store(IndexConst(nums, 0)), length(stHold)}), ""},
		{"an entry added while a loop holds the map", one([]Stmt{hold(stWalk, counts), insert, end}), ""},
		{"two elements of one slice exchanged", one([]Stmt{{Kind: StmtSwap, Dest: IndexConst(nums, 0), Base: IndexConst(nums, 1)}}), ""},
		{"a slice lent to be written beside another", call([]Stmt{}, stFill, []Arg{inout(nums, ints), lend(LocalPlace(stOther))}, []Stmt{}), ""},
		{"a slice lent to be written while a loop holds it", call([]Stmt{hold(stHold, nums)}, stFill, []Arg{inout(nums, ints), lend(LocalPlace(stOther))}, []Stmt{length(stHold)}), ""},
		{"a package variable lent to a function that does not name it", call([]Stmt{}, stFill, []Arg{inout(GlobalPlace(0), ints), lend(LocalPlace(stOther))}, []Stmt{}), ""},
		{"a borrow that ends with its scope", one([]Stmt{window(stW, nums, false), length(stW), {Kind: StmtEnd, Locals: []int32{stW, stNums}}}), ""},
		{"a deferred call that is lent a slice which stays as it is", one([]Stmt{later(stFill, []Arg{inout(nums, ints), lend(LocalPlace(stOther))}), length(stNums), runLater}), ""},
		{"a deferred call that reaches a window variable which keeps its window", one([]Stmt{window(stW, nums, true), later(stFill, []Arg{inout(LocalPlace(stW), ints), lend(LocalPlace(stOther))}), runLater}), ""},
		{"a package variable lent to a deferred call that does not name it", one([]Stmt{later(stFill, []Arg{inout(GlobalPlace(0), ints), lend(LocalPlace(stOther))}), runLater}), ""},

		// What is wrong.
		{"a window used after the slice grew", one([]Stmt{window(stW, nums, false), grow, length(stW)}), stale},
		{"a window used after the slice was freed", one([]Stmt{window(stW, nums, false), {Kind: StmtDrop, Base: nums}, length(stW)}), stale},
		{"a window used after the slice moved", one([]Stmt{window(stW, nums, false), {Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(stOther), A: Move(nums, ints)}, length(stW)}), stale},
		{"a window used after the scope of the slice", one([]Stmt{window(stW, nums, false), {Kind: StmtEnd, Locals: []int32{stNums}}, length(stW)}), stale},
		{"a borrow of a field used after the struct was assigned", one([]Stmt{borrow(stE, count, false), {Kind: StmtAssign, Rv: RvUse, Dest: box, A: Zero(types.Int)}, read(LocalPlace(stE))}), stale},
		{"a borrow used after a write through the one it was made from", one([]Stmt{borrow(stR, box, true), borrow(stE, Field(LocalPlace(stR), 1), false), store(Field(LocalPlace(stR), 1)), read(LocalPlace(stE))}), stale},
		{"a slice that grew while a loop held it", one([]Stmt{hold(stHold, nums), grow, length(stHold)}), stale},
		{"a struct lent to be written while a loop held a slice in it", call([]Stmt{hold(stHold, items)}, stPoke, []Arg{inout(box, types.Int)}, []Stmt{length(stHold)}), stale},
		{"two windows, one written and the other used", one([]Stmt{window(stW, nums, true), window(stW2, nums, true), store(IndexConst(LocalPlace(stW), 0)), length(stW2)}), stale},
		{"the value of an entry used after an entry was deleted", one([]Stmt{borrow(stWalk, counts, true), value(stValue), {Kind: StmtDelete, Base: counts, A: Int(7)}, read(LocalPlace(stValue))}), stale},
		{"the value of an entry used after an entry was added", one([]Stmt{borrow(stWalk, counts, true), value(stE), insert, read(LocalPlace(stE))}), stale},
		{"a window used after the slice was lent to be written", call([]Stmt{window(stW, nums, false)}, stFill, []Arg{inout(nums, ints), lend(LocalPlace(stOther))}, []Stmt{length(stW)}), stale},
		{"a slice lent to be written and to be read by one call", call([]Stmt{}, stFill, []Arg{inout(nums, ints), lend(nums)}, []Stmt{}), "reaches the same value"},
		{"a slice lent to be written beside a window of it", call([]Stmt{window(stW, nums, false)}, stFill, []Arg{inout(nums, ints), lend(LocalPlace(stW))}, []Stmt{}), "reaches the same value"},
		{"a place exchanged with a part of it", one([]Stmt{{Kind: StmtSwap, Dest: box, Base: items}}), "share storage"},
		{"a place exchanged with itself", one([]Stmt{{Kind: StmtSwap, Dest: nums, Base: nums}}), "share storage"},
		{"a package variable lent to a function that names it", call([]Stmt{}, stSets, []Arg{inout(GlobalPlace(0), ints)}, []Stmt{}), "names it"},
		{"a package variable lent through a borrow to a function that names it", call([]Stmt{borrow(stW, GlobalPlace(0), true)}, stSets, []Arg{inout(LocalPlace(stW), ints)}, []Stmt{}), "names it"},
		{"a slice that grew while a deferred call was lent it to read", one([]Stmt{later(stFill, []Arg{inout(LocalPlace(stOther), ints), lend(nums)}), grow, runLater}), stale},
		{"a slice that was freed before the deferred call that was lent it ran", one([]Stmt{later(stFill, []Arg{inout(LocalPlace(stOther), ints), lend(nums)}), {Kind: StmtDrop, Base: nums}, runLater}), stale},
		{"a window variable given another window while a deferred call reaches it", one([]Stmt{window(stW, nums, true), later(stFill, []Arg{inout(LocalPlace(stW), ints), lend(LocalPlace(stOther))}), window(stW, items, true), runLater}), stale},
		{"a package variable lent to a deferred call that names it", one([]Stmt{later(stSets, []Arg{inout(GlobalPlace(0), ints)}), runLater}), "names it"},
		{"a window used where one way to it grew the slice", []Block{
			{Stmts: []Stmt{window(stW, nums, false)}, Term: Term{Kind: TermBranch, A: Copy(LocalPlace(stCond), types.Bool), Then: 1, Else: 2}},
			{Stmts: []Stmt{grow}, Term: Term{Kind: TermGoto, Then: 2}},
			{Stmts: []Stmt{length(stW)}, Term: Term{Kind: TermReturn}},
		}, stale},
		{"a window used in the next turn of a loop that grew the slice", []Block{
			{Stmts: []Stmt{window(stW, nums, false)}, Term: Term{Kind: TermGoto, Then: 1}},
			{Stmts: []Stmt{length(stW)}, Term: Term{Kind: TermBranch, A: Copy(LocalPlace(stCond), types.Bool), Then: 2, Else: 3}},
			{Stmts: []Stmt{grow}, Term: Term{Kind: TermGoto, Then: 1}},
			{Stmts: []Stmt{}, Term: Term{Kind: TermReturn}},
		}, stale},
	}
	for _, c := range cases {
		problems := VerifyBorrows(lent(c.blocks))
		text := strings.Join(problems, "\n")
		switch {
		case c.wants == "" && len(problems) > 0:
			t.Errorf("%s: the function is right, and the pass says: %s", c.name, text)
		case c.wants != "" && !strings.Contains(text, c.wants):
			t.Errorf("%s: the pass says %q, and should say: %s", c.name, text, c.wants)
		}
	}
}

// TestBorrowsGiveUp checks that the pass stops following a borrow that may refer to
// more places than it keeps, and says nothing about it.
func TestBorrowsGiveUp(t *testing.T) {
	table := types.New()
	ints := table.Slice(types.Int)
	fields := []types.Field{}
	for i := 0; i <= maxReach; i++ {
		fields = append(fields, types.Field{Name: "f" + string(rune('a'+i)), Type: ints})
	}
	wide := table.Struct(fields)
	// Every block borrows another field into the one window, and all of them meet.
	blocks := []Block{{Stmts: []Stmt{}, Term: Term{Kind: TermSwitch, A: Copy(LocalPlace(2), types.Int), Targets: []int32{}}}}
	last := int32(maxReach + 2)
	for i := 0; i <= maxReach; i++ {
		blocks[0].Term.Targets = append(blocks[0].Term.Targets, int32(i+1))
		blocks = append(blocks, Block{
			Stmts: []Stmt{{Kind: StmtAssign, Rv: RvWindow, Dest: LocalPlace(1), Base: Field(LocalPlace(0), i), A: Int(0), B: Int(1)}},
			Term:  Term{Kind: TermGoto, Then: last},
		})
	}
	blocks = append(blocks, Block{
		Stmts: []Stmt{
			{Kind: StmtDrop, Base: LocalPlace(0)},
			{Kind: StmtAssign, Rv: RvLen, Dest: LocalPlace(2), A: Copy(LocalPlace(1), ints)},
		},
		Term: Term{Kind: TermReturn},
	})
	main := Func{
		Name: "main.main",
		Locals: []Local{
			{Kind: LocalVar, Name: "wide", Type: wide},
			{Kind: LocalVar, Name: "w", Type: ints, Dependent: true},
			{Kind: LocalTemp, Type: types.Int},
		},
		Blocks: blocks,
	}
	p := Program{Types: table, File: source.New("wide.cb", ""), Funcs: []Func{main}, Globals: []Global{}, Start: []int32{}}
	if problems := VerifyBorrows(p); len(problems) != 0 {
		t.Fatalf("a borrow the pass cannot follow: %q", problems)
	}
	// With one field fewer the pass follows the borrow, and finds the use.
	fewer := []int32{}
	for i := 0; i < maxReach; i++ {
		fewer = append(fewer, int32(i+1))
	}
	p.Funcs[0].Blocks[0].Term.Targets = fewer
	if problems := VerifyBorrows(p); len(problems) == 0 {
		t.Fatalf("a borrow the pass can follow: nothing found")
	}
}
