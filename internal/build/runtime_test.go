package build

import (
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/check"
	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/drop"
	"github.com/comeback-lang/comeback/internal/emit"
	"github.com/comeback-lang/comeback/internal/load"
	"github.com/comeback-lang/comeback/internal/lower"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/own"
	"github.com/comeback-lang/comeback/internal/rtir"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/target"
	"github.com/comeback-lang/comeback/internal/types"
)

// every is the targets cb builds for.
var every = []target.Target{
	{System: "linux", Processor: "amd64", Layout: target.Native.Layout},
	{System: "linux", Processor: "arm64", Layout: target.Native.Layout},
	{System: "darwin", Processor: "amd64", Layout: target.Native.Layout},
	{System: "darwin", Processor: "arm64", Layout: target.Native.Layout},
	target.Wasm32,
}

// withRuntime returns the MIR of a program of one file with the whole package `runtime`,
// where a build keeps what the program reaches of it.
func withRuntime(t *testing.T, text string, on target.Target) (mir.Program, int32) {
	t.Helper()
	prog, found := load.Single(source.New("p.cb", text), on)
	toks, diags := syntax.Lex(prog.File)
	tree, parsed := syntax.Parse(prog.File, toks)
	diags = append(append(diags, parsed...), found...)
	packages, imports := []check.Package{}, []check.Import{}
	held := int32(-1)
	for i, p := range prog.Packages {
		if p.Held {
			held = int32(i)
		}
		packages = append(packages, check.Package{Path: p.Path, Name: p.Name, Files: p.Files, Builtin: p.Builtin, Held: p.Held})
		for _, imp := range p.Imports {
			imports = append(imports, check.Import{At: imp.Span.Start, Package: imp.Package})
		}
	}
	if len(diags) == 0 {
		var info check.Info
		tree, info, diags = check.CheckProgram(tree, packages, imports, prog.Target, on)
		if len(diags) == 0 {
			return lower.Lower(tree, info, false), held
		}
	}
	t.Fatalf("%s/%s:\n%s", on.System, on.Processor, rendered(prog.File, diags))
	return mir.Program{}, held
}

// rendered returns what a list of diagnostics looks like for a person.
func rendered(file source.File, diags []diag.Diagnostic) string {
	out := []string{}
	for _, d := range diags {
		out = append(out, diag.Render(file, d))
	}
	return strings.Join(out, "\n")
}

// TestRuntimeIsCorrectOnEveryTarget sends all of the package `runtime` through every pass,
// for every target: a program only has the part of it that it reaches, and a mistake in
// the rest would wait for the first program that needs it.
func TestRuntimeIsCorrectOnEveryTarget(t *testing.T) {
	for _, on := range every {
		program, _ := withRuntime(t, "package main\n\nfunc main() {}\n", on)
		name := on.System + "/" + on.Processor
		if problems := mir.Verify(program); len(problems) > 0 {
			t.Errorf("%s: the verifier found %v", name, problems)
			continue
		}
		if found := own.Check(program); len(found) > 0 {
			t.Errorf("%s:\n%s", name, rendered(program.File, found))
			continue
		}
		program = drop.Elaborate(program)
		problems := append(append(mir.Verify(program), mir.VerifyFrees(program)...), mir.VerifyBorrows(program)...)
		if len(problems) > 0 {
			t.Errorf("%s: the verifier found %v", name, problems)
			continue
		}
		if len(program.Start) > 0 {
			t.Errorf("%s: the package gives a variable a value or has an `init`, and nothing says when that runs", name)
		}
	}
}

// TestEmitterFindsWhatItCallsOfRuntime emits, for every target, a program that does all of
// what the package `runtime` is there for, and looks for each function of it that the
// emitter calls by name.
func TestEmitterFindsWhatItCallsOfRuntime(t *testing.T) {
	const whole = `package main

import "unsafe"

type State enum {
	Idle
	Busy
}

func name(s State) string {
	switch s {
	case Idle:
		return "idle"
	case Busy:
		return "busy"
	}
}

func main() {
	defer func() { recover() }()
	defer func() { panic("again") }()
	var x, y any = []int{1}, []int{2}
	println(x == y)
	a := []int{1}
	println(a[len(a)])
	s := Idle
	unsafe { *unsafe.Ptr[int](unsafe.Addr(&s)) = 7 }
	println(name(s))
	go println(name(s))
	ch := make(chan []int, 2)
	ch <- []int{len(ch), cap(ch)}
	close(ch)
	for v := range ch {
		println(len(v))
	}
	select {
	case v := <-ch:
		println(v == none)
	default:
	}
	panic(1)
}
`
	for _, on := range every {
		text := whole
		if on.WASI {
			// There are no goroutines, and nothing makes a channel or waits at several. A function
			// may be given one.
			text = strings.Replace(text, "\tgo println(name(s))\n", "", 1)
			text = strings.Replace(text, "ch := make(chan []int, 2)", "var none (chan []int)? = none\n\tch := none or { return }", 1)
			text = strings.Replace(text, "\tselect {\n\tcase v := <-ch:\n\t\tprintln(v == none)\n\tdefault:\n\t}\n", "", 1)
		}
		program, held := withRuntime(t, text, on)
		ir := emit.Emit(drop.Elaborate(mir.Reached(program, held, emit.Roots())), emit.Options{Target: on})
		for _, root := range emit.Roots() {
			there := false
			for _, f := range program.Funcs {
				there = there || f.Name == root
			}
			if there != strings.Contains(ir, "define internal void @"+root+"(") {
				t.Errorf("%s/%s: `%s` is in the package: %v, and not so in the module", on.System, on.Processor, root, there)
			}
		}
	}
}

// TestProgramKeepsWhatItReachesOfRuntime holds what a build keeps of the package: nothing
// for a program that uses nothing of it, and, from one function on, what that function
// calls and the methods of the types of the package. The program's own functions stay,
// used or not, and every index that names one still does.
func TestProgramKeepsWhatItReachesOfRuntime(t *testing.T) {
	text := "package main\n\ntype box struct{ n int }\n\nfunc (b box) Get() int { return b.n }\n\nfunc unused() {}\n\nfunc main() {\n\tf := func(n int) int { return box{n: n}.Get() }\n\tdefer println(f(1))\n\tprintln(f(2))\n}\n"
	program, held := withRuntime(t, text, target.Native)
	names := func(p mir.Program) (string, string) {
		own, runtime := []string{}, []string{}
		for _, f := range p.Funcs {
			if f.Pkg == held {
				runtime = append(runtime, f.Name)
			} else {
				own = append(own, f.Name)
			}
		}
		return strings.Join(own, " "), strings.Join(runtime, " ")
	}
	before, _ := names(program)
	none := mir.Reached(program, held, []string{})
	if got, kept := names(none); got != before || kept != "" {
		t.Errorf("without a root the program has %q and keeps %q of the package", got, kept)
	}
	some := mir.Reached(program, held, []string{"runtime.number"})
	got, kept := names(some)
	if got != before || !strings.Contains(kept, "runtime.digits") || !strings.Contains(kept, "runtime.boundsError.Error") {
		t.Errorf("from `number` on, the program has %q and keeps %q of the package", got, kept)
	}
	for _, p := range []mir.Program{none, some} {
		if problems := mir.Verify(p); len(problems) > 0 {
			t.Errorf("the verifier found %v", problems)
		}
		if p.Funcs[p.Main].Name != "main.main" {
			t.Errorf("the program starts in %s", p.Funcs[p.Main].Name)
		}
		if shown, whole := strings.Count(mir.Text(p), "main.box.Get("), strings.Count(mir.Text(program), "main.box.Get("); shown != whole {
			t.Errorf("%d places name the method, and %d did", shown, whole)
		}
	}
}

// TestRecordsOfGoroutines: the emitter lays out the top of every stack, and the routines that
// switch between two of them read and write there. The package says what stands where.
func TestRecordsOfGoroutines(t *testing.T) {
	for _, on := range every {
		if on.WASI {
			continue // no program has a goroutine beside the first
		}
		program, _ := withRuntime(t, "package main\n\nfunc main() {}\n", on)
		T := program.Types
		structs := map[string]types.Type{}
		for x := types.Type(0); int(x) < T.NumTypes(); x++ {
			if T.Kind(x) == types.KindNamed {
				structs[T.Name(x)] = x
			}
		}
		if size := T.Size(structs["routine"], on.Layout); size != rtir.StackRecord {
			t.Errorf("%s/%s: a `routine` takes %d bytes, and the top of a stack has %d for it", on.System, on.Processor, size, rtir.StackRecord)
		}
		if size := T.Size(structs["scheduler"], on.Layout); size == 0 || size > rtir.ScheduleStorage {
			t.Errorf("%s/%s: the `scheduler` takes %d bytes, and the storage has %d", on.System, on.Processor, size, rtir.ScheduleStorage)
		}
		// The values of a channel begin behind its record, in the same storage.
		const channelSize = 96
		if size := T.Size(structs["channel"], on.Layout); (size+15)&^15 != channelSize {
			t.Errorf("%s/%s: a `channel` takes %d bytes, and channelSize says %d", on.System, on.Processor, size, channelSize)
		}
		if size := T.Size(structs["waiter"], on.Layout); size != 8*rtir.WaiterWords {
			t.Errorf("%s/%s: a `waiter` takes %d bytes, and the emitter gives it %d", on.System, on.Processor, size, 8*rtir.WaiterWords)
		}
		// The routines and the emitter find these fields by where they stand.
		for _, field := range []struct {
			record, name string
			at           int64
		}{
			{"routine", "sp", 0},
			{"routine", "kept", 8},
			{"routine", "limit", rtir.StackRecord - rtir.StackLimit},
			{"routine", "asks", rtir.StackAsks},
			{"routine", "asksN", rtir.StackAsks + 8},
			{"routine", "starts", rtir.StackStarts},
			{"routine", "least", rtir.StackRecord - rtir.StackLeast},
			{"waiter", "guard", 0},
			{"waiter", "value", rtir.WaiterValue},
			{"waiter", "sends", rtir.WaiterSends},
			{"waiter", "done", rtir.WaiterDone},
			{"channel", "lock", 0},
			{"worker", "home", 0},
			{"worker", "faults", 8},
		} {
			form, at := T.Underlying(structs[field.record]), int64(-1)
			for i := 0; i < T.NumFields(form); i++ {
				if T.Field(form, i).Name == field.name {
					at = T.Offset(form, i, on.Layout)
				}
			}
			if at != field.at {
				t.Errorf("%s/%s: `%s` stands at %d of a `%s`, and is looked for at %d", on.System, on.Processor, field.name, at, field.record, field.at)
			}
		}
	}
}

// TestReportFitsItsStorage: the report of a fatal error is kept in storage that the
// emitter sets aside, and the package says what is in it.
func TestReportFitsItsStorage(t *testing.T) {
	for _, on := range every {
		if on.WASI {
			continue // nothing unwinds there, and no report is kept
		}
		program, _ := withRuntime(t, "package main\n\nfunc main() {}\n", on)
		size := int64(0)
		for x := types.Type(0); int(x) < program.Types.NumTypes(); x++ {
			if program.Types.Kind(x) == types.KindNamed && program.Types.Name(x) == "reporting" {
				size = program.Types.Size(x, on.Layout)
			}
		}
		if size == 0 || size > rtir.SpareStorage {
			t.Errorf("%s/%s: a `reporting` takes %d bytes, and the storage has %d", on.System, on.Processor, size, rtir.SpareStorage)
		}
	}
}
