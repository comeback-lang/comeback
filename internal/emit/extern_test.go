package emit_test

import (
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/build"
	"github.com/comeback-lang/comeback/internal/emit"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/source"
)

// TestOneSymbolHasOneDeclaration is the second net of the rule that a function of C
// has one signature in a program. The checker refuses a declaration that passes other
// values than another one of the same symbol, or than the support routines pass; here
// the MIR of a correct program is changed as a mistake of the checker would leave it,
// and the emitter must refuse to write the module: two declarations of one symbol
// would change what the calls of the support routines mean.
func TestOneSymbolHasOneDeclaration(t *testing.T) {
	text := `package main

import "c"

extern func abs(n c.int) c.int
extern func labs(n c.long) c.long

func main() {
	unsafe {
		println(int(abs(-1)), int(labs(-2)))
	}
}
`
	for _, tc := range []struct {
		name   string
		symbol map[string]string // the symbol each function is given
		want   string
	}{
		{"a symbol of the support routines", map[string]string{"main.abs": "write"}, "a declaration `i32 @write(i32) nounwind` of a function of C that the support routines declare as `i64 @write(i32, ptr, i64)`"},
		{"a variadic symbol of the support routines", map[string]string{"main.abs": "snprintf"}, "of a function of C that the support routines declare as `i32 @snprintf(ptr, i64, ptr, ...)`"},
		{"a name the module keeps", map[string]string{"main.abs": "__main_void"}, "a declaration of the function __main_void of C, a name that the module keeps for itself"},
		{"the start of the program", map[string]string{"main.labs": "main"}, "a declaration of the function main of C, a name that the module keeps for itself"},
		{"one symbol in two ways", map[string]string{"main.labs": "abs"}, "two declarations of one function of C, `i32 @abs(i32) nounwind` and `i64 @abs(i64) nounwind`"},
	} {
		program, diags := build.Middle(source.New("p.cb", text))
		if len(diags) != 0 {
			t.Fatalf("%s", diags[0].Message)
		}
		changed := 0
		for fi := range program.Funcs {
			if symbol, named := tc.symbol[program.Funcs[fi].Name]; named && program.Funcs[fi].Extern != "" {
				program.Funcs[fi].Extern = symbol
				changed++
			}
		}
		if changed != len(tc.symbol) {
			t.Fatalf("%s: the program has no such function of C", tc.name)
		}
		if got := refusal(program); !strings.Contains(got, tc.want) {
			t.Errorf("%s: the emitter said %q, want a refusal with %q", tc.name, got, tc.want)
		}
	}
}

// refusal emits a program and returns the words with which the emitter refused it, or
// nothing when it wrote the module.
func refusal(program mir.Program) (said string) {
	defer func() {
		if r := recover(); r != nil {
			said, _ = r.(string)
		}
	}()
	emit.Emit(program, emit.Options{})
	return ""
}
