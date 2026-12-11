package fixture

import (
	"fmt"
	"maps"
	"slices"
	"sort"
)

var registry = map[string]int{}
var order []string

type holder struct{ rows [][]byte }

func probes(raw []byte, m map[string]int, h *holder) []string {
	delete(registry, "a")                // want CG04
	clear(registry)                      // want CG04
	copy(order, []string{"x"})           // want CG04
	h.rows = append(h.rows, raw[0:2])    // want CG06
	keys := slices.Collect(maps.Keys(m)) // want CG14
	var unsorted []string
	for k := range m { // want CG14
		unsorted = append(unsorted, k)
	}
	var sorted []string
	for k := range m {
		sorted = append(sorted, k)
	}
	sort.Strings(sorted)
	ok := slices.Sorted(maps.Keys(m))
	var n int
	fmt.Sscanf("1", "%d", &n) // want CG13
	_ = keys
	_ = ok
	return unsorted
}

func named() (n int, err error) {
	n = 5
	err = fmt.Errorf("bad")
	return // want CG08
}
