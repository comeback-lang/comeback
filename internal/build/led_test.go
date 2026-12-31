package build

import (
	"slices"
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/drop"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/own"
)

// TestNetsOnLedBorrows holds both nets, each by itself, to the borrows and windows that the body of a loop
// over a function gives another place. Where wrong is set, the ownership checker refuses the program, and
// where stale is set as well, the second net finds alone that a borrow is used after what it leads to was
// changed or freed. The others are taken by both.
func TestNetsOnLedBorrows(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name  string
		wrong bool
		stale bool
		body  string
	}{
		{"a borrow goes from element to element", false, false, `
	p := &xs[0]
	for v := range count(n) {
		if xs[v] > p {
			p = &xs[v]
		}
	}
	println(p)
	xs = append(xs, 1)`},
		{"what the borrow leads to is changed behind the loop, and the borrow is used", true, true, `
	p := &xs[0]
	for v := range count(n) {
		p = &xs[v]
	}
	xs = append(xs, 1)
	println(p)`},
		{"what the borrow led to before the loop is changed behind it", true, true, `
	ys := []int{1, 2, 3}
	p := &xs[0]
	for v := range count(n) {
		if v == 1 {
			p = &ys[v]
		}
	}
	xs = append(xs, 1)
	println(p)`},
		{"what the borrow led to before the loop is changed in the body that leads it elsewhere", true, true, `
	ys := []int{1, 2, 3}
	p := &xs[0]
	for v := range count(n) {
		println(p)
		xs = append(xs, v)
		if v == 1 {
			p = &ys[v]
		}
	}`},
		{"the body changes what it gave the borrow in the turn before", true, true, `
	ys := []int{1, 2, 3}
	p := &xs[0]
	for v := range count(n) {
		ys = append(ys, v)
		println(p)
		p = &ys[v]
	}`},
		{"the body changes it, and gives the borrow a place of it before the borrow is used", false, false, `
	ys := []int{1, 2, 3}
	p := &xs[0]
	for v := range count(n) {
		ys = append(ys, v)
		p = &ys[v]
		println(p)
	}
	println(p)`},
		{"the borrow is given what the turn owns", true, true, `
	p := &xs[0]
	for v := range count(n) {
		mine := []int{v}
		p = &mine[0]
	}
	println(p)`},
		{"the borrow is given what the turn owns, and is used in the next one", true, true, `
	p := &xs[0]
	for v := range count(n) {
		println(p)
		mine := []int{v}
		p = &mine[0]
	}`},
		{"a borrow that the turn declares is given what the turn owns", false, false, `
	for v := range count(n) {
		mine := []int{v, v + 1}
		p := &mine[0]
		p = &mine[1]
		println(p)
	}`},
		{"the borrow is given the variable of the loop", true, true, `
	first := 1
	p := &first
	for v := range count(n) {
		p = &v
	}
	println(p)`},
		{"the inner loop leads the borrow to what a turn of the outer one owns", true, true, `
	p := &xs[0]
	for v := range count(n) {
		mine := []int{v}
		for w := range count(v) {
			p = &mine[w]
		}
	}
	println(p)`},
		{"the inner loop leads a borrow of the turn to what the turn owns", false, false, `
	for v := range count(n) {
		mine := []int{v, 1}
		p := &mine[0]
		for w := range count(v) {
			p = &mine[w]
		}
		println(p)
	}`},
		{"a window goes along, and its slice is given away behind its last use", false, false, `
	ys := []int{1, 2, 3}
	w := ys[0:]
	for v := range count(n) {
		w = w[1:]
		println(w[0], v)
	}
	println(keep(ys))`},
		{"a window goes along, and its slice is given away before its last use", true, true, `
	ys := []int{1, 2, 3}
	w := ys[0:]
	for v := range count(n) {
		w = w[1:]
		println(w[0], v)
	}
	println(keep(ys), len(w), w[0])`},
		{"the window that a borrow was made from ends, and its slice is changed", true, true, `
	ys := []int{1, 2, 3}
	w := ys[0:]
	p := &w[0]
	for v := range count(n) {
		w = ys[v:]
		p = &w[0]
	}
	ys = append(ys, 1)
	println(p)`},
		{"one of two borrows is led to the slice that is changed", false, false, `
	ys := []int{1, 2, 3}
	p, q := &xs[0], &ys[0]
	for v := range count(n) {
		p = &xs[v]
		q = &ys[v]
	}
	println(q)
	ys = append(ys, 1)
	println(p)`},
		{"the other of two borrows is led to the slice that is changed", true, true, `
	ys := []int{1, 2, 3}
	p, q := &xs[0], &ys[0]
	for v := range count(n) {
		p = &xs[v]
		q = &ys[v]
	}
	println(p)
	ys = append(ys, 1)
	println(q)`},
		{"the borrow is led to what the body gives away", true, true, `
	a, b := open("a"), open("b")
	p := &b
	for v := range count(n) {
		p = &a
		if v == 1 {
			eat(a)
			break
		}
	}
	println(p.name)`},
		{"what the borrow is led to is freed behind the loop", true, true, `
	p := &xs[0]
	{
		ys := []int{1, 2, 3}
		for v := range count(n) {
			p = &ys[v]
		}
	}
	println(p)`},
		{"the borrow leads to an entry that the body takes out", true, true, `
	first := 1
	p := &first
	for v := range count(n) {
		m["a"] = v
		p = &m["a"] or { break }
		if v == 1 {
			delete(m, "a")
		}
	}
	println(p)`},
		{"the borrow is written through in the body and behind the loop", false, false, `
	ys := []int{1, 2, 3}
	p := &ys[0]
	for v := range count(n) {
		p += v
		p = &ys[v]
		p++
	}
	p++
	println(ys[0])`},
		{"what the borrow for writing leads to is read before its last use", true, false, `
	ys := []int{1, 2, 3}
	p := &ys[0]
	for v := range count(n) {
		p = &ys[v]
	}
	println(ys[0])
	p++`},
		{"two borrows for writing are led to one slice", true, false, `
	ys := []int{1, 2, 3}
	p := &ys[0]
	q := &xs[0]
	for v := range count(n) {
		p = &ys[v]
		q = &ys[v]
	}
	p++
	q++`},
		{"the function that makes the turns reads what the body leads a borrow for writing to", true, false, `
	g := Group{name: "g", files: []File{open("a")}}
	spare := open("b")
	p := &spare
	for name := range g.Names() {
		p.name = name
		p = &g.files[0]
	}`},
		{"the borrow is written through before the loop alone, and the body reads beside it", false, false, `
	ys := []int{1, 2, 3}
	p := &ys[0]
	p++
	for v := range count(n) {
		p = &ys[v]
		println(ys[0])
		println(p)
	}`},
		{"what the borrow led to before the loop is read in the body, which writes nothing", false, false, `
	ys, zs := []int{1, 2, 3}, []int{4}
	p := &zs[0]
	for v := range count(n) {
		println(zs[0])
		p = &ys[v]
	}
	p = &ys[0]
	p++`},
		{"what the borrow led to before the loop is read in the body, which writes through it", true, false, `
	ys, zs := []int{1, 2, 3}, []int{4}
	p := &zs[0]
	for v := range count(n) {
		println(zs[0])
		p++
		p = &ys[v]
	}`},
		{"the body reads beside a write through the borrow, and gives it another place in one turn", true, false, `
	ys, zs := []int{1, 2, 3}, []int{4}
	p := &zs[0]
	for v := range count(n) {
		println(zs[0])
		p++
		if v == 1 {
			p = &ys[v]
		}
	}`},
		{"a borrow that is made from it is written through behind the loop", false, false, `
	files := []File{open("a"), open("b")}
	p := &files[0]
	for v := range count(n) {
		p = &files[v]
	}
	q := &p.name
	q = "other"`},
		{"a borrow that is given a place of it is written through behind the loop", false, false, `
	files, spare := []File{open("a"), open("b")}, "spare"
	p := &files[0]
	q := &spare
	for v := range count(n) {
		p = &files[v]
	}
	q = &p.name
	q = "other"`},
		{"a borrow that was written through is given a place of it behind the loop, and only read", false, false, `
	files, spare := []File{open("a"), open("b")}, "spare"
	p := &files[0]
	q := &spare
	q = "other"
	for v := range count(n) {
		p = &files[v]
	}
	q = &p.name
	println(q)`},
		{"what the borrow is led to is read by another one, and it was written through before the loop alone", false, false, `
	files, spare := []File{open("a"), open("b")}, open("c")
	r := &files[1]
	p := &spare
	p.name = "other"
	for v := range count(n) {
		p = &files[v]
		println(r.name, p.name)
	}
	println(p.name, r.name)`},
		{"the same with windows", false, false, `
	ys, zs := []int{1, 2, 3}, []int{4}
	r := &ys[1:]
	w := &zs[:]
	w[0] = 5
	for v := range count(n) {
		w = &ys[v:]
		println(r[0], w[0])
	}
	println(w[0], r[0])`},
		{"a window is led to what a view of the body borrows", false, false, `
	data, other := []byte("data"), []byte("other")
	w := other[:]
	for v := range count(n) {
		r := Part{at: data[v:], n: v}
		w = r.at
	}
	println(len(w), w[0])`},
		{"a window is led to what a view of the body borrows, and that is changed behind the loop", true, true, `
	data, other := []byte("data"), []byte("other")
	w := other[:]
	for v := range count(n) {
		r := Part{at: data[v:], n: v}
		w = r.at
	}
	data = append(data, 1)
	println(len(w), w[0])`},
		{"a slice that is cut in the body before anything says that it owns its elements", false, false, `
	var made []int
	for v := range count(n) {
		made = made[:0]
		made = append(made, v, v)
	}
	println(len(made))`},
		{"a slice that the body gives a value of its own", false, false, `
	var made []int
	for v := range count(n) {
		made = []int{v}
	}
	println(len(made))`},
		{"a borrow is given the place that another one was given in the turn before", true, true, `
	ys, zs, ws := []int{1, 2, 3}, []int{4}, []int{5}
	q := &zs[0]
	p := &ws[0]
	for v := range count(n) {
		println(q)
		q = &p
		p = &ys[v]
	}
	ys = append(ys, 1)
	println(q)`},
		{"a borrow is given one of two parts of a value that the body uses as a whole", false, false, `
	pair, spare := Pair{open("a"), open("b")}, open("c")
	p := &spare
	for v := range count(n) {
		both(pair)
		p = &pair.a
		if v == 1 {
			p = &pair.b
		}
	}
	println(p.name)`},
		{"one of the two parts is given another value behind the loop", true, true, `
	pair, spare := Pair{open("a"), open("b")}, open("c")
	p := &spare
	for v := range count(n) {
		both(pair)
		p = &pair.a
		if v == 1 {
			p = &pair.b
		}
	}
	pair.a = open("d")
	println(p.name)`},
		{"two borrows for reading lead to one value, and the body gives one another place", false, false, `
	files := []File{open("a"), open("b")}
	p, q := &files[0], &files[0]
	for v := range count(n) {
		p = &files[v]
	}
	println(q.name, p.name)`},
		{"what the borrow led to before the loop is read, and then the body writes through it", true, false, `
	ys := []int{1, 2, 3}
	p := &ys[0]
	println(ys[0])
	for v := range count(n) {
		p = v
		p = &xs[v]
	}`},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			program := loweredText(t, capturesText+c.body+"\n}\n")
			if problems := mir.Verify(program); len(problems) > 0 {
				t.Fatalf("the verifier says: %s", strings.Join(problems, "\n"))
			}
			found := own.Check(program)
			built := drop.Elaborate(program)
			problems := append(mir.VerifyBorrows(built), mir.VerifyFrees(built)...)
			if c.wrong && len(found) == 0 {
				t.Error("the ownership checker accepts the function")
			}
			if c.stale && len(problems) == 0 {
				t.Error("without the ownership checker, the second net accepts the function")
			}
			if !c.wrong && len(found) > 0 {
				t.Errorf("the ownership checker says: %s", found[0].Message)
			}
			if !c.wrong && len(problems) > 0 {
				t.Errorf("the second net says: %s", strings.Join(problems, "\n"))
			}
		})
	}
}

// TestNetsOnBorrowsLedToPackageVariables holds both nets to a window that the body of a loop leads to a package
// variable. A function names one without capturing it, so the body says itself which of them it is: only then does
// the function around the loop know that the window does not refer to what its caller lent it.
func TestNetsOnBorrowsLedToPackageVariables(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name  string
		wrong bool
		body  string
	}{
		{"the window goes to the caller", true, `
	p := xs[:]
	for v := range count(n) {
		r := Row{key: data[v:]}
		p = r.key
	}
	return p`},
		{"the window goes to the caller, and leads to a part of the package variable", true, `
	p := xs[:]
	for v := range count(n) {
		r := Row{key: both.second[v:]}
		p = r.key
	}
	return p`},
		{"the window leads to the caller's slice or to the first package variable", true, either("data")},
		{"the window leads to the caller's slice or to the second package variable", true, either("more")},
		{"the window leads to the caller's slice or to the third package variable", true, either("last")},
		{"one window goes on to another one, which goes to the caller", true, `
	p, q := xs[:], xs[:]
	for v := range count(n) {
		r := Row{key: data[v:]}
		p = q
		q = r.key
	}
	return p`},
		{"the inner of two loops leads the window there", true, `
	p := xs[:]
	for v := range count(n) {
		for w := range count(v) {
			r := Row{key: data[w:]}
			p = r.key
		}
	}
	return p`},
		{"the window is used here alone", false, `
	p := xs[:]
	for v := range count(n) {
		r := Row{key: data[v:]}
		p = r.key
	}
	println(len(p))
	return xs`},
		{"the window is led there by one loop and on by another, whose body names the package variable", false, `
	p := xs[:]
	for v := range count(n) {
		r := Row{key: data[v:]}
		p = r.key
	}
	for v := range count(n) {
		println(len(p), len(data))
		p = p[v:]
	}
	return xs`},
		{"a literal gives a view of the package variable another value, and names the variable", false, `
	r := Row{key: data[:]}
	shorten := func() {
		println(len(data))
		r.key = r.key[1:]
	}
	shorten()
	println(len(r.key), n)
	return xs`},
		{"another window goes to the caller", false, `
	p, q := xs[:], xs[:]
	for v := range count(n) {
		r := Row{key: data[v:]}
		p = r.key
		q = xs[v:]
	}
	println(len(p))
	return q`},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			program := loweredText(t, packageText+c.body+"\n}\n")
			if problems := mir.Verify(program); len(problems) > 0 {
				t.Fatalf("the verifier says: %s", strings.Join(problems, "\n"))
			}
			found := own.Check(program)
			problems := mir.VerifyBorrows(drop.Elaborate(program))
			if (len(found) > 0) != c.wrong {
				t.Errorf("the ownership checker says: %v", found)
			}
			if (len(problems) > 0) != c.wrong {
				t.Errorf("the second net says: %s", strings.Join(problems, "\n"))
			}
			if !c.wrong {
				return
			}
			// Without the word of the body, the function around the loop is asked of nothing, so the ownership checker
			// and the verifier have to find that it is missing, each by itself.
			for i, f := range program.Funcs {
				program.Funcs[i].Leads = []mir.Lead{}
				for b, block := range f.Blocks {
					kept := []mir.Stmt{}
					for _, s := range block.Stmts {
						if s.Kind != mir.StmtHeld {
							kept = append(kept, s)
						}
					}
					program.Funcs[i].Blocks[b].Stmts = kept
				}
			}
			strays := false
			for _, d := range own.Check(program) {
				strays = strays || d.Code != "E1501"
			}
			if !strays {
				t.Error("the ownership checker takes a body that does not say where it leads the window")
			}
			said := strings.Join(append(mir.Verify(program), mir.VerifyBorrows(program)...), "\n")
			if want := "the body of a loop gives a borrow a place that it does not say it does"; !strings.Contains(said, want) {
				t.Errorf("the verifier says %q, want %q", said, want)
			}
		})
	}
}

// either is a function that lends a part of its slice or of a package variable. One of the three has the number among
// the package variables that the slice has among what the body captured, and they are told apart all the same.
func either(name string) string {
	return `
	p := xs[:]
	for v := range count(n) {
		if v == 1 {
			p = xs[v:]
			continue
		}
		r := Row{key: ` + name + `[v:]}
		p = r.key
	}
	return p`
}

// packageText begins a program with package variables, in a function that lends a part of what it is lent.
const packageText = `package main

type Row view struct {
	key []byte
}

type Pair struct {
	first  []byte
	second []byte
}

var data = []byte("abcdef")
var more = []byte("ghi")
var last = []byte("jkl")
var both = Pair{first: []byte("abc"), second: []byte("def")}

func count(n int) (func(func(int) bool)) {
	return func(yield func(int) bool) {
		for i := range n {
			if !yield(i) {
				return
			}
		}
	}
}

func main() {
	println(len(pick(data, 2)), len(both.first))
}

func pick(xs []byte, n int) []byte from xs {`

// ledBody returns where a program has the body of a loop that is handed borrows in slots, and the function
// around the loop.
func ledBody(p mir.Program) (int, int) {
	body, around := -1, -1
	for i, f := range p.Funcs {
		if len(f.Leads) > 0 {
			body = i
		}
	}
	for i, f := range p.Funcs {
		for _, block := range f.Blocks {
			for _, s := range block.Stmts {
				if s.Kind == mir.StmtAssign && s.Rv == mir.RvClosure && int(s.Func) == body {
					around = i
				}
			}
		}
	}
	return body, around
}

// TestVerifierOnLedBorrows breaks one program in one way at a time. In each the body of a loop, and the
// function around it, no longer say the same of a borrow that the body gives another place, or the body
// does what they do not say.
func TestVerifierOnLedBorrows(t *testing.T) {
	t.Parallel()
	const text = `
	ys, zs, first := []int{1, 2, 3}, []int{4}, 5
	p, q := &first, &zs[0]
	for v := range count(n) {
		p = &xs[v]
		q += p
		q = &ys[v]
	}
	println(p)
	q++`
	// held changes the statement after the loop that says what a slot may refer to, by its place among those.
	held := func(k int, change func(s *mir.Stmt)) func(p *mir.Program, body int, around int) {
		return func(p *mir.Program, body int, around int) {
			for _, block := range p.Funcs[around].Blocks {
				at := 0
				for j, s := range block.Stmts {
					if s.Kind != mir.StmtHeld || !p.Types.IsBorrow(p.Funcs[around].Locals[s.Dest.Root].Type) {
						continue
					}
					if at == k {
						change(&block.Stmts[j])
					}
					at++
				}
			}
		}
	}
	// lead changes what the body says of a slot.
	lead := func(slot int, change func(l *mir.Lead)) func(p *mir.Program, body int, around int) {
		return func(p *mir.Program, body int, around int) {
			for i := range p.Funcs[body].Leads {
				if slot == 0 || p.Types.Writes(p.Funcs[body].Locals[p.Funcs[body].Params[p.Funcs[body].Leads[i].Slot]].Type) {
					change(&p.Funcs[body].Leads[i])
				}
			}
		}
	}
	const written = 1
	for _, c := range []struct {
		name  string
		harm  func(p *mir.Program, body int, around int)
		wants string
	}{
		{"the program as it is", func(p *mir.Program, body int, around int) {}, ""},
		{"the body does not say where it leads the borrows", func(p *mir.Program, body int, around int) {
			p.Funcs[body].Leads = []mir.Lead{}
		}, "a borrow is said to be held where no call has yielded one"},
		{"neither the body nor the function around it says where the borrows are led", func(p *mir.Program, body int, around int) {
			p.Funcs[body].Leads = []mir.Lead{}
			for b, block := range p.Funcs[around].Blocks {
				kept := []mir.Stmt{}
				for _, s := range block.Stmts {
					if s.Kind != mir.StmtHeld || !p.Types.IsBorrow(p.Funcs[around].Locals[s.Dest.Root].Type) {
						kept = append(kept, s)
					}
				}
				p.Funcs[around].Blocks[b].Stmts = kept
			}
		}, "the body of a loop gives a borrow a place that it does not say it does"},
		{"the view behind a borrow of a number is said to borrow something", lead(0, func(l *mir.Lead) { l.Behind = true }), "a borrow of no view is said to lead to one that borrows something"},
		{"behind the loop the view there is said to borrow the place", held(0, func(s *mir.Stmt) { s.Behind = true }), "is said to borrow from another place than the one that the call lends"},
		{"the body names a part that is not there", lead(0, func(l *mir.Lead) { l.From.Path = []int32{0} }), "a borrow is led to a part of what has none"},
		{"the body names a capture that is not there", lead(0, func(l *mir.Lead) { l.From.At = 90 }), "a borrow is led to something that the body of a loop did not capture"},
		{"the body names something that is no slot", func(p *mir.Program, body int, around int) {
			for i := range p.Funcs[body].Leads {
				p.Funcs[body].Leads[i].Slot = p.Funcs[body].Leads[i].From.At
			}
		}, "a borrow is led elsewhere, and is not handed to the body of a loop in a slot"},
		{"the borrow for writing is led to what is only read", func(p *mir.Program, body int, around int) {
			f := p.Funcs[body]
			for _, l := range f.Leads {
				if p.Types.Writes(f.Locals[f.Params[l.Slot]].Type) {
					f.Locals[f.Params[l.From.At]].ReadOnly = true
				}
			}
		}, "a borrow for writing is led to what the body of a loop only reads"},
		{"the body says that it writes through a borrow for reading", func(p *mir.Program, body int, around int) {
			f := &p.Funcs[body]
			for _, l := range f.Leads {
				if !p.Types.Writes(f.Locals[f.Params[l.Slot]].Type) {
					f.Through = append(f.Through, int32(l.Slot))
				}
			}
		}, "something is written through that is no borrow for writing in a slot"},
		{"a slot in a literal that is no body of a loop", func(p *mir.Program, body int, around int) {
			p.Funcs[body].Loop = false
		}, "holds a borrow, and is neither a temporary nor a result"},
		{"the function value goes to a variable", func(p *mir.Program, body int, around int) {
			for _, block := range p.Funcs[around].Blocks {
				for _, s := range block.Stmts {
					if s.Kind == mir.StmtAssign && s.Rv == mir.RvClosure && int(s.Func) == body {
						p.Funcs[around].Locals[s.Dest.Root].Kind = mir.LocalVar
					}
				}
			}
		}, "the body of a loop that leads a borrow elsewhere is not handed to one call alone"},
		{"the function value is made twice", func(p *mir.Program, body int, around int) {
			for b, block := range p.Funcs[around].Blocks {
				for _, s := range block.Stmts {
					if s.Kind == mir.StmtAssign && s.Rv == mir.RvClosure && int(s.Func) == body {
						block.Stmts = append(block.Stmts, s)
					}
				}
				p.Funcs[around].Blocks[b] = block
			}
		}, "the body of a loop that leads a borrow elsewhere is not handed to one call alone"},
		{"after the loop the slot is said to refer to something else", held(0, func(s *mir.Stmt) { s.Base = mir.LocalPlace(0) }), "is said to borrow from another place than the one that the call lends"},
		{"after the loop the slot is said to refer to the new place alone", held(0, func(s *mir.Stmt) { s.Flag = false }), "is said to borrow from another place than the one that the call lends"},
		{"after the loop a borrow for writing is said to be one for reading", held(written, func(s *mir.Stmt) { s.Mut = false }), "is said to borrow from another place than the one that the call lends"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			program := loweredText(t, capturesText+text+"\n}\n")
			body, around := ledBody(program)
			if body < 0 || around < 0 || len(program.Funcs[body].Leads) != 2 {
				t.Fatalf("no body of a loop leads two borrows elsewhere: %d in %d", body, around)
			}
			c.harm(&program, body, around)
			problems := mir.Verify(program)
			if len(problems) == 0 {
				problems = mir.VerifyBorrows(program)
			}
			found := strings.Join(problems, "\n")
			if c.wants == "" && found != "" || !strings.Contains(found, c.wants) {
				t.Errorf("the verifier says %q, want %q", found, c.wants)
			}
		})
	}
}

// TestVerifierOnWhatALedViewBorrows breaks what is said of a list that the view behind a led borrow borrows, where the list has
// views of the very type that the borrow leads to: that the view borrows it and the borrow does not lead there.
func TestVerifierOnWhatALedViewBorrows(t *testing.T) {
	t.Parallel()
	const text = `
type Twig view struct {
	kids []Twig
	key  []byte
}

func f(b []byte) {
	none := []Twig{}
	list := []Twig{Twig{kids: none, key: b}}
	one := Twig{kids: none, key: b}
	cur := &one
	for v := range count(2) {
		println(v)
		one.kids = list
		cur = &one
	}
	println(len(cur.kids))
}
`
	// says changes what the body says of its leads, and where both is set what is said of them behind the loop as well.
	says := func(behind bool, both bool) func(p *mir.Program, body int, around int) {
		return func(p *mir.Program, body int, around int) {
			for i, l := range p.Funcs[body].Leads {
				p.Funcs[body].Leads[i].Behind = behind && p.OfViews(p.Funcs[body], l.Slot)
			}
			for b, block := range p.Funcs[around].Blocks {
				for j, s := range block.Stmts {
					if both && s.Kind == mir.StmtHeld && p.Types.IsBorrow(p.Funcs[around].Locals[s.Dest.Root].Type) {
						p.Funcs[around].Blocks[b].Stmts[j].Behind = behind
					}
				}
			}
		}
	}
	for _, c := range []struct {
		name  string
		harm  func(p *mir.Program, body int, around int)
		wants string
	}{
		{"the program as it is", func(p *mir.Program, body int, around int) {}, ""},
		{"the body alone says that the borrow leads to all of them", says(false, false), "is said to borrow from another place than the one that the call lends"},
		{"the body alone says that the view borrows all of them", says(true, false), "is said to borrow from another place than the one that the call lends"},
		{"the borrow is said to lead to what the view borrows", says(false, true), "the body of a loop gives a borrow of a view that borrows what it does not say"},
		{"the view is said to borrow what the borrow leads to", says(true, true), "the body of a loop gives a borrow a place that it does not say it does"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			program := loweredText(t, strings.Replace(ledViewText, "\nfunc main() {}\n", text, 1)+"\nfunc main() {}\n")
			body, around := ledBody(program)
			if body < 0 || around < 0 {
				t.Fatalf("no body of a loop leads a borrow elsewhere: %d in %d", body, around)
			}
			behind := 0
			for _, l := range program.Funcs[body].Leads {
				if l.Behind {
					behind++
				}
			}
			if behind == 0 || behind == len(program.Funcs[body].Leads) {
				t.Fatalf("%d of %d leads are to what a view borrows", behind, len(program.Funcs[body].Leads))
			}
			c.harm(&program, body, around)
			problems := mir.Verify(program)
			if len(problems) == 0 {
				problems = mir.VerifyBorrows(program)
			}
			found := strings.Join(problems, "\n")
			if c.wants == "" && found != "" || !strings.Contains(found, c.wants) {
				t.Errorf("the verifier says %q, want %q", found, c.wants)
			}
		})
	}
}

// TestVerifierOnReturnsFromLoops breaks what is said of a borrow that a turn gives another place where the function around
// the loop returns in that turn, and of one that a deferred call undoes.
func TestVerifierOnReturnsFromLoops(t *testing.T) {
	t.Parallel()
	const text = `
	ys, first := []int{1, 2, 3}, 5
	p := &first
	for v := range count(n) {
		if v == 1 {
			p = &ys[v]
			defer bump(&p)
			return
		}
	}
	println(p)`
	leads := func(change func(l *mir.Lead)) func(p *mir.Program, body int, around int) {
		return func(p *mir.Program, body int, around int) {
			for i := range p.Funcs[body].Leads {
				change(&p.Funcs[body].Leads[i])
			}
		}
	}
	// each changes the statements of the function around the loop.
	each := func(change func(s *mir.Stmt) bool) func(p *mir.Program, body int, around int) {
		return func(p *mir.Program, body int, around int) {
			for b, block := range p.Funcs[around].Blocks {
				kept := []mir.Stmt{}
				for _, s := range block.Stmts {
					if change(&s) {
						kept = append(kept, s)
					}
				}
				p.Funcs[around].Blocks[b].Stmts = kept
			}
		}
	}
	holds := func(p *mir.Program, around int, s mir.Stmt) bool {
		return s.Kind == mir.StmtHeld && p.Types.IsBorrow(p.Funcs[around].Locals[s.Dest.Root].Type)
	}
	for _, c := range []struct {
		name  string
		harm  func(p *mir.Program, body int, around int)
		wants string
	}{
		{"the program as it is", func(p *mir.Program, body int, around int) {}, ""},
		{"the body does not say that the function returns then", leads(func(l *mir.Lead) { l.Returns = false }), "a borrow is said to be held where no call has yielded one"},
		{"nothing is said where the function returns", func(p *mir.Program, body int, around int) {
			each(func(s *mir.Stmt) bool { return !holds(p, around, *s) })(p, body, around)
		}, "nothing says what the result of main.f.func1 borrows from"},
		{"what is said there names another place", func(p *mir.Program, body int, around int) {
			each(func(s *mir.Stmt) bool {
				if holds(p, around, *s) {
					s.Base = mir.LocalPlace(0)
				}
				return true
			})(p, body, around)
		}, "is said to borrow from another place than the one that the call lends"},
		{"nothing compares the number that the body leaves with", each(func(s *mir.Stmt) bool {
			if s.Kind == mir.StmtAssign && s.Rv == mir.RvBinary && s.B.Kind == mir.OperandConst {
				s.B = mir.Int(9)
			}
			return true
		}), "nothing asks behind a loop whether its body returned"},
		{"the calls undo something that the body did not capture", func(p *mir.Program, body int, around int) {
			p.Funcs[body].Undone = []int32{90}
		}, "something is undone by the calls of a body that puts none off"},
		{"the calls undo something, and there are none", func(p *mir.Program, body int, around int) {
			p.Funcs[body].Undone, p.Funcs[body].Later = []int32{0}, 0
		}, "something is undone by the calls of a body that puts none off"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			program := loweredText(t, capturesText+text+"\n}\n")
			body, around := ledBody(program)
			if body < 0 || around < 0 || len(program.Funcs[body].Leads) != 1 || !program.Funcs[body].Leads[0].Returns {
				t.Fatalf("no body of a loop leads one borrow elsewhere where it returns: %d in %d", body, around)
			}
			c.harm(&program, body, around)
			problems := mir.Verify(program)
			if len(problems) == 0 {
				problems = mir.VerifyBorrows(program)
			}
			found := strings.Join(problems, "\n")
			if c.wants == "" && found != "" || !strings.Contains(found, c.wants) {
				t.Errorf("the verifier says %q, want %q", found, c.wants)
			}
		})
	}
}

// TestVerifierOnLeadsOfOtherWaysOut says of a borrow, or a view, that a turn gives something before it leaves the loop by
// `break`, that the function around the loop returns in that turn. Nothing is said behind the loop then, where the function goes on
// with it, so the second net has to find that in the body.
func TestVerifierOnLeadsOfOtherWaysOut(t *testing.T) {
	t.Parallel()
	const views = `
type Line view struct {
	key []byte
}

type Page view struct {
	rows []Line
	key  []byte
}

func f(b, c []byte) {
	none, rows := []Line{}, []Line{Line{key: c}}
	first, other, page := Page{rows: none, key: b}, Page{rows: rows, key: c}, Page{rows: none, key: b}
	row, cur := Line{key: b}, &first
	for v := range count(2) {
		println(v)
		TURN
		break
	}
	println(len(row.key), len(page.rows), len(cur.key), len(other.rows))
}
`
	for _, turn := range []string{"row = rows[0]", "page = Page{rows: rows, key: b}", "page = other", "page.rows = rows", "cur = &other"} {
		t.Run(turn, func(t *testing.T) {
			t.Parallel()
			text := strings.Replace(ledViewText, "\nfunc main() {}\n", strings.Replace(views, "TURN", turn, 1), 1) + "\nfunc main() {}\n"
			program := loweredText(t, text)
			body, around := ledBody(program)
			if body < 0 || around < 0 {
				t.Fatalf("no body of a loop leads a borrow elsewhere: %d in %d", body, around)
			}
			if found := append(mir.Verify(program), mir.VerifyBorrows(program)...); len(found) > 0 {
				t.Fatalf("the program as it is: %s", strings.Join(found, "\n"))
			}
			// All of the leads, and each by itself. What the view behind a borrow borrows goes with the place that the borrow is led to.
			said := program.Funcs[body].Leads
			for at := 0; at <= len(said); at++ {
				if at < len(said) && said[at].Behind {
					continue
				}
				program.Funcs[body].Leads = slices.Clone(said)
				for i := range said {
					if i == at || at == len(said) {
						program.Funcs[body].Leads[i].Last, program.Funcs[body].Leads[i].Returns = true, true
					}
				}
				if found := strings.Join(mir.VerifyBorrows(program), "\n"); !strings.Contains(found, "the body of a loop gives a ") {
					t.Errorf("lead %d of %d is said to hold where the function returns, and the verifier says %q", at, len(said), found)
				}
			}
		})
	}
}

// TestWhatAViewBorrowsGoesWithItsPlace takes away what the body of a loop says of the views behind a borrow, and what is said of it
// behind the loop. The borrow is led to a variable, and what the view there borrows goes with it, so the second net still finds
// that a list is changed which the view borrows.
func TestWhatAViewBorrowsGoesWithItsPlace(t *testing.T) {
	t.Parallel()
	const views = `
type Line view struct {
	key []byte
}

type Page view struct {
	rows []Line
	key  []byte
}

func f(b, c []byte) {
	none, rows := []Line{}, []Line{Line{key: c}}
	first, other := Page{rows: none, key: b}, Page{rows: rows, key: c}
	cur := &first
	for v := range count(2) {
		println(v)
		cur = &other
	}
	rows = []Line{}
	println(len(cur.rows), len(rows))
}
`
	program := loweredText(t, strings.Replace(ledViewText, "\nfunc main() {}\n", views, 1)+"\nfunc main() {}\n")
	body, around := ledBody(program)
	if body < 0 || around < 0 {
		t.Fatalf("no body of a loop leads a borrow elsewhere: %d in %d", body, around)
	}
	kept, taken := []mir.Lead{}, 0
	for _, l := range program.Funcs[body].Leads {
		if l.Behind {
			taken++
			continue
		}
		kept = append(kept, l)
	}
	program.Funcs[body].Leads = kept
	for b, block := range program.Funcs[around].Blocks {
		stmts := []mir.Stmt{}
		for _, s := range block.Stmts {
			if s.Kind != mir.StmtHeld || !s.Behind {
				stmts = append(stmts, s)
			}
		}
		program.Funcs[around].Blocks[b].Stmts = stmts
	}
	if taken == 0 || len(kept) == 0 {
		t.Fatalf("%d leads are to what a view borrows, and %d are not", taken, len(kept))
	}
	if found := strings.Join(mir.VerifyBorrows(program), "\n"); !strings.Contains(found, "is used after what it borrows was changed") {
		t.Errorf("the verifier says %q", found)
	}
}

// TestSlotsAreInUseWhereATurnEnds changes, in the body of a loop, what a borrow refers to after it was put back for the
// next turn. Nothing in the body uses the borrow any more: the next turn does, or the function around the loop.
func TestSlotsAreInUseWhereATurnEnds(t *testing.T) {
	t.Parallel()
	program := loweredText(t, capturesText+`
	ys := []int{1, 2, 3}
	p := &xs[0]
	for v := range count(n) {
		p = &ys[v]
	}
	println(p)
}
`)
	body, around := ledBody(program)
	if body < 0 || around < 0 || len(program.Funcs[body].Leads) != 1 {
		t.Fatalf("no body of a loop leads one borrow elsewhere: %d in %d", body, around)
	}
	if found := own.Check(program); len(found) > 0 {
		t.Fatalf("the ownership checker says of the program as it is: %s", found[0].Message)
	}
	f := program.Funcs[body]
	lead := f.Leads[0]
	slice := mir.LocalPlace(f.Params[lead.From.At])
	planted := false
	for b, block := range f.Blocks {
		for _, s := range block.Stmts {
			if s.Kind == mir.StmtAssign && s.Rv == mir.RvUse && !s.Dest.Global && s.Dest.Root == f.Params[lead.Slot] && block.Term.Kind == mir.TermReturn {
				planted = true
			}
		}
		if planted {
			at := block.Term.Span
			zero := mir.Operand{Kind: mir.OperandZero, Type: f.Locals[slice.Root].Type, Span: at}
			f.Blocks[b].Stmts = append(f.Blocks[b].Stmts, mir.Stmt{Kind: mir.StmtAssign, Rv: mir.RvUse, Dest: slice, A: zero, Span: at})
			break
		}
	}
	if !planted {
		t.Fatal("no block puts the borrow back and returns")
	}
	if len(own.Check(program)) == 0 {
		t.Error("the ownership checker accepts the function")
	}
	built := drop.Elaborate(program)
	if problems := append(mir.VerifyBorrows(built), mir.VerifyFrees(built)...); len(problems) == 0 {
		t.Error("without the ownership checker, the second net accepts the function")
	}
}

// TestSecondNetHoldsASlotToAnother takes out of a program what the body of a loop says of a borrow that it gives the place
// of another one, and what the function around the loop says of that.
func TestSecondNetHoldsASlotToAnother(t *testing.T) {
	t.Parallel()
	program := loweredText(t, capturesText+`
	ys, zs := []int{1, 2, 3}, []int{4}
	p := &zs[0]
	q := &xs[0]
	for v := range count(n) {
		q = &p
		p = &ys[v]
	}
	println(q)
}
`)
	body, around := ledBody(program)
	if body < 0 || around < 0 {
		t.Fatalf("no body of a loop leads a borrow elsewhere: %d in %d", body, around)
	}
	if problems := mir.VerifyBorrows(program); len(problems) > 0 {
		t.Fatalf("the second net says of the program as it is: %s", strings.Join(problems, "\n"))
	}
	f := &program.Funcs[body]
	kept := []mir.Lead{}
	for _, lead := range f.Leads {
		if !program.Types.IsBorrow(f.Locals[f.Params[lead.From.At]].Type) {
			kept = append(kept, lead)
		}
	}
	if len(kept) == len(f.Leads) {
		t.Fatal("no borrow is led to the place of another one")
	}
	f.Leads = kept
	for b, block := range program.Funcs[around].Blocks {
		stmts := []mir.Stmt{}
		for _, s := range block.Stmts {
			if s.Kind != mir.StmtHeld || !program.Types.IsBorrow(program.Funcs[around].Locals[s.Base.Root].Type) {
				stmts = append(stmts, s)
			}
		}
		program.Funcs[around].Blocks[b].Stmts = stmts
	}
	const wants = "the body of a loop gives a borrow a place that it does not say it does"
	if found := strings.Join(mir.VerifyBorrows(program), "\n"); !strings.Contains(found, wants) {
		t.Errorf("the second net says %q, want %q", found, wants)
	}
}
