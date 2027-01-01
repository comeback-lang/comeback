# Contributing to comeback

Thank you for wanting to help. comeback welcomes contributions from the community: bug
reports, fixes, tests, clearer diagnostics, documentation and, once discussed, new features.
Every change is reviewed before it is merged, and the maintainer may ask for changes or
decline a contribution that does not fit the direction of the language.

## Before you start

* A security bug, above all a program that compiles and still breaks memory safety, is
  reported privately and never in a public issue. [SECURITY.md](SECURITY.md) explains how.
* A bug fix, a missing test or a clearer message can go straight to a pull request. An issue
  first is welcome but not required.
* Anything that changes the language itself (its syntax, its semantics, the ownership rules)
  starts as an issue. The design of comeback is decided by its designer: a change is proposed,
  discussed and ruled on before any code is written for it.
* Memory safety is the one rule that is never traded away. A proposal that weakens it will
  not be accepted, however convenient it would be.
* The module has no dependencies outside the Go standard library. A change that would add
  one needs to be discussed in an issue first.

## Building and testing

The requirements and the recipes are described under Building in the [README](README.md).
Before you open a pull request, run:

```
just check
```

It runs what CI runs, in the same order: the gofmt check, `go vet` and the Convertible Go
analyzer, the unit tests, the two passes that prove memory safety, each asked without the
other (`just nets`), and the golden suite. If your change touches generated code or what
a program needs at run time, run `just sanitize` as well, and `just panics` if it touches
what is freed or where a panic goes, and `just race` if it touches how goroutines run or
what they share. If it touches behavior that
comeback shares with Go, run `just compat`. If it touches the syntax, update the grammars in
`editors/` and run `just editors`: their tests fail until they read the new syntax. If it
touches the ownership checker, MIR or its JSON form, run `just proof-oracle`, which needs
Lean: see [proof/README.md](proof/README.md).

comeback is built with `just`. Please do not add a Makefile.

## Where things are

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
| `internal/debug`, `internal/wire` | `cb debug`: a session of LLDB in a terminal, or between an editor and `lldb-dap` |
| `lldb/` | what LLDB is told of comeback, in Python: how values are shown, goroutines as threads, and the stops at panics; cb holds it |
| `doc/spec/grammar.ebnf` | the grammar; the tests keep it in step with the lexer and the parser |
| `doc/milestones/`, `doc/*.md` | the documentation: what each milestone brought, the differences from Go, debugging, the editors and WebAssembly; the tests run every program it shows |
| `tools/cbvet` | the analyzer that keeps Stage 0 inside Convertible Go |
| `tools/bench`, `bench/` | small programs and what they need in instructions, memory and size: `just bench` |
| `tools/cbtokens` | what the compiler reads each token as, for the tests of the grammars |
| `editors/` | the TextMate and tree-sitter grammars, the extensions for VS Code and Zed, and the setups of other editors |
| `proof/` | the model of the ownership rules in Lean 4, the proof that its checker is sound, and `cbmodel`, which CI runs beside `cb` |
| `tests/` | the golden harness, with programs that must run (`run/`), programs the compiler must reject (`fail/`), programs with their expected MIR (`mir/`), sessions of the debugger (`debug/`) and libraries that only `cb check` takes (`check/`) |

A change that the documentation describes changes the documentation too. Every program
shown in the README and in `doc/` is followed by what cb does with it, and `just golden`
holds the compiler to that, word for word.

## Diagnostics are part of every feature

comeback's compiler messages are meant to be as clear and helpful as Rust's. A change that
adds or changes a compile time error is not finished until its message:

* says what is wrong;
* shows exactly where, on the source line, under the right span;
* explains why the rule exists;
* offers a fix, when one exists.

Every diagnostic code has a program in `tests/fail` and, next to it, an `.err` file with the
exact text the compiler must print. The suite applies every fix the compiler offers and
compiles the result, so a suggested fix has to work. A new code also needs its explanation
for `cb explain`, in `internal/diag`.

## Stage 0 stays inside Convertible Go

The Stage 0 compiler will be translated into comeback, so that comeback can compile itself.
Its source therefore stays inside the subset of Go that the translation handles, called
Convertible Go. The analyzer in `tools/cbvet` enforces it, `just vet` runs it, and code that
it rejects is not merged.

## AI assistance

You may use AI tools to help you write a contribution. You remain its author all the same:
you must understand every line you submit, be able to explain it, and answer questions about
it in review, and your sign off certifies the Developer Certificate of Origin for it as for
any other code. A contribution that its author cannot explain is not merged.

Say in the description of your pull request which tools you used and for what, for example:
"The tests were drafted with an AI assistant, then reviewed and edited by hand."

## Sign your work

comeback does not ask contributors to sign a license agreement or to assign their copyright.
You keep the copyright in what you write, and you license it to everyone under the same BSD
3 Clause terms as the rest of the project.

To make that explicit, every commit must carry a sign off line, by which you certify the
Developer Certificate of Origin 1.1 quoted below (also at <https://developercertificate.org>):

```
Signed-off-by: Your Name <you@example.com>
```

Git adds the line for you when you commit with `-s`:

```
git commit -s
```

To add a missing sign off to every commit of your branch, rebase it with `--signoff` and
push it again:

```
git rebase --signoff main
git push --force-with-lease
```

Sign with your real name or the name you are publicly known by, and with an email address
that reaches you. The sign off must name the author of the commit exactly as Git records
it, which is what `git commit -s` writes when you commit your own work. Anonymous
contributions cannot be accepted, and a pull request that contains a commit without a
matching sign off cannot be merged.

CI checks every commit of a pull request. To run the same check before you push:

```
just signoff-check
```

It compares your branch with `origin/main`; pass another base if yours differs, for example
`just signoff-check upstream/main`.

This is the certificate you agree to by signing off:

```
Developer Certificate of Origin
Version 1.1

Copyright (C) 2004, 2006 The Linux Foundation and its contributors.

Everyone is permitted to copy and distribute verbatim copies of this
license document, but changing it is not allowed.


Developer's Certificate of Origin 1.1

By making a contribution to this project, I certify that:

(a) The contribution was created in whole or in part by me and I
    have the right to submit it under the open source license
    indicated in the file; or

(b) The contribution is based upon previous work that, to the best
    of my knowledge, is covered under an appropriate open source
    license and I have the right under that license to submit that
    work with modifications, whether created in whole or in part
    by me, under the same open source license (unless I am
    permitted to submit under a different license), as indicated
    in the file; or

(c) The contribution was provided directly to me by some other
    person who certified (a), (b) or (c) and I have not modified
    it.

(d) I understand and agree that this project and the contribution
    are public and that a record of the contribution (including all
    personal information I submit with it, including my sign-off) is
    maintained indefinitely and may be redistributed consistent with
    this project or the open source license(s) involved.
```

## License

By contributing to comeback, you agree that your contribution is licensed under the BSD 3
Clause License found in [LICENSE](LICENSE).
