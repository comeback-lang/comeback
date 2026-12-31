# Milestone 9: Views and sharing

The ninth milestone brought what a program without a garbage collector needs in place of
pointers that are copied. A function may return a place of what it was lent, and a struct may
be made of borrows, so that a parser or a page of a database hands out parts of its buffer
without a copy. A value that several owners read is counted, and its type says so. And values
that refer to each other are kept in an arena, where a small number stands for the pointer,
and code that walks them reads as it does in Go.

What it brought:

* The `from` clause on a function that returns a place of what it was lent:
  `func (b inout Bank) At(i int) Account from b`. The caller reads and writes the account
  where it is. With `T?` and `T ! E` as the result, a function lends a place or says that
  there is none. The clause names the receiver, a parameter, a field of one, as in
  `from t.rows`, or several of them, as in `from (a, b)`, and it may stand behind several
  results, also where the function can fail, or behind one of them.
* View structs: `type Row view struct { key []byte; value []byte }`. A field borrows the
  value that it is given, a field marked `sink` owns it, and a number is a number.
* The clause in the type of a function and in the methods of an interface, where
  `from receiver` names the value that the method is called on.
* Shared values: `shared(v)` has the type `shared T`, whose copies are owners of one value.
  No owner changes it, and the last one frees it.
* The package `arena`. An `Arena[T]` owns values that come and go, and a `Handle[T]` finds
  one for as long as it is there. A `Log[T]` owns values that are only added, a `Ref[T]` is
  the 4 bytes that find one, and a `Table[T, V]` keeps what is learned about them later.
* Cursors: an `arena.Cursor[G, T]` is a place in a graph that is made of Logs. A field that
  is a link reads as the cursor of what it leads to, so `call.callee.text` is written as in
  Go, and the package that declares the graph declares methods of its cursors.
* `pop(&s)`, which moves the last element out of a slice, or gives none.
* Another name for a family of types: `type Named[V any] = Pair[string, V]`.

## Functions that lend a place

In Go a method such as `At` returns a pointer into the slice, and the pointer may outlive
what it points to. Here the signature says whose place it is:

```go
package main

type Account struct {
	name    string
	balance int
}

type Bank struct {
	accounts []Account
	byName   map[string]int
}

func (b inout Bank) Open(name string) {
	b.byName[name] = len(b.accounts)
	b.accounts = append(b.accounts, Account{name: name, balance: 0})
}

// At lends one account of the bank: the caller reads it and writes to it where it is.
func (b inout Bank) At(i int) Account from b {
	return b.accounts[i]
}

// Find lends an account, or says that there is none.
func (b inout Bank) Find(name string) Account? from b {
	return b.accounts[b.byName[name] or return]
}

// first lends a part of a slice, to be read.
func first(b Bank, n int) []Account from b {
	return b.accounts[:n]
}

func main() {
	b := Bank{byName: map[string]int{}}
	b.Open("ada")
	b.Open("grace")
	b.At(0).balance += 10

	ada := &b.At(0)
	ada.balance += 5
	println(ada.name, ada.balance)

	if g := &b.Find("grace") {
		g.balance = 7
	}
	println(b.At(1).balance, b.Find("alan") == none)
	println(len(first(b, 1)), first(b, 1)[0].name)
}
```

```
$ cb run table.cb
ada 15
7 true
1 ada
```

The call is used as the place itself is: `b.At(0).balance += 10` writes the account that the
bank holds, and `ada := &b.At(0)` is a borrow of it. The bank stays lent until the last use
of the borrow, all of it, since the caller does not know which part was returned. A result
that is declared as a slice is a window. What a function lends of a value that it only
reads, as `first` does, is only read by its caller too.

Nothing is inferred. A function that returns a part of what it was lent and has no clause is
told to add it, or to copy the part with `clone`.

A function may lend several places, or say that there are none. Behind such a call the block
of an `or` leaves, or gives a place for each of them:

```go
package main

type Missing struct{ sep byte }

func (m Missing) Error() string {
	return "no `" + string([]byte{m.sep}) + "` in the line"
}

// cut lends what stands on the two sides of a separator.
func cut(line []byte, sep byte) ([]byte, []byte) ! Missing from line {
	for i, c := range line {
		if c == sep {
			return line[:i], line[i+1:]
		}
	}
	return Missing{sep: sep}
}

func main() {
	line := []byte("host=local")
	key, value := cut(line, '=') or { line, line[:0] }
	println(string(key), string(value))

	flag := []byte("verbose")
	key, value = cut(flag, '=') or { flag, flag[:0] }
	println(string(key), len(value))

	cut(flag, ':') or { println(err.Error()) }
}
```

```
$ cb run cut.cb
host local
verbose 0
no `:` in the line
```

What the block gives is borrowed as what the call lends is: `key` leads into `line` in both
cases, and `line` stays as it is until the last use of `key`. So the block gives something that
is there already, a variable or a part of one. Where the value is of a type that is copied,
any value will do, as in `name, port := parse(s) or { "localhost", 80 }`.

A clause behind the results is about every one of them. Where they borrow from different
places, or where one of them is made for the caller, each result has a clause of its own, and
one without a clause belongs to the caller:

```go
package main

// match lends the part of the line where the word was found, and makes a list of the places
// where it differs in case.
func match(line []byte, word []byte) ([]byte from line, []int) {
	for i := 0; i+len(word) <= len(line); i++ {
		at := []int{}
		same := true
		for k, c := range word {
			d := line[i+k]
			same = same && d|0x20 == c|0x20
			if d != c {
				at = append(at, k)
			}
		}
		if same {
			return line[i : i+len(word)], at
		}
	}
	return []byte{}, []int{}
}

func main() {
	line, word := []byte("GET /Index"), []byte("index")
	found, at := match(line, word)
	word[0] = 'I'
	println(string(found), len(at), string(word))
}
```

```
$ cb run match.cb
Index 1 Index
```

Only `line` stays lent while `found` is used. `word` may change at once, and `at` is a slice
like any other, which the caller may keep, change and give away.

## View structs

A struct holds values that it owns. A `view struct` holds values that others own, so it says
several things about one buffer at once, and copies nothing:

```go
package main

// A Field is a view: name and value are windows of the line that it was cut from.
type Field view struct {
	name  []byte
	value []byte
	at    int
}

// Fields holds the line and how far it was read.
type Fields view struct {
	line []byte
	at   int
}

// Next lends the field that follows. Nothing is copied: a Field borrows the line, which
// Fields borrows itself.
func (f inout Fields) Next() Field? from f {
	for f.at < len(f.line) && f.line[f.at] == ' ' {
		f.at++
	}
	if f.at == len(f.line) {
		return none
	}
	start, equals := f.at, f.at
	for f.at < len(f.line) && f.line[f.at] != ' ' {
		if f.line[f.at] == '=' {
			equals = f.at
		}
		f.at++
	}
	return Field{name: f.line[start:equals], value: f.line[equals+1 : f.at], at: start}
}

func main() {
	line := []byte("user=ada  level=7 host=localhost")
	fields := Fields{line: line}
	longest := fields.Next() or { return }
	for f := fields.Next() {
		println(f.at, string(f.name), string(f.value))
		if len(f.value) > len(longest.value) {
			longest = f
		}
	}
	println("longest:", string(longest.name))
}
```

```
$ cb run words.cb
10 level 7
18 host localhost
longest: host
```

`Next` returns a `Field?`, whose two windows lie in `line`. With `from f` the field borrows
what `f` borrows, and not `f` itself, so `longest` is still there when `f` has read on. A
view whose fields own nothing is copied like a number. One that has a field marked `sink`
owns that part, and is moved:

```go
package main

// A Request is a view of the bytes that were received. The headers are a slice that the
// view owns, and each of them borrows the bytes.
type Header view struct {
	name  []byte
	value []byte
}

type Request view struct {
	path    []byte
	headers sink []Header
}

func index(b []byte, c byte) int? {
	for i := range b {
		if b[i] == c {
			return i
		}
	}
	return none
}

// cut lends the two parts of a slice around a byte.
func cut(b []byte, c byte) ([]byte, []byte) from b {
	i := index(b, c) or { return b, b[:0] }
	return b[:i], b[i+1:]
}

func parse(input []byte) Request {
	path, rest := cut(input, '\n')
	headers := []Header{}
	for len(rest) > 0 {
		line, more := cut(rest, '\n')
		name, value := cut(line, ':')
		headers = append(headers, Header{name: name, value: value})
		rest = more
	}
	return Request{path: path, headers: headers}
}

func (r Request) Header(name string) []byte? from r {
	for i := range r.headers {
		if string(r.headers[i].name) == name {
			return r.headers[i].value
		}
	}
	return none
}

func main() {
	input := []byte("/index\nhost:cblang.dev\naccept:text\n")
	r := parse(input)
	println(string(r.path), len(r.headers))
	if host := r.Header("host") {
		println(string(host))
	}
	println(r.Header("cookie") == none)
}
```

```
$ cb run parse.cb
/index 2
cblang.dev
true
```

`cut` lends two windows of one slice, and `parse` collects them in a slice of views that the
request owns. The clause can be left out where only one parameter could be the source, as in
`parse`.

While a view is in use, what it borrows is left alone, and so is a view of a view:

```go
package main

type Row view struct {
	key   []byte
	value []byte
}

type Page struct {
	data []byte
}

func (p Page) Row(at int, size int) Row {
	return Row{key: p.data[at : at+size], value: p.data[at+size : at+2*size]}
}

func main() {
	p := Page{data: []byte("k1v1k2v2")}
	row := p.Row(4, 2)
	p.data = append(p.data, 'k')
	println(string(row.key))
}
```

```
$ cb build changed.cb
error[E0810]: `p.data` is changed while `row` borrows from `p`
  at changed.cb:19:2
   |
18 |     row := p.Row(4, 2)
   |            ~ the result of `p.Row(4, 2)` borrows `p` here
19 |     p.data = append(p.data, 'k')
   |     ^^^^^^^^^^^^^^^^^^^^^^^^^^^^ `p.data` is changed here
20 |     println(string(row.key))
   |                    ~~~~~~~ `row` is used here, after that
   |
note: while a borrow is in use, what it borrows from may be read, and may not be changed, moved or freed: the borrow would be left with storage that is gone, or that holds another value
note: the function that is called there returns a view of `p`, and what the view refers to is not known here, so that all of `p` stays lent from the call to the last use of the view
help: use `row` for the last time before this: a borrow ends where it is last used
help: or borrow again after the change

cb: found 1 error; run `cb explain E0810` to read more about it
```

In the body of a loop over a function a view is given another value, and is returned, as in
every loop:

```go
package main

import "iter"

type Line view struct {
	text   []byte
	number int
}

func Count(n int) iter.Seq[int] {
	return func(yield func(int) bool) {
		for i := range n {
			if !yield(i) {
				return
			}
		}
	}
}

// longest gives its view another line whenever it meets a longer one.
func longest(texts [][]byte) Line {
	best := Line{text: texts[0]}
	for i := range Count(len(texts)) {
		if len(texts[i]) > len(best.text) {
			best = Line{text: texts[i], number: i}
		}
	}
	return best
}

// find returns out of the loop with what the caller lent.
func find(texts [][]byte, first byte) []byte? from texts {
	for i := range Count(len(texts)) {
		if len(texts[i]) > 0 && texts[i][0] == first {
			return texts[i]
		}
	}
	return none
}

// trim cuts the first bytes of each line, and goes on to the next line itself.
func trim(lines inout []Line, n int) {
	at := &lines[:]
	for range Count(len(lines)) {
		at[0].text = at[0].text[n:]
		at = &at[1:]
	}
}

func main() {
	texts := [][]byte{[]byte("one"), []byte("three"), []byte("four")}
	best := longest(texts)
	println(best.number, string(best.text))
	if t := find(texts, 'f') {
		println(string(t))
	}
	lines := []Line{best, Line{text: texts[2], number: 2}}
	trim(&lines, 2)
	println(string(lines[0].text), string(lines[1].text))
}
```

```
$ cb run lines.cb
1 three
four
ree ur
```

The body is a function that is called once for each turn. Where it moves a borrow of a view
on, as `trim` does, it does not know in the next turn which view that is, nor what the view
borrows. What it takes from there is used in that turn, or given back to the same view, and
is not kept past the turn: `last = at[0]` is refused in the body (E1507), and accepted
behind the loop.

A view is held by a variable, a parameter, a result or another view, by itself or in a slice,
an array or an optional. It is never put where it could outlive its source, and the message
says what to do in its place:

```go
package main

type Line view struct {
	text   []byte
	number int
}

type Index struct {
	lines []Line
}

func first(input []byte) Line {
	return Line{text: input[:4], number: 1}
}

func main() {
	index := Index{lines: []Line{first([]byte("view"))}}
	println(len(index.lines))
}
```

```
$ cb build lost.cb
error[E1503]: the field `lines` of `Index`, which is no view, cannot hold a view
  at lost.cb:9:8
  |
3 | type Line view struct {
  |      ~~~~ `Line` is declared here, as a `view struct`
 ...
9 |     lines []Line
  |           ^^^^^^ a `[]Line` may hold a `Line`, which refers to values that live elsewhere
  |
note: a view must not outlive what it borrows from, so it is held by a variable of a function, a parameter, a result or another view, by itself or in a slice, an array or an optional; a struct that is no view can be kept anywhere, and for any time
help: to keep the data, declare a struct that owns it, and give `Line` a method that returns one: `Own`, by convention, which copies what the view borrows with `clone`
help: or declare `Index` as a view as well, `type Index view struct { ... }`: it is then held to the same rules as `Line`

cb: found 1 error; run `cb explain E1503` to read more about it
```

## Shared values

`shared(v)` takes a value over and gives the first of its owners. A copy is one more owner,
which costs an addition, and the value is freed with the last one. Fields and methods are
reached through it, and a function that takes a `Config` takes a `shared Config` as it is:

```go
package main

type Config struct {
	name   string
	routes map[string]int
}

func (c Config) Port(host string) int {
	return c.routes[host] or { 80 }
}

type Worker struct {
	id  int
	cfg shared Config
}

func describe(c Config) int { return len(c.routes) }

func main() {
	routes := map[string]int{}
	routes["api"] = 8080
	cfg := shared(Config{name: "blue", routes: routes})

	workers := []Worker{}
	for i := range 3 {
		workers = append(workers, Worker{id: i, cfg: cfg})
	}

	// Nobody changes a shared value: a copy of it is changed, and shared.
	next := clone(*cfg)
	next.routes["api"] = 9090
	next.name = "green"
	cfg = shared(next)
	workers[0].cfg = cfg

	for i := range workers {
		println(workers[i].cfg.name, workers[i].cfg.Port("api"), workers[i].cfg.Port("www"))
	}
	println(describe(cfg))
}
```

```
$ cb run config.cb
green 9090 80
blue 8080 80
blue 8080 80
1
```

No owner may change the value, so whoever has one can rely on it, and nothing has to be
locked to read it. A new version is made of a copy, as `next` is here, and the workers that
have the old one keep it. Where Go copies a pointer, the type says `shared`, so the place
where owners are counted is seen in the program.

## Arenas and handles

Two values that refer to each other cannot own each other. An arena owns both, and a handle
says which one is meant:

```go
package main

import "arena"

// A Task knows the one before it and the one after it. Handles are small values that are
// copied, so two tasks can name each other, and neither owns the other.
type Task struct {
	name string
	prev arena.Handle[Task]?
	next arena.Handle[Task]?
}

type Queue struct {
	tasks arena.Arena[Task]
	first arena.Handle[Task]?
	last  arena.Handle[Task]?
}

func (q inout Queue) Add(name string) arena.Handle[Task] {
	h := q.tasks.Insert(Task{name: name, prev: q.last})
	if last := q.last {
		(q.tasks.At(last) or { return h }).next = h
	} else {
		q.first = h
	}
	q.last = h
	return h
}

// Cancel takes a task out of the middle, and is given its handle alone.
func (q inout Queue) Cancel(h arena.Handle[Task]) string? {
	t := q.tasks.Remove(h) or return
	if prev := t.prev {
		(q.tasks.At(prev) or return).next = t.next
	} else {
		q.first = t.next
	}
	if next := t.next {
		(q.tasks.At(next) or return).prev = t.prev
	} else {
		q.last = t.prev
	}
	return t.name
}

func (q Queue) Show() {
	at := q.first
	for h := at {
		t := q.tasks.Get(h) or { return }
		println(t.name)
		at = t.next
	}
}

func main() {
	q := Queue{}
	q.Add("build")
	test := q.Add("test")
	q.Add("ship")
	println(q.Cancel(test) or { "nothing" })
	println(q.Cancel(test) or { "nothing" })
	q.Show()
}
```

```
$ cb run ring.cb
test
nothing
build
ship
```

A `Handle[Task]` is compared, copied and used as the key of a map. It finds nothing once its
value was removed, also when another value has taken the room, so a handle that is out of date
is a `none` that the program answers, and never another task.

## Logs and cursors

A syntax tree is built, then read, and dropped whole. Nothing is taken out of it, so a link
needs no test for a value that is gone. An `arena.Log[Node]` holds the nodes one after the
other, and an `arena.Ref[Node]`, half the size of a pointer, finds one. A Ref always names a
value and has no zero value, so a field of this type cannot be forgotten in a literal. A link
that may be absent is an `arena.Ref[Node]?`, which takes no more room than the Ref:

```go
package main

import "arena"

type Kind enum uint8 {
	Block
	Call
	Name
}

type Node struct {
	kind   Kind
	text   string
	parent arena.Ref[Node]?
	callee arena.Ref[Node]?
	uses   arena.Ref[Symbol]?
}

type Symbol struct {
	name     string
	declared arena.Ref[Node]
}

// A File is the graph: one Log for each type of value.
type File struct {
	nodes   arena.Log[Node]
	symbols arena.Log[Symbol]
}

type NodeAt = arena.Cursor[File, Node]

func (n NodeAt) Depth() int {
	p := n.parent or { return 0 }
	return 1 + p.Depth()
}

// insideCall walks up from a node, as Go does with `n = n.Parent`.
func insideCall(n NodeAt) bool {
	for n.kind != Call {
		n = n.parent or { return false }
	}
	return true
}

func main() {
	f := File{}
	block := f.nodes.Push(Node{kind: Block, text: "{}"})
	decl := f.nodes.Push(Node{kind: Name, text: "print", parent: block})
	call := f.nodes.Push(Node{kind: Call, text: "()", parent: block})
	sym := f.symbols.Push(Symbol{name: "print", declared: decl})
	name := f.nodes.Push(Node{kind: Name, text: "print", parent: call, uses: sym})
	f.nodes.At(call).callee = name

	n := arena.CursorOf(f, name)
	println(insideCall(n), n.Depth())
	println(insideCall(arena.CursorOf(f, decl)))

	c := arena.CursorOf(f, call)
	callee := c.callee or { return }
	symbol := callee.uses or { return }
	println(callee.text, symbol.name, symbol.declared.Depth(), symbol.declared == n)

	// The Table keeps what is learned later beside the nodes.
	count := arena.Table[Symbol, int]{}
	for r := range f.nodes.Refs() {
		s := f.nodes.Get(r).uses or { continue }
		count.AtOr(s, 0) += 1
	}
	println(count.Get(sym) or { 0 })
}
```

```
$ cb run tree.cb
true 2
false
print print 1 false
1
```

`CursorOf(f, name)` is the place of a node in the file. A cursor has the fields and the
methods of the value that it is at. What Go declares as `parent *Node` is declared as an
`arena.Ref[Node]?` and read as a cursor or none, and `n = n.parent or { return false }` walks
on. Two cursors are equal when they are the same place, as two pointers are. A cursor borrows
the file, so the tree does not change while it is walked; `arena.RefOf(n)` gives the Ref,
which borrows nothing and is what a map or another node keeps.

`Depth` is a method of the cursor and not of the node, since a node alone does not know the
tree it is in. A `Table` keeps a value beside each value of a Log, here the number of uses of
a symbol, so that a pass over the tree adds to it without a field in every node.

## Slices that are emptied, and names for families of types

```go
package main

type Pair[K any, V any] struct {
	key   K
	value V
}

// Another name for each type of a family.
type Named[V any] = Pair[string, V]

type Shape struct {
	name  string
	sides []int
}

func main() {
	stack := []Shape{}
	stack = append(stack, Shape{name: "square", sides: []int{2, 2, 2, 2}})
	stack = append(stack, Shape{name: "triangle", sides: []int{3, 4, 5}})

	// pop moves the last element out of a slice, or gives none.
	for s := pop(&stack) {
		println(s.name, len(s.sides))
	}
	println(len(stack))

	n := Named[int]{key: "level", value: 7}
	println(n.key, n.value)
}
```

```
$ cb run small.cb
triangle 3
square 4
0
level 7
```

`pop(&stack)` gives an optional, so a loop runs until the slice is empty. An element that is
moved cannot be read out of a slice as `stack[len(stack)-1]`, which would leave two owners.

## Not there yet

Each of the following is reported as not supported yet, with a message of its own (E0199):

* Methods of a cursor over a graph with type parameters.
* A view in a result with a name.
* A `from` clause that names a field of a view, and one on a result with a name.
* A clause of its own for a function value, or for a place that may be absent, that is one of
  several results.

A value that several owners change needs a lock, and comes with the runtime for goroutines.

Previous: [Milestone 8, Generics](08-generics.md).
