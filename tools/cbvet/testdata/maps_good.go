// Loops over a map whose result cannot depend on the order of iteration.
package fixture

import "strings"

type tally struct {
	total int
	seen  bool
}

func sum(m map[string]int) int {
	n := 0
	for _, v := range m {
		n += v
	}
	return n
}

func fold(m map[string]int, kinds map[int]int, out map[string]int, t *tally) {
	for k, v := range m {
		if strings.HasPrefix(k, "_") {
			continue
		}
		double := v * 2
		out[k] = double
		kinds[v%3]++
		t.total += len(k)
		t.seen = true
	}
}

func prune(m map[string]int, out map[string]int) {
	for k := range m {
		if m[k] < 0 {
			delete(out, k)
		}
	}
	for k, v := range m {
		if v == 0 {
			delete(m, k)
		}
	}
}

func anyLarge(m map[string]int) bool {
	for _, v := range m {
		if v > 100 {
			return true
		}
	}
	return false
}

func hasMain(m map[string]int) bool {
	found := false
	for k := range m {
		if k == "main" {
			found = true
			break
		}
	}
	return found
}

func size(m map[string]int) int {
	n := 0
	for range m {
		n++
	}
	return n
}
