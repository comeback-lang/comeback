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

In the language so far:

* Booleans, every sized integer, `float32` and `float64`, strings, arrays, slices, maps and
  structs, with embedding and promoted fields and methods.
* Constants, typed and untyped, with `iota`; package variables, set in the order their
  values need; `init` functions.
* Functions with several results, named results and variadic parameters; methods with a
  default receiver or an `inout` receiver.
* `if`, the three forms of `for`, `range` over an integer, a slice, an array, a string and a
  map, `switch` with `fallthrough`, labels with `break` and `continue`.
* Optionals: `T?` is a `T` or nothing, written `none`. Results: `T ! E` is a `T` or an error
  of type `E`, `! E` is success or an error, `(A, B) ! E` several values or an error.
* `or` to handle both: `x := f() or return` passes the error or the absence on to the
  caller, `or { ... }` handles it in place with the error named `err`, and
  `if v := opt { ... } else { ... }` tests for a value.
* Interfaces with methods and embedding, `error` and `any`, type assertions and type
  switches. Closed unions: an interface that lists types with `|` is a value that holds
  exactly one of them.
* The builtins `len`, `cap`, `append`, `copy`, `delete`, `clear`, `make`, `min`, `max`,
  `print`, `println` and `panic`.

Where comeback already differs from Go:

* There is no `nil`. A value that may be missing has the type `T?`, and it cannot be used
  as a `T` before the program has said what happens without it. An interface value always
  holds a value.
* A function returns its values or an error, never both, and an error cannot be ignored:
  a call whose result may be an error is handled with `or`, or discarded in writing with
  `_ = f()`. `func main() ! error` ends the program with the error it returns.
* Go's two value forms yield an optional instead: `m[k]`, `delete(m, k)` and `x.(T)`.
* A type switch over a closed union must name every member or carry a `default`.
* A method that changes its receiver declares it `inout` where Go takes a pointer.
* A slice passed to a function is lent for the call: the function may read it and pass it
  on, and may not return it or keep it. It returns a slice of its own instead, such as
  `append([]int{}, s...)`.
* A map keeps its entries in the order they were inserted, and a loop over a map may assign,
  delete and insert.
* Every integer operation has one defined result: arithmetic wraps, a shift by the width of
  the type or more gives 0 or -1, and a float that does not fit an integer type converts to
  the nearest value that does.
* Operands are computed strictly from left to right.
* `s[a:b]` is a window with no spare capacity, and `p = append(p, v)` must name the same
  place on both sides.
* A variable that is only ever written counts as unused.

Not there yet: packages and imports, pointers, function values and closures, generics,
goroutines and channels, and the ownership checks that will make the language memory safe
without a garbage collector. Until those checks exist, some forms wait for them: a variable
of a type without a zero value (a result, an interface, a union) is given its value where it
is declared, a parameter of an interface type is read only, `m[k]` reads values of copy
types, and only methods with a default receiver count toward an interface. Memory is not
freed yet, and a panic prints its message with the position and ends the program. Whatever
the compiler does not handle yet is reported with a diagnostic code of its own (`E0199`)
that says what to write meanwhile, so a limit of the compiler is never mistaken for a
mistake in the program.

Commands:

* `cb build file.cb` compiles a program to an executable. `-o` names it, `-O` optimizes,
  `--emit-ll` keeps the LLVM IR and `--emit-mir` writes the compiler's middle representation.
* `cb run file.cb [arguments]` compiles a program and runs it.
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

`--diagnostics=json` prints the same information as one JSON object a line, for editors
and other tools. The messages are tested like behavior: `tests/fail` holds a program for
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
just sanitize     # the golden programs again, built with AddressSanitizer
just              # lists every recipe
```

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
| `internal/mir` | the middle representation: a control flow graph over places, with its verifier |
| `internal/lower` | the checked tree to MIR |
| `internal/emit`, `internal/llvmir` | MIR to LLVM IR |
| `internal/rtir` | what a program needs at run time (printing, strings, slices, maps, panics), in LLVM IR |
| `internal/build` | the driver: source file to LLVM IR to executable, through clang |
| `doc/spec/grammar.ebnf` | the grammar; the tests keep it in step with the lexer and the parser |
| `tools/cbvet` | the analyzer that keeps Stage 0 inside Convertible Go |
| `tests/` | the golden harness, with programs that must run (`run/`), programs the compiler must reject (`fail/`) and programs with their expected MIR (`mir/`) |

## License

BSD 3-Clause. See [LICENSE](LICENSE).
