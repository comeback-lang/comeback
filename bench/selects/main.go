package main

func produce(n int, out chan int) {
	for i := range n {
		out <- i
	}
	close(out)
}

func main() {
	a, b, quit := make(chan int, 16), make(chan int, 16), make(chan int)
	go produce(3000000, a)
	go produce(3000000, b)
	sum := 0
	for a != nil || b != nil {
		select {
		case v, ok := <-a:
			if !ok {
				a = nil
				continue
			}
			sum += v
		case v, ok := <-b:
			if !ok {
				b = nil
				continue
			}
			sum += v
		case <-quit:
			println("quit")
		}
	}
	println(sum)
}
