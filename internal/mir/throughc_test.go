package mir

import "testing"

// TestInHeader finds the name that C has for a function of a header, also where two functions of it are one symbol of
// the library.
func TestInHeader(t *testing.T) {
	through := []Spelled{
		{Name: "sum", C: "of_point", Of: "of_point"},
		{Name: "sum", C: "of_pair", Of: "of_pair"},
		{Name: "map", C: "map", Of: "map_"},
	}
	p := Program{Packages: []Package{{Name: "main"}, {Name: "lib", Through: through}}}
	for _, c := range []struct {
		pkg    int32
		name   string
		symbol string
		want   string
	}{
		{1, "example.com/app/lib%2eh.of_point", "sum", "of_point"},
		{1, "example.com/app/lib%2eh.of_pair", "sum", "of_pair"},
		{1, "example.com/app/lib%2eh.of_pair ... c.int, lib.point", "sum", "of_pair"},
		{1, "example.com/app/lib%2eh.map_", "map", "map"},
		{1, "example.com/app/lib%2eh.other", "other", ""},
		{0, "example.com/app.of_point", "sum", ""},
		{7, "example.com/app.of_point", "sum", ""},
	} {
		if got := p.InHeader(Func{Name: c.name, Pkg: c.pkg, Extern: c.symbol}); got != c.want {
			t.Errorf("InHeader(%s) = %q, want %q", c.name, got, c.want)
		}
	}
}
