package fixture

func closures() int {
	add := func(a, b int) int { return a + b } // want CG11
	n := func() int { return 1 }()             // want CG11
	return add(n, 2)
}

func maker() func() int {
	return func() int { return 3 } // want CG11
}
