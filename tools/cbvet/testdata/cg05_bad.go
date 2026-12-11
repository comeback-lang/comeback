package fixture

func grow(xs []int, ys []int) []int {
	zs := append(xs, 1) // want CG05
	ys = append(xs, 2)  // want CG05
	_ = zs
	return append(ys, 3) // want CG05
}
