package tests

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/target"
	"github.com/comeback-lang/comeback/internal/toolchain"
	"github.com/comeback-lang/comeback/internal/types"
)

// cNames says how C writes each type of package `c`. `ssize_t` is no type of the
// language C; it is checked as the signed type of the width of `size_t` that the
// compiler has built in, which is what every C library cb links with defines it as.
var cNames = map[string]string{
	"char": "char", "schar": "signed char", "uchar": "unsigned char",
	"short": "short", "ushort": "unsigned short",
	"int": "int", "uint": "unsigned int",
	"long": "long", "ulong": "unsigned long",
	"longlong": "long long", "ulonglong": "unsigned long long",
	"size_t": "__SIZE_TYPE__", "ssize_t": "__PTRDIFF_TYPE__",
	"intptr_t": "__INTPTR_TYPE__", "uintptr_t": "__UINTPTR_TYPE__", "ptrdiff_t": "__PTRDIFF_TYPE__",
	"float": "float", "double": "double",
}

// TestCTypesAgreeWithClang asks the C compiler itself. For each target it writes one
// assertion of C for the width of every type of package `c`, and one for its sign, and
// has clang check them for that target: the widths cb gives the types are then the
// widths the C code it calls was compiled with. An `extern` declaration is a claim
// about C that nothing checks at the call, so a width that is wrong here is a call
// that passes other bytes than the function reads.
//
// It also asks clang how a small integer goes to a function and comes back: with a
// mark of how it is widened on most targets, and with none on Linux for arm64. cb
// writes the same for an `extern` function (target.Target.CWidens).
//
// The test is part of the golden suite, which needs clang anyway. clang checks the
// assertions without making code, and writes the calls as IR, so it needs no library
// of the target.
func TestCTypesAgreeWithClang(t *testing.T) {
	whole(t)
	if os.Getenv("CB_GOLDEN") == "" {
		t.Skip("the golden suite is off; run `just golden`")
	}
	clang, diags := toolchain.FindClang()
	if len(diags) != 0 {
		t.Fatalf("the golden suite needs clang: %s", diags[0].Message)
	}
	wide := types.Layout{Pointer: 8, Max: types.MaxSize}
	targets := []struct {
		triple string
		on     target.Target
	}{
		{"x86_64-unknown-linux-gnu", target.Target{Layout: wide, System: "linux", Processor: "amd64"}},
		{"aarch64-unknown-linux-gnu", target.Target{Layout: wide, System: "linux", Processor: "arm64"}},
		{"arm64-apple-macosx", target.Target{Layout: wide, System: "darwin", Processor: "arm64"}},
		{"x86_64-apple-macosx", target.Target{Layout: wide, System: "darwin", Processor: "amd64"}},
		{"wasm32-wasip1", target.Wasm32},
	}
	dir := t.TempDir()
	for _, tc := range targets {
		var b strings.Builder
		for _, ct := range tc.on.CTypes() {
			name, ok := cNames[ct.Name]
			if !ok {
				t.Errorf("c.%s is a type this test does not know: say how C writes it", ct.Name)
				continue
			}
			b.WriteString("_Static_assert(sizeof(" + name + ") * 8 == " + strconv.Itoa(ct.Bits) + ", \"the width of c." + ct.Name + "\");\n")
			if !ct.Float {
				signed := "0"
				if ct.Signed {
					signed = "1"
				}
				b.WriteString("_Static_assert(((" + name + ")-1 < 0) == " + signed + ", \"the sign of c." + ct.Name + "\");\n")
			}
		}
		b.WriteString("_Static_assert(sizeof(void *) * 8 == " + strconv.FormatInt(tc.on.Layout.Pointer*8, 10) + ", \"the width of a pointer\");\n")
		path := filepath.Join(dir, tc.triple+".c")
		if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
			t.Fatal(err)
		}
		out, err := exec.Command(clang.Path, "--target="+tc.triple, "-fsyntax-only", path).CombinedOutput()
		if err != nil {
			t.Errorf("%s: clang does not agree with the types of package `c`:\n%s", tc.triple, out)
		}

		// How a small integer is passed: clang writes the call of C, and its marks
		// are the ones cb must write for an `extern` function on that target.
		calls := filepath.Join(dir, tc.triple+".calls.c")
		text := "signed char cb_s8(signed char a);\nunsigned short cb_u16(unsigned short a);\nint cb_use(void) { return cb_s8(1) + cb_u16(2); }\n"
		if err := os.WriteFile(calls, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		ir, err := exec.Command(clang.Path, "--target="+tc.triple, "-O1", "-S", "-emit-llvm", "-o", "-", calls).CombinedOutput()
		if err != nil {
			t.Errorf("%s: clang did not compile the calls:\n%s", tc.triple, ir)
			continue
		}
		for _, mark := range []string{"signext i8 @cb_s8(i8 noundef signext", "zeroext i16 @cb_u16(i16 noundef zeroext"} {
			if marked := strings.Contains(string(ir), mark); marked != tc.on.CWidens() {
				t.Errorf("%s: clang writes %q: %v, and cb takes the target to widen small integers: %v", tc.triple, mark, marked, tc.on.CWidens())
			}
		}
	}
}
