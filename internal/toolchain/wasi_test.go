package toolchain

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// sysrootIn makes a directory that holds wasi-libc under the name triple, as far as
// the lookup can tell.
func sysrootIn(t *testing.T, triple string) string {
	t.Helper()
	dir := t.TempDir()
	lib := filepath.Join(dir, "lib", triple)
	if err := os.MkdirAll(lib, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(lib, "libc.a"), []byte{}, 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestFindSysroot(t *testing.T) {
	empty := t.TempDir()
	current, older := sysrootIn(t, "wasm32-wasip1"), sysrootIn(t, "wasm32-wasi")

	// The places are tried in order; a sysroot of an older wasi-libc keeps its
	// libraries under the older name, which clang is then given.
	if got, diags := findSysroot("", []string{empty, older, current}); len(diags) != 0 || got.Path != older || got.Triple != "wasm32-wasi" {
		t.Errorf("found %+v, %v", got, diags)
	}
	if got, diags := findSysroot("", []string{current}); len(diags) != 0 || got.Triple != "wasm32-wasip1" {
		t.Errorf("found %+v, %v", got, diags)
	}

	// A directory that is named is the only one tried.
	if got, diags := findSysroot(current, []string{older}); len(diags) != 0 || got.Path != current {
		t.Errorf("found %+v, %v", got, diags)
	}
	_, diags := findSysroot(empty, []string{current})
	if len(diags) != 1 || diags[0].Code != "E0306" || diags[0].Message != "`"+empty+"` is not a WASI sysroot" || !strings.Contains(diags[0].Notes[0], "lib/wasm32-wasip1/libc.a") {
		t.Errorf("a named directory without wasi-libc gives %+v", diags)
	}

	// The wasi-libc of Debian and Ubuntu makes /usr the sysroot, with the older name;
	// it is tried after every place that holds a sysroot of its own.
	if last := wasiSysroots[len(wasiSysroots)-1]; last != "/usr" {
		t.Errorf("the last place tried is %s, want /usr", last)
	}

	// None at all: the message says where cb looked and how to install one.
	_, diags = findSysroot("", []string{empty})
	if len(diags) != 1 || diags[0].Code != "E0306" || diags[0].Message != "the WASI sysroot was not found" || !strings.Contains(diags[0].Notes[0], empty) || !strings.Contains(diags[0].Help[0], "apt install wasi-libc") {
		t.Errorf("no sysroot gives %+v", diags)
	}
}
