package tests

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/target"
	"github.com/comeback-lang/comeback/internal/toolchain"
	"github.com/comeback-lang/comeback/tests/golden"
)

// wasiTools returns cb and a runner of modules under Node's WASI, for the tests of the
// target wasm32-wasip1 (step 5d). Without CB_WASI the tests are skipped. A machine with
// no WASI sysroot or no Node skips them too, unless CB_WASI is `required`, as in CI,
// where a missing tool must fail rather than pass by skipping.
func wasiTools(t *testing.T) (golden.Runner, golden.Runner) {
	t.Helper()
	mode := os.Getenv("CB_WASI")
	if mode == "" {
		t.Skip("the WASI suite is off; run `just wasi`")
	}
	bin := os.Getenv("CB_BIN")
	if bin == "" {
		t.Fatal("CB_WASI is set but CB_BIN is not")
	}
	missing := func(what string) {
		if mode == "required" {
			t.Fatal(what)
		}
		t.Skip(what)
	}
	if _, diags := toolchain.FindWASISysroot(); len(diags) > 0 {
		missing("no WASI sysroot: " + diags[0].Message + "; see `cb explain E0306`")
	}
	node, err := exec.LookPath("node")
	if err != nil {
		missing("no node on the path, which runs the modules")
	}
	script, err := filepath.Abs(filepath.Join("wasi", "run.mjs"))
	if err != nil {
		t.Fatal(err)
	}
	nodeRun := runner(node)
	module := func(args []string) (golden.Result, error) {
		// Node 22 calls the functions of its WASI from WebAssembly as fast API calls,
		// and those functions tell V8 of the memory they allocate. Once a program has
		// grown its memory far enough, that starts a garbage collection inside the
		// call, which cannot walk the stack there: Node dies of SIGSEGV in the middle
		// of a println. Without fast API calls the same functions are called the slow
		// way, where a collection is safe. Node 26 does not need the flag and accepts
		// it.
		return nodeRun(append([]string{"--no-warnings", "--no-turbo-fast-api-calls", script}, args...))
	}
	return runner(bin), module
}

// TestWasi builds every run case for wasm32-wasip1 and runs it under WASI, without and
// with optimization: it must give the output, the standard error and the exit status it
// gives on this machine. Use `just wasi`.
func TestWasi(t *testing.T) {
	run, module := wasiTools(t)
	shard := part(t)
	cases, err := golden.Discover("run")
	if err != nil {
		t.Fatal(err)
	}
	cases = inPart(shard, cases)
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			// The module is built in a folder of the case alone: a file and a
			// directory may have the same name, and the cases run side by side.
			dir := t.TempDir()
			for _, flags := range [][]string{{}, {"-O"}} {
				for _, problem := range golden.CheckRunWASI(c, run, module, flags, filepath.Join(dir, c.Name+".wasm")) {
					t.Error(strings.Join(flags, " ") + " " + problem)
				}
			}
		})
	}
	fmt.Printf("wasi%s: %d run cases\n", ofPart(shard), len(cases))
}

// TestWasiLimits runs what only wasm32 bounds. An allocation of more than 1 GiB gets no
// memory: without the bound, the size of this one, 4 GiB and 8 MiB, would wrap in 32
// bits to 8 MiB, and the write to its last row would land outside it. A frame that the
// runtime asks about and that does not fit ends with its message, as on this machine.
// A smaller frame that runs past the low end of the stack wraps the stack pointer to an
// address that the capped memory never reaches, and the module traps. That one reads its
// room where nothing tells the optimizer what is there, or -O would do without the room.
func TestWasiLimits(t *testing.T) {
	whole(t)
	run, module := wasiTools(t)
	cases := []struct {
		name, text, stderr string
		exit               int
	}{
		{"alloc", "package main\n\nfunc main() {\n\tn := 513\n\trows := make([][1 << 20]int, n)\n\trows[n-1][0] = 7\n\tprintln(rows[n-1][0])\n}\n",
			"fatal error: out of memory\n  at alloc.cb:5:10, in main.main\n", 2},
		{"frame", "package main\n\nfunc deep(n int) int {\n\tvar room [1 << 17]int\n\troom[n%7] = n\n\tif n == 0 {\n\t\treturn room[0]\n\t}\n\treturn deep(n-1) + room[n%7]\n}\n\nfunc main() {\n\tprintln(deep(100))\n}\n",
			"fatal error: stack overflow: `main.deep` needs 1048649 bytes of stack\n  at frame.cb:3:1, in main.deep\n", 2},
		{"small", "package main\n\nfunc deep(n int) int {\n\tvar room [7000]int\n\troom[n%7] = n\n\tif n == 0 {\n\t\treturn room[0]\n\t}\n\treturn deep(n-1) + room[n*31%7000]\n}\n\nfunc main() {\n\tprintln(deep(1000))\n}\n",
			"trap: memory access out of bounds\n", 3},
	}
	dir := t.TempDir()
	for _, c := range cases {
		for _, flags := range [][]string{{}, {"-O"}} {
			source := filepath.Join(dir, c.name+".cb")
			if err := os.WriteFile(source, []byte(c.text), 0o644); err != nil {
				t.Fatal(err)
			}
			wasm := filepath.Join(dir, c.name+".wasm")
			args := append([]string{"build", "--target=wasm32-wasip1", "-o", wasm}, flags...)
			built, err := run(append(args, source))
			if err != nil || built.Exit != 0 {
				t.Fatalf("%s %v: cb build: %v\n%s", c.name, flags, err, built.Stderr)
			}
			res, err := module([]string{wasm})
			if err != nil {
				t.Fatal(err)
			}
			// The position names the file, never the folder it was built in.
			if res.Exit != c.exit || res.Stderr != c.stderr || res.Stdout != "" {
				t.Errorf("%s %v: exit %d, stdout %q, stderr %q; want exit %d and stderr %q", c.name, flags, res.Exit, res.Stdout, res.Stderr, c.exit, c.stderr)
			}
		}
	}
}

// TestWasiExternMismatch builds a program whose `extern` declaration says other values
// than wasi-libc defines the function with. WebAssembly is the one target whose linker
// can tell: it links a trap in the place of the call and warns. cb must report that as
// an error at the declaration, with both signatures, and leave no module behind. A
// declaration that says what the library says, in the types of package `c`, builds.
func TestWasiExternMismatch(t *testing.T) {
	whole(t)
	run, module := wasiTools(t)
	dir := t.TempDir()
	build := func(name string, text string) (golden.Result, string) {
		source, wasm := filepath.Join(dir, name+".cb"), filepath.Join(dir, name+".wasm")
		if err := os.WriteFile(source, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		res, err := run([]string{"build", "--target=wasm32-wasip1", "-o", wasm, source})
		if err != nil {
			t.Fatal(err)
		}
		return res, wasm
	}
	program := func(declaration string) string {
		return "package main\n\nimport \"c\"\n\n" + declaration + "\n\nfunc main() {\n\tunsafe {\n\t\tprintln(int(labs(-5)), int(c.int(0)))\n\t}\n}\n"
	}
	res, wasm := build("wide", program("extern func labs(n int64) int64"))
	for _, want := range []string{
		"error[E0309]: the C function `labs` does not take and return what this declaration says\n",
		"5 | extern func labs(n int64) int64\n  | ^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^ declared here: the program calls it as `(i64) -> i64`\n",
		// The member of the library is named as its build named it: `labs.c.obj` in
		// one wasi-libc, `labs.o` in another.
		"note: the linker said: function signature mismatch: labs; the C library of wasm32-wasip1 (`libc.a(labs.",
		")`) defines it as `(i32) -> i32`\n",
		"cb: found 1 error; run `cb explain E0309` to read more about it\n",
	} {
		if !strings.Contains(res.Stderr, want) {
			t.Errorf("the report lacks %q:\n%s", want, res.Stderr)
		}
	}
	if res.Exit == 0 {
		t.Errorf("cb build exits with 0 for a call that would trap")
	}
	if _, err := os.Stat(wasm); err == nil {
		t.Errorf("the module that would trap was left behind")
	}
	res, wasm = build("right", program("extern func labs(n c.long) c.long"))
	if res.Exit != 0 || res.Stderr != "" {
		t.Fatalf("the declaration with `c.long`: exit %d\n%s", res.Exit, res.Stderr)
	}
	ran, err := module([]string{wasm})
	if err != nil {
		t.Fatal(err)
	}
	if ran.Exit != 0 || ran.Stdout != "5 0\n" {
		t.Errorf("the declaration with `c.long`: exit %d, stdout %q, stderr %q", ran.Exit, ran.Stdout, ran.Stderr)
	}
}

// TestWasiModule reads the module cb links: its memory may grow to 2 GiB and no further,
// and the stack comes first, so that every segment of data lies above it. Together they
// are what makes a stack pointer that runs past the low end of the stack trap.
func TestWasiModule(t *testing.T) {
	whole(t)
	run, _ := wasiTools(t)
	dir := t.TempDir()
	source := filepath.Join(dir, "hello.cb")
	if err := os.WriteFile(source, []byte("package main\n\nfunc main() {\n\tprintln(\"hello\")\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	wasm := filepath.Join(dir, "hello.wasm")
	built, err := run([]string{"build", "--target=wasm32-wasip1", "-o", wasm, source})
	if err != nil || built.Exit != 0 {
		t.Fatalf("cb build: %v\n%s", err, built.Stderr)
	}
	data, err := os.ReadFile(wasm)
	if err != nil {
		t.Fatal(err)
	}
	maxPages, lowest, err := readModule(data)
	if err != nil {
		t.Fatal(err)
	}
	if want := uint64(target.Wasm32.Memory / 65536); maxPages != want {
		t.Errorf("the memory may grow to %d pages, want %d", maxPages, want)
	}
	if lowest < uint64(target.Wasm32.Stack) {
		t.Errorf("a segment of data starts at %d, inside the stack of %d bytes", lowest, target.Wasm32.Stack)
	}
}

// readModule returns the most pages the memory of a module may grow to, and the lowest
// address a segment of its data starts at.
func readModule(data []byte) (uint64, uint64, error) {
	if len(data) < 8 || string(data[:4]) != "\x00asm" {
		return 0, 0, errors.New("not a WebAssembly module")
	}
	at := 8
	leb := func() uint64 {
		v, n := binary.Uvarint(data[at:])
		at += n
		return v
	}
	maxPages, lowest, found := uint64(0), uint64(1<<63), false
	for at < len(data) {
		id := data[at]
		at++
		size := int(leb())
		end := at + size
		switch id {
		case 5: // memory
			if leb() != 1 {
				return 0, 0, errors.New("the module has more than one memory")
			}
			flags := data[at]
			at++
			leb()
			if flags&1 == 0 {
				return 0, 0, errors.New("the memory of the module has no maximum")
			}
			maxPages = leb()
			found = true
		case 11: // data
			count := leb()
			for i := uint64(0); i < count; i++ {
				if mode := leb(); mode != 0 {
					return 0, 0, fmt.Errorf("a segment of data has the mode %d", mode)
				}
				if data[at] != 0x41 { // i32.const
					return 0, 0, errors.New("a segment of data starts at an address that is not a constant")
				}
				at++
				v, shift := int64(0), uint(0)
				for {
					b := data[at]
					at++
					v |= int64(b&0x7f) << shift
					shift += 7
					if b&0x80 == 0 {
						if shift < 64 && b&0x40 != 0 {
							v |= -1 << shift // signed LEB128: the sign bit is spread
						}
						break
					}
				}
				at++ // end
				lowest = min(lowest, uint64(uint32(v)))
				at += int(leb())
			}
		}
		at = end
	}
	if !found {
		return 0, 0, errors.New("the module has no memory of its own")
	}
	return maxPages, lowest, nil
}
