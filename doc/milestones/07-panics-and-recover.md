# Milestone 7: Panics and recover

Until the seventh milestone a panic printed its message and ended the program on the spot.
Since this milestone a panic unwinds: every function that it leaves runs its deferred calls
and frees what it owns, cleanup methods included, so a recovered panic leaves nothing
behind. The support for unwinding is written in comeback, in `unsafe` blocks.

What it brought:

* Panics that unwind through every frame they leave, running the deferred calls, the last
  one first, and freeing every owner.
* `recover`, which yields an `any?`: none when there is nothing to recover,
  `r := recover() or { return }`. It yields a panic only in the function that a `defer`
  statement names, a literal or not.
* Named results after a recovery. A function that defers a call which can recover gives its
  results names, since it returns what they hold after a recovery, and the deferred literal
  may assign them. A result whose type has no zero value, such as a pointer or a
  `T ! error`, has to be given a value there, and the compiler checks that it is.
  `(err (! error))` names the result of a function that returns nothing but an error, with
  the type in parentheses; it starts as success.
* Fatal errors, which nothing recovers. A panic that would leave a cleanup method is one: a
  value that could not be cleaned up is never taken for one that was. The report also shows
  the panic that was on its way when the cleanup began, if there was one.
* A panic that nothing recovers ends the program with its value and a stack trace on
  standard error, and the exit status 2. On Linux a program carries debug line information,
  so the trace, a debugger and a profiler show the lines of the source; `strip` removes it.
* The package `runtime`, with the interface `runtime.Error` that the value of a run time
  panic implements, such as an index out of range.
* Files for one platform: `conn_linux.cb`, `conn_arm64.cb`, or a line `//cb:build` above the
  package clause, with the rules and the names of Go.
* An error or an absence looked at where it is. `&x or { ... }` as a statement only looks at
  `x`: the block runs where there is no value, sees the error where it is, and `x` keeps it.
  `if _ := x { ... }` only asks, also as `if _ := v.(T)` and `if _ := m[k]`, and takes
  nothing.

The milestone was closed when a panic raised several frames deep ran every deferred call in
order and freed every owner, with the leak checker clean after the recovery; `recover`
yielded the value of the panic; a panic that nothing recovered ended the program with a
nonzero status and a stack trace; and a panic that escaped a cleanup method was fatal.

A panic three calls deep. Each frame runs its deferred call and cleans up its `Conn` as the
panic passes, and the function that recovers returns what its named result holds:

```go
package main

type Conn struct{ name string }

// The compiler calls cleanup where the owner of a Conn dies, also when a panic passes.
func (c inout Conn) cleanup() { println("closed", c.name) }

func open(names []string, depth int) int {
	c := Conn{name: names[depth]}
	defer println("leaving", c.name)
	if depth == len(names)-1 {
		panic("no room left")
	}
	return open(names, depth+1)
}

// A function that defers a call which can recover names its results: after a recovery
// it returns what they hold.
func tryOpen(names []string) (depth int) {
	defer func() {
		r := recover() or { return }
		if msg := r.(string) {
			println("recovered:", msg)
		}
		depth = -1
	}()
	return open(names, 0)
}

func main() {
	println("result:", tryOpen([]string{"db", "cache", "log"}))
}
```

```
$ cb run unwind.cb
leaving log
closed log
leaving cache
closed cache
leaving db
closed db
recovered: no room left
result: -1
```

Errors and absences can be looked at without taking them:

```go
package main

type Missing struct{ key string }

func (e Missing) Error() string { return "missing " + e.key }

func lookup(env map[string]string, key string) string ! error {
	return env[key] or { return Missing{key} }
}

func main() {
	env := map[string]string{"HOME": "/home/ada"}
	// `if _ := m[k]` only asks whether there is a value, and takes nothing.
	if _ := env["HOME"] {
		println("HOME is set")
	}
	shell := lookup(env, "SHELL")
	// `&shell or { ... }` looks at the error where it is, and `shell` keeps it.
	&shell or { println("looked at:", err.Error()) }
	s := shell or {
		println("handled:", err.Error())
		return
	}
	println(s)
}
```

```
$ cb run inplace.cb
HOME is set
looked at: missing SHELL
handled: missing SHELL
```

`recover` stops a panic only when a function that a `defer` statement names calls it, so
deferring `recover` itself is a mistake:

```go
package main

func main() {
	defer recover()
	panic("lost")
}
```

```
$ cb build norecover.cb
error[E1301]: `defer recover()` never stops a panic
  at norecover.cb:4:8
  |
4 |     defer recover()
  |     ~~~~~ `recover` stops a panic when a function that a `defer` statement names calls it
  |           ^^^^^^^^^ no deferred function calls `recover` here: it is the deferred call itself
  |
help: defer a function literal that calls it, which stops the panic and drops its value
  |
4 |     defer func() { recover() }()
  |           ++++++++           +++

cb: found 1 error; run `cb explain E1301` to read more about it
```

On WebAssembly nothing unwinds yet: a panic prints its value and its position and ends the
program, no deferred call runs, and `recover` never gets one.

## Beside it: the proof of the ownership rules

Beside milestone 7, the core of comeback's ownership rules, for sequential safe code, was
modeled in Lean 4 and proven sound there: code that the model's checker accepts never uses
a value that was moved out or never given, never uses a borrow after what it borrows was
written, moved or went out of scope, and never copies a value that has a single owner. The
compiler is tested against that model in CI on every change. See
[proof/README.md](../../proof/README.md).

Previous: [Milestone 6, Unsafe](06-unsafe.md).
