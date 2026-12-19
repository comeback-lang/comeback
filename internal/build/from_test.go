package build

import (
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/load"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/target"
)

// borrowingText has every form of a function value that borrows: a constructor, an
// adapter, a function that returns what another call made, and a caller that holds
// such a value, moves it and gives it to an adapter.
const borrowingText = `package main

type Seq mutating func(yield func(int) bool)

type Set struct {
	items []int
	n     int
}

func (s Set) All() Seq from s {
	return func(yield func(int) bool) {
		for _, v := range s.items {
			if !yield(v + s.n) {
				return
			}
		}
	}
}

func Twice(seq sink Seq) Seq from seq {
	return func(yield func(int) bool) {
		for v := range seq {
			if !yield(v * 2) {
				return
			}
		}
	}
}

func Pick(s Set, t Set) Seq from s {
	println(len(t.items))
	return Twice(s.All())
}

func Late(s Set) Seq from s {
	defer func() {
		println(s.n)
	}()
	return s.All()
}

type Box[E any] struct {
	v E
	n int
}

func (b Box[E]) Len() (func() int) from b {
	return func() int {
		return b.n
	}
}

func main() {
	s := Set{items: []int{1, 2, 3}}
	seq := s.All()
	for v := range seq {
		println(v)
	}
	moved := seq
	for v := range Twice(moved) {
		println(v)
	}
	for v := range Pick(s, s) {
		println(v)
	}
	for v := range Late(s) {
		println(v)
	}
	box := Box[int]{v: 1, n: 4}
	println(box.Len()())
}
`

// borrowing returns the MIR of borrowingText as lowering wrote it.
func borrowing(t *testing.T) mir.Program {
	t.Helper()
	prog, found := load.Single(source.New("borrowing.cb", borrowingText), target.Native)
	program, _, diags := front(prog, found, target.Native, true, false, []string{})
	if len(diags) > 0 {
		t.Fatalf("the front end rejects the program: %s", diags[0].Message)
	}
	return program
}

// funcNamed returns the place of a function in a program.
func funcNamed(t *testing.T, p mir.Program, name string) int {
	t.Helper()
	for i := range p.Funcs {
		if p.Funcs[i].Name == name {
			return i
		}
	}
	t.Fatalf("the program has no function %s", name)
	return 0
}

// stmtWhere returns the block and the place of the first statement of a function that
// a test accepts.
func stmtWhere(t *testing.T, f mir.Func, what string, accept func(s mir.Stmt) bool) (int, int) {
	t.Helper()
	for b := range f.Blocks {
		for i, s := range f.Blocks[b].Stmts {
			if accept(s) {
				return b, i
			}
		}
	}
	t.Fatalf("%s has no statement that is %s", f.Name, what)
	return 0, 0
}

// TestSecondNetHoldsLoweringToTheRulesOfFrom plants, one at a time, the mistakes that
// lowering could make with a function value that borrows, and checks that the verifier
// names each of them. The ownership checker follows the loans of such a value only
// through what lowering wrote: an owner that is marked, a carrier that is made at once
// and holds every source, and a temporary that stands for each source. A mistake there
// would leave a value that borrows with nothing that keeps its source lent.
func TestSecondNetHoldsLoweringToTheRulesOfFrom(t *testing.T) {
	if problems := mir.Verify(borrowing(t)); len(problems) != 0 {
		t.Fatalf("the program as it is: %q", problems)
	}
	isCarrier := func(p mir.Program) func(s mir.Stmt) bool {
		return func(s mir.Stmt) bool {
			return s.Kind == mir.StmtAssign && s.Rv == mir.RvClosure && p.Funcs[s.Func].Carrier
		}
	}
	isOwner := func(s mir.Stmt) bool {
		return s.Kind == mir.StmtAssign && s.Rv == mir.RvClosure && s.Flag
	}
	isMove := func(f mir.Func) func(s mir.Stmt) bool {
		return func(s mir.Stmt) bool {
			return s.Kind == mir.StmtAssign && s.Rv == mir.RvUse && s.A.Kind == mir.OperandMove && len(s.Dest.Proj) == 0 && f.Locals[s.Dest.Root].Carried && f.Locals[s.Dest.Root].Kind == mir.LocalTemp
		}
	}
	cases := []struct {
		name  string
		harm  func(t *testing.T, p *mir.Program)
		wants string
	}{
		{"the result of a constructor without the mark", func(t *testing.T, p *mir.Program) {
			f := p.Funcs[funcNamed(t, *p, "main.Set.All")]
			f.Locals[f.Results[0]].Carried = false
		}, "the result of a function with a `from` clause is not marked"},
		{"a constructor that lost its clause", func(t *testing.T, p *mir.Program) {
			p.Funcs[funcNamed(t, *p, "main.Set.All")].From = 0
		}, "in a function without a `from` clause"},
		{"a clause that names a parameter the function does not have", func(t *testing.T, p *mir.Program) {
			p.Funcs[funcNamed(t, *p, "main.Set.All")].From = 3
		}, "a parameter that it does not have"},
		{"the sequence of an adapter without the mark", func(t *testing.T, p *mir.Program) {
			f := p.Funcs[funcNamed(t, *p, "main.Twice")]
			f.Locals[f.Params[0]].Carried = false
		}, "takes over, without the mark"},
		{"the source of a constructor with the mark", func(t *testing.T, p *mir.Program) {
			f := p.Funcs[funcNamed(t, *p, "main.Set.All")]
			f.Locals[f.Params[0]].Carried = true
		}, "is lent, and marked as a value that the function takes over"},
		{"a lent parameter with the mark", func(t *testing.T, p *mir.Program) {
			f := p.Funcs[funcNamed(t, *p, "main.Pick")]
			f.Locals[f.Params[1]].Carried = true
		}, "marked as a function value that borrows"},
		{"a carrier that is no carrier", func(t *testing.T, p *mir.Program) {
			p.Funcs[funcNamed(t, *p, "main.main")].Carrier = true
		}, "a carrier that holds no owner"},
		{"an owner without a carrier", func(t *testing.T, p *mir.Program) {
			f := p.Funcs[funcNamed(t, *p, "main.Set.All")]
			b, i := stmtWhere(t, f, "a carrier", isCarrier(*p))
			stmts := []mir.Stmt{}
			stmts = append(stmts, f.Blocks[b].Stmts[:i]...)
			stmts = append(stmts, f.Blocks[b].Stmts[i+1:]...)
			f.Blocks[b].Stmts = stmts
		}, "no carrier follows where the owner of a function value that borrows gets its value"},
		{"a carrier that misses a source", func(t *testing.T, p *mir.Program) {
			// The carrier of the last value holds the temporary of the first one.
			f := p.Funcs[funcNamed(t, *p, "main.main")]
			first, last := mir.Place{}, [2]int{-1, -1}
			for b := range f.Blocks {
				for i, s := range f.Blocks[b].Stmts {
					if !isCarrier(*p)(s) || len(s.Args) != 2 {
						continue
					}
					if last[0] < 0 {
						first = s.Args[1].Place
					}
					last = [2]int{b, i}
				}
			}
			if last[0] < 0 || f.Blocks[last[0]].Stmts[last[1]].Args[1].Place.Root == first.Root {
				t.Fatalf("main.main has no two carriers with a source each")
			}
			f.Blocks[last[0]].Stmts[last[1]].Args[1].Place = first
		}, "the carrier of the owner does not hold"},
		{"a carrier that is made after the value has moved on", func(t *testing.T, p *mir.Program) {
			f := p.Funcs[funcNamed(t, *p, "main.main")]
			b, i := stmtWhere(t, f, "a carrier", isCarrier(*p))
			st := f.Blocks[b].Stmts
			st[i], st[i+1] = st[i+1], st[i]
		}, "carrier"},
		{"a lent capture that is no temporary for a place", func(t *testing.T, p *mir.Program) {
			f := p.Funcs[funcNamed(t, *p, "main.Set.All")]
			b, i := stmtWhere(t, f, "an owning closure", isOwner)
			f.Locals[f.Blocks[b].Stmts[i].Args[0].Place.Root].Kind = mir.LocalVar
		}, "is no temporary that stands for a place"},
		{"a lent capture of a parameter that the clause does not name", func(t *testing.T, p *mir.Program) {
			f := p.Funcs[funcNamed(t, *p, "main.Pick")]
			b, i := stmtWhere(t, f, "the temporary that stands for the source", func(s mir.Stmt) bool {
				return s.Kind == mir.StmtBorrow && s.Base.Root == f.Params[0]
			})
			f.Blocks[b].Stmts[i].Base.Root = f.Params[1]
		}, "which is no place of the parameter that `from` names"},
		{"an owner moved into a local without the mark", func(t *testing.T, p *mir.Program) {
			f := p.Funcs[funcNamed(t, *p, "main.main")]
			b, i := stmtWhere(t, f, "a move of an owner", isMove(f))
			f.Locals[f.Blocks[b].Stmts[i].Dest.Root].Carried = false
		}, "into a place that is not marked as one that holds such a value"},
		{"an owner copied", func(t *testing.T, p *mir.Program) {
			f := p.Funcs[funcNamed(t, *p, "main.main")]
			b, i := stmtWhere(t, f, "a move of an owner", isMove(f))
			f.Blocks[b].Stmts[i].A.Kind = mir.OperandCopy
		}, "function value that borrows"},
		{"the result of a constructor in a local without the mark", func(t *testing.T, p *mir.Program) {
			f := p.Funcs[funcNamed(t, *p, "main.Pick")]
			for b := range f.Blocks {
				if term := f.Blocks[b].Term; term.Kind == mir.TermCall && p.Funcs[term.Func].Name == "main.Set.All" {
					f.Locals[term.Dests[0].Root].Carried = false
				}
			}
		}, "is put in a place that is not marked as one that holds such a value"},
		{"a constructor called with the place itself", func(t *testing.T, p *mir.Program) {
			f := p.Funcs[funcNamed(t, *p, "main.Pick")]
			for b := range f.Blocks {
				if term := f.Blocks[b].Term; term.Kind == mir.TermCall && p.Funcs[term.Func].Name == "main.Set.All" {
					f.Blocks[b].Term.Args[0].Value.Place = mir.LocalPlace(f.Params[0])
				}
			}
		}, "borrows from is no temporary that stands for a place"},
		{"a result that is not lent up to the return", func(t *testing.T, p *mir.Program) {
			// The carrier of the result is left out: nothing keeps the source lent
			// between the statement that made the value and the return.
			f := p.Funcs[funcNamed(t, *p, "main.Pick")]
			b, i := stmtWhere(t, f, "the carrier of the result", func(s mir.Stmt) bool {
				return isCarrier(*p)(s) && f.Locals[s.Args[0].Place.Root].Kind == mir.LocalResult
			})
			stmts := []mir.Stmt{}
			stmts = append(stmts, f.Blocks[b].Stmts[:i]...)
			stmts = append(stmts, f.Blocks[b].Stmts[i+1:]...)
			f.Blocks[b].Stmts = stmts
		}, "no carrier of the result holds what it borrows from where the function returns"},
		{"a result that is lent only until the deferred calls run", func(t *testing.T, p *mir.Program) {
			// The carrier of the result is made before the deferred calls run, which
			// may then change the source unseen.
			f := p.Funcs[funcNamed(t, *p, "main.Late")]
			b, i := stmtWhere(t, f, "the carrier of the result", func(s mir.Stmt) bool {
				return isCarrier(*p)(s) && f.Locals[s.Args[0].Place.Root].Kind == mir.LocalResult
			})
			carrier := f.Blocks[b].Stmts[i]
			rb, ri := stmtWhere(t, f, "the running of the deferred calls", func(s mir.Stmt) bool {
				return s.Kind == mir.StmtAssign && s.Rv == mir.RvRunDefers
			})
			without := []mir.Stmt{}
			without = append(without, f.Blocks[b].Stmts[:i]...)
			without = append(without, f.Blocks[b].Stmts[i+1:]...)
			f.Blocks[b].Stmts = without
			with := []mir.Stmt{}
			with = append(with, f.Blocks[rb].Stmts[:ri]...)
			with = append(with, carrier)
			with = append(with, f.Blocks[rb].Stmts[ri:]...)
			f.Blocks[rb].Stmts = with
		}, "no carrier of the result holds what it borrows from where the function returns"},
		{"a call through the owner", func(t *testing.T, p *mir.Program) {
			f := p.Funcs[funcNamed(t, *p, "main.main")]
			b, i := stmtWhere(t, f, "a move of an owner", isMove(f))
			owner := f.Blocks[b].Stmts[i].Dest.Root
			for k := range f.Blocks {
				if f.Blocks[k].Term.Kind == mir.TermCallValue {
					f.Blocks[k].Term.A.Place = mir.LocalPlace(owner)
					return
				}
			}
			t.Fatalf("main.main calls no function value")
		}, "used otherwise than by a move, an end, or through its carrier"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := borrowing(t)
			c.harm(t, &p)
			problems := mir.Verify(p)
			for _, problem := range problems {
				if strings.Contains(problem, c.wants) {
					return
				}
			}
			t.Errorf("the verifier does not say %q; it says %q", c.wants, problems)
		})
	}
}
