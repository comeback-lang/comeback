package fixture

type item struct {
	next *item // want CG03
	vals []int
}

type ref *item // want CG03

type table struct {
	rows  []*item          // want CG03
	index map[string]*item // want CG03
	keys  map[*item]int    // want CG03
}

var current *item // want CG03

func walk(it *item) int { return len(it.vals) }
