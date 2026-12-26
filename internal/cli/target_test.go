package cli

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestTargetFlag checks the flag --target and what it refuses (step 5d).
func TestTargetFlag(t *testing.T) {
	path := writeProgram(t, "package main\n\nfunc main() {\n\tprintln(\"hi\")\n}\n")
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"build", "--target=wasm64-wasip1", path}, "cb build: unknown target \"wasm64-wasip1\"; the one target besides this machine is wasm32-wasip1, and without --target cb builds for this machine\n"},
		{[]string{"build", "--target", "wasm32-wasip1", path}, "cb build: the target is part of the flag: write --target=wasm32-wasip1\n"},
		{[]string{"run", "--target=wasm32-wasip1", path}, "cb run: cb run runs the program on this machine and takes no --target: build a module with `cb build --target=wasm32-wasip1`, and run it under a WASI runtime, such as wasmtime or Node\n"},
		{[]string{"build", "--target=wasm32-wasip1", "--sanitize=address", path}, "cb build: --sanitize=address cannot build for wasm32-wasip1: AddressSanitizer does not support WebAssembly\n"},
		{[]string{"build", "--target=wasm32-wasip1", "--sanitize=thread", path}, "cb build: --sanitize=thread cannot build for wasm32-wasip1: ThreadSanitizer does not support WebAssembly\n"},
		{[]string{"build", "--sanitize=thread", "--sanitize=address", path}, "cb build: a program is built with one sanitizer: --sanitize=address and --sanitize=thread each keep notes of the same memory, so build it twice\n"},
		{[]string{"build", "--target=wasm32-wasip1", "--stack-size=1MB", path}, "cb build: --stack-size has no effect for wasm32-wasip1: the stack of a WebAssembly module is a part of its memory, and has 8MB\n"},
	} {
		res := Run(c.args)
		if res.Code != ExitUsage || !strings.HasPrefix(res.Stderr, c.want) {
			t.Errorf("%v: code %d, stderr %q", c.args, res.Code, res.Stderr)
		}
	}
}

// fakeSysroot makes a directory that the lookup takes for a WASI sysroot.
func fakeSysroot(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	lib := filepath.Join(dir, "lib", "wasm32-wasip1")
	if err := os.MkdirAll(lib, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(lib, "libc.a"), []byte{}, 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

// TestBuildManifestForWasm32 checks the clang command and the IR of a build for
// wasm32-wasip1: the sysroot, the stack first with its size, memory capped, the entry
// and the C library as wasi-libc has them, and the limit of the stack from the low end
// the link gives it, with the reserve, where the system's limit is asked for elsewhere.
func TestBuildManifestForWasm32(t *testing.T) {
	path := writeProgram(t, "package main\n\nfunc big(n int) int {\n\tvar room [1 << 14]int\n\troom[n] = n\n\treturn room[n]\n}\n\nfunc main() {\n\tm := map[string]int{\"a\": 1}\n\tprintln(\"hi\", len(m), 1.5, big(3))\n}\n")
	dir := filepath.Dir(path)
	out, manifest, sysroot := filepath.Join(dir, "prog.wasm"), filepath.Join(dir, "commands.txt"), fakeSysroot(t)
	t.Setenv("CB_CLANG", "")
	t.Setenv("CB_WASI_SYSROOT", sysroot)
	res := Run([]string{"build", "--target=wasm32-wasip1", "-O", "--manifest", manifest, "-o", out, path})
	if res.Code != ExitOK || res.Stderr != "" {
		t.Fatalf("got code %d, stderr %q", res.Code, res.Stderr)
	}
	command, err := os.ReadFile(manifest)
	if err != nil {
		t.Fatal(err)
	}
	want := "clang -Wno-override-module -mllvm -disable-postra-machine-sink --target=wasm32-wasip1 --sysroot=" + sysroot + " -O2 -Wl,--stack-first -Wl,-z,stack-size=8388608 -Wl,--max-memory=2147483648 -o " + out + " " + out + ".ll -lm\n"
	if string(command) != want {
		t.Errorf("manifest holds\n%q, want\n%q", command, want)
	}
	ir, err := os.ReadFile(out + ".ll")
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{"define i32 @__main_void()", "declare i32 @write(i32, ptr, i32)", "declare ptr @calloc(i32, i32)", "declare i32 @getentropy(ptr, i32)", "declare i32 @snprintf(ptr, i32, ptr, ...)", "icmp ugt i64 %n, 1073741824", "call void @cb.stack.room(", "%low = ptrtoint ptr @__stack_low to i64\n  %limit = add i64 %low, 262144\n"} {
		if !strings.Contains(string(ir), part) {
			t.Errorf("the IR lacks %q", part)
		}
	}
	for _, part := range []string{"@main()", "i64 @write(", "@calloc(i64", "@getrlimit", "@environ"} {
		if strings.Contains(string(ir), part) {
			t.Errorf("the IR holds %q", part)
		}
	}
}

// TestWasmToolchainDiagnostics: a missing sysroot, linker or compiler runtime is said
// in words of its own, with the package to install. A script stands in for clang.
func TestWasmToolchainDiagnostics(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand in for clang is a shell script")
	}
	path := writeProgram(t, "package main\n\nfunc main() {\n\tprintln(\"hi\")\n}\n")
	dir := filepath.Dir(path)
	out := filepath.Join(dir, "prog.wasm")

	t.Setenv("CB_WASI_SYSROOT", dir)
	res := Run([]string{"build", "--target=wasm32-wasip1", "-o", out, path})
	if res.Code != ExitError || !strings.HasPrefix(res.Stderr, "error[E0306]: `"+dir+"` is not a WASI sysroot\n") {
		t.Errorf("no sysroot: code %d, stderr %q", res.Code, res.Stderr)
	}

	t.Setenv("CB_WASI_SYSROOT", fakeSysroot(t))
	clang := filepath.Join(t.TempDir(), "clang")
	script := "#!/bin/sh\ncase \"$*\" in\n*--version*) echo 'clang version 23.1.5'; exit 0;;\n*-print-prog-name=wasm-ld*) echo \"$FAKE_LINKER\"; exit 0;;\n*-print-libgcc-file-name*) echo \"$FAKE_RUNTIME\"; exit 0;;\nesac\necho 'wasm-ld: error: cannot link' >&2\nexit 1\n"
	if err := os.WriteFile(clang, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CB_CLANG", clang)
	for _, c := range []struct {
		linker, runtime, want, help string
	}{
		{"wasm-ld-that-is-not-there", clang, "error[E0307]: clang has no linker for WebAssembly\n", "`apt install lld-23`"},
		{clang, filepath.Join(dir, "libclang_rt.builtins-wasm32.a"), "error[E0307]: clang has no compiler runtime for wasm32\n", "`apt install libclang-rt-23-dev-wasm32`"},
		{clang, clang, "error[E0303]: clang could not build the program\n", "please report this as a defect in cb"},
	} {
		t.Setenv("FAKE_LINKER", c.linker)
		t.Setenv("FAKE_RUNTIME", c.runtime)
		res := Run([]string{"build", "--target=wasm32-wasip1", "-o", out, path})
		if res.Code != ExitError || !strings.HasPrefix(res.Stderr, c.want) || !strings.Contains(res.Stderr, c.help) {
			t.Errorf("linker %s, runtime %s: code %d, stderr %q", c.linker, c.runtime, res.Code, res.Stderr)
		}
	}
}

// TestSizeLimitByTarget: a type of 8 GiB is a value like any other on this machine, and
// too large on wasm32, whose limit is 1 GiB.
func TestSizeLimitByTarget(t *testing.T) {
	path := writeProgram(t, "package main\n\ntype Grid [1 << 15][1 << 15]int\n\nfunc main() {\n\tg := new(Grid)\n\tprintln(len(*g))\n}\n")
	dir := filepath.Dir(path)
	t.Setenv("CB_CLANG", "")
	if res := Run([]string{"build", "--manifest", filepath.Join(dir, "m"), "-o", filepath.Join(dir, "p"), path}); res.Code != ExitOK {
		t.Errorf("for this machine: code %d, stderr %q", res.Code, res.Stderr)
	}
	res := Run([]string{"build", "--target=wasm32-wasip1", "--manifest", filepath.Join(dir, "m"), "-o", filepath.Join(dir, "p"), path})
	if res.Code != ExitError || !strings.HasPrefix(res.Stderr, "error[E0438]: values of type `[32768][32768]int` are too large for wasm32-wasip1\n") {
		t.Errorf("for wasm32: code %d, stderr %q", res.Code, res.Stderr)
	}
}
