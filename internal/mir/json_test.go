package mir

import (
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/constant"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/types"
)

// TestJSONNamesHaveNoGaps holds every table of names to one name for each constant, from
// the first to the last, all of them distinct. A constant added after the last one here
// needs its name, and this test its new last constant.
func TestJSONNamesHaveNoGaps(t *testing.T) {
	tables := []struct {
		what  string
		names []string
		last  int
		gaps  []int
	}{
		// The one unnamed position of the kinds of type is the end of the predeclared
		// kinds, a constant of package types that no type has.
		{"type kinds", typeKindNames, int(types.KindBorrow), []int{int(types.KindUntypedNull) + 1}},
		{"modes", modeNames, int(types.ModeSink), nil},
		{"local kinds", localKindNames, int(LocalTemp), nil},
		{"holder kinds", holderKindNames, int(HolderFull), nil},
		{"projections", projKindNames, int(ProjShared), nil},
		{"operand kinds", operandKindNames, int(OperandMove), nil},
		{"passes", passNames, int(PassRef), nil},
		{"statement kinds", stmtKindNames, int(StmtHeld), nil},
		{"rvalue kinds", rvalueKindNames, int(RvReceived), nil},
		{"terminator kinds", termKindNames, int(TermTrap), nil},
		{"operators", opNames, int(OpMax), nil},
		{"panic kinds", panicKindNames, int(PanicClose), nil},
		{"atomic operations", atomicNames, int(AtomicOr), nil},
	}
	for _, table := range tables {
		if len(table.names) != table.last+1 {
			t.Errorf("%s: %d names for %d constants", table.what, len(table.names), table.last+1)
		}
		seen := map[string]bool{}
		for i, name := range table.names {
			gap := false
			for _, g := range table.gaps {
				gap = gap || g == i
			}
			if gap != (name == "") {
				t.Errorf("%s: position %d has the name %q", table.what, i, name)
			}
			if name != "" && seen[name] {
				t.Errorf("%s: the name %q is given twice", table.what, name)
			}
			seen[name] = true
		}
	}
	if got := rvalueKindJSON(RvReceived + 1); got != "?" {
		t.Errorf("a kind with no name is written %q, want \"?\"", got)
	}
}

// jsonPrograms returns the programs that the tests of this package build by hand, and one
// that holds every kind of record of the JSON form.
func jsonPrograms() []Program {
	chosen, _ := choices()
	shares, _ := sharers([]Stmt{}, Term{Kind: TermReturn})
	return []Program{sample(), chosen, counting(), foreign(), stepping(), filling(), everyRecord(), shares}
}

// shape is what a record of the JSON form holds: the name of each of its fields, and the
// shape of each field that holds a record or a list of records. The fields of a type and
// of a constant depend on its kind: for them, kinds gives the shape of each kind, with the
// fields beside "kind".
type shape struct {
	what   string
	fields []string
	inner  map[string]*shape
	kinds  map[string]*shape
}

// The shapes of the records of the JSON form, as the doc comment of JSON promises them and
// the model under proof/ reads them.
var (
	projShape  = &shape{what: "step of a place", fields: []string{"kind", "field", "local", "const", "type"}}
	placeShape = &shape{what: "place", fields: []string{"global", "root", "proj"},
		inner: map[string]*shape{"proj": projShape}}
	constantShape = &shape{what: "constant", kinds: map[string]*shape{
		"unknown": {what: "constant of no kind"},
		"bool":    {what: "bool constant", fields: []string{"bool"}},
		"int":     {what: "integer constant", fields: []string{"int"}},
		"float":   {what: "float constant", fields: []string{"bits"}},
		"string":  {what: "string constant", fields: []string{"bytes"}},
	}}
	operandShape = &shape{what: "operand", fields: []string{"kind", "type", "value", "place", "span"},
		inner: map[string]*shape{"value": constantShape, "place": placeShape}}
	stmtShape = &shape{what: "statement",
		fields: []string{"kind", "span", "dest", "rv", "op", "atomic", "a", "b", "base", "args", "flag", "alt", "mut", "locals", "func", "passes", "drops", "fresh"},
		inner:  map[string]*shape{"dest": placeShape, "a": operandShape, "b": operandShape, "base": placeShape, "args": operandShape}}
	argShape = &shape{what: "argument of a call", fields: []string{"value", "pass"},
		inner: map[string]*shape{"value": operandShape}}
	termShape = &shape{what: "terminator",
		fields: []string{"kind", "span", "a", "then", "else", "unwind", "func", "args", "dests", "panic", "x", "y", "targets", "op", "slot", "type", "mut"},
		inner:  map[string]*shape{"a": operandShape, "args": argShape, "dests": placeShape, "x": operandShape, "y": operandShape}}
	blockShape = &shape{what: "block", fields: []string{"stmts", "term"},
		inner: map[string]*shape{"stmts": stmtShape, "term": termShape}}
	flagShape = &shape{what: "drop flag", fields: []string{"local", "place"},
		inner: map[string]*shape{"place": placeShape}}
	localShape = &shape{what: "local",
		fields: []string{"kind", "name", "type", "ref", "dependent", "readOnly", "pinned", "whole", "lent", "part", "receiver", "holder", "given", "span"}}
	funcShape = &shape{what: "function",
		fields: []string{"name", "pkg", "file", "span", "params", "results", "captures", "bound", "unsafe", "noPreempt", "unwinds", "noPanic", "made", "recovers", "stops", "extern", "unsafeBlocks", "kept", "locals", "flags", "blocks"},
		inner:  map[string]*shape{"locals": localShape, "flags": flagShape, "blocks": blockShape}}
	typeShape    = &shape{what: "type", kinds: typeKinds()}
	packageShape = &shape{what: "package", fields: []string{"prefix", "name", "held"}}
	importShape  = &shape{what: "import", fields: []string{"name", "pkg"}}
	fileShape    = &shape{what: "file", fields: []string{"pkg", "name", "imports"},
		inner: map[string]*shape{"imports": importShape}}
	globalShape  = &shape{what: "package variable", fields: []string{"pkg", "name", "type", "span"}}
	programShape = &shape{what: "program",
		fields: []string{"format", "version", "main", "library", "start", "packages", "files", "globals", "types", "funcs"},
		inner:  map[string]*shape{"packages": packageShape, "files": fileShape, "globals": globalShape, "types": typeShape, "funcs": funcShape}}
)

// typeKinds returns the shape of a type of each kind: a basic kind has no field but its
// kind, and each other kind has the fields that say what it is made of.
func typeKinds() map[string]*shape {
	kinds := map[string]*shape{
		"array":    {what: "array type", fields: []string{"elem", "len"}},
		"slice":    {what: "slice type", fields: []string{"elem"}},
		"optional": {what: "optional type", fields: []string{"elem"}},
		"pointer":  {what: "owning pointer type", fields: []string{"elem"}},
		"shared":   {what: "shared type", fields: []string{"elem"}},
		"raw":      {what: "raw pointer type", fields: []string{"elem"}},
		"borrow":   {what: "borrow type", fields: []string{"elem", "writes", "bits"}},
		"chan":     {what: "channel type", fields: []string{"elem", "dir"}},
		"map":      {what: "map type", fields: []string{"key", "value"}},
		"result":   {what: "result type", fields: []string{"value", "err"}},
		"tuple":    {what: "tuple type", fields: []string{"elems"}},
		"struct": {what: "struct type", fields: []string{"cell", "fields"},
			inner: map[string]*shape{"fields": {what: "field of a struct", fields: []string{"name", "type", "embedded", "pkg"}}}},
		"func": {what: "function type", fields: []string{"params", "variadic", "results", "mutating", "borrows"},
			inner: map[string]*shape{"params": {what: "parameter of a function type", fields: []string{"type", "mode", "whole", "reads"}}}},
		"interface": {what: "interface type", fields: []string{"methods", "members"},
			inner: map[string]*shape{"methods": {what: "method of an interface", fields: []string{"name", "sig", "mode", "whole", "pkg"}}}},
		"enum": {what: "enum type", fields: []string{"base", "members"},
			inner: map[string]*shape{"members": {what: "member of an enum", fields: []string{"name", "value"}}}},
		"named": {what: "named type", fields: []string{"name", "pkg", "underlying", "ofC", "methods"},
			inner: map[string]*shape{"methods": {what: "method of a named type", fields: []string{"name", "mode", "whole", "unsafe", "sig"}}}},
	}
	for _, name := range typeKindNames {
		if _, ok := kinds[name]; !ok && name != "" {
			kinds[name] = &shape{what: name + " type"}
		}
	}
	return kinds
}

// TestJSONWritesEveryField holds the records of MIR to the Go structs they are written
// from: a record has a field for each field of its struct, by the same name with a
// lower case first letter. A field added to one of these structs fails it until the
// writer writes the field, the model under proof/ reads it, and its shape here names
// it. A program leaves out its source text and the names it hides, which only messages
// use, and the libraries and the files of C, which only clang and the linker do, and adds the format and the
// version of the form. A package leaves out the header of C that it is made of, and how C writes the names in it. A
// function of C leaves out which of its parameters stand for what goes behind its `...`: they are parameters as any
// others for the rules, and only the call is made in another way. A function leaves out what only
// the messages about it use: the instance it is, where the program asked for that
// instance, whether it is the body of a loop over a function, whether such a body has statements that never run, whether it is a literal
// that is called at most once, what such a literal gives away, and whether a goroutine runs it. It leaves out where
// the body of a loop leads the borrows that it is handed in slots, and which of them it writes through: a program with
// such a slot has a type that the form does not know. It leaves out in which list the body of a loop puts deferred
// calls, and what it lends them: a function with a deferred call is outside of the model. It leaves out that C
// calls it, by which name, and that C declares it as one that never returns: where it does, the program ends. It leaves
// out its blocks, which only the debug information asks for. What says that it is rare, or small, is set after the form
// is written. A local leaves out which `once func` it is the one call of:
// it is a value that is moved, and the rules on moves need to know no more. It leaves out as well
// where the next turn of a loop has the variable, which only a message asks for. That a loop gives the
// elements away which it holds is written where it is so, and nowhere else, and so is of which of
// several values a statement speaks that says what a call lent. A statement leaves out that it is about the view behind a
// slot: it stands behind a loop whose body has one.
func TestJSONWritesEveryField(t *testing.T) {
	structs := []struct {
		v     any
		s     *shape
		left  []string
		added []string
	}{
		{Program{}, programShape, []string{"file", "hides", "libraries", "cFiles", "root", "cLeft"}, []string{"format", "version"}},
		{Package{}, packageShape, []string{"header", "beside", "inline", "whole", "fromC", "spelled", "through"}, nil},
		{File{}, fileShape, nil, nil},
		{Import{}, importShape, nil, nil},
		{Global{}, globalShape, nil, nil},
		{Func{}, funcShape, []string{"scopes", "inst", "asked", "stood", "loop", "emptied", "once", "started", "shipped", "handed", "from", "fromSelf", "clause", "each", "leads", "through", "later", "lends", "undone", "carrier", "cold", "part", "small", "gave", "noted", "dots", "called", "symbol", "noReturn", "given", "blocking", "unread", "forwards"}, nil},
		{Local{}, localShape, []string{"borrow", "carried", "once", "slot", "out", "gives", "turn", "drain", "block"}, nil},
		{Flag{}, flagShape, nil, nil},
		{Block{}, blockShape, nil, nil},
		{Stmt{}, stmtShape, []string{"part", "behind"}, nil},
		{Term{}, termShape, nil, nil},
		{Arg{}, argShape, nil, nil},
		{Operand{}, operandShape, nil, nil},
		{Place{}, placeShape, nil, nil},
		{Proj{}, projShape, nil, nil},
	}
	for _, c := range structs {
		typ := reflect.TypeOf(c.v)
		names := append([]string{}, c.added...)
		for i := 0; i < typ.NumField(); i++ {
			name := typ.Field(i).Name
			name = strings.ToLower(name[:1]) + name[1:]
			if !containsName(c.left, name) {
				names = append(names, name)
			}
		}
		want := append([]string{}, c.s.fields...)
		sort.Strings(names)
		sort.Strings(want)
		if strings.Join(names, " ") != strings.Join(want, " ") {
			t.Errorf("the Go struct %s gives the fields\n  %s\nand the record of a %s has\n  %s", typ.Name(), strings.Join(names, " "), c.s.what, strings.Join(want, " "))
		}
	}
}

// TestJSONRecordsHaveTheirFields reads back the JSON form of every program built by hand
// and holds each of its records, at every depth, to its shape: every field the shape
// names, and no other, a type and a constant by its kind. A field dropped from the writer,
// or written under another name, fails it. Each shape must be met at least once, so that
// a kind of record no program holds fails it too, rather than passing unchecked.
func TestJSONRecordsHaveTheirFields(t *testing.T) {
	seen := map[*shape]int{}
	for n, p := range jsonPrograms() {
		var top any
		if err := json.Unmarshal([]byte(JSON(p)), &top); err != nil {
			t.Fatalf("program %d: %v", n, err)
		}
		checkRecord(t, fmt.Sprintf("program %d", n), top, programShape, seen)
	}
	all := map[*shape]bool{}
	allShapes(programShape, all)
	missing := []string{}
	for s := range all {
		if seen[s] == 0 {
			missing = append(missing, s.what)
		}
	}
	sort.Strings(missing)
	for _, what := range missing {
		t.Errorf("no program built by hand holds %s", article(what))
	}
}

// checkRecord holds a record to its shape, and each record it holds to the shape of that
// one; seen counts each shape it meets.
func checkRecord(t *testing.T, where string, v any, s *shape, seen map[*shape]int) {
	t.Helper()
	record, ok := v.(map[string]any)
	if !ok {
		t.Errorf("%s: the JSON holds %v where %s is expected", where, v, article(s.what))
		return
	}
	seen[s]++
	want := s.fields
	if s.kinds != nil {
		kind, _ := record["kind"].(string)
		k, ok := s.kinds[kind]
		if !ok {
			t.Errorf("%s: %s of the kind %q, which has no shape here", where, article(s.what), kind)
			return
		}
		seen[k]++
		s = k
		want = append([]string{"kind"}, k.fields...)
	}
	for _, name := range want {
		if _, ok := record[name]; !ok {
			t.Errorf("%s: the %s has no field %q", where, s.what, name)
		}
	}
	names := []string{}
	for name := range record {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if !containsName(want, name) {
			t.Errorf("%s: the %s has the field %q, which its shape does not name", where, s.what, name)
		}
	}
	for _, name := range names {
		inner, ok := s.inner[name]
		if !ok {
			continue
		}
		if list, ok := record[name].([]any); ok {
			for i, item := range list {
				checkRecord(t, fmt.Sprintf("%s.%s[%d]", where, name, i), item, inner, seen)
			}
		} else {
			checkRecord(t, where+"."+name, record[name], inner, seen)
		}
	}
}

// allShapes gathers a shape and every shape it holds, by field or by kind.
func allShapes(s *shape, into map[*shape]bool) {
	if into[s] {
		return
	}
	into[s] = true
	for _, inner := range s.inner {
		allShapes(inner, into)
	}
	for _, k := range s.kinds {
		allShapes(k, into)
	}
}

// article puts "a" or "an" before what a shape is, as it is spoken.
func article(what string) string {
	if strings.ContainsRune("aeio", rune(what[0])) || strings.HasPrefix(what, "un") {
		return "an " + what
	}
	return "a " + what
}

// containsName reports whether a list of names holds one.
func containsName(names []string, name string) bool {
	for _, n := range names {
		if n == name {
			return true
		}
	}
	return false
}

// everyRecord returns a program that holds every kind of record of the JSON form, with a
// record in every list that can hold one: a type of each kind, a constant of each kind, a
// package that a file imports, a package variable, a drop flag, a statement with operands
// in its list and a call with arguments and results. It is written, never checked or run.
func everyRecord() Program {
	table := types.New()
	pair := table.Tuple([]types.Type{types.Int, types.Bool})
	point := table.Struct([]types.Field{{Name: "x", Type: types.Int}, {Name: "Inner", Type: pair, Embedded: true}})
	sig := table.Func([]types.Type{types.Int}, []types.Mode{types.ModeInout}, []bool{true}, true, pair)
	shaped := table.Interface([]types.IMethod{{Name: "Area", Sig: sig, Mode: types.ModeInout}}, []types.Type{point})
	named := table.NewNamed("Point", 0)
	table.SetUnderlying(named, point)
	table.AddMethod(named, types.Method{Name: "Move", Mode: types.ModeInout, Sig: sig})
	table.Array(types.Int, 4)
	ints := table.Slice(types.Int)
	table.Optional(named)
	table.Pointer(named)
	table.Raw(types.Invalid)
	table.Borrow(named, true, false)
	table.Map(types.String, ints)
	table.Chan(ints, types.ChanSends)
	table.Result(types.Int, shaped)
	table.Enum(types.Uint8, []types.EnumMember{{Name: "Red", Value: 0}, {Name: "Green", Value: 1}})
	f := Func{
		Name: "main.main", Pkg: 0, File: 0,
		UnsafeBlocks: []source.Span{{Start: 1, End: 2}},
		Locals: []Local{
			{Kind: LocalVar, Name: "xs", Type: ints},
			{Kind: LocalTemp, Type: types.Bool},
			{Kind: LocalTemp, Type: types.Int},
		},
		Flags: []Flag{{Local: 1, Place: LocalPlace(0)}},
		Blocks: []Block{
			{
				Stmts: []Stmt{{Kind: StmtPrint, Flag: true, Args: []Operand{
					Const(constant.MakeBool(true), types.Bool),
					Const(constant.MakeInt(constant.FromInt64(7)), types.Int),
					Const(constant.MakeFloat(1.5), types.Float64),
					Const(constant.MakeString("hi"), types.String),
					Copy(Index(LocalPlace(0), 2), types.Int),
				}}},
				Term: Term{Kind: TermCall, Func: 0, Args: []Arg{{Value: Copy(LocalPlace(0), ints), Pass: PassLend}}, Dests: []Place{LocalPlace(2)}, Then: 1},
			},
			{Stmts: []Stmt{}, Term: Term{Kind: TermReturn}},
		},
	}
	return Program{
		Types:    table,
		Funcs:    []Func{f},
		Globals:  []Global{{Pkg: 1, Name: "geo.origin", Type: named}},
		Start:    []int32{},
		Main:     0,
		Packages: []Package{{Prefix: "main", Name: "main"}, {Prefix: "geo", Name: "geo"}},
		Files:    []File{{Pkg: 0, Name: "main.cb", Imports: []Import{{Name: "geo", Pkg: 1}}}},
	}
}

// TestJSONIsValidAndComplete writes every program built by hand and reads it back with
// Go's own JSON reader: the text is valid JSON, and the counts of types, functions,
// locals, blocks and statements are the program's. The fields of each record are
// TestJSONRecordsHaveTheirFields's to check.
func TestJSONIsValidAndComplete(t *testing.T) {
	for n, p := range jsonPrograms() {
		text := JSON(p)
		if !json.Valid([]byte(text)) {
			t.Fatalf("program %d: the JSON is not valid:\n%s", n, text)
		}
		if text != JSON(p) {
			t.Errorf("program %d: two runs give two texts", n)
		}
		if strings.Contains(text, "\"?\"") {
			t.Errorf("program %d: a name is missing:\n%s", n, text)
		}
		var top map[string]any
		if err := json.Unmarshal([]byte(text), &top); err != nil {
			t.Fatalf("program %d: %v", n, err)
		}
		if top["format"] != JSONFormat || top["version"] != float64(JSONVersion) {
			t.Errorf("program %d: format %v, version %v", n, top["format"], top["version"])
		}
		if got := len(top["types"].([]any)); got != p.Types.NumTypes() {
			t.Errorf("program %d: %d types written, the table has %d", n, got, p.Types.NumTypes())
		}
		funcs := top["funcs"].([]any)
		if len(funcs) != len(p.Funcs) {
			t.Fatalf("program %d: %d functions written, the program has %d", n, len(funcs), len(p.Funcs))
		}
		for i, fv := range funcs {
			f := fv.(map[string]any)
			want := p.Funcs[i]
			locals := f["locals"].([]any)
			if len(locals) != len(want.Locals) {
				t.Errorf("%s: %d locals written, it has %d", want.Name, len(locals), len(want.Locals))
			}
			blocks := f["blocks"].([]any)
			if len(blocks) != len(want.Blocks) {
				t.Fatalf("%s: %d blocks written, it has %d", want.Name, len(blocks), len(want.Blocks))
			}
			for j, bv := range blocks {
				blk := bv.(map[string]any)
				stmts := blk["stmts"].([]any)
				if len(stmts) != len(want.Blocks[j].Stmts) {
					t.Errorf("%s, block %d: %d statements written, it has %d", want.Name, j, len(stmts), len(want.Blocks[j].Stmts))
				}
			}
		}
	}
}

// TestJSONWritesTheMarksOfAFunctionType holds the three marks that make two function
// types of one signature two types: without them the reader of the form takes
// `func() int` and `mutating func() int` for one type.
func TestJSONWritesTheMarksOfAFunctionType(t *testing.T) {
	table := types.New()
	ints := table.Slice(types.Int)
	plain := table.Func(nil, nil, nil, false, table.Tuple([]types.Type{types.Int}))
	marked := table.Mutating(plain)
	taking := table.Func([]types.Type{marked, types.Int}, nil, nil, false, table.Tuple(nil))
	first := table.Func([]types.Type{types.Int, ints}, nil, nil, false, table.Tuple([]types.Type{types.Int}))
	two := table.Func([]types.Type{ints}, nil, nil, false, table.Tuple([]types.Type{ints, types.Int}))
	cases := []struct {
		what string
		typ  types.Type
		want string
	}{
		{"a function that promises", plain, `"mutating":false,"borrows":0}`},
		{"a function that may change what it captured", marked, `"mutating":true,"borrows":0}`},
		{"a function that is called at most once, which may too", table.Once(plain), `"mutating":true,"borrows":0}`},
		{"a parameter that is lent to be called", taking, `"whole":false,"reads":false},`},
		{"a parameter that is lent for reading only", table.Reading(taking, []bool{true, false}), `"whole":false,"reads":true},`},
		{"a result that borrows from the receiver", table.Borrowing(first, types.From(-1, 0)), `"mutating":false,"borrows":1}`},
		{"a result that borrows from the second parameter", table.Borrowing(first, types.From(1, 0)), `"mutating":false,"borrows":3}`},
		{"a place that is lent where there is one", table.Borrowing(first, types.From(1, types.LendsMaybe)), `"mutating":false,"borrows":3,"lends":2}`},
		{"a result that borrows from one of two parameters", table.Borrowing(first, types.Clause{Sources: []types.Source{{At: 0}, {At: 1}}, Lends: []types.Lending{0}}), `"borrows":2,"clause":{"from":[{"param":2,"self":false,"path":[]},{"param":3,"self":false,"path":[]}],"lends":[0]}}`},
		{"a result that borrows from a field of the receiver", table.Borrowing(first, types.Clause{Sources: []types.Source{{At: -1, Path: []int32{2, 0}}}, Lends: []types.Lending{0}}), `"borrows":1,"clause":{"from":[{"param":1,"self":false,"path":[2,0]}],"lends":[0]}}`},
		{"two results, of which the second is a value", table.Borrowing(two, types.Clause{Sources: []types.Source{{At: 0}}, Lends: []types.Lending{types.LendsPlace, 0}}), `"borrows":2,"clause":{"from":[{"param":2,"self":false,"path":[]}],"lends":[4,0]}}`},
		{"the variable that has a view", table.Borrowing(first, types.Clause{Sources: []types.Source{{At: 1, Self: true}}, Lends: []types.Lending{0}}), `"borrows":3,"lends":4}`},
	}
	for _, c := range cases {
		var b strings.Builder
		writeTypeJSON(&b, table, c.typ)
		if got := b.String(); !strings.Contains(got, c.want) {
			t.Errorf("%s: got %s, which has no %s", c.what, got, c.want)
		}
	}
	var a, b strings.Builder
	writeTypeJSON(&a, table, plain)
	writeTypeJSON(&b, table, marked)
	if a.String() == b.String() {
		t.Errorf("`func() int` and `mutating func() int` are written alike: %s", a.String())
	}
}

// TestJSONWritesAPlaceStepByStep looks at one place of the sample: the element of the
// parameter `s` at the index the local 3 holds.
func TestJSONWritesAPlaceStepByStep(t *testing.T) {
	got := placeJSON(Index(LocalPlace(0), 3))
	want := `{"global":false,"root":0,"proj":[{"kind":"index","field":0,"local":3,"const":0,"type":0}]}`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// TestQuoteJSON holds the quoting of names to valid JSON that reads back as the name,
// with U+FFFD for each byte that is not part of valid UTF-8.
func TestQuoteJSON(t *testing.T) {
	cases := []struct{ in, back string }{
		{"main.gcd", "main.gcd"},
		{`say "hi" \ there`, `say "hi" \ there`},
		{"line\nfeed\ttab\x01\x7f", "line\nfeed\ttab\x01\x7f"},
		{"Größe", "Größe"},
		{"bad\xffbyte", "bad�byte"},
		{"cut\xe2\x82", "cut��"},
	}
	for _, c := range cases {
		quoted := quoteJSON(c.in)
		var back string
		if err := json.Unmarshal([]byte(quoted), &back); err != nil {
			t.Errorf("quoteJSON(%q) = %s, which is no JSON string: %v", c.in, quoted, err)
			continue
		}
		if back != c.back {
			t.Errorf("quoteJSON(%q) reads back as %q, want %q", c.in, back, c.back)
		}
	}
}

// TestConstantJSON holds each kind of constant to its form: a string by its bytes, a
// float by its bits, an integer as a JSON number of any size.
func TestConstantJSON(t *testing.T) {
	mag, ok := constant.ParseInt("18446744073709551616")
	if !ok {
		t.Fatal("2 to the 64 does not parse")
	}
	big := constant.Neg(mag)
	cases := []struct {
		in   constant.Value
		want string
	}{
		{constant.Value{}, `{"kind":"unknown"}`},
		{constant.MakeBool(true), `{"kind":"bool","bool":true}`},
		{constant.MakeInt(constant.FromInt64(-7)), `{"kind":"int","int":-7}`},
		{constant.MakeInt(big), `{"kind":"int","int":-18446744073709551616}`},
		{constant.MakeFloat(1.5), `{"kind":"float","bits":"3ff8000000000000"}`},
		{constant.MakeString("a\xff\x00"), `{"kind":"string","bytes":"61ff00"}`},
	}
	for _, c := range cases {
		if got := constantJSON(c.in); got != c.want {
			t.Errorf("constantJSON(%v) = %s, want %s", c.in, got, c.want)
		}
	}
}
