package tests

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/comeback-lang/comeback/tests/golden"
)

// TestFixCommand runs cb fix on a copy of every must-fail case that it changes. What it leaves is never worse
// than what it found, it says of that what cb check says, and a second run has nothing to do. The copy is changed
// where cb fix says so, and as `cb fix --show` said before: that run may write nothing.
//
// Use `just golden`. Without CB_GOLDEN the test is skipped.
func TestFixCommand(t *testing.T) {
	if os.Getenv("CB_GOLDEN") == "" {
		t.Skip("golden suite is off; run `just golden`")
	}
	run := runner(os.Getenv("CB_BIN"))
	shard := part(t)
	cases, err := golden.Discover("fail")
	if err != nil {
		t.Fatal(err)
	}
	var changed, correct atomic.Int64
	t.Cleanup(func() {
		fmt.Printf("cb fix%s: %d cases changed, %d of them correct after that\n", ofPart(shard), changed.Load(), correct.Load())
	})
	for _, c := range inPart(shard, cases) {
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			fix := func(more []string, targets []string) golden.Result {
				args := append([]string{"fix"}, more...)
				res, err := run(append(append(args, c.Flags()...), targets...))
				if err != nil {
					t.Fatal(err)
				}
				return res
			}
			before := filesOf(t, c.Source)
			shown := fix([]string{"--show"}, c.Target())
			if !same(before, filesOf(t, c.Source)) {
				t.Fatal("cb fix --show has written something")
			}
			check := func(targets []string) golden.Result {
				res, err := run(append(append([]string{"check"}, c.Flags()...), targets...))
				if err != nil {
					t.Fatal(err)
				}
				return res
			}
			if shown.Stdout == "" {
				// The mistakes of some cases are found where a program is built, and cb check finds nothing.
				if shown.Exit != 1 && check(c.Target()).Exit == 1 {
					t.Fatalf("cb fix --show changes nothing and ends with %d; it says\n%s", shown.Exit, shown.Stderr)
				}
				return
			}
			changed.Add(1)

			work, targets := copied(t, c)
			first := fix([]string{}, targets)
			after := filesOf(t, work)
			if first.Stdout == "" || same(before, after) {
				t.Errorf("cb fix --show has changes to show, and cb fix makes none; it says\n%s", first.Stderr)
			}
			if first.Exit != shown.Exit {
				t.Errorf("cb fix ends with %d, and with --show with %d", first.Exit, shown.Exit)
			}
			if checked := check(targets); checked.Exit != first.Exit || withoutOffer(checked.Stderr) != first.Stderr {
				t.Errorf("cb fix ends with %d and says\n%s\ncb check ends with %d after that, and says\n%s", first.Exit, first.Stderr, checked.Exit, checked.Stderr)
			}
			was, err := os.ReadFile(c.Expect(".err"))
			if err != nil {
				t.Fatal(err)
			}
			found, left := len(errorHeader.FindAllString(string(was), -1)), len(errorHeader.FindAllString(first.Stderr, -1))
			if left > found {
				t.Errorf("the case has %d errors, and %d after cb fix, which made these changes:\n%s\n%s", found, left, first.Stdout, first.Stderr)
			}
			if left == 0 {
				correct.Add(1)
			}
			second := fix([]string{}, targets)
			if second.Stdout != "" || !same(after, filesOf(t, work)) {
				t.Errorf("a second run of cb fix has more to do:\n%s", second.Stdout)
			}
		})
	}
}

// offerLine is the last line of cb check where cb fix has changes to make.
var offerLine = regexp.MustCompile("(?m)^cb: `cb fix` can make .*\n")

func withoutOffer(stderr string) string {
	return offerLine.ReplaceAllString(stderr, "")
}

// copied puts a case into a directory of its own, and returns it with what the cb command is given there.
func copied(t *testing.T, c golden.Case) (string, []string) {
	t.Helper()
	work := t.TempDir()
	if !c.Dir {
		text, err := os.ReadFile(c.Source)
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(work, filepath.Base(c.Source))
		if err := os.WriteFile(path, text, 0o644); err != nil {
			t.Fatal(err)
		}
		return path, []string{path}
	}
	if err := os.CopyFS(work, os.DirFS(c.Source)); err != nil {
		t.Fatal(err)
	}
	targets := []string{}
	for _, target := range c.Target() {
		rel, err := filepath.Rel(c.Source, target)
		if err != nil {
			t.Fatal(err)
		}
		targets = append(targets, filepath.Join(work, rel))
	}
	return work, targets
}

// filesOf reads a file, or every file of a directory: by their paths in it, and the one file as the empty path.
func filesOf(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !d.Type().IsRegular() {
			return err
		}
		text, err := os.ReadFile(path)
		rel, _ := filepath.Rel(root, path)
		if rel == "." {
			rel = ""
		}
		out[rel] = string(text)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func same(a map[string]string, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for path, text := range a {
		if other, is := b[path]; !is || other != text {
			return false
		}
	}
	return true
}

// kindsFile lists every kind of fix that the messages of cb offer in the must-fail cases: its code, what it says of
// itself with an underscore for each name, and in front of them who makes the change. `cb fix` makes it by itself, or
// the programmer says that it is meant: the message names another way as well, or the change would make a program that
// means something else, with the value of a call thrown away, a copy where the value was shared, a name that is only
// like the one that was written. A kind that stands there twice comes with another way in some messages only.
//
// A new kind has to be put in by hand, with the thought which of the two it is. The flag -update of TestFixes writes the
// file as the compiler has it.
const kindsFile = "testdata/fixes.txt"

// kinds gathers what the cases of TestFixes show, which run side by side.
type kinds struct {
	mu    sync.Mutex
	rows  map[string]bool
	cases int
}

func newKinds() *kinds {
	return &kinds{rows: map[string]bool{}}
}

var quotedName = regexp.MustCompile("`[^`]*`")

func (k *kinds) add(code string, label string, choice bool) {
	who := "cb fix    "
	if choice {
		who = "programmer"
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	k.rows[who+" "+code+" "+quotedName.ReplaceAllString(label, "`_`")] = true
}

func (k *kinds) ended() {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.cases++
}

// compare holds the kinds against the file. A row of the file that no case shows is reported where every case has run.
func (k *kinds) compare(t *testing.T, cases int, all bool) {
	rows := []string{}
	for row := range k.rows {
		rows = append(rows, row)
	}
	sort.Strings(rows)
	all = all && k.cases == cases
	if *update {
		if !all {
			t.Logf("%s is written by a run of every case", kindsFile)
			return
		}
		if err := os.WriteFile(kindsFile, []byte(strings.Join(rows, "\n")+"\n"), 0o644); err != nil {
			t.Error(err)
		}
		return
	}
	text, err := os.ReadFile(kindsFile)
	if err != nil {
		t.Error(err)
		return
	}
	known := map[string]bool{}
	for _, row := range strings.Split(strings.TrimSuffix(string(text), "\n"), "\n") {
		known[row] = true
		if all && !k.rows[row] {
			t.Errorf("%s has a kind of fix that no case shows: %s", kindsFile, row)
		}
	}
	for _, row := range rows {
		if !known[row] {
			t.Errorf("%s lacks a kind of fix, or has it as one of the other sort: %s", kindsFile, row)
		}
	}
}
