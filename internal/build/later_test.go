package build

import (
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/drop"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/own"
	"github.com/comeback-lang/comeback/internal/types"
)

// laterText declares what the programs of the tests below use, up to the body of the function that each
// of them is.
func laterText() string {
	return strings.Replace(capturesText, "func main() {}", `func main() {}

func show(xs []int, k int) { println(len(xs), k) }

func set(xs inout []int, k int) { xs[0] = k }

func run(f func()) { f() }

func read(p Part) { println(len(p.at), p.n) }

func tell(b []byte, k int) { println(len(b), k) }`, 1)
}

// TestNetsOnCallsPutOff holds both nets, each by itself, to the calls that the body of a loop over a function
// puts off until the function around the loop returns. Where wrong is set, the ownership checker refuses the
// program, and where stale is set as well, the second net finds alone that a call uses what was changed, given
// away or freed before it runs. The others are taken by both.
func TestNetsOnCallsPutOff(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name  string
		wrong bool
		stale bool
		body  string
	}{
		{"a call uses a variable where it is, and the loop changes it", false, false, `
	ys := []int{1, 2, 3}
	for v := range count(n) {
		defer func() { println(len(ys)) }()
		ys = append(ys, v)
	}
	ys = append(ys, 1)`},
		{"a call is lent a window of a slice that nothing changes", false, false, `
	ys := []int{1, 2, 3}
	for v := range count(n) {
		defer show(ys[v:], v)
	}
	println(len(ys))`},
		{"a call is lent a window of a slice that the body changes after it", true, true, `
	ys := []int{1, 2, 3}
	for v := range count(n) {
		defer show(ys[v:], v)
		ys = append(ys, v)
	}`},
		{"a call is lent a window of a slice that the next turn changes", true, true, `
	ys := []int{1, 2, 3}
	for v := range count(n) {
		ys = append(ys, v)
		defer show(ys[v:], v)
	}`},
		{"the loop ends with the call, and the turns before it change the slice", false, false, `
	ys := []int{1, 2, 3}
	for v := range count(n) {
		ys = append(ys, v)
		if v == 2 {
			defer show(ys[v:], v)
			break
		}
	}
	println(len(ys))`},
		{"the loop ends with the call, and the function changes the slice behind it", true, true, `
	ys := []int{1, 2, 3}
	for v := range count(n) {
		if v == 2 {
			defer show(ys[v:], v)
			break
		}
	}
	ys = append(ys, 1)`},
		{"the function changes the slice behind the loop where the call was not put off", false, false, `
	ys := []int{1, 2, 3}
	for v := range count(n) {
		if v == 2 {
			defer show(ys[v:], v)
			return
		}
	}
	ys = append(ys, 1)`},
		{"the loop ends with the call, and the function comes to it again and changes the slice", true, true, `
	ys := []int{1, 2, 3}
	for i := range 3 {
		ys = append(ys, i)
		for v := range count(n) {
			defer show(ys[v:], v)
			break
		}
	}`},
		{"the function comes to the loop again, and the call uses the slice where it is", false, false, `
	ys := []int{1, 2, 3}
	for i := range 3 {
		ys = append(ys, i)
		for v := range count(n) {
			defer set(&ys, v)
			break
		}
	}`},
		{"a call is lent what the turn declares", true, true, `
	for v := range count(n) {
		mine := []int{v}
		defer show(mine, v)
	}`},
		{"a call uses what the turn declares where it is", true, true, `
	for v := range count(n) {
		mine := []int{v}
		defer func() { println(len(mine)) }()
	}`},
		{"a call uses what a turn of the loop around declares", true, true, `
	for w := range count(n) {
		mine := []int{w}
		for v := range count(n) {
			defer show(mine, v)
		}
	}`},
		{"a call is given a function value of the turn that only reads", true, true, `
	ys := []int{1, 2, 3}
	for v := range count(n) {
		look := func() { println(len(ys)) }
		look()
		if v == 1 {
			defer look()
		}
	}`},
		{"a call is given a function value of the turn that writes", true, true, `
	for v := range count(n) {
		more := func() { n++ }
		if v == 1 {
			defer run(more)
		}
	}`},
		{"a literal uses a borrow that the next turn gives another place", true, false, `
	ys := []int{1, 2, 3}
	p := &ys[0]
	for v := range count(n) {
		p = &ys[v]
		defer func() { println(p) }()
	}`},
		{"a literal uses a borrow that the function gives another place behind the loop", true, false, `
	ys := []int{1, 2, 3}
	p := &ys[0]
	for v := range count(n) {
		if v == 1 {
			p = &ys[v]
			defer func() { println(p) }()
			break
		}
	}
	p = &ys[2]
	println(p)`},
		{"the function comes to the loop again, and the body gives a borrow that a literal uses another place", true, false, `
	ys := []int{1, 2, 3}
	p := &ys[0]
	for i := range 2 {
		for v := range count(n) {
			if v == 1 {
				p = &ys[i]
				defer func() { println(p) }()
				break
			}
		}
	}`},
		{"the function comes to a loop again whose body gives a borrow that no literal uses another place", false, false, `
	ys := []int{1, 2, 3}
	p := &ys[0]
	for i := range 2 {
		for v := range count(n) {
			if v == 1 {
				p = &ys[i]
				defer println(p)
				break
			}
		}
	}`},
		{"of two calls the one that runs first changes what the other one is lent", true, true, `
	ys := []int{1, 2, 3}
	for v := range count(n) {
		if v == 1 {
			defer show(ys[v:], v)
			defer func() { ys = append(ys, 1) }()
			return
		}
	}`},
		{"of two calls the one that runs last changes what the other one was lent", false, false, `
	ys := []int{1, 2, 3}
	for v := range count(n) {
		if v == 1 {
			defer func() { ys = append(ys, 1) }()
			defer show(ys[v:], v)
			return
		}
	}`},
		{"a loop in the body puts the call off that is lent the slice, and the body the one that changes it", true, true, `
	ys := []int{1, 2, 3}
	for v := range count(n) {
		for w := range count(n) {
			defer show(ys[w:], v)
			break
		}
		defer func() { ys = append(ys, 1) }()
		break
	}`},
		{"of two loops the second puts a call off that changes what the one of the first is lent", true, true, `
	ys := []int{1, 2, 3}
	for v := range count(n) {
		defer show(ys[v:], v)
		break
	}
	for range count(n) {
		defer func() { ys = append(ys, 1) }()
		break
	}`},
		{"control never comes to a loop that puts calls off", false, false, `
	ys := []int{1, 2, 3}
	return
	for v := range count(n) {
		defer show(ys[v:], v)
		if v == 2 {
			defer show(ys, v)
			break
		}
	}`},
		{"a literal uses a borrow that keeps its place from there on", false, false, `
	ys := []int{1, 2, 3}
	p := &ys[0]
	for v := range count(n) {
		if v == 1 {
			p = &ys[v]
			defer func() { println(p) }()
			break
		}
	}
	println(p)`},
		{"what the borrow leads to that a literal uses is changed behind the loop", true, true, `
	ys := []int{1, 2, 3}
	p := &ys[0]
	for v := range count(n) {
		if v == 1 {
			p = &ys[v]
			defer func() { println(p) }()
			break
		}
	}
	ys = append(ys, 1)`},
		{"a literal uses a window that the body gives another one", true, true, `
	ys := []int{1, 2, 3}
	rest := ys[:]
	for v := range count(n) {
		rest = ys[v:]
		defer func() { println(len(rest)) }()
	}
	println(len(rest))`},
		{"every turn puts a call off that writes one place", true, false, `
	ys := [][]int{{1}, {2}}
	for v := range count(n) {
		defer set(&ys[v], v)
	}`},
		{"a call that every turn puts off writes what one of another turn is lent", true, true, `
	ys := [][]int{{1}, {2}}
	for v := range count(n) {
		defer set(&ys[v], v)
		defer show(ys[0], v)
	}`},
		{"the calls of the turns change the slice and are lent it, beside one that uses a number", true, true, `
	k := 1
	ys := []int{1, 2, 3}
	for v := range count(n) {
		defer func() { println(k) }()
		defer show(ys[v:], v)
		defer func() { ys = append(ys, 1) }()
	}`},
		{"of two calls of the last turn the one that runs last changes what the other one is lent", false, false, `
	ys := []int{1, 2, 3}
	for v := range count(n) {
		if v == 1 {
			defer func() { ys = append(ys, 1) }()
			defer show(ys, v)
			break
		}
	}`},
		{"a call that the function puts off changes what one of the loop is lent", true, true, `
	ys := []int{1, 2, 3}
	for v := range count(n) {
		defer show(ys[v:], v)
	}
	defer grow(&ys)`},
		{"a call that the function puts off changes the slice after those of the loop have run", false, false, `
	ys := []int{1, 2, 3}
	defer grow(&ys)
	for v := range count(n) {
		defer show(ys[v:], v)
	}`},
		{"a call takes a variable over, and the loop goes on", true, true, `
	f := open("f")
	for range count(n) {
		defer eat(f)
	}`},
		{"a call takes a variable over, and the loop ends", false, false, `
	f := open("f")
	for v := range count(n) {
		if v == 1 {
			defer eat(f)
			return
		}
	}
	println(f.name)`},
		{"the body gives a variable away that one of its calls uses where it is", true, true, `
	f := open("f")
	for v := range count(n) {
		if v == 1 {
			eat(f)
			break
		}
		defer func() { println(f.name) }()
	}`},
		{"a call is lent a view that the turn makes of a slice that nothing changes", false, false, `
	ys := []byte("abc")
	for v := range count(n) {
		p := Part{at: ys[v:], n: v}
		defer read(p)
	}
	println(len(ys))`},
		{"a call is lent a view that the turn makes, and the next turn changes the slice", true, true, `
	ys := []byte("abc")
	for v := range count(n) {
		ys = append(ys, 'x')
		p := Part{at: ys[v:], n: v}
		defer read(p)
	}`},
		{"a call is lent a view that the turn makes, and the slice is changed behind the loop", true, true, `
	ys := []byte("abc")
	for v := range count(n) {
		p := Part{at: ys[v:], n: v}
		defer read(p)
	}
	ys = append(ys, 'x')`},
		{"a call is lent what a view of the turn borrows, and the loop ends with it", false, false, `
	ys := []byte("abc")
	for v := range count(n) {
		ys = append(ys, 'x')
		if v == 1 {
			p := Part{at: ys[v:], n: v}
			defer tell(p.at, v)
			break
		}
	}`},
		{"a call writes what it is lent, and the loop ends with it", false, false, `
	table := [][]int{[]int{1}, []int{2}}
	for v := range count(n) {
		defer set(&table[v], v)
		break
	}`},
		{"a call writes what it is lent, and the slice is changed behind the loop that ends with it", true, true, `
	table := [][]int{[]int{1}, []int{2}}
	for v := range count(n) {
		defer set(&table[v], v)
		break
	}
	table = append(table, []int{3})`},
		{"a loop in a loop ends both, with a call that writes what it is lent and one that reads", false, false, `
	table, ys := [][]int{[]int{1}, []int{2}}, []int{1, 2, 3}
	for v := range count(n) {
		for w := range count(n) {
			defer set(&table[w], v)
			defer show(ys[w:], v)
			return
		}
	}`},
		{"a loop in a loop ends with a call that writes what it is lent, and the outer one goes on", true, true, `
	table := [][]int{[]int{1}, []int{2}}
	for v := range count(n) {
		for w := range count(n) {
			defer set(&table[w], v)
			break
		}
	}`},
		{"two calls have the window of a turn, whose variable a literal uses too", false, false, `
	ys := []int{1, 2, 3}
	for i := range 3 {
		some := ys[i:]
		defer show(some, i)
		for v := range count(n) {
			defer show(some, v)
		}
		run(func() { println(len(some)) })
	}`},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			program := loweredText(t, laterText()+c.body+"\n}\n")
			found := own.Check(program)
			built := drop.Elaborate(program)
			problems := append(mir.VerifyBorrows(built), mir.VerifyFrees(built)...)
			if c.wrong && len(found) == 0 {
				t.Error("the ownership checker accepts the function")
			}
			if c.stale && len(problems) == 0 {
				t.Error("without the ownership checker, the second net accepts the function")
			}
			if c.wrong && !c.stale && len(problems) > 0 {
				t.Errorf("the second net finds this as well: %s", strings.Join(problems, "\n"))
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

// TestVerifierOnCallsPutOff breaks one program in one way at a time. In each the body of a loop, and the function
// around it, no longer say the same of the calls that the body puts off.
func TestVerifierOnCallsPutOff(t *testing.T) {
	t.Parallel()
	const text = `
	ys, zs := []int{1, 2, 3}, []int{4}
	for v := range count(n) {
		defer show(ys[v:], v)
		if v == 2 {
			defer show(zs, v)
			break
		}
	}`
	// said changes a statement that says of a call what the body puts off: that of a call after which the loop goes on,
	// or that of the other one, where lent names the slice that it is lent.
	said := func(lent string, change func(block *mir.Block, j int)) func(p *mir.Program, body int, around int) {
		return func(p *mir.Program, body int, around int) {
			f := p.Funcs[around]
			for b := range f.Blocks {
				block := &f.Blocks[b]
				for j := 0; j+1 < len(block.Stmts); j++ {
					s, held := block.Stmts[j], block.Stmts[j+1]
					if s.Kind == mir.StmtAssign && s.Rv == mir.RvDefer && s.Mut && held.Kind == mir.StmtHeld && f.Locals[held.Base.Root].Name == lent {
						change(block, j)
						break
					}
				}
			}
		}
	}
	gone := func(block *mir.Block, j int) {
		kept := append([]mir.Stmt{}, block.Stmts[:j]...)
		block.Stmts = append(kept, block.Stmts[j+2:]...)
	}
	// behind changes the statements of the function around the loop on a way that starts where another block leads to, by
	// start, which returns 0 for the other blocks.
	behind := func(start func(block mir.Block) int32, change func(block *mir.Block, j int)) func(p *mir.Program, body int, around int) {
		return func(p *mir.Program, body int, around int) {
			f := p.Funcs[around]
			work, seen := []int32{}, map[int32]bool{}
			for _, block := range f.Blocks {
				if to := start(block); to != 0 {
					work = append(work, to)
				}
			}
			for i := 0; i < len(work); i++ {
				block := &f.Blocks[work[i]]
				for j := len(block.Stmts) - 1; j >= 0; j-- {
					change(block, j)
				}
				for _, to := range []int32{block.Term.Then, block.Term.Else} {
					if to != 0 && !seen[to] {
						seen[to] = true
						work = append(work, to)
					}
				}
			}
		}
	}
	// panicking changes those that a panic comes to when it leaves the loop.
	panicking := func(change func(block *mir.Block, j int)) func(p *mir.Program, body int, around int) {
		return behind(func(block mir.Block) int32 {
			if block.Term.Kind == mir.TermCallValue {
				return block.Term.Unwind
			}
			return 0
		}, change)
	}
	for _, c := range []struct {
		name  string
		harm  func(p *mir.Program, body int, around int)
		wants string
	}{
		{"the program as it is", func(p *mir.Program, body int, around int) {}, ""},
		{"nothing is said where a panic leaves the loop", panicking(func(block *mir.Block, j int) {
			if s := block.Stmts[j]; s.Kind == mir.StmtAssign && s.Rv == mir.RvDefer {
				gone(block, j)
			}
		}), "nothing says where a panic leaves the loop"},
		{"the calls do not run where a panic leaves the loop", panicking(func(block *mir.Block, j int) {
			if s := block.Stmts[j]; s.Kind == mir.StmtAssign && s.Rv == mir.RvRunDefers {
				block.Stmts = append(append([]mir.Stmt{}, block.Stmts[:j]...), block.Stmts[j+1:]...)
			}
		}), "nothing says where a panic leaves the loop"},
		{"a panic goes a way that no comparison with the number of no turn guards", panicking(func(block *mir.Block, j int) {
			if s := block.Stmts[j]; s.Kind == mir.StmtAssign && s.Rv == mir.RvBinary {
				block.Stmts[j].B = mir.Int(1)
			}
		}), "a block that a panic comes through does more than end locals and go on unwinding"},
		{"a panic comes to a statement that says nothing of a call", panicking(func(block *mir.Block, j int) {
			if s := block.Stmts[j]; s.Kind == mir.StmtAssign && s.Rv == mir.RvBinary {
				other := s // compares with another number
				other.B = mir.Int(3)
				block.Stmts = append(append([]mir.Stmt{}, block.Stmts[:j]...), append([]mir.Stmt{other}, block.Stmts[j:]...)...)
			}
		}), "a block that a panic comes through does more than end locals and go on unwinding"},
		{"a panic goes past everything that the function has to do", func(p *mir.Program, body int, around int) {
			for b, block := range p.Funcs[around].Blocks {
				if block.Term.Kind == mir.TermCallValue {
					p.Funcs[around].Blocks[b].Term.Unwind = 0
				}
			}
		}, "nothing says where a panic leaves the loop"},
		{"the body has no list", func(p *mir.Program, body int, around int) {
			p.Funcs[body].Later, p.Funcs[body].Lends = 0, []mir.Lead{}
		}, "the body of a loop puts a call off, and has no list to put it in"},
		{"the list of the body is nothing that it captured", func(p *mir.Program, body int, around int) {
			f := p.Funcs[body]
			p.Funcs[body].Later = f.Params[f.Captures] + 1
		}, "the list of the deferred calls is no variable of the function around the loop"},
		{"the function around the loop has no list", func(p *mir.Program, body int, around int) {
			p.Funcs[around].Later = 0
		}, "the body of a loop puts calls off into another list than that of the function around the loop"},
		{"the body is handed another variable for the list", func(p *mir.Program, body int, around int) {
			f := &p.Funcs[around]
			for i, l := range f.Locals {
				if int32(i) != f.Later-1 && l.Type == types.Int && l.Kind == mir.LocalTemp {
					f.Later = int32(i) + 1
					break
				}
			}
		}, "the body of a loop puts calls off into another list than that of the function around the loop"},
		{"the body lends a call what it did not capture", func(p *mir.Program, body int, around int) {
			p.Funcs[body].Lends[0].From.At = 90
		}, "a deferred call is lent something that the body of a loop did not capture"},
		{"the body does not say what it lends its calls", func(p *mir.Program, body int, around int) {
			p.Funcs[body].Lends = []mir.Lead{}
		}, "the body of a loop puts a call off that is lent something else than the body says"},
		{"the body says that it lends a call another slice", func(p *mir.Program, body int, around int) {
			lends := p.Funcs[body].Lends
			lends[0].From.At, lends[1].From.At = lends[1].From.At, lends[0].From.At
		}, "nothing says ahead of the loop"},
		{"nothing is said ahead of the loop", said("ys", gone), "nothing says ahead of the loop"},
		{"nothing is said behind the loop", said("zs", gone), "nothing says behind the loop"},
		{"nothing is said where a function stopped the panic of the body and returned", behind(func(block mir.Block) int32 {
			if n := len(block.Stmts); block.Term.Kind == mir.TermBranch && n > 0 && block.Stmts[n-1].Rv == mir.RvBinary && block.Stmts[n-1].B.Value.I == mir.Int(1).Value.I {
				return block.Term.Then
			}
			return 0
		}, func(block *mir.Block, j int) {
			if s := block.Stmts[j]; s.Kind == mir.StmtAssign && s.Rv == mir.RvDefer {
				gone(block, j)
			}
		}), "nothing says behind the loop"},
		{"what is said behind the loop is behind another number than that of no turn", behind(func(block mir.Block) int32 {
			if n := len(block.Stmts); block.Term.Kind == mir.TermBranch && n > 0 && block.Stmts[n-1].Rv == mir.RvBinary && block.Stmts[n-1].B.Value.I == mir.Int(1).Value.I {
				return block.Term.Else
			}
			return 0
		}, func(block *mir.Block, j int) {
			if s := block.Stmts[j]; s.Kind == mir.StmtAssign && s.Rv == mir.RvBinary {
				block.Stmts[j].B = mir.Int(9)
			}
		}), "nothing says behind the loop"},
		{"what is said ahead of the loop does not say what the call is lent", said("ys", func(block *mir.Block, j int) {
			kept := append([]mir.Stmt{}, block.Stmts[:j+1]...)
			block.Stmts = append(kept, block.Stmts[j+2:]...)
		}), "nothing says ahead of the loop"},
		{"what is said behind the loop names another place", said("zs", func(block *mir.Block, j int) {
			block.Stmts[j+1].Base = mir.LocalPlace(0)
		}), "nothing says behind the loop"},
		{"what is said ahead of the loop is of one turn alone", said("ys", func(block *mir.Block, j int) {
			block.Stmts[j+1].Flag = false
		}), "nothing says ahead of the loop"},
		{"what is said behind the loop is of a call that writes", said("zs", func(block *mir.Block, j int) {
			block.Stmts[j+1].Mut = true
		}), "nothing says behind the loop"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			program := loweredText(t, laterText()+text+"\n}\n")
			body, around := -1, -1
			for i, f := range program.Funcs {
				if f.Later != 0 && f.Loop {
					body = i
				} else if f.Later != 0 {
					around = i
				}
			}
			if body < 0 || around < 0 || len(program.Funcs[body].Lends) != 2 {
				t.Fatalf("no body of a loop lends something to two calls that it puts off: %d in %d", body, around)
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

// TestVerifierOnPlacesOfCallsPutOff breaks what a function says of the calls that the body of a loop puts off where these
// use a variable, or a field of one, where it is.
func TestVerifierOnPlacesOfCallsPutOff(t *testing.T) {
	t.Parallel()
	const text = `
	k, sum := 1, 2
	pair := Pair{a: open("a"), b: open("b")}
	for v := range count(n) {
		defer func() { println(k, pair.b.name) }()
		if v == 2 {
			defer func() { println(sum) }()
			break
		}
	}
	println(k, sum, pair.a.name)`
	// named changes what is said of the calls that use a variable.
	named := func(name string, change func(f mir.Func, arg *mir.Operand)) func(p *mir.Program, around int) {
		return func(p *mir.Program, around int) {
			f := p.Funcs[around]
			for b := range f.Blocks {
				for j, s := range f.Blocks[b].Stmts {
					for i, arg := range s.Args {
						if s.Kind == mir.StmtAssign && s.Rv == mir.RvDefer && s.Mut && arg.Reads() && f.Locals[arg.Place.Root].Name == name {
							change(f, &f.Blocks[b].Stmts[j].Args[i])
						}
					}
				}
			}
		}
	}
	called := func(f mir.Func, name string) int32 {
		for i, l := range f.Locals {
			if l.Name == name {
				return int32(i)
			}
		}
		return -1
	}
	for _, c := range []struct {
		name  string
		harm  func(p *mir.Program, around int)
		wants string
	}{
		{"the program as it is", func(p *mir.Program, around int) {}, ""},
		{"what is said ahead of the loop names another variable", named("k", func(f mir.Func, arg *mir.Operand) {
			arg.Place.Root = called(f, "sum")
		}), "nothing says ahead of the loop"},
		{"what is said behind the loop names another variable", named("sum", func(f mir.Func, arg *mir.Operand) {
			arg.Place.Root = called(f, "k")
		}), "nothing says behind the loop"},
		{"what is said ahead of the loop names another field", named("pair", func(f mir.Func, arg *mir.Operand) {
			arg.Place = mir.Field(mir.Field(mir.LocalPlace(arg.Place.Root), 0), 0) // pair.a.name
		}), "nothing says ahead of the loop"},
		{"what is said ahead of the loop leaves the variable out", named("k", func(f mir.Func, arg *mir.Operand) {
			arg.Kind = mir.OperandNone
		}), "nothing says ahead of the loop"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			program := loweredText(t, laterText()+text+"\n}\n")
			around := -1
			for i, f := range program.Funcs {
				if f.Later != 0 && !f.Loop {
					around = i
				}
			}
			if around < 0 {
				t.Fatal("no function has a loop whose body puts calls off")
			}
			c.harm(&program, around)
			found := strings.Join(mir.Verify(program), "\n")
			if c.wants == "" && found != "" || !strings.Contains(found, c.wants) {
				t.Errorf("the verifier says %q, want %q", found, c.wants)
			}
		})
	}
}
