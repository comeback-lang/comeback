package build

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/host"
	"github.com/comeback-lang/comeback/internal/toolchain"
)

// objectOf has clang make an object file for a target.
func objectOf(t *testing.T, triple string, ir string) string {
	t.Helper()
	clang, diags := toolchain.FindClang()
	if len(diags) > 0 {
		t.Skip("no clang")
	}
	base := filepath.Join(t.TempDir(), "a")
	if err := os.WriteFile(base+".ll", []byte(ir), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := host.Run(clang.Path, []string{"--target=" + triple, "-Wno-override-module", "-c", "-o", base + ".o", base + ".ll"})
	if err != nil || out.Code != 0 {
		t.Fatalf("clang: %v\n%s", err, out.Stderr)
	}
	text, err := os.ReadFile(base + ".o")
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

// TestNamesOf reads the object files of every system that comeback has.
func TestNamesOf(t *testing.T) {
	ir := `@shown = global i32 3
@away = external global i32
@own = internal global i32 4
@kept = internal global ptr null
define i32 @f(double %0) {
  %2 = load i32, ptr @away
  %3 = call i32 @g(i32 %2)
  %4 = load volatile i32, ptr @own
  %5 = call double @llvm.exp2.f64(double %0)
  %6 = fptosi double %5 to i32
  %7 = call i32 @h(i32 %6)
  store volatile ptr @perhaps, ptr @kept
  ret i32 %7
}
define internal i32 @h(i32 %0) noinline {
  ret i32 %0
}
define weak i32 @w() {
  ret i32 1
}
declare i32 @g(i32)
declare extern_weak void @perhaps()
declare double @llvm.exp2.f64(double)
`
	for _, triple := range []string{"x86_64-unknown-linux-gnu", "aarch64-unknown-linux-gnu", "arm64-apple-macosx14.0.0", "wasm32-wasip1"} {
		object := objectOf(t, triple, ir)
		got := namesOf(object)
		sort.Slice(got.defines, func(i, j int) bool { return got.defines[i].name < got.defines[j].name })
		asks := []string{}
		for _, name := range got.asks {
			// Every module has these three from the linker.
			if name != "__linear_memory" && name != "__stack_pointer" && name != "__indirect_function_table" {
				asks = append(asks, name)
			}
		}
		sort.Strings(asks)
		if want := []defined{{"f", false}, {"shown", false}, {"w", true}}; !reflect.DeepEqual(got.defines, want) {
			t.Errorf("%s defines %+v, want %+v", triple, got.defines, want)
		}
		if want := []string{"away", "exp2", "g"}; !reflect.DeepEqual(asks, want) {
			t.Errorf("%s asks for %q, want %q", triple, asks, want)
		}
		if want := []string{"perhaps"}; !reflect.DeepEqual(got.may, want) {
			t.Errorf("%s may ask for %q, want %q", triple, got.may, want)
		}
		// An object that is cut, or in which a byte is another one, is read to an end.
		for at := 0; at < len(object); at += 7 {
			namesOf(object[:at])
			namesOf(object[:at] + "\xff" + object[at+1:])
		}
	}
	for _, text := range []string{"", "BC\xc0\xde", "\x7fELF\x01\x01", "\x00asm"} {
		if got := namesOf(text); len(got.defines)+len(got.asks) > 0 {
			t.Errorf("%q: got %+v", text, got)
		}
	}
}

// TestReachedFrom follows what the linker takes out of an archive: a part for each name that is asked for,
// and then the parts that this one asks for.
func TestReachedFrom(t *testing.T) {
	part := func(ir string) string { return objectOf(t, "x86_64-unknown-linux-gnu", ir) }
	members := []string{
		part("define void @print() {\n call void @format()\n ret void\n}\ndefine void @__print() {\n ret void\n}\ndefine weak void @print_unlocked() {\n ret void\n}\ndefine weak void @__hook() {\n ret void\n}\ndeclare void @format()\n"),
		part("@digits = global i32 3\ndefine void @format() {\n call void @length()\n ret void\n}\n@perhaps = global ptr @__other\ndeclare void @length()\ndeclare extern_weak void @__other()\n"),
		part("define void @length() {\n ret void\n}\n"),
		part("define void @__other() {\n call void @far()\n ret void\n}\ndeclare void @far()\n"),
	}
	head := func(name string, size int) string {
		return fmt.Sprintf("%-16s%-12d%-6d%-6d%-8s%-10d`\n", name, 0, 0, 0, "0", size)
	}
	archive := "!<arch>\n" + head("/", 5) + "abcde\n" + head("//", 4) + "abcd"
	for i, name := range []string{"print.o/", "/0", "length.o/", "other.o/"} {
		archive += head(name, len(members[i])) + members[i] + strings.Repeat("\n", len(members[i])%2)
	}
	if got := membersOf(archive); !reflect.DeepEqual(got, members) {
		t.Errorf("got %d members, want %d", len(got), len(members))
	}
	want := map[string]reached{"print": {by: "print"}, "__print": {by: "print"}, "__hook": {by: "print"}, "format": {"print", true}, "length": {"format", true}, "digits": {by: "format"}, "perhaps": {by: "format"}, "__other": {"format", true}}
	if got := reachedFrom(archive, []string{"nothing", "print"}, map[string]bool{}); !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
	// Where the program has a `format` of its own, that of the library is not taken.
	want = map[string]reached{"print": {by: "print"}, "__print": {by: "print"}, "__hook": {by: "print"}, "format": {"print", true}}
	if got := reachedFrom(archive, []string{"print"}, map[string]bool{"format": true}); !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
	for name, want := range map[string]bool{"__other": true, "far": false, "nothing": false} {
		if got := inArchive(archive, name); got != want {
			t.Errorf("%s in the archive: got %v", name, got)
		}
	}
	for _, text := range []string{"", "!<arch>\n", "!<arch>\n" + head("a.o/", 400) + "abc", "!<arch>\n" + head("a.o/", 0)[:40]} {
		if got := membersOf(text); len(got) > 0 {
			t.Errorf("%q: got %q", text, got)
		}
	}
}
