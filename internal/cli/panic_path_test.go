package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeTree writes files below a new directory and returns the directory.
func writeTree(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, text := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// buildIR builds a program with --manifest, so that clang never runs, and returns the
// LLVM IR it wrote.
func buildIR(t *testing.T, args ...string) string {
	t.Helper()
	dir := t.TempDir()
	out := filepath.Join(dir, "prog")
	full := append([]string{"build", "--manifest", filepath.Join(dir, "commands.txt"), "-o", out}, args...)
	res := Run(full)
	if res.Code != ExitOK || res.Stderr != "" {
		t.Fatalf("cb %v: code %d, stderr %q", full, res.Code, res.Stderr)
	}
	ir, err := os.ReadFile(out + ".ll")
	if err != nil {
		t.Fatal(err)
	}
	return string(ir)
}

// TestPanicPositionsNameNoFolder checks the ruling of 2026-12-14 on the path a panic
// names: the position of a panic names its file below the root of the module, or by
// its name in its directory where there is no cb.mod, whatever path cb was given and
// whatever the working directory is. So a built program holds no folder of the machine
// that built it, and the same sources build to the same IR in any folder, for this
// machine and for wasm32.
func TestPanicPositionsNameNoFolder(t *testing.T) {
	module := map[string]string{
		"cb.mod":          "module example.com/app\n\ncb 0.1\n",
		"cmd/app/main.cb": "package main\n\nimport \"example.com/app/store\"\n\nfunc main() {\n\txs := []int{1}\n\tn := store.At(1)\n\tprintln(xs[n])\n}\n",
		"store/item.cb":   "package store\n\nfunc At(i int) int {\n\txs := []int{1, 2}\n\treturn xs[i+5]\n}\n",
	}
	first, second := writeTree(t, module), writeTree(t, module)
	t.Setenv("CB_WASI_SYSROOT", fakeSysroot(t))
	for _, flags := range [][]string{nil, {"--target=wasm32-wasip1"}} {
		// From outside the module, by an absolute path.
		a := buildIR(t, append(flags, filepath.Join(first, "cmd", "app"))...)
		// From inside the module, by a relative path, in another folder.
		t.Chdir(filepath.Join(second, "cmd"))
		b := buildIR(t, append(flags, "app")...)
		if a != b {
			t.Errorf("%v: the same module built in two folders gives two IR texts", flags)
		}
		for _, want := range []string{"  at cmd/app/main.cb:8:", "  at store/item.cb:5:"} {
			if !strings.Contains(a, want) {
				t.Errorf("%v: the IR has no position %q", flags, want)
			}
		}
		for _, folder := range []string{first, second, os.TempDir()} {
			if strings.Contains(a, folder) || strings.Contains(b, folder) {
				t.Errorf("%v: the IR holds the folder %q", flags, folder)
			}
		}
	}

	// Without a cb.mod: one file, or the files of a directory, named by their name.
	loose := writeTree(t, map[string]string{
		"a.cb": "package main\n\nfunc main() {\n\tprintln(at([]int{1}, 3))\n}\n",
		"b.cb": "package main\n\nfunc at(xs []int, i int) int {\n\treturn xs[i]\n}\n",
	})
	for _, args := range [][]string{{loose}, {filepath.Join(loose, "a.cb"), filepath.Join(loose, "b.cb")}} {
		ir := buildIR(t, args...)
		if !strings.Contains(ir, "  at b.cb:4:") || strings.Contains(ir, loose) {
			t.Errorf("%v: the IR names b.cb otherwise than by its name", args)
		}
	}
}
