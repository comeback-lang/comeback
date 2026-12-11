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

What works today:

* `cb version`
* the test harness and the checks that keep the Stage 0 source convertible to comeback

Every other subcommand answers `not implemented yet`.

## Building

Requirements:

* Go 1.27 or later
* [just](https://github.com/casey/just)

Compiling comeback programs will also need clang from LLVM 22 or 23. Nothing uses it yet.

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
| `tools/cbvet` | the analyzer that keeps Stage 0 inside Convertible Go |
| `tests/` | the golden harness, with programs that must run (`run/`) and programs the compiler must reject (`fail/`) |

## License

BSD 3-Clause. See [LICENSE](LICENSE).
