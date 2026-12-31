# Which word is written when

Go passes a value or a pointer to it. comeback says in the signature what a function does with
what it is given, and the compiler holds the function and its callers to that. There are few
words, and most parameters have none. This page takes them one by one, with a program that is
right and with what `cb` says where the word is missing.

| in the signature | the function | the caller |
|---|---|---|
| `xs []int` | reads the value | keeps it, and writes `f(xs)` |
| `xs inout []int` | changes the value, and not how long it is | keeps it, and writes `f(&xs)` |
| `xs inout var []int` | grows the slice, or gives it another value | lends the variable itself, and writes `f(&xs)` |
| `xs sink []int` | takes the value over | writes `f(xs)`, and cannot use `xs` afterwards |
| `*Item from s` | returns a place inside of `s` | reads or writes the place while `s` stays as it is |
| `visit func(int)` | calls what it is given | passes any function, named or a literal |
| `next mutating func() int` | in a result, a field or a declared type: a function that changes what it captured | calls it where it may be written |

The words of the first column are written behind the name of a parameter, and of a receiver:
`func (s inout Stack) Push(n int)`.

## No word: the function reads

Without a word a parameter is lent for reading. Nothing is copied, however large the value is,
and the caller has it as it was. That is right for most parameters.

```go
package main

func total(xs []int) int {
	sum := 0
	for _, x := range xs {
		sum += x
	}
	return sum
}

func main() {
	prices := []int{3, 4, 5}
	println(total(prices), len(prices))
}
```

```
$ cb run total.cb
12 3
```

A number, a string, or a struct that is made of them is copied, as in Go: the function has a
value of its own, which it may assign, and the caller never sees that.

## `inout`: the function changes the value

Where the function writes, the signature says `inout` and the call says `&`. Both can be seen
where they matter: a reader of the call knows that `prices` may be another afterwards.

```go
package main

func double(xs inout []int) {
	for i := range xs {
		xs[i] *= 2
	}
}

func main() {
	prices := []int{3, 4, 5}
	double(&prices)
	double(&prices[1:])
	println(prices[0], prices[1], prices[2])
}
```

```
$ cb run double.cb
6 16 20
```

Without the word the first write is an error, and the message offers it:

```go
package main

func double(xs []int) {
	for i := range xs {
		xs[i] *= 2
	}
}

func main() {
	prices := []int{3, 4, 5}
	double(prices)
	println(prices[0])
}
```

```
$ cb build forgotten.cb
error[E0410]: `xs[i]` is changed, but the parameter `xs` is read only
  at forgotten.cb:5:3
  |
3 | func double(xs []int) {
  |             ~~ `xs` is declared in the default mode, which borrows it for reading
4 |     for i := range xs {
5 |         xs[i] *= 2
  |         ^^^^^ this would change what the caller lent
  |
note: a slice is a move type, and a parameter of a move type is lent by the caller; only the mode `inout` lets the function change it
help: to change the caller's value, declare the parameter `inout`: `xs inout []int`; the caller then passes it with `&`

cb: found 1 error; run `cb explain E0410` to read more about it
```

Where the signature has the word and the call has no `&`, `cb fix` writes it:

```go
package main

func double(xs inout []int) {
	for i := range xs {
		xs[i] *= 2
	}
}

func main() {
	prices := []int{3, 4, 5}
	double(prices)
	println(prices[0])
}
```

```
$ cb build call.cb
error[E0802]: parameter `xs` of `double` is `inout`, so the argument is written with `&`
  at call.cb:11:9
   |
 3 | func double(xs inout []int) {
   |             ~~ declared `inout` here
  ...
11 |     double(prices)
   |            ^^^^^^ the function may change this
   |
note: an `inout` parameter borrows the caller's value for writing; the `&` shows, where the call is made, that the value may come back changed
help: add the `&`
   |
11 |     double(&prices)
   |            +

cb: found 1 error; run `cb explain E0802` to read more about it
```

A method that changes its receiver has the word behind the name of the receiver. No `&` is
written for it, as in Go: `s.Push(4)`.

## `inout var`: the function changes how long the slice is

An `inout` slice may be a part of a longer one, as `prices[1:]` is above, so its length is
fixed. A function that appends to a slice, cuts it short or gives it another value asks for
the variable that owns it.

```go
package main

type Stack []int

func (s inout var Stack) Push(n int) {
	s = append(s, n)
}

func fill(xs inout var []int, n int) {
	for i := range n {
		xs = append(xs, i)
	}
}

func main() {
	s := Stack{}
	s.Push(4)
	xs := []int{}
	fill(&xs, 3)
	println(len(s), len(xs))
}
```

```
$ cb run grow.cb
1 3
```

```go
package main

func fill(xs inout []int, n int) {
	for i := range n {
		xs = append(xs, i)
	}
}

func main() {
	xs := []int{}
	fill(&xs, 3)
	println(len(xs))
}
```

```
$ cb build short.cb
error[E0422]: `xs` is a window and cannot grow
  at short.cb:5:15
  |
5 |         xs = append(xs, i)
  |                     ^^ `xs` is an `inout` parameter: a window of the caller's slice
  |
note: an `inout` slice is a window: the caller may have lent a part of a slice, as in `&buf[4:]`, and a part cannot grow or shrink. A slice that is declared `inout var` is lent as the variable that owns it, and the function may change its length
help: to do without `var`, the function takes the slice over and returns the new one, as `append` does: `func ...(xs sink []int) []int`; the caller writes `x = f(x)`
help: declare the parameter `inout var`: it is then lent the variable that owns the slice
  |
3 | func fill(xs inout var []int, n int) {
  |                    +++

cb: found 1 error; run `cb explain E0422` to read more about it
```

A struct with a slice in it needs no `var`: `func (t inout Table) Add(r sink Row)` may write
`t.rows = append(t.rows, r)`, since the field belongs to the struct.

## `sink`: the function keeps the value

A function that stores a value, returns it, or ends it takes it over. The caller gives it away
and has it no longer.

```go
package main

type Table struct {
	rows [][]int
}

func (t inout Table) Add(row sink []int) {
	t.rows = append(t.rows, row)
}

func main() {
	t := Table{}
	row := []int{1, 2}
	t.Add(row)
	t.Add([]int{3})
	println(len(t.rows))
}
```

```
$ cb run keep.cb
2
```

```go
package main

type Table struct {
	rows [][]int
}

func (t inout Table) Add(row []int) {
	t.rows = append(t.rows, row)
}

func main() {
	t := Table{}
	t.Add([]int{3})
	println(len(t.rows))
}
```

```
$ cb build lent.cb
error[E0701]: `row` cannot be stored in a slice: that would move it out of the parameter `row`, which the caller lent
  at lent.cb:8:26
  |
7 | func (t inout Table) Add(row []int) {
  |                          ~~~ `row` is declared in the default mode, which borrows it from the caller
8 |     t.rows = append(t.rows, row)
  |                             ^^^ a `[]int` is moved, not copied
  |
note: a slice is a move type: each value has one owner, and only a whole local variable or a `sink` parameter can give its value away
help: to keep what refers to the elements where they are, declare a view with one field, `type Part view struct { Items []int }`, and make a slice of those
help: to store a copy of its own, write `clone(row)`
help: to take the caller's value over, declare the parameter `sink`

cb: found 1 error; run `cb explain E0701` to read more about it
```

A caller that wants to keep its own value gives a copy away: `t.Add(clone(row))`.

## `from`: the result is a place inside of an argument

A result belongs to the caller. A function that returns a place of what it was lent, and no
value of its own, says whose place it is.

```go
package main

type Row struct {
	name  string
	cells []int
}

type Table struct {
	rows []Row
}

func (t inout Table) At(i int) Row from t {
	return t.rows[i]
}

func main() {
	t := Table{rows: []Row{{name: "a"}, {name: "b"}}}
	t.At(1).name = "c"
	r := &t.At(1)
	r.cells = append(r.cells, 7)
	println(t.rows[1].name, len(t.rows[1].cells))
}
```

```
$ cb run at.cb
c 1
```

While `r` is used, `t` can be neither changed nor given away. Without the clause the function
would have to give away a row that it only borrows:

```go
package main

type Row struct {
	name  string
	cells []int
}

type Table struct {
	rows []Row
}

func (t Table) At(i int) Row {
	return t.rows[i]
}

func main() {
	t := Table{rows: []Row{{name: "a"}}}
	println(t.At(0).name)
}
```

```
$ cb build given.cb
error[E0701]: `t.rows[i]` cannot be returned: that would move it out of the receiver `t`, which the caller lent
  at given.cb:13:9
   |
12 | func (t Table) At(i int) Row {
   |       ~ `t` is declared in the default mode, which borrows it from the caller
13 |     return t.rows[i]
   |            ^^^^^^^^^ a `Row` is moved, not copied
   |
note: a `Row` holds a slice, which makes it a move type: each value has one owner, and only a whole local variable or a `sink` parameter can give its value away
help: to store a copy of its own, write `clone(t.rows[i])`
help: to lend the caller a `Row` that stays in `t`, say so in the signature
   |
12 | func (t Table) At(i int) Row from t {
   |                              ++++++

cb: found 1 error; run `cb explain E0701` to read more about it
```

## `&`: a place, and no copy of it

`&` stands in two places: in front of an argument for an `inout` parameter, and in a
declaration that gives a place a shorter name. `row := &t.rows[0]` is no pointer to keep: it is
`t.rows[0]`, for as long as `row` is used.

```go
package main

type Row struct {
	name  string
	cells []int
}

func main() {
	rows := []Row{{name: "a"}, {name: "b"}}
	row := &rows[1]
	row.name = "z"
	row.cells = append(row.cells, 1)
	for _, r := range &rows {
		r.name += "!"
	}
	println(rows[0].name, rows[1].name, len(rows[1].cells))
}
```

```
$ cb run place.cb
a! z! 1
```

## `mutating func`: the function changes what it captured

A parameter of a function type needs no word: it takes every function. Where a function is
stored, the type says whether a call may change what the function captured, because such a
call is a write.

```go
package main

type Next mutating func() int

func counter() Next {
	n := 0
	return func() int {
		n++
		return n
	}
}

func each(xs []int, visit func(int)) {
	for _, x := range xs {
		visit(x)
	}
}

func main() {
	next := counter()
	next()
	sum := 0
	each([]int{1, 2, 3}, func(x int) { sum += x })
	println(next(), sum)
}
```

```
$ cb run count.cb
2 6
```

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

## A word too much

A word that is not needed is no mistake, and a build says nothing about it. It asks more of
the callers than it has to: a place that is lent for writing is lent to one function at a time,
and one that can only be read is not lent so at all. `cb check --hints` names such words, and
`cb fix --hints` takes them away, in the signature and in the calls.
