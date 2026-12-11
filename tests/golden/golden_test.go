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

func TestParseDiagnostics(t *testing.T) {
	stderr := "tests/fail/a.cb:3:5: error[E0101]: expected `)`, found `}`\n" +
		"\n" +
		"some stray line\n" +
		"/abs/path/b.cb:10:1: error[E0201]: undefined: foo\n"
	got := ParseDiagnostics(stderr)
	want := []string{
		"3:5: E0101: expected `)`, found `}`",
		"?: some stray line",
		"10:1: E0201: undefined: foo",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestCheckFail(t *testing.T) {
	dir := t.TempDir()
	c := Case{Name: "bad", Source: write(t, dir, "bad.cb", "")}
	write(t, dir, "bad.err", "1:1: E0101: boom\n")
	bin := filepath.Join(dir, "out")
	good := Result{Stderr: "bad.cb:1:1: error[E0101]: boom\n", Exit: 1}

	if p := CheckFail(c, fake(good), bin, false); len(p) != 0 {
		t.Errorf("matching diagnostics reported problems: %v", p)
	}
	wrongText := Result{Stderr: "bad.cb:1:1: error[E0101]: bang\n", Exit: 1}
	if p := CheckFail(c, fake(wrongText), bin, false); len(p) != 1 {
		t.Errorf("wrong message: got %d problems, want 1: %v", len(p), p)
	}
	wrongPos := Result{Stderr: "bad.cb:1:2: error[E0101]: boom\n", Exit: 1}
	if p := CheckFail(c, fake(wrongPos), bin, false); len(p) != 1 {
		t.Errorf("wrong position: got %d problems, want 1: %v", len(p), p)
	}
	wrongExit := Result{Stderr: good.Stderr, Exit: 0}
	if p := CheckFail(c, fake(wrongExit), bin, false); len(p) != 1 {
		t.Errorf("wrong exit code: got %d problems, want 1: %v", len(p), p)
	}

	write(t, dir, "out", "")
	if p := CheckFail(c, fake(good), bin, false); len(p) != 1 {
		t.Errorf("leftover binary: got %d problems, want 1: %v", len(p), p)
	}
}
