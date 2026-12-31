package meaning_test

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/build"
	"github.com/comeback-lang/comeback/internal/meaning"
)

// TestNames asks what the name at one place stands for: where that is declared, and on which lines it is named.
func TestNames(t *testing.T) {
	const program = `package main

import other "sync"

type Node struct {
	name string
	kids []Node
}

type Tree struct {
	Node
	lock other.Mutex[int]
}

type Shape interface {
	area(scale int) int
}

func (n Node) area(scale int) int {
	return scale * len(n.kids)
}

func first(n Node) []Node from n.kids {
	return n.kids[:1]
}

func find[T any](xs []T, at int) T? {
	if at < len(xs) {
		return none
	}
	return none
}

type Bad struct{}

func (b Bad) Error() string { return "bad" }

func fails() int ! Bad {
	return Bad{}
}

func main() {
	t := Tree{Node: Node{name: "a"}, lock: other.NewMutex(1)}
	t.Node.name = "b"
	println(t.name, t.area(2))
outer:
	for i := range 3 {
		for {
			if i == 1 {
				continue outer
			}
			break outer
		}
	}
	n := fails() or {
		println(err.Error())
		return
	}
	println(n)
	for _, each := range []struct{ of int }{{of: 1}} {
		println(each.of)
	}
}
`
	path := filepath.Join(t.TempDir(), "a.cb")
	if err := os.WriteFile(path, []byte(program), 0o644); err != nil {
		t.Fatal(err)
	}
	open := build.Open(build.Options{Source: path})
	if len(open.Diags) > 0 {
		said, _ := build.Check(build.Options{Source: path})
		t.Fatal(said)
	}
	table := meaning.Of(open.Tree, open.Info)
	start := 0
	for _, part := range open.Tree.File.Parts() {
		if part.Path == path {
			start = part.Start
		}
	}
	kinds := map[meaning.Kind]string{
		meaning.Const: "constant", meaning.Var: "variable", meaning.Type: "type", meaning.TypeParam: "type parameter",
		meaning.Func: "function", meaning.Method: "method", meaning.Field: "field", meaning.Label: "label",
		meaning.Package: "package", meaning.Predeclared: "predeclared", meaning.Failure: "failure",
	}
	line := func(at int) string { return strconv.Itoa(strings.Count(program[:at-start], "\n") + 1) }
	for _, c := range [][2]string{
		// The text up to the name, which ends with it, and what is said of the name.
		{"import other", "package other, declared on 3, named on 3 12 43"},
		{"type Node", "type Node, declared on 5, named on 5 7 11 19 23 23 43 43 44"},
		{"t.Node", "type Node, declared on 5, named on 5 7 11 19 23 23 43 43 44"},
		{"t.Node.name", "field name, declared on 6, named on 6 43 44 45"},
		{"println(t.name", "field name, declared on 6, named on 6 43 44 45"},
		{"from n", "variable n, declared on 23, named on 23 23 24"},
		{"from n.kids", "field kids, declared on 7, named on 7 20 23 24"},
		{"\tarea(scale", "variable scale, declared on 16, named on 16"},
		{"\tarea", "method area, declared on 16, named on 16"},
		{"t.area", "method area, declared on 19, named on 19 45"},
		{"xs []T", "type parameter T, declared on 27, named on 27 27 27"},
		{"other.Mutex", "type Mutex, held, named on 12"},
		{"continue outer", "label outer, declared on 46, named on 46 50 52"},
		{"println(err", "failure err, seen on 55, named on 56"},
		{"err.Error", "method Error, declared on 36, named on 36 56"},
		{"\tn := fails() or {\n\t\tprintln", "predeclared println, named on 45 56 59 61"},
		{"each.of", "field of, declared on 60, named on 60 60 61"},
	} {
		if strings.Count(program, c[0]) < 1 {
			t.Fatalf("the program has no %q", c[0])
		}
		n, is := table.At(start + strings.Index(program, c[0]) + len(c[0]))
		if !is {
			t.Errorf("%q: no name there", c[0])
			continue
		}
		thing := table.Things[n.Thing]
		got := kinds[thing.Kind] + " " + thing.Name
		switch {
		case thing.Held:
			got += ", held"
		case thing.Ident != 0:
			got += ", declared on " + line(thing.At.Start)
		case thing.Kind == meaning.Failure:
			got += ", seen on " + line(thing.At.Start)
		}
		got += ", named on"
		for _, use := range table.Uses(n.Thing) {
			got += " " + line(use.Span.Start)
		}
		if got != c[1] {
			t.Errorf("%q:\n%s, expected\n%s", c[0], got, c[1])
		}
	}
	if n, is := table.At(start + strings.Index(program, "return scale") + 2); is {
		t.Errorf("a name in the word `return`: %v", n)
	}
}
