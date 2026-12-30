package build

import (
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/spare"
)

// handedOver returns what the pass that spares counts changes in the function main.f of a program:
// the statements and the ends of blocks that are not as they were, and how many frees are gone.
func handedOver(t *testing.T, text string) string {
	t.Helper()
	program, diags := Middle(source.File{Path: "p.cb", Text: text})
	if len(diags) > 0 {
		t.Fatalf("the program is refused: %v", diags)
	}
	last, changed, _ := spare.Counts(program)
	got := []string{}
	for i, f := range program.Funcs {
		if f.Name != "main.f" && !strings.HasPrefix(f.Name, "main.f.go") {
			continue
		}
		before := map[string]int{}
		for _, line := range strings.Split(mir.FuncText(program, f), "\n") {
			before[strings.TrimSpace(line)]++
		}
		drops := 0
		for _, line := range strings.Split(mir.FuncText(last, last.Funcs[i]), "\n") {
			line = strings.TrimSpace(line)
			if before[line] > 0 {
				before[line]--
			} else if !strings.HasSuffix(line, ":") {
				got = append(got, line)
			}
		}
		for line, n := range before {
			if strings.HasPrefix(line, "drop ") {
				drops += n
			}
		}
		if drops > 0 {
			got = append(got, "less "+strconv.Itoa(drops))
		}
		if changed[i] != (drops > 0) {
			t.Errorf("%s is said to be changed: %v", f.Name, changed[i])
		}
	}
	if _, problems := finished(program); len(problems) > 0 {
		t.Errorf("the second net refuses what the pass made: %v", problems)
	}
	return strings.Join(got, "; ")
}

// TestCountsAreSpared holds the pass to the copies that it hands over, and to those that it has to
// leave: a value that is read again, one that something borrows, and one whose end the program sees.
func TestCountsAreSpared(t *testing.T) {
	for _, c := range []struct {
		name string
		text string
		want string
	}{
		{"what an expression made goes to its variable", `
func f(a string, b string) int {
	t := a + b
	return len(t)
}`, "_4 = move _3; less 1"},
		{"and to a function", `
func f(a string, b string) {
	g(a + b)
}

func g(s string) { s += "."; println(s) }`, "call main.g(move _2) -> b1 unwind b2; less 2"},
		{"a parameter goes on where it ends with the call", `
func f(s string) {
	g(s)
}

func g(s string) { s += "."; println(s) }`, "call main.g(move _0) -> b1 unwind b2; less 2"},
		{"one that is read again stays", `
func f(s string) {
	g(s)
	println(s)
}

func g(s string) { s += "."; println(s) }`, ""},
		{"one that ends only after another call stays", `
func f(s string) {
	g(s)
	g("")
}

func g(s string) { s += "."; println(s) }`, ""},
		{"one that something borrows from stays", `
type Box struct{ xs []int }

func f(a shared Box) {
	w := a.xs[:]
	println(len(w))
	g(a)
}

func g(a shared Box) { println(len(a.xs)); a = shared(Box{xs: []int{}}) }`, ""},
		{"what is given to a goroutine", `
func f(ch chan string, s string) {
	go g(ch, s + "!")
}

func g(ch chan string, s string) { ch <- s }`, "_2 = move _0; _4 = build some(move _2); _5 = own closure main.f.go1[move _4, move _3]; less 8; _2 = move _4.some; call main.g(lend _2, move _5) -> b3 unwind b4; less 3"},
		{"a value that is sent", `
func f(ch chan string, a string, b string) {
	ch <- a + b
}`, "_4 = send _0 <- move _3; less 2"},
		{"what an optional holds", `
func f(xs sink []string) string {
	return pop(&xs) or { "" }
}`, "_3 = move _2.some; _1 = move _3; less 2"},
		{"a shared value whose end is seen goes to a variable", `
type File struct{ name string }

func (f inout File) cleanup() { println("closed", f.name) }

func f(a shared File) shared File {
	return a
}`, "_1 = move _0; less 1"},
		{"and not to a function", `
type File struct{ name string }

func (f inout File) cleanup() { println("closed", f.name) }

func f(a shared File) {
	g(a)
}

func g(a shared File) { println(a.name) }`, ""},
		{"one that runs no code goes there", `
type File struct{ name string }

func f(a shared File) {
	g(a)
}

func g(a shared File) { println(a.name); a = shared(File{name: "b"}) }`, "call main.g(move _0) -> b1 unwind b2; less 2"},
	} {
		t.Run(strings.ReplaceAll(c.name, " ", "_"), func(t *testing.T) {
			// A function that is a value too owns what it is given.
			if got := handedOver(t, "package main\n"+c.text+"\n\nfunc main() { _ = f }\n"); got != c.want {
				t.Errorf("got\n  %s\nwant\n  %s", got, c.want)
			}
		})
	}
}

// TestSparedCountsAreFollowed plants the two mistakes that the pass could make in every function
// that it changes: a value that is handed over and ends in its old place too, and one that ends
// nowhere. The second net finds both, and a build asks it about each function that was changed.
func TestSparedCountsAreFollowed(t *testing.T) {
	program, diags := Middle(source.File{Path: "p.cb", Text: `package main

func f(a string, b string) int {
	t := a + b
	return len(t)
}

func g(s string) string { return s }

func main() {
	println(f("a", "b"), g("c"))
}
`})
	if len(diags) > 0 {
		t.Fatalf("the program is refused: %v", diags)
	}
	last, changed, _ := spare.Counts(program)
	twice, never := 0, 0
	for i, f := range last.Funcs {
		if !changed[i] || !strings.HasPrefix(f.Name, "main.") {
			continue
		}
		for b, block := range f.Blocks {
			for j, s := range block.Stmts {
				if s.Kind != mir.StmtAssign || s.Rv != mir.RvUse || s.A.Kind != mir.OperandMove || !last.Types.IsCopy(s.A.Type) {
					continue
				}
				end := mir.Stmt{Kind: mir.StmtDrop, Base: s.A.Place, Span: s.Span}
				if found := mir.VerifyFrees(withStmt(last, i, b, j+1, end)); len(found) == 0 {
					t.Errorf("%s: `%s` ends twice, and the second net sees nothing", f.Name, f.Locals[s.A.Place.Root].Name)
				}
				twice++
			}
		}
		for b, block := range program.Funcs[i].Blocks {
			for j, s := range block.Stmts {
				if s.Kind != mir.StmtDrop {
					continue
				}
				if found := mir.VerifyFrees(without(program, i, b, j)); len(found) == 0 {
					t.Errorf("%s: a value never ends, and the second net sees nothing", f.Name)
				}
				never++
			}
		}
	}
	if twice < 2 || never < 2 {
		t.Errorf("%d values that end twice and %d that never end: the program has more", twice, never)
	}
}

// lentNow returns the locals of the function main.f that borrow what they copied before the pass, by
// name, or by number where they have none.
func lentNow(t *testing.T, text string) string { return lentIn(t, "main.f", text) }

// lentIn does the same for a function of any name.
func lentIn(t *testing.T, name string, text string) string {
	t.Helper()
	program, diags := Middle(source.File{Path: "p.cb", Text: text})
	if len(diags) > 0 {
		t.Fatalf("the program is refused: %v", diags)
	}
	last, _, _ := spare.Counts(program)
	got, found := []string{}, false
	for i, f := range program.Funcs {
		if f.Name != name {
			continue
		}
		found = true
		for at, l := range last.Funcs[i].Locals {
			if l.Dependent && !f.Locals[at].Dependent {
				name := l.Name
				if name == "" {
					name = "_" + strconv.Itoa(at)
				}
				got = append(got, name)
			}
		}
	}
	if !found {
		t.Fatalf("the program has no function %s", name)
	}
	if _, problems := finished(program); len(problems) > 0 {
		t.Errorf("the second net refuses what the pass made: %v", problems)
	}
	return strings.Join(got, " ")
}

// TestCopiesAreLent holds the pass to the copies that take no count, since the original stays as it
// is for as long as they are read, and to those that need one.
func TestCopiesAreLent(t *testing.T) {
	const more = `
type User struct {
	name string
	tags []string
}

func (u inout User) rename(to string) { u.name = to }

func (u User) first() string from u { return u.tags[0] }

func set(xs inout []string) { xs[0] = "" }

func call(f mutating func()) { f() }

func eat(u sink User) {}
`
	for _, c := range []struct {
		name string
		text string
		want string
	}{
		{"the variable of a loop over a slice", `
func f(xs []string) {
	for _, s := range xs {
		println(s)
	}
}`, "s"},
		{"the variables of a loop over a map", `
func f(m map[string]string) {
	for k, v := range m {
		println(k, v)
	}
}`, "_6 _7 k v"},
		{"what a map holds under a key", `
func f(m map[string]string) int {
	if s := m["a"] {
		return len(s)
	}
	return 0
}`, "_2 _3 s"},
		{"a part of a string", `
func f(s string) bool {
	return s[1:] == "b"
}`, "_3"},
		{"a field of what the function was lent", `
func f(u User) {
	n := u.name
	set(&[]string{n})
	println(n)
}`, "n"},
		{"an element that the loop writes", `
func f(xs inout []string) {
	for i, s := range xs {
		xs[i] = "b"
		println(s)
	}
}`, ""},
		{"one that is written later, when the copy has ended", `
func f(xs inout []string) {
	for i, s := range xs {
		println(s)
		if i > 0 {
			continue
		}
	}
	xs[0] = "b"
}`, "s"},
		{"a field that a method writes", `
func f(u inout User) {
	n := u.name
	u.rename("b")
	println(n)
}`, ""},
		{"an element of a slice that is lent to be written", `
func f(xs inout []string) {
	s := xs[0]
	set(&xs)
	println(s)
}`, ""},
		{"a value that a literal writes", `
func f() {
	xs := []string{"a"}
	s := xs[0]
	call(func() { xs[0] = "b" })
	println(s)
}`, ""},
		{"a value that a deferred literal writes", `
func f(xs inout []string) {
	defer func() { xs[0] = "b" }()
	for _, s := range xs {
		println(s)
	}
}`, ""},
		{"a field of a value that is moved", `
func f(u sink User) {
	n := u.name
	eat(u)
	println(n)
}`, ""},
		{"a string that gets another value", `
func f(s sink string) {
	p := s[1:]
	s = "b"
	println(p)
}`, ""},
		{"a slice that grows", `
func f(xs inout var []string) {
	s := xs[0]
	xs = append(xs, "b")
	println(s)
}`, ""},
		{"an element that a window of the slice writes", `
func f(xs inout []string) {
	for _, s := range xs {
		copy(xs[:], []string{"b"})
		println(s)
	}
}`, ""},
		{"one that is cleared through a window", `
func f(xs inout []string) {
	s := xs[0]
	clear(xs[1:])
	println(s)
}`, ""},
		{"one that a window with a name writes", `
func f(xs inout []string) {
	s := xs[1]
	w := &xs[1:]
	v := &w[:1]
	copy(v[:], []string{"b"})
	println(s)
}`, ""},
		{"one that a window reads", `
func f(xs inout []string, ys inout []string) {
	s := xs[0]
	copy(ys[:], xs[:])
	println(s)
}`, "s"},
		{"a field of what a map holds, which is written in its place", `
type Hit struct {
	name string
	n    int
}

func f() {
	m := map[string]Hit{"a": Hit{name: "a", n: 0}}
	n := (m["a"] or { return }).name
	if u := &m["a"] {
		u.name = "b"
	}
	println(n)
}`, ""},
		{"a copy that is written itself", `
func f(u User) {
	n := u.name
	n += "b"
	println(n)
}`, ""},
		{"a copy that is given away when it ends", `
func f(xs []string) []string {
	out := []string{}
	for _, s := range xs {
		out = append(out, s)
	}
	return out
}`, "s"},
		{"a function that may write to anything", `
func f(xs []string) {
	n := 1
	at := unsafe.Addr(&n)
	for _, s := range xs {
		println(s)
	}
	unsafe { *at = 2 }
}`, ""},
	} {
		t.Run(strings.ReplaceAll(c.name, " ", "_"), func(t *testing.T) {
			head := "package main\n"
			if strings.Contains(c.text, "unsafe.") {
				head += "\nimport \"unsafe\"\n"
			}
			if got := lentNow(t, head+c.text+more+"\nfunc main() { _ = f }\n"); got != c.want {
				t.Errorf("got\n  %s\nwant\n  %s", got, c.want)
			}
		})
	}
}

// lentTo returns the parameters of the functions of a program that borrow since the pass, and the
// calls of these functions in main.f.
func lentTo(t *testing.T, text string) string {
	t.Helper()
	program, diags := Middle(source.File{Path: "p.cb", Text: text})
	if len(diags) > 0 {
		t.Fatalf("the program is refused: %v", diags)
	}
	last, _, by := spare.Counts(program)
	got := []string{}
	called := map[string]bool{}
	for i, f := range program.Funcs {
		names := []string{}
		for _, at := range f.Params {
			if last.Funcs[i].Locals[at].Dependent && !f.Locals[at].Dependent {
				names = append(names, f.Locals[at].Name)
			}
		}
		if len(names) == 0 {
			continue
		}
		got = append(got, strings.TrimPrefix(f.Name, "main.")+": "+strings.Join(names, " "))
		called["call "+f.Name+"("] = true
		if !by[i] {
			t.Errorf("%s is not said to depend on other functions", f.Name)
		}
	}
	for _, f := range last.Funcs {
		if f.Name != "main.f" {
			continue
		}
		for _, line := range strings.Split(mir.FuncText(last, f), "\n") {
			if at := strings.Index(line, "call "); at >= 0 && called[line[at:at+strings.Index(line[at:], "(")+1]] {
				got = append(got, strings.TrimSpace(line[at:strings.Index(line, " -> ")]))
			}
		}
	}
	if _, problems := finished(program); len(problems) > 0 {
		t.Errorf("the second net refuses what the pass made: %v", problems)
	}
	return strings.Join(got, "; ")
}

// TestParametersAreLent holds the pass to the parameters that a function only reads, of which every
// call is known, and to the calls that have to make a copy for them all the same.
func TestParametersAreLent(t *testing.T) {
	for _, c := range []struct {
		name string
		text string
		want string
	}{
		{"a string that is read", `
func f(a string) { g(a) }

func g(s string) { println(s) }`, "f: a; g: s; call main.g(lend _0)"},
		{"one that is written", `
func f() { g("a") }

func g(s string) { s += "b"; println(s) }`, ""},
		{"one that is given back", `
func f() { println(g("a")) }

func g(s string) string { return s }`, ""},
		{"one that is given back on one way", `
func f() { println(g("a", 1)) }

func g(s string, n int) string {
	if n > 0 {
		return s
	}
	return "b"
}`, ""},
		{"one of which a part is given back", `
func f() { println(g("a")) }

func g(s string) string { return s[1:] }`, `g: s; call main.g(lend "a")`},
		{"one that is put into a map", `
func f() { g("a", &map[string]int{}) }

func g(s string, m inout map[string]int) { m[s] = 1 }`, `g: s; call main.g(lend "a", &_0)`},
		{"one that goes on to a function that keeps it", `
func f() { println(g("a")) }

func g(s string) string { return h(s) }

func h(s string) string { return s }`, ""},
		{"two functions that call each other", `
func f() { g("a", 5) }

func g(s string, n int) {
	if n > 0 {
		h(s, n)
	}
}

func h(s string, n int) { g(s, n-1) }`, `g: s; h: s; call main.g(lend "a", 5)`},
		{"a shared value", `
type User struct{ name string }

func f(u shared User) { g(u) }

func g(u shared User) { println(u.name) }`, "f: u; g: u; call main.g(lend _0)"},
		{"a shared value whose end is seen", `
type File struct{ name string }

func (f inout File) cleanup() { println("closed", f.name) }

func f(u shared File) { g(u) }

func g(u shared File) { println(u.name) }`, ""},
		{"a channel", `
func f(ch chan int) { g(ch) }

func g(ch chan int) { ch <- 1 }`, "f: ch; g: ch; call main.g(lend _0)"},
		{"a struct of strings", `
type Pair struct{ a, b string }

func f(xs []Pair) { g(xs[0]) }

func g(p Pair) { println(p.a, p.b) }`, "g: p; call main.g(lend _0[0])"},
		{"what the same call writes", `
type User struct{ name string }

func f(u inout User) { g(&u, u.name) }

func g(u inout User, s string) { u.name = ""; println(s) }`, "g: s; call main.g(&_0, lend _1)"},
		{"what the result of the call goes to", `
func f(s sink string) {
	s = g(s)
	println(s)
}

func g(s string) string { return s + "b" }`, "g: s; call main.g(lend _0)"},
		{"what a literal writes that the call is given", `
func f() {
	s := "a"
	g(s, func() { s = "b" })
	println(s)
}

func g(s string, h mutating func()) { h(); println(s) }`, "g: s; call main.g(lend _2, lend _1)"},
		{"a package variable", `
var name = "a"

func f() { g(name) }

func g(s string) { println(s) }`, "g: s; call main.g(lend @0)"},
		{"a function that is a value too", `
func f() {
	h := g
	h("a")
	g("b")
}

func g(s string) { println(s) }`, ""},
		{"a function that is deferred", `
func f() { defer g("a") }

func g(s string) { println(s) }`, "g: s"},
		{"a function that a goroutine runs", `
func f() { go g("a") }

func g(s string) { println(s) }`, "g: s"},
		{"a method that an interface lists", `
type Writer interface{ Write(s string) }

type Log struct{ n int }

func f(l Log) { l.Write("a") }

func (l Log) Write(s string) { println(l.n, s) }

func to(w Writer) { w.Write("b") }`, ""},
		{"a method that none lists", `
type Log struct{ n int }

func f(l Log) { l.Write("a") }

func (l Log) Write(s string) { println(l.n, s) }`, `Log.Write: s; call main.Log.Write(_0, lend "a")`},
		{"a string that a deferred literal reads", `
func f() { g("a") }

func g(s string) { defer func() { println(s) }() }`, ""},
		{"a function that C calls", `
import "c"

func f() { g(1) }

extern func g(n c.int) { println(n) }`, ""},
	} {
		t.Run(strings.ReplaceAll(c.name, " ", "_"), func(t *testing.T) {
			if got := lentTo(t, "package main\n"+c.text+"\n\nfunc main() {}\n"); got != c.want {
				t.Errorf("got\n  %s\nwant\n  %s", got, c.want)
			}
		})
	}
}

// TestLentParametersAreFollowed plants the mistakes that the pass could make with a parameter: the
// place that a call writes is lent to it all the same, and what is lent is let go by the function as
// well. The verifiers find both.
func TestLentParametersAreFollowed(t *testing.T) {
	program, diags := Middle(source.File{Path: "p.cb", Text: `package main

type User struct{ name string }

func set(u inout User, s string) {
	u.name = "b"
	println(s)
}

func main() {
	u := User{name: "a"}
	set(&u, u.name)
}
`})
	if len(diags) > 0 {
		t.Fatalf("the program is refused: %v", diags)
	}
	last, _, _ := spare.Counts(program)
	planted := 0
	for i, f := range last.Funcs {
		switch f.Name {
		case "main.main":
			for b, block := range f.Blocks {
				if block.Term.Kind != mir.TermCall || last.Funcs[block.Term.Func].Name != "main.set" {
					continue
				}
				args := append([]mir.Arg{}, block.Term.Args...)
				for _, s := range block.Stmts {
					if s.Kind == mir.StmtAssign && s.Rv == mir.RvUse && args[1].Value.Reads() && s.Dest.Root == args[1].Value.Place.Root {
						args[1].Value = s.A
						planted++
					}
				}
				funcs := append([]mir.Func{}, last.Funcs...)
				blocks := append([]mir.Block{}, f.Blocks...)
				blocks[b].Term.Args = args
				funcs[i].Blocks = blocks
				harmed := last
				harmed.Funcs = funcs
				if found := mir.VerifyBorrows(harmed); len(found) == 0 {
					t.Error("what a call writes is lent to it, and the second net sees nothing")
				}
			}
		case "main.set":
			for b, block := range f.Blocks {
				if block.Term.Kind != mir.TermReturn {
					continue
				}
				planted++
				end := mir.Stmt{Kind: mir.StmtDrop, Base: mir.LocalPlace(f.Params[1]), Span: f.Span}
				if found := mir.VerifyFrees(withStmt(last, i, b, len(block.Stmts), end)); len(found) == 0 {
					t.Error("what is only lent is let go, and the second net sees nothing")
				}
			}
		}
	}
	if planted != 2 {
		t.Errorf("%d mistakes were planted, and not 2", planted)
	}
}

// TestCopiesAreLentAtTheStart asks for a package variable, which stays as it is once the program has
// begun, and not before: a function reads it, and the function that is called at the start writes it.
func TestCopiesAreLentAtTheStart(t *testing.T) {
	const text = `package main

var names []string = []string{"a", "b"}

func init() {
	for i, s := range names {
		names[i] = "c"
		println(s)
	}
}

func main() {
	for _, s := range names {
		println(s)
	}
}
`
	if got := lentIn(t, "main.init.0", text); got != "" {
		t.Errorf("%s is lent, and the loop writes to what it was copied from", got)
	}
	if got := lentIn(t, "main.main", text); got != "s" {
		t.Errorf("%q is lent and not s, though nothing writes to a package variable any more", got)
	}
}

// alone holds the pass to the functions that it leaves as they are because of raw pointers. Nothing in
// such a function is lent or handed over, and it takes what it is given over as before: it may only
// lend to a function that is not left alone.
func alone(t *testing.T, text string) []string {
	t.Helper()
	program, diags := Middle(source.File{Path: "p.cb", Text: text})
	if len(diags) > 0 {
		t.Fatalf("the program is refused: %v", diags)
	}
	last, _, _ := spare.Counts(program)
	if _, problems := finished(program); len(problems) > 0 {
		t.Errorf("the second net refuses what the pass made: %v", problems)
	}
	names := []string{}
	for i, f := range program.Funcs {
		same := f.Extern == "" && len(f.Blocks) > 0
		for at, l := range f.Locals {
			same = same && l.Dependent == last.Funcs[i].Locals[at].Dependent
		}
		for k, b := range f.Blocks {
			for j, s := range b.Stmts {
				now := last.Funcs[i].Blocks[k].Stmts
				same = same && j < len(now) && reflect.DeepEqual(s, now[j])
			}
		}
		if same {
			names = append(names, f.Name)
		}
	}
	return names
}

// TestRawPointersLeaveFunctionsAlone asks for every way in which a raw pointer comes near a function: it
// may have one in its hands, or something may run in it that has. Then nothing in it is lent or handed
// over, whatever the pointer leads to. The function f of each program copies an element of a slice, and
// lends it where it is not left alone.
func TestRawPointersLeaveFunctionsAlone(t *testing.T) {
	const more = `

func put(p unsafe.Ptr[string], s string) { unsafe { *p = s } }

func poke() { put(unsafe.Null, "b") }

type Holder struct{ at unsafe.Ptr[string] }

type Doer interface { Do() }
`
	// Each stands in the programs that name its type alone.
	kinds := []struct{ name, text string }{
		{"Wiper{", "type Wiper struct{ n int }\n\nfunc (w inout Wiper) cleanup() { poke() }\n"},
		{"Counter{", "type Counter struct{ n int }\n\nfunc (c inout Counter) cleanup() { println(c.n) }\n"},
		{"Poker{", "type Poker struct{ n int }\n\nfunc (p Poker) Do() { poke() }\n"},
		{"Teller{", "type Teller struct{ n int }\n\nfunc (t Teller) Do() { println(t.n) }\n"},
	}
	for _, c := range []struct {
		name string
		text string // what stands between the copy and its last use
		rest string // what is declared beside f
		want string // what is lent in f
	}{
		{"a pointer in a variable", "p := unsafe.SliceData(&rows)\n	put(p, \"b\")", "", ""},
		{"one that is made for a call", "put(unsafe.SliceData(&rows), \"b\")", "", ""},
		{"one in a field", "println(held.at == unsafe.Null)", "var held = Holder{at: unsafe.Null}", ""},
		{"one that is only compared", "println(unsafe.SliceData(&rows) == unsafe.Null)", "", ""},
		{"the address of an element that is only compared", "println(unsafe.Addr(&rows[0]) == unsafe.Null)", "", ""},
		{"a write through a constant", "unsafe { *unsafe.Ptr[string](unsafe.Null) = \"b\" }", "", ""},
		{"a call", "poke()", "", ""},
		{"a call of one that calls", "further()", "func further() { poke() }", ""},
		{"a deferred call", "defer poke()", "", ""},
		{"a call of one that defers", "later()", "func later() { defer poke() }", ""},
		{"a deferred literal", "defer func() { poke() }()", "", ""},
		{"a literal that recovers", "guards()", "func guards() {\n	defer func() {\n		p := unsafe.SliceData(&held)\n		if recover() != none {\n			println(p == unsafe.Null)\n		}\n	}()\n}\n\nvar held = []string{\"b\"}", ""},
		{"a function value", "act()", "var act = poke", ""},
		{"a literal", "act := func() { poke() }\n	act()", "", ""},
		{"a method of an interface value", "d.Do()", "var d Doer = Poker{n: 1}", ""},
		{"a method of a type parameter", "do(Poker{n: 1})", "func do[T Doer](x T) { x.Do() }", ""},
		{"a goroutine that begins", "go poke()", "", ""},
		{"a goroutine that may go on", "ready <- 1", "var ready = make(chan int, 1)", ""},
		{"a call of one that lets a goroutine go on", "tell()", "var ready = make(chan int, 1)\n\nfunc tell() { ready <- 1 }", ""},
		{"a wait for others", "others.Wait()", "var others sync.WaitGroup", ""},
		{"C", "ticks()", "extern func tick()\n\nfunc ticks() { unsafe { tick() } }", ""},
		{"the end of a variable", "{\n		w := Wiper{n: 1}\n		println(w.n)\n	}", "", ""},
		{"a call in which a value ends", "wipes()", "func wipes() {\n	w := Wiper{n: 1}\n	println(w.n)\n}", ""},
		{"a call of one that is given the value", "end(Wiper{n: 1})", "func end(w sink Wiper) { println(1) }", ""},
		{"a map that lets a value go", "m := map[int]Wiper{1: Wiper{n: 1}}\n	delete(m, 1)", "", ""},

		{"nothing", "", "", "x"},
		{"a call of a function without one", "println(longer(1))", "func longer(n int) int { return n + 1 }", "x"},
		{"a deferred call of such a one", "defer println(longer(1))", "func longer(n int) int { return n + 1 }", "x"},
		{"the end of a value whose cleanup method has none", "{\n		c := Counter{n: 1}\n		println(c.n)\n	}", "", "x"},
		{"a package that comes with cb", "n := arena.CursorOf(files, node)\n	println(n.name)", "type Node struct{ name string }\n\ntype File struct{ nodes arena.Log[Node] }\n\nvar files, node = file()\n\nfunc file() (File, arena.Ref[Node]) {\n	f := File{}\n	n := f.nodes.Push(Node{name: \"b\"})\n	return f, n\n}", "x"},
		{"a function value that can be none", "act()", "func longer() { println(1) }\n\nvar act = longer", "x"},
		{"a method that can be none", "d.Do()", "var d Doer = Teller{n: 1}", "x"},
		{"two shared values that are compared", "println(alike(shared(Counter{n: 1})))", "func alike(a shared Counter) bool { return same(a, a) }", "x"},
	} {
		t.Run(strings.ReplaceAll(c.name, " ", "_"), func(t *testing.T) {
			imports := "import \"unsafe\"\n"
			for _, name := range []string{"sync", "arena"} {
				if strings.Contains(c.text+c.rest, name+".") {
					imports = "import (\n	\"" + name + "\"\n	\"unsafe\"\n)\n"
				}
			}
			text := "package main\n\n" + imports + "\nfunc f(rows inout []string) {\n	x := rows[0]\n	" + c.text + "\n	println(x)\n}\n\n" + c.rest + more
			for _, k := range kinds {
				if strings.Contains(c.text+c.rest, k.name) {
					text += "\n" + k.text
				}
			}
			text += "\nfunc main() {\n	rows := []string{\"a\"}\n	f(&rows)\n	poke()\n}\n"
			if got := lentNow(t, text); got != c.want {
				t.Errorf("%q is lent and not %q", got, c.want)
			}
			if is := slices.Contains(alone(t, text), "main.f"); is != (c.want == "") {
				t.Errorf("f is left alone: %v", is)
			}
		})
	}
}

// TestRawPointersLeaveTheStartAlone asks for what a package variable held, which ends where the variable
// gets another value: in a function that runs before `main`.
func TestRawPointersLeaveTheStartAlone(t *testing.T) {
	const text = `package main

import "unsafe"

type Wiper struct{ n int }

func (w inout Wiper) cleanup() { println(w.n) }

func at(s string) bool { return unsafe.StringData(s) == unsafe.Null }

var last = map[int]any{}

func hold(m inout map[int]any) { m[1] = Wiper{n: 1} }

func init() { hold(&last) }

func init() {
	rows := []string{"a"}
	x := rows[0]
	delete(last, 1)
	println(x, len(rows))
}

func main() { println(at("main")) }
`
	if got := lentIn(t, "main.init.1", strings.Replace(text, "println(w.n)", "println(at(\"b\"))", 1)); got != "" {
		t.Errorf("%s is lent, and a cleanup method with a raw pointer runs before its last use", got)
	}
	if got := lentIn(t, "main.init.1", text); got != "x" {
		t.Errorf("%q is lent and not x, though the cleanup method has no raw pointer", got)
	}
}

// TestRecoverAndSameAreNoRawPointers holds two addresses apart that cb makes by itself: a function that
// calls recover has a parameter for the panic, and `same` compares where two shared values lie. Neither
// leads to a value, and a program with them is one without raw pointers.
func TestRecoverAndSameAreNoRawPointers(t *testing.T) {
	const text = `package main

type Tag struct{ name string }

func alike(a shared Tag, b shared Tag) bool { return same(a, b) || !(same(b, a)) }

func guarded(g func()) {
	defer func() {
		if recover() != none { println("one") }
	}()
	g()
}

func stops() {
	if recover() != none { println("none") }
}

func f(rows []string, see func(int)) {
	x := rows[0]
	see(1)
	stops()
	println(x)
}

func main() {
	guarded(func() { f([]string{"a"}, func(n int) { println(n) }) })
	t := shared(Tag{name: "a"})
	println(alike(t, t))
}
`
	if got := lentIn(t, "main.f", text); got != "x" {
		t.Errorf("%q is lent and not x", got)
	}
}

// TestRawPointerWhereAFunctionRecovers has the one raw pointer of a program in a literal that calls
// recover. The parameter by which it finds the panic does not count, and the pointer does.
func TestRawPointerWhereAFunctionRecovers(t *testing.T) {
	const text = `package main

import "unsafe"

var held = []string{"b"}

func guards() {
	defer func() {
		p := unsafe.SliceData(&held)
		if recover() != none {
			println(p == unsafe.Null)
		}
	}()
}

func f(rows inout []string) {
	x := rows[0]
	guards()
	println(x)
}

func main() { _ = f }
`
	if got := lentNow(t, text); got != "" {
		t.Errorf("%s is lent across a call of a function with a raw pointer", got)
	}
	if got := lentNow(t, strings.Replace(text, "p := unsafe.SliceData(&held)", "p := unsafe.Ptr[string](unsafe.Null)", 1)); got != "" {
		t.Errorf("%s is lent across a call of a function with a null pointer in its hands", got)
	}
}

// TestRawPointersAndCalls asks what is given to a function. One that is left alone takes a copy over, as
// it did before the pass. One that is not is lent what it reads: by one that is left alone it is lent a
// copy, which stays until the call has come back, whatever the call may write.
func TestRawPointersAndCalls(t *testing.T) {
	const more = `

func work(p unsafe.Ptr[string], s string) {
	unsafe { *p = "b" }
	println(s)
}

func show(s string) { println(s) }

func keep(s string) { s += "."; println(s) }

type Pair struct{ a, b string }

func main() { _ = f }
`
	for _, c := range []struct{ name, text, want, moved string }{
		{"one that writes behind the pointer", `
func f(rows inout []string, p unsafe.Ptr[string]) { work(p, rows[0]) }`, "show: s", ""},
		{"one that has nothing to do with it", `
func f(rows inout []string, p unsafe.Ptr[string]) { unsafe { *p = "b" }; show(rows[0]) }`, "show: s; call main.show(lend _5)", ""},
		{"one that is lent the place for writing", `
func f(rows inout []string, p unsafe.Ptr[string]) { unsafe { set(rows[0], &*p) } }

func set(s string, to inout string) { to = "b"; println(s) }`, "set: s; show: s; call main.set(lend _5, &_4)", ""},
		{"where no pointer is near", `
func f(rows inout []string, n inout int) { set(rows[0], &n) }

func set(s string, to inout int) { to = 1; println(s) }`, "set: s; show: s; call main.set(lend _0[0], &_1)", ""},
		{"what was made for the call goes to neither", `
func f(a string, p unsafe.Ptr[string]) { work(p, a + "b"); keep(a + "c") }`, "show: s", ""},
		{"nor does a variable", `
func f(a string) {
	text := a + "b"
	p := unsafe.StringData(text)
	keep(text)
	println(p == unsafe.Null)
}`, "show: s", ""},
		{"it goes on where no pointer is near", `
func f(a string) {
	text := a + "b"
	keep(text)
}

func g(p unsafe.Ptr[string]) { work(p, "a") }`, "show: s", "_2 = move _1; call main.keep(move _2) -> b1 unwind b2; less 3"},
	} {
		t.Run(strings.ReplaceAll(c.name, " ", "_"), func(t *testing.T) {
			text := "package main\n\nimport \"unsafe\"\n" + c.text + more
			if got := lentTo(t, text); got != c.want {
				t.Errorf("got\n  %s\nwant\n  %s", got, c.want)
			}
			if strings.Contains(c.want, "call ") {
				return // where f itself is changed, by what it lends
			}
			if got := handedOver(t, text); got != c.moved {
				t.Errorf("got\n  %s\nwant\n  %s", got, c.moved)
			}
		})
	}
}

// TestCopiesBesideABorrow holds a call that is given a copy of a counted value, and returns something that
// borrows from another argument. The copy is made in front of the statements before the call that say
// what will be borrowed, and ends behind those that say it after the call: the verifiers want nothing
// between them and the call, and would refuse the program otherwise.
func TestCopiesBesideABorrow(t *testing.T) {
	const types = "type N struct { name string; tags []string }\ntype V view struct { tags []string; n int }\n"
	for _, c := range []struct {
		name string
		g    string // the function that is called
		f    string // what is done with it, where n is an N
	}{
		{"a place", `func g(o inout N, s string) string from o { println(s); return o.name }`, `r := &g(&n, n.name); r = "b"`},
		{"an optional place", `func g(o inout N, s string) N? from o { if s == "a" { return o }; return none }`, `if r := &g(&n, n.name) { r.name = "b" }`},
		{"a window", `func g(o inout N, s string) []string from o { return o.tags[len(s):] }`, `for _, s := range g(&n, n.name) { println(s) }`},
		{"a view", `func g(o N, s string) V from o { return V{tags: o.tags, n: len(s)} }`, `v := g(n, n.name); println(v.n)`},
		{"a function value", `func g(o inout N, s string) (mutating func()) from o { println(s); return func() { o.name = "b" } }`, `act := g(&n, n.name); act()`},
		{"a function value of a part", `type T struct { in N }
func g(o inout T, s string) (mutating func()) from o.in { println(s); return func() { o.in.name = "b" } }`, `t := T{in: n}; act := g(&t, t.in.name); act()`},
		{"a function value of a part that is read", `type T struct { in N; name string }
func (t inout T) at() string from t { return t.name }
func g(o T, s string) (func() string) from o.in { println(s); return func() string { return o.in.name } }`, `t := T{in: n, name: "a"}; r := &t.at(); r = "b"; get := g(t, t.name); println(get())`},
		{"a function value of two parts", `type T struct { in N; name string }
func g(o T, l inout N, xs []string, s string) (func() string) from (o.in, xs) { l.name = "b"; println(s); return func() string { return o.in.name + xs[0] } }`, `t := T{in: clone(n), name: "a"}; get := g(t, &n, t.in.tags[1:], n.name); println(get())`},
		{"a function value of a view", `func g(v V, l inout N, s string) (func() string) from v { l.name = "b"; println(s); return func() string { return v.tags[0] } }`, `m := clone(n); v := V{tags: m.tags, n: 1}; get := g(v, &n, n.name); println(get()); println(g(V{tags: m.tags, n: 2}, &n, n.name)())`},
		{"a function value of a view that is given over on one way", `type W view struct { tags []string; own sink []string }
func g(w sink W, l inout N, s string) (func() string) from w { l.name = "b"; println(s); return func() string { return w.tags[0] + w.own[0] } }`, `m := clone(n); w := W{tags: m.tags, own: []string{"o"}}; if len(m.tags) > 1 { get := g(w, &n, n.name); println(get()) }; println("after")`},
		{"a function value beside a place that is reached through a borrow", `type T struct { in N; rows []N }
func g(o T, l inout N, s string) (func() string) from o.in { l.name = "b"; println(s); return func() string { return o.in.name } }`, `t := T{in: clone(n), rows: []N{clone(n)}}; row := &n; get := g(t, &row, row.name); println(get())`},
		{"a sequence of a part", `type T struct { in N; name string }
func (t inout T) at() string from t { return t.name }
func g(o T, s string) (mutating func(yield func(s string) bool)) from o.in { println(s); return func(yield func(s string) bool) { _ = yield(o.in.name) } }`, `t := T{in: n, name: "a"}; r := &t.at(); r = "b"; for s := range g(t, t.name) { println(s) }`},
		{"a view that is given away on one way", `type W view struct { tags []string; own sink []string }
func g(o N, s string) W from o { println(s); return W{tags: o.tags, own: []string{s}} }
func eat(w sink W) { println(len(w.own)) }`, `v := g(n, n.name); if len(v.tags) > 1 { eat(v) }`},
		{"a sequence", `func g(o inout N, s string) (mutating func(yield func(s string) bool)) from o { println(s); return func(yield func(s string) bool) { _ = yield(o.name) } }`, `for s := range g(&n, n.name) { println(s) }`},
		{"a result", `type E struct{}
func (e E) Error() string { return "e" }
func g(o inout N, s string) N ! E from o { if s == "a" { return o }; return E{} }`, `r := &g(&n, n.name) or { return }; r.name = "b"`},
		{"an error that is given away on one way", `func g(o inout N, s string) N ! error from o { return o }
func eat(e sink error) {}`, `if r := &g(&n, n.name) { r.name = "b" } else { eat(err) }`},
	} {
		for _, near := range []string{"", "p := unsafe.Addr(&n); unsafe { p.name = \"a\" }; "} {
			name, from := strings.ReplaceAll(c.name, " ", "_"), ""
			if near != "" {
				name, from = name+"_near_a_pointer", "import \"unsafe\"\n\n"
			}
			t.Run(name, func(t *testing.T) {
				text := "package main\n\n" + from + types + c.g + "\n\nfunc f() { n := N{name: \"a\", tags: []string{\"c\", \"d\"}}; " + near + c.f + " }\n\nfunc main() { f() }\n"
				got := lentIn(t, "main.g", text)
				if near != "" && strings.Contains(c.g, "l inout N") {
					// Given two things that lead to storage, by a function with a raw pointer: the call
					// is the plain one, and g is left alone.
					if got != "" {
						t.Errorf("%q is lent to g, which is to be left alone", got)
					}
					return
				}
				if got != "s" {
					t.Fatalf("%q is lent to g, and not s", got)
				}
				if got := lentTo(t, text); !strings.Contains(got, "lend _") {
					t.Errorf("no copy is lent: %s", got)
				}
			})
		}
	}
}

// TestCopyIsMadeLate holds the copy that is made for a call to its place: in front of the borrow that says
// what the result will borrow, and behind the statement that wrote the value last.
func TestCopyIsMadeLate(t *testing.T) {
	program, diags := Middle(source.File{Path: "p.cb", Text: `package main

type T struct {
	tags []string
	name string
}

func (t inout T) at() string from t { return t.name }

func g(o T, s string) (func() string) from o.tags {
	println(s)
	return func() string { return o.tags[0] }
}

func main() {
	t := T{tags: []string{"a"}, name: "b"}
	r := &t.at()
	r = "c"
	get := g(t, t.name)
	println(get())
}
`})
	if len(diags) > 0 {
		t.Fatal(diags)
	}
	last, _, _ := spare.Counts(program)
	for _, f := range last.Funcs {
		if f.Name != "main.main" {
			continue
		}
		text := mir.FuncText(last, f)
		_, lent, found := strings.Cut(text, "call main.g(")
		if !found {
			t.Fatalf("no call of g in\n%s", text)
		}
		_, lent, _ = strings.Cut(lent, "lend ")
		lent, _, _ = strings.Cut(lent, ")")
		write, made := strings.Index(text, `= "c"`), strings.Index(text, " "+lent+" = ")
		call, borrow := strings.Index(text, "call main.g("), strings.LastIndex(text[:strings.Index(text, "call main.g(")], " = &")
		if write < 0 || made < write || borrow < made || call < borrow {
			t.Errorf("the copy %s is not made between the write and the borrow in\n%s", lent, text)
		}
	}
}

// TestTwoThingsThatMayBeOne asks for a function that has no raw pointer near, and is given two things
// that lead to storage by one that has: they may be one place, so it is left alone too. With one thing
// at most it is not, nor is it where only such functions call it that have no raw pointer near. The
// function g of each program is asked for, or the literal in f where there is no g.
func TestTwoThingsThatMayBeOne(t *testing.T) {
	const both = "func g(a inout string, b inout string) { x := a; b = \"b\"; println(x) }"
	for _, c := range []struct {
		name string
		text string
		main string // how f is called
		want bool   // whether g is left alone
	}{
		{"two for writing", both + `
func f(p unsafe.Ptr[string]) { unsafe { g(&*p, &*p) } }`, `f(unsafe.Null)`, true},
		{"one of them for reading", `func g(rows []string, b inout string) { x := rows[0]; b = "b"; println(x) }
func f(p unsafe.Ptr[string], rows []string) { unsafe { g(rows, &*p) } }`, `f(unsafe.Null, []string{})`, true},
		{"one of them owned", `type Node struct{ name string; next []Node }
func g(n sink *Node, b inout Node) { x := n.name; b.name = "b"; println(x) }
func f(n sink *Node) { p := unsafe.Addr(&*n); unsafe { g(n, &*p) } }`, `f(new(Node{name: "a", next: []Node{}}))`, true},
		{"one of them a function", `func g(a inout string, act func()) { x := a; act(); println(x) }
func f(p unsafe.Ptr[string]) { unsafe { g(&*p, func() { println(1) }) } }`, `f(unsafe.Null)`, true},
		{"a receiver", `type T struct{ name string }
func (t inout T) g(b inout string) { x := t.name; b = "b"; println(x) }
func f(t inout T) { p := unsafe.Addr(&t.name); unsafe { t.g(&*p) } }`, `t := T{name: "a"}; f(&t)`, true},
		{"a call behind another", both + `
func between(a inout string, b inout string) { g(&b, &a) }
func f(p unsafe.Ptr[string]) { unsafe { between(&*p, &*p) } }`, `f(unsafe.Null)`, true},
		{"a call that is put off", both + `
func f(p unsafe.Ptr[string]) { unsafe { defer g(&*p, &*p) } }`, `f(unsafe.Null)`, true},
		{"a function value", both + `
var act = g
func f(p unsafe.Ptr[string]) { unsafe { act(&*p, &*p) } }`, `f(unsafe.Null)`, true},
		{"a method of an interface value", `type Setter interface { g(a inout string, b inout string) }
type One struct{ n int }
func (o One) g(a inout string, b inout string) { x := a; b = "b"; println(x) }
func f(s Setter, p unsafe.Ptr[string]) { unsafe { s.g(&*p, &*p) } }`, `f(One{n: 1}, unsafe.Null)`, true},
		{"what a literal captured", `func between(act func()) { act() }
func f(p unsafe.Ptr[string]) {
	unsafe {
		a, b := &*p, &*p
		between(func() { x := a; b = "b"; println(x) })
	}
}`, `f(unsafe.Null)`, true},
		{"a package variable before main runs", `var names = []string{"a"}
func g(b inout string) { x := names[0]; b = "b"; println(x) }
func between(b inout string) { g(&b) }
func init() { p := unsafe.SliceData(&names); unsafe { between(&*p) } }
func f() {}`, `f()`, true},

		{"one thing", `func g(a inout string, s string) { x := a; println(x, s) }
func f(p unsafe.Ptr[string]) { unsafe { g(&*p, *p) } }`, `f(unsafe.Null)`, false},
		{"one thing and a shared value", `type T struct{ name string }
func g(a inout string, s shared T) { x := s.name; a = "b"; println(x) }
func f(p unsafe.Ptr[string]) { unsafe { g(&*p, shared(T{name: "a"})) } }`, `f(unsafe.Null)`, false},
		{"two from a function without a raw pointer", both + `
func f(rows inout [2]string) { swap(&rows[0], &rows[1]); a := "a"; g(&a, &rows[1]) }
func h(p unsafe.Ptr[int]) { unsafe { println(*p) } }`, `rows := [2]string{"a", "b"}; f(&rows); h(unsafe.Null)`, false},
		{"a package variable that stays as it is", `var names = []string{"a"}
func g(b inout string) { x := names[0]; b = "b"; println(x) }
func f(p unsafe.Ptr[string]) { unsafe { g(&*p) } }`, `f(unsafe.Null)`, false},
	} {
		t.Run(strings.ReplaceAll(c.name, " ", "_"), func(t *testing.T) {
			names := alone(t, "package main\n\nimport \"unsafe\"\n\n"+c.text+"\n\nfunc main() { "+c.main+" }\n")
			is := slices.ContainsFunc(names, func(name string) bool {
				if !strings.Contains(c.text, " g(") {
					return name == "main.f.func1"
				}
				return strings.HasSuffix(name, ".g")
			})
			if is != c.want {
				t.Errorf("g is left alone: %v; left alone are %v", is, names)
			}
		})
	}
}

// TestHeldFunctionsWithRawPointers asks for the packages that come with cb. What they do with a raw
// pointer is known to be right, so whoever calls them is not left alone for it. The functions that have
// one in their hands are: nobody has to think of the pass where one is written.
func TestHeldFunctionsWithRawPointers(t *testing.T) {
	const text = `package main

import (
	"c"
	"sync"
	"sync/atomic"
)

func f(rows []string, n shared atomic.Int64) {
	x := rows[0]
	n.Add(1)
	println(x)
}

func main() {
	n := shared(atomic.Int64{})
	others := shared(sync.WaitGroup{})
	others.Go(func() { n.Add(2) })
	others.Wait()
	t := c.NewText("a") or { return }
	_ = t
	f([]string{"a"}, n)
}
`
	if got := lentIn(t, "main.f", text); got != "n x" {
		t.Errorf("%q is lent and not n and x", got)
	}
	program, diags := Middle(source.File{Path: "p.cb", Text: text})
	if len(diags) > 0 {
		t.Fatalf("the program is refused: %v", diags)
	}
	names, seen := alone(t, text), 0
	for _, f := range program.Funcs {
		if len(f.UnsafeBlocks) == 0 && !f.Unsafe {
			continue
		}
		if seen++; !slices.Contains(names, f.Name) {
			t.Errorf("%s has a raw pointer in its hands, and is changed", f.Name)
		}
	}
	if seen < 5 {
		t.Errorf("only %d functions with an unsafe block were looked at", seen)
	}
}

// TestCountsKept holds the warning for a mistake of the pass to its text: the program is built, and the
// user is told so, and what to do.
func TestCountsKept(t *testing.T) {
	problems := []string{"main.f: one", "main.f: two", "main.f: three", "main.f: four", "main.f: five", "main.g: six", "main.g: seven"}
	const want = "warning[W0304]: cb could not leave out the counts that this program does not need\n" +
		"note: the program was built, in the form that cb had checked before. It does what it says, and may be slower than it could be\n" +
		"note: the verifier found: main.f: one\n" +
		"note: the verifier found: main.f: two\n" +
		"note: the verifier found: main.f: three\n" +
		"note: the verifier found: main.f: four\n" +
		"note: the verifier found: main.f: five\n" +
		"note: 2 more findings are left out here\n" +
		"help: nothing has to be changed in the program. Please report this as a defect in cb, with the program\n" +
		"\ncb: found 1 warning; run `cb explain W0304` to read more about it\n"
	diags := []diag.Diagnostic{countsKept(problems)}
	if got := Report(source.File{Path: "p.cb", Text: ""}, diags, Options{}); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	if diag.Failed(diags) {
		t.Error("the warning stops the build")
	}
}

// withStmt returns a program with one more statement in a block of a function.
func withStmt(p mir.Program, fn int, block int, at int, s mir.Stmt) mir.Program {
	funcs := append([]mir.Func{}, p.Funcs...)
	blocks := append([]mir.Block{}, funcs[fn].Blocks...)
	stmts := append([]mir.Stmt{}, blocks[block].Stmts[:at]...)
	stmts = append(stmts, s)
	blocks[block].Stmts = append(stmts, blocks[block].Stmts[at:]...)
	funcs[fn].Blocks = blocks
	p.Funcs = funcs
	return p
}
