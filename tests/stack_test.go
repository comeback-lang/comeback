package tests

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/toolchain"
)

// overflow is what every report of a stack that is used up starts with, on a stack of
// 256 KB, and endless the note of one where a function calls itself.
const (
	overflow = "fatal error: stack overflow: a goroutine may use 256 KB of stack\n"
	endless  = "note: most often a function calls itself without end; a program that needs more stack is built with `--stack-size=2MB`\n"

	replacedPanics = `while this panic was on its way:
  at replaced.cb:17:3, in main.load.func1
  called from replaced.cb:20:1, in main.load (running its deferred calls)
which had replaced this one:
  at replaced.cb:19:16, in main.load
`
)

// deepPrograms use up their stack, each in a way of its own. The report is written without
// the lines that stand in it already, since how many calls a stack holds is not the same on
// every machine. Where the functions of several types call each other, any of them may be the
// one that meets the end, and also names the others that the report may have in place of the
// one that is written. What a function does with the result of its own call is more than one sum:
// with -O a recursion that only adds to it is a loop, which takes no stack (see
// TestARecursionThatOnlyAddsIsALoop).
var deepPrograms = []struct {
	name, source, stdout, stderr string
	optimized, printed           string // what stderr and stdout are with -O, where stderr differs
	also                         []string
}{
	{name: "small", source: `func count(n int) int {
	return count(n+1)*2 + 1
}

func main() {
	println("start")
	println(count(0))
}
`, stdout: "start\n", stderr: overflow + `  at small.cb:3:1, in main.count
  called from inside main.count, which starts at small.cb:3:1
  (calls)
  called from inside main.main, which starts at small.cb:7:1
` + endless},
	{name: "middle", source: `func sum(n int, xs inout [700]int) int {
	var a [700]int
	for i := range a {
		a[i] = xs[i] + n
	}
	return sum(n+1, &a) + a[n%700]
}

func main() {
	var a [700]int
	println(sum(0, &a))
}
`, stderr: overflow + `  at middle.cb:3:1, in main.sum
  called from middle.cb:8:9, in main.sum
  called from middle.cb:13:10, in main.main
` + endless},
	{name: "mutual", source: `func even(n int, m map[int]int) int {
	return odd(n+1, m) + (m[n] or { 0 })
}

func odd(n int, m map[int]int) int {
	return even(n+1, m) + (m[n] or { 1 })
}

func main() {
	println(even(0, map[int]int{1: 2}))
}
`, stderr: overflow + `  at mutual.cb:3:1, in main.even
  called from inside main.odd, which starts at mutual.cb:7:1
  called from inside main.even, which starts at mutual.cb:3:1
  (calls)
  called from inside main.main, which starts at mutual.cb:11:1
` + endless, optimized: overflow + `  at mutual.cb:3:1, in main.even
  called from inside main.even, which starts at mutual.cb:3:1
  (calls)
  called from inside main.main, which starts at mutual.cb:11:1
` + endless},
	{name: "interface", source: `type Visitor interface {
	Visit(n int, v Visitor) int
}

type counter struct{ step int }

func (c counter) Visit(n int, v Visitor) int {
	return v.Visit(n+c.step, v) + n
}

func main() {
	println(counter{step: 1}.Visit(0, counter{step: 2}))
}
`, stderr: overflow + `  at interface.cb:9:1, in main.counter.Visit
  called from interface.cb:10:9, in main.counter.Visit
  (calls)
  called from interface.cb:14:10, in main.main
` + endless},
	{name: "value", source: `type Step func(n int, next Step) int

func main() {
	k := 3
	f := func(n int, next Step) int { return next(n+k, next) + 1 }
	println(f(0, f))
}
`, stderr: overflow + `  at value.cb:7:7, in main.main.func1
  called from value.cb:7:43, in main.main.func1
  (calls)
  called from value.cb:8:10, in main.main
` + endless},
	{name: "method", source: `type point struct{ x int }

func (p point) leave(n int) {
	next := p.leave
	if n >= 0 {
		next(n + p.x)
	}
	panic("never")
}

func main() {
	point{x: 1}.leave(0)
}
`, stderr: overflow + `  at method.cb:5:1, in main.point.leave
  called from method.cb:8:3, in main.point.leave
  (calls)
  called from method.cb:14:2, in main.main
` + endless},
	// A line is printed behind each call, so that none of them is a jump with -O, which would
	// take no stack.
	{name: "deferred", source: `func again(n int) {
	defer println("left", n)
	defer again(n + 1)
	if n == 3 {
		println("three")
	}
}

func main() {
	again(0)
	println("back")
}
`, stdout: "three\n", stderr: overflow + `  at deferred.cb:3:1, in main.again
  called from inside main.again, which starts at deferred.cb:3:1
  (calls)
  called from inside main.main, which starts at deferred.cb:11:1
` + endless},
	// No deferred call runs, and nothing recovers: an overflow is no panic.
	{name: "recovered", source: `func down(n int) int {
	return down(n+1)*2 + n
}

func main() {
	defer println("deferred")
	defer func() {
		if r := recover(); r != none {
			println("recovered")
		}
	}()
	println(down(0))
}
`, stderr: overflow + `  at recovered.cb:3:1, in main.down
  called from inside main.down, which starts at recovered.cb:3:1
  (calls)
  called from inside main.main, which starts at recovered.cb:7:1
` + endless},
	// The report of a panic calls the method Error of its value.
	{name: "report", source: `type deep struct{ n int }

func (d deep) Error() string {
	return deep{n: d.n + 1}.Error() + "."
}

func main() {
	println("start")
	panic(deep{n: 1})
}
`, stdout: "start\n", stderr: overflow + `  at report.cb:5:1, in main.deep.Error
  called from inside main.deep.Error, which starts at report.cb:5:1
  (calls)
` + endless + `the text was for this panic:
  at report.cb:11:2, in main.main
`},
	// A cleanup method runs since a panic is on its way, which is what went wrong first.
	{name: "cleanup", source: `func walk(n int) int {
	return walk(n+1)*2 + n
}

type conn struct{ open bool }

func (c inout conn) cleanup() {
	println("closing", walk(0))
}

func load(items []int) int {
	c := conn{open: true}
	println(c.open)
	return items[7]
}

func main() {
	println(load([]int{1, 2, 3}))
}
`, stdout: "true\n", stderr: overflow + `  at cleanup.cb:3:1, in main.walk
  called from inside main.walk, which starts at cleanup.cb:3:1
  (calls)
  called from inside main.conn.cleanup, which starts at cleanup.cb:9:1
  called from inside main.load, which starts at cleanup.cb:13:1
  called from cleanup.cb:20:10, in main.main
` + endless + `while this panic was on its way:
  at cleanup.cb:16:15, in main.load
`, optimized: overflow + `  at cleanup.cb:3:1, in main.walk
  called from inside main.walk, which starts at cleanup.cb:3:1
  (calls)
  called from cleanup.cb:20:10, in main.main
` + endless + `while this panic was on its way:
  at cleanup.cb:16:15, in main.load
`},
	// No frame of 16 KB fills a stack alone.
	{name: "row", source: `func sum(n int, xs []int) int {
	var row [4000]int
	row[n%4000] = xs[0]
	return sum(n+1, xs) + row[(n+1)%4000]
}

func main() {
	println(sum(0, []int{1}))
}
`, stderr: "fatal error: stack overflow: `main.sum` needs SIZE bytes of stack, and less is left of the 256 KB that a goroutine may use\n" + `  at row.cb:3:1, in main.sum
  called from row.cb:6:9, in main.sum
  called from row.cb:10:10, in main.main
` + "note: a program that needs more stack is built with `--stack-size=512KB`\n"},
	{name: "first", source: `var total = count(0)

func count(n int) int {
	return count(n+1)*2 + n
}

func main() {
	println("never", total)
}
`, stderr: overflow + `  at first.cb:5:1, in main.count
  called from inside main.count, which starts at first.cb:5:1
  (calls)
  called from inside main, setting its package variables, which starts at first.cb:3:5
` + endless},
	{name: "generic", source: `func walk[T any](x T, n int) int {
	return walk(x, n+1)*2 + n
}

func main() {
	println(walk("a", 1))
}
`, stderr: overflow + `  at generic.cb:3:1, in main.walk[string]
  called from inside main.walk[string], which starts at generic.cb:3:1
  (calls)
  called from inside main.main, which starts at generic.cb:7:1
` + endless},
	// A chain that goes through an array is freed by calls. One through the fields is not (the
	// run case tree_freed_in_a_loop).
	{name: "freed", also: []string{"`*Tree`", "`*Tree?`", "`[2](*Tree?)`"}, source: `type Tree struct {
	sides [2](*Tree?)
}

func main() {
	t := Tree{sides: [2](*Tree?){none, none}}
	for i := range 100000 {
		if i%2 == 0 {
			t = Tree{sides: [2](*Tree?){new(t), none}}
		} else {
			t = Tree{sides: [2](*Tree?){none, new(t)}}
		}
	}
	println("made")
}
`, stdout: "made\n", stderr: overflow + "  inside main.main, which starts at freed.cb:7:1 (freeing a `Tree`)\n" +
		"note: what a value owns is freed before the value, so a long chain of values takes much stack; a program that needs more stack is built with `--stack-size=2MB`\n"},
	{name: "copied", also: []string{"`*Tree`", "`*Tree?`"}, source: `type Tree struct {
	left, right *Tree?
}

func main() {
	t := Tree{left: none, right: none}
	for i := range 100000 {
		if i%2 == 0 {
			t = Tree{left: new(t), right: none}
		} else {
			t = Tree{left: none, right: new(t)}
		}
	}
	u := clone(t)
	println(u.left != none)
}
`, stderr: overflow + "  inside main.main, which starts at copied.cb:7:1 (copying a `Tree`)\n" +
		"note: what a value owns is copied with the value, so a long chain of values takes much stack; a program that needs more stack is built with `--stack-size=2MB`\n"},
	// With -O the comparison takes no stack, and the end of the values does.
	{name: "compared", printed: "true\n", optimized: overflow + "  inside main.main, which starts at compared.cb:13:1 (freeing a `Box`)\n" +
		"note: what a value owns is freed before the value, so a long chain of values takes much stack; a program that needs more stack is built with `--stack-size=2MB`\n", source: `type Box struct{ in any }

func boxes(n int) any {
	var x any = 1
	for range n {
		x = Box{in: x}
	}
	return x
}

func main() {
	a, b := boxes(20000), boxes(20000)
	println(a == b)
}
`, stderr: overflow + "  at compared.cb:15:10, in main.main (comparing two values of the type `Box`)\n" +
		"note: values are compared with all that they hold, so a long chain of values takes much stack; a program that needs more stack is built with `--stack-size=2MB`\n"},
	// Two types of one form have one function that compares their values.
	{name: "named", source: `type Box struct{ in any }

type Crate Box

func crates(n int) any {
	var x any = 1
	for range n {
		x = Crate{in: x}
	}
	return x
}

func main() {
	println(Box{in: 1} == Box{in: 2})
	a, b := crates(20000), crates(20000)
	println(a == b)
}
`, stdout: "false\n", printed: "true\n", stderr: overflow + "  at named.cb:18:10, in main.main (comparing two values)\n" +
		"note: values are compared with all that they hold, so a long chain of values takes much stack; a program that needs more stack is built with `--stack-size=2MB`\n",
		optimized: overflow + "  inside main.main, which starts at named.cb:15:1 (freeing a value)\n" +
			"note: what a value owns is freed before the value, so a long chain of values takes much stack; a program that needs more stack is built with `--stack-size=2MB`\n"},
	{name: "hashed", source: `type Box struct{ in any }

func boxes(n int) any {
	var x any = 1
	for range n {
		x = Box{in: x}
	}
	return x
}

func main() {
	m := map[any]int{}
	m[boxes(20000)] = 1
	println(len(m))
}
`, printed: "1\n", optimized: overflow + "  inside main.main, which starts at hashed.cb:13:1 (freeing a `Box`)\n" +
		"note: what a value owns is freed before the value, so a long chain of values takes much stack; a program that needs more stack is built with `--stack-size=2MB`\n", stderr: overflow + "  at hashed.cb:15:4, in main.main (hashing a `Box`)\n" +
		"note: a value is hashed with all that it holds, so a long chain of values takes much stack; a program that needs more stack is built with `--stack-size=2MB`\n"},
	// With -O the last call of main is a jump, and its frame is not there any more.
	{name: "captured", optimized: overflow + "note: what a value owns is freed before the value, so a long chain of values takes much stack; a program that needs more stack is built with `--stack-size=2MB`\n", source: `func add(f sink func() int) func() int {
	return func() int { return f() + 1 }
}

func main() {
	f := add(func() int { return 0 })
	for range 100000 {
		f = add(f)
	}
	println("made")
}
`, stdout: "made\n", stderr: overflow + "  inside main.main, which starts at captured.cb:7:1 (freeing a `func() int`)\n" +
		"note: what a value owns is freed before the value, so a long chain of values takes much stack; a program that needs more stack is built with `--stack-size=2MB`\n"},
	// The text of a panic takes the stack, and that panic came while another was on its way.
	{name: "earlier", source: `type deep struct{ n int }

func (d deep) Error() string {
	return deep{n: d.n + 1}.Error() + "."
}

type conn struct{ open bool }

func (c inout conn) cleanup() {
	fails()
}

func fails() {
	panic(deep{n: 1})
}

func load(items []int) int {
	c := conn{open: true}
	println(c.open)
	return items[7]
}

func main() {
	println(load([]int{1, 2, 3}))
}
`, stdout: "true\n", stderr: "fatal error: a panic left the cleanup method `main.conn.cleanup`\n" + overflow + `  at earlier.cb:5:1, in main.deep.Error
  called from inside main.deep.Error, which starts at earlier.cb:5:1
  (calls)
  called from earlier.cb:16:2, in main.fails
  called from earlier.cb:12:2, in main.conn.cleanup
  called from earlier.cb:22:15, in main.load (freeing a ` + "`conn`)" + `
  called from earlier.cb:26:10, in main.main
` + endless + `the text was for this panic:
  at earlier.cb:16:2, in main.fails
while this panic was on its way:
  at earlier.cb:22:15, in main.load
`},
	// The panic that was on its way had taken the place of another one.
	{name: "replaced", source: `type conn struct{ open bool }

func (c inout conn) cleanup() {
	println(again(1))
}

func again(n int) int {
	return again(n+1)*2 + 1
}

func load(items []int) {
	c := conn{open: true}
	println(c.open)
	defer func() {
		panic("not closed")
	}()
	println(items[7])
}

func main() {
	load([]int{1, 2, 3})
}
`, stdout: "true\n", stderr: overflow + `  at replaced.cb:9:1, in main.again
  called from inside main.again, which starts at replaced.cb:9:1
  (calls)
  called from inside main.conn.cleanup, which starts at replaced.cb:5:1
  called from inside main.load, which starts at replaced.cb:13:1
  called from replaced.cb:23:2, in main.main
` + endless + replacedPanics, optimized: overflow + `  at replaced.cb:9:1, in main.again
  called from inside main.again, which starts at replaced.cb:9:1
  (calls)
  called from replaced.cb:23:2, in main.main
` + endless + replacedPanics},
	{name: "routine", source: `import "runtime"

type worker struct {
	id int
}

func (w worker) down(n int) int {
	if n < 1000 && n%50 == 0 {
		runtime.Yield()
	}
	return w.down(n+1)*2 + 1
}

func main() {
	go worker{id: 1}.down(1)
	println("main goes on")
	for {
		runtime.Yield()
	}
}
`, stdout: "main goes on\n", stderr: overflow + `  at routine.cb:9:1, in main.worker.down
  called from inside main.worker.down, which starts at routine.cb:9:1
  (calls)
  started at routine.cb:17:2, in main.main
` + endless},
	{name: "nested", also: []string{"`map[string]Dir`"}, source: `type Dir struct {
	name string
	dirs map[string]Dir
}

func main() {
	d := Dir{name: "a", dirs: map[string]Dir{}}
	for range 20000 {
		d = Dir{name: "b", dirs: map[string]Dir{"c": d}}
	}
	println("made")
}
`, stdout: "made\n", stderr: overflow + "  inside main.main, which starts at nested.cb:8:1 (freeing a `Dir`)\n" +
		"note: what a value owns is freed before the value, so a long chain of values takes much stack; a program that needs more stack is built with `--stack-size=2MB`\n"},
}

var (
	callsBetween = regexp.MustCompile(`(?m)^  \(\d+ calls in between\)$`)
	bytesNeeded  = regexp.MustCompile("` needs \\d+ bytes")
)

// distinct returns a text without the lines that stand in it further up, and without the size
// of a frame.
func distinct(text string) string {
	seen := map[string]bool{}
	out := ""
	text = bytesNeeded.ReplaceAllString(text, "` needs SIZE bytes")
	for _, line := range strings.SplitAfter(callsBetween.ReplaceAllString(text, "  (calls)"), "\n") {
		if !seen[line] {
			seen[line] = true
			out += line
		}
	}
	return out
}

// aboutTheSource matches the warnings that cb gives ahead of what a program says.
var aboutTheSource = regexp.MustCompile("(?s)^warning\\[W.*?\ncb: found [0-9]+ warnings?; run `cb explain W[0-9]+` [^\n]*\n")

// behindWarnings returns what a program said, without the warnings of cb about it: most programs here call
// themselves on every way through a function, of which cb tells when it compiles them.
func behindWarnings(said string) string {
	return aboutTheSource.ReplaceAllString(said, "")
}

// TestStackOverflowIsReported: a program whose calls go too deep ends with a message and a
// trace, however it got there, and never with a signal.
func TestStackOverflowIsReported(t *testing.T) {
	whole(t)
	if os.Getenv("CB_GOLDEN") == "" {
		t.Skip("golden suite is off; run `just golden`")
	}
	run := runner(os.Getenv("CB_BIN"))
	for _, p := range deepPrograms {
		for _, optimize := range []bool{false, true} {
			name, stdout, want := p.name, p.stdout, p.stderr
			args := []string{"run", "--stack-size=256KB"}
			if optimize {
				name += " -O"
				args = append(args, "-O")
				if p.optimized != "" {
					stdout, want = p.stdout+p.printed, p.optimized
				}
			}
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				path := filepath.Join(t.TempDir(), p.name+".cb")
				if err := os.WriteFile(path, []byte("package main\n\n"+p.source), 0o644); err != nil {
					t.Fatal(err)
				}
				res, err := run(append(args, path))
				if err != nil {
					t.Fatal(err)
				}
				got := distinct(behindWarnings(res.Stderr))
				for _, name := range p.also {
					if written := regexp.MustCompile("`[^` ]*(Tree|Dir)`").FindString(want); !strings.Contains(got, written) {
						got = strings.Replace(got, name, written, 1)
					}
				}
				if p.name == "mutual" && got != want {
					// Which of the two is at the end when the stack is depends on their frames, and
					// so on the processor and on clang.
					want = strings.NewReplacer("main.even", "main.odd", "main.odd", "main.even", "mutual.cb:3:1", "mutual.cb:7:1", "mutual.cb:7:1", "mutual.cb:3:1").Replace(want)
				}
				if res.Exit != 2 || res.Stdout != stdout || got != want {
					t.Errorf("status %d, stdout %q, want 2 and %q\n%s\nwant\n%s", res.Exit, res.Stdout, stdout, got, want)
				}
			})
		}
	}
}

// TestARecursionThatOnlyAddsIsALoop: a function that calls itself last, or only adds to what its own
// call returns, takes no stack in a program built with -O. The same program without -O uses its stack
// up, and says so.
func TestARecursionThatOnlyAddsIsALoop(t *testing.T) {
	if os.Getenv("CB_GOLDEN") == "" {
		t.Skip("golden suite is off; run `just golden`")
	}
	path := filepath.Join(t.TempDir(), "deep.cb")
	source := `package main

func count(n int) int {
	if n == 0 {
		return 0
	}
	return count(n-1) + 1
}

func last(n int, sum int) int {
	if n == 0 {
		return sum
	}
	return last(n-1, sum+n)
}

func main() {
	println(last(1000000, 0), count(1000000))
}
`
	if err := os.WriteFile(path, []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	run := runner(os.Getenv("CB_BIN"))
	res, err := run([]string{"run", "--stack-size=256KB", "-O", path})
	if err != nil || res.Exit != 0 || res.Stdout != "500000500000 1000000\n" {
		t.Errorf("with -O: %v, status %d, printed %q\n%s", err, res.Exit, res.Stdout, res.Stderr)
	}
	res, err = run([]string{"run", "--stack-size=256KB", path})
	if err != nil || res.Exit != 2 || !strings.HasPrefix(res.Stderr, overflow) || !strings.HasSuffix(res.Stderr, endless) {
		t.Errorf("without -O: %v, status %d\n%s", err, res.Exit, distinct(res.Stderr))
	}
}

// chainOfMaps copies a map that holds one that holds one, and has a variable that lets the
// chain start further down.
const chainOfMaps = `package main

type Dir struct {
	dirs map[int]Dir
}

func work() {
	d := Dir{dirs: map[int]Dir{}}
	for range 20000 {
		d = Dir{dirs: map[int]Dir{1: d}}
	}
	other := clone(d)
	println(len(other.dirs))
}

func main() {
	var down [WORDS]int
	down[1] = 1
	work()
	println(down[1])
}
`

// chainOfConns frees a chain whose values have a cleanup method, which may panic: a function
// that frees one has a pad, and the method itself may be what meets the end of the stack.
const chainOfConns = `package main

type Conn struct {
	next any
	id   int
	list []int
}

func (c inout Conn) cleanup() {
	c.list = append(c.list, c.id)
	if c.list[0] < 0 {
		panic("no")
	}
}

func work() {
	var x any = 1
	for i := range 20000 {
		x = Conn{next: x, id: i, list: []int{}}
	}
}

func main() {
	var down [WORDS]int
	down[1] = 1
	work()
	println(down[1])
}
`

// TestReportNamesTheValues: whichever function of a chain meets the end of the stack, also one
// that knows no type, as those that work on every map, the report says what the chain is of.
func TestReportNamesTheValues(t *testing.T) {
	whole(t)
	if os.Getenv("CB_GOLDEN") == "" {
		t.Skip("golden suite is off; run `just golden`")
	}
	for _, test := range []struct{ name, source, said string }{
		{"maps", chainOfMaps, "  inside main\\.work, which starts at maps\\.cb:7:1 \\(copying a `(Dir|map\\[int\\]Dir)`\\)\n  called from .*\nnote: what a value owns is copied with the value, "},
		{"conns", chainOfConns, "(  at conns\\.cb:9:1, in main\\.Conn\\.cleanup\n  called from|  at) conns\\.cb:21:1, in main\\.work \\(freeing a `Conn`\\)\n  called from .*\nnote: what a value owns is freed before the value, "},
	} {
		said := regexp.MustCompile("^" + overflow + test.said)
		for words := 2; words < 40; words += 4 {
			t.Run(test.name+" "+strconv.Itoa(words), func(t *testing.T) {
				t.Parallel()
				path := filepath.Join(t.TempDir(), test.name+".cb")
				if err := os.WriteFile(path, []byte(strings.Replace(test.source, "WORDS", strconv.Itoa(words), 1)), 0o644); err != nil {
					t.Fatal(err)
				}
				res, err := runner(os.Getenv("CB_BIN"))([]string{"run", "--stack-size=256KB", path})
				if err != nil {
					t.Fatal(err)
				}
				if res.Exit != 2 || !said.MatchString(res.Stderr) {
					t.Errorf("status %d\n%s", res.Exit, res.Stderr)
				}
			})
		}
	}
}

// TestNoteOfARecursion: where a function that calls itself meets the end of the stack while it
// frees a value, the note is on the calls and not on the value. Each call of the first program
// frees a chain that takes far more stack than the call, so that is where the end is met. Those
// of the second have an array, and few of them fill the stack.
func TestNoteOfARecursion(t *testing.T) {
	whole(t)
	if os.Getenv("CB_GOLDEN") == "" {
		t.Skip("golden suite is off; run `just golden`")
	}
	many := `package main

type Box struct{ in any }

func chain(n int) any {
	var x any = 1
	for range n {
		x = Box{in: x}
	}
	return x
}

func walk(n int) int {
	look(chain(100))
	return walk(n+1)*2 + 1
}

func look(x any) {}

func main() {
	println(walk(0))
}
`
	few := `package main

func walk(n int, xs []int) int {
	var row [700]int
	row[n%700] = xs[0]
	m := map[string]any{"a": n}
	if len(m) == 0 {
		return 0
	}
	delete(m, "a")
	return walk(n+1, xs) + row[(n+1)%700]
}

func main() {
	println(walk(0, []int{1}))
}
`
	for _, source := range []string{many, few} {
		path := filepath.Join(t.TempDir(), "walk.cb")
		if err := os.WriteFile(path, []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
		for _, args := range [][]string{{"run", "--stack-size=256KB"}, {"run", "--stack-size=256KB", "-O"}} {
			res, err := runner(os.Getenv("CB_BIN"))(append(args, path))
			if err != nil {
				t.Fatal(err)
			}
			if res.Exit != 2 || !strings.HasPrefix(behindWarnings(res.Stderr), overflow) || !strings.HasSuffix(res.Stderr, endless) || strings.Contains(res.Stderr, "calls in between") != (source == many) {
				t.Errorf("%v: status %d\n%s", args, res.Exit, distinct(res.Stderr))
			}
		}
	}
}

// twoLarge holds much in a function and calls one that needs more.
const twoLarge = `package main

func outer(n int) int {
	var row [100000]int
	row[n] = n
	return inner(n) + row[n]
}

func inner(n int) int {
	var row [230000]int
	row[n] = n
	return row[n] + row[0]
}

func main() {
	println(outer(3))
}
`

// TestProposedStackIsEnough: the size that a report proposes for a large frame holds what the
// calls before it have taken too, also with the address sanitizer, whose stacks are larger. No
// size is proposed where none is enough.
func TestProposedStackIsEnough(t *testing.T) {
	whole(t)
	if os.Getenv("CB_GOLDEN") == "" {
		t.Skip("golden suite is off; run `just golden`")
	}
	run := runner(os.Getenv("CB_BIN"))
	proposed := regexp.MustCompile("is built with `(--stack-size=[0-9]+[KMG]B)`\n$")
	for _, test := range []struct {
		name, inner string // how many numbers the second function holds
		flags       []string
		enough      bool
	}{
		{"fits", "230000", []string{"--stack-size=1MB"}, true},
		{"fits -O", "230000", []string{"--stack-size=1MB", "-O"}, true},
		{"fits, watched", "425000", []string{"--stack-size=256KB", "--sanitize=address"}, true},
		{"never", "190000000", []string{"--stack-size=1MB"}, false},
		{"never, watched", "190000000", []string{"--stack-size=64MB", "--sanitize=address"}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "large.cb")
			if err := os.WriteFile(path, []byte(strings.Replace(twoLarge, "230000", test.inner, 1)), 0o644); err != nil {
				t.Fatal(err)
			}
			args := append([]string{"run"}, test.flags...)
			res, err := run(append(append([]string{}, args...), path))
			if err != nil || res.Exit != 2 {
				t.Fatalf("%v, status %d, want 2\n%s", err, res.Exit, res.Stderr)
			}
			size := proposed.FindStringSubmatch(res.Stderr)
			if !test.enough {
				if size != nil || !strings.Contains(res.Stderr, "no stack is larger than 1 GB") {
					t.Errorf("a frame that no stack holds is reported so:\n%s", res.Stderr)
				}
				return
			}
			if size == nil {
				t.Fatalf("no size is proposed:\n%s", res.Stderr)
			}
			args[1] = size[1]
			res, err = run(append(append([]string{}, args...), path))
			if err != nil || res.Exit != 0 || res.Stdout != "6\n" {
				t.Errorf("with %s: %v, status %d\n%s", size[1], err, res.Exit, res.Stderr)
			}
		})
	}
}

// mergedFrames is a program with twenty functions of 6 KB each, which call one another and
// which clang merges into one with -O, called from a recursion that ends where the argument
// says. The numbers keep clang from working any of it out.
func mergedFrames() string {
	return "package main\n\n" + twenty("f0") + `func deep(n int, xs inout [700]int) int {
	if n == 0 {
		return f0(3, &xs)
	}
	return deep(n-1, &xs) + xs[n%700]
}

func main() {
	var xs [700]int
	for n := range 100 {
		println(deep(n*500, &xs) > 0)
	}
}
`
}

// TestMergedFramesAreAskedFor: what clang makes of the frames is compared with what cb
// counted. Here twenty frames of 6 KB, none of which is large, become one of 112 KB, which
// would be entered above the limit and end far below it.
func TestMergedFramesAreAskedFor(t *testing.T) {
	whole(t)
	if os.Getenv("CB_GOLDEN") == "" {
		t.Skip("golden suite is off; run `just golden`")
	}
	run := runner(os.Getenv("CB_BIN"))
	dir := t.TempDir()
	path := filepath.Join(dir, "merged.cb")
	if err := os.WriteFile(path, []byte(mergedFrames()), 0o644); err != nil {
		t.Fatal(err)
	}
	large := regexp.MustCompile("^fatal error: stack overflow: `main\\.f0` needs 1[12][0-9]{4} bytes of stack, and less is left of the 1 MB that a goroutine may use\n  at merged.cb:3:1, in main.f0\n  called from ")
	small := regexp.MustCompile("^fatal error: stack overflow: a goroutine may use 1 MB of stack\n  at merged.cb:")
	for _, optimize := range []bool{false, true} {
		args, want := []string{"run"}, small
		if optimize {
			args, want = append(args, "-O"), large
		}
		res, err := run(append(args, path))
		if err != nil {
			t.Fatal(err)
		}
		if res.Exit != 2 || !want.MatchString(res.Stderr) {
			t.Errorf("optimized: %v: status %d, and the report is\n%s", optimize, res.Exit, res.Stderr[:min(len(res.Stderr), 600)])
		}
	}
}

// framesPrograms call something at every tenth depth of a recursion, up to the depth that the
// stack does not hold. Each has large frames one after the other where cb did not write them
// so: in functions that pass a call on, or since clang merged many into one. A frame that no
// check saw would come to the guard, and its report would blame a function of C.
var framesPrograms = []struct{ name, source, call string }{
	// The function that runs the deferred call, which holds the result that nobody reads, the
	// one of the method table, which copies the receiver, and the method.
	{"deferred", `type Big struct{ a [1000]int }

type Summer interface {
	Sum(n int) Big
}

func (b Big) Sum(n int) Big {
	r := b
	r.a[n%1000] = n
	return r
}

func call(s Summer, n int) int {
	defer s.Sum(n)
	return n + 1
}
`, "call(Big{}, n)"},
	// Merged into the function that runs a deferred literal.
	{"literal", twenty("f0") + `
func call(n int, xs inout [700]int) int {
	defer func() {
		if f0(n, &xs) == 77 {
			println("never")
		}
	}()
	return n + 1
}
`, "call(n, &xs)"},
	// Merged into the function that frees a value.
	{"cleanup", twenty("f0") + `
type held struct{ n int }

func (h inout held) cleanup() {
	var xs [700]int
	if f0(h.n, &xs) == 77 {
		println("never")
	}
}

func call(n int) int {
	hs := []held{held{n: n}, held{n: n + 1}}
	return len(hs)
}
`, "call(n)"},
	// Names that are no plain ASCII are written in two ways.
	{"name", twenty("größe"), "größe(n, &xs)"},
	// The entry that a map gives up is freed from a copy.
	{"entry", `type Row struct {
	a    [5000]int
	name string
}

func call(n int, m inout map[int]Row) int {
	delete(m, n)
	return len(m)
}
`, "call(n, &m)"},
}

// twenty returns twenty functions with frames of 6 KB, of which each calls the next one.
func twenty(first string) string {
	var b strings.Builder
	name := first
	for i := range 20 {
		b.WriteString("func " + name + "(n int, xs inout [700]int) int {\n\tvar own [700]int\n\tfor i := range own {\n\t\town[(i*n)%700] = xs[i] + i\n\t}\n")
		name = "f" + strconv.Itoa(i+1)
		if i < 19 {
			b.WriteString("\tm := " + name + "(n+1, &own)\n")
		} else {
			b.WriteString("\tm := n\n")
		}
		b.WriteString("\treturn own[m%700] + xs[(m+1)%700]\n}\n\n")
	}
	return b.String()
}

// TestLargeFramesInARow: whatever stands at the end of the stack, a check sees it.
func TestLargeFramesInARow(t *testing.T) {
	whole(t)
	if os.Getenv("CB_GOLDEN") == "" {
		t.Skip("golden suite is off; run `just golden`")
	}
	run := runner(os.Getenv("CB_BIN"))
	for _, p := range framesPrograms {
		for _, flags := range [][]string{{}, {"-O"}} {
			t.Run(strings.Join(append([]string{p.name}, flags...), " "), func(t *testing.T) {
				t.Parallel()
				text := "package main\n\n" + p.source + `
func deep(n int, d int) int {
	if d == 0 {
		SETUP
		return CALL
	}
	return deep(n+1, d-1) + n%2
}

func main() {
	for d := range 1000 {
		if deep(d, d*10) == -1 {
			println("never")
		}
	}
	println("all")
}
`
				setup := "var xs [700]int"
				if !strings.Contains(p.call, "xs") {
					setup = "m := map[int]Row{n: Row{name: \"x\"}}"
					if !strings.Contains(p.call, "&m") {
						setup = ""
					}
				}
				text = strings.Replace(strings.Replace(text, "SETUP", setup, 1), "CALL", p.call, 1)
				path := filepath.Join(t.TempDir(), p.name+".cb")
				if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
				res, err := run(append(append([]string{"run", "--stack-size=256KB"}, flags...), path))
				if err != nil {
					t.Fatal(err)
				}
				if res.Exit != 2 || res.Stdout != "" || !strings.HasPrefix(res.Stderr, "fatal error: stack overflow: ") || strings.Contains(res.Stderr, "a function of C") || !strings.Contains(res.Stderr, "\nnote: ") {
					t.Errorf("status %d, stdout %q, and the report is\n%s", res.Exit, res.Stdout, res.Stderr[:min(len(res.Stderr), 1500)])
				}
			})
		}
	}
}

// earlyHandler is a library of C that asks for the signal of a fault before a program starts, as
// one does that reports crashes.
const earlyHandler = `#include <signal.h>
#include <string.h>
#include <unistd.h>

static void ran(int number, siginfo_t *about, void *context) {
	if (about->si_addr == (void *)8 && about->si_code > 0) {
		write(2, "seen in C\n", 10);
	}
	_exit(77);
}

__attribute__((constructor)) static void start(void) {
	struct sigaction a;
	memset(&a, 0, sizeof a);
	a.sa_sigaction = ran;
	a.sa_flags = SA_SIGINFO;
	sigaction(SIGSEGV, &a, 0);
	sigaction(SIGBUS, &a, 0);
}
`

// TestHandlerOfCIsKept: a fault that is no overflow goes to the handler that was there before
// the program started, with its address, and an overflow does not.
func TestHandlerOfCIsKept(t *testing.T) {
	whole(t)
	if os.Getenv("CB_GOLDEN") == "" {
		t.Skip("golden suite is off; run `just golden`")
	}
	if runtime.GOOS != "linux" {
		t.Skip("this test puts a library before those of the program in the way of Linux")
	}
	clang, diags := toolchain.FindClang()
	if len(diags) > 0 {
		t.Fatal(diags)
	}
	run := runner(os.Getenv("CB_BIN"))
	dir := t.TempDir()
	library := filepath.Join(dir, "early.so")
	if err := os.WriteFile(filepath.Join(dir, "early.c"), []byte(earlyHandler), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(clang.Path, "-shared", "-fPIC", "-o", library, filepath.Join(dir, "early.c")).CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, test := range []struct {
		name, at string
		status   int
		stderr   string
	}{
		{"elsewhere", "at - at + 8", 77, "seen in C\n"},
		{"below", "at - at%(1<<20) + 65535", 2, "fatal error: stack overflow: a goroutine may use 1 MB of stack\n"},
	} {
		path := filepath.Join(dir, test.name+".cb")
		text := strings.Replace(belowTheStack, "at - at%(1<<20) + PLACE", test.at, 1)
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		if res, err := run([]string{"build", "-o", filepath.Join(dir, test.name), path}); err != nil || res.Exit != 0 {
			t.Fatalf("%v, status %d\n%s", err, res.Exit, res.Stderr)
		}
		cmd := exec.Command(filepath.Join(dir, test.name))
		cmd.Env = append(os.Environ(), "LD_PRELOAD="+library)
		var stderr strings.Builder
		cmd.Stderr = &stderr
		err := cmd.Run()
		if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != test.status || !strings.HasPrefix(stderr.String(), test.stderr) {
			t.Errorf("%s: %v, want status %d, and the report is\n%s", test.name, err, test.status, stderr.String())
		}
	}
}

// belowTheStack touches the guard, which is what a function of C does that needs more stack
// than is left. It is the lowest 64 KB of a stack, whose low end is a multiple of its size. A
// program has a stack of its own when it has a function that calls itself.
const belowTheStack = `package main

import "unsafe"

func touch(at uintptr) int {
	unsafe { return int(*unsafe.Ptr[int8](unsafe.Pointer(at))) }
}

func count(n int) int {
	if n == 0 {
		return 0
	}
	return count(n-1) + 1
}

func main() {
	println(count(3))
	x := 1
	at := uintptr(unsafe.Pointer(unsafe.Addr(&x)))
	println(touch(at - at%(1<<20) + PLACE))
}
`

// belowAnother does the same on the stack of a goroutine that `main` has started. That one calls a function of C
// first: where a guard is a mapping of its own, a stack has none before.
const belowAnother = `package main

import (
	"c"
	"runtime"
	"unsafe"
)

extern func abs(n c.int) c.int

func touch(at uintptr) int {
	unsafe { return int(*unsafe.Ptr[int8](unsafe.Pointer(at))) }
}

func reach(place uintptr) {
	x := c.int(1)
	unsafe { x = abs(x) }
	at := uintptr(unsafe.Pointer(unsafe.Addr(&x)))
	println(touch(at - at%(1<<20) + place))
}

func main() {
	go println("the first")
	go reach(PLACE)
	runtime.Yield()
	println("not reached")
}
`

// TestFaultBelowTheStackIsReported: a fault in the guard is an overflow, and a fault anywhere
// else stays what it is.
func TestFaultBelowTheStackIsReported(t *testing.T) {
	whole(t)
	if os.Getenv("CB_GOLDEN") == "" {
		t.Skip("golden suite is off; run `just golden`")
	}
	run := runner(os.Getenv("CB_BIN"))
	const first, last = "fatal error: stack overflow: a goroutine may use 1 MB of stack\n", "note: a function of C that is called here took more than was left; a program that needs more stack is built with `--stack-size=8MB`\n"
	inMain := []string{"main.touch, which starts at below.cb:5:1", "main.main, which starts at below.cb:16:1"}
	inAnother := []string{"main.touch, which starts at below.cb:11:1", "main.reach, which starts at below.cb:15:1"}
	for _, test := range []struct {
		name, text, place string
		calls             []string // none where the fault is no overflow
		before            string   // what the program has printed until then
	}{
		{"the low end of the stack of main", belowTheStack, "0", inMain, "3\n"},
		{"the high end of its guard", belowTheStack, "65535", inMain, "3\n"},
		{"an address near 0, in main", belowTheStack, "8 - at + at%(1<<20)", nil, "3\n"},
		{"the low end of the stack of a goroutine", belowAnother, "0", inAnother, "the first\n"},
		{"the high end of that guard", belowAnother, "65535", inAnother, "the first\n"},
		{"the middle of a stack that no goroutine has had", belowAnother, "100<<20 + 1<<19", nil, "the first\n"},
		{"the low end of one", belowAnother, "100 << 20", nil, "the first\n"},
	} {
		dir := t.TempDir()
		path := filepath.Join(dir, "below.cb")
		if err := os.WriteFile(path, []byte(strings.Replace(test.text, "PLACE", test.place, 1)), 0o644); err != nil {
			t.Fatal(err)
		}
		if res, err := run([]string{"build", "-o", filepath.Join(dir, "below"), path}); err != nil || res.Exit != 0 {
			t.Fatalf("%v, status %d\n%s", err, res.Exit, res.Stderr)
		}
		cmd := exec.Command(filepath.Join(dir, "below"))
		var stdout, stderr strings.Builder
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		err := cmd.Run()
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			t.Fatalf("%s: a program that touches what it may not ends with %v", test.name, err)
		}
		status, report := -1, "" // a signal
		if len(test.calls) > 0 {
			calls := test.calls
			if runtime.GOOS == "darwin" {
				// The unwinder starts where the function that faulted returns to, and not at the
				// fault: the function that called it stands in its place too.
				calls = []string{calls[1], calls[1]}
			}
			status, report = 2, first+"  inside "+strings.Join(calls, "\n  called from inside ")+"\n"
			if test.text == belowAnother {
				report += "  started at below.cb:24:2, in main.main\n"
			}
			report += last
		}
		if exit.ExitCode() != status || stderr.String() != report || stdout.String() != test.before {
			t.Errorf("%s: status %d, and the output is\n%s%s\nwant status %d and\n%s%s", test.name, exit.ExitCode(), stdout.String(), stderr.String(), status, test.before, report)
		}
	}
}

// holds starts a goroutine, and then more of them than there is room for, or keeps values.
const holds = `package main

import "runtime"

func values(n int) {
	keep := [][]int{}
	for range n {
		keep = append(keep, make([]int, 1<<17))
	}
	println(len(keep), "values")
}

func main() {
	go println("the first")
	runtime.Yield()
	values(VALUES)
	for range 1 << 40 {
		go func() {
			for {
				runtime.Yield()
			}
		}()
	}
}
`

// TestRoomForStacks: where a limit is set for the addresses of a program, the stacks of its
// goroutines leave most of them to its values. Where no stack is left, the report says why.
func TestRoomForStacks(t *testing.T) {
	whole(t)
	if os.Getenv("CB_GOLDEN") == "" {
		t.Skip("golden suite is off; run `just golden`")
	}
	if runtime.GOOS != "linux" {
		t.Skip("the limit on addresses is one of Linux")
	}
	run := runner(os.Getenv("CB_BIN"))
	const none = "fatal error: there is no room for the stack of another goroutine: the program has "
	for _, test := range []struct {
		name, size, limit, values string
		stdout, report, note      string
	}{
		{"a limit on addresses", "1MB", "1500000", "1000", "the first\n1000 values\n", none, "note: the system gave no more: `ulimit -v` and `ulimit -d` limit what a program can have\n"},
		{"the largest stacks", "1GB", "unlimited", "1", "the first\n1 values\n", none + "4362 goroutines that have not ended\n", "note: a program is sure of room for 4096 goroutines beside the first with stacks of this size, and for more with a smaller `--stack-size`\n"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			path := filepath.Join(dir, "holds.cb")
			if err := os.WriteFile(path, []byte(strings.Replace(holds, "VALUES", test.values, 1)), 0o644); err != nil {
				t.Fatal(err)
			}
			program := filepath.Join(dir, "holds")
			if res, err := run([]string{"build", "--stack-size=" + test.size, "-o", program, path}); err != nil || res.Exit != 0 {
				t.Fatalf("%v, status %d\n%s", err, res.Exit, res.Stderr)
			}
			cmd := exec.Command("sh", "-c", "ulimit -v "+test.limit+" && exec \"$0\"", program)
			// There is room for what each thread keeps besides, which a program of one thread has most of.
			cmd.Env = append(os.Environ(), "CB_PROCS=1")
			var stdout, stderr strings.Builder
			cmd.Stdout, cmd.Stderr = &stdout, &stderr
			err := cmd.Run()
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != 2 || stdout.String() != test.stdout || !strings.HasPrefix(stderr.String(), test.report) || !strings.HasSuffix(stderr.String(), test.note) {
				t.Errorf("%v, and the output is\n%s%s", err, stdout.String(), stderr.String())
			}
		})
	}
}

// deepInC calls a function of C that calls itself once for each parenthesis it reads.
const deepInC = `package main

import (
	"c"
	"unsafe"
)

extern func regcomp(preg unsafe.Pointer, pattern unsafe.Ptr[c.char], flags c.int) c.int

func compile(n int) {
	pattern := make([]c.char, n+1)
	for i := range n {
		pattern[i] = 40
	}
	room := make([]uint64, 64)
	unsafe {
		println(regcomp(unsafe.Pointer(unsafe.SliceData(&room)), unsafe.SliceData(&pattern), 1))
	}
}

func main() {
	compile(200000)
}
`

// TestCThatUsesUpTheStack: a function of C asks for no room, and comes to the guard. The
// function `regcomp` of glibc does with a pattern of nothing but parentheses.
func TestCThatUsesUpTheStack(t *testing.T) {
	whole(t)
	if os.Getenv("CB_GOLDEN") == "" {
		t.Skip("golden suite is off; run `just golden`")
	}
	if runtime.GOOS != "linux" {
		t.Skip("the function `regcomp` of this system does not use up the stack")
	}
	run := runner(os.Getenv("CB_BIN"))
	path := filepath.Join(t.TempDir(), "regcomp.cb")
	if err := os.WriteFile(path, []byte(deepInC), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, flags := range [][]string{{}, {"-O"}} {
		res, err := run(append(append([]string{"run"}, flags...), path))
		if err != nil {
			t.Fatal(err)
		}
		const first, last = "fatal error: stack overflow: a goroutine may use 1 MB of stack\n", "note: a function of C that is called here took more than was left; a program that needs more stack is built with `--stack-size=8MB`\n"
		if res.Exit != 2 || res.Stdout != "" || !strings.HasPrefix(res.Stderr, first) || !strings.HasSuffix(res.Stderr, last) || !strings.Contains(res.Stderr, "\n  inside main.") {
			t.Errorf("%v: status %d, and the report is\n%s", flags, res.Exit, res.Stderr)
		}
	}
}
