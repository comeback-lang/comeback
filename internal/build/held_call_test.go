package build

import "testing"

// heldText begins a program for TestNetsOnWhatACallHolds, in a function that is lent two slices.
const heldText = `package main

type Row struct {
	cells []int
	n     int
}

type Tab []int

func (t inout Tab) Set(i int, v int) { t[i] = v }

func (t inout Tab) Bump() int {
	t[0]++
	return t[0]
}

func (t inout var Tab) Longer() int {
	t = append(t, 1)
	return len(t)
}

func (t Tab) Look(k int) int { return t[0] + k }

func (r inout Row) Put(v int) { r.cells = append(r.cells, v) }

func set(xs inout []int, k int) { xs[0] = k }

func see(xs []int, k int) int { return xs[0] + k }

func bump(xs inout []int) int {
	xs[0]++
	return xs[0]
}

func longer(xs inout var []int) int {
	xs = append(xs, 1)
	return len(xs)
}

func first(r Row, k int) int { return r.cells[0] + k }

func renew(r inout Row) int {
	r = Row{cells: []int{1}}
	return 1
}

func row(rs inout []Row, k int) { rs[0] = Row{cells: []int{k}} }

func rows(rs inout []Row) int {
	rs[0] = Row{cells: []int{1}}
	return 1
}

func more(rs inout var []Row) int {
	rs = append(rs, Row{cells: []int{1}})
	return 1
}

func inc(n inout int) int {
	n++
	return n
}

func put(r inout Row, k int) { r.n = k }

func call(f func()) int {
	f()
	return 1
}

func maybe() int? { return none }

func main() {}

func f(xs inout var []int, rs inout var []Row, t inout var Tab, b inout Row, i int) {`

// TestNetsOnWhatACallHolds holds both nets, each by itself, to what a call holds of its arguments and its
// receiver while the later arguments are computed. Where wrong is set, a later argument changes
// what is held, and either net finds that alone. The others are taken by both.
func TestNetsOnWhatACallHolds(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name  string
		wrong bool
		body  string
	}{
		{"an element of the slice is written", false, `
	set(&xs, bump(&xs))`},
		{"the slice grows", true, `
	set(&xs, longer(&xs))`},
		{"the slice is given another value by a literal", true, `
	set(&xs, func() int { xs = []int{1}; return 2 }())`},
		{"an element is written by a literal", false, `
	set(&xs, func() int { xs[0] = 1; return 2 }())`},
		{"a call inside of the argument is lent a literal that makes it grow", true, `
	set(&xs, call(func() { xs = append(xs, 1) }))`},
		{"a call inside of the argument is lent a literal that writes an element", false, `
	set(&xs, call(func() { xs[0] = 1 }))`},
		{"what is only read, and a call inside of the argument is lent a literal that writes it", true, `
	println(see(xs, call(func() { xs[0] = 1 })))`},
		{"what is only read, and a call inside of the argument is lent a literal that reads it", false, `
	println(see(xs, call(func() { println(xs[0]) })))`},
		{"a part of a window that is given another slice", true, `
	w := rs[0].cells[:]
	println(see(w[:1], maybe() or {
		w = xs[:]
		1
	}))`},
		{"a window that is given another slice in the statement before", false, `
	w := rs[0].cells[:]
	k := maybe() or {
		w = xs[:]
		1
	}
	println(see(w[:1], k))`},
		{"an element with an owner in it is given another value", false, `
	row(&rs, rows(&rs))`},
		{"the slice of such elements grows", true, `
	row(&rs, more(&rs))`},
		{"a window of the slice, and an element is written", false, `
	set(&xs[1:], bump(&xs))`},
		{"a window of the slice, which grows", true, `
	set(&xs[1:], longer(&xs))`},
		{"a field, and an element of it is written", false, `
	set(&b.cells, bump(&b.cells))`},
		{"a field of a struct that is given another value", true, `
	set(&b.cells, renew(&b))`},
		{"the slice of an element, which is given another value", true, `
	set(&rs[0].cells, renew(&rs[0]))`},
		{"the slice of an element of a slice that grows", true, `
	set(&rs[0].cells, more(&rs))`},
		{"a receiver, and an element is written", false, `
	t.Set(0, t.Bump())`},
		{"a receiver that grows", true, `
	t.Set(0, t.Longer())`},
		{"a borrow of an element is written through before the call", false, `
	p := &xs[1]
	set(&xs, inc(&p))`},
		{"a borrow of an element is written through behind the call too", true, `
	p := &xs[1]
	set(&xs, inc(&p))
	p = 3`},
		{"a borrow of the slice makes it grow", true, `
	p := &xs
	set(&xs, longer(&p))`},
		{"what is only read, and an element is written", true, `
	println(see(xs, bump(&xs)))`},
		{"what is only read, and an element is written through a borrow from before", true, `
	p := &xs[1]
	println(see(xs, inc(&p)))`},
		{"a part of an element, which grows", true, `
	println(see(rs[1].cells[:1], longer(&rs[1].cells)))`},
		{"a part of an element, and another one grows", false, `
	println(see(rs[0].cells[:1], longer(&rs[1].cells)))`},
		{"a receiver that is only read, and an element is written", true, `
	println(t.Look(t.Bump()))`},
		{"two parts at a number", false, `
	println(see(xs[:2], bump(&xs[2:])))`},
		{"two parts at a number, the later one in front", false, `
	println(see(xs[2:], bump(&xs[:2])))`},
		{"two parts that have an element in common", true, `
	println(see(xs[:3], bump(&xs[2:])))`},
		{"two parts at a variable", false, `
	println(see(xs[:i], bump(&xs[i:])))`},
		{"two parts at a variable, counted up between them", true, `
	k := i
	println(see(xs[:k], inc(&k)+bump(&xs[k:])))`},
		{"a part of a slice that grows", true, `
	println(see(xs[:2], longer(&xs)))`},
		{"a part without an end", true, `
	println(see(xs[1:], bump(&xs[2:])))`},
		{"two elements", false, `
	println(first(rs[0], renew(&rs[1])))`},
		{"one element twice", true, `
	println(first(rs[1], renew(&rs[1])))`},
		{"an element at a variable, and one at a number", true, `
	println(first(rs[i], renew(&rs[1])))`},
		{"an element at a variable, and what lies in front of it", false, `
	println(first(rs[i], rows(&rs[:i])))`},
		{"an element at a variable, and what begins there", true, `
	println(first(rs[i], rows(&rs[i:])))`},
		{"an element of a slice that grows", true, `
	println(first(rs[0], more(&rs)))`},
		{"two elements of an array", false, `
	two := [2]Row{Row{cells: []int{1}}, Row{cells: []int{2}}}
	println(first(two[0], renew(&two[1])))`},
		{"a borrow that is lent for writing leads elsewhere where the call is not made", false, `
	p := &rs[0]
	put(&p, maybe() or {
		p = &rs[1]
		p.n = 2
		return
	})`},
		{"what a borrow leads to is given another value", false, `
	p := &rs[0]
	put(&p, maybe() or {
		p = Row{cells: []int{1}}
		1
	})`},
		{"a loop takes the indices beside a window", false, `
	w := &xs[1:]
	for i := range xs {
		w[0] += i
	}`},
		{"a loop takes the indices, and the slice grows", true, `
	for i := range xs {
		println(longer(&xs), i)
	}`},
		{"the length beside a window", false, `
	w := &xs[1:]
	w[0] = len(xs) + cap(xs)
	w[0] = len(xs)`},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			netsOnView(t, c.name, heldText+c.body+"\n}\n", c.wrong)
		})
	}
}
