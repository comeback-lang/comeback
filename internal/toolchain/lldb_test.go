package toolchain

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/diag"
)

// TestFindLLDB checks which debugger is found where several are installed.
func TestFindLLDB(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("macOS has a debugger of its own, which is asked for first")
	}
	dir := t.TempDir()
	at := func(name string) string {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		return path
	}
	// The folders of a Debian with two releases of LLVM, whose programs are links with the number behind the name.
	for _, name := range []string{"llvm-22/clang", "llvm-22/lldb", "llvm-22/lldb-dap", "system/lldb", "system/lldb-dap", "alone/clang", "alone/lldb", "only/lldb"} {
		if err := os.WriteFile(at(name), []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for link, to := range map[string]string{"bin/clang-22": "llvm-22/clang", "bin/lldb-22": "llvm-22/lldb", "bin/lldb-dap-22": "llvm-22/lldb-dap", "linked/clang": "llvm-22/clang"} {
		if err := os.Symlink(at(to), at(link)); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		name  string
		path  string // the folders that are looked through
		clang string
		lldb  string
		want  string // what a terminal gets
		dap   string // and an editor
	}{
		{"beside the clang that is named", "system:bin", "clang-22", "", "bin/lldb-22", "bin/lldb-dap-22"},
		{"beside the clang of the path", "linked:system", "", "", "llvm-22/lldb", "llvm-22/lldb-dap"},
		{"on the path", "system", "", "", "system/lldb", "system/lldb-dap"},
		{"named", "linked:system:bin", "", "lldb-22", "bin/lldb-22", "bin/lldb-dap-22"},
		{"the program for an editor lies elsewhere", "alone:system", "", "", "alone/lldb", "system/lldb-dap"},
		{"no program for an editor", "only", "", "", "only/lldb", ""},
		{"none", "nowhere", "", "", "", ""},
		{"a name that leads nowhere", "system", "", "lldb-9", "", ""},
	} {
		folders := []string{}
		for _, folder := range strings.Split(c.path, ":") {
			folders = append(folders, filepath.Join(dir, folder))
		}
		t.Setenv("PATH", strings.Join(folders, ":"))
		t.Setenv(ClangVariable, c.clang)
		t.Setenv(LLDBVariable, c.lldb)
		for _, forEditor := range []bool{false, true} {
			want := c.want
			if forEditor {
				want = c.dap
			}
			if want != "" {
				want = filepath.Join(dir, want)
			}
			got, diags := FindLLDB(forEditor)
			if got != want {
				t.Errorf("%s, for an editor %v: %q and not %q", c.name, forEditor, got, want)
			}
			if (got == "") != (len(diags) == 1 && diags[0].Code == diag.DebuggerNotFound && len(diags[0].Help) == 1) {
				t.Errorf("%s, for an editor %v: %q and %v", c.name, forEditor, got, diags)
			}
		}
	}
}
