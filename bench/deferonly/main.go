package main

import "fmt"

func bump(c *int) {
	*c++
}

func work(i int, c *int) int {
	defer bump(c)
	return i & 7
}

func main() {
	c := 0
	s := 0
	for i := 0; i < 100000000; i++ {
		s += work(i, &c)
	}
	fmt.Println(c, s)
}
