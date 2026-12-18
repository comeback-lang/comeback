# Milestone 2: Hello World

The second milestone took a program all the way from its source text to an executable, for
the smallest subset of the language that does something: `package main`, `func main`,
string literals and a call of a builtin that prints. Small as the subset was, its messages
were held from the start to the standard that the whole language is meant to meet.

What it brought:

* The lexer and the parser, and the first version of the grammar,
  [doc/spec/grammar.ebnf](../spec/grammar.ebnf), which the tests keep in step with them.
* Code generation: `cb build` writes LLVM IR and hands it to clang (`--emit-ll` keeps the
  IR), and `cb run` builds a program and runs it.
* Diagnostics with exact spans, rendered as text, or with `--diagnostics=json` as one JSON
  object a line, for editors and other tools. Each place in the JSON also gives the size
  and the SHA-256 of the file as cb read it, so that a tool maps the place, and applies a
  fix, only on that very text.
* `cb explain`, which explains a diagnostic code, or lists them all.
* A code of its own, `E0199`, for what the compiler does not handle yet. Its message says
  what to write meanwhile, so a limit of the compiler is never mistaken for a mistake in
  the program.

The milestone was closed when `cb run hello.cb` printed its greeting on every tier 1 target,
with both supported versions of LLVM.

```go
package main

func main() {
	println("Hello, World!")
}
```

```
$ cb run hello.cb
Hello, World!
```

The compiler's messages are meant to teach. Each one says what is wrong, shows where,
explains the rule, and offers a fix when there is one:

```go
package main

func main() {
	prinln("Hello, World!")
}
```

```
$ cb build typo.cb
error[E0201]: undefined name `prinln`
  at typo.cb:4:2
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

The messages are tested like behavior: `tests/fail` holds a program for every diagnostic
code, together with the exact text the compiler must print, and every fix the compiler
offers is applied and compiled by the test suite.

Previous: [Milestone 1, Skeleton](01-skeleton.md). Next: [Milestone 3, Core Go
subset](03-core-go-subset.md).
