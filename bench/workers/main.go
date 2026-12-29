package main

type Job struct {
	row  int
	size int
}

func row(j Job) int {
	count := 0
	for x := range j.size {
		cr := 3.0*float64(x)/float64(j.size) - 2.0
		ci := 2.0*float64(j.row)/float64(j.size) - 1.0
		a, b := 0.0, 0.0
		n := 0
		for n < 200 && a*a+b*b <= 4.0 {
			a, b = a*a-b*b+cr, 2.0*a*b+ci
			n++
		}
		count += n
	}
	return count
}

func work(jobs chan Job, results chan int) {
	for j := range jobs {
		results <- row(j)
	}
}

func main() {
	size := 4000
	jobs, results := make(chan Job, 64), make(chan int, 64)
	for range 12 {
		go work(jobs, results)
	}
	go func() {
		for r := range size {
			jobs <- Job{row: r, size: size}
		}
		close(jobs)
	}()
	total := 0
	for range size {
		total += <-results
	}
	println(total)
}
