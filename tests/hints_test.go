package tests

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/tests/golden"
)

// TestHints runs the cases of tests/hint: programs that are right, and whose signatures ask for more than they need,
// but for the ones that nothing is said of. The file .err has what `cb check --hints` says, .fixed the program as
// `cb fix --hints` leaves it, and .out what it prints, before that change and after it. A build says nothing of any
// of it. Use `just golden`.
func TestHints(t *testing.T) {
	if os.Getenv("CB_GOLDEN") == "" {
		t.Skip("golden suite is off; run `just golden`")
	}
	run := runner(os.Getenv("CB_BIN"))
	cases, err := golden.Discover("hint")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range inPart(part(t), cases) {
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			cb := func(args ...string) golden.Result {
				res, err := run(args)
				if err != nil {
					t.Fatal(err)
				}
				if res.Exit != 0 {
					t.Fatalf("cb %s ends with status %d\n%s", strings.Join(args, " "), res.Exit, res.Stderr)
				}
				return res
			}
			said, ran := cb("check", "--hints", c.Source), cb("run", c.Source)
			work, targets := copied(t, c)
			cb("fix", "--hints", targets[0])
			fixed := filesOf(t, work)[""]
			for ext, got := range map[string]string{".err": said.Stderr, ".fixed": fixed, ".out": ran.Stdout} {
				if *update {
					if err := os.WriteFile(c.Expect(ext), []byte(got), 0o644); err != nil {
						t.Fatal(err)
					}
				}
				want, err := os.ReadFile(c.Expect(ext))
				if err != nil {
					t.Fatal(err)
				}
				if got != string(want) {
					t.Errorf("%s: got\n%s\nwant\n%s", filepath.Base(c.Expect(ext)), got, want)
				}
			}
			if ran.Stderr != "" || cb("check", c.Source).Stderr != "" {
				t.Errorf("something is said without the flag:\n%s", ran.Stderr)
			}
			if left := cb("check", "--hints", targets[0]).Stderr; left != "" {
				t.Errorf("after cb fix --hints there is more to say:\n%s", left)
			}
			if after := cb("run", targets[0]); after.Stdout != ran.Stdout {
				t.Errorf("after cb fix --hints the program prints\n%s\nand before it\n%s", after.Stdout, ran.Stdout)
			}
		})
	}
}
