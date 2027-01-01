package mir

import (
	"testing"

	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/types"
)

// The locals of the function that `naming` makes.
const (
	nmN    = 0  // int
	nmS    = 1  // []int
	nmW    = 2  // a window of s
	nmV    = 3  // a window of s
	nmView = 4  // view struct { key []int }, which another function lent
	nmR    = 5  // stands for a place that holds such a view
	nmE    = 6  // stands for an int
	nmP    = 7  // a parameter that is such a view
	nmHeld = 8  // stands for an interface value that is a borrow
	nmDeep = 9  // a slice in nine structs, one in the other
	nmQ    = 10 // stands for a place that holds a view, as r does
	nmOwn  = 11 // a view that the function has itself
)

// naming returns the third pass over a function with the blocks it is given.
func naming(blocks []Block) *staleCheck {
	table := types.New()
	ints := table.Slice(types.Int)
	row := table.ViewStruct([]types.Field{{Name: "key", Type: table.Borrow(ints, false, true)}})
	deep := table.Struct([]types.Field{{Name: "xs", Type: ints}})
	for i := 0; i < 8; i++ {
		deep = table.Struct([]types.Field{{Name: "in", Type: deep}})
	}
	main := Func{
		Name:   "main.main",
		Params: []int32{nmP},
		Locals: []Local{
			{Kind: LocalTemp, Type: types.Int},
			{Kind: LocalVar, Name: "s", Type: ints},
			{Kind: LocalVar, Name: "w", Type: ints, Dependent: true},
			{Kind: LocalVar, Name: "v", Type: ints, Dependent: true},
			{Kind: LocalTemp, Type: row, Dependent: true},
			{Kind: LocalVar, Name: "r", Type: row, Ref: true, Dependent: true},
			{Kind: LocalVar, Name: "e", Type: types.Int, Ref: true, Dependent: true},
			{Kind: LocalParam, Name: "p", Type: row},
			{Kind: LocalVar, Name: "held", Type: ints, Ref: true, Dependent: true},
			{Kind: LocalVar, Name: "deep", Type: deep},
			{Kind: LocalVar, Name: "q", Type: row, Ref: true, Dependent: true},
			{Kind: LocalVar, Name: "own", Type: row},
		},
		Blocks: blocks,
	}
	p := Program{Types: table, File: source.New("named.cb", ""), Funcs: []Func{main}, Globals: []Global{}, Start: []int32{}}
	return newStaleCheck(p, main)
}

// TestLocalThatIsGivenAnotherValue checks anew: which statement gives a local a value whatever it had, and whether that is
// so of what the views borrow as well that the local refers to. Where the pass took a local for given anew that is not, it
// would forget what the local had.
func TestLocalThatIsGivenAnotherValue(t *testing.T) {
	c := naming([]Block{{Stmts: []Stmt{}, Term: Term{Kind: TermReturn}}})
	types := c.f.Locals
	read := func(local int32) Operand { return Copy(LocalPlace(local), types[local].Type) }
	assign := func(dest int32, rv RvalueKind) Stmt { return Stmt{Kind: StmtAssign, Rv: rv, Dest: LocalPlace(dest)} }
	whole := assign(nmV, RvUse)
	whole.A = read(nmW)
	moved := assign(nmView, RvUse)
	moved.A = Operand{Kind: OperandMove, Type: types[nmP].Type, Place: LocalPlace(nmP)}
	number := assign(nmV, RvUse)
	number.A = Zero(types[nmV].Type)
	through := assign(nmE, RvUse)
	through.A = Int(1)
	part := whole
	part.Dest = Field(LocalPlace(nmV), 0)
	param := assign(nmP, RvUse)
	param.A = read(nmView)
	inPlace := assign(nmV, RvWindow)
	inPlace.Flag = true
	for _, tc := range []struct {
		name   string
		s      Stmt
		local  int32 // or -1
		beside bool
	}{
		{"a borrow", Stmt{Kind: StmtBorrow, Dest: LocalPlace(nmR), Base: LocalPlace(nmP)}, nmR, true},
		{"what a borrow holds", Stmt{Kind: StmtHeld, Dest: LocalPlace(nmR), Base: LocalPlace(nmP)}, nmR, false},
		{"one thing more that it holds", Stmt{Kind: StmtHeld, Dest: LocalPlace(nmR), Base: LocalPlace(nmP), Flag: true}, -1, false},
		{"the value of another one", whole, nmV, true},
		{"a view that is moved", moved, nmView, true},
		{"a value that borrows nothing", number, nmV, false},
		{"a window", assign(nmV, RvWindow), nmV, true},
		{"a window that is cut where it is", inPlace, -1, false},
		{"what something else makes", assign(nmView, RvBuild), nmView, false},
		{"a slice that grows", assign(nmV, RvAppend), -1, false},
		{"what a call is put off with", assign(nmV, RvDefer), -1, false},
		{"a write through a borrow", through, -1, false},
		{"a part", part, -1, false},
		{"a parameter", param, -1, false},
		{"the end of a local", Stmt{Kind: StmtEnd, Dest: LocalPlace(nmV), Locals: []int32{nmV}}, -1, false},
	} {
		want := int32(-1)
		if tc.local >= 0 {
			want = c.number[tc.local]
		}
		if d, beside := c.anew(tc.s); d != want || beside != tc.beside {
			t.Errorf("%s: %d %v, want %d %v", tc.name, d, beside, want, tc.beside)
		}
	}
	for _, tc := range []struct {
		name string
		t    Term
		dest int32
		want bool
	}{
		{"a call", Term{Kind: TermCall, Then: 1, Unwind: 2}, nmV, true},
		{"a call of a method", Term{Kind: TermCallMethod, Then: 1, Unwind: 2}, nmV, true},
		{"a call that unwinds to where it returns", Term{Kind: TermCall, Then: 1, Unwind: 1}, nmV, false},
		{"a call that writes through a borrow", Term{Kind: TermCall, Then: 1, Unwind: 2}, nmR, false},
		{"a call that gives a parameter a value", Term{Kind: TermCall, Then: 1, Unwind: 2}, nmP, false},
		{"an entry that is looked for", Term{Kind: TermFind, Then: 1, Else: 2}, nmR, true},
		{"an entry, and the same where there is none", Term{Kind: TermFind, Then: 1, Else: 1}, nmR, false},
		{"a branch", Term{Kind: TermBranch, Then: 1, Else: 2}, nmV, false},
	} {
		if got := c.givenByCall(tc.t, LocalPlace(tc.dest)); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
}

// TestLocalsThatAreNamedLater checks named: of which locals a block or what comes after it has to know where they lead.
func TestLocalsThatAreNamedLater(t *testing.T) {
	back := Block{Stmts: []Stmt{}, Term: Term{Kind: TermReturn}}
	length := func(local int32) Stmt {
		return Stmt{Kind: StmtAssign, Rv: RvLen, Dest: LocalPlace(nmN), A: Copy(LocalPlace(local), types.Int)}
	}
	reads := func(local int32) Block {
		return Block{Stmts: []Stmt{length(local)}, Term: Term{Kind: TermReturn}}
	}
	calls := func(dest int32, then int32, unwind int32) Block {
		return Block{Stmts: []Stmt{}, Term: Term{Kind: TermCall, Args: []Arg{}, Dests: []Place{LocalPlace(dest)}, Then: then, Unwind: unwind}}
	}
	window := Stmt{Kind: StmtAssign, Rv: RvWindow, Dest: LocalPlace(nmW), Base: LocalPlace(nmS), A: Int(0), B: Int(1)}
	ends := Stmt{Kind: StmtEnd, Locals: []int32{nmW}}
	holds := Stmt{Kind: StmtHeld, Dest: LocalPlace(nmR), Base: LocalPlace(nmS)}
	lends := Stmt{Kind: StmtBorrow, Dest: LocalPlace(nmR), Base: LocalPlace(nmP)}
	for _, tc := range []struct {
		name   string
		blocks []Block
		local  int32
		own    bool // where the local leads
		beside bool // what the views borrow that it leads to
	}{
		{"read in the block", []Block{reads(nmW)}, nmW, true, false},
		{"read in the next block", []Block{{Stmts: []Stmt{}, Term: Term{Kind: TermGoto, Then: 1}}, reads(nmW)}, nmW, true, false},
		{"read by nothing", []Block{back}, nmW, false, false},
		{"given another window first", []Block{{Stmts: []Stmt{window, length(nmW)}, Term: Term{Kind: TermReturn}}}, nmW, false, false},
		{"read and then given another window", []Block{{Stmts: []Stmt{length(nmW), window}, Term: Term{Kind: TermReturn}}}, nmW, true, false},
		{"ended and nothing else", []Block{{Stmts: []Stmt{ends}, Term: Term{Kind: TermReturn}}}, nmW, false, false},
		{"ended, and read in the next block", []Block{{Stmts: []Stmt{ends}, Term: Term{Kind: TermGoto, Then: 1}}, reads(nmW)}, nmW, false, false},
		{"a borrow of a view that is read", []Block{reads(nmR)}, nmR, true, true},
		{"a borrow of a view that is made anew", []Block{{Stmts: []Stmt{lends, length(nmR)}, Term: Term{Kind: TermReturn}}}, nmR, false, false},
		{"what it holds is added to what the views borrow", []Block{{Stmts: []Stmt{holds}, Term: Term{Kind: TermReturn}}}, nmR, false, true},
		{"given by a call, read where that returns", []Block{calls(nmW, 1, 2), reads(nmW), back}, nmW, false, false},
		{"given by a call, read where that unwinds", []Block{calls(nmW, 1, 2), back, reads(nmW)}, nmW, true, false},
		{"given by a call that unwinds to where it returns", []Block{calls(nmW, 1, 1), reads(nmW)}, nmW, true, false},
		{"a view that a call gives: what such a view borrowed before counts", []Block{calls(nmView, 1, 2), back, back}, nmView, false, true},
		{"a place that a call writes through a borrow", []Block{calls(nmE, 1, 2), back, back}, nmE, true, false},
	} {
		c := naming(tc.blocks)
		d := c.number[tc.local]
		if got := c.later[0][d]; got != tc.own {
			t.Errorf("%s: named later %v, want %v", tc.name, got, tc.own)
		}
		if own := c.beside[d]; own >= 0 && c.later[0][own] != tc.beside {
			t.Errorf("%s: what lies beside it is named later %v, want %v", tc.name, c.later[0][own], tc.beside)
		} else if own < 0 && tc.beside {
			t.Errorf("%s: nothing lies beside it", tc.name)
		}
	}
}

// TestPlaceInAnInterfaceValue checks that a look into an interface value that borrows leads to the place which it was made
// from, and that one into an interface value in a place which a view borrows is a step like others.
func TestPlaceInAnInterfaceValue(t *testing.T) {
	c := naming([]Block{{Stmts: []Stmt{}, Term: Term{Kind: TermReturn}}})
	c.st = c.blank()
	look := Proj{Kind: ProjConcrete, Type: types.Int}
	found := func(local int32, steps ...Proj) []Proj {
		c.st[c.number[local]].reach = []reach{{place: LocalPlace(nmS), made: []stand{}}}
		place := LocalPlace(local)
		place.Proj = steps
		made, _, ok := c.resolve(place, []Proj{})
		if !ok || len(made) != 1 || made[0].place.Root != nmS {
			t.Fatalf("local %d: %d places, %v", local, len(made), ok)
		}
		return made[0].place.Proj
	}
	field := Field(LocalPlace(0), 0).Proj[0]
	if got := found(nmHeld, look, field); len(got) != 1 || got[0].Kind != ProjField {
		t.Errorf("into a borrow: %v, want the field alone", got)
	}
	if got := found(nmP, Lent(LocalPlace(0)).Proj[0], look, field); len(got) != 2 || got[0].Kind != ProjConcrete {
		t.Errorf("into what a view borrows: %v, want both steps", got)
	}
}

// TestWidthAndDepthOfAFunction checks that the limits are those that were measured for the function, where they are more than
// every function has.
func TestWidthAndDepthOfAFunction(t *testing.T) {
	stmts := []Stmt{}
	for i := 0; i < 9; i++ {
		stmts = append(stmts, Stmt{Kind: StmtAssign, Rv: RvWindow, Dest: LocalPlace(nmW), Base: Field(LocalPlace(nmDeep), i), A: Int(0), B: Int(1)})
	}
	again := Stmt{Kind: StmtAssign, Rv: RvWindow, Dest: LocalPlace(nmV), Base: LocalPlace(nmW), A: Int(0), B: Int(1)}
	stmts = append(stmts, again, again)
	c := naming([]Block{{Stmts: stmts, Term: Term{Kind: TermReturn}}})
	if c.width != 18 {
		t.Errorf("two windows of a window with nine places: %d, want 18", c.width)
	}
	several := func(owners int, all int) *reaches {
		b := reaches{}
		for i := 0; i < all; i++ {
			b.reach = append(b.reach, reach{place: fieldsOf(int32(min(i, owners-1)), i), made: []stand{}})
		}
		return &b
	}
	c.width = 20
	for _, tc := range []struct {
		owners, all int
		want        bool
	}{{17, 17, false}, {20, 20, true}, {17, 20, false}, {1, maxKinds*maxReach - 1, false}, {1, maxKinds * maxReach, true}} {
		if got := c.crowded(several(tc.owners, tc.all)); got != tc.want {
			t.Errorf("%d places of %d owners: too many %v, want %v", tc.all, tc.owners, got, tc.want)
		}
	}
	c.depth = 12
	if r := c.element(reach{place: fieldsOf(nmDeep, 0, 0, 0, 0, 0, 0, 0, 0, 0)}); len(r.place.Proj) != 10 {
		t.Errorf("an element behind nine steps: %d steps, want 10", len(r.place.Proj))
	}
	c.depth = 9
	if r := c.element(reach{place: fieldsOf(nmDeep, 0, 0, 0, 0, 0, 0, 0, 0, 0)}); len(r.place.Proj) != 9 {
		t.Errorf("an element behind as many steps as are followed: %d steps, want 9", len(r.place.Proj))
	}
}

// TestListThatHasABorrowAside checks tells: that a place was reached through a borrow, and nothing more, is told by a list
// that says so as well, and not by one that says where the borrow stood.
func TestListThatHasABorrowAside(t *testing.T) {
	have := reach{place: fieldsOf(0), made: withAside([]stand{}, 2)}
	with, without := reach{place: fieldsOf(0), made: withAside([]stand{now(2, 0, 0)}, 2)}, reach{place: fieldsOf(0), made: []stand{now(2, 0, 0)}}
	if !tells(&have, 0, &with) || tells(&have, 0, &without) {
		t.Errorf("told by a list that has it: %v, by one that has it not: %v", tells(&have, 0, &with), tells(&have, 0, &without))
	}
}

// TestWriteThroughABorrowMadeFromAnother checks changed: a write through `v`, which was made from `w`, makes `w` stale where
// both lead to what is written. It does not where `w` may lead nowhere, or to one of several places, since `v` may have been
// made on another way then; nor where `v` is a value with several things, of which nobody knows which one is written.
func TestWriteThroughABorrowMadeFromAnother(t *testing.T) {
	for _, tc := range []struct {
		name  string
		set   func(c *staleCheck)
		stale bool
	}{
		{"one place", func(c *staleCheck) {}, true},
		{"or none", func(c *staleCheck) { c.st[0].none = true }, false},
		{"one of two places", func(c *staleCheck) {
			c.st[0].reach = append(c.st[0].reach, reach{place: fieldsOf(nmDeep, 0), made: []stand{}})
		}, false},
		{"through a value with several things", func(c *staleCheck) { c.st[1].many = true }, false},
		{"a borrow of its own", func(c *staleCheck) { c.st[1].from, c.st[0].none = []int32{}, true }, true},
	} {
		c := ruleCheck()
		c.st[0].reach = []reach{{place: fieldsOf(ruleS), made: []stand{}}}
		c.st[1].reach = []reach{{place: fieldsOf(ruleS), made: []stand{}}}
		c.st[1].from = []int32{0}
		tc.set(c)
		c.changed(c.st[1], 1, -1)
		if got := c.st[0].stale != 0; got != tc.stale {
			t.Errorf("%s: stale %v, want %v", tc.name, got, tc.stale)
		}
	}
}

// TestWriteBesideWhatAViewBorrows checks sparedBehind: a write leaves good what the view borrows behind a borrow that a
// deferred call was given, where it is known what that is and nothing of it was changed.
func TestWriteBesideWhatAViewBorrows(t *testing.T) {
	c := naming([]Block{{Stmts: []Stmt{}, Term: Term{Kind: TermReturn}}})
	r, w := c.number[nmR], c.number[nmW]
	borrowed := []reach{{place: LocalPlace(nmS), made: []stand{}}}
	elsewhere := reaches{reach: []reach{{place: LocalPlace(nmDeep), made: []stand{}}}}
	for _, tc := range []struct {
		name    string
		held    reach
		behind  reaches
		targets reaches
		want    bool
	}{
		{"another place", reach{by: r + 1}, reaches{reach: borrowed}, elsewhere, true},
		{"what the view borrows", reach{by: r + 1}, reaches{reach: borrowed}, reaches{reach: borrowed}, false},
		{"no place that is known", reach{by: r + 1}, reaches{reach: borrowed}, reaches{}, false},
		{"a borrow that leads elsewhere by now", reach{by: r + 1, back: 1}, reaches{reach: borrowed}, elsewhere, false},
		{"no borrow", reach{}, reaches{reach: borrowed}, elsewhere, false},
		{"a borrow of no view", reach{by: w + 1}, reaches{reach: borrowed}, elsewhere, false},
		{"what was changed before", reach{by: r + 1}, reaches{reach: borrowed, stale: 1}, elsewhere, false},
		{"what the pass gave up", reach{by: r + 1}, reaches{reach: borrowed, lost: true}, elsewhere, false},
		{"what the pass does not see", reach{by: r + 1}, reaches{reach: borrowed, blind: true}, elsewhere, false},
	} {
		c.st = c.blank()
		c.st[c.beside[r]] = tc.behind
		if got := c.sparedBehind(tc.held, tc.targets); got != tc.want {
			t.Errorf("%s: left good %v, want %v", tc.name, got, tc.want)
		}
	}
}

// TestViewThatIsGivenSomethingThroughABorrow checks give: the view has what it is given, and so has every borrow by which the
// one that gives it was made, as long as that leads there still.
func TestViewThatIsGivenSomethingThroughABorrow(t *testing.T) {
	for _, tc := range []struct {
		name string
		made func(r int32) []stand
		want int
	}{
		{"made from a borrow as it stands", func(r int32) []stand { return []stand{now(r, 0, 0)} }, 1},
		{"made from a borrow that was given another place since", func(r int32) []stand { return []stand{then(r, 0, 0, 1)} }, 0},
	} {
		c := naming([]Block{{Stmts: []Stmt{}, Term: Term{Kind: TermReturn}}})
		c.st = c.blank()
		r, q, own := c.number[nmR], c.number[nmQ], c.number[nmOwn]
		c.st[r].reach = []reach{{place: LocalPlace(nmOwn), made: []stand{}}}
		c.st[q].reach = []reach{{place: LocalPlace(nmOwn), made: tc.made(r)}}
		c.st[q].from = []int32{r}
		c.give(LocalPlace(nmQ), []reach{{place: LocalPlace(nmS), made: []stand{}}}, -1, true)
		if len(c.st[own].reach) != 1 || len(c.st[c.beside[q]].reach) != 1 || len(c.st[c.beside[r]].reach) != tc.want || len(c.problems) != 0 {
			t.Errorf("%s: the view has %d places, the borrow %d, the one it was made from %d, want 1, 1 and %d: %v", tc.name,
				len(c.st[own].reach), len(c.st[c.beside[q]].reach), len(c.st[c.beside[r]].reach), tc.want, c.problems)
		}
	}
}

// TestWindowWithTheBitsOfAnother checks sameBits: what the copy refers to says that it was reached by way of the other one,
// beside what was known of it.
func TestWindowWithTheBitsOfAnother(t *testing.T) {
	c := naming([]Block{{Stmts: []Stmt{}, Term: Term{Kind: TermReturn}}})
	c.st = c.blank()
	w, v, e := c.number[nmW], c.number[nmV], c.number[nmE]
	c.st[w].reach = []reach{{place: LocalPlace(nmS), made: []stand{now(e, 0, 0)}}}
	c.sameBits(nmV, LocalPlace(nmW), w)
	if got := c.st[v]; len(got.reach) != 1 || !sameMade(got.reach[0].made, withAside([]stand{now(e, 0, 0)}, w)) || !sameNumbers(got.from, []int32{w}) {
		t.Errorf("the copy has %d places, made through %v: %v", len(got.reach), got.from, got.reach)
	}
}
