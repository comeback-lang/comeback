package emit_test

import (
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/emit"
)

// borrowedText has a constructor for each class of source that a function value may
// borrow from, by the name of the class.
const borrowedText = `package main

import "unsafe"

type Seq mutating func(yield func(int) bool)

type Bag struct {
	items [][]int
	n     int
}

type Counted struct {
	hits  unsafe.Cell[int]
	items []int
}

type Sized interface {
	Size() int
}

func (b Bag) Size() int { return len(b.items) }

func OfSlice(xs [][]int) Seq from xs {
	return func(yield func(int) bool) {
		yield(len(xs))
	}
}

func OfMap(m map[string]int) Seq from m {
	return func(yield func(int) bool) {
		yield(len(m))
	}
}

func OfStruct(b Bag) Seq from b {
	return func(yield func(int) bool) {
		yield(b.Size())
	}
}

func OfField(b Bag) Seq from b {
	return func(yield func(int) bool) {
		yield(len(b.items))
	}
}

func OfInterface(s Sized) Seq from s {
	return func(yield func(int) bool) {
		yield(s.Size())
	}
}

func OfCell(c Counted) Seq from c {
	return func(yield func(int) bool) {
		p := unsafe.CellData(&c.hits)
		unsafe {
			*p = *p + 1
			yield(*p + len(c.items))
		}
	}
}

func OfWritten(b inout Bag) Seq from b {
	return func(yield func(int) bool) {
		b.n++
		yield(b.n)
	}
}

func OfBoth(b Bag, own sink []int, k int) Seq from b {
	return func(yield func(int) bool) {
		yield(len(b.items) + len(own) + k)
	}
}

func show(seq Seq) {
	for v := range seq {
		println(v)
	}
}

func main() {
	b := Bag{items: [][]int{{1}, {2}}, n: 7}
	c := Counted{items: []int{1, 2, 3}}
	m := map[string]int{"a": 1}
	show(OfSlice(b.items))
	show(OfMap(m))
	show(OfStruct(b))
	show(OfField(b))
	var s Sized = Bag{items: [][]int{{1}}}
	show(OfInterface(s))
	show(OfCell(c))
	show(OfCell(c))
	show(OfWritten(&b))
	show(OfBoth(b, []int{1, 2, 3}, 4))
	println(b.n)
}
`

// TestEnvironmentHoldsWhatTheFunctionAroundHolds: a function value that borrows owns
// its environment and nothing of its source. The environment holds the bits of a
// source that the constructor has by its bits, and frees nothing through them; it
// holds the address of the caller's place where the constructor has that, for a source
// lent for writing and for one that holds a cell. What the function value was given is
// its own, beside the source, and is freed with the environment.
func TestEnvironmentHoldsWhatTheFunctionAroundHolds(t *testing.T) {
	ir := emitText(t, "borrowed.cb", borrowedText, emit.Options{})
	body := func(name string) string {
		start := strings.Index(ir, "define internal void @"+name+"(")
		if start < 0 {
			t.Fatalf("the IR has no function %s", name)
		}
		return ir[start : start+strings.Index(ir[start:], "\n}\n")]
	}
	cases := []struct {
		name string
		// env is the type of the environment: the count of uses, then the captures.
		env string
		// addresses is how many captures the environment holds by the address of
		// the caller's place: the entry loads each and passes it on.
		addresses int
		// frees is how many captures the environment frees.
		frees int
	}{
		{"OfSlice", "{ ptr, { ptr, i64, i64 } }", 0, 0},
		{"OfMap", "{ ptr, ptr }", 0, 0},
		{"OfStruct", "{ ptr, { { ptr, i64, i64 }, i64 } }", 0, 0},
		{"OfField", "{ ptr, { ptr, i64, i64 } }", 0, 0},
		{"OfInterface", "{ ptr, { ptr, ptr } }", 0, 0},
		{"OfCell", "{ ptr, ptr, { ptr, i64, i64 } }", 1, 0},
		{"OfWritten", "{ ptr, ptr }", 1, 0},
		{"OfBoth", "{ ptr, { ptr, i64, i64 }, { ptr, i64, i64 }, i64 }", 0, 1},
	}
	for _, c := range cases {
		entry := body("main." + c.name + ".func1$owned")
		if !strings.Contains(entry, "getelementptr inbounds "+c.env+", ptr %env, ") {
			t.Errorf("%s: the environment is not %s:\n%s", c.name, c.env, entry)
		}
		if got := strings.Count(entry, " = load ptr, ptr %t"); got != c.addresses {
			t.Errorf("%s: the entry reads %d addresses out of the environment, want %d:\n%s", c.name, got, c.addresses, entry)
		}
		free := body("main." + c.name + ".func1$free")
		if got := strings.Count(free, "call void @") - 1; got != c.frees || !strings.Contains(free, "call void @free(ptr %p)") {
			t.Errorf("%s: the environment frees %d captures, want %d:\n%s", c.name, got, c.frees, free)
		}
	}
}
