//go:build unix

package cli

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// cb reads as a source only a regular file of at most 64 MiB. A folder from anyone may
// hold a link to a device, a named pipe or a sparse file under a name that ends in .cb,
// and cb check runs on every folder an editor opens: each is refused before it is read,
// with a message that says what it is, and the check ends at once.
func TestCheckRefusesWhatIsNotASource(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("CB_CLANG", filepath.Join(dir, "no-such-clang"))
	write := func(name string, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	fifo := func(name string) {
		t.Helper()
		if err := syscall.Mkfifo(name, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// A package with a link to a device, a named pipe and a file that is too large.
	write("pkg/main.cb", "package main\n\nfunc main() {}\n")
	if err := os.Symlink("/dev/zero", "pkg/zz.cb"); err != nil {
		t.Fatal(err)
	}
	fifo("pkg/pipe.cb")
	write("pkg/big.cb", "")
	if err := os.Truncate("pkg/big.cb", 65<<20); err != nil {
		t.Fatal(err)
	}
	// A link to a regular file is a source like another.
	write("pkg/real.txt", "package main\n\nfunc other() {}\n")
	if err := os.Symlink("real.txt", "pkg/link.cb"); err != nil {
		t.Fatal(err)
	}

	// A module whose cb.mod is a named pipe, and one with an imported package that
	// holds one.
	write("piped/main.cb", "package main\n\nfunc main() {}\n")
	fifo("piped/cb.mod")
	write("mod/cb.mod", "module example.com/m\n\ncb 0.1\n")
	write("mod/main.cb", "package main\n\nimport \"example.com/m/lib\"\n\nfunc main() {\n\tprintln(lib.One())\n}\n")
	write("mod/lib/lib.cb", "package lib\n\nfunc One() int {\n\treturn 1\n}\n")
	fifo("mod/lib/wait.cb")

	cases := []struct {
		args []string
		want string
	}{
		{[]string{"check", "pkg"}, "" +
			"error[E0304]: `pkg/big.cb` is too large to be read as a source\n" +
			"note: it holds 68157440 bytes or more, and a file that cb reads holds at most 64 MiB, so that no folder can make cb run out of memory\n" +
			"help: a file of this size is most likely made by a program: split what it holds over several files of its package\n" +
			"\n" +
			"error[E0304]: `pkg/pipe.cb` is a named pipe, not a file that can be read as a source\n" +
			"note: cb reads only regular files, and links to them: reading a named pipe may never end, and a folder from anyone may hold one\n" +
			"help: remove it, or give it a name that does not end in `.cb`\n" +
			"\n" +
			"error[E0304]: `pkg/zz.cb` is a device, not a file that can be read as a source\n" +
			"note: cb reads only regular files, and links to them: reading a device may never end, and a folder from anyone may hold one\n" +
			"help: remove it, or give it a name that does not end in `.cb`\n" +
			"\n" +
			"cb: found 3 errors; run `cb explain E0304` to read more about the first\n"},
		{[]string{"check", "pkg/zz.cb"}, "" +
			"error[E0304]: `pkg/zz.cb` is a device, not a file that can be read as a source\n" +
			"note: cb reads only regular files, and links to them: reading a device may never end, and a folder from anyone may hold one\n" +
			"help: remove it, or give it a name that does not end in `.cb`\n" +
			"\n" +
			"cb: found 1 error; run `cb explain E0304` to read more about it\n"},
		{[]string{"check", "piped"}, "" +
			"error[E0304]: `piped/cb.mod` is a named pipe, not a file that can be read as a source\n" +
			"note: cb reads only regular files, and links to them: reading a named pipe may never end, and a folder from anyone may hold one\n" +
			"help: remove it, or give it a name that does not end in `.cb`\n" +
			"\n" +
			"cb: found 1 error; run `cb explain E0304` to read more about it\n"},
		{[]string{"check", "mod"}, "" +
			"error[E0304]: `mod/lib/wait.cb` is a named pipe, not a file that can be read as a source\n" +
			"note: cb reads only regular files, and links to them: reading a named pipe may never end, and a folder from anyone may hold one\n" +
			"help: remove it, or give it a name that does not end in `.cb`\n" +
			"\n" +
			"cb: found 1 error; run `cb explain E0304` to read more about it\n"},
	}
	for _, c := range cases {
		start := time.Now()
		res := Run(c.args)
		if took := time.Since(start); took > 5*time.Second {
			t.Errorf("cb %v took %v", c.args, took)
		}
		if res.Code != ExitError || res.Stdout != "" || res.Stderr != c.want {
			t.Errorf("cb %v: code %d, stdout %q, stderr:\n%s\nwant:\n%s", c.args, res.Code, res.Stdout, res.Stderr, c.want)
		}
	}

	// Without the files that are refused, the link to a regular file is read: its
	// function other is declared, and unused functions are no mistake.
	for _, name := range []string{"pkg/zz.cb", "pkg/pipe.cb", "pkg/big.cb"} {
		if err := os.Remove(name); err != nil {
			t.Fatal(err)
		}
	}
	write("pkg/main.cb", "package main\n\nfunc main() {\n\tother()\n}\n")
	if res := Run([]string{"check", "pkg"}); res.Code != ExitOK || res.Stderr != "" {
		t.Errorf("cb check of a package with a link to a regular file: code %d, stderr:\n%s", res.Code, res.Stderr)
	}
}
