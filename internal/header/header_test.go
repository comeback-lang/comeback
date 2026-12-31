package header

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/toolchain"
)

var update = flag.Bool("update", false, "rewrite what the headers in testdata become")

// The targets that comeback has, as clang names them. `long` has 32 bits on the last one, and `char` has no
// sign on the second.
var triples = []string{"x86_64-unknown-linux-gnu", "aarch64-unknown-linux-gnu", "arm64-apple-macosx14.0", "wasm32-unknown-wasip1"}

// madeOf asks clang for the names of a header, as cb does. The header includes nothing, or what clang has
// itself.
func madeOf(t *testing.T, triple string, text string, written ...string) Made {
	t.Helper()
	return madeWith(t, triple, text, written, []string{})
}

// madeWith asks for the names that a program takes from a header, and for those that it gives functions of its own.
func madeWith(t *testing.T, triple string, text string, written []string, given []string) Made {
	t.Helper()
	a := askedOf(t, triple, text, written, given)
	return Write(a.names, a.ir, a.refused, a.scan, "cb_h1")
}

// answered is what clang said of a header, and clang itself, which runs beside it and returns what it writes to its
// output and to its error output.
type answered struct {
	names   []Name
	ir      string
	refused map[int]bool
	scan    Scan
	write   func(name string, text string)
	clang   func(args ...string) (string, string)
}

func askedOf(t *testing.T, triple string, text string, written []string, given []string) answered {
	t.Helper()
	found, diags := toolchain.FindClang()
	if len(diags) > 0 {
		t.Skip("no clang")
	}
	dir := t.TempDir()
	write := func(name string, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	clang := func(args ...string) (string, string) {
		cmd := exec.Command(found.Path, append([]string{"--target=" + triple, "-w", "-std=gnu17", "-ferror-limit=0", "-fno-caret-diagnostics", "-ffreestanding", "-nostdlibinc"}, args...)...)
		cmd.Dir = dir
		var out, said strings.Builder
		cmd.Stdout, cmd.Stderr = &out, &said
		cmd.Run()
		return out.String(), said.String()
	}
	write("h.h", text)
	write("a.c", "#include \"h.h\"\n")
	expanded, said := clang("-E", "-dD", "a.c")
	if said != "" {
		t.Fatalf("clang -E: %s", said)
	}
	scan := ReadText(expanded)
	names := Named(written, given, scan)
	if asking := Expand(`"h.h"`, names, scan); asking != "" {
		write("a.c", asking)
		out, said := clang("-E", "a.c")
		wrong := map[int]string{}
		for _, line := range strings.Split(said, "\n") {
			if parts := strings.SplitN(line, ":", 5); len(parts) == 5 && parts[0] == "a.c" && parts[3] == " error" {
				at, _ := strconv.Atoi(parts[1])
				wrong[at] += strings.TrimSpace(parts[4]) + "\n"
			}
		}
		found := scan.WithExpanded(names, out, wrong)
		scan = scan.WithExpanded(names, out, wrong).WithChanges("1 2 " + found.Changes())
		if scan.Changes() != found.Changes() {
			t.Errorf("kept as `%s`, and read as `%s`", found.Changes(), scan.Changes())
		}
	}
	refused := NotAsked(names, scan)
	ask := func(placed []string) string {
		t.Helper()
		write("a.c", Ask(`"h.h"`, names, placed, refused))
		_, said := clang("-fsyntax-only", "a.c")
		for _, line := range strings.Split(said, "\n") {
			parts := strings.SplitN(line, ":", 4)
			if len(parts) < 4 || !strings.HasPrefix(parts[3], " error") {
				continue
			}
			at, err := strconv.Atoi(parts[1])
			if err != nil || parts[0] != "a.c" || !Asks(names, placed, at) {
				t.Fatalf("clang refuses the header: %s", line)
			}
			if behind := lineOf(len(names), 0); at >= behind {
				t.Errorf("clang refuses `%s`: %s", placed[at-behind], line)
			}
			refused[at] = true
		}
		write("a.c", Ask(`"h.h"`, names, placed, refused))
		ir, said := clang("-g", "-S", "-emit-llvm", "-Xclang", "-disable-llvm-passes", "-o", "-", "a.c")
		if said != "" {
			t.Fatalf("clang -S: %s", said)
		}
		return ir
	}
	ir := ask([]string{})
	if placed := Placed(names, ir, refused, scan, "cb_h1"); len(placed) > 0 {
		ir = ask(placed)
	}
	return answered{names: names, ir: ir, refused: refused, scan: scan, write: write, clang: clang}
}

// declarations returns what a header becomes, the lines of the file but for the package clause, the imports
// and the empty ones.
func declarations(m Made) string {
	lines := ""
	for _, line := range strings.Split(m.Text("h", []Taken{}), "\n") {
		if line != "" && !strings.HasPrefix(line, "package ") && !strings.HasPrefix(line, "import ") {
			lines += line + "\n"
		}
	}
	return lines
}

// about writes all that is said of the names of a header, as the files in testdata have it.
func about(m Made) string {
	out := declarations(m)
	for _, line := range strings.Split(strings.TrimSuffix(m.C, "\n"), "\n") {
		if line != "" {
			out += "in C: " + line + "\n"
		}
	}
	for _, s := range m.Through {
		out += "called in C: " + s.Name + " is " + s.C + "\n"
	}
	for _, s := range m.Spelled {
		out += "written in C: " + s.Name + " is " + s.C + "\n"
	}
	for _, o := range m.Opaque {
		out += "opaque " + o.Name + ": " + o.Why + "\n"
	}
	for _, p := range m.Partial {
		out += "partial " + p.Name + ": " + p.Why + "\n"
	}
	for _, r := range m.Renamed {
		out += "renamed " + r.Name + ": " + r.To + "\n"
	}
	for _, l := range m.Layouts {
		out += fmt.Sprintf("layout %s: size %d, align %d", l.Name, l.Size, l.Align)
		for _, f := range l.Fields {
			out += fmt.Sprintf(", %s at %d", f.Name, f.At)
		}
		out += "\n"
	}
	for _, r := range m.Refused {
		out += "refused " + r.Name + ": " + r.Message + "\n\tlabel: " + r.Label + "\n"
		for _, note := range r.Notes {
			out += "\tnote: " + note + "\n"
		}
		for _, help := range r.Help {
			out += "\thelp: " + help + "\n"
		}
	}
	return out
}

// without returns the lines of a text that another one does not have.
func without(text string, other string, sign string) string {
	known := map[string]bool{}
	for _, line := range strings.Split(other, "\n") {
		known[line] = true
	}
	out := ""
	for _, line := range strings.Split(text, "\n") {
		if !known[line] {
			out += sign + line + "\n"
		}
	}
	return out
}

// TestHeaders reads the headers of testdata. The first line of each has the names that a program writes. What
// the header becomes stands beside it, whole for the first target, and for each other one the lines that it
// has not, behind a `-`, and those that it has instead, behind a `+`.
func TestHeaders(t *testing.T) {
	paths, err := filepath.Glob("testdata/*.h")
	if err != nil || len(paths) == 0 {
		t.Fatalf("no headers: %v", err)
	}
	for _, path := range paths {
		t.Run(filepath.Base(path), func(t *testing.T) {
			t.Parallel()
			text, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			head, _, _ := strings.Cut(string(text), "\n")
			written := strings.Fields(strings.TrimPrefix(head, "//"))
			first := about(madeOf(t, triples[0], string(text), written...))
			got := first
			for _, triple := range triples[1:] {
				other := about(madeOf(t, triple, string(text), written...))
				got += "\n" + triple + "\n" + without(first, other, "- ") + without(other, first, "+ ")
			}
			for _, name := range written {
				if !strings.Contains(got, name) && !strings.Contains(got, strings.TrimSuffix(name, "_")) {
					t.Errorf("nothing is said of `%s`", name)
				}
			}
			beside := strings.TrimSuffix(path, ".h") + ".txt"
			if *update {
				if err := os.WriteFile(beside, []byte(got), 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			want, err := os.ReadFile(beside)
			if err != nil {
				t.Fatal(err)
			}
			if got != string(want) {
				t.Errorf("without:\n%swith:\n%s", without(string(want), got, "- "), without(got, string(want), "+ "))
			}
		})
	}
}

// TestText: the package of a header names only the packages that it uses, and takes the types that a header
// before it has as well from there.
func TestText(t *testing.T) {
	m := madeOf(t, triples[0], "struct h1 { int n; }; typedef struct h1 h1; int use(h1 *a);\n#define WORD \"c.int\"\n", "h1", "use", "WORD")
	want := "package things\n\nimport \"c\"\n\nimport \"unsafe\"\n\nimport h1_ \"app/first.h\"\n\ntype struct_h1 = h1_.struct_h1\n\ntype h1 = struct_h1\n\nextern func use(a unsafe.Ptr[struct_h1]) c.int\n\nconst WORD = \"c.int\"\n"
	if got := m.Text("things", []Taken{{Path: "app/first.h", Types: []string{"struct_h1"}}, {Path: "app/second.h", Types: []string{}}}); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	only := madeOf(t, triples[0], "#define WORD \"c.int\"\n", "WORD")
	if got := only.Text("things", []Taken{}); got != "package things\n\nconst WORD = \"c.int\"\n" {
		t.Errorf("a constant alone: got\n%s", got)
	}
	// A header that has the names of the packages itself.
	own := madeOf(t, triples[0], "typedef int c; typedef void *unsafe; c use(unsafe p, char *q);\n", "c", "unsafe", "use")
	if got := declarations(own); strings.Contains(got, " c.") || strings.Contains(got, " unsafe.") || !strings.Contains(got, "type c = ") || !strings.Contains(got, "type unsafe = ") {
		t.Errorf("the names of the packages: got\n%s", got)
	}
}

// TestShared: two headers share a type when all that it names is the same in both.
func TestShared(t *testing.T) {
	const first = "struct in { int n; }; struct a { struct in *in; }; struct b { int n; }; struct opaque; struct c { struct opaque *p; }; struct loop { struct loop *next; struct in *in; };\n"
	names := []string{"struct_a", "struct_b", "struct_c", "struct_loop"}
	for _, c := range []struct{ text, want string }{
		{first, "struct_a struct_b struct_c struct_in struct_loop struct_opaque"},
		// `struct in` is another one, and so is what has a pointer to it.
		{strings.Replace(first, "struct in { int n; }", "struct in { long n; }", 1), "struct_b struct_c struct_opaque"},
		{strings.Replace(first, "struct b { int n; }", "struct b { int m; }", 1), "struct_a struct_c struct_in struct_loop struct_opaque"},
		// What was not known is known here.
		{strings.Replace(first, "struct opaque;", "struct opaque { int n; };", 1), "struct_a struct_b struct_in struct_loop"},
	} {
		got := Shared(madeOf(t, triples[0], first, names...), madeOf(t, triples[0], c.text, names...))
		sort.Strings(got)
		if strings.Join(got, " ") != c.want {
			t.Errorf("%s\ngot  %s\nwant %s", c.text, strings.Join(got, " "), c.want)
		}
	}
}
