package build

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// module writes the files of a module into a directory of its own, which becomes the working directory, so
// messages and changes name each file as it is named here.
func module(t *testing.T, files map[string]string) {
	t.Helper()
	dir := t.TempDir()
	for name, text := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(dir)
}

// held compares files with the texts that they should have.
func held(t *testing.T, want map[string]string) {
	t.Helper()
	for name, text := range want {
		got, err := os.ReadFile(name)
		if err != nil {
			t.Error(err)
		} else if string(got) != text {
			t.Errorf("%s has\n%s\nwant\n%s", name, got, text)
		}
	}
}

const (
	modText   = "module example.com/x\n\ncb 0.1\n"
	lentPlain = "package main\n\nfunc inc(n inout int) { n += 1 }\n\nfunc main() {\n\ttotal := 1\n\tinc(total)\n\tinc(total)\n\tprintln(total)\n}\n"
	lentRight = "package main\n\nfunc inc(n inout int) { n += 1 }\n\nfunc main() {\n\ttotal := 1\n\tinc(&total)\n\tinc(&total)\n\tprintln(total)\n}\n"
	utilWrong = "package util\n\nfunc One() int {\n\tn := 1\n\tn := n\n\treturn n\n}\n"
	utilRight = "package util\n\nfunc One() int {\n\tn := 1\n\tn = n\n\treturn n\n}\n"
)

// TestFix checks what cb fix writes, prints and leaves alone.
func TestFix(t *testing.T) {
	for _, c := range []struct {
		name    string
		files   map[string]string
		source  string
		more    []string
		ok      bool
		changes string
		reports []string
		after   map[string]string // of the files that are not as they were
	}{
		{
			name:   "a correct package",
			files:  map[string]string{"a.cb": lentRight},
			source: "a.cb",
			ok:     true,
		},
		{
			name:    "one file",
			files:   map[string]string{"a.cb": lentPlain},
			source:  "a.cb",
			ok:      true,
			changes: "a.cb:7: E0802: add the `&`\na.cb:8: E0802: add the `&`\n",
			after:   map[string]string{"a.cb": lentRight},
		},
		{
			name: "every file of a package, and no other package",
			files: map[string]string{
				"cb.mod":       modText,
				"util/util.cb": utilWrong,
				"app/main.cb":  "package main\n\nimport \"example.com/x/util\"\n\nfunc main() {\n\ttotal := util.One()\n\tinc(total)\n\tprintln(total)\n}\n",
				"app/more.cb":  "package main\n\nfunc inc(n inout int) {\n\tm := n\n\tm := m + 1\n\tn = m\n}\n",
			},
			source:  "app",
			changes: "app/main.cb:7: E0802: add the `&`\napp/more.cb:5: E0218: assign instead\n",
			reports: []string{"at util/util.cb:5:4", "cb: found 1 error;"},
			after: map[string]string{
				"app/main.cb": "package main\n\nimport \"example.com/x/util\"\n\nfunc main() {\n\ttotal := util.One()\n\tinc(&total)\n\tprintln(total)\n}\n",
				"app/more.cb": "package main\n\nfunc inc(n inout int) {\n\tm := n\n\tm = m + 1\n\tn = m\n}\n",
			},
		},
		{
			name: "only the files that are named",
			files: map[string]string{
				"cb.mod":       modText,
				"util/util.cb": utilWrong,
				"main.cb":      "package main\n\nimport \"example.com/x/util\"\n\nfunc main() {\n\tprintln(util.One())\n\tother()\n}\n",
				"other.cb":     "package main\n\nfunc other() {\n\tn := 1\n\tn := 2\n\tprintln(n)\n}\n",
			},
			source:  "main.cb",
			more:    []string{"other.cb"},
			changes: "other.cb:5: E0218: assign instead\n",
			reports: []string{"at util/util.cb:5:4"},
			after:   map[string]string{"other.cb": "package main\n\nfunc other() {\n\tn := 1\n\tn = 2\n\tprintln(n)\n}\n"},
		},
		{
			name: "the `cb.mod` of the module, which uncovers the next error",
			files: map[string]string{
				"cb.mod":  "module example.com/x\n",
				"main.cb": lentPlain,
			},
			source:  ".",
			ok:      true,
			changes: "cb.mod:2: E0902: add the line\nmain.cb:7: E0802: add the `&`\nmain.cb:8: E0802: add the `&`\n",
			after:   map[string]string{"cb.mod": modText, "main.cb": lentRight},
		},
		{
			name:    "what only the programmer can want",
			files:   map[string]string{"a.cb": "package main\n\nfunc main() {\n\ttotal := 1\n\tprintln(totl)\n\tprintln(total)\n}\n"},
			source:  "a.cb",
			reports: []string{"undefined name `totl`", "cb: found 1 error;"},
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			module(t, c.files)
			opts := Options{Source: c.source, More: c.more}
			shown := Fix(opts, true)
			held(t, c.files)
			if (shown.Changes != "") != (len(c.after) > 0) || shown.OK != c.ok {
				t.Errorf("with --show the package is correct: %t, and the changes are\n%s", shown.OK, shown.Changes)
			}
			for name := range c.after {
				if !strings.Contains(shown.Changes, "--- "+name+"\n+++ "+name+"\n") {
					t.Errorf("the diff has no change of %s:\n%s", name, shown.Changes)
				}
			}
			fixed := Fix(opts, false)
			if fixed.OK != c.ok || fixed.Changes != c.changes {
				t.Errorf("the package is correct: %t, want %t, and the changes are\n%s\nwant\n%s", fixed.OK, c.ok, fixed.Changes, c.changes)
			}
			if fixed.Report != shown.Report || c.ok && fixed.Report != "" {
				t.Errorf("it reports\n%s\nand with --show\n%s", fixed.Report, shown.Report)
			}
			for _, part := range c.reports {
				if !strings.Contains(fixed.Report, part) {
					t.Errorf("the report lacks %q:\n%s", part, fixed.Report)
				}
			}
			want := map[string]string{}
			for name, text := range c.files {
				want[name] = text
				if now, changed := c.after[name]; changed {
					want[name] = now
				}
			}
			held(t, want)
		})
	}
}

// TestFixKeepsTheFile checks that a file keeps its mode, and that a link still leads to the file that it led to.
func TestFixKeepsTheFile(t *testing.T) {
	module(t, map[string]string{"kept/real.cb": lentPlain})
	if err := os.Chmod("kept/real.cb", 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("kept/real.cb", "a.cb"); err != nil {
		t.Skip(err)
	}
	if fixed := Fix(Options{Source: "a.cb"}, false); !fixed.OK {
		t.Fatal(fixed.Report)
	}
	held(t, map[string]string{"kept/real.cb": lentRight})
	link, err := os.Lstat("a.cb")
	if err != nil || link.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the link is no link any more: %v, %v", link, err)
	}
	real, err := os.Stat("kept/real.cb")
	if err != nil || real.Mode().Perm() != 0o640 {
		t.Errorf("the file has another mode now: %v, %v", real, err)
	}
	if left, err := os.ReadDir("kept"); err != nil || len(left) != 1 {
		t.Errorf("the directory has %v, %v", left, err)
	}
}

// TestFixCannotWrite checks that a file that cannot be written is reported, and that nothing says it was changed.
func TestFixCannotWrite(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("the superuser may write everywhere")
	}
	module(t, map[string]string{"kept/a.cb": lentPlain})
	if err := os.Chmod("kept", 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod("kept", 0o755) })
	fixed := Fix(Options{Source: "kept/a.cb"}, false)
	if fixed.OK || fixed.Changes != "" || !strings.Contains(fixed.Report, "cannot write `kept/a.cb`") {
		t.Errorf("the package is correct: %t, the changes are %q, and the report is\n%s", fixed.OK, fixed.Changes, fixed.Report)
	}
	held(t, map[string]string{"kept/a.cb": lentPlain})
}

// TestFixOfAChangedFile checks that nothing is written where a file has another text now than the one that was
// checked.
func TestFixOfAChangedFile(t *testing.T) {
	module(t, map[string]string{"a.cb": lentPlain})
	opts := Options{Source: "a.cb"}
	_, file, diags := analyze(opts, false)
	step := offered(file, diags, opts)
	if len(step) != 2 {
		t.Fatalf("%d changes are offered", len(step))
	}
	now := lentPlain + "\n// Written by an editor meanwhile.\n"
	if err := os.WriteFile("a.cb", []byte(now), 0o644); err != nil {
		t.Fatal(err)
	}
	after := opts
	after.Texts = after.Texts.With("a.cb", lentRight)
	fixed := finish(after, file, diags, map[string]string{"a.cb": lentPlain}, step, false)
	if fixed.OK || fixed.Changes != "" || !strings.Contains(fixed.Report, "`a.cb` was changed while `cb fix` was at work, so nothing is written") {
		t.Errorf("the package is correct: %t, the changes are %q, and the report is\n%s", fixed.OK, fixed.Changes, fixed.Report)
	}
	held(t, map[string]string{"a.cb": now})
}

// TestCheckSaysWhatFixCanDo checks the last line of cb check.
func TestCheckSaysWhatFixCanDo(t *testing.T) {
	undefined := "package main\n\nfunc main() {\n\tprintln(zebra)\n}\n"
	for _, c := range []struct {
		name string
		text string
		json bool
		want string
	}{
		{"no error", lentRight, false, ""},
		{"no change", undefined, false, ""},
		{"one error with a change", "package main\n\nfunc main() {\n\tn := 1\n\tn := 2\n\tprintln(n)\n}\n", false, "cb: `cb fix` can make the change that it offers\n"},
		{"one change among errors", "package main\n\nfunc main() {\n\tn := 1\n\tn := 2\n\tprintln(n, zebra)\n}\n", false, "cb: `cb fix` can make the change that one of them offers\n"},
		{"a change for each error", lentPlain, false, "cb: `cb fix` can make the changes that they offer\n"},
		{"several changes among errors", strings.Replace(lentPlain, "println(total)", "println(zebra)", 1), false, "cb: `cb fix` can make the changes that 2 of them offer\n"},
		{"JSON", lentPlain, true, ""},
	} {
		module(t, map[string]string{"a.cb": c.text})
		report, _ := Check(Options{Source: "a.cb", JSON: c.json})
		_, last, found := strings.Cut(report, "cb: `cb fix`")
		if found {
			last = "cb: `cb fix`" + last
		}
		if last != c.want {
			t.Errorf("%s: the last line is %q, want %q", c.name, last, c.want)
		}
	}
}
