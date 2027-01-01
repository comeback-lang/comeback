# Different from Go

comeback keeps Go's syntax, and Go's meaning wherever nothing speaks against it. This page
lists every place where the language, as it is built today, is different from Go. A
difference is made only for a reason of safety or correctness; where there is none, comeback
does what Go does.

The features themselves are described, with programs, in the pages of the
[milestones](milestones/) that brought them.

* There is no `nil`. A value that may be missing has the type `T?`, and it cannot be used
  as a `T` before the program has said what happens without it. An interface value always
  holds a value.
* A function returns its values or an error, never both, and an error cannot be ignored:
  a call whose result may be an error is handled with `or`, or discarded in writing with
  `_ = f()`. `func main() ! error` ends the program with the error it returns. In
  `n := next() or return` the word ends the expression: `or return -3` is an error, whose
  message offers `or { return -3 }`.
* Go's two value forms yield an optional instead: `m[k]`, `delete(m, k)` and `x.(T)`.
* A type switch over a closed union must name every member or carry a `default`, and so
  must a `switch` on a closed enum. One that names every member ends its function when
  each of its cases does, so no `return` is written after it.
* A method that changes its receiver declares it `inout` where Go takes a pointer. An
  `inout` slice is a window: its elements can be written and its length is fixed, since
  the caller may have lent a part, as in `&buf[4:]`. Go's `func (s *Stack) Push(v int)` on
  `type Stack []int`, which grows the slice, is `func (s inout var Stack) Push(v int)`:
  `inout var` is lent the variable that owns the slice, never a part of one. A borrow of
  such a place, as `row := &grid[i]`, stands for the place and is lent on with `&row`,
  and a function that takes `inout []T` may be used where one that takes
  `inout var []T` is asked for, never the other way round. The word has the same sense
  for a function type: `g inout mutating func() int` is lent a function value to call
  it, and only `inout var` may put another function value in the caller's variable.
* A function type says whether a call may change what the function captured. A
  `func() int` promises that it changes nothing: it is the type of a named function, of
  a literal that only reads the variables around it, and of a method value that only
  reads its receiver, and it can be called wherever it can be read, in a field of a
  value that is lent for reading or in a table of functions in a package variable. A
  literal that keeps a count, `func() int { n++; return n }`, is a
  `mutating func() int`, and a call through one is a write of the place that holds
  it. A function parameter takes both: `func each(xs []int, visit func(int))` is given
  any literal, as in Go. Go's `func (f HandlerFunc) Serve(code int) { f(code) }` is
  written as it is.
* A function type can promise that the function is called at most once:
  `func run(f once func())`. The body calls `f`, or passes it to a function that promises
  the same, and does nothing else with it, and a second call is an error. The literal that
  is given for such a parameter may in return give away what it captured, as in
  `run(func() { send(page) })` where `send` takes the page over. The page is moved where
  the literal is written, so it cannot be used afterwards, and it is freed when the literal
  is never called. A literal given for a `func()` gives away nothing that it captured. A
  method value of a method that takes its receiver over is such a function as well:
  `run(f.Close)` gives `f` away where it is written. A result, a variable, a field, an
  element or the values of a channel can have the type as well:
  `jobs := make(chan once func(), 64)` is the queue of a pool of workers. Such a place owns
  the function, and a call gives it away, so it is called where it can be left without a
  value: `run := pop(&jobs) or { return }`, then `run()`. In front of `func` the word
  belongs to the type: the parameter of `func f(once func())` has no name, so a parameter
  that is called `once` in Go is given another one where it takes a function.
* A struct that embeds another struct or an interface has its methods, but for those that take their
  receiver over: with `sink Close() ! error` listed in `Conn`, a struct that embeds a `Conn` has no
  `Close` by itself, since a call of it would take the field out of the struct with nothing to
  show it. The struct declares its own: `func (c sink Counted) Close() ! error { return
  c.Conn.Close() }`. An embedded interface holds a value from the start, so a literal names it.
* There is no garbage collector and no pointer that shares. `b := a` moves a slice or a
  map, and `a` cannot be used afterwards; `&x` borrows, for as long as the borrow is used,
  and while it is, what it borrows from cannot be changed, moved or freed. `&` lends a
  place and never a copy of one: `&float64(c)` is an error, whose message offers to lend
  `c` itself or a variable that holds the converted value, and so is `Kelvin(c).Warm()`
  for a method that changes its receiver. An `or` copies as well, so
  `(o or { return }).Warm()` is an error: what an optional `o` holds is changed through
  `v := &o or { return }`. On the way to a place under `&` an `or` whose block leaves
  unwraps in place: `inc(&(o or { return }).x)` changes what `o` holds. What is only read is
  looked at where it is, without the `&`: `println((o or { return }).name)` moves nothing out
  of `o`, and neither does `look(o or { return })`.
* Two parts of one slice or array are two values where the brackets show that they share no
  element, by numbers, or by a variable at which one of them ends and the other begins:
  `sort(&xs[:mid], &xs[mid:])` lends both halves to be changed, and `return s[:i], s[i:]`
  splits a slice in two. `xs[i]` and `xs[j]` count as one place, since they may be one.
* `for _, b := range &xs` lends the loop each element where it is, and `range xs` copies
  each one. Where the elements are of a type that is moved, `for _, b := range xs` takes `xs`
  over: each turn owns its `b`, what a `break` leaves is freed with the loop, and `xs` is
  not used afterwards. A loop also holds a value that no variable does, until it is left:
  `range &(load(name) or return)` lends the elements of what the call returned.
* A slice passed to a function is lent for the call: the function may read it and pass it
  on, and may not return it or keep it. It returns a slice of its own instead, such as
  `clone(s)`. A parameter declared `sink` takes the slice over. A slice passed for an
  optional parameter, as in `total(xs)` for `func total(xs ([]int)?) int`, is lent as well.
* The values of a `...` parameter are lent in the same way, and nothing is allocated for the
  call: after `show(page, rows)` both are still there. `func join(parts sink ...Part)` takes
  them over. A value that holds a mutex or an atomic number is taken over too, unless the
  elements of the parameter are of an interface type, as those of `...any` are. What such a
  function returns with a `from` clause ends with the statement, since the slice of the
  values does: `list := []Page{a, b}` and `first(list...)` keep it for longer.
* A function literal that is only called, or passed to a function, borrows the variables it
  uses, also where the parameter is optional: Go's callback that may be `nil` is a
  `visit (func(Node))?`, which is given a literal or `none`. One that is stored or returned
  owns what it captured: values of copy types are copied into it, so it does not share a
  counter with the function that made it, and others are moved into it. A program that Go
  would run differently for that reason is an error, not a surprise: a variable used again
  after a literal changed its copy, a variable that is given another value after a literal
  took the first one over, a kept literal that copies an `inout` parameter, a kept method
  value of a method that changes its receiver.
* A goroutine shares no variable with the function that starts it. `go f(x)` gives `x` to the
  goroutine: a value of a type that is copied is copied, and any other is moved, also where
  `f(x)` by itself would only lend it. A function literal after `go` owns what it uses in the
  same way, so `n++` in it changes a copy, and a program that reads `n` afterwards is an
  error. What both sides read is made with `shared(...)`. `go s.loop()` gives `s` away, `go
  fill(&buf)` is an error, and so is `go save(p)` where `save` may return an error that
  nobody would see: `go func() { save(p) or { ... } }()` deals with it.
* `go` gives a value where one is needed: `r := go load(url)` starts the goroutine and is a
  channel on which the result comes, so `page := <-r or return` waits for it. The channel
  has room for the result and is closed after it. What the call was given is cleaned up
  before the result is sent. For a function that may fail the error comes the same way,
  `<-chan (Page ! Fault)`, and is handled where it is received.
* What Go says in a comment, that a type is not safe for concurrent use, the compiler knows. A
  value that is only read may be read by several goroutines at once, and nothing else is
  shared but what a lock, a channel or an atomic type takes care of. A type written with
  `unsafe` whose methods write without a lock although they only read their receiver, as a
  counter or a cache does, has a field `_ unsafe.NoShare`. Its values are given to a
  goroutine and sent over a channel, and it is an error to share one, to keep one in a
  package variable or in an interface value, or to use one in generic code that may do so.
  `shared(sync.NewMutex(c))` shares such a value, since the lock lends it to one goroutine
  at a time.
* The number of threads that run goroutines is set with `CB_PROCS` in the environment, where Go has
  `GOMAXPROCS`. In a container that is given less processor time, it is less by itself.
* A goroutine stays on its thread between `runtime.Pin()` and `runtime.Unpin()`, where Go has
  `LockOSThread` and `UnlockOSThread`. An `Unpin` that no `Pin` came before is a panic, so a mistake in
  one function does not undo what another one asked for.
* A header of C is imported as a package, `import sql "sqlite3.h"`, where Go has cgo with C code in a comment.
  Its names are written as the header has them, `sql.sqlite3_open`, and the types of C are in the package
  `c`: `c.int`, `c.size_t`. A function of C is called in an `unsafe` block.
* A function that C calls is declared `extern func` and has a body, where Go has the comment `//export`. A panic that
  leaves it ends the program, since it cannot go through a function of C. What C gives away for good is
  taken over with `sink`, in a type with a cleanup method.
* The number of the last error of C is read with `c.Errno()`, right behind the call, where a call through cgo has
  a second result. `c.SetErrno(0)` before a call serves a function that says only there whether it failed.
* A field that lies at any address, in a packed struct of a header, is read with `Get` and written with `Set`,
  where cgo leaves such a field out.
* A pointer that C keeps may lead to any value that stays where it is as long as C has it. Nothing
  moves a value in memory behind the back of the program, so there is nothing like `runtime.Pinner`.
* A call of a function of C costs what it costs in C, and the scheduler does not hear of it. One that
  may wait for long is declared `extern blocking func`: another thread runs the other goroutines from the
  start then, and not only once the monitor finds that this one holds a thread up. That holds where the
  function is called by its name. A value `f := read` does not know the word, and a call of `f` is as one of
  a function that is declared without it. When the function returns, its goroutine goes on at once, so for a few
  milliseconds more threads may compute than `CB_PROCS` says.
* A goroutine that is started in an `init` function runs once `main` has started, so that it
  never sees a package variable that is still being set.
* What the C library has gathered for standard output, from `printf` say, is written when the
  program ends: when `main` returns, with an error or without, and after a panic. Only a fatal
  error, such as a stack overflow, ends the program at once. A program that has started
  goroutines writes the other streams of C itself, with `fflush`, and the functions registered
  with `atexit` are not run: another goroutine may still use what they would free.
* Two instances of one type are not converted into each other where a type argument alone
  tells them apart. For `type ID[T any] struct{ n int }`, `ID[Symbol](node)` is an error
  for a `node` of type `ID[Node]`: the program makes the other value, `ID[Symbol]{n: node.n}`.
* Generics are written as in Go, and a body over a type parameter is checked once, for
  every type its constraint admits. A value of a type parameter over `any` is therefore
  moved and never copied, and it has no zero value. Four constraints say more:
  `copyable` admits the types that are copied, `cloneable` those that `clone` accepts,
  `returnable` every type and every result type, so that a function which returns
  what another function returns is written once, and `unshared` every type, also those
  whose values one goroutine at a time may reach.
* A loop over a function is Go's, `for v := range seq`, and its variables are the
  parameters of `yield` with their modes: an item is lent to the body, lent to be
  changed with `inout`, or given to it with `sink`. `iter.Seq[V]` lends its items, so a
  function that keeps them, as a `Collect` does, asks for `cloneable` items and clones.
  A `return` with values in the body hands them to the function around the loop once
  the function that is ranged over has ended; until then that function reads the results
  as they were, where in Go it reads the new ones.
* A function that returns an iterator says what the iterator borrows from, since no
  garbage collector keeps the container for it: `func (s Set[E]) All() iter.Seq[E] from
  s`. The value is ranged over, called, lent and held in a local variable while the set
  stays lent, and it is not stored or sent anywhere that could outlive the set. An
  adapter such as `Filter` takes its sequence over with `sink` and names it after
  `from`. A function without the clause returns a value that owns all it holds. An
  interface lists such a method with a word for the value that it is called on:
  `All() iter.Seq[E] from receiver`.
* A function that returns a pointer into what it was given, in Go, returns the place itself
  here: `func (t inout Table) At(i int) Row from t { return t.rows[i] }`. The call is then
  used as the place is, `t.At(3).Name = "x"`, and nothing is copied or moved out of the
  table. A result declared as a slice is a window. A variable that is declared from the call
  reads the place, or a copy where the type is copied, and `r := &t.At(3)` can be written
  through, so that a write to the table is seen where it is written. The table stays lent
  until the last use of the place, all of it, since the caller does not know which part was
  returned. With `T?` or `T ! E` as the result the function lends a place or says that there
  is none: `r := &t.Find(name) or { return }`. Where results borrow from different places, or
  one is made for the caller, each has a clause of its own or none:
  `func match(line, word []byte) ([]byte from line, []int)`. The place may be one that an
  `or` finds: `return (c.base or { panic("no base") }).name`.
* A struct whose fields are parts of a buffer that somebody else owns, as a row of a page or
  a token of a file is in Go, is declared as a `view struct`:
  `type Row view struct { key []byte; value []byte }`. A field borrows the value that it is
  given, and one marked `sink` owns it. A function returns a view of what it was lent, as in
  `func (p Page) Row(i int) Row`, and while the row is in use the page is not changed. A view
  is held by a variable, a parameter, a result or another view, by itself or in a slice, an
  array or an optional, and by nothing that is kept for longer: no field of another struct,
  no map and no interface value. What is to be kept is copied, by a method that returns a
  struct with values of its own.
* A value that several parts of a program read, which Go keeps behind a pointer that is
  copied, is a shared value: `cfg := shared(Config{...})` has the type `shared Config`, a
  copy of it is one more owner, and the last owner frees the value. Fields and methods are
  reached through it as through a pointer, and a function that takes a `Config` in the
  default mode takes it as it is. So do `len`, a loop, and what `append` and `copy` read. An
  element, a window and an entry are read in the same way: `rows[i]`, `rows[a:b]`, `table[k]`.
  No owner changes the value, so nobody needs a lock to read it: to change it, a copy is changed
  and shared, `mine := clone(*cfg)`, `cfg = shared(mine)`. Where Go compares two pointers,
  `same(a, b)` says whether two shared values lead to one value; `*a == *b` compares the values.
  An owning pointer, `*Config`, has one owner, who may change the value.
* Values that refer to each other, as in a graph, a list that is linked both ways or a tree
  whose nodes know their parent, are kept in an arena, since they would own each other. The
  package `arena` comes with cb: an `arena.Arena[Node]` owns the nodes, and a node refers to
  another one by its `arena.Handle[Node]`, a small value that is copied, compared and used
  as the key of a map. A node can be taken out while others still have its handle. The
  handle finds nothing from then on, so each lookup says what happens then:
  `n := &nodes.At(h) or { return }`.
* A tree or a graph that is built, then read, and dropped whole, as the syntax tree of a file
  is, is kept in an `arena.Log[Node]`, from which nothing is taken out. A node refers to
  another one by its `arena.Ref[Node]`, which takes 4 bytes where a pointer takes 8, and
  `nodes.Get(r)` finds the node with no test for a missing one. The children of a node are an
  `arena.Span[Node]`, a run of nodes that were added together. What is learned about the graph
  later is kept beside it, in an `arena.Table`: `uses.AtOr(r, 0) += 1`. A link that may be
  absent is an `arena.Ref[Node]?`, which takes 4 bytes too. A Ref itself always names a value:
  it has no zero value, and a literal that leaves such a field out is an error.
* Code that walks a graph reads as it does in Go, `for n.kind == Name { n = n.parent or {
  return false } }`, where `n` is a cursor. An `arena.Cursor[File, Node]` is a place in a
  `File`, a struct that has the Logs of its values as fields. It has the fields and the
  methods of the `Node` that it is at, and a field that is a link reads as a cursor of what
  the link leads to: `n.parent`, declared as an `arena.Ref[Node]?`, is the cursor of the
  parent or none, and a loop over `n.kids.All()` gives the cursors of the children. `*n` is
  the node itself. `arena.CursorOf(file, r)` makes a cursor of a Ref and `arena.RefOf(n)`
  gives the Ref back, which is what a graph and a map keep: a cursor borrows the file, so
  nothing changes the file while the cursor is in use. What Go declares as a
  method of `*Node`, to walk on from the node, the package of the `File` declares on the
  cursor: `func (n NodeAt) Depth() int`, with `type NodeAt = arena.Cursor[File, Node]`.
* `for v := next() { ... }` runs while an optional holds a value, beside `if v := opt`.
* A package variable is written while the program starts, by its own value and by `init`
  functions, and is read only from the moment `main` runs. Nothing would clean it up when the
  program ends, so one whose type has a cleanup method is an error: such a value belongs to a
  function.
* A program can be several packages. A file `cb.mod` at its root names the module
  (`cb mod init example.com/app` writes it), a package is every `.cb` file of one
  directory, and its import path is the module path followed by the directory. A name
  that starts with an upper case letter is exported: names of the package, fields and
  methods alike. An import is plain, grouped, given a name of its own, or blank; there is
  no dot import, so a name of another package is always written with its package, and an
  import that a file does not use is an error. `internal` packages and the order of
  initialization are those of Go. The methods of a type are declared in its package. Two
  import paths that differ only by upper and lower case, or by the Unicode form of a
  letter (`ü` as one code point or as `u` and a mark), are an error on every system, and
  a path is written as its directories are named, code point for code point.
* A deferred call holds what it was given until it runs: a value it was lent cannot be
  changed in between. The deferred calls run the last one first, each to its end, and the
  checker follows that order. A deferred function literal reaches the variables, the
  borrows and the windows it names where they are, so the function goes on using them, as
  in Go; so does a literal that a variable held, one that the call is given, as in
  `defer run(func() { n++ })`, and an argument written with `&`. A method value that only
  reads its receiver has a copy of it in Go: here the receiver stays as it was where the
  method value was made, until the deferred call has run.
* In a loop, a deferred function literal may name a borrow that the turn declares, as in
  `item := &items[i]` and then `defer func() { println(item.name) }()`, where it only reads
  through the borrow: what the borrow leads to is lent until the function returns. A literal
  that writes through it, and one that names a value of the turn, is an error, since the
  calls of all turns run when the function returns.
* `defer f.Close()` stands right below the line that makes `f`, as in Go, also where `Close`
  consumes `f`: a deferred call that is given a variable takes it over when it runs, and the
  function uses the variable until then. A function literal does the same with a variable
  that it gives away, as in `defer func() { f.Close() or { log(err.Error()) } }()`. The
  function does not give the variable away itself, and gives it no other value: Go's call
  would have the first one. For the same reason a variable that is an argument of the call
  does not change: Go's call has a copy of it. After `defer save(f)` a change of `f.name` is
  an error, and `defer func() { save(f) }()` is the call that sees the change.
* Another deferred literal that names such a variable is deferred below that call, so that
  it runs before. A variable of a block that may end before the function does, such as a
  turn of a loop, goes to the deferred call at the `defer` statement: each call owns the
  value of its turn, and the block does not use the variable afterwards. A literal that is
  handed to a deferred function takes over at the statement as well, as in
  `defer run(func() { f.Close() })`.
* `recover()` yields an `any?`, which is none when there is nothing to recover:
  `r := recover() or { return }`. It yields a panic only in the function that a `defer`
  statement names, a literal or not, and `defer recover()` is an error.
* A function that defers a call which can recover gives its results names, since it returns
  what they hold after a recovery. The deferred literal may assign them. A result whose type
  has no zero value, such as a pointer or a `T ! error`, has to be given a value there, and
  the compiler checks that it is. `(err (! error))` names the result of a function that
  returns nothing but an error, with the type in parentheses; it starts as success.
  `defer func() { &err or { log(err.Error()) } }()` looks at that error where it is, and the
  caller still gets it.
* A panic that would leave a cleanup method is a fatal error, which nothing recovers: a
  value that could not be cleaned up is never taken for one that was. The report also shows
  the panic that was on its way when the cleanup began, if there was one.
* A stack has a fixed size, 1 MB, and never grows. Calls that go too deep are a fatal error
  with a trace, as in Go, and no deferred call runs. A program that needs more is built with
  `--stack-size=8MB`, which takes a power of two from 256KB to 1GB. A frame that is too large
  for the stack is reported before it is entered: a large array belongs in a slice or behind
  `new`. A function of C that takes more than is left is reported too. For that the program
  listens to the signals SIGSEGV and SIGBUS from its start. A fault that is no overflow goes to
  the handler that a library of C had installed before, or ends the program by its signal.
  Where the program goes on after that, the signal stays with the library: an overflow in a
  function of C is not reported any more, and one in a function of the program still is. The
  stack is one that the program makes, so a function of C that asks the system for the bounds
  of the stack of its thread gets those of another one.
* A handler that a library of C installs for a signal needs the flag `SA_ONSTACK`, as with Go.
  Without it the handler runs on the stack of the goroutine that the signal finds. On macOS,
  and on Linux before 6.13, such a stack has nothing behind its end that stops a handler
  which needs more than is left, until the goroutine has called a function of C.
* With `-O`, a function that calls itself can become a loop, as in C and Rust, and then needs
  no stack. One that calls itself without end runs for ever then, and no report comes. The
  compiler warns of a function that calls itself on every way through it (W0303). A recursion
  through two functions, and one whose end is never reached, are reported by a program that
  is built without `-O`.
* A map keeps its entries in the order they were inserted, and a loop over a map may assign,
  delete and insert.
* Every integer operation has one defined result: arithmetic wraps, a shift by the width of
  the type or more gives 0 or -1, and a float that does not fit an integer type converts to
  the nearest value that does.
* Operands are computed strictly from left to right, and what a call was lent stays as it
  is while the rest of the call is computed: in `st.Show(push(&st))` the argument would
  change the receiver, which is an error with the fix of a statement before the call.
  This is the order in which operands are computed, not the order in which operators are
  applied: operators are grouped by Go's levels of precedence, so `1 + 2*3` is 7, and in
  `a() + b()*c()` the three calls are made in the order `a`, `b`, `c`.
* `s[a:b]` is a window with no spare capacity, and `p = append(p, v)` must name the same
  place on both sides.
* `append(all, more...)` copies the elements of `more` where a value of their type is copied,
  and moves them where it is moved: `more` is then given away, as `v` is in `append(all, v)`.
  `append(all, clone(more)...)` keeps it.
* A variable that is only ever written counts as unused.
* A source file holds none of the characters that turn the direction in which text is shown
  (U+202A to U+202E and U+2066 to U+2069), not in a comment either: with them a program
  reads in another order than the one it is compiled in. A string has them as escapes,
  `"\u202e"`.
