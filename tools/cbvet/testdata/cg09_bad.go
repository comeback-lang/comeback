package fixture

func find(m map[string][]int, key string) []int {
	v := m[key]
	if v == nil { // want CG09
		return nil // want CG09
	}
	var f func()
	f = nil // want CG09
	_ = f
	return v
}
