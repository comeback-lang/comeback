package types

import "testing"

// TestForwards covers the methods that a struct has from an interface type which it embeds: in the table of
// the passes after the checker each is the function that was made for it, and none where there is no function.
func TestForwards(t *testing.T) {
	c := newConstraints()
	T := &c.T
	plain := T.Func([]Type{}, []Mode{}, []bool{}, false, c.none)
	conn := T.NewNamed("Conn", 0)
	T.SetUnderlying(conn, T.Interface([]IMethod{
		{Name: "Close", Sig: plain, Mode: ModeSink}, {Name: "Name", Sig: plain}, {Name: "Read", Sig: plain, Mode: ModeInout},
	}, []Type{}))
	client := T.NewNamed("Client", 0)
	T.SetUnderlying(client, T.Struct([]Field{{Name: "Conn", Type: conn, Embedded: true}}))

	// at returns the position of a method in the interface type, where the methods are sorted.
	at := func(name string) int {
		for i := 0; i < T.NumIMethods(conn); i++ {
			if T.IMethod(conn, i).Name == name {
				return i
			}
		}
		t.Fatalf("the interface lists no `%s`", name)
		return 0
	}
	if sel := T.Lookup(client, "Name"); sel.Kind != InterfaceSel || !sel.Promoted() || sel.Recv != conn {
		t.Errorf("the checker finds `Name` as %+v before a function is made", sel)
	}
	T.SetForward(conn, at("Read"), 5)

	// As lowering makes its table: a clone without the functions, which are then said anew.
	checked := T.Clone()
	if got := checked.Forwards(conn); len(got) != 1 || got[0] != 5 {
		t.Errorf("a clone has the functions %v, want [5]", got)
	}
	back := checked.Backend()
	if got := back.Forwards(conn); len(got) != 0 {
		t.Errorf("the table of the backend begins with the functions %v", got)
	}
	back.SetForward(conn, at("Read"), 2)
	if sel := back.Lookup(client, "Name"); sel.Kind != NotFound {
		t.Errorf("the backend finds `Name` as %+v, and no function calls it", sel)
	}
	if sel := back.Lookup(client, "Read"); sel.Kind != MethodSel || sel.Method.Func != 2 || !sel.Promoted() {
		t.Errorf("the backend finds `Read` as %+v, want function 2", sel)
	}
	if !back.LeftOut(client) {
		t.Errorf("a struct without the function of `Name` may stand in an interface value")
	}
	back.SetForward(conn, at("Name"), 1)
	if back.LeftOut(client) {
		t.Errorf("a struct with every function but that of a `sink` method may not stand in an interface value")
	}
	if got := back.Forwards(conn); len(got) != 2 || got[0] != 1 || got[1] != 2 {
		t.Errorf("the functions are %v, want those of `Name` and `Read`", got)
	}

	// Function 0 is given up, and then function 1 as well.
	kept := back.Renumbered([]int32{-1, 0, 1})
	if got := kept.Forwards(conn); len(got) != 2 || got[0] != 0 || got[1] != 1 || kept.LeftOut(client) {
		t.Errorf("the functions have the numbers %v in the smaller program, want [0 1]", got)
	}
	if fewer := back.Renumbered([]int32{-1, -1, 0}); !fewer.LeftOut(client) {
		t.Errorf("a struct may stand in an interface value though the function of `Name` was given up")
	}
}
