package mir

import (
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/types"
)

// named checks that the verifier finds a program wrong and says so in the words wanted.
func named(t *testing.T, p Program, want string) {
	t.Helper()
	problems := Verify(p)
	for _, problem := range problems {
		if strings.Contains(problem, want) {
			return
		}
	}
	t.Errorf("the verifier says %q, and nothing with %q", problems, want)
}

// TestEntryIsNotTakenFromItsOwnPlace: the entry of a map is written where it goes
// while the key is still needed to remove it. A key that is a part of that place would
// be overwritten first, and the wrong entry, or none, would leave the map.
func TestEntryIsNotTakenFromItsOwnPlace(t *testing.T) {
	table := types.New()
	p := table.Struct([]types.Field{{Name: "x", Type: types.Int}})
	opt := table.Optional(p)
	m := table.Map(p, p)
	for _, rv := range []RvalueKind{RvMapTake, RvMapLookup} {
		main := Func{
			Name: "main.main",
			Locals: []Local{
				{Kind: LocalTemp, Type: opt},
				{Kind: LocalTemp, Type: m},
				{Kind: LocalTemp, Type: p},
			},
			Blocks: []Block{{
				Stmts: []Stmt{
					{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(1), A: Zero(m)},
					{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(2), A: Zero(p)},
					{Kind: StmtAssign, Rv: RvBuild, Dest: LocalPlace(0), Alt: AltPresent, Args: []Operand{Copy(LocalPlace(2), p)}},
					{Kind: StmtAssign, Rv: rv, Dest: LocalPlace(0), Base: LocalPlace(1), A: Copy(LocalPlace(2), p)},
				},
				Term: Term{Kind: TermReturn},
			}},
		}
		program := Program{Types: table, File: source.New("a.cb", ""), Funcs: []Func{main}, Main: 0}
		if problems := Verify(program); len(problems) != 0 {
			t.Fatalf("the program as it is: %q", problems)
		}
		program.Funcs[0].Blocks[0].Stmts[3].A = Copy(Payload(0, AltPresent), p)
		named(t, program, "built from a part of the place it is assigned to")
	}
}

// TestResultDoesNotGoToALentPlace: a callee that is lent the local its result goes to
// has two names for one value. It could build the result as one alternative, change it
// through the parameter, and read it as the first. What the verifier knows of a plain
// local rests on the local having one name.
func TestResultDoesNotGoToALentPlace(t *testing.T) {
	table := types.New()
	u := table.Interface([]types.IMethod{}, []types.Type{types.Int, types.String})
	callee := Func{
		Name:    "main.callee",
		Params:  []int32{0},
		Results: []int32{1},
		Locals: []Local{
			{Kind: LocalParam, Name: "p", Type: u, Ref: true},
			{Kind: LocalResult, Type: u},
			{Kind: LocalTemp, Type: types.String},
			{Kind: LocalTemp, Type: types.String},
		},
		Blocks: []Block{{
			Stmts: []Stmt{
				{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(3), A: Zero(types.String)},
				{Kind: StmtAssign, Rv: RvBuild, Dest: LocalPlace(1), Alt: 1, Args: []Operand{Copy(LocalPlace(3), types.String)}},
				{Kind: StmtAssign, Rv: RvBuild, Dest: LocalPlace(0), Alt: 0, Args: []Operand{Int(1234567)}},
				{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(2), A: Copy(Payload(1, 1), types.String)},
			},
			Term: Term{Kind: TermReturn},
		}},
	}
	main := Func{
		Name: "main.main",
		Locals: []Local{
			{Kind: LocalTemp, Type: u},
			{Kind: LocalTemp, Type: u},
		},
		Blocks: []Block{
			{
				Stmts: []Stmt{{Kind: StmtAssign, Rv: RvBuild, Dest: LocalPlace(0), Alt: 0, Args: []Operand{Int(7)}}},
				Term:  Term{Kind: TermCall, Func: 0, Args: []Arg{{Value: Copy(LocalPlace(0), u), Pass: PassInout}}, Dests: []Place{LocalPlace(1)}, Then: 1},
			},
			{Stmts: []Stmt{}, Term: Term{Kind: TermReturn}},
		},
	}
	program := Program{Types: table, File: source.New("b.cb", ""), Funcs: []Func{callee, main}, Main: 1}
	if problems := Verify(program); len(problems) != 0 {
		t.Fatalf("the program as it is: %q", problems)
	}
	program.Funcs[1].Blocks[0].Term.Dests = []Place{LocalPlace(0)}
	named(t, program, "goes to a place that the call lends")
}

// TestFieldNumbersStartAtZero: a field with a negative number would be read from the
// list of fields of another struct.
func TestFieldNumbersStartAtZero(t *testing.T) {
	table := types.New()
	table.Struct([]types.Field{{Name: "s", Type: types.String}})
	s2 := table.Struct([]types.Field{{Name: "x", Type: types.Int}})
	pair := table.Tuple([]types.Type{types.String, types.Int})
	for _, whole := range []types.Type{s2, pair} {
		main := Func{
			Name: "main.main",
			Locals: []Local{
				{Kind: LocalTemp, Type: whole},
				{Kind: LocalTemp, Type: types.String},
			},
			Blocks: []Block{{
				Stmts: []Stmt{
					{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(0), A: Zero(whole)},
					{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(1), A: Copy(Field(LocalPlace(0), -1), types.String)},
				},
				Term: Term{Kind: TermReturn},
			}},
		}
		program := Program{Types: table, File: source.New("c.cb", ""), Funcs: []Func{main}, Main: 0}
		if problems := Verify(program); len(problems) == 0 {
			t.Errorf("a field with the number -1 of a %s is accepted", table.String(whole))
		}
	}
}

// TestTagTellsEveryAlternativeApart: a tag is one byte. A union of 257 members would
// give the last one the tag of the first.
func TestTagTellsEveryAlternativeApart(t *testing.T) {
	table := types.New()
	members := []types.Type{}
	for i := 0; i <= MaxAlternatives; i++ {
		members = append(members, table.Array(types.Int8, int64(i+1)))
	}
	build := func(count int, alt int) Program {
		u := table.Interface([]types.IMethod{}, members[:count])
		main := Func{
			Name: "main.main",
			Locals: []Local{
				{Kind: LocalTemp, Type: u},
				{Kind: LocalTemp, Type: members[alt]},
			},
			Blocks: []Block{{
				Stmts: []Stmt{
					{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(1), A: Zero(members[alt])},
					{Kind: StmtAssign, Rv: RvBuild, Dest: LocalPlace(0), Alt: int32(alt), Args: []Operand{Copy(LocalPlace(1), members[alt])}},
				},
				Term: Term{Kind: TermReturn},
			}},
		}
		return Program{Types: table, File: source.New("d.cb", ""), Funcs: []Func{main}, Main: 0}
	}
	if problems := Verify(build(MaxAlternatives, MaxAlternatives-1)); len(problems) != 0 {
		t.Errorf("a union of %d members: %q", MaxAlternatives, problems)
	}
	named(t, build(MaxAlternatives+1, 0), "more alternatives than a tag can tell apart")
	named(t, build(MaxAlternatives+1, MaxAlternatives), "more alternatives than a tag can tell apart")
}
