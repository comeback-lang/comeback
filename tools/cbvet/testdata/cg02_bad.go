package fixture

func work() {}

func spawn() {
	go work()               // want CG02
	ch := make(chan int, 1) // want CG02
	ch <- 1                 // want CG02
	v := <-ch               // want CG02
	select {                // want CG02
	default:
	}
	_ = v
}
