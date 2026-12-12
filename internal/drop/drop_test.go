package drop_test

import (
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/build"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/source"
)

// The program the tests look at: one function for each thing drop elaboration writes.
const program = `package main

type Pair struct {
	left  []int
	right []int
}

func keep(xs sink []int) int {
	return len(xs)
}

func owner() int {
	xs := []int{1, 2}
	return len(xs)
}

func moved() int {
	xs := []int{1, 2}
	return keep(xs)
}

func flagged(give bool) int {
	xs := []int{1, 2}
	n := 0
	if give {
		n = keep(xs)
	}
	return n
}

func parts() int {
	p := Pair{left: []int{1}, right: []int{2, 3}}
	return keep(p.left)
}

func shell() int {
	p := new([]int{1, 2, 3})
	xs := *p
	return len(xs)
}

func replaced() int {
	xs := []int{1}
	xs = []int{1, 2}
	return len(xs)
}

func numbers() int {
	n := 3
	m := n + 1
	return m
}

func early(stop bool) int {
	xs := []int{1, 2}
	if stop {
		return 0
	}
	return len(xs)
}

func main() {
	println(owner(), moved(), flagged(true), parts(), shell(), replaced(), numbers(), early(false))
}
`

// function returns the text of one function of the program after drop elaboration.
func function(t *testing.T, name string) string {
	t.Helper()
	elaborated, diags := build.Middle(source.New("drops.cb", program))
	if len(diags) > 0 {
		t.Fatalf("the program does not compile: %s", diags[0].Message)
	}
	text := mir.Text(elaborated)
	start := strings.Index(text, "func main."+name+"(")
	if start < 0 {
		t.Fatalf("no function %s in the program", name)
	}
	rest := text[start:]
	if end := strings.Index(rest, "\n}\n"); end >= 0 {
		rest = rest[:end]
	}
	return rest
}

// count returns how many lines of a function, with the blanks before them removed,
// start with a word.
func count(text string, word string) int {
	n := 0
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), word) {
			n++
		}
	}
	return n
}

// The ways out of a function that a panic takes free what the function owns too, so
// the tests count the frees on the ways that return.
func returning(text string) string {
	out := []string{}
	blocks := strings.Split(text, "\nb")
	for _, block := range blocks {
		if strings.Contains(block, "\n    resume") {
			continue
		}
		out = append(out, block)
	}
	return strings.Join(out, "\nb")
}

func TestAnOwnerIsFreedWhereItDies(t *testing.T) {
	text := returning(function(t, "owner"))
	if count(text, "drop ") != 1 || strings.Contains(text, "flag of") {
		t.Errorf("one free and no flag are wanted:\n%s", text)
	}
}

func TestAValueThatMovedIsNotFreed(t *testing.T) {
	text := returning(function(t, "moved"))
	if count(text, "drop ") != 0 || strings.Contains(text, "flag of") {
		t.Errorf("no free and no flag are wanted:\n%s", text)
	}
}

func TestAValueThatMovedOnSomeWaysHasAFlag(t *testing.T) {
	text := returning(function(t, "flagged"))
	if strings.Count(text, "flag of") != 1 || count(text, "drop ") != 1 || !strings.Contains(text, "branch") {
		t.Errorf("one flag, a branch on it and one free are wanted:\n%s", text)
	}
}

func TestAStructThatLostAFieldFreesTheRest(t *testing.T) {
	text := returning(function(t, "parts"))
	if !strings.Contains(text, ".right") || count(text, "drop ") != 1 || strings.Contains(text, ".left\n") {
		t.Errorf("one free, of the field that stayed, is wanted:\n%s", text)
	}
}

func TestAPointerWhoseValueLeftFreesItsAllocation(t *testing.T) {
	text := returning(function(t, "shell"))
	if count(text, "drop shell") != 1 || count(text, "drop ") != 2 {
		t.Errorf("a free of the value where it went and of the allocation alone are wanted:\n%s", text)
	}
}

func TestAnAssignmentFreesWhatThePlaceHeld(t *testing.T) {
	text := returning(function(t, "replaced"))
	if !strings.Contains(text, "old dropped") || count(text, "drop ") != 1 {
		t.Errorf("a store that frees the old value, and one free at the end, are wanted:\n%s", text)
	}
}

func TestValuesThatOwnNothingNeedNothing(t *testing.T) {
	text := function(t, "numbers")
	if count(text, "drop ") != 0 || strings.Contains(text, "flag of") {
		t.Errorf("nothing is wanted:\n%s", text)
	}
}

func TestEveryWayOutFrees(t *testing.T) {
	text := returning(function(t, "early"))
	if count(text, "return") != 2 || count(text, "drop ") != 2 {
		t.Errorf("two ways out, each with its free, are wanted:\n%s", text)
	}
}

// TestWhatIsWrittenPassesTheSecondCheck hands the elaborated program to the pass that
// follows the frees on its own, which knows nothing of the facts drop elaboration used.
func TestWhatIsWrittenPassesTheSecondCheck(t *testing.T) {
	elaborated, diags := build.Middle(source.New("drops.cb", program))
	if len(diags) > 0 {
		t.Fatalf("the program does not compile: %s", diags[0].Message)
	}
	if problems := mir.VerifyFrees(elaborated); len(problems) > 0 {
		t.Errorf("the second check finds: %v", problems)
	}
}
