# comeback

comeback is a programming language with Go's syntax and concurrency model, memory safety
checked at compile time, and no garbage collector. Its command is `cb` and its source files
end in `.cb`.

The project is at the very beginning. This repository holds the Stage 0 compiler, written in
Go, which will later be translated to comeback and compile itself. Versions are 0.x and carry
no compatibility promises.

comeback is an independent project. It is not affiliated with, sponsored by, or endorsed by
Go or Google.

## Status

What works today is the core of the language that comeback shares with Go:

```go
package main

type Counter struct {
	counts map[string]int
	total  int
}

// An inout receiver is the value the method was called on.
func (c inout Counter) Add(word string) {
	c.counts[word]++
	c.total++
}

func main() {
	c := Counter{counts: map[string]int{}}
	for _, w := range []string{"to", "be", "or", "not", "to", "be"} {
		c.Add(w)
	}
	for word, n := range c.counts {
		println(word, n)
	}
	println("words:", c.total)
}
```

```
$ cb run count.cb
to 2
be 2
or 1
not 1
words: 6
```

A value that may be missing and a call that may fail are types, and the compiler does not
let a program forget either. There is no `nil`:

```go
package main

type User struct {
	name  string
	email string? // a string, or nothing
}

type NotFound struct{ name string }

func (e NotFound) Error() string { return "no user named " + e.name }

// A User, or an error. Reading a map yields an optional, because the key may be
// missing, and the `or` block says what happens then.
func find(users map[string]User, name string) User ! error {
	return users[name] or { return NotFound{name} }
}

// A Reply is one of these two types and nothing else.
type Reply interface {
	Address | Silent
}

type Address struct{ email string }
type Silent struct{ name string }

// `or return` passes the error of find on to the caller.
func reply(users map[string]User, name string) Reply ! error {
	u := find(users, name) or return
	if email := u.email {
		return Address{email}
	}
	return Silent{u.name}
}

func main() {
	users := map[string]User{"ada": {"Ada", "ada@example.com"}, "grace": {"Grace", none}}
	for _, name := range []string{"ada", "grace", "linus"} {
		r := reply(users, name) or {
			println(name+":", err.Error())
			continue
		}
		// The switch has to name every member of Reply.
		switch v := r.(type) {
		case Address:
			println(name+":", "write to", v.email)
		case Silent:
			println(name+":", v.name, "left no address")
		}
	}
}
```

```
$ cb run reply.cb
ada: write to ada@example.com
grace: Grace left no address
linus: no user named linus
```

Memory is managed without a garbage collector, and the compiler checks that it is safe.
Every value has one owner and is freed where its owner dies. A function says in its
signature what it does with a value it is given, and the call shows it:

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

A program that would use memory after it was freed does not compile. In Go this one
prints a stale value, and in C it reads storage that is gone:

```go
package main

func main() {
	nums := []int{1, 2, 3}
	first := &nums[0]
	nums = append(nums, 4)
	println(first)
}
```

```
$ cb build grown.cb
error[E0810]: `nums` is changed while `first` borrows from it
  at grown.cb:6:2
  |
5 |     first := &nums[0]
  |              ~~~~~~~~ `first` borrows `nums` here
6 |     nums = append(nums, 4)
  |     ^^^^^^^^^^^^^^^^^^^^^^ `nums` is changed here
7 |     println(first)
  |             ~~~~~ `first` is used here, after that
  |
note: while a borrow is in use, what it borrows from may be read, and may not be changed, moved or freed: the borrow would be left with storage that is gone, or that holds another value
help: use `first` for the last time before this: a borrow ends where it is last used
help: or borrow again after the change

cb: found 1 error; run `cb explain E0810` to read more about it
```

What the compiler cannot check is written in an `unsafe` block, and only there. This
stack keeps its strings in memory from the allocator of C; the blocks are inside its
methods, each with a comment that says why it is right, and `main` writes none:

```go
package main

import (
	"c"
	"unsafe"
)

extern func malloc(n c.size_t) unsafe.Pointer
extern func free(p sink unsafe.Pointer)

// Names is a stack of strings in memory from C. Whoever uses it writes no block.
type Names struct {
	data unsafe.Ptr[string]
	len  int
	cap  int
}

func NewNames(cap int) Names {
	var slot unsafe.Ptr[string]
	unsafe {
		// malloc is given the size of cap strings, and its result is checked.
		p := unsafe.Ptr[string](malloc(c.size_t(cap) * c.size_t(unsafe.Sizeof(*slot))))
		if p == unsafe.Null {
			panic("out of memory")
		}
		return Names{data: p, len: 0, cap: cap}
	}
}

// Push takes the string over, or hands it back when the stack is full.
func (s inout Names) Push(name sink string) string? {
	if s.len == s.cap {
		return name
	}
	unsafe {
		// len < cap: the slot is inside the storage, and holds no value yet.
		unsafe.Write(unsafe.Add(s.data, s.len), name)
	}
	s.len++
	return none
}

func (s inout Names) Pop() string? {
	if s.len == 0 {
		return none
	}
	s.len--
	unsafe {
		// The slot held a string, and nothing reads it again before a Push.
		return unsafe.Read(unsafe.Add(s.data, s.len))
	}
}

// The compiler calls cleanup where the owner of a Names dies.
func (s inout Names) cleanup() {
	for s.len > 0 {
		_ = s.Pop()
	}
	unsafe {
		// Every string was taken out, and malloc returned data.
		free(unsafe.Pointer(s.data))
	}
}

func main() {
	s := NewNames(2)
	for _, name := range []string{"ada", "grace", "linus"} {
		if back := s.Push(name + "!") {
			println("no room for", back)
		}
	}
	if top := s.Pop() {
		println("popped", top)
	}
}
```

```
$ cb run names.cb
no room for linus!
popped grace!
```

Outside a block the same operations are errors, each with the fix:

```go
package main

import "unsafe"

func main() {
	x := 41
	p := unsafe.Addr(&x)
	*p += 1
	println(x)
}
```

```
$ cb build raw.cb
error[E1003]: `*p` reaches through a raw pointer, which only an `unsafe` block may do
  at raw.cb:8:2
  |
8 |     *p += 1
  |     ^^ `p` is an `unsafe.Ptr[int]`: the compiler cannot check what it points at
  |
note: the compiler does not know what is behind a raw pointer: that the storage is still there, that it holds a value of the type, and that nothing else is using it is for the program to get right. An `unsafe` block marks where it does
help: put the statement in an `unsafe` block
  |
8 |     unsafe { *p += 1 }
  |     ++++++++         +

cb: found 1 error; run `cb explain E1003` to read more about it
```

A closed enum is a type whose only values are the members declared with it. A number
that the program learns when it runs becomes a member through a conversion that may
find none, and a `switch` names every member or carries a `default`:

```go
package main

// Opcode is the first byte of a message. Its members are its only values.
type Opcode enum uint8 {
	Query = 'Q'
	Sync  = 'S'
	Close = 'X'
}

// name ends in a switch that names every member, so nothing follows it.
func name(op Opcode) string {
	switch op {
	case Query:
		return "query"
	case Sync:
		return "sync"
	case Close:
		return "close"
	}
}

func main() {
	for _, b := range []byte("QS?X") {
		// A byte known only when the program runs may be no member: the conversion
		// yields an optional.
		op := Opcode(b) or {
			println("no opcode:", b)
			continue
		}
		println(name(op))
	}
}
```

```
$ cb run opcodes.cb
query
sync
no opcode: 63
close
```

So a member that is added later shows every place that has to deal with it:

```go
package main

type Opcode enum uint8 {
	Query = 'Q'
	Sync  = 'S'
	Close = 'X'
	Parse = 'P'
}

func main() {
	op := Sync
	switch op {
	case Query:
		println("query")
	case Sync:
		println("sync")
	case Close:
		println("close")
	}
}
```

```
$ cb build added.cb
error[E1204]: this `switch` does not name every member of `Opcode`
  at added.cb:12:9
   |
 3 | type Opcode enum uint8 {
   |      ~~~~~~ the members of `Opcode` are declared here
  ...
12 |     switch op {
   |            ^^ no case for `Parse`
   |
note: a `switch` on a closed enum has a case for every member, or a `default`; that is how the compiler shows every place a new member has to be dealt with
help: add the missing case
   |
19 |     case Parse:
   |     +++++++++++

cb: found 1 error; run `cb explain E1204` to read more about it
```

In the language so far:

* Booleans, every sized integer, `float32` and `float64`, strings, arrays, slices, maps and
  structs, with embedding and promoted fields and methods.
* Constants, typed and untyped, with `iota`; package variables, set in the order their
  values need; `init` functions.
* Functions with several results, named results and variadic parameters; methods; function
  values, function literals that capture variables, method values, and `defer`.
* Parameter and receiver modes: without a mode a value is borrowed for reading, `inout`
  lends it for writing and the call writes `&x`, `sink` takes it over. A slice that the
  function may grow is declared `inout var`, as in `func (s inout var Stack) Push(v int)`.
* Owners and moves: assigning, returning or giving away a slice, a map or anything that
  holds one moves it, and `clone` makes a deep copy. `*T` is a pointer that owns what it
  points to, made with `new`.
* Borrows and windows: `u := &users[3]` and `w := s[2:4]` refer to a value where it is,
  and `for i, v := range &s` lends each element in place of copying it.
  `var w Writer = &files[0]` lends a place as an interface value, with no copy and no
  allocation; `var w Writer = &found or { return }` lends what an optional, a map entry
  or a union holds.
* Cleanup methods: `func (f inout File) cleanup()` runs where the owner of a value dies,
  before its fields are freed. Such a type has no zero value, and its values are moved,
  never copied, also where it is a number or a string. Only the package that declares it
  makes its values: no other package converts to or from it, gives it a constant,
  computes it with an operator or builds it with `make` or a literal (a struct with an
  exported field excepted), so nobody makes a handle out of a number. Comparing stays.
  No constant has such a type, and a cleanup method leaves its receiver's value as it is:
  it lends it to nothing, and calls on it no method, that could replace it.
* `if`, the three forms of `for`, `range` over an integer, a slice, an array, a string and a
  map, `switch` with `fallthrough`, labels with `break` and `continue`.
* Optionals: `T?` is a `T` or nothing, written `none`. Results: `T ! E` is a `T` or an error
  of type `E`, `! E` is success or an error, `(A, B) ! E` several values or an error.
* `or` to handle both: `x := f() or return` passes the error or the absence on to the
  caller, `or { ... }` handles it in place with the error named `err`, and
  `if v := opt { ... } else { ... }` tests for a value.
* `&x or { ... }` as a statement only looks at `x`: the block runs where there is no value,
  sees the error where it is, and `x` keeps it. `if _ := x { ... }` only asks, also as
  `if _ := v.(T)` and `if _ := m[k]`, and takes nothing.
* Interfaces with methods and embedding, `error` and `any`, type assertions and type
  switches; an interface method listed as `inout` may change the value it is called on,
  and one listed as `sink`, such as `sink Close() ! error`, consumes it: the call is the
  last use of the interface value.
  Closed unions: an interface that lists types with `|` is a value that holds exactly one
  of them.
* Closed enums: `type State enum { Idle; Running; Stopped }` counts its members from
  zero, and `type Opcode enum uint8 { Query = 'Q' }` says what a member is stored as and
  gives it a value, with `iota` as in a `const` block. A member with no value counts on
  from the one above it (`Low = 1; High` makes `High` 2), and a line named `_` leaves
  its value out, so `enum { _ = iota; Low; High }` has no zero. The members are constants
  of the type, and no other value of it exists: a constant that is no member is an error
  wherever it meets the type, `Opcode(b)` of a value known when the program runs yields
  `Opcode?`, and the operators that compute (`+`, `|`, `<<`, `++` and the rest) are
  errors, since their result could be no member. The six comparisons stay, and so do
  methods, the key of a map and `int(s)`, the number of a member. The zero value is the
  member with the value 0, and a type without such a member has none. Go's form, a
  defined integer type with a `const` block, stays open and keeps its meaning: it is
  the one for flags that combine.
* `unsafe`: raw pointers (`unsafe.Ptr[T]` and `unsafe.Pointer`), made with `unsafe.Addr`
  and moved with `unsafe.Add`; `unsafe.Read` and `unsafe.Write`, which take a value out
  of raw storage and put one in; `unsafe.Slice`, a window over raw storage;
  `unsafe.Sizeof`, `unsafe.Alignof` and `unsafe.Offsetof`. A block `unsafe { ... }`
  allows six operations and switches off no check: reaching through a raw pointer,
  `unsafe.Read`, `unsafe.Write`, `unsafe.Slice`, a call of a function declared
  `unsafe func`, a call of a function of C, and an atomic operation. A block that holds
  none of them is an error.
* Functions of C: `extern func write(fd c.int, p unsafe.Ptr[byte], n c.size_t) c.ssize_t`
  declares one, package `c` has the types of C with the widths of the target
  (`c.int`, `c.long`, `c.size_t`, `c.uintptr_t` and the rest), and `c.Errno()` reads
  the error number. `[]c.char` converts to and from a string on every target.
* `unsafe.Cell[T]`, the one place a value may be changed through a borrow that only
  reads, and the atomic operations on it or on any raw pointer (`unsafe.AtomicLoad`,
  `AtomicStore`, `AtomicSwap`, `AtomicCompareAndSwap`, `AtomicAdd`, `AtomicAnd`,
  `AtomicOr`): what a counter or a lock is made of. A type that holds a cell is never
  copied.
* Panics that unwind: every function that a panic leaves runs its deferred calls and frees
  what it owns, cleanup methods included, so a recovered panic leaves nothing behind.
  `recover` stops one. A panic that nothing recovers ends the program with its value and a
  stack trace on standard error, and the exit status 2.
* The package `runtime`, with the interface `runtime.Error` that the value of a run time
  panic implements, such as an index out of range.
* Files for one platform: `conn_linux.cb`, `conn_arm64.cb`, or a line `//cb:build` above
  the package clause, with the rules and the names of Go.
* Directives: a comment `//cb:name` right above a declaration tells the compiler
  something about it. The one directive for a declaration so far is `//cb:nopreempt`, for a
  function that the scheduler must not interrupt; an unknown or misplaced directive is an
  error.
* The builtins `len`, `cap`, `append`, `copy`, `delete`, `clear`, `make`, `new`, `min`,
  `max`, `print`, `println`, `panic` and `recover`, and four that Go does not have: `clone`,
  and `swap`, `replace` and `take`, which take a value out of a place and leave a valid one
  behind.

Where comeback already differs from Go:

* There is no `nil`. A value that may be missing has the type `T?`, and it cannot be used
  as a `T` before the program has said what happens without it. An interface value always
  holds a value.
* A function returns its values or an error, never both, and an error cannot be ignored:
  a call whose result may be an error is handled with `or`, or discarded in writing with
  `_ = f()`. `func main() ! error` ends the program with the error it returns.
* Go's two value forms yield an optional instead: `m[k]`, `delete(m, k)` and `x.(T)`.
* A type switch over a closed union must name every member or carry a `default`, and so
  must a `switch` on a closed enum. One that names every member ends its function when
  each of its cases does, so no `return` is written after it.
* A method that changes its receiver declares it `inout` where Go takes a pointer. An
  `inout` slice is a window: its elements can be written and its length is fixed, since
  the caller may have lent a part, as in `&buf[4:]`. Go's `func (s *Stack) Push(v int)` on
  `type Stack []int`, which grows the slice, is `func (s inout var Stack) Push(v int)`:
  `inout var` is lent the variable that owns the slice, never a part of one. A borrow of
  such a place, as `row := &grid[i]`, stands for the place and is lent on with `&row`,
  and a function that takes `inout []T` may be used where one that takes
  `inout var []T` is asked for, never the other way round.
* A method on a function type that calls its receiver declares it `inout` too: calling
  a function may change what it captured. Go's
  `func (f HandlerFunc) Serve(code int) { f(code) }` is
  `func (f inout HandlerFunc) Serve(code int) { f(code) }`, and an interface lists the
  method as `inout Serve(code int)`.
* There is no garbage collector and no pointer that shares. `b := a` moves a slice or a
  map, and `a` cannot be used afterwards; `&x` borrows, for as long as the borrow is used,
  and while it is, what it borrows from cannot be changed, moved or freed. `&` lends a
  place and never a copy of one: `&float64(c)` is an error, whose message offers to lend
  `c` itself or a variable that holds the converted value, and so is `Kelvin(c).Warm()`
  for a method that changes its receiver.
* A slice passed to a function is lent for the call: the function may read it and pass it
  on, and may not return it or keep it. It returns a slice of its own instead, such as
  `clone(s)`. A parameter declared `sink` takes the slice over.
* A function literal that is only called, or passed to a function, borrows the variables
  it uses. One that is stored or returned owns what it captured: values of copy types are
  copied into it, so it does not share a counter with the function that made it. A
  program that Go would run differently for that reason is an error, not a surprise: a
  variable used again after a literal changed its copy, a kept literal that copies an
  `inout` parameter, a kept method value of a method that changes its receiver.
* A package variable is written while the program starts, by its own value and by `init`
  functions, and is read only from the moment `main` runs.
* A program can be several packages. A file `cb.mod` at its root names the module
  (`cb mod init example.com/app` writes it), a package is every `.cb` file of one
  directory, and its import path is the module path followed by the directory. A name
  that starts with an upper case letter is exported: names of the package, fields and
  methods alike. An import is plain, grouped, given a name of its own, or blank; there is
  no dot import, so a name of another package is always written with its package, and an
  import that a file does not use is an error. `internal` packages and the order of
  initialization are those of Go. The methods of a type are declared in its package. Two
  import paths that differ only by upper and lower case, or by the Unicode form of a
  letter (`ü` as one code point or as `u` and a mark), are an error on every system, and
  a path is written as its directories are named, code point for code point.
* A deferred call holds what it was given until it runs: a value it was lent cannot be
  changed in between. The deferred calls run the last one first, each to its end, and the
  checker follows that order. A deferred function literal reaches the variables, the
  borrows and the windows it names where they are, so the function goes on using them, as
  in Go; so does a literal that a variable held, and an argument written with `&`.
* `recover()` yields an `any?`, which is none when there is nothing to recover:
  `r := recover() or { return }`. It yields a panic only in the function that a `defer`
  statement names, a literal or not, and `defer recover()` is an error.
* A function that defers a call which can recover gives its results names, since it returns
  what they hold after a recovery. The deferred literal may assign them. A result whose type
  has no zero value, such as a pointer or a `T ! error`, has to be given a value there, and
  the compiler checks that it is. `(err (! error))` names the result of a function that
  returns nothing but an error, with the type in parentheses; it starts as success.
  `defer func() { &err or { log(err.Error()) } }()` looks at that error where it is, and the
  caller still gets it.
* A panic that would leave a cleanup method is a fatal error, which nothing recovers: a
  value that could not be cleaned up is never taken for one that was. The report also shows
  the panic that was on its way when the cleanup began, if there was one.
* A map keeps its entries in the order they were inserted, and a loop over a map may assign,
  delete and insert.
* Every integer operation has one defined result: arithmetic wraps, a shift by the width of
  the type or more gives 0 or -1, and a float that does not fit an integer type converts to
  the nearest value that does.
* Operands are computed strictly from left to right, and what a call was lent stays as it
  is while the rest of the call is computed: in `st.Show(push(&st))` the argument would
  change the receiver, which is an error with the fix of a statement before the call.
* `s[a:b]` is a window with no spare capacity, and `p = append(p, v)` must name the same
  place on both sides.
* A variable that is only ever written counts as unused.

Not there yet: a standard library and the packages of other modules, generics, goroutines
and channels, and views, which let a function return a window or a borrow of what it was
given. Until views arrive a
function returns values it owns. Smaller limits of this version: a deferred `clear`,
`delete`, `copy` or `swap` has to be wrapped in a function literal, and a function of C
takes no struct by value, has no `...` parameters and is not declared `extern blocking`
yet. `print` and `println` write no member of a closed enum, whose name `fmt` will
write: `println(int(s))` writes its number.
Whatever the compiler does not handle yet is reported with a diagnostic code of its own
(`E0199`) that says what to write meanwhile, so a limit of the compiler is never mistaken
for a mistake in the program.

Commands:

* `cb build file.cb` compiles a program to an executable, and `cb build directory` the
  package of a directory with every package it imports; without an argument it builds the
  current directory. `-o` names the executable, `-O` optimizes, `--emit-ll` keeps the LLVM
  IR and `--emit-mir` writes the compiler's middle representation.
  `--target=wasm32-wasip1` builds a WebAssembly module instead (see WebAssembly, below).
  On Linux a program has debug line information, so a debugger and a profiler show the
  lines of the source; `strip` removes it.
* `cb run file.cb [arguments]` compiles a program and runs it; a directory works here too.
* `cb check file.cb` runs every check of `cb build` and stops before generating code: it
  writes no file and needs no clang, and reports exactly what `cb build` would, also as
  JSON with `--diagnostics=json`. A package that is not `package main` is checked as a
  library, which `cb build` would refuse as not a program. It is what an editor runs on
  save.
* `cb mod init path` writes the `cb.mod` of a new program.
* `cb explain [code]` explains a diagnostic code, or lists them all.
* `cb version`

The other subcommands answer `not implemented yet`.

## Diagnostics

The compiler's messages are meant to teach. Each one says what is wrong, shows where,
explains the rule, and offers a fix when there is one:

```
error[E0201]: undefined name `prinln`
  at hello.cb:4:2
  |
4 |     prinln("Hello, World!")
  |     ^^^^^^ nothing with this name is declared
  |
help: a builtin with a similar name exists
  |
4 |     println("Hello, World!")
  |         +

cb: found 1 error; run `cb explain E0201` to read more about it
```

`--diagnostics=json` prints the same diagnostics as one JSON object a line, for editors
and other tools. Each place in it also gives the size and the SHA-256 of the file as cb
read it, so that a tool maps the place, and applies a fix, only on that very text. The messages are tested like behavior: `tests/fail` holds a program for
every diagnostic code together with the exact text the compiler must print, and every fix
the compiler offers is applied and compiled by the test suite.

## Building

Requirements:

* Go 1.27 or later
* [just](https://github.com/casey/just)
* clang from LLVM 22 or 23, to compile comeback programs and to run the golden suite

cb looks for a program named `clang` on the path. Set the environment variable `CB_CLANG`
to use another one. Apple's clang is not supported, because its version numbers are not
LLVM's.

```
just build        # builds _OUT/cb
just check        # formatting, static checks, unit tests and the golden suite
just compat       # the programs that are also Go programs must print the same in Go
just sanitize     # the golden programs again, under AddressSanitizer and its leak checker
just panics       # every check of those programs made to fail in turn, under the same checker
just wasi         # the programs that must run, built for WebAssembly and run under Node
just editors      # the grammars and the VS Code extension (see Editors, below)
just proof        # the model of the ownership rules in Lean, and its proofs
just proof-oracle # cb's ownership checker compared with that model, over the test programs
just              # lists every recipe
```

The two `proof` recipes need Lean, through [elan](https://github.com/leanprover/elan), and
skip with a message without it; nothing else does. See [proof/README.md](proof/README.md).

### WebAssembly

`cb build --target=wasm32-wasip1` builds a WebAssembly module for WASI preview 1, named
as the executable with `.wasm` added. Any WASI runtime runs it, such as wasmtime or Node
(under Node 22, pass `--no-turbo-fast-api-calls`: its WASI can crash a module that has
grown its memory, in the middle of a call to print):

```
$ cb build --target=wasm32-wasip1 count.cb
$ wasmtime count.wasm
```

Besides clang, a module needs three parts of LLVM and WASI that are packaged on their own:

| Part | Arch Linux | Debian and Ubuntu | macOS (Homebrew) |
| --- | --- | --- | --- |
| wasm-ld, the linker | `lld` | `lld-22` | `lld` |
| the compiler runtime for wasm32 | `wasi-compiler-rt` | `libclang-rt-22-dev-wasm32` | `wasi-runtimes` |
| wasi-libc, the C library of WASI | `wasi-libc` | `wasi-libc` | `wasi-libc` |

On Debian and Ubuntu, the version in a package's name is that of clang. cb finds wasi-libc
where these packages install it; set `CB_WASI_SYSROOT` to use another, such as the sysroot
of a release of wasi-sdk. When a part is missing, cb says which one and how to install it.

This is a first form of the target, for the language as it is today. A pointer takes 4
bytes, while `int` and `uint` stay 64 bits. A value, and one allocation, may take 1 GiB at
most: a larger type is a compile error, and a larger allocation ends the program with
`out of memory`. The stack takes the first 8 MiB of memory, and memory grows to 2 GiB at
most. A frame of 64 KiB or more that does not fit ends with the stack overflow message, as
natively; runaway recursion in smaller frames ends in a trap of the runtime, where natively
it ends in a signal. A function declared `extern` is one of wasi-libc, and the types of
package `c` have the widths of that target: `c.long` and `c.size_t` take 32 bits. Nothing
unwinds on WebAssembly yet: a panic prints its value and its position and ends the program,
no deferred call runs, and `recover` never gets one. That, goroutines, and the page that
runs programs in a browser come later.

## Editors

The editor support lives in `editors/`, and a change of syntax changes it too: its tests
fail until the grammars read the new syntax.

* `editors/vscode`: the extension for Visual Studio Code. It highlights comeback, checks
  the package of a file with `cb check` when the file is opened and saved, and shows every
  diagnostic with its related places, its notes and its help, the compiler's fixes as
  Quick Fixes, and the explanation of a code. It runs the `cb` on the `PATH`, or the one
  the user setting `comeback.cbPath` names. `just vsix` packages it as
  `_OUT/comeback-0.1.0.vsix`, which `code --install-extension` installs.
* `editors/textmate`: the TextMate grammar, which VS Code uses and other editors read.
* `editors/tree-sitter`: the tree-sitter grammar with its queries, for Neovim, Helix,
  Zed and other editors built on tree-sitter. The parser generated from it is published
  in [comeback-lang/tree-sitter-comeback](https://github.com/comeback-lang/tree-sitter-comeback).

Both grammars are held to the compiler. On every program of the tests that is valid
comeback, each gives every token the class that comeback's own lexer and parser give it
(`tools/cbtokens` prints them), every keyword and operator of the language among them,
and the tree-sitter parser reads the program without an error. A program counts as valid
when its only mistakes are forms the compiler does not compile yet (E0199): the grammars
read those too. The builtin `clone` is held apart: every call the checker resolves to it,
and no other name, gets its own color.

TextMate reads a line by patterns, not by a parse, so a few spellings that the formatter
never writes are colored by a guess: a general comment between an operand and the `&`
after it, or between a name and its mode (`a /* m */ & b`, `b /* c */ inout Buf`), and a
logical not followed by a space (`f(! ok)`), which is colored as the `!` of a result. `just editors` runs these tests and the extension's. It needs a C compiler, Node,
the development packages of the extension, installed with `npm ci --ignore-scripts` in
`editors/vscode`, and a display for VS Code (`xvfb-run -a just editors` where there is
none); it downloads the pinned tree-sitter tool and a VS Code for the test, each checked
against its hash.

## Layout

| Path | Contents |
| --- | --- |
| `cmd/cb` | the `cb` command |
| `internal/` | the compiler's packages |
| `internal/host` | the only package that talks to the operating system |
| `internal/diag` | diagnostics: their structure, text and JSON forms, and the explanations behind `cb explain` |
| `internal/syntax` | lexer, parser and syntax tree |
| `internal/constant`, `internal/types` | exact constant values, and the table of types |
| `internal/check` | the checker: names, types, constants, statements |
| `internal/mir` | the middle representation: a control flow graph over places, with its verifier and the two passes that check the frees and the borrows a second time |
| `internal/lower` | the checked tree to MIR |
| `internal/own` | the ownership checker: moves and initialization, then borrows and the aliasing rule |
| `internal/drop` | drop elaboration: the frees, cleanup calls and drop flags where owners die |
| `internal/emit`, `internal/llvmir` | MIR to LLVM IR |
| `internal/rtir` | what a program needs at run time (printing, strings, slices, maps), in LLVM IR |
| `runtime/` | the package `runtime`, in comeback: the values and the report of a panic, and the unwinding; cb holds it and compiles it with every program |
| `internal/target` | the targets cb builds for: this machine, and wasm32 with WASI |
| `internal/build` | the driver: source file to LLVM IR to executable, through clang |
| `doc/spec/grammar.ebnf` | the grammar; the tests keep it in step with the lexer and the parser |
| `tools/cbvet` | the analyzer that keeps Stage 0 inside Convertible Go |
| `tools/cbtokens` | what the compiler reads each token as, for the tests of the grammars |
| `editors/` | the TextMate and tree-sitter grammars and the VS Code extension |
| `proof/` | the model of the ownership rules in Lean 4, the proof that its checker is sound, and `cbmodel`, which CI runs beside `cb` |
| `tests/` | the golden harness, with programs that must run (`run/`), programs the compiler must reject (`fail/`), programs with their expected MIR (`mir/`) and libraries that only `cb check` takes (`check/`) |

## Contributing

Contributions are welcome and are reviewed before they are merged. Changes to the language
itself start as an issue. Every commit must be signed off under the Developer Certificate
of Origin. [CONTRIBUTING.md](CONTRIBUTING.md) explains how to build, test and submit a
change.

## Acknowledgements

comeback is new, but little in it comes from nowhere. These are the projects we learned
from, and the one the language is built on.

* **Go**: the baseline. comeback keeps Go's syntax, its goroutines and channels, `defer`,
  `panic` and `recover`, the format of its doc comments, and its opinionated simplicity.
  Its lexical grammar ([doc/spec/grammar.ebnf](doc/spec/grammar.ebnf)) follows the Go
  specification, reused under the Creative Commons Attribution 4.0 license.
* **Rust**: the proof that a systems language can be memory safe and fast without a
  garbage collector. comeback takes its ownership and moves, safety checked at compile
  time, panics that clean up as they unwind, the `# Errors` and `# Panics` sections of its
  documentation, and the bar its compiler messages set.
* **Hylo**: mutable value semantics, the parameter conventions behind `inout` and `sink`,
  and references that are never stored. They are why comeback carries safety in a few
  keywords instead of lifetime annotations.
* **Swift**: `inout` itself, with `&` at the call site to mark a mutation, and exclusive
  access to whatever is being mutated.
* **LLVM**: the back end. `cb` runs every safety check in its own front end, then hands
  LLVM IR to clang, and LLVM optimizes the program and generates code for every target.
* **Lean**: the proof. The core of comeback's ownership rules, for sequential safe code, is
  modeled in Lean 4 and proven sound there: code the model's checker accepts never uses a
  value that was moved out or never given, never uses a borrow after what it borrows was
  written, moved or went out of scope, and never copies a value that has a single owner.
  The compiler is tested against that model in CI on every change ([proof/](proof/README.md)).

Single ideas also came from Inko, Vale, Pony, Koka, Zig and V. From all of them comeback
borrows ideas and keywords, not code; should code ever be ported from one of them, its
license and notices will come with it. None of these projects is affiliated with comeback
or endorses it.

### How the code is written

A fair amount of comeback's current code is written with the help of AI. We say so openly,
to avoid any misunderstandings. The concept, the language design and the architecture of
the compiler come from the human mind of comeback's creator, who rules on every decision of
the specification. AI helps implement them.

No code enters the repository unless a person wrote it or, where AI wrote it, a person has
read every line of it, can explain and justify it, and approved it after careful review.
The same rule binds every contributor: see [AI assistance](CONTRIBUTING.md#ai-assistance).

## License

BSD 3-Clause. See [LICENSE](LICENSE).
