package main

type Buffer struct{ bytes []int }

func (b Buffer) End(total *int) { *total += len(b.bytes) }

//go:noinline
func work(b Buffer, total *int) {
	defer func() { b.End(total) }()
	*total += b.bytes[0]
}

func main() {
	total := 0
	for i := range 20000000 {
		work(Buffer{[]int{i & 7, 1}}, &total)
	}
	println(1, total)
}
