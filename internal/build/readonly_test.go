package build

import (
	"strconv"
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/load"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/target"
)

// writingText has a function for each way in which what a parameter holds is written.
// Each function takes one value that is lent for writing, which it writes, and a second
// one of the same type that is lent for reading, which it only reads: a mistake of the
// compiler is planted by naming the second where the first is written. The last one
// calls what a local variable holds, where the mistake names a package variable.
const writingText = `package main

type Hold struct {
	f mutating func() int
	g (mutating func() int)?
}

type Runs interface {
	run(f mutating func() int) int
}

var kept mutating func() int = func() int {
	return 1
}

func call(f mutating func() int) int {
	return f()
}

func maybe(f (mutating func() int)?) int {
	if k := &f {
		return k()
	}
	return 0
}

func Entries(m inout map[int]int, r map[int]int) {
	m[1] = 2
	delete(m, 1)
	if v := delete(m, 2) {
		println(v)
	}
	if v := &m[3] {
		v = 3
	}
	clear(m)
	println(len(r))
}

func Elements(xs inout []int, r []int) {
	println(copy(xs, r), copy(xs[1:], r))
	clear(xs)
	println(len(r))
}

func Functions(h inout Hold, r Hold) {
	println(h.f(), call(h.f), maybe(h.g))
	defer call(h.f)
	if r.g != none {
		println(1)
	}
}

func Items(xs inout [](mutating func() int), r [](mutating func() int)) {
	println(call(xs[0]), len(r))
}

func Values(h inout Hold, r Hold, g func(mutating func() int) int, s Runs) {
	println(g(h.f), s.run(h.f))
	if r.g != none {
		println(1)
	}
}

func Local(f mutating func() int, g mutating func() int) {
	println(call(f), g())
}

func Whole(xs inout var []int, r []int) {
	w := r[1:]
	println(len(w))
	xs = append(xs, 1)
	xs = xs[:1]
	mine := replace(&xs, []int{})
	swap(&xs, &mine)
}

func main() {
	println(1)
}
`

// TestSecondNetHoldsWritesToWhatIsLentForWriting plants, one at a time, the mistakes by
// which a program would write what its caller lent for reading, and checks that the
// verifier refuses each: an entry that is put in a map, taken out of it or looked for in
// order to be written, elements that are copied over or cleared, and a function that may
// change what it captured and that is called, or lent to be called, where a field, an
// element, a package variable or a local that borrows holds it. It plants as well the
// mistakes by which a window would grow, get shorter or be exchanged, which only what
// owns a slice may.
func TestSecondNetHoldsWritesToWhatIsLentForWriting(t *testing.T) {
	const wants = "a write through _"
	// stmt finds the place that a statement of one kind writes.
	stmt := func(accept func(s mir.Stmt) bool, place func(s *mir.Stmt) *mir.Place) func(f *mir.Func) *mir.Place {
		return func(f *mir.Func) *mir.Place {
			for b := range f.Blocks {
				for i := range f.Blocks[b].Stmts {
					if s := &f.Blocks[b].Stmts[i]; accept(*s) {
						return place(s)
					}
				}
			}
			return nil
		}
	}
	base := func(s *mir.Stmt) *mir.Place { return &s.Base }
	rv := func(kind mir.RvalueKind) func(s mir.Stmt) bool {
		return func(s mir.Stmt) bool { return s.Kind == mir.StmtAssign && s.Rv == kind }
	}
	kind := func(k mir.StmtKind) func(s mir.Stmt) bool {
		return func(s mir.Stmt) bool { return s.Kind == k }
	}
	// term finds the place that the nth terminator of one kind reaches for writing.
	term := func(k mir.TermKind, nth int, place func(t *mir.Term) *mir.Place) func(f *mir.Func) *mir.Place {
		return func(f *mir.Func) *mir.Place {
			for b := range f.Blocks {
				if t := &f.Blocks[b].Term; t.Kind == k {
					if nth == 0 {
						return place(t)
					}
					nth--
				}
			}
			return nil
		}
	}
	arg := func(k int) func(t *mir.Term) *mir.Place {
		return func(t *mir.Term) *mir.Place { return &t.Args[k].Value.Place }
	}
	value := func(t *mir.Term) *mir.Place { return &t.A.Place }
	cases := []struct {
		name  string
		fn    string
		place func(f *mir.Func) *mir.Place
	}{
		{"an entry put in a map", "main.Entries", stmt(rv(mir.RvMapEntry), base)},
		{"an entry deleted", "main.Entries", stmt(kind(mir.StmtDelete), base)},
		{"an entry taken out", "main.Entries", stmt(rv(mir.RvMapTake), base)},
		{"a search for an entry that is written", "main.Entries", term(mir.TermFind, 0, value)},
		{"a map that is cleared", "main.Entries", stmt(kind(mir.StmtClear), base)},
		{"elements that are copied over", "main.Elements", stmt(rv(mir.RvCopy), func(s *mir.Stmt) *mir.Place { return &s.A.Place })},
		{"elements that are copied over through a window", "main.Elements", stmt(rv(mir.RvWindow), base)},
		{"elements that are cleared", "main.Elements", stmt(kind(mir.StmtClear), base)},
		{"a call of what a field holds", "main.Functions", term(mir.TermCallValue, 0, value)},
		{"a field lent to be called", "main.Functions", term(mir.TermCall, 0, arg(0))},
		{"an optional field lent to be called", "main.Functions", term(mir.TermCall, 1, arg(0))},
		{"a field lent to a deferred call", "main.Functions", stmt(rv(mir.RvDefer), func(s *mir.Stmt) *mir.Place { return &s.Args[0].Place })},
		{"an element lent to be called", "main.Items", term(mir.TermCall, 0, arg(0))},
		{"a field lent to a function value", "main.Values", term(mir.TermCallValue, 0, arg(0))},
		{"a field lent to a method of an interface", "main.Values", term(mir.TermCallMethod, 0, arg(1))},
	}
	prog, found := load.Single(source.New("writing.cb", writingText), target.Native, load.NoReader{})
	program, _, diags := front(prog, found, target.Native, true, asked{}, []string{})
	if len(diags) > 0 {
		t.Fatalf("the front end rejects the program: %s", diags[0].Message)
	}
	if problems := mir.Verify(program); len(problems) > 0 {
		t.Fatalf("the verifier rejects the program: %v", problems)
	}
	// refused puts another root under a place, asks the verifier, and puts the place back.
	refused := func(t *testing.T, place *mir.Place, with mir.Place, wants string) {
		t.Helper()
		was := *place
		place.Root, place.Global = with.Root, with.Global
		problems := mir.Verify(program)
		*place = was
		for _, problem := range problems {
			if strings.Contains(problem, wants) {
				return
			}
		}
		t.Errorf("the verifier does not say %q; it says %q", wants, problems)
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := &program.Funcs[funcNamed(t, program, c.fn)]
			place := c.place(f)
			if place == nil || place.Global || place.Root != f.Params[0] {
				t.Fatalf("%s does not write its first parameter that way", c.fn)
			}
			refused(t, place, mir.LocalPlace(f.Params[1]), wants)
		})
	}
	t.Run("a package variable lent to be called", func(t *testing.T) {
		f := &program.Funcs[funcNamed(t, program, "main.Local")]
		place := term(mir.TermCall, 0, arg(0))(f)
		if place == nil || place.Root != f.Params[0] {
			t.Fatal("main.Local does not lend its first parameter to be called")
		}
		refused(t, place, mir.GlobalPlace(0), "the package variable main.kept is written after the program is initialized")
	})

	// A local that only borrows, where a statement changes a value as a whole: main.Whole
	// has a window in the variable w, and each statement is given w for its slice.
	whole := &program.Funcs[funcNamed(t, program, "main.Whole")]
	window := int32(-1)
	for i, l := range whole.Locals {
		if l.Name == "w" {
			window = int32(i)
		}
	}
	both := func(s *mir.Stmt) []*mir.Place { return []*mir.Place{&s.Dest, &s.A.Place} }
	for _, c := range []struct {
		name   string
		accept func(s mir.Stmt) bool
		places func(s *mir.Stmt) []*mir.Place
	}{
		{"a window that grows", rv(mir.RvGrow), both},
		{"a window that is cut short in place", func(s mir.Stmt) bool { return rv(mir.RvWindow)(s) && s.Flag }, func(s *mir.Stmt) []*mir.Place { return []*mir.Place{&s.Dest, &s.Base} }},
		{"a window that is replaced", rv(mir.RvReplace), func(s *mir.Stmt) []*mir.Place { return []*mir.Place{&s.Base} }},
		{"a window that is exchanged, named first", kind(mir.StmtSwap), func(s *mir.Stmt) []*mir.Place { return []*mir.Place{&s.Dest} }},
		{"a window that is exchanged, named second", kind(mir.StmtSwap), func(s *mir.Stmt) []*mir.Place { return []*mir.Place{&s.Base} }},
	} {
		t.Run(c.name, func(t *testing.T) {
			found := false
			for b := range whole.Blocks {
				for i := range whole.Blocks[b].Stmts {
					s := &whole.Blocks[b].Stmts[i]
					if !c.accept(*s) || found {
						continue
					}
					found = true
					was := *s
					for _, place := range c.places(s) {
						*place = mir.LocalPlace(window)
					}
					problems := strings.Join(mir.Verify(program), "\n")
					*s = was
					if want := "only borrows is exchanged or given another length"; !strings.Contains(problems, want) {
						t.Errorf("the verifier does not say %q; it says %q", want, problems)
					}
				}
			}
			if !found || window < 0 {
				t.Fatal("main.Whole has no such statement, or no window")
			}
		})
	}

	// A local that holds the bits of a function which is only read, called or lent to be
	// called: main.Functions borrows the field of its second parameter for reading.
	for _, c := range []struct {
		name  string
		place func(f *mir.Func) *mir.Place
	}{
		{"a call through a local that borrows for reading", term(mir.TermCallValue, 0, value)},
		{"a local that borrows for reading, lent to be called", term(mir.TermCall, 0, arg(0))},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := &program.Funcs[funcNamed(t, program, "main.Functions")]
			before := *f
			place := c.place(f)
			was := *place
			f.Locals = append(append([]mir.Local{}, f.Locals...), mir.Local{Kind: mir.LocalTemp, Type: mir.PlaceType(program, *f, was), Dependent: true})
			local := mir.LocalPlace(int32(len(f.Locals) - 1))
			first := f.Blocks[0].Stmts
			f.Blocks[0].Stmts = append([]mir.Stmt{{Kind: mir.StmtBorrow, Dest: local, Base: mir.Field(mir.LocalPlace(f.Params[1]), 0)}}, first...)
			*place = local
			problems := strings.Join(mir.Verify(program), "\n")
			*place = was
			f.Blocks[0].Stmts = first
			*f = before
			if !strings.Contains(problems, wants+strconv.Itoa(int(local.Root))+", which was not lent for writing") {
				t.Errorf("the verifier says %q", problems)
			}
		})
	}
	if problems := mir.Verify(program); len(problems) > 0 {
		t.Fatalf("the program was not put back as it was: %v", problems)
	}
}
