package tests

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// cOfLibrary has C files that define what the C library needs for itself where it becomes a part of the
// program, and the reason that cb gives. The numbers that a program prints go through `snprintf`.
var cOfLibrary = []struct{ name, text, why string }{
	{"vsnprintf", "int vsnprintf(char *to, unsigned long size, const char *form, __builtin_va_list list) { return 0; }\n", "the `snprintf` in it needs the `vsnprintf` of the library"},
	{"strnlen", "unsigned long strnlen(const char *text, unsigned long most) { return 0; }\n", "needs the `strnlen` of the library"},
	{"__year_to_secs", "long long __year_to_secs(long long year, int *leap) { return 0; }\n", "names that start with an underscore are those of the C library and of the compiler"},
}

// ofLibrary builds a program with each of the C files of cOfLibrary, and one with functions that no part
// of the C library asks for: a program may have those.
func ofLibrary(t *testing.T, bin string, flags ...string) {
	t.Helper()
	files, allowed := []struct{ name, text, why string }{}, ""
	if flags[0] == "--link=static" {
		// gcc's unwinder is a part of the program too, and takes its lock with this one.
		files = append(files, struct{ name, text, why string }{"pthread_once", "int pthread_once(int *once, void (*first)(void)) { return 0; }\n", "needs the `pthread_once` of the library"})
	} else {
		// A module has no goroutines yet, and wasi-libc none of these: a file that is ported brings them.
		allowed = "int madvise(void *at, unsigned long size, int advice) { return 0; }\nint sched_getaffinity(int pid, unsigned long size, void *set) { return -1; }\n"
	}
	build := func(c string) (string, bool) {
		dir := t.TempDir()
		for name, text := range map[string]string{"cb.mod": "module app\n\ncb 0.1\n", "main.cb": cMain, "a.c": c + cTwice} {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		args := append([]string{"build"}, flags...)
		cmd := exec.Command(bin, append(args, "-o", "none", ".")...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		return string(out), err == nil
	}
	for _, c := range append(files, cOfLibrary...) {
		out, ok := build(c.text)
		for _, part := range []string{"error[E1118]: the C file `a.c` defines `" + c.name + "`, which belongs to the system\n", "note: the C library becomes a part of the program here, ", c.why} {
			if ok || !strings.Contains(out, part) {
				t.Errorf("%s: got ok=%v and\n%s\nwithout\n%s", c.name, ok, out, part)
			}
		}
	}
	if out, ok := build("#include <stdio.h>\nlong getline(char **line, unsigned long *size, FILE *file) { return -1; }\nchar *strsep(char **text, const char *signs) { return 0; }\nint getopt;\n" + allowed); !ok || out != "" {
		t.Errorf("functions that the C library does not ask for: got ok=%v and\n%s", ok, out)
	}
}

// TestStaticCFiles holds the names of a static program to what the C library needs.
func TestStaticCFiles(t *testing.T) {
	whole(t)
	bin, _, _ := staticTools(t)
	ofLibrary(t, bin, "--link=static")
}

// TestWasiCFiles does so for a module of WebAssembly.
func TestWasiCFiles(t *testing.T) {
	whole(t)
	wasiTools(t)
	ofLibrary(t, os.Getenv("CB_BIN"), "--target=wasm32-wasip1")
}
