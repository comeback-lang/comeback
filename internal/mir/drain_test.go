package mir

import (
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/types"
)

// TestWhatALoopTakesOver hands the verifier programs in which a loop owns what it ranges over and gives
// one element away on each turn. The first ones are right. In each of the others something else comes to
// what the loop owns, which would read or free an element that has left it, or the loop is given
// something whose elements are not its own to give away.
func TestWhatALoopTakesOver(t *testing.T) {
	first := func(dest, base int32) Stmt {
		return Stmt{Kind: StmtAssign, Rv: RvPop, Dest: LocalPlace(dest), Base: LocalPlace(base), Flag: true}
	}
	give := func(to, from int32, typ types.Type) Stmt {
		return Stmt{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(to), A: Move(LocalPlace(from), typ)}
	}
	drop := func(local int32) Stmt { return Stmt{Kind: StmtDrop, Base: LocalPlace(local)} }
	// The locals that each program has besides those of owners.
	const (
		drained = 15 + iota // a loop owns the slice of slices in it
		entries             // the same for a map
		pair                // what the first entry of the map is: (string, []int)?
		three               // an array of slices
		array               // a loop owns the array in it
	)
	// loop builds the program of owners with a few statements at the end of its first block.
	loop := func(stmts func(p *Program, f *Func, ot ownerTypes) []Stmt) func() Program {
		return func() Program {
			p, ot := owners()
			f := &p.Funcs[1]
			slices := p.Types.Array(ot.ints, 3)
			f.Locals = append(f.Locals,
				Local{Kind: LocalTemp, Type: ot.grid, Drain: true},
				Local{Kind: LocalTemp, Type: ot.table, Drain: true},
				Local{Kind: LocalTemp, Type: p.Types.Optional(p.Types.Tuple([]types.Type{types.String, ot.ints}))},
				Local{Kind: LocalVar, Name: "three", Type: slices},
				Local{Kind: LocalTemp, Type: slices, Drain: true})
			f.Blocks[0].Stmts = append(f.Blocks[0].Stmts, stmts(&p, f, ot)...)
			return p
		}
	}
	// taken has one more statement between the loop's own.
	taken := func(s Stmt) func() Program {
		return loop(func(p *Program, f *Func, ot ownerTypes) []Stmt {
			return []Stmt{give(drained, ownGrid, ot.grid), drop(ownOpt), first(ownOpt, drained), s, drop(drained)}
		})
	}
	// of asks for a local with another shape.
	of := func(change func(p *Program, ot ownerTypes, l *Local)) func() Program {
		return loop(func(p *Program, f *Func, ot ownerTypes) []Stmt {
			change(p, ot, &f.Locals[drained])
			return []Stmt{}
		})
	}
	const other = "what a loop has taken over is used by something else than the loop"
	const own = "a loop has taken over what is no value of its own"
	const away = "whose elements it cannot give away"
	cases := []struct {
		name    string
		program func() Program
		wants   string
	}{
		{"a slice", taken(drop(ownOpt)), ""},
		{"a map", loop(func(p *Program, f *Func, ot ownerTypes) []Stmt {
			return []Stmt{give(entries, ownTable, ot.table), first(pair, entries), drop(entries)}
		}), ""},
		{"an array", loop(func(p *Program, f *Func, ot ownerTypes) []Stmt {
			typ := f.Locals[three].Type
			return []Stmt{{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(three), A: Zero(typ)}, give(array, three, typ), drop(ownOpt), first(ownOpt, array), drop(array)}
		}), ""},

		{"a slice that no loop has taken over", loop(func(p *Program, f *Func, ot ownerTypes) []Stmt {
			return []Stmt{first(ownOpt, ownGrid)}
		}), "the first element is taken out of what no loop has taken over"},
		{"an element that goes to a place of its own type", taken(first(ownA, drained)), "the first element of a [][]int is assigned to a place of type []int"},
		{"an entry of which only the value is taken", loop(func(p *Program, f *Func, ot ownerTypes) []Stmt {
			return []Stmt{give(entries, ownTable, ot.table), first(ownOpt, entries)}
		}), "is assigned to a place of type []int?"},
		{"the last element taken out as well", taken(Stmt{Kind: StmtAssign, Rv: RvPop, Dest: LocalPlace(ownOpt), Base: LocalPlace(drained)}), other},
		{"an element that is borrowed", taken(Stmt{Kind: StmtBorrow, Dest: LocalPlace(ownRef), Base: IndexConst(LocalPlace(drained), 0)}), other},
		{"its length", loop(func(p *Program, f *Func, ot ownerTypes) []Stmt {
			return []Stmt{give(drained, ownGrid, ot.grid), {Kind: StmtAssign, Rv: RvLen, Dest: LocalPlace(ownInt), A: Copy(LocalPlace(drained), ot.grid)}}
		}), other},
		{"an element that is freed by itself", taken(Stmt{Kind: StmtDrop, Base: IndexConst(LocalPlace(drained), 0)}), other},
		{"the whole given away", loop(func(p *Program, f *Func, ot ownerTypes) []Stmt {
			return []Stmt{give(drained, ownGrid, ot.grid), first(ownOpt, drained), give(ownGrid, drained, ot.grid)}
		}), other},
		{"an element written", loop(func(p *Program, f *Func, ot ownerTypes) []Stmt {
			s := give(0, ownD, ot.ints)
			s.Dest = IndexConst(LocalPlace(drained), 0)
			return []Stmt{give(drained, ownGrid, ot.grid), s}
		}), other},
		{"a variable of the program", of(func(p *Program, ot ownerTypes, l *Local) { l.Kind = LocalVar }), own},
		{"a window", of(func(p *Program, ot ownerTypes, l *Local) { l.Dependent = true }), own},
		{"a place that is lent", of(func(p *Program, ot ownerTypes, l *Local) { l.Ref = true }), own},
		{"a value without elements", of(func(p *Program, ot ownerTypes, l *Local) { l.Type = ot.box }), away},
		{"elements that are copied", of(func(p *Program, ot ownerTypes, l *Local) { l.Type = p.Types.Array(types.Int, 3) }), away},
	}
	for _, c := range cases {
		problems := Verify(c.program())
		text := strings.Join(problems, "\n")
		switch {
		case c.wants == "" && len(problems) > 0:
			t.Errorf("%s: the program is right, and the verifier says: %s", c.name, text)
		case c.wants != "" && !strings.Contains(text, c.wants):
			t.Errorf("%s: the verifier says %q, and should say: %s", c.name, text, c.wants)
		}
	}
}
