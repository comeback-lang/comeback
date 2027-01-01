# Milestone 4: Errors, optionals and sum types

The fourth milestone made absence and failure into types. comeback has no `nil`: a value
that may be missing is an optional, and a call that may fail returns a result, and the
compiler does not let a program forget either. Plain interfaces arrived here too, since
these forms are built on them.

What it brought:

* Optionals: `T?` is a `T` or nothing, written `none`. Results: `T ! E` is a `T` or an error
  of type `E`, `! E` is success or an error, `(A, B) ! E` several values or an error.
* `or` to handle both: `x := f() or return` passes the error or the absence on to the
  caller, `or { ... }` handles it in place with the error named `err`, and
  `if v := opt { ... } else { ... }` tests for a value.
* An error that is ignored is a compile error. A call whose result may be an error is
  handled with `or`, or discarded in writing with `_ = f()`, and `func main() ! error` ends
  the program with the error it returns.
* Go's two value forms yield an optional instead: `m[k]`, `delete(m, k)` and `x.(T)`.
* Interfaces with methods and embedding, `error` and `any`, type assertions and type
  switches. An interface value always holds a value.
* A struct may embed an interface, and has its methods: `type Counted struct { Conn; n int }`
  declares only the methods that do something else, and those that `Conn` lists with `sink`.
  The field is named after the interface and always holds a value, so there is no panic for
  one that was forgotten.
* Closed unions: an interface that lists types with `|` is a value that holds exactly one
  of them, and a type switch over it names every member or carries a `default`. One that
  names every member ends its function when each of its cases does, so no `return` is
  written after it.

The milestone was closed when every form of the specification's sections on errors,
optionals and sum types had a program that runs and a program that the compiler rejects.

A user that may have no address, a lookup that may fail, and a reply that is one of two
types and nothing else:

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

An error that nothing looks at does not compile. The message gives both ways out:

```go
package main

type Full struct{}

func (Full) Error() string { return "the disk is full" }

func save(name string) ! error {
	if len(name) > 8 {
		return Full{}
	}
	return
}

func main() {
	save("report.txt")
	println("saved")
}
```

```
$ cb build ignored.cb
error[E0504]: the error of `save("report.txt")` is ignored
  at ignored.cb:15:2
   |
 7 | func save(name string) ! error {
   |                          ~~~~~ `save` is declared with this error type
  ...
15 |     save("report.txt")
   |     ^^^^^^^^^^^^^^^^^^ this call can fail with an `error`, and nothing looks at it
   |
note: an error is handled, passed on to the caller, or discarded in writing; it is never dropped without a trace
help: to handle it here, write `save("report.txt") or { ... }`; inside the block the error is named `err`
help: to discard the error on purpose, assign the result to `_`
   |
15 |     _ = save("report.txt")
   |     +++

cb: found 1 error; run `cb explain E0504` to read more about it
```

Previous: [Milestone 3, Core Go subset](03-core-go-subset.md). Next: [Milestone 5,
Ownership](05-ownership.md).
