package tests

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func overWire(bodies ...string) string {
	out := ""
	for _, body := range bodies {
		out += "Content-Length: " + strconv.Itoa(len(body)) + "\r\n\r\n" + body
	}
	return out
}

// TestServerProcess runs cb lsp as an editor does: over pipes, over a socket, which is what a program written for
// Node.js gives it, and over files. It looks at how the process ends. What the server answers is held by the
// conversations.
func TestServerProcess(t *testing.T) {
	if os.Getenv("CB_GOLDEN") == "" {
		t.Skip("golden suite is off; run `just golden`")
	}
	whole(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "main.cb")
	if err := os.WriteFile(path, []byte("package main\n\nfunc main() {\n\tprintln(1)\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	const start, stop, exit = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"capabilities":{}}}`, `{"jsonrpc":"2.0","id":3,"method":"shutdown"}`, `{"jsonrpc":"2.0","method":"exit"}`
	open := `{"jsonrpc":"2.0","method":"textDocument/didOpen","params":{"textDocument":{"uri":"file://` + path + `","languageId":"comeback","version":1,"text":"package main\n\nfunc main() {\n\tprintln(x)\n}\n"}}}`
	hover := `{"jsonrpc":"2.0","id":2,"method":"textDocument/hover","params":{"textDocument":{"uri":"file://` + path + `"},"position":{"line":2,"character":6}}}`
	command := func(args ...string) *exec.Cmd {
		cmd := exec.Command(os.Getenv("CB_BIN"), append([]string{"lsp"}, args...)...)
		cmd.Dir = dir
		return cmd
	}
	ended := func(t *testing.T, cmd *exec.Cmd, status int) {
		t.Helper()
		watch := time.AfterFunc(time.Minute, func() { cmd.Process.Kill() })
		defer watch.Stop()
		cmd.Wait()
		if got := cmd.ProcessState.ExitCode(); got != status {
			t.Errorf("the server ended with status %d, and not with %d", got, status)
		}
	}
	says := func(t *testing.T, out string, parts ...string) {
		t.Helper()
		for _, part := range parts {
			if !strings.Contains(out, part) {
				t.Errorf("%q is not in what the server wrote:\n%s", part, out)
			}
		}
	}
	answers := []string{`"id":1,"result":{"capabilities"`, "undefined name `x`", "func main()", `"id":3,"result":null`}

	t.Run("pipes, a few bytes at a time", func(t *testing.T) {
		t.Parallel()
		cmd := command("--stdio")
		in, err := cmd.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &out
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		text := overWire(start, open, hover, stop, exit)
		for i := 0; i < len(text); i += 97 {
			io.WriteString(in, text[i:min(i+97, len(text))])
			time.Sleep(2 * time.Millisecond)
		}
		ended(t, cmd, 0)
		says(t, out.String(), answers...)
	})
	t.Run("hints unasked, for what no other package can call", func(t *testing.T) {
		t.Parallel()
		const program = `package sums\n\nfunc total(xs inout []int) int { return len(xs) }\n\nfunc Count(xs inout []int) int { return len(xs) }\n`
		open := `{"jsonrpc":"2.0","method":"textDocument/didOpen","params":{"textDocument":{"uri":"file://` + path + `","languageId":"comeback","version":1,"text":"` + program + `"}}}`
		for _, c := range []struct {
			settings string
			own, all int
		}{{`{}`, 1, 0}, {`{"hints":"off"}`, 0, 0}, {`{"hints":"all"}`, 1, 1}} {
			cmd := command()
			start := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"capabilities":{},"initializationOptions":` + c.settings + `}}`
			cmd.Stdin = strings.NewReader(overWire(start, open, hover, stop, exit))
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			says(t, string(out), "func total(")
			// A message has the name once in its first line, in front of what it says of the function.
			own, all := strings.Count(string(out), "`total` never writes it"), strings.Count(string(out), "`Count` never writes it")
			if min(own, 1) != c.own || min(all, 1) != c.all {
				t.Errorf("settings %s: %d hints on `total` and %d on `Count`\n%s", c.settings, own, all, out)
			}
		}
	})
	t.Run("a socket", func(t *testing.T) {
		t.Parallel()
		pair, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
		if err != nil {
			t.Fatal(err)
		}
		syscall.CloseOnExec(pair[0])
		syscall.CloseOnExec(pair[1])
		ours, theirs := os.NewFile(uintptr(pair[0]), "ours"), os.NewFile(uintptr(pair[1]), "theirs")
		cmd := command()
		cmd.Stdin, cmd.Stdout = theirs, theirs
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		theirs.Close()
		if _, err := io.WriteString(ours, overWire(start, open)); err != nil {
			t.Fatal(err)
		}
		time.Sleep(50 * time.Millisecond) // the server waits by now, and works on when more comes
		// The answers are more than the socket holds, and nobody reads them for a while: none of them may get lost.
		const many = 5000
		go io.WriteString(ours, strings.Repeat(overWire(hover), many)+overWire(stop, exit))
		time.Sleep(500 * time.Millisecond)
		out, _ := io.ReadAll(ours) // it may end with an error, since the other end is gone
		if got := strings.Count(string(out), `"id":2,"result"`); got != many {
			t.Errorf("%d answers have arrived, and not %d", got, many)
		}
		ours.Close()
		ended(t, cmd, 0)
		says(t, string(out), answers...)
	})
	// What the server says when its input ends, or is not what it understands.
	for _, c := range []struct {
		name, in string
		status   int
		says     []string
	}{
		{"a file", overWire(start, open, hover, stop, exit), 0, answers},
		{"an end without a farewell", overWire(start, open, exit), 1, answers[:1]},
		{"an input that ends", overWire(start, open, hover), 1, answers[:3]},
		{"a farewell and no end", overWire(start, stop), 1, answers[3:]},
		{"nothing", "", 1, []string{}},
		{"a person at the keyboard", "hello\n\nhello\r\n\r\n", 1, []string{"cb lsp: what arrives on the standard input is no message of the language server protocol"}},
		{"a length that is none", "Content-Length: -1\r\n\r\n{}", 1, []string{"cb lsp: what arrives"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			file := filepath.Join(t.TempDir(), "in")
			if err := os.WriteFile(file, []byte(c.in), 0o644); err != nil {
				t.Fatal(err)
			}
			in, err := os.Open(file)
			if err != nil {
				t.Fatal(err)
			}
			defer in.Close()
			cmd := command()
			var out bytes.Buffer
			cmd.Stdin, cmd.Stdout, cmd.Stderr = in, &out, &out
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			ended(t, cmd, c.status)
			says(t, out.String(), c.says...)
		})
	}
}
