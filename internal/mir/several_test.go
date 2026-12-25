package mir

import (
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/types"
)

// TestPlacesThatOneCallLends checks besides, bothKin and byResult: two places share nothing
// where they were reached through two results of one call, and only there. Each case names the
// calls and the results that the two were reached by.
func TestPlacesThatOneCallLends(t *testing.T) {
	cases := []struct {
		name string
		a, b reach
		want bool
	}{
		{"neither came from such a call", reach{}, reach{}, false},
		{"the two results of one call", reach{kin: []int32{7, 0}}, reach{kin: []int32{7, 1}}, true},
		{"one result twice", reach{kin: []int32{7, 0}}, reach{kin: []int32{7, 0}}, false},
		{"the results of two calls", reach{kin: []int32{7, 0}}, reach{kin: []int32{8, 1}}, false},
		{"a result and what the call was lent", reach{kin: []int32{7, 0}}, reach{}, false},
		{"what was made from two results of one call", reach{kin: []int32{7, 0, 9, 0}}, reach{kin: []int32{7, 1}}, true},
		{"what two calls made from one result", reach{kin: []int32{7, 0, 8, 0}}, reach{kin: []int32{7, 0, 9, 1}}, false},
		{"what one call made from one result", reach{kin: []int32{7, 0, 8, 0}}, reach{kin: []int32{7, 0, 8, 1}}, true},
		{"a call that lent the two in turn", reach{kin: []int32{7, 0, 8, 0}}, reach{kin: []int32{8, 1}}, false},
		{"a list that lost its end, and more than it", reach{kin: []int32{7, 0}, some: true}, reach{kin: []int32{7, 0, 8, 1}}, true},
		{"a list that lost its end, beside what it was made from", reach{kin: []int32{7, 0}, some: true}, reach{kin: []int32{7, 0}}, false},
		{"a list that lost its end, of another call", reach{kin: []int32{7, 0}, some: true}, reach{kin: []int32{9, 0}}, false},
		{"two lists that lost their ends", reach{kin: []int32{7, 0}, some: true}, reach{kin: []int32{7, 0}, some: true}, true},
	}
	for _, c := range cases {
		if besides(c.a, c.b) != c.want || besides(c.b, c.a) != c.want {
			t.Errorf("%s: %v and %v, want %v", c.name, besides(c.a, c.b), besides(c.b, c.a), c.want)
		}
	}

	// What two reaches have in common stays, and the list says that it lost the rest.
	met := bothKin(reach{kin: []int32{7, 0, 8, 1}}, reach{kin: []int32{7, 0, 9, 1}})
	if !sameNumbers(met.kin, []int32{7, 0}) || !met.some {
		t.Errorf("two reaches in common: %v, lost %v", met.kin, met.some)
	}
	if met := bothKin(reach{kin: []int32{7, 0}}, reach{kin: []int32{7, 1}}); len(met.kin) != 0 || !met.some {
		t.Errorf("two results in common: %v, lost %v", met.kin, met.some)
	}
	if met := bothKin(reach{kin: []int32{7, 0}}, reach{kin: []int32{7, 0}}); !sameNumbers(met.kin, []int32{7, 0}) || met.some {
		t.Errorf("one result twice: %v, lost %v", met.kin, met.some)
	}

	// A list that is full takes no more, and says so. What it named before is not changed by
	// what is named after it.
	r := reach{}
	for i := int32(0); i < maxKin; i++ {
		r = byResult(r, 10+i, 0)
	}
	if len(r.kin) != 2*maxKin || r.some {
		t.Errorf("a list of %d calls: %v, lost %v", maxKin, r.kin, r.some)
	}
	full := byResult(r, 99, 1)
	if !sameNumbers(full.kin, r.kin) || !full.some || r.some {
		t.Errorf("one call too many: %v, lost %v", full.kin, full.some)
	}
	one, two := byResult(reach{kin: []int32{7, 0}}, 8, 0), byResult(reach{kin: []int32{7, 0}}, 8, 1)
	if !besides(one, two) || besides(one, one) {
		t.Errorf("two results of one call that were lent one after the other are %v and %v", one.kin, two.kin)
	}
}

// The locals of main.main in the program that `parted` builds.
const (
	paXs    = 0 // []int
	paOther = 1 // []int
	paA     = 2 // the first that main.two returns
	paB     = 3 // the second
	paR     = 4 // stands for the element behind the first
	paS     = 5 // stands for the element behind the second
	paN     = 6 // int
)

// parted returns a program with a function that lends its caller two places of what it is
// lent, for writing. Which places they are is behind raw pointers, for which the author of the
// function answers:
//
//	func main.two(xs inout []int, p *int, q *int) (int, int) from xs { unsafe { return *p, *q } }
//	func main.main() {
//		var xs, other []int
//		r, s := &two(&xs, p, q)
//		r = 1
//		s = 2
//		n = r
//	}
func parted() Program {
	table := types.New()
	ints, writes, raw := table.Slice(types.Int), table.Borrow(types.Int, true, false), table.Raw(types.Int)
	two := Func{
		Name: "main.two",
		From: []types.Source{{At: 0}},
		// The whole of the function stands in an `unsafe` block.
		UnsafeBlocks: []source.Span{{Start: 1, End: 90}},
		Params:       []int32{0, 1, 2},
		Results:      []int32{3, 4},
		Locals: []Local{
			{Kind: LocalParam, Name: "xs", Type: ints, Ref: true, Dependent: true},
			{Kind: LocalParam, Name: "p", Type: raw},
			{Kind: LocalParam, Name: "q", Type: raw},
			{Kind: LocalResult, Type: writes},
			{Kind: LocalResult, Type: writes},
			{Kind: LocalTemp, Type: types.Int, Ref: true},
			{Kind: LocalTemp, Type: types.Int, Ref: true},
		},
		Blocks: []Block{{
			Stmts: []Stmt{
				{Kind: StmtAssign, Rv: RvPointee, Dest: LocalPlace(5), A: Copy(LocalPlace(1), raw), Mut: true, Span: source.Span{Start: 10, End: 12}},
				{Kind: StmtBorrow, Dest: LocalPlace(3), Base: LocalPlace(5), Mut: true},
				{Kind: StmtAssign, Rv: RvPointee, Dest: LocalPlace(6), A: Copy(LocalPlace(2), raw), Mut: true, Span: source.Span{Start: 10, End: 12}},
				{Kind: StmtBorrow, Dest: LocalPlace(4), Base: LocalPlace(6), Mut: true},
			},
			Term: Term{Kind: TermReturn},
		}},
	}
	main := Func{
		Name: "main.main",
		Locals: []Local{
			{Kind: LocalVar, Name: "xs", Type: ints},
			{Kind: LocalVar, Name: "other", Type: ints},
			{Kind: LocalTemp, Type: writes},
			{Kind: LocalTemp, Type: writes},
			{Kind: LocalVar, Name: "r", Type: types.Int, Ref: true, Dependent: true},
			{Kind: LocalVar, Name: "s", Type: types.Int, Ref: true, Dependent: true},
			{Kind: LocalVar, Name: "n", Type: types.Int},
			{Kind: LocalVar, Name: "p", Type: raw},
		},
		Blocks: []Block{
			{
				Stmts: []Stmt{
					{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(paXs), A: Zero(ints)},
					{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(paOther), A: Zero(ints)},
					{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(7), A: Zero(raw)},
				},
				Term: Term{Kind: TermCall, Func: 0, Args: []Arg{
					{Value: Copy(LocalPlace(paXs), ints), Pass: PassInout},
					{Value: Copy(LocalPlace(7), raw), Pass: PassCopy},
					{Value: Copy(LocalPlace(7), raw), Pass: PassCopy},
				}, Dests: []Place{LocalPlace(paA), LocalPlace(paB)}, Then: 1, Unwind: 2},
			},
			{
				Stmts: []Stmt{
					{Kind: StmtHeld, Dest: LocalPlace(paA), Base: LocalPlace(paXs), Mut: true},
					{Kind: StmtHeld, Dest: LocalPlace(paB), Base: LocalPlace(paXs), Mut: true},
					{Kind: StmtBorrow, Dest: LocalPlace(paR), Base: Lent(LocalPlace(paA)), Mut: true},
					{Kind: StmtBorrow, Dest: LocalPlace(paS), Base: Lent(LocalPlace(paB)), Mut: true},
					{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(paR), A: Int(1)},
					{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(paS), A: Int(2)},
					{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(paN), A: Copy(LocalPlace(paR), types.Int)},
					{Kind: StmtDrop, Base: LocalPlace(paOther)},
					{Kind: StmtDrop, Base: LocalPlace(paXs)},
				},
				Term: Term{Kind: TermReturn},
			},
			{
				Stmts: []Stmt{{Kind: StmtDrop, Base: LocalPlace(paOther)}, {Kind: StmtDrop, Base: LocalPlace(paXs)}},
				Term:  Term{Kind: TermResume},
			},
		},
	}
	return Program{Types: table, File: source.New("parted.cb", ""), Funcs: []Func{two, main}, Globals: []Global{}, Start: []int32{}, Main: 1}
}

// TestSeveralPlacesAreHeld hands the verifier the program of parted, which every pass takes:
// a write through one of the two places leaves the other as it was, and a function may return
// what is behind a raw pointer. The mistakes that follow would let a borrow outlive what it
// leads to, or would take two borrows of one place for two places.
func TestSeveralPlacesAreHeld(t *testing.T) {
	good := parted()
	for _, pass := range []struct {
		name string
		says []string
	}{{"Verify", Verify(good)}, {"VerifyBorrows", VerifyBorrows(good)}, {"VerifyFrees", VerifyFrees(good)}} {
		if len(pass.says) > 0 {
			t.Fatalf("the program as it is, %s: %s", pass.name, strings.Join(pass.says, "\n"))
		}
	}
	const struck = "is used after what it borrows was changed, moved or freed"
	cases := []struct {
		name  string
		stale bool // VerifyBorrows is asked, and not Verify
		wants string
		harm  func(p *Program)
	}{
		{"nothing says what the second result borrows from", false, "nothing says what the result of main.two borrows from", func(p *Program) {
			p.Funcs[1].Blocks[1].Stmts[1] = Stmt{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(paN), A: Int(0)}
		}},
		{"the second result is said to borrow from another place", false, "is said to borrow from another place than the one that the call lends", func(p *Program) {
			p.Funcs[1].Blocks[1].Stmts[1].Base = LocalPlace(paOther)
		}},
		{"the second result is said to add to what it holds", false, "is said to borrow from another place than the one that the call lends", func(p *Program) {
			p.Funcs[1].Blocks[1].Stmts[1].Flag = true
		}},
		{"two borrows of the first result", true, struck, func(p *Program) {
			p.Funcs[1].Blocks[1].Stmts[3].Base = Lent(LocalPlace(paA))
		}},
		{"what the call was lent is given another value", true, struck, func(p *Program) {
			p.Funcs[1].Blocks[1].Stmts[5] = Stmt{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(paXs), A: Zero(p.Funcs[1].Locals[paXs].Type), Drops: true}
		}},
		{"another variable is given another value", true, "", func(p *Program) {
			p.Funcs[1].Blocks[1].Stmts[5] = Stmt{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(paOther), A: Zero(p.Funcs[1].Locals[paXs].Type), Drops: true}
		}},
		{"the function returns a place of its own", false, "a borrow is made of the storage of", func(p *Program) {
			f := &p.Funcs[0]
			f.Locals = append(f.Locals, Local{Kind: LocalVar, Name: "own", Type: types.Int})
			f.Blocks[0].Stmts[3].Base = LocalPlace(7)
		}},
	}
	for _, c := range cases {
		p := parted()
		c.harm(&p)
		says := Verify(p)
		if c.stale {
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

// TestResultsOfOneReturnAreApart returns two places of what a function is lent and holds them
// against each other. Whoever calls the function takes from it that a write through one of its
// results leaves the others as they are, so the function has to answer for that.
func TestResultsOfOneReturnAreApart(t *testing.T) {
	const says = "the caller may write through the result _2, and the result _1 reaches the same value"
	table := types.New()
	ints := table.Slice(types.Int)
	node := table.NewNamed("Node", 0)
	table.SetUnderlying(node, table.Struct([]types.Field{{Name: "a", Type: ints}, {Name: "b", Type: ints}}))
	field := func(i int32) Place { return Place{Root: 0, Proj: []Proj{{Kind: ProjField, Field: i}}} }
	element := func(i int32) Place {
		return Place{Root: 0, Proj: []Proj{{Kind: ProjField, Field: i}, {Kind: ProjIndex, Local: -1}}}
	}
	for _, c := range []struct {
		name  string
		one   Place
		two   Place
		reads bool
		wants bool
	}{
		{"two fields", field(0), field(1), false, false},
		{"one field twice", field(0), field(0), false, true},
		{"a field and an element of it", field(0), element(0), false, true},
		{"an element and the field that it lies in", element(1), field(1), false, true},
		{"an element and another field", element(1), field(0), false, false},
		{"one field twice, for a caller who only reads", field(0), field(0), true, false},
	} {
		borrow := func(p Place) types.Type {
			if len(p.Proj) > 1 {
				return table.Borrow(types.Int, !c.reads, false)
			}
			return table.Borrow(ints, !c.reads, true)
		}
		p := Program{Types: table, File: source.New("apart.cb", ""), Globals: []Global{}, Start: []int32{}, Main: -1, Funcs: []Func{{
			Name:    "main.f",
			From:    []types.Source{{At: 0}},
			Params:  []int32{0},
			Results: []int32{1, 2},
			Locals: []Local{
				{Kind: LocalParam, Name: "n", Type: node, Ref: true, Dependent: true, ReadOnly: c.reads},
				{Kind: LocalResult, Type: borrow(c.one)},
				{Kind: LocalResult, Type: borrow(c.two)},
			},
			Blocks: []Block{{
				Stmts: []Stmt{
					{Kind: StmtBorrow, Dest: LocalPlace(1), Base: c.one, Mut: !c.reads},
					{Kind: StmtBorrow, Dest: LocalPlace(2), Base: c.two, Mut: !c.reads},
				},
				Term: Term{Kind: TermReturn},
			}},
		}}}
		text := strings.Join(VerifyBorrows(p), "\n")
		if strings.Contains(text, "the caller may write through the result") != c.wants || !c.wants && text != "" {
			t.Errorf("%s: the pass says %q, and should say it is wrong: %v, as in %q", c.name, text, c.wants, says)
		}
	}
}
