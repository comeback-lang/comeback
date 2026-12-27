package mir

import (
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/constant"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/types"
)

// The ways the function that spending builds uses its parameter.
const (
	usedByCall  = iota // f()
	usedByLend         // main.run(f)
	usedByDefer        // defer main.run(f)
)

// spender describes the function that spending builds: one with a parameter f that it
// calls or lends on.
type spender struct {
	typ   func(T *types.Table, plain types.Type) types.Type // the type of f; `once func()` where it is missing
	uses  []int                                             // how f is used, one after the other
	moves int                                               // how many of the first uses give the one call away
	one   func(T *types.Table) types.Type                   // the type of the temporary for the one call; an array of no slices where it is missing
	of    int32                                             // the local the temporary says it stands for, plus one; 0: f
	none  bool                                              // no temporary stands for the one call
	owned bool                                              // f was taken over, and is not lent
	made  bool                                              // the function is one that the compiler made
}

// spending returns what the verifier says of a program with the function s describes:
//
//	func main.run(f once func())        calls nothing; it is lent a function
//	func main.pass(f once func())       has its one call in _1, and uses f as s says
//	func main.main()                    does nothing
func spending(s spender) []string {
	table := types.New()
	void := table.Tuple([]types.Type{})
	plain := table.Func([]types.Type{}, []types.Mode{}, []bool{}, false, void)
	typ, one := table.Once(plain), table.Array(table.Slice(types.Bool), 0)
	if s.typ != nil {
		typ = s.typ(&table, plain)
	}
	if s.one != nil {
		one = s.one(&table)
	}
	run := Func{
		Name:   "main.run",
		Params: []int32{0},
		Locals: []Local{{Kind: LocalParam, Name: "f", Type: typ, Dependent: true}},
		Blocks: []Block{{Term: Term{Kind: TermReturn}}},
	}
	stands := s.of
	if stands == 0 {
		stands = 1
	}
	if s.none {
		stands = 0
	}
	pass := Func{
		Name:   "main.pass",
		Params: []int32{0},
		Made:   s.made,
		Locals: []Local{
			{Kind: LocalParam, Name: "f", Type: typ, Dependent: !s.owned},
			{Kind: LocalTemp, Name: "f", Type: one, Once: stands},
		},
	}
	stmts := []Stmt{{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(1), A: Zero(one)}}
	for i, use := range s.uses {
		if i < s.moves {
			pass.Locals = append(pass.Locals, Local{Kind: LocalTemp, Type: one})
			stmts = append(stmts, Stmt{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(int32(len(pass.Locals) - 1)), A: Move(LocalPlace(1), one)})
		}
		next := int32(len(pass.Blocks) + 1)
		lent := []Arg{{Value: Copy(LocalPlace(0), typ), Pass: PassLend}}
		switch use {
		case usedByCall:
			pass.Blocks = append(pass.Blocks, Block{Stmts: stmts, Term: Term{Kind: TermCallValue, A: Copy(LocalPlace(0), typ), Args: []Arg{}, Dests: []Place{}, Then: next}})
			stmts = []Stmt{}
		case usedByLend:
			pass.Blocks = append(pass.Blocks, Block{Stmts: stmts, Term: Term{Kind: TermCall, Func: 0, Args: lent, Dests: []Place{}, Then: next}})
			stmts = []Stmt{}
		case usedByDefer:
			pass.Locals = append(pass.Locals, Local{Kind: LocalTemp, Type: types.Int, Dependent: true})
			stmts = append(stmts, Stmt{Kind: StmtAssign, Rv: RvDefer, Dest: LocalPlace(int32(len(pass.Locals) - 1)), Func: 0, Args: []Operand{lent[0].Value}, Passes: []PassKind{PassLend}})
		}
	}
	pass.Blocks = append(pass.Blocks, Block{Stmts: stmts, Term: Term{Kind: TermReturn}})
	main := Func{Name: "main.main", Blocks: []Block{{Term: Term{Kind: TermReturn}}}}
	p := Program{Types: table, File: source.New("sample.cb", ""), Funcs: []Func{run, pass, main}, Main: 2}
	return append(Verify(p), VerifyFrees(p)...)
}

// TestOneCallIsGivenAway holds the verifier to the rule on a parameter that is a
// `once func` and that the function is only lent: each place that calls it, or lends it
// on, gives its one call away. The pass that follows moved values then finds a second use.
// Without this rule a function that gives away what it captured could be called twice.
func TestOneCallIsGivenAway(t *testing.T) {
	const kept = "is a `once func`, and is called or lent on where its one call may be gone"
	const other = "stands for the one call of a local that borrows no `once func`"
	mutating := func(T *types.Table, plain types.Type) types.Type { return T.Mutating(plain) }
	cases := []struct {
		name string
		s    spender
		want string // what one of the messages says; empty: the program is right
	}{
		{"called, with its one call given away", spender{uses: []int{usedByCall}, moves: 1}, ""},
		{"lent on, with its one call given away", spender{uses: []int{usedByLend}, moves: 1}, ""},
		{"neither called nor lent on", spender{}, ""},
		{"called, and nothing is given away", spender{uses: []int{usedByCall}}, kept},
		{"lent on, and nothing is given away", spender{uses: []int{usedByLend}}, kept},
		{"lent to a deferred call, and nothing is given away", spender{uses: []int{usedByDefer}}, kept},
		{"called twice, with one call given away", spender{uses: []int{usedByCall, usedByCall}, moves: 1}, kept},
		{"lent on and then called, with one call given away", spender{uses: []int{usedByLend, usedByCall}, moves: 1}, kept},
		{"called twice, with the one call given away twice", spender{uses: []int{usedByCall, usedByCall}, moves: 2}, "`_1` is moved from where it may hold no value"},
		{"called, and nothing stands for its one call", spender{uses: []int{usedByCall}, none: true}, kept},
		{"called in a function that the compiler made", spender{uses: []int{usedByCall}, made: true, none: true}, ""},
		{"a `mutating func`, called twice", spender{typ: mutating, uses: []int{usedByCall, usedByCall}, none: true}, ""},
		{"a temporary that stands for the one call of a `mutating func`", spender{typ: mutating, uses: []int{usedByCall}, moves: 1}, other},
		{"a temporary that stands for its own call", spender{of: 2}, other},
		{"a temporary that stands for a local the function does not have", spender{of: 9}, other},
		{"a temporary that stands for a function that was taken over", spender{owned: true}, other},
	}
	for _, c := range cases {
		problems := spending(c.s)
		if c.want == "" {
			if len(problems) != 0 {
				t.Errorf("%s: the verifier refuses it:\n  %s", c.name, strings.Join(problems, "\n  "))
			}
			continue
		}
		found := false
		for _, p := range problems {
			if strings.Contains(p, "main.pass") && strings.Contains(p, c.want) {
				found = true
			}
		}
		if !found {
			t.Errorf("%s: the verifier says %q, and nothing with %q", c.name, problems, c.want)
		}
	}
}

// onceProgram returns what the verifier says of a program whose function main.pass, with a
// parameter f of the type `once func()` in _0, is made by build. It gets the type of the
// parameter, and that of what stands for its one call.
func onceProgram(build func(once types.Type, one types.Type) Func) []string {
	table := types.New()
	plain := table.Func([]types.Type{}, []types.Mode{}, []bool{}, false, table.Tuple([]types.Type{}))
	pass := build(table.Once(plain), table.Array(table.Slice(types.Bool), 0))
	pass.Name, pass.Params = "main.pass", []int32{0}
	main := Func{Name: "main.main", Blocks: []Block{{Term: Term{Kind: TermReturn}}}}
	p := Program{Types: table, File: source.New("sample.cb", ""), Funcs: []Func{pass, main}, Main: 1}
	return append(Verify(p), VerifyFrees(p)...)
}

// TestOneCallAlongEveryWay holds the verifier to the rule on every way through a function: a
// value that was called, or lent on, is not used again, in a later turn of a loop or behind a
// branch, whether the function owns it or was lent it.
func TestOneCallAlongEveryWay(t *testing.T) {
	const gone = "is called or lent on where its one call may be gone"
	set := func(at int32, o Operand) Stmt {
		return Stmt{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(at), A: o}
	}
	call := func(at int32, once types.Type, then int32) Term {
		return Term{Kind: TermCallValue, A: Copy(LocalPlace(at), once), Args: []Arg{}, Dests: []Place{}, Then: then}
	}
	lent := func(once types.Type) Local {
		return Local{Kind: LocalParam, Name: "f", Type: once, Dependent: true}
	}
	owned := func(once types.Type) Local { return Local{Kind: LocalParam, Name: "f", Type: once} }
	temp := func(of types.Type, stands int32) Local { return Local{Kind: LocalTemp, Type: of, Once: stands} }
	end := Block{Term: Term{Kind: TermReturn}}
	branch := Term{Kind: TermBranch, A: Const(constant.MakeBool(true), types.Bool), Then: 1, Else: 2}
	cases := []struct {
		name  string
		build func(once types.Type, one types.Type) Func
		want  string // what one of the messages says; empty: the program is right
	}{
		{"called on both ways", func(once types.Type, one types.Type) Func {
			return Func{Locals: []Local{lent(once), temp(one, 1), temp(one, 0), temp(one, 0)}, Blocks: []Block{
				{Stmts: []Stmt{set(1, Zero(one))}, Term: branch},
				{Stmts: []Stmt{set(2, Move(LocalPlace(1), one))}, Term: call(0, once, 3)},
				{Stmts: []Stmt{set(3, Move(LocalPlace(1), one))}, Term: call(0, once, 3)},
				end,
			}}
		}, ""},
		{"owned, and called where it was moved to", func(once types.Type, one types.Type) Func {
			return Func{Locals: []Local{owned(once), temp(once, 0)}, Blocks: []Block{
				{Stmts: []Stmt{set(1, Move(LocalPlace(0), once))}, Term: call(1, once, 1)},
				{Stmts: []Stmt{{Kind: StmtDrop, Base: LocalPlace(1)}}, Term: Term{Kind: TermReturn}},
			}}
		}, ""},
		{"given away before a loop, and called in every turn", func(once types.Type, one types.Type) Func {
			return Func{Locals: []Local{lent(once), temp(one, 1), temp(one, 0)}, Blocks: []Block{
				{Stmts: []Stmt{set(1, Zero(one)), set(2, Move(LocalPlace(1), one))}, Term: Term{Kind: TermGoto, Then: 1}},
				{Term: call(0, once, 1)},
			}}
		}, gone},
		{"two temporaries for one parameter", func(once types.Type, one types.Type) Func {
			return Func{Locals: []Local{lent(once), temp(one, 1), temp(one, 1), temp(one, 0), temp(one, 0)}, Blocks: []Block{
				{Stmts: []Stmt{set(1, Zero(one)), set(2, Zero(one)), set(3, Move(LocalPlace(1), one))}, Term: call(0, once, 1)},
				{Stmts: []Stmt{set(4, Move(LocalPlace(2), one))}, Term: call(0, once, 2)},
				end,
			}}
		}, "two locals stand for the one call of _0"},
		{"the temporary is given a value again", func(once types.Type, one types.Type) Func {
			return Func{Locals: []Local{lent(once), temp(one, 1), temp(one, 0), temp(one, 0)}, Blocks: []Block{
				{Stmts: []Stmt{set(1, Zero(one)), set(2, Move(LocalPlace(1), one))}, Term: call(0, once, 1)},
				{Stmts: []Stmt{set(1, Zero(one)), set(3, Move(LocalPlace(1), one))}, Term: call(0, once, 2)},
				end,
			}}
		}, "the one call of parameter _0 is given back"},
		{"the temporary is given a value again at the start", func(once types.Type, one types.Type) Func {
			return Func{Locals: []Local{lent(once), temp(one, 1), temp(one, 0), temp(one, 0)}, Blocks: []Block{
				{Stmts: []Stmt{set(1, Zero(one)), set(2, Move(LocalPlace(1), one)), set(1, Zero(one))}, Term: call(0, once, 1)},
				{Stmts: []Stmt{set(3, Move(LocalPlace(1), one))}, Term: call(0, once, 2)},
				end,
			}}
		}, "the one call of parameter _0 is given back"},
		{"the start is come back to", func(once types.Type, one types.Type) Func {
			return Func{Locals: []Local{lent(once), temp(one, 1), temp(one, 0)}, Blocks: []Block{
				{Stmts: []Stmt{set(1, Zero(one)), set(2, Move(LocalPlace(1), one))}, Term: call(0, once, 0)},
			}}
		}, "the one call of parameter _0 is given back"},
		{"owned, and called twice where it is", func(once types.Type, one types.Type) Func {
			return Func{Locals: []Local{owned(once)}, Blocks: []Block{
				{Term: call(0, once, 1)},
				{Term: call(0, once, 2)},
				{Stmts: []Stmt{{Kind: StmtDrop, Base: LocalPlace(0)}}, Term: Term{Kind: TermReturn}},
			}}
		}, gone},
		{"owned, and called twice where it was moved to", func(once types.Type, one types.Type) Func {
			return Func{Locals: []Local{owned(once), temp(once, 0)}, Blocks: []Block{
				{Stmts: []Stmt{set(1, Move(LocalPlace(0), once))}, Term: call(1, once, 1)},
				{Term: call(1, once, 2)},
				{Stmts: []Stmt{{Kind: StmtDrop, Base: LocalPlace(1)}}, Term: Term{Kind: TermReturn}},
			}}
		}, gone},
		{"given away twice, and used twice, in one call", func(once types.Type, one types.Type) Func {
			return Func{Locals: []Local{lent(once), temp(one, 1), temp(one, 0), temp(one, 0)}, Blocks: []Block{
				{Stmts: []Stmt{set(1, Zero(one)), set(2, Move(LocalPlace(1), one)), set(3, Move(LocalPlace(1), one))}, Term: Term{Kind: TermCallValue, A: Copy(LocalPlace(0), once), Args: []Arg{}, Dests: []Place{}, Then: 1}},
				{Term: call(0, once, 2)},
				end,
			}}
		}, "`_1` is moved from where it may hold no value"},
		{"copied, and the copy is called", func(once types.Type, one types.Type) Func {
			return Func{Locals: []Local{lent(once), temp(one, 1), temp(one, 0), {Kind: LocalTemp, Type: once, Dependent: true}}, Blocks: []Block{
				{Stmts: []Stmt{set(1, Zero(one)), set(2, Move(LocalPlace(1), one)), set(3, Copy(LocalPlace(0), once))}, Term: call(3, once, 1)},
				end,
			}}
		}, ""},
		{"copied twice, and each copy is called", func(once types.Type, one types.Type) Func {
			copied := Local{Kind: LocalTemp, Type: once, Dependent: true}
			return Func{Locals: []Local{lent(once), temp(one, 1), temp(one, 0), copied, copied}, Blocks: []Block{
				{Stmts: []Stmt{set(1, Zero(one)), set(2, Move(LocalPlace(1), one)), set(3, Copy(LocalPlace(0), once))}, Term: call(3, once, 1)},
				{Stmts: []Stmt{set(4, Copy(LocalPlace(0), once))}, Term: call(4, once, 2)},
				end,
			}}
		}, gone},
		{"given away on one way, and called twice on the other", func(once types.Type, one types.Type) Func {
			return Func{Locals: []Local{lent(once), temp(one, 1), temp(one, 0), temp(one, 0)}, Blocks: []Block{
				{Stmts: []Stmt{set(1, Zero(one))}, Term: branch},
				{Stmts: []Stmt{set(2, Move(LocalPlace(1), one))}, Term: Term{Kind: TermGoto, Then: 4}},
				{Stmts: []Stmt{set(3, Move(LocalPlace(1), one))}, Term: call(0, once, 3)},
				{Term: call(0, once, 4)},
				end,
			}}
		}, gone},
	}
	for _, c := range cases {
		problems := onceProgram(c.build)
		found := c.want == "" && len(problems) == 0
		for _, p := range problems {
			found = found || c.want != "" && strings.Contains(p, "main.pass") && strings.Contains(p, c.want)
		}
		if !found {
			t.Errorf("%s: the verifier says %q, want %q", c.name, problems, c.want)
		}
	}
}

// TestOneCallOfWhatIsOwned: a function that a call yields, or that is moved out of another value,
// has one call from there on. A function that generic code only reads is lent, and not called.
func TestOneCallOfWhatIsOwned(t *testing.T) {
	const gone = "is called or lent on where its one call may be gone"
	const inside = "a `once func` that lies inside another value is called or lent on"
	table := types.New()
	once := table.Once(table.Func([]types.Type{}, []types.Mode{}, []bool{}, false, table.Tuple([]types.Type{})))
	maybe := table.Optional(once)
	call := func(then int32) Block {
		return Block{Stmts: []Stmt{}, Term: Term{Kind: TermCallValue, A: Copy(LocalPlace(0), once), Args: []Arg{}, Dests: []Place{}, Then: then}}
	}
	yields := Block{Term: Term{Kind: TermCall, Func: 0, Args: []Arg{}, Dests: []Place{LocalPlace(0)}, Then: 1}}
	moved := Block{Stmts: []Stmt{{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(0), A: Move(Payload(1, AltPresent), once)}}, Term: Term{Kind: TermGoto, Then: 1}}
	copied := Block{Stmts: []Stmt{{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(0), A: Copy(Payload(1, AltPresent), once)}}, Term: Term{Kind: TermGoto, Then: 1}}
	reads := Block{Term: Term{Kind: TermCall, Func: 1, Args: []Arg{{Value: Copy(LocalPlace(0), once), Pass: PassLend}}, Dests: []Place{}, Then: 2}}
	literal := Block{Term: Term{Kind: TermCall, Func: 4, Args: []Arg{{Value: Copy(LocalPlace(0), once), Pass: PassInout}}, Dests: []Place{}, Then: 2}}
	end := Block{Term: Term{Kind: TermReturn}}
	for _, c := range []struct {
		name   string
		blocks []Block
		want   string
	}{
		{"yielded and called", []Block{yields, call(2), end}, ""},
		{"yielded and called twice", []Block{yields, call(2), call(3), end}, gone},
		{"yielded in every turn, and called", []Block{yields, call(0)}, ""},
		{"moved out and called", []Block{moved, call(2), end}, ""},
		{"moved out and called twice", []Block{moved, call(2), call(3), end}, gone},
		{"copied out and called", []Block{copied, call(2), end}, inside},
		{"read by generic code, and called", []Block{yields, reads, call(3), end}, ""},
		{"called in a literal that is called where it stands", []Block{yields, literal, end}, ""},
		{"called in such a literal, and called", []Block{yields, literal, call(3), end}, gone},
		{"called, and read by generic code", []Block{yields, call(2), {Term: Term{Kind: TermCall, Func: 1, Args: reads.Term.Args, Dests: []Place{}, Then: 3}}, end}, ""},
	} {
		makes := Func{Name: "main.make", Results: []int32{0}, Locals: []Local{{Kind: LocalResult, Type: once}}, Blocks: []Block{end}}
		looks := Func{Name: "main.look", Params: []int32{0}, Locals: []Local{{Kind: LocalParam, Name: "x", Type: once, Dependent: true, ReadOnly: true}}, Blocks: []Block{end}}
		pass := Func{Name: "main.pass", Params: []int32{1}, Locals: []Local{{Kind: LocalTemp, Type: once}, {Kind: LocalParam, Name: "f", Type: maybe}}, Blocks: c.blocks}
		main := Func{Name: "main.main", Blocks: []Block{end}}
		calls := Func{Name: "main.pass.func1", Params: []int32{0}, Captures: 1, Locals: []Local{{Kind: LocalParam, Name: "f", Type: once, Ref: true}, {Kind: LocalTemp, Type: types.Bool, Once: 1}}, Blocks: []Block{
			{Term: Term{Kind: TermCallValue, A: Copy(LocalPlace(0), once), Args: []Arg{}, Dests: []Place{}, Then: 1}},
			end,
		}}
		v := verifier{p: Program{Types: table, File: source.New("sample.cb", ""), Funcs: []Func{makes, looks, pass, main, calls}, Main: 3}, f: pass, problems: []string{}}
		v.once()
		problems := strings.Join(v.problems, "\n")
		if c.want == "" && problems != "" || !strings.Contains(problems, c.want) {
			t.Errorf("%s: the verifier says %q, want %q", c.name, problems, c.want)
		}
	}
}

// TestOneCallInsideAnotherValue: a `once func` that lies in an array, in an optional or in a
// struct is followed by nothing, so a call of it is refused.
func TestOneCallInsideAnotherValue(t *testing.T) {
	table := types.New()
	once := table.Once(table.Func([]types.Type{}, []types.Mode{}, []bool{}, false, table.Tuple([]types.Type{})))
	for _, in := range []struct {
		typ types.Type
		at  Place
	}{
		{table.Array(once, 1), IndexConst(LocalPlace(0), 0)},
		{table.Optional(once), Payload(0, AltPresent)},
	} {
		pass := Func{Name: "main.pass", Params: []int32{0}, Locals: []Local{{Kind: LocalParam, Name: "f", Type: in.typ, Ref: true}}, Blocks: []Block{
			{Term: Term{Kind: TermCallValue, A: Copy(in.at, once), Args: []Arg{}, Dests: []Place{}, Then: 1}},
			{Term: Term{Kind: TermReturn}},
		}}
		main := Func{Name: "main.main", Blocks: []Block{{Term: Term{Kind: TermReturn}}}}
		problems := strings.Join(Verify(Program{Types: table, File: source.New("sample.cb", ""), Funcs: []Func{pass, main}, Main: 1}), "\n")
		if !strings.Contains(problems, "a `once func` that lies inside another value is called or lent on") {
			t.Errorf("a `once func` in a %s: the verifier says %q", table.String(in.typ), problems)
		}
	}
}

// TestSlotsBelongToOneCall: a function value that is handed what it gives away has a type that
// lets it be called once. A second call would find its slots empty.
func TestSlotsBelongToOneCall(t *testing.T) {
	const wrong = "a function value of main.lit, which gives away what it captured, as a func()"
	for _, marked := range []bool{false, true} {
		table := types.New()
		typ := table.Func([]types.Type{}, []types.Mode{}, []bool{}, false, table.Tuple([]types.Type{}))
		if marked {
			typ = table.Once(typ)
		}
		slot := table.Optional(table.Slice(types.Int))
		lit := Func{Name: "main.lit", Params: []int32{0}, Captures: 1, Locals: []Local{{Kind: LocalParam, Name: "xs", Type: slot, Ref: true}}, Blocks: []Block{{Term: Term{Kind: TermReturn}}}}
		main := Func{
			Name:   "main.main",
			Locals: []Local{{Kind: LocalTemp, Type: slot, Slot: true}, {Kind: LocalTemp, Type: typ, Dependent: true}},
			Blocks: []Block{{Stmts: []Stmt{
				{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(0), A: Zero(slot)},
				{Kind: StmtAssign, Rv: RvClosure, Dest: LocalPlace(1), Func: 0, Args: []Operand{Copy(LocalPlace(0), slot)}, Passes: []PassKind{PassInout}},
			}, Term: Term{Kind: TermReturn}}},
		}
		problems := strings.Join(Verify(Program{Types: table, File: source.New("sample.cb", ""), Funcs: []Func{lit, main}, Main: 1}), "\n")
		if strings.Contains(problems, wrong) == marked {
			t.Errorf("a `once func`: %t: the verifier says %q", marked, problems)
		}
	}
}
