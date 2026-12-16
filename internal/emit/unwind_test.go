package emit_test

import (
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
			for _, want := range []string{` uwtable `, ` "frame-pointer"="all"`} {
				if !strings.Contains(head, want) {
					t.Errorf("%s: `%s` has no%s: %s", on, name, want, head)
				}
			}
			if strings.HasPrefix(name, "main") && !strings.Contains(name, "$") && !strings.Contains(head, " personality ptr @cb.personality {") {
				t.Errorf("%s: `%s` does not name the personality: %s", on, name, head)
			}
			if strings.Contains(text, " invoke ") && !strings.Contains(head, " personality ") {
				t.Errorf("%s: `%s` has a pad and no personality", on, name)
			}
			if strings.Count(text, " invoke ") != strings.Count(text, " landingpad ") {
				t.Errorf("%s: the calls of `%s` share pads, or have none", on, name)
			}
		}
		if body := all["main.fails"]; !strings.Contains(body, "  call void @main.calm(") {
			t.Errorf("%s: the call of a function that cannot panic is no plain call:\n%s", on, body)
		}
		if body := all["main.main.func1"]; !strings.Contains(body, "  invoke void @main.fails(") || strings.Contains(body, " call void @main.fails(") {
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
func TestWhatRaisesTakesNothingIn(t *testing.T) {
	all := definitions(emitText(t, "p.cb", unwinding, emit.Options{}))
	for _, name := range []string{"runtime.raise", "runtime.search", "runtime.failed"} {
		body, ok := all[name]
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
		for _, call := range regexp.MustCompile(`(call|invoke) void @main\.catch\([^\n]*`).FindAllString(body, -1) {
			none := strings.Contains(call, "ptr null)")
			if hands := strings.HasPrefix(name, "main.stops"); none == hands {
				t.Errorf("`%s` calls `main.catch` by: %s", name, call)
			}
		}
	}
}
