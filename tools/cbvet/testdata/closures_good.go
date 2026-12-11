// Function literals that stay inside the function that made them.
package fixture

import "sort"

func closures(xs []int) int {
	total := 0
	add := func(n int) { total += n }
	var double = func(n int) int { return n * 2 }
	for _, x := range xs {
		add(double(x))
	}
	first := func() int { return 1 }()
	defer func() { total = 0 }()
	sort.Slice(xs, func(i, j int) bool { return xs[i] < xs[j] })
	apply(add, first)
	return total
}

func apply(f func(int), n int) { f(n) }

func pick(fallback func() int) func() int {
	return fallback
}
