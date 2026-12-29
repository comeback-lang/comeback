package build

import (
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/target"
)

// calledProgram has functions that C calls, which come to the package variables in different ways.
const calledProgram = `package main

import "c"

extern func run(f c.Func[func(c.int) c.int]) c.int

var limits = []int{base(), 2}

var count int

type noted struct {
	at int
}

func (n inout noted) cleanup() {
	n.at = len(names)
}

var names = []string{"one", "two"}

func base() int {
	return 7
}

func limitAt(at int) int {
	return limits[at]
}

//cb:symbol app_plain
extern func plain(n c.int) c.int {
	return n * 2
}

//cb:symbol app_counts
extern func counts(n c.int) c.int {
	return n + c.int(count)
}

//cb:symbol app_limit
extern func limit(at c.int) c.int {
	return c.int(limitAt(int(at)))
}

//cb:symbol app_notes
extern func notes(at c.int) c.int {
	n := noted{at: int(at)}
	return c.int(n.at)
}

extern func given(at c.int) c.int {
	return c.int(limitAt(int(at)))
}

extern func handed(at c.int) c.int {
	return c.int(limitAt(int(at)))
}

//cb:symbol app_gives
extern func gives() c.Func[func(c.int) c.int] {
	return handed
}

func main() {
	unsafe { println(int(run(given))) }
}
`

// TestCalledFunctionsAwaitTheirValues holds what a function that C calls waits for: the last value that a package
// variable gets of those which it uses, itself, through what it calls, or in a cleanup method.
func TestCalledFunctionsAwaitTheirValues(t *testing.T) {
	for name, want := range map[string]string{
		"main.plain":  "",
		"main.counts": "",
		"main.limit":  "main.limits",
		"main.notes":  "main.names",
		// Whoever takes the address uses what the function uses, so the variables have their values by then.
		"main.given": "",
		// An address that a function with a name for C gives away has nobody that names it before.
		"main.handed": "main.limits",
	} {
		program, _ := withRuntime(t, calledProgram, target.Native)
		awaits := mir.Awaits(program)
		got := "no such function"
		for at, f := range program.Funcs {
			if f.Name != name {
				continue
			}
			got = ""
			if n := awaits.For[at]; n > 0 {
				stage := awaits.Stages[n-1]
				if stage.Block < 0 {
					got = "the end of " + program.Funcs[stage.Func].Name
				} else {
					got = program.Globals[program.Funcs[stage.Func].Blocks[stage.Block].Stmts[stage.Stmt].Dest.Root].Name
				}
			}
		}
		if got != want {
			t.Errorf("%s waits for %q, want %q", name, got, want)
		}
	}
}

// TestTheBorderLooksWhereItIs holds what a function does first that C has called: it finds out whether a goroutine of
// the program runs there. Whatever reads the record of the goroutine comes behind that, the check of the stack
// included, since on any other stack it would read what lies there.
func TestTheBorderLooksWhereItIs(t *testing.T) {
	for name, on := range everyTarget() {
		ir := irFor(t, calledProgram, on)
		for _, symbol := range []string{"app_plain", "app_limit", "main.given"} {
			as := "@" + symbol + "("
			if !strings.HasPrefix(symbol, "app_") {
				as = "@" + symbol + "$called("
			}
			body := ""
			for _, f := range strings.Split(ir, "\ndefine ")[1:] {
				if head, _, _ := strings.Cut(f, "\n"); strings.Contains(head, as) {
					body, _, _ = strings.Cut(f, "\n}\n")
				}
			}
			if body == "" {
				t.Errorf("%s: no function `%s` for C", name, symbol)
				continue
			}
			head, _, _ := strings.Cut(body, "\n")
			if want := map[bool]string{true: "hidden i32 ", false: "internal i32 "}[strings.HasPrefix(symbol, "app_")]; !strings.Contains(head, want) {
				t.Errorf("%s: `%s` begins with %q, want it to be %q", name, symbol, head, want)
			}
			first := ""
			for _, line := range strings.Split(body, "\n")[1:] {
				if line = strings.TrimSpace(line); line != "" && !strings.HasSuffix(line, ":") && !strings.Contains(line, " = alloca ") {
					first = line
					break
				}
			}
			if !on.WASI && !strings.HasPrefix(first, "call void @cb.called.here(") {
				t.Errorf("%s: `%s` begins with %q, want the look at where it is", name, symbol, first)
			}
			if strings.Contains(body, "@llvm.frameaddress") {
				t.Errorf("%s: `%s` asks for its stack itself", name, symbol)
			}
			begun := strings.Contains(body, "@cb.called.begun")
			if want := symbol == "app_limit"; begun != want {
				t.Errorf("%s: `%s` looks whether the variables have their values: %v, want %v", name, symbol, begun, want)
			}
		}
	}
}
