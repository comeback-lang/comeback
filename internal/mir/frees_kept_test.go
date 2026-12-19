package mir

import (
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/constant"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/types"
)

// keptWhereFreed is a function that frees an allocation alone on two ways: on one a
// `Tok`, which needs no free, was taken out of it, and on the other nothing was. With
// pointer set the allocation is that of a pointer to a `Tok`, which keeps nothing to
// free on either way. Without it, it is the box of an interface value that holds a
// struct with a slice: on the second way the slice would be lost.
func keptWhereFreed(pointer bool) Program {
	table := types.New()
	tok := table.Struct([]types.Field{{Name: "n", Type: types.Int}, {Name: "_", Type: types.NoCopy}})
	big := table.Struct([]types.Field{{Name: "xs", Type: table.Slice(types.Int)}})
	held := table.Interface([]types.IMethod{}, []types.Type{})
	if pointer {
		held = table.Pointer(tok)
	}
	const (
		a    = 0
		cond = 1
		t    = 2
		b    = 3
	)
	fill := []Stmt{
		{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(b), A: Zero(big)},
		{Kind: StmtAssign, Rv: RvInterface, Dest: LocalPlace(a), A: Move(LocalPlace(b), big)},
	}
	inside := Concrete(a, tok)
	if pointer {
		fill = []Stmt{
			{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(t), A: Zero(tok)},
			{Kind: StmtAssign, Rv: RvNew, Dest: LocalPlace(a), A: Move(LocalPlace(t), tok)},
		}
		inside = Deref(LocalPlace(a))
	}
	fill = append(fill, Stmt{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(cond), A: Const(constant.MakeBool(true), types.Bool)})
	f := Func{
		Name: "main.main",
		Locals: []Local{
			{Kind: LocalVar, Name: "a", Type: held},
			{Kind: LocalVar, Name: "cond", Type: types.Bool},
			{Kind: LocalTemp, Type: tok},
			{Kind: LocalTemp, Type: big},
		},
		Blocks: []Block{
			{Stmts: fill, Term: Term{Kind: TermBranch, A: Copy(LocalPlace(cond), types.Bool), Then: 1, Else: 2}},
			{
				Stmts: []Stmt{
					{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(t), A: Move(inside, tok)},
					{Kind: StmtDrop, Base: LocalPlace(a), Flag: true},
				},
				Term: Term{Kind: TermGoto, Then: 3},
			},
			{
				Stmts: []Stmt{{Kind: StmtDrop, Base: LocalPlace(a), Flag: true}},
				Term:  Term{Kind: TermGoto, Then: 3},
			},
			{
				Stmts: []Stmt{{Kind: StmtEnd, Locals: []int32{b, t, a}}},
				Term:  Term{Kind: TermReturn},
			},
		},
	}
	return Program{Types: table, File: source.New("probe.cb", ""), Funcs: []Func{f}, Globals: []Global{}, Start: []int32{}, Main: 0}
}

// TestAllocationFreedWithWhatNeedsNoFree checks the rule on freeing an allocation
// alone: what a pointer keeps may still be there when its type needs no free, and the
// box of an interface value is freed alone only where what it held has left it.
func TestAllocationFreedWithWhatNeedsNoFree(t *testing.T) {
	if got := VerifyFrees(keptWhereFreed(true)); len(got) != 0 {
		t.Errorf("a pointer to a struct that needs no free: %q, want no finding", got)
	}
	got := strings.Join(VerifyFrees(keptWhereFreed(false)), "\n")
	if !strings.Contains(got, "the allocation of `_0` is freed while it may still keep a value") {
		t.Errorf("an interface value freed with its value still in it: %q, want the finding on the allocation of `_0`", got)
	}
}
