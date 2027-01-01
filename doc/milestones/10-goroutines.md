# Milestone 10: Goroutines and channels

The tenth milestone brought the runtime for goroutines, channels and `select`, and the
packages `sync` and `sync/atomic`. A program is written as in Go: `go f(x)` starts a
goroutine, `ch <- v` and `<-ch` pass values, and a goroutine costs so little that a program
starts one for each request.

The difference is what can go wrong. A goroutine shares no variable with the one that
started it, a value that is sent belongs to whoever receives it, and a lock is the only way
to what it protects. So a program without `unsafe` that compiles has no data race: two
goroutines never use the same memory at once where one of them writes. In Go such a mistake
is found while the program runs, by a detector that is switched on for it.

What it brought:

* `go f(x)` and `go func() { ... }()`. What the goroutine uses is copied or given to it.
* `r := go load(url)`: where a value is needed, `go` is a channel on which the result comes.
* `chan T`, `chan<- T` and `<-chan T` with `make`, `close`, `len`, `cap` and `range`. A
  receive is an optional, which is `none` once the channel is closed and empty.
* `select`, in which a variable that a case sends is given away only where that case is
  taken.
* The package `sync`: a `Mutex[T]` and a `RWMutex[T]` that hold the value they protect, a
  `WaitGroup`, a `Once`, a `Lazy[T]`, and `sync.Each`, which runs one call for each element
  of a slice on several goroutines. The package `sync/atomic`: `Bool`, `Int32`, `Int64`,
  `Uint32` and `Uint64`.
* `once func()`, the type of a function that is called at most once and may give away what
  it captured: the type of a job.
* `unsafe.NoShare`, the mark of a type whose values one goroutine at a time may reach, and
  `unsafe.Room[T]`, storage for a value that is not there yet.
* A report where every goroutine waits, and a trace of a panic that says where the goroutine
  was started.

## Goroutines and channels

Three goroutines count the words of the pages that they receive, and a fourth one sends the
pages:

```go
package main

type Page struct {
	name  string
	words []string
}

type Count struct {
	name string
	n    int
}

// count reads pages until nobody sends any more. Each page that arrives is its own.
func count(pages <-chan Page, counts chan<- Count) {
	for p := range pages {
		counts <- Count{name: p.name, n: len(p.words)}
	}
}

func main() {
	pages, counts := make(chan Page, 4), make(chan Count)
	for range 3 {
		go count(pages, counts)
	}
	go func() {
		defer close(pages)
		pages <- Page{name: "index", words: []string{"welcome", "back"}}
		pages <- Page{name: "about", words: []string{"who", "we", "are"}}
		pages <- Page{name: "empty", words: []string{}}
	}()

	total := 0
	for range 3 {
		c := <-counts or return
		total += c.n
	}
	println(total)
}
```

```
$ cb run jobs.cb
5
```

`pages <- p` gives the page away, and the goroutine that receives it owns it, with the slice
in it. Nothing is copied but the few words of the struct. `for p := range pages` ends once
the channel is closed and empty. `<-counts` is a `Count?`, since a channel may be closed at
any time, and is unwrapped as every optional is: with `or`, or with `if c := <-counts`.

The sender has no use for the page any more, and the compiler holds it to that:

```go
package main

func main() {
	pages := make(chan []string, 1)
	words := []string{"welcome"}
	pages <- words
	words = append(words, "back")
	println(len(words))
}
```

```
$ cb build sent.cb
error[E0703]: `words` is used after it was moved
  at sent.cb:7:2
  |
6 |     pages <- words
  |              ~~~~~ `words` is sent here, and belongs to the goroutine that receives it
7 |     words = append(words, "back")
  |     ^^^^^^^^^^^^^^^^^^^^^^^^^^^^^ `words` holds no value here
  |
note: a slice is a move type: each value has one owner, and a value that is moved is no longer where it was
help: to keep `words`, move a copy of it: `clone(words)`
help: use `words` before it is moved, or read the value afterwards from where it went

cb: found 1 error; run `cb explain E0703` to read more about it
```

A variable that a goroutine uses is a copy, or belongs to the goroutine. A count that two of
them were meant to share is the oldest mistake of all, and it is found here:

```go
package main

func main() {
	hits := 0
	done := make(chan bool)
	for range 2 {
		go func() {
			hits++
			done <- true
		}()
	}
	<-done
	<-done
	println(hits)
}
```

```
$ cb build race.cb
error[E0818]: `hits` is used by a function literal that several goroutines run, and each one changes a copy of its own
  at race.cb:7:6
  |
7 |         go func() {
  |            ^^^^ every time this is reached, a goroutine is started with a copy of `hits` as it is then
8 |             hits++
  |             ~~~~~~ and it changes that copy here
  |
note: two goroutines never share a variable, so none has to wait until another is done with it: a function literal that a goroutine runs gets copies of the variables of copied types that it uses
note: in Go the goroutine and the function share one variable, and this program would behave differently there: cb reports it in place of letting the difference pass in silence
help: do what needs the changed `hits` in the goroutine, which has it
help: to count in one value from every goroutine, make `hits` a `shared atomic.Int64`, with `shared(atomic.Int64{})` and the package `sync/atomic`: each goroutine gets one more owner of it, and `hits.Add(...)` changes it in one step
help: a goroutine that keeps a count of its own is fine: declare `hits` inside the loop, so that each goroutine has one

cb: found 1 error; run `cb explain E0818` to read more about it
```

A channel has no zero value, so nobody waits for one that was never made. `chan T?` is an
optional channel. Channels are counted, and the last handle that goes frees what is left in
the channel, so a goroutine that gives up early leaves nothing behind.

## Choosing among channels

A `select` waits for several channels at once. Here jobs wait between two of them, without a
limit:

```go
package main

type Job struct {
	nr   int
	data []byte
}

// backlog hands jobs on, the newest first, however many of them wait in between.
func backlog(jobs <-chan Job, out chan<- Job) {
	defer close(out)
	var in (<-chan Job)? = jobs
	var next Job?
	waiting := []Job{}
	for in != none || next != none {
		select {
		case job := <-in or { in = none; continue }:
			if older := replace(&next, job) {
				waiting = append(waiting, older)
			}
		case out <- next:
			next = pop(&waiting)
		}
	}
}

func main() {
	in, out := make(chan Job), make(chan Job)
	go backlog(in, out)
	for i := range 1000 {
		in <- Job{nr: i, data: make([]byte, 10)}
	}
	close(in)
	n, bytes := 0, 0
	for job := range out {
		n++
		bytes += len(job.data)
	}
	println(n, bytes)
}
```

```
$ cb run backlog.cb
1000 10000
```

What a case sends stays where it is until that case is taken. `next` is an optional, so the
case that sends it is left out while there is nothing to send, and the variable is `none`
once its value has gone. `in` is an optional channel, and `in = none` leaves its case out
from there on, as a nil channel does in Go. Taking a job out in the case itself, as
`case out <- pop(&waiting) or { ... }:` would do, is refused, since the job would be lost
whenever the other case is taken.

A case may send a variable as a value of another type, an error of the program on a
`chan error` for one. With every other case the variable has its value as before. The block
after `or` runs where the channel is closed: `case job := <-jobs or return:` leaves the
function.

## A result that comes back

Two pages are loaded at the same time, and each result is waited for where it is needed:

```go
package main

type NotFound struct {
	path string
}

func (e NotFound) Error() string { return "nothing at " + e.path }

func load(path string) ([]string ! error) {
	if path == "/" {
		return []string{"welcome", "back"}
	}
	return NotFound{path: path}
}

func main() {
	home, news := go load("/"), go load("/news")
	println("both are loading")

	page := (<-home or return) or err {
		println(err.Error())
		return
	}
	println(len(page), page[0])

	other := (<-news or return) or err {
		println(err.Error())
		return
	}
	println(len(other))
}
```

```
$ cb run load.cb
both are loading
2 welcome
nothing at /news
```

`go load("/")` is a `<-chan ([]string ! error)`: the error travels as the result does, and
is handled where it is received. The channel has room for the one value, so the goroutine
ends whether anybody receives it or not. What the call was given is cleaned up before the
result is sent: whoever has the result of `<-go size(file)` finds the file closed. As a
statement, `go load("/")` is refused, since nobody would see the error.

## Locks that hold what they protect

A `Mutex` in Go stands beside what it protects, and a comment says so. Here the lock holds
the value, and lends it to a function for as long as the lock is held:

```go
package main

import "sync"

// A Cache is used by many goroutines. The lock holds the map, and is the only way to it.
type Cache struct {
	pages sync.Mutex[map[string][]byte]
}

func (c Cache) Get(path string) []byte {
	found := c.pages.LockGet(func(m inout map[string][]byte) []byte? {
		return clone(m[path] or return)
	})
	if page := found {
		return page
	}
	page := []byte("page of " + path)
	copied := clone(page)
	c.pages.Lock(func(m inout map[string][]byte) {
		m[path] = copied
	})
	return page
}

func main() {
	cache := shared(Cache{pages: sync.NewMutex(map[string][]byte{})})
	wg := shared(sync.WaitGroup{})
	for i := range 100 {
		wg.Go(func() {
			path := []string{"/", "/news", "/about"}[i%3]
			if len(cache.Get(path)) != len(path)+8 {
				println("wrong page")
			}
		})
	}
	wg.Wait()
	cache.pages.Lock(func(m inout map[string][]byte) { println(len(m)) })
}
```

```
$ cb run cache.cb
3
```

There is no `Unlock` to forget: the lock is given back when the function returns, and also
when it panics. `LockGet` returns what the function returns. What it is lent stays inside: a
function that returned the page itself, or kept a borrow of it, would not compile, so the
page is copied with `clone`. A `RWMutex` lets many goroutines read at once, with `RLock`.

`cache` is a `shared Cache`: each goroutine has one more owner of the one value. `wg.Go`
starts a goroutine that the group counts, and `wg.Wait` returns when all of them are done
and what each of them owned is freed.

A `sync.Lazy[T]` is a value that is made at its first use, by whichever goroutine asks
first, and lent to all of them from there on. It needs no lock to be read.

## One call for each element

```go
package main

import (
	"sync"
	"sync/atomic"
)

type Row struct {
	values []int
	sum    int
}

func main() {
	rows := []Row{}
	for i := range 1000 {
		rows = append(rows, Row{values: []int{i, i + 1, i + 2}})
	}
	factor := 2
	even := atomic.Int64{}

	sync.Each(&rows, func(i int, r inout Row) {
		for _, v := range r.values {
			r.sum += v * factor
		}
		if r.sum%4 == 0 {
			even.Add(1)
		}
	})
	println(rows[0].sum, rows[999].sum, even.Load())
}
```

```
$ cb run each.cb
6 6000 500
```

`sync.Each` lends each element to one call, runs the calls on several goroutines, and
returns when all of them have. So the function may read the variables around it where they
are, and write the element that it was lent. `atomic.Int64` is for a number that all of them
change.

## Values for one goroutine at a time

Some types write through a cell although their method only reads the receiver: a counter of
uses, a cache that puts what it found in front. Go says in a comment that such a type is not
safe for concurrent use. Here it has a field of the type `unsafe.NoShare`, which takes no
room, and the compiler knows it:

```go
package main

import "unsafe"

// Uses counts calls through a method that only reads. It is not made for several goroutines.
type Uses struct {
	n    unsafe.Cell[int]
	mark unsafe.NoShare
}

func (u Uses) Add() {
	unsafe { *unsafe.CellData(&u.n) += 1 }
}

func main() {
	u := shared(Uses{n: unsafe.Cell[int](0)})
	go u.Add()
	u.Add()
}
```

```
$ cb build uses.cb
error[E1606]: a `Uses` cannot be shared
  at uses.cb:16:14
   |
 8 |     mark unsafe.NoShare
   |          ~~~~~~~~~~~~~~ `Uses` says so here
  ...
16 |     u := shared(Uses{n: unsafe.Cell[int](0)})
   |                 ^^^^^^^^^^^^^^^^^^^^^^^^^^^^ one goroutine at a time may reach a `Uses`
   |
note: every owner of a shared value may read it at any time, several goroutines at once; the methods of a type with the marker `unsafe.NoShare` may write where they only read their receiver, and take no lock
help: let a lock hold it, which lends it to one goroutine at a time: `sync.NewMutex(...)`, and a value of that is shared
help: or give it away, to a goroutine or over a channel, where only one needs it at a time

cb: found 1 error; run `cb explain E1606` to read more about it
```

Such a value is given to a goroutine and sent over a channel like any other, since one
goroutine at a time has it then. A type that is written without `unsafe` needs no mark, and
several goroutines may read its values at once.

## How goroutines run

Goroutines run on as many threads as the machine has processors for the program; the
environment variable `CB_PROCS` sets another number. A thread without work takes some from
another one, and one that finds none sleeps. A goroutine that waits for a channel or a lock
takes no thread, and one that computes for long is asked to give its turn to others, so none
of them keeps the rest waiting.

Each goroutine has a stack of 1 MB of addresses, of which the system gives it the pages that
it touches. `--stack-size` sets another size for a program, and a stack that is used up ends
the program with a message in place of writing over something else.

A panic that no function recovers ends the program, whichever goroutine it happens in, and
the trace says where that goroutine was started. Where every goroutine waits for another
one, nothing would ever happen again, and the program ends with a report:

```go
package main

func worker(jobs <-chan int, results chan<- int) {
	for job := range jobs {
		results <- job * job
	}
}

func main() {
	jobs, results := make(chan int), make(chan int)
	go worker(jobs, results)
	jobs <- 4
	println(<-results or return)
	for r := range results {
		println(r)
	}
}
```

```
$ cb run asleep.cb
16
fatal error: every goroutine is asleep

goroutine 1 waits to receive, at asleep.cb:14:17, in main.main
goroutine 2 waits to receive, at asleep.cb:4:19, in main.worker
  started at asleep.cb:11:2, in main.main
```

Nobody closed `results`, so the loop over it waits for a value that never comes. The report
names both sides of the mistake.

`cb build --sanitize=thread` builds a program with ThreadSanitizer. Safe code needs no such
check, and code that shares memory in an `unsafe` block, or through C, does.

What C keeps for each thread, as a variable that is written `_Thread_local` or `errno`, is shared by
the goroutines that come to the thread one after another. That is no race, and none is reported. Two
limits follow from how the sanitizer works:

* A race may stay unreported where the same calls of C write such a variable first and shared memory
  after it. With `TSAN_OPTIONS=suppress_equal_stacks=0` in the environment of the program it is
  found. Every such variable that is passed over then takes time.
* A library of its own that was compiled with the sanitizer, and is opened by `dlopen` or is a
  `.dylib` on macOS, has its variables in a place that `cb` does not know. A race that is none can be
  reported there. `runtime.Pin` keeps a goroutine on its thread and avoids it.

## Not there yet

* Timers, `time.After` and the network come with the poller. Until then a goroutine that
  calls a function of C that waits keeps its thread.
* `atomic.Pointer` and `sync.Map`.
* Stacks that start small and grow. A goroutine that waits takes 4 KB of memory, and the
  addresses of its stack limit how many of them there can be at once.
* Goroutines in a WebAssembly module, which has one stack. There `go` and what waits for
  others is an error of the compiler (E0199).
* An optional parameter for a function that is called once, `visit (once func(n int))?`,
  without `sink`.

Previous: [Milestone 9, Views and sharing](09-views-and-sharing.md).
