package emit_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/build"
	"github.com/comeback-lang/comeback/internal/emit"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/rtir"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/types"
)

func middle(t *testing.T, text string) mir.Program {
	t.Helper()
	program, diags := build.Middle(source.New("iface.cb", text))
	if len(diags) != 0 {
		t.Fatalf("%s", diags[0].Message)
	}
	return program
}

// rejected checks that the verifier of MIR finds a program wrong, and says why in the
// words wanted.
func rejected(t *testing.T, program mir.Program, want string) {
	t.Helper()
	problems := mir.Verify(program)
	for _, p := range problems {
		if strings.Contains(p, want) {
			return
		}
	}
	t.Errorf("the verifier says %q, and nothing with %q", problems, want)
}

const wordProgram = `package main

type Shape interface {
	Area() int
}

type Rect struct {
	w, h int
}

func (r Rect) Area() int { return r.w * r.h }

func main() {
	var s Shape = Rect{2, 3}
	t := s
	println(t.Area())
}
`

// ofMain returns the definition of the function main of a program.
func ofMain(ir string) string {
	_, body, _ := strings.Cut(ir, "define internal void @main.main(")
	body, _, _ = strings.Cut(body, "\n}")
	return body
}

// TestProgramChecksItsWords gives the emitter a wrong idea of the target, as a mistake
// in the rules for sizes would: pointers of sixteen bytes, on a machine where they
// take eight. A Rect then seems to fit the second word of an interface value, where it
// would run over what lies behind the value. The program must say so before it runs
// anything, and with the right idea it must simply run.
func TestProgramChecksItsWords(t *testing.T) {
	clang := findClang(t)
	program := middle(t, wordProgram)
	for _, level := range []string{"-O0", "-O2"} {
		right := emit.Emit(program, emit.Options{})
		if !strings.Contains(ofMain(right), "@cb.alloc(") {
			t.Fatalf("a Rect is not kept in a box")
		}
		out, stderr, status := runIR(t, clang, level, right)
		if status != 0 || out != "6\n" || stderr != "" {
			t.Errorf("%s: the program printed %q and ended with status %d", level, out, status)
		}
		wrong := emit.Emit(program, emit.WrongLayout(types.Layout{Pointer: 16}))
		if strings.Contains(ofMain(wrong), "@cb.alloc(") {
			t.Fatalf("the wrong layout did not put the Rect in the word")
		}
		_, stderr, status = runIR(t, clang, level, wrong)
		if status != 2 || !strings.HasPrefix(stderr, "fatal error: cb made a mistake: an interface value keeps in a word a value that needs more room") {
			t.Errorf("%s: with a word that is too small the program ended with status %d and wrote %q", level, status, stderr)
		}
	}
}

// mistaken returns the program of a source text with both ways out of every test of
// the type an interface value holds exchanged: what lowering would produce if it took
// "is" for "is not". The verifier must find it.
func mistaken(t *testing.T, text string) mir.Program {
	t.Helper()
	program := middle(t, text)
	turned := 0
	for fi := range program.Funcs {
		for bi := range program.Funcs[fi].Blocks {
			term := program.Funcs[fi].Blocks[bi].Term
			if term.Kind != mir.TermIs {
				continue
			}
			term.Then, term.Else = term.Else, term.Then
			program.Funcs[fi].Blocks[bi].Term = term
			turned++
		}
	}
	if turned == 0 {
		t.Fatal("the program has no test of the type an interface value holds")
	}
	rejected(t, program, "which it is not known to hold here")
	return program
}

// TestSecondCheckStopsAWrongType takes one type for another in a program, as a mistake
// in lowering would, and runs it. A number read as a string, a number kept in the word
// read as the address of a box, or a box read as the value itself would each be a read
// through a pointer the program made up. The program must stop with a message at the
// use instead: memory safety does not rest on lowering alone, nor on the verifier.
func TestSecondCheckStopsAWrongType(t *testing.T) {
	clang := findClang(t)
	head := "package main\n\ntype Wide struct {\n\ta, b, c int\n\tname string\n}\n\n"
	cases := []struct {
		name string
		text string
	}{
		{"a number read as a string", head + "func show(a any) {\n\tswitch v := a.(type) {\n\tcase string:\n\t\tprintln(v)\n\tcase bool:\n\t\tprintln(v)\n\t}\n}\n\nfunc main() {\n\tshow(12345)\n}\n"},
		{"a number in the word read as a box", head + "func main() {\n\tvar a any = 12345\n\tw := a.(Wide) or { Wide{0, 0, 0, \"none\"} }\n\tprintln(w.name)\n}\n"},
		{"a box read as a value in the word", head + "func main() {\n\tvar a any = Wide{1, 2, 3, \"wide\"}\n\tn := a.([]int) or { []int{} }\n\tprintln(len(n))\n}\n"},
		{"a string read as a map", head + "func main() {\n\tvar a any = \"text\"\n\tm := a.(map[string]int) or { map[string]int{} }\n\tprintln(len(m))\n}\n"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			for _, level := range []string{"-O0", "-O2"} {
				_, stderr, status := runIR(t, clang, level, emit.Emit(mistaken(t, c.text), emit.Options{}))
				if status != 2 {
					t.Errorf("%s: the program did not stop with status 2 but %d\n%s", level, status, stderr)
				}
				if want := "fatal error: cb made a mistake in main."; !strings.HasPrefix(stderr, want) {
					t.Errorf("%s: standard error is %q, want it to start with %q", level, stderr, want)
				}
			}
		})
	}
}

// unset returns the program of a source text in which no interface value is ever
// given a value: each one that the program builds stays zero, as it would if lowering
// forgot the statement that builds it. The verifier cannot see that, so what stops
// the program is the comparison of the method table with null at every use.
func unset(t *testing.T, text string) mir.Program {
	t.Helper()
	program := middle(t, text)
	cleared := 0
	for fi := range program.Funcs {
		f := program.Funcs[fi]
		for bi := range f.Blocks {
			for si, s := range f.Blocks[bi].Stmts {
				if s.Kind == mir.StmtAssign && s.Rv == mir.RvInterface {
					dt := mir.PlaceType(program, f, s.Dest)
					program.Funcs[fi].Blocks[bi].Stmts[si] = mir.Stmt{Kind: mir.StmtAssign, Rv: mir.RvUse, Dest: s.Dest, A: mir.Zero(dt), Span: s.Span}
					cleared++
				}
			}
		}
	}
	if cleared == 0 {
		t.Fatal("the program builds no interface value")
	}
	return program
}

// TestInterfaceValueWithoutAValueStops runs programs whose interface values were never
// given a value. Their bytes are zero, which is no method table: a call through one, a
// test of its type, a comparison or a hash would read through a null pointer. Each
// use must stop the program with a message instead.
func TestInterfaceValueWithoutAValueStops(t *testing.T) {
	clang := findClang(t)
	head := "package main\n\ntype Shape interface {\n\tArea() int\n}\n\ntype Rect struct {\n\tw, h int\n}\n\nfunc (r Rect) Area() int { return r.w * r.h }\n\n"
	cases := []struct {
		name string
		text string
		want string
	}{
		{"a call", head + "func main() {\n\tvar s Shape = Rect{2, 3}\n\tprintln(s.Area())\n}\n", "fatal error: cb made a mistake in main.main"},
		{"a test of the type", head + "func main() {\n\tvar s Shape = Rect{2, 3}\n\tr := s.(Rect) or { Rect{0, 0} }\n\tprintln(r.w)\n}\n", "fatal error: cb made a mistake in main.main"},
		{"a type switch", head + "func main() {\n\tvar a any = 1\n\tswitch v := a.(type) {\n\tcase int:\n\t\tprintln(v)\n\tcase Shape:\n\t\tprintln(v.Area())\n\t}\n}\n", "fatal error: cb made a mistake in main.main"},
		{"another interface type", head + "func main() {\n\tvar s Shape = Rect{2, 3}\n\tvar a any = s\n\tprintln(a.(Shape) != none)\n}\n", "fatal error: cb made a mistake in main.main"},
		{"a comparison", head + "func main() {\n\tvar a any = 1\n\tvar b any = 2\n\tprintln(a == b)\n}\n", "fatal error: " + rtir.UnsetText},
		{"a key of a map", head + "func main() {\n\tm := map[any]int{}\n\tm[1] = 2\n\tprintln(len(m))\n}\n", "fatal error: " + rtir.UnsetText},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			for _, level := range []string{"-O0", "-O2"} {
				_, stderr, status := runIR(t, clang, level, emit.Emit(unset(t, c.text), emit.Options{}))
				if status != 2 || !strings.HasPrefix(stderr, c.want) {
					t.Errorf("%s: the program ended with status %d and wrote %q, want status 2 and %q", level, status, stderr, c.want)
				}
			}
		})
	}
}

const slotProgram = `package main

type Animal interface {
	Legs() int
	Name() string
	Speak(times int) string
}

type Dog struct{}

func (d Dog) Legs() int              { return 4 }
func (d Dog) Name() string           { return "dog" }
func (d Dog) Speak(times int) string { return "woof" }

func main() {
	var a Animal = Dog{}
	println(a.Legs(), a.Name(), a.Speak(2))
}
`

// TestWrongSlotIsCaught gives every call through a method table the slot of another
// method, as a mistake in lowering would. The function in that slot takes other
// arguments and returns another type, so the call would read and write memory that is
// not there. The verifier must reject the program, and the emitter must refuse to
// write such a call whether it was asked or not.
func TestWrongSlotIsCaught(t *testing.T) {
	for _, shift := range []int32{1, 2, 3, -1} {
		program := middle(t, slotProgram)
		turned := 0
		for fi := range program.Funcs {
			for bi := range program.Funcs[fi].Blocks {
				term := program.Funcs[fi].Blocks[bi].Term
				if term.Kind != mir.TermCallMethod {
					continue
				}
				switch {
				case shift < 0:
					term.Slot = -1
				case shift == 3:
					term.Slot = 3
				default:
					term.Slot = (term.Slot + shift) % 3
				}
				program.Funcs[fi].Blocks[bi].Term = term
				turned++
			}
		}
		if turned != 3 {
			t.Fatalf("the program has %d calls through a method table", turned)
		}
		if len(mir.Verify(program)) == 0 {
			t.Errorf("shift %d: the verifier accepts calls through the wrong slots", shift)
		}
		func() {
			defer func() {
				if r := recover(); r == nil {
					t.Errorf("shift %d: the emitter wrote calls through the wrong slots", shift)
				}
			}()
			emit.Emit(program, emit.Options{})
		}()
	}
}

// TestTableHoldsMethodsToWhatTheyLend gives a method that stands in a method table a result that
// borrows from something else than its signature says, which nobody who calls it through the
// table would know. The emitter must refuse to write such a table.
func TestTableHoldsMethodsToWhatTheyLend(t *testing.T) {
	text := `package main

type Item struct {
	name []byte
}

type Source interface {
	At(i int) Item from receiver
	Of(all []Item, i int) Item from all
	Own() int
}

type List struct {
	items []Item
}

func (l List) At(i int) Item from l { return l.items[i] }

func (l List) Of(all []Item, i int) Item from all { return all[i] }

func (l List) Own() int { return len(l.items) }

func main() {
	var s Source = List{items: []Item{Item{name: []byte("a")}}}
	println(len(s.At(0).name), s.Own())
}
`
	emit.Emit(middle(t, text), emit.Options{})
	for _, c := range []struct {
		method string
		from   []types.Source
	}{
		{"At", []types.Source{}}, {"At", []types.Source{{At: 1}}}, {"Of", []types.Source{}}, {"Of", []types.Source{{At: 0}}}, {"Own", []types.Source{{At: 0}}},
	} {
		program := middle(t, text)
		turned := false
		for fi := range program.Funcs {
			if f := &program.Funcs[fi]; strings.HasSuffix(f.Name, "."+c.method) {
				f.From, turned = c.from, true
			}
		}
		if !turned {
			t.Fatalf("no method %s", c.method)
		}
		func() {
			defer func() {
				if r := recover(); r == nil || !strings.Contains(fmt.Sprint(r), "borrows from something else than its signature says") {
					t.Errorf("%s with From %v: the emitter says %v", c.method, c.from, r)
				}
			}()
			emit.Emit(program, emit.Options{})
		}()
	}
}

// TestVerifierHoldsInterfaceValuesToTheirRules changes one thing at a time in a
// correct program and checks that the verifier of MIR names it.
func TestVerifierHoldsInterfaceValuesToTheirRules(t *testing.T) {
	text := `package main

type Shape interface {
	Area() int
}

type Rect struct {
	w, h int
}

func (r Rect) Area() int { return r.w * r.h }

type Plain struct {
	n int
}

func same(a any, b any) bool {
	return a == b
}

func side(s Shape) int {
	r := s.(Rect) or { return 0 }
	return r.w
}

func wrap(p Plain) any {
	return p
}

func widen(s sink Shape) any {
	return s
}

func main() {
	var s Shape = Rect{2, 3}
	println(same(1, 2), side(s), wrap(Plain{1}) == widen(s))
}
`
	if problems := mir.Verify(middle(t, text)); len(problems) != 0 {
		t.Fatalf("the program as it is: %q", problems)
	}
	// each changes the first statement or terminator it accepts, in any function.
	type change struct {
		name string
		want string
		stmt func(p mir.Program, f mir.Func, s *mir.Stmt) bool
		term func(p mir.Program, f mir.Func, term *mir.Term) bool
	}
	shape := func(p mir.Program) types.Type {
		for _, f := range p.Funcs {
			if f.Name == "main.side" {
				return f.Locals[f.Params[0]].Type
			}
		}
		t.Fatal("no function main.side")
		return types.Invalid
	}
	changes := []change{
		{
			name: "a comparison that can panic as a statement",
			want: "is not a terminator",
			term: func(p mir.Program, f mir.Func, term *mir.Term) bool {
				return false
			},
			stmt: func(p mir.Program, f mir.Func, s *mir.Stmt) bool {
				if f.Name != "main.same" || s.Rv != mir.RvUse || s.A.Kind != mir.OperandCopy {
					return false
				}
				// _2 = _3 becomes _2 = _0 == _1
				*s = mir.Stmt{Kind: mir.StmtAssign, Rv: mir.RvBinary, Op: mir.OpEq, Dest: s.Dest, A: mir.Copy(mir.LocalPlace(0), f.Locals[0].Type), B: mir.Copy(mir.LocalPlace(1), f.Locals[1].Type)}
				return true
			},
		},
		{
			name: "a value stored in an interface it does not implement",
			want: "which it does not implement",
			stmt: func(p mir.Program, f mir.Func, s *mir.Stmt) bool {
				if f.Name != "main.wrap" || s.Rv != mir.RvInterface {
					return false
				}
				// The temporary of type any becomes one of type Shape.
				f.Locals[s.Dest.Root].Type = shape(p)
				return true
			},
		},
		{
			name: "what an interface value holds is written to",
			want: "is written to",
			stmt: func(p mir.Program, f mir.Func, s *mir.Stmt) bool {
				if f.Name != "main.side" || s.Rv != mir.RvBuild || len(s.Args) != 1 {
					return false
				}
				held := s.Args[0].Place
				*s = mir.Stmt{Kind: mir.StmtAssign, Rv: mir.RvUse, Dest: held, A: mir.Zero(s.Args[0].Type)}
				return true
			},
		},
		{
			name: "an interface value seen as one that asks for more",
			want: "that it may lack",
			stmt: func(p mir.Program, f mir.Func, s *mir.Stmt) bool {
				if f.Name != "main.widen" || s.Rv != mir.RvAs {
					return false
				}
				// any as Shape, in place of Shape as any.
				from := f.Locals[s.Dest.Root].Type
				f.Locals[s.Dest.Root].Type = s.A.Type
				f.Locals[s.A.Place.Root].Type = from
				s.A.Type = from
				return true
			},
		},
		{
			name: "a test for a type that does not implement the interface",
			want: "which it does not implement",
			term: func(p mir.Program, f mir.Func, term *mir.Term) bool {
				if term.Kind != mir.TermIs {
					return false
				}
				term.Type = types.Int
				return true
			},
		},
		{
			name: "a test for no type",
			want: "a test for a value of the type",
			term: func(p mir.Program, f mir.Func, term *mir.Term) bool {
				if term.Kind != mir.TermIs {
					return false
				}
				term.Type = types.Invalid
				return true
			},
		},
		{
			name: "a comparison of numbers as if it could panic",
			want: "as if it could panic",
			term: func(p mir.Program, f mir.Func, term *mir.Term) bool {
				if term.Kind != mir.TermCompare {
					return false
				}
				term.X, term.Y = mir.Int(1), mir.Int(2)
				return true
			},
		},
		{
			name: "a comparison that can panic with <",
			want: "an operator that is not == or !=",
			term: func(p mir.Program, f mir.Func, term *mir.Term) bool {
				if term.Kind != mir.TermCompare {
					return false
				}
				term.Op = mir.OpLt
				return true
			},
		},
	}
	for _, c := range changes {
		t.Run(c.name, func(t *testing.T) {
			program := middle(t, text)
			done := false
			for fi := range program.Funcs {
				f := program.Funcs[fi]
				for bi := range f.Blocks {
					for si := range f.Blocks[bi].Stmts {
						if !done && c.stmt != nil && c.stmt(program, f, &program.Funcs[fi].Blocks[bi].Stmts[si]) {
							done = true
						}
					}
					if !done && c.term != nil && c.term(program, f, &program.Funcs[fi].Blocks[bi].Term) {
						done = true
					}
				}
			}
			if !done {
				t.Fatal("nothing in the program to change")
			}
			rejected(t, program, c.want)
		})
	}
}

// TestTypeIsCheckedAtEveryUse looks at the IR of every run program: for each place
// that reads what an interface value holds as a value of one type, and for each test
// of that type, the code of the program compares the descriptor of the type.
func TestTypeIsCheckedAtEveryUse(t *testing.T) {
	checked := 0
	for path, text := range programs(t) {
		program := lowered(t, path, text)
		uses := 0
		count := func(place mir.Place) {
			for _, step := range place.Proj {
				if step.Kind == mir.ProjConcrete {
					uses++
				}
			}
		}
		for _, f := range program.Funcs {
			for _, b := range f.Blocks {
				for _, s := range b.Stmts {
					count(s.Dest)
					count(s.Base)
					count(s.A.Place)
					count(s.B.Place)
					for _, arg := range s.Args {
						count(arg.Place)
					}
				}
				count(b.Term.A.Place)
				count(b.Term.X.Place)
				count(b.Term.Y.Place)
				for _, arg := range b.Term.Args {
					count(arg.Value.Place)
				}
				if b.Term.Kind == mir.TermIs && !program.Types.IsDynamic(b.Term.Type) {
					// A test for an interface type asks for a method table, and
					// compares no descriptor.
					uses++
				}
			}
		}
		if uses == 0 {
			continue
		}
		guards := 0
		for _, line := range strings.Split(own(emit.Emit(program, emit.Options{})), "\n") {
			if strings.Contains(line, "= icmp eq ptr ") && strings.Contains(line, ", @cb.type.") {
				guards++
			}
		}
		if guards < uses {
			t.Errorf("%s: %d uses of the type an interface value holds, and %d comparisons of a descriptor", path, uses, guards)
		}
		checked += uses
	}
	if checked < 60 {
		t.Errorf("only %d uses of the type an interface value holds in the run suite; the test checks too little", checked)
	}
}
