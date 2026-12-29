package main

import "fmt"

func main() {
	size := 4000
	count := 0
	for y := 0; y < size; y++ {
		ci := 2.0*float64(y)/float64(size) - 1.0
		for x := 0; x < size; x++ {
			cr := 2.0*float64(x)/float64(size) - 1.5
			zr := 0.0
			zi := 0.0
			i := 0
			for ; i < 50; i++ {
				tr := zr*zr - zi*zi + cr
				zi = 2.0*zr*zi + ci
				zr = tr
				if zr*zr+zi*zi > 4.0 {
					break
				}
			}
			if i == 50 {
				count++
			}
		}
	}
	fmt.Println(count)
}
