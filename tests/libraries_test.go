package tests

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/toolchain"
)

// libraryFiles is a program of two packages, each with a library of C that it names. The library of
// `main` calls the one of `words`, so a linker that reads archives once finds everything only when
// the library of the importer stands first.
var libraryFiles = map[string]string{
	"cb.mod": "module app\ncb 0.1\n",
	"main.cb": `package main

import (
	"app/words"
	//cb:link cbouter m
	"c"
)

extern func outer_count(n c.int) c.int

func main() {
	unsafe {
		println(int(outer_count(3)), words.Count(4))
	}
}
`,
	"words/words.cb": `package words

//cb:link cbinner
import "c"

//cb:symbol inner_count
extern func count(n c.int) c.int

func Count(n int) int {
	unsafe {
		return int(count(c.int(n)))
	}
}
`,
	"c/outer.c": "int inner_count(int n);\nint outer_count(int n) { return 100 + inner_count(n); }\n",
	"c/inner.c": "int inner_count(int n) { return 10 * n; }\n",
}

// TestLibraries builds programs with libraries of C that lie in a folder of their own, as archives
// and as shared libraries, and checks what cb says when a library or a function is not found.
func TestLibraries(t *testing.T) {
	if os.Getenv("CB_GOLDEN") == "" {
		t.Skip("set CB_GOLDEN=1 and CB_BIN to run the test of the libraries of C")
	}
	bin := os.Getenv("CB_BIN")
	clang, diags := toolchain.FindClang()
	if len(diags) > 0 {
		t.Fatal(diags[0].Message)
	}
	dir := t.TempDir()
	for name, text := range libraryFiles {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	command := func(name string, args ...string) string {
		cmd := exec.Command(name, args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s %s: %v\n%s", name, strings.Join(args, " "), err, out)
		}
		return string(out)
	}
	folder := func(name string) string {
		path := filepath.Join(dir, name)
		if err := os.Mkdir(path, 0o755); err != nil {
			t.Fatal(err)
		}
		return path
	}
	cb := func(args ...string) (string, bool) {
		cmd := exec.Command(bin, args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		return string(out), err == nil
	}
	const want = "130 40\n"
	archives, shared, half := folder("archives"), folder("shared"), folder("half")

	t.Run("archives", func(t *testing.T) {
		for _, name := range []string{"outer", "inner"} {
			command(clang.Path, "-c", "-o", name+".o", "c/"+name+".c")
			command("ar", "rcs", filepath.Join(archives, "libcb"+name+".a"), name+".o")
		}
		if out, ok := cb("run", "--c-lib="+archives, "."); !ok || out != want {
			t.Errorf("got ok=%v and %q, want %q", ok, out, want)
		}
	})
	t.Run("shared libraries", func(t *testing.T) {
		ending := ".so"
		if runtime.GOOS == "darwin" {
			ending = ".dylib"
		}
		for _, name := range []string{"inner", "outer"} {
			path := filepath.Join(shared, "libcb"+name+ending)
			args := []string{"-shared", "-fPIC", "-o", path, "c/" + name + ".c"}
			if runtime.GOOS == "darwin" {
				args = append(args, "-Wl,-install_name,"+path)
			}
			if name == "outer" {
				args = append(args, "-L"+shared, "-lcbinner")
			}
			command(clang.Path, args...)
		}
		program := filepath.Join(dir, "program")
		if out, ok := cb("build", "--c-lib="+shared, "-o", program, "."); !ok {
			t.Fatalf("the build failed:\n%s", out)
		}
		cmd := exec.Command(program)
		cmd.Env = append(os.Environ(), "LD_LIBRARY_PATH="+shared)
		if out, err := cmd.CombinedOutput(); err != nil || string(out) != want {
			t.Errorf("got %v and %q, want %q", err, out, want)
		}
	})
	t.Run("a static program on macOS", func(t *testing.T) {
		if runtime.GOOS != "darwin" {
			t.Skip("static programs on Linux have a suite of their own; run `just static`")
		}
		program := filepath.Join(dir, "static")
		if out, ok := cb("build", "--link=static", "--c-lib="+archives, "-o", program, "."); !ok {
			t.Fatalf("the build failed:\n%s", out)
		}
		if out, err := exec.Command(program).CombinedOutput(); err != nil || string(out) != want {
			t.Errorf("got %v and %q, want %q", err, out, want)
		}
		out, ok := cb("build", "--link=static", "--c-lib="+shared, "-o", "none", ".")
		for _, part := range []string{
			"error[E0310]: the library `cbouter` was not found for a static program\n",
			"note: `" + filepath.Join(shared, "libcbouter.dylib") + "` is a shared library: it stays a file of its own, which the program would look for when it runs\n",
			"help: or build without `--link=static`\n",
		} {
			if ok || !strings.Contains(out, part) {
				t.Errorf("got ok=%v and\n%s\nwithout\n%s", ok, out, part)
			}
		}
	})
	t.Run("a library that is not there", func(t *testing.T) {
		out, ok := cb("build", "-o", "none", ".")
		for _, part := range []string{
			"error[E0310]: the library `cbouter` was not found\n",
			"5 |     //cb:link cbouter m\n  |               ^^^^^^^ the linker finds no library of this name\n",
			"help: install the files for building with it: Debian and Ubuntu usually pack them as `libcbouter-dev`, and Fedora as `cbouter-devel`\n",
			"help: where the library lies in a folder of its own, name the folder: `cb build --c-lib=FOLDER`\n",
		} {
			// A linker may stop at the first library, and need not name the second.
			if ok || !strings.Contains(out, part) {
				t.Errorf("got ok=%v and\n%s\nwithout\n%s", ok, out, part)
			}
		}
	})
	t.Run("a library that only runs", func(t *testing.T) {
		if runtime.GOOS != "linux" {
			t.Skip("only Linux gives a library of another version another file")
		}
		for _, name := range []string{"libcbinner.so.4", "libcbouter.so.4.1"} {
			if err := os.WriteFile(filepath.Join(half, name), []byte{}, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		out, ok := cb("build", "-o", "none", "--c-lib="+half, ".")
		for _, part := range []string{
			"^^^^^^^ the library is there for running programs, and not for building them\n",
			"note: a program that is built needs `libcbouter.so`, and this machine has only `" + filepath.Join(half, "libcbouter.so.4.1") + "`, which programs load when they run: systems pack the files for building apart\n",
		} {
			if ok || !strings.Contains(out, part) {
				t.Errorf("got ok=%v and\n%s\nwithout\n%s", ok, out, part)
			}
		}
	})
	t.Run("a function that no library has", func(t *testing.T) {
		path := filepath.Join(dir, "missing.cb")
		if err := os.WriteFile(path, []byte("package main\n\n//cb:link cbinner\nimport \"c\"\n\n//cb:symbol inner_sum\nextern func sum() c.int\n\nfunc main() {\n\tunsafe {\n\t\tprintln(int(sum()))\n\t}\n}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		out, ok := cb("build", "-o", "none", "--c-lib="+archives, "missing.cb")
		for _, part := range []string{
			"error[E0308]: the linker found no function `inner_sum` in the C library or in `cbinner`\n",
			"and the program is linked with the C library of this machine and with `cbinner`\n",
		} {
			if ok || !strings.Contains(out, part) {
				t.Errorf("got ok=%v and\n%s\nwithout\n%s", ok, out, part)
			}
		}
	})
	t.Run("a function of a library that another one brings", func(t *testing.T) {
		if runtime.GOOS != "linux" {
			t.Skip("the linker of macOS finds such a function nowhere")
		}
		path := filepath.Join(dir, "brought.cb")
		if err := os.WriteFile(path, []byte("package main\n\n//cb:link cbouter\nimport \"c\"\n\nextern func outer_count(n c.int) c.int\nextern func inner_count(n c.int) c.int\n\nfunc main() {\n\tunsafe {\n\t\tprintln(int(outer_count(3)), int(inner_count(3)))\n\t}\n}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(bin, "build", "-o", "none", "--c-lib="+shared, "brought.cb")
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "LD_LIBRARY_PATH="+shared)
		out, err := cmd.CombinedOutput()
		for _, part := range []string{
			"error[E0308]: `inner_count` is a function of the library `cbinner`, which the program does not name\n  at brought.cb:7:1\n",
			"note: a library that the program names brings `libcbinner.so` along for its own calls. A program names every library whose functions it calls itself\n",
			"help: name the library too: `//cb:link cbouter cbinner`\n",
		} {
			if err == nil || !strings.Contains(string(out), part) {
				t.Errorf("got %v and\n%s\nwithout\n%s", err, out, part)
			}
		}
	})
	t.Run("a library that asks for another one", func(t *testing.T) {
		path := filepath.Join(dir, "lonely.cb")
		if err := os.WriteFile(path, []byte("package main\n\n//cb:link cbouter\nimport \"c\"\n\nextern func outer_count(n c.int) c.int\n\nfunc main() {\n\tunsafe {\n\t\tprintln(int(outer_count(3)))\n\t}\n}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		out, ok := cb("build", "-o", "none", "--c-lib="+archives, "lonely.cb")
		for _, part := range []string{
			"error[E0312]: the library `cbouter` calls `inner_count`, which the linker does not find\n",
			"help: where another library has it, name that one behind this one: `//cb:link cbouter OTHER`\n",
		} {
			if ok || !strings.Contains(out, part) {
				t.Errorf("got ok=%v and\n%s\nwithout\n%s", ok, out, part)
			}
		}
	})
	t.Run("a function that the library warns of", func(t *testing.T) {
		if runtime.GOOS != "linux" {
			t.Skip("only a library for Linux has words for the linker")
		}
		for name, text := range map[string]string{
			"old.cb":  "package main\n\n//cb:link cbold\nimport \"c\"\n\nextern func old_count(n c.int) c.int\nextern func new_count(n c.int) c.int\n\nfunc main() {\n\tunsafe {\n\t\tprintln(int(old_count(3)), int(old_count(4)), int(new_count(1)))\n\t}\n}\n",
			"c/old.c": "static const char said[] __attribute__((used, section(\".gnu.warning.old_count\"))) = \"the use of `old_count' is dangerous, better use `new_count'\";\nint old_count(int n) { return n; }\nint new_count(int n) { return n; }\n",
		} {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		command(clang.Path, "-c", "-o", "old.o", "c/old.c")
		command("ar", "rcs", filepath.Join(archives, "libcbold.a"), "old.o")
		// The program is built and runs, and the warning stands before what it writes.
		out, ok := cb("run", "--c-lib="+archives, "old.cb")
		const want = "warning[W0301]: the linker warns of the C function `old_count`\n" +
			"  at old.cb:6:1\n  |\n6 | extern func old_count(n c.int) c.int\n  | ^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^ declared here, and called by the program\n  |\n" +
			"note: the linker said: the use of `old_count' is dangerous, better use `new_count'\n" +
			"note: the program was built. The words come from the library that has the function, and cb cannot tell whether the program calls it in a way that is safe\n" +
			"\ncb: found 1 warning; run `cb explain W0301` to read more about it\n3 4 1\n"
		if !ok || out != want {
			t.Errorf("got ok=%v and\n%s\nwant\n%s", ok, out, want)
		}
	})
}
