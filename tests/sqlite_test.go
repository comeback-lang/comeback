package tests

import (
	"debug/elf"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/toolchain"
)

// peopleInSQLite is what the program in the folder sqlite prints.
const peopleInSQLite = `Ada 1815
Grace 1906
Nobody 0
name=Ada twice=3630 
name=Grace twice=3812 
2
UNIQUE constraint failed: people.name
closed with 0
no such table: places
`

// TestSQLite builds a program that uses SQLite through its header: with the library of the system, and
// on Linux as a static program too, with SQLite's own source as a C file of the package. The program
// calls SQLite with prepared statements, and SQLite calls two functions of the program: one for each
// row, and one that is a function of SQL. Use `just sqlite FOLDER`, where the folder holds sqlite3.c and
// sqlite3.h of SQLite's amalgamation. CB_SQLITE is `required` in CI, where a part that is missing must
// fail the job.
func TestSQLite(t *testing.T) {
	mode, source := os.Getenv("CB_SQLITE"), os.Getenv("CB_SQLITE_SOURCE")
	if mode == "" {
		t.Skip("the programs with SQLite are off; run `just sqlite`")
	}
	whole(t)
	bin := os.Getenv("CB_BIN")
	if bin == "" {
		t.Fatal("CB_SQLITE is set but CB_BIN is not")
	}
	lacks := func(t *testing.T, why string) {
		t.Helper()
		if mode == "required" {
			t.Fatal(why)
		}
		t.Skip(why)
	}
	text, err := os.ReadFile("sqlite/main.cb")
	if err != nil {
		t.Fatal(err)
	}
	// folder makes a package of the program, with the files of SQLite in it or the name of its library.
	folder := func(t *testing.T, own bool) string {
		dir := t.TempDir()
		files := map[string][]byte{"cb.mod": []byte("module example.com/people\n\ncb 0.1\n"), "main.cb": text}
		if own {
			for _, name := range []string{"sqlite3.c", "sqlite3.h"} {
				data, err := os.ReadFile(filepath.Join(source, name))
				if err != nil {
					t.Fatal(err)
				}
				files[name] = data
			}
		} else {
			named := strings.Replace(string(text), "\tsql \"sqlite3.h\"", "\t//cb:link sqlite3\n\tsql \"sqlite3.h\"", 1)
			files["main.cb"] = []byte(named)
		}
		for name, data := range files {
			if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		return dir
	}
	runs := func(t *testing.T, dir string, args ...string) string {
		t.Helper()
		program := filepath.Join(dir, "people")
		cmd := exec.Command(bin, append(append([]string{"build"}, args...), "-o", program, ".")...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil || len(out) > 0 {
			t.Fatalf("cb build %s: %v\n%s", strings.Join(args, " "), err, out)
		}
		out, err := exec.Command(program).CombinedOutput()
		if err != nil || string(out) != peopleInSQLite {
			t.Errorf("built with %q, the program ended with %v and printed\n%s", args, err, out)
		}
		return program
	}

	t.Run("the library of the system", func(t *testing.T) {
		clang, diags := toolchain.FindClang()
		if len(diags) > 0 {
			t.Fatal(diags[0].Message)
		}
		probe := filepath.Join(t.TempDir(), "probe.c")
		if err := os.WriteFile(probe, []byte("#include <sqlite3.h>\nint main(void) { return sqlite3_libversion_number() == 0; }\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if out, err := exec.Command(clang.Path, "-o", filepath.Join(t.TempDir(), "probe"), probe, "-lsqlite3").CombinedOutput(); err != nil {
			lacks(t, "this machine has no SQLite to build a program with:\n"+string(out))
		}
		dir := folder(t, false)
		for _, args := range [][]string{{}, {"-O"}, {"-O", "--link=dynamic"}} {
			runs(t, dir, args...)
		}
	})
	t.Run("a static program", func(t *testing.T) {
		if runtime.GOOS != "linux" {
			t.Skip("only a program for Linux holds its C library")
		}
		if source == "" {
			lacks(t, "CB_SQLITE_SOURCE names no folder with the source of SQLite")
		}
		clang, diags := toolchain.FindClang()
		if len(diags) > 0 {
			t.Fatal(diags[0].Message)
		}
		if _, diags := toolchain.FindMusl(clang, runtime.GOARCH); len(diags) > 0 {
			lacks(t, diags[0].Message+"; see `cb explain E0311`")
		}
		dir := folder(t, true)
		runs(t, dir)
		file, err := elf.Open(runs(t, dir, "-O", "--link=static"))
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		for _, p := range file.Progs {
			if p.Type == elf.PT_INTERP {
				t.Error("the program names one that loads it")
			}
		}
		if libraries, err := file.ImportedLibraries(); err != nil || len(libraries) > 0 {
			t.Errorf("the program asks for %v (%v)", libraries, err)
		}
	})
}
