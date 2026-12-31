package build

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/comeback-lang/comeback/internal/drop"
	"github.com/comeback-lang/comeback/internal/load"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/own"
	"github.com/comeback-lang/comeback/internal/target"
)

// aloneFile lists the functions of the must-fail cases that the ownership checker refuses and the second net does not.
const aloneFile = "testdata/alone.txt"

// TestEachNetAlone asks each of the two nets about every function of the must-fail cases without the other one. A
// program is refused where one of them refuses it, so a net that has gone silent shows in no message: the other one
// speaks for it, and the day that one misses something too, nothing is left. What the ownership checker says is held by
// the expected messages of the cases. What the second net alone does not find stands in testdata/alone.txt: most of it is
// no matter of memory, such as a value that is read beside a borrow that writes. A function that is missing there is one
// that the second net found and finds no more.
//
// The file is written by `just nets-update`. A line that is new in it is explained before it is committed.
func TestEachNetAlone(t *testing.T) {
	if os.Getenv("CB_NETS") == "" {
		t.Skip("set CB_NETS=1 to ask each net alone, as `just nets` does")
	}
	t.Parallel()
	entries, err := os.ReadDir(filepath.Join("..", "..", "tests", "fail"))
	if err != nil {
		t.Fatal(err)
	}
	refused, both, silent, lock := 0, 0, []string{}, sync.Mutex{}
	t.Run("cases", func(t *testing.T) {
		for _, e := range entries {
			if strings.HasSuffix(e.Name(), ".err") {
				continue
			}
			t.Run(e.Name(), func(t *testing.T) {
				t.Parallel()
				first, second := eachNet(filepath.Join("..", "..", "tests", "fail", e.Name()))
				lock.Lock()
				defer lock.Unlock()
				for _, f := range first {
					refused++
					if slices.Contains(second, f.name) {
						both++
					} else {
						silent = append(silent, strings.TrimSuffix(e.Name(), ".cb")+" "+f.name+" "+strings.Join(f.codes, ","))
					}
				}
			})
		}
	})
	slices.Sort(silent)
	t.Logf("%d functions are refused, and the second net alone refuses %d of them", refused, both)
	if refused < 1000 {
		t.Errorf("%d functions of the must-fail cases are refused, and there are more", refused)
	}
	if *updateTurns {
		if err := os.WriteFile(aloneFile, []byte(strings.Join(silent, "\n")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	data, err := os.ReadFile(aloneFile)
	if err != nil {
		t.Fatal(err)
	}
	listed := strings.Split(strings.TrimSpace(string(data)), "\n")
	for _, s := range silent {
		if !slices.Contains(listed, s) {
			t.Errorf("only the ownership checker refuses %s: where the second net found it before, it has gone silent", s)
		}
	}
	for _, s := range listed {
		if !slices.Contains(silent, s) {
			t.Errorf("%s lists %s, which is not so any more: `just nets-update` writes the file again", aloneFile, s)
		}
	}
}

// refusal is a function that the ownership checker refuses, with the codes of its messages.
type refusal struct {
	name  string
	codes []string
}

// eachNet returns the functions of a program that the ownership checker refuses, and the names of those that the second
// net refuses without it. Both are empty for a program that does not come to the nets.
func eachNet(path string) (first []refusal, second []string) {
	prog, found := load.LoadWith([]string{path}, target.Native, headerReader{opts: Options{Target: target.Native}})
	if len(found) > 0 {
		return first, second
	}
	program, _, diags := front(prog, found, target.Native, true, asked{}, []string{})
	if len(diags) > 0 || len(mir.Verify(program)) > 0 || len(own.Check(program)) == 0 {
		return first, second
	}
	skip := make([]bool, len(program.Funcs))
	for i := range skip {
		skip[i] = true
	}
	for i, f := range program.Funcs {
		if strings.HasPrefix(f.Name, "runtime.") {
			continue
		}
		skip[i] = false
		codes := []string{}
		for _, d := range own.CheckBut(program, skip) {
			if !slices.Contains(codes, d.Code) {
				codes = append(codes, d.Code)
			}
		}
		skip[i] = true
		if len(codes) > 0 {
			slices.Sort(codes)
			first = append(first, refusal{f.Name, codes})
		}
	}
	defer func() {
		// The insertion of the frees counts on what the ownership checker has seen to, and stops where a value is written
		// into that may not be there. The second net has not been asked then.
		_ = recover()
	}()
	built := drop.Elaborate(program)
	for _, problem := range append(mir.VerifyBorrows(built), mir.VerifyFrees(built)...) {
		name, _, _ := strings.Cut(problem, ", b")
		second = append(second, name)
	}
	return first, second
}

// randomFile holds what the two nets say of the random functions: one mark for each, a hundred to a line.
const randomFile = "testdata/random.txt"

// TestRandomLoops holds both nets to random functions (see drawn), each net alone and beside the same function with a
// loop over a number. What each net says of the first two thousand stands in testdata/random.txt, with the marks
//
//	.  both nets accept the function, and the plain loop
//	+  both nets refuse it, and the plain loop is refused too
//	1  only the ownership checker refuses it, and the plain loop is refused too
//	S  both nets refuse it, and the plain loop is accepted
//	s  only the ownership checker refuses it, and the plain loop is accepted
//	l  the function is accepted, and the plain loop is refused
//	E  only the second net refuses it: a right program, or a hole in the ownership checker
//	x  the function does not come to the nets
//
// A mark that changes is looked at before `just nets-update` writes the file again: from + to 1 or from S to s, the
// second net has gone silent. An E is a mistake of cb, and one that is not in the file yet fails the test there as well.
// `just nets 5000-9000` judges the functions of these seeds, compares them with no file, and shows each E and each l.
func TestRandomLoops(t *testing.T) {
	asked := os.Getenv("CB_NETS")
	if asked == "" {
		t.Skip("set CB_NETS=1 to ask each net alone, as `just nets` does")
	}
	t.Parallel()
	shared := sharedText{}
	data, err := os.ReadFile("testdata/turns.txt")
	if err != nil {
		t.Fatal(err)
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		if turnDecl.MatchString(line) {
			shared.add(line)
		}
	}
	from, to := 1, 2000
	if asked != "1" {
		if n, err := fmt.Sscanf(asked, "%d-%d", &from, &to); n != 2 || err != nil || from < 1 || to < from {
			t.Fatalf("CB_NETS is %q: it is 1, or the first and the last seed, as in 5000-9000", asked)
		}
	}
	data, err = os.ReadFile(randomFile)
	if err != nil {
		t.Fatal(err)
	}
	listed := strings.ReplaceAll(strings.TrimSpace(string(data)), "\n", "")
	marks := make([]byte, to-from+1)
	const together = 100
	t.Run("seeds", func(t *testing.T) {
		for start := from; start <= to; start += together {
			t.Run(fmt.Sprint(start), func(t *testing.T) {
				t.Parallel()
				for seed := start; seed < start+together && seed <= to; seed++ {
					text := drawn(int64(seed))
					mark := markOf(shared, text)
					marks[seed-from] = mark
					switch known := asked == "1" && seed <= len(listed) && listed[seed-1] == mark; {
					case mark == 'E' && !known:
						t.Errorf("seed %d: the second net refuses what the ownership checker accepts\n%s", seed, text)
					case mark == 'l' && asked != "1":
						t.Logf("seed %d: with a loop over a number this is refused\n%s", seed, text)
					}
				}
			})
		}
	})
	count := map[byte]int{}
	for _, m := range marks {
		count[m]++
	}
	said := []string{}
	for _, m := range []byte(".+1SslEx") {
		said = append(said, fmt.Sprintf("%c %d", m, count[m]))
	}
	t.Logf("%d functions: %s", len(marks), strings.Join(said, ", "))
	if count['x']*20 > len(marks) {
		t.Errorf("%d of %d functions do not come to the nets", count['x'], len(marks))
	}
	lines := []string{}
	for i := 0; i < len(marks); i += together {
		lines = append(lines, string(marks[i:min(i+together, len(marks))]))
	}
	switch {
	case asked != "1":
		return
	case *updateTurns:
		if err := os.WriteFile(randomFile, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	if len(listed) != len(marks) {
		t.Fatalf("%s has %d marks, and %d functions were judged", randomFile, len(listed), len(marks))
	}
	for i, m := range marks {
		if listed[i] != m {
			t.Errorf("seed %d is marked %c, and %s has %c\n%s", from+i, m, randomFile, listed[i], drawn(int64(from+i)))
		}
	}
}

// markOf returns the mark of a function (see TestRandomLoops).
func markOf(shared sharedText, text string) byte {
	first, stale, problem := verdict(shared, text)
	if problem != "" {
		return 'x'
	}
	plain, _, problem := verdict(shared, strings.ReplaceAll(text, "range upTo(", "range ("))
	if problem != "" {
		return 'x'
	}
	switch accepted, second := first == "ok", stale == "+"; {
	case accepted && second:
		return 'E'
	case accepted && plain == "ok":
		return '.'
	case accepted:
		return 'l'
	case plain == "ok" && second:
		return 'S'
	case plain == "ok":
		return 's'
	case second:
		return '+'
	}
	return '1'
}
