package golden

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func fake(res Result) Runner {
	return func(args []string) (Result, error) { return res, nil }
}

func TestDiscover(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "b.cb", "")
	write(t, dir, "a.cb", "")
	write(t, dir, "a.out", "")
	write(t, dir, "notes.txt", "")
	cases, err := Discover(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(cases) != 2 || cases[0].Name != "a" || cases[1].Name != "b" {
		t.Errorf("got %+v, want cases a and b in order", cases)
	}
}

// TestDiscoverMakesWhatTheFolderMadeHolds: a file below `made` is written into its case
// under the name its path stands for, a second discovery finds it there, and a name that
// writes no code point is an error.
func TestDiscoverMakesWhatTheFolderMadeHolds(t *testing.T) {
	dir := t.TempDir()
	kept := filepath.Join(dir, "form", MadeDir, "u{U+0308}ber")
	if err := os.MkdirAll(kept, 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, kept, "far.cb", "package far\n")
	made := filepath.Join(dir, "form", "u\u0308ber", "far.cb")
	for range 2 {
		cases, err := Discover(dir)
		if err != nil {
			t.Fatal(err)
		}
		if len(cases) != 1 || !cases[0].Dir || cases[0].Name != "form" {
			t.Fatalf("got %+v, want the one directory case", cases)
		}
		if text, err := os.ReadFile(made); err != nil || string(text) != "package far\n" {
			t.Fatalf("the file was not made: %q, %v", text, err)
		}
	}
	entries, err := os.ReadDir(filepath.Dir(made))
	if err != nil || len(entries) != 1 {
		t.Errorf("the folder that was made holds %d entries, want the one file: %v", len(entries), err)
	}

	if err := os.MkdirAll(filepath.Join(dir, "bad", MadeDir, "{U+FFFFFF}"), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "bad", MadeDir, "{U+FFFFFF}"), "far.cb", "")
	if _, err := Discover(dir); err == nil || !strings.Contains(err.Error(), "names no code point") {
		t.Errorf("a name that writes no code point: got %v, want an error that says so", err)
	}
}

func TestDiscoverMissingDirectoryIsEmpty(t *testing.T) {
	cases, err := Discover(filepath.Join(t.TempDir(), "absent"))
	if err != nil || len(cases) != 0 {
		t.Errorf("got %v, %v; want no cases and no error", cases, err)
	}
}

func TestCheckRun(t *testing.T) {
	dir := t.TempDir()
	c := Case{Name: "hello", Source: write(t, dir, "hello.cb", "")}
	write(t, dir, "hello.out", "Hello\n")

	if p := CheckRun(c, fake(Result{Stdout: "Hello\n"}), false); len(p) != 0 {
		t.Errorf("matching output reported problems: %v", p)
	}
	// Each case runs twice, without and with optimization, and each run is held to
	// the expectations.
	if p := CheckRun(c, fake(Result{Stdout: "Hullo\n"}), false); len(p) != 2 || !strings.HasPrefix(p[1], "with -O: ") {
		t.Errorf("wrong output: got %d problems, want 2: %v", len(p), p)
	}
	if p := CheckRun(c, fake(Result{Stdout: "Hello\n", Exit: 3}), false); len(p) != 2 {
		t.Errorf("wrong exit code: got %d problems, want 2: %v", len(p), p)
	}
	if p := CheckRun(c, fake(Result{Stdout: "Hello\n", Stderr: "oops\n"}), false); len(p) != 2 {
		t.Errorf("unexpected standard error: got %d problems, want 2: %v", len(p), p)
	}
	onlyOptimized := func(args []string) (Result, error) {
		if len(args) > 1 && args[1] == "-O" {
			return Result{Stdout: "Hullo\n"}, nil
		}
		return Result{Stdout: "Hello\n"}, nil
	}
	if p := CheckRun(c, onlyOptimized, false); len(p) != 1 || !strings.HasPrefix(p[0], "with -O: ") {
		t.Errorf("a run that differs only with -O: got %v", p)
	}

	write(t, dir, "hello.stderr", "panic: no\n")
	if p := CheckRun(c, fake(Result{Stdout: "Hello\n", Stderr: "panic: no\n"}), false); len(p) != 0 {
		t.Errorf("expected standard error reported problems: %v", p)
	}
	if p := CheckRun(c, fake(Result{Stdout: "Hello\n"}), false); len(p) != 2 {
		t.Errorf("missing standard error: got %d problems, want 2: %v", len(p), p)
	}
	if err := os.Remove(filepath.Join(dir, "hello.stderr")); err != nil {
		t.Fatal(err)
	}

	write(t, dir, "hello.exit", "3\n")
	if p := CheckRun(c, fake(Result{Stdout: "Hello\n", Exit: 3}), false); len(p) != 0 {
		t.Errorf("expected exit code reported problems: %v", p)
	}
}

func TestCheckRunMissingExpectation(t *testing.T) {
	dir := t.TempDir()
	c := Case{Name: "x", Source: write(t, dir, "x.cb", "")}
	p := CheckRun(c, fake(Result{}), false)
	if len(p) != 1 || !strings.HasPrefix(p[0], "missing expectation") {
		t.Errorf("got %v, want one missing expectation problem", p)
	}
}

func TestCheckRunUpdate(t *testing.T) {
	dir := t.TempDir()
	c := Case{Name: "x", Source: write(t, dir, "x.cb", "")}
	if p := CheckRun(c, fake(Result{Stdout: "new\n", Exit: 2}), true); len(p) != 0 {
		t.Fatalf("update reported problems: %v", p)
	}
	if p := CheckRun(c, fake(Result{Stdout: "new\n", Exit: 2}), false); len(p) != 0 {
		t.Errorf("after update the same result reported problems: %v", p)
	}
	if p := CheckRun(c, fake(Result{Stdout: "new\n"}), true); len(p) != 0 {
		t.Fatalf("second update reported problems: %v", p)
	}
	if _, err := os.Stat(filepath.Join(dir, "x.exit")); !os.IsNotExist(err) {
		t.Errorf("update with exit code 0 left x.exit behind")
	}
	if p := CheckRun(c, fake(Result{Stdout: "new\n", Stderr: "panic: x\n", Exit: 2}), true); len(p) != 0 {
		t.Fatalf("update with standard error reported problems: %v", p)
	}
	if data, err := os.ReadFile(filepath.Join(dir, "x.stderr")); err != nil || string(data) != "panic: x\n" {
		t.Errorf("update did not write x.stderr: %q, %v", data, err)
	}
	if p := CheckRun(c, fake(Result{Stdout: "new\n"}), true); len(p) != 0 {
		t.Fatalf("third update reported problems: %v", p)
	}
	if _, err := os.Stat(filepath.Join(dir, "x.stderr")); !os.IsNotExist(err) {
		t.Errorf("update without standard error left x.stderr behind")
	}
}

func TestCheckFail(t *testing.T) {
	dir := t.TempDir()
	c := Case{Name: "bad", Source: write(t, dir, "bad.cb", "")}
	message := "error[E0101]: boom\n  at bad.cb:1:1\n  |\n1 | x\n  | ^ here\n"
	write(t, dir, "bad.err", message)
	bin := filepath.Join(dir, "out")
	good := Result{Stderr: message, Exit: 1}

	if p := CheckFail(c, fake(good), bin, false); len(p) != 0 {
		t.Errorf("matching output reported problems: %v", p)
	}
	wrongText := Result{Stderr: strings.Replace(message, "boom", "bang", 1), Exit: 1}
	if p := CheckFail(c, fake(wrongText), bin, false); len(p) != 1 {
		t.Errorf("wrong headline: got %d problems, want 1: %v", len(p), p)
	}
	wrongLabel := Result{Stderr: strings.Replace(message, "^ here", "^ there", 1), Exit: 1}
	if p := CheckFail(c, fake(wrongLabel), bin, false); len(p) != 1 {
		t.Errorf("wrong label: got %d problems, want 1: %v", len(p), p)
	}
	wrongMark := Result{Stderr: strings.Replace(message, "| ^ here", "|  ^ here", 1), Exit: 1}
	if p := CheckFail(c, fake(wrongMark), bin, false); len(p) != 1 {
		t.Errorf("mark one column off: got %d problems, want 1: %v", len(p), p)
	}
	write(t, dir, "linked.err", message+"note: the linker said: ...\n")
	linked := Case{Name: "linked", Source: write(t, dir, "linked.cb", "")}
	for _, words := range []string{"undefined symbol: _x", "a.o:(.text+0x7): undefined reference to `x'"} {
		if p := CheckFail(linked, fake(Result{Stderr: message + "note: the linker said: " + words + "\n", Exit: 1}), bin, false); len(p) != 0 {
			t.Errorf("the words of a linker reported problems: %v", p)
		}
	}
	extra := Result{Stderr: message + "stray line\n", Exit: 1}
	if p := CheckFail(c, fake(extra), bin, false); len(p) != 1 {
		t.Errorf("extra output: got %d problems, want 1: %v", len(p), p)
	}
	wrongExit := Result{Stderr: message, Exit: 0}
	if p := CheckFail(c, fake(wrongExit), bin, false); len(p) != 1 {
		t.Errorf("wrong exit code: got %d problems, want 1: %v", len(p), p)
	}
	onStdout := Result{Stderr: message, Stdout: "hello\n", Exit: 1}
	if p := CheckFail(c, fake(onStdout), bin, false); len(p) != 1 {
		t.Errorf("output on standard output: got %d problems, want 1: %v", len(p), p)
	}

	write(t, dir, "out", "")
	if p := CheckFail(c, fake(good), bin, false); len(p) != 1 {
		t.Errorf("leftover binary: got %d problems, want 1: %v", len(p), p)
	}
}

func TestCheckFailUpdate(t *testing.T) {
	dir := t.TempDir()
	c := Case{Name: "bad", Source: write(t, dir, "bad.cb", "")}
	message := "error[E0101]: boom\n\ncb: found 1 error\n"
	if p := CheckFail(c, fake(Result{Stderr: message, Exit: 1}), filepath.Join(dir, "out"), true); len(p) != 0 {
		t.Fatalf("update reported problems: %v", p)
	}
	data, err := os.ReadFile(filepath.Join(dir, "bad.err"))
	if err != nil || string(data) != message {
		t.Errorf("update wrote %q, %v", data, err)
	}
}

// writesMIR is a runner that behaves like `cb build --emit-mir`: it writes the text
// beside the output the command line names.
func writesMIR(t *testing.T, text string, res Result) Runner {
	return func(args []string) (Result, error) {
		for i, arg := range args {
			if arg == "-o" && i+1 < len(args) && res.Exit == 0 {
				if err := os.WriteFile(args[i+1]+".mir", []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
			}
		}
		return res, nil
	}
}

func TestCheckMIR(t *testing.T) {
	dir := t.TempDir()
	c := Case{Name: "gcd", Source: write(t, dir, "gcd.cb", "")}
	write(t, dir, "gcd.mir", "func main.main() {\n}\n")

	if p := CheckMIR(c, writesMIR(t, "func main.main() {\n}\n", Result{}), t.TempDir(), false); len(p) != 0 {
		t.Errorf("matching MIR reported problems: %v", p)
	}
	if p := CheckMIR(c, writesMIR(t, "func main.other() {\n}\n", Result{}), t.TempDir(), false); len(p) != 1 || !strings.HasPrefix(p[0], "MIR:") {
		t.Errorf("different MIR: got %v", p)
	}
	if p := CheckMIR(c, writesMIR(t, "", Result{Exit: 1, Stderr: "error[E0201]: no\n"}), t.TempDir(), false); len(p) != 1 || !strings.Contains(p[0], "did not accept the program") {
		t.Errorf("a program the compiler rejects: got %v", p)
	}
	if p := CheckMIR(c, fake(Result{}), t.TempDir(), false); len(p) != 1 || !strings.Contains(p[0], "wrote no MIR") {
		t.Errorf("a compiler that writes nothing: got %v", p)
	}

	// The command asks for the MIR and keeps clang out of it.
	var seen []string
	spy := func(args []string) (Result, error) {
		seen = args
		return writesMIR(t, "func main.main() {\n}\n", Result{})(args)
	}
	CheckMIR(c, spy, t.TempDir(), false)
	if line := strings.Join(seen, " "); !strings.HasPrefix(line, "build --emit-mir --manifest ") || !strings.HasSuffix(line, " "+c.Source) {
		t.Errorf("the command was %q", line)
	}

	// Update rewrites the expectation.
	if p := CheckMIR(c, writesMIR(t, "func main.new() {\n}\n", Result{}), t.TempDir(), true); len(p) != 0 {
		t.Errorf("update reported problems: %v", p)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "gcd.mir")); string(got) != "func main.new() {\n}\n" {
		t.Errorf("update left %q", got)
	}
	missing := Case{Name: "none", Source: write(t, dir, "none.cb", "")}
	if p := CheckMIR(missing, writesMIR(t, "x\n", Result{}), t.TempDir(), false); len(p) != 1 || !strings.HasPrefix(p[0], "missing expectation") {
		t.Errorf("a case without an expectation: got %v", p)
	}
}

func TestCheckRunWith(t *testing.T) {
	dir := t.TempDir()
	c := Case{Name: "hello", Source: write(t, dir, "hello.cb", "")}
	write(t, dir, "hello.out", "Hello\n")
	var seen []string
	spy := func(args []string) (Result, error) {
		seen = args
		return Result{Stdout: "Hello\n"}, nil
	}
	if p := CheckRunWith(c, spy, []string{"--sanitize=address"}); len(p) != 0 {
		t.Errorf("matching output reported problems: %v", p)
	}
	if want := "run --sanitize=address " + c.Source; strings.Join(seen, " ") != want {
		t.Errorf("the command was %q, want %q", strings.Join(seen, " "), want)
	}
	if p := CheckRunWith(c, fake(Result{Stdout: "Hello\n", Stderr: "==1==ERROR: AddressSanitizer\n", Exit: 1}), []string{"--sanitize=address"}); len(p) != 2 {
		t.Errorf("a run the sanitizer stopped: got %v", p)
	}
}
