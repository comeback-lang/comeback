package fixture

func total(m map[string]int) int {
	sum := 0
	for _, v := range m { // want CG14
		sum += v
	}
	for k := range m { // want CG14
		sum += len(k)
	}
	return sum
}
