//go:build linux || darwin

package host

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// What these functions do with the standard input is that of a whole process, so this program starts itself once more for
// each case: with betweenVariable set it is the one that stands between.
const betweenVariable = "CB_TEST_BETWEEN"

func TestMain(m *testing.M) {
	switch program := os.Getenv(betweenVariable); program {
	case "":
		os.Exit(m.Run())
	case "device":
		fmt.Print(StdinIsDevice())
	default:
		ask := func(text string, more bool) (string, bool) { return strings.ToUpper(text), more }
		say := func(text string) string {
			fmt.Print(text)
			if strings.Contains(text, "WHO") {
				return "cb\n"
			}
			return ""
		}
		out, err := RunBetween("/bin/sh", []string{"-c", program}, ask, say)
		fmt.Printf("[%d %s %v]", out.Code, out.Cause, err)
	}
}

// itself returns this program as the one that stands in front of a shell script.
func itself(t *testing.T, program string) *exec.Cmd {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(self)
	cmd.Env = append(os.Environ(), betweenVariable+"="+program)
	return cmd
}

// TestRunBetween: what arrives is changed on its way, what the program writes can be answered, and the session ends with the
// program, or some seconds after the input has ended.
func TestRunBetween(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name    string
		program string
		input   string
		ends    bool // the input ends, and does not stay open
		least   time.Duration
		want    string
	}{
		{"changed on the way", "cat", "one\ntwo\n", true, 0, "ONE\nTWO\n[0  <nil>]"},
		{"answered", "read a; echo $a; read b; echo got $b", "who\n", false, 0, "WHO\ngot cb\n[0  <nil>]"},
		{"ends by itself", "exit 3", "", false, 0, "[3  <nil>]"},
		{"does not look at its input", "echo on; exit 0", "never read\n", true, 0, "on\n[0  <nil>]"},
		// Whoever waits for the output to end would wait for what the program has started.
		{"leaves its output to another", "sleep 30 & exit 4", "", false, 0, "[4  <nil>]"},
		{"goes on without an input", "exec sleep 60", "", true, 5 * time.Second, "[-1 signal: killed <nil>]"},
		{"is ended by a signal", "kill -TERM $$", "", false, 0, "[-1 signal: terminated <nil>]"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			cmd := itself(t, c.program)
			input, err := cmd.StdinPipe()
			if err != nil {
				t.Fatal(err)
			}
			var out strings.Builder
			cmd.Stdout = &out
			cmd.WaitDelay = time.Second // the one that was started has the output open as well
			began := time.Now()
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			if _, err := io.WriteString(input, c.input); err != nil {
				t.Fatal(err)
			}
			if c.ends {
				_ = input.Close()
			}
			_ = cmd.Wait()
			if out.String() != c.want {
				t.Errorf("it gave %q and not %q", out.String(), c.want)
			}
			if took := time.Since(began); took < c.least || took > 25*time.Second {
				t.Errorf("it took %v", took)
			}
		})
	}
}

// TestStdinIsDevice tells a device from a file and from another program.
func TestStdinIsDevice(t *testing.T) {
	for _, c := range []struct{ path, want string }{{"/dev/null", "true"}, {"between_test.go", "false"}, {"", "false"}} {
		cmd := itself(t, "device")
		cmd.Stdin = strings.NewReader("") // by a pipe
		if c.path != "" {
			file, err := os.Open(c.path)
			if err != nil {
				t.Fatal(err)
			}
			cmd.Stdin = file
		}
		out, err := cmd.Output()
		if err != nil || string(out) != c.want {
			t.Errorf("with %q it is %q, %v", c.path, out, err)
		}
	}
}
