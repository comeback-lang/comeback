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
	if p := CheckRun(c, fake(Result{Stdout: "Hullo\n"}), false); len(p) != 1 {
		t.Errorf("wrong output: got %d problems, want 1: %v", len(p), p)
	}
	if p := CheckRun(c, fake(Result{Stdout: "Hello\n", Exit: 3}), false); len(p) != 1 {
		t.Errorf("wrong exit code: got %d problems, want 1: %v", len(p), p)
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
