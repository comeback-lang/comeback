# Milestone 6: Unsafe

The sixth milestone gave the language a way to do what the compiler cannot check, and a
single place to do it in. The runtime, the allocator and every binding to C are made of such
code, so it is needed early; and it is kept apart, so that a reader always knows where to
look. What the compiler cannot check is written in an `unsafe` block, and only there.

What it brought:

* Raw pointers, `unsafe.Ptr[T]` and `unsafe.Pointer`, made with `unsafe.Addr` and moved
  with `unsafe.Add`; `unsafe.Read` and `unsafe.Write`, which take a value out of raw
  storage and put one in; `unsafe.Slice`, a window over raw storage; `unsafe.Sizeof`,
  `unsafe.Alignof` and `unsafe.Offsetof`.
* The block `unsafe { ... }`, which allows seven operations and switches off no check:
  reaching through a raw pointer, `unsafe.Read`, `unsafe.Write`, `unsafe.Slice`, a call of
  a function declared `unsafe func`, a call of a function of C, a conversion from or to
  the address of one (`c.Func`), and an atomic operation. A block that holds none of them
  is an error.
* Functions of C: `extern func write(fd c.int, p unsafe.Ptr[byte], n c.size_t) c.ssize_t`
  declares one, package `c` has the types of C with the widths of the target (`c.int`,
  `c.long`, `c.size_t`, `c.uintptr_t` and the rest), and `c.Errno()` reads the error
  number. `[]c.char` converts to and from a string on every target.
* `unsafe.Cell[T]`, the one place where a value may be changed through a borrow that only
  reads, and the atomic operations on it or on any raw pointer (`unsafe.AtomicLoad`,
  `AtomicStore`, `AtomicSwap`, `AtomicCompareAndSwap`, `AtomicAdd`, `AtomicAnd`,
  `AtomicOr`): what a counter or a lock is made of. A type that holds a cell is never
  copied.
* Directives: a comment `//cb:name` right above a declaration tells the compiler something
  about it. The packages that come with cb mark a function with `//cb:nopreempt` where the
  scheduler must not interrupt it; a directive that is unknown, misplaced or not for a
  program is an error.
* Interface methods listed as `sink`, such as `sink Close() ! error`, which consume the
  value they are called on: the call is the last use of the interface value.

The milestone was closed when a growable vector and a linked list written with raw pointers
ran clean under a memory error detector, and a program wrote to standard output through the
`write` of the C library.

This stack keeps its strings in memory from the allocator of C. The blocks are inside its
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

## Step 6a: Closed enums

A closed enum is a type whose only values are the members declared with it.
`type State enum { Idle; Running; Stopped }` counts its members from zero, and
`type Opcode enum uint8 { Query = 'Q' }` says what a member is stored as and gives it a
value, with `iota` as in a `const` block. A member with no value counts on from the one
above it (`Low = 1; High` makes `High` 2), and a line named `_` leaves its value out, so
`enum { _ = iota; Low; High }` has no zero.

The members are constants of the type, and no other value of it exists: a constant that is
no member is an error wherever it meets the type, `Opcode(b)` of a value known only when the
program runs yields `Opcode?`, and the operators that compute (`+`, `|`, `<<`, `++` and the
rest) are errors, since their result could be no member. The six comparisons stay, and so
do methods, the key of a map and `int(s)`, the number of a member. The zero value is the
member with the value 0, and a type without such a member has none. Go's form, a defined
integer type with a `const` block, stays open and keeps its meaning: it is the one for
flags that combine.

A `switch` on a closed enum names every member or carries a `default`:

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

`print` and `println` do not write the name of a member, which `fmt` will write once the
standard library exists: `println(int(s))` writes its number.

Previous: [Milestone 5, Ownership](05-ownership.md). Next: [Milestone 7, Panics and
recover](07-panics-and-recover.md).
