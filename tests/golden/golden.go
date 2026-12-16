// Package golden is the logic of the golden test harness.
//
// A run case is a program that must compile, run and print exactly what is expected:
//
//	tests/run/<name>.cb       the program
//	tests/run/<name>.out      its exact standard output
//	tests/run/<name>.stderr   its exact standard error (optional, default nothing)
//	tests/run/<name>.exit     its exit code (optional, default 0)
//
// Every run case is built and run twice, without and with optimization, and must behave
// the same both times: generated code that leans on undefined behavior tends to differ.
//
// A fail case is a program the compiler must reject with exactly the expected messages:
//
//	tests/fail/<name>.cb    the program
//	tests/fail/<name>.err   the compiler's standard error, to the byte
//	tests/fail/<name>.flags the flags it is built with, as --target=wasm32-wasip1 (optional)
//
// The whole rendered message is the expectation, not only its code and position: what the
// compiler tells the programmer is part of the language's behavior and is tested like it.
//
// A MIR case is a program whose middle representation must be exactly what is expected:
//
//	tests/mir/<name>.cb     the program
//	tests/mir/<name>.mir    its MIR, as `cb build --emit-mir` writes it
//
// It pins what the compiler understood of a program, apart from the code it then
// generates for it.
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

// Case is one test program: a file, or a directory that holds a program of several
// files or packages, with its `cb.mod` where it has one.
type Case struct {
	Name   string // file name without the .cb extension, or the name of the directory
	Source string // path of the .cb file, or of the directory
	Dir    bool   // the case is a directory
}

// TargetFile is the file of a directory case that names what to build, where that is
// not the directory itself: one path a line, from the directory of the case.
const TargetFile = "target"

// Target returns what the cb command is given to build the case: the file, the
// directory, or what the file `target` of the directory names.
func (c Case) Target() []string {
	if !c.Dir {
		return []string{c.Source}
	}
	data, err := os.ReadFile(filepath.Join(c.Source, TargetFile))
	if err != nil {
		return []string{c.Source}
	}
	targets := []string{}
	for _, line := range strings.Split(string(data), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			targets = append(targets, filepath.Join(c.Source, line))
		}
	}
	return targets
}

// Expect returns the path of an expectation file of the case: beside the program for
// a file, and `expect` with the extension inside a directory.
func (c Case) Expect(ext string) string {
	if c.Dir {
		return filepath.Join(c.Source, "expect"+ext)
	}
	return strings.TrimSuffix(c.Source, ".cb") + ext
}

// Flags returns the flags a case is built with besides the usual ones, from the file
// `.flags` beside it (`expect.flags` in a directory): a case of another target names it
// there, as --target=wasm32-wasip1. Without the file there are none.
func (c Case) Flags() []string {
	data, err := os.ReadFile(c.Expect(".flags"))
	if err != nil {
		return []string{}
	}
	return strings.Fields(string(data))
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
		if e.IsDir() {
			cases = append(cases, Case{Name: e.Name(), Source: filepath.Join(dir, e.Name()), Dir: true})
			continue
		}
		if !strings.HasSuffix(e.Name(), ".cb") {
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
	return c.Expect(ext)
}

// CheckRun runs a run case, without and with optimization, and returns every way in
// which it missed its expectations. With update set it rewrites the expectation files
// from the result of the run without optimization instead, and still holds the
// optimized run to them.
func CheckRun(c Case, run Runner, update bool) []string {
	var problems []string
	for _, flags := range [][]string{{"run"}, {"run", "-O"}} {
		res, err := run(append(flags, c.Target()...))
		if err != nil {
			return []string{"running cb: " + err.Error()}
		}
		if update && len(flags) == 1 {
			if failed := writeRunExpectations(c, res); failed != nil {
				return failed
			}
			continue
		}
		prefix := ""
		if len(flags) > 1 {
			prefix = "with -O: "
		}
		for _, problem := range compareRun(c, res) {
			if strings.HasPrefix(problem, "missing expectation") {
				return []string{problem}
			}
			problems = append(problems, prefix+problem)
		}
	}
	return problems
}

// CheckRunWith runs a run case with extra flags for `cb run`, such as
// --sanitize=address, and returns every way in which it missed its expectations.
func CheckRunWith(c Case, run Runner, flags []string) []string {
	args := append([]string{"run"}, flags...)
	res, err := run(append(args, c.Target()...))
	if err != nil {
		return []string{"running cb: " + err.Error()}
	}
	return compareRun(c, res)
}

// CheckRunWASI builds a run case for wasm32-wasip1 with the flags given, into the module
// at module, runs the module with exec, and returns every way in which it missed its
// expectations: those of the native run, which a program must meet on every target. Every
// panic is fatal there and nothing unwinds, so a case that panics is held to what that
// leaves of them; see panicsOnWASI.
func CheckRunWASI(c Case, run Runner, exec Runner, flags []string, module string) []string {
	args := append([]string{"build", "--target=wasm32-wasip1", "-o", module}, flags...)
	built, err := run(append(args, c.Target()...))
	if err != nil {
		return []string{"running cb: " + err.Error()}
	}
	if built.Exit != 0 {
		return []string{fmt.Sprintf("cb build ended with exit code %d:\n%s", built.Exit, indent(built.Stderr))}
	}
	res, err := exec([]string{module})
	if err != nil {
		return []string{"running the module: " + err.Error()}
	}
	want, problems := expected(c)
	if len(problems) > 0 {
		return problems
	}
	return panicsOnWASI(c, want, res.Stdout).missed(res)
}

// panicsOnWASI returns what a case must do on a target where every panic is fatal. The
// report has the position of the panic and no trace. No deferred call runs, no cleanup
// method of a value that the panic leaves behind, and nothing after a recovery, so the
// output got so far must be what the native output starts with.
//
// The report is that of the first panic, which the native one mostly has too. A file with
// the extension .wasi holds it where it has not: where the program recovers, or where a
// second panic ends it.
func panicsOnWASI(c Case, want Result, got string) Result {
	if text, err := os.ReadFile(c.sibling(".wasi")); err == nil {
		want.Exit = 2
		want.Stderr = string(text)
	} else if want.Exit != 2 || !strings.HasPrefix(want.Stderr, "panic: ") && !strings.HasPrefix(want.Stderr, "fatal error: ") {
		return want
	} else {
		want.Stderr = withoutTrace(want.Stderr)
	}
	if strings.HasPrefix(want.Stdout, got) {
		want.Stdout = got
	}
	return want
}

// withoutTrace returns a report up to the line that says where the panic was raised, and
// without the line about the cleanup method that a panic left.
func withoutTrace(report string) string {
	kept, placed := []string{}, false
	for _, line := range strings.SplitAfter(report, "\n") {
		switch {
		case strings.HasPrefix(line, "fatal error: a panic left the cleanup method "):
			continue
		case line == "the text was for this panic:\n":
			placed = false
		case placed:
			continue
		case strings.HasPrefix(line, "  at "):
			placed = true
		}
		kept = append(kept, line)
	}
	return strings.Join(kept, "")
}

func compareRun(c Case, res Result) []string {
	want, problems := expected(c)
	if len(problems) > 0 {
		return problems
	}
	return want.missed(res)
}

// expected returns what the expectation files of a run case hold, or why they cannot be
// read.
func expected(c Case) (Result, []string) {
	wantOut, err := os.ReadFile(c.sibling(".out"))
	if err != nil {
		return Result{}, []string{"missing expectation: " + err.Error()}
	}
	wantErr, err := os.ReadFile(c.sibling(".stderr"))
	if err != nil && !os.IsNotExist(err) {
		return Result{}, []string{err.Error()}
	}
	wantExit := 0
	if data, err := os.ReadFile(c.sibling(".exit")); err == nil {
		wantExit, err = strconv.Atoi(strings.TrimSpace(string(data)))
		if err != nil {
			return Result{}, []string{c.sibling(".exit") + " does not hold an exit code"}
		}
	}
	return Result{Stdout: string(wantOut), Stderr: string(wantErr), Exit: wantExit}, nil
}

// missed returns every way in which a result is not the one wanted.
func (want Result) missed(res Result) []string {
	var problems []string
	if res.Exit != want.Exit {
		problems = append(problems, fmt.Sprintf("exit code %d, want %d", res.Exit, want.Exit))
	}
	if res.Stdout != want.Stdout {
		problems = append(problems, fmt.Sprintf("standard output:\n got: %q\nwant: %q", res.Stdout, want.Stdout))
	}
	if res.Stderr != want.Stderr {
		problems = append(problems, "standard error:\n got:\n"+indent(res.Stderr)+"\nwant:\n"+indent(want.Stderr))
	}
	return problems
}

// writeOrRemove writes a file that has content and removes one that has none.
func writeOrRemove(path string, content string) error {
	if content == "" {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	return os.WriteFile(path, []byte(content), 0o644)
}

func writeRunExpectations(c Case, res Result) []string {
	if err := os.WriteFile(c.sibling(".out"), []byte(res.Stdout), 0o644); err != nil {
		return []string{err.Error()}
	}
	if err := writeOrRemove(c.sibling(".stderr"), res.Stderr); err != nil {
		return []string{err.Error()}
	}
	exit := ""
	if res.Exit != 0 {
		exit = strconv.Itoa(res.Exit) + "\n"
	}
	if err := writeOrRemove(c.sibling(".exit"), exit); err != nil {
		return []string{err.Error()}
	}
	return nil
}

// CheckFail compiles a fail case into binPath and returns every way in which the compiler
// missed the expectation. The compile must exit 1, print exactly the expected messages on
// standard error, print nothing on standard output, and must not leave a binary.
func CheckFail(c Case, run Runner, binPath string, update bool) []string {
	args := append([]string{"build", "-o", binPath}, c.Flags()...)
	res, err := run(append(args, c.Target()...))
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

// CheckMIR has the compiler write the MIR of a case into the directory dir and returns
// every way in which it missed the expectation. clang is not run.
func CheckMIR(c Case, run Runner, dir string, update bool) []string {
	out := filepath.Join(dir, "out")
	res, err := run(append([]string{"build", "--emit-mir", "--manifest", filepath.Join(dir, "manifest"), "-o", out}, c.Target()...))
	if err != nil {
		return []string{"running cb: " + err.Error()}
	}
	if res.Exit != 0 || res.Stderr != "" {
		return []string{fmt.Sprintf("the compiler did not accept the program: exit code %d\n%s", res.Exit, indent(res.Stderr))}
	}
	got, err := os.ReadFile(out + ".mir")
	if err != nil {
		return []string{"the compiler wrote no MIR: " + err.Error()}
	}
	mirPath := c.sibling(".mir")
	if update {
		if err := os.WriteFile(mirPath, got, 0o644); err != nil {
			return []string{err.Error()}
		}
		return nil
	}
	want, err := os.ReadFile(mirPath)
	if err != nil {
		return []string{"missing expectation: " + err.Error()}
	}
	if string(got) != string(want) {
		return []string{"MIR:\n got:\n" + indent(string(got)) + "\nwant:\n" + indent(string(want))}
	}
	return nil
}

func indent(text string) string {
	if strings.TrimSpace(text) == "" {
		return "    (nothing)"
	}
	return "    " + strings.ReplaceAll(strings.TrimRight(text, "\n"), "\n", "\n    ")
}
