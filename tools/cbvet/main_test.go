package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeModule lays out a throwaway module and makes it the working directory.
func writeModule(t *testing.T, files map[string]string) {
	t.Helper()
	dir := t.TempDir()
	files["go.mod"] = "module example.com/probe\n\ngo 1.27\n"
	for name, content := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(dir)
}

func TestRunCleanModule(t *testing.T) {
	writeModule(t, map[string]string{
		"clean/clean.go": "package clean\n\nfunc One() int { return 1 }\n",
		// Tooling and tests are never converted, so their violations do not count.
		"tools/gen/gen.go":   "package gen\n\nfunc Spawn() { go func() {}() }\n",
		"tests/help/help.go": "package help\n\nvar Count int\n\nfunc Bump() { Count++ }\n",
		"clean/clean_test.go": "package clean\n\nimport \"testing\"\n\n" +
			"func TestOne(t *testing.T) { go func() {}() }\n",
	})
	var stdout, stderr strings.Builder
	code := run([]string{"./..."}, &stdout, &stderr)
	if code != 0 || stdout.String() != "cbvet: 1 packages are Convertible Go\n" {
		t.Errorf("code %d\nstdout: %s\nstderr: %s", code, stdout.String(), stderr.String())
	}
}

func TestRunReportsFilesItCannotTypeCheck(t *testing.T) {
	writeModule(t, map[string]string{
		"bad/bad.go": "package bad\n\nimport \"os\"\n\nvar Args = os.Args\n",
		// Listed as a cgo file or as an ignored file, depending on whether cgo is enabled.
		"bad/cgo.go": "package bad\n\nimport \"C\"\n",
		// Excluded by its file name on every platform cbvet runs on.
		"bad/other_plan9.go": "package bad\n\nimport \"reflect\"\n\nvar K reflect.Kind\n",
		"asm/asm.go":         "package asm\n\nfunc Add(a, b int) int\n",
		"asm/add.s":          "// placeholder\n",
		"internal/host/h.go": "package host\n\nimport \"os\"\n\nfunc Args() []string { return os.Args }\n",
		// What only one package may import is known in a file for another system too.
		"internal/host/h_plan9.go": "package host\n\nimport \"syscall\"\n\nvar Name = syscall.Getpid\n",
		"bad/more_plan9.go":        "package bad\n\nimport \"syscall\"\n\nvar Name = syscall.Getpid\n",
	})
	var stdout, stderr strings.Builder
	code := run([]string{"./..."}, &stdout, &stderr)
	if code != 1 {
		t.Fatalf("code %d, want 1\nstdout: %s\nstderr: %s", code, stdout.String(), stderr.String())
	}
	want := []string{
		`asm/add.s:1:1: CG12: assembly files are not Convertible Go`,
		`bad/bad.go:3:8: CG01: import "os": only internal/host may use it`,
		`bad/cgo.go:3:8: CG01: import "C": cgo is not Convertible Go`,
		`bad/more_plan9.go:3:8: CG01: import "syscall": only internal/host may use it`,
		`bad/other_plan9.go:3:8: CG01: import "reflect": reflect is not Convertible Go`,
	}
	got := strings.Split(strings.TrimSpace(stdout.String()), "\n")
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("findings differ\n got:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
