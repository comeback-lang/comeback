package main

func one(i int, start chan int, out chan int) {
	<-start
	out <- i
}

func main() {
	n := 100000
	start, out := make(chan int), make(chan int, 1000)
	for i := range n {
		go one(i, start, out)
	}
	close(start)
	total := 0
	for range n {
		total += <-out
	}
	println(total)
}
