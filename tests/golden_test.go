// Package tests runs the golden and must-fail suites through a built cb binary.
//
// Use `just golden`. It builds cb and sets the two variables this test needs:
// CB_GOLDEN=1 to turn the suite on, and CB_BIN with the absolute path of the binary.
// Without CB_GOLDEN the test is skipped, so a plain `go test ./...` stays self contained.
package tests

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/comeback-lang/comeback/tests/golden"
)

var update = flag.Bool("update", false, "rewrite the expectation files from the actual results")

func TestGolden(t *testing.T) {
	if os.Getenv("CB_GOLDEN") == "" {
		t.Skip("golden suite is off; run `just golden`")
	}
	bin := os.Getenv("CB_BIN")
	if bin == "" {
		t.Fatal("CB_GOLDEN is set but CB_BIN is not")
	}
	if _, err := os.Stat(bin); err != nil {
		t.Fatalf("CB_BIN: %v", err)
	}

	runCases, err := golden.Discover("run")
	if err != nil {
		t.Fatal(err)
	}
	failCases, err := golden.Discover("fail")
	if err != nil {
		t.Fatal(err)
	}
	fmt.Printf("golden: %d run cases, %d fail cases\n", len(runCases), len(failCases))

	run := runner(bin)
	for _, c := range runCases {
		t.Run("run/"+c.Name, func(t *testing.T) {
			for _, problem := range golden.CheckRun(c, run, *update) {
				t.Error(problem)
			}
		})
	}
	for _, c := range failCases {
		t.Run("fail/"+c.Name, func(t *testing.T) {
			binPath := filepath.Join(t.TempDir(), "out")
			for _, problem := range golden.CheckFail(c, run, binPath, *update) {
				t.Error(problem)
			}
		})
	}
}

func runner(bin string) golden.Runner {
	return func(args []string) (golden.Result, error) {
		var stdout, stderr bytes.Buffer
		cmd := exec.Command(bin, args...)
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		err := cmd.Run()
		res := golden.Result{Stdout: stdout.String(), Stderr: stderr.String()}
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			res.Exit = exit.ExitCode()
			return res, nil
		}
		return res, err
	}
}
