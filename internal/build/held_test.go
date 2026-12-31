package build

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/check"
	"github.com/comeback-lang/comeback/internal/drop"
	"github.com/comeback-lang/comeback/internal/emit"
	"github.com/comeback-lang/comeback/internal/load"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/own"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/target"
)

// importsAll is a program that imports every package that cb holds, and has an instance of a function of
// one of them.
const importsAll = `package main

import (
	"arena"
	"c"
	"iter"
	"sync"
	"sync/atomic"
)

type Held struct {
	names arena.Arena[string]
	text  c.Text
	group sync.WaitGroup
	count atomic.Int64
}

func first(s inout iter.Seq[int]) int {
	for x := range s {
		return x
	}
	return 0
}

func main() {
	var a arena.Arena[string]
	name := "a"
	name += "b"
	h := a.Insert(name)
	println(a.Get(h) or { return })
	for _, held := range a.All() {
		println(held)
	}
	println(a.Remove(h) or { return })
	var log arena.Log[string]
	parts := []string{"c"}
	println(log.PushAll(parts).Len())
	xs := []int{1, 2}
	for i := range xs {
		println(xs[i])
	}
}
`

// withAllHeld returns the MIR of a program with every function of the packages that cb holds, as
// lowering wrote it.
func withAllHeld(t *testing.T, on target.Target, turns bool) mir.Program {
	t.Helper()
	followsAll = true
	defer func() { followsAll = false }()
	prog, found := load.Single(source.New("p.cb", importsAll), on, load.NoReader{})
	program, file, diags := front(prog, found, on, true, asked{turns: turns}, emit.Roots())
	if len(diags) > 0 {
		t.Fatalf("%s/%s:\n%s", on.System, on.Processor, rendered(file, diags))
	}
	return program
}

// TestWhatCbHoldsPassesBothNets follows the functions of the packages that come with cb, on every
// target, with and without the points where a goroutine gives its turn away. A build leaves
// these functions out (mir.Program.Known), so this test is what holds them to the rules.
func TestWhatCbHoldsPassesBothNets(t *testing.T) {
	for _, name := range check.Library {
		if !strings.Contains(importsAll, "\t\""+name+"\"\n") {
			t.Errorf("the program of this test does not import the package `%s`, which comes with cb", name)
		}
	}
	for _, on := range every {
		for _, turns := range []bool{false, true} {
			name := on.System + "/" + on.Processor
			if turns {
				name += " with turns"
			}
			program := withAllHeld(t, on, turns)
			known := 0
			for _, yes := range program.Known() {
				if yes {
					known++
				}
			}
			least := 300
			if on.WASI {
				least = 90 // it has no goroutines
			}
			if known < least {
				t.Errorf("%s: only %d functions of the packages that cb holds are in the program", name, known)
			}
			followsAll = true
			whole, diags := checked(program)
			_, problems := finished(whole)
			followsAll = false
			if len(diags) > 0 {
				t.Errorf("%s:\n%s", name, rendered(program.File, diags))
			}
			for _, problem := range problems {
				t.Errorf("%s, with counted values handed over: %s", name, problem)
			}
			if len(program.Start) > 0 {
				t.Errorf("%s: a package that cb holds gives a variable a value or has an `init`, and nothing says when that runs", name)
			}
		}
	}
}

// knownTexts returns the functions that a build leaves out, by name, each as lowering wrote it and with
// its frees.
func knownTexts(p mir.Program) map[string]string {
	out := map[string]string{}
	built := drop.Elaborate(p)
	for i, yes := range p.Known() {
		if yes {
			out[p.Funcs[i].Name] = mir.FuncText(p, p.Funcs[i]) + mir.FuncText(built, built.Funcs[i])
		}
	}
	return out
}

// TestWhatCbHoldsIsTheSameInEveryProgram compares, in every run case that imports one of the
// packages that come with cb and in some of the others, the functions that a build leaves out
// with those that TestWhatCbHoldsPassesBothNets follows: each has to be there, and to be the same.
func TestWhatCbHoldsIsTheSameInEveryProgram(t *testing.T) {
	paths, err := filepath.Glob(filepath.Join("..", "..", "tests", "run", "*.cb"))
	if err != nil {
		t.Fatal(err)
	}
	for _, turns := range []bool{false, true} {
		all := withAllHeld(t, target.Native, turns)
		followed := knownTexts(all)
		compared, programs := 0, 0
		for n, path := range paths {
			text, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			imports := false
			for _, name := range check.Library {
				imports = imports || strings.Contains(string(text), `"`+name+`"`)
			}
			if imports && n%5 != 0 || !imports && n%32 != 0 || turns && n%4 != 0 {
				continue
			}
			if strings.Contains(string(text), `.h"`) {
				continue // clang reads the header of C that it imports, and this test does not ask it
			}
			prog, found := load.Load([]string{path}, target.Native)
			program, file, diags := front(prog, found, target.Native, true, asked{turns: turns}, emit.Roots())
			if len(diags) > 0 {
				t.Errorf("%s:\n%s", path, rendered(file, diags))
				continue
			}
			programs++
			for name, now := range knownTexts(program) {
				same, there := followed[name]
				if !there {
					t.Errorf("%s: `%s` is left out, and no test follows it", path, name)
				} else if now != same {
					t.Errorf("%s: `%s` is left out, and the one that the test follows is another:\n%s\n%s", path, name, now, same)
				}
				compared++
			}
		}
		if programs < 20 || compared < 1000 {
			t.Fatalf("only %d functions of %d programs were compared", compared, programs)
		}
	}
}

// twice returns a program in which one function does the statement at a place two times.
func twice(p mir.Program, fn int, block int, stmt int) mir.Program {
	out := p
	out.Funcs = append([]mir.Func{}, p.Funcs...)
	blocks := append([]mir.Block{}, p.Funcs[fn].Blocks...)
	stmts := append([]mir.Stmt{}, blocks[block].Stmts[:stmt+1]...)
	blocks[block].Stmts = append(stmts, p.Funcs[fn].Blocks[block].Stmts[stmt:]...)
	out.Funcs[fn].Blocks = blocks
	return out
}

// without returns a program in which one function lacks the statement at a place.
func without(p mir.Program, fn int, block int, stmt int) mir.Program {
	out := p
	out.Funcs = append([]mir.Func{}, p.Funcs...)
	blocks := append([]mir.Block{}, p.Funcs[fn].Blocks...)
	stmts := append([]mir.Stmt{}, blocks[block].Stmts[:stmt]...)
	blocks[block].Stmts = append(stmts, p.Funcs[fn].Blocks[block].Stmts[stmt+1:]...)
	out.Funcs[fn].Blocks = blocks
	return out
}

// movesLocal reports whether a statement takes the value out of a whole local.
func movesLocal(s mir.Stmt) bool {
	for _, o := range append([]mir.Operand{s.A, s.B}, s.Args...) {
		if o.Kind == mir.OperandMove && len(o.Place.Proj) == 0 && !o.Place.Global {
			return true
		}
	}
	return false
}

// TestOnlyWhatCbHoldsIsLeftOut plants a mistake in one function at a time. In a function that
// is the same in every program each net sees it when it follows all, and a build leaves it out; in every
// other one, an instance of a function that cb holds among them, a build sees it.
func TestOnlyWhatCbHoldsIsLeftOut(t *testing.T) {
	program := withAllHeld(t, target.Native, false)
	known := program.Known()
	first, walked, second := map[string]int{}, map[string]int{}, map[string]int{}
	kind := func(i int) string {
		f := program.Funcs[i]
		if known[i] {
			return "known"
		}
		if program.Packages[f.Pkg].Held {
			return "instance"
		}
		return "program"
	}

	// A value that is moved two times, for the ownership checker.
	for i, f := range program.Funcs {
		for b, block := range f.Blocks {
			for s, stmt := range block.Stmts {
				if first[kind(i)] >= 3 || !movesLocal(stmt) {
					continue
				}
				planted := twice(program, i, b, s)
				if len(own.Check(planted)) == 0 {
					continue
				}
				first[kind(i)]++
				if seen := len(own.CheckNew(planted, known)) > 0; seen == known[i] {
					t.Errorf("`%s`: the ownership checker sees a value that is moved twice: %v, and the function is known to pass: %v", f.Name, seen, known[i])
				}
			}
		}
	}

	// A statement that is left out, for the verifier, which follows only functions that are well formed.
	for i, f := range program.Funcs {
		for b, block := range f.Blocks {
			for s := range block.Stmts {
				if walked[kind(i)] >= 3 {
					continue
				}
				planted := without(program, i, b, s)
				if found := mir.VerifyEach(planted); len(found.Problems) == 0 || found.Malformed {
					continue
				}
				walked[kind(i)]++
				if seen := len(mir.VerifyBut(planted, known)) > 0; seen == known[i] {
					t.Errorf("`%s`: the verifier sees that a statement is missing: %v, and the function is known to pass: %v", f.Name, seen, known[i])
				}
			}
		}
	}

	// A value that is freed two times, for the passes that follow drop elaboration.
	built := drop.Elaborate(program)
	for i, f := range built.Funcs {
		for b, block := range f.Blocks {
			for s, stmt := range block.Stmts {
				if second[kind(i)] >= 3 || stmt.Kind != mir.StmtDrop {
					continue
				}
				planted := twice(built, i, b, s)
				if len(mir.VerifyFrees(planted)) == 0 {
					continue
				}
				second[kind(i)]++
				if seen := len(mir.VerifyFreesBut(planted, known)) > 0; seen == known[i] {
					t.Errorf("`%s`: the second net sees a value that is freed twice: %v, and the function is known to pass: %v", f.Name, seen, known[i])
				}
			}
		}
	}
	for _, name := range []string{"known", "instance", "program"} {
		if first[name] == 0 || walked[name] == 0 || second[name] == 0 {
			t.Errorf("no mistake was planted in a function of the kind %q: %d for the first net, %d for the verifier, %d for the second net", name, first[name], walked[name], second[name])
		}
	}
}

// TestPackageVariablesAreFollowedInABuild gives a package variable no value before main: what the
// verifier says about the program as a whole does not depend on the functions that a build leaves out.
func TestPackageVariablesAreFollowedInABuild(t *testing.T) {
	prog, found := load.Single(source.New("p.cb", "package main\n\nfunc one() int { return 1 }\n\nvar f func() int = one\n\nfunc main() { println(f()) }\n"), target.Native, load.NoReader{})
	program, file, diags := front(prog, found, target.Native, true, asked{}, emit.Roots())
	if len(diags) > 0 {
		t.Fatal(rendered(file, diags))
	}
	known := program.Known()
	if problems := mir.VerifyBut(program, known); len(problems) > 0 {
		t.Fatalf("the verifier found %v", problems)
	}
	program.Start = []int32{}
	if len(mir.VerifyBut(program, known)) == 0 {
		t.Error("the verifier does not see that a package variable is given no value")
	}
}
