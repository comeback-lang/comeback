package words_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/build"
	"github.com/comeback-lang/comeback/internal/words"
)

// marked is a word as the programs of this test have it: <<moved>>, <<frees a, b>>.
var marked = regexp.MustCompile(`<<[^>]*>>`)

// shown returns a program with its words written into it.
func shown(t *testing.T, text string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "main.cb")
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	open := build.Open(build.Options{Source: path})
	start := 0
	for _, part := range open.File.Parts() {
		if !part.Held {
			start = part.Start
		}
	}
	var b strings.Builder
	last := 0
	for _, word := range words.Of(open.Lowered, text, start) {
		b.WriteString(text[last:word.At] + "<<" + word.Text + ">>")
		last = word.At
	}
	return b.String() + text[last:]
}

// TestWords holds programs with the words that stand in them. Each is asked without its words, and has to get them back.
func TestWords(t *testing.T) {
	for _, c := range []struct{ name, text string }{
		{"a value with one owner", `
type Page struct{ lines []int }

func keep(p sink Page) int {
	return len(p.lines)<<frees p>>
}

func main() {
	first := Page{lines: []int{1}}
	pages := []Page{first<<moved>>}
	if len(pages) > 0 {
		third := Page{lines: []int{4}}
		println(len(third.lines))
	}<<frees third>>
	second := Page{lines: []int{2}}
	println(keep(second<<moved>>), len(pages))
}<<frees pages>>
`},
		{"nothing of what is held in several places", `
type Label struct{ text string }

func greet(name string, label Label) string {
	return name + label.text
}

func main() {
	name := "Ada" + greet("!", Label{text: "?"})
	config := shared([]int{1, 2})
	again := config
	jobs := make(chan string, 1)
	jobs <- name
	println(<-jobs or { "none" }, len(again), len(config))
}
`},
		{"one of each kind", `
func main() {
	name, list := "a" + "b", []int{1}
	println(name, len(list))
}<<frees list>>
`},
		{"a cleanup method", `
type File struct{ name string }

func (f inout File) cleanup() {
	println("close", f.name)
}

func main() {
	f := File{name: "log"}
	println(f.name)
}<<frees f>>
`},
		// The brace frees each of the two only where it is still there.
		{"given away on one way only", `
func give(xs sink []int) {
	println(len(xs))
}<<frees xs>>

func main() {
	a, b := []int{1}, []int{2}
	if len(a) > 1 {
		give(b<<moved>>)
	}
	if len(a) > 2 {
		give(a<<moved>>)
	}
}<<frees b, a>>
`},
		{"every way out of a block", `
func count(n int) int {
	outer: for i := 0; i < n; i++ {
		row := []int{i}
		for {
			cell := []int{i}
			if len(row) == i {
				continue outer<<frees cell, row>>
			}
			if len(cell) == i {
				break<<frees cell>>
			}
			return len(cell)<<frees cell, row>>
		}
	}<<frees row>>
	return n
}

func main() {
	println(count(3))
}
`},
		// A word of the list says that a block is left, and a name that begins like it does not.
		{"a name that begins like return", `
func main() {
	returned := []int{1}
	returned = []int{2}
	breaks := []int{3}
	breaks = []int{4}
	println(len(returned), len(breaks))
}<<frees breaks, returned>>
`},
		// With a string the first parameter owns nothing, and with a number the second one: a word is true for one of the
		// types at least.
		{"a function used with several types", `
func keep[K any, V any](k sink K, v sink V) {
	println("kept")
}<<frees v, k>>

func only[T any](v sink T) {
	println("only")
}

func main() {
	a, b := []int{1}, []int{2}
	keep("x", a<<moved>>)
	keep(b<<moved>>, "y")
	only("z")
}
`},
		{"what is returned is not said to be moved", `
func list(n int) []int {
	xs, ys := []int{n}, []int{n}
	if n > 1 {
		return xs<<frees ys>>
	}
	return ys<<frees xs>>
}

func main() {
	println(len(list(1)))
}
`},
		{"text that is not ASCII", `
// Füße, 字, 🎈
func main() {
	größe := []string{"字🎈"}
	zweite := größe<<moved>>
	println(len(zweite))
}<<frees zweite>>
`},
		{"a program that is not right", `
func main() {
	a := []int{1}
	b := a
	println(len(a), len(b))
}
`},
	} {
		t.Run(c.name, func(t *testing.T) {
			want := "package main\n" + c.text
			if got := shown(t, marked.ReplaceAllString(want, "")); got != want {
				t.Errorf("the words are\n%s\nand should be\n%s", got, want)
			}
		})
	}
}
