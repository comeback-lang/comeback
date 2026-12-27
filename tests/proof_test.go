package tests

// The model of the ownership rules under proof/ is tested here against the compiler: it is
// given the MIR that cb lowers each program of the corpus to.
//
// Use `just proof-oracle`. It builds the command cbmodel and sets the two variables these
// tests need: CB_PROOF to turn them on, and CB_MODEL with the absolute path of cbmodel.
// Without CB_PROOF the tests are skipped, so a plain `go test ./...` needs no Lean.

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/build"
	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/own"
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

// loweredCase is a program of the corpus with the MIR that cb lowers it to.
type loweredCase struct {
	proofCase
	program mir.Program
}

// writeCorpusJSON lowers every program of the corpus and writes its MIR as JSON into
// dir, one file a program, named as the case with .json added. It returns the must fail
// cases that the type checker rejects before there is MIR, with the error they expect:
// E0809, for one, is raised there for a range over a map or a growing slice. Their error
// does not come from the ownership checker, so they are not in the corpus. Any other
// program that does not lower fails the test. It also returns the programs it wrote.
func writeCorpusJSON(t *testing.T, corpus []proofCase, dir string) ([]string, []loweredCase) {
	t.Helper()
	early := []string{}
	written := []loweredCase{}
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
		written = append(written, loweredCase{proofCase: c, program: lowered})
	}
	return early, written
}

// TestProofRoundTrip checks the pair of decision 9 of the plan of the proof: the model
// reads the JSON of every program of the corpus into its own MIR and writes it back, and
// the JSON it writes is the JSON it read. A field the model drops, misreads or does not
// know shows here.
func TestProofRoundTrip(t *testing.T) {
	model := proofModel(t)
	corpus := proofCorpus(t)
	dir := t.TempDir()
	early, _ := writeCorpusJSON(t, corpus, dir)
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

// modelVerdict is the verdict of the model's checker on one function, as cbmodel check
// prints it: "accept", "reject" with the rule and the statement, or "outside" with what
// part 1 leaves out.
type modelVerdict struct {
	name   string
	kind   string
	detail string
}

// modelVerdicts runs cbmodel check over the JSON files in dir, and returns the verdicts
// of each file, in the order of its functions.
func modelVerdicts(t *testing.T, model, dir string) map[string][]modelVerdict {
	t.Helper()
	cmd := exec.Command(model, "check", dir)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("cbmodel check: %v\n%s", err, stderr.String())
	}
	verdicts := map[string][]modelVerdict{}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		fields := strings.Split(line, "\t")
		if len(fields) < 4 {
			t.Fatalf("cbmodel check printed a line with too few fields: %q", line)
		}
		index, err := strconv.Atoi(fields[1])
		if err != nil || index != len(verdicts[fields[0]]) {
			t.Fatalf("cbmodel check printed the functions of %s out of order: %q", fields[0], line)
		}
		verdicts[fields[0]] = append(verdicts[fields[0]], modelVerdict{
			name: fields[2], kind: fields[3], detail: strings.Join(fields[4:], " at "),
		})
	}
	return verdicts
}

// cbVerdict returns the codes that cb's ownership checker reports for the function f of
// a program, with every other function left out, and none when it accepts the function.
func cbVerdict(p mir.Program, f int) []string {
	skip := make([]bool, len(p.Funcs))
	for i := range skip {
		skip[i] = i != f
	}
	codes := []string{}
	for _, d := range own.CheckBut(p, skip) {
		if !containsString(codes, d.Code) {
			codes = append(codes, d.Code)
		}
	}
	sort.Strings(codes)
	return codes
}

// containsString reports whether a list of strings holds one.
func containsString(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// oracleTally is what the oracle finds over a set of programs: how many functions it
// judged, how they were judged, and where cb and the model disagree.
type oracleTally struct {
	funcs, inScope, bothAccept, bothReject int
	outside                                map[string]int // the functions out of scope, by what part 1 leaves out
	disagreements                          []string
}

// newOracleTally returns a tally of nothing yet.
func newOracleTally() *oracleTally {
	return &oracleTally{outside: map[string]int{}}
}

// judge compares cb's verdict and the model's on every function of the program p, which
// the report calls name, given the model's verdicts mv. It returns whether the model judges
// every function that cb rejects, and whether cb rejects any.
func (o *oracleTally) judge(t *testing.T, name string, p mir.Program, mv []modelVerdict) (bool, bool) {
	t.Helper()
	if len(mv) != len(p.Funcs) {
		t.Fatalf("%s: cbmodel check gave %d verdicts for %d functions", name, len(mv), len(p.Funcs))
	}
	before := mir.JSON(p)
	inScope, rejects := true, false
	for i, f := range p.Funcs {
		o.funcs++
		codes := cbVerdict(p, i)
		m := mv[i]
		if m.name != f.Name {
			t.Fatalf("%s: function %d is %s for cb and %s for the model", name, i, f.Name, m.name)
		}
		if m.kind == "accept" && len(codes) == 1 && codes[0] == diag.CopyHeldApart {
			// The model has no rule for a change that a function literal does not see. A program
			// with one is as safe as any other: it does another thing than in Go.
			o.outside["a change that a function literal does not see"]++
			inScope = false
			rejects = true
			continue
		}
		cb := "accepts"
		if len(codes) > 0 {
			cb = "rejects with " + strings.Join(codes, ", ")
			rejects = true
		}
		switch m.kind {
		case "outside":
			o.outside[m.detail]++
			if len(codes) > 0 {
				inScope = false
			}
		case "accept":
			o.inScope++
			if len(codes) > 0 {
				o.disagreements = append(o.disagreements, fmt.Sprintf("%s: %s: cb %s, the model accepts", name, f.Name, cb))
			} else {
				o.bothAccept++
			}
		case "reject":
			o.inScope++
			if len(codes) == 0 {
				o.disagreements = append(o.disagreements, fmt.Sprintf("%s: %s: cb accepts, the model rejects: %s", name, f.Name, m.detail))
			} else {
				o.bothReject++
			}
		default:
			t.Fatalf("%s: %s: cbmodel check gave the verdict %q", name, f.Name, m.kind)
		}
	}
	if mir.JSON(p) != before {
		t.Fatalf("%s: the ownership checker changed the MIR it was given", name)
	}
	return inScope, rejects
}

// counts returns the first lines of a report: the share of functions in scope, and how
// they were judged.
func (o *oracleTally) counts() []string {
	return []string{
		fmt.Sprintf("%d of %d functions are in scope (%.1f%%)", o.inScope, o.funcs, 100*float64(o.inScope)/float64(o.funcs)),
		fmt.Sprintf("both accept %d functions, both reject %d", o.bothAccept, o.bothReject),
	}
}

// reasons returns the lines of a report on the functions out of scope, the most common
// reason first.
func (o *oracleTally) reasons() []string {
	reasons := []string{}
	for what := range o.outside {
		reasons = append(reasons, what)
	}
	sort.Slice(reasons, func(i, j int) bool {
		if o.outside[reasons[i]] != o.outside[reasons[j]] {
			return o.outside[reasons[i]] > o.outside[reasons[j]]
		}
		return reasons[i] < reasons[j]
	})
	lines := []string{}
	for _, what := range reasons {
		lines = append(lines, fmt.Sprintf("out of scope, %s: %d functions", what, o.outside[what]))
	}
	return lines
}

// TestProofOracle is the oracle of decisions 10 and 11 of the plan of the proof. For
// every function of the corpus it compares two verdicts: cb's, from the ownership
// checker given the function alone, and the verdict of the model's checker. Where cb
// rejects and the model accepts, the model lets a mistake through or cb refuses too
// much; where the model rejects and cb accepts, cb lets a mistake through or the model
// refuses too much. Either is a disagreement, which fails the test with both reasons. A
// function the model calls out of scope is counted, never taken as an agreement.
//
// The report it logs gives, for each code of the ownership checker, how many must fail
// cases that expect it are in scope (the model judges every function cb rejects there),
// and the share of all functions that are in scope.
func TestProofOracle(t *testing.T) {
	model := proofModel(t)
	corpus := proofCorpus(t)
	dir := t.TempDir()
	_, lowered := writeCorpusJSON(t, corpus, dir)
	verdicts := modelVerdicts(t, model, dir)

	type tally struct{ cases, inScope int }
	byCode := map[string]*tally{}
	for _, code := range ownershipCodes {
		byCode[code] = &tally{}
	}
	o := newOracleTally()
	for _, c := range lowered {
		caseInScope, _ := o.judge(t, c.name, c.program, verdicts[c.name+".json"])
		for _, code := range ownershipCodes {
			if c.expected != "" && strings.Contains(c.expected, "error["+code+"]") {
				byCode[code].cases++
				if caseInScope {
					byCode[code].inScope++
				}
			}
		}
	}

	report := o.counts()
	for _, code := range ownershipCodes {
		report = append(report, fmt.Sprintf("%s: %d of %d must fail cases in scope", code, byCode[code].inScope, byCode[code].cases))
	}
	report = append(report, o.reasons()...)
	t.Log("the oracle of the model:\n" + strings.Join(report, "\n"))
	if len(o.disagreements) > 0 {
		t.Fatalf("cb and the model disagree on %d functions:\n%s", len(o.disagreements), strings.Join(o.disagreements, "\n"))
	}
}
