package build

import (
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/source"
)

// An `or` on the way to a place under `&` borrows the whole of what it unwraps, for writing,
// up to the call. An argument after it that reads the same variable is refused, also where it
// reads another field and has its value before the call begins: a reader of the program need not
// know when an argument is computed. The model of the ownership rules accepts these programs,
// since the read comes before the call, so they stand here and not among the cases that the
// oracle compares.
func TestWhatAnOrUnwrapsIsReadByTheSameCall(t *testing.T) {
	program := `package main

type Pair struct {
	a int
	b int
}

func one(n inout int, v int) { n = v }

func two(a inout int, b inout int) { a, b = b, a }

func read(p inout Pair?, all inout map[string]Pair, xs inout []int, i int?) {
	CALL
}

func main() {
	var p Pair? = Pair{a: 1, b: 2}
	all := map[string]Pair{}
	xs := []int{1, 2}
	read(&p, &all, &xs, none)
}
`
	once, apart := "unwrap `NAME` once, before the call, `v := &NAME or { return }`", "read or `clone` one of them into a variable before the call"
	for _, c := range []struct{ call, message, help string }{
		{"one(&(p or { return }).a, (p or { return }).b)", "`p` is lent for writing and read by one call", strings.ReplaceAll(once, "NAME", "p")},
		{"one(&(all[\"a\"] or { return }).a, (all[\"a\"] or { return }).b)", "`all` is lent for writing and read by one call", strings.ReplaceAll(once, "NAME", "all[\"a\"]")},
		{"one(&(all[\"a\"] or { return }).a, (all[\"b\"] or { return }).b)", "`all` is lent for writing and read by one call", apart},
		{"one(&(all[\"a\"] or { return }).a, len(all))", "`all` is lent for writing and read by one call", apart},
		{"two(&(all[\"a or b\"] or { return }).a, &(all[\"a or b\"] or { return }).b)", "`all` is lent for writing twice by one call", strings.ReplaceAll(once, "NAME", "all[\"a or b\"]")},
		{"two(&(all[\"a or b\"] or { return }).a, &(all[\"a or c\"] or { return }).b)", "`all` is lent for writing twice by one call", apart},
		{"two(&xs[i or { 0 }], &xs[i or { 1 }])", "`xs` is lent for writing twice by one call", apart},
		{"one(&(p or { return }).a, 3)", "", ""},
		{"v := &p or { return }\n\tone(&v.a, v.b)", "", ""},
	} {
		_, diags := Front(source.New("a.cb", strings.Replace(program, "CALL", c.call, 1)))
		if c.message == "" {
			if len(diags) != 0 {
				t.Errorf("%s: %+v", c.call, diags)
			}
			continue
		}
		if len(diags) != 1 || diags[0].Code != "E0814" || diags[0].Message != c.message {
			t.Errorf("%s: %+v", c.call, diags)
			continue
		}
		if !strings.Contains(strings.Join(diags[0].Help, "\n"), c.help) {
			t.Errorf("%s: the help is %q, and %q is expected in it", c.call, diags[0].Help, c.help)
		}
	}
}
