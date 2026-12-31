# Milestone 5: Ownership

The fifth milestone is where the one promise of comeback that is never traded away started
to be kept: memory is managed without a garbage collector, and the compiler checks that it
is safe. Every value has one owner and is freed where its owner dies. A function says in its
signature what it does with a value it is given, and the call shows it. A program that would
use memory after it was freed, or use a value that was moved away, does not compile.

What it brought:

* Parameter and receiver modes: without a mode a value is borrowed for reading, `inout`
  lends it for writing and the call writes `&x`, `sink` takes it over.
* Owners and moves: assigning, returning or giving away a slice, a map or anything that
  holds one moves it, and `clone` makes a deep copy. `*T` is a pointer that owns what it
  points to, made with `new`. There is no pointer that shares.
* Borrows and windows: `u := &users[3]` and `w := s[2:4]` refer to a value where it is,
  and `for i, v := range &s` lends each element in place of copying it. A borrow lasts as
  long as it is used, and while it is, what it borrows from cannot be changed, moved or
  freed. Two parts of one slice whose brackets show that they share nothing, as `s[:i]` and
  `s[i:]` do, are borrowed and changed beside each other, and `len(s)` may be read beside a
  borrow of either, as may a loop that takes the indices of `s` alone. `x := &o or { d }`
  borrows what an optional holds, or another place where it holds nothing.
* What a call is lent is the place that is there where the argument is written. A later
  argument may change the elements of a slice that goes to an `inout` parameter, and the call
  sees that; it may not give the variable another slice or another length, nor lead a borrow
  that an earlier argument names to another place.
* Frees, inserted by the compiler where each owner dies, with drop flags where that depends
  on the path the program took.
* Cleanup methods: `func (f inout File) cleanup()` runs where the owner of a value dies,
  before its fields are freed. Such a type has no zero value, and its values are moved,
  never copied, also where it is a number or a string. Only the package that declares it
  makes its values: no other package converts to or from it, gives it a constant,
  computes it with an operator or builds it with `make` or a literal (a struct with an
  exported field excepted), so nobody makes a handle out of a number. Comparing stays.
  No constant has such a type, and a cleanup method leaves its receiver's value as it is:
  it lends it to nothing, and calls on it no method, that could replace it.
* Function values, function literals that capture variables, method values, and `defer`.
  A literal that is only called, or passed to a function, borrows the variables it uses;
  one that is stored or returned owns what it captured.
* The builtins `new` and `clone`, and three that Go does not have: `swap`, `replace` and
  `take`, which take a value out of a place and leave a valid one behind.
* Package variables that are written while the program starts, by their own values and by
  `init` functions, and are read only from the moment `main` runs.

The frees and the borrows are checked a second time, by two passes over MIR that do not
depend on the ownership checker, so that a mistake in one of them does not let an unsafe
program through.
How each rule is different from what Go does is listed in [Different from
Go](../differences-from-go.md).

The milestone was closed when the programs of milestones 3 and 4 ran with no leak under a
leak checker, and a suite of programs that the compiler must reject covered every way to
use a value after it was moved and every way to break the rule on borrows.

A `Log` is borrowed, lent for writing, moved and taken over, and its cleanup method is
called where each owner dies:

```go
package main

type Log struct {
	name  string
	lines []string
}

// The compiler calls cleanup where the owner of a Log dies.
func (l inout Log) cleanup() {
	println("closing", l.name, "with", len(l.lines), "lines")
}

// A parameter without a mode borrows: the caller keeps its Log.
func count(l Log) int { return len(l.lines) }

// An inout parameter is lent for writing, and the call says so with &.
func note(l inout Log, text string) { l.lines = append(l.lines, text) }

// A sink parameter takes the value over: the Log dies in here.
func archive(l sink Log) { println("archived", l.name) }

func main() {
	a := Log{name: "a"}
	note(&a, "first")
	note(&a, "second")
	last := &a.lines[1] // a borrow of the element: nothing is copied
	println(count(a), last)
	b := a // a move: `a` cannot be used from here on
	archive(b)
	c := Log{name: "c"}
	println("done with", c.name)
}
```

```
$ cb run owners.cb
2 second
archived a
closing a with 2 lines
done with c
closing c with 0 lines
```

In Go, `kept := names` leaves two names for one slice. In comeback it moves the slice:

```go
package main

func main() {
	names := []string{"ada", "grace"}
	kept := names
	println(len(names), len(kept))
}
```

```
$ cb build moved.cb
error[E0703]: `names` is used after it was moved
  at moved.cb:6:14
  |
5 |     kept := names
  |             ~~~~~ `names` is moved here
6 |     println(len(names), len(kept))
  |                 ^^^^^ `names` holds no value here
  |
note: a slice is a move type: each value has one owner, and a value that is moved is no longer where it was
help: to keep `names`, move a copy of it: `clone(names)`
help: use `names` before it is moved, or read the value afterwards from where it went

cb: found 1 error; run `cb explain E0703` to read more about it
```

## Step 5a: Growing slices and lending places

Step 5a completed the rules on what is lent and how. Among them:

* A slice that a method may grow is declared `inout var`, as in
  `func (s inout var Stack) Push(v int)`: it is lent the variable that owns the slice,
  never a part of one. A plain `inout` slice is a window, whose elements can be written
  and whose length is fixed.
* `&` lends a place and never a copy of one, so `&float64(c)` is an error, with a fix.
* A place can be lent as an interface value, with no copy and no allocation:
  `var w Writer = &files[0]`.
* What a call was lent stays as it is while the rest of the call is computed.

A stack that is grown through `inout var`, a part of it that is lent as a window with
`&s[2:]`, and a copy that is asked for by name:

```go
package main

type Stack []int

// inout var lends the variable that owns the slice, so the method may grow it.
func (s inout var Stack) Push(v int) { s = append(s, v) }

// A window over a part of the slice: its elements can be written, its length is fixed.
func double(w inout Stack) {
	for i := range w {
		w[i] *= 2
	}
}

func main() {
	var s Stack
	defer println("a deferred call runs when main returns")
	for i := 1; i <= 4; i++ {
		s.Push(i * i)
	}
	double(&s[2:])
	other := clone(s) // a deep copy is asked for by name
	other[0] = 100
	println(s[0], s[1], s[2], s[3], other[0])
}
```

```
$ cb run stack.cb
1 4 18 32 100
a deferred call runs when main returns
```

## Step 5b: Packages and imports

With step 5b a program stopped being a file. A file `cb.mod` at its root names the module
(`cb mod init example.com/app` writes it), a package is every `.cb` file of one directory,
and its import path is the module path followed by the directory:

```
app/
  cb.mod          module example.com/app
  main.cb         package main, imports "example.com/app/store"
  store/
    store.cb      package store
```

`cb build` and `cb run` take a directory as well as a file, and build the package there with
every package it imports. A name that starts with an upper case letter is exported: names
of the package, fields and methods alike. An import is plain, grouped, given a name of its
own, or blank; there is no dot import, so a name of another package is always written with
its package, and an import that a file does not use is an error. `internal` packages and
the order of initialization are those of Go. The methods of a type are declared in its
package. Two import paths that differ only by upper and lower case, or by the Unicode form
of a letter, are an error on every system.

The packages of other modules come with milestone 14.

## Step 5c: Editor basics

Step 5c brought `cb check`, which runs every check of `cb build` and stops before
generating code, a TextMate grammar and a tree-sitter grammar, and the first release of the
extension for Visual Studio Code. From this step on, a change of syntax changes the
grammars too, and their tests fail until it does. See [Editors](../editors.md).

## Step 5d: WebAssembly in a first form

Step 5d brought `cb build --target=wasm32-wasip1`, which builds a WebAssembly module for
WASI preview 1, for the language as it was then. See [WebAssembly](../webassembly.md).

Previous: [Milestone 4, Errors, optionals and sum types](04-errors-optionals-sum-types.md).
Next: [Milestone 6, Unsafe](06-unsafe.md).
