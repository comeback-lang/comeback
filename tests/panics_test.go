package tests

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/comeback-lang/comeback/tests/golden"
)

// The turns a program is given: every one of the first ones, and then one now and then.
// A program is done once several turns in a row have not come. One that recovers may do
// the same with a panic as without it, so it is given more of them.
const (
	everyTurn       = 48
	lastTurn        = 600
	missed          = 3
	missedRecovered = 12
)

// unready names the cases whose own `unsafe` code does not stand a panic where it is: a
// value is read out of a place with unsafe.Read, and until another is written there both
// the place and the new owner have it. The program must see to it that nothing panics in
// between, and what panics here is a function it calls there.
var unready = map[string]bool{"unsafe_func": true, "raw_places_move": true}

// leaves names the cases that hand something back in a statement of their own, which a panic
// before it passes by: what lies in a room, which nothing cleans up by itself, and shared
// values that hold each other until the program opens the ring. Their leaks are not looked at.
var leaves = map[string]bool{"cell_and_room_converted_back": true, "room_calls_what_it_holds": true, "room_ring": true, "sync_lazy_without_a_value": true}

// The leak checker takes everything for used whose address it finds in the stack or in a
// register, where one is often left over from a call that has ended. Whether it finds one
// there differs from one machine and one version of clang to the next, so it is told to leave
// both out. No function of the program runs any more when it looks: one thread runs all
// goroutines here, and the runtime tells the checker what those hold that wait. Where a function
// of C may wait, other threads run them beside it, unless a seed decides their order.
const (
	noLeftovers = "LSAN_OPTIONS=use_stacks=0:use_registers=0"
	noLeaks     = "LSAN_OPTIONS=detect_leaks=0"
	inOrder     = "CB_SEED=1"
)

// TestPanicsInTurn runs the ways that a panic takes through every run case. Each case is
// built with the address sanitizer and with checks that fail when their turn has come: one
// at the start of every function, and every check of the program. It is run again and
// again, and each time the next check fails. The program must then end as one that panics:
// with a report and the status 2, or recover and end as it likes, having freed everything
// it owned and nothing twice. The
// sanitizer and its leak checker see to that, whether or not anyone thought of the way.
//
// Use `just panics`. Without CB_PANICS the test is skipped.
func TestPanicsInTurn(t *testing.T) {
	if os.Getenv("CB_PANICS") == "" {
		t.Skip("the suite of panics in turn is off; run `just panics`")
	}
	bin := os.Getenv("CB_BIN")
	if bin == "" {
		t.Fatal("CB_PANICS is set but CB_BIN is not")
	}
	shard := part(t)
	cases, err := golden.Discover("run")
	if err != nil {
		t.Fatal(err)
	}
	for _, names := range []map[string]bool{unready, leaves} {
		for name := range names {
			if !slices.ContainsFunc(cases, func(c golden.Case) bool { return c.Name == name }) {
				t.Errorf("%s is named as a case that does not stand every panic, and there is no such case", name)
			}
		}
	}
	cases = inPart(shard, cases)
	build := runner(bin)
	runs := make([]int, len(cases))
	t.Run("cases", func(t *testing.T) {
		for i, c := range cases {
			if unready[c.Name] {
				continue
			}
			t.Run(c.Name, func(t *testing.T) {
				t.Parallel()
				for _, flags := range [][]string{{}, {"-O"}} {
					runs[i] += inTurn(t, c, build, flags)
				}
			})
		}
	})
	total := 0
	for _, n := range runs {
		total += n
	}
	fmt.Printf("panics%s: %d run cases, %d panics\n", ofPart(shard), len(cases), total)
}

// inTurn builds a case with the flags given, runs it once for each turn, and returns how
// many of the runs panicked because of it.
func inTurn(t *testing.T, c golden.Case, build golden.Runner, flags []string) int {
	program := filepath.Join(t.TempDir(), "program")
	args := append([]string{"build", "--panic-in-turn", "--sanitize=address", "-o", program}, flags...)
	built, err := build(append(args, c.Target()...))
	if err != nil || built.Exit != 0 {
		t.Errorf("%v: cb build: %v, exit code %d\n%s", flags, err, built.Exit, built.Stderr)
		return 0
	}
	// Without a turn the program does what it always does.
	settings := []string{noLeftovers}
	if leaves[c.Name] {
		settings[0] = noLeaks
	}
	if waits, err := hasBlocking(c); err != nil {
		t.Errorf("%v: %v", flags, err)
		return 0
	} else if waits {
		settings = append(settings, inOrder)
	}
	plain, err := atTurn(program, 0, settings)
	if err != nil {
		t.Errorf("%v: %v", flags, err)
		return 0
	}
	panicked, same, turn := 0, 0, 1
	stops, last := recovers(c), missed
	if stops {
		last = missedRecovered
	}
	for turn <= lastTurn && same < last {
		res, err := atTurn(program, turn, settings)
		if err != nil {
			t.Errorf("%v, turn %d: %v", flags, turn, err)
			return panicked
		}
		if res == plain {
			same++
		} else {
			same = 0
			panicked++
			if why := wrongEnd(res, stops); why != "" {
				t.Errorf("%v, turn %d: %s\nexit code %d, standard error:\n%s", flags, turn, why, res.Exit, res.Stderr)
				return panicked
			}
		}
		if turn < everyTurn {
			turn++
		} else {
			turn += turn / 4
		}
	}
	return panicked
}

// hasBlocking reports whether a file of the case declares a function of C that may wait.
func hasBlocking(c golden.Case) (bool, error) {
	found := false
	err := filepath.WalkDir(c.Source, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(path) != ".cb" {
			return err
		}
		text, err := os.ReadFile(path)
		found = found || bytes.Contains(text, []byte("\nextern blocking func "))
		return err
	})
	return found, err
}

// atTurn runs a program built with --panic-in-turn and has the check fail whose turn it
// is, or none for 0. What the leak checker looks at is said by the settings.
func atTurn(program string, turn int, settings []string) (golden.Result, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, program)
	cmd.Env = append(os.Environ(), settings...)
	if turn > 0 {
		cmd.Env = append(cmd.Env, "CB_PANIC_AT="+strconv.Itoa(turn))
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	if ctx.Err() != nil {
		return golden.Result{}, errors.New("the program did not end and was stopped")
	}
	res := golden.Result{Stdout: stdout.String(), Stderr: stderr.String()}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		res.Exit = exit.ExitCode()
		return res, nil
	}
	return res, err
}

var reportStart = regexp.MustCompile(`(?m)^(panic: |fatal error: )`)

// recovers reports whether a case calls `recover`.
func recovers(c golden.Case) bool {
	files := []string{c.Source}
	if c.Dir {
		files = []string{}
		filepath.WalkDir(c.Source, func(path string, d fs.DirEntry, err error) error {
			if err == nil && strings.HasSuffix(path, ".cb") {
				files = append(files, path)
			}
			return nil
		})
	}
	for _, path := range files {
		if text, err := os.ReadFile(path); err == nil && strings.Contains(string(text), "recover()") {
			return true
		}
	}
	return false
}

// wrongEnd says what is wrong with how a program ended that a panic left, or that stops
// panics and may have recovered this one, or "".
func wrongEnd(res golden.Result, stops bool) string {
	switch {
	case strings.Contains(res.Stderr, "AddressSanitizer") || strings.Contains(res.Stderr, "LeakSanitizer"):
		return "the sanitizer found something"
	case strings.Contains(res.Stderr, "cb made a mistake"):
		return "the program says that cb made a mistake"
	case stops && (res.Exit == 0 || res.Exit == 1):
		return ""
	case res.Exit != 2:
		return "a program that panicked did not end with the status 2"
	case !reportStart.MatchString(res.Stderr):
		return "a program that panicked wrote no report"
	case !strings.Contains(res.Stderr, "fatal error: ") && strings.Contains(res.Stderr, "called from inside "):
		return "the trace of a panic has a call without a record"
	}
	return ""
}
