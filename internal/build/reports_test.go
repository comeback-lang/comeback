package build

import (
	"strings"
	"testing"
)

// TestReportsStayApart: a function of the runtime that ends the program with a report is never merged into the one that
// calls it, which may be a small step of the scheduler that is taken at every switch.
func TestReportsStayApart(t *testing.T) {
	const text = `package main

import (
	"c"
	"unsafe"
)

type State enum {
	Idle
	Busy
}

var sizes = []int{1, 2}

//cb:symbol app_next
extern func next(n c.int) c.int {
	return n + c.int(sizes[0])
}

extern func run() c.int

func main() {
	done := make(chan int)
	go func() {
		unsafe { done <- int(run()) }
	}()
	println(<-done or { 0 })
	s := Idle
	unsafe { *unsafe.Ptr[int](unsafe.Addr(&s)) = 7 }
	switch s {
	case Idle:
		println("idle")
	case Busy:
		println("busy")
	}
}
`
	for name, on := range everyTarget() {
		if on.WASI {
			continue // it has no goroutines yet
		}
		ir := irFor(t, text, on)
		for _, report := range []string{"mistaken", "noGuard", "noStack", "noThread", "strayed", "tooSoon"} {
			if got := lines(ir, "define internal void @runtime."+report+"("); len(got) != 1 || !strings.Contains(got[0], " noinline cold") {
				t.Errorf("%s: runtime.%s is defined as %q", name, report, got)
			}
		}
	}
}
