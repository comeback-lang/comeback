package load

import (
	"go/build"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/target"
)

// targets are the five targets cb builds for, with the names Go gives them.
var targets = []struct {
	on     target.Target
	goos   string
	goarch string
}{
	{target.Target{System: "linux", Processor: "amd64"}, "linux", "amd64"},
	{target.Target{System: "linux", Processor: "arm64"}, "linux", "arm64"},
	{target.Target{System: "darwin", Processor: "amd64"}, "darwin", "amd64"},
	{target.Target{System: "darwin", Processor: "arm64"}, "darwin", "arm64"},
	{target.Wasm32, "wasip1", "wasm"},
}

// TestSelectionIsThatOfGo asks the package go/build which files it builds, for every
// target of cb, and holds cb to its answer: the rules of selection are Go's. Go sees the
// file with its own extension and its own directive.
func TestSelectionIsThatOfGo(t *testing.T) {
	names := []string{"net", "linux", "unix", "test", "amd64_net", "linux_net", "_x", "net_unix", "net_linux.extra_darwin", "a__linux", "net_Linux", "netlinux", "net_test", "net_ignore", "net_wasi", "net_wasm32"}
	words := []string{"linux", "darwin", "wasip1", "windows", "js", "android", "amd64", "arm64", "wasm", "386", "riscv64", "arm64be"}
	for _, a := range words {
		names = append(names, "net_"+a, "net_x_"+a, "net_"+a+"_x", a+"_"+a)
		for _, b := range words {
			names = append(names, "net_"+a+"_"+b, a+"_"+b)
		}
	}
	lines := []string{
		"", "linux", "!linux", "unix", "!unix", "linux && amd64", "linux || darwin && arm64", "(linux || darwin) && arm64",
		"!(linux || wasm)", "!(!wasip1)", "windows || wasm", "!windows", "unix && !arm64 || wasip1", "js && wasm", "linux&&!amd64||darwin",
	}
	heads := []string{"%s", "\n\n%s", "// About the file.\n%s", "// About the file.\n\n\t// More.\n%s", "\t%s\t"}
	asked := 0
	check := func(name string, line string, head string, test bool) {
		goText, cbText := "", ""
		if line != "" {
			goText = strings.Replace(head, "%s", "//go:build "+line, 1) + "\n\n"
			cbText = strings.Replace(head, "%s", "//cb:build "+line, 1) + "\n\n"
		}
		suffix := ""
		if test {
			suffix = "_test"
		}
		for _, on := range targets {
			asked++
			ctxt := build.Default
			ctxt.GOOS, ctxt.GOARCH, ctxt.BuildTags, ctxt.CgoEnabled = on.goos, on.goarch, nil, false
			ctxt.OpenFile = func(string) (io.ReadCloser, error) {
				return io.NopCloser(strings.NewReader(goText + "package net\n")), nil
			}
			want, err := ctxt.MatchFile(".", name+suffix+".go")
			if err != nil {
				t.Fatalf("%s with %q: %v", name, goText, err)
			}
			if strings.HasPrefix(name, "_") {
				want = true // sources leaves such a file out before the target is asked
			}
			why := WhyLeftOut(name+suffix+Extension, cbText+"package net\n", on.on)
			if (why == "") != want {
				t.Errorf("%s%s.cb with %q on %s/%s: left out because %q, and Go says built is %v", name, suffix, cbText, on.goos, on.goarch, why, want)
			}
		}
	}
	for _, name := range names {
		for _, test := range []bool{false, true} {
			if name == "test" && test {
				continue
			}
			check(name, "", "", test)
		}
	}
	for _, line := range lines {
		for _, head := range heads {
			check("net", line, head, false)
			check("net_linux", line, head, false)
		}
	}
	if asked < 2000 {
		t.Errorf("only %d files were asked about", asked)
	}
}

// TestLeftOutFiles reads a package of which the target has some files and not others.
func TestLeftOutFiles(t *testing.T) {
	dir := module(t, map[string]string{
		"cb.mod":            "module example.com/app\n\ncb 0.1\n",
		"main.cb":           "package main\n\nimport \"example.com/app/net\"\n",
		"main_wasip1.cb":    "package main\n",
		"main_linux.cb":     "package other\n\nimport \"example.com/app/nowhere\"\n",
		"net/net_linux.cb":  "package net\n",
		"net/net_wasm.cb":   "package net\n",
		"net/net_darwin.cb": "package net\n",
		"net/net.cb":        "//cb:build unix || windows\n\npackage net\n",
		"net/wrong.cb":      "//cb:build lenux\n\npackage net\n",
	})
	prog, diags := Load([]string{dir}, target.Wasm32)
	packages, parts := ofProgram(t, prog)
	if len(diags) > 0 || len(packages) != 2 {
		t.Fatalf("%d packages, %v", len(packages), diags)
	}
	// A file whose line has a mistake is kept, so that the parser reports it.
	want := [][]string{
		{"net_wasm.cb", "wrong.cb", "|", "net.cb", "net_darwin.cb", "net_linux.cb"},
		{"main.cb", "main_wasip1.cb", "|", "main_linux.cb"},
	}
	for i, pkg := range packages {
		have := []string{}
		for _, f := range pkg.Files {
			have = append(have, filepath.Base(parts[f].Path))
		}
		have = append(have, "|")
		for _, left := range pkg.Left {
			have = append(have, left.Name)
			if left.Why == "" {
				t.Errorf("%s is left out without a reason", left.Name)
			}
		}
		if strings.Join(have, " ") != strings.Join(want[i], " ") {
			t.Errorf("package %s: %v, want %v", pkg.Path, have, want[i])
		}
	}
}

// TestNamedFileIsBuilt names a file of another target on the command line, which builds
// it whatever its name and its line say, as Go does.
func TestNamedFileIsBuilt(t *testing.T) {
	dir := module(t, map[string]string{"gen_windows.cb": "//cb:build js\n\npackage main\n"})
	prog, diags := Load([]string{filepath.Join(dir, "gen_windows.cb")}, target.Native)
	if packages, _ := ofProgram(t, prog); len(diags) > 0 || len(packages) != 1 || len(packages[0].Files) != 1 {
		t.Errorf("%d packages, %v", len(prog.Packages), diags)
	}
	if _, diags = Load([]string{dir}, target.Native); len(diags) != 1 || diags[0].Code != diag.NoFileForTarget {
		t.Errorf("the directory: %v", diags)
	}
	prog, diags = Single(source.New("gen_windows.cb", "//cb:build js\n\npackage main\n"), target.Native, NoReader{})
	if len(diags) > 0 || len(prog.Packages[0].Files) != 1 {
		t.Errorf("the file by itself: %v", diags)
	}
}

// TestNoFileNamesTheMachine says, for a package without a file for the machine cb runs
// on, which names hold there.
func TestNoFileNamesTheMachine(t *testing.T) {
	for _, on := range targets {
		d := noFile("no file", source.Span{}, false, []LeftOut{{Name: "a_js.cb", Why: "its name ends in `_js`"}}, on.on)
		text := strings.Join(d.Notes, "\n")
		for _, want := range []string{"`a_js.cb` is left out: its name ends in `_js`", "`" + on.goos + "`", "`" + on.goarch + "`"} {
			if !strings.Contains(text, want) {
				t.Errorf("%s/%s: the notes lack %q:\n%s", on.goos, on.goarch, want, text)
			}
		}
		if strings.Contains(text, "`unix`") != (on.goos != "wasip1") {
			t.Errorf("%s/%s: whether `unix` holds is wrong:\n%s", on.goos, on.goarch, text)
		}
	}
}

// TestUnreadableFileOfImport has a package whose one file cannot be read: the message is
// about that, and not about the target.
func TestUnreadableFileOfImport(t *testing.T) {
	dir := module(t, map[string]string{
		"cb.mod":     "module example.com/app\n\ncb 0.1\n",
		"main.cb":    "package main\n\nimport \"example.com/app/net\"\n",
		"net/net.cb": "package net\n",
	})
	path := filepath.Join(dir, "net", "net.cb")
	if err := os.WriteFile(path, []byte{'p', 0xff, 0xfe}, 0o644); err != nil {
		t.Fatal(err)
	}
	_, diags := Load([]string{dir}, target.Native)
	for _, d := range diags {
		if d.Code == diag.NoFileForTarget {
			t.Errorf("the file cannot be read, and the message is %q", d.Message)
		}
	}
}

// TestRuntimeIsReadByImport has two packages that import `runtime` and one that does not:
// the imports name the one package there is.
func TestRuntimeIsReadByImport(t *testing.T) {
	dir := module(t, map[string]string{
		"cb.mod":     "module example.com/app\n\ncb 0.1\n",
		"main.cb":    "package main\n\nimport (\n\t\"runtime\"\n\t\"unsafe\"\n\t\"example.com/app/net\"\n)\n",
		"net/net.cb": "package net\n\nimport \"runtime\"\n",
	})
	prog, diags := Load([]string{dir}, target.Native)
	packages, _ := ofProgram(t, prog)
	if len(diags) > 0 || len(packages) != 2 {
		t.Fatalf("%d packages, %v", len(packages), diags)
	}
	for _, p := range packages {
		found := false
		for _, imp := range p.Imports {
			found = found || imp.Path == "runtime" && prog.Packages[imp.Package].Held
		}
		if !found {
			t.Errorf("the import of `runtime` in %s names another package: %+v", p.Path, p.Imports)
		}
	}
}
