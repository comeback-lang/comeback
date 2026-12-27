package mir

import (
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/types"
)

// The locals of main.use in the program of marked.
const (
	nsCount = int32(iota) // a value with the marker
	nsPlain               // one without it
	nsOwned               // a shared value
	nsAny                 // an interface value
	nsStep                // a `func()`
	nsWork                // a `mutating func()`
	nsOnce                // a `once func()`
)

// marked returns a program whose main.use runs one statement, with a value of a struct that holds the
// marker `unsafe.NoShare`, and whose main.lit is a literal that captured one.
func marked(stmt Stmt, global types.Type) Program {
	table := types.New()
	marker := table.NewNamed("unsafe.NoShare", 0)
	table.SetUnderlying(marker, types.NoCopy)
	table.SetNoShare(marker)
	count := table.Struct([]types.Field{{Name: "n", Type: types.Int}, {Name: "_", Type: marker}})
	plain := table.Struct([]types.Field{{Name: "n", Type: types.Int}, {Name: "_", Type: types.NoCopy}})
	any := table.Interface([]types.IMethod{}, []types.Type{})
	step := table.Func([]types.Type{}, []types.Mode{}, []bool{}, false, table.Tuple([]types.Type{}))
	back := Term{Kind: TermReturn}
	held := func(name string, t types.Type) Func {
		return Func{
			Name: name, Captures: 1, Params: []int32{0},
			Locals: []Local{{Kind: LocalParam, Name: "c", Type: t, Ref: true, Dependent: true, ReadOnly: true}},
			Blocks: []Block{{Stmts: []Stmt{}, Term: back}},
		}
	}
	use := Func{
		Name:   "main.use",
		Params: []int32{nsCount, nsPlain},
		Locals: []Local{
			{Kind: LocalParam, Name: "c", Type: count},
			{Kind: LocalParam, Name: "p", Type: plain},
			{Kind: LocalVar, Name: "s", Type: table.Shared(count)},
			{Kind: LocalVar, Name: "a", Type: any},
			{Kind: LocalVar, Name: "f", Type: step},
			{Kind: LocalVar, Name: "m", Type: table.Mutating(step)},
			{Kind: LocalVar, Name: "o", Type: table.Once(step)},
		},
		Blocks: []Block{{Stmts: []Stmt{stmt}, Term: back}},
	}
	out := Program{
		Types: table,
		File:  source.New("noshare.cb", ""),
		Funcs: []Func{use, held("main.lit", count), held("main.other", plain), {Name: "main.main", Blocks: []Block{{Stmts: []Stmt{}, Term: back}}}},
		Start: []int32{},
		Main:  3,
	}
	if global != types.Invalid {
		out.Globals = append(out.Globals, Global{Name: "main.total", Type: global})
	}
	return out
}

// TestMarkedValuesAreNotShared hands the verifier statements that would let several goroutines reach a
// value with the marker `unsafe.NoShare`: from the types in the program alone it has to refuse them.
func TestMarkedValuesAreNotShared(t *testing.T) {
	probe := marked(Stmt{}, types.Invalid)
	count, plain := probe.Funcs[0].Locals[nsCount].Type, probe.Funcs[0].Locals[nsPlain].Type
	assign := func(dest int32, s Stmt) Stmt {
		s.Kind, s.Dest = StmtAssign, LocalPlace(dest)
		return s
	}
	said := "one goroutine at a time may reach"
	cases := []struct {
		name   string
		stmt   Stmt
		global types.Type
		wants  string // what the verifier says of the rule, or nothing
	}{
		{"it is shared", assign(nsOwned, Stmt{Rv: RvShare, A: Move(LocalPlace(nsCount), count)}), types.Invalid, "is shared, which " + said},
		{"it is stored in an interface value", assign(nsAny, Stmt{Rv: RvInterface, A: Move(LocalPlace(nsCount), count)}), types.Invalid, "which does not say that " + said},
		{"another one is stored there", assign(nsAny, Stmt{Rv: RvInterface, A: Move(LocalPlace(nsPlain), plain)}), types.Invalid, ""},
		{"a function that promises uses it", assign(nsStep, Stmt{Rv: RvClosure, Func: 1, Args: []Operand{Move(LocalPlace(nsCount), count)}, Passes: []PassKind{PassMove}, Flag: true}), types.Invalid, "that " + said},
		{"a `mutating func` uses it", assign(nsWork, Stmt{Rv: RvClosure, Func: 1, Args: []Operand{Move(LocalPlace(nsCount), count)}, Passes: []PassKind{PassMove}, Flag: true}), types.Invalid, ""},
		{"a `once func` uses it", assign(nsOnce, Stmt{Rv: RvClosure, Func: 1, Args: []Operand{Move(LocalPlace(nsCount), count)}, Passes: []PassKind{PassMove}, Flag: true}), types.Invalid, ""},
		{"a function that promises uses another one", assign(nsStep, Stmt{Rv: RvClosure, Func: 2, Args: []Operand{Move(LocalPlace(nsPlain), plain)}, Passes: []PassKind{PassMove}, Flag: true}), types.Invalid, ""},
		{"a package variable holds it", assign(nsAny, Stmt{Rv: RvInterface, A: Move(LocalPlace(nsPlain), plain)}), count, "the package variable main.total is a"},
		{"a package variable holds another one", assign(nsAny, Stmt{Rv: RvInterface, A: Move(LocalPlace(nsPlain), plain)}), plain, ""},
	}
	for _, c := range cases {
		text := strings.Join(Verify(marked(c.stmt, c.global)), "\n")
		switch {
		case c.wants == "" && text != "":
			t.Errorf("%s: the program is right, and the verifier says: %s", c.name, text)
		case c.wants != "" && !strings.Contains(text, c.wants):
			t.Errorf("%s: the verifier says %q, and should say: %s", c.name, text, c.wants)
		}
	}
}
