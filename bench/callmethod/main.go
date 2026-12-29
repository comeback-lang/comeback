package main

type Failed struct{ code int }

func (f Failed) Error() string { return "failed" }

type Reader interface {
	At(n int) (int, error)
}

type Steps struct{ by int }

func (s Steps) At(n int) (int, error) {
	if n < 0 {
		return 0, Failed{n}
	}
	return n * s.by, nil
}

type Fixed struct {
	value int
	limit int
}

func (f Fixed) At(n int) (int, error) {
	if n > f.limit {
		return 0, Failed{n}
	}
	return f.value, nil
}

//go:noinline
func total(times int, r Reader) int {
	sum := 0
	for i := range times {
		v, err := r.At(i & 1023)
		if err != nil {
			v = 1
		}
		sum += v
	}
	return sum
}

func main() {
	rs := []Reader{Steps{3}, Fixed{7, 1000}}
	sum := 0
	for i := range 10 {
		sum += total(20000000, rs[i&1])
	}
	println(sum)
}
