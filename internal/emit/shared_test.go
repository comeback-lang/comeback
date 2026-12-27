package emit_test

import (
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/emit"
)

// sharedText has a function for each way in which a value gets an owner more, or loses one.
const sharedText = `package main

type Config struct {
	name string
	tags []string
}

type nothing struct{}

type Link struct {
	next shared Link?
}

type Sized interface {
	Size() int
}

func (c Config) Size() int { return len(c.tags) }

func makes(n int) shared int { return shared(n) }

func empty() shared nothing { return shared(nothing{}) }

func moves(c sink Config) shared Config { return shared(c) }

func reads(c shared Config) int { return len(c.name) + len(c.tags) }

func passes(c shared Config) int { return reads(c) }

func lends(c shared Config) int { return c.Size() }

func pair(c shared Config) [2]shared Config { return [2]shared Config{c, c} }

func field(l Link) shared Link? { return l.next }

func stored(c shared Config) Sized { return c }

func method(c shared Config) func() int { return c.Size }

func main() {
	c := moves(Config{name: "c", tags: []string{"t"}})
	println(*makes(1), *empty() == nothing{}, passes(c), lends(c), pair(c)[0].name)
	println(field(Link{next: none}) == none, stored(c).Size(), method(c)())
}
`

// TestWhatCountsAnOwner: a copy of a shared value takes a count and the end of an owner gives one
// back, each in one step, and what reads the value behind it counts nothing. A function counts for
// each argument that it passes by value, since the function that is called gives that back.
func TestWhatCountsAnOwner(t *testing.T) {
	ir := emitText(t, "shared.cb", sharedText, emit.Options{})
	cases := []struct {
		name string
		// keeps and drops are how many values the function copies, and how many it ends. What
		// it returns is a copy of a local, which is ended after it.
		keeps, drops int
	}{
		{"makes", 1, 1}, {"empty", 1, 1}, {"moves", 1, 1},
		{"reads", 0, 1}, {"passes", 1, 1}, {"lends", 0, 1},
		{"pair", 3, 2}, {"field", 1, 1}, {"stored", 1, 1}, {"method", 1, 1},
	}
	for _, c := range cases {
		text := bodyOf(t, ir, "main."+c.name)
		text = text[:strings.Index(text, "ret void")] // without what runs when a call panics
		keeps, drops := strings.Count(text, "call void @cb.shared.keep(")+strings.Count(text, "call void @cb.keep."), strings.Count(text, "call void @cb.drop.")
		if keeps != c.keeps || drops != c.drops {
			t.Errorf("%s takes %d counts and gives back %d, want %d and %d:\n%s", c.name, keeps, drops, c.keeps, c.drops, text)
		}
	}
	for _, line := range []string{"atomicrmw add ptr %c, i64 1 monotonic", "load atomic i64, ptr %c acquire, align 8", "atomicrmw sub ptr %c, i64 1 acq_rel"} {
		if !strings.Contains(ir, line) {
			t.Errorf("the IR counts the owners without %q", line)
		}
	}
}

// TestRoomOfASharedValue: the value has eight bytes in front of it for the number of its owners,
// which is one when it is made, and room of its own also when it takes none.
func TestRoomOfASharedValue(t *testing.T) {
	ir := emitText(t, "shared.cb", sharedText, emit.Options{})
	for name, size := range map[string]string{"makes": "8", "empty": "1", "moves": "48"} {
		text := bodyOf(t, ir, "main."+name)
		for _, want := range []string{" = add i64 8, " + size + "\n", ", i64 8\n", "store i64 1, ptr %", ", i64 -8\n"} {
			if !strings.Contains(text, want) {
				t.Errorf("%s has no %q:\n%s", name, want, text)
			}
		}
	}
}

// bodyOf returns the text of a function in the IR of a program.
func bodyOf(t *testing.T, ir string, name string) string {
	t.Helper()
	start := strings.Index(ir, "@"+name+"(")
	for start >= 0 && !strings.HasPrefix(ir[strings.LastIndex(ir[:start], "\n")+1:], "define ") {
		next := strings.Index(ir[start+1:], "@"+name+"(")
		if next < 0 {
			start = -1
			break
		}
		start += 1 + next
	}
	if start < 0 {
		t.Fatalf("the IR has no function %s", name)
	}
	return ir[start : start+strings.Index(ir[start:], "\n}\n")]
}
