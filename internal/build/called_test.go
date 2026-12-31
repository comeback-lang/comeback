package build

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/emit"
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

// neverProgram gives functions to C, each once more than the header of a real program would say of it.
const neverProgram = `package main

import "c"

extern func run(f c.Func[func(c.int)])

var limits = []int{3, 2}

extern func returns(n c.int) {
	println(limits[int(n)])
}

extern func again(n c.int) {
	unsafe { run(again) }
	if n == 0 {
		return
	}
	unsafe { run(returns) }
}

extern func stops(n c.int) {
	for {
	}
}

extern func fails(n c.int) {
	panic("fails")
}

extern func declared(n c.int) {}

extern func recovers(n c.int) {
	defer func() { recover() }()
	panic("recovers")
}

//cb:symbol app_named
extern func named(n c.int) {
	println(int(n))
}

func main() {
	unsafe {
		run(again)
		run(stops)
		run(fails)
		run(declared)
		run(recovers)
		run(named)
		run(returns)
	}
}
`

// formsProgram gives functions of three types to C, and looks at pointers of several types.
const formsProgram = `package main

import (
	"c"
	"unsafe"
)

extern func run(f c.Func[func(c.int)])
extern func far(f c.Func[func(c.long)])
extern func odd(f c.Func[func(c.char)])

extern func small(n c.int) {
	println(int(n))
}

extern func large(n c.long) {
	println(int(n))
}

extern func other(n c.char) {
	println(int(n))
}

func same(a c.Func[func(c.int)], b c.Func[func(c.int)]) bool { return a == b }

func alike(a c.Func[func(c.uint)], b c.Func[func(c.uint)]) bool { return a == b }

func raw(a unsafe.Pointer, b unsafe.Pointer) bool { return a != b }

func given(a c.Func[func(c.int)]) unsafe.Pointer {
	unsafe { return unsafe.Pointer(a) }
}

func number(a unsafe.Pointer) uintptr { return uintptr(a) }

func typed(a unsafe.Pointer) unsafe.Ptr[c.int] { return unsafe.Ptr[c.int](a) }

func places(a unsafe.Ptr[c.int], b unsafe.Ptr[c.int]) bool { return a == b }

func main() {
	unsafe {
		run(small)
		far(large)
		odd(other)
		to := c.Func[func(c.uint)](c.Func[func(c.int)](small))
		println(same(small, small), alike(to, to), raw(unsafe.Pointer(to), unsafe.Pointer(other)), places(typed(given(small)), typed(given(small))), number(given(small)) == 0)
	}
}
`

// TestTwoForms: only a program that gives a function to C in two forms asks for the first one, wherever it compares two
// pointers to functions. Pointers of all other types are compared as they are.
func TestTwoForms(t *testing.T) {
	program, _ := withRuntime(t, formsProgram, target.Native)
	// marked has the pointer that each of some functions is given for first as one to a function that never returns.
	marked := func(names []string) mir.Program {
		p, seen := program, []string{}
		p.Funcs = []mir.Func{}
		for _, f := range program.Funcs {
			blocks := []mir.Block{}
			for _, b := range f.Blocks {
				stmts := []mir.Stmt{}
				for _, s := range b.Stmts {
					name := strings.TrimPrefix(program.Funcs[s.Func].Name, "main.")
					if s.Rv == mir.RvCode && slices.Contains(names, name) && !slices.Contains(seen, name) {
						s.Flag, seen = true, append(seen, name)
					}
					stmts = append(stmts, s)
				}
				b.Stmts = stmts
				blocks = append(blocks, b)
			}
			f.Blocks = blocks
			p.Funcs = append(p.Funcs, f)
		}
		return mir.NeverBack(p)
	}
	for _, c := range []struct{ names, forms, asks string }{
		{"", "", "same 0 alike 0 raw 0 given 0 number 0 typed 0 places 0"},
		{"small", "small", "same 2 alike 2 raw 0 given 0 number 0 typed 0 places 0"},
		{"large", "", "same 0 alike 0 raw 0 given 0 number 0 typed 0 places 0"}, // C has it at the second address alone
		{"other", "other", "same 2 alike 2 raw 0 given 0 number 0 typed 0 places 0"},
		{"small other", "other, small", "same 4 alike 4 raw 0 given 0 number 0 typed 0 places 0"},
	} {
		p := marked(strings.Fields(c.names))
		forms := []string{}
		for _, form := range p.TwoForms() {
			first, second := p.Funcs[form[0]].Name, p.Funcs[form[1]].Name
			if second != first+"$never" {
				t.Errorf("`%s` is told to be `%s`", second, first)
			}
			forms = append(forms, strings.TrimPrefix(first, "main."))
		}
		slices.Sort(forms)
		if got := strings.Join(forms, ", "); got != c.forms {
			t.Errorf("with `%s` given: got the forms %s, want %s", c.names, got, c.forms)
		}
		asks, all := []string{}, emit.Emit(p, emit.Options{})
		for _, name := range []string{"same", "alike", "raw", "given", "number", "typed", "places"} {
			_, text, is := strings.Cut(all, " @main."+name+"(ptr ")
			if !is {
				t.Fatalf("no function `%s`", name)
			}
			text, _, _ = strings.Cut(text, "\n}")
			asks = append(asks, name+" "+strconv.Itoa(strings.Count(text, "select i1")))
		}
		for _, f := range strings.Split(all, "\ndefine ") {
			if head, _, _ := strings.Cut(f, "\n"); strings.Contains(head, " @runtime.") && strings.Contains(f, "$never") {
				t.Errorf("with `%s` given: the package `runtime` asks for the first form in %s", c.names, head)
			}
		}
		if got := strings.Join(asks, " "); got != c.asks {
			t.Errorf("with `%s` given: got %s, want %s", c.names, got, c.asks)
		}
	}
}

// TestPlacesOfAReport: the report of a function that returns to C names the places at which C was given it, up to three of
// them and how many there are more.
func TestPlacesOfAReport(t *testing.T) {
	for n, want := range []string{"", "8:6", "8:6 and 9:6", "8:6, 9:6 and 10:6", "8:6, 9:6, 10:6 and 11:6", "8:6, 9:6, 10:6 and 2 more places", "8:6, 9:6, 10:6 and 3 more places"} {
		if n == 0 {
			continue
		}
		program, _ := withRuntime(t, "package main\n\nimport \"c\"\n\nextern func run(f c.Func[func(c.int)])\nextern func back(n c.int) {}\nfunc main() { unsafe {\n"+strings.Repeat("\trun(back)\n", n)+"} }\n", target.Native)
		for i, f := range program.Funcs {
			for b, block := range f.Blocks {
				for k, s := range block.Stmts {
					if s.Rv == mir.RvCode && f.Name == "main.main" {
						program.Funcs[i].Blocks[b].Stmts[k].Flag = true
					}
				}
			}
		}
		got := []string{}
		for _, line := range strings.Split(emit.Emit(mir.NeverBack(program), emit.Options{}), "\n") {
			if _, list, is := strings.Cut(line, ` c"p.cb:`); is {
				got = append(got, strings.ReplaceAll(strings.TrimSuffix(list, `"`), "p.cb:", ""))
			}
		}
		if len(got) != 1 || got[0] != want {
			t.Errorf("given at %d places: the report names %q, want %q", n, got, want)
		}
	}
}

// TestNeverBack holds what C gets for a pointer behind which nothing may return: a second form of each function that may,
// which ends the program there. One that never returns is given as it is, and the first form stays for all other calls.
func TestNeverBack(t *testing.T) {
	program, _ := withRuntime(t, neverProgram, target.Native)
	if got := mir.NeverBack(program); len(got.Funcs) != len(program.Funcs) {
		t.Errorf("%d functions more, though no header says anything", len(got.Funcs)-len(program.Funcs))
	}
	// As a header may say of the parameter, and of one function by its name.
	program.Funcs[funcNamed(t, program, "main.declared")].NoReturn = true
	for i, f := range program.Funcs {
		for b, block := range f.Blocks {
			for k, s := range block.Stmts {
				if s.Rv == mir.RvCode && strings.HasPrefix(f.Name, "main.") {
					program.Funcs[i].Blocks[b].Stmts[k].Flag = true
				}
			}
		}
	}
	before := mir.Text(program)
	after := mir.NeverBack(program)
	if mir.Text(program) != before {
		t.Error("the program itself was changed")
	}
	forms := ""
	for _, f := range after.Funcs[len(program.Funcs):] {
		if !f.NoReturn || f.Symbol != "" || !f.Called {
			t.Errorf("`%s` returns to C", f.Name)
		}
		forms += f.Name + " of " + f.Part + "\n"
	}
	if want := "main.again$never of main.again\nmain.returns$never of main.returns\nmain.recovers$never of main.recovers\nmain.named$never of main.named\n"; forms != want {
		t.Errorf("got the forms\n%s\nwant\n%s", forms, want)
	}
	given := ""
	for _, f := range after.Funcs {
		for _, block := range f.Blocks {
			for _, s := range block.Stmts {
				if s.Kind == mir.StmtAssign && s.Rv == mir.RvCode && strings.HasPrefix(f.Name, "main.") {
					given += strings.TrimPrefix(f.Name, "main.") + " gives " + strings.TrimPrefix(after.Funcs[s.Func].Name, "main.") + "\n"
				}
			}
		}
	}
	want := "again gives again$never\nagain gives returns$never\n"
	want += "main gives again$never\nmain gives stops\nmain gives fails\nmain gives declared\nmain gives recovers$never\nmain gives named$never\nmain gives returns$never\n"
	want += "again$never gives again$never\nagain$never gives returns$never\n"
	if given != want {
		t.Errorf("got\n%s\nwant\n%s", given, want)
	}
	places := ""
	for _, f := range after.Funcs[len(program.Funcs):] {
		places += strings.TrimPrefix(f.Part, "main.")
		for i, at := range f.Given {
			if i > 0 && at.Start <= f.Given[i-1].Start {
				t.Errorf("the places of `%s` are not in the order of the text, each one once", f.Name)
			}
			_, line, _ := program.File.Where(at.Start)
			places += " " + strconv.Itoa(line)
		}
		places += "\n"
	}
	if want := "again 14 44\nreturns 18 50\nrecovers 48\nnamed 49\n"; places != want {
		t.Errorf("got the places\n%s\nwant\n%s", places, want)
	}
	awaits := mir.Awaits(after)
	for i, f := range after.Funcs {
		if name, is := strings.CutSuffix(f.Name, "$never"); is && awaits.For[i] != awaits.For[funcNamed(t, after, name)] {
			t.Errorf("`%s` waits for another package variable than the function that it is a form of", f.Name)
		}
	}
}
