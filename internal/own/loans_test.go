package own

import (
	"testing"

	"github.com/comeback-lang/comeback/internal/mir"
)

// TestRelate: places are compared as they are written. Only two fields of one struct
// are apart; two elements of one slice may be one.
func TestRelate(t *testing.T) {
	x, y := mir.LocalPlace(0), mir.LocalPlace(1)
	cases := []struct {
		name string
		a    mir.Place
		b    mir.Place
		want int
	}{
		{"two variables", x, y, apart},
		{"a local and the package variable of the same number", x, mir.GlobalPlace(0), apart},
		{"a variable and itself", x, x, same},
		{"a variable and a field of it", x, mir.Field(x, 1), contains},
		{"a field and its variable", mir.Field(x, 1), x, inside},
		{"two fields", mir.Field(x, 0), mir.Field(x, 1), apart},
		{"one field twice", mir.Field(x, 1), mir.Field(x, 1), same},
		{"two elements at different constants", mir.IndexConst(x, 0), mir.IndexConst(x, 1), same},
		{"an element and the elements", mir.IndexConst(x, 3), elems(x), same},
		{"the fields of two elements", mir.Field(mir.IndexConst(x, 0), 0), mir.Field(mir.IndexConst(x, 1), 1), apart},
		{"a slice and an element of it", x, mir.Index(x, 2), contains},
		{"a field behind a pointer and another", mir.Field(mir.Deref(x), 0), mir.Field(mir.Deref(x), 1), apart},
		{"what a pointer owns and a field of it", mir.Deref(x), mir.Field(mir.Deref(x), 1), contains},
		{"the key and the value of an entry", part(x, partKey), part(x, partValue), apart},
		{"the entries and the value of one", elems(x), part(x, partValue), contains},
	}
	for _, c := range cases {
		if got := relate(c.a, c.b); got != c.want {
			t.Errorf("%s: got %d, want %d", c.name, got, c.want)
		}
	}
}

// TestConflicts: what each kind of loan forbids. A borrow for reading forbids every
// change of what overlaps it; one for writing forbids every use; the hold of a loop
// forbids a change of the place itself, and leaves its elements free.
func TestConflicts(t *testing.T) {
	x := mir.LocalPlace(0)
	field := mir.Field(x, 0)
	other := mir.Field(x, 1)
	every := []accessKind{accRead, accLend, accBorrow, accWrite, accMove, accLendMut, accBorrowMut, accFree}
	for _, how := range every {
		changes := how >= accWrite
		// A borrow of a field for reading.
		if got := conflicts(access{place: field, how: how}, loan{kind: loanShared, place: field}); got != changes {
			t.Errorf("access %d of a place that is borrowed for reading: %v", how, got)
		}
		if got := conflicts(access{place: x, how: how}, loan{kind: loanShared, place: field}); got != changes {
			t.Errorf("access %d of the whole of a place that is borrowed for reading: %v", how, got)
		}
		if conflicts(access{place: other, how: how}, loan{kind: loanShared, place: field}) {
			t.Errorf("access %d of another field than the one that is borrowed", how)
		}
		// A borrow of a field for writing.
		if !conflicts(access{place: field, how: how}, loan{kind: loanExcl, place: field}) {
			t.Errorf("access %d of a place that is borrowed for writing is allowed", how)
		}
		if !conflicts(access{place: x, how: how}, loan{kind: loanExcl, place: field}) {
			t.Errorf("access %d of the whole of a place that is borrowed for writing is allowed", how)
		}
		if conflicts(access{place: other, how: how}, loan{kind: loanExcl, place: field}) {
			t.Errorf("access %d of another field than the one that is borrowed for writing", how)
		}
		// The hold of a loop.
		if got := conflicts(access{place: x, how: how}, loan{kind: loanHold, place: x}); got != changes {
			t.Errorf("access %d of a place a loop holds: %v", how, got)
		}
		if conflicts(access{place: elems(x), how: how}, loan{kind: loanHold, place: x}) {
			t.Errorf("access %d of an element of a slice a loop holds", how)
		}
		if got := conflicts(access{place: x, how: how}, loan{kind: loanHold, place: field}); got != changes {
			t.Errorf("access %d of the struct that has the slice a loop holds: %v", how, got)
		}
	}
}

// TestTwoElements: `swap` may be given two elements of one slice, and nothing else
// that overlaps.
func TestTwoElements(t *testing.T) {
	x := mir.LocalPlace(0)
	cases := []struct {
		name string
		a    mir.Place
		b    mir.Place
		want bool
	}{
		{"two elements of a slice", mir.Index(x, 1), mir.Index(x, 2), true},
		{"one element twice", mir.IndexConst(x, 0), mir.IndexConst(x, 0), true},
		{"two elements of the slice in a field", mir.Index(mir.Field(x, 0), 1), mir.Index(mir.Field(x, 0), 2), true},
		{"elements of the slices in two fields", mir.Index(mir.Field(x, 0), 1), mir.Index(mir.Field(x, 1), 2), false},
		{"a variable and itself", x, x, false},
		{"one field twice", mir.Field(x, 0), mir.Field(x, 0), false},
		{"one field of two elements", mir.Field(mir.Index(x, 1), 0), mir.Field(mir.Index(x, 2), 0), true},
		{"two fields of two elements", mir.Field(mir.Index(x, 1), 0), mir.Field(mir.Index(x, 2), 1), false},
		{"elements of two rows", mir.Index(mir.Index(x, 1), 0), mir.Index(mir.Index(x, 2), 3), true},
		{"an element and a part of another", mir.Index(x, 1), mir.Field(mir.Index(x, 2), 0), false},
		{"a slice and an element of it", x, mir.Index(x, 1), false},
		{"elements of two slices", mir.Index(x, 1), mir.Index(mir.LocalPlace(1), 1), false},
	}
	for _, c := range cases {
		if got := twoElements(c.a, c.b); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}
