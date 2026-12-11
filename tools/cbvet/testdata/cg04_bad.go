package fixture

import "strings"

var counter int
var names []string
var table = map[string]int{}
var buf strings.Builder

func bump() {
	counter = 1                // want CG04
	counter++                  // want CG04
	counter += 2               // want CG04
	names = append(names, "x") // want CG04
	table["a"] = 1             // want CG04
	p := &counter              // want CG04
	_ = p
	buf.WriteString("x")    // want CG04
	for counter = range 3 { // want CG04
	}
}
