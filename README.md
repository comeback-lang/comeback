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

What works today is the smallest program:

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

The compiler handles functions without parameters or results, calls between them, `init`
functions, string literals, and the builtins `println` and `print`, which write their
arguments to standard output. Every
other part of the language is reported as not supported yet, with a diagnostic code of its
own (`E0199`), so a limit of the compiler is never mistaken for a mistake in the program.

Commands:

* `cb build file.cb` compiles a program to an executable. `--emit-ll` keeps the LLVM IR.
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
| `internal/check` | the checker |
| `internal/codegen`, `internal/llvmir` | LLVM IR generation |
| `internal/build` | the driver: source file to LLVM IR to executable, through clang |
| `doc/spec/grammar.ebnf` | the grammar; the tests keep it in step with the lexer and the parser |
| `tools/cbvet` | the analyzer that keeps Stage 0 inside Convertible Go |
| `tests/` | the golden harness, with programs that must run (`run/`) and programs the compiler must reject (`fail/`) |

## License

BSD 3-Clause. See [LICENSE](LICENSE).
