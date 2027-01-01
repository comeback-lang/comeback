package own

import (
	"testing"

	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/types"
)

// TestWhereAValueLiesOnTheWay checks metFrom and metOn: how far a value is from what a deferred call changes, where both were
// made through one borrow. The call keeps `p.a.b.c`, where `p` is local 0; `q`, local 1, is made from a part of that.
func TestWhereAValueLiesOnTheWay(t *testing.T) {
	lent := func(p mir.Place) mir.Place {
		out := p
		out.Proj = append([]mir.Proj{}, p.Proj...)
		out.Proj = append(out.Proj, mir.Proj{Kind: mir.ProjLent})
		return out
	}
	p, q, v := mir.LocalPlace(0), mir.LocalPlace(1), mir.LocalPlace(2)
	kept := mir.Field(mir.Field(mir.Field(p, 1), 2), 3)
	ls := &loans{f: mir.Func{Locals: []mir.Local{{Ref: true, Type: types.Int}, {Ref: true, Type: types.Int}, {Type: types.Int}}}}
	for _, tc := range []struct {
		name   string
		begins mir.Place // where the borrow was made
		want   int
	}{
		{"the borrow itself", p, metAtLoan},
		{"a part on the way", mir.Field(p, 1), metAtLoan},
		{"what the call changes", kept, metInside},
		{"a part of that", mir.Field(kept, 0), metInside},
		{"a package variable", mir.GlobalPlace(0), metInside},
		{"what a view there borrows", lent(mir.Field(p, 1)), metInside},
	} {
		ls.list = []loan{{place: kept}, {place: tc.begins}}
		if got := ls.metFrom(meeting{call: 0, loan: 1}); got != tc.want {
			t.Errorf("made from %s: row %d, want %d", tc.name, got, tc.want)
		}
	}
	for _, tc := range []struct {
		name   string
		begins mir.Place // where q leads
		at     int
		place  mir.Place
		want   int
	}{
		{"the value itself", p, metAtLoan, q, metAtLoan},
		{"one step on the way", p, metAtLoan, mir.Field(q, 1), metAtLoan + 1},
		{"two steps on the way", p, metAtLoan, mir.Field(mir.Field(q, 1), 2), metAtLoan + 2},
		{"the whole way", p, metAtLoan, mir.Field(mir.Field(mir.Field(q, 1), 2), 3), metInside},
		{"another way", p, metAtLoan, mir.Field(q, 0), 0},
		{"one more step behind two", p, metAtLoan + 2, mir.Field(q, 3), metInside},
		{"another way behind two", p, metAtLoan + 2, mir.Field(q, 0), 0},
		{"the rest of the way where the loan begins further on", mir.Field(p, 1), metAtLoan, mir.Field(mir.Field(q, 2), 3), metInside},
		{"another way where the loan begins further on", mir.Field(p, 1), metAtLoan, mir.Field(q, 1), 0},
		{"a part of what the call changes", p, metInside, mir.Field(q, 0), metInside},
		{"what a view there borrows", p, metAtLoan, lent(mir.Field(q, 0)), metInside},
		{"a part of a variable that is no borrow", p, metAtLoan, mir.Field(v, 0), metInside},
	} {
		ls.list = []loan{{place: kept}, {place: tc.begins}}
		if got := ls.metOn(meeting{call: 0, loan: 1}, tc.at, tc.place); got != tc.want {
			t.Errorf("%s: row %d, want %d", tc.name, got, tc.want)
		}
	}
	if a := ls.keptAccess(loan{place: kept}); a.how != accRead {
		t.Errorf("a call that reads a place does %d with it, want %d", a.how, accRead)
	}
	if a := ls.keptAccess(loan{place: kept, mut: true}); a.how != accWrite {
		t.Errorf("a call that writes a place does %d with it, want %d", a.how, accWrite)
	}
}

// TestClashOfABorrowThatIsHandedOn checks handedWhole: the clash is that of the loan which is asked about, at the statement
// that makes the slot, and no other one of the block.
func TestClashOfABorrowThatIsHandedOn(t *testing.T) {
	lends := func(dest int32) mir.Stmt {
		return mir.Stmt{Kind: mir.StmtBorrow, Dest: mir.LocalPlace(dest), Base: mir.LocalPlace(0)}
	}
	ls := &loans{f: mir.Func{Blocks: []mir.Block{{Stmts: []mir.Stmt{lends(3), lends(4)}}}}}
	at := func(loan int32, stmt int32) clash { return clash{kind: clashLoan, loan: loan, stmt: stmt} }
	turned, other := at(7, 1), at(7, 1)
	turned.turned, other.kind = true, clashRanged
	for _, tc := range []struct {
		name  string
		found []clash
		want  int
	}{
		{"none", []clash{}, -1},
		{"the one", []clash{at(7, 1)}, 0},
		{"behind another of the same loan", []clash{at(7, 0), at(7, 1)}, 1},
		{"behind one of another loan", []clash{at(6, 1), at(7, 1)}, 1},
		{"another loan alone", []clash{at(6, 1)}, -1},
		{"another place of the same loan alone", []clash{at(7, 0)}, -1},
		{"at the end of the block", []clash{at(7, 2)}, -1},
		{"one that was told of a turn", []clash{turned}, -1},
		{"one of another kind", []clash{other}, -1},
	} {
		if got := ls.handedWhole(tc.found, 4, 7, 0); got != tc.want {
			t.Errorf("%s: %d, want %d", tc.name, got, tc.want)
		}
	}
}
