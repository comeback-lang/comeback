package mir

import (
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/types"
)

// The locals of main.use in the program of sharers.
const (
	shThing  = int32(iota) // a parameter: a shared struct
	shGen                  // a parameter: a shared `mutating func`
	shN                    // an int
	shNums                 // a []int
	shLast                 // an int?
	shW                    // a window of a []int
	shE                    // a borrow of an int
	shAny                  // an interface value that is lent what a place holds
	shEntry                // an int? that a map is asked for
	shPair                 // a struct like the one that is shared
	shOther                // a second owner of it
	shLocals               // how many there are
)

// sharers returns a program whose main.use has the statements and the terminator it is given.
// It is lent a shared struct with the fields n, nums, last, m and p, and a shared `mutating
// func`.
func sharers(stmts []Stmt, term Term) (Program, types.Type) {
	table := types.New()
	ints, last := table.Slice(types.Int), table.Optional(types.Int)
	counts := table.Map(types.Int, types.Int)
	pair := table.Struct([]types.Field{{Name: "n", Type: types.Int}, {Name: "nums", Type: ints}, {Name: "last", Type: last}, {Name: "m", Type: counts}, {Name: "p", Type: table.Pointer(types.Int)}})
	gen := table.Mutating(table.Func([]types.Type{}, []types.Mode{}, []bool{}, false, table.Tuple([]types.Type{types.Int})))
	any := table.Interface([]types.IMethod{}, []types.Type{})
	back := Term{Kind: TermReturn}
	use := Func{
		Name:   "main.use",
		Params: []int32{shThing, shGen},
		Locals: []Local{
			{Kind: LocalParam, Name: "s", Type: table.Shared(pair)},
			{Kind: LocalParam, Name: "gen", Type: table.Shared(gen)},
			{Kind: LocalVar, Name: "n", Type: types.Int},
			{Kind: LocalVar, Name: "nums", Type: ints},
			{Kind: LocalVar, Name: "last", Type: last},
			{Kind: LocalVar, Name: "w", Type: ints, Dependent: true},
			{Kind: LocalVar, Name: "e", Type: types.Int, Ref: true, Dependent: true},
			{Kind: LocalVar, Name: "a", Type: any, Dependent: true},
			{Kind: LocalTemp, Type: last},
			{Kind: LocalVar, Name: "pair", Type: pair},
			{Kind: LocalVar, Name: "other", Type: table.Shared(pair)},
		},
		Blocks: []Block{{Stmts: stmts, Term: term}, {Stmts: []Stmt{}, Term: back}, {Stmts: []Stmt{}, Term: back}},
	}
	set := Func{
		Name:   "main.set",
		Params: []int32{0},
		Locals: []Local{{Kind: LocalParam, Name: "n", Type: types.Int, Ref: true, Dependent: true}},
		Blocks: []Block{{Stmts: []Stmt{}, Term: back}},
	}
	count := Func{
		Name:   "main.count",
		Params: []int32{0},
		Locals: []Local{{Kind: LocalParam, Name: "xs", Type: ints, Dependent: true}},
		Blocks: []Block{{Stmts: []Stmt{}, Term: back}},
	}
	main := Func{Name: "main.main", Blocks: []Block{{Stmts: []Stmt{}, Term: back}}}
	return Program{
		Types: table,
		File:  source.New("shared.cb", ""),
		Funcs: []Func{use, set, count, main},
		Start: []int32{},
		Main:  3,
	}, pair
}

// TestSharedValuesAreOnlyRead hands the verifier functions that are given a shared value. The
// first ones read what it leads to, or give it another owner, and are right. Each of the
// others writes there, lends a part to be written, moves something out or frees a part, which
// the other owners would see: the verifier must name it from MIR alone.
func TestSharedValuesAreOnlyRead(t *testing.T) {
	in := func(field int) Place { return Field(SharedIn(LocalPlace(shThing)), field) }
	const n, nums, m, p = 0, 1, 3, 4
	assign := func(dest Place, s Stmt) Stmt {
		s.Kind, s.Dest = StmtAssign, dest
		return s
	}
	probe, pair := sharers([]Stmt{}, Term{Kind: TermReturn})
	T := probe.Types
	ints := T.Field(pair, nums).Type
	counts, pointer := T.Field(pair, m).Type, T.Field(pair, p).Type
	gen := T.Elem(probe.Funcs[0].Locals[shGen].Type)
	back := Term{Kind: TermReturn}
	calls := func(callee int32, arg Arg) Term {
		return Term{Kind: TermCall, Func: callee, Args: []Arg{arg}, Dests: []Place{}, Then: 1}
	}
	written := "what a shared value leads to is written, or is lent to be written"
	moved := "a value is moved out of what a shared value leads to, which its other owners read"
	cases := []struct {
		name  string
		stmts []Stmt
		term  Term
		wants string
	}{
		{"a field that is read", []Stmt{assign(LocalPlace(shN), Stmt{Rv: RvUse, A: Copy(in(n), types.Int)})}, back, ""},
		{"the length of a slice", []Stmt{assign(LocalPlace(shN), Stmt{Rv: RvLen, A: Copy(in(nums), ints)})}, back, ""},
		{"what a pointer in it owns, read", []Stmt{assign(LocalPlace(shN), Stmt{Rv: RvUse, A: Copy(Deref(in(p)), types.Int)})}, back, ""},
		{"a field that is borrowed to be read", []Stmt{{Kind: StmtBorrow, Dest: LocalPlace(shE), Base: in(n)}}, back, ""},
		{"a window to read through", []Stmt{assign(LocalPlace(shW), Stmt{Rv: RvWindow, Base: in(nums), A: Int(0), B: Int(1)})}, back, ""},
		{"a slice that a call is lent", []Stmt{}, calls(2, Arg{Value: Copy(in(nums), ints), Pass: PassLend}), ""},
		{"a map that is asked for an entry", []Stmt{assign(LocalPlace(shEntry), Stmt{Rv: RvMapLookup, Base: in(m), A: Int(1)})}, back, ""},
		{"one more owner", []Stmt{assign(LocalPlace(shOther), Stmt{Rv: RvUse, A: Copy(LocalPlace(shThing), probe.Funcs[0].Locals[shThing].Type)})}, back, ""},
		{"a new shared value", []Stmt{assign(LocalPlace(shOther), Stmt{Rv: RvShare, A: Move(LocalPlace(shPair), pair)})}, back, ""},
		{"an owner that is given another value", []Stmt{assign(LocalPlace(shThing), Stmt{Rv: RvShare, A: Move(LocalPlace(shPair), pair)})}, back, ""},

		{"a field that is assigned", []Stmt{assign(in(n), Stmt{Rv: RvUse, A: Int(1)})}, back, written},
		{"the whole value that is assigned", []Stmt{assign(SharedIn(LocalPlace(shThing)), Stmt{Rv: RvUse, A: Move(LocalPlace(shPair), pair)})}, back, written},
		{"an element that is assigned", []Stmt{assign(IndexConst(in(nums), 0), Stmt{Rv: RvUse, A: Int(1)})}, back, written},
		{"what a pointer in it owns, assigned", []Stmt{assign(Deref(in(p)), Stmt{Rv: RvUse, A: Int(1)})}, back, written},
		{"an entry of a map that is made", []Stmt{assign(LocalPlace(shE), Stmt{Rv: RvMapEntry, Base: in(m), A: Int(1)})}, back, written},
		{"an entry that is taken out of a map", []Stmt{assign(LocalPlace(shEntry), Stmt{Rv: RvMapTake, Base: in(m), A: Int(1)})}, back, written},
		{"the value of an entry, lent to be written", []Stmt{assign(LocalPlace(shE), Stmt{Rv: RvMapValue, Base: in(m), A: Int(0), Flag: true, Mut: true})}, back, written},
		{"an entry that is removed", []Stmt{{Kind: StmtDelete, Base: in(m), A: Int(1)}}, back, written},
		{"a slice that is cleared", []Stmt{{Kind: StmtClear, Base: in(nums)}}, back, written},
		{"elements that are copied over", []Stmt{assign(LocalPlace(shN), Stmt{Rv: RvCopy, A: Copy(in(nums), ints), B: Copy(LocalPlace(shNums), ints)})}, back, written},
		{"elements that are copied into a window made for that", []Stmt{
			assign(LocalPlace(shW), Stmt{Rv: RvWindow, Base: in(nums), A: Int(1), B: Int(2), Mut: true}),
			assign(LocalPlace(shN), Stmt{Rv: RvCopy, A: Copy(LocalPlace(shW), ints), B: Copy(LocalPlace(shNums), ints)}),
		}, back, written},
		{"two places that are exchanged", []Stmt{{Kind: StmtSwap, Dest: LocalPlace(shN), Base: in(n)}}, back, written},
		{"two places that are exchanged, the other way round", []Stmt{{Kind: StmtSwap, Dest: in(n), Base: LocalPlace(shN)}}, back, written},
		{"a value that is replaced", []Stmt{assign(LocalPlace(shNums), Stmt{Rv: RvReplace, Base: in(nums), A: Zero(ints)})}, back, written},
		{"the last element, taken out", []Stmt{assign(LocalPlace(shLast), Stmt{Rv: RvPop, Base: in(nums)})}, back, written},
		{"a field that is borrowed to be written", []Stmt{{Kind: StmtBorrow, Dest: LocalPlace(shE), Base: in(n), Mut: true}}, back, written},
		{"a window to write through", []Stmt{assign(LocalPlace(shW), Stmt{Rv: RvWindow, Base: in(nums), A: Int(0), B: Int(1), Mut: true})}, back, written},
		{"an interface value that is lent a part to change it", []Stmt{assign(LocalPlace(shAny), Stmt{Rv: RvInterface, A: Copy(in(n), types.Int), Flag: true, Mut: true})}, back, written},
		{"a field that a call is lent to be written", []Stmt{}, calls(1, Arg{Value: Copy(in(n), types.Int), Pass: PassInout}), written},
		{"an entry that is looked for to be written", []Stmt{}, Term{Kind: TermFind, A: Copy(in(m), counts), X: Int(1), Mut: true, Dests: []Place{LocalPlace(shE)}, Then: 1, Else: 2}, written},
		{"a function that may change what it captured, called", []Stmt{}, Term{Kind: TermCallValue, A: Copy(SharedIn(LocalPlace(shGen)), gen), Args: []Arg{}, Dests: []Place{LocalPlace(shN)}, Then: 1}, written},
		{"a field that a call gives a value", []Stmt{}, Term{Kind: TermCallValue, A: Copy(SharedIn(LocalPlace(shGen)), gen), Args: []Arg{}, Dests: []Place{in(n)}, Then: 1}, "does not go to a plain local"},

		{"a slice that is moved out", []Stmt{assign(LocalPlace(shNums), Stmt{Rv: RvUse, A: Move(in(nums), ints)})}, back, moved},
		{"the whole value, moved out", []Stmt{assign(LocalPlace(shPair), Stmt{Rv: RvUse, A: Move(SharedIn(LocalPlace(shThing)), pair)})}, back, moved},
		{"a pointer that is given to a second owner", []Stmt{assign(LocalPlace(shOther), Stmt{Rv: RvUse, A: Move(in(p), pointer)})}, back, moved},
		{"a part that is freed", []Stmt{{Kind: StmtDrop, Base: in(nums)}}, back, "what a shared value leads to is freed apart from its owners"},

		{"a field that is written through a borrow for reading", []Stmt{
			{Kind: StmtBorrow, Dest: LocalPlace(shE), Base: in(n)},
			assign(LocalPlace(shE), Stmt{Rv: RvUse, A: Int(1)}),
		}, back, "a write through _6, which was not lent for writing"},
		{"an element that is written through a window for reading", []Stmt{
			assign(LocalPlace(shW), Stmt{Rv: RvWindow, Base: in(nums), A: Int(0), B: Int(1)}),
			assign(IndexConst(LocalPlace(shW), 0), Stmt{Rv: RvUse, A: Int(1)}),
		}, back, "a write through _5, which was not lent for writing"},

		{"a value that is copied to the heap", []Stmt{assign(LocalPlace(shOther), Stmt{Rv: RvShare, A: Copy(LocalPlace(shPair), pair)})}, back, "on the heap"},
		{"a value of another type that is shared", []Stmt{assign(LocalPlace(shOther), Stmt{Rv: RvShare, A: Move(LocalPlace(shNums), ints)})}, back, "is shared as a shared struct"},
		{"a value that goes to no shared value", []Stmt{assign(LocalPlace(shNums), Stmt{Rv: RvShare, A: Move(LocalPlace(shPair), pair)})}, back, "a value that owners share goes to a []int, which is no shared value"},
		{"the step of a pointer into a shared value", []Stmt{assign(LocalPlace(shN), Stmt{Rv: RvUse, A: Copy(Field(Deref(LocalPlace(shThing)), n), types.Int)})}, back, "a projection does not apply to shared struct"},
		{"the step of a shared value into a pointer", []Stmt{assign(LocalPlace(shN), Stmt{Rv: RvUse, A: Copy(SharedIn(in(p)), types.Int)})}, back, "a projection does not apply to *int"},
	}
	for _, c := range cases {
		p, _ := sharers(c.stmts, c.term)
		problems := Verify(p)
		text := strings.Join(problems, "\n")
		switch {
		case c.wants == "" && len(problems) > 0:
			t.Errorf("%s: the program is right, and the verifier says: %s", c.name, text)
		case c.wants != "" && !strings.Contains(text, c.wants):
			t.Errorf("%s: the verifier says %q, and should say: %s", c.name, text, c.wants)
		}
	}
}
