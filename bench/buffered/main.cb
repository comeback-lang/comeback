package main

func produce(n int, out chan int) {
	for i := range n {
		out <- i
	}
	close(out)
}

func main() {
	ch := make(chan int, 128)
	go produce(20000000, ch)
	sum := 0
	for v := range ch {
		sum += v
	}
	println(sum)
}
