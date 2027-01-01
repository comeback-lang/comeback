package main

func widths(args ...any) int {
	sum := 0
	for i := range args {
		switch a := args[i].(type) {
		case string:
			sum += len(a)
		case int:
			sum += a & 7
		default:
			sum++
		}
	}
	return sum
}

func counted(args ...any) int { return len(args) }

func total(ns ...int) int {
	sum := 0
	for _, n := range ns {
		sum += n
	}
	return sum
}

func largest(ns ...int) int {
	most := 0
	for _, n := range ns {
		most = max(most, n)
	}
	return most
}

func lengths(parts ...string) int {
	sum := 0
	for i := range parts {
		sum += len(parts[i])
	}
	return sum
}

func words(parts ...string) int { return len(parts) }

//go:noinline
func shows(times int, name string, f func(args ...any) int) int {
	sum := 0
	for i := range times {
		sum += f(name, i, name)
	}
	return sum
}

//go:noinline
func adds(times int, f func(ns ...int) int) int {
	sum := 0
	for i := range times {
		sum += f(i, 2, 3)
	}
	return sum
}

//go:noinline
func joins(times int, name string, last string, f func(parts ...string) int) int {
	sum := 0
	for i := range times {
		sum += f(name, last, name) + i&1
	}
	return sum
}

func main() {
	hs := []func(parts ...string) int{lengths, words}
	fs := []func(args ...any) int{widths, counted}
	gs := []func(ns ...int) int{total, largest}
	name, last := "value", "last"
	for i := range 3 {
		name, last = name+last[i:], last+name[i:]
	}
	sum := 0
	for i := range 10 {
		sum += shows(5000000, "values", fs[i&1])
		sum += adds(5000000, gs[i&1])
		sum += joins(5000000, name, last, hs[i&1])
	}
	println(sum)
}
