package build

import (
	"os"
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/target"
)

// TestFixKeepsComments takes words out of signatures that have comments between their parts.
func TestFixKeepsComments(t *testing.T) {
	for _, c := range [][3]string{
		{"a /* the first */, b /* the second */ inout []int", "a inout []int /* the first */, b /* the second */ []int", "a"},
		{"b /* the second */, a /* the first */ inout []int", "b []int /* the second */, a /* the first */ inout []int", "a"},
		{"\n\ta, // written\n\tb, // only read\n\tc inout []int, // written\n", "\n\ta inout []int, // written\n\tb []int, // only read\n\tc inout []int, // written\n", "a c"},
		{"a, c, b, d inout []int", "a, c inout []int, b []int, d inout []int", "a c d"},
		{"b, a, c inout []int", "b []int, a, c inout []int", "a c"},
		{"a, c, b inout []int", "a, c inout []int, b []int", "a c"},
		{"a inout []int, b inout /* only read */ []int", "a inout []int, b /* only read */ []int", "a"},
		{"a inout []int, b /* inout */ inout []int", "a inout []int, b /* inout */ []int", "a"},
		{"a inout []int, b inout /* all */ var []int", "a inout []int, b inout /* all */ var []int", "a"},
		{"a inout []int, b inout var /* all */ []int", "a inout []int, b /* all */ []int", "a"},
	} {
		writes := ""
		for _, name := range strings.Fields(c[2]) {
			writes += "\t" + name + "[0] = 1\n"
		}
		body := func(list string) string {
			return "package main\n\nfunc f(" + list + ") int {\n" + writes + "\treturn len(b)\n}\n\nfunc main() {}\n"
		}
		module(t, map[string]string{"a.cb": body(c[0])})
		made := Fix(Options{Source: "a.cb", Target: target.Native, Hints: OwnHints}, false)
		text, err := os.ReadFile("a.cb")
		if err != nil {
			t.Fatal(err)
		}
		if !made.OK || string(text) != body(c[1]) {
			t.Errorf("%s\nbecomes\n%s\n%s", c[0], text, made.Report)
		}
	}
	for _, c := range [][2]string{
		{"&x, &y", "x, y"},
		{"& /* the first */ x, &\ty", "/* the first */ x, y"},
		{"\n\t\t& // the first\n\t\tx, &(y),\n\t", "\n\t\t// the first\n\t\tx, (y),\n\t"},
	} {
		body := func(mode string, args string) string {
			return "package main\n\nfunc f(a, b " + mode + "int) int { return a + b }\n\nfunc main() {\n\tx, y := 1, 2\n\tprintln(f(" + args + "))\n}\n"
		}
		module(t, map[string]string{"a.cb": body("inout ", c[0])})
		made := Fix(Options{Source: "a.cb", Target: target.Native, Hints: OwnHints}, false)
		text, err := os.ReadFile("a.cb")
		if err != nil {
			t.Fatal(err)
		}
		if !made.OK || string(text) != body("", c[1]) {
			t.Errorf("%s\nbecomes\n%s\n%s", c[0], text, made.Report)
		}
	}
}
