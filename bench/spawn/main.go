package main

func one(i int, out chan int) {
	out <- i
}

func main() {
	total := 0
	out := make(chan int, 1000)
	for range 2000 {
		for i := range 1000 {
			go one(i, out)
		}
		for range 1000 {
			total += <-out
		}
	}
	println(total)
}
