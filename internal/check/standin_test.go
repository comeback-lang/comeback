package check

import (
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/types"
)

// TestCoveringMeetsEveryPair checks the lists of stand in types that a template with
// many type parameters is followed with: the first holds the first end of every
// parameter and the second the last, no list is written twice, and every two ends of
// two parameters are together in one list, within the limit.
func TestCoveringMeetsEveryPair(t *testing.T) {
	cases := [][]int{
		{2, 2, 2, 2, 2},
		{2, 2, 2, 2, 2, 2, 2, 2},
		{2, 3, 2, 1, 4, 2},
		{3, 3, 3},
		{1, 1, 1, 1, 1},
		{2, 1, 2, 1, 2, 1, 2, 1, 2, 1},
	}
	for _, counts := range cases {
		picks := covering(counts, maxStandIns)
		if len(picks) < 2 || len(picks) > maxStandIns {
			t.Errorf("%v: %d lists, want 2 to %d", counts, len(picks), maxStandIns)
			continue
		}
		for i, count := range counts {
			if picks[0][i] != 0 || picks[1][i] != count-1 {
				t.Errorf("%v: the first two lists are %v and %v, want the first end and the last end of every parameter", counts, picks[0], picks[1])
				break
			}
		}
		for _, pick := range picks {
			for i, e := range pick {
				if e < 0 || e >= counts[i] {
					t.Errorf("%v: the list %v names an end that parameter %d has not", counts, pick, i)
				}
			}
		}
		for i := range counts {
			for j := i + 1; j < len(counts); j++ {
				for a := 0; a < counts[i]; a++ {
					for b := 0; b < counts[j]; b++ {
						met := false
						for _, pick := range picks {
							met = met || (pick[i] == a && pick[j] == b)
						}
						if !met {
							t.Errorf("%v: end %d of parameter %d and end %d of parameter %d are together in no list of %v", counts, a, i, b, j, picks)
						}
					}
				}
			}
		}
	}
}

// TestReturnableIsFollowedWithAResultType checks the stand in types of a type parameter
// with the constraint `returnable`: one that is moved, a result type and one that is
// copied, in that order, where a parameter with the constraint `any` has the first and
// the last alone. The body is then followed for a result as it is for the other two.
func TestReturnableIsFollowedWithAResultType(t *testing.T) {
	_, info, diags := checkText(t, `package main

func once[R returnable](f func() R) R {
	return f()
}

func id[T any](x sink T) T {
	return x
}

func main() {}
`)
	if len(diags) > 0 {
		t.Fatalf("the program is refused: %s", diags[0].Message)
	}
	T := info.Types
	once, id := []string{}, []string{}
	for _, f := range info.Funcs {
		if f.StandIn != StandInBody || f.Of == 0 || len(f.TArgs) != 1 {
			continue
		}
		kind := "copied"
		switch {
		case T.Under(f.TArgs[0]) == types.KindResult:
			kind = "result"
		case !T.IsCopy(f.TArgs[0]):
			kind = "moved"
		}
		if info.Funcs[f.Of-1].Name == "once" {
			once = append(once, kind)
		} else {
			id = append(id, kind)
		}
	}
	if got := strings.Join(once, " "); got != "moved result copied" {
		t.Errorf("`once` is followed with the stand ins %q, want one that is moved, a result and one that is copied", got)
	}
	if got := strings.Join(id, " "); got != "moved copied" {
		t.Errorf("`id` is followed with the stand ins %q, want one that is moved and one that is copied", got)
	}
}

// TestStandInsThatNoConstraintAdmits checks that a template is not followed with a
// list of stand ins that its constraints refuse: a term that mentions another type
// parameter is admitted for some of what that one stands for only, and the stand in of
// that one need not be such a type. The instances are then followed one by one.
func TestStandInsThatNoConstraintAdmits(t *testing.T) {
	_, info, diags := checkText(t, `package main

func same[R returnable, S interface{ ~[2]R; comparable }](x S, y S) bool {
	return x == y
}

func dup[R any, S interface{ ~struct{ v R }; cloneable }](x S) S {
	return clone(x)
}

func pair[R any, S ~[2]R](x sink S) S {
	return x
}

func main() {}
`)
	if len(diags) > 0 {
		t.Fatalf("the program is refused: %s", diags[0].Message)
	}
	followed := map[string]int{}
	for _, f := range info.Funcs {
		if f.StandIn == StandInBody && f.Of != 0 {
			followed[info.Funcs[f.Of-1].Name]++
		}
	}
	if followed["same"] != 0 || followed["dup"] != 0 {
		t.Errorf("`same` is followed with %d lists of stand ins and `dup` with %d, want none: `comparable` and `cloneable` refuse some of them", followed["same"], followed["dup"])
	}
	if followed["pair"] != 2 {
		t.Errorf("`pair` is followed with %d lists of stand ins, want 2: nothing narrows its term", followed["pair"])
	}
}

// TestResultWithoutValueAsTypeArgument checks that `! E` is read as a type argument
// between the brackets of a call, where the parser reads a logical not, and in a type.
func TestResultWithoutValueAsTypeArgument(t *testing.T) {
	_, _, diags := checkText(t, `package main

type Bad struct {
	code int
}

func (b Bad) Error() string { return "bad" }

type Getter[R returnable] interface {
	Get() R
}

func once[R returnable](f func() R) R {
	return f()
}

func ask(g Getter[! Bad]) ! Bad {
	return g.Get()
}

func main() {
	once[! Bad](func() ! Bad {
		return Bad{code: 1}
	}) or {
		println(err.code)
	}
}
`)
	if len(diags) > 0 {
		t.Fatalf("the program is refused: %s", diags[0].Message)
	}
}
