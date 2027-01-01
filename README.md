# comeback

- [Website](https://cblang.dev) (Learn, Spec, Progress, ...)
- [Playground](https://cblang.run) (WASM compilers to run comeback scripts in your browser)

comeback is a programming language with Go's syntax and concurrency model, memory safety
checked at compile time, and no garbage collector. Its command is `cb` and its source files
end in `.cb`.

The project is at the very beginning. This repository holds the Stage 0 compiler, written in
Go, which will later be translated to comeback and compile itself. Versions are 0.x and carry
no compatibility promises.

comeback is an independent project. It is not affiliated with, sponsored by, or endorsed by
Go or Google.

## Why comeback

Rust has shown that a systems language can be memory safe and fast without a garbage
collector. comeback's aim is to give the same guarantees in a language that reads and feels
like Go. It is meant to have:

* Go's syntax as the baseline, departed from only where Go itself falls short.
* Memory safety checked at compile time, comparable to safe Rust, with no tracing garbage
  collector.
* Memory freed at a known point: no pauses for a collector, and no memory held until a
  collection cycle comes.
* Goroutines and channels as first class features, with no `async` and no function
  coloring.
* No `nil`: absence is a type.
* Errors as return values, without Go's `if err != nil` written over and over.
* Libraries of C through their own headers, with calls that cost what they cost in C, and
  static or dynamic linking chosen by a flag.
* A way over for Go code, through `cb convert`.

Its first domains are networking and database servers, where buffers are read without being
copied: there, that is a requirement and not an optimization.

To be honest about the trade: comeback's ownership model is stricter than Rust's, not just a
different spelling of it. A reference cannot be stored anywhere except in a view. That
keeps the language smaller and easier to learn, and it means that some programs are shaped
differently: arenas and handles in place of graphs of pointers, and loops that push each
value to a function in place of iterators that hold references.

## Principles

* **Go is the baseline.** comeback is different from Go only where safety or correctness
  asks for it, and each difference is listed in
  [Different from Go](doc/differences-from-go.md).
* **A handful of extra keywords.** Memory safety is carried by a few words, such as `inout`
  and `sink`, not by annotations on types. There is no lifetime syntax.
* **Safety by default, the cost in sight.** Sharing, and the cost that comes with it, such
  as a reference count, is spelled out in the type; `string` is the one exception.
* **No function coloring.** Any function can run in a goroutine.
* **The compiler teaches.** Every message says what is wrong, shows exactly where, explains
  the rule in the program's own terms, and offers a fix wherever there is one. The bar is
  the one that Rust's compiler set, and it is applied from the first milestone, not added
  later as polish.
* **Building runs no code.** Building, checking or documenting a program never runs code
  from it or from its dependencies: there are no build scripts, no execution at compile
  time and no compiler plugins.

comeback is not object oriented (it has no classes and no inheritance), and it is not a
collection of features: a feature of another language is taken only if it fits these
principles.

## A first look

Most of a comeback program reads as Go. A method that changes its receiver says so with
`inout`, where Go takes a pointer:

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

More programs, with what each milestone brought, are shown in
[doc/milestones](doc/milestones/).

## Status

The compiler is built in seventeen milestones; with the last one, comeback compiles itself.

| | Milestone | State |
| --- | --- | --- |
| 1 | [Skeleton](doc/milestones/01-skeleton.md) | done |
| 2 | [Hello World](doc/milestones/02-hello-world.md) | done |
| 3 | [Core Go subset](doc/milestones/03-core-go-subset.md) | done |
| 4 | [Errors, optionals and sum types](doc/milestones/04-errors-optionals-sum-types.md) | done |
| 5 | [Ownership](doc/milestones/05-ownership.md), with packages, editor basics and WebAssembly | done |
| 6 | [Unsafe](doc/milestones/06-unsafe.md), with closed enums | done |
| 7 | [Panics and recover](doc/milestones/07-panics-and-recover.md) | done |
| 8 | [Generics](doc/milestones/08-generics.md), with range over functions and iterators that borrow | done |
| 9 | [Views and sharing](doc/milestones/09-views-and-sharing.md), with arenas, logs and cursors | done |
| 10 | [Goroutines and channels](doc/milestones/10-goroutines.md), with `select`, locks and atomics | done |
| 11 | [C interoperability and stack protection](doc/milestones/11-c-interoperability.md), with functions that C calls and static programs | done |
| 12 | Netpoller and timers | |
| 13 | Standard library core | |
| 14 | Modules | |
| 15 | Small goroutines and the allocator | |
| 16 | `cb convert` | |
| 17 | Self hosting | |

Not there yet: a standard library, of which only the packages `iter`, `arena`, `sync` and
`sync/atomic` are here, the packages of other modules, timers and the network. Smaller limits
of this version: a `clear`, `delete`, `copy`, `pop` or `swap` that is deferred, or started
with `go`, has to be wrapped in a function literal. `print` and `println` write no member of
a closed enum, whose name `fmt` will write: `println(int(s))` writes its number.

Whatever the compiler does not handle yet is reported with a diagnostic code of its own
(`E0199`) that says what to write meanwhile, so a limit of the compiler is never mistaken
for a mistake in the program.

## Documentation

* [doc/milestones](doc/milestones/): what each milestone brought, with programs that run and
  messages that the compiler gives. The test suite runs every program shown there and in
  this README, and checks every message word for word.
* [Which word is written when](doc/modes.md): `inout`, `inout var`, `sink`, `from`, `&` and
  `mutating`, each with a program, and with what `cb` says where the word is missing.
* [Different from Go](doc/differences-from-go.md): every place where comeback is
  different from Go.
* [Debugging](doc/debugging.md), [Editors](doc/editors.md) and [WebAssembly](doc/webassembly.md).
* [doc/spec/grammar.ebnf](doc/spec/grammar.ebnf): the grammar.
* `cb explain`: the explanation of every diagnostic code.

## Using cb

* `cb build file.cb` compiles a program to an executable, and `cb build directory` the
  package of a directory with every package it imports; without an argument it builds the
  current directory. `-o` names the executable, `-O` optimizes, `--emit-ll` keeps the LLVM
  IR and `--emit-mir` writes the compiler's middle representation.
  `--target=wasm32-wasip1` builds a WebAssembly module instead (see
  [WebAssembly](doc/webassembly.md)). On Linux a program has debug information, so a debugger and a profiler show its
  lines and variables; `strip` removes it.
  `--link=static` builds a program for Linux that holds its C library, musl, and asks for no
  library of the machine; it needs musl (`musl-dev` on Debian). `--c-include` and `--c-lib`
  name further folders with headers and libraries of C.
* `cb run file.cb [arguments]` compiles a program and runs it; a directory works here too.
* `cb debug file.cb [arguments]` compiles a program and runs it under LLDB, which shows slices, maps
  and optionals as comeback writes them, has each goroutine in its list of threads, and stops
  where a panic is raised. Editors use it too. See [Debugging](doc/debugging.md).
* `cb check file.cb` runs every check of `cb build` and stops before generating code: it
  writes no file, needs clang only for a program that imports a header of C, and reports
  what `cb build` would, also as JSON with `--diagnostics=json`. A package that is not
  `package main` is checked as a library, which `cb build` would refuse as not a program. Its
  last line says how many of the errors `cb fix` can repair.
* `cb fix file.cb` checks a package in the same way and makes the changes that the errors
  offer. A change is made where it is the only help that a message gives; where there are
  several ways, or where the change would discard an error, copy data, vouch for an `unsafe`
  operation or take a name that is only similar, the choice is yours. `--show` prints the
  changes as a diff and writes nothing.
* `cb check --hints` says as well where a signature asks for more than its function needs: an
  `inout` parameter that is never written, `inout var` where `inout` would do, a type that is
  declared `mutating func` for no function that it holds. `cb fix --hints` changes the
  signature and the calls. What other packages can call is left alone unless you write
  `--hints=all`.
* `cb lsp` is the language server: an editor starts it, and shows the same messages while you
  write, with their fixes, who owns what, and where a value is given away or freed. See
  [Editors](doc/editors.md).
* `cb mod init path` writes the `cb.mod` of a new program.
* `cb explain [code]` explains a diagnostic code, or lists them all.
* `cb version`

The other subcommands answer `not implemented yet`.

Every build checks the whole program, and has clang compile only code it has not compiled
before: cb keeps the object files clang made, and takes one again when the LLVM IR, the
flags, cb and clang are the same. They are in the folder `comeback` of your cache directory (`~/.cache`
on Linux, `~/Library/Caches` on macOS), take 1 GiB at most, and can be deleted at any time.
The environment variable `CB_CACHE` names another folder for them by its full path, one in
which nobody else can write, and `CB_CACHE=off` keeps none.

A program with goroutines runs them on as many threads as it may use processors. Set the
environment variable `CB_PROCS` to run it on another number of threads. With `CB_SEED=n`, one
thread runs them in an order that the number `n` decides, the same in every run, so a mistake that
shows only in some orders can be looked for and repeated. A goroutine that is pinned to its thread
with `runtime.Pin`, or that is in a function of C for long, has another thread take its place for the rest:
`CB_THREADS` sets how many more there may be so, up to 10,000. Where all of them wait in C, the other
goroutines wait too until one comes back.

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
just check        # formatting, static checks, unit tests, the two nets and the golden suite
just nets         # the two passes that prove memory safety, each asked without the other
just compat       # the programs that are also Go programs must print the same in Go
just sanitize     # the golden programs again, under AddressSanitizer and its leak checker
just panics       # every check of those programs made to fail in turn, under the same checker
just race         # the programs with goroutines on several threads, under ThreadSanitizer as well
just stress 60    # the same programs again and again for so many seconds, without a sanitizer
just static       # the programs that must run, built as static programs with musl
just sqlite DIR   # a program with SQLite, linked with that of the system and built from its source
just wasi         # the programs that must run, built for WebAssembly and run under Node
just editors      # the grammars, and comeback in VS Code, Zed and Neovim (see doc/editors.md)
just debugger     # sessions of `cb debug` under LLDB
just proof        # the model of the ownership rules in Lean, and its proofs
just proof-oracle # cb's ownership checker compared with that model, over the test programs
just              # lists every recipe
```

The two `proof` recipes need Lean, through [elan](https://github.com/leanprover/elan), and
skip with a message without it, as `just debugger` does without LLDB; nothing else does. See [proof/README.md](proof/README.md).

How programs are built for WebAssembly is described in [WebAssembly](doc/webassembly.md),
and the editor support in [Editors](doc/editors.md).

## Contributing

Contributions are welcome and are reviewed before they are merged. Changes to the language
itself start as an issue. Every commit must be signed off under the Developer Certificate
of Origin. [CONTRIBUTING.md](CONTRIBUTING.md) explains how to build, test and submit a
change. It also describes how the source is laid out.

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
  The compiler is tested against that model in CI on every change. What the proof covers and
  what it takes as given, such as the marks on what a function literal captured, is listed in
  [proof/README.md](proof/README.md).

Single ideas also came from Inko, Vale, Pony, Koka, Zig and V. From all of them comeback
borrows ideas and keywords, not code; should code ever be ported from one of them, its
license and notices will come with it. None of these projects is affiliated with comeback
or endorses it.

### How the code is written

Most of comeback's current code is written with the help of AI. We say so openly, to avoid
any misunderstandings. The concept, the language design and the architecture of
the compiler come from the human mind of comeback's creator, who rules on every decision of
the specification. AI helps implement them.

Not every line that AI wrote has been read by a person yet: the review runs behind the code.
So the code is best judged by what anyone can run: the test suite, the two passes that check
memory safety apart from each other, the sanitizers, and the comparison with the Lean model,
within what its proof covers. All of them run in CI. A contributor has to understand every
line they submit, and be able to explain it: see
[AI assistance](CONTRIBUTING.md#ai-assistance).

## License

BSD 3-Clause. See [LICENSE](LICENSE).
