package fixture

type handler struct{ run func() int }

var global = func() int { return 0 } // want CG11

func maker() func() int {
	return func() int { return 3 } // want CG11
}

func escape() func() int {
	n := 0
	next := func() int {
		n++
		return n
	}
	return next // want CG11
}

func store(h *handler) []func() int {
	h.run = func() int { return 1 } // want CG11
	local := func() int { return 2 }
	h.run = local                // want CG11
	other := handler{run: local} // want CG11
	_ = other
	return []func() int{func() int { return 4 }} // want CG11
}
