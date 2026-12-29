package main

type Pair struct {
	a int
	b int
}

func pairs(n int) Pair {
	if n < 2 {
		return Pair{a: n, b: 1}
	}
	x, y := pairs(n-1), pairs(n-2)
	return Pair{a: x.a + y.a, b: x.b + y.b}
}

func main() {
	p := pairs(40)
	println(p.a, p.b)
}
