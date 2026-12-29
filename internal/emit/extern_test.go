package emit_test

import (
	"regexp"
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/build"
	"github.com/comeback-lang/comeback/internal/emit"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/source"
)

// TestOneSymbolHasOneDeclaration is the second net of the rule that a function of C
// has one signature in a program. The checker refuses a declaration that passes other
// values than another one of the same symbol, or than the support routines pass; here
// the MIR of a correct program is changed as a mistake of the checker would leave it,
// and the emitter must refuse to write the module: two declarations of one symbol
// would change what the calls of the support routines mean.
func TestOneSymbolHasOneDeclaration(t *testing.T) {
	text := `package main

import "c"

extern func abs(n c.int) c.int
extern func labs(n c.long) c.long

func main() {
	unsafe {
		println(int(abs(-1)), int(labs(-2)))
	}
}
`
	for _, tc := range []struct {
		name   string
		symbol map[string]string // the symbol each function is given
		want   string
	}{
		{"a symbol of the support routines", map[string]string{"main.abs": "write"}, "a declaration `i32 @write(i32) nounwind` of a function of C that the support routines declare as `i64 @write(i32, ptr, i64)`"},
		{"a variadic symbol of the support routines", map[string]string{"main.abs": "snprintf"}, "of a function of C that the support routines declare as `i32 @snprintf(ptr, i64, ptr, ...)`"},
		{"a name the module keeps", map[string]string{"main.abs": "__main_void"}, "a declaration of the function __main_void of C, a name that the module keeps for itself"},
		{"the start of the program", map[string]string{"main.labs": "main"}, "a declaration of the function main of C, a name that the module keeps for itself"},
		{"one symbol in two ways", map[string]string{"main.labs": "abs"}, "two declarations of one function of C, `i32 @abs(i32) nounwind` and `i64 @abs(i64) nounwind`"},
	} {
		program, diags := build.Middle(source.New("p.cb", text))
		if len(diags) != 0 {
			t.Fatalf("%s", diags[0].Message)
		}
		changed := 0
		for fi := range program.Funcs {
			if symbol, named := tc.symbol[program.Funcs[fi].Name]; named && program.Funcs[fi].Extern != "" {
				program.Funcs[fi].Extern = symbol
				changed++
			}
		}
		if changed != len(tc.symbol) {
			t.Fatalf("%s: the program has no such function of C", tc.name)
		}
		if got := refusal(program); !strings.Contains(got, tc.want) {
			t.Errorf("%s: the emitter said %q, want a refusal with %q", tc.name, got, tc.want)
		}
	}
}

// TestCallsOfCHaveAGuard: in a program that starts goroutines, each call of a function of C of the program stands
// between the question for a guard of the stack and what takes that away again, and a function that may
// wait does so outside of what tells the scheduler. The package `runtime` asks for none, and a program
// with one stack neither.
func TestCallsOfCHaveAGuard(t *testing.T) {
	const text = `package main

import "c"

extern func abs(n c.int) c.int
extern blocking func pause() c.int

func calls(f c.Func[func(c.int) c.int]) c.int {
	unsafe { return f(1) }
}

func main() {
	unsafe { println(int(abs(-1)), int(calls(abs)), int(pause())) }
	STARTS
}
`
	asks, call, lets := "call i8 @cb.go.shuts()", regexp.MustCompile(`call i32 (?:@abs|@pause|%t[0-9]+)\(`), "call void @cb.go.opens(i8 "
	ir := emitText(t, "p.cb", strings.Replace(text, "STARTS", "go println(1)", 1), emit.Options{})
	for _, name := range []string{"main.abs", "main.pause"} {
		body := bodyOf(t, ir, name)
		at := call.FindStringIndex(body)
		if at == nil || strings.Count(body, asks) != 1 || strings.Count(body, lets) != 1 || strings.Index(body, asks) > at[0] || strings.Index(body, lets) < at[1] {
			t.Errorf("the call of C in %s has no guard:\n%s", name, body)
		}
	}
	body := bodyOf(t, ir, "main.pause")
	if tells, back := strings.Index(body, "@runtime.waitsInC()"), strings.Index(body, "@runtime.backFromC()"); tells < strings.Index(body, asks) || back > strings.Index(body, lets) {
		t.Errorf("a function of C that may wait has its guard inside of what tells the scheduler:\n%s", body)
	}
	// One for each function of C that the program names, and one for the type of the value.
	if n := strings.Count(own(ir), asks); n != 3 {
		t.Errorf("%d calls of C ask for a guard, and the program has 3", n)
	}
	for _, name := range []string{"runtime.madvise", "runtime.usleep"} {
		if body := bodyOf(t, ir, name); strings.Contains(body, asks) {
			t.Errorf("%s asks for a guard:\n%s", name, body)
		}
	}
	if alone := emitText(t, "p.cb", strings.Replace(text, "STARTS", "", 1), emit.Options{}); strings.Contains(alone, "cb.go.shuts") || strings.Contains(alone, "shutsGuard") {
		t.Error("a program without goroutines asks for a guard, or has the function that makes one")
	}
}

// TestCallThroughNullIsMade looks for the attribute that keeps a call through a null `c.Func`
// in an optimized program. LLVM takes such a call for a place that is never reached, unless the
// function says that null may be an address there, and what stood behind the call would run.
func TestCallThroughNullIsMade(t *testing.T) {
	program, diags := build.Middle(source.New("p.cb", `package main

import "c"

extern func abs(n c.int) c.int

func main() {
	f := abs
	unsafe {
		println(int(f(-1)), int(abs(-2)))
	}
}
`))
	if len(diags) != 0 {
		t.Fatalf("%s", diags[0].Message)
	}
	through, named := 0, 0
	for _, line := range strings.Split(emit.Emit(program, emit.Options{}), "\n") {
		if !strings.HasPrefix(line, "define ") || !strings.Contains(line, " alwaysinline") {
			continue
		}
		if strings.Contains(line, " null_pointer_is_valid") {
			through++
		} else {
			named++
		}
	}
	if through != 1 || named == 0 {
		t.Errorf("%d functions say that null may be called, and %d functions of C do not; want one, the call through a pointer, and the others", through, named)
	}
}

// refusal emits a program and returns the words with which the emitter refused it, or
// nothing when it wrote the module.
func refusal(program mir.Program) (said string) {
	defer func() {
		if r := recover(); r != nil {
			said, _ = r.(string)
		}
	}()
	emit.Emit(program, emit.Options{})
	return ""
}
