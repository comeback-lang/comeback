package main

import "fmt"

func key(i int) int {
	return (i * 2654435761) % 4294967296
}

func main() {
	n := 4000000
	m := map[int]int{}
	for i := 0; i < n; i++ {
		m[key(i)] = i
	}
	hits := 0
	for i := 0; i < 2*n; i++ {
		if _, ok := m[key(i)]; ok {
			hits++
		}
	}
	for i := 0; i < n; i += 2 {
		delete(m, key(i))
	}
	sum := 0
	for _, v := range m {
		sum += v
	}
	fmt.Println(len(m), hits, sum)
}
