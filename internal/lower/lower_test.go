package lower

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/check"
	"github.com/comeback-lang/comeback/internal/load"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/syntax"
	on "github.com/comeback-lang/comeback/internal/target"
)

// lowerFile lowers the program of one file, which must be correct, with the package
// `runtime` that every program is compiled with.
func lowerFile(t *testing.T, path string) mir.Program {
	t.Helper()
	prog, diags := load.Load([]string{path}, on.Native)
	toks, lexDiags := syntax.Lex(prog.File)
	tree, parseDiags := syntax.Parse(prog.File, toks)
	if len(diags)+len(lexDiags)+len(parseDiags) != 0 {
		t.Fatalf("%s does not parse", path)
	}
	packages, imports := []check.Package{}, []check.Import{}
	for _, p := range prog.Packages {
		packages = append(packages, check.Package{Path: p.Path, Name: p.Name, Files: p.Files, Builtin: p.Builtin, Held: p.Held})
		for _, imp := range p.Imports {
			imports = append(imports, check.Import{At: imp.Span.Start, Package: imp.Package})
		}
	}
	tree, info, diags := check.CheckProgram(tree, packages, imports, prog.Target, on.Native)
	if len(diags) != 0 {
		t.Fatalf("%s: %s", path, diags[0].Message)
	}
	return Lower(tree, info, false)
}

// TestRunProgramsVerify lowers every program of the run suite and expects MIR the
// verifier finds nothing wrong with.
func TestRunProgramsVerify(t *testing.T) {
	paths, err := filepath.Glob("../../tests/run/*.cb")
	if err != nil {
		t.Fatal(err)
	}
	more, err := filepath.Glob("../../tests/mir/*.cb")
	if err != nil {
		t.Fatal(err)
	}
	paths = append(paths, more...)
	if len(paths) == 0 {
		t.Fatal("no programs found")
	}
	for _, path := range paths {
		p := lowerFile(t, path)
		if problems := mir.Verify(p); len(problems) > 0 {
			t.Errorf("%s:\n  %s", path, strings.Join(problems, "\n  "))
		}
		if os.Getenv("CB_SHOW_MIR") == filepath.Base(path) {
			t.Log("\n" + mir.Text(p))
		}
	}
}

// TestFunctionReceiverIsReadOnly pins what the second net holds a method to whose
// receiver is a function, or an optional of one: the receiver is lent for reading, so
// the method cannot call it, whatever the checker let through.
func TestFunctionReceiverIsReadOnly(t *testing.T) {
	src := `package main

type Fn mutating func(int)

type Hook (mutating func(int))?

func (f Fn) Fire() int { return 1 }

func (h Hook) Fire() int { return 2 }

func main() {
	var f Fn = func(v int) { println(v) }
	var h Hook = func(v int) { println(v) }
	println(f.Fire(), h.Fire())
}
`
	path := filepath.Join(t.TempDir(), "receiver.cb")
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	p := lowerFile(t, path)
	seen := 0
	for _, f := range p.Funcs {
		if !strings.HasSuffix(f.Name, ".Fire") {
			continue
		}
		seen++
		if recv := f.Locals[f.Params[0]]; !recv.ReadOnly {
			t.Errorf("%s: the receiver, of type %s, is not marked as lent for reading", f.Name, p.Types.String(recv.Type))
		}
	}
	if seen != 2 {
		t.Fatalf("found %d methods named Fire, and expected 2", seen)
	}
}

// TestTablesOfTheCheckerAreReadThroughTheView holds the lowerer to one rule: what the
// checker recorded about a function with type parameters is recorded once, for the
// parameters, and a function that is lowered for a list of type arguments reads it with
// the arguments in their place. The methods of subst.go do that; a read of one of the
// tables anywhere else would hand a type parameter to MIR.
func TestTablesOfTheCheckerAreReadThroughTheView(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	read := 0
	for _, name := range files {
		if name == "subst.go" || strings.HasSuffix(name, "_test.go") {
			continue
		}
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		read++
		for i, line := range strings.Split(string(data), "\n") {
			for _, table := range []string{"Objects", "TypeOf", "Convs", "Selections", "Calls"} {
				if strings.Contains(line, "l.info."+table+"[") || strings.Contains(line, "range l.info."+table) {
					t.Errorf("%s:%d reads the table %s of the checker directly; read it through the methods of subst.go", name, i+1, table)
				}
			}
		}
	}
	if read == 0 {
		t.Fatal("no file of the lowerer was read")
	}
}
