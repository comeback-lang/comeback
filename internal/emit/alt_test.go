package emit_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/build"
	"github.com/comeback-lang/comeback/internal/emit"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/types"
)

func findClang(t *testing.T) string {
	t.Helper()
	clang := os.Getenv("CB_CLANG")
	if clang == "" {
		clang = "clang"
	}
	if _, err := exec.LookPath(clang); err != nil {
		t.Skip("no clang on this machine")
	}
	return clang
}

// runIR builds a program from LLVM IR and runs it. It returns what the program wrote
// to standard output and to standard error, and its exit status.
func runIR(t *testing.T, clang string, level string, ir string) (string, string, int) {
	t.Helper()
	dir := t.TempDir()
	ll, bin := filepath.Join(dir, "p.ll"), filepath.Join(dir, "p")
	if err := os.WriteFile(ll, []byte(ir), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(clang, "-Wno-override-module", level, "-o", bin, ll, "-lm").CombinedOutput(); err != nil {
		t.Fatalf("clang %s: %v\n%s", level, err, out)
	}
	var stdout, stderr strings.Builder
	cmd := exec.Command(bin)
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	status := 0
	if exit, ok := err.(*exec.ExitError); ok {
		status = exit.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return stdout.String(), stderr.String(), status
}

// manyTypes returns a table and a large set of its types: the basic types, and what
// two rounds of every way of building a type make of them.
func manyTypes() (types.Table, []types.Type) {
	table := types.New()
	list := []types.Type{
		types.Bool, types.Int8, types.Uint8, types.Int16, types.Uint16, types.Int32, types.Uint32,
		types.Int64, types.Uint64, types.Int, types.Uint, types.Uintptr, types.Float32, types.Float64, types.String,
		table.Struct([]types.Field{}),
		// A struct as arena.Ref is, whose number is never 0.
		table.Filled(table.Struct([]types.Field{{Name: "number", Type: types.Uint32}})),
		// Two interfaces that list no members: what a value of one holds is known only
		// when the program runs, and the value is two words whatever it holds.
		table.Interface([]types.IMethod{}, []types.Type{}),
		table.Interface([]types.IMethod{{Name: "Error", Sig: table.Func([]types.Type{}, []types.Mode{}, []bool{}, false, types.String)}}, []types.Type{}),
	}
	seen := map[types.Type]bool{}
	for _, t := range list {
		seen[t] = true
	}
	add := func(next *[]types.Type, t types.Type) {
		if !seen[t] {
			seen[t] = true
			*next = append(*next, t)
		}
	}
	for round := 0; round < 2; round++ {
		next := []types.Type{}
		for i, t := range list {
			// Another type of the list, to pair this one with: each time a different one.
			u := list[(i*7+3)%len(list)]
			w := list[(i*5+1)%len(list)]
			add(&next, table.Slice(t))
			add(&next, table.Map(types.String, t))
			add(&next, table.Array(t, 0))
			add(&next, table.Array(t, 3))
			add(&next, table.Optional(t))
			add(&next, table.Shared(t))
			add(&next, table.Struct([]types.Field{{Name: "a", Type: types.Int8}, {Name: "b", Type: t}}))
			add(&next, table.Struct([]types.Field{{Name: "a", Type: t}, {Name: "b", Type: types.Bool}, {Name: "c", Type: u}}))
			add(&next, table.Result(t, u))
			add(&next, table.Result(table.Tuple([]types.Type{}), t))
			add(&next, table.Result(table.Tuple([]types.Type{types.Uint8, t, w}), u))
			if t != u {
				add(&next, table.Interface([]types.IMethod{}, []types.Type{t, u}))
			}
			if t != u && t != w && u != w {
				add(&next, table.Interface([]types.IMethod{}, []types.Type{w, t, u}))
			}
		}
		list = append(list, next...)
	}
	return table, list
}

// TestSizesAgreeWithLLVM compares the size and the alignment the compiler computes for
// a type with what LLVM says of the type the emitter gives it. The room of a result or
// a union is made from these numbers, so a difference would be a value that does not
// fit the room it is stored in.
func TestSizesAgreeWithLLVM(t *testing.T) {
	clang := findClang(t)
	table, list := manyTypes()
	if len(list) < 2000 {
		t.Fatalf("only %d types; the test checks too little", len(list))
	}
	var ir strings.Builder
	ir.WriteString("@fmt = private constant [9 x i8] c\"%ld %ld\\0A\\00\"\n")
	ir.WriteString("declare i32 @printf(ptr, ...)\n")
	ir.WriteString("define i32 @main() {\nentry:\n")
	for _, typ := range list {
		ty := emit.LLVMType(table, typ)
		size := "ptrtoint (ptr getelementptr (" + ty + ", ptr null, i32 1) to i64)"
		align := "ptrtoint (ptr getelementptr ({ i8, " + ty + " }, ptr null, i32 0, i32 1) to i64)"
		ir.WriteString("  call i32 (ptr, ...) @printf(ptr @fmt, i64 " + size + ", i64 " + align + ")\n")
	}
	ir.WriteString("  ret i32 0\n}\n")
	out, stderr, status := runIR(t, clang, "-O0", ir.String())
	if status != 0 {
		t.Fatalf("the program ended with status %d: %s", status, stderr)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != len(list) {
		t.Fatalf("%d lines for %d types", len(lines), len(list))
	}
	wrong := 0
	for i, typ := range list {
		want := fmt.Sprintf("%d %d", table.Size(typ, emit.Layout()), table.Align(typ, emit.Layout()))
		if lines[i] != want && wrong < 10 {
			wrong++
			t.Errorf("%s, emitted as %s: LLVM says size and alignment are %s, the compiler computes %s", table.String(typ), emit.LLVMType(table, typ), lines[i], want)
		}
	}
}

// TestRoomIsLargeEnough checks, on every type of the large set, that the room of a
// result or a union holds each of its alternatives, by the compiler's own numbers.
func TestRoomIsLargeEnough(t *testing.T) {
	table, list := manyTypes()
	checked := 0
	for _, typ := range list {
		n := mir.Alternatives(table, typ)
		if n == 0 || table.Kind(typ) == types.KindOptional {
			continue
		}
		size, align := table.Payload(typ, emit.Layout())
		for alt := 0; alt < n; alt++ {
			holds := mir.Holds(table, typ, alt)
			if table.Size(holds, emit.Layout()) > size || table.Align(holds, emit.Layout()) > align || size%align != 0 {
				t.Errorf("%s: room of %d bytes aligned to %d for %s", table.String(typ), size, align, table.String(holds))
			}
			checked++
		}
	}
	if checked < 1000 {
		t.Errorf("only %d alternatives were checked", checked)
	}
}

const unionProgram = `package main

type Value interface {
	map[string]int | int8
}

func size(v Value) int {
	switch x := &v.(type) {
	case map[string]int:
		return len(x)
	case int8:
		return int(x)
	}
}

func main() {
	println(size(map[string]int{"a": 1}), size(int8(7)))
}
`

// TestProgramChecksItsRooms gives the emitter a wrong idea of the target, as a mistake
// in the rules for sizes would: pointers of four bytes, on a machine where they take
// eight. The room of the union is then too small for the map it may hold. The program
// must say so before it runs anything, and with the right idea it must simply run.
func TestProgramChecksItsRooms(t *testing.T) {
	clang := findClang(t)
	program, diags := build.Middle(source.New("rooms.cb", unionProgram))
	if len(diags) != 0 {
		t.Fatalf("%s", diags[0].Message)
	}
	for _, level := range []string{"-O0", "-O2"} {
		out, stderr, status := runIR(t, clang, level, emit.Emit(program, emit.Options{}))
		if status != 0 || out != "1 7\n" || stderr != "" {
			t.Errorf("%s: the program printed %q and ended with status %d", level, out, status)
		}
		wrong := emit.Emit(program, emit.WrongLayout(types.Layout{Pointer: 4}))
		if strings.Contains(wrong, "[1 x i64]") || !strings.Contains(wrong, "{ i8, [1 x i32] }") {
			t.Fatalf("the wrong layout did not make the room of the union too small")
		}
		_, stderr, status = runIR(t, clang, level, wrong)
		if status != 2 || !strings.HasPrefix(stderr, "fatal error: cb made a mistake: a value with alternatives has less room") {
			t.Errorf("%s: with a room that is too small the program ended with status %d and wrote %q", level, status, stderr)
		}
	}
}

// swapped returns the program of a source text with the targets of every switch on an
// alternative turned by one place: what lowering would produce if it took one
// alternative for another. The verifier is not asked.
func swapped(t *testing.T, text string) mir.Program {
	t.Helper()
	program, diags := build.Middle(source.New("swapped.cb", text))
	if len(diags) != 0 {
		t.Fatalf("%s", diags[0].Message)
	}
	turned := 0
	for fi := range program.Funcs {
		for bi := range program.Funcs[fi].Blocks {
			term := program.Funcs[fi].Blocks[bi].Term
			if term.Kind != mir.TermSwitch {
				continue
			}
			targets := []int32{}
			for i := range term.Targets {
				targets = append(targets, term.Targets[(i+1)%len(term.Targets)])
			}
			program.Funcs[fi].Blocks[bi].Term.Targets = targets
			turned++
		}
	}
	if turned == 0 {
		t.Fatal("the program has no switch on an alternative")
	}
	if len(mir.Verify(program)) == 0 {
		t.Fatal("the verifier accepts the program with its alternatives mixed up")
	}
	return program
}

// TestSecondCheckStopsAWrongAlternative mixes up the alternatives of a program, as a
// mistake in lowering would, and runs it. Reading a number as a string, or nothing as
// a value, would be a read through a pointer the program made up. The program must
// stop with a message at the use instead: memory safety does not rest on lowering
// alone, nor on the verifier.
func TestSecondCheckStopsAWrongAlternative(t *testing.T) {
	clang := findClang(t)
	cases := []struct {
		name string
		text string
	}{
		{"a number read as a string", "package main\n\ntype U interface {\n\tint | string\n}\n\nfunc show(u U) {\n\tswitch v := u.(type) {\n\tcase int:\n\t\tprintln(v)\n\tcase string:\n\t\tprintln(v)\n\t}\n}\n\nfunc main() {\n\tshow(5)\n}\n"},
		{"a string read as a number", "package main\n\ntype U interface {\n\tint | string\n}\n\nfunc show(u U) {\n\tswitch v := u.(type) {\n\tcase int:\n\t\tprintln(v)\n\tcase string:\n\t\tprintln(v)\n\t}\n}\n\nfunc main() {\n\tshow(\"text\")\n}\n"},
		{"nothing read as a slice", "package main\n\nfunc first(o []int?) int {\n\tif s := &o {\n\t\treturn s[0]\n\t}\n\treturn -1\n}\n\nfunc main() {\n\tprintln(first(none))\n}\n"},
		{"a value read as an error", "package main\n\ntype Failure struct {\n\twhy string\n}\n\nfunc parse(s string) int ! Failure {\n\tif s == \"\" {\n\t\treturn Failure{\"empty\"}\n\t}\n\treturn len(s)\n}\n\nfunc main() {\n\tn := parse(\"abc\") or {\n\t\tprintln(err.why)\n\t\t0\n\t}\n\tprintln(n)\n}\n"},
		{"an assertion to the wrong member", "package main\n\ntype U interface {\n\t[]int | int | bool\n}\n\nfunc main() {\n\tvar u U = 12345\n\ts := u.([]int) or { []int{} }\n\tprintln(len(s))\n}\n"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			for _, level := range []string{"-O0", "-O2"} {
				_, stderr, status := runIR(t, clang, level, emit.Emit(swapped(t, c.text), emit.Options{}))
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

// TestTagIsCheckedAtEveryUse looks at the IR of every run program: each address of
// what an alternative holds, in the code of the program, comes right after a
// comparison of the tag that leaves to the block of the second check.
func TestTagIsCheckedAtEveryUse(t *testing.T) {
	checked := 0
	for path, text := range programs(t) {
		program := lowered(t, path, text)
		// How many times the MIR goes through what an alternative holds.
		uses := 0
		count := func(place mir.Place) {
			for _, step := range place.Proj {
				if step.Kind == mir.ProjPayload {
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
				for _, arg := range b.Term.Args {
					count(arg.Value.Place)
				}
			}
		}
		if uses == 0 {
			continue
		}
		guards := strings.Count(own(emit.Emit(program, emit.Options{})), "= icmp eq i8 ")
		if guards < uses {
			t.Errorf("%s: %d uses of what an alternative holds, and %d comparisons of a tag", path, uses, guards)
		}
		checked += uses
	}
	if checked < 100 {
		t.Errorf("only %d uses of what an alternative holds in the run suite; the test checks too little", checked)
	}
}
