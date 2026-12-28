package build

import (
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/mir"
)

// TestBytesOfIR holds what is said of each byte of a type: only that is compared where a struct lies in memory.
func TestBytesOfIR(t *testing.T) {
	kinds := map[string]string{
		"%struct.pair":   "{ i32, float }",
		"%struct.small":  "{ i8, i16, i8 }",
		"%struct.tight":  "<{ i8, i32, ptr }>",
		"%struct.rows":   "{ [2 x %struct.pair], double }",
		"%struct.any":    "{ i32, %union.any }",
		"%union.any":     "{ double }",
		"%struct.big":    "{ [65537 x i8] }",
		"%struct.large":  "{ [300 x i16] }",
		"%\"union.a b\"": "{ i64 }",
	}
	for kind, want := range map[string]string{
		"%struct.pair":   "iiiiffff",
		"%struct.small":  "?_ii?_",
		"%struct.tight":  "?iiiipppppppp",
		"%struct.rows":   "iiiiffffiiiiffffdddddddd",
		"%struct.any":    "iiii____????????",
		"%struct.big":    "",
		"%struct.large":  strings.Repeat("ii", 300),
		"%\"union.a b\"": "????????",
		"x86_fp80":       "????????????????",
	} {
		if got := irBytes(kind, kinds); got != want {
			t.Errorf("irBytes(%s) = %q, want %q", kind, got, want)
		}
	}
	kinds["%struct.lent"] = "{ ptr, i64, ptr }"
	if got := irBytes("%struct.lent", kinds); got != "ppppppppiiiiiiiipppppppp" {
		t.Errorf("with pointers of 64 bits: %q", got)
	}
	kinds[narrowPointers] = ""
	if got := irBytes("%struct.lent", kinds); got != "pppp____iiiiiiiipppp____" {
		t.Errorf("with pointers of 32 bits: %q", got)
	}
}

// TestOnlyRead leaves nothing of the headers in a file but what the functions of cb need, and gives the functions that
// these call their names.
func TestOnlyRead(t *testing.T) {
	const ir = `%struct.a = type { i32 }
$both = comdat any
module asm(target_features: "+cx8")
  ".globl x"
  "x:"
@seen = dso_local global i32 1, align 4
@text = private constant [2 x i8] c"a\00"
@llvm.used = appending global [1 x ptr] [ptr @seen], section "llvm.metadata"
@second = weak alias i32 (i32), ptr @helper

define dso_local i32 @helper(i32 noundef %0) #0 {
  call void @away(ptr @text)
  ret i32 %0
}
define internal i32 @"a name"(i32 noundef %0) #0 {
  ret i32 %0
}
declare void @away(ptr) #1
declare void @llvm.memcpy.p0.p0.i64(ptr, ptr, i64, i1) #2
declare i32 @"cb:helper"(i64) #1
declare i32 @"cb:helper.2"(i64) #1
define hidden i32 @cb_passes_1(ptr noundef %0) #0 {
  call void @llvm.memcpy.p0.p0.i64(ptr %0, ptr %0, i64 4, i1 false)
  %2 = call i32 @"cb:helper"(i64 0)
  ret i32 %2
}
define hidden i32 @cb_form_2(i64 %0) #0 {
  ret i32 0
}
attributes #0 = { noinline }
!llvm.linker.options = !{!1}
!llvm.ident = !{!0}
`
	given := strings.Replace(ir, "define hidden i32 @cb_form_2", "define available_externally i32 @cb_form_2", 1)
	if got, want := onlyRead(ir, "linux", false), strings.ReplaceAll(given, "@\"cb:", "@\""); got != want {
		t.Errorf("of the file that defines what the header holds:\n%s", got)
	}
	const reads = `%struct.a = type { i32 }

declare void @llvm.memcpy.p0.p0.i64(ptr, ptr, i64, i1) #2
declare i32 @"helper"(i64) #1
define hidden i32 @cb_passes_1(ptr noundef %0) #0 {
  call void @llvm.memcpy.p0.p0.i64(ptr %0, ptr %0, i64 4, i1 false)
  %2 = call i32 @"helper"(i64 0)
  ret i32 %2
}
define available_externally i32 @cb_form_2(i64 %0) #0 {
  ret i32 0
}
attributes #0 = { noinline }
!llvm.ident = !{!0}
`
	if got := onlyRead(ir, "linux", true); got != reads {
		t.Errorf("of a file that only reads the header:\n%s", got)
	}
	// On macOS a name for the linker begins with the byte 1, and has a sign in front.
	if got := onlyRead(strings.ReplaceAll(ir, "@\"cb:", "@\"\\01cb:_"), "darwin", true); got != strings.ReplaceAll(reads, "@\"helper", "@\"\\01_helper") {
		t.Errorf("on macOS:\n%s", got)
	}
}

func TestSameForm(t *testing.T) {
	for _, c := range []struct {
		one, other string
		same       bool
	}{
		{"(i32) -> i32", "(i32) -> i32", true},
		{"(i32) -> i32", "(i64) -> i32", false},
		{"(ptr byval(24:pppppppp))", "(ptr byval(24:pppppppp))", true},
		{"(ptr byval(24:pppppppp))", "(ptr byval(24:pppp????))", true},
		{"(ptr byval(24:pppppppp))", "(ptr byval(24:dddddddd))", false},
		{"(ptr byval(24:pppppppp))", "(ptr byval(32:pppppppp))", false},
		{"(ptr byval(24:pppppppp), i32)", "(ptr byval(24:pppppppp), i64)", false},
		{"(ptr sret(24:iiii), ptr byval(24:dddd))", "(ptr sret(24:iiii), ptr byval(24:dddd))", true},
		{"(ptr sret(24:iiii), ptr byval(24:dddd))", "(ptr sret(24:iiii), ptr byval(24:pppp))", false},
		{"(ptr sret(24:iiii), ptr byval(24:dddd))", "(ptr sret(24:iiii), ptr)", false},
		{"(ptr byval(32 align 16:iiii))", "(ptr byval(32 align 16:iiii))", true},
		{"(ptr byval(32 align 16:iiii))", "(ptr byval(32 align 8:iiii))", false},
	} {
		if got := sameForm(c.one, c.other); got != c.same {
			t.Errorf("sameForm(%q, %q) = %v, want %v", c.one, c.other, got, c.same)
		}
		if got := sameForm(c.other, c.one); got != c.same {
			t.Errorf("sameForm(%q, %q) = %v, want %v", c.other, c.one, got, c.same)
		}
	}
	for _, c := range []struct {
		one, other string
		same       bool
	}{
		// What C has a number in is more than room for the program, and C may have a few bits of a number.
		{"(ptr byval(24:iiiiiiiidddddddd))", "(ptr byval(24:iiii____dddddddd))", false},
		{"(ptr byval(24:iiii____dddddddd))", "(ptr byval(24:iiiiiiiidddddddd))", true},
		{"(ptr byval(24:?_______dddddddd))", "(ptr byval(24:iiii____dddddddd))", true},
		{"(ptr byval(24:????????dddddddd))", "(ptr byval(24:iiii____dddddddd))", true},
		{"(ptr byval(24:iiii____dddddddd))", "(ptr byval(24:iiii____dddddddd))", true},
	} {
		if got := sameForm(c.one, c.other); got != c.same {
			t.Errorf("sameForm(%q, %q) = %v, want %v", c.one, c.other, got, c.same)
		}
	}
	one, other := "(ptr sret(64 align 8:iiii), ptr byval(32 align 16:iiii)) -> i32", "(ptr sret(64 align 16:iiii), ptr byval(32 align 8:iiii)) -> i32"
	if want := "(ptr sret(64:iiii), ptr byval(32:iiii)) -> i32"; withoutPlaces(one) != want || withoutPlaces(other) != want {
		t.Errorf("without the places: %q and %q", withoutPlaces(one), withoutPlaces(other))
	}
}

// TestStructAtAnotherPlace says of a struct that has the same bytes on both sides where the difference lies.
func TestStructAtAnotherPlace(t *testing.T) {
	program := mir.Program{Packages: []mir.Package{{Name: "main"}}}
	p := pages{}
	const fields = "compare the fields of the struct and the other parameters with those in C, where a `long` is a `c.long`; or import the header that declares the function, and cb reads them there"
	for _, c := range []struct{ inC, form, want string }{
		{"(ptr byval(24 align 8:iiii), ptr byval(48 align 16:iiii)) -> i64", "(ptr byval(24 align 8:iiii), ptr byval(48 align 8:iiii)) -> i64", "write a function of C that takes the address of the struct, copies it and calls this one, and declare that"},
		{"(ptr byval(24 align 8:iiii), ptr byval(48 align 16:iiii)) -> i64", "(ptr byval(24 align 8:iiii), ptr byval(40 align 8:iiii)) -> i64", fields},
		{"(ptr sret(48 align 16:iiii), ptr byval(24 align 8:iiii))", "(ptr sret(48 align 8:iiii), ptr byval(24 align 8:iiii))", "write a function of C that is given an address, calls this one and copies the result there, and declare that"},
		{"(ptr sret(24 align 8:iiii), i64)", "(ptr sret(24 align 4:iiii), i64)", fields}, // six of `c.int` for three of `long`
		{"(ptr byval(24 align 8:iiii))", "(ptr byval(24 align 4:iiii))", fields},
	} {
		if d := p.differs(program, mir.CFile{}, cSymbol{name: "second", form: c.inC}, c.form, mir.Func{}, true); d.Help[0] != c.want {
			t.Errorf("%s: the help is %q", c.form, d.Help[0])
		}
	}
}

// TestWithoutMacros puts what cb writes behind a header out of the reach of the macros that it leaves behind.
func TestWithoutMacros(t *testing.T) {
	got := withoutMacros("lib_call", "double cb_passes_1(void *cb_p1) { return (lib_call)(cb_p1, 8); }\n")
	for _, word := range []string{"double", "cb_passes_1", "void", "cb_p1", "return"} {
		before, at, behind := strings.Index(got, "#undef "+word+"\n"), strings.Index(got, "double cb_passes_1("), strings.Index(got, "#pragma pop_macro(\""+word+"\")\n")
		if push := strings.Index(got, "#pragma push_macro(\""+word+"\")\n"); push < 0 || push > before || before > at || at > behind {
			t.Errorf("`%s` is not kept from a macro of its name:\n%s", word, got)
		}
	}
	if strings.Contains(got, "#undef lib_call") || strings.Contains(got, "#undef 8") {
		t.Errorf("the function of the header is one that a macro may stand for, and a number is no name:\n%s", got)
	}
}
