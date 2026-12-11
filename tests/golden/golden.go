// Package golden is the logic of the golden test harness.
//
// A run case is a program that must compile, run and print exactly what is expected:
//
//	tests/run/<name>.cb     the program
//	tests/run/<name>.out    its exact standard output
//	tests/run/<name>.exit   its exit code (optional, default 0)
//
// A fail case is a program the compiler must reject with exactly the expected messages:
//
//	tests/fail/<name>.cb    the program
//	tests/fail/<name>.err   the compiler's standard error, to the byte
//
// The whole rendered message is the expectation, not only its code and position: what the
// compiler tells the programmer is part of the language's behavior and is tested like it.
//
// The file formats are language neutral on purpose: this harness is Go test code and will be
// rewritten in comeback when the compiler hosts itself.
package golden

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// Case is one test program.
type Case struct {
	Name   string // file name without the .cb extension
	Source string // path of the .cb file
}

// Result is what running the cb command produced.
type Result struct {
	Stdout string
	Stderr string
	Exit   int
}

// Runner runs the cb command with the given arguments.
type Runner func(args []string) (Result, error)

// Discover lists the cases in a directory, sorted by name. A missing directory holds none.
func Discover(dir string) ([]Case, error) {
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var cases []Case
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".cb") {
			continue
		}
		cases = append(cases, Case{
			Name:   strings.TrimSuffix(e.Name(), ".cb"),
			Source: filepath.Join(dir, e.Name()),
		})
	}
	sort.Slice(cases, func(i, j int) bool { return cases[i].Name < cases[j].Name })
	return cases, nil
}

func (c Case) sibling(ext string) string {
	return strings.TrimSuffix(c.Source, ".cb") + ext
}

// CheckRun runs a run case and returns every way in which it missed its expectations.
// With update set it rewrites the expectation files from the actual result instead.
func CheckRun(c Case, run Runner, update bool) []string {
	res, err := run([]string{"run", c.Source})
	if err != nil {
		return []string{"running cb: " + err.Error()}
	}
	outPath, exitPath := c.sibling(".out"), c.sibling(".exit")
	if update {
		return writeRunExpectations(outPath, exitPath, res)
	}

	var problems []string
	wantOut, err := os.ReadFile(outPath)
	if err != nil {
		return []string{"missing expectation: " + err.Error()}
	}
	wantExit := 0
	if data, err := os.ReadFile(exitPath); err == nil {
		wantExit, err = strconv.Atoi(strings.TrimSpace(string(data)))
		if err != nil {
			return []string{exitPath + " does not hold an exit code"}
		}
	}
	if res.Exit != wantExit {
		problems = append(problems, fmt.Sprintf("exit code %d, want %d", res.Exit, wantExit))
	}
	if res.Stdout != string(wantOut) {
		problems = append(problems, fmt.Sprintf("standard output:\n got: %q\nwant: %q", res.Stdout, wantOut))
	}
	if res.Stderr != "" {
		problems = append(problems, "standard error is not empty:\n"+indent(res.Stderr))
	}
	return problems
}

func writeRunExpectations(outPath, exitPath string, res Result) []string {
	if err := os.WriteFile(outPath, []byte(res.Stdout), 0o644); err != nil {
		return []string{err.Error()}
	}
	if res.Exit == 0 {
		if err := os.Remove(exitPath); err != nil && !os.IsNotExist(err) {
			return []string{err.Error()}
		}
		return nil
	}
	if err := os.WriteFile(exitPath, []byte(strconv.Itoa(res.Exit)+"\n"), 0o644); err != nil {
		return []string{err.Error()}
	}
	return nil
}

// CheckFail compiles a fail case into binPath and returns every way in which the compiler
// missed the expectation. The compile must exit 1, print exactly the expected messages on
// standard error, print nothing on standard output, and must not leave a binary.
func CheckFail(c Case, run Runner, binPath string, update bool) []string {
	res, err := run([]string{"build", "-o", binPath, c.Source})
	if err != nil {
		return []string{"running cb: " + err.Error()}
	}
	errPath := c.sibling(".err")
	if update {
		if err := os.WriteFile(errPath, []byte(res.Stderr), 0o644); err != nil {
			return []string{err.Error()}
		}
		return nil
	}

	want, err := os.ReadFile(errPath)
	if err != nil {
		return []string{"missing expectation: " + err.Error()}
	}
	var problems []string
	if res.Exit != 1 {
		problems = append(problems, fmt.Sprintf("exit code %d, want 1", res.Exit))
	}
	if _, err := os.Stat(binPath); err == nil {
		problems = append(problems, "the compiler produced a binary for a program it rejected")
	}
	if res.Stdout != "" {
		problems = append(problems, "the compiler wrote to standard output:\n"+res.Stdout)
	}
	if res.Stderr != string(want) {
		problems = append(problems, "standard error:\n got:\n"+indent(res.Stderr)+"\nwant:\n"+indent(string(want)))
	}
	return problems
}

func indent(text string) string {
	if strings.TrimSpace(text) == "" {
		return "    (nothing)"
	}
	return "    " + strings.ReplaceAll(strings.TrimRight(text, "\n"), "\n", "\n    ")
}
