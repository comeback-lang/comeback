package tests

// The model of the ownership rules under proof/ is tested here against the compiler: it is
// given the MIR that cb lowers each program of the corpus to.
//
// Use `just proof-oracle`. It builds the command cbmodel and sets the two variables these
// tests need: CB_PROOF to turn them on, and CB_MODEL with the absolute path of cbmodel.
// Without CB_PROOF the tests are skipped, so a plain `go test ./...` needs no Lean.

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/build"
	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/tests/golden"
)

// ownershipCodes are the codes of the ownership checker, the ones whose must fail cases
// join the corpus of the model: the checker rejects those programs, and the model is to
// judge them too.
var ownershipCodes = []string{
	diag.UsedAfterMove, diag.UsedBeforeValue, diag.HeldByLoop, diag.ChangedWhileBorrowed,
	diag.MovedWhileBorrowed, diag.UsedWhileLent, diag.BorrowOutlives, diag.OperandsOverlap,
	diag.LentAndNamed, diag.CopyHeldApart,
}

// proofModel returns the path of cbmodel, or skips the test when the model is not asked
// for. CB_PROOF=required, as in CI, makes a missing cbmodel a failure.
func proofModel(t *testing.T) string {
	t.Helper()
	if os.Getenv("CB_PROOF") == "" {
		t.Skip("the model of the ownership rules is off; run `just proof-oracle`")
	}
	model := os.Getenv("CB_MODEL")
	if model == "" {
		t.Fatal("CB_PROOF is set but CB_MODEL is not")
	}
	if _, err := os.Stat(model); err != nil {
		t.Fatalf("CB_MODEL: %v", err)
	}
	return model
}

// proofCase is one program of the corpus of the model.
type proofCase struct {
	name     string   // the path of the case with dots, as run.hello.cb, or run.shapes for a directory
	targets  []string // what cb is given to build it
	expected string   // what a must fail case expects cb to report, and "" for the others
}

// proofCorpus returns the corpus of the model: every program of the run and MIR suites,
// and every must fail case whose expected error comes from the ownership checker.
func proofCorpus(t *testing.T) []proofCase {
	t.Helper()
	corpus := []proofCase{}
	names := map[string]bool{}
	for _, group := range []string{"run", "mir", "fail"} {
		cases, err := golden.Discover(group)
		if err != nil {
			t.Fatal(err)
		}
		taken := 0
		for _, c := range cases {
			if len(c.Flags()) > 0 {
				// A case built for another target is not lowered as cb build lowers it here.
				continue
			}
			expected := ""
			if group == "fail" {
				expected = expectedErrors(t, c)
				if !expectsOwnershipError(expected) {
					continue
				}
			}
			// A file and a directory may share a name, as run/shapes.cb and run/shapes do,
			// so a case is named by its path.
			name := strings.ReplaceAll(filepath.ToSlash(c.Source), "/", ".")
			if names[name] {
				t.Fatalf("two cases are named %s", name)
			}
			names[name] = true
			corpus = append(corpus, proofCase{name: name, targets: c.Target(), expected: expected})
			taken++
		}
		if taken == 0 {
			t.Fatalf("the %s suite gives the model no program", group)
		}
	}
	return corpus
}

// expectedErrors returns what a must fail case expects cb to report.
func expectedErrors(t *testing.T, c golden.Case) string {
	t.Helper()
	data, err := os.ReadFile(c.Expect(".err"))
	if err != nil {
		t.Fatalf("%s: %v", c.Name, err)
	}
	return string(data)
}

// expectsOwnershipError reports whether what a must fail case expects holds an error
// with a code of the ownership checker.
func expectsOwnershipError(expected string) bool {
	for _, code := range ownershipCodes {
		if strings.Contains(expected, "error["+code+"]") {
			return true
		}
	}
	return false
}

// writeCorpusJSON lowers every program of the corpus and writes its MIR as JSON into
// dir, one file a program. It returns the must fail cases that the type checker rejects
// before there is MIR, with the error they expect: E0809, for one, is raised there for a
// range over a map or a growing slice. Their error does not come from the ownership
// checker, so they are not in the corpus. Any other program that does not lower fails
// the test.
func writeCorpusJSON(t *testing.T, corpus []proofCase, dir string) []string {
	t.Helper()
	early := []string{}
	for _, c := range corpus {
		lowered, diags := build.Lowered(c.targets)
		if len(diags) > 0 {
			problems := []string{}
			expected := c.expected != ""
			for _, d := range diags {
				problems = append(problems, "error["+d.Code+"]: "+d.Message)
				expected = expected && strings.Contains(c.expected, "error["+d.Code+"]")
			}
			if !expected {
				t.Fatalf("%s does not lower:\n%s", c.name, strings.Join(problems, "\n"))
			}
			early = append(early, c.name)
			continue
		}
		if err := os.WriteFile(filepath.Join(dir, c.name+".json"), []byte(mir.JSON(lowered)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return early
}

// TestProofRoundTrip checks the pair of decision 9 of the plan of the proof: the model
// reads the JSON of every program of the corpus into its own MIR and writes it back, and
// the JSON it writes is the JSON it read. A field the model drops, misreads or does not
// know shows here.
func TestProofRoundTrip(t *testing.T) {
	model := proofModel(t)
	corpus := proofCorpus(t)
	dir := t.TempDir()
	early := writeCorpusJSON(t, corpus, dir)
	if len(early) > 0 {
		t.Logf("%d must fail cases are rejected before lowering, not by the ownership checker: %s", len(early), strings.Join(early, ", "))
	}
	out, err := exec.Command(model, "roundtrip", dir).CombinedOutput()
	if err != nil {
		lines := strings.Split(strings.TrimSpace(string(out)), "\n")
		if len(lines) > 40 {
			lines = append(lines[:40], "...")
		}
		t.Fatalf("cbmodel roundtrip over %d programs: %v\n%s", len(corpus)-len(early), err, strings.Join(lines, "\n"))
	}
	t.Log(strings.TrimSpace(string(out)))
}
