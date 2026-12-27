package build

import (
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/drop"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/own"
)

// viewsText declares the types and the functions that the programs of the tests below use. A
// `row` borrows what it refers to, a `page` owns a list and a text as well.
const viewsText = `package main

type row view struct {
	key []byte
	n   int
	own [4]byte
}

type page view struct {
	path []byte
	rows sink []row
	text sink []byte
}

type half view struct {
	some []row
	one  row
}

type holder struct{ d []byte }

func (h inout holder) set() { h.d = []byte("set") }

func (h holder) bytes() []byte from h { return h.d }

func (h inout holder) room() []byte from h { return h.d }

func (h inout holder) self() holder from h { return h }

func show(r inout row) { println(string(r.key), r.n) }

func count(rows []row) int { return len(rows) }

func fresh(b inout var []byte) { b = []byte("fresh") }

func both(r inout row, b inout var []byte) {
	fresh(&b)
	show(&r)
}

func split(b []byte) []row { return []row{row{key: b[:1]}, row{key: b[1:]}} }

func most(rows []row) []row from &rows { return rows[1:] }

func rest(rows []row) []row from rows {
	out := []row{}
	for _, r := range rows {
		out = append(out, r)
	}
	return out
}

func (r row) peek() []byte from &r { return r.own[:] }

func (p page) all() []row from &p { return p.rows }

func (p page) some(n int) []row? from &p {
	if n > len(p.rows) {
		return none
	}
	return p.rows[n:]
}

func done(p sink page) {}

func eat(rows sink []row) {}

func beside(r row, p sink page) { println(len(r.key)) }

func among(rows []row, all sink []row) { println(len(rows)) }

func made(b []byte) row { return row{key: b} }

func call(r row, f func()) {
	f()
	println(string(r.key))
}

func main() {}

`

// netsOnView hands a program to the ownership checker, and to the verifier of borrows alone. Each
// of the two has to find something in it where it is wrong, and nothing where it is right.
func netsOnView(t *testing.T, name string, text string, wrong bool) {
	t.Helper()
	program := loweredText(t, text)
	found := own.Check(program)
	problems := mir.VerifyBorrows(drop.Elaborate(program))
	switch {
	case wrong && len(found) == 0:
		t.Errorf("%s: the ownership checker accepts the function", name)
	case wrong && len(problems) == 0:
		t.Errorf("%s: without the ownership checker, the verifier of borrows accepts the function", name)
	case !wrong && len(found) > 0:
		t.Errorf("%s, as it may be done: %s", name, found[0].Message)
	case !wrong && len(problems) > 0:
		t.Errorf("%s, as it may be done: %s", name, strings.Join(problems, "\n"))
	}
}

// TestSecondNetHoldsViews takes functions that let a view, a slice of views or a deferred call
// use what is not there any more, and asks the verifier of borrows alone, with the ownership
// checker left out. The ownership checker refuses each of them first, so that a verifier which
// went quiet would show nowhere else. The function that stands beside each of them does the
// same in the right order, and nothing may be found in it.
func TestSecondNetHoldsViews(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		wrong string
		right string
	}{
		{"a view is moved into a call beside a view of what it owns", `
	b := []byte("ab")
	p := page{path: b, text: []byte("cd")}
	r := row{key: p.text}
	beside(r, p)`, `
	b := []byte("ab")
	p := page{path: b, text: []byte("cd")}
	r := row{key: p.path}
	beside(r, p)`},
		{"rows are moved into a call beside a window of them", `
	b := []byte("ab")
	rows := split(b)
	among(rows[1:], rows)`, `
	b := []byte("ab")
	rows, more := split(b), split(b)
	among(rows[1:], more)`},
		{"the source is written, and the number of the rows is asked for", `
	b := []byte("ab")
	rows := split(b)
	b[0] = 'x'
	println(len(rows))`, `
	b := []byte("ab")
	rows := split(b)
	println(len(rows))
	b[0] = 'x'`},
		{"the source is written, and the rows are lent", `
	b := []byte("ab")
	rows := split(b)
	b = append(b, 'x')
	println(count(rows))`, `
	b := []byte("ab")
	rows := split(b)
	println(count(rows))
	b = append(b, 'x')`},
		{"the source is written, and a row is appended", `
	b := []byte("ab")
	rows := split(b)
	b[0] = 'x'
	rows = append(rows, row{})`, `
	b := []byte("ab")
	rows := split(b)
	rows = append(rows, row{})
	b[0] = 'x'`},
		{"the source is written, and the rows are cleared", `
	b := []byte("ab")
	rows := split(b)
	b[0] = 'x'
	clear(rows)`, `
	b := []byte("ab")
	rows := split(b)
	clear(rows)
	b[0] = 'x'`},
		{"the source is written, and rows are copied over the rows", `
	b := []byte("ab")
	rows := split(b)
	b[0] = 'x'
	copy(rows, []row{row{}})`, `
	b := []byte("ab")
	rows := split(b)
	copy(rows, []row{row{}})
	b[0] = 'x'`},
		{"what a row was given later is written", `
	b, c := []byte("ab"), []byte("cd")
	rows := split(b)
	rows[1].key = c
	c[0] = 'x'
	println(count(rows))`, `
	b, c := []byte("ab"), []byte("cd")
	rows := split(b)
	rows[1].key = c
	println(count(rows))
	c[0] = 'x'`},
		{"what an appended row borrows is written", `
	b, c := []byte("ab"), []byte("cd")
	rows := split(b)
	rows = append(rows, row{key: c})
	c[0] = 'x'
	println(count(rows))`, `
	b, c := []byte("ab"), []byte("cd")
	rows := split(b)
	rows = append(rows, row{key: c})
	println(count(rows))
	c[0] = 'x'`},
		{"what an element of an array of views borrows is written", `
	b := []byte("ab")
	var three [3]row
	three[1].key = b
	b[0] = 'x'
	println(string(three[0].key))`, `
	b := []byte("ab")
	var three [3]row
	three[1].key = b
	println(string(three[0].key))
	b[0] = 'x'`},
		{"a row that was taken out is used", `
	b := []byte("ab")
	rows := split(b)
	r := pop(&rows) or { return }
	rows = []row{}
	b[0] = 'x'
	println(string(r.key))`, `
	b := []byte("ab")
	rows := split(b)
	r := pop(&rows) or { return }
	rows = []row{}
	println(string(r.key))
	b[0] = 'x'`},
		{"rows are appended while a window of them is used", `
	b := []byte("ab")
	rows := split(b)
	w := most(rows)
	rows = append(rows, row{})
	println(len(w))`, `
	b := []byte("ab")
	rows := split(b)
	w := most(rows)
	println(len(w))
	rows = append(rows, row{})`},
		{"the source of rows that were made from others is written", `
	b := []byte("ab")
	rows := split(b)
	r := rest(rows)
	rows = []row{}
	b[0] = 'x'
	println(count(r))`, `
	b := []byte("ab")
	rows := split(b)
	r := rest(rows)
	rows = []row{}
	println(count(r))
	b[0] = 'x'`},
		{"what rows borrow that were copied over the rows is written", `
	b, c := []byte("ab"), []byte("cd")
	rows := split(b)
	copy(rows, split(c))
	c[0] = 'x'
	println(count(rows))`, `
	b, c := []byte("ab"), []byte("cd")
	rows := split(b)
	copy(rows, split(c))
	println(count(rows))
	c[0] = 'x'`},
		{"what rows borrow that were appended to the rows is written", `
	b, c := []byte("ab"), []byte("cd")
	rows := split(b)
	rows = append(rows, split(c)...)
	c[0] = 'x'
	println(count(rows))`, `
	b, c := []byte("ab"), []byte("cd")
	rows := split(b)
	rows = append(rows, split(c)...)
	println(count(rows))
	c[0] = 'x'`},
		{"rows are appended at once while a window of the slice is used", `
	b, c := []byte("ab"), []byte("cd")
	rows := split(b)
	w := rows[1:]
	rows = append(rows, split(c)...)
	println(len(w))`, `
	b, c := []byte("ab"), []byte("cd")
	rows := split(b)
	w := rows[1:]
	println(len(w))
	rows = append(rows, split(c)...)`},
		{"what a row borrows is written, and a borrow of the row is used", `
	b := []byte("ab")
	rows := split(b)
	e := &rows[0]
	b[0] = 'x'
	show(&e)`, `
	b := []byte("ab")
	rows := split(b)
	e := &rows[0]
	show(&e)
	b[0] = 'x'`},
		{"what the rows borrow is written, and a view that refers to the rows is used", `
	b := []byte("ab")
	rows := split(b)
	h := half{some: rows}
	b[0] = 'x'
	println(string(h.some[0].key))`, `
	b := []byte("ab")
	rows := split(b)
	h := half{some: rows}
	println(string(h.some[0].key))
	b[0] = 'x'`},
		{"the rows are given up while a view that refers to them is used", `
	b := []byte("ab")
	rows := split(b)
	h := half{some: rows}
	rows = []row{}
	println(len(h.some))`, `
	b := []byte("ab")
	rows := split(b)
	h := half{some: rows}
	println(len(h.some))
	rows = []row{}`},
		{"what a view in a view borrows is written", `
	b := []byte("ab")
	r := row{key: b}
	h := half{one: r}
	r = row{}
	b[0] = 'x'
	println(string(h.one.key))`, `
	b := []byte("ab")
	r := row{key: b}
	h := half{one: r}
	r = row{}
	println(string(h.one.key))
	b[0] = 'x'`},
		{"rows live longer than what they borrow", `
	rows := []row{}
	if len(rows) == 0 {
		b := []byte("ab")
		rows = append(rows, row{key: b})
	}
	println(count(rows))`, `
	b := []byte("ab")
	rows := []row{}
	if len(rows) == 0 {
		rows = append(rows, row{key: b})
	}
	println(count(rows))`},
		{"a page is moved while a row refers to its text", `
	b := []byte("ab")
	p := page{path: b, text: clone(b)}
	r := row{key: p.text}
	done(p)
	println(string(r.key))`, `
	b := []byte("ab")
	p := page{path: b, text: clone(b)}
	r := row{key: p.path}
	done(p)
	println(string(r.key))`},
		{"the text of a page grows while a row refers to it", `
	b := []byte("ab")
	p := page{path: b, text: clone(b)}
	r := row{key: p.text}
	p.text = append(p.text, 'x')
	println(string(r.key))`, `
	b := []byte("ab")
	p := page{path: b, text: clone(b)}
	r := row{key: p.path}
	p.text = append(p.text, 'x')
	println(string(r.key))`},
		{"what a row of a page borrows is written", `
	b, c := []byte("ab"), []byte("cd")
	p := page{path: b}
	p.rows = append(p.rows, row{key: c})
	c[0] = 'x'
	done(p)`, `
	b, c := []byte("ab"), []byte("cd")
	p := page{path: b}
	p.rows = append(p.rows, row{key: c})
	done(p)
	c[0] = 'x'`},
		{"a function value writes what the view beside it borrows", `
	b := []byte("ab")
	r := row{key: b}
	call(r, func() { b = []byte("new") })`, `
	b, c := []byte("ab"), []byte("cd")
	r := row{key: b}
	call(r, func() { c = []byte("new") })
	println(len(c))`},
		{"what a cut of a cut of a result borrows is written through a borrow", `
	x := holder{d: []byte("abcd")}
	e := &x
	y := made(e.d)
	r := row{key: y.key[1:]}
	z := row{key: r.key[1:]}
	e.set()
	println(string(z.key))`, `
	x := holder{d: []byte("abcd")}
	e := &x
	y := made(e.d)
	r := row{key: y.key[1:]}
	z := row{key: r.key[1:]}
	println(string(z.key))
	e.set()`},
		{"a deferred call writes what the view of the next one borrows", `
	b := []byte("ab")
	r := row{key: b}
	defer show(&r)
	defer fresh(&b)`, `
	b := []byte("ab")
	defer fresh(&b)
	r := row{key: b}
	defer show(&r)`},
		{"a deferred call writes what the view of the next one is given later", `
	b := []byte("ab")
	r := row{}
	defer show(&r)
	defer fresh(&b)
	r.key = b`, `
	b, c := []byte("ab"), []byte("cd")
	r := row{}
	defer show(&r)
	defer fresh(&c)
	r.key = b`},
		{"one deferred call writes what its view borrows", `
	b := []byte("ab")
	r := row{key: b}
	defer both(&r, &b)`, `
	b, c := []byte("ab"), []byte("cd")
	r := row{key: b}
	defer both(&r, &c)`},
		{"one deferred call writes what its view is given later", `
	b := []byte("ab")
	r := row{}
	defer both(&r, &b)
	r.key = b`, `
	b, c := []byte("ab"), []byte("cd")
	r := row{key: c}
	defer both(&r, &b)
	r.key = c[1:]`},
		{"one deferred call writes what the view behind its borrow borrows", `
	b := []byte("ab")
	r := row{key: b}
	e := &r
	defer both(&e, &b)`, `
	b, c := []byte("ab"), []byte("cd")
	r := row{key: b}
	e := &r
	defer both(&e, &c)`},
		{"a deferred call that the view lends itself to comes after a write", `
	b := []byte("ab")
	r := row{key: b}
	defer r.peek()
	defer fresh(&b)`, `
	b := []byte("ab")
	defer fresh(&b)
	r := row{key: b}
	defer r.peek()`},
		{"the source is written after the deferred call that uses the view", `
	b := []byte("ab")
	r := row{key: b}
	if len(b) > 1 {
		defer show(&r)
	}
	b = append(b, 'x')`, `
	b := []byte("ab")
	r := row{key: b}
	if len(b) > 1 {
		defer show(&r)
	} else {
		b = append(b, 'x')
	}`},
		{"a deferred call uses a row of a slice, and the source is written", `
	b := []byte("ab")
	rows := split(b)
	defer show(&rows[0])
	b[0] = 'x'`, `
	b := []byte("ab")
	rows := split(b)
	b[0] = 'x'
	rows = split(b)
	defer show(&rows[0])`},
		{"a deferred call uses a window of rows, and the source is written", `
	b := []byte("ab")
	rows := split(b)
	w := rows[1:]
	defer count(w)
	b[0] = 'x'`, `
	b := []byte("ab")
	rows := split(b)
	w := rows[1:]
	defer count(w)
	println(len(b))`},
		{"one deferred call writes what its view still borrows, or no more", `
	b := []byte("ab")
	r := row{key: b}
	defer both(&r, &b)
	if len(b) > 1 {
		r = row{}
	}`, `
	b := []byte("ab")
	r := row{key: b}
	defer both(&r, &b)
	r = row{}`},
		{"the source is written, and the rows are cut", `
	b := []byte("ab")
	rows := split(b)
	b[0] = 'x'
	rows = rows[:1]`, `
	b := []byte("ab")
	rows := split(b)
	rows = rows[:1]
	b[0] = 'x'`},
		{"rows that were cut still borrow what they did", `
	b, c := []byte("ab"), []byte("cd")
	rows := split(b)
	rows = rows[:0]
	rows = append(rows, row{key: c})
	b[0] = 'x'
	println(count(rows))`, `
	b, c := []byte("ab"), []byte("cd")
	rows := split(b)
	rows = []row{}
	rows = append(rows, row{key: c})
	b[0] = 'x'
	println(count(rows))`},
		{"the source is written, and rows are appended to a field", `
	b, c := []byte("ab"), []byte("cd")
	p, more := page{path: b}, split(c)
	b[0] = 'x'
	p.rows = append(p.rows, more...)`, `
	b, c := []byte("ab"), []byte("cd")
	p, more := page{path: b}, split(c)
	p.rows = append(p.rows, more...)
	b[0] = 'x'`},
		{"the source is written, and the rows in a field are cut", `
	b := []byte("ab")
	p := page{path: b}
	b[0] = 'x'
	p.rows = p.rows[:0]`, `
	b := []byte("ab")
	p := page{path: b}
	p.rows = p.rows[:0]
	b[0] = 'x'`},
		{"a deferred call takes rows over, and the source is written", `
	b := []byte("ab")
	rows := split(b)
	defer eat(rows)
	b[0] = 'x'`, `
	b := []byte("ab")
	rows := split(b)
	b[0] = 'x'
	rows = split(b)
	defer eat(rows)`},
		{"a deferred call is given rows that are made for it, and the source is written", `
	b := []byte("ab")
	defer count([]row{row{key: b}})
	b = append(b, 'x')`, `
	b := []byte("ab")
	b = append(b, 'x')
	defer count([]row{row{key: b}})`},
		{"a deferred call takes over a page of a block", `
	b := []byte("ab")
	if len(b) > 1 {
		c := []byte("cd")
		defer done(page{path: b, rows: split(c)})
	}`, `
	b := []byte("ab")
	if len(b) > 1 {
		defer done(page{path: b, rows: split(b)})
	}`},
		{"one deferred call takes rows over, and another writes the source before it", `
	b := []byte("ab")
	defer eat(split(b))
	defer fresh(&b)`, `
	b := []byte("ab")
	defer fresh(&b)
	defer eat(split(b))`},
		{"a row is copied out of a window that a call lends, and the source is written", `
	b := []byte("ab")
	rows := split(b)
	r := most(rows)[0]
	b[0] = 'x'
	println(r.n)
	println(string(r.key))`, `
	b := []byte("ab")
	rows := split(b)
	r := most(rows)[0]
	rows = append(rows, row{})
	println(string(r.key))`},
		{"what a row in a lent window borrows is written", `
	b := []byte("ab")
	rows := split(b)
	k := most(rows)[0].key
	b[0] = 'x'
	println(string(k))`, `
	b := []byte("ab")
	rows := split(b)
	k := most(rows)[0].key
	rows = []row{}
	println(string(k))`},
		{"a slice grows while a window that a call lends is used", `
	b := []byte("ab")
	rows := split(b)
	w := most(rows)
	rows = append(rows, row{})
	println(string(w[0].key))`, `
	b := []byte("ab")
	rows := split(b)
	w := most(rows)
	r := w[0]
	rows = append(rows, row{})
	println(string(r.key))`},
		{"a slice grows while an element of a lent window is borrowed", `
	b := []byte("ab")
	rows := split(b)
	r := &most(rows)[0]
	rows = append(rows, row{})
	println(string(r.key))`, `
	b := []byte("ab")
	rows := split(b)
	r := &most(rows)[0]
	println(string(r.key))
	rows = append(rows, row{})`},
		{"a row lends itself out of a lent window, and the slice grows", `
	b := []byte("ab")
	rows := split(b)
	k := most(rows)[0].peek()
	rows = append(rows, row{})
	println(len(k))`, `
	b := []byte("ab")
	rows := split(b)
	k := most(rows)[0].peek()
	println(len(k))
	rows = append(rows, row{})`},
		{"a row out of a window of a window, and the source goes", `
	r := row{}
	if r.n == 0 {
		b := []byte("abc")
		rows := split(b)
		r = most(most(rows))[0]
	}
	println(string(r.key))`, `
	b := []byte("abc")
	r := row{}
	if r.n == 0 {
		rows := split(b)
		r = most(most(rows))[0]
	}
	println(string(r.key))`},
		{"a row out of what a page lends, and what the page borrows is written", `
	b := []byte("ab")
	r := row{}
	if r.n == 0 {
		p := page{path: b, rows: split(b)}
		r = p.all()[0]
	}
	b[0] = 'x'
	println(string(r.key))`, `
	b := []byte("ab")
	r := row{}
	if r.n == 0 {
		p := page{path: b, rows: split(b)}
		r = p.all()[0]
	}
	println(string(r.key))
	b[0] = 'x'`},
		{"a row out of what a page may lend, and the source is written", `
	b := []byte("ab")
	p := page{path: b, rows: split(b)}
	r := row{}
	if w := p.some(1) {
		r = w[0]
	}
	b[0] = 'x'
	println(string(r.key))`, `
	b := []byte("ab")
	r := row{}
	if r.n == 0 {
		p := page{path: b, rows: split(b)}
		if w := p.some(1) {
			r = w[0]
		}
	}
	println(string(r.key))`},
		{"rows are gathered out of a lent window, and the source is written", `
	b := []byte("ab")
	rows, more := split(b), []row{}
	more = append(more, most(rows)...)
	b[0] = 'x'
	println(count(more))`, `
	b := []byte("ab")
	rows, more := split(b), []row{}
	more = append(more, most(rows)...)
	rows = []row{}
	println(count(more))
	b[0] = 'x'`},
		{"rows are cut while a window of them is used", `
	b := []byte("ab")
	rows := split(b)
	w := rows[1:]
	rows = rows[:1]
	println(string(w[0].key))`, `
	b := []byte("ab")
	rows := split(b)
	w := rows[1:]
	println(string(w[0].key))
	rows = rows[:1]`},
		{"a view is used by a deferred call of a loop, and the source is written there or on the other way", `
	b, c, d := []byte("ab"), []byte("cd"), []byte("ef")
	first, second, third := made(c), made(c), made(b)
	println(second.n)
	if len(b) == 1 {
		println("none")
	} else {
		defer first.peek()
		for range 2 {
			defer show(&third)
			second.key = d
			b[0] = 'x'
		}
	}`, `
	b, c, d := []byte("ab"), []byte("cd"), []byte("ef")
	first, second, third := made(c), made(c), made(b)
	println(second.n)
	if len(b) == 1 {
		b[0] = 'x'
	} else {
		defer first.peek()
		for range 2 {
			defer show(&third)
			second.key = d
		}
	}`},
		{"a view that a deferred call uses is given what a block holds", `
	r := row{}
	defer show(&r)
	if r.n == 0 {
		b := []byte("ab")
		r.key = b
	}`, `
	b := []byte("ab")
	r := row{}
	defer show(&r)
	if r.n == 0 {
		r.key = b
	}`},
		{"the rows are given another value in a loop over what a call lends of them", `
	b := []byte("ab")
	p := page{rows: split(b)}
	println(b[1])
	for _, r := range p.all() {
		p.rows = []row{}
		println(r.n)
	}`, `
	b := []byte("ab")
	p := page{rows: split(b)}
	println(b[1])
	for _, r := range p.all() {
		println(r.n)
	}
	p.rows = []row{}`},
		{"the same in an element of a slice", `
	b := []byte("ab")
	pages := []page{page{rows: split(b)}}
	for _, r := range pages[0].all() {
		println(r.n)
		pages[0].rows = append(pages[0].rows, row{})
	}`, `
	b := []byte("ab")
	pages := []page{page{rows: split(b)}}
	for _, r := range pages[0].all() {
		println(r.n)
	}
	pages[0].rows = append(pages[0].rows, row{})`},
		{"the same with a variable for the window", `
	b := []byte("ab")
	p := page{rows: split(b)}
	w := most(p.all())
	for _, r := range w {
		println(r.n)
		p.rows = p.rows[:1]
	}`, `
	b := []byte("ab")
	p := page{rows: split(b)}
	w := most(p.all())
	for _, r := range w {
		println(r.n)
	}
	p.rows = p.rows[:1]`},
		{"bytes are given another value in a loop over what a call lends of them", `
	h := holder{d: []byte("ab")}
	if len(h.d) > 5 {
		println(0)
	}
	for _, c := range h.bytes() {
		h.d = []byte{}
		println(c)
	}`, `
	h := holder{d: []byte("ab")}
	w := &h.room()
	for i, c := range w {
		w[i] = c + 1
	}
	h.d = []byte{}`},
		{"bytes are given another value through what a call lends, in a loop over them", `
	h := holder{d: []byte("ab")}
	p := &h
	e := &p.self()
	for _, c := range p.d {
		e.d = []byte{}
		println(c)
	}`, `
	h := holder{d: []byte("ab")}
	p := &h
	e := &p.self()
	for i, c := range e.d {
		e.d[i] = c + 1
	}
	e.d = []byte{}`},
	}
	for _, c := range cases {
		for _, way := range []struct {
			body  string
			wrong bool
		}{{c.wrong, true}, {c.right, false}} {
			text := viewsText + "func asked() {" + way.body + "\n}\n"
			netsOnView(t, c.name, text, way.wrong)
		}
	}
}

// TestSecondNetHoldsWhatAFunctionHandsBack does the same for functions that return views: what
// they hand back refers only to what the caller lends them.
func TestSecondNetHoldsWhatAFunctionHandsBack(t *testing.T) {
	cases := []struct {
		name  string
		wrong string
		right string
	}{
		{"a view that the function was given", `(r sink row) row {
	b := []byte("ab")
	r.key = b
	return r
}`, `(r sink row) row {
	b := []byte("ab")
	r.n = len(b)
	return r
}`},
		{"a copy of a view", `(r row) row {
	b := []byte("ab")
	r.key = b
	return r
}`, `(r row) row {
	r.key = r.key[1:]
	return r
}`},
		{"a view that is made of one that the function was given", `(b []byte, r sink row) row from b {
	return row{key: r.key}
}`, `(b []byte, r sink row) row from b {
	return row{key: b, n: r.n}
}`},
		{"rows that the function was given", `(rows sink []row) []row {
	b := []byte("ab")
	rows = append(rows, row{key: b})
	return rows
}`, `(rows sink []row) []row {
	rows = append(rows, row{key: rows[0].key})
	return rows
}`},
		{"rows that the function was given and cuts", `(rows sink []row) []row {
	b := []byte("ab")
	rows = rows[:1]
	rows[0].key = b
	return rows
}`, `(rows sink []row) []row {
	rows = rows[:1]
	return rows
}`},
		{"a row out of what a page lends", `(p page) row from p {
	b := []byte("ab")
	r := p.all()[0]
	r.key = b
	return r
}`, `(p page) row from p {
	r := p.all()[0]
	r.key = r.key[1:]
	return r
}`},
		{"what a page owns, by a clause that names what it borrows", `(p page) []byte from p { return p.text }`, `(p page) []byte from &p { return p.text }`},
		{"a row that refers to what a page owns", `(p page) []row from p {
	out := []row{}
	out = append(out, row{key: p.text})
	return out
}`, `(p page) []row from p {
	out := []row{}
	out = append(out, row{key: p.path})
	return out
}`},
		{"a page with a row that refers to a variable of the function", `(b []byte) page {
	c := clone(b)
	return page{path: b, rows: []row{row{key: c}}}
}`, `(b []byte) page {
	c := clone(b)
	return page{path: b, rows: []row{row{key: b}}, text: c}
}`},
	}
	for _, c := range cases {
		for _, way := range []struct {
			body  string
			wrong bool
		}{{c.wrong, true}, {c.right, false}} {
			netsOnView(t, c.name, viewsText+"func asked"+way.body+"\n", way.wrong)
		}
	}
}
