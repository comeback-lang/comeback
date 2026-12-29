package emit_test

import (
	"os"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/emit"
	"github.com/comeback-lang/comeback/internal/rtir"
	"github.com/comeback-lang/comeback/internal/target"
)

// unwinding is a program with everything that a panic meets on its way: deferred calls, a
// cleanup method, a function value, an interface value, a value with the method Error.
const unwinding = `package main

type Res struct{ name string }

func (r inout Res) cleanup() { println("free", r.name) }

type Bad struct{ n int }

func (b inout Bad) cleanup() { println(10 / b.n) }

type Err struct{ list []int }

func (e Err) Error() string { return "error " + string(rune(e.list[0])) }

type Namer interface{ Name() string }

func (r Res) Name() string { return r.name }

func calm(n int) int { return n + 1 }

func fails(list []int, i int) int {
	r := Res{name: "r"}
	b := Bad{n: 1}
	defer println("deferred", calm(i), b.n)
	defer func() { println(list[i]) }()
	println(r.name)
	return list[i]
}

func main() {
	var n Namer = Res{name: "n"}
	f := func(i int) int { return fails([]int{1}, i) + calm(len(n.Name())) }
	println(f(0))
	if f(0) == 5 {
		panic(Err{list: []int{65}})
	}
}
`

// definitions returns the body of every function of a module by its name, its first line
// included.
func definitions(ir string) map[string]string {
	out := map[string]string{}
	for _, m := range regexp.MustCompile(`(?ms)^define [^\n]*?@("[^"]*"|[\w.$]+)\(.*?^}`).FindAllStringSubmatch(ir, -1) {
		out[strings.Trim(m[1], `"`)] = m[0]
	}
	return out
}

// TestCallsThatPanicHavePads holds the module to what the search for a panic needs: the
// personality on every function of the program, an invoke with a record for each call
// that a panic can leave and a plain call for one that none can.
func TestCallsThatPanicHavePads(t *testing.T) {
	for _, on := range []string{"linux", "darwin"} {
		ir := emitText(t, "p.cb", unwinding, emit.Options{Target: target.Target{System: on, Processor: "arm64", Layout: target.Native.Layout}})
		all := definitions(ir)
		for name, text := range all {
			head, _, _ := strings.Cut(text, "\n")
			if bare(head) {
				continue
			}
			for _, want := range []string{` uwtable `, ` "frame-pointer"="all"`} {
				if !strings.Contains(head, want) {
					t.Errorf("%s: `%s` has no%s: %s", on, name, want, head)
				}
			}
			if (strings.HasPrefix(name, "main.") || name == "cb.main") && !strings.Contains(name, "$") && !strings.Contains(head, " personality ptr @cb.personality {") {
				t.Errorf("%s: `%s` does not name the personality: %s", on, name, head)
			}
			if strings.Contains(text, " invoke ") && !strings.Contains(head, " personality ") {
				t.Errorf("%s: `%s` has a pad and no personality", on, name)
			}
			if strings.Count(text, " invoke ") != strings.Count(text, " landingpad ") {
				t.Errorf("%s: the calls of `%s` share pads, or have none", on, name)
			}
		}
		if body := all["main.fails"]; !strings.Contains(body, " = call i64 @main.calm(") {
			t.Errorf("%s: the call of a function that cannot panic is no plain call:\n%s", on, body)
		}
		if body := all["main.main.func1"]; !strings.Contains(body, " = invoke i64 @main.fails(") || strings.Contains(body, " call i64 @main.fails(") {
			t.Errorf("%s: the call of a function that can panic has no pad:\n%s", on, body)
		}
		for _, pad := range regexp.MustCompile(`landingpad [^\n]*`).FindAllString(ir, -1) {
			if !regexp.MustCompile(`^landingpad { ptr, i32 } cleanup catch ptr @cb\.at\.\d+$`).MatchString(pad) {
				t.Errorf("%s: a pad without a record: %s", on, pad)
			}
		}
		for _, record := range regexp.MustCompile(`(?m)^@cb\.at\.\d+ = [^\n]*`).FindAllString(ir, -1) {
			if !strings.Contains(record, " = internal constant { i32, i32, i32, i32, i32 } ") {
				t.Errorf("%s: a record that is no constant: %s", on, record)
			}
		}
	}
}

// TestUnwindingGoesOnByACall: the instruction `resume` would ask for the runtime of C++,
// and a call that is marked as one that cannot unwind is right without optimization and
// ends the program with it.
func TestUnwindingGoesOnByACall(t *testing.T) {
	ir := emitText(t, "p.cb", unwinding, emit.Options{})
	if regexp.MustCompile(`(?m)^ *resume `).MatchString(ir) {
		t.Error("the module has an instruction `resume`")
	}
	for _, name := range []string{"_Unwind_Resume", "_Unwind_RaiseException"} {
		seen := 0
		for _, line := range strings.Split(ir, "\n") {
			if strings.Contains(line, "@"+name+"(") {
				seen++
				if strings.Contains(line, "nounwind") || strings.Contains(line, "#") {
					t.Errorf("%s is marked: %s", name, line)
				}
			}
		}
		if seen < 2 {
			t.Errorf("the module declares and calls %s %d times", name, seen)
		}
	}
}

// TestWhatRaisesTakesNothingIn: a function that raises a panic has no personality, and a
// function takes over the one of what is inlined into it. So its calls stay calls.
// `runtime.search` is in a module only where a panic may be raised again, by a function
// that can stop one: `raise` starts the search itself.
func TestWhatRaisesTakesNothingIn(t *testing.T) {
	all := definitions(emitText(t, "p.cb", unwinding, emit.Options{}))
	for _, name := range []string{"runtime.raise", "runtime.search", "runtime.failed"} {
		body, ok := all[name]
		if !ok && name == "runtime.search" {
			continue
		}
		if !ok {
			t.Errorf("the module has no `%s`", name)
			continue
		}
		if head, _, _ := strings.Cut(body, "\n"); strings.Contains(head, "personality") {
			t.Errorf("`%s` has a personality, and none of its calls has a record", name)
		}
		for _, line := range strings.Split(body, "\n") {
			if strings.Contains(line, " call ") && !strings.Contains(line, "@llvm.") && !strings.HasSuffix(line, " noinline") {
				t.Errorf("`%s` may take in what it calls: %s", name, line)
			}
		}
	}
	text := ""
	for _, g := range rtir.Groups(target.Native) {
		text += g.Text
	}
	for _, call := range regexp.MustCompile(`call void %[kv]d\([^\n]*`).FindAllString(text, -1) {
		if !strings.HasSuffix(call, " noinline") {
			t.Errorf("a routine of maps may take in what frees a key or a value: %s", call)
		}
	}
}

// passing is a program with the kinds of frames a panic passes: with nothing to do, with a
// value to free, with deferred calls to run, and one that can stop the panic.
const passing = `package main

type Res struct{ name string }

func (r inout Res) cleanup() { println("free", r.name) }

func bottom(list []int, i int) int { return list[i] }

func plain(list []int, i int) int { return bottom(list, i) + 1 }

func raises(depth int) int {
	if depth == 0 {
		panic("raised")
	}
	n := raises(depth - 1)
	return n*3 + 1
}

func holds(list []int, i int) int {
	r := Res{name: "held"}
	n := plain(list, i)
	println(r.name)
	return n
}

func defers(list []int, i int) int {
	defer println("deferred", i)
	return holds(list, i)
}

func top(list []int, i int) (out int) {
	defer func() {
		if recover() != none {
			out = -1
		}
	}()
	return defers(list, i) + raises(i)
}

func main() { println(top([]int{1}, 0)) }
`

// padMarks returns the marks of the record of each pad of the function name, in the order
// of the pads.
func padMarks(t *testing.T, ir, name string) []int {
	t.Helper()
	marks := map[string]int{}
	for _, m := range regexp.MustCompile(`(?m)^(@cb\.at\.\d+) = internal constant \{ i32, i32, i32, i32, i32 \} \{.*, i32 (\d+) \}$`).FindAllStringSubmatch(ir, -1) {
		marks[m[1]], _ = strconv.Atoi(m[2])
	}
	body, ok := definitions(ir)[name]
	if !ok {
		t.Fatalf("the module has no %s", name)
	}
	out := []int{}
	for _, p := range regexp.MustCompile(`landingpad \{ ptr, i32 \} cleanup catch ptr (@cb\.at\.\d+)`).FindAllStringSubmatch(body, -1) {
		m, ok := marks[p[1]]
		if !ok {
			t.Fatalf("%s names a record that is not in the module: %s", name, p[1])
		}
		out = append(out, m)
	}
	if len(out) == 0 {
		t.Fatalf("%s has no pad", name)
	}
	return out
}

// TestOnlyPadsWithNothingToDoAreMarked: the unwinder leaves a frame without entering the
// pad of its call where the record says the pad only goes on unwinding (mark 64). That is
// so where the function has nothing to free and no deferred call to run at the call, and
// never in a function that can stop a panic, but for the pad of the call that raises the
// panic once more there, which only goes on. Without the sanitizer and with it.
func TestOnlyPadsWithNothingToDoAreMarked(t *testing.T) {
	const empty, hidden = 64, 1
	for _, sanitize := range []bool{false, true} {
		ir := emitText(t, "p.cb", passing, emit.Options{Sanitize: sanitize})
		for _, c := range []struct {
			name  string
			empty bool
		}{{"main.plain", true}, {"main.raises", true}, {"main.holds", false}, {"main.defers", false}, {"main.top", false}} {
			for _, m := range padMarks(t, ir, c.name) {
				again := c.name == "main.top" && m&hidden != 0
				if want := c.empty || again; (m&empty != 0) != want {
					t.Errorf("sanitize %v: in %s a record has the marks %d; want the mark 64: %v", sanitize, c.name, m, want)
				}
			}
		}
	}
}

// marked is a program with two functions whose pads have nothing to free, and go on to a
// block of their own that only resumes, as they own c. A build for the sanitizer marks
// the frame of keep, which moves c out when it returns, and not the frame of pass.
const marked = `package main

import "unsafe"

type Counter struct {
	n unsafe.Cell[int64]
}

func (c Counter) Share(d int64) int64 {
	unsafe {
		return *unsafe.CellData(&c.n) / d
	}
}

func keep(c sink Counter, d int64) Counter {
	println(c.Share(d))
	return c
}

func pass(c sink Counter, d int64) int64 { return c.Share(d) + 1 }

func main() {
	c := keep(Counter{}, 1)
	println(pass(c, 1))
}
`

// TestTheSanitizerEntersTheFramesItMarks: in a build for the sanitizer, a function that
// marks its locals takes the marks off in its pads, even where they have nothing else to
// do. The unwinder must enter such a pad, so its record has no mark 64. Without the
// sanitizer the same pad is marked, and so it is with the sanitizer in a function that
// marks nothing.
func TestTheSanitizerEntersTheFramesItMarks(t *testing.T) {
	const empty = 64
	for _, sanitize := range []bool{false, true} {
		ir := emitText(t, "p.cb", marked, emit.Options{Sanitize: sanitize})
		for _, c := range []struct {
			name  string
			empty bool
		}{{"main.keep", !sanitize}, {"main.pass", true}} {
			for _, m := range padMarks(t, ir, c.name) {
				if (m&empty != 0) != c.empty {
					t.Errorf("sanitize %v: in %s a record has the marks %d; want the mark 64: %v", sanitize, c.name, m, c.empty)
				}
			}
		}
	}
}

// TestTheMarksAreTheSameInTheRuntime: the marks of a record are numbers in the emitter and
// in the file unwind.cb of the package `runtime`, which reads them. Both must give each
// mark the same number.
func TestTheMarksAreTheSameInTheRuntime(t *testing.T) {
	read := func(path string) map[string]string {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]string{}
		for _, m := range regexp.MustCompile(`(?m)^\s+(mark[A-Z]\w*)\s+=\s+(\d+)`).FindAllStringSubmatch(string(data), -1) {
			out[m[1]] = m[2]
		}
		return out
	}
	emitter, runtime := read("unwind.go"), read("../../runtime/unwind.cb")
	if len(emitter) == 0 {
		t.Fatal("no marks found in unwind.go")
	}
	if !reflect.DeepEqual(emitter, runtime) {
		t.Errorf("the marks differ:\nemitter %v\nruntime %v", emitter, runtime)
	}
}

// TestPadsHaveThePersonality: a program that raises no panic has pads where it calls
// through an interface or a function value, and LLVM accepts a pad only in a function that
// names the personality.
func TestPadsHaveThePersonality(t *testing.T) {
	ir := emitText(t, "p.cb", "package main\n\ntype Shape interface{ Area() float64 }\n\nfunc total(shapes []Shape) float64 {\n\tsum := 0.0\n\tfor _, s := range &shapes {\n\t\tsum += s.Area()\n\t}\n\treturn sum\n}\n\nfunc main() {}\n", emit.Options{})
	body := definitions(ir)["main.total"]
	if !strings.Contains(body, " landingpad ") {
		t.Errorf("the call through the interface has no pad:\n%s", body)
	}
	if head, _, _ := strings.Cut(body, "\n"); !strings.Contains(head, " personality ptr @cb.personality {") || !strings.Contains(ir, "i32 @cb.personality(") {
		t.Errorf("a module with pads and without the personality: %s", head)
	}
}

// TestNoPanicNoPersonality: a program in which nothing raises a panic carries nothing of
// what a panic needs, and neither does one for a target where nothing unwinds.
func TestNoPanicNoPersonality(t *testing.T) {
	calm := emitText(t, "calm.cb", "package main\n\nfunc main() {\n\tfor i := range 3 {\n\t\tprintln(\"turn\", i)\n\t}\n}\n", emit.Options{})
	wasm := emitText(t, "p.cb", unwinding, emit.Options{Target: target.Wasm32})
	for what, ir := range map[string]string{"a program that cannot panic": calm, "a module of WebAssembly": wasm} {
		for _, absent := range []string{"personality", "invoke", "landingpad", "@_Unwind_Resume", "@cb.at."} {
			if strings.Contains(ir, absent) {
				t.Errorf("%s has %q", what, absent)
			}
		}
	}
	if strings.Contains(wasm, "uwtable") {
		t.Error("a module of WebAssembly asks for tables to unwind by")
	}
}

// recovering is a program in which one function can stop a panic, and in which a function
// that calls recover is also called, and deferred, where it has none to stop.
const recovering = `package main

func catch() { recover() }

func stops(list []int) (out int) {
	defer catch()
	return list[2]
}

func passes(list []int, f func()) int {
	catch()
	defer f()
	return list[2]
}

func main() { println(stops([]int{1}), passes([]int{1}, catch)) }
`

// TestRecoveryIsHandedOn: the place of a panic goes from the function that stops it to the
// call that it defers, and everything else that calls recover is handed none.
func TestRecoveryIsHandedOn(t *testing.T) {
	ir := emitText(t, "p.cb", recovering, emit.Options{})
	all := definitions(ir)
	stopping := 0
	for _, m := range regexp.MustCompile(`(?m)^@cb\.at\.\d+ = internal constant { i32, i32, i32, i32, i32 } .* i32 (\d+) }$`).FindAllStringSubmatch(ir, -1) {
		marks, err := strconv.Atoi(m[1])
		if err != nil {
			t.Fatal(err)
		}
		if marks&32 != 0 {
			stopping++
		}
	}
	if stopping == 0 {
		t.Errorf("no record says that a function stops the panic:\n%s", ir)
	}
	if body := all["main.stops"]; !strings.Contains(body, "@runtime.again(") {
		t.Errorf("`main.stops` does not raise again the panic that nothing recovered:\n%s", body)
	}
	for _, name := range []string{"main.passes", "main.main"} {
		if body := all[name]; strings.Contains(body, "@runtime.again(") {
			t.Errorf("`%s` stops no panic and raises one again:\n%s", name, body)
		}
	}
	for name, body := range all {
		for _, call := range regexp.MustCompile(`(call|invoke) [^@\n]*@main\.catch\([^\n]*`).FindAllString(body, -1) {
			none := strings.Contains(call, "ptr null)")
			if hands := strings.HasPrefix(name, "main.stops"); none == hands {
				t.Errorf("`%s` calls `main.catch` by: %s", name, call)
			}
		}
	}
}
