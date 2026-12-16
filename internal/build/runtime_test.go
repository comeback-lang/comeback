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
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/target"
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
			return lower.Lower(tree, info), held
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
		if text := emit.Emit(program, emit.Options{Target: on}); !strings.Contains(text, "@runtime.digits(") {
			t.Errorf("%s: the module lacks the functions of the package", name)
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
