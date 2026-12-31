package repair

import (
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/source"
)

func at(start int, end int, with string) Change {
	return Change{Edits: []Edit{{Path: "a.cb", Span: source.Span{Start: start, End: end}, Replacement: with}}}
}

// TestTogether checks which changes are made in one step.
func TestTogether(t *testing.T) {
	other := at(3, 3, "z")
	other.Edits[0].Path = "b.cb"
	for _, c := range []struct {
		name string
		all  []Change
		want string
	}{
		{"none", []Change{}, "abcdef"},
		{"in the order of the text", []Change{at(4, 5, "E"), at(0, 1, "A")}, "AbcdEf"},
		{"side by side", []Change{at(0, 2, "X"), at(2, 4, "Y")}, "XYef"},
		{"the first of two that share a byte", []Change{at(1, 4, "X"), at(3, 5, "Y")}, "aXef"},
		{"the same one twice", []Change{at(1, 1, "X"), at(1, 1, "X")}, "aXbcdef"},
		{"two that write at one point", []Change{at(1, 1, "X"), at(1, 1, "Y")}, "aXbcdef"},
		{"one that writes where another one ends", []Change{at(0, 2, "X"), at(2, 2, "Y")}, "Xcdef"},
		{"of two files", []Change{at(3, 3, "Y"), other}, "abcYdef"},
	} {
		got := Together(c.all)
		if text := Apply("a.cb", "abcdef", got); text != c.want {
			t.Errorf("%s: %q, want %q", c.name, text, c.want)
		}
	}
}

// TestMoved checks where a place is once a file was changed.
func TestMoved(t *testing.T) {
	all := Together([]Change{at(1, 2, "xyz"), at(4, 6, "")})
	for _, c := range [][2]int{{0, 0}, {1, 1}, {2, 4}, {3, 5}, {6, 6}, {7, 7}} {
		if got := Moved("a.cb", c[0], all); got != c[1] {
			t.Errorf("the offset %d is at %d, want %d", c[0], got, c[1])
		}
	}
	if got := Moved("b.cb", 6, all); got != 6 {
		t.Errorf("an offset of another file went to %d", got)
	}
}

// TestDiff checks the form of a difference: the hunks, their numbers and what they share.
func TestDiff(t *testing.T) {
	text := func(from int, to int) string {
		out := ""
		for i := from; i <= to; i++ {
			out += fmt.Sprintf("line %d\n", i)
		}
		return out
	}
	for _, c := range []struct{ name, before, after, want string }{
		{"alike", "a\n", "a\n", ""},
		{"one line", text(1, 9), strings.Replace(text(1, 9), "line 5", "five", 1), "--- a.cb\n+++ a.cb\n@@ -2,7 +2,7 @@\n line 2\n line 3\n line 4\n-line 5\n+five\n line 6\n line 7\n line 8\n"},
		{"at the start", "b\n", "a\nb\n", "--- a.cb\n+++ a.cb\n@@ -1 +1,2 @@\n+a\n b\n"},
		{"out of nothing", "", "a\n", "--- a.cb\n+++ a.cb\n@@ -0,0 +1 @@\n+a\n"},
		{"without a last line ending", "a\nb", "a\nc", "--- a.cb\n+++ a.cb\n@@ -1,2 +1,2 @@\n a\n-b\n\\ No newline at end of file\n+c\n\\ No newline at end of file\n"},
		{"two hunks", text(1, 20), strings.Replace(strings.Replace(text(1, 20), "line 2\n", "", 1), "line 19\n", "x\n", 1),
			"--- a.cb\n+++ a.cb\n@@ -1,5 +1,4 @@\n line 1\n-line 2\n line 3\n line 4\n line 5\n@@ -16,5 +15,5 @@\n line 16\n line 17\n line 18\n-line 19\n+x\n line 20\n"},
	} {
		if got := Diff("a.cb", c.before, c.after); got != c.want {
			t.Errorf("%s:\n%s\nwant\n%s", c.name, got, c.want)
		}
	}
}

// TestDiffIsApplied gives random differences to `patch`, which has to make the one text out of the other.
func TestDiffIsApplied(t *testing.T) {
	patch, err := exec.LookPath("patch")
	if err != nil {
		t.Skip("this machine has no `patch`")
	}
	dir := t.TempDir()
	r := rand.New(rand.NewSource(1))
	for n := 0; n < 200; n++ {
		words, before, after := 2+r.Intn(20), "", ""
		for i := r.Intn(60); i > 0; i-- {
			line := fmt.Sprintf("w%d\n", r.Intn(words))
			if r.Intn(8) != 0 {
				before += line
			}
			if r.Intn(8) != 0 {
				after += line
			}
		}
		if r.Intn(4) == 0 {
			before = strings.TrimSuffix(before, "\n")
		}
		if before == "" || after == "" || before == after {
			continue // `patch` takes a file without text away
		}
		path := filepath.Join(dir, "a.cb")
		if err := os.WriteFile(path, []byte(before), 0o644); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(patch, "--quiet", "--no-backup-if-mismatch", "--fuzz=0", path)
		cmd.Stdin = strings.NewReader(Diff("a.cb", before, after))
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%d: %v: %s\n%s", n, err, out, Diff("a.cb", before, after))
		}
		got, err := os.ReadFile(path)
		if err != nil || string(got) != after {
			t.Fatalf("%d: %v: %q, want %q\n%s", n, err, got, after, Diff("a.cb", before, after))
		}
	}
}

// TestDiffOfVeryManyLines checks that two texts with nothing in common are shown as replaced, and soon.
func TestDiffOfVeryManyLines(t *testing.T) {
	before, after := strings.Repeat("a\nb\n", 20000), strings.Repeat("c\nd\n", 20000)
	_, body, _ := strings.Cut(Diff("a.cb", before, after), " @@")
	if gone, added := strings.Count(body, "\n-"), strings.Count(body, "\n+"); gone != 40000 || added != 40000 {
		t.Errorf("%d lines taken away, %d added, want 40000 of each", gone, added)
	}
}
