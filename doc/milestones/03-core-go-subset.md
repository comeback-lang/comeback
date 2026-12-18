# Milestone 3: Core Go subset

The third milestone built the middle of the compiler: a full type checker, MIR (the
compiler's middle representation, a control flow graph over places), and code generation
from MIR. With them came the core of the language that comeback shares with Go. Memory was
not freed yet, and a panic printed its message and ended the program; both were known and
temporary, and both were taken up by milestones 5 and 7.

What it brought:

* Booleans, every sized integer, `float32` and `float64`, strings, arrays, slices, maps and
  structs, with embedding and promoted fields and methods.
* Constants, typed and untyped, with `iota`; package variables, set in the order their
  values need; `init` functions.
* Functions with several results, named results and variadic parameters, and methods.
* `if`, the three forms of `for`, `range` over an integer, a slice, an array, a string and a
  map, `switch` with `fallthrough`, labels with `break` and `continue`.
* The builtins `len`, `cap`, `append`, `copy`, `delete`, `clear`, `make`, `min`, `max`,
  `print` and `println`.
* `--emit-mir`, which writes the MIR, and `-O`, which optimizes.

Some of it is defined where Go leaves a choice open, or where Go's answer depends on the
platform:

* A map keeps its entries in the order they were inserted, and a loop over a map may assign,
  delete and insert.
* Every integer operation has one defined result: arithmetic wraps, a shift by the width of
  the type or more gives 0 or -1, and a float that does not fit an integer type converts to
  the nearest value that does.
* Operands are computed strictly from left to right. This is the order in which operands
  are computed, not the order in which operators are applied: operators are grouped by
  Go's levels of precedence, so `1 + 2*3` is 7, and in `a() + b()*c()` the three calls are
  made in the order `a`, `b`, `c`.
* A variable that is only ever written counts as unused.

The milestone was closed when a set of small programs in the style of Go (FizzBuzz, a word
count, a program built around structs) compiled and printed what they must.

This program reads as Go. A map gives its entries back in the order they were inserted, so
its output is the same on every run:

```go
package main

// Shape is a defined integer type with a constant for each value, counted by iota.
type Shape int

const (
	Square Shape = iota
	Wide
	Tall
)

func (s Shape) String() string {
	switch s {
	case Square:
		return "square"
	case Wide:
		return "wide"
	}
	return "tall"
}

type Size struct {
	w, h int
}

func (s Size) Area() int { return s.w * s.h }

// A Frame embeds a Size: the fields and the methods of the Size are the Frame's too.
type Frame struct {
	Size
	name string
}

func (f Frame) Shape() Shape {
	switch {
	case f.w == f.h:
		return Square
	case f.w > f.h:
		return Wide
	}
	return Tall
}

func main() {
	frames := []Frame{{Size{16, 9}, "screen"}, {Size{4, 4}, "tile"}, {Size{2, 3}, "card"}, {Size{8, 8}, "board"}}
	counts := map[string]int{}
	total := 0
	for _, f := range frames {
		total += f.Area()
		counts[f.Shape().String()]++
	}
	// A map gives its entries back in the order they were inserted.
	for shape, n := range counts {
		println(shape, n)
	}
	println("area:", total)
}
```

```
$ cb run frames.cb
wide 1
square 2
tall 1
area: 230
```

Integer arithmetic has one result on every target:

```go
package main

func main() {
	var b uint8 = 250
	for i := 0; i < 3; i++ {
		b += 4 // arithmetic wraps: one result, on every target
		println(b)
	}
	var x int32 = 1
	println(x<<31, x<<32) // a shift by the width or more gives 0
}
```

```
$ cb run wrap.cb
254
2
6
-2147483648 0
```

Go accepts a variable that is assigned and never read. comeback counts it as unused, since
a value that is computed and never looked at is most often a mistake:

```go
package main

func main() {
	total := 0
	for i := 1; i <= 10; i++ {
		total += i
	}
	println("done")
}
```

```
$ cb build unused.cb
error[E0209]: variable `total` is declared and never used
  at unused.cb:4:2
  |
4 |     total := 0
  |     ^^^^^ nothing reads `total`
  |
help: remove the variable, or assign what it would hold to `_` if only the side effect is wanted

cb: found 1 error; run `cb explain E0209` to read more about it
```

Previous: [Milestone 2, Hello World](02-hello-world.md). Next: [Milestone 4, Errors,
optionals and sum types](04-errors-optionals-sum-types.md).
