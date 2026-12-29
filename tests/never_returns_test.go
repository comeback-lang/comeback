package tests

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/toolchain"
)

// neverFiles is a program whose package `words` imports the header of a library, while `main` has the function that
// the library calls, and that the header declares as one that never returns.
var neverFiles = map[string]string{
	"cb.mod": "module app\ncb 0.1\n",
	"main.cb": `package main

import (
	"app/words"
	"c"
)

//cb:symbol app_fail
extern func fail(n c.int) {
	println("in", int(n))
}

func main() {
	println(words.Twice(1))
	println(words.Twice(2))
	println("never")
}
`,
	"words/words.cb": `package words

import (
	"c"
	//cb:link cbtwice
	app "app.h"
)

func Twice(n int) int {
	unsafe { return int(app.app_twice(c.int(n))) }
}
`,
	"words/app.h": "_Noreturn void app_fail(int);\nint app_twice(int n);\n",
	"c/twice.c":   "_Noreturn void app_fail(int);\nint app_twice(int n) { if (n > 1) app_fail(n); return 2 * n; }\n",
}

// TestNeverReturnsForALibrary: a function that C takes for one that never returns stops the program where it would
// return, also where another package than its own imports the header that says so. The library is compiled already,
// so nothing but the header tells cb.
func TestNeverReturnsForALibrary(t *testing.T) {
	if os.Getenv("CB_GOLDEN") == "" {
		t.Skip("set CB_GOLDEN=1 and CB_BIN to run the test of a library that calls a function which never returns")
	}
	clang, diags := toolchain.FindClang()
	if len(diags) > 0 {
		t.Fatal(diags[0].Message)
	}
	dir := t.TempDir()
	for name, text := range neverFiles {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, line := range [][]string{{clang.Path, "-c", "-O2", "-o", "twice.o", "c/twice.c"}, {"ar", "rcs", "libcbtwice.a", "twice.o"}} {
		cmd := exec.Command(line[0], line[1:]...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v\n%s", strings.Join(line, " "), err, out)
		}
	}
	for _, flags := range [][]string{{}, {"-O"}} {
		args := append(append([]string{"run"}, flags...), "--c-lib="+dir, ".")
		cmd := exec.Command(os.Getenv("CB_BIN"), args...)
		cmd.Dir = dir
		var stderr strings.Builder
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		if err == nil || string(out) != "2\nin 2\n" || !strings.Contains(stderr.String(), "`main.fail` returns, and C declares it as a function that never does") {
			t.Errorf("%v: err %v, output %q and\n%s", flags, err, out, stderr.String())
		}
	}
}
