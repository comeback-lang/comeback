package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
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
		case "version", "build", "run", "explain":
			continue
		}
		stubs++
		res := Run([]string{c.name, "anything"})
		want := "cb " + c.name + ": not implemented yet\n"
		if res.Code != ExitUsage || res.Stderr != want || res.Stdout != "" {
			t.Errorf("%s: got code %d, stderr %q", c.name, res.Code, res.Stderr)
		}
	}
	if stubs != 6 {
		t.Errorf("%d commands are stubs; update this test when one is implemented", stubs)
	}
}

func TestBuildAndRunUsageErrors(t *testing.T) {
	cases := []struct {
		args []string
		want string // what the message must contain
	}{
		{[]string{"build"}, "no source file given"},
		{[]string{"run"}, "no source file given"},
		{[]string{"build", "hello.go"}, `"hello.go" is not a comeback source file: the name must end in .cb`},
		{[]string{"run", "hello"}, `"hello" is not a comeback source file`},
		{[]string{"build", "a.cb", "b.cb"}, "more than one source file (a.cb and b.cb)"},
		{[]string{"build", "--fast", "a.cb"}, "unknown flag --fast"},
		{[]string{"run", "--emit-ll", "a.cb"}, "unknown flag --emit-ll"},
		{[]string{"run", "-o", "x", "a.cb"}, "unknown flag -o"},
		{[]string{"build", "a.cb", "-o"}, "the flag -o needs a file name after it"},
		{[]string{"build", "--manifest"}, "the flag --manifest needs a file name after it"},
		{[]string{"build", "--manifest=", "a.cb"}, "the flag --manifest needs a file name"},
		{[]string{"build", "--diagnostics=xml", "a.cb"}, `unknown diagnostics format "xml"; the formats are text and json`},
		{[]string{"build", "--diagnostics", "json", "a.cb"}, "write --diagnostics=json or --diagnostics=text"},
		{[]string{"build", "-o", "a.cb", "a.cb"}, "the output would overwrite the source file a.cb"},
		{[]string{"build", "--sanitize=thread", "a.cb"}, "the only sanitizer is address: write --sanitize=address"},
		{[]string{"run", "--sanitize", "a.cb"}, "the only sanitizer is address"},
		{[]string{"run", "--emit-mir", "a.cb"}, "unknown flag --emit-mir"},
		{[]string{"build", "-O2", "a.cb"}, "unknown flag -O2"},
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

func TestCommandHelp(t *testing.T) {
	for _, name := range []string{"build", "run", "explain"} {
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
	if want := "clang -Wno-override-module -O2 -fsanitize=address -o " + out + " " + out + ".ll -lm\n"; string(command) != want {
		t.Errorf("manifest holds %q, want %q", command, want)
	}
	ir, err := os.ReadFile(out + ".ll")
	if err != nil || !strings.Contains(string(ir), "define internal void @main.double(i64 %p0, ptr %r0) \"probe-stack\"=\"inline-asm\" sanitize_address {") {
		t.Errorf("the LLVM IR is not marked for the sanitizer: %v\n%s", err, ir)
	}
	middle, err := os.ReadFile(out + ".mir")
	if err != nil || !strings.HasPrefix(string(middle), "func main.double(_0 n int) (_1 int) {\n") || !strings.Contains(string(middle), "= call main.double(21) -> b1\n") {
		t.Errorf("--emit-mir wrote: %v\n%s", err, middle)
	}

	// Without the flags nothing of them shows.
	res = Run([]string{"build", "--manifest", manifest, "-o", out, path})
	if res.Code != ExitOK {
		t.Fatalf("got code %d, stderr %q", res.Code, res.Stderr)
	}
	ir, _ = os.ReadFile(out + ".ll")
	if strings.Contains(string(ir), "sanitize_address") {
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
	for _, unknown := range []string{"E9999", "hello", "E12345", ""} {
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
