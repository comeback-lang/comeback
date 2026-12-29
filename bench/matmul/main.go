package main

import "fmt"

func matgen(n int, seed float64) [][]float64 {
	tmp := seed / float64(n) / float64(n)
	a := make([][]float64, n)
	for i := 0; i < n; i++ {
		row := make([]float64, n)
		for j := 0; j < n; j++ {
			row[j] = tmp * float64(i-j) * float64(i+j)
		}
		a[i] = row
	}
	return a
}

func matmul(a [][]float64, b [][]float64) [][]float64 {
	n := len(a)
	bt := make([][]float64, n)
	for i := 0; i < n; i++ {
		row := make([]float64, n)
		for j := 0; j < n; j++ {
			row[j] = b[j][i]
		}
		bt[i] = row
	}
	c := make([][]float64, n)
	for i := 0; i < n; i++ {
		row := make([]float64, n)
		for j := 0; j < n; j++ {
			s := 0.0
			for k := 0; k < n; k++ {
				s += a[i][k] * bt[j][k]
			}
			row[j] = s
		}
		c[i] = row
	}
	return c
}

func main() {
	n := 800
	a := matgen(n, 1.0)
	b := matgen(n, 2.0)
	c := matmul(a, b)
	fmt.Println(c[n/2][n/2])
}
