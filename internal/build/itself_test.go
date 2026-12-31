package build

import (
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/mir"
)

// itselfProgram has what the functions of TestFromItself use, in front of one of them.
const itselfProgram = `package main

type Row view struct {
	key []byte
	n   int
}

type Pair view struct {
	a    Row
	b    Row
	own  sink []byte
	rows []Row
}

func tail(k []byte) []byte from k { return k[1:] }

func either(a []byte, b []byte) []byte from (a, b) { return a }

func pair(a []byte, k []byte) ([]byte from a, Row from k) { return a, Row{key: k, n: 1} }

func pick(r Row, k []byte) []byte from (r, k) { return r.key }

func each(yield func(int) bool) { yield(1) }

func change(r inout Row) { r.n++ }

func empty(k inout var []byte) { k = k[:0] }

func f(b []byte, other Row, list []Row, n int) {
	one := Pair{a: Row{key: b, n: 1}, b: Row{key: b, n: 2}, own: []byte("own"), rows: list}
	two := one.a
	cur := &one
	last := &one.b
	println(two.n, last.n, other.n, len(cur.rows))
	BODY
}

func main() {}
`

// TestFromItself holds where all that a view is given through the borrow `cur` is taken from that view through the same
// borrow (mir.FromItself): this excuses the assignment from the rule of E1507. A yes that is none lets a view borrow
// what nothing keeps for it.
func TestFromItself(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ body, want string }{
		{"cur.a.key = cur.a.key[1:]", "yes"},
		{"cur.a = cur.b", "yes"},
		{"cur.a = Row{key: cur.b.key, n: 3}", "yes"},
		{"cur.a = cur.rows[n]", "yes"},
		{"cur.rows = cur.rows[1:]", "yes"},
		{"cur.a.key = tail(cur.b.key)", "yes"},
		{"cur.a.key = either(cur.b.key, cur.a.key)", "yes"},
		{"swap(&cur.a, &cur.b)", "yes"},
		{"k := cur.a.key; k = k[1:]; cur.a.key = k", "yes"},
		{"k := cur.a.key; if n > 1 { k = cur.b.key }; cur.a.key = k", "yes"},
		{"k := cur.a.key; for i := range n { k = k[i:] }; cur.a.key = k", "yes"},
		{"r := cur.a; cur.b = r", "yes"},
		// Control never comes to what stands behind a `return`, nor from there.
		{"k := cur.a.key; if n > 1 { return }; cur.a.key = k", "yes"},
		{"k := cur.a.key; if n > 1 { panic(\"n\") }; cur.a.key = k", "yes"},
		{"k := cur.a.key; for i := range 3 { if i > n { break } }; cur.a.key = k", "yes"},
		{"for i := range 3 { if i == n { continue }; k := cur.a.key; if i > n { continue }; cur.a.key = k }", "yes"},
		{"r := cur.a; for i := range each { if i > n { r = cur.rows[i] } }; cur.b = r", "yes"},
		// A call gives what it is lent for writing nothing that this did not borrow before, by the same rule.
		{"r := cur.a; change(&r); func() { r.n = 2 }(); cur.b = r", "yes"},

		{"cur.a.key = b", "no"},
		{"cur.a.key = other.key", "no"},
		{"cur.a = two", "no"},
		{"cur.a.key = last.key", "no"},
		{"cur.a.key = cur.own[:]", "no"},
		{"cur.a.key = either(cur.b.key, b)", "no"},
		{"swap(&cur.a, &two)", "no"},
		{"swap(&two, &cur.a)", "no"},
		{"k := b; if n > 1 { k = cur.b.key }; cur.a.key = k", "no"},
		{"k := b; if n > 1 { return }; cur.a.key = k", "no"},
		{"k := b; for i := range n { cur.a.key = k; k = cur.b.key[i:] }", "no"},
		{"k := cur.a.key; cur = &one; cur.a.key = k", "no"},
		{"k := cur.a.key; if n > 1 { cur = &one }; cur.a.key = k", "no"},
		{"r := cur.a; r.key = b; cur.b = r", "no"},
		{"r := cur.a; swap(&r, &two); cur.b = r", "no"},
		{"r := cur.a; swap(&two, &r); cur.b = r", "no"},
		{"r := cur.a; _ = replace(&r, two); cur.b = r", "no"},
		{"j := b; k := cur.a.key; for i := range n { k = j; j = cur.b.key[i:] }; cur.a.key = k", "no"},
		{"k := cur.a.key; m := cur.b; k, cur.b = pair(k, m.key); cur.a.key = k", "yes no"},
		{"r := cur.a; cur.a.key = pick(r, b)", "no"},
		{"d := one; d.a = cur.a; cur.b = d.b", "no"},
		{"d, m := one, two; d.a.key, m = pair(cur.a.key, cur.b.key); cur.b = d.b; println(m.n)", "no"},
		{"r := cur.a; for i := range each { if i > n { r = two } }; cur.b = r", "no"},
		{"r := cur.a; cur.a.key = pick(two, r.key)", "no"},
		{"r := cur.a; set := func() { r = two }; set(); cur.b = r", "no"},
		{"r := cur.a; e := &r; e.key = b; cur.b = r", "no"},
		{"rows := []Row{cur.a}; rows = append(rows, two); cur.b = rows[1]", "no"},
		{"rows := []Row{cur.a, cur.b}; _ = pop(&rows); cur.b = rows[0]", "no"},
	} {
		p := loweredText(t, strings.Replace(itselfProgram, "BODY", c.body, 1))
		f, got := p.Funcs[funcNamed(t, p, "main.f")], []string{}
		for b, block := range f.Blocks {
			for j, s := range block.Stmts {
				through := func(place mir.Place) bool {
					return !place.Global && f.Locals[place.Root].Name == "cur" && len(place.Proj) > 0
				}
				if s.Kind != mir.StmtSwap && (s.Kind != mir.StmtAssign || !p.Types.HoldsBorrow(mir.PlaceType(p, f, s.Dest))) || !through(s.Dest) && (s.Kind != mir.StmtSwap || !through(s.Base)) {
					continue
				}
				by := s.Dest.Root
				if !through(s.Dest) {
					by = s.Base.Root
				}
				if mir.FromItself(p, f, b, j, by) {
					got = append(got, "yes")
				} else {
					got = append(got, "no")
				}
			}
		}
		if strings.Join(got, " ") != c.want {
			t.Errorf("`%s`: got %s, want %s", c.body, strings.Join(got, " "), c.want)
		}
	}
}
