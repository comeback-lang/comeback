# Benchmarks

Small programs, each written in comeback and in Go, and the numbers that the comeback ones need. They
hold what a change to the compiler, the runtime or the library costs the finished program: in
instructions, in memory and in size.

```sh
just bench                      # measure every program and compare with numbers.json
just bench treeslog maps        # some of them
just bench-update               # write the numbers of this machine down
just bench-go                   # beside the same programs in Go
```

`just bench` fails where a program got worse than its margin allows: 1 percent for instructions and
size, 3 percent for peak memory, and 15 percent for cycles, which depend on what else the machine does.
Times are shown and never judged. A number that is meant to change is written down with `just bench-update` in
the commit that changes it, and the commit says why. What is within its margin stays as it was kept, so
that small steps in one direction add up until they are seen.

`numbers.json` holds the numbers by system and architecture, with the version of clang that made the
programs. With another version the changes are shown and nothing is judged. Instructions and cycles are
counted by the processor, on Linux alone. Where it has no such counters, as in many virtual machines, a
dash is shown.

For the numbers that are kept, one goroutine runs at a time (`CB_PROCS=1`, `CB_SLICE=0`), so that the
scheduler does the same in every run. `just bench-go` runs both programs as they are.

| Programs | What they show |
| --- | --- |
| `callint`, `callopt`, `callpair`, `callres` | a call that returns an `int`, an `int?`, a struct of two `int`, an `int ! error` |
| `callvalue`, `callmethod` | the same result out of a function value, and out of a method of an interface |
| `callvalues` | a `...` parameter that is given numbers, strings, and values of several types |
| `fannkuch`, `mandelbrot`, `matmul`, `sieve` | loops, floating point numbers, slices |
| `matrices` | loops over a large struct that a function is lent, and that lends it to a method |
| `binarytrees`, `treeslog`, `treeshandles` | the same trees with a block for each node, in an `arena.Log`, and in an `arena.Arena` |
| `maps`, `strs` | maps and strings |
| `deferonly`, `deferliteral`, `paniconly` | a deferred call, a deferred literal that gives a value away, a panic that is recovered |
| `pingpong`, `buffered`, `contended`, `selects`, `workers`, `spawn`, `waiting` | goroutines, channels and `select` |
| `hello` | what the smallest program needs |

A new program is a folder with a `main.cb` and a `main.go` that print the same. It runs for less than two
seconds, and the optimizer must not be able to compute its result.
