package build

import (
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/own"
	"github.com/comeback-lang/comeback/internal/types"
)

// valuesText declares what the programs of the tests below use beside viewsText: functions that
// take function values of each kind that borrows, and a sequence of views.
const valuesText = viewsText + `
type entry struct {
	name []byte
	hits int
}

func run(f func()) { f() }

func change(f mutating func()) { f() }

func with(b []byte, f func(r row)) { f(row{key: b}) }

func handed(r inout row, f func(r inout row)) { f(&r) }

func each(b []byte, f func(b []byte) row) int { return len(f(b).key) }

func turns(yield func(int) bool) { _ = yield(1) && yield(2) }

func lines(yield func(row) bool) {
	b := []byte("ab")
	_ = yield(row{key: b}) && yield(row{key: b[1:]})
}

func at(es []entry, i int) entry from es { return es[i] }

func edit(es inout []entry, i int) entry from es { return es[i] }

func find(es []entry, n int) entry? from es {
	if n < len(es) {
		return es[n]
	}
	return none
}

func second(a []byte, b []byte) row from b { return row{key: b} }

type source interface {
	At(i int) entry from receiver
	inout Ref(i int) entry from receiver
	Row(i int) row
	Turns() (func(yield func(int) bool)) from receiver
	Of(es []entry, i int) entry from es
}

type table struct { es []entry }

func (t table) At(i int) entry from t { return t.es[i] }

func (t inout table) Ref(i int) entry from t { return t.es[i] }

func (t table) Row(i int) row { return row{key: t.es[i].name} }

func (t table) Turns() (func(yield func(int) bool)) from t {
	return func(yield func(int) bool) { _ = yield(len(t.es)) && yield(2) }
}

func (t table) Of(es []entry, i int) entry from es { return es[i] }

type either interface {
	table
	At(i int) entry from receiver
	Row(i int) row
}

func full() table { return table{es: []entry{entry{name: []byte("ab"), hits: 1}, entry{name: []byte("c"), hits: 2}}} }

func hold(s sink source) { println(s.At(0).hits) }

func bump(a, b inout entry) { a.hits, b.hits = b.hits, a.hits }

type cellOf[T any] view struct { x T }

func bumps(xs inout []int) (mutating func()) from xs { return func() { xs[0]++ } }

`

// TestSecondNetHoldsViewsInFunctionValues does what TestSecondNetHoldsViews does for the views
// that a function literal captures, for the views that a function value is lent, and for what a
// call through a function value or an interface value returns.
func TestSecondNetHoldsViewsInFunctionValues(t *testing.T) {
	cases := []struct {
		name  string
		wrong string
		right string
	}{
		{"the source is written while a literal that captured the view is called later", `() {
	b := []byte("ab")
	r := row{key: b}
	f := func() int { return len(r.key) }
	b[0] = 'x'
	println(f())
}`, `() {
	b := []byte("ab")
	r := row{key: b}
	f := func() int { return len(r.key) }
	println(f())
	b[0] = 'x'
}`},
		{"a literal gives a captured view another source", `() {
	b, c := []byte("ab"), []byte("cd")
	r := row{key: b}
	change(func() { r.key = c })
	c[0] = c[1]
	show(&r)
}`, `() {
	b, c := []byte("ab"), []byte("cd")
	r := row{key: b}
	change(func() { r.key = r.key[1:] })
	c[0] = c[1]
	show(&r)
}`},
		{"a literal grows captured rows by a row of its own", `() {
	b := []byte("ab")
	rows := split(b)
	change(func() {
		c := []byte("cd")
		rows = append(rows, row{key: c})
	})
	println(count(rows))
}`, `() {
	b := []byte("ab")
	rows := split(b)
	change(func() { rows = append(rows, rows[0]) })
	println(count(rows))
}`},
		{"a literal keeps the view that it is lent", `() {
	b, c := []byte("ab"), []byte("cd")
	last := row{key: b}
	with(c, func(r row) { last = r })
	show(&last)
}`, `() {
	b, c := []byte("ab"), []byte("cd")
	last := row{key: b}
	with(c, func(r row) { last.n = r.n })
	show(&last)
}`},
		{"a literal gives the view that it is lent for writing what it captured", `() {
	b, c := []byte("ab"), []byte("cd")
	r := row{key: b}
	handed(&r, func(x inout row) { x.key = c })
	c[0] = c[1]
	show(&r)
}`, `() {
	b, c := []byte("ab"), []byte("cd")
	r := row{key: b}
	handed(&r, func(x inout row) { x.key = x.key[1:] })
	c[0] = c[1]
	show(&r)
}`},
		{"the body of a loop over a function keeps the view of a turn", `() {
	b := []byte("ab")
	last := row{key: b}
	for r := range lines {
		last = r
	}
	show(&last)
}`, `() {
	b := []byte("ab")
	last := row{key: b}
	for r := range lines {
		last.n += len(r.key)
	}
	show(&last)
}`},
		{"the body of a loop over a function writes what a view borrows that it uses", `() {
	b := []byte("ab")
	r := row{key: b}
	for i := range turns {
		b[0] = byte(i)
		println(len(r.key))
	}
}`, `() {
	b := []byte("ab")
	r := row{key: b}
	for i := range turns {
		println(len(r.key), i)
	}
	b[0] = 'x'
}`},
		{"a deferred literal uses a view whose source is written", `() {
	b := []byte("ab")
	r := row{key: b}
	defer func() { show(&r) }()
	b[0] = 'x'
}`, `() {
	b, c := []byte("ab"), []byte("cd")
	r := row{key: b}
	defer func() { show(&r) }()
	r = row{key: c}
	b[0] = 'x'
}`},
		{"a deferred call through a function value is lent a view whose source is written", `(f func(r row)) {
	b := []byte("ab")
	defer f(row{key: b})
	b[0] = 'x'
}`, `(f func(r row)) {
	b := []byte("ab")
	b[0] = 'x'
	defer f(row{key: b})
}`},
		{"a call through a function value returns a view, and its source is written", `(f func(b []byte) row) {
	b := []byte("ab")
	r := f(b)
	b[0] = 'x'
	show(&r)
}`, `(f func(b []byte) row) {
	b := []byte("ab")
	r := f(b)
	show(&r)
	b[0] = 'x'
}`},
		{"the type of a function value names the second parameter", `(f func(a []byte, b []byte) row from b) {
	b, c := []byte("ab"), []byte("cd")
	r := f(c, b)
	b[0] = 'x'
	show(&r)
}`, `(f func(a []byte, b []byte) row from b) {
	b, c := []byte("ab"), []byte("cd")
	r := f(c, b)
	c[0] = c[1]
	show(&r)
}`},
		{"a literal returns what it captured", `() {
	b, c := []byte("ab"), []byte("cd")
	println(each(b, func(b []byte) row { return row{key: c} }))
}`, `() {
	b, c := []byte("ab"), []byte("cd")
	println(each(b, func(b []byte) row { return row{key: b, n: len(c)} }))
}`},
		{"a call through a function value lends an element, and the slice grows", `(f func(es []entry, i int) entry from es) {
	es := []entry{entry{hits: 1}}
	e := &f(es, 0)
	es = append(es, entry{hits: 2})
	println(e.hits)
}`, `(f func(es []entry, i int) entry from es) {
	es := []entry{entry{hits: 1}}
	e := &f(es, 0)
	println(e.hits)
	es = append(es, entry{hits: 2})
}`},
		{"a call through a function value lends an element for writing, twice", `(f func(es inout []entry, i int) entry from es) {
	es := []entry{entry{hits: 1}}
	d := &f(&es, 0)
	e := &f(&es, 0)
	d.hits = 2
	e.hits = 3
}`, `(f func(es inout []entry, i int) entry from es) {
	es := []entry{entry{hits: 1}}
	d := &f(&es, 0)
	d.hits = 2
	e := &f(&es, 0)
	e.hits = 3
}`},
		{"a call through a function value may lend an element, and the slice is given away", `(f func(es []entry, n int) entry? from es, use func(es sink []entry)) {
	es := []entry{entry{hits: 1}}
	if e := &f(es, 0) {
		use(es)
		println(e.hits)
	}
}`, `(f func(es []entry, n int) entry? from es, use func(es sink []entry)) {
	es := []entry{entry{hits: 1}}
	if e := &f(es, 0) {
		println(e.hits)
	}
	use(es)
}`},
		{"an interface value is replaced while a place is used that its method lent", `() {
	var s source = full()
	e := &s.At(0)
	s = full()
	println(e.hits)
}`, `() {
	var s source = full()
	e := &s.At(0)
	println(e.hits)
	s = full()
}`},
		{"an interface value is given away while a place is used that its method lent", `() {
	var s source = full()
	e := &s.At(0)
	hold(s)
	println(e.hits)
}`, `() {
	var s source = full()
	e := &s.At(0)
	println(e.hits)
	hold(s)
}`},
		{"an interface value lends a place to be written while another one is written", `() {
	var s source = full()
	e := &s.Ref(0)
	s.Ref(1).hits = 4
	e.hits = 3
}`, `() {
	var s source = full()
	e := &s.At(0)
	println(s.At(1).hits)
	println(e.hits)
}`},
		{"an interface value lends two places to one call that writes them", `() {
	var s source = full()
	bump(&s.Ref(0), &s.Ref(1))
}`, `() {
	var s source = full()
	n := s.At(1).hits
	s.Ref(0).hits = n
}`},
		{"an interface value is replaced while a view is used that its method returned", `() {
	var s source = full()
	r := s.Row(0)
	s = full()
	show(&r)
}`, `() {
	var s source = full()
	r := s.Row(0)
	show(&r)
	s = full()
}`},
		{"an interface value is replaced in a loop over what its method returned", `() {
	var s source = full()
	for i := range s.Turns() {
		s = full()
		println(i)
	}
}`, `() {
	var s source = full()
	for i := range s.Turns() {
		println(i, s.At(0).hits)
	}
	s = full()
}`},
		{"the argument that a listed method names is changed", `() {
	var s source = full()
	es := full().es
	e := &s.Of(es, 0)
	es[1].hits = 4
	println(e.hits)
}`, `() {
	var s source = full()
	es := full().es
	e := &s.Of(es, 0)
	s = full()
	println(e.hits)
}`},
		{"a union is replaced while a place is used that its method lent", `() {
	var u either = full()
	e := &u.At(0)
	u = full()
	println(e.hits)
}`, `() {
	var u either = full()
	e := &u.At(0)
	println(e.hits)
	u = full()
}`},
		{"a union is replaced while a view is used that its method returned", `() {
	var u either = full()
	r := u.Row(0)
	u = full()
	show(&r)
}`, `() {
	var u either = full()
	r := u.Row(0)
	show(&r)
	u = full()
}`},
		{"what an assertion showed is replaced while a place is used that its method lent", `() {
	as := []any{full(), full()}
	es := full().es
	e := &es[0]
	for i := range 2 {
		s := &as[i].(source) or { return }
		println(e.hits)
		e = &s.At(0)
	}
}`, `() {
	as := []any{full(), full()}
	es := full().es
	e := &es[0]
	for i := range 2 {
		s := &as[i].(source) or { return }
		e = &s.At(0)
		println(e.hits)
	}
}`},
		{"a deferred call goes through a borrow to a view that is given another source", `() {
	b := []byte("ab")
	v := row{key: b}
	r := &v
	f := func() { println(len(r.key)) }
	defer run(f)
	{
		c := []byte("cd")
		v = row{key: c}
	}
}`, `() {
	b, c := []byte("ab"), []byte("cd")
	v := row{key: b}
	v = row{key: c}
	r := &v
	f := func() { println(len(r.key)) }
	defer run(f)
	b[0] = 'x'
}`},
		{"a deferred literal goes through a borrow to a view that is given another source there", `() {
	b := []byte("ab")
	v := row{key: b}
	r := &v
	defer func() { println(len(r.key)) }()
	{
		c := []byte("cd")
		v.key = c
	}
}`, `() {
	b, c := []byte("ab"), []byte("cd")
	v := row{key: b}
	v.key = c
	r := &v
	defer func() { println(len(r.key)) }()
	println(b[0])
}`},
		{"a window of rows that a deferred literal reaches is given another place", `() {
	b := []byte("ab")
	p, q := page{rows: split(b)}, page{rows: split(b)}
	w := p.all()
	defer func() { println(len(w)) }()
	w = q.all()
	q.rows = []row{}
}`, `() {
	b := []byte("ab")
	p, q := page{rows: split(b)}, page{rows: split(b)}
	w := p.all()
	w = q.all()
	defer func() { println(len(w)) }()
	p.rows = []row{}
}`},
		{"a window of rows that a deferred literal reaches ends with its block", `() {
	b := []byte("ab")
	p := page{rows: split(b)}
	if len(b) > 1 {
		w := p.all()
		defer func() { println(w[1].n) }()
	}
}`, `() {
	b := []byte("ab")
	p := page{rows: split(b)}
	w := p.all()
	if len(b) > 1 {
		defer func() { println(w[1].n) }()
	}
}`},
		{"a returned literal holds a view of the variable that has the slice", `(xs []int) (func() int) from xs {
	p := cellOf[[]int]{x: xs}
	return func() int { return len(p.x) }
}`, `(xs []int) (func() int) from xs {
	return func() int {
		p := cellOf[[]int]{x: xs}
		return len(p.x)
	}
}`},
		{"a function value writes a window that is gone when it is called", `(xs inout []int) {
	w := &xs[1:]
	f := bumps(&w)
	w = &xs[2:]
	f()
}`, `(xs inout []int) {
	w := &xs[1:]
	f := bumps(&w)
	f()
	w = &xs[2:]
	println(w[0])
}`},
	}
	for _, c := range cases {
		netsOnView(t, c.name, valuesText+"func asked"+c.wrong+"\n", true)
		netsOnView(t, c.name, valuesText+"func asked"+c.right+"\n", false)
	}
}

// TestSecondNetHoldsFunctionValuesToTheirTypes plants the mistakes that lowering could make where
// it makes a function that borrows a value, and checks that the verifier names each of them.
// Whoever calls the value knows its type alone: which argument the result borrows from, and
// whether that argument is lent by its address or by its bits.
func TestSecondNetHoldsFunctionValuesToTheirTypes(t *testing.T) {
	text := valuesText + `
func rowIn(e entry) row { return row{key: e.name} }

func self(p page) []row from &p { return p.rows }

func asked(b []byte, es inout []entry, p page) {
	f, g, h, k, l := second, at, rowIn, self, edit
	println(len(f(b, b).key), g(es, 0).hits, len(h(es[0]).key), len(k(p)))
	l(&es, 0).hits = 2
}
`
	if problems := mir.Verify(loweredText(t, text)); len(problems) != 0 {
		t.Fatalf("the program as it is: %q", problems)
	}
	named := func(p *mir.Program, name string) *mir.Func {
		return &p.Funcs[funcNamed(t, *p, name)]
	}
	for _, c := range []struct {
		name  string
		harm  func(p *mir.Program)
		wants string
	}{
		{"a function that borrows from its first parameter, as a value of a type that names the second", func(p *mir.Program) { named(p, "main.second").From = []types.Source{{At: 0}} }, "borrows from another parameter than"},
		{"a function that borrows from nothing, as a value of a type that says it does", func(p *mir.Program) { named(p, "main.second").From = []types.Source{} }, "borrows from another parameter than"},
		{"a function that lends the variable of its parameter, as a value of a type that does not say so", func(p *mir.Program) { named(p, "main.at").From[0].Self = true }, "borrows from another parameter than"},
		{"a function that lends what its parameter borrows, as a value of a type that lends more", func(p *mir.Program) { named(p, "main.self").From[0].Self = false }, "borrows from another parameter than"},
		{"a parameter that is lent by its bits, where the type lends an address", func(p *mir.Program) {
			f := named(p, "main.rowIn")
			f.Locals[f.Params[0]].Ref, f.Locals[f.Params[0]].ReadOnly = false, false
		}, "which passes it another way"},
		{"a parameter that is lent by its address, where the type lends the bits", func(p *mir.Program) {
			f := named(p, "main.at")
			f.Locals[f.Params[0]].Ref, f.Locals[f.Params[0]].ReadOnly = true, true
		}, "which passes it another way"},
	} {
		p := loweredText(t, text)
		c.harm(&p)
		if problems := strings.Join(mir.Verify(p), "\n"); !strings.Contains(problems, c.wants) {
			t.Errorf("%s: the verifier says %q, want %q", c.name, problems, c.wants)
		}
	}
}

// sequencesText adds functions that return a function value which borrows from a view.
const sequencesText = valuesText + `
func (r row) size() int { return len(r.key) + r.n }

func (r inout row) cut() { r.key = r.key[1:] }

func (r row) sizes() (func() int) from r { return func() int { return len(r.key) + r.n } }

func (r inout row) marks() (mutating func() int) from &r { return func() int { r.n++; return r.n } }

func (h holder) sizes() (func() int) from h {
	r := row{key: h.bytes()}
	return func() int { return len(r.key) }
}

func measured(f func() int) { println(f()) }

func lengths(b []byte) (func() int) from b { return func() int { return len(b) } }

func first2(a row, b row) (func() int) from a {
	println(b.n)
	return func() int { return len(a.key) }
}

`

// TestSecondNetHoldsFunctionValuesOfViews does what TestSecondNetHoldsViews does for function
// values that borrow what a view refers to, or the view, and for the methods of views that are
// used as values.
func TestSecondNetHoldsFunctionValuesOfViews(t *testing.T) {
	for _, c := range []struct {
		name  string
		wrong string
		right string
	}{
		{"what the view refers to is written while the function value is used", `() {
	b := []byte("ab")
	r := row{key: b}
	f := r.sizes()
	b[0] = 'x'
	println(f())
}`, `() {
	b := []byte("ab")
	r := row{key: b}
	f := r.sizes()
	println(f())
	b[0] = 'x'
}`},
		{"what the view referred to is written, where the view is gone", `() {
	b, c := []byte("ab"), []byte("cd")
	r := row{key: b}
	f := r.sizes()
	r = row{key: c}
	b[0] = c[0]
	println(f(), r.size())
}`, `() {
	b, c := []byte("ab"), []byte("cd")
	r := row{key: b}
	f := r.sizes()
	r = row{key: c}
	c[0] = b[0]
	println(f())
}`},
		{"the view is changed while a function value uses it where it is", `() {
	b := []byte("ab")
	r := row{key: b}
	f := r.marks()
	r.n = 3
	println(f())
}`, `() {
	b := []byte("ab")
	r := row{key: b}
	f := r.marks()
	println(f())
	r.n = 3
}`},
		{"the view is given another value while a method of it is held", `() {
	b, c := []byte("ab"), []byte("cd")
	r := row{key: b}
	f := r.size
	r = row{key: c}
	println(f())
}`, `() {
	b, c := []byte("ab"), []byte("cd")
	r := row{key: b}
	f := r.size
	println(f())
	r = row{key: c}
}`},
		{"what a view refers to is written while a deferred call waits that has a value of it", `() {
	b := []byte("ab")
	r := row{key: b}
	f := r.marks()
	defer f()
	println(f())
	b[0] = 'x'
}`, `() {
	b := []byte("ab")
	b[0] = 'x'
	r := row{key: b}
	f := r.marks()
	defer f()
	println(f())
}`},
		{"a view is given another value while a deferred call waits that has a method of it", `() {
	b, c := []byte("ab"), []byte("cd")
	r := row{key: b}
	f := r.size
	defer measured(f)
	r = row{key: c}
}`, `() {
	b, c := []byte("ab"), []byte("cd")
	r := row{key: b}
	r = row{key: c}
	f := r.size
	defer measured(f)
}`},
		{"what a view refers to is given another value while a deferred literal waits that uses the view through a borrow", `() {
	b := []byte("ab")
	r := row{key: b}
	at := &r
	f := func() int { return at.size() }
	defer measured(f)
	b = []byte("cd")
}`, `() {
	b := []byte("ab")
	r := row{key: b}
	at := &r
	f := func() int { return at.size() }
	defer measured(f)
	at.n = 4
}`},
		{"a slice is written while a deferred call waits that has a value which borrows from it", `() {
	b := []byte("ab")
	f := lengths(b)
	defer measured(f)
	b[0] = 'x'
}`, `() {
	b := []byte("ab")
	b[0] = 'x'
	f := lengths(b)
	defer measured(f)
}`},
		{"what the view refers to is written while a method of it is held", `() {
	b := []byte("ab")
	r := row{key: b}
	f := r.size
	b[0] = 'x'
	println(f())
}`, `() {
	b := []byte("ab")
	r := row{key: b}
	f := r.size
	println(f())
	b[0] = 'x'
}`},
	} {
		netsOnView(t, c.name, sequencesText+"func asked"+c.wrong+"\n", true)
		netsOnView(t, c.name, sequencesText+"func asked"+c.right+"\n", false)
	}
}

// TestSecondNetHoldsLoweringToWhatViewsBorrow plants the mistakes that lowering could make with a
// function value that borrows what a view does. No place stands for that: a temporary is said to
// stand for it, right before the literal is made or the call is done, and the carrier holds it.
func TestSecondNetHoldsLoweringToWhatViewsBorrow(t *testing.T) {
	text := sequencesText + `
func asked(b []byte, c []byte) {
	r, q := row{key: b}, row{key: c}
	f := r.sizes()
	println(f(), q.size())
}
`
	program := loweredText(t, text)
	if problems := mir.Verify(program); len(problems) != 0 {
		t.Fatalf("the program as it is: %q", problems)
	}
	if found := own.Check(program); len(found) != 0 {
		t.Fatalf("the ownership checker refuses the program as it is: %s", found[0].Message)
	}
	// behind returns the statement of a function that says what a view borrows.
	behind := func(t *testing.T, f mir.Func) *mir.Stmt {
		b, i := stmtWhere(t, f, "one that says what a view borrows", func(s mir.Stmt) bool {
			return s.Kind == mir.StmtBorrow && s.Base.Leads() && f.Locals[s.Dest.Root].Ref
		})
		return &f.Blocks[b].Stmts[i]
	}
	nothing := mir.Stmt{Kind: mir.StmtEnd, Locals: []int32{}}
	for _, c := range []struct {
		name  string
		harm  func(t *testing.T, p *mir.Program, made mir.Func, asked mir.Func)
		wants string
	}{
		{"a view is captured, and nothing says what it borrows", func(t *testing.T, p *mir.Program, made mir.Func, asked mir.Func) {
			*behind(t, made) = nothing
		}, "nothing before says that what it borrows is held"},
		{"a view is captured, and another one is said to be held", func(t *testing.T, p *mir.Program, made mir.Func, asked mir.Func) {
			other := p.Funcs[funcNamed(t, *p, "main.first2")]
			behind(t, other).Base = mir.Lent(mir.LocalPlace(other.Params[1]))
		}, "nothing before says that what it borrows is held"},
		{"a view is captured where it is by a function value that owns what it captures", func(t *testing.T, p *mir.Program, made mir.Func, asked mir.Func) {
			b, i := stmtWhere(t, made, "an owning closure", func(s mir.Stmt) bool {
				return s.Kind == mir.StmtAssign && s.Rv == mir.RvClosure && s.Flag
			})
			made.Blocks[b].Stmts[i].Passes[0] = mir.PassRef
		}, "is neither copied nor moved into the environment that owns it"},
		{"a call borrows what a view does, and nothing says so", func(t *testing.T, p *mir.Program, made mir.Func, asked mir.Func) {
			*behind(t, asked) = nothing
		}, "nothing before the call says that this is held"},
		{"a call borrows what a view does, and another view is said to be held", func(t *testing.T, p *mir.Program, made mir.Func, asked mir.Func) {
			for i, l := range asked.Locals {
				if l.Name == "q" {
					behind(t, asked).Base = mir.Lent(mir.LocalPlace(int32(i)))
				}
			}
		}, "nothing before the call says that this is held"},
		{"what a view borrows is held for writing", func(t *testing.T, p *mir.Program, made mir.Func, asked mir.Func) {
			behind(t, made).Mut = true
		}, "what a view borrows is held by something else than a temporary that stands for it"},
		{"what stands for all that a view borrows is read as a place", func(t *testing.T, p *mir.Program, made mir.Func, asked mir.Func) {
			held := behind(t, asked).Dest
			for i, l := range asked.Locals {
				if l.Name == "q" {
					b, k := stmtWhere(t, asked, "one that makes the carrier", func(s mir.Stmt) bool {
						return s.Kind == mir.StmtAssign && s.Rv == mir.RvClosure && p.Funcs[s.Func].Carrier
					})
					list := asked.Blocks[b].Stmts
					stmts := []mir.Stmt{}
					stmts = append(stmts, list[:k+1]...)
					stmts = append(stmts, mir.Stmt{Kind: mir.StmtAssign, Rv: mir.RvUse, Dest: mir.LocalPlace(int32(i)), A: mir.Copy(held, l.Type)})
					stmts = append(stmts, list[k+1:]...)
					asked.Blocks[b].Stmts = stmts
				}
			}
		}, "what a view borrows is used otherwise than by the carrier of a function value"},
		{"the carrier does not hold what the view borrows", func(t *testing.T, p *mir.Program, made mir.Func, asked mir.Func) {
			b, k := stmtWhere(t, asked, "one that makes the carrier", func(s mir.Stmt) bool {
				return s.Kind == mir.StmtAssign && s.Rv == mir.RvClosure && p.Funcs[s.Func].Carrier
			})
			at := &asked.Blocks[b].Stmts[k]
			for i, l := range asked.Locals {
				if l.Name == "q" {
					at.Args[1] = mir.Copy(mir.LocalPlace(int32(i)), l.Type)
				}
			}
		}, "a carrier holds, beside its owner, what is no temporary that stands for a place"},
	} {
		p := loweredText(t, text)
		c.harm(t, &p, p.Funcs[funcNamed(t, p, "main.row.sizes")], p.Funcs[funcNamed(t, p, "main.asked")])
		if problems := strings.Join(mir.Verify(p), "\n"); !strings.Contains(problems, c.wants) {
			t.Errorf("%s: the verifier says %q, want %q", c.name, problems, c.wants)
		}
	}
}
