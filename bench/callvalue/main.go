package main

type Failed struct{ code int }

func (f Failed) Error() string { return "failed" }

func half(n int) (int, error) {
	if n < 0 {
		return 0, Failed{n}
	}
	return n / 2, nil
}

func double(n int) (int, error) {
	if n < 0 {
		return 0, Failed{n}
	}
	return n * 2, nil
}

//go:noinline
func each(times int, f func(n int) (int, error)) int {
	sum := 0
	for i := range times {
		v, err := f(i & 1023)
		if err == nil {
			sum += v
		}
	}
	return sum
}

func main() {
	fs := []func(n int) (int, error){half, double}
	sum := 0
	for i := range 10 {
		sum += each(20000000, fs[i&1])
	}
	println(sum)
}
