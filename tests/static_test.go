package tests

import (
	"debug/elf"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/toolchain"
	"github.com/comeback-lang/comeback/tests/golden"
)

// staticTools returns cb, and what static programs are linked with. Without CB_STATIC the tests are
// skipped, and so they are on a machine without musl, unless CB_STATIC is `required`, as in CI, where
// a part that is missing must fail the job rather than pass it by skipping.
func staticTools(t *testing.T) (string, toolchain.Clang, toolchain.Musl) {
	t.Helper()
	mode := os.Getenv("CB_STATIC")
	if mode == "" {
		t.Skip("the suite of static programs is off; run `just static`")
	}
	if runtime.GOOS != "linux" {
		t.Skip("only a program for Linux holds its C library")
	}
	bin := os.Getenv("CB_BIN")
	if bin == "" {
		t.Fatal("CB_STATIC is set but CB_BIN is not")
	}
	clang, diags := toolchain.FindClang()
	if len(diags) > 0 {
		t.Fatal(diags[0].Message)
	}
	musl, diags := toolchain.FindMusl(clang, runtime.GOARCH)
	if len(diags) > 0 {
		why := diags[0].Message + "; see `cb explain E0311`"
		if mode == "required" {
			t.Fatal(why)
		}
		t.Skip(why)
	}
	return bin, clang, musl
}

// TestStatic builds every run case as a static program, without and with -O: with another C library it
// must give the output, the standard error and the exit status that it gives with the one of the
// machine. Use `just static`.
func TestStatic(t *testing.T) {
	bin, _, _ := staticTools(t)
	shard := part(t)
	cases, err := golden.Discover("run")
	if err != nil {
		t.Fatal(err)
	}
	cases = inPart(shard, cases)
	run := runner(bin)
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			for _, problem := range golden.CheckRunWith(c, run, []string{"--link=static"}) {
				t.Error(problem)
			}
			for _, problem := range golden.CheckRunWith(c, run, []string{"-O", "--link=static"}) {
				t.Error("with -O: " + problem)
			}
		})
	}
	fmt.Printf("static%s: %d run cases\n", ofPart(shard), len(cases))
}

// staticFiles is a program with a library of its own, and one that calls what its library lacks.
var staticFiles = map[string]string{
	"cb.mod": "module app\n\ncb 0.1\n",
	"main.cb": `package main

//cb:link cbseven m
import "c"

extern func seven() c.int
extern func cos(x c.double) c.double

func main() {
	unsafe {
		println(int(seven()), float64(cos(0)))
	}
}
`,
	"c/seven.c": "int seven(void) { return 7; }\n",
	// glibc has this function for files of any size, and musl does not.
	"c/glibc.c": "int fcntl64(int file, int what, ...);\nint seven(void) { return fcntl64(0, 1); }\n",
}

// TestStaticPrograms looks at what a static program is, one file that asks for no other, and at what cb
// says about a library that cannot be put into one.
func TestStaticPrograms(t *testing.T) {
	whole(t)
	bin, clang, musl := staticTools(t)
	dir := t.TempDir()
	folder := func(name string) string {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(path, 0o755); err != nil {
			t.Fatal(err)
		}
		return path
	}
	folder("c")
	for name, text := range staticFiles {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	command := func(name string, args ...string) {
		cmd := exec.Command(name, args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s %s: %v\n%s", name, strings.Join(args, " "), err, out)
		}
	}
	cb := func(args ...string) (string, bool) {
		cmd := exec.Command(bin, args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		return string(out), err == nil
	}
	refused := func(t *testing.T, folder string, parts ...string) {
		t.Helper()
		out, ok := cb("build", "--link=static", "--c-lib="+folder, "-o", "none", ".")
		for _, part := range parts {
			if ok || !strings.Contains(out, part) {
				t.Errorf("got ok=%v and\n%s\nwithout\n%s", ok, out, part)
			}
		}
	}
	good, glibc, shared := folder("good"), folder("glibc"), folder("shared")
	target := []string{}
	if !musl.Own {
		target = append(target, "--target="+musl.Triple)
	}
	command(clang.Path, append(target, "-c", "-o", "seven.o", "c/seven.c")...)
	command("ar", "rcs", filepath.Join(good, "libcbseven.a"), "seven.o")
	command(clang.Path, append(target, "-c", "-o", "glibc.o", "c/glibc.c")...)
	command("ar", "rcs", filepath.Join(glibc, "libcbseven.a"), "glibc.o")
	command(clang.Path, "-shared", "-fPIC", "-o", filepath.Join(shared, "libcbseven.so"), "c/seven.c")

	t.Run("one file", func(t *testing.T) {
		program := filepath.Join(dir, "program")
		if out, ok := cb("build", "--link=static", "--c-lib="+good, "-o", program, "."); !ok {
			t.Fatalf("the build failed:\n%s", out)
		}
		if out, err := exec.Command(program).CombinedOutput(); err != nil || string(out) != "7 1\n" {
			t.Errorf("got %v and %q", err, out)
		}
		file, err := elf.Open(program)
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		if file.Type != elf.ET_DYN {
			t.Errorf("the program is %v: it lies at the same address in every run", file.Type)
		}
		for _, p := range file.Progs {
			if p.Type == elf.PT_INTERP {
				t.Error("the program names one that loads it")
			}
		}
		if libraries, err := file.ImportedLibraries(); err != nil || len(libraries) > 0 {
			t.Errorf("the program asks for %v (%v)", libraries, err)
		}
	})
	t.Run("a library that only programs load", func(t *testing.T) {
		if musl.Own {
			t.Skip("the linker looks for the libraries where musl is that of the machine")
		}
		refused(t, shared,
			"error[E0310]: the library `cbseven` was not found for a static program\n",
			"^^^^^^^ no folder has a `libcbseven.a`, which a static program holds as a part of itself\n",
			"note: `"+filepath.Join(shared, "libcbseven.so")+"` is a shared library: it stays a file of its own, which the program would look for when it runs\n",
			"help: put the source of the library into the folder of a package: cb compiles its `.c` files for musl, as the rest of the program\n",
		)
	})
	t.Run("a header of the machine", func(t *testing.T) {
		if musl.Own {
			t.Skip("the headers of the machine are those of musl")
		}
		own := folder("header")
		for name, text := range map[string]string{
			"cb.mod": "module app\n\ncb 0.1\n", "main.cb": cMain,
			"a.c": "#include <gnu/libc-version.h>\nint twice(int n) { return 2 * n; }\n",
		} {
			if err := os.WriteFile(filepath.Join(own, name), []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		out, ok := cb("build", "--link=static", "-o", "none", own)
		for _, part := range []string{
			"error[E1115]: the header `gnu/libc-version.h` was not found\n",
			"note: a static program is compiled with the headers of musl, and the others that this machine has belong to its glibc\n",
			"help: where the header belongs to a library, put the source of the library, with its headers, into the folder of the package\n",
		} {
			if ok || !strings.Contains(out, part) {
				t.Errorf("got ok=%v and\n%s\nwithout\n%s", ok, out, part)
			}
		}
	})
	t.Run("one command", func(t *testing.T) {
		out, ok := cb("build", "--link=static", "--c-lib="+good, "--manifest", "command.txt", ".")
		if part := "note: a static program is linked with a second file that cb makes, and with files that cb looks for on this machine\n"; ok || !strings.Contains(out, part) {
			t.Errorf("got ok=%v and\n%s\nwithout\n%s", ok, out, part)
		}
	})
	t.Run("a library for glibc", func(t *testing.T) {
		refused(t, glibc,
			"error[E0312]: the library `cbseven` calls `fcntl64`, which the linker does not find\n",
			"3 | //cb:link cbseven m\n  |           ^^^^^^^ this library needs a function that nothing in the program has\n",
			"note: a static program is linked with musl, and a library that was built for glibc asks for functions that only glibc has\n",
			"help: or build the library for musl, as with `CC=musl-gcc`, or put its source into the folder of a package\n",
		)
	})
}
