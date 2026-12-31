package build

import (
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/drop"
	"github.com/comeback-lang/comeback/internal/load"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/target"
	"github.com/comeback-lang/comeback/internal/types"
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

func Seen(seq sink Seq) Seq from seq {
	_ = seq
	return Twice(seq)
}

func Told(seq sink Seq) Seq from seq {
	func() {
		for v := range seq {
			println(v)
		}
	}()
	return func(yield func(int) bool) {
		defer func() {
			for v := range seq {
				println(v)
			}
		}()
		seq(yield)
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
	return loweredText(t, borrowingText)
}

// loweredText returns the MIR of a program as lowering wrote it.
func loweredText(t *testing.T, text string) mir.Program {
	t.Helper()
	prog, found := load.Single(source.New("borrowing.cb", text), target.Native, load.NoReader{})
	program, _, diags := front(prog, found, target.Native, true, asked{}, []string{})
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

// literalCalled returns the place of the function literal that a function calls where it
// is written.
func literalCalled(t *testing.T, p mir.Program, name string) int {
	t.Helper()
	for _, block := range p.Funcs[funcNamed(t, p, name)].Blocks {
		if block.Term.Kind == mir.TermCall && strings.HasPrefix(p.Funcs[block.Term.Func].Name, name+".") {
			return int(block.Term.Func)
		}
	}
	t.Fatalf("%s calls no literal", name)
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

// isCarrier accepts the closures that hold a value of a function and what it borrows from.
func isCarrier(p mir.Program) func(s mir.Stmt) bool {
	return func(s mir.Stmt) bool {
		return s.Kind == mir.StmtAssign && s.Rv == mir.RvClosure && p.Funcs[s.Func].Carrier
	}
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
			p.Funcs[funcNamed(t, *p, "main.Set.All")].From = []types.Source{}
		}, "in a function without a `from` clause"},
		{"a clause that names a parameter the function does not have", func(t *testing.T, p *mir.Program) {
			p.Funcs[funcNamed(t, *p, "main.Set.All")].From = []types.Source{{At: 2}}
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
			// The carrier of a later value holds the temporary of the first one, which borrows
			// from a place of the same type.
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
					if f.Locals[s.Args[1].Place.Root].Type != f.Locals[first.Root].Type {
						continue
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
		{"a use of what looks at the parameter of an adapter", func(t *testing.T, p *mir.Program) {
			// The temporary is read once more: it would be a second way to the value,
			// and no carrier.
			f := p.Funcs[funcNamed(t, *p, "main.Seen")]
			b, i := stmtWhere(t, f, "the look at the parameter", func(s mir.Stmt) bool {
				return s.Kind == mir.StmtBorrow
			})
			seen := f.Blocks[b].Stmts[i].Dest
			typ := f.Locals[seen.Root].Type
			second := int32(len(f.Locals))
			f.Locals = append(f.Locals, mir.Local{Kind: mir.LocalTemp, Type: typ, Dependent: true})
			f.Blocks[b].Stmts = append(f.Blocks[b].Stmts, mir.Stmt{Kind: mir.StmtAssign, Rv: mir.RvUse, Dest: mir.LocalPlace(second), A: mir.Copy(seen, typ)})
			p.Funcs[funcNamed(t, *p, "main.Seen")] = f
		}, "is borrowed, exchanged or cleared"},
		{"a look at the parameter of an adapter that may write it", func(t *testing.T, p *mir.Program) {
			f := p.Funcs[funcNamed(t, *p, "main.Seen")]
			b, i := stmtWhere(t, f, "the look at the parameter", func(s mir.Stmt) bool {
				return s.Kind == mir.StmtBorrow
			})
			f.Blocks[b].Stmts[i].Mut = true
		}, "is borrowed, exchanged or cleared"},
		{"a look at an owner in place of its carrier", func(t *testing.T, p *mir.Program) {
			f := p.Funcs[funcNamed(t, *p, "main.main")]
			b, i := stmtWhere(t, f, "a move of an owner", isMove(f))
			owner := f.Blocks[b].Stmts[i].Dest
			seen := int32(len(f.Locals))
			f.Locals = append(f.Locals, mir.Local{Kind: mir.LocalTemp, Type: f.Locals[owner.Root].Type, Dependent: true})
			f.Blocks[b].Stmts = append(f.Blocks[b].Stmts, mir.Stmt{Kind: mir.StmtBorrow, Dest: mir.LocalPlace(seen), Base: owner})
			p.Funcs[funcNamed(t, *p, "main.main")] = f
		}, "is borrowed, exchanged or cleared"},
		{"a called literal that does not mark what it captured", func(t *testing.T, p *mir.Program) {
			callee := p.Funcs[literalCalled(t, *p, "main.Told")]
			callee.Locals[callee.Params[0]].Carried = false
		}, "used otherwise than by a move, an end, or through its carrier"},
		{"a function that is no literal and takes a value that borrows by its place", func(t *testing.T, p *mir.Program) {
			p.Funcs[literalCalled(t, *p, "main.Told")].Captures = 0
		}, "used otherwise than by a move, an end, or through its carrier"},
		{"a deferred call that does more with a value that borrows than hand it to a literal", func(t *testing.T, p *mir.Program) {
			held := -1
			for i, f := range p.Funcs {
				if strings.HasPrefix(f.Name, "main.Told") && strings.HasSuffix(f.Name, ".defer1") {
					held = i
				}
			}
			if held < 0 {
				t.Fatalf("main.Told defers no call")
			}
			f := p.Funcs[held]
			other := int32(len(f.Locals))
			f.Locals = append(f.Locals, mir.Local{Kind: mir.LocalTemp, Type: f.Locals[f.Params[0]].Type, Dependent: true})
			f.Blocks[0].Stmts = append(f.Blocks[0].Stmts, mir.Stmt{Kind: mir.StmtBorrow, Dest: mir.LocalPlace(other), Base: mir.LocalPlace(f.Params[0]), Mut: true})
			p.Funcs[held] = f
		}, "used otherwise than by a move, an end, or through its carrier"},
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

// namedText has the ways in which the parameter that a `from` clause names is given a
// window of itself: through a local, through an entry of a map, and through a borrow
// that a loop gives a place and an assignment another. The functions after those hold
// what a mistake could be made of: a parameter that is a struct, functions that are lent to
// be called, what a raw pointer points at, the result of a call, and a parameter that is
// lent to be written.
const namedText = `package main

import "unsafe"

type Node struct {
	kids []Node
	byID map[int]Node
}

func Rest(a []Node, b []Node) (func() int) from a {
	w := a[len(b):]
	a = w
	a = a[1:]
	return func() int {
		return len(a)
	}
}

func Under(a []Node, b []Node) (func() int) from a {
	if q := &a[0].byID[len(b)] {
		a = q.kids[:]
	}
	return func() int {
		return len(a)
	}
}

func Last(a []Node, b []Node) (func() int) from a {
	for _, q := range &a[0].byID {
		if len(b) > 5 {
			q = &a[0]
		}
		a = q.kids[:]
	}
	return func() int {
		return len(a)
	}
}

func Whole(a Node, b Node, f mutating func(), g mutating func()) (func() int) from a {
	mine := []Node{}
	f()
	println(len(b.kids), len(mine))
	return func() int {
		return len(a.kids)
	}
}

func made() []Node {
	return []Node{}
}

func Raw(a []Node, b []Node) (func() int) from a {
	unsafe {
		w := unsafe.Slice(unsafe.SliceData(&b), 1)
		println(len(w))
	}
	x := made()
	println(len(x))
	a = a[1:]
	return func() int {
		return len(a)
	}
}

func Lent(a inout []Node, b map[int]Node) (func() int) from a {
	if q := &b[1] {
		println(len(q.kids))
	}
	return func() int {
		return len(a)
	}
}

func main() {
	nodes := []Node{Node{kids: []Node{}, byID: map[int]Node{}}}
	println(Rest(nodes, nodes[1:])())
}
`

// TestSecondNetHoldsTheParameterOfTheClauseToItself plants the mistakes by which the
// parameter that a `from` clause names could come to stand for a slice that the callers
// do not keep lent while they use the result, and checks that the pass that follows
// every borrow on MIR says so. The checker refuses such programs; this is what stands
// behind it.
func TestSecondNetHoldsTheParameterOfTheClauseToItself(t *testing.T) {
	if problems := mir.VerifyBorrows(drop.Elaborate(loweredText(t, namedText))); len(problems) != 0 {
		t.Fatalf("the program as it is: %q", problems)
	}
	fromOther := func(fn string, what string, accept func(s mir.Stmt) bool) func(t *testing.T, p *mir.Program) {
		return func(t *testing.T, p *mir.Program) {
			f := p.Funcs[funcNamed(t, *p, fn)]
			b, i := stmtWhere(t, f, what, accept)
			s := f.Blocks[b].Stmts[i]
			// An operand and a base are each read by some kinds of statement only: both
			// lead to the other parameter where they led to this one.
			if s.A.Kind == mir.OperandCopy {
				s.A.Place.Root = f.Params[1]
			}
			s.Base.Root = f.Params[1]
			f.Blocks[b].Stmts[i] = s
		}
	}
	window := func(s mir.Stmt) bool {
		return s.Kind == mir.StmtAssign && s.Rv == mir.RvWindow
	}
	// first puts a statement at the head of a function, made from its parameters.
	first := func(fn string, make func(f mir.Func) mir.Stmt) func(t *testing.T, p *mir.Program) {
		return func(t *testing.T, p *mir.Program) {
			f := &p.Funcs[funcNamed(t, *p, fn)]
			s := make(*f)
			s.Span = f.Span
			f.Blocks[0].Stmts = append([]mir.Stmt{s}, f.Blocks[0].Stmts...)
		}
	}
	// given is an assignment of one parameter to another.
	given := func(to int, from int) func(f mir.Func) mir.Stmt {
		return func(f mir.Func) mir.Stmt {
			o := mir.Copy(mir.LocalPlace(f.Params[from]), f.Locals[f.Params[from]].Type)
			return mir.Stmt{Kind: mir.StmtAssign, Rv: mir.RvUse, Dest: mir.LocalPlace(f.Params[to]), A: o}
		}
	}
	const wants = "a slice parameter that was lent for reading is given"
	const value = "a parameter that was lent is given another value"
	const stands = "a parameter or an owner is made to stand for another place"
	cases := []struct {
		name  string
		harm  func(t *testing.T, p *mir.Program)
		wants string
	}{
		{"the bits of another", func(t *testing.T, p *mir.Program) {
			f := p.Funcs[funcNamed(t, *p, "main.Rest")]
			fromOther("main.Rest", "an assignment to the parameter", func(s mir.Stmt) bool {
				return s.Kind == mir.StmtAssign && s.Rv == mir.RvUse && s.Dest.Root == f.Params[0]
			})(t, p)
		}, wants},
		{"a window of another, through a local", fromOther("main.Rest", "a window", window), wants},
		{"an entry of a map of another", func(t *testing.T, p *mir.Program) {
			f := p.Funcs[funcNamed(t, *p, "main.Under")]
			for b := range f.Blocks {
				if f.Blocks[b].Term.Kind == mir.TermFind {
					f.Blocks[b].Term.A.Place.Root = f.Params[1]
					return
				}
			}
			t.Fatalf("main.Under looks for no entry of a map")
		}, wants},
		{"a borrow that is given a place of another on one way", fromOther("main.Last", "the borrow of an element", func(s mir.Stmt) bool {
			return s.Kind == mir.StmtBorrow && len(s.Base.Proj) == 1
		}), wants},
		{"the slice of another in exchange", func(t *testing.T, p *mir.Program) {
			f := p.Funcs[funcNamed(t, *p, "main.Rest")]
			b, i := stmtWhere(t, f, "an assignment to the parameter", func(s mir.Stmt) bool {
				return s.Kind == mir.StmtAssign && s.Rv == mir.RvUse && s.Dest.Root == f.Params[0]
			})
			f.Blocks[b].Stmts[i] = mir.Stmt{Kind: mir.StmtSwap, Dest: mir.LocalPlace(f.Params[0]), Base: mir.LocalPlace(f.Params[1]), Span: f.Blocks[b].Stmts[i].Span}
		}, "what a local refers to is exchanged with what another place holds"},
		{"its own slice taken out, and another put in", func(t *testing.T, p *mir.Program) {
			f := &p.Funcs[funcNamed(t, *p, "main.Rest")]
			b, i := stmtWhere(t, *f, "an assignment to the parameter", func(s mir.Stmt) bool {
				return s.Kind == mir.StmtAssign && s.Rv == mir.RvUse && s.Dest.Root == f.Params[0]
			})
			o := mir.Copy(mir.LocalPlace(f.Params[1]), f.Locals[f.Params[1]].Type)
			f.Locals = append(f.Locals, mir.Local{Kind: mir.LocalTemp, Type: o.Type})
			f.Blocks[b].Stmts[i] = mir.Stmt{Kind: mir.StmtAssign, Rv: mir.RvReplace, Dest: mir.LocalPlace(int32(len(f.Locals) - 1)), Base: mir.LocalPlace(f.Params[0]), A: o, Span: f.Blocks[b].Stmts[i].Span}
		}, "what a local refers to is taken out of it, as if the local owned it"},
		{"what a raw pointer points at", func(t *testing.T, p *mir.Program) {
			f := &p.Funcs[funcNamed(t, *p, "main.Raw")]
			b, i := stmtWhere(t, *f, "a slice of what a raw pointer points at", func(s mir.Stmt) bool {
				return s.Kind == mir.StmtAssign && s.Rv == mir.RvRawSlice
			})
			raw := f.Blocks[b].Stmts[i]
			o := mir.Copy(raw.Dest, f.Locals[raw.Dest.Root].Type)
			after := append([]mir.Stmt{}, f.Blocks[b].Stmts[i+1:]...)
			f.Blocks[b].Stmts = append(f.Blocks[b].Stmts[:i+1], mir.Stmt{Kind: mir.StmtAssign, Rv: mir.RvUse, Dest: mir.LocalPlace(f.Params[0]), A: o, Span: raw.Span})
			f.Blocks[b].Stmts = append(f.Blocks[b].Stmts, after...)
		}, wants},
		{"the result of a call", func(t *testing.T, p *mir.Program) {
			f := p.Funcs[funcNamed(t, *p, "main.Raw")]
			for b := range f.Blocks {
				if f.Blocks[b].Term.Kind == mir.TermCall {
					f.Blocks[b].Term.Dests = []mir.Place{mir.LocalPlace(f.Params[0])}
					return
				}
			}
			t.Fatalf("main.Raw calls nothing")
		}, "a parameter that was lent is given the result of a call"},
		{"another struct", first("main.Whole", given(0, 1)), "a write through _0, which was not lent for writing"},
		{"another struct, of a parameter that the clause does not name", first("main.Whole", given(1, 0)), value},
		{"another function, of a parameter that is lent to be called", first("main.Whole", given(2, 3)), value},
		{"another struct in exchange", first("main.Whole", func(f mir.Func) mir.Stmt {
			return mir.Stmt{Kind: mir.StmtSwap, Dest: mir.LocalPlace(f.Params[0]), Base: mir.LocalPlace(f.Params[1])}
		}), "what a local refers to is exchanged with what another place holds"},
		{"a borrow of another", first("main.Rest", func(f mir.Func) mir.Stmt {
			return mir.Stmt{Kind: mir.StmtBorrow, Dest: mir.LocalPlace(f.Params[0]), Base: mir.LocalPlace(f.Params[1])}
		}), stands},
		{"an entry of a map, by the search for it", func(t *testing.T, p *mir.Program) {
			f := p.Funcs[funcNamed(t, *p, "main.Lent")]
			for b := range f.Blocks {
				if f.Blocks[b].Term.Kind == mir.TermFind {
					f.Blocks[b].Term.Dests = []mir.Place{mir.LocalPlace(f.Params[0])}
					return
				}
			}
			t.Fatalf("main.Lent looks for no entry of a map")
		}, stands},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := loweredText(t, namedText)
			c.harm(t, &p)
			problems := mir.Verify(p)
			problems = append(problems, mir.VerifyBorrows(drop.Elaborate(p))...)
			for _, problem := range problems {
				if strings.Contains(problem, c.wants) {
					return
				}
			}
			t.Errorf("the pass does not say %q; it says %q", c.wants, problems)
		})
	}
}

// windowText has a function that hands the slice it was lent for writing on, and one that
// returns a literal which writes it. Both have a window of the slice in a variable besides.
const windowText = `package main

func Bump(xs inout []int) (mutating func()) from xs {
	return func() {
		xs[0]++
	}
}

func Handed(xs inout []int) (mutating func()) from xs {
	w := &xs[1:]
	println(w[0])
	return Bump(&xs)
}

func Written(xs inout []int) (mutating func()) from xs {
	w := &xs[1:]
	println(w[0])
	return func() {
		xs[0]++
	}
}

func main() {
	xs := []int{1, 2, 3}
	{
		f := Handed(&xs)
		f()
	}
	{
		f := Written(&xs)
		f()
	}
	println(xs[0])
}
`

// TestSecondNetRefusesAWindowThatGoesWithTheFunction has a returned function value refer to
// the variable that has a window, in place of the slice of the caller, and checks that the
// verifier says so: the elements of a window are the caller's, and the window is not.
func TestSecondNetRefusesAWindowThatGoesWithTheFunction(t *testing.T) {
	if problems := mir.Verify(loweredText(t, windowText)); len(problems) != 0 {
		t.Fatalf("the program as it is: %q", problems)
	}
	for _, c := range []struct{ fn, wants string }{
		{"main.Handed", "a window that is gone when the function returns"},
		{"main.Written", "and is a window that this function made"},
	} {
		p := loweredText(t, windowText)
		f := p.Funcs[funcNamed(t, p, c.fn)]
		window := int32(-1)
		for i, l := range f.Locals {
			if l.Name == "w" {
				window = int32(i)
			}
		}
		b, i := stmtWhere(t, f, "a borrow of the whole parameter", func(s mir.Stmt) bool {
			return s.Kind == mir.StmtBorrow && len(s.Base.Proj) == 0 && s.Base.Root == f.Params[0]
		})
		f.Blocks[b].Stmts[i].Base.Root = window
		problems := mir.Verify(p)
		found := false
		for _, problem := range problems {
			found = found || strings.Contains(problem, c.wants)
		}
		if !found {
			t.Errorf("%s: the verifier does not say %q; it says %q", c.fn, c.wants, problems)
		}
	}
}

// fieldText has functions whose clause names a field: one that returns a function value for
// reading, one for writing, one that lends a place, and one that hands on what another call
// made. The caller holds each result in a variable.
const fieldText = `package main

type Set struct {
	items []int
	spare []int
}

func (s Set) All() (func() int) from s.items {
	return func() int {
		return len(s.items)
	}
}

func (s inout Set) Setter() (mutating func(v int)) from s.items {
	return func(v int) {
		s.items[0] = v
	}
}

func (s Set) Rest() []int from s.items {
	return s.items[1:]
}

type Two struct {
	left, right Set
}

func (t Two) All() (func() int) from t.left.items {
	return t.left.All()
}

// These three are called by nothing: a mistake in a clause is for the function itself to show.
func reads(s Set) (func() int) from s.items {
	return func() int {
		return len(s.items)
	}
}

func writes(s inout Set) (mutating func(v int)) from s.items {
	return func(v int) {
		s.items[0] = v
	}
}

func lends(s Set) []int from s.items {
	return s.items[1:]
}

func main() {
	s := Set{items: []int{1, 2}}
	all := s.All()
	println(all())
	set := s.Setter()
	set(4)
	rest := s.Rest()
	println(len(rest))
}
`

// TestSecondNetHoldsAFieldOfTheClause plants the mistakes by which a result that borrows from
// one field could be taken for one that borrows from another, on each side of the call, and
// checks that the verifier says so. The caller changes the other fields while it uses the
// result, so a mistake here would leave the result with storage that is gone.
func TestSecondNetHoldsAFieldOfTheClause(t *testing.T) {
	const items, spare = 0, 1
	good := loweredText(t, fieldText)
	if problems := mir.Verify(good); len(problems) != 0 {
		t.Fatalf("the program as it is: %q", problems)
	}
	if problems := mir.VerifyBorrows(drop.Elaborate(good)); len(problems) != 0 {
		t.Fatalf("the program as it is: %q", problems)
	}
	// of accepts a statement that refers to a field of a variable.
	of := func(kind mir.StmtKind, mut bool) func(s mir.Stmt) bool {
		return func(s mir.Stmt) bool {
			return s.Kind == kind && s.Mut == mut && len(s.Base.Proj) == 1 && s.Base.Proj[0].Field == items
		}
	}
	other := func(fn string, what string, accept func(s mir.Stmt) bool, step int) func(t *testing.T, p *mir.Program) {
		return func(t *testing.T, p *mir.Program) {
			f := p.Funcs[funcNamed(t, *p, fn)]
			b, i := stmtWhere(t, f, what, accept)
			f.Blocks[b].Stmts[i].Base.Proj[step].Field = spare
		}
	}
	// changed gives a field of `s` in main another value, after what a call lent is held.
	changed := func(field int32) func(t *testing.T, p *mir.Program) {
		return func(t *testing.T, p *mir.Program) {
			f := &p.Funcs[funcNamed(t, *p, "main.main")]
			b, i := stmtWhere(t, *f, "what a call lent", of(mir.StmtHeld, false))
			held := f.Blocks[b].Stmts[i]
			at := held.Base
			at.Proj = []mir.Proj{at.Proj[0]}
			at.Proj[0].Field = field
			stmts := append([]mir.Stmt{}, f.Blocks[b].Stmts[:i+1]...)
			stmts = append(stmts, mir.Stmt{Kind: mir.StmtAssign, Rv: mir.RvUse, Dest: at, A: mir.Zero(mir.PlaceType(*p, *f, at)), Drops: true, Span: held.Span})
			stmts = append(stmts, f.Blocks[b].Stmts[i+1:]...)
			f.Blocks[b].Stmts = stmts
		}
	}
	named := func(fn string) func(t *testing.T, p *mir.Program) {
		return func(t *testing.T, p *mir.Program) {
			p.Funcs[funcNamed(t, *p, fn)].From = []types.Source{{At: 0, Path: []int32{spare}}}
		}
	}
	const stands = "borrows from is no temporary that stands for a place"
	const outside = "the result leads to a place that _0 did not lend"
	cases := []struct {
		name  string
		stale bool // VerifyBorrows is asked, and not Verify
		harm  func(t *testing.T, p *mir.Program)
		wants string
	}{
		{"what is held for a call that reads", false, other("main.main", "the field that is held", of(mir.StmtBorrow, false), 0), stands},
		{"what is held for a call that writes", false, other("main.main", "the field that is held", of(mir.StmtBorrow, true), 0), stands},
		{"what a place is said to borrow from", false, other("main.main", "what a call lent", of(mir.StmtHeld, false), 0), "is said to borrow from another place than the one that the call lends"},
		{"the clause of a function that returns a function value", true, named("main.reads"), outside},
		{"the clause of one that writes", true, named("main.writes"), outside},
		{"the clause of one that lends a place", true, named("main.lends"), outside},
		{"what is handed on", false, other("main.Two.All", "the field that is held", func(s mir.Stmt) bool {
			return s.Kind == mir.StmtBorrow && len(s.Base.Proj) == 2
		}, 1), stands},
		{"the field given another value while it is lent", true, changed(items), "is used after what it borrows was changed, moved or freed"},
		{"another field given another value", true, changed(spare), ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := loweredText(t, fieldText)
			c.harm(t, &p)
			problems := mir.Verify(p)
			if c.stale {
				if len(problems) > 0 {
					t.Errorf("the first pass already says %q", problems)
				}
				problems = mir.VerifyBorrows(drop.Elaborate(p))
			}
			if c.wants == "" {
				if len(problems) > 0 {
					t.Errorf("the program is right, and the pass says %q", problems)
				}
				return
			}
			for _, problem := range problems {
				if strings.Contains(problem, c.wants) {
					return
				}
			}
			t.Errorf("the pass does not say %q; it says %q", c.wants, problems)
		})
	}
}

// TestSecondNetHoldsAPlaceLentAgain does the same for a function that is lent its source to write it
// and returns a value that only reads: the caller lends the place anew, for reading, when the call
// has come back. The verifier takes that for the source of the value, so it has to be the same place,
// and the value one that changes nothing.
func TestSecondNetHoldsAPlaceLentAgain(t *testing.T) {
	const text = `package main

type File struct {
	name  string
	lines []string
}

func reader(f inout File) (func() int) from f {
	f.name = "b"
	return func() int { return len(f.lines) }
}

func writer(f inout File) (mutating func() int) from f {
	return func() int {
		f.name = "c"
		return 1
	}
}

func reads() {
	f, g := File{name: "a", lines: []string{}}, File{name: "a", lines: []string{}}
	c := reader(&f)
	println(f.name, c(), g.name)
}

func writes() {
	f := File{name: "a", lines: []string{}}
	c := writer(&f)
	println(c())
}

func main() {
	reads()
	writes()
}
`
	lent := func(f mir.Func, mut bool) (int, int) { // the borrow of the source, before the call or behind it
		return stmtWhere(t, f, "a borrow of the source", func(s mir.Stmt) bool {
			return s.Kind == mir.StmtBorrow && s.Mut == mut && f.Locals[s.Base.Root].Name == "f"
		})
	}
	put := func(f *mir.Func, b int, i int, s mir.Stmt) {
		stmts := append([]mir.Stmt{}, f.Blocks[b].Stmts[:i]...)
		stmts = append(stmts, s)
		f.Blocks[b].Stmts = append(stmts, f.Blocks[b].Stmts[i:]...)
	}
	for _, c := range []struct {
		name  string
		stale bool // VerifyBorrows is asked, and not Verify
		harm  func(p *mir.Program)
		wants string
	}{
		{"as it is", false, func(p *mir.Program) {}, ""},
		{"as it is, and the borrows", true, func(p *mir.Program) {}, ""},
		{"another variable is lent behind the call", false, func(p *mir.Program) {
			f := p.Funcs[funcNamed(t, *p, "main.reads")]
			b, i := lent(f, false)
			for at, l := range f.Locals {
				if l.Name == "g" {
					f.Blocks[b].Stmts[i].Base.Root = int32(at)
				}
			}
		}, "the carrier of the owner does not hold _6, which the owner borrows from"},
		{"what stands for the argument has a second place", false, func(p *mir.Program) {
			f := &p.Funcs[funcNamed(t, *p, "main.reads")]
			b, i := lent(*f, true)
			put(f, b, i, f.Blocks[b].Stmts[i])
		}, "the carrier of the owner does not hold _6, which the owner borrows from"},
		{"a value that writes is given a borrow for reading", false, func(p *mir.Program) {
			f := &p.Funcs[funcNamed(t, *p, "main.writes")]
			b, i := lent(*f, true)
			again := f.Blocks[b].Stmts[i]
			first := again.Dest.Root
			local := f.Locals[first]
			local.ReadOnly = true
			f.Locals = append(f.Locals, local)
			again.Mut = false
			again.Dest = mir.LocalPlace(int32(len(f.Locals) - 1))
			b, i = stmtWhere(t, *f, "a carrier", isCarrier(*p))
			for at := range f.Blocks {
				for j, s := range f.Blocks[at].Stmts {
					if isCarrier(*p)(s) {
						f.Blocks[at].Stmts[j].Args[1].Place = again.Dest
						f.Blocks[at].Stmts[j].Passes[1] = mir.PassRef
					}
				}
			}
			put(f, b, i, again)
		}, "the carrier of the owner does not hold _3, which the owner borrows from"},
		{"the source is changed while the value is used", true, func(p *mir.Program) {
			f := &p.Funcs[funcNamed(t, *p, "main.reads")]
			b, i := lent(*f, false)
			at := f.Blocks[b].Stmts[i].Base
			at.Proj = []mir.Proj{{Kind: mir.ProjField, Field: 1}}
			for f.Blocks[b].Stmts[i].Rv != mir.RvUse || f.Blocks[b].Stmts[i].A.Kind != mir.OperandCopy {
				i++
			}
			put(f, b, i+1, mir.Stmt{Kind: mir.StmtAssign, Rv: mir.RvUse, Dest: at, A: mir.Zero(mir.PlaceType(*p, *f, at)), Drops: true})
		}, "_12 is used after what it borrows was changed, moved or freed"},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := loweredText(t, text)
			c.harm(&p)
			problems := mir.Verify(p)
			if c.stale {
				if len(problems) > 0 {
					t.Errorf("the first pass already says %q", problems)
				}
				problems = mir.VerifyBorrows(drop.Elaborate(p))
			}
			for _, problem := range problems {
				if c.wants != "" && strings.Contains(problem, c.wants) {
					return
				}
			}
			if c.wants != "" || len(problems) > 0 {
				t.Errorf("the pass does not say %q; it says %q", c.wants, problems)
			}
		})
	}
}

// byAddressText has functions that return a function value which only reads the slice that they were
// lent for writing: the value has the address of what is there, and so that of the variable where
// the caller lent a window that a variable has.
const byAddressText = `package main

type Ints []int

func sum(xs inout []int) (func() int) from xs {
	xs[0] = 7
	return func() int { return xs[0] + len(xs) }
}

func look(xs []int) (func() int) from xs { return func() int { return xs[0] + len(xs) } }

func (s inout Ints) total() (func() int) from s { return func() int { return s[0] + len(s) } }

func twice(g sink func() int) (func() int) from g { return func() int { return 2 * g() } }

func show(g func() int) { println(g()) }

func main() {}
`

// TestNetsOnAWindowThatAReaderHasByAddress gives a variable that holds a window another one while
// such a value is used, and asks both nets. The same with a value that the slice was lent to for
// reading is right: that has the bytes of the window for itself.
func TestNetsOnAWindowThatAReaderHasByAddress(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name  string
		wrong string
		right string
	}{
		{"the window is given another start", `
	w := &xs[1:]
	k := sum(&w)
	w = &xs[2:]
	println(k())
`, `
	w := &xs[1:]
	k := look(w)
	w = &xs[2:]
	println(k())
`},
		{"the window is one of another slice", `
	w := &xs[1:]
	k := sum(&w)
	w = &ys[:]
	println(k())
`, `
	w := &xs[1:]
	k := sum(&w)
	println(k())
	w = &ys[:]
	println(w[0])
`},
		{"a loop gives it another one", `
	w := &xs[1:]
	k := sum(&w)
	for i := range 2 {
		println(k())
		w = &ys[i:]
	}
`, `
	w := &xs[1:]
	for i := range 2 {
		k := sum(&w)
		println(k())
		w = &ys[i:]
	}
`},
		{"a method has it", `
	w := &zs[1:]
	k := w.total()
	w = &zs[2:]
	println(k())
`, `
	w := &zs[1:]
	k := w.total()
	println(k())
	w = &zs[2:]
	println(w[0])
`},
		{"another value took the first one over", `
	w := &xs[1:]
	k := twice(sum(&w))
	w = &ys[:]
	println(k())
`, `
	w := &xs[1:]
	k := twice(look(w))
	w = &ys[:]
	println(k())
`},
		{"the value was given to another variable", `
	w := &xs[1:]
	k := sum(&w)
	g := k
	w = &ys[:]
	println(g())
`, `
	w := &xs[1:]
	k := look(w)
	g := k
	w = &ys[:]
	println(g())
`},
		{"a deferred call has it", `
	w := &xs[1:]
	defer show(sum(&w))
	w = &ys[:]
`, `
	w := &xs[1:]
	k := look(w)
	defer show(k)
	w = &ys[:]
`},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			const head = "\nfunc f(xs, ys inout []int, zs inout Ints) {"
			netsOnView(t, c.name, byAddressText+head+c.wrong+"}\n", true)
			netsOnView(t, c.name, byAddressText+head+c.right+"}\n", false)
		})
	}
}

// TestVerifierWantsToKnowWhatWasLentForWriting takes the mark off the temporary that stands for
// such a slice: both nets would take the value for one that has the bytes.
func TestVerifierWantsToKnowWhatWasLentForWriting(t *testing.T) {
	t.Parallel()
	for _, body := range []string{"\tk := sum(&xs)\n\tprintln(k())\n", "\tk := sum(&xs[1:])\n\tprintln(k())\n"} {
		p := loweredText(t, byAddressText+"\nfunc f(xs inout []int) {\n"+body+"}\n")
		f := &p.Funcs[funcNamed(t, p, "main.f")]
		marks := 0
		for i := range f.Locals {
			if f.Locals[i].Borrow == mir.BorrowWrite {
				f.Locals[i].Borrow = mir.BorrowNone
				marks++
			}
		}
		if marks == 0 {
			t.Fatalf("no temporary of%s says that the slice was lent for writing", body)
		}
		if problems := strings.Join(mir.Verify(p), "\n"); !strings.Contains(problems, "stands for a place that main.sum is lent for writing, and does not say so") {
			t.Errorf("without the mark the verifier says %q", problems)
		}
	}
}
