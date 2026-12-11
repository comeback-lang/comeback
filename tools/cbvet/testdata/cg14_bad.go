package fixture

func first(m map[string]int) string {
	for k := range m { // want CG14
		return k
	}
	return ""
}

func join(m map[string]int) string {
	s := ""
	for k := range m { // want CG14
		s += k
	}
	return s
}

func floats(m map[string]float64) float64 {
	sum := 0.0
	for _, v := range m { // want CG14
		sum += v
	}
	return sum
}

func last(m map[string]int) int {
	last := 0
	for _, v := range m { // want CG14
		last = v
	}
	return last
}

func capped(m map[string]int) int {
	sum := 0
	for _, v := range m { // want CG14
		sum += v
		if v > 10 {
			break
		}
	}
	return sum
}

func numbered(m map[string]int, out map[string]int) {
	n := 0
	for k := range m { // want CG14
		n++
		out[k] = n
	}
}

func emit(m map[string]int, sink func(string)) {
	for k := range m { // want CG14
		sink(k)
	}
}

func invert(m map[string]string, out map[string]string) {
	for k, v := range m { // want CG14
		out[v] = k
	}
}

func mixed(m map[string]int) int {
	for _, v := range m { // want CG14
		if v > 1 {
			return 1
		}
		if v < 0 {
			return 2
		}
	}
	return 0
}

func flags(m map[string]int) int {
	state := 0
	for _, v := range m { // want CG14
		if v > 1 {
			state = 1
		} else {
			state = 2
		}
	}
	return state
}

func resetAndCount(m map[string]int) int {
	n := 0
	for _, v := range m { // want CG14
		if v < 0 {
			n = 0
		}
		n++
	}
	return n
}

func outer(m map[string]int) string {
	var k string
	for k = range m { // want CG14
	}
	return k
}

func slices(m map[string]int, out []int) {
	i := 0
	for _, v := range m { // want CG14
		out[i] = v
		i++
	}
}

func peek(m map[string]int, seen map[int]bool) int {
	dups := 0
	for _, v := range m { // want CG14
		if seen[v] {
			dups++
		}
		seen[v] = true
	}
	return dups
}

func racy(m map[string]int) (bool, bool) {
	small, large := false, false
	for _, v := range m { // want CG14
		if v < 0 {
			small = true
		}
		if v > 100 {
			large = true
			break
		}
	}
	return small, large
}

func either(m map[string]int) bool {
	found := false
	for _, v := range m { // want CG14
		if v < 0 {
			return true
		}
		if v > 100 {
			found = true
			break
		}
	}
	return found
}

func nested(m map[string]int) bool {
	found := false
	for _, v := range m { // want CG14
		if v < 0 {
			found = true
			if v < -10 {
				break
			}
		}
	}
	return found
}
