package tests

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

// TestDebuggerInATerminal runs `cb debug` as a person does, in a terminal: Ctrl-C stops a program that goes on and on, and
// does not end the debugger.
func TestDebuggerInATerminal(t *testing.T) {
	whole(t)
	debuggerOn(t)
	dir := t.TempDir()
	writeIn(t, dir, "main.cb", `package main

func spin(n int) int {
	total := 0
	for total < 50000000000 { // and is over in a minute or so where nobody stops it
		total += n
	}
	return total
}

func main() {
	println("spins")
	println(spin(1))
}
`)
	bin, err := filepath.Abs(os.Getenv("CB_BIN"))
	if err != nil {
		t.Fatal(err)
	}
	keyboard, screen := terminal(t)
	cmd := exec.Command(bin, "debug", "main.cb")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "TERM=dumb")
	cmd.Stdin, cmd.Stdout, cmd.Stderr = screen, screen, screen
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	_ = screen.Close()
	shown, seen := "", 0
	pieces := make(chan string)
	go func() {
		defer close(pieces)
		buffer := make([]byte, 4096)
		for {
			n, err := keyboard.Read(buffer)
			if n > 0 {
				pieces <- string(buffer[:n])
			}
			if err != nil {
				return
			}
		}
	}()
	until := func(pattern string) {
		t.Helper()
		limit := time.After(2 * time.Minute)
		for {
			if at := regexp.MustCompile(pattern).FindStringIndex(shown[seen:]); at != nil {
				seen += at[1]
				return
			}
			select {
			case piece, more := <-pieces:
				if !more {
					t.Fatalf("the debugger has ended, and never wrote %q:\n%s", pattern, shown)
				}
				shown += piece
			case <-limit:
				_ = cmd.Process.Kill()
				t.Fatalf("the debugger never wrote %q:\n%s", pattern, shown)
			}
		}
	}
	press := func(keys string) {
		t.Helper()
		if _, err := keyboard.WriteString(keys); err != nil {
			t.Fatal(err)
		}
	}
	until("`run` starts it")
	until(`\(lldb\) `)
	press("run\n")
	until(`spins\s`)
	press("\x03")
	until(`(?s)main\.spin\(n=1\).*\(lldb\) `)
	press("v n\n")
	until(`(?s)\(int\) n = 1\s.*\(lldb\) `)
	press("process kill\n")
	until(`exited with status`) // and the next prompt may be there already
	press("quit\n")
	if err := cmd.Wait(); err != nil {
		t.Errorf("the debugger ended with %v:\n%s", err, shown)
	}
	if left, _ := filepath.Glob(filepath.Join(os.TempDir(), "cb-debug-*")); len(left) > 0 {
		for _, folder := range left {
			if strings.Contains(shown, folder) {
				t.Errorf("the folder of the session is still there: %s", folder)
			}
		}
	}
}

// terminal returns the two ends of a new terminal: the one that a person has, and the one of the programs in it.
func terminal(t *testing.T) (*os.File, *os.File) {
	t.Helper()
	keyboard, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Skipf("there are no terminals here: %v", err)
	}
	t.Cleanup(func() { _ = keyboard.Close() })
	number, unlocked := uint32(0), int32(0)
	for request, at := range map[uintptr]unsafe.Pointer{syscall.TIOCGPTN: unsafe.Pointer(&number), syscall.TIOCSPTLCK: unsafe.Pointer(&unlocked)} {
		if _, _, code := syscall.Syscall(syscall.SYS_IOCTL, keyboard.Fd(), request, uintptr(at)); code != 0 {
			t.Fatal(code)
		}
	}
	screen, err := os.OpenFile(fmt.Sprintf("/dev/pts/%d", number), os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	return keyboard, screen
}
