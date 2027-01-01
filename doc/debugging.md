# Debugging

`cb debug` builds a program and runs it under [LLDB](https://lldb.llvm.org), the debugger of
LLVM, which is told how comeback lays out its values and its goroutines. An editor does the
same with `cb debug --dap`: see [In an editor](#in-an-editor).

LLDB of LLVM 20 or a later one has to be installed. `cb` takes the one that lies beside clang,
and where there is none a program named `lldb` on the path. The environment variable `CB_LLDB` names another one.

## A session

```go
package main

type Page struct {
	title string
	lines []string
	seen  int?
}

func count(pages []Page) map[string]int {
	counts := map[string]int{}
	for _, page := range &pages {
		counts[page.title] = len(page.lines)
	}
	return counts
}

func last(page Page) string {
	return page.lines[len(page.lines)]
}

func main() {
	pages := []Page{
		Page{title: "one", lines: []string{"Welcome back,", "World."}, seen: none},
		Page{title: "two", lines: []string{"a", "b", "c"}, seen: 3},
	}
	counts := count(pages)
	println(counts["two"] or { 0 })
	println(last(pages[1]))
}
```

```
$ cb run main.cb
3
panic: runtime error: index out of range [3] with length 3
  at main.cb:18:20, in main.last
  called from main.cb:28:10, in main.main
```

`b` sets a breakpoint, `run` starts the program, and `v` shows the variables that the program
has declared up to that line. Of what LLDB writes, only the lines that matter are shown here.

```console
$ cb debug main.cb
(lldb) b main.cb:14
(lldb) run
-> 14  		return counts
(lldb) v counts
(map[string]int) counts = {"one": 2, "two": 3} {
  ["one"] = 2
  ["two"] = 3
}
(lldb) v pages[1]
(Page) pages[1] = {
  title = "two"
  lines = ["a", "b", "c"] {
    [0] = "a"
    [1] = "b"
    [2] = "c"
  }
  seen = 3
}
(lldb) c
* thread #1, name = 'main', stop reason = panic: runtime error: index out of range [3] with length 3
-> 18  		return page.lines[len(page.lines)]
(lldb) v page.lines
([]string) page.lines = ["a", "b", "c"] {
(lldb) bt
  * frame #2: 0x5555555597b4 main`main.last(page=Page @ 0x55555557b050) at main.cb:18:20
    frame #3: 0x555555559e73 main`main.main at main.cb:28:10
```

The commands that are needed most:

| Command | |
|---|---|
| `b main.cb:14`, `b main.last` | stop at a line, or where a function begins |
| `breakpoint set -f main.cb -l 12 -c 'n > 2'` | stop at a line only where a condition holds, which is written as in C over numbers and `bool` values |
| `run` | start the program |
| `v`, `v page.lines[1]` | show the variables, or a part of one |
| `n`, `s`, `finish` | go to the next line, into a function, out of it |
| `c` | go on to the next stop |
| `bt`, `up`, `down` | show the calls that led here, and go from one to the next |
| `goroutines`, `goroutines 2` | list the goroutines, or choose one |
| `breakpoint disable panic` | go on where a panic is raised |
| `quit` | end |

LLDB has many more, and `help` lists them. `p` computes with numbers, as in `p n * 2`; `v` is the
one that knows the values of comeback.

Commands can come from a file or a program too: in `cb debug main.cb < commands`, each is
carried out when the one before has ended. The program gets no input then, unless
`process launch -i file` takes the place of `run`.

## What a value is shown as

| Value | Shown as |
|---|---|
| a slice, an array | `["a", "b", "c"]`, and its elements when it is opened; `500 elements, [0, 0, ...]` where there are many |
| a `[]byte` that holds text | `6 bytes, "GET /\n"` |
| a map | `{"one": 2, "two": 3}` |
| a struct | `{title: "two", lines: ["a", "b", "c"], seen: 3}` |
| an optional | its value, or `none` |
| a result | its value, `success`, or `error TooLong{n: 80}` |
| a union, an interface | the type that it holds and its value: `Point{x: 5, y: 6}` |
| a member of a closed enum | its name |
| an owner or a borrow, `*Page`, `shared Page`, `&Page` | the value that it leads to |
| a channel | `2 of 4 waiting` |

A variable is shown from the line on that declares it. One whose value was given away is still
in the list, and shows what its place in memory holds since.

With `-O` the program is optimized as by `cb build -O`. Many of its variables are in no place of
their own then, and are not shown.

## Panics

The program stops where a panic is raised, before anything of the function is left, and also
where `recover` would take care of it later. It stops in the same way at a fatal error, and where every
goroutine waits for ever. `breakpoint disable panic` has the program go on there.

## Goroutines

Each goroutine is a thread in the lists of LLDB, whether it runs or waits, and a step stays with its
goroutine, also where that goes on in another thread of the system.

```go
package main

func add(numbers <-chan int, sums chan<- int) {
	sum := 0
	for n := range numbers {
		sum += n
	}
	sums <- sum
}

func main() {
	numbers, sums := make(chan int, 4), make(chan int)
	go add(numbers, sums)
	for i := range 10 {
		numbers <- i
	}
	println(<-sums or { 0 }) // and nobody has closed `numbers`
}
```

```
$ cb run main.cb
fatal error: every goroutine is asleep

goroutine 1 waits to receive, at main.cb:17:10, in main.main
goroutine 2 waits to receive, at main.cb:5:17, in main.add
  started at main.cb:13:2, in main.main
```

```console
$ cb debug main.cb
(lldb) run
* thread #1, name = 'a thread without a goroutine', stop reason = fatal error: every goroutine is asleep (`goroutines` lists them)
(lldb) goroutines
  thread #2  goroutine 1, waits to receive  main.cb:17 in main.main
  thread #3  goroutine 2, waits to receive  main.cb:5 in main.add
(lldb) goroutines 2
(lldb) v
(<-chan int) numbers = 0 of 4 waiting
(chan<- int) sums = no room for values
(int) sum = 45
(int) n = 9
```

Of more than 2,000 goroutines that wait, the first 2,000 are listed, beside all that run.

## Steps

A step goes by the lines of the program, never into cb's own package `runtime`. A step over the
head of a loop over a function, as `for x := range numbers()`, runs the whole loop, because
the body of the loop is a function that `numbers` calls: a breakpoint in the body, or a step
into `numbers`, leads there.

## In an editor

The extension for Visual Studio Code has a button above an open program, and a breakpoint is
set with a click beside a line. The one for Zed knows comeback in its debugger panel. How
Neovim, Vim and Helix are set up is written in [editors/README.md](../editors/README.md).
What an editor can set for a session has the same names everywhere:

| Setting | |
|---|---|
| `program` | the folder of a `package main`, or a file, which stands for the program that it belongs to |
| `args` | the arguments that the program is given |
| `cwd` | the folder that it runs in |
| `env` | variables of its environment, beside those of the editor |
| `console` | `internalConsole`, which gives the program nothing to read, or `integratedTerminal` or `externalTerminal` |
| `stopOnEntry` | stop where `main` begins |
| `buildFlags` | flags for the build, as `cb debug` takes them: `["--stack-size=8MB"]` |
| `initCommands` | commands that LLDB is given before it loads the program |

On macOS the debugger asks for leave at the screen before it looks into a program in a terminal. In a
session without a screen, as over SSH, only `internalConsole` works.

When a session is started again, the program is built anew from what the files hold by then. Where
it has a mistake, its messages are shown, and the session goes on with the program as it was.

## Other debuggers and profilers

On Linux, `cb build` puts debug information into every program, in the format DWARF that
GDB, `perf` and LLDB itself read. They show functions, lines and variables; only `cb debug`
knows slices, maps and goroutines. `strip` takes that information out of the program, which
runs no faster without it. A WebAssembly module has none.
