package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/diag"
)

func TestVersion(t *testing.T) {
	res := Run([]string{"version"})
	if res.Code != ExitOK || res.Stderr != "" {
		t.Fatalf("version: code %d, stderr %q", res.Code, res.Stderr)
	}
	want := regexp.MustCompile(`^cb version \S+ [a-z0-9]+/[a-z0-9]+\n$`)
	if !want.MatchString(res.Stdout) {
		t.Errorf("version output %q does not match %s", res.Stdout, want)
	}
}

func TestVersionRejectsArguments(t *testing.T) {
	res := Run([]string{"version", "extra"})
	if res.Code != ExitUsage || res.Stdout != "" {
		t.Errorf("got code %d, stdout %q", res.Code, res.Stdout)
	}
}

func TestNoArgumentsPrintsUsageAsError(t *testing.T) {
	res := Run([]string{})
	if res.Code != ExitUsage || res.Stdout != "" || !strings.Contains(res.Stderr, "Usage:") {
		t.Errorf("got code %d, stdout %q, stderr %q", res.Code, res.Stdout, res.Stderr)
	}
}

func TestHelp(t *testing.T) {
	for _, arg := range []string{"help", "-h", "--help"} {
		res := Run([]string{arg})
		if res.Code != ExitOK || res.Stderr != "" || res.Stdout != Usage() {
			t.Errorf("%s: got code %d, stderr %q", arg, res.Code, res.Stderr)
		}
	}
}

func TestUsageListsEveryCommand(t *testing.T) {
	usage := Usage()
	for _, c := range commands {
		if !strings.Contains(usage, "    "+c.name+" ") {
			t.Errorf("usage does not list %q", c.name)
		}
	}
}

func TestStubsReportNotImplemented(t *testing.T) {
	stubs := 0
	for _, c := range commands {
		switch c.name {
		case "version", "build", "run", "check", "fix", "explain", "mod", "lsp", "debug":
			continue
		}
		stubs++
		res := Run([]string{c.name, "anything"})
		want := "cb " + c.name + ": not implemented yet\n"
		if res.Code != ExitUsage || res.Stderr != want || res.Stdout != "" {
			t.Errorf("%s: got code %d, stderr %q", c.name, res.Code, res.Stderr)
		}
	}
	if stubs != 4 {
		t.Errorf("%d commands are stubs; update this test when one is implemented", stubs)
	}
}

func TestBuildAndRunUsageErrors(t *testing.T) {
	cases := []struct {
		args []string
		want string // what the message must contain
	}{
		{[]string{"build", "hello.go"}, `"hello.go" is neither a directory nor a comeback source file: the name of a source file ends in .cb`},
		{[]string{"run", "hello"}, `"hello" is neither a directory nor a comeback source file`},
		{[]string{"build", "a.cb", "hello"}, `"hello" is not a comeback source file: name one directory, or the files of one package`},
		{[]string{"build", ".", "a.cb"}, `"." is not a comeback source file: name one directory, or the files of one package`},
		{[]string{"mod"}, "no command given; the one command for now is init"},
		{[]string{"mod", "start"}, `unknown command "start"`},
		{[]string{"mod", "init"}, "init needs the path of the module, as in `cb mod init example.com/app`"},
		{[]string{"mod", "init", "a", "b"}, "init takes one module path"},
		{[]string{"build", "--fast", "a.cb"}, "unknown flag --fast"},
		{[]string{"run", "--emit-ll", "a.cb"}, "unknown flag --emit-ll"},
		{[]string{"run", "-o", "x", "a.cb"}, "unknown flag -o"},
		{[]string{"build", "a.cb", "-o"}, "the flag -o needs a file name after it"},
		{[]string{"build", "--manifest"}, "the flag --manifest needs a file name after it"},
		{[]string{"build", "--manifest=", "a.cb"}, "the flag --manifest needs a file name"},
		{[]string{"build", "--diagnostics=xml", "a.cb"}, `unknown diagnostics format "xml"; the formats are text and json`},
		{[]string{"build", "--diagnostics", "json", "a.cb"}, "write --diagnostics=json or --diagnostics=text"},
		{[]string{"build", "-o", "a.cb", "a.cb"}, "the output would overwrite the source file a.cb"},
		{[]string{"build", "--sanitize=memory", "a.cb"}, "the sanitizers are address and thread: write --sanitize=address or --sanitize=thread"},
		{[]string{"run", "--sanitize", "a.cb"}, "the sanitizers are address and thread"},
		{[]string{"run", "--emit-mir", "a.cb"}, "unknown flag --emit-mir"},
		{[]string{"build", "-O2", "a.cb"}, "unknown flag -O2"},
		{[]string{"build", "--stack-size", "8MB", "a.cb"}, "the size is part of the flag: write --stack-size=8MB"},
		{[]string{"build", "--stack-size=", "a.cb"}, `"" is not a size: write a number and KB, MB or GB, as in --stack-size=8MB`},
		{[]string{"run", "--stack-size=8", "a.cb"}, `"8" is not a size: write a number and KB, MB or GB, as in --stack-size=8MB`},
		{[]string{"run", "--stack-size=8mb", "a.cb"}, `"8mb" is not a size`},
		{[]string{"run", "--stack-size=-8MB", "a.cb"}, `"-8MB" is not a size`},
		{[]string{"run", "--stack-size=99999999999GB", "a.cb"}, "a stack of 99999999999GB is too large: the largest is --stack-size=1GB"},
		{[]string{"run", "--stack-size=2147483647GB", "a.cb"}, "a stack of 2147483647GB is too large: the largest is --stack-size=1GB"},
		{[]string{"run", "--stack-size=0MB", "a.cb"}, "a stack of 0MB is too small: the smallest is --stack-size=256KB"},
		{[]string{"run", "--stack-size=128KB", "a.cb"}, "a stack of 128KB is too small: the smallest is --stack-size=256KB"},
		{[]string{"run", "--stack-size=2GB", "a.cb"}, "a stack of 2GB is too large: the largest is --stack-size=1GB"},
		{[]string{"run", "--stack-size=5MB", "a.cb"}, "the size of a stack is a power of two, which 5MB is not: write --stack-size=4MB or --stack-size=8MB"},
		{[]string{"run", "--stack-size=1000KB", "a.cb"}, "write --stack-size=512KB or --stack-size=1MB"},
		{[]string{"build", "--link", "static", "a.cb"}, "the way of linking is part of the flag: write --link=static or --link=dynamic"},
		{[]string{"build", "--link=whole", "a.cb"}, `a program is linked in one of two ways, and "whole" is none of them: write --link=static or --link=dynamic`},
		{[]string{"run", "--link=", "a.cb"}, `a program is linked in one of two ways, and "" is none of them: write --link=static or --link=dynamic`},
		{[]string{"check", "--link=dynamic", "--target=wasm32-wasip1", "a.cb"}, "--link=dynamic cannot build for wasm32-wasip1: a WebAssembly module is one file, with its libraries in it"},
		{[]string{"build", "--link=static", "--sanitize=address", "a.cb"}, "a program is built with a sanitizer or as a static one, not both: the sanitizers put themselves in the place of a C library that is loaded when the program runs"},
		{[]string{"run", "--sanitize=thread", "--link=static", "a.cb"}, "a program is built with a sanitizer or as a static one, not both: the sanitizers put themselves in the place of a C library that is loaded when the program runs"},
		{[]string{"build", "--c-lib", "libs", "a.cb"}, "the folder is part of the flag: write --c-lib=FOLDER"},
		{[]string{"build", "--c-lib=", "a.cb"}, `--c-lib names a folder that holds libraries of C, and "" is none`},
		{[]string{"run", "--c-lib=no/such/folder", "a.cb"}, `--c-lib names a folder that holds libraries of C, and "no/such/folder" is none`},
		{[]string{"check", "--c-lib=libs", "a.cb"}, "cb check links nothing, so it looks for no library: --c-lib belongs to cb build and cb run"},
		{[]string{"build", "--c-include", "in", "a.cb"}, "the folder is part of the flag: write --c-include=FOLDER"},
		{[]string{"run", "--c-include=no/such/folder", "a.cb"}, `--c-include names a folder that holds headers of C, and "no/such/folder" is none`},
		{[]string{"check", "--c-include=in", "a.cb"}, `--c-include names a folder that holds headers of C, and "in" is none`},
		{[]string{"check", "--c-asm", "a.cb"}, "cb check compiles no C file: --c-asm belongs to cb build and cb run"},
		{[]string{"check", "--stack-size=8MB", "a.cb"}, "cb check runs no program, so there is no stack to size: --stack-size belongs to cb build and cb run"},
		{[]string{"check", "-O", "a.cb"}, "cb check generates no code, so it has nothing to optimize: -O belongs to cb build and cb run"},
		{[]string{"check", "--sanitize=address", "a.cb"}, "cb check runs no program, so it has nothing to sanitize: --sanitize belongs to cb build and cb run"},
		{[]string{"check", "-o", "x", "a.cb"}, "cb check builds no program: -o belongs to cb build"},
		{[]string{"check", "--emit-ll", "a.cb"}, "cb check builds no program: --emit-ll belongs to cb build"},
		{[]string{"check", "--emit-mir", "a.cb"}, "cb check builds no program: --emit-mir belongs to cb build"},
		{[]string{"check", "--manifest=m", "a.cb"}, "cb check builds no program: --manifest belongs to cb build"},
		{[]string{"check", "--fast", "a.cb"}, "unknown flag --fast"},
		{[]string{"check", "--target=x86", "a.cb"}, `unknown target "x86"`},
		{[]string{"check", "a.cb", "hello"}, `"hello" is not a comeback source file`},
	}
	for _, c := range cases {
		res := Run(c.args)
		name := strings.Join(c.args, " ")
		if res.Code != ExitUsage || res.Stdout != "" {
			t.Errorf("cb %s: got code %d, stdout %q", name, res.Code, res.Stdout)
		}
		if !strings.HasPrefix(res.Stderr, "cb "+c.args[0]+": ") || !strings.Contains(res.Stderr, c.want) {
			t.Errorf("cb %s: stderr %q does not contain %q", name, res.Stderr, c.want)
		}
		if !strings.HasSuffix(res.Stderr, "\n\nRun `cb "+c.args[0]+" --help` for the usage.\n") {
			t.Errorf("cb %s: stderr %q does not point at the usage", name, res.Stderr)
		}
	}
}

// A build without a package is a build of the current directory, and the files named
// on a command line are one package.
func TestBuildTakesADirectoryOrFiles(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	for _, name := range []string{"build", "run", "check"} {
		res := Run([]string{name})
		if res.Code != ExitError || !strings.HasPrefix(res.Stderr, "error[E0916]: no comeback source files in `.`\n") {
			t.Errorf("cb %s in an empty directory: got code %d, stderr %q", name, res.Code, res.Stderr)
		}
	}
	res := Run([]string{"build", "a.cb", "b.cb"})
	if res.Code != ExitError || !strings.HasPrefix(res.Stderr, "error[E0304]: cannot read `a.cb`\n") {
		t.Errorf("cb build a.cb b.cb: got code %d, stderr %q", res.Code, res.Stderr)
	}
	if err := os.MkdirAll(filepath.Join(dir, "x", "y"), 0o755); err != nil {
		t.Fatal(err)
	}
	res = Run([]string{"build", "x/a.cb", "x/y/b.cb"})
	if res.Code != ExitError || !strings.HasPrefix(res.Stderr, "error[E0917]: `x/a.cb` and `x/y/b.cb` are in two directories\n") {
		t.Errorf("files of two directories: got code %d, stderr %q", res.Code, res.Stderr)
	}
	// With `cb run`, the files of the package end where the first other argument stands.
	req, problem := parseRequest("run", []string{"run", "a.cb", "b.cb", "c", "d.cb"})
	if problem != "" || req.opts.Source != "a.cb" || strings.Join(req.opts.More, " ") != "b.cb" || strings.Join(req.args, " ") != "c d.cb" {
		t.Errorf("cb run a.cb b.cb c d.cb: got %+v, %q", req, problem)
	}
	req, problem = parseRequest("run", []string{"run", "x", "b.cb"})
	if problem != "" || req.opts.Source != "x" || len(req.opts.More) != 0 || strings.Join(req.args, " ") != "b.cb" {
		t.Errorf("cb run x b.cb: got %+v, %q", req, problem)
	}
}

func TestModInit(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	res := Run([]string{"mod", "init", "example.com/app"})
	if res.Code != ExitOK || res.Stdout != "" || res.Stderr != "cb: created cb.mod for the module example.com/app\n" {
		t.Fatalf("got code %d, stdout %q, stderr %q", res.Code, res.Stdout, res.Stderr)
	}
	text, err := os.ReadFile(filepath.Join(dir, "cb.mod"))
	if err != nil || string(text) != "module example.com/app\n\ncb 0.1\n" {
		t.Fatalf("cb.mod: %q, %v", text, err)
	}
	res = Run([]string{"mod", "init", "example.com/other"})
	if res.Code != ExitError || !strings.HasPrefix(res.Stderr, "error[E0902]: `cb.mod` exists already\n") {
		t.Errorf("a second init: got code %d, stderr %q", res.Code, res.Stderr)
	}
	if again, _ := os.ReadFile(filepath.Join(dir, "cb.mod")); string(again) != string(text) {
		t.Errorf("a second init changed cb.mod: %q", again)
	}
	t.Chdir(t.TempDir())
	for _, path := range []string{"my app", "/app", "app/", ".hidden/app", "fmt"} {
		res := Run([]string{"mod", "init", path})
		if res.Code != ExitError || !strings.HasPrefix(res.Stderr, "error[E0902]: `"+path+"` cannot be the path of a module\n") {
			t.Errorf("cb mod init %q: got code %d, stderr %q", path, res.Code, res.Stderr)
		}
	}
	if res := Run([]string{"mod", "tidy"}); res.Code != ExitUsage || res.Stderr != "cb mod tidy: not implemented yet\n" {
		t.Errorf("cb mod tidy: got code %d, stderr %q", res.Code, res.Stderr)
	}
}

func TestCommandHelp(t *testing.T) {
	for _, name := range []string{"build", "run", "check", "explain", "mod"} {
		for _, flag := range []string{"-h", "--help"} {
			res := Run([]string{name, flag})
			if res.Code != ExitOK || res.Stderr != "" || !strings.HasPrefix(res.Stdout, "usage: cb "+name+" ") {
				t.Errorf("cb %s %s: got code %d, stdout %q, stderr %q", name, flag, res.Code, res.Stdout, res.Stderr)
			}
		}
	}
}

func writeProgram(t *testing.T, text string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "prog.cb")
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestBuildReportsDiagnostics(t *testing.T) {
	path := writeProgram(t, "package main\n\nfunc main() {\n\tprinln(\"hi\")\n}\n")
	out := filepath.Join(filepath.Dir(path), "prog")
	res := Run([]string{"build", "-o", out, path})
	want := "error[E0201]: undefined name `prinln`\n" +
		"  at " + path + ":4:2\n" +
		"  |\n" +
		"4 |     prinln(\"hi\")\n" +
		"  |     ^^^^^^ nothing with this name is declared\n" +
		"  |\n" +
		"help: a builtin with a similar name exists\n" +
		"  |\n" +
		"4 |     println(\"hi\")\n" +
		"  |         +\n" +
		"\n" +
		"cb: found 1 error; run `cb explain E0201` to read more about it\n"
	if res.Code != ExitError || res.Stdout != "" || res.Stderr != want {
		t.Errorf("got code %d, stdout %q, stderr\n%s\nwant\n%s", res.Code, res.Stdout, res.Stderr, want)
	}
	if _, err := os.Stat(out); err == nil {
		t.Errorf("a rejected program left an executable behind")
	}

	// The same through cb run, and in the JSON form.
	if run := Run([]string{"run", path}); run.Code != ExitError || run.Stderr != want {
		t.Errorf("cb run: got code %d, stderr\n%s", run.Code, run.Stderr)
	}
	js := Run([]string{"build", "--diagnostics=json", "-o", out, path})
	var d struct {
		Code    string
		Message string
		File    string
		Fixes   []struct{ Replacement string }
	}
	if err := json.Unmarshal([]byte(js.Stderr), &d); err != nil {
		t.Fatalf("the JSON form is not one JSON object: %v\n%s", err, js.Stderr)
	}
	if js.Code != ExitError || d.Code != "E0201" || d.File != path || len(d.Fixes) != 1 || d.Fixes[0].Replacement != "println" {
		t.Errorf("JSON form: code %d, %+v", js.Code, d)
	}
}

func TestBuildManifest(t *testing.T) {
	path := writeProgram(t, "package main\n\nfunc main() {\n\tprintln(\"hi\")\n}\n")
	dir := filepath.Dir(path)
	out, manifest := filepath.Join(dir, "prog"), filepath.Join(dir, "commands.txt")
	t.Setenv("CB_CLANG", "")
	res := Run([]string{"build", "--manifest", manifest, "-o", out, path})
	if res.Code != ExitOK || res.Stdout != "" || res.Stderr != "" {
		t.Fatalf("got code %d, stdout %q, stderr %q", res.Code, res.Stdout, res.Stderr)
	}
	command, err := os.ReadFile(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if want := "clang -Wno-override-module -o " + out + " " + out + ".ll -lm\n"; string(command) != want {
		t.Errorf("manifest holds %q, want %q", command, want)
	}
	ir, err := os.ReadFile(out + ".ll")
	if err != nil || !strings.Contains(string(ir), "define i32 @main()") {
		t.Errorf("the LLVM IR was not written: %v\n%s", err, ir)
	}
	if _, err := os.Stat(out); err == nil {
		t.Errorf("manifest mode must not build the executable")
	}
}

// TestThreadsAreLinked: a program that starts goroutines is linked with the functions for threads,
// which some C libraries for Linux keep in a library of their own.
func TestThreadsAreLinked(t *testing.T) {
	path := writeProgram(t, "package main\n\nfunc main() {\n\tgo println(1)\n}\n")
	dir := filepath.Dir(path)
	out, manifest := filepath.Join(dir, "prog"), filepath.Join(dir, "commands.txt")
	t.Setenv("CB_CLANG", "")
	res := Run([]string{"build", "--manifest=" + manifest, "-o", out, path})
	if res.Code != ExitOK || res.Stderr != "" {
		t.Fatalf("got code %d, stderr %q", res.Code, res.Stderr)
	}
	command, err := os.ReadFile(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := strings.Contains(string(command), " -pthread "), runtime.GOOS == "linux"; got != want {
		t.Errorf("manifest holds %q", command)
	}
}

// TestBuildFlags checks that the flags of this milestone reach the build: -O and the
// sanitizer change the clang command and the IR, and --emit-mir writes the MIR.
func TestBuildFlags(t *testing.T) {
	path := writeProgram(t, "package main\n\nfunc double(n int) int {\n\treturn n * 2\n}\n\nfunc main() {\n\tprintln(double(21))\n}\n")
	dir := filepath.Dir(path)
	out, manifest := filepath.Join(dir, "prog"), filepath.Join(dir, "commands.txt")
	t.Setenv("CB_CLANG", "")
	res := Run([]string{"build", "-O", "--sanitize=address", "--emit-mir", "--manifest=" + manifest, "-o", out, path})
	if res.Code != ExitOK || res.Stdout != "" || res.Stderr != "" {
		t.Fatalf("got code %d, stdout %q, stderr %q", res.Code, res.Stdout, res.Stderr)
	}
	command, err := os.ReadFile(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if want := "clang -Wno-override-module -mllvm -disable-postra-machine-sink -O2 -fsanitize=address -o " + out + " " + out + ".ll -lm\n"; string(command) != want {
		t.Errorf("manifest holds %q, want %q", command, want)
	}
	// The line of a function goes on with its debug line information, which a program
	// for macOS does not have: there the body follows.
	after := "!dbg "
	if runtime.GOOS == "darwin" {
		after = "{"
	}
	ir, err := os.ReadFile(out + ".ll")
	if err != nil || !strings.Contains(string(ir), "define internal i64 @main.double(i64 %p0) inlinehint \"probe-stack\"=\"inline-asm\" uwtable \"frame-pointer\"=\"all\" sanitize_address "+after) {
		t.Errorf("the LLVM IR is not marked for the sanitizer: %v\n%s", err, ir)
	}
	middle, err := os.ReadFile(out + ".mir")
	if err != nil || !strings.HasPrefix(string(middle), "func main.double(_0 n int) (_1 int) {\n") || !strings.Contains(string(middle), "= call main.double(21) -> b1\n") {
		t.Errorf("--emit-mir wrote: %v\n%s", err, middle)
	}

	// The thread sanitizer takes the place of the other one.
	res = Run([]string{"build", "--sanitize=thread", "--manifest=" + manifest, "-o", out, path})
	if res.Code != ExitOK {
		t.Fatalf("got code %d, stderr %q", res.Code, res.Stderr)
	}
	command, _ = os.ReadFile(manifest)
	if want := "clang -Wno-override-module -fsanitize=thread -o " + out + " " + out + ".ll -lm\n"; string(command) != want {
		t.Errorf("manifest holds %q, want %q", command, want)
	}
	ir, _ = os.ReadFile(out + ".ll")
	if text := string(ir); !strings.Contains(text, "define internal i64 @main.double(i64 %p0) inlinehint \"probe-stack\"=\"inline-asm\" uwtable \"frame-pointer\"=\"all\" sanitize_thread ") || strings.Contains(text, "sanitize_address") {
		t.Errorf("the LLVM IR is not marked for the thread sanitizer:\n%s", ir)
	}

	// Without the flags nothing of them shows.
	res = Run([]string{"build", "--manifest", manifest, "-o", out, path})
	if res.Code != ExitOK {
		t.Fatalf("got code %d, stderr %q", res.Code, res.Stderr)
	}
	ir, _ = os.ReadFile(out + ".ll")
	if strings.Contains(string(ir), "sanitize_") {
		t.Errorf("a build without --sanitize is marked for the sanitizer")
	}
}

func TestExplain(t *testing.T) {
	list := Run([]string{"explain"})
	if list.Code != ExitOK || list.Stderr != "" {
		t.Fatalf("cb explain: code %d, stderr %q", list.Code, list.Stderr)
	}
	for _, entry := range diag.Catalog() {
		if !strings.Contains(list.Stdout, "    "+entry.Code+"  "+entry.Title+"\n") {
			t.Errorf("the list lacks %s", entry.Code)
		}
		res := Run([]string{"explain", entry.Code})
		if res.Code != ExitOK || res.Stderr != "" || !strings.HasPrefix(res.Stdout, entry.Code+": "+entry.Title+"\n\n") {
			t.Errorf("cb explain %s: code %d, stdout %q", entry.Code, res.Code, res.Stdout)
		}
		if strings.HasSuffix(res.Stdout, "\n\n") || !strings.HasSuffix(res.Stdout, "\n") {
			t.Errorf("cb explain %s must end with exactly one newline", entry.Code)
		}
	}
	want := Run([]string{"explain", "E0201"}).Stdout
	for _, spelling := range []string{"e0201", "E201", "201", " E0201 "} {
		if got := Run([]string{"explain", spelling}); got.Code != ExitOK || got.Stdout != want {
			t.Errorf("cb explain %q: code %d, stdout %q", spelling, got.Code, got.Stdout)
		}
	}
	want = Run([]string{"explain", "W0301"}).Stdout
	for _, spelling := range []string{"w0301", "W301", "w301"} {
		if got := Run([]string{"explain", spelling}); got.Code != ExitOK || got.Stdout != want || !strings.HasPrefix(want, "W0301: ") {
			t.Errorf("cb explain %q: code %d, stdout %q", spelling, got.Code, got.Stdout)
		}
	}
	for _, unknown := range []string{"E9999", "W9999", "hello", "E12345", "WE301", ""} {
		res := Run([]string{"explain", unknown})
		if res.Code != ExitUsage || res.Stdout != "" || !strings.Contains(res.Stderr, "there is no diagnostic code") {
			t.Errorf("cb explain %q: code %d, stderr %q", unknown, res.Code, res.Stderr)
		}
	}
	if res := Run([]string{"explain", "E0201", "E0202"}); res.Code != ExitUsage {
		t.Errorf("two codes: code %d", res.Code)
	}
}

func TestUnknownCommand(t *testing.T) {
	res := Run([]string{"frobnicate"})
	if res.Code != ExitUsage || !strings.HasPrefix(res.Stderr, `cb: unknown command "frobnicate"`) {
		t.Errorf("got code %d, stderr %q", res.Code, res.Stderr)
	}
}

// TestMain runs the tests of this package with no object files kept: every build starts
// clang, and nothing is left in the cache of the user.
func TestMain(m *testing.M) {
	if err := os.Setenv("CB_CACHE", "off"); err != nil {
		panic(err)
	}
	os.Exit(m.Run())
}
