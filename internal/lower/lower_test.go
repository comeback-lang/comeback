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
	"github.com/comeback-lang/comeback/internal/types"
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
		if strings.HasPrefix(filepath.Base(path), "header") {
			// clang reads the header that it imports, which the tests of internal/build ask it for.
			continue
		}
		t.Run(filepath.Base(path), func(t *testing.T) {
			t.Parallel()
			p := lowerFile(t, path)
			if problems := mir.Verify(p); len(problems) > 0 {
				t.Errorf("%s:\n  %s", path, strings.Join(problems, "\n  "))
			}
			if os.Getenv("CB_SHOW_MIR") == filepath.Base(path) {
				t.Log("\n" + mir.Text(p))
			}
		})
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

// TestOnceLiteralEmptiesItsSlot pins what makes it safe that a function literal gives away
// what it captured, whatever the rules on moves let through: the literal takes the value out
// of its slot and leaves nothing there, and a second call, which finds nothing, panics. A
// literal that reads the same variable has no slot and is lent it.
func TestOnceLiteralEmptiesItsSlot(t *testing.T) {
	src := `package main

type File struct {
	n int
}

func (f inout File) cleanup() {
	println(f.n)
}

func eat(f sink File) {
}

func run(f once func()) {
	f()
}

func gives() {
	f := File{1}
	run(func() { eat(f) })
}

func reads() {
	f := File{2}
	run(func() { println(f.n) })
}

func waits(yes bool) {
	f := File{3}
	if yes {
		defer run(func() { eat(f) })
	}
	println("last")
}

func main() {
	gives()
	reads()
	waits(true)
}
`
	path := filepath.Join(t.TempDir(), "once.cb")
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	p := lowerFile(t, path)
	taken := map[string]bool{"main.gives.func1": true, "main.reads.func1": false, "main.waits.func1": true}
	seen := 0
	for _, f := range p.Funcs {
		want, ok := taken[f.Name]
		if !ok {
			continue
		}
		seen++
		emptied, panics := false, false
		for _, b := range f.Blocks {
			for _, s := range b.Stmts {
				if s.Rv == mir.RvReplace && s.Base.Root == f.Params[0] && len(s.Base.Proj) == 0 {
					emptied = true
				}
			}
			if b.Term.Kind == mir.TermPanic {
				panics = true
			}
		}
		slot := p.Types.Kind(f.Locals[f.Params[0]].Type) == types.KindOptional
		if slot != want || emptied != want || panics != want {
			t.Errorf("%s: has a slot %v, empties it %v, panics at a second call %v, want %v for each", f.Name, slot, emptied, panics, want)
		}
		if !f.Once {
			t.Errorf("%s: not marked as a function that is called at most once", f.Name)
		}
	}
	if seen != len(taken) {
		t.Fatalf("found %d of %d literals", seen, len(taken))
	}
	// The slot of a literal that a deferred call is lent goes to the call, which owns what
	// the literal took over: nothing of it stays in the function.
	for _, f := range p.Funcs {
		if f.Name != "main.waits" {
			continue
		}
		made, given := 0, 0
		for _, b := range f.Blocks {
			for _, s := range b.Stmts {
				if s.Kind == mir.StmtAssign && s.Rv == mir.RvBuild && f.Locals[s.Dest.Root].Slot {
					made++
				}
				if s.Kind == mir.StmtAssign && s.Rv == mir.RvDefer {
					for k, o := range s.Args {
						if o.Kind == mir.OperandMove && s.Passes[k] == mir.PassMove && f.Locals[o.Place.Root].Slot {
							given++
						}
					}
				}
			}
		}
		if made != 1 || given != 1 {
			t.Errorf("main.waits: %d slots are made and %d are given to the deferred call, want one of each", made, given)
		}
	}
}

// TestADeferredCallWaitsOnlyWhereItHasTo holds a deferred call to what it costs: a variable that the
// function needs after the statement waits in a holder, and one that it does not need goes to the call
// at the statement, whatever the text of the program looks like.
func TestADeferredCallWaitsOnlyWhereItHasTo(t *testing.T) {
	src := `package main

type File struct {
	n int
}

func (f inout File) cleanup() {
	println(f.n)
}

func eat(f sink File) {
}

func waitsForUse() {
	f := File{1}
	defer eat(f)
	println(f.n)
}

func waitsOnOneWay(yes bool) {
	f := File{2}
	defer eat(f)
	if yes {
		f.n++
	}
}

func goesAtOnce() {
	f := File{3}
	println(f.n)
	defer eat(f)
	println("last")
}

func goesBeforeAnotherValue() {
	f := File{4}
	defer eat(f)
	f = File{5}
	println(f.n)
}

func goesThoughNamedBelow(yes bool) {
	f := File{6}
	if yes {
		defer eat(f)
		return
	}
	println(f.n)
}

func goesInATurn() {
	for i := range 3 {
		f := File{i}
		defer eat(f)
	}
}

func main() {
	waitsForUse()
	waitsOnOneWay(true)
	goesAtOnce()
	goesBeforeAnotherValue()
	goesThoughNamedBelow(true)
	goesInATurn()
}
`
	path := filepath.Join(t.TempDir(), "waits.cb")
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	p := lowerFile(t, path)
	want := map[string]bool{"main.waitsForUse": true, "main.waitsOnOneWay": true, "main.goesAtOnce": false, "main.goesBeforeAnotherValue": false, "main.goesThoughNamedBelow": false, "main.goesInATurn": false}
	seen := 0
	for _, f := range p.Funcs {
		waits, ok := want[f.Name]
		if !ok {
			continue
		}
		seen++
		holders := 0
		for _, l := range f.Locals {
			if l.Holder != mir.NotHolder {
				holders++
			}
		}
		for _, b := range f.Blocks {
			for _, s := range b.Stmts {
				if s.Kind != mir.StmtAssign || s.Rv != mir.RvDefer {
					continue
				}
				if waits && s.Passes[0] != mir.PassInout || !waits && s.Passes[0] != mir.PassMove {
					t.Errorf("%s: the deferred call is given its value with pass %d", f.Name, s.Passes[0])
				}
			}
		}
		if waits != (holders == 1) || holders > 1 {
			t.Errorf("%s: has %d holders", f.Name, holders)
		}
	}
	if seen != len(want) {
		t.Fatalf("found %d of %d functions", seen, len(want))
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
