package main

import "fmt"

func main() {
	base := "abcdefghijklmnop"
	total := 0
	for i := 0; i < 20000000; i++ {
		t := base[i%16:] + base[:i%7]
		total += len(t)
	}
	parts := []string{}
	for i := 0; i < 2000000; i++ {
		parts = append(parts, base[i%16:]+base[:i%7])
	}
	for _, p := range parts {
		total += len(p)
	}
	fmt.Println(total, len(parts))
}
