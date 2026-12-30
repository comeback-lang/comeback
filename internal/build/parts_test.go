package build

import "testing"

// partsText declares what the programs of the test below use, up to the body of the function that
// each of them is.
const partsText = `package main

import "unsafe"

type Row struct {
	name  string
	cells []int
}

type Count int

func (c inout Count) up() { c++ }

type Bad struct{}

func (b Bad) Error() string { return "bad" }

type Cur view struct { rest []int }

func two(a inout []int, b inout []int) { a[0], b[0] = 1, 2 }

func ones(a inout int, b inout int) { a, b = 1, 2 }

func fill(a inout []int) { a[0] = 9 }

func look(a []int) { println(len(a), a[0]) }

func inc(n inout int) { n++ }

func grow(n inout int) int {
	n++
	return n
}

func pick(n int) int { return n }

func head(a []int) []int from a { return a[:1] }

func tail(a inout []int) []int from a { return a[1:] }

func pair() (int, int) { return 1, 2 }

func pairs() (int, int) ! Bad { return 1, 2 }

func eat(p unsafe.Pointer) {}

func maybe(n int) (int ! Bad) {
	if n > 100 {
		return Bad{}
	}
	return n
}

func main() {}

func f(xs inout []int, rs inout []Row, i0 int, j0 int) {
	i, j, n := i0, j0, 0
	println(i, j, n)`

// TestNetsOnParts holds both nets, each by itself, to what the brackets say of two parts of one
// slice or array. Where wrong is set, the function uses one of the two when the other may have
// written it or taken it away, and either net finds that alone. The others are taken by both.
func TestNetsOnParts(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name  string
		wrong bool
		body  string
	}{
		{"nothing changes the variable", false, `
	x := &xs[:i]
	println(j)
	y := &xs[i:]
	x[0] = 1
	y[0] = 2`},
		{"the variable is counted up", true, `
	x := &xs[:i]
	i++
	y := &xs[i:]
	x[0] = 1
	y[0] = 2`},
		{"the variable is given its own value", true, `
	x := &xs[:i]
	i = i
	y := &xs[i:]
	x[0] = 1
	y[0] = 2`},
		{"the variable is exchanged with another", true, `
	x := &xs[:i]
	i, j = j, i
	y := &xs[i:]
	x[0] = 1
	y[0] = 2`},
		{"swap changes the variable", true, `
	x := &xs[:i]
	swap(&i, &j)
	y := &xs[i:]
	x[0] = 1
	y[0] = 2`},
		{"a call is lent the variable", true, `
	x := &xs[:i]
	inc(&i)
	y := &xs[i:]
	x[0] = 1
	y[0] = 2`},
		{"the variable is given what a call returns", true, `
	x := &xs[:i]
	i = pick(3)
	y := &xs[i:]
	x[0] = 1
	y[0] = 2`},
		{"another variable is given what a call made of it returns", true, `
	x := &xs[:i]
	j = grow(&i)
	y := &xs[i:]
	x[0] = 1
	y[0] = 2`},
		{"a borrow of the variable is written through", true, `
	x := &xs[:i]
	p := &i
	p = 3
	y := &xs[i:]
	x[0] = 1
	y[0] = 2`},
		{"a literal that is called at once changes the variable", true, `
	x := &xs[:i]
	func() { i = 3 }()
	y := &xs[i:]
	x[0] = 1
	y[0] = 2`},
		{"a literal that a variable holds changes the variable", true, `
	x := &xs[:i]
	g := func() { i = 3 }
	g()
	y := &xs[i:]
	x[0] = 1
	y[0] = 2`},
		{"the variable is given what a call that can fail returns", true, `
	x := &xs[:i]
	i = maybe(3) or { 1 }
	y := &xs[i:]
	x[0] = 1
	y[0] = 2`},
		{"the variable is given what pop took out", true, `
	x := &xs[:i]
	ks := []int{1, 2}
	i = pop(&ks) or { 1 }
	y := &xs[i:]
	x[0] = 1
	y[0] = 2`},
		{"the variable is given the value of an entry", true, `
	x := &xs[:i]
	m := map[int]int{1: 2}
	i = m[1] or { 1 }
	y := &xs[i:]
	x[0] = 1
	y[0] = 2`},
		{"the variable is given what a channel brings", true, `
	x := &xs[:i]
	ch := make(chan int, 1)
	ch <- 2
	i = <-ch or { 1 }
	y := &xs[i:]
	x[0] = 1
	y[0] = 2`},
		{"a loop counts with the variable", true, `
	x := &xs[:i]
	for i = range 3 {
		println(i)
	}
	y := &xs[i:]
	x[0] = 1
	y[0] = 2`},
		{"a loop that may not run changes the variable", true, `
	x := &xs[:i]
	for ; i < 3; i++ {
		println(i)
	}
	y := &xs[i:]
	x[0] = 1
	y[0] = 2`},
		{"one way to the second window changes the variable", true, `
	x := &xs[:i]
	if j > 1 {
		i = 2
	}
	y := &xs[i:]
	x[0] = 1
	y[0] = 2`},
		{"a way that leaves the function changes the variable", false, `
	x := &xs[:i]
	if j > 1 {
		i = 2
		return
	}
	y := &xs[i:]
	x[0] = 1
	y[0] = 2`},
		{"another variable of that name changes", false, `
	x := &xs[:i]
	if j > 1 {
		i := 2
		i++
		println(i)
	}
	y := &xs[i:]
	x[0] = 1
	y[0] = 2`},
		{"a raw pointer changes the variable", true, `
	x := &xs[:i]
	p := unsafe.Addr(&i)
	unsafe { *p = 2 }
	y := &xs[i:]
	x[0] = 1
	y[0] = 2`},
		{"the variable is read", false, `
	x := &xs[:i]
	j = i + 1
	y := &xs[i:]
	x[0] = 1
	y[0] = 2`},
		{"the variable changes behind both, while they are used", true, `
	x := &xs[:i]
	y := &xs[i:]
	i = j
	x[0] = 1
	y[0] = 2`},
		{"a third window is made behind the change", true, `
	x := &xs[:i]
	y := &xs[i:]
	i = j
	z := &xs[i:]
	x[0] = 1
	y[0] = 2
	z[0] = 3`},
		{"the second bound is what a call made of the variable", true, `
	x := &xs[:i]
	y := &xs[grow(&i):]
	x[0] = 1
	y[0] = 3`},
		{"the first bound of a call is what a call made of the variable", true, `
	two(&xs[:grow(&i)], &xs[i:])`},
		{"one variable in one call", false, `
	two(&xs[i:], &xs[:i])`},
		{"two variables in one call", true, `
	two(&xs[j:], &xs[:i])`},
		{"an element and the window in front of it", false, `
	x := &xs[i]
	y := &xs[:i]
	x = 1
	y[0] = 2`},
		{"an element and the window that begins with it", true, `
	x := &xs[i]
	y := &xs[i:]
	x = 1
	y[0] = 2`},
		{"an element and the window behind it", false, `
	x := &xs[3]
	y := &xs[4:]
	x = 1
	y[0] = 2`},
		{"an element with a number and the window that begins with it", true, `
	x := &xs[3]
	y := &xs[3:]
	x = 1
	y[0] = 2`},
		{"a number and a variable", true, `
	x := &xs[:3]
	y := &xs[i:]
	x[0] = 1
	y[0] = 2`},
		{"a cursor that takes one block after the other", false, `
	rest := &xs[:]
	for len(rest) > i {
		head := &rest[:i]
		rest = &rest[i:]
		head[0] = 1
		rest[0] = 2
		head[1] = 3
	}`},
		{"a cursor that goes on by another number", true, `
	rest := &xs[:]
	for len(rest) > i {
		head := &rest[:i]
		rest = &rest[j:]
		head[0] = 1
		rest[0] = 2
		head[1] = 3
	}`},
		{"an element of what the cursor had before", true, `
	rest := &xs[:]
	head := &rest[1:2]
	rest = &rest[1:]
	next := &rest[:1]
	head[0] = 1
	next[0] = 2
	head[0] = 3`},
		{"an element of a window that begins further on", true, `
	w := &xs[:]
	a := &w[1]
	w = &w[1:]
	b := &w[0]
	a = 1
	b = 2`},
		{"an element of what the window was cut from", true, `
	w := &xs[:]
	a := &w[0]
	w = &xs[1:]
	b := &w[0]
	c := &xs[1]
	c = 5
	a = 1
	b = 2`},
		{"the slice is made shorter", true, `
	ys := []int{1, 2, 3}
	a := &ys[1]
	ys = ys[:1]
	a = 1
	println(len(ys))`},
		{"the slice grows", true, `
	ys := []int{1, 2, 3}
	a := &ys[:1]
	ys = append(ys, 1)
	a[0] = 1
	println(len(ys))`},
		{"the slice in one element grows", true, `
	ys := [][]int{[]int{1}, []int{2}}
	a := &ys[0][0]
	ys[0] = append(ys[0], 1)
	a = 1
	println(len(ys))`},
		{"the slice in another element grows", false, `
	ys := [][]int{[]int{1}, []int{2}}
	a := &ys[0][0]
	ys[1] = append(ys[1], 1)
	a = 1
	println(len(ys))`},
		{"two elements of rows that may be one", false, `
	ys := [][]int{[]int{1, 2}, []int{2}}
	a := &ys[i][0]
	b := &ys[j][1]
	a = 1
	b = 2
	println(len(ys))`},
		{"one element of rows that may be one", true, `
	ys := [][]int{[]int{1, 2}, []int{2}}
	a := &ys[i][0]
	b := &ys[j][0]
	a = 1
	b = 2
	println(len(ys))`},
		{"another row is given a value", false, `
	a := &rs[0].cells
	rs[1] = Row{"x", []int{1}}
	a[0] = 1`},
		{"the row is given a value", true, `
	a := &rs[1].cells
	rs[1] = Row{"x", []int{1}}
	a[0] = 1`},
		{"the row is exchanged with another", true, `
	a := &rs[1].cells
	swap(&rs[1], &rs[0])
	a[0] = 1`},
		{"two other rows are exchanged", false, `
	a := &rs[2].cells
	swap(&rs[1], &rs[0])
	a[0] = 1`},
		{"windows of a window, and what lies in front of it", false, `
	w := &xs[2:]
	a := &w[:i]
	b := &w[i:]
	c := &xs[:2]
	a[0] = 1
	b[0] = 2
	c[0] = 3
	a[0] = 1`},
		{"a window of a window and one of the slice", true, `
	w := &xs[2:]
	a := &w[:i]
	b := &xs[i:]
	a[0] = 1
	b[0] = 2`},
		{"the window is written where a window of it lies", true, `
	w := &xs[2:]
	a := &w[:1]
	w[0] = 3
	a[0] = 1`},
		{"the window is written elsewhere", false, `
	w := &xs[2:]
	a := &w[:1]
	w[1] = 3
	a[0] = 1`},
		{"a window that is kept for the next turn", true, `
	k := &xs[:1]
	for n < 3 {
		k[0] = 1
		k = &xs[:n]
		n++
		y := &xs[n:]
		y[0] = 2
		k[0] = 1
	}`},
		{"a window of the turn before", true, `
	k := &xs[:1]
	for n < 3 {
		y := &xs[n:]
		y[0] = 2
		k[0] = 1
		k = &xs[:n]
		n++
	}`},
		{"two windows of one turn", false, `
	k := &xs[:0]
	for n < 3 {
		k = &xs[:n]
		y := &xs[n:]
		y[0] = 2
		k[0] = 1
		n++
	}`},
		{"a window that ends at one of two variables", true, `
	k := &xs[:i]
	if j > 2 {
		k = &xs[:j]
	}
	y := &xs[i:]
	y[0] = 1
	k[0] = 2`},
		{"a window that ends at a variable that one way changed before", true, `
	k := &xs[:i]
	if j > 2 {
		i = j
		k = &xs[:j]
	}
	y := &xs[i:]
	y[0] = 1
	k[0] = 2`},
		{"a window made again on the way that changed the variable", false, `
	k := &xs[:i]
	if j > 2 {
		i = j
		k = &xs[:i]
	}
	y := &xs[i:]
	y[0] = 1
	k[0] = 2`},
		{"a deferred call is lent both", false, `
	defer two(&xs[:i], &xs[i:])`},
		{"a deferred call is lent two that may meet", true, `
	defer two(&xs[:i], &xs[j:])`},
		{"a deferred call is lent one of them", false, `
	defer fill(&xs[:i])
	y := &xs[i:]
	y[0] = 1`},
		{"a deferred call is lent one, and the variable changes", true, `
	defer fill(&xs[:i])
	i++
	y := &xs[i:]
	y[0] = 1`},
		{"a literal writes one of them", false, `
	x := &xs[:i]
	y := &xs[i:]
	g := func() { x[0] = 1 }
	y[0] = 2
	g()
	y[0] = 3`},
		{"a literal writes one of them, and the variable changes", true, `
	x := &xs[:i]
	g := func() { x[0] = 1 }
	i++
	y := &xs[i:]
	y[0] = 2
	g()
	y[0] = 3`},
		{"a literal cuts both at what it captured", false, `
	g := func() {
		x := &xs[:i]
		y := &xs[i:]
		x[0] = 1
		y[0] = 2
	}
	g()`},
		{"a literal changes what it captured", true, `
	g := func() {
		x := &xs[:i]
		i++
		y := &xs[i:]
		x[0] = 1
		y[0] = 2
	}
	g()`},
		{"a loop lends one of them", false, `
	for _, v := range &xs[:i] {
		xs[i] = v
	}`},
		{"a loop lends every row", true, `
	for _, r := range &rs {
		rs[0].name = r.name
	}`},
		{"a loop lends the rows behind the first", false, `
	for _, r := range &rs[1:] {
		rs[0].name = r.name
	}`},
		{"a bound of a small type", false, `
	var u uint8 = 2
	x := &xs[:u]
	y := &xs[u:]
	x[0] = 1
	y[0] = 2`},
		{"a bound of a small type changes", true, `
	var u uint8 = 2
	x := &xs[:u]
	u++
	y := &xs[u:]
	x[0] = 1
	y[0] = 2`},
		{"a bound that a conversion cuts", true, `
	u := 258
	x := &xs[:uint8(u)]
	y := &xs[u:]
	x[0] = 1
	y[0] = 2`},
		{"a bound of a declared type", false, `
	c := Count(2)
	x := &xs[:c]
	y := &xs[c:]
	x[0] = 1
	y[0] = 2`},
		{"a method changes a bound of a declared type", true, `
	c := Count(2)
	x := &xs[:c]
	c.up()
	y := &xs[c:]
	x[0] = 1
	y[0] = 2`},
		{"a bound that is computed", true, `
	x := &xs[:i+1]
	y := &xs[i+1:]
	x[0] = 1
	y[0] = 2`},
		{"an index and one more than it", true, `
	x := &xs[i]
	y := &xs[i+1:]
	x = 1
	y[0] = 2`},
		{"what a call lends of the whole slice", true, `
	x := head(xs)
	y := &xs[1:]
	y[0] = 2
	println(x[0])`},
		{"what a call lends of one window", false, `
	x := head(xs[:2])
	y := &xs[2:]
	y[0] = 2
	println(x[0])`},
		{"what a call lends of a window with that element", true, `
	x := head(xs[1:])
	y := &xs[1]
	y = 2
	println(x[0])`},
		{"a view of one window", false, `
	c := Cur{rest: xs[:2]}
	xs[2] = 3
	println(c.rest[0])`},
		{"a view of a window with that element", true, `
	c := Cur{rest: xs[:2]}
	xs[1] = 3
	println(c.rest[0])`},
		{"two views", false, `
	c := Cur{rest: xs[:2]}
	d := Cur{rest: xs[2:]}
	xs[2] = 3
	println(c.rest[0])
	d = c
	println(d.rest[0])`},
		{"a view that goes on", false, `
	c := Cur{rest: xs[:]}
	a := c.rest[:2]
	c.rest = c.rest[2:]
	println(a[0], c.rest[0])`},
		{"copy within one slice", false, `
	copy(xs[i:], xs[:i])`},
		{"clear writes the other window", false, `
	y := &xs[i:]
	clear(xs[:i])
	y[0] = 1`},
		{"clear writes the same window", true, `
	y := &xs[i:]
	clear(xs[i:])
	y[0] = 1`},
		{"clear writes up to another variable", true, `
	y := &xs[i:]
	clear(xs[:j])
	y[0] = 1`},
		{"an element and a window of an array", false, `
	a := [4]int{1, 2, 3, 4}
	x := &a[0]
	y := &a[1:]
	x = 1
	y[0] = 2`},
		{"the whole array is given a value", true, `
	a := [4]int{1, 2, 3, 4}
	x := &a[0]
	a = [4]int{4, 3, 2, 1}
	x = 1
	println(a[0])`},
		{"two elements of rows of an array that may be one", false, `
	a := [2][2]int{[2]int{1, 2}, [2]int{3, 4}}
	x := &a[i][0]
	y := &a[j][1]
	x = 1
	y = 2`},
		{"a row of an array and an element of one", true, `
	a := [2][2]int{[2]int{1, 2}, [2]int{3, 4}}
	x := &a[i]
	y := &a[j][1]
	x[0] = 1
	y = 2`},
		{"what two owning pointers of a slice lead to", false, `
	ps := []*Row{new(Row{"a", []int{1}}), new(Row{"b", []int{1}})}
	x := &ps[0].cells
	y := &ps[1].cells
	two(&x, &y)
	x[0] = 1`},
		{"an owning pointer is taken out of the slice", true, `
	ps := []*Row{new(Row{"a", []int{1}}), new(Row{"b", []int{1}})}
	x := &ps[0].cells
	q := pop(&ps)
	x[0] = 1
	println(q != none)`},
		{"the variable is given one of two results", true, `
	x := &xs[:i]
	i, j = pair()
	y := &xs[i:]
	x[0] = 1
	y[0] = 2`},
		{"the variable is given one of two results of a call that can fail", true, `
	x := &xs[:i]
	i, j = pairs() or { return }
	y := &xs[i:]
	x[0] = 1
	y[0] = 2`},
		{"another variable is given one of two results", false, `
	x := &xs[:i]
	n, j = pairs() or { 1, 2 }
	y := &xs[i:]
	x[0] = 1
	y[0] = 2`},
		{"the variable is given a result or a value", true, `
	x := &xs[:i]
	i = maybe(1) or { 2 }
	y := &xs[i:]
	x[0] = 1
	y[0] = 2`},
		{"replace changes the variable", true, `
	x := &xs[:i]
	println(replace(&i, 3))
	y := &xs[i:]
	x[0] = 1
	y[0] = 2`},
		{"the variable is exchanged with an element", true, `
	x := &xs[:i]
	arr := [2]int{1, 2}
	swap(&i, &arr[0])
	y := &xs[i:]
	x[0] = 1
	y[0] = 2`},
		{"a loop gives the variable the numbers it counts", true, `
	x := &xs[:i]
	for i = range 3 {
		println(i)
	}
	y := &xs[i:]
	x[0] = 1
	y[0] = 2`},
		{"a loop gives the variable the elements it goes over", true, `
	x := &xs[:i]
	for _, i = range []int{1, 2} {
		println(j)
	}
	y := &xs[i:]
	x[0] = 1
	y[0] = 2`},
		{"one case of a switch changes the variable", true, `
	x := &xs[:i]
	switch j {
	case 1:
		i = 2
	default:
	}
	y := &xs[i:]
	x[0] = 1
	y[0] = 2`},
		{"a loop counts the variable up", true, `
	x := &xs[:i]
	for n < 3 {
		n++
		i++
	}
	y := &xs[i:]
	x[0] = 1
	y[0] = 2`},
		{"both ways change other variables", false, `
	x := &xs[:i]
	if j > 2 {
		n++
	} else {
		j++
	}
	y := &xs[i:]
	x[0] = 1
	y[0] = 2`},
		{"a borrow of the variable is read", false, `
	x := &xs[:i]
	p := &i
	println(p)
	y := &xs[i:]
	x[0] = 1
	y[0] = 2`},
		{"the variable is given what a select receives", true, `
	ch := make(chan int, 1)
	ch <- 2
	x := &xs[:i]
	select {
	case v := <-ch:
		i = v or { 0 }
	default:
	}
	y := &xs[i:]
	x[0] = 1
	y[0] = 2`},
		{"the variable is given what an interface value has", true, `
	var a any = 3
	x := &xs[:i]
	i = a.(int) or { 0 }
	y := &xs[i:]
	x[0] = 1
	y[0] = 2`},
		{"a literal reads the variable", false, `
	up := func() int { return i }
	x := &xs[:i]
	println(up())
	y := &xs[i:]
	x[0] = 1
	y[0] = 2`},
		{"a bound that a conversion makes smaller", true, `
	x := &xs[:uint8(i)]
	y := &xs[i:]
	x[0] = 1
	y[0] = 2`},
		{"the variable changes behind a window that is kept for the next turn", true, `
	x := &xs[:i]
	for n = 0; n < 3; n++ {
		y := &xs[i:]
		y[0] = 1
		x[0] = 2
		i--
	}`},
		{"both are made anew in every turn", false, `
	for n = 0; n < 3; n++ {
		x, y := &xs[:i], &xs[i:]
		y[0] = 1
		x[0] = 2
		i--
	}`},
		{"a window moves on in a loop, and the part it had first is written", false, `
	w := &xs[3:]
	h := &w[:2]
	for n = 0; n < 3; n++ {
		w = &w[2:]
		h[0] = 1
	}
`},
		{"the part is written before and behind that", false, `
	w := &xs[3:]
	h := &w[:2]
	for n = 0; n < 3; n++ {
		h[0] = 1
		w = &w[2:]
		h[0] = 1
	}
`},
		{"the window moves on twice in a turn", false, `
	w := &xs[3:]
	h := &w[:2]
	for n = 0; n < 3; n++ {
		w = &w[2:]
		w = &w[2:]
		h[0] = 1
	}
`},
		{"both are written in every turn", false, `
	w := &xs[3:]
	h := &w[:2]
	for n = 0; n < 3; n++ {
		w = &w[2:]
		h[0] = 1
		w[0] = 2
	}
`},
		{"the window is written before it has moved on", true, `
	w := &xs[3:]
	h := &w[:2]
	for n = 0; n < 3; n++ {
		w[0] = 2
		h[0] = 1
		w = &w[2:]
	}
`},
		{"it has moved on in front of the loop", false, `
	w := &xs[3:]
	h := &w[:2]
	w = &w[2:]
	for n = 0; n < 3; n++ {
		w[0] = 2
		h[0] = 1
		w = &w[2:]
	}
`},
		{"the window moves on by less than the part", true, `
	w := &xs[3:]
	h := &w[:2]
	for n = 0; n < 3; n++ {
		w = &w[1:]
		h[0] = 1
	}
`},
		{"both move on", false, `
	w := &xs[3:]
	h := &w[:2]
	for n = 0; n < 3; n++ {
		w = &w[2:]
		h[0] = 1
		h = &h[1:]
	}
`},
		{"the part is made anew of the window", false, `
	w := &xs[3:]
	h := &w[:2]
	for n = 0; n < 3; n++ {
		w = &w[2:]
		h[0] = 1
		h = &w[:1]
	}
`},
		{"the part made anew is as long as what the window moves on by, and one more", true, `
	w := &xs[3:]
	h := &w[:2]
	for n = 0; n < 3; n++ {
		w = &w[2:]
		h[0] = 1
		h = &w[:3]
	}
`},
		{"the part made anew is what the window moves on to", true, `
	w := &xs[3:]
	h := &w[:2]
	for n = 0; n < 3; n++ {
		w = &w[2:]
		w[0] = 1
		h[0] = 1
		h = &w[1:]
	}
`},
		{"a second part that each turn makes", false, `
	w := &xs[3:]
	h := &w[:2]
	w = &w[2:]
	for n = 0; n < 3; n++ {
		c := &w[:1]
		w = &w[2:]
		h[0] = 1
		c[0] = 3
	}
`},
		{"a second part that is the first one", true, `
	w := &xs[3:]
	h := &w[:2]
	for n = 0; n < 3; n++ {
		c := &w[:1]
		w = &w[2:]
		h[0] = 1
		c[0] = 3
	}
`},
		{"a call is lent the second part and the first", false, `
	w := &xs[3:]
	h := &w[:2]
	w = &w[2:]
	for n = 0; n < 3; n++ {
		two(&w[:1], &h)
		w = &w[2:]
	}
`},
		{"a call is lent the window and the part", false, `
	w := &xs[3:]
	h := &w[:2]
	for n = 0; n < 3; n++ {
		w = &w[2:]
		two(&w, &h)
	}
`},
		{"a call is lent the window before it has moved on", true, `
	w := &xs[3:]
	h := &w[:2]
	for n = 0; n < 3; n++ {
		two(&w, &h)
		w = &w[2:]
	}
`},
		{"an element of the window", false, `
	w := &xs[3:]
	h := &w[:2]
	for n = 0; n < 3; n++ {
		w = &w[2:]
		e := &w[0]
		h[0] = 1
		e = 1
	}
`},
		{"a loop in the loop moves the window on", false, `
	w := &xs[3:]
	h := &w[:2]
	for n = 0; n < 3; n++ {
		w = &w[2:]
		k := &w[:1]
		w = &w[2:]
		for range 3 {
			w = &w[1:]
			k[0] = 1
			h[0] = 2
			w[0] = 3
		}
	}
`},
		{"a loop in the loop gives the window its first part again", true, `
	w := &xs[3:]
	h := &w[:2]
	for n = 0; n < 3; n++ {
		w = &w[2:]
		k := &w[:1]
		for range 3 {
			k[0] = 1
			w = &w[1:]
			h[0] = 2
			w[0] = 3
			w = &k[:]
		}
	}
`},
		{"the two change places", false, `
	w := &xs[3:]
	h := &w[:2]
	for n = 0; n < 3; n++ {
		w = &w[2:]
		h[0] = 1
		w[0] = 1
		w, h = &h[:], &w[:]
	}
`},
		{"the two change places by way of a third", false, `
	w := &xs[3:]
	h := &w[:2]
	w = &w[2:]
	for n = 0; n < 3; n++ {
		w[0] = 1
		h[0] = 1
		k := &h[:]
		h = &w[:]
		w = &k[:]
	}
`},
		{"both ways move the window on", false, `
	w := &xs[3:]
	h := &w[:2]
	for n = 0; n < 3; n++ {
		if i > 1 {
			w = &w[2:]
		} else {
			w = &w[3:]
		}
		h[0] = 1
	}
`},
		{"one way moves the window on by less", true, `
	w := &xs[3:]
	h := &w[:2]
	for n = 0; n < 3; n++ {
		if i > 1 {
			w = &w[2:]
		} else {
			w = &w[1:]
		}
		h[0] = 1
	}
`},
		{"one way moves the window on, and it is not used on the other", false, `
	w := &xs[3:]
	h := &w[:2]
	for n = 0; n < 3; n++ {
		if i > 1 {
			w = &w[2:]
		}
		h[0] = 1
	}
`},
		{"the window moves on by a variable", false, `
	w := &xs[3:]
	h := &w[:i]
	for n = 0; n < 3; n++ {
		w = &w[i:]
		h[0] = 1
	}`},
		{"the variable is smaller in every turn", true, `
	w := &xs[3:]
	h := &w[:i]
	for n = 0; n < 3; n++ {
		i--
		w = &w[i:]
		h[0] = 1
	}`},
		{"the variable changes once the window has moved on", false, `
	w := &xs[3:]
	h := &w[:i]
	for n = 0; n < 3; n++ {
		w = &w[i:]
		i--
		h[0] = 1
	}`},
		{"a call moves the window on", false, `
	w := &xs[3:]
	h := &w[:2]
	w = &w[2:]
	for n = 0; n < 3; n++ {
		w = &tail(&w)
		h[0] = 1
	}`},
		{"a call is lent what lies behind the part", false, `
	w := &xs[3:]
	h := &w[:2]
	for n = 0; n < 3; n++ {
		w = &tail(&w[2:])
		h[0] = 1
	}`},
		{"a call moves the window on, and is lent the part too", true, `
	w := &xs[3:]
	h := &w[:2]
	for n = 0; n < 3; n++ {
		w = &tail(&w)
		h[0] = 1
	}`},
		{"two parts and a window that moves on", false, `
	w := &xs[3:]
	g := &w[:1]
	h := &w[1:2]
	for n = 0; n < 3; n++ {
		w = &w[2:]
		h[0], g[0] = g[0], h[0]
		w[0] = 1
	}`},
		{"a view of the part", false, `
	w := &xs[3:]
	c := Cur{rest: w[:2]}
	for n = 0; n < 3; n++ {
		w = &w[2:]
		w[0] = 1
		println(c.rest[0])
	}`},
		{"a view of what lies behind the window moves on", false, `
	w := &xs[3:]
	c := Cur{rest: w[2:]}
	w = &w[:2]
	for n = 0; n < 3; n++ {
		w[0] = 1
		c.rest = c.rest[1:]
		println(c.rest[0])
	}`},
		{"a field of the first row, and a window of rows that moves on", false, `
	w := &rs[1:]
	h := &w[0].cells
	for n = 0; n < 3; n++ {
		w = &w[1:]
		w[0] = Row{"b", []int{1}}
		h[0] = 1
	}`},
		{"a field of the second row, and a window of rows that moves on", true, `
	w := &rs[1:]
	h := &w[1].cells
	for n = 0; n < 3; n++ {
		w = &w[1:]
		w[0] = Row{"b", []int{1}}
		h[0] = 1
	}`},
		{"a second part in front, and the variable is counted up", true, `
	x := &xs[i:]
	i++
	y := &xs[:i]
	x[0] = 1
	y[0] = 2`},
		{"a second part in front, and the variable is given another", true, `
	x := &xs[i:]
	i = j
	y := &xs[:i]
	x[0] = 1
	y[0] = 2`},
		{"a second part in front, and a call is lent the variable", true, `
	x := &xs[i:]
	inc(&i)
	y := &xs[:i]
	x[0] = 1
	y[0] = 2`},
		{"a second part in front, and a literal changes the variable", true, `
	x := &xs[i:]
	func() { i = 3 }()
	y := &xs[:i]
	x[0] = 1
	y[0] = 2`},
		{"a second part in front, and a borrow of the variable is written through", true, `
	x := &xs[i:]
	p := &i
	p = 5
	y := &xs[:i]
	x[0] = 1
	y[0] = 2`},
		{"a second part in front, and nothing changes the variable", false, `
	x := &xs[i:]
	println(i)
	y := &xs[:i]
	x[0] = 1
	y[0] = 2`},
		{"an element, and the part in front of it once the variable has changed", true, `
	x := &xs[i]
	i++
	y := &xs[:i]
	x = 1
	y[0] = 2`},
		{"the second bound is what a call made of the first", true, `
	x := &xs[i:grow(&i)]
	y := &xs[:i]
	x[0] = 1
	y[0] = 2`},
		{"the second bound is what a call made of another variable", false, `
	x := &xs[i:grow(&n)]
	y := &xs[:i]
	x[0] = 1
	y[0] = 2`},
		{"the second bound in a call is what a call made of the first", true, `
	two(&xs[i:grow(&i)], &xs[:i])`},
		{"a row of an array, and an element of it with the number behind", true, `
	a := [2][2]int{[2]int{1, 2}, [2]int{3, 4}}
	x := &a[0]
	y := &a[0][1]
	x[1] = 1
	y = 2`},
		{"the second row of an array, and its first element", true, `
	a := [2][2]int{[2]int{1, 2}, [2]int{3, 4}}
	x := &a[1]
	y := &a[1][0]
	x[0] = 1
	y = 2`},
		{"two windows move on, each into a part of the other", false, `
	x1 := &xs[1:]
	for n = 0; n < 3; n++ {
		x2 := &x1[2:]
		for range 3 {
			x2 = &x2[3:]
			x1[0] += 1
			x1 = &x2[1:2]
		}
	}`},
		{"two windows change places in a loop in a loop", false, `
	x1 := &xs[1:]
	for range 2 {
		x1 = &x1[2:]
	}
	for n = 0; n < 9; n++ {
		x2 := &x1[2:]
		for range 3 {
			x2 = &x2[3:]
			x1[0] += 1
			x1 = &x2[1:2]
		}
	}`},
		{"two windows change places, and the second begins where the first does", true, `
	x1 := &xs[1:]
	for range 2 {
		x1 = &x1[2:]
	}
	for n = 0; n < 9; n++ {
		x2 := &x1[2:]
		for range 3 {
			x2 = &x2[3:]
			x1[0] += 1
			x1 = &x2[3:4]
		}
	}`},
		{"two parts of the first part, and a window that moves on", false, `
	x1 := &xs[:2]
	x2 := &xs[2:]
	x3 := &x2[0]
	for n = 0; n < 2; n++ {
		for range 2 {
			x4 := &x1[:1]
			x5 := &x1[1:]
			println(x5[0])
			x4[0] += 1
		}
		x2 = &x2[2:]
		x3++
		x2[i] += 5
	}`},
		{"a window that is made of the other one in every turn", false, `
	x3 := &xs[1:]
	x4 := &xs[:1]
	for n = 0; n < 9; n++ {
		for range 3 {
			x3 = &x4[:2]
			x4 = &x4[2:]
			fill(&x3)
			x4[0] += 1
		}
		fill(&x3)
		x4 = &x4[:2]
	}`},
		{"an element is kept while the window moves on, and another part is read", false, `
	x1 := &xs[:2]
	x2 := &xs[2:]
	x3 := &x2[0]
	for n = 0; n < 2; n++ {
		println(x1[0])
		x2 = &x2[2:]
		x3++
	}`},
		{"an element is kept while the window moves on, and two others are used", false, `
	x1 := &xs[:2]
	x2 := &xs[2:]
	x3 := &x2[0]
	for n = 0; n < 2; n++ {
		x4 := &x1[:1]
		x5 := &x1[1:]
		println(x5[0])
		x4[0] += 1
		x2 = &x2[2:]
		x3++
	}`},
		{"an element is kept while the window moves on, and another part is written", false, `
	x1 := &xs[:2]
	x2 := &xs[2:]
	x3 := &x2[0]
	for n = 0; n < 2; n++ {
		x1[0]++
		x2 = &x2[2:]
		x3++
		x2[i] += 5
	}`},
		{"an element is kept while a loop uses two others", false, `
	x1 := &xs[:2]
	x2 := &xs[2:]
	x3 := &x2[0]
	for n = 0; n < 2; n++ {
		for range 2 {
			x4 := &x1[:1]
			x5 := &x1[1:]
			println(x5[0])
			x4[0] += 1
		}
		x2 = &x2[2:]
		x3++
		x2[i] += 5
	}`},
		{"an element is kept while the window moves on, and a call reads another part", false, `
	x1 := &xs[:2]
	x2 := &xs[2:]
	x3 := &x2[0]
	for n = 0; n < 2; n++ {
		look(x1)
		x2 = &x2[2:]
		x3++
		x2[i] += 5
	}`},
		{"an element is kept while the window moves on, and a call is lent it", false, `
	x1 := &xs[:2]
	x2 := &xs[2:]
	x3 := &x2[0]
	for n = 0; n < 2; n++ {
		look(x1)
		x2 = &x2[2:]
		inc(&x3)
	}`},
		{"a loop in the loop moves on what was cut from the window", false, `
	x1 := &xs[1:]
	x2 := &x1[2:]
	for n = 0; n < 3; n++ {
		x2 = &x2[3:]
		x1[0] += 1
		x1 = &x2[1:2]
	}`},
		{"a window is made anew in every turn, and a loop moves it on", false, `
	x1 := &xs[1:]
	for n = 0; n < 3; n++ {
		x2 := &x1[2:]
		for range 3 {
			x2 = &x2[3:]
			x1[0] += 1
			x1 = &x2[1:2]
		}
	}`},
		{"the two are made of the same one in turns", false, `
	x3 := &xs[1:]
	x4 := &xs[:1]
	for n = 0; n < 9; n++ {
		for range 3 {
			x3 = &x4[:2]
			x4 = &x4[2:]
			fill(&x3)
			x4[0] += 1
		}
		fill(&x3)
		x4 = &x4[:2]
	}`},
		{"the two are made of the same one in turns, and a call is lent one", false, `
	x3 := &xs[1:]
	x4 := &xs[:1]
	for n = 0; n < 9; n++ {
		x3 = &x4[:2]
		x4 = &x4[2:]
		fill(&x3)
		x4[0] += 1
	}`},
		{"a part of the first window, which moves on", false, `
	x4 := &xs[:1]
	x3 := &x4[:2]
	for n = 0; n < 9; n++ {
		for range 3 {
			x3 = &x4[:2]
			x4 = &x4[2:]
			x4[0] += 1
		}
		fill(&x3)
	}`},
		{"ways that never meet give a window its places", false, `
	x1 := &xs[1:]
	for n = 0; n < 9; n++ {
		two(&x1[:1], &x1[1:])
		x2 := &x1[2:]
		x2[0] += 1
		for range 3 {
			x2 = &x2[3:]
			println(x1[0])
			x1[0] += 1
			x1 = &x2[1:2]
		}
	}`},
		{"more places than are told apart", false, `
	x1 := &xs[1:]
	for range 2 {
		x1 = &x1[2:]
	}
	for n = 0; n < 9; n++ {
		x2 := &x1[2:]
		for range 3 {
			x2 = &x2[3:]
			x1[0] += 1
			x1 = &x2[1:2]
		}
	}`},
		{"more places than are told apart, and a call", false, `
	x1 := &xs[1:]
	for range 2 {
		x1 = &x1[j:]
		println(x1[0])
		x1 = &x1[2:]
	}
	for n = 0; n < 9; n++ {
		x2 := &x1[2:]
		for range 3 {
			x2 = &x2[3:]
			x1[0] += 1
			x1 = &x2[1:2]
		}
	}`},
		{"a window that both ways move on", false, `
	x1 := &xs[1:]
	for range 2 {
		x1 = &x1[2:]
	}
	x2 := &x1[2:]
	for range 3 {
		x2 = &x2[3:]
		x1[0] += 1
		x1 = &x2[1:2]
	}`},
		{"a window that is given ten places in a row", false, `
	x1 := &xs[0:]
	x1 = &x1[:9]
	x1 = &x1[1:]
	x1 = &x1[j:]
	x1 = &x1[:5]
	x2 := &x1[j:]
	x3 := &x1[:j]
	x3[0] += 1
	fill(&x2)
	x1 = &x1[0:]
	x1 = &x1[j:]
	x1 = &x1[3:]
	two(&x1[i:], &x1[:i])`},
		{"a window of a window of a window that moved on", false, `
	x1 := &xs[i]
	x2 := &xs[:i]
	for n = 0; n < 2; n++ {
		x2 = &x2[2:]
	}
	x1 += 1
	x7 := &x2[:2]
	x8 := &x7[:1]
	x9 := &x7[1]
	println(x9)
	two(&x8[:i], &x8[i:])`},
		{"a loop in the loop, and a window by way of another", false, `
	x1 := &xs[1:]
	for n = 0; n < 3; n++ {
		for range 2 {
			x1 = &x1[2:3]
			two(&x1[2:], &x1[1:2])
			x1 = &x1[i:]
		}
		x2 := &x1[2:]
		x1 = &x2[0:]
		x1 = &x1[i:]
	}`},
		{"the window moves on by way of a part", false, `
	x5 := &xs[2:]
	for n = 0; n < 3; n++ {
		if n == j {
			x10 := &x5[:1]
			look(x10)
			x5 = &x5[2:]
		} else {
			x5 = &x5[i:]
			x11 := &x5[2:]
			x12 := &x5[:2]
			x11[0] += 1
			fill(&x12)
		}
		x5 = &x5[j:3]
		x13 := &x5[:1]
		x5 = &x13[i:3]
	}`},
		{"three parts in every turn", false, `
	x1 := &xs[j:]
	x1 = &x1[1:]
	x1 = &x1[i:]
	for n = 0; n < 3; n++ {
		x1 = &x1[1:]
		x2 := &x1[:1]
		x3 := &x1[1:]
		println(x2[0])
		two(&x3[:1], &x3[1:])
		x4 := &x3[j:]
		fill(&x4)
		x5 := &x3[j:]
		println(x5[0])
		x1 = &x1[i:]
	}`},
		{"the window moved on, and a part of it lies where an older one does", true, `
	w := &xs[:]
	h := &w[2:3]
	w = &w[1:]
	k := &w[:2]
	h[0] = 1
	k[0] = 2
	h[0] = 3`},
		{"the window moved on past an older part of it", false, `
	w := &xs[:]
	h := &w[:1]
	w = &w[1:]
	k := &w[:2]
	h[0] = 1
	k[0] = 2
	h[0] = 3`},
		{"the window moved on twice, and meets an older part of it", true, `
	w := &xs[:]
	h := &w[3:4]
	w = &w[1:]
	w = &w[1:]
	k := &w[:2]
	fill(&k)
	fill(&h)
	look(k)`},
		{"the window moved on, and is cut where an older part begins", true, `
	w := &xs[:]
	h := &w[i:]
	w = &w[1:]
	k := &w[:i]
	fill(&k)
	fill(&h)
	look(k)`},
		{"a window that ends at 0, and one that begins at a variable", true, `
	h := &xs[:0]
	k := &xs[i:]
	k[0] = 1
	println(len(h))
	k[0] = 2`},
		{"a window that ends at a number, and one that begins at a variable", true, `
	h := &xs[:1]
	k := &xs[i:]
	k[0] = 1
	println(h[0])
	k[0] = 2`},
		{"a literal keeps one row, and the variable goes on to another", true, `
	grid := [][]int{[]int{1}, []int{2, 3}}
	row := &grid[i]
	show := func() { println(len(row)) }
	row = &grid[j]
	row = append(row, 4)
	show()`},
		{"a literal keeps one row, and is called before the variable goes on to another", false, `
	grid := [][]int{[]int{1}, []int{2, 3}}
	row := &grid[i]
	show := func() { println(len(row)) }
	show()
	row = &grid[j]
	row = append(row, 4)`},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			netsOnView(t, c.name, partsText+c.body+"\n}\n", c.wrong)
		})
	}
}
