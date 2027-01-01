package tests

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// TestDebuggerPage plays the sessions that doc/debugging.md shows, in which `cb debug` runs as in a terminal. A session
// is about the program before it. The page leaves out most of what LLDB writes, and the numbers that change from one
// run to the next: each line that it shows is in the answer to the command above it.
func TestDebuggerPage(t *testing.T) {
	whole(t)
	debuggerOn(t)
	data, err := os.ReadFile("../doc/debugging.md")
	if err != nil {
		t.Fatal(err)
	}
	blocks, err := fences(string(data))
	if err != nil {
		t.Fatal(err)
	}
	program, sessions := "", 0
	for _, b := range blocks {
		if b.info == "go" {
			program = b.text
		}
		if b.info != "console" {
			continue
		}
		sessions++
		shown := exchanges(b.text)
		got := exchanges(commanded(t, program, shown))
		if len(got) != len(shown) {
			t.Errorf("line %d: %d commands are shown, and %d were carried out", b.line, len(shown), len(got))
			continue
		}
		for i, want := range shown {
			if got[i].command != want.command {
				t.Errorf("line %d: `%s` was carried out for `%s`", b.line, got[i].command, want.command)
			}
			for _, line := range want.lines {
				// LLDB before version 23 writes the reason of cb in a line of its own.
				_, reason, _ := strings.Cut(line, "stop reason = ")
				if !slices.Contains(got[i].lines, line) && (reason == "" || !slices.Contains(got[i].lines, reason)) {
					t.Errorf("line %d: the answer to `%s` has no line\n\t%s\nin\n%s", b.line, want.command, line, strings.Join(got[i].lines, "\n"))
				}
			}
		}
	}
	if sessions < 2 {
		t.Errorf("the page shows %d sessions", sessions)
	}
}

// answered is a command that LLDB was given, and what it wrote then.
type answered struct {
	command string
	lines   []string
}

// changing finds the addresses and the numbers of threads in what LLDB writes, and the marks that some versions of it put
// before a call.
var changing = regexp.MustCompile(`0x[0-9a-f]+|thread #[0-9]+|[﹍﹉]`)

// exchanges cuts a session where it has a command. Spaces at the sides of a line do not count: each version of LLDB has its
// own way with them.
func exchanges(session string) []answered {
	out := []answered{}
	for _, line := range strings.Split(session, "\n") {
		if command, is := strings.CutPrefix(line, "(lldb) "); is {
			out = append(out, answered{command: command})
			continue
		}
		line = changing.ReplaceAllStringFunc(line, func(found string) string {
			return strings.TrimRight(found, "0123456789abcdef﹍﹉")
		})
		if line = strings.Join(strings.Fields(line), " "); line != "" && len(out) > 0 {
			out[len(out)-1].lines = append(out[len(out)-1].lines, line)
		}
	}
	return out
}

// commanded debugs a program with the commands of a session, and returns what LLDB wrote.
func commanded(t *testing.T, program string, session []answered) string {
	t.Helper()
	dir := t.TempDir()
	writeIn(t, dir, "main.cb", program)
	commands := ""
	for _, c := range session {
		commands += c.command + "\n"
	}
	bin, err := filepath.Abs(os.Getenv("CB_BIN"))
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin, "debug", "main.cb")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "CB_PROCS=1", "TERM=dumb")
	cmd.Stdin = strings.NewReader(commands)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	return string(out)
}
