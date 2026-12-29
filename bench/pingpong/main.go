package main

func echo(in chan int, out chan int) {
	for v := range in {
		out <- v + 1
	}
	close(out)
}

func main() {
	a, b := make(chan int), make(chan int)
	go echo(a, b)
	v := 0
	for range 1000000 {
		a <- v
		v = <-b
	}
	close(a)
	println(v)
}
