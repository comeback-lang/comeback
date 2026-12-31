package build

import (
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/drop"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/own"
)

// TestNetsOnLedViews holds both nets, each by itself, to the views that the body of a loop over a function gives
// another value, and to the views and places that it returns from the function around the loop. Where wrong is
// set, the ownership checker refuses the program, and where stale is set as well, the second net finds alone
// that a borrow is used after what it leads to was changed or freed. The others are taken by both.
func TestNetsOnLedViews(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name  string
		wrong bool
		stale bool
		text  string
	}{
		// Views that the body gives another value.
		{"a view is given a whole value", false, false, `
func f(b, c []byte, n int) int {
	last := Row{Key: c}
	for v := range count(n) {
		last = Row{Key: b[v:], n: v}
	}
	return len(last.Key)
}`},
		{"what the view was given is changed behind the loop", true, true, `
func f(b inout []byte, c []byte, n int) int {
	last := Row{Key: c}
	for v := range count(n) {
		last = Row{Key: b[v:], n: v}
	}
	b[0] = 1
	return len(last.Key)
}`},
		{"what a field of the view was given is changed behind the loop", true, true, `
func f(b inout []byte, c []byte, n int) int {
	last := Row{Key: c}
	for v := range count(n) {
		last.Key = b[v:]
	}
	b[0] = 1
	return len(last.Key)
}`},
		{"what the view had before the loop is changed behind it", true, true, `
func f(b inout []byte, c []byte, n int) int {
	last := Row{Key: b}
	for v := range count(n) {
		last = Row{Key: c, n: v}
	}
	b[0] = 1
	return len(last.Key)
}`},
		{"the body changes what it gave the view in the turn before", true, true, `
func f(b inout []byte, c []byte, n int) int {
	last := Row{Key: c}
	sum := 0
	for v := range count(n) {
		b[v] = 1
		sum += len(last.Key)
		last = Row{Key: b[v:], n: v}
	}
	return sum
}`},
		{"the body changes it, and gives the view a new value before the view is used", false, false, `
func f(b inout []byte, c []byte, n int) int {
	sum := 0
	for v := range count(n) {
		b[v] = 1
		last := Row{Key: c}
		last = Row{Key: b[v:], n: v}
		sum += len(last.Key)
	}
	return sum
}`},
		{"the view is given what the turn owns", true, true, `
func f(b []byte, n int) int {
	last := Row{Key: b}
	for v := range count(n) {
		mine := []byte("mine")
		last = Row{Key: mine[v:]}
	}
	return len(last.Key)
}`},
		{"a field of the view is given what the turn owns", true, true, `
func f(b []byte, n int) int {
	last := Row{Key: b}
	for v := range count(n) {
		mine := []byte("mine")
		last.Key = mine[v:]
	}
	return len(last.Key)
}`},
		{"the inner of two loops gives the view what a turn of the outer one owns", true, true, `
func f(b []byte, n int) int {
	last := Row{Key: b}
	for v := range count(n) {
		mine := []byte("mine")
		for w := range count(v) {
			last = Row{Key: mine[w:]}
		}
	}
	return len(last.Key)
}`},
		{"another view takes the value over, and what it borrows is changed", true, true, `
func f(b inout []byte, c []byte, n int) int {
	last, kept := Row{Key: c}, Row{Key: c}
	for v := range count(n) {
		last = Row{Key: b[v:]}
		kept = last
	}
	b[0] = 1
	return len(kept.Key)
}`},
		{"the view is given one part in the last turn and another one in every other, and the body changes both", true, true, `
func f(b inout []byte, c []byte, n int) int {
	last := Row{Key: c}
	sum := 0
	for v := range count(n) {
		b[v] = 1
		sum += len(last.Key)
		last = Row{Key: b[v:], n: v}
		if v == 3 {
			last = Row{Key: b[1:]}
			break
		}
	}
	return sum
}`},
		{"the view is given a part in the last turn, and what another one was given of it in every other", true, true, `
func f(b inout []byte, c []byte, n int) int {
	last, kept := Row{Key: c}, Row{Key: c}
	sum := 0
	for v := range count(n) {
		b[v] = 1
		sum += len(kept.Key)
		if v == 3 {
			kept = Row{Key: b[1:]}
			break
		}
		kept = last
		last = Row{Key: b[v:]}
	}
	return sum
}`},
		{"the view had a part that the body changes, and is given it again in the last turn alone", true, true, `
func f(b inout []byte, c []byte, n int) int {
	last := Row{Key: b}
	sum := 0
	for v := range count(n) {
		b[v] = 1
		sum += len(last.Key)
		if v == 3 {
			last = Row{Key: b[1:]}
			break
		}
	}
	return sum + len(last.Key)
}`},
		{"the view had a part that the last turn changes, and has it of another view in every turn before", false, false, `
func f(b inout []byte, c []byte, n int) int {
	last, kept := Row{Key: c}, Row{Key: b}
	for v := range count(n) {
		if v == 3 {
			b[0] = 1
			last = Row{Key: c}
			kept = Row{Key: b[1:]}
			break
		}
		kept = last
		last = Row{Key: b[v:]}
	}
	return len(kept.Key) + len(last.Key)
}`},
		{"the body changes what it gave the view, and ends the loop", true, true, `
func f(b inout []byte, c []byte, n int) int {
	last := Row{Key: c}
	for v := range count(n) {
		if v == 3 {
			last = Row{Key: b[v:]}
			b[0] = 1
			break
		}
	}
	return len(last.Key)
}`},
		{"the body changes what it gave the view, and ends a turn of the loop around", true, true, `
func f(b inout []byte, c []byte, n int) int {
	last := Row{Key: c}
outer:
	for i := range n {
		for v := range count(n) {
			if v == i {
				last = Row{Key: b[v:]}
				b[0] = 1
				continue outer
			}
		}
	}
	return len(last.Key)
}`},
		{"a second view is given what the first one had before the last turn", false, false, `
func f(b inout []byte, c []byte, n int) int {
	last, kept := Row{Key: c}, Row{Key: c}
	for v := range count(n) {
		kept = last
		if v == 2 {
			last = Row{Key: b[v:]}
			break
		}
	}
	b[0] = 1
	return len(kept.Key)
}`},
		{"the view is given a value in the last turn alone, and what that borrows was changed before", false, false, `
func f(b inout []byte, c []byte, n int) int {
	last := Row{Key: c}
	for v := range count(n) {
		b[v] = 1
		if v == 2 {
			last = Row{Key: b[v:]}
			break
		}
	}
	return len(last.Key)
}`},
		{"a deferred literal uses the view, and the body changes what the view borrows", true, true, `
func f(b inout []byte, c []byte, n int) {
	last := Row{Key: c}
	defer func() { println(len(last.Key)) }()
	for v := range count(n) {
		b[v] = 1
		last = Row{Key: b[v:]}
	}
}`},

		// What the body returns.
		{"a view is returned", false, false, `
func f(b []byte, n int) Row from b {
	for v := range count(n) {
		if v == 2 {
			return Row{Key: b[v:]}
		}
	}
	return Row{Key: b}
}`},
		{"a view of what the turn owns is returned", true, true, `
func f(b []byte, n int) Row from b {
	for v := range count(n) {
		mine := []byte("mine")
		if v == 2 {
			return Row{Key: mine[v:]}
		}
	}
	return Row{Key: b}
}`},
		{"a view is returned of something that the clause does not name", true, false, `
func f(b, c []byte, n int) Row from b {
	for v := range count(n) {
		if v == 2 {
			return Row{Key: c[v:]}
		}
	}
	return Row{Key: b}
}`},
		{"what the view borrows is changed before the return", true, true, `
func f(b inout []byte, n int) Row from b {
	for v := range count(n) {
		r := Row{Key: b[v:]}
		if v == 2 {
			b[0] = 1
			return r
		}
	}
	return Row{Key: b[:]}
}`},
		{"what the view borrows is changed by a deferred call", true, true, `
func f(b inout []byte, n int) Row from b {
	defer func() { b[0] = 1 }()
	for v := range count(n) {
		if v == 2 {
			return Row{Key: b[v:]}
		}
	}
	return Row{Key: b[:]}
}`},
		{"a place is returned", false, false, `
func f(xs inout []item, n int) item from xs {
	for v := range count(n) {
		if v == 2 {
			return xs[v]
		}
	}
	return xs[0]
}`},
		{"the slice is changed while a place of it is on its way to the caller", true, false, `
func f(xs inout []item, n int) item from xs {
	for v := range count(n) {
		if v == 2 {
			p := &xs[v]
			xs[0].name = "wrong"
			return p
		}
	}
	return xs[0]
}`},
		{"two places that may be one are returned", true, false, `
func f(xs inout []item, n int) (item from xs, item from xs) {
	for v := range count(n) {
		if v == 2 {
			return xs[v], xs[v+1]
		}
	}
	return xs[0], xs[1]
}`},
		{"two parts that share nothing are returned", false, false, `
func f(xs inout []item, n int) ([]item from xs, []item from xs) {
	for v := range count(n) {
		if v == 2 {
			return xs[:v], xs[v:]
		}
	}
	return xs[:0], xs[0:]
}`},
		{"results with clauses of their own, or an error", false, false, `
func f(xs inout []item, b []byte, n int) (item from xs, Row from b) ! Bad {
	for v := range count(n) {
		if v == 2 {
			return xs[v], Row{Key: b[v:]}
		}
		if v == 3 {
			return Bad{n: v}
		}
	}
	return Bad{n: 0}
}`},
		{"what one of the results borrows is changed behind the call, and that one is used", true, true, `
func g(b, c []byte, n int) (Row from b, Row from c) ! Bad {
	for v := range count(n) {
		if v == 2 {
			return Row{Key: b[v:]}, Row{Key: c[v:]}
		}
	}
	return Bad{n: 0}
}

func f(b inout []byte, c []byte, n int) int {
	r, s := g(b, c, n) or { return 0 }
	b[0] = 1
	return len(r.Key) + len(s.Key)
}`},
		{"what one of the results borrows is changed behind the call, and the other one is used", false, false, `
func g(b, c []byte, n int) (Row from b, Row from c) ! Bad {
	for v := range count(n) {
		if v == 2 {
			return Row{Key: b[v:]}, Row{Key: c[v:]}
		}
	}
	return Bad{n: 0}
}

func f(b inout []byte, c []byte, n int) int {
	r, s := g(b, c, n) or { return 0 }
	println(r.n)
	b[0] = 1
	return len(s.Key)
}`},

		// Where the body did not return, nothing is lent.
		{"the slice is changed between two loops that return a place of it", false, false, `
func f(xs inout []item, n int) item from xs {
	for v := range count(n) {
		if v == 2 {
			return xs[v]
		}
	}
	xs[0].name = "a"
	for v := range count(n) {
		if v == 3 {
			return xs[v]
		}
	}
	xs[0].name = "b"
	return xs[0]
}`},
		{"the slice is changed behind the loop, in a loop around it", false, false, `
func f(xs inout []item, n int) item from xs {
	for i := 0; i < n; i++ {
		for v := range count(n) {
			if v == i+2 {
				return xs[v]
			}
		}
		xs[i].name = "a"
	}
	return xs[0]
}`},
		{"the slice is changed behind the loop, in the body of another one", false, false, `
func f(xs inout []item, n int) item from xs {
	for i := range count(n) {
		for v := range count(n) {
			if v == i+2 {
				return xs[v]
			}
		}
		xs[i].name = "a"
	}
	return xs[0]
}`},
		{"a borrow for writing that earlier turns led elsewhere is returned", false, false, `
func f(b inout [][]byte, n int) []byte from b {
	p := &b[0]
	for v := range count(n) {
		if v == 1 {
			return p
		}
		p = &b[v]
	}
	return p
}`},
		{"another place is returned than the one that a borrow for writing was led to", false, false, `
func f(b inout [][]byte, n int) []byte from b {
	p := &b[0]
	for v := range count(n) {
		p = &b[v]
		p[0] = 1
		for w := range count(n) {
			if v+w == 3 {
				return b[w]
			}
			p = &b[w]
		}
	}
	return p
}`},
		{"the function goes on with a borrow for writing beside the place that it returns", true, false, `
func f(b inout [][]byte, n int) []byte from b {
	p := &b[0]
	for v := range count(n) {
		p = &b[v]
		if v == 1 {
			defer func() { p[0] = 2 }()
			return b[n]
		}
	}
	return p
}`},
		{"a deferred call uses the borrow that the body led to what it changes before it returns", true, true, `
func f(b inout [][]byte, n int) int {
	p := &b[0]
	for v := range count(n) {
		p = &b[v]
		if v == 1 {
			defer func() { println(len(p)) }()
			b[1] = []byte("abc")
			return 1
		}
	}
	return len(p)
}`},
		{"a deferred call writes through the borrow that the turns before the last one led on", false, false, `
func f(b, c inout [][]byte, n int) int {
	p := &c[0]
	for i := range count(n) {
		for v := range count(n) {
			if v == i {
				defer func() { p[0] = 2 }()
				return 1
			}
			p = &b[v]
		}
	}
	return len(p)
}`},
		{"a deferred call uses the borrow that the last turn led to what a later call changes", true, true, `
func f(b, c inout [][]byte, n int) int {
	p := &c[0]
	for v := range count(n) {
		if v == 1 {
			p = &b[0]
			defer func() { println(len(p)) }()
			defer func() { b[0] = []byte("abc") }()
			return 1
		}
	}
	return len(p)
}`},
		{"a deferred call is lent through the borrow what a later call changes", true, true, `
func f(b, c inout [][]byte, n int) int {
	p := &c[0]
	for v := range count(n) {
		if v == 1 {
			p = &b[0]
			defer tell(p, 1)
			defer func() { b[0] = []byte("abc") }()
			return 1
		}
	}
	return len(p)
}`},
		{"a deferred call is lent a window through the borrow of what a later call changes", true, true, `
func f(b, c inout [][]byte, n int) int {
	p := &c[0]
	for v := range count(n) {
		if v == 1 {
			p = &b[0]
			defer tell(p[1:], 1)
			defer func() { b[0] = []byte("abc") }()
			return 1
		}
	}
	return len(p)
}`},
		{"a call that runs first writes through the borrow what the other one is lent through it", true, false, `
func f(b, c inout [][]byte, n int) int {
	p := &c[0]
	for v := range count(n) {
		if v == 1 {
			p = &b[0]
			defer tell(p, 1)
			defer func() { p[0] = 2 }()
			return 1
		}
	}
	return len(p)
}`},
		{"a call that runs first writes through the borrow what the other one is lent a window of", true, false, `
func f(b, c inout [][]byte, n int) int {
	p := &c[0]
	for v := range count(n) {
		if v == 1 {
			p = &b[0]
			defer tell(p[1:], 1)
			defer func() { p[0] = 2 }()
			return 1
		}
	}
	return len(p)
}`},
		{"a call that runs first is lent the borrow for writing, and the other one what it leads to", true, false, `
func f(b, c inout [][]byte, n int) int {
	p := &c[0]
	for v := range count(n) {
		if v == 1 {
			p = &b[0]
			defer tell(b[0], 1)
			defer func() { p[0] = 2 }()
			return 1
		}
	}
	return len(p)
}`},
		{"two calls write through the borrow that the last turn led", false, false, `
func f(b, c inout [][]byte, n int) int {
	p := &c[0]
	for v := range count(n) {
		if v == 1 {
			p = &b[0]
			defer func() { p[0] = 1 }()
			defer func() { p[0] = 2 }()
			return 1
		}
	}
	return len(p)
}`},
		{"two calls write through the borrow that the turns before the last one led on", false, false, `
func f(b, c inout [][]byte, n int) int {
	p := &c[0]
	for v := range count(n) {
		if v == 1 {
			defer func() { p[0] = 1 }()
			defer func() { p[0] = 2 }()
			return 1
		}
		p = &b[v]
	}
	return len(p)
}`},
		{"the slice is changed before a place that the inner loop led a borrow to is returned", true, false, `
func f(xs inout []item, n int) item from xs {
	for i := range count(n) {
		p := &xs[0]
		for v := range count(n) {
			p = &xs[v]
		}
		xs[i].name = "a"
		if i == 2 {
			return p
		}
	}
	return xs[0]
}`},
		{"what the last turn gave a view, over what it gave it before, is returned with a place of it", false, false, `
func f(b, c [][]byte, n int) ([]byte from (b, c), Rows from (b, c)) {
	last := Rows{keys: b[:]}
	for v := range count(n) {
		for w := range n {
			last = Rows{keys: b[1:]}
			last.keys = b[w:]
			last = Rows{keys: c[v:]}
		}
		return last.keys[0], Rows{keys: b[v:]}
	}
	return b[0], Rows{keys: c[0:]}
}`},
		{"the last turn leads the borrow elsewhere, writes through it and returns", false, false, `
func f(b inout [][]byte, n int) int {
	p := &b[0]
	for v := range count(n) {
		if v == 1 {
			p = &b[1]
			set(&p, 65)
			return 2
		}
		tell(p, v)
	}
	return 1
}`},
		{"the last turn changes what the borrow led to, and uses the borrow then", true, true, `
func f(b inout [][]byte, n int) int {
	p := &b[0]
	for v := range count(n) {
		if v == 1 {
			b[0] = []byte("z")
			tell(p, v)
			return 2
		}
	}
	return 1
}`},
		{"the inner of two loops leads the borrow elsewhere, puts a call off that writes through it, and returns", false, false, `
func f(b, c inout [][]byte, n int) int {
	p := &c[0]
	for i := range count(n) {
		for v := range count(n) {
			if v == i {
				p = &b[0]
				defer set(&p, 65)
				return 1
			}
		}
	}
	return len(p)
}`},
		{"the inner of two loops puts a call off that writes through the borrow, and the outer one goes on", true, false, `
func f(b, c inout [][]byte, n int) int {
	p := &c[0]
	for i := range count(n) {
		for v := range count(n) {
			if v == i {
				p = &b[0]
				defer set(&p, 65)
				break
			}
		}
	}
	return len(p)
}`},
		{"a call that the last turn puts off is lent a window to write", false, false, `
func f(b, c inout [][]byte, n int) int {
	for v := range count(n) {
		if v == 1 {
			defer fill(&c[1][:], 7)
			return 2
		}
	}
	return len(b)
}`},
		{"a call that the last turn puts off is lent a window of the turn, cut again, to write", false, false, `
func f(b, c inout [][]byte, n int) int {
	for v := range count(n) {
		if v == 1 {
			q := &c[1][:]
			q = &q[1:]
			defer fill(&q, 7)
			return 2
		}
	}
	return len(b)
}`},
		{"a deferred literal of the last turn is lent a window of the turn as its argument", false, false, `
func f(b, c inout [][]byte, n int) int {
	for v := range count(n) {
		if v == 1 {
			q := &c[1][:]
			defer func(w inout []byte) { fill(&w, 7) }(&q)
			break
		}
	}
	return len(b)
}`},
		{"a deferred literal of the last turn names a window of the turn", true, true, `
func f(b, c inout [][]byte, n int) int {
	for v := range count(n) {
		if v == 1 {
			q := &c[1][:]
			defer func() { fill(&q, 7) }()
			break
		}
	}
	return len(b)
}`},
		{"a call of the last turn is lent the window to write that the body led on", false, false, `
func f(b, c inout [][]byte, n int) int {
	p := &b[0][:]
	for v := range count(n) {
		if v == 1 {
			p = &c[1][:]
			defer fill(&p[:], 7)
			return 2
		}
	}
	return len(p)
}`},
		{"a call that every turn puts off is lent a window to write", true, false, `
func f(b, c inout [][]byte, n int) int {
	for v := range count(n) {
		defer fill(&c[v][:], 7)
	}
	return len(b)
}`},
		{"a call of the last turn is lent a window to write, and the slice is changed before", false, false, `
func f(c inout [][]byte, n int) int {
	for v := range count(n) {
		if v == 1 {
			c[1] = []byte("z")
			defer fill(&c[1][:], 7)
			return 2
		}
	}
	return 1
}`},
		{"a call of the last turn is lent a window to write, and the slice is changed behind it", true, true, `
func f(c inout [][]byte, n int) int {
	for v := range count(n) {
		if v == 1 {
			defer fill(&c[1][:], 7)
			c[1] = []byte("z")
			return 2
		}
	}
	return 1
}`},
		{"a call of the last turn is lent a window to write, and the slice is changed behind the loop", true, true, `
func f(c inout [][]byte, n int) int {
	for v := range count(n) {
		if v == 1 {
			defer fill(&c[1][:], 7)
			break
		}
	}
	c[1] = []byte("z")
	return 1
}`},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			program := loweredText(t, ledViewText+c.text+"\n")
			if problems := mir.Verify(program); len(problems) > 0 {
				t.Fatalf("the verifier says: %s", strings.Join(problems, "\n"))
			}
			found := own.Check(program)
			built := drop.Elaborate(program)
			problems := append(mir.VerifyBorrows(built), mir.VerifyFrees(built)...)
			if c.wrong && len(found) == 0 {
				t.Error("the ownership checker accepts the function")
			}
			if c.stale && len(problems) == 0 {
				t.Error("without the ownership checker, the second net accepts the function")
			}
			if !c.wrong && len(found) > 0 {
				t.Errorf("the ownership checker says: %s", found[0].Message)
			}
			if !c.wrong && len(problems) > 0 {
				t.Errorf("the second net says: %s", strings.Join(problems, "\n"))
			}
		})
	}
}

// TestVerifierOnWindowsOfCallsPutOff breaks what cb writes for a call that the body of a loop puts off and that is lent
// a window to write, and for one that uses a borrow which the body led elsewhere.
func TestVerifierOnWindowsOfCallsPutOff(t *testing.T) {
	t.Parallel()
	const text = `
func f(b, c inout [][]byte, n int) int {
	p := &b[0]
	for v := range count(n) {
		if v == 1 {
			p = &c[0]
			defer fill(&c[1][:], 7)
			defer set(&p, 65)
			return 2
		}
	}
	return len(p)
}

func h(c []byte) {
	defer tell(c, 1)
	tell(c, 2)
}
`
	// marked changes the parameters of the functions that hold a deferred call, or of those that a call names.
	marked := func(name string, had uint8, gets uint8) func(p *mir.Program, body int, around int) {
		return func(p *mir.Program, body int, around int) {
			for i, f := range p.Funcs {
				if !strings.Contains(f.Name, name) {
					continue
				}
				for _, at := range f.Params {
					if l := f.Locals[at]; l.Dependent && !l.Ref && l.Borrow == had {
						p.Funcs[i].Locals[at].Borrow = gets
					}
				}
			}
		}
	}
	// onPanic changes the statements by which the blocks that a panic comes to bind a borrow again.
	onPanic := func(change func(f mir.Func, block *mir.Block, j int)) func(p *mir.Program, body int, around int) {
		return func(p *mir.Program, body int, around int) {
			f := p.Funcs[around]
			for b, block := range f.Blocks {
				told := false
				for _, s := range block.Stmts {
					told = told || s.Kind == mir.StmtAssign && s.B.Kind == mir.OperandConst && s.B.Value.I.Uint64() == mir.NoTurn
				}
				if !told {
					continue
				}
				for j, s := range block.Stmts {
					if s.Kind == mir.StmtBorrow {
						change(f, &f.Blocks[b], j)
						return
					}
				}
			}
		}
	}
	for _, c := range []struct {
		name  string
		harm  func(p *mir.Program, body int, around int)
		wants string
	}{
		{"the program as it is", func(p *mir.Program, body int, around int) {}, ""},
		{"no call is said to be lent the window to write", marked("func1.defer", mir.BorrowWrite, 0), "which was not lent for writing"},
		{"a call that runs at once has the window by its bits", marked("main.tell", 0, mir.BorrowWrite), "argument 1 of main.tell is passed the wrong way"},
		{"the call is put off by no body of a loop", marked("main.h.defer", 0, mir.BorrowWrite), "is a window to write, and no deferred call of the body of a loop"},
		{"a panic comes to a borrow of something else", onPanic(func(f mir.Func, block *mir.Block, j int) {
			block.Stmts[j].Base = mir.Place{Root: f.Params[0], Proj: []mir.Proj{{Kind: mir.ProjIndex, Local: -1}}}
		}), "a block that a panic comes through does more than end locals and go on unwinding"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			program := loweredText(t, ledViewText+text)
			body, around := -1, -1
			for i, f := range program.Funcs {
				if f.Later != 0 && f.Loop {
					body = i
				} else if f.Later != 0 {
					around = i
				}
			}
			if body < 0 || around < 0 {
				t.Fatalf("no body of a loop puts a call off: %d in %d", body, around)
			}
			c.harm(&program, body, around)
			found := strings.Join(mir.Verify(program), "\n")
			if c.wants == "" && found != "" || !strings.Contains(found, c.wants) {
				t.Errorf("the verifier says %q, want %q", found, c.wants)
			}
		})
	}
}

// ledViewText begins a program whose functions have loops over a function that lead views, or return borrows.
const ledViewText = `package main

type Row view struct {
	Key []byte
	n   int
}

type Rows view struct{ keys [][]byte }

type Bad struct{ n int }

func (e Bad) Error() string { return "bad" }

func tell(b []byte, k int) { println(len(b), k) }

func set(b inout []byte, k byte) { b[0] = k }

func fill(w inout []byte, k byte) {
	for i := range w {
		w[i] = k
	}
}

type item struct {
	name string
	tags []int
}

func count(n int) (func(func(int) bool)) {
	return func(yield func(int) bool) {
		for i := range n {
			if !yield(i) {
				return
			}
		}
	}
}

func main() {}
`

// TestVerifierOnReturnedBorrows breaks one program in one way at a time. The bodies of its loops lead a view, and
// return a place through two loops. The program no longer says where that is led, or says what is not so.
func TestVerifierOnReturnedBorrows(t *testing.T) {
	t.Parallel()
	const text = `
func f(xs inout []item, b, c []byte, n int) item from xs {
	last := Row{Key: c}
	for i := range count(n) {
		for v := range count(n) {
			if v == i+2 {
				return xs[v]
			}
		}
		xs[i].name = "a"
		last = Row{Key: b[i:]}
	}
	println(len(last.Key))
	return xs[0]
}
`
	const (
		foreign = "the body of a loop gives a borrow a place that it does not say it does"
		unlike  = "is said to borrow from another place than the one that the call lends"
	)
	// each calls a function for every body of a loop, with what the body leads.
	each := func(change func(p *mir.Program, body int, l *mir.Lead)) func(p *mir.Program) {
		return func(p *mir.Program) {
			for i := range p.Funcs {
				for k := range p.Funcs[i].Leads {
					change(p, i, &p.Funcs[i].Leads[k])
				}
			}
		}
	}
	// without takes statements out of the program.
	without := func(is func(p *mir.Program, f mir.Func, s mir.Stmt) bool) func(p *mir.Program) {
		return func(p *mir.Program) {
			for i, f := range p.Funcs {
				for b, block := range f.Blocks {
					kept := []mir.Stmt{}
					for _, s := range block.Stmts {
						if !is(p, f, s) {
							kept = append(kept, s)
						}
					}
					p.Funcs[i].Blocks[b].Stmts = kept
				}
			}
		}
	}
	for _, c := range []struct {
		name  string
		harm  func(p *mir.Program)
		wants string
	}{
		{"the program as it is", func(p *mir.Program) {}, ""},
		{"no body says that the view is given a value in its last turn alone, and one says it wrongly", each(func(p *mir.Program, body int, l *mir.Lead) {
			f := p.Funcs[body]
			if !f.Locals[f.Params[l.Slot]].Out {
				l.Last = true
			}
		}), foreign},
		{"behind the loops nothing says what the results refer to", without(func(p *mir.Program, f mir.Func, s mir.Stmt) bool {
			return s.Kind == mir.StmtHeld && !s.Dest.Global && f.Locals[s.Dest.Root].Out
		}), "nothing says what the result of main.f.func1 borrows from"},
		{"behind the loop nothing says what the view refers to", without(func(p *mir.Program, f mir.Func, s mir.Stmt) bool {
			return s.Kind == mir.StmtHeld && !s.Dest.Global && f.Locals[s.Dest.Root].Name == "last"
		}), "nothing says what the result of main.f.func1 borrows from"},
		{"the variable that holds a result on its way out is one like others", func(p *mir.Program) {
			for i := range p.Funcs {
				for k := range p.Funcs[i].Locals {
					p.Funcs[i].Locals[k].Out = false
				}
			}
		}, "holds a borrow"},
		{"what the bodies return is said to be lent for reading", func(p *mir.Program) {
			for i, f := range p.Funcs {
				for b, block := range f.Blocks {
					for j, s := range block.Stmts {
						if s.Kind == mir.StmtHeld && !s.Dest.Global && f.Locals[s.Dest.Root].Out {
							p.Funcs[i].Blocks[b].Stmts[j].Mut = false
						}
					}
				}
			}
		}, unlike},
		{"the place that is returned is one of what a body only reads", func(p *mir.Program) {
			for _, f := range p.Funcs {
				for _, l := range f.Leads {
					if f.Locals[f.Params[l.Slot]].Out {
						f.Locals[f.Params[l.From.At]].ReadOnly = true
					}
				}
			}
		}, "a borrow for writing is led to what the body of a loop only reads"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			program := loweredText(t, ledViewText+text)
			views, places := 0, 0
			for _, f := range program.Funcs {
				for _, l := range f.Leads {
					if f.Locals[f.Params[l.Slot]].Out {
						places++
					} else {
						views++
					}
				}
			}
			if views != 1 || places != 2 {
				t.Fatalf("the bodies lead %d views, and return %d places", views, places)
			}
			c.harm(&program)
			problems := mir.Verify(program)
			if len(problems) == 0 {
				problems = mir.VerifyBorrows(program)
			}
			found := strings.Join(problems, "\n")
			if c.wants == "" && found != "" || !strings.Contains(found, c.wants) {
				t.Errorf("the verifier says %q, want %q", found, c.wants)
			}
		})
	}
}
