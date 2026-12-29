package main

func maybe(n int) (int, bool) {
	if n < 0 {
		return 0, false
	}
	if n < 2 {
		return n, true
	}
	x, ok := maybe(n - 1)
	if !ok {
		return 0, false
	}
	y, ok := maybe(n - 2)
	if !ok {
		return 0, false
	}
	return x + y, true
}

func main() {
	v, _ := maybe(40)
	println(v)
}
