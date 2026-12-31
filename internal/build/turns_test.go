package build

import (
	"flag"
	"os"
	"regexp"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/comeback-lang/comeback/internal/drop"
	"github.com/comeback-lang/comeback/internal/load"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/own"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/target"
)

var updateTurns = flag.Bool("update", false, "write the marks of testdata/turns.txt again")

// sharedText is what the functions of testdata/turns.txt share, one declaration to a line.
type sharedText struct {
	lines []string
	names []string // of a method, that of its type
}

var (
	turnDecl  = regexp.MustCompile(`^(?:func \(\w+ (?:inout )?(\w+)\)|func (\w+)|type (\w+))`)
	turnWords = regexp.MustCompile(`\w+`)
)

func (s *sharedText) add(line string) {
	m := turnDecl.FindStringSubmatch(line)
	s.lines = append(s.lines, line)
	s.names = append(s.names, m[1]+m[2]+m[3])
}

// needed returns the declarations that a function needs, and those that these need.
func (s *sharedText) needed(text string) string {
	named, out := map[string]bool{}, []string{}
	taken := make([]bool, len(s.lines))
	next := []string{text}
	for len(next) > 0 {
		for _, w := range turnWords.FindAllString(next[0], -1) {
			named[w] = true
		}
		next = next[1:]
		for i, name := range s.names {
			if !taken[i] && named[name] {
				taken[i] = true
				out = append(out, s.lines[i])
				next = append(next, s.lines[i])
			}
		}
	}
	return strings.Join(out, "\n")
}

// judged returns what the ownership checker says of a function, "ok" or the codes of its messages, and
// whether the second net finds it wrong without the ownership checker.
func judged(t *testing.T, s sharedText, text string) (string, string) {
	t.Helper()
	first, stale, problem := verdict(s, text)
	if problem != "" {
		t.Fatal(problem)
	}
	return first, stale
}

// verdict is judged for a function that may not come to the nets: it returns what stands in the way then.
func verdict(s sharedText, text string) (first, stale, problem string) {
	prog, found := load.Single(source.New("turns.cb", "package main\n"+s.needed(text)+"\n"+text+"\nfunc main() {}\n"), target.Native, load.NoReader{})
	program, _, diags := front(prog, found, target.Native, true, asked{}, []string{})
	if len(diags) > 0 {
		return "", "", "the front end rejects the program: " + diags[0].Message
	}
	if problems := mir.Verify(program); len(problems) > 0 {
		return "", "", "the verifier says: " + strings.Join(problems, "\n")
	}
	codes := []string{}
	for _, d := range own.Check(program) {
		if at := sort.SearchStrings(codes, d.Code); at == len(codes) || codes[at] != d.Code {
			codes = append(codes, d.Code)
			sort.Strings(codes)
		}
	}
	built := drop.Elaborate(program)
	stale = "-"
	if len(mir.VerifyBorrows(built)) > 0 || len(mir.VerifyFrees(built)) > 0 {
		stale = "+"
	}
	if len(codes) == 0 {
		return "ok", stale, ""
	}
	return strings.Join(codes, ","), stale, ""
}

// TestTurns holds both nets to the functions of testdata/turns.txt, in which the body of a loop over a function leads
// borrows and views elsewhere, puts calls off, and returns: each net by itself, and beside the same function with a loop
// over a number, which is the measure for them.
func TestTurns(t *testing.T) {
	t.Parallel()
	const file = "testdata/turns.txt"
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	lines, shared := strings.Split(string(data), "\n"), sharedText{}
	for _, line := range lines {
		if turnDecl.MatchString(line) {
			shared.add(line)
		}
	}
	rows, lock := 0, sync.Mutex{}
	t.Run("rows", func(t *testing.T) {
		for i, line := range lines {
			at := strings.Index(line, " func f(")
			if at < 0 {
				continue
			}
			rows++
			t.Run(line[at+1:], func(t *testing.T) {
				t.Parallel()
				first, stale := judged(t, shared, line[at+1:])
				plain, _ := judged(t, shared, strings.ReplaceAll(line[at+1:], "range upTo(", "range ("))
				if plain != "ok" {
					plain = "no"
				}
				marks := first + " " + stale + " " + plain
				switch {
				case first == "ok" && stale == "+":
					t.Error("the second net refuses what the ownership checker accepts")
				case marks == line[:at]:
				case first == "ok" && plain == "no":
					t.Error("the function is accepted, and with a loop over a number it is refused")
				case *updateTurns:
					lock.Lock()
					lines[i] = marks + line[at:]
					lock.Unlock()
				default:
					t.Errorf("the marks are %q, and the file has %q", marks, line[:at])
				}
			})
		}
	})
	if rows < 100 {
		t.Errorf("%s has %d functions", file, rows)
	}
	if *updateTurns {
		if err := os.WriteFile(file, []byte(strings.Join(lines, "\n")), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
