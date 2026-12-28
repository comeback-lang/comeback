package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// cb check reports what cb build reports, in both forms, and nothing for a correct
// program. It writes no file, and it looks for clang only where a header of C is imported:
// the tests name a clang that does not exist.
func TestCheck(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("CB_CLANG", filepath.Join(dir, "no-such-clang"))
	good := filepath.Join(dir, "good.cb")
	bad := filepath.Join(dir, "bad.cb")
	if err := os.WriteFile(good, []byte("package main\n\nfunc main() {\n\tx := []int{1}\n\tprintln(len(x))\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bad, []byte("package main\n\nfunc main() {\n\ts := []int{1}\n\tt := s\n\tprintln(len(s), len(t))\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	res := Run([]string{"check", good})
	if res.Code != ExitOK || res.Stdout != "" || res.Stderr != "" {
		t.Errorf("cb check of a correct program: code %d, stdout %q, stderr %q", res.Code, res.Stdout, res.Stderr)
	}
	for _, form := range [][]string{{}, {"--diagnostics=json"}} {
		args := append([]string{"check"}, form...)
		checked := Run(append(args, bad))
		args[0] = "build"
		built := Run(append(args, bad))
		if checked.Code != ExitError || checked.Stdout != "" || !strings.Contains(checked.Stderr, "E07") {
			t.Errorf("cb check %v of a program with a use after a move: code %d, stdout %q, stderr %q", form, checked.Code, checked.Stdout, checked.Stderr)
		}
		if checked.Stderr != built.Stderr || checked.Code != built.Code {
			t.Errorf("cb check %v and cb build %v differ:\n%s\n%s", form, form, checked.Stderr, built.Stderr)
		}
	}

	// Without clang, cb build of the correct program fails where cb check succeeds.
	if built := Run([]string{"build", good}); built.Code != ExitError || !strings.Contains(built.Stderr, "no-such-clang") {
		t.Errorf("cb build without clang: code %d, stderr %q", built.Code, built.Stderr)
	}
	// clang reads the headers, so a program with one is not checked without it.
	header := filepath.Join(t.TempDir(), "header.cb")
	if err := os.WriteFile(header, []byte("package main\n\nimport own \"own.h\"\n\nfunc main() {\n\tprintln(own.SIZE)\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if res := Run([]string{"check", header}); res.Code != ExitError || !strings.Contains(res.Stderr, "error[E0301]") || !strings.Contains(res.Stderr, "no-such-clang") {
		t.Errorf("cb check of a program with a header: code %d, stderr %q", res.Code, res.Stderr)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if strings.Join(names, " ") != "bad.cb good.cb" {
		t.Errorf("the directory holds %v after the checks, want only the two sources", names)
	}
}

// cb check checks a package that is not package main as a library, which cb build
// refuses as not a program; a package main is still held to having its function main.
func TestCheckLibrary(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("CB_CLANG", filepath.Join(dir, "no-such-clang"))
	files := map[string]string{
		"shelf/shelf.cb":   "package shelf\n\n// Count returns how many titles there are.\nfunc Count(titles []string) int {\n\treturn len(titles)\n}\n",
		"wrong/wrong.cb":   "package wrong\n\nfunc Twice(s []string) ([]string, []string) {\n\tt := s\n\treturn s, t\n}\n",
		"nomain/nomain.cb": "package main\n\nvar x = 1\n",
	}
	for name, text := range files {
		if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, form := range [][]string{{}, {"--diagnostics=json"}} {
		args := append([]string{"check"}, form...)
		if res := Run(append(args, "shelf")); res.Code != ExitOK || res.Stdout != "" || res.Stderr != "" {
			t.Errorf("cb check %v of a correct library: code %d, stdout %q, stderr %q", form, res.Code, res.Stdout, res.Stderr)
		}
		if res := Run(append(args, "wrong")); res.Code != ExitError || !strings.Contains(res.Stderr, "E0701") || strings.Contains(res.Stderr, "E0202") {
			t.Errorf("cb check %v of a library with a mistake: code %d, stderr %q", form, res.Code, res.Stderr)
		}
		if res := Run(append(args, "nomain")); res.Code != ExitError || !strings.Contains(res.Stderr, "E0203") {
			t.Errorf("cb check %v of package main without main: code %d, stderr %q", form, res.Code, res.Stderr)
		}
	}
	if built := Run([]string{"build", "shelf"}); built.Code != ExitError || !strings.Contains(built.Stderr, "error[E0202]") {
		t.Errorf("cb build of a library: code %d, stderr %q", built.Code, built.Stderr)
	}
}
