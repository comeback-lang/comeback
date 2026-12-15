package mir

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/constant"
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
		{"type kinds", typeKindNames, int(types.KindEnum), []int{int(types.KindUntypedNull) + 1}},
		{"modes", modeNames, int(types.ModeSink), nil},
		{"local kinds", localKindNames, int(LocalTemp), nil},
		{"projections", projKindNames, int(ProjDeref), nil},
		{"operand kinds", operandKindNames, int(OperandMove), nil},
		{"passes", passNames, int(PassRef), nil},
		{"statement kinds", stmtKindNames, int(StmtSwap), nil},
		{"rvalue kinds", rvalueKindNames, int(RvMember), nil},
		{"terminator kinds", termKindNames, int(TermTrap), nil},
		{"operators", opNames, int(OpMax), nil},
		{"panic kinds", panicKindNames, int(PanicHash), nil},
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
	if got := rvalueKindJSON(RvMember + 1); got != "?" {
		t.Errorf("a kind with no name is written %q, want \"?\"", got)
	}
}

// jsonPrograms returns the programs that the tests of this package build by hand.
func jsonPrograms() []Program {
	chosen, _ := choices()
	return []Program{sample(), chosen, counting(), foreign(), stepping(), filling()}
}

// fieldCounts says how many fields each kind of record of the JSON form has: every field
// of the Go struct, whatever the kind of the statement, terminator or operand.
var fieldCounts = map[string]int{"func": 16, "local": 13, "stmt": 18, "term": 17, "operand": 5, "place": 3, "proj": 5}

// TestJSONWritesEveryField holds each record of the JSON form to as many fields as its Go
// struct has. A field added to one of these structs fails it until the writer writes the
// field, the model under proof/ reads it, and the count here is raised.
func TestJSONWritesEveryField(t *testing.T) {
	structs := map[string]any{"func": Func{}, "local": Local{}, "stmt": Stmt{}, "term": Term{}, "operand": Operand{}, "place": Place{}, "proj": Proj{}}
	for what, v := range structs {
		if got := reflect.TypeOf(v).NumField(); got != fieldCounts[what] {
			t.Errorf("the Go struct of a %s has %d fields, and its JSON record %d", what, got, fieldCounts[what])
		}
	}
}

// TestJSONIsValidAndComplete writes every program built by hand and reads it back with
// Go's own JSON reader: the text is valid JSON, every record has all its fields, and
// the counts of types, functions, locals, blocks and statements are the program's.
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
			fields(t, "func", f)
			locals := f["locals"].([]any)
			if len(locals) != len(want.Locals) {
				t.Errorf("%s: %d locals written, it has %d", want.Name, len(locals), len(want.Locals))
			}
			for _, l := range locals {
				fields(t, "local", l.(map[string]any))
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
				for _, s := range stmts {
					stmt := s.(map[string]any)
					fields(t, "stmt", stmt)
					fields(t, "operand", stmt["a"].(map[string]any))
					fields(t, "place", stmt["dest"].(map[string]any))
				}
				term := blk["term"].(map[string]any)
				fields(t, "term", term)
				fields(t, "operand", term["x"].(map[string]any))
			}
		}
	}
}

// fields checks that a record of the JSON form has the number of fields its kind has.
func fields(t *testing.T, what string, record map[string]any) {
	t.Helper()
	if len(record) != fieldCounts[what] {
		t.Errorf("a %s has %d fields, want %d: %v", what, len(record), fieldCounts[what], record)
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
