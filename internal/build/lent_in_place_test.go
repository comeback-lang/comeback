package build

import (
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/load"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/target"
)

// lentInPlace gives what an `or` under a `&` finds in a place to an `inout` parameter
// of an interface type: what a type assertion finds, what an optional holds and an
// entry of a map, each with a copy type and with a move type.
const lentInPlace = `package main

type Shape interface {
	Area() int
	inout Grow()
}

type Named interface {
	Area() int
	inout Grow()
	Name() int
}

type Sq struct{ n int }

func (s Sq) Area() int   { return s.n * s.n }
func (s Sq) Name() int   { return 1 }
func (s inout Sq) Grow() { s.n++ }

type Box struct {
	xs []int
}

func (b Box) Area() int   { return len(b.xs) }
func (b Box) Name() int   { return 2 }
func (b inout Box) Grow() { b.xs = append(b.xs, 0) }

func look(s inout Shape) int {
	s.Grow()
	return s.Area()
}

func viaAssertion(a inout any) int {
	return look(&a.(Named) or {
		return -1
	})
}

func viaOptionalCopy(o inout Sq?) int {
	return look(&o or {
		return -1
	})
}

func viaOptionalMove(o inout Box?) int {
	return look(&o or {
		return -1
	})
}

func viaEntryCopy(m inout map[string]Sq) int {
	return look(&m["k"] or {
		return -1
	})
}

func viaEntryMove(m inout map[string]Box) int {
	return look(&m["k"] or {
		return -1
	})
}

func main() {
	var a any = Sq{n: 3}
	var b any = Box{xs: []int{1, 2}}
	var o Sq? = Sq{n: 5}
	var p Box? = Box{xs: []int{1}}
	counts := map[string]Sq{"k": Sq{n: 1}}
	boxes := map[string]Box{"k": Box{xs: []int{}}}
	println(viaAssertion(&a), viaAssertion(&a), viaAssertion(&b))
	println(viaOptionalCopy(&o), viaOptionalCopy(&o), viaOptionalMove(&p))
	println(viaEntryCopy(&counts), viaEntryCopy(&counts), viaEntryMove(&boxes))
}
`

// TestWhatAnOrFindsIsLentWhereItIs reads the MIR of functions that lend what an `or`
// under a `&` finds to a parameter of an interface type that is `inout`. The place is
// lent to be written where it is: the interface value that the callee is given holds
// its address. Such an argument was once lowered as a value and stored in an interface
// value, so with a copy type the callee changed a copy and the caller's value stayed as
// it was, in silence, and with a move type the passes on MIR refused the program.
func TestWhatAnOrFindsIsLentWhereItIs(t *testing.T) {
	prog, found := load.Single(source.New("lent.cb", lentInPlace), target.Native, load.NoReader{})
	program, _, diags := front(prog, found, target.Native, true, asked{}, []string{})
	if len(diags) > 0 {
		t.Fatalf("the front end rejects the program: %s", diags[0].Message)
	}
	seen := 0
	for i := range program.Funcs {
		fn := program.Funcs[i]
		if !strings.HasPrefix(fn.Name, "main.via") {
			continue
		}
		seen++
		lent := 0
		for b := range fn.Blocks {
			for s := range fn.Blocks[b].Stmts {
				st := fn.Blocks[b].Stmts[s]
				if st.Kind != mir.StmtAssign || (st.Rv != mir.RvInterface && st.Rv != mir.RvAs) {
					continue
				}
				// An RvAs has its Flag only behind the edge that found the methods.
				if !st.Mut || (st.Rv == mir.RvInterface && !st.Flag) {
					t.Errorf("%s, block %d, statement %d: the interface value does not hold the address of what the `or` found, so the callee does not write where it is", fn.Name, b, s)
				}
				lent++
			}
		}
		if lent == 0 {
			t.Errorf("%s: no statement makes the interface value that `look` is given", fn.Name)
		}
	}
	if seen != 5 {
		t.Fatalf("%d functions lend what an `or` found, want 5", seen)
	}
	if _, found := checked(program); len(found) > 0 {
		t.Errorf("the passes on MIR reject the program: %s", found[0].Message)
	}
}
