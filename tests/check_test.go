package tests

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/tests/golden"
)

// libraryCases are the must-fail cases that are libraries: cb build refuses them because
// they are not programs (E0202), and cb check, which checks any package, accepts them.
var libraryCases = map[string]bool{"not_main_package": true}

// withHeader reports whether a case imports a header of C, which its name says. cb check asks clang for
// what stands in a header, and for nothing else.
func withHeader(name string) bool {
	return strings.HasPrefix(name, "header")
}

// foundByClang reports whether what a must-fail case shows is found by clang, by the linker, or by a look
// at what clang made of a C file. cb check runs neither, and accepts the package. What a header reads is
// found where it is imported.
func foundByClang(name string, want string) bool {
	for _, m := range errorHeader.FindAllStringSubmatch(want, -1) {
		switch m[1] {
		case diag.CFileReads:
			if withHeader(name) {
				return false
			}
		case diag.ExternNotFound, diag.CallNotFound, diag.ExternMismatch, diag.CFileRefused, diag.CFileOptions, diag.CSymbolTwice:
		default:
			return false
		}
	}
	return true
}

// TestCheck holds cb check to cb build (step 5c). Every must-fail case gives, through cb
// check, the very text it gives through cb build, but for the last line of cb check, which says
// what cb fix can repair, and except a library and one whose mistakes
// lie in its C files, which cb check accepts; every run and MIR case checks clean with no output at all. The cases of
// tests/check are libraries, which only cb check takes: one with a file .err beside it
// must give that text, the others must check clean, and cb build refuses each. The
// variable CB_CLANG names a program that does not exist, so a check that looked for
// clang, or went on to build, would fail. Only the cases that import a header of C have
// the clang of the machine. Use `just golden`.
func TestCheck(t *testing.T) {
	if os.Getenv("CB_GOLDEN") == "" {
		t.Skip("golden suite is off; run `just golden`")
	}
	bin := os.Getenv("CB_BIN")
	if bin == "" {
		t.Fatal("CB_GOLDEN is set but CB_BIN is not")
	}
	// The variable is set for the cb of this test alone: the cases run side by side,
	// and the tests after this one need the clang of the machine.
	without, with := runnerWith(bin, "CB_CLANG="+filepath.Join(t.TempDir(), "no-such-clang")), runnerWith(bin)
	shard := part(t)
	total := 0
	for _, kind := range []string{"fail", "run", "mir", "check"} {
		cases, err := golden.Discover(kind)
		if err != nil {
			t.Fatal(err)
		}
		cases = inPart(shard, cases)
		total += len(cases)
		for _, c := range cases {
			t.Run(kind+"/"+c.Name, func(t *testing.T) {
				t.Parallel()
				run := without
				if withHeader(c.Name) {
					run = with
				}
				args := append([]string{"check"}, c.Flags()...)
				res, err := run(append(args, c.Target()...))
				if err != nil {
					t.Fatal(err)
				}
				if res.Stdout != "" {
					t.Errorf("cb check wrote to standard output:\n%s", res.Stdout)
				}
				want, err := os.ReadFile(c.Expect(".err"))
				if kind == "check" {
					// A library: cb build refuses it, since it is not a program.
					built, err := run(append([]string{"build", "-o", filepath.Join(t.TempDir(), "out")}, c.Target()...))
					if err != nil {
						t.Fatal(err)
					}
					if built.Exit != 1 || !strings.Contains(built.Stderr, "error[E0202]") {
						t.Errorf("cb build did not refuse the library as not a program: exit code %d\n%s", built.Exit, built.Stderr)
					}
				}
				if kind == "fail" && libraryCases[c.Name] {
					if err != nil || !strings.HasPrefix(string(want), "error[E0202]") || strings.Count(string(want), "error[") != 1 {
						t.Fatalf("the case is listed as a library, and cb build should report E0202 alone on it:\n%s", want)
					}
				}
				if kind == "run" || kind == "mir" || (kind == "fail" && (libraryCases[c.Name] || err == nil && foundByClang(c.Name, string(want)))) || (kind == "check" && os.IsNotExist(err)) {
					if res.Exit != 0 || res.Stderr != "" {
						t.Errorf("cb check refused a correct package: exit code %d\n%s", res.Exit, res.Stderr)
					}
					return
				}
				if err != nil {
					t.Fatal(err)
				}
				if res.Exit != 1 {
					t.Errorf("exit code %d, want 1", res.Exit)
				}
				if withoutOffer(res.Stderr) != string(want) {
					t.Errorf("cb check and cb build differ:\n got:\n%s\nwant:\n%s", res.Stderr, want)
				}
			})
		}
	}
	fmt.Printf("check%s: %d cases, without clang but for headers\n", ofPart(shard), total)
}

// TestWarnings builds the cases of tests/warn: programs that are right, and of which cb says more than
// nothing. cb check and cb build give the text of the file .err and end with status 0, and cb run gives it
// ahead of what the program does, whose output is in .out. Use `just golden`.
func TestWarnings(t *testing.T) {
	if os.Getenv("CB_GOLDEN") == "" {
		t.Skip("golden suite is off; run `just golden`")
	}
	run := runner(os.Getenv("CB_BIN"))
	cases, err := golden.Discover("warn")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range inPart(part(t), cases) {
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			ran, err := run(append([]string{"run"}, c.Target()...))
			if err != nil {
				t.Fatal(err)
			}
			if *update {
				for ext, text := range map[string]string{".err": ran.Stderr, ".out": ran.Stdout} {
					if err := os.WriteFile(c.Expect(ext), []byte(text), 0o644); err != nil {
						t.Fatal(err)
					}
				}
			}
			said, err := os.ReadFile(c.Expect(".err"))
			if err != nil {
				t.Fatal(err)
			}
			printed, err := os.ReadFile(c.Expect(".out"))
			if err != nil {
				t.Fatal(err)
			}
			if ran.Exit != 0 || ran.Stderr != string(said) || ran.Stdout != string(printed) {
				t.Errorf("cb run ends with status %d\n%s%s\nwant\n%s%s", ran.Exit, ran.Stderr, ran.Stdout, said, printed)
			}
			if strings.Count(string(said), "warning[") == 0 || strings.Contains(string(said), "error[") {
				t.Errorf("the case has to hold warnings and no error:\n%s", said)
			}
			for _, args := range [][]string{{"check"}, {"build", "-o", filepath.Join(t.TempDir(), "out")}} {
				res, err := run(append(args, c.Target()...))
				if err != nil {
					t.Fatal(err)
				}
				if res.Exit != 0 || res.Stdout != "" || res.Stderr != string(said) {
					t.Errorf("cb %s ends with status %d\n%s%s\nwant\n%s", args[0], res.Exit, res.Stdout, res.Stderr, said)
				}
			}
		})
	}
}
