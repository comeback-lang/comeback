package intern

import "testing"

func TestIntern(t *testing.T) {
	table := New()
	a, b, a2 := table.Intern("main"), table.Intern("println"), table.Intern("main")
	if a == 0 || b == 0 || a == b || a != a2 {
		t.Fatalf("ids: main %d, println %d, main again %d", a, b, a2)
	}
	if table.Name(a) != "main" || table.Name(b) != "println" || table.Name(0) != "" || table.Name(99) != "" {
		t.Errorf("Name does not invert Intern")
	}
	if id, ok := table.Lookup("println"); !ok || id != b {
		t.Errorf("Lookup(println) = %d, %v", id, ok)
	}
	if _, ok := table.Lookup("absent"); ok {
		t.Errorf("Lookup found a string that was never interned")
	}
}
