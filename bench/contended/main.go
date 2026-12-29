package main

func produce(n int, out chan int, done chan int) {
	for i := range n {
		out <- i
	}
	done <- 1
}

func consume(in chan int, sums chan int) {
	sum := 0
	for v := range in {
		sum += v
	}
	sums <- sum
}

func main() {
	ch, done, sums := make(chan int, 128), make(chan int), make(chan int)
	for range 8 {
		go produce(500000, ch, done)
		go consume(ch, sums)
	}
	for range 8 {
		<-done
	}
	close(ch)
	total := 0
	for range 8 {
		total += <-sums
	}
	println(total)
}
