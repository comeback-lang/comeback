package emit_test

import (
	"regexp"
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/emit"
)

// TestDeferredCallsInPlace: a function that puts off each call at most once names the functions
// that it runs where it is left, the last that was put off first. Any other walks a list.
func TestDeferredCallsInPlace(t *testing.T) {
	ir := emitText(t, "inplace.cb", `package main

func say(n int) { println(n) }

func ways(n int) int {
	defer say(1)
	if n == 0 {
		defer say(2)
		return 0
	}
	if n == 1 {
		defer say(3)
	} else {
		defer say(4)
	}
	defer say(5)
	return n
}

func turns(n int) {
	defer say(1)
	for i := range n {
		defer say(i)
	}
}

func many() {
	defer say(1)
	defer say(2)
	defer say(3)
	defer say(4)
	defer say(5)
	defer say(6)
	defer say(7)
	defer say(8)
	defer say(9)
}

func fail(n int) {
	if n > 9 {
		panic(n)
	}
}

func loud(n int) int {
	defer fail(n)
	defer fail(n + 1)
	defer fail(n + 2)
	if n == 1 {
		return 0
	}
	return n
}

func main() {
	println(loud(1))
	println(ways(0), ways(1), ways(2))
	turns(3)
	many()
}
`, emit.Options{})
	all := definitions(ir)
	named := regexp.MustCompile(`@main\.ways\.defer(\d)\$run\(`)
	runs := ""
	for _, found := range named.FindAllStringSubmatch(all["main.ways"], -1) {
		runs += found[1]
	}
	// The function is left at two places, and the calls of one way stay in their order.
	if len(runs) != 10 || strings.Contains(all["main.ways"], "%defers") {
		t.Errorf("`main.ways` runs its deferred calls as %q, want each of five at both ways out:\n%s", runs, all["main.ways"])
	}
	for _, one := range []string{runs[:len(runs)/2], runs[len(runs)/2:]} {
		if strings.Index(one, "5") > strings.Index(one, "3") || strings.Index(one, "5") > strings.Index(one, "4") || strings.Index(one, "3") > strings.Index(one, "1") || strings.Index(one, "2") > strings.Index(one, "1") {
			t.Errorf("`main.ways` runs its deferred calls as %q", one)
		}
	}
	// Of calls that may panic each way out by a return holds two: the second runs where one that was
	// put off later has panicked, whichever that was.
	if n := strings.Count(all["main.loud"], "$run("); n != 12 || strings.Contains(all["main.loud"], "%defers") {
		t.Errorf("`main.loud` holds %d calls of its three deferred functions, want two of each at both returns:\n%s", n, all["main.loud"])
	}
	for _, name := range []string{"main.turns", "main.many"} {
		if !strings.Contains(all[name], "%defers = alloca ptr") {
			t.Errorf("`%s` has no list of its deferred calls:\n%s", name, all[name])
		}
	}
}
