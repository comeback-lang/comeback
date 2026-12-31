# Milestone 11: C interoperability and stack protection

The eleventh milestone lets a program use a library of C as it is. `import sql "sqlite3.h"`
reads the header, and its functions, types and constants are there under the name `sql`: no
declarations are copied by hand, no tool writes bindings beforehand, and no special comment
holds C code. C can call functions of the program too, and wait in them.

The compiler asks clang what a header says, for the target that the program is built for. So
the layout of a struct, the value of a macro and the way in which a struct is handed over are
those that C has there, and none of them is guessed.

A call of a function of C stands in an `unsafe` block, since nobody can check what the
function does with a pointer. What can be checked is checked all the same: the types of the
arguments, a declaration that says something else than the header or the C file, a function
that is called before the package variables it reads have their values, and the end of the
stack.

What it brought:

* `import sql "sqlite3.h"`: a header as a package. Functions, structs, enums, constants, and
  the types that a `typedef` names.
* `//cb:link sqlite3`, the library that the program is linked with, and `//cb:symbol name`,
  the name that a function has in C.
* Files of C in the folder of a package, which are compiled with it.
* Structs by value and `...` in functions of C.
* `extern func` with a body: a function that C calls, and `c.Func[...]`, the type of its
  address.
* `extern blocking func`: a function of C that may wait for long, beside which the other
  goroutines go on.
* `runtime.Pin` and `runtime.Unpin`, which keep a goroutine on its thread.
* `c.NewText` and `c.String`, for texts that end in a zero byte.
* `--link=static`: a program for Linux that asks for no library of the machine.
* A guard at the end of every stack on which C runs, on every system.

## A header is a package

```go
package main

import (
	"c"
	"unsafe"

	//cb:link m
	math "math.h"
	std "stdlib.h"
)

func main() {
	unsafe {
		println(float64(math.hypot(3, 4)), math.M_PI)
		d := std.div(17, 5)
		println(int(d.quot), int(d.rem))
	}

	text := c.NewText("2026 and more") or { return }
	var rest unsafe.Ptr[c.char]
	unsafe {
		n := std.strtol(text.Ptr(), unsafe.Addr(&rest), 10)
		println(int(n), c.String(rest) or { "" })
	}
}
```

```
$ cb run numbers.cb
5 3.141592653589793
3 2
2026  and more
```

A header is looked for in the folder of the package and among those of the system, and
`--c-include` names one more folder. `div` returns a struct by value, whose fields have the names of the
header. `math.M_PI` is a macro, and a constant here.

The types of C are types of their own: a `c.int` is no `int`, and what a function returns is
converted where it is used. A pointer is an `unsafe.Ptr[T]`, and a struct whose fields a
header keeps to itself can only be pointed to. So can a type that a header has as another name
for `void`, as in `typedef void CURL;`, and a pointer to one is not taken for a pointer to another.

In a packed struct a number may lie at any address, where a pointer to it could not be used.
Such a field has a type with two methods: `h.length.Get()` reads the number, and
`h.length.Set(n)` writes it.

A string of comeback is bytes with a length, while C reads up to a zero byte. The compiler
knows both, and says what to write:

```go
package main

import (
	"c"
	"unsafe"
)

extern func puts(text unsafe.Ptr[c.char]) c.int

func main() {
	name := "world"
	unsafe { puts(name) }
}
```

```
$ cb build wrong.cb
error[E0402]: `name` is of type `string`, but parameter `text` of `puts` is `unsafe.Ptr[c.char]`
  at wrong.cb:12:16
   |
 8 | extern func puts(text unsafe.Ptr[c.char]) c.int
   |                  ~~~~ parameter `text` of `puts` is declared here
  ...
12 |     unsafe { puts(name) }
   |                   ^^^^ expected `unsafe.Ptr[c.char]`, found `string`
   |
note: a string of comeback is bytes with a length, and C reads up to a byte that is 0
help: `text := c.NewText(name) or { ... }` makes a copy that ends in a zero byte, and `text.Ptr()` is its address
help: a C function that takes a length beside the pointer, as `write` does, can read the bytes of a string where they are: `unsafe.StringData(s)` and `len(s)`

cb: found 1 error; run `cb explain E0402` to read more about it
```

`c.NewText` returns a value that owns the copy, and frees it when its owner is done with it.
A text with a zero byte in the middle is an error, since C would see only a part of it.

## C calls a function of the program

`qsort` asks for a function that compares two elements. An `extern func` with a body is one
that C can call:

```go
package main

import (
	"c"
	"unsafe"

	std "stdlib.h"
)

type Person struct {
	name string
	born int
}

// byYear is called by qsort, with the addresses of two people.
extern func byYear(a unsafe.Pointer, b unsafe.Pointer) c.int {
	unsafe {
		x, y := unsafe.Ptr[Person](a), unsafe.Ptr[Person](b)
		return c.int(x.born - y.born)
	}
}

func main() {
	people := []Person{{name: "Grace", born: 1906}, {name: "Ada", born: 1815}, {name: "Barbara", born: 1939}}
	unsafe {
		std.qsort(unsafe.SliceData(&people), c.size_t(len(people)), c.size_t(unsafe.Sizeof(people[0])), byYear)
	}
	for _, p := range people {
		println(p.name, p.born)
	}
}
```

```
$ cb run people.cb
Ada 1815
Grace 1906
Barbara 1939
```

The body is comeback, with everything that belongs to it: it may use slices and maps, call
other functions, wait for a channel and take a lock. Meanwhile its goroutine stays on its
thread, since that is what the function of C expects behind the call. A function literal is no
such function, because it holds what it captured beside its code; a library that calls back
hands on a pointer for that.

A panic cannot go through a function of C, which would never let go of what it holds. So
a panic that nothing recovers ends the program right there, and the trace goes on behind the
function of C:

```go
package main

import (
	"c"
	"unsafe"

	std "stdlib.h"
)

var names = []string{"zero", "one", "two"}

extern func byName(a unsafe.Pointer, b unsafe.Pointer) c.int {
	unsafe {
		x, y := names[int(*unsafe.Ptr[c.int](a))], names[int(*unsafe.Ptr[c.int](b))]
		if x < y {
			return -1
		}
	}
	return 1
}

func main() {
	numbers := []c.int{2, 3}
	unsafe {
		std.qsort(unsafe.SliceData(&numbers), c.size_t(len(numbers)), c.size_t(unsafe.Sizeof(numbers[0])), byName)
	}
	println(int(numbers[0]))
}
```

```
$ cb run index.cb
fatal error: a panic left `main.byName`, which a function of C had called
panic: runtime error: index out of range [3] with length 3
  at index.cb:14:52, in main.byName
  called from index.cb:25:3, in main.main (through a function of C)
note: no panic goes through a function of C; `main.byName` can recover it in a deferred call, and return what C takes for a failure
```

Where a function of C may be told of a failure, a deferred call recovers the panic and returns
what C takes for one. If C expects a number in `errno` beside it, `c.SetErrno(n)` sets that number.

C gives a function of the program a copy of every argument. Where it gives something away for good,
as to a function that ends what it is handed, the parameter has a type with a `cleanup` method and is
written with `sink`: `extern func forget(h sink Handle)`. The function owns the value then, and the
method runs where the value dies.

A header may declare that a function never returns, with `_Noreturn` or an attribute, and it
may say so of the function behind a pointer, wherever that stands: a parameter, a field, an
element of an array, or what a function gives back. C has no code behind such a call. So where
a function of the program is written for that declaration, or is given there by its name, and
returns all the same, the program ends with a report. For a pointer it shows where C was given it.

C has the function at an address of its own there, and at another one where it is given for any
other pointer. As a `c.Func` they are one function for the program: the two compare as equal, and
a map finds an entry by either of them. C sees two, and so does a program that converts them to
an `unsafe.Pointer` and compares those.

`cb` has to see the name of the function where it is given, and the place that the header speaks of. It
does not know a function that comes there in a variable, as the result of a call, out of an `or`,
by way of a number, or among elements that `copy` copies. Nor does it know that a variable leads to such a
place of C, what a place is that is found by counting from the address of another one or by converting
an address, what a function of C asks for that is called under another type, what the member of a union
is, what only a C file says of a pointer, or one whose type of function comeback does not have. And of a
function of the program that C calls through a pointer, it knows neither what C gives it nor what it
returns to C.
A function that is given in one of these ways has to end with a `panic`, or with a call that never
returns.

What C gives back is what it had: `o.step = o.fail` gives C the function with the report in it for `step`
as well, though `step` may return. Name the function there: `o.step = tell`.

A library may call such a function in ways that no program could stand: on a thread of its
own, in a handler of a signal, or before `main` has begun. The program ends with a message
then, before the function has read anything.

## Files of C in a package

A package may have files of C beside its `.cb` files. They are compiled with it, for the same
target, and nothing has to be said about them:

```
shapes/
    shapes.cb
    area.c
    area.h
```

The header is imported by `shapes.cb`, or its functions are declared there with `extern func`.
Either way each declaration is compared with what `area.c` defines, down to the bytes of a
struct. Where the two differ, the program is not built, and the message shows both places. In C
nothing looks for such a mistake between two files.

Building a program never runs code of a package. A header or a file of C that would read
another file of the machine or hand options to the linker is refused, and so is one that holds
assembly, unless whoever builds the program allows it with `--c-asm`.

## While C waits

A goroutine that waits for a channel takes no thread. One that waits in a function of C does,
and it takes the place of the others that want to compute. `extern blocking func` says that a
function may wait for long, so another thread takes its place at once:

```go
package main

import (
	"c"
	"sync"
	"sync/atomic"
)

extern blocking func usleep(microseconds c.uint) c.int

func main() {
	wg, done := shared(sync.WaitGroup{}), shared(atomic.Int64{})
	for range 100 {
		wg.Go(func() {
			unsafe { usleep(100000) }
			done.Add(1)
		})
	}
	wg.Wait()
	println(done.Load())
}
```

```
$ cb run sleepers.cb
100
```

The hundred calls wait side by side, and the program is done after a tenth of a second on any
number of processors. Without the word it takes longer: a call that holds a thread up is
noticed after about twenty milliseconds. A short function needs no such word, and is then
called as in C.

A header does not say which of its functions wait. A program that knows it of one declares the
function once more, with the word, and the compiler compares the declaration with the header.

Some libraries keep something for each thread: a graphics context, a locale, the last error.
`runtime.Pin()` keeps a goroutine on its thread until `runtime.Unpin()` was called as often.
What C changes in such a thread stays there, and no other goroutine runs on it meanwhile.
`c.Errno()` needs none of that. It is the number that the last call of the goroutine has left,
whatever ran on the thread meanwhile.

## The end of the stack

A function of comeback looks whether there is room on the stack before it takes any. A
function of C does not. So the memory behind a stack on which C runs is closed: a function of C
that goes too deep is stopped there, and the program ends with a message that names the goroutine
and the way to the call, in place of writing over what another goroutine has.

A program without C needs no such guards, and has none. In one with C, every stack has its guard
from the start on Linux 6.13 and later, where guards cost next to nothing. On older systems and on
macOS there can be only so many of them, while a program may have hundreds of thousands of
goroutines. There a stack gets its guard right before C runs on it for the first time, and a
goroutine that never calls C goes without.

A handler of a signal that a library installs runs on the stack of whatever goroutine is
there, unless it has a stack of its own. So a library installs its handlers with `SA_ONSTACK`, and gives
them a stack with `sigaltstack`, as Go asks for too. Without that, a handler has the room that is
left on the stack of the goroutine, and on an older Linux or on macOS nothing may stop it at the end.

Such a handler may call a function of the program. It finds the goroutine wherever that one is, also
in the middle of a `go` statement or with a lock in its hands. So the function writes an atomic
number, or something as small, and does not start a goroutine or wait for a channel or a lock.

## One file for Linux

`cb build --link=static` builds a program that holds its C library, musl, and everything else
that it needs. It runs on any Linux with that processor, also in an empty container. The
libraries that it uses have to be there in a form for musl, or their source is a part of a
package.

The tests of the compiler do both with [one program](../../tests/sqlite/main.cb) that keeps
people in a database of SQLite: `just sqlite FOLDER` builds it with the library of the system,
and as one file that holds SQLite, compiled from its own source. The program prepares statements,
binds values and reads rows, SQLite calls it for each row of a query, and one of the functions
that its SQL uses is written in comeback.

## Not there yet

* Macros with parameters and variables of C are not taken from a header. The message says how a small
  function in a file of C gives the program what it needs.
* Bit fields can be handed on in their struct, and not be read by name.
* `cb doc` will say which packages hold C.
* On WebAssembly a program calls wasi-libc and its own files of C, and has no goroutines yet.
* Timers and the network come with the next milestone. Until then a goroutine that waits for a
  file or a connection does so in a function of C.

Previous: [Milestone 10, Goroutines and channels](10-goroutines.md).
