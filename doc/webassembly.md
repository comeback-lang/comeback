# WebAssembly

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
it is reported with a trace. `--stack-size` does not hold for this target. A function of C is one of wasi-libc, whose headers are
imported as elsewhere, or stands in a file of C in the folder of a package. The types of package `c` have the widths of that target: `c.long` and `c.size_t` take 32 bits. Nothing
unwinds on WebAssembly yet: a panic prints its value and its position and ends the program,
no deferred call runs, and `recover` never gets one. A `go` statement is a compile error for
this target. Unwinding, goroutines, and the page that runs programs in a browser come later.

The target was built as [step 5d](milestones/05-ownership.md#step-5d-webassembly-in-a-first-form).
