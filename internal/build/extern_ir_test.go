package build

import (
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/emit"
	"github.com/comeback-lang/comeback/internal/rtir"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/target"
	"github.com/comeback-lang/comeback/internal/types"
)

// everyTarget lists the targets cb builds for, the two it runs on and is not running
// on now included: what a function of C is given depends on the system and on the
// processor, and a test that asked this machine only would hold one of them.
func everyTarget() map[string]target.Target {
	on := func(system, processor string) target.Target {
		return target.Target{Layout: types.Layout{Pointer: 8, Max: types.MaxSize}, System: system, Processor: processor}
	}
	return map[string]target.Target{
		"linux amd64":  on("linux", "amd64"),
		"linux arm64":  on("linux", "arm64"),
		"darwin arm64": on("darwin", "arm64"),
		"wasm32":       target.Wasm32,
	}
}

// irFor returns the LLVM IR of a program of one file, built for a target.
func irFor(t *testing.T, text string, on target.Target) string {
	t.Helper()
	program, diags := MiddleFor(source.New("p.cb", text), on)
	if len(diags) != 0 {
		t.Fatalf("%s: %s", on.Shown(), diags[0].Message)
	}
	return emit.Emit(program, emit.Options{Target: on})
}

// lines returns the lines of ir that hold every one of the parts.
func lines(ir string, parts ...string) []string {
	out := []string{}
	for _, line := range strings.Split(ir, "\n") {
		holds := true
		for _, part := range parts {
			holds = holds && strings.Contains(line, part)
		}
		if holds {
			out = append(out, line)
		}
	}
	return out
}

// TestEveryCTypeHasItsWidthOnEachTarget declares one function of C for each type of
// package `c`, calls it, and reads the module: the declaration and the call give the
// type the width that the C compiler of the target gives it, and an integer of fewer
// than 32 bits carries the mark of how it is widened, with the sign that the target's
// C gives the type. A plain `char` is the one whose sign differs between targets. On
// Linux for arm64 no value carries a mark: the C of that system widens nothing for
// its callee and promises nothing of the bits above a small result, so a mark there
// made an optimized build read bits that the function of C never set.
func TestEveryCTypeHasItsWidthOnEachTarget(t *testing.T) {
	for name, on := range everyTarget() {
		var b strings.Builder
		b.WriteString("package main\n\nimport \"c\"\n\n")
		for _, ct := range on.CTypes() {
			b.WriteString("extern func take_" + ct.Name + "(v c." + ct.Name + ") c." + ct.Name + "\n")
		}
		b.WriteString("\nfunc main() {\n\tunsafe {\n")
		for _, ct := range on.CTypes() {
			b.WriteString("\t\ttake_" + ct.Name + "(1)\n")
		}
		b.WriteString("\t}\n}\n")
		ir := irFor(t, b.String(), on)
		for _, ct := range on.CTypes() {
			ty, mark := "i"+strconv.Itoa(ct.Bits), ""
			switch {
			case ct.Float && ct.Bits == 32:
				ty = "float"
			case ct.Float:
				ty = "double"
			case name == "linux arm64":
				// No mark, whatever the width.
			case ct.Bits < 32 && ct.Signed:
				mark = "signext"
			case ct.Bits < 32:
				mark = "zeroext"
			}
			result, param := ty, ty
			if mark != "" {
				result, param = mark+" "+ty, ty+" "+mark
			}
			declared := "declare " + result + " @take_" + ct.Name + "(" + param + ") nounwind"
			if got := lines(ir, "declare", "@take_"+ct.Name+"("); len(got) != 1 || got[0] != declared {
				t.Errorf("%s: c.%s is declared as %q, want one line %q", name, ct.Name, got, declared)
			}
			called := "call " + result + " @take_" + ct.Name + "(" + param + " %"
			if got := lines(ir, called); len(got) != 1 {
				t.Errorf("%s: c.%s: want one call that starts %q, got %q", name, ct.Name, called, got)
			}
		}
	}
}

// TestNumbersOfAFixedWidthPassAsTheirNameSays holds the other numbers an `extern`
// signature may name: the width is in the name on every target, and a raw pointer is a
// `ptr`. A `uintptr` is not among them: it has 64 bits wherever the program runs, and
// C's `uintptr_t`, which is `c.uintptr_t`, has the width of a pointer.
func TestNumbersOfAFixedWidthPassAsTheirNameSays(t *testing.T) {
	text := `package main

import "unsafe"

extern func fixed(a int8, b uint8, c int16, d uint16, e int32, f uint32, g int64, h uint64, i float32, j float64, k unsafe.Pointer, l unsafe.Ptr[int16]) uint64

func main() {
	unsafe {
		fixed(1, 2, 3, 4, 5, 6, 7, 8, 9, 10, unsafe.Null, unsafe.Null)
	}
}
`
	for name, on := range everyTarget() {
		want := "declare i64 @fixed(i8 signext, i8 zeroext, i16 signext, i16 zeroext, i32, i32, i64, i64, float, double, ptr, ptr) nounwind"
		if name == "linux arm64" {
			want = "declare i64 @fixed(i8, i8, i16, i16, i32, i32, i64, i64, float, double, ptr, ptr) nounwind"
		}
		if got := lines(irFor(t, text, on), "declare", "@fixed("); len(got) != 1 || got[0] != want {
			t.Errorf("%s: declared as %q, want one line %q", name, got, want)
		}
	}
}

// TestOneDeclarationForASymbolOfTheRuntime builds a program that declares functions
// which the support routines of cb call as well. A module holds one declaration of a
// symbol, and it is the one of the routines, letter for letter: the checker held the
// program's declaration to pass the same values, so the calls of both mean the same.
func TestOneDeclarationForASymbolOfTheRuntime(t *testing.T) {
	text := `package main

import (
	"c"
	"unsafe"
)

extern func write(fd c.int, p unsafe.Ptr[byte], n c.size_t) c.ssize_t
extern func calloc(count c.size_t, size c.size_t) unsafe.Pointer
extern func free(p sink unsafe.Pointer)
extern func memcmp(a unsafe.Pointer, b unsafe.Pointer, n c.size_t) c.int

func main() {
	text := "written\n"
	unsafe {
		p := calloc(1, 8)
		println(int(memcmp(p, p, 8)))
		free(p)
		write(1, unsafe.StringData(text), c.size_t(len(text)))
	}
	println(text == "written\n")
}
`
	for name, on := range everyTarget() {
		ir := irFor(t, text, on)
		own := rtir.CFunctions(on)
		for _, symbol := range []string{"write", "calloc", "free", "memcmp"} {
			f, known := own[symbol]
			if !known {
				t.Fatalf("%s: the support routines declare no %s", name, symbol)
			}
			if got := lines(ir, "declare", "@"+symbol+"("); len(got) != 1 || got[0] != "declare "+f.Text {
				t.Errorf("%s: %s is declared as %q, want one line %q", name, symbol, got, "declare "+f.Text)
			}
		}
	}
}

// TestEveryFunctionOfCIsKept compiles a program that starts goroutines, and prints and reads numbers. No C
// file may define a function of the C library that cb calls in it.
func TestEveryFunctionOfCIsKept(t *testing.T) {
	text := `package main

func main() {
	words := make(chan float64, 2)
	go func() {
		words <- 1.5
	}()
	m := map[string]float64{"one": <-words or { 0 }}
	println(m["one"] or { 0 })
}
`
	for name, on := range everyTarget() {
		if on.WASI {
			// It has no goroutines yet.
			continue
		}
		kept := map[string]bool{}
		for _, symbol := range rtir.InAnyProgram(on) {
			kept[symbol] = true
		}
		read := readIR(irFor(t, text, on), on.System)
		if len(read.uses) < 5 {
			t.Errorf("%s: the program calls only %d functions of C", name, len(read.uses))
		}
		for _, s := range read.uses {
			if !kept[s.name] && rtir.OfSystem(s.name) == "" {
				t.Errorf("%s: a C file may define %s, which cb uses", name, s.name)
			}
		}
	}
}

// TestAFunctionOfCIsCalledInPlace reads how the function that stands for a function of
// C is defined: it is always inlined, so that a declaration no call uses asks the
// linker for nothing, and the number of the last error is read where each C library
// keeps it.
func TestAFunctionOfCIsCalledInPlace(t *testing.T) {
	text := `package main

import "c"

extern func close(fd c.int) c.int

func main() {
	unsafe {
		close(-1)
	}
	println(int(c.Errno()) != 0)
}
`
	for name, on := range everyTarget() {
		ir := irFor(t, text, on)
		if got := lines(ir, "define", "main.close", "alwaysinline"); len(got) != 1 {
			t.Errorf("%s: want the function for `close` defined once and always inlined, got %q", name, got)
		}
		where := "@__errno_location()"
		if on.System == "darwin" {
			where = "@__error()"
		}
		if got := lines(ir, "declare ptr "+where); len(got) != 1 {
			t.Errorf("%s: want one declaration of %s, got %q", name, where, got)
		}
		// The scheduler keeps the number over a turn that is given away, by two functions of its own.
		rest := regexp.MustCompile(`(?s)\ndefine internal [^\n]*@cb\.go\.(errno|fails)\(.*?\n}`).ReplaceAllString(ir, "")
		if got := lines(rest, "call ptr "+where); len(got) != 1 {
			t.Errorf("%s: want one call of %s, got %q", name, where, got)
		}
		if got := lines(ir, "load i32, ptr ", "!nosanitize !{}"); len(got) != 1 {
			t.Errorf("%s: want one read of the number, which no sanitizer looks at, got %q", name, got)
		}
		for _, other := range []string{"@__errno_location()", "@__error()"} {
			if other != where && strings.Contains(ir, other) {
				t.Errorf("%s: the module names %s, which is another system's", name, other)
			}
		}
	}
}
