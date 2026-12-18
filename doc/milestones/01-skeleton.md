# Milestone 1: Skeleton

The first milestone built the frame in which every later one stands. No program could be
compiled yet: what was built is what the compiler is built, tested and kept honest with.

What it brought:

* The `cb` command, with every subcommand of the toolchain named. `cb version` worked from
  the start; a subcommand that is not built yet still answers `not implemented yet`.
* The `justfile`, through which the project is built, tested and checked. `just` alone
  lists every recipe.
* The golden harness in `tests/`. A program that must run is kept with the exact output it
  must print, and a program that the compiler must reject is kept with the exact text of
  the messages it must get.
* The Convertible Go analyzer in `tools/cbvet`. The Stage 0 compiler is written in Go and
  will be translated to comeback, so that comeback can compile itself; the analyzer keeps
  its source inside the subset of Go that the translation handles, and code that it
  rejects is not merged.
* The range of LLVM versions that cb is tested against, 22 and 23.

The milestone was closed when `cb version` ran, the harness ran an empty suite, and the
analyzer passed on the compiler's own source, all in CI.

Next: [Milestone 2, Hello World](02-hello-world.md).
