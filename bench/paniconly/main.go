package main

import "fmt"

func risky(i int) (r int) {
	defer func() {
		if recover() != nil {
			r = -1
		}
	}()
	if i%2 == 0 {
		panic("boom")
	}
	return i
}

func main() {
	p := 0
	for i := 0; i < 1000000; i++ {
		p += risky(i)
	}
	fmt.Println(p)
}
