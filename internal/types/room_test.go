package types

import "testing"

// TestRoom covers what sets a room apart from a cell: it starts empty whatever it is for, it is never
// freed by itself, and it does not hide a value that one goroutine at a time may reach. In everything
// else it is a cell.
func TestRoom(t *testing.T) {
	c := newConstraints()
	T := &c.T
	l := Layout{Pointer: 8}
	token := T.NewNamed("Token", 0)
	T.SetUnderlying(token, T.Struct([]Field{{Name: "id", Type: Int}}))
	T.AddMethod(token, Method{Name: Cleanup, Mode: ModeInout, Func: 1})
	marker := T.NewNamed("NoShare", 0)
	T.SetUnderlying(marker, NoCopy)
	T.SetNoShare(marker)
	count := T.NewNamed("Count", 0)
	T.SetUnderlying(count, T.Struct([]Field{{Name: "n", Type: T.Cell(Int)}, {Name: "_", Type: marker}}))
	open := c.param("P", T.Interface([]IMethod{}, []Type{}))

	for _, of := range []struct {
		name string
		t    Type
	}{
		{"an int", Int}, {"a string", String}, {"an owning pointer", T.Pointer(Int)}, {"a type with a cleanup method", token},
		{"a result", T.Result(Int, String)}, {"a channel", T.Chan(Int, ChanBoth)}, {"a type parameter", open},
	} {
		room, cell := T.Room(of.t), T.Cell(of.t)
		if room == cell || !T.IsRoom(room) || T.IsRoom(cell) || !T.IsCell(room) || T.CellElem(room) != of.t || T.Room(of.t) != room {
			t.Errorf("a room for %s is not one type of its own that is a cell", of.name)
		}
		if !T.HasZero(room) {
			t.Errorf("a room for %s does not start empty", of.name)
		}
		if T.NeedsDrop(room) || T.ZeroCleans(room) || T.HoldsCleanup(room) {
			t.Errorf("a room for %s is freed by itself", of.name)
		}
		if T.IsCopy(room) || T.Comparable(room) || T.Cloneable(room) || !T.HoldsCell(room) {
			t.Errorf("a room for %s is copied, compared or cloned", of.name)
		}
		if !T.Mentions(of.t) && (T.Size(room, l) != T.Size(of.t, l) || T.Align(room, l) != T.Align(of.t, l)) {
			t.Errorf("a room for %s has another layout", of.name)
		}
		held := T.Struct([]Field{{Name: "a", Type: String}, {Name: "b", Type: room}})
		if !T.NeedsDrop(held) || !T.HasZero(held) || T.HoldsCleanup(held) {
			t.Errorf("a struct with a string and a room for %s", of.name)
		}
	}
	if !T.OfOneGoroutine(T.Room(count)) || T.OfOneGoroutine(T.Cell(count)) || T.OfOneGoroutine(T.Room(Int)) {
		t.Errorf("a room hides a value that one goroutine at a time may reach, or a cell shows it")
	}
	if got := T.String(T.Room(String)); got != "unsafe.Room[string]" {
		t.Errorf("a room for a string is written %s", got)
	}
	own := T.NewNamed("Slot", 0)
	T.SetUnderlying(own, T.Room(token))
	if !T.IsRoom(own) || T.NeedsDrop(own) || T.CellElem(own) != token {
		t.Errorf("a type that is declared as a room is none")
	}
	T.AddMethod(own, Method{Name: Cleanup, Mode: ModeInout, Func: 2})
	if !T.NeedsDrop(own) || T.HasZero(own) {
		t.Errorf("a type that is declared as a room, with a cleanup method, is not freed as one")
	}
}
