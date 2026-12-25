package mir

import (
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/types"
)

// The functions of the program that `viewing` builds.
const (
	vwOf   = 0
	vwNext = 1
	vwSelf = 2
	vwMain = 3
)

// The locals of main.main in that program.
const (
	vwBox   = 0  // box
	vwOther = 1  // box
	vwOfB   = 2  // what main.of returns
	vwR     = 3  // row
	vwQ     = 4  // row
	vwPlace = 5  // a borrow of a slice
	vwSeen  = 6  // a window
	vwN     = 7  // int
	vwNextR = 8  // what main.next returns
	vwT     = 9  // row
	vwSelfR = 10 // what main.self returns
	vwOwn   = 11 // a window
)

// viewTypes are the types of the program that `viewing` builds.
type viewTypes struct {
	ints, box, key, row types.Type
}

// viewing returns a program with a view, functions that make one, move it on and lend a part
// of it, and a variable of the view that is given a second place to borrow:
//
//	type box struct { items []int; n int }
//	type row view struct { key []int; at int; two [2]int }
//
//	func main.of(b box) row from b { return row{key: b.items, at: 1} }
//	func main.next(r inout row) row from r { t := r; r.key = r.key; r.at = 2; return t }
//	func main.self(r row) []int from &r { return r.two[0:1] }
//	func main.main() {
//		var b, other box
//		r := of(b)
//		q := r
//		q.key = other.items
//		n := len(q.key)
//		t := next(&r)
//		n = len(t.key)
//		own := self(r)
//		n = len(own)
//	}
func viewing() (Program, viewTypes) {
	table := types.New()
	vt := viewTypes{ints: table.Slice(types.Int)}
	vt.box = table.Struct([]types.Field{{Name: "items", Type: vt.ints}, {Name: "n", Type: types.Int}})
	vt.key = table.Borrow(vt.ints, false, true)
	vt.row = table.ViewStruct([]types.Field{{Name: "key", Type: vt.key}, {Name: "at", Type: types.Int}, {Name: "two", Type: table.Array(types.Int, 2)}})
	put := func(to Place, from Operand) Stmt { return Stmt{Kind: StmtAssign, Rv: RvUse, Dest: to, A: from} }
	view := func(local int32) Operand { return Copy(LocalPlace(local), vt.row) }
	of := Func{
		Name:    "main.of",
		From:    []types.Source{{At: 0}},
		Params:  []int32{0},
		Results: []int32{1},
		Locals: []Local{
			{Kind: LocalParam, Name: "b", Type: vt.box, Ref: true, Dependent: true, ReadOnly: true},
			{Kind: LocalResult, Type: vt.row},
			{Kind: LocalTemp, Type: vt.row},
			{Kind: LocalTemp, Type: vt.key},
			{Kind: LocalVar, Name: "own", Type: vt.box},
		},
		Blocks: []Block{{
			Stmts: []Stmt{
				put(LocalPlace(4), Zero(vt.box)),
				put(LocalPlace(2), Zero(vt.row)),
				{Kind: StmtBorrow, Dest: LocalPlace(3), Base: Field(LocalPlace(0), 0)},
				put(Field(LocalPlace(2), 0), Copy(LocalPlace(3), vt.key)),
				put(Field(LocalPlace(2), 1), Int(1)),
				put(LocalPlace(1), view(2)),
				{Kind: StmtDrop, Base: LocalPlace(4)},
			},
			Term: Term{Kind: TermReturn},
		}},
	}
	next := Func{
		Name:    "main.next",
		From:    []types.Source{{At: 0}},
		Params:  []int32{0},
		Results: []int32{1},
		Locals: []Local{
			{Kind: LocalParam, Name: "r", Type: vt.row, Ref: true, Dependent: true},
			{Kind: LocalResult, Type: vt.row},
			{Kind: LocalVar, Name: "t", Type: vt.row},
			{Kind: LocalTemp, Type: vt.key},
			{Kind: LocalVar, Name: "own", Type: vt.box},
		},
		Blocks: []Block{{
			Stmts: []Stmt{
				put(LocalPlace(4), Zero(vt.box)),
				put(LocalPlace(2), view(0)),
				{Kind: StmtBorrow, Dest: LocalPlace(3), Base: Lent(Field(LocalPlace(0), 0))},
				put(Field(LocalPlace(0), 0), Copy(LocalPlace(3), vt.key)),
				put(Field(LocalPlace(0), 1), Int(2)),
				put(LocalPlace(1), view(2)),
				{Kind: StmtDrop, Base: LocalPlace(4)},
			},
			Term: Term{Kind: TermReturn},
		}},
	}
	self := Func{
		Name:    "main.self",
		From:    []types.Source{{At: 0, Self: true}},
		Params:  []int32{0},
		Results: []int32{1},
		Locals: []Local{
			{Kind: LocalParam, Name: "r", Type: vt.row, Ref: true, Dependent: true, ReadOnly: true},
			{Kind: LocalResult, Type: vt.key},
			{Kind: LocalTemp, Type: vt.ints, Dependent: true},
		},
		Blocks: []Block{{
			Stmts: []Stmt{
				{Kind: StmtAssign, Rv: RvWindow, Dest: LocalPlace(2), Base: Field(LocalPlace(0), 2), A: Int(0), B: Int(1)},
				{Kind: StmtBorrow, Dest: LocalPlace(1), Base: LocalPlace(2)},
			},
			Term: Term{Kind: TermReturn},
		}},
	}
	window := func(to int32, from Place) Stmt { return Stmt{Kind: StmtBorrow, Dest: LocalPlace(to), Base: Lent(from)} }
	count := func(of int32) Stmt {
		return Stmt{Kind: StmtAssign, Rv: RvLen, Dest: LocalPlace(vwN), A: Copy(LocalPlace(of), vt.ints)}
	}
	frees := []Stmt{{Kind: StmtDrop, Base: LocalPlace(vwBox)}, {Kind: StmtDrop, Base: LocalPlace(vwOther)}}
	last := []Stmt{
		{Kind: StmtHeld, Dest: LocalPlace(vwSelfR), Base: LocalPlace(vwR)},
		window(vwOwn, LocalPlace(vwSelfR)),
		count(vwOwn),
	}
	last = append(last, frees...)
	main := Func{
		Name: "main.main",
		Locals: []Local{
			{Kind: LocalVar, Name: "b", Type: vt.box},
			{Kind: LocalVar, Name: "other", Type: vt.box},
			{Kind: LocalTemp, Type: vt.row},
			{Kind: LocalVar, Name: "r", Type: vt.row},
			{Kind: LocalVar, Name: "q", Type: vt.row},
			{Kind: LocalTemp, Type: vt.key},
			{Kind: LocalTemp, Type: vt.ints, Dependent: true},
			{Kind: LocalVar, Name: "n", Type: types.Int},
			{Kind: LocalTemp, Type: vt.row},
			{Kind: LocalVar, Name: "t", Type: vt.row},
			{Kind: LocalTemp, Type: vt.key},
			{Kind: LocalTemp, Type: vt.ints, Dependent: true},
		},
		Blocks: []Block{
			{
				Stmts: []Stmt{put(LocalPlace(vwBox), Zero(vt.box)), put(LocalPlace(vwOther), Zero(vt.box))},
				Term:  Term{Kind: TermCall, Func: vwOf, Args: []Arg{{Value: Copy(LocalPlace(vwBox), vt.box), Pass: PassRef}}, Dests: []Place{LocalPlace(vwOfB)}, Then: 1, Unwind: 4},
			},
			{
				Stmts: []Stmt{
					{Kind: StmtHeld, Dest: LocalPlace(vwOfB), Base: LocalPlace(vwBox)},
					put(LocalPlace(vwR), view(vwOfB)),
					put(LocalPlace(vwQ), view(vwR)),
					{Kind: StmtBorrow, Dest: LocalPlace(vwPlace), Base: Field(LocalPlace(vwOther), 0)},
					put(Field(LocalPlace(vwQ), 0), Copy(LocalPlace(vwPlace), vt.key)),
					window(vwSeen, Field(LocalPlace(vwQ), 0)),
					count(vwSeen),
				},
				Term: Term{Kind: TermCall, Func: vwNext, Args: []Arg{{Value: view(vwR), Pass: PassInout}}, Dests: []Place{LocalPlace(vwNextR)}, Then: 2, Unwind: 4},
			},
			{
				Stmts: []Stmt{
					{Kind: StmtHeld, Dest: LocalPlace(vwNextR), Base: Lent(LocalPlace(vwR))},
					put(LocalPlace(vwT), view(vwNextR)),
					window(vwSeen, Field(LocalPlace(vwT), 0)),
					count(vwSeen),
				},
				Term: Term{Kind: TermCall, Func: vwSelf, Args: []Arg{{Value: view(vwR), Pass: PassRef}}, Dests: []Place{LocalPlace(vwSelfR)}, Then: 3, Unwind: 4},
			},
			{Stmts: last, Term: Term{Kind: TermReturn}},
			{Stmts: frees, Term: Term{Kind: TermResume}},
		},
	}
	return Program{Types: table, File: source.New("viewing.cb", ""), Funcs: []Func{of, next, self, main}, Globals: []Global{}, Start: []int32{}, Main: vwMain}, vt
}

// TestViewsHoldWhatTheyBorrow hands the verifier the program of viewing, which every pass
// takes, and then the same program with one change at a time. With the first changes it is
// still right: a view that is moved on leaves what was made of it as it was. Each of the
// others would let a view outlive or miss what it refers to, and the verifier must name it
// from MIR alone.
func TestViewsHoldWhatTheyBorrow(t *testing.T) {
	const (
		fits   = 0 // every pass takes the program
		first  = 1 // Verify is asked
		stale  = 2 // VerifyBorrows is asked
		struck = "is used after what it borrows was changed, moved or freed"
	)
	// before puts a statement in front of the one at a position of main.main.
	before := func(p *Program, block int, at int, s Stmt) {
		old := p.Funcs[vwMain].Blocks[block].Stmts
		stmts := []Stmt{}
		stmts = append(stmts, old[:at]...)
		stmts = append(stmts, s)
		stmts = append(stmts, old[at:]...)
		p.Funcs[vwMain].Blocks[block].Stmts = stmts
	}
	// changes gives a box other elements.
	changes := func(vt viewTypes, box int32) Stmt {
		return Stmt{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(box), A: Zero(vt.box)}
	}
	// step gives the field of a row that counts another value.
	step := func(row int32) Stmt {
		return Stmt{Kind: StmtAssign, Rv: RvUse, Dest: Field(LocalPlace(row), 1), A: Int(7)}
	}
	cases := []struct {
		name  string
		pass  int
		wants string
		harm  func(p *Program, vt viewTypes)
	}{
		{"the program as it is", fits, "", func(p *Program, vt viewTypes) {}},
		{"a view that is changed while one that was made of it is used", fits, "", func(p *Program, vt viewTypes) {
			before(p, 2, 2, step(vwR))
			before(p, 2, 3, Stmt{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(vwR), A: Copy(LocalPlace(vwQ), vt.row)})
		}},

		// What a view may be part of.
		{"a struct with a view in it", first, "holds a borrow", func(p *Program, vt viewTypes) {
			p.Types.Struct([]types.Field{{Name: "r", Type: vt.row}})
		}},
		{"a map of views", first, "holds a borrow", func(p *Program, vt viewTypes) {
			p.Types.Map(types.Int, vt.row)
		}},
		{"a pointer to a view", first, "holds a borrow", func(p *Program, vt viewTypes) {
			p.Types.Pointer(vt.row)
		}},
		{"a package variable that holds a view", first, "the package variable main.g holds a borrow", func(p *Program, vt viewTypes) {
			p.Globals = []Global{{Name: "main.g", Type: vt.row}}
		}},

		// What a function hands out.
		{"no parameter that is borrowed from", first, "has no parameter that it borrows from", func(p *Program, vt viewTypes) {
			p.Funcs[vwOf].From = []types.Source{}
		}},
		{"a part of the view, where the parameter is none", first, "a function returns a part of the view that it is lent, and has a copy of the view, or no view", func(p *Program, vt viewTypes) {
			p.Funcs[vwOf].From = []types.Source{{At: 0, Self: true}}
		}},
		{"a parameter that is a copy of what the caller has", first, "the parameter that `from` names is not passed as the place that the caller has", func(p *Program, vt viewTypes) {
			b := &p.Funcs[vwOf].Locals[0]
			b.Ref, b.ReadOnly = false, false
		}},
		{"a function value that borrows from a parameter which is a copy", first, "the parameter that `from` names is not passed as the place that the caller has", func(p *Program, vt viewTypes) {
			call := p.Types.Func([]types.Type{}, []types.Mode{}, []bool{}, false, p.Types.Tuple([]types.Type{}))
			p.Funcs = append(p.Funcs, Func{
				Name:    "main.size",
				From:    []types.Source{{At: 0}},
				Params:  []int32{0},
				Results: []int32{1},
				Locals:  []Local{{Kind: LocalParam, Name: "b", Type: vt.box}, {Kind: LocalResult, Type: call}},
				Blocks:  []Block{{Stmts: []Stmt{}, Term: Term{Kind: TermReturn}}},
			})
		}},
		{"a view of what a local of the function owns", stale, "the result leads to a place that _0 did not lend", func(p *Program, vt viewTypes) {
			p.Funcs[vwOf].Blocks[0].Stmts[2].Base = Field(LocalPlace(4), 0)
		}},
		{"a part of the view, where the clause names what it borrows", stale, "the result leads to a place that _0 did not lend", func(p *Program, vt viewTypes) {
			p.Funcs[vwSelf].From = []types.Source{{At: 0}}
		}},
		{"a view of the caller that is given what a local of the function owns", stale, "_0, a view of the caller, is given a borrow of a place that it does not borrow already", func(p *Program, vt viewTypes) {
			p.Funcs[vwNext].Blocks[0].Stmts[2].Base = Field(LocalPlace(4), 0)
		}},

		// What the caller makes of it.
		{"nothing says what the view borrows from", first, "nothing says what the result of main.of borrows from", func(p *Program, vt viewTypes) {
			p.Funcs[vwMain].Blocks[1].Stmts[0] = Stmt{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(vwN), A: Int(0)}
		}},
		{"another box is said to be borrowed", first, "is said to borrow from another place than the one that the call lends", func(p *Program, vt viewTypes) {
			p.Funcs[vwMain].Blocks[1].Stmts[0].Base = LocalPlace(vwOther)
		}},
		{"the view itself is said to be borrowed, and not what it borrows", first, "is said to borrow from another place than the one that the call lends", func(p *Program, vt viewTypes) {
			p.Funcs[vwMain].Blocks[2].Stmts[0].Base = LocalPlace(vwR)
		}},
		{"what the view borrows is said to be borrowed, and not the view", first, "is said to borrow from another place than the one that the call lends", func(p *Program, vt viewTypes) {
			p.Funcs[vwMain].Blocks[3].Stmts[0].Base = Lent(LocalPlace(vwR))
		}},

		// How long the source stays as it is.
		{"the box is given other elements while a view of it is used", stale, struck, func(p *Program, vt viewTypes) {
			before(p, 2, 2, changes(vt, vwBox))
		}},
		{"the box is freed while a view of it is used", stale, struck, func(p *Program, vt viewTypes) {
			before(p, 2, 2, Stmt{Kind: StmtDrop, Base: LocalPlace(vwBox)})
		}},
		{"what the view was made of is changed while the view is used, after a field was given another place", stale, struck, func(p *Program, vt viewTypes) {
			before(p, 1, 5, changes(vt, vwBox))
		}},
		{"what a field was given is changed while the view is used", stale, struck, func(p *Program, vt viewTypes) {
			before(p, 1, 5, changes(vt, vwOther))
		}},
		{"what a window of a view leads to is changed while the window is used", stale, struck, func(p *Program, vt viewTypes) {
			before(p, 1, 6, changes(vt, vwOther))
		}},
		{"a view is changed while a part of what it holds itself is used", stale, struck, func(p *Program, vt viewTypes) {
			before(p, 3, 2, Stmt{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(vwR), A: Copy(LocalPlace(vwT), vt.row)})
		}},
		{"a view is given a borrow of its own storage", stale, "_3 is given a borrow of its own storage", func(p *Program, vt viewTypes) {
			before(p, 3, 2, Stmt{Kind: StmtAssign, Rv: RvUse, Dest: Field(LocalPlace(vwR), 0), A: Copy(LocalPlace(vwSelfR), vt.key)})
		}},
	}
	for _, c := range cases {
		p, vt := viewing()
		c.harm(&p, vt)
		if c.pass == fits {
			for _, pass := range []struct {
				name string
				says []string
			}{{"Verify", Verify(p)}, {"VerifyBorrows", VerifyBorrows(p)}, {"VerifyFrees", VerifyFrees(p)}} {
				if len(pass.says) > 0 {
					t.Errorf("%s, %s: %s", c.name, pass.name, strings.Join(pass.says, "\n"))
				}
			}
			continue
		}
		says := []string{}
		if c.pass == first {
			says = append(says, Verify(p)...)
		} else {
			says = append(says, VerifyBorrows(p)...)
		}
		if !strings.Contains(strings.Join(says, "\n"), c.wants) {
			t.Errorf("%s: %q is not in what the verifier says:\n%s", c.name, c.wants, strings.Join(says, "\n"))
		}
	}
}
