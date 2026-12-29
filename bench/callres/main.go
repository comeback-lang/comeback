package main

type Failed struct{ code int }

func (f Failed) Error() string { return "failed" }

func tried(n int) (int, error) {
	if n < 0 {
		return 0, Failed{code: n}
	}
	if n < 2 {
		return n, nil
	}
	x, err := tried(n - 1)
	if err != nil {
		return 0, err
	}
	y, err := tried(n - 2)
	if err != nil {
		return 0, err
	}
	return x + y, nil
}

func main() {
	v, _ := tried(40)
	println(v)
}
