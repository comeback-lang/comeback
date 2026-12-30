package build

import (
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/types"
)

// eachText declares what the programs of the test below use: functions of which each result has a
// clause of its own, or none.
const eachText = `package main

type Short struct{}

func (s Short) Error() string { return "short" }

type Row view struct{ name []byte }

type Buf struct {
	head []byte
	tail []byte
}

type Cutter interface {
	cut(sep []byte) ([]byte from receiver, []byte from sep)
}

func (t Buf) cut(sep []byte) ([]byte from t, []byte from sep) { return t.head, sep[:1] }

func (t Buf) parts(b []byte) ([]byte from t.head, []byte from b, []byte from t.tail) {
	return t.head, b, t.tail
}

func (t Buf) both(b, c []byte) ([]byte from b, []byte from c) { return b, c }

func cut(a, b []byte) ([]byte from a, []byte from b) { return a[:1], b[1:] }

func field(a, b []byte) ([]byte from a, []byte from b) ! Short {
	if len(a) == 0 {
		return Short{}
	}
	return a[:1], b[1:]
}

func parse(line, rest []byte) (Row from line, []int, []byte from rest) ! Short {
	if len(line) == 0 {
		return Short{}
	}
	return Row{name: line[1:]}, []int{1}, rest
}

func rows(a, b []byte) (Row from a, Row from b) { return Row{name: a}, Row{name: b} }

func tried(a, b []byte) (Row from a, Row from b) ! Short {
	if len(a) == 0 {
		return Short{}
	}
	return Row{name: a}, Row{name: b}
}

func either(a, b []byte) (Row, Row) ! Short from (a, b) { return Row{name: b}, Row{name: a} }

func each(xs inout []Buf, ys []Buf) (Buf from xs, Buf from ys) { return xs[0], ys[0] }

func lists(rs, ss []Row) ([]Row from rs, []Row from ss) { return clone(rs), clone(ss) }

func trying(rs, ss []Row) ([]Row from rs, []Row from ss) ! Short {
	if len(rs) == 0 {
		return Short{}
	}
	return clone(rs), clone(ss)
}

func parts(rs, ss []Row) ([]Row from &rs, []Row from &ss) { return rs[:1], ss[1:] }

func maybe(rs, ss []Row) ([]Row from &rs, []Row from &ss) ! Short {
	if len(rs) == 0 {
		return Short{}
	}
	return rs[:1], ss[1:]
}

func again(c, d Row) (Row from c, []byte from d) ! Short {
	if len(c.name) == 0 {
		return Short{}
	}
	return c, d.name
}

func first(rs, ss []Row) (Row? from rs, Row from ss) ! Short {
	if len(ss) == 0 {
		return Short{}
	}
	return rs[0], ss[0]
}

func look(b []byte) {}

func main() {}
`

// TestNetsOnResultsWithClauses holds both nets, each by itself, to what the clause of each result
// says. For the caller, one result keeps lent what its own clause names and nothing else; in the
// function, each value is held to the clause of the result that it is returned as. The first body of
// every case breaks that. The second does the same in the right order, and both nets take it, and so
// does the verifier of the program.
func TestNetsOnResultsWithClauses(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name  string
		sig   string
		wrong string
		right string
	}{
		{"what the second result borrows is given another value", "(a, b inout var []byte) {", `
	x, y := cut(a, b)
	b = []byte("c")
	look(x)
	look(y)
`, `
	x, y := cut(a, b)
	look(y)
	b = []byte("c")
	look(x)
`},
		{"what the first result borrows is given another value", "(a, b inout var []byte) {", `
	x, y := cut(a, b)
	a = []byte("c")
	look(y)
	look(x)
`, `
	x, y := cut(a, b)
	look(x)
	a = []byte("c")
	look(y)
`},
		{"the call can fail", "(a, b inout var []byte) {", `
	x, y := field(a, b) or { return }
	b = []byte("c")
	look(x)
	look(y)
`, `
	x, y := field(a, b) or { return }
	look(y)
	b = []byte("c")
	look(x)
`},
		{"the block of the `or` gives places in the other order", "(a, b inout var []byte) {", `
	x, y := field(a, b) or { b, a }
	look(y)
	b = []byte("c")
	look(x)
`, `
	x, y := field(a, b) or { a, b }
	look(y)
	b = []byte("c")
	look(x)
`},
		{"a view, a list and a window", "(a, b inout var []byte) {", `
	r, at, w := parse(a, b) or { return }
	look(w)
	a = []byte("c")
	println(at[0])
	look(r.name)
`, `
	r, at, w := parse(a, b) or { return }
	look(r.name)
	a = []byte("c")
	println(at[0])
	look(w)
`},
		{"two views", "(a, b inout var []byte) {", `
	r, s := rows(a, b)
	b = []byte("c")
	look(r.name)
	look(s.name)
`, `
	r, s := rows(a, b)
	look(s.name)
	b = []byte("c")
	look(r.name)
`},
		{"the arguments change places", "(a, b inout var []byte) {", `
	x, y := cut(b, a)
	b = []byte("c")
	look(y)
	look(x)
`, `
	x, y := cut(b, a)
	look(x)
	b = []byte("c")
	look(y)
`},
		{"fields of one value", "(a, b inout var []byte) {\n\tt := Buf{head: []byte(\"h\"), tail: []byte(\"t\")}", `
	x, y, z := t.parts(b)
	t.tail = []byte("c")
	look(x)
	look(y)
	look(z)
`, `
	x, y, z := t.parts(b)
	look(z)
	t.tail = []byte("c")
	look(x)
	look(y)
`},
		{"a method that an interface lists", "(t Cutter, b inout var []byte) {", `
	x, y := t.cut(b)
	b = []byte("c")
	look(x)
	look(y)
`, `
	x, y := t.cut(b)
	look(y)
	b = []byte("c")
	look(x)
`},
		{"a function value", "(g func(a, b []byte) ([]byte from b, []byte from a), a, b inout var []byte) {", `
	x, y := g(a, b)
	b = []byte("c")
	look(y)
	look(x)
`, `
	x, y := g(a, b)
	look(x)
	b = []byte("c")
	look(y)
`},
		{"one of them is kept for the next turn", "(a, b inout var []byte) {", `
	kept := a[:1]
	for range 2 {
		x, y := cut(a, b)
		look(x)
		look(kept)
		b = []byte("c")
		kept = y[:0]
	}
`, `
	kept := a[:1]
	for range 2 {
		x, y := cut(a, b)
		look(y)
		look(kept)
		b = []byte("c")
		kept = x[:0]
	}
`},
		{"names that stood for others", "(a, b inout var []byte) {", `
	x, y := cut(a, b)
	x, y = cut(b, a)
	b = []byte("c")
	look(y)
	look(x)
`, `
	x, y := cut(a, b)
	x, y = cut(b, a)
	look(x)
	b = []byte("c")
	look(y)
`},
		{"an element to be written, and one to be read", "(xs, ys inout var []Buf) {", `
	x, y := &each(&xs, ys)
	ys = []Buf{}
	x.head = []byte("h")
	look(y.head)
`, `
	x, y := &each(&xs, ys)
	x.head = clone(y.head)
	ys = []Buf{}
	x.tail = []byte("t")
`},
		{"lists of views", "(a, b inout var []byte) {\n\trs, ss := []Row{Row{name: a}}, []Row{Row{name: b}}", `
	x, y := lists(rs, ss)
	b = []byte("c")
	look(x[0].name)
	look(y[0].name)
`, `
	x, y := lists(rs, ss)
	look(y[0].name)
	b = []byte("c")
	look(x[0].name)
`},
		{"parts of lists of views", "(a, b inout var []byte) {\n\trs, ss := []Row{Row{name: a}}, []Row{Row{name: b}}", `
	x, y := parts(rs, ss)
	b = []byte("c")
	look(x[0].name)
	look(y[0].name)
`, `
	x, y := parts(rs, ss)
	look(y[0].name)
	b = []byte("c")
	look(x[0].name)
`},
		{"the first of parts of lists of views", "(a, b inout var []byte) {\n\trs, ss := []Row{Row{name: a}}, []Row{Row{name: b}}", `
	x, y := parts(rs, ss)
	a = []byte("c")
	look(y[0].name)
	look(x[0].name)
`, `
	x, y := parts(rs, ss)
	look(x[0].name)
	a = []byte("c")
	look(y[0].name)
`},
		{"parts of lists, and a list", "(a, b inout var []byte) {\n\trs, ss := []Row{Row{name: a}}, []Row{Row{name: b}}", `
	x, y := parts(rs, ss)
	ss = []Row{}
	println(len(x[0].name))
	println(len(y[0].name))
`, `
	x, y := parts(rs, ss)
	println(len(y[0].name))
	ss = []Row{}
	println(len(x[0].name))
`},
		{"a view copied out of parts of lists", "(a, b inout var []byte) {\n\trs, ss := []Row{Row{name: a}}, []Row{Row{name: b}}", `
	x, y := parts(rs, ss)
	r, s := x[0], y[0]
	rs = []Row{}
	b = []byte("c")
	look(r.name)
	look(s.name)
`, `
	x, y := parts(rs, ss)
	r, s := x[0], y[0]
	rs = []Row{}
	look(s.name)
	b = []byte("c")
	look(r.name)
`},
		{"parts of lists of views by a call that can fail", "(a, b inout var []byte) {\n\trs, ss := []Row{Row{name: a}}, []Row{Row{name: b}}", `
	x, y := maybe(rs, ss) or { return }
	b = []byte("c")
	look(x[0].name)
	look(y[0].name)
`, `
	x, y := maybe(rs, ss) or { return }
	look(y[0].name)
	b = []byte("c")
	look(x[0].name)
`},
		{"the first of parts of lists of views by a call that can fail", "(a, b inout var []byte) {\n\trs, ss := []Row{Row{name: a}}, []Row{Row{name: b}}", `
	x, y := maybe(rs, ss) or { return }
	a = []byte("c")
	look(y[0].name)
	look(x[0].name)
`, `
	x, y := maybe(rs, ss) or { return }
	look(x[0].name)
	a = []byte("c")
	look(y[0].name)
`},
		{"parts of lists, and a list by a call that can fail", "(a, b inout var []byte) {\n\trs, ss := []Row{Row{name: a}}, []Row{Row{name: b}}", `
	x, y := maybe(rs, ss) or { return }
	ss = []Row{}
	println(len(x[0].name))
	println(len(y[0].name))
`, `
	x, y := maybe(rs, ss) or { return }
	println(len(y[0].name))
	ss = []Row{}
	println(len(x[0].name))
`},
		{"a view copied out of parts of lists by a call that can fail", "(a, b inout var []byte) {\n\trs, ss := []Row{Row{name: a}}, []Row{Row{name: b}}", `
	x, y := maybe(rs, ss) or { return }
	r, s := x[0], y[0]
	rs = []Row{}
	b = []byte("c")
	look(r.name)
	look(s.name)
`, `
	x, y := maybe(rs, ss) or { return }
	r, s := x[0], y[0]
	look(s.name)
	b = []byte("c")
	look(r.name)
`},
		{"lists of views by a call that can fail", "(a, b inout var []byte) {\n\trs, ss := []Row{Row{name: a}}, []Row{Row{name: b}}", `
	x, y := trying(rs, ss) or { return }
	a = []byte("c")
	look(y[0].name)
	look(x[0].name)
`, `
	x, y := trying(rs, ss) or { return }
	look(x[0].name)
	a = []byte("c")
	look(y[0].name)
`},
		{"the second list of views, by a call that can fail", "(a, b inout var []byte) {\n\trs, ss := []Row{Row{name: a}}, []Row{Row{name: b}}", `
	x, y := trying(rs, ss) or { return }
	b = []byte("c")
	look(x[0].name)
	look(y[0].name)
`, `
	x, y := trying(rs, ss) or { return }
	look(y[0].name)
	b = []byte("c")
	look(x[0].name)
`},
		{"a view kept from a list of them", "(a, b inout var []byte) {\n\trs, ss := []Row{Row{name: a}}, []Row{Row{name: b}}", `
	x, y := trying(rs, ss) or { return }
	k, l := x[0], y[0]
	a = []byte("c")
	look(l.name)
	look(k.name)
`, `
	x, y := trying(rs, ss) or { return }
	k, l := x[0], y[0]
	look(k.name)
	a = []byte("c")
	look(l.name)
`},
		{"views of views by a call that can fail", "(a, b inout var []byte) {\n\tc, d := Row{name: a}, Row{name: b}", `
	x, y := again(c, d) or { return }
	a = []byte("c")
	look(y)
	look(x.name)
`, `
	x, y := again(c, d) or { return }
	look(x.name)
	a = []byte("c")
	look(y)
`},
		{"the second of views of views", "(a, b inout var []byte) {\n\tc, d := Row{name: a}, Row{name: b}", `
	x, y := again(c, d) or { return }
	b = []byte("c")
	look(x.name)
	look(y)
`, `
	x, y := again(c, d) or { return }
	look(y)
	b = []byte("c")
	look(x.name)
`},
		{"views out of two lists", "(a, b inout var []byte) {\n\trs, ss := []Row{Row{name: a}}, []Row{Row{name: b}}", `
	x, y := first(rs, ss) or { return }
	b = []byte("c")
	look((x or { return }).name)
	look(y.name)
`, `
	x, y := first(rs, ss) or { return }
	look(y.name)
	b = []byte("c")
	look((x or { return }).name)
`},
		{"windows are lent on", "(a, b inout var []byte) {", `
	p, q := &a[1:], &b[1:]
	x, y := field(p, q) or { return }
	b = []byte("c")
	look(x)
	look(y)
`, `
	p, q := &a[1:], &b[1:]
	x, y := field(p, q) or { return }
	look(y)
	b = []byte("c")
	look(x)
`},
		{"a call is lent what it lent before", "(a, b inout var []byte) {", `
	x, y := a[:], b[:]
	for range 3 {
		x, y = field(x, y) or { return }
	}
	b = []byte("c")
	look(x)
	look(y)
`, `
	x, y := a[:], b[:]
	for range 3 {
		x, y = field(x, y) or { return }
	}
	look(y)
	b = []byte("c")
	look(x)
`},
		{"views that a call is lent again", "(a, b inout var []byte) {", `
	r, s := rows(a, b)
	for range 3 {
		r, s = tried(r.name, s.name) or { return }
	}
	a = []byte("c")
	look(s.name)
	look(r.name)
`, `
	r, s := rows(a, b)
	for range 3 {
		r, s = tried(r.name, s.name) or { return }
	}
	look(r.name)
	a = []byte("c")
	look(s.name)
`},
		{"one source of both", "(a, b inout var []byte) {", `
	_, y := field(a, a) or { return }
	a = []byte("c")
	look(y)
`, `
	x, y := field(a, a) or { return }
	look(x)
	look(y)
	a = []byte("c")
`},
		{"one source of both, and the first is used", "(a, b inout var []byte) {", `
	x, _ := field(a, a) or { return }
	a = []byte("c")
	look(x)
`, `
	x, y := field(a, b) or { return }
	look(x)
	a = []byte("c")
	look(y)
`},
		{"a method as a value", "(t Buf, a, b inout var []byte) {", `
	g := t.both
	x, y := g(a, b)
	b = []byte("c")
	look(x)
	look(y)
`, `
	g := t.both
	x, y := g(a, b)
	look(y)
	b = []byte("c")
	look(x)
`},
		{"a function as a value", "(a, b inout var []byte) {", `
	g := field
	x, y := g(a, b) or { return }
	b = []byte("c")
	look(x)
	look(y)
`, `
	g := field
	x, y := g(a, b) or { return }
	look(y)
	b = []byte("c")
	look(x)
`},
		{"a struct behind an interface", "(b inout var []byte) {\n\tt := Buf{head: []byte(\"h\"), tail: []byte(\"t\")}", `
	var i Cutter = t
	x, y := i.cut(b)
	b = []byte("c")
	look(x)
	look(y)
`, `
	var i Cutter = t
	x, y := i.cut(b)
	look(y)
	b = []byte("c")
	look(x)
`},
		{"the two are returned the other way round", "(a, b []byte) (Row from a, Row from b) {", `
	return Row{name: b}, Row{name: a}
`, `
	return Row{name: a}, Row{name: b}
`},
		{"a view of a window of a window", "(a, b []byte) (Row from a, Row from b) {", `
	w := &b[1:]
	return Row{name: w[:1]}, Row{name: b}
`, `
	w := &a[1:]
	return Row{name: w[:1]}, Row{name: b}
`},
		{"one way gives the other one", "(a, b []byte) (Row from a, Row from b) {", `
	x := Row{name: a[:1]}
	if len(b) > 1 {
		x = Row{name: b[:1]}
	}
	return x, Row{name: b}
`, `
	x := Row{name: a[:1]}
	if len(b) > 1 {
		x = Row{name: a[1:]}
	}
	return x, Row{name: b}
`},
		{"a loop gives the other one", "(a, b []byte) (Row from a, Row from b) {", `
	x, y := rows(a, b)
	for range 3 {
		x = Row{name: y.name[:0]}
	}
	return x, y
`, `
	x, y := rows(a, b)
	for range 3 {
		x = Row{name: x.name[:0]}
	}
	return x, y
`},
		{"a call is handed on the other way round", "(a, b []byte) (Row from a, Row from b) {", `
	return rows(b, a)
`, `
	return rows(a, b)
`},
		{"what a call lent is returned the other way round", "(a, b []byte) (Row from a, Row from b) {", `
	x, y := rows(a, b)
	return y, x
`, `
	x, y := rows(a, b)
	return x, y
`},
		{"a function that can fail", "(a, b []byte, first bool) (Row from a, Row from b) ! Short {", `
	if first {
		return Short{}
	}
	return Row{name: b}, Row{name: a}
`, `
	if first {
		return Short{}
	}
	return Row{name: a}, Row{name: b}
`},
		{"a call that can fail is handed on the other way round", "(a, b []byte, first bool) (Row from a, Row from b) ! Short {", `
	if first {
		return rows(a, b)
	}
	return tried(b, a)
`, `
	if first {
		return rows(a, b)
	}
	return tried(a, b)
`},
		{"the error is handed on, and the values the other way round", "(a, b []byte, first bool) (Row from a, Row from b) ! Short {", `
	x, y := tried(a, b) or return
	if first {
		return x, y
	}
	return y, x
`, `
	x, y := tried(a, b) or return
	if first {
		return rows(a, b)
	}
	return x, y
`},
		{"the block of an `or` gives them the other way round", "(a, b []byte) (Row from a, Row from b) {", `
	return tried(a, b) or { rows(b, a) }
`, `
	return tried(a, b) or { rows(a, b) }
`},
		{"one of two ways gives the second result the first one", "(a, b []byte, first bool) (Row from a, Row from b) ! Short {", `
	y := Row{name: b}
	if first {
		y = Row{name: a[1:]}
	}
	return Row{name: a}, y
`, `
	y := Row{name: b}
	if first {
		y = Row{name: b[1:]}
	}
	return Row{name: a}, y
`},
		{"one clause of a call speaks of both values", "(a, b []byte) (Row from a, Row from b) ! Short {", `
	return either(a, b)
`, `
	return tried(a, b)
`},
		{"one clause of a call speaks of both values, which are taken out", "(a, b []byte) (Row from a, Row from b) ! Short {", `
	x, y := either(a, b) or return
	return x, y
`, `
	x, y := either(b, b) or return
	look(x.name)
	return Row{name: a}, y
`},
		{"a view is made of the other one", "(a, b []byte) (Row from a, []byte from b) {", `
	return Row{name: b[1:]}, b
`, `
	return Row{name: a[1:]}, b
`},
		{"a view that can fail is made of the other one", "(a, b []byte) (int, []byte from b, Row from a) ! Short {", `
	if len(a) == 0 {
		return Short{}
	}
	return 1, b[:1], Row{name: b}
`, `
	if len(a) == 0 {
		return Short{}
	}
	return 1, b[:1], Row{name: a}
`},
		{"a view of a view", "(c, d Row) (Row from c, Row from d) {", `
	return Row{name: d.name[1:]}, d
`, `
	return Row{name: c.name[1:]}, d
`},
		{"the last of three", "(a, b []byte) (Row from (a, b), int, Row from a) {", `
	return Row{name: b}, 1, Row{name: b}
`, `
	return Row{name: b}, 1, Row{name: a}
`},
		{"something of the function's own", "(a, b []byte) (Row from a, Row from b) {", `
	c := []byte("c")
	return Row{name: a}, Row{name: c}
`, `
	c := []byte("c")
	look(c)
	return Row{name: a}, Row{name: b}
`},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			netsOnView(t, c.name, eachText+"\nfunc f"+c.sig+c.wrong+"}\n", true)
			netsOnView(t, c.name, eachText+"\nfunc f"+c.sig+c.right+"}\n", false)
			if problems := mir.Verify(loweredText(t, eachText+"\nfunc f"+c.sig+c.right+"}\n")); len(problems) > 0 {
				t.Errorf("%s, as it may be done: %s", c.name, strings.Join(problems, "\n"))
			}
		})
	}
}

// eachModeText has functions whose first result may be written and whose second may only be read,
// each lent by a parameter of its own, and a function that calls them.
const eachModeText = `package main

type Short struct{}

func (s Short) Error() string { return "short" }

func halves(a inout []int, b []int) ([]int from a, []int from b) { return a[:1], b[1:] }

func tried(a inout []int, b []int) ([]int from a, []int from b) ! Short {
	if len(b) == 0 {
		return Short{}
	}
	return a[:1], b[1:]
}

func use(a, b inout []int) {
	x, y := &halves(&a, b)
	x[0] = y[0]
	v, w := &tried(&a, b) or { return }
	v[0] = w[0]
}

func main() {}
`

// TestVerifierOnResultsWithClauses changes what the program says of a result that has a clause of
// its own, and asks the verifier. The front end writes none of these programs.
func TestVerifierOnResultsWithClauses(t *testing.T) {
	if problems := mir.Verify(loweredText(t, eachModeText)); len(problems) != 0 {
		t.Fatalf("the program as it is: %s", strings.Join(problems, "\n"))
	}
	// said changes the statement which says what value part of the result of main.tried borrows, or,
	// where part is 0, the first one that says it of a result of main.halves.
	said := func(part int32, change func(s *mir.Stmt)) func(t *testing.T, p *mir.Program) {
		return func(t *testing.T, p *mir.Program) {
			f := p.Funcs[funcNamed(t, *p, "main.use")]
			b, i := stmtWhere(t, f, "what a result borrows", func(s mir.Stmt) bool {
				return s.Kind == mir.StmtHeld && s.Part == part
			})
			change(&f.Blocks[b].Stmts[i])
		}
	}
	// from changes the sources that the signature of a function names.
	from := func(fn string, change func(from []types.Source) []types.Source) func(t *testing.T, p *mir.Program) {
		return func(t *testing.T, p *mir.Program) {
			f := &p.Funcs[funcNamed(t, *p, fn)]
			f.From = change(append([]types.Source{}, f.From...))
		}
	}
	const elsewhere = "is said to borrow from another place than the one that the call lends"
	const unnamed = "a function returns a borrow, and has no parameter that it borrows from"
	const writes = "a function lends its caller a place for writing, and is itself lent it for reading, or the other way round"
	first := func(from []types.Source) []types.Source { return from[:1] }
	turned := func(from []types.Source) []types.Source {
		from[0].Only, from[1].Only = from[1].Only, from[0].Only
		return from
	}
	for _, c := range []struct {
		name  string
		harm  func(t *testing.T, p *mir.Program)
		wants string
	}{
		{"a result that borrows from nothing", from("main.halves", first), unnamed},
		{"a value that borrows from nothing", from("main.tried", first), unnamed},
		{"the clauses of two results change places", from("main.halves", turned), writes},
		{"the clauses of two values change places", from("main.tried", turned), writes},
		{"another value is meant", said(1, func(s *mir.Stmt) { s.Part = 2 }), elsewhere},
		{"all values are meant", said(2, func(s *mir.Stmt) { s.Part = 0 }), elsewhere},
		{"a value is meant where there is none", said(0, func(s *mir.Stmt) { s.Part = 1 }), elsewhere},
		{"a value that may only be read is written", said(2, func(s *mir.Stmt) { s.Mut = true }), elsewhere},
		{"a value that may be written is only read", said(1, func(s *mir.Stmt) { s.Mut = false }), elsewhere},
		{"a value is not the first thing that is said", said(1, func(s *mir.Stmt) { s.Flag = true }), elsewhere},
		{"a value is the first thing that is said", said(2, func(s *mir.Stmt) { s.Flag = false }), elsewhere},
		{"the place that another value borrows", said(2, func(s *mir.Stmt) { s.Base.Root = 0 }), elsewhere},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := loweredText(t, eachModeText)
			c.harm(t, &p)
			problems := mir.Verify(p)
			for _, problem := range problems {
				if strings.Contains(problem, c.wants) {
					return
				}
			}
			t.Errorf("the verifier does not say %q; it says %q", c.wants, problems)
		})
	}
}
