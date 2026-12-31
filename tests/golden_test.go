// Package tests runs the golden, must-fail and MIR suites through a built cb binary.
//
// Use `just golden`. It builds cb and sets the two variables this test needs:
// CB_GOLDEN=1 to turn the suite on, and CB_BIN with the absolute path of the binary.
// Without CB_GOLDEN the test is skipped, so a plain `go test ./...` stays self contained.
package tests

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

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

	shard := part(t)
	if *update && shard.Count > 1 {
		t.Fatalf("the expectation files are rewritten for every case or for none: unset %s, which is %q", golden.ShardVar, os.Getenv(golden.ShardVar))
	}
	runCases, err := golden.Discover("run")
	if err != nil {
		t.Fatal(err)
	}
	failCases, err := golden.Discover("fail")
	if err != nil {
		t.Fatal(err)
	}
	mirCases, err := golden.Discover("mir")
	if err != nil {
		t.Fatal(err)
	}
	runCases, failCases, mirCases = inPart(shard, runCases), inPart(shard, failCases), inPart(shard, mirCases)
	fmt.Printf("golden%s: %d run cases, %d fail cases, %d MIR cases\n", ofPart(shard), len(runCases), len(failCases), len(mirCases))

	// The cases run side by side, as many at a time as the machine has processors:
	// each is a cb of its own, and nothing is shared between two of them.
	run := runner(bin)
	for _, c := range runCases {
		t.Run("run/"+c.Name, func(t *testing.T) {
			t.Parallel()
			for _, problem := range golden.CheckRun(c, run, *update) {
				t.Error(problem)
			}
		})
	}
	for _, c := range failCases {
		t.Run("fail/"+c.Name, func(t *testing.T) {
			t.Parallel()
			binPath := filepath.Join(t.TempDir(), "out")
			for _, problem := range golden.CheckFail(c, run, binPath, *update) {
				t.Error(problem)
			}
		})
	}
	for _, c := range mirCases {
		t.Run("mir/"+c.Name, func(t *testing.T) {
			t.Parallel()
			for _, problem := range golden.CheckMIR(c, run, t.TempDir(), *update) {
				t.Error(problem)
			}
		})
	}
}

// caseLimit is how long one run of cb, and of the program it builds, may take. A
// defect in the compiler can make a test program loop for ever; the case then fails,
// and the rest of the suite goes on.
const caseLimit = 2 * time.Minute

func runner(bin string) golden.Runner {
	return runnerWith(bin)
}

// runnerWith returns a runner of the program that sets the variables given, each as
// NAME=value, for the program alone: the tests that run beside it see none of them.
func runnerWith(bin string, variables ...string) golden.Runner {
	return func(args []string) (golden.Result, error) {
		var stdout, stderr bytes.Buffer
		ctx, cancel := context.WithTimeout(context.Background(), caseLimit)
		defer cancel()
		cmd := exec.CommandContext(ctx, bin, args...)
		if len(variables) > 0 {
			cmd.Env = append(os.Environ(), variables...)
		}
		// cb and the program it runs are one process group, so that both can be
		// stopped together.
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		cmd.Cancel = func() error {
			return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
		cmd.WaitDelay = 10 * time.Second
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		err := cmd.Run()
		if ctx.Err() != nil {
			return golden.Result{}, fmt.Errorf("`cb %s` did not end within %s and was stopped", strings.Join(args, " "), caseLimit)
		}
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
// source file can cause. The codes E0300 to E0399 are about the machine, not the program
// (a missing clang, a file that cannot be read); they are tested with the build driver. A warning, whose
// code starts with a W, comes from a program that is right.
func TestEveryCodeHasAFailCase(t *testing.T) {
	paths, err := filepath.Glob("fail/*.err")
	if err != nil {
		t.Fatal(err)
	}
	inDirs, err := filepath.Glob("fail/*/expect.err")
	if err != nil {
		t.Fatal(err)
	}
	paths = append(paths, inDirs...)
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
		if strings.HasPrefix(entry.Code, "E") && (entry.Code < "E0300" || entry.Code >= "E0400") && !seen[entry.Code] {
			t.Errorf("no case under tests/fail produces %s (%s)", entry.Code, entry.Title)
		}
	}
}

// TestExpectationsArePaired finds programs without an expectation and expectations
// without a program, either of which would mean a case that silently tests nothing.
func TestExpectationsArePaired(t *testing.T) {
	for _, pair := range [][2]string{{"run", ".out"}, {"fail", ".err"}, {"mir", ".mir"}, {"warn", ".err"}} {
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
		for _, other := range []string{".out", ".err", ".exit", ".stderr", ".mir"} {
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
		// A case that is a directory keeps its expectation inside, as `expect` with
		// the extension, and holds at least one source file.
		cases, err := golden.Discover(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range cases {
			if !c.Dir {
				continue
			}
			if _, err := os.Stat(c.Expect(ext)); err != nil {
				t.Errorf("%s has no %s; run `just golden-update` and review the result", c.Source, filepath.Base(c.Expect(ext)))
			}
			sources := 0
			filepath.WalkDir(c.Source, func(path string, d os.DirEntry, err error) error {
				if err == nil && !d.IsDir() && strings.HasSuffix(path, ".cb") {
					sources++
				}
				return nil
			})
			if sources == 0 {
				t.Errorf("%s holds no source file", c.Source)
			}
		}
	}
}

// jsonDiagnostic is the part of the JSON form of a diagnostic these tests read.
type jsonDiagnostic struct {
	Code    string
	Message string
	Primary struct {
		File  string
		Start struct{ Line, Column, Offset int }
	}
	Fixes []struct {
		File        string
		Start       struct{ Offset int }
		End         struct{ Offset int }
		Label       string
		Replacement string
		Choice      bool // only the programmer can say that the change is meant: cb fix does not make it
	}
}

func jsonDiagnostics(t *testing.T, run golden.Runner, source string, out string) ([]jsonDiagnostic, int) {
	t.Helper()
	return jsonDiagnosticsOf(t, run, []string{source}, out)
}

// alike counts the diagnostics that say what d says, wherever they stand.
func alike(diags []jsonDiagnostic, d jsonDiagnostic) (n int) {
	for _, other := range diags {
		if other.Code == d.Code && other.Message == d.Message {
			n++
		}
	}
	return n
}

func jsonDiagnosticsOf(t *testing.T, run golden.Runner, targets []string, out string) ([]jsonDiagnostic, int) {
	t.Helper()
	source := strings.Join(targets, " ")
	res, err := run(append([]string{"build", "--diagnostics=json", "-o", out}, targets...))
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
// when it was the only diagnostic, the program must then compile. Each kind of fix has to
// stand in testdata/fixes.txt, which says of it whether cb fix makes it by itself.
func TestFixes(t *testing.T) {
	if os.Getenv("CB_GOLDEN") == "" {
		t.Skip("golden suite is off; run `just golden`")
	}
	run := runner(os.Getenv("CB_BIN"))
	shard := part(t)
	cases, err := golden.Discover("fail")
	if err != nil {
		t.Fatal(err)
	}
	cases = inPart(shard, cases)
	// The cases run side by side, and the counts are read once the last has ended.
	var applied, compiled atomic.Int64
	kinds := newKinds()
	t.Cleanup(func() {
		kinds.compare(t, len(cases), shard.Count <= 1)
		fmt.Printf("fixes%s: %d applied, %d of them had to make the program compile\n", ofPart(shard), applied.Load(), compiled.Load())
		if applied.Load() == 0 {
			t.Errorf("no must-fail case offers a fix; the test checks nothing")
		}
	})
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			// A case of another target is built for it, before and after each fix.
			flags := c.Flags()
			diags, exit := jsonDiagnosticsOf(t, run, append(flags, c.Target()...), filepath.Join(dir, "out"))
			if exit != 1 || len(diags) == 0 {
				t.Fatalf("JSON mode: exit code %d with %d diagnostics", exit, len(diags))
			}

			// The JSON form and the text form list the same diagnostics in the same order.
			want, err := os.ReadFile(c.Expect(".err"))
			if err != nil {
				t.Fatal(err)
			}
			headers := errorHeader.FindAllStringSubmatch(string(want), -1)
			if len(headers) != len(diags) {
				t.Fatalf("the text form has %d diagnostics, the JSON form %d", len(headers), len(diags))
			}
			for i, d := range diags {
				header := "error[" + d.Code + "]: " + d.Message + "\n"
				if d.Primary.File != "" {
					// A message that shows no place has no line that names one.
					header += fmt.Sprintf("  at %s:%d:%d\n", d.Primary.File, d.Primary.Start.Line, d.Primary.Start.Column)
				}
				if headers[i][1] != d.Code || !strings.Contains(string(want), header) {
					t.Errorf("the text form lacks the diagnostic the JSON form gives as %q", header)
				}
			}

			for at, d := range diags {
				for n, fix := range d.Fixes {
					kinds.add(d.Code, fix.Label, fix.Choice)
					// The fix is applied to a copy of the case: of the one file, or
					// of the whole directory, in whichever file of it the fix lies.
					// Each fix of each diagnostic gets a copy of its own.
					work := filepath.Join(dir, "fix"+strconv.Itoa(at)+"."+strconv.Itoa(n))
					path := filepath.Join(work, "fixed.cb")
					targets := []string{path}
					if c.Dir {
						if err := os.CopyFS(work, os.DirFS(c.Source)); err != nil {
							t.Fatal(err)
						}
						rel, err := filepath.Rel(c.Source, fix.File)
						if err != nil || strings.HasPrefix(rel, "..") {
							t.Fatalf("%s: the fix lies in %q, outside the case", d.Code, fix.File)
						}
						path = filepath.Join(work, rel)
						targets = []string{}
						for _, target := range c.Target() {
							rel, _ := filepath.Rel(c.Source, target)
							targets = append(targets, filepath.Join(work, rel))
						}
					} else if err := os.MkdirAll(work, 0o755); err != nil {
						t.Fatal(err)
					}
					text, err := os.ReadFile(fix.File)
					if err != nil {
						t.Fatal(err)
					}
					if fix.Start.Offset > fix.End.Offset || fix.End.Offset > len(text) || fix.Label == "" {
						t.Fatalf("%s: malformed fix %+v", d.Code, fix)
					}
					fixed := string(text[:fix.Start.Offset]) + fix.Replacement + string(text[fix.End.Offset:])
					if err := os.WriteFile(path, []byte(fixed), 0o644); err != nil {
						t.Fatal(err)
					}
					after, exit := jsonDiagnosticsOf(t, run, append(flags, targets...), filepath.Join(dir, "fixed"))
					applied.Add(1)
					// A case may make the same mistake more than once: one of them has to go.
					if alike(after, d) >= alike(diags, d) {
						t.Errorf("%s: the fix %q (%q) did not remove the diagnostic; the result was\n%s", d.Code, fix.Label, fix.Replacement, fixed)
					}
					if len(diags) == 1 {
						compiled.Add(1)
						if exit != 0 || len(after) != 0 {
							t.Errorf("%s: after the fix %q (%q) the program still does not compile (%+v):\n%s", d.Code, fix.Label, fix.Replacement, after, fixed)
						}
					}
				}
			}
			kinds.ended()
		})
	}
}

// compatMark is the first line of a run case that is also a Go program.
const compatMark = "// compat: go\n"

// TestCompat uses Go as the oracle. A run case whose first line is `// compat: go` is
// also a valid Go program that means the same in Go, so Go must print exactly what
// the case expects of cb. It holds the expectation files, and so cb, to Go's integer
// arithmetic, conversions, strings and control flow. Go's println writes to standard
// error; a case that prints floating point numbers, loops over a map with more than
// one entry or panics cannot be marked, because there the two languages differ on
// purpose.
//
// Use `just compat`. Without CB_COMPAT the test is skipped.
func TestCompat(t *testing.T) {
	if os.Getenv("CB_COMPAT") == "" {
		t.Skip("the comparison with Go is off; run `just compat`")
	}
	cases, err := golden.Discover("run")
	if err != nil {
		t.Fatal(err)
	}
	compared := 0
	for _, c := range cases {
		// A case that is a directory is compared when its `cb.mod` starts with the
		// mark: every source file is then a Go file too, and the module a Go module.
		marked := c.Source
		if c.Dir {
			marked = filepath.Join(c.Source, "cb.mod")
		}
		text, err := os.ReadFile(marked)
		if err != nil && !c.Dir {
			t.Fatal(err)
		}
		if !strings.HasPrefix(string(text), compatMark) {
			continue
		}
		compared++
		t.Run(c.Name, func(t *testing.T) {
			want, err := os.ReadFile(c.Expect(".out"))
			if err != nil {
				t.Fatal(err)
			}
			dir := t.TempDir()
			var stdout, stderr bytes.Buffer
			cmd := exec.Command("go", "run", "main.go")
			cmd.Env = append(os.Environ(), "GOFLAGS=", "GO111MODULE=off")
			if c.Dir {
				module := ""
				for _, line := range strings.Split(string(text), "\n") {
					if rest, ok := strings.CutPrefix(line, "module "); ok {
						module = strings.TrimSpace(rest)
					}
				}
				if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module "+module+"\n\ngo 1.22\n"), 0o644); err != nil {
					t.Fatal(err)
				}
				err := filepath.WalkDir(c.Source, func(path string, d os.DirEntry, err error) error {
					if err != nil || d.IsDir() || !strings.HasSuffix(path, ".cb") {
						return err
					}
					rel, _ := filepath.Rel(c.Source, path)
					to := filepath.Join(dir, strings.TrimSuffix(rel, ".cb")+".go")
					data, err := os.ReadFile(path)
					if err != nil {
						return err
					}
					if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
						return err
					}
					// A build line says the same in both languages, after a name of its own.
					data = bytes.ReplaceAll(data, []byte("//cb:build "), []byte("//go:build "))
					return os.WriteFile(to, data, 0o644)
				})
				if err != nil {
					t.Fatal(err)
				}
				target := "."
				if rel, err := filepath.Rel(c.Source, c.Target()[0]); err == nil && len(c.Target()) == 1 {
					target = "./" + filepath.ToSlash(rel)
				}
				cmd = exec.Command("go", "run", target)
				cmd.Env = append(os.Environ(), "GOFLAGS=-mod=mod", "GO111MODULE=on", "GOWORK=off", "GOPROXY=off")
			} else if err := os.WriteFile(filepath.Join(dir, "main.go"), text, 0o644); err != nil {
				t.Fatal(err)
			}
			cmd.Dir = dir
			cmd.Stdout, cmd.Stderr = &stdout, &stderr
			if err := cmd.Run(); err != nil {
				t.Fatalf("go run: %v\n%s", err, stderr.String())
			}
			if stderr.String() != string(want) {
				t.Errorf("Go prints something else than the case expects of cb:\n  go: %q\nwant: %q", stderr.String(), want)
			}
			if stdout.Len() != 0 {
				t.Errorf("Go wrote to standard output: %q", stdout.String())
			}
		})
	}
	fmt.Printf("compat: %d run cases compared with Go\n", compared)
	if compared == 0 {
		t.Errorf("no run case is marked as a Go program; the test checks nothing")
	}
}

// TestSanitize runs every run case built with AddressSanitizer, which stops a program
// at the first read or write outside what it owns, and reports at its end every
// allocation that was never freed. The support routines are written by hand in LLVM
// IR, where nothing else would notice such a mistake; and a free that the compiler
// left out, did twice or did too early shows here and nowhere else at run time.
//
// Use `just sanitize`. Without CB_SANITIZE the test is skipped.
func TestSanitize(t *testing.T) {
	if os.Getenv("CB_SANITIZE") == "" {
		t.Skip("the sanitizer suite is off; run `just sanitize`")
	}
	bin := os.Getenv("CB_BIN")
	if bin == "" {
		t.Fatal("CB_SANITIZE is set but CB_BIN is not")
	}
	shard := part(t)
	cases, err := golden.Discover("run")
	if err != nil {
		t.Fatal(err)
	}
	cases = inPart(shard, cases)
	run := runnerWith(bin, noLeftovers)
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			for _, problem := range golden.CheckRunWith(c, run, []string{"--sanitize=address"}) {
				t.Error(problem)
			}
			for _, problem := range golden.CheckRunWith(c, run, []string{"-O", "--sanitize=address"}) {
				t.Error("with -O: " + problem)
			}
		})
	}
	fmt.Printf("sanitize%s: %d run cases\n", ofPart(shard), len(cases))
}

// TestDocs runs what the README and the documentation in doc/ show. Every program in a
// block marked go is followed by a block that says what cb does with it: `$ cb run
// name.cb` and the exact output of the program, with the report where it ends with an
// error, or `$ cb build name.cb` and the exact messages with which the compiler rejects it. So an example that stops compiling, or a
// message that is quoted wrong, is caught here.
func TestDocs(t *testing.T) {
	whole(t)
	if os.Getenv("CB_GOLDEN") == "" {
		t.Skip("golden suite is off; run `just golden`")
	}
	run := runner(os.Getenv("CB_BIN"))
	files := []string{"../README.md"}
	err := filepath.WalkDir("../doc", func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && strings.HasSuffix(path, ".md") {
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	programs := 0
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		doc := strings.TrimPrefix(filepath.ToSlash(file), "../")
		blocks, err := fences(string(data))
		if err != nil {
			t.Errorf("%s: %v", doc, err)
			continue
		}
		for i, b := range blocks {
			if b.info != "go" {
				continue
			}
			if i+1 == len(blocks) || blocks[i+1].info != "" {
				t.Errorf("%s:%d: the program is not followed by a block that says what cb does with it", doc, b.line)
				continue
			}
			programs++
			checkShown(t, run, doc, b, blocks[i+1])
		}
	}
	if programs == 0 {
		t.Fatal("the documentation shows no program")
	}
	fmt.Printf("docs: %d programs in %d files\n", programs, len(files))
}

// fence is a fenced block of a Markdown file: the word after its opening backticks, the
// line it opens on, and its text.
type fence struct {
	info string
	line int
	text string
}

// fences returns the fenced blocks of a Markdown text, in order.
func fences(text string) ([]fence, error) {
	var out []fence
	lines := strings.Split(text, "\n")
	for i := 0; i < len(lines); i++ {
		if !strings.HasPrefix(lines[i], "```") {
			continue
		}
		j := i + 1
		for j < len(lines) && lines[j] != "```" {
			j++
		}
		if j == len(lines) {
			return nil, fmt.Errorf("the block that opens on line %d does not close", i+1)
		}
		out = append(out, fence{info: strings.TrimPrefix(lines[i], "```"), line: i + 1, text: strings.Join(lines[i+1:j], "\n") + "\n"})
		i = j
	}
	return out, nil
}

// checkShown holds a program of the documentation to the session shown after it: a
// program that is run writes exactly what the session says, and one that is built is
// rejected with exactly the messages the session quotes.
func checkShown(t *testing.T, run golden.Runner, doc string, program fence, session fence) {
	command, want, _ := strings.Cut(session.text, "\n")
	verb, name, _ := strings.Cut(strings.TrimPrefix(command, "$ cb "), " ")
	if !strings.HasPrefix(command, "$ cb ") || (verb != "run" && verb != "build") || !strings.HasSuffix(name, ".cb") || strings.ContainsAny(name, " /") {
		t.Errorf("%s:%d: the block after the program starts with %q, where `$ cb run name.cb` or `$ cb build name.cb` is expected", doc, session.line, command)
		return
	}
	dir := t.TempDir()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(program.text), 0o644); err != nil {
		t.Fatal(err)
	}
	if verb == "run" {
		res, err := run([]string{"run", path})
		if err != nil {
			t.Errorf("%s:%d: %s: %v", doc, program.line, name, err)
			return
		}
		// A program that ends with an error writes to both streams, and the session shows
		// the one after the other.
		if (res.Exit == 0) != (res.Stderr == "") || res.Stdout+res.Stderr != want {
			t.Errorf("%s:%d: the program %s: exit code %d\nstdout:\n%s\nstderr:\n%s\nthe documentation says:\n%s", doc, program.line, name, res.Exit, res.Stdout, res.Stderr, want)
		}
		return
	}
	res, err := run([]string{"build", "-o", filepath.Join(dir, strings.TrimSuffix(name, ".cb")), path})
	if err != nil {
		t.Errorf("%s:%d: %s: %v", doc, program.line, name, err)
		return
	}
	if said := strings.ReplaceAll(res.Stderr, path, name); res.Exit != 1 || said != want {
		t.Errorf("%s:%d: the rejected program %s: exit code %d\ngot:\n%s\nthe documentation says:\n%s", doc, program.line, name, res.Exit, said, want)
	}
}

// twoNames is a program that keeps two names for one map, as Go allows. The rules of
// ownership reject it: a map has one owner.
const twoNames = `package main

type index struct {
	words map[string]int
}

func main() {
	a := make(map[int]int)
	b := a
	for i := 0; i < 20; i++ {
		a[i] = i
	}
	for i := 100; i < 120; i++ {
		b[i] = i
	}
	delete(b, 0)
	a[500] = 1
	println(len(a), len(b))

	x := index{words: map[string]int{"one": 1}}
	y := x
	y.words["two"] = 2
	delete(x.words, "one")
	for k, v := range x.words {
		println(k, v)
	}
	println(len(x.words), len(y.words))
}
`

// TestTwoNamesForAMap: until ownership was checked, a copy of a map value was another
// name for the same map, and this program ran. A map has one owner now: `b := a` moves
// it, and the first use of `a` afterwards is refused, with the place of the move.
func TestTwoNamesForAMap(t *testing.T) {
	whole(t)
	if os.Getenv("CB_GOLDEN") == "" {
		t.Skip("golden suite is off; run `just golden`")
	}
	run := runner(os.Getenv("CB_BIN"))
	path := filepath.Join(t.TempDir(), "two_names.cb")
	if err := os.WriteFile(path, []byte(twoNames), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, flags := range [][]string{{"run"}, {"run", "-O"}} {
		res, err := run(append(flags, path))
		if err != nil {
			t.Fatal(err)
		}
		if res.Exit == 0 || res.Stdout != "" {
			t.Errorf("cb %s: the program ran: status %d, stdout %q", strings.Join(flags, " "), res.Exit, res.Stdout)
		}
		for _, want := range []string{"error[E0703]: `a` is used after it was moved", "`a` is moved here", "error[E0703]: `x.words` is used after `x` was moved"} {
			if !strings.Contains(res.Stderr, want) {
				t.Errorf("cb %s: no %q in:\n%s", strings.Join(flags, " "), want, res.Stderr)
			}
		}
	}
}

// largeFrame is a program with a function whose variables take 8 MB.
const largeFrame = `package main

func big(n int) int {
	var a [1000000]int
	a[n] = n
	return a[n] + a[0]
}

func main() {
	println(big(3))
}
`

// A frame of 2 GiB, which no stack holds.
const twoGigabytes = `package main

type Block [1 << 28]int

func big(n int) int {
	var a Block
	a[n] = n
	return a[n] + a[0]
}

func main() {
	println("before")
	println(big(3))
}
`

// TestLargeFrameIsReported: a function whose variables do not fit the stack ends the
// program with a message that names it, not with a signal and never by reaching other
// memory. The stack is the program's own: neither the limit that the system sets for the
// first thread of a program nor the environment, which lies on that stack, takes a part in
// the answer.
func TestLargeFrameIsReported(t *testing.T) {
	whole(t)
	if os.Getenv("CB_GOLDEN") == "" {
		t.Skip("golden suite is off; run `just golden`")
	}
	run := runner(os.Getenv("CB_BIN"))
	const small, note = "fatal error: stack overflow: `main.big` needs ", "note: a program that needs more stack is built with "
	for _, test := range []struct {
		name, source, stack string
		stdout, stderr      string
	}{
		{"large", largeFrame, "", "",
			small + "8000048 bytes of stack, and a goroutine may use 1 MB\n  at large.cb:3:1, in main.big\n  called from large.cb:10:10, in main.main\n" + note + "`--stack-size=8MB`\n"},
		{"large", largeFrame, "4MB", "",
			small + "8000048 bytes of stack, and a goroutine may use 4 MB\n  at large.cb:3:1, in main.big\n  called from large.cb:10:10, in main.main\n" + note + "`--stack-size=8MB`\n"},
		{"large", largeFrame, "8MB", "3\n", ""},
		{"two", twoGigabytes, "", "before\n",
			small + "2147483696 bytes of stack, and a goroutine may use 1 MB\n  at two.cb:5:1, in main.big\n  called from two.cb:13:10, in main.main\nnote: no stack is larger than 1 GB; keep the value on the heap, in a slice or behind `new`\n"},
		{"two", twoGigabytes, "1GB", "before\n",
			small + "2147483696 bytes of stack, and a goroutine may use 1 GB\n  at two.cb:5:1, in main.big\n  called from two.cb:13:10, in main.main\nnote: no stack is larger than 1 GB; keep the value on the heap, in a slice or behind `new`\n"},
	} {
		for _, optimize := range []string{"", "-O"} {
			t.Run(strings.Trim(test.name+" "+test.stack+optimize, " "), func(t *testing.T) {
				t.Parallel()
				dir := t.TempDir()
				path, program := filepath.Join(dir, test.name+".cb"), filepath.Join(dir, test.name)
				if err := os.WriteFile(path, []byte(test.source), 0o644); err != nil {
					t.Fatal(err)
				}
				args := []string{"build", "-o", program}
				if test.stack != "" {
					args = append(args, "--stack-size="+test.stack)
				}
				if optimize != "" {
					args = append(args, optimize)
				}
				if res, err := run(append(args, path)); err != nil || res.Exit != 0 {
					t.Fatalf("%v, status %d\n%s", err, res.Exit, res.Stderr)
				}
				status := 0
				if test.stderr != "" {
					status = 2
				}
				// The smallest stack a shell gives to a program, the usual one, and the
				// largest this user may ask for, which is no limit on Linux and 64 MB on
				// macOS (where asking for "unlimited" is refused, so the shell asks for its
				// hard limit); and an environment of 600 kB.
				for _, limit := range []string{"1024", "8192", "$(ulimit -H -s)"} {
					cmd := exec.Command("sh", "-c", "ulimit -s "+limit+" && exec \"$0\"", program)
					cmd.Env = os.Environ()
					for i := 0; i < 6 && limit == "8192"; i++ {
						cmd.Env = append(cmd.Env, "CB_TEST_FILL_"+strconv.Itoa(i)+"="+strings.Repeat("x", 100000))
					}
					var stdout, stderr bytes.Buffer
					cmd.Stdout, cmd.Stderr = &stdout, &stderr
					got := 0
					var exit *exec.ExitError
					if err := cmd.Run(); errors.As(err, &exit) {
						got = exit.ExitCode()
					} else if err != nil {
						t.Fatal(err)
					}
					if stdout.String() != test.stdout || stderr.String() != test.stderr || got != status {
						t.Errorf("a limit of %s: status %d, want %d\n stdout: %q\n   want: %q\n stderr: %q\n   want: %q", limit, got, status, stdout.String(), test.stdout, stderr.String(), test.stderr)
					}
				}
			})
		}
	}
}

// TestMain runs the tests of this package with no object files kept: every build starts
// clang, and nothing is left in the cache of the user. A build fails where a frame does not
// fit what the checks of the stack leave for it.
func TestMain(m *testing.M) {
	if err := os.Setenv("CB_FRAMES", "strict"); err != nil {
		panic(err)
	}
	if err := os.Setenv("CB_CACHE", "off"); err != nil {
		panic(err)
	}
	// On one thread goroutines take turns in the same order each time, where none is asked to give
	// its turn away after some time. TestThreads runs them on more, and asks them.
	for _, setting := range oneThread {
		name, value, _ := strings.Cut(setting, "=")
		if err := os.Setenv(name, value); err != nil {
			panic(err)
		}
	}
	os.Exit(m.Run())
}
