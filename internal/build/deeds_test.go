package build

import (
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/hint"
	"github.com/comeback-lang/comeback/internal/load"
	"github.com/comeback-lang/comeback/internal/target"
)

// TestSameDeeds compares programs with themselves after one change of a signature and of the calls. It holds the net
// behind the rules of the hints: each of the changes that do not keep the program is one that a rule forgot once.
func TestSameDeeds(t *testing.T) {
	const res = "type Res struct { name string }\n\nfunc (r inout Res) cleanup() { println(r.name) }\n\n"
	for _, c := range []struct {
		name   string
		text   string
		change []string // what is replaced by what, in turn
		same   bool
	}{
		{"a value that is lent", res + "func show(r inout Res) { println(r.name) }\n\nfunc main() {\n\ta := Res{name: \"a\"}\n\tshow(&a)\n\tprintln(1)\n}\n",
			[]string{"r inout Res) { println(r.name) }\n\nfunc main", "r Res) { println(r.name) }\n\nfunc main", "&a", "a"}, true},
		{"an element that is copied", "func show(n inout int) { println(n) }\n\nfunc main() {\n\txs := []int{1}\n\tshow(&xs[0])\n}\n",
			[]string{"inout int", "int", "&xs", "xs"}, true},
		{"a receiver", res + "func (r inout Res) show() { println(r.name) }\n\nfunc main() {\n\ta := Res{name: \"a\"}\n\ta.show()\n}\n",
			[]string{"(r inout Res) show", "(r Res) show"}, true},
		{"what an or finds for a receiver", res + "func (r inout Res) show() { println(r.name) }\n\nfunc main() {\n\tvar a Res? = Res{name: \"a\"}\n\t(a or { return }).show()\n\tprintln(1)\n}\n",
			[]string{"(r inout Res) show", "(r Res) show"}, false},
		{"what an or finds for an argument", res + "func show(r inout Res) { println(r.name) }\n\nfunc main() {\n\tvar a Res? = Res{name: \"a\"}\n\tb := Res{name: \"b\"}\n\tshow(&a or { b })\n\tprintln(1)\n}\n",
			[]string{"show(r inout Res)", "show(r Res)", "&a", "a"}, false},
		{"a function that an or finds", res + "type Step mutating func()\n\nfunc keep(r sink Res) Step { return func() { println(r.name) } }\n\nfunc main() {\n\tvar a Step? = keep(Res{name: \"a\"})\n\t(a or { return })()\n\tprintln(1)\n}\n",
			[]string{"mutating ", ""}, false},
		{"the type of a literal in an interface", "func show(n inout int) int { return n }\n\nfunc tell(x any) { println(1) }\n\nfunc main() {\n\tn := 1\n\ttell(func() int { return show(&n) })\n}\n",
			[]string{"n inout int", "n int", "&n", "n"}, false},
		{"the type of a literal as a type argument", "func show(n inout int) int { return n }\n\nfunc keep[T any](x sink T) T { return x }\n\nfunc main() {\n\tn := 1\n\tf := keep(func() int { return show(&n) })\n\tprintln(f())\n}\n",
			[]string{"n inout int", "n int", "&n", "n"}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			changed := c.text
			for i := 0; i < len(c.change); i += 2 {
				if !strings.Contains(changed, c.change[i]) {
					t.Fatalf("%q is not in the text", c.change[i])
				}
				changed = strings.Replace(changed, c.change[i], c.change[i+1], 1)
			}
			read := func(text string) Options {
				return Options{Source: "/a/a.cb", Target: target.Native, Texts: load.Texts{}.With("/a/a.cb", "package main\n\n"+text)}
			}
			before, files, wrong := analyze(read(c.text), true)
			after, others, bad := analyze(read(changed), true)
			if diag.Failed(wrong) || diag.Failed(bad) {
				t.Fatalf("%s\n%s", rendered(files, wrong), rendered(others, bad))
			}
			if hint.SameDeeds(before, files, after, others) != c.same {
				t.Errorf("the program does the same after the change: %v expected", c.same)
			}
		})
	}
}
