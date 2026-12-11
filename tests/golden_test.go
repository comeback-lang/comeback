// Package tests runs the golden and must-fail suites through a built cb binary.
//
// Use `just golden`. It builds cb and sets the two variables this test needs:
// CB_GOLDEN=1 to turn the suite on, and CB_BIN with the absolute path of the binary.
// Without CB_GOLDEN the test is skipped, so a plain `go test ./...` stays self contained.
package tests

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/tests/golden"
)

var update = flag.Bool("update", false, "rewrite the expectation files from the actual results")

func TestGolden(t *testing.T) {
	if os.Getenv("CB_GOLDEN") == "" {
		t.Skip("golden suite is off; run `just golden`")
	}
	bin := os.Getenv("CB_BIN")
	if bin == "" {
		t.Fatal("CB_GOLDEN is set but CB_BIN is not")
	}
	if _, err := os.Stat(bin); err != nil {
		t.Fatalf("CB_BIN: %v", err)
	}

	runCases, err := golden.Discover("run")
	if err != nil {
		t.Fatal(err)
	}
	failCases, err := golden.Discover("fail")
	if err != nil {
		t.Fatal(err)
	}
	fmt.Printf("golden: %d run cases, %d fail cases\n", len(runCases), len(failCases))

	run := runner(bin)
	for _, c := range runCases {
		t.Run("run/"+c.Name, func(t *testing.T) {
			for _, problem := range golden.CheckRun(c, run, *update) {
				t.Error(problem)
			}
		})
	}
	for _, c := range failCases {
		t.Run("fail/"+c.Name, func(t *testing.T) {
			binPath := filepath.Join(t.TempDir(), "out")
			for _, problem := range golden.CheckFail(c, run, binPath, *update) {
				t.Error(problem)
			}
		})
	}
}

func runner(bin string) golden.Runner {
	return func(args []string) (golden.Result, error) {
		var stdout, stderr bytes.Buffer
		cmd := exec.Command(bin, args...)
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		err := cmd.Run()
		res := golden.Result{Stdout: stdout.String(), Stderr: stderr.String()}
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			res.Exit = exit.ExitCode()
			return res, nil
		}
		return res, err
	}
}

var errorHeader = regexp.MustCompile(`(?m)^error\[(E\d{4})\]: `)

// TestEveryCodeHasAFailCase requires a must-fail case for every diagnostic code that a
// source file can cause. The codes from E0300 on are about the machine, not the program
// (a missing clang, a file that cannot be read); they are tested with the build driver.
func TestEveryCodeHasAFailCase(t *testing.T) {
	paths, err := filepath.Glob("fail/*.err")
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		codes := errorHeader.FindAllStringSubmatch(string(data), -1)
		if len(codes) == 0 {
			t.Errorf("%s holds no diagnostic", path)
		}
		for _, m := range codes {
			seen[m[1]] = true
			if _, ok := diag.Explain(m[1]); !ok {
				t.Errorf("%s shows the code %s, which `cb explain` does not know", path, m[1])
			}
		}
		if !strings.Contains(string(data), "\ncb: found ") {
			t.Errorf("%s does not end with the count of errors", path)
		}
	}
	for _, entry := range diag.Catalog() {
		if entry.Code < "E0300" && !seen[entry.Code] {
			t.Errorf("no case under tests/fail produces %s (%s)", entry.Code, entry.Title)
		}
	}
}

// TestExpectationsArePaired finds programs without an expectation and expectations
// without a program, either of which would mean a case that silently tests nothing.
func TestExpectationsArePaired(t *testing.T) {
	for _, pair := range [][2]string{{"run", ".out"}, {"fail", ".err"}} {
		dir, ext := pair[0], pair[1]
		programs, err := filepath.Glob(dir + "/*.cb")
		if err != nil {
			t.Fatal(err)
		}
		for _, path := range programs {
			if _, err := os.Stat(strings.TrimSuffix(path, ".cb") + ext); err != nil {
				t.Errorf("%s has no %s file; run `just golden-update` and review the result", path, ext)
			}
		}
		for _, other := range []string{".out", ".err", ".exit"} {
			files, err := filepath.Glob(dir + "/*" + other)
			if err != nil {
				t.Fatal(err)
			}
			for _, path := range files {
				if _, err := os.Stat(strings.TrimSuffix(path, other) + ".cb"); err != nil {
					t.Errorf("%s has no program beside it", path)
				}
			}
		}
	}
}

// jsonDiagnostic is the part of the JSON form of a diagnostic these tests read.
type jsonDiagnostic struct {
	Code    string
	Message string
	Primary struct {
		Start struct{ Line, Column, Offset int }
	}
	Fixes []struct {
		Start       struct{ Offset int }
		End         struct{ Offset int }
		Label       string
		Replacement string
	}
}

func jsonDiagnostics(t *testing.T, run golden.Runner, source string, out string) ([]jsonDiagnostic, int) {
	t.Helper()
	res, err := run([]string{"build", "--diagnostics=json", "-o", out, source})
	if err != nil {
		t.Fatal(err)
	}
	diags := []jsonDiagnostic{}
	for _, line := range strings.Split(strings.TrimSuffix(res.Stderr, "\n"), "\n") {
		if line == "" {
			continue
		}
		var d jsonDiagnostic
		if err := json.Unmarshal([]byte(line), &d); err != nil {
			t.Fatalf("%s: a line of the JSON output is not a JSON object: %v\n%s", source, err, line)
		}
		diags = append(diags, d)
	}
	return diags, res.Exit
}

// TestFixes holds the compiler to its word. For every must-fail case it reads the JSON
// form of the diagnostics, checks that it tells the same story as the text form, and
// applies every fix the compiler offers. A fix must make its diagnostic go away, and
// when it was the only diagnostic, the program must then compile.
func TestFixes(t *testing.T) {
	if os.Getenv("CB_GOLDEN") == "" {
		t.Skip("golden suite is off; run `just golden`")
	}
	run := runner(os.Getenv("CB_BIN"))
	cases, err := golden.Discover("fail")
	if err != nil {
		t.Fatal(err)
	}
	applied, compiled := 0, 0
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			dir := t.TempDir()
			text, err := os.ReadFile(c.Source)
			if err != nil {
				t.Fatal(err)
			}
			diags, exit := jsonDiagnostics(t, run, c.Source, filepath.Join(dir, "out"))
			if exit != 1 || len(diags) == 0 {
				t.Fatalf("JSON mode: exit code %d with %d diagnostics", exit, len(diags))
			}

			// The JSON form and the text form list the same diagnostics in the same order.
			want, err := os.ReadFile(strings.TrimSuffix(c.Source, ".cb") + ".err")
			if err != nil {
				t.Fatal(err)
			}
			headers := errorHeader.FindAllStringSubmatch(string(want), -1)
			if len(headers) != len(diags) {
				t.Fatalf("the text form has %d diagnostics, the JSON form %d", len(headers), len(diags))
			}
			for i, d := range diags {
				at := fmt.Sprintf("  at %s:%d:%d\n", c.Source, d.Primary.Start.Line, d.Primary.Start.Column)
				header := "error[" + d.Code + "]: " + d.Message + "\n" + at
				if headers[i][1] != d.Code || !strings.Contains(string(want), header) {
					t.Errorf("the text form lacks the diagnostic the JSON form gives as %q", header)
				}
			}

			for _, d := range diags {
				for _, fix := range d.Fixes {
					if fix.Start.Offset > fix.End.Offset || fix.End.Offset > len(text) || fix.Label == "" {
						t.Fatalf("%s: malformed fix %+v", d.Code, fix)
					}
					fixed := string(text[:fix.Start.Offset]) + fix.Replacement + string(text[fix.End.Offset:])
					path := filepath.Join(dir, "fixed.cb")
					if err := os.WriteFile(path, []byte(fixed), 0o644); err != nil {
						t.Fatal(err)
					}
					after, exit := jsonDiagnostics(t, run, path, filepath.Join(dir, "fixed"))
					applied++
					for _, rest := range after {
						if rest.Code == d.Code && rest.Message == d.Message {
							t.Errorf("%s: the fix %q (%q) did not remove the diagnostic; the result was\n%s", d.Code, fix.Label, fix.Replacement, fixed)
						}
					}
					if len(diags) == 1 {
						compiled++
						if exit != 0 || len(after) != 0 {
							t.Errorf("%s: after the fix %q (%q) the program still does not compile (%+v):\n%s", d.Code, fix.Label, fix.Replacement, after, fixed)
						}
					}
				}
			}
		})
	}
	fmt.Printf("fixes: %d applied, %d of them had to make the program compile\n", applied, compiled)
	if applied == 0 {
		t.Errorf("no must-fail case offers a fix; the test checks nothing")
	}
}
