package build

import (
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/cold"
	"github.com/comeback-lang/comeback/internal/emit"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/target"
)

// callsProgram has values around the largest size that goes to a function, or comes back, as itself: 24
// bytes, in at most six pieces. Three and Four own what they hold, so a function in the default mode is lent them.
const callsProgram = `package main

type Pair struct{ a, b int }

type Full struct{ a, b, c int }

type Over struct{ a, b, c, d int }

type Six [6]int32

type Seven struct {
	a    [6]uint8
	more bool
}

type Three struct{ rows []int }

type Four struct {
	rows []int
	n    int
}

func pair(p Pair) Pair { return Pair{p.b, p.a} }

func full(p Full) Full { return Full{p.c, p.b, p.a} }

func over(p Over) Over { return Over{p.d, p.c, p.b, p.a} }

func six(p Six) Six { return p }

func seven(p Seven) Seven { return p }

func three(p Three) int { return p.rows[0] }

func four(p Four) int { return p.rows[0] + p.n }

func given(p sink Four) int { return p.rows[0] + p.n }

func changed(p inout Three) { p.rows = append(p.rows, 1) }

func several(n int) (int, bool, int) { return n, n > 0, n + 1 }

func many(n int) (Full, bool) { return Full{n, n, n}, n > 0 }

func main() {
	t, u := Three{rows: []int{1}}, Four{rows: []int{1}, n: 2}
	changed(&t)
	a, b, c := several(1)
	d, e := many(1)
	o := over(Over{1, 2, 3, 4})
	println(pair(Pair{1, 2}).a, full(Full{1, 2, 3}).a, o.a, three(t), four(u), a, b, c, d.a, e)
	println(given(u), six(Six{1, 2, 3, 4, 5, 6})[5], seven(Seven{more: true}).more)
}
`

// TestSmallValuesGoToAFunctionAsThemselves reads the definitions and the calls of a program for every
// target. A value of at most 24 bytes and six pieces goes as itself and comes back as itself, a larger one that is
// copied or moved goes as the address of a place of the function's own, and a larger one that is lent goes
// as the address of the place where it lies, with no copy of it before the call.
func TestSmallValuesGoToAFunctionAsThemselves(t *testing.T) {
	for name, on := range everyTarget() {
		ir := irFor(t, callsProgram, on)
		for _, tc := range []struct{ what, want string }{
			{"16 bytes go and come back", "define internal { i64, i64 } @main.pair({ i64, i64 } %p0)"},
			{"24 bytes go and come back", "define internal { i64, i64, i64 } @main.full({ i64, i64, i64 } %p0)"},
			{"32 bytes go by address, and are written to one", "define internal void @main.over(ptr %p0, ptr %r0)"},
			{"six numbers go and come back", "define internal [6 x i32] @main.six([6 x i32] %p0)"},
			{"seven small ones go by address", "define internal void @main.seven(ptr %p0, ptr %r0)"},
			{"a slice that is lent in a struct", "define internal i64 @main.three({ { ptr, i64, i64 } } %p0)"},
			{"32 bytes that are lent", "define internal i64 @main.four(ptr %p0)"},
			{"32 bytes that are given over", "define internal i64 @main.given(ptr %p0)"},
			{"a place that is changed", "define internal void @main.changed(ptr %p0)"},
			{"three results of 24 bytes together", "define internal { i64, i8, i64 } @main.several(i64 %p0)"},
			{"two results of 32 bytes together", "define internal void @main.many(i64 %p0, ptr %r0, ptr %r1)"},
		} {
			if len(lines(ir, tc.want)) != 1 {
				called, _, _ := strings.Cut(tc.want[strings.Index(tc.want, "@"):], "(")
				t.Errorf("%s: %s: the module has no %q, but %q", name, tc.what, tc.want, lines(ir, "define ", called+"("))
			}
		}
		// The variable u is the second of main that lies in memory; its own address is what the call is given.
		main := ir[strings.Index(ir, "@main.main("):]
		call := lines(main, "@main.four(ptr %l")
		if len(call) != 1 {
			t.Errorf("%s: a value of 32 bytes is not lent where it lies: %q", name, lines(main, "@main.four("))
		}
	}
}

// loopsProgram lends values that are larger than 24 bytes to functions with loops, and to one without.
const loopsProgram = `package main

type Mat struct {
	data       []int
	rows, cols int
}

type Wide struct {
	cells [40]int
	mat   Mat
	n     int
}

func (m Mat) At(i int, j int) int { return m.data[i*m.cols+j] }

func reads(m Mat, out inout []int) {
	for i := range out {
		out[i] = m.data[i] + m.cols
	}
}

func lends(m Mat, out inout []int) {
	for i := range out {
		out[i] = m.At(0, i)
	}
}

func wide(w Wide, out inout []int) {
	for i := range out {
		out[i] = w.mat.data[i] + w.cells[i] + w.n
	}
}

func borrows(m Mat?, out inout []int) {
	if v := &m {
		for i := range out {
			out[i] = v.data[i]
		}
	}
}

func once(m Mat, out inout []int) {
	out[0] = m.data[0] + m.cols
}

func again(m Mat, n int) int {
	if n > 0 {
		return again(m, n-1)
	}
	return m.cols
}

func asks(m Mat, out inout []int) {
	for i := range out {
		out[i] = again(m, i)
	}
}

func main() {
	m, out := Mat{data: []int{1, 2}, rows: 1, cols: 2}, []int{0, 0}
	reads(m, &out)
	lends(m, &out)
	asks(m, &out)
	once(m, &out)
	w := Wide{mat: m}
	wide(w, &out)
	borrows(w.mat, &out)
	println(out[0])
}
`

// TestALoopReadsWhatIsLentOnce reads the module of a program whose loops read values that lie elsewhere. What
// a loop needs is copied into the function before its first block: small fields one by one, and the whole
// value where a loop borrows from it or lends it to a function that is merged into this one, unless that is
// large. The loop reads nothing through the parameter, except for an element of an array in the value. What
// goes to a function that is called is the place itself, and a function without a loop copies nothing.
func TestALoopReadsWhatIsLentOnce(t *testing.T) {
	for name, on := range everyTarget() {
		ir := irApart(t, loopsProgram, on)
		for _, tc := range []struct {
			what   string
			entry  int // how many lines of the entry block name the parameter
			copies int // and how many of them copy the whole of a value kept in memory
			later  int // how many lines after it do
		}{
			{"reads", 2, 0, 0},
			{"lends", 1, 1, 0},
			{"wide", 2, 0, 1},
			{"borrows", 1, 1, 0},
			{"once", 0, 0, 3},
			{"asks", 0, 0, 1},
		} {
			at := strings.Index(ir, "@main."+tc.what+"(ptr %p0, ")
			if at < 0 {
				t.Errorf("%s: the module has no function %s that is lent its first parameter", name, tc.what)
				continue
			}
			whole := ir[at:]
			whole = whole[strings.Index(whole, "\n"):strings.Index(whole, "\n}\n")]
			entry, later, _ := strings.Cut(whole, "\nb0:\n")
			got := [3]int{len(lines(entry, "ptr %p0")), len(lines(entry, "ptr %p0", "@llvm.memcpy")), len(lines(later, "ptr %p0"))}
			if want := [3]int{tc.entry, tc.copies, tc.later}; got != want {
				t.Errorf("%s: %s names the parameter in %v lines of its entry, copies and later lines, want %v:\n%s", name, tc.what, got, want, whole)
			}
		}
	}
}

// irApart is irFor with the ways into a panic taken out, as cb build has it: the emitter then knows the
// functions that do little.
func irApart(t *testing.T, text string, on target.Target) string {
	t.Helper()
	program, diags := MiddleFor(source.New("p.cb", text), on)
	if len(diags) != 0 {
		t.Fatalf("%s: %s", on.Shown(), diags[0].Message)
	}
	return emit.Emit(cold.Apart(program), emit.Options{Target: on})
}

// addressesProgram has functions whose loops lend and borrow parts of a value, in a program that looks at
// the address of some of them.
const addressesProgram = `package main

import "unsafe"

type Part struct {
	marks [5]int16
	rows  []int
}

type Same Part

type Other struct {
	rows []int
	n    int32
	at   int
}

type Whole struct {
	part  Part
	same  Same
	other Other
}

func (p Part) First() int { return p.rows[0] }

func (p Same) First() int { return p.rows[0] }

func (p Other) First() int { return p.rows[0] }

func looked(w Whole, n int) int {
	t := 0
	for range n {
		t += w.part.First()
	}
	return t
}

func renamed(w Whole, n int) int {
	t := 0
	for range n {
		t += w.same.First()
	}
	return t
}

func hidden(w Whole, n int) int {
	t := 0
	for range n {
		t += w.other.First()
	}
	return t
}

func at(p Part) uintptr { return uintptr(unsafe.Pointer(unsafe.Addr(&p.marks))) }

func main() {
	w := Whole{part: Part{rows: []int{1}}, same: Same{rows: []int{1}}, other: Other{rows: []int{1}}}
	println(looked(w, 2), renamed(w, 2), hidden(w, 2), at(w.part) != 0)
}
`

// TestAPlaceHasOneAddress reads the module of a program that looks at the address of a part of some values:
// those are lent as they lie, also under another name, and nothing but the fields that a loop reads is copied.
func TestAPlaceHasOneAddress(t *testing.T) {
	for name, on := range everyTarget() {
		ir := irApart(t, addressesProgram, on)
		for what, copies := range map[string]int{"looked": 0, "renamed": 0, "hidden": 1} {
			at := strings.Index(ir, "@main."+what+"(ptr %p0, ")
			if at < 0 {
				t.Errorf("%s: the module has no function %s that is lent its first parameter", name, what)
				continue
			}
			whole := ir[at:]
			entry, _, _ := strings.Cut(whole[:strings.Index(whole, "\n}\n")], "\nb0:\n")
			if got := len(lines(entry, "@llvm.memcpy")); got != copies {
				t.Errorf("%s: %s makes %d copies before its first block, want %d:\n%s", name, what, got, copies, entry)
			}
		}
	}
}
