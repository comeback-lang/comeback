package build

import (
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/drop"
	"github.com/comeback-lang/comeback/internal/load"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/target"
)

// panicky is a program whose functions are named for what a panic may do with them: out
// of a function of a name that starts with `out` one may come, through one that starts
// with `by` only the search for the frame that stops it may pass, and the others neither
// meets.
const panicky = `package main

type quiet struct{ n int }

func (q inout quiet) cleanup() { q.n = 0 }

type loud struct{ n int }

func (l inout loud) cleanup() { outCheck([]int{}, l.n) }

type box struct {
	in []loud
	q  quiet
}

type speaker interface{ outSay() }

func (b box) outSay() {}

func outCheck(xs []int, i int) int { return xs[i] }
func outDivide(a, b int) int       { return a / b }
func outShift(a, b int) int        { return a << b }
func outMake(n int) []int          { return make([]int, n) }
func outPanic()                    { panic("no") }
func outCall()                     { outCaller() }
func outCaller()                   { outPanic() }
func outCompare(a, b any) bool     { return a == b }
func outKey(m inout map[any]int, k sink any) { m[k] = 1 }
func outValue(f inout func())      { f() }
func outMethod(s speaker)          { s.outSay() }
func outDefers()                   { defer outPanic() }
func outDefersLiteral(xs []int)    { defer func() { println(xs[2]) }() }
func outTurns(n int) {
	if n > 0 {
		outTurnsToo(n - 1)
	}
}
func outTurnsToo(n int) {
	outTurns(n)
	println(1 / n)
}

func count(xs []int) int {
	n := 0
	for _, x := range xs {
		n += x
	}
	return n
}
func shift(a int) int        { return a<<3 + a/2 }
func constant() [3]int       { xs := [3]int{1, 2, 3}; xs[1] = 5; return xs }
func defers()                { defer println("done"); defer count([]int{}) }
func turns(n int) {
	if n > 0 {
		turns(n - 1)
	}
}
func text(a string, b string) string { return a + b }
func frees()                 { q := quiet{n: 1}; println(q.n) }
func freesMany()             { qs := []quiet{{n: 1}}; println(len(qs)) }
func words(m map[string]int) int { return len(m) }
func byFunctionValue()       { f := func() int { return 1 }; println(3); g := f; _ = g }

func byFree(n int)           { l := loud{n: n}; println(l.n) }
func byPart()                { b := box{in: []loud{}, q: quiet{n: 1}}; println(b.q.n) }
func byAny(a sink any)       { println(1) }
func byLoudMap(m inout map[string]loud) { delete(m, "a") }
func byAssign(l inout loud)  { l = loud{n: 1} }
func outCut(ls inout var []loud) { ls = ls[:0] }
func byCall()                { byFree(1) }
func byOther(l sink loud)    {}

func main() {}
`

// TestWhatAPanicDoesWithAFunction holds the inference to the functions of panicky.
func TestWhatAPanicDoesWithAFunction(t *testing.T) {
	prog, found := load.Single(source.New("panicky.cb", panicky), target.Native, load.NoReader{})
	program, file, diags := front(prog, found, target.Native, true, asked{}, []string{})
	if len(diags) > 0 {
		t.Fatal(rendered(file, diags))
	}
	program = drop.Elaborate(program)
	panics := mir.PanicsOf(program)
	seen := 0
	for i, f := range program.Funcs {
		name := f.Name[strings.LastIndexByte(f.Name, '.')+1:]
		if strings.Contains(f.Name, ".func") || strings.Contains(f.Name, ".defer") || f.Name == "main.main" {
			continue // written by the compiler, or with no name of its own
		}
		seen++
		leaves := strings.HasPrefix(name, "out")
		crosses := leaves || strings.HasPrefix(name, "by") || f.Name == "main.loud.cleanup"
		if f.Name == "main.loud.cleanup" {
			leaves = true // of the method itself: what stops the panic is whoever calls it
		}
		if f.Name == "main.box.outSay" {
			leaves, crosses = false, false // it does nothing: only a call of it through an interface is taken for one that may
		}
		if panics.Leaves[i] != leaves {
			t.Errorf("a panic comes out of %s: %v (%s), want %v", f.Name, panics.Leaves[i], panics.Why[i], leaves)
		}
		if panics.Crosses[i] != crosses {
			t.Errorf("the search passes %s: %v, want %v", f.Name, panics.Crosses[i], crosses)
		}
		if panics.Leaves[i] == (panics.Why[i] == "") {
			t.Errorf("%s: a panic comes out: %v, and the reason is %q", f.Name, panics.Leaves[i], panics.Why[i])
		}
	}
	if seen < 35 {
		t.Errorf("only %d functions were looked at", seen)
	}
}
