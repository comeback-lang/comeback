package emit_test

import (
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/emit"
)

// bytesText has a function for each place where a string is made of bytes. The first
// group makes no copy, and each function of the second has a reason to make one.
const bytesText = `package main

type Name string

type Loud string

func (l inout Loud) cleanup() { println("bye", string(l)) }

type Row struct {
	key  []byte
	hits int
}

func shout(b inout []byte) string {
	b[0] = 'X'
	return "s"
}

func Equal(a []byte, b []byte) bool { return string(a) == string(b) }

func Before(a []byte, s string) bool { return string(a) < s }

func Constant(a []byte) bool { return "GET" != string(a) }

func Parts(a []byte, n int) bool { return string(a[:n]) == string(a[n:]) }

func AfterCall(a inout []byte) bool { return shout(&a) == string(a) }

func Lookup(m map[string]int, b []byte) int { return m[string(b)] or { 0 } }

func Entry(m map[string][]int, b []byte) int {
	v := &m[string(b)] or { return 0 }
	return len(v)
}

func Changed(m inout map[string][]int, b []byte) {
	if v := &m[string(b)] {
		v[0]++
	}
}

func Named(m map[Name]int, b []byte) bool { return m[Name(b)] == none }

func Field(m map[string]int, rows []Row, i int) int { return m[string(rows[i].key)] or { 0 } }

func Switch(b []byte) int {
	switch string(b) {
	case "a", "b":
		return 1
	case "c":
		return 2
	}
	return 3
}

func SwitchChanges(b inout []byte) {
	switch string(b) {
	case "a":
		b[0] = 'b'
	case "b":
		b[0] = 'c'
	}
}

func Loop(b inout []byte) {
	for string(b) != "qq" {
		b[0]++
	}
}

func Both(m map[string]int, b []byte, c []byte) bool {
	return (m[string(b)] or { 0 }) == (m[string(c)] or { 1 }) && string(b) != string(c)
}

func Held(b []byte) bool {
	s := string(b)
	return s == "a"
}

func Returned(b []byte) string { return string(b) }

func Joined(b []byte) bool { return string(b) + "a" == "ba" }

func Least(b []byte) string { return min(string(b), "m") }

func Stored(m inout map[string]int, b []byte) { m[string(b)] = 1 }

func Counted(m inout map[string]int, b []byte) { m[string(b)]++ }

func Deleted(m inout map[string]int, b []byte) { delete(m, string(b)) }

func Printed(b []byte) { println(string(b)) }

func BeforeCall(b inout []byte) bool { return string(b) == shout(&b) }

func SwitchCall(b inout []byte) int {
	switch string(b) {
	case shout(&b):
		return 1
	}
	return 2
}

func Written(b inout []byte, i int) bool {
	return string(b) == (m1()["a"] or {
		b[i] = 'x'
		"y"
	})
}

func Cleaned(b []byte) bool { return Loud(b) == Loud("a") }

func Runes(r []rune) bool { return string(r) == "a" }

func m1() map[string]string { return map[string]string{} }

func main() {
	b, m, e := []byte("ab"), map[string]int{}, map[string][]int{}
	println(Equal(b, b), Before(b, "x"), Constant(b), Parts(b, 1), AfterCall(&b), Lookup(m, b), Entry(e, b))
	Changed(&e, b)
	println(Named(map[Name]int{}, b), Field(m, []Row{{key: []byte("a")}}, 0), Switch(b), Both(m, b, b))
	SwitchChanges(&b)
	println(Held(b), Returned(b), Joined(b), Least(b), BeforeCall(&b), SwitchCall(&b), Written(&b, 0))
	Stored(&m, b)
	Counted(&m, b)
	Deleted(&m, b)
	Printed(b)
	println(Cleaned(b), Runes([]rune{'a'}))
	q := []byte("aq")
	Loop(&q)
}
`

// TestStringIsReadWhereTheBytesAre: a string that is made of bytes to be compared or
// looked up makes no copy of them, unless something may change the bytes before it was
// read for the last time, or the string goes on to live.
func TestStringIsReadWhereTheBytesAre(t *testing.T) {
	ir := emitText(t, "bytes.cb", bytesText, emit.Options{})
	cases := []struct {
		name string
		// copies is how many strings the function makes of bytes with a copy.
		copies int
	}{
		{"Equal", 0}, {"Before", 0}, {"Constant", 0}, {"Parts", 0}, {"AfterCall", 0}, {"Lookup", 0},
		{"Entry", 0}, {"Changed", 0}, {"Named", 0}, {"Field", 0}, {"Switch", 0}, {"SwitchChanges", 0},
		{"Loop", 0}, {"Both", 0},
		{"Held", 1}, {"Returned", 1}, {"Joined", 1}, {"Least", 1}, {"Stored", 1}, {"Counted", 1},
		{"Deleted", 1}, {"Printed", 1}, {"BeforeCall", 1}, {"SwitchCall", 1}, {"Written", 1}, {"Cleaned", 1},
	}
	body := func(name string) string {
		for _, part := range strings.Split(ir, "\ndefine ")[1:] {
			head, _, _ := strings.Cut(part, "\n")
			if strings.Contains(head, "@main."+name+"(") {
				text, _, _ := strings.Cut(part, "\n}\n")
				return text
			}
		}
		t.Fatalf("the IR has no function %s", name)
		return ""
	}
	for _, c := range cases {
		text := body(c.name)
		if got := strings.Count(text, "@cb.string.frombytes("); got != c.copies {
			t.Errorf("%s makes %d copies of bytes, want %d", c.name, got, c.copies)
		}
	}
	if strings.Count(body("Runes"), "@cb.string.fromrunes(") != 1 {
		t.Errorf("a string made of characters is always a string of its own")
	}
}
