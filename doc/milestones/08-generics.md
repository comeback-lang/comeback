# Milestone 8: Generics

The eighth milestone brought generics: a function, a type or a method is written once, over
types that are named where it is used. The syntax and the constraints are those of Go. What
is different from Go follows from ownership. A body over a type parameter is checked once,
for every type its constraint admits, so no list of type arguments makes code that breaks a
rule of ownership. And a function that returns an iterator says in its signature what the
iterator borrows from, since no garbage collector keeps a container alive for it.

What it brought:

* Type parameters on functions, on types and on methods, written as in Go:
  `func Map[T any, U any](xs []T, f func(T) U) []U`, `type List[T any] struct { ... }`, and
  a method with type parameters of its own. Each list of type arguments is compiled as code
  of its own.
* Constraints, as in Go: an interface of methods, a list of types such as
  `~int | ~string`, `any` and `comparable`. Three more are predeclared: `copyable` admits
  the copy types, `cloneable` the types that `clone` accepts and that hold no raw pointer,
  and `returnable` every type and every result type.
* Inference of type arguments: a call may leave its list out, or write only the first
  ones, and the rest is said by the arguments of the call.
* Bodies that are checked once. A body may do what every type of its constraint allows,
  and a rule of ownership fires in it when it fires for any of them. A value of a type
  parameter over `any` is moved, never copied, and has no zero value.
* The two function types. `func(...)` promises that a call changes nothing the function
  captured, and `mutating func(...)` is the type of a function that may. A function
  parameter takes both, as in Go.
* `inout var` on a parameter of an interface type, which is lent the caller's variable, so
  the function may put a value of another type in it. A method that takes a parameter by
  `inout` implements an interface method that lists it as `inout var`.
* `inout` and `inout var` on a parameter of a function type. The first is lent a function
  value to call it, the second the caller's variable, whose function value it may replace.
* Results as type arguments. `R returnable` stands for `int`, for `int?`, for
  `int ! error` or for `! error`, so a function that returns what another function
  returns is written once.
* Range over functions, as in Go: `for v := range f { ... }`. The package `iter` names
  the two types, `iter.Seq[V]` and `iter.Seq2[K, V]`. The loop variables are the
  parameters of `yield`, with their modes: a value is lent to the loop, lent to be
  changed, or given to it. The body gives a variable away where it leaves the loop, gives
  a borrow another place, and defers calls, as the body of every loop does.
* The loop over an optional: `for v := next() { ... }` runs while a value is there.
* The `from` clause on a function that returns a function value:
  `func (s Set[E]) All() iter.Seq[E] from s`. The value borrows from the set, which stays
  lent while the value is used. An adapter such as `Filter` takes a sequence over with
  `sink` and names it after `from`.

## Type parameters and constraints

A constraint that lists types, a function over it, a function with two type parameters, and
a list whose nodes own values of any type:

```go
package main

// A constraint that lists types: every type whose underlying type is one of them.
type Ordered interface {
	~int | ~float64 | ~string
}

// Max is checked once, for every type that Ordered admits: each of them has `<` and is
// copied, so the body may compare its values and return one.
func Max[T Ordered](a, b T) T {
	if a < b {
		return b
	}
	return a
}

// Map lends each element to f. U is found from the function that is passed.
func Map[T any, U any](xs []T, f func(T) U) []U {
	out := []U{}
	for i := range xs {
		out = append(out, f(xs[i]))
	}
	return out
}

// A type with type parameters, and its methods: a list whose nodes own their values.
type Node[T any] struct {
	value T
	next  *Node[T]?
}

type List[T any] struct {
	head *Node[T]?
}

// Push takes the value over, whatever its type.
func (l inout List[T]) Push(v sink T) {
	l.head = new(Node[T]{value: v, next: take(&l.head)})
}

// Pop gives the first value to the caller, or none from an empty list.
func (l inout List[T]) Pop() T? {
	first := take(&l.head) or { return none }
	node := *first
	l.head = node.next
	return node.value
}

type Celsius float64

func main() {
	println(Max(3, 7), Max("ada", "grace"), Max(Celsius(21.5), 19))
	println(Max[float64](1, 2.5))

	lengths := Map([]string{"one", "three"}, func(s string) int { return len(s) })
	println(lengths[0], lengths[1])

	var rows List[[]int]
	rows.Push([]int{1, 2})
	rows.Push([]int{3, 4, 5})
	top := rows.Pop() or { return }
	println(len(top))
}
```

```
$ cb run generics.cb
7 grace 21.5
2.5
3 5
3
```

`Max(3, 7)` leaves its type argument out, and the arguments say it. A type parameter is
decided by the first argument that says what it is, and a constant without a type follows
the other arguments, so `Max(Celsius(21.5), 19)` is a `Celsius`. A list may be written in
full or in part, as in `Max[float64](1, 2.5)`, and a type argument that was written is
never replaced. What the value of a call is used for is never looked at. A function with
type parameters is no value until it has its type arguments: `f := Max[int]`.

`List[[]int]` and `List[string]` are two types, made from one declaration. `Push` takes
its value over with `sink` and `Pop` gives it to the caller, so the same list holds
numbers, strings, slices and values with a cleanup method, and nothing is copied on the
way.

## A body is checked once

The body of a function with type parameters is checked once, where it is declared, for
every type its constraint admits. A mistake is found there, whether a call runs into it or
not:

```go
package main

// The one call below gives an int, which is copied. The body is checked for every type
// that `any` admits all the same, and a slice is one of them.
func Twice[T any](x sink T) (T, T) {
	y := x
	return x, y
}

func main() {
	a, b := Twice(1)
	println(a + b)
}
```

```
$ cb build once.cb
error[E0703]: `x` is used after it was moved
  at once.cb:7:9
  |
6 |     y := x
  |          ~ `x` is moved here
7 |     return x, y
  |            ^ `x` holds no value here
  |
note: `T` stands for any type its constraint admits, and its constraint does not say `copyable`, so a `T` is moved: each value has one owner, and a value that is moved is no longer where it was
help: use `x` before it is moved, or read the value afterwards from where it went
help: or let the constraint say what the function needs: with `T copyable` a `T` is copied, and with `T cloneable` a second value is made by `clone(x)`

cb: found 1 error; run `cb explain E0703` to read more about it
```

What a body may do is what its constraint says. Over `any`, and over an interface that
lists methods alone, a value is moved, lent and stored, and nothing more. It is not
copied, it is not compared, it is not cloned, and it has no zero value: a function that
may have nothing to return yields a `T?`. `comparable` grants `==`, `copyable` makes an
assignment a copy, `cloneable` grants `clone`, and a list of types grants the operators
that every one of them has. With `T copyable` the function above compiles as it is, and
with `T cloneable` it is written with `y := clone(x)`.

## Function types that say what a call changes

Whether a call may change what the function captured is part of the type of a function.
`func(...)` promises that nothing is changed, so a function of such a type is called
wherever it can be read: in a table of functions, or through a value that is only lent for
reading. `mutating func(...)` is the type of a function that may change what it captured,
and a call through a value of that type is a write of the place that holds it.

```go
package main

// A table of functions that promise to change nothing they captured.
type Ops struct {
	steps []func(int) int
}

// The table is only read here, and a `func` is called through a place that is read.
func (o Ops) Run(v int) int {
	for i := range o.steps {
		v = o.steps[i](v)
	}
	return v
}

// A function that keeps a count changes what it captured, and its type says so.
func counter(start int) mutating func() int {
	n := start
	return func() int {
		n++
		return n
	}
}

// A function parameter in the default mode takes both kinds, as in Go.
func each(xs []int, visit func(int)) {
	for _, x := range xs {
		visit(x)
	}
}

func main() {
	scale := 3
	ops := Ops{steps: []func(int) int{
		func(v int) int { return v + 1 },
		func(v int) int { return v * scale },
	}}
	println(ops.Run(4))

	next := counter(10)
	println(next(), next())

	sum := 0
	each([]int{1, 2, 3}, func(x int) { sum += x })
	println(sum)
}
```

```
$ cb run functypes.cb
15
11 12
6
```

A named function has a type that promises, and so has a function literal that only reads
what it captured. A literal that assigns a variable of the function around it is a
`mutating func`. A function parameter in the default mode takes both, with the word or
without it, so the callbacks of Go keep their signatures: the literal that is given to
`each` changes `sum`. A result, a field and a variable have the type that is written, and
a function that keeps a count is not returned as one that promises:

```go
package main

func counter() func() int {
	n := 0
	return func() int {
		n++
		return n
	}
}

func main() {
	next := counter()
	println(next())
}
```

```
$ cb build promise.cb
error[E0402]: `func() int { ...` may change what it captured, but the result of `counter` is `func() int`, which promises that a call changes nothing
  at promise.cb:5:9
  |
3 | func counter() func() int {
  |                ~~~~~~~~~~ the result of `counter` is declared here
4 |     n := 0
5 |     return func() int {
  |            ^^^^^^^^^^^^ this is a `mutating func() int`
6 |         n++
  |         ~ the literal changes `n` here, a variable of the function around it
  |
note: a function type without `mutating` promises that calling the function changes nothing the function captured, so a function of such a type can be called through a place that is only read. A function that keeps a state of its own has a `mutating func` type, and a call through a value of that type needs the place that holds it for writing
help: say in the type that the function may change what it captured
  |
3 | func counter() mutating func() int {
  |                ++++++++

cb: found 1 error; run `cb explain E0402` to read more about it
```

A call through a `mutating func` changes what the function captured, so a function that
calls one it is lent takes it with `inout`, and the caller writes `&`. Such a parameter
or receiver is lent the function value to call it, and the value is never replaced by
another: it is not assigned, and neither `swap` nor `replace` is given it. So every
function value can be lent to it, also one that borrows what it captured, and a variable
of a type that promises is lent to it where a `mutating func` is asked for: nothing is
stored in the variable. For the same reason a `mutating func() int` variable is lent
where a `Gen` is asked for, and a `Gen` where a `mutating func() int` is, and such an
argument says what the type parameters of a generic function stand for. A function that
puts another function value in the caller's variable says so with `inout var`, and is
lent a variable of that very type, whose function value owns what it captured.

```go
package main

type Gen mutating func() int

// g is lent to be called: the calls change what it captured, and g stays the function
// value that the caller has.
func skip(g inout Gen, n int) {
	for i := 0; i < n; i++ {
		g()
	}
}

func zero() int { return 0 }

// With var, g is the caller's variable, and takes another function value.
func reset(g inout var Gen) {
	g = zero
}

// A function value that owns its count.
func counter(start int) Gen {
	n := start
	return func() int {
		n++
		return n
	}
}

func main() {
	// This literal borrows sum: it is lent to skip, and sum is read after it.
	sum := 0
	var add Gen = func() int {
		sum += 5
		return sum
	}
	skip(&add, 3)
	println(sum)

	next := counter(10)
	skip(&next, 2)
	println(next())
	reset(&next)
	println(next())
}
```

```
$ cb run lentcalls.cb
15
13
0
```

Written `reset(&add)`, the last program is rejected: a literal that is lent as a variable
may be kept by whatever replaces it, so it would hold a copy of `sum`, and the `sum` that
`main` prints would never change.

A declared function type and the unnamed type it is declared as are two names for one
form, as `Row` and `[]int` are, and a value goes from one to the other by an assignment.
So does an optional of it: a `Gen?` is given where a `(mutating func() int)?` is asked
for, and the other way round. Two declared types stay apart, also where they are built
the same way, and the conversion between their optionals is written, as in `Gen?(s)` for
an `s Step?`: it shows the function under the other type, and gives `none` for `none`.
A value of a type parameter takes no step to another function type, in a conversion
either. For `H ~func() int`, the value is first shown as the form that every type of `H`
is built as, and that form takes the step: `(mutating func() int)((func() int)(g))` for a
`g H`, and `(mutating func() int)?((func() int)?(h))` for an `h H?`. A type parameter
whose set lists several types, as `F Hook? | Gate?`, has no form of its own: the value is
first shown as the type that each type of the set is under another name, `(func() int)?`
here, and that type takes the step.

## Lending a variable of an interface type

An `inout` parameter of an interface type holds the caller's value where it is, under the
interface, and that value is never replaced by another as a whole. With `inout var`, what
is lent is the caller's variable of the interface type itself, and the function may assign
it. The word means for an interface what it means for a slice, where the variable that
owns the slice is lent.

```go
package main

type Shape interface {
	Area() int
}

type Square struct{ side int }

func (s Square) Area() int { return s.side * s.side }

type Circle struct{ r int }

func (c Circle) Area() int { return 3 * c.r * c.r }

// inout var lends the caller's variable of the interface type, so the function may put
// a value of another type in it.
func atLeast(s inout var Shape, area int) {
	if s.Area() < area {
		s = Circle{r: 2}
	}
}

// What is lent to Fill is the variable that owns the slice: a filler may grow it.
type Filler interface {
	Fill(dst inout var []int)
}

type Pad struct{ n int }

func (p Pad) Fill(dst inout var []int) {
	for i := 0; i < p.n; i++ {
		dst = append(dst, 0)
	}
}

// Ones writes elements and needs no more than a window. It is a Filler all the same.
type Ones struct{}

func (o Ones) Fill(dst inout []int) {
	for i := range dst {
		dst[i] = 1
	}
}

func main() {
	var s Shape = Square{side: 2}
	atLeast(&s, 10)
	println(s.Area())

	xs := []int{}
	fillers := []Filler{Pad{n: 3}, Ones{}}
	for _, f := range &fillers {
		f.Fill(&xs)
	}
	println(len(xs), xs[0], xs[2])
}
```

```
$ cb run whole.cb
12
3 1 1
```

`Ones.Fill` takes its slice by `inout`, where the interface lists `inout var`, and `Ones`
is a `Filler` all the same: whoever calls through the interface lends the variable itself,
which is more than the method needs. The other direction is refused. A method that takes
`inout var` implements none that is listed with `inout`, since a window may have been lent
by the caller.

In a function with type parameters, `inout T` is the caller's variable for every `T`.

## Results as type arguments

A result type such as `int ! error` is admitted by no constraint but `returnable`, which
admits every type and every result type. It is made for the function that hands on what
another function returns. With it, a call that guards a value is written once, for a
function that returns a value, for one that may return nothing, and for one that can fail:

```go
package main

type Guard[T any] struct {
	v     T
	calls int
}

// With lends what the guard holds to f, and returns what f returns. R is a type
// parameter of the method itself, and `returnable` lets it stand for a result as well.
func (g inout Guard[T]) With[R returnable](f func(v inout T) R) R {
	g.calls++
	return f(&g.v)
}

type Empty struct{}

func (e Empty) Error() string { return "nothing to pop" }

func pop(g inout Guard[[]int]) int ! error {
	// R is `int ! error` here: the error passes through With to its caller.
	return g.With(func(xs inout var []int) int ! error {
		if len(xs) == 0 {
			return Empty{}
		}
		last := xs[len(xs)-1]
		xs = xs[:len(xs)-1]
		return last
	})
}

func main() {
	g := Guard[[]int]{v: []int{4, 8}}
	// R is int.
	n := g.With(func(xs inout var []int) int {
		xs = append(xs, 15)
		return len(xs)
	})
	println(n)
	// R is `int?`.
	big := g.With(func(xs inout var []int) int? {
		for _, x := range xs {
			if x > 10 {
				return x
			}
		}
		return none
	})
	println(big or { -1 })
	for i := 0; i < 4; i++ {
		v := pop(&g) or {
			println("failed:", err.Error())
			break
		}
		println("popped", v)
	}
	println(g.calls)
}
```

```
$ cb run guard.cb
3
15
popped 15
popped 8
popped 4
failed: nothing to pop
6
```

`returnable` grants nothing else. A value of such a type parameter may hold an error, so
it is returned, passed on or stored, and it is not compared, not cloned and not dropped by
a call statement. The error is handled by the caller, who knows the type: `pop` returns
the `int ! error` that it gets from `With`, and `main` handles it with `or`.

## Range over functions

`for v := range f { ... }` ranges over a function that takes one parameter, the function
`yield`, and returns nothing, as in Go. The loop is one call of `f`, and the body of the
loop is what `f` is passed as `yield`: it is called by `f` for each turn, and it returns
false when the loop has ended. `yield` takes no value, one or two. The package `iter`
comes with cb and names the two types that are ranged over most: `iter.Seq[V]` is
`mutating func(yield func(V) bool)`, and `iter.Seq2[K, V]` yields two values a turn.

```go
package main

import "iter"

// Fib returns a sequence with a state of its own: each loop over it goes on where the
// one before stopped.
func Fib() iter.Seq[int] {
	a, b := 0, 1
	return func(yield func(int) bool) {
		for {
			if !yield(a) {
				return
			}
			a, b = b, a+b
		}
	}
}

type Inbox struct {
	notes []string
}

// A method to range over. In the default mode each value is lent to the loop for the
// turn.
func (b Inbox) All(yield func(int, string) bool) {
	for i := range b.notes {
		if !yield(i, b.notes[i]) {
			return
		}
	}
}

// With inout the loop changes each note where the inbox has it.
func (b inout Inbox) Each(yield func(_ inout string) bool) {
	for i := range b.notes {
		if !yield(&b.notes[i]) {
			return
		}
	}
}

// With sink each value is given to the loop, which may keep it.
func rows(yield func(_ sink []int) bool) {
	for i := range 3 {
		if !yield([]int{i, i * i}) {
			return
		}
	}
}

// The body of the loop returns from find.
func find(b Inbox, want string) int {
	for i, note := range b.All {
		if note == want {
			return i
		}
	}
	return -1
}

func main() {
	fib := Fib()
	sum := 0
	for v := range fib {
		if v > 5 {
			break
		}
		sum += v
	}
	println(sum)
	for v := range fib {
		if v > 20 {
			break
		}
		println("goes on with", v)
	}

	box := Inbox{notes: []string{"call ada", "pay rent", "water plants"}}
	println(find(box, "pay rent"), find(box, "sleep"))
	for note := range box.Each {
		note = note + "!"
	}

	kept := [][]int{}
	for row := range rows {
		kept = append(kept, row)
	}
	println(len(kept), kept[2][1])

	for _, note := range box.All {
		println(note)
	}
}
```

```
$ cb run sequences.cb
12
goes on with 8
goes on with 13
1 -1
3 4
call ada!
pay rent!
water plants!
```

The loop variables are the parameters of `yield`, with their modes. In the default mode a
value is lent to the loop for the turn: a value of a copy type is copied into a variable
like any other, and one of a move type is read where it is. With `inout` the value is
changed by the body where the function has it, and with `sink` it is given to the loop,
which may keep it.

The body is a function that does not escape. The variables of the function around the
loop are read and changed by it, `break` and `continue` mean what they mean in every loop,
and `return` returns from the function around the loop. What the loop ranges over is
computed once and held until the loop has ended: in `range box.Each` the inbox stays lent
for writing, so the body does not use it. A method is ranged over by its name, and is
passed by its name where a sequence is expected.

What a plain loop does with the variables around it, the body does as well. A variable is
given away by it where the loop is left right after, or where the variable has another
value before the turn ends. And a borrow or a window is given another place:

```go
package main

import "iter"

type Item struct {
	name  string
	price int
}

func Count(n int) iter.Seq[int] {
	return func(yield func(int) bool) {
		for i := range n {
			if !yield(i) {
				return
			}
		}
	}
}

// The borrow goes from item to item.
func dearest(items []Item) string {
	best := &items[0]
	for i := range Count(len(items)) {
		if items[i].price > best.price {
			best = &items[i]
		}
	}
	return best.name
}

// The list is given away where the loop is left.
func upTo(seq iter.Seq[int], stop int) []int {
	seen := []int{}
	for v := range seq {
		if v == stop {
			return seen
		}
		seen = append(seen, v)
	}
	return seen
}

func main() {
	items := []Item{{"tea", 3}, {"cake", 7}, {"milk", 2}}
	println(dearest(items))
	println(len(upTo(Count(9), 4)))
}
```

```
$ cb run dearest.cb
cake
4
```

The loop has a variable that its body gives away for as long as it runs, so what borrows
from the variable is used for the last time before the loop. The place that a borrow is
given is still there when the turn has ended: an item that the loop lends for the turn is
not, and neither is what the body declares.

A `defer` statement in the body defers its call until the function around the loop
returns, as in every loop. Its arguments are computed where the statement stands:

```go
package main

import "iter"

type File struct {
	name  string
	lines []string
}

func (f sink File) Close() { println("close", f.name, len(f.lines)) }

func Names() iter.Seq[string] {
	return func(yield func(string) bool) {
		_ = yield("one") && yield("two")
	}
}

func read() int {
	total := 0
	for name := range Names() {
		f := File{name, []string{"first", "second"}}
		total += len(f.lines)
		defer f.Close()
	}
	defer func() { println("read", total) }()
	return total
}

func main() {
	println(read())
}
```

```
$ cb run files.cb
read 4
close two 2
close one 2
4
```

What a deferred call uses is still there when it runs. It is given a value of its own, as
`f` is given above, or it uses what the function around the loop has. What the turn
declares, and what the loop lends for the turn, has ended by then (E0813): a value of it
that a call needs is passed as an argument, `defer func(v int) { ... }(v)`. A function
literal that a variable of the turn holds ends with the turn as well, so the literal
itself is deferred.

A sequence is a `mutating func`, so it may have a state of its own, as the one of `Fib`
has: a second loop over it goes on where the first one stopped. A sequence lends its
items, and a function that keeps them asks for `cloneable` and clones them.

A function that calls `yield` again after it returned false ends in a panic, with the
words of Go: "range function continued iteration after function for loop body returned
false".

## The loop over an optional

`for v := x { ... }` computes `x` before each turn, runs the turn with the value that was
found, and ends at the first turn that finds none. `x` is any expression of an optional
type: a call, a variable, a map entry, a type assertion.

```go
package main

type Queue struct {
	jobs []string
	done int
}

// Next yields the next job, or none when every job was handed out.
func (q inout Queue) Next() string? {
	if q.done == len(q.jobs) {
		return none
	}
	q.done++
	return q.jobs[q.done-1]
}

func main() {
	q := Queue{jobs: []string{"build", "test", "ship"}}
	for job := q.Next() {
		println(job)
	}
	println("handed out:", q.done)
}
```

```
$ cb run whilethere.cb
build
test
ship
handed out: 3
```

The loop means `for { if v := x { ... } else { break } }` in every respect. A `T ! error`
is no operand of it, since the loop would end at the first error and drop it. The error is
handled with `or`, as in `for v := next() or return { ... }` for a function that returns
an `int? ! error`.

## Sequences that borrow: the `from` clause

In Go, a method such as `All` returns a function value that holds its container through a
pointer, and the container is kept alive for it by the garbage collector. In comeback the
signature says what the value borrows from: `func (s Set[E]) All() iter.Seq[E] from s`.
The clause names the receiver or one parameter, it is never inferred, and the mode of
what it names says what the function is:

* A constructor is lent what the clause names, in the default mode or with `inout`. Its
  result borrows from the argument, which stays lent from the call to the last use of the
  result: for reading in the default mode, and to the result alone with `inout`.
* An adapter takes a function value over with `sink` and names it. Its result borrows from
  whatever that value borrowed from, and from nothing where that value borrowed nothing.

```go
package main

import "iter"

type Set[E comparable] map[E]struct{}

func (s inout Set[E]) Add(v sink E) { s[v] = struct{}{} }

// A constructor: the set is lent to All, and the sequence that All returns borrows
// from it.
func (s Set[E]) All() iter.Seq[E] from s {
	return func(yield func(E) bool) {
		for v := range &s {
			if !yield(v) {
				return
			}
		}
	}
}

// An adapter: Filter takes a sequence over, and what it returns borrows from whatever
// that sequence borrowed from.
func Filter[V any](seq sink iter.Seq[V], keep sink func(V) bool) iter.Seq[V] from seq {
	return func(yield func(V) bool) {
		for v := range seq {
			if keep(v) && !yield(v) {
				return
			}
		}
	}
}

// Count is lent a sequence: it ranges over it and keeps nothing.
func Count[V any](seq iter.Seq[V]) int {
	n := 0
	for _ = range seq {
		n++
	}
	return n
}

func long(w string) bool { return len(w) > 4 }

func main() {
	names := Set[string]{}
	names.Add("ada")
	names.Add("grace")
	names.Add("barbara")

	// Ranged over where it is made. The set is lent meanwhile, and may be read.
	for name := range names.All() {
		println(name, len(names))
	}

	// Held in a new local variable, lent to a function, and given to an adapter.
	all := names.All()
	println(Count(all))
	longer := Filter(all, long)
	for name := range longer {
		println(name)
	}

	// After the last use of the sequence the set is the caller's again.
	names.Add("edsger")
	println(Count(Filter(names.All(), long)))
}
```

```
$ cb run borrowed.cb
ada 3
grace 3
barbara 3
3
grace
barbara
3
```

A value that borrows is ranged over, called, lent to a function parameter in the default
mode, given to an adapter, and held in a new local variable, from which it moves to
another new one. A method of its type is called on it where the method takes its receiver
in the default mode. With `&` it is lent to an `inout` parameter or receiver of its type,
which calls it and never replaces it, and not to one that is declared `inout var`. It is
never stored in a field, an element, a package variable, an
interface value or an optional, never assigned to a variable that exists, and never
captured by a function literal that escapes: it must not outlive what it borrows from. A
source that no variable holds, such as the result of a call, lives to the end of its
statement, or of the loop that ranges over the result, and the value dies there too.

While the value is used, its source may be read, and is not changed:

```go
package main

import "iter"

type Set[E comparable] map[E]struct{}

func (s inout Set[E]) Add(v sink E) { s[v] = struct{}{} }

func (s Set[E]) All() iter.Seq[E] from s {
	return func(yield func(E) bool) {
		for v := range &s {
			if !yield(v) {
				return
			}
		}
	}
}

func main() {
	names := Set[string]{}
	names.Add("ada")
	all := names.All()
	names.Add("grace")
	for name := range all {
		println(name)
	}
}
```

```
$ cb build changed.cb
error[E0810]: `names` is lent for writing while `all` borrows from it
  at changed.cb:23:2
   |
22 |     all := names.All()
   |            ~~~~~ the result of `names.All()` borrows `names` here
23 |     names.Add("grace")
   |     ^^^^^ `names` is lent for writing here: the call may change it
24 |     for name := range all {
   |                       ~~~ `all` is used here, after that
   |
note: while a borrow is in use, what it borrows from may be read, and may not be changed, moved or freed: the borrow would be left with storage that is gone, or that holds another value
note: the function that is called there is declared with a `from` clause: the function value that it returns borrows from that argument, which stays lent from the call to the last use of the function value
help: use `all` for the last time before this: a borrow ends where it is last used
help: or borrow again after the change

cb: found 1 error; run `cb explain E0810` to read more about it
```

## Not there yet

Each of the following is reported as not supported yet, with a message of its own (E0199):

* A type with type parameters that is declared inside a function, and a type that is
  declared inside a function with type parameters.
* `iter.Pull`, which runs a sequence on a stack of its own. Until then a sequence is used
  by a loop, or handed on to another function.
* A `from` clause on a function value that is one of several results or has a name, on one
  that is returned by a function which can fail, and on an optional of a function value; an
  adapter that is written as a method whose receiver is given with `sink`; and a function
  value that borrows, returned from inside the body of a loop over a function.
* The packages of the standard library that are written with generics, such as `slices`
  and `maps`: the standard library is not there yet.

A method whose result borrows from its receiver is called, and is not used as a value: the
clause is part of the type of a function, and it names a parameter, never what the function
value holds itself.

Previous: [Milestone 7, Panics and recover](07-panics-and-recover.md).
