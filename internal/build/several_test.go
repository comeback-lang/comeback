package build

import (
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/own"
)

// severalText declares what the programs of the test below use: functions that can fail and lend
// several values of what they are given.
const severalText = `package main

type Missing struct{ i int }

func (m Missing) Error() string { return "missing" }

type Two struct {
	a []int
	b []int
}

func (t inout Two) sides(ok bool) ([]int, []int) ! Missing from t {
	if !ok {
		return Missing{i: 1}
	}
	return t.a, t.b
}

func (t inout Two) counted(ok bool) ([]int, int) ! Missing from t {
	if !ok {
		return Missing{i: 2}
	}
	return t.a, len(t.b)
}

func split(xs []int, at int) ([]int, []int) ! Missing from xs {
	if at > len(xs) {
		return Missing{i: at}
	}
	return xs[:at], xs[at:]
}

func one(xs [][]int, i int) []int? from xs {
	if i < len(xs) {
		return xs[i]
	}
	return none
}

func eat(xs sink []int) {}

func main() {}

`

// TestNetsOnSeveralLentValues holds both nets to the values that a call which can fail lends, and
// to the places that the block of an `or` gives in their stead. Each value is borrowed by itself,
// as each result of a function that cannot fail is: the first function of every case uses one of
// them when what it leads to may be gone or changed, and is found by either net alone. The second
// does the same in the right order, and both take it. A place that is only read while it is lent
// for writing is told of by the ownership checker alone: nothing that is gone is used there.
func TestNetsOnSeveralLentValues(t *testing.T) {
	t.Parallel()
	type two struct {
		name  string
		wrong string
		right string
	}
	for _, c := range []two{
		{"the source is given another value while the second value is used", `(t inout Two) {
	x, y := &t.sides(true) or { return }
	x[0] = 1
	t.b = []int{}
	y[0] = 2
}`, `(t inout Two) {
	x, y := &t.sides(true) or { return }
	x[0] = 1
	y[0] = 2
	t.b = []int{}
}`},
		{"the source grows while a value is read, whose neighbour is copied", `(t inout Two) {
	x, n := &t.counted(true) or { return }
	t.a = append(t.a, n)
	x[0] = n
}`, `(t inout Two) {
	x, n := &t.counted(true) or { return }
	x[0] = n
	t.a = append(t.a, n)
}`},
		{"a value is taken over while one that is lent of it is used", `(xs sink []int) {
	k, v := split(xs, 1) or { return }
	println(k[0])
	eat(xs)
	println(v[0])
}`, `(xs sink []int) {
	k, v := split(xs, 1) or { return }
	println(k[0], v[0])
	eat(xs)
}`},
		{"what the block gives grows while it is used", `(xs []int) {
	more := []int{1, 2}
	k, v := split(xs, 9) or { more[:1], more[1:] }
	more = append(more, len(k))
	println(v[0])
}`, `(xs []int) {
	more := []int{1, 2}
	k, v := split(xs, 9) or { more[:1], more[1:] }
	println(k[0], v[0])
	more = append(more, 3)
}`},
		{"what the block gives for the second value is taken over", `(xs []int) {
	more := []int{1, 2}
	_, v := split(xs, 9) or { xs, more }
	eat(more)
	println(v[0])
}`, `(xs []int) {
	more := []int{1, 2}
	k, v := split(xs, 9) or { xs, more }
	println(v[0])
	eat(more)
	println(xs[0])
	_ = k
}`},
		{"what the block gives for the one value is written while it is read", `(xs [][]int) {
	more := []int{1, 2}
	v := one(xs, 9) or { more }
	more[0] = 5
	println(v[0])
}`, `(xs [][]int) {
	more := []int{1, 2}
	v := one(xs, 9) or { more }
	println(v[0])
	more[0] = 5
}`},
		{"a value of the turn before is used behind a write", `(xs inout []int) {
	k, v := split(xs, 1) or { return }
	for i := range 2 {
		xs[0] = i
		println(v[0])
		k, v = split(xs, 1) or { return }
	}
	_ = k
}`, `(xs inout []int) {
	for i := range 2 {
		xs[0] = i
		k, v := split(xs, 1) or { return }
		println(k[0], v[0])
	}
}`},
		{"a value is lent anew by a call, and what it leads to grows", `(xs sink []int) {
	k, _ := split(xs, 1) or { return }
	_, v := split(k, 0) or { return }
	xs = append(xs, 1)
	println(v[0])
}`, `(xs sink []int) {
	k, _ := split(xs, 1) or { return }
	_, v := split(k, 0) or { return }
	println(v[0])
	xs = append(xs, 1)
}`},
		{"one place is returned twice", `(t inout Two) ([]int, []int) ! Missing from t {
	return t.a, t.a
}`, `(t inout Two) ([]int, []int) ! Missing from t {
	return t.b, t.a
}`},
		{"one place is returned twice by the block", `(t inout Two) ([]int, []int) from t {
	return t.sides(true) or { return t.b, t.b }
}`, `(t inout Two) ([]int, []int) from t {
	return t.sides(true) or { return t.b, t.a }
}`},
	} {
		netsOnView(t, c.name, severalText+"func asked"+c.wrong+"\n", true)
		netsOnView(t, c.name, severalText+"func asked"+c.right+"\n", false)
	}
	for _, c := range []two{
		{"the source is read while the value that is written is used", `(t inout Two) {
	x, y := &t.sides(true) or { return }
	println(t.b[0], y[0])
	x[0] = 1
}`, `(t inout Two) {
	x, y := &t.sides(true) or { return }
	x[0] = 1
	println(t.b[0], y[0])
}`},
		{"what the block gives is read while the value that is written is used", `(t inout Two) {
	more := Two{a: []int{1}, b: []int{2}}
	x, y := &t.sides(false) or { more.a, more.b }
	println(len(more.b))
	x[0], y[0] = 1, 2
}`, `(t inout Two) {
	more := Two{a: []int{1}, b: []int{2}}
	x, y := &t.sides(false) or { more.a, more.b }
	x[0], y[0] = 1, 2
	println(len(more.b), len(t.b))
}`},
	} {
		if found := own.Check(loweredText(t, severalText+"func asked"+c.wrong+"\n")); len(found) != 1 || found[0].Code != diag.UsedWhileLent {
			t.Errorf("%s: the ownership checker finds %v, and should find one use of what is lent", c.name, found)
		}
		netsOnView(t, c.name, severalText+"func asked"+c.right+"\n", false)
	}
}

// TestOnlyWhatIsWrittenIsLentForWriting looks at the places that stand behind an `or` for several
// values: each is borrowed for writing where something is written through its name, and for reading
// otherwise, whichever of the two ways it comes on.
func TestOnlyWhatIsWrittenIsLentForWriting(t *testing.T) {
	for _, c := range []struct{ body, mut, read string }{
		{"a[0] = len(b)", "a", "b"},
		{"b[0] = len(a)", "b", "a"},
	} {
		text := mir.Text(loweredText(t, severalText+"func asked(t, spare inout Two) {\n\ta, b := &t.sides(false) or { spare.a, spare.b }\n\t"+c.body+"\n}\n"))
		text = text[strings.Index(text, "main.asked"):]
		if !strings.Contains(text, "&mut _1."+c.mut) || strings.Contains(text, "&_1."+c.mut) {
			t.Errorf("%s: spare.%s is not borrowed for writing:\n%s", c.body, c.mut, text)
		}
		if !strings.Contains(text, "&_1."+c.read) || strings.Contains(text, "&mut _1."+c.read) {
			t.Errorf("%s: spare.%s is not borrowed for reading:\n%s", c.body, c.read, text)
		}
	}
}
