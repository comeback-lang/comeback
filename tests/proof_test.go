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
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/comeback-lang/comeback/internal/build"
	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/own"
	"github.com/comeback-lang/comeback/internal/source"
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

// sideBySide calls do once with each number below n, as many at a time as there are
// processors, and returns when all the calls have. The order of the calls is not fixed, so
// a call leaves what it finds in a place of its own.
func sideBySide(n int, do func(i int)) {
	var next atomic.Int64
	var workers sync.WaitGroup
	for range min(n, runtime.GOMAXPROCS(0)) {
		workers.Go(func() {
			for i := int(next.Add(1)) - 1; i < n; i = int(next.Add(1)) - 1 {
				do(i)
			}
		})
	}
	workers.Wait()
}

// loweredCase is a program of the corpus with the MIR that cb lowers it to.
type loweredCase struct {
	proofCase
	program mir.Program
}

// lowerCorpus lowers every program of the corpus. It returns the must fail cases that the
// type checker rejects before there is MIR, with the error they expect: E0809, for one, is
// raised there for a range over a map or a growing slice. Their error does not come from
// the ownership checker, so they are not in the corpus. Any other program that does not
// lower fails the test. It also returns the programs that lowered, in the order of the
// corpus, but for those with the address of a function of C: the model has no word for one.
func lowerCorpus(t *testing.T, corpus []proofCase) ([]string, []loweredCase) {
	t.Helper()
	programs := make([]mir.Program, len(corpus))
	found := make([][]diag.Diagnostic, len(corpus))
	sideBySide(len(corpus), func(i int) {
		programs[i], found[i] = build.Lowered(corpus[i].targets)
	})
	early := []string{}
	lowered := []loweredCase{}
	unread := []string{}
	for i, c := range corpus {
		if len(found[i]) == 0 && namesCode(programs[i]) {
			unread = append(unread, c.name)
			continue
		}
		if len(found[i]) == 0 {
			lowered = append(lowered, loweredCase{proofCase: c, program: programs[i]})
			continue
		}
		problems := []string{}
		expected := c.expected != ""
		for _, d := range found[i] {
			problems = append(problems, "error["+d.Code+"]: "+d.Message)
			expected = expected && strings.Contains(c.expected, "error["+d.Code+"]")
		}
		if !expected {
			t.Fatalf("%s does not lower:\n%s", c.name, strings.Join(problems, "\n"))
		}
		early = append(early, c.name)
	}
	if len(unread) > 0 {
		t.Logf("%d programs have the address of a function of C, which the model cannot read: %s", len(unread), strings.Join(unread, ", "))
	}
	return early, lowered
}

// namesCode reports whether a program takes the address of a function of C.
func namesCode(p mir.Program) bool {
	// A quote in a string of the program stands behind a backslash there.
	text := mir.JSON(p)
	return strings.Contains(text, `"rv":"code"`) || strings.Contains(text, `"code":true`)
}

// overModel gives programs to the command of cbmodel, as JSON files named as the programs
// are. As many processes run at a time as there are processors, each over a folder with its
// share of the programs. It returns what each of them printed, and fails the test where one
// of them fails.
func overModel(t *testing.T, model, command string, programs []loweredCase) []string {
	t.Helper()
	shares := min(len(programs), runtime.GOMAXPROCS(0))
	printed := make([]string, shares)
	problems := make([]string, shares)
	sideBySide(shares, func(share int) {
		dir, err := os.MkdirTemp("", "cbmodel")
		if err != nil {
			problems[share] = err.Error()
			return
		}
		// What is on disk stays small, however many programs a test gives to the model.
		defer os.RemoveAll(dir)
		for i := share; i < len(programs); i += shares {
			p := programs[i]
			if err := os.WriteFile(filepath.Join(dir, p.name+".json"), []byte(mir.JSON(p.program)), 0o644); err != nil {
				problems[share] = err.Error()
				return
			}
		}
		cmd := exec.Command(model, command, dir)
		var stderr strings.Builder
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		printed[share] = strings.TrimSpace(string(out))
		if err != nil {
			lines := strings.Split(strings.TrimSpace(printed[share]+"\n"+stderr.String()), "\n")
			if len(lines) > 40 {
				lines = append(lines[:40], "...")
			}
			problems[share] = err.Error() + "\n" + strings.Join(lines, "\n")
		}
	})
	for _, problem := range problems {
		if problem != "" {
			t.Fatalf("cbmodel %s over %d programs: %s", command, len(programs), problem)
		}
	}
	return printed
}

// TestProofRoundTrip checks the pair of decision 9 of the plan of the proof: the model
// reads the JSON of every program of the corpus into its own MIR and writes it back, and
// the JSON it writes is the JSON it read. A field the model drops, misreads or does not
// know shows here.
func TestProofRoundTrip(t *testing.T) {
	model := proofModel(t)
	corpus := proofCorpus(t)
	early, lowered := lowerCorpus(t, corpus)
	if len(early) > 0 {
		t.Logf("%d must fail cases are rejected before lowering, not by the ownership checker: %s", len(early), strings.Join(early, ", "))
	}
	programs, funcs, blocks, stmts := 0, 0, 0, 0
	for _, line := range overModel(t, model, "roundtrip", lowered) {
		var p, f, b, s int
		if _, err := fmt.Sscanf(line, "cbmodel roundtrip: %d programs came back unchanged: %d functions, %d blocks, %d statements", &p, &f, &b, &s); err != nil {
			t.Fatalf("cbmodel roundtrip printed %q: %v", line, err)
		}
		programs, funcs, blocks, stmts = programs+p, funcs+f, blocks+b, stmts+s
	}
	if programs != len(lowered) {
		t.Fatalf("cbmodel roundtrip read %d programs of %d", programs, len(lowered))
	}
	t.Logf("%d programs came back unchanged: %d functions, %d blocks, %d statements", programs, funcs, blocks, stmts)
}

// modelVerdict is the verdict of the model's checker on one function, as cbmodel check
// prints it: "accept", "reject" with the rule and the statement, or "outside" with what
// part 1 leaves out.
type modelVerdict struct {
	name   string
	kind   string
	detail string
}

// modelVerdicts runs cbmodel check over programs, whose names differ, and returns the
// verdicts of each by its name, in the order of its functions.
func modelVerdicts(t *testing.T, model string, programs []loweredCase) map[string][]modelVerdict {
	t.Helper()
	verdicts := map[string][]modelVerdict{}
	for _, printed := range overModel(t, model, "check", programs) {
		for _, line := range strings.Split(printed, "\n") {
			fields := strings.Split(line, "\t")
			if len(fields) < 4 {
				t.Fatalf("cbmodel check printed a line with too few fields: %q", line)
			}
			name := strings.TrimSuffix(fields[0], ".json")
			index, err := strconv.Atoi(fields[1])
			if err != nil || index != len(verdicts[name]) {
				t.Fatalf("cbmodel check printed the functions of %s out of order: %q", name, line)
			}
			verdicts[name] = append(verdicts[name], modelVerdict{
				name: fields[2], kind: fields[3], detail: strings.Join(fields[4:], " at "),
			})
		}
	}
	return verdicts
}

// cbVerdict returns the codes that cb's ownership checker reports for the function f of
// a program, with every other function left out, and none when it accepts the function.
func cbVerdict(p mir.Program, f int) []string {
	return codesOf(own.CheckBut, p, f)
}

// refusedAsOne reports whether cb refuses the function f of a program for what the model names, where cb
// does not tell the parts of a slice or array apart, nor the length of a slice from them. detail is what the model prints: the use of a loan
// that is gone, and the statement or the terminator that makes it, as in "stale loan at b7.3". One of the
// messages of cb has to point into that statement: a mistake of cb elsewhere in the function shows so.
func refusedAsOne(p mir.Program, f int, detail string) bool {
	block, stmt := 0, 0
	if n, err := fmt.Sscanf(detail, "stale loan at b%d.%d", &block, &stmt); err != nil || n != 2 || block >= len(p.Funcs[f].Blocks) {
		return false
	}
	b := p.Funcs[f].Blocks[block]
	at := b.Term.Span
	if stmt < len(b.Stmts) {
		at = b.Stmts[stmt].Span
	}
	for _, d := range reported(own.CheckAsOne, p, f) {
		for _, label := range append([]diag.Label{d.Primary}, d.Related...) {
			if label.Span.Start < at.End && at.Start < label.Span.End {
				return true
			}
		}
	}
	return false
}

// replacesLent reports whether each message of cb on the function f of a program is about a variable that has a window
// and is given another one, or about a borrow that is given another place while an argument holds it for a call. Nothing
// is freed by it, and the window or the place that was there stays what it was, so the model accepts it. cb refuses it
// where a call was lent the variable, or a part of it, by an argument before: the call would see another window, or
// another place, than the one that is written there.
func replacesLent(p mir.Program, f int) bool {
	locals := p.Funcs[f].Locals
	held := make([]bool, len(locals)) // the borrows that an argument of a call leads through
	for _, b := range p.Funcs[f].Blocks {
		for _, s := range b.Stmts {
			if s.Kind == mir.StmtBorrow && !s.Dest.Global && locals[s.Dest.Root].Lent && !s.Base.Global {
				held[s.Base.Root] = true
			}
		}
	}
	given := []source.Span{}
	for _, b := range p.Funcs[f].Blocks {
		for _, s := range b.Stmts {
			if s.Kind != mir.StmtAssign && s.Kind != mir.StmtBorrow || s.Dest.Global || len(s.Dest.Proj) != 0 {
				continue
			}
			if l := locals[s.Dest.Root]; s.Kind == mir.StmtAssign && l.Dependent && !l.Ref || s.Kind == mir.StmtBorrow && l.Ref && held[s.Dest.Root] {
				given = append(given, s.Span)
			}
		}
	}
	found := reported(own.CheckBut, p, f)
	for _, d := range found {
		if d.Code != diag.ChangedWhileBorrowed || !slices.Contains(given, d.Primary.Span) {
			return false
		}
	}
	return len(found) > 0
}

// holdsLead reports whether a function holds a borrow for a call, so that no later argument of the call gives it
// another place. To the model that is a borrow for writing as any other: it refuses what is read there meanwhile, and
// it does not see that the borrow is given another place.
func holdsLead(f mir.Func) bool {
	for _, b := range f.Blocks {
		for _, s := range b.Stmts {
			if f.HoldsLead(s) {
				return true
			}
		}
	}
	return false
}

// gathersLent reports whether a function makes an array of values that it lends a call for a `...` parameter, where these
// are of a type with an owner: the array has the bits of each, and owns none of them. The model knows no such array, and
// takes the bits for a copy.
func gathersLent(p mir.Program, f mir.Func) bool {
	for _, b := range f.Blocks {
		for _, s := range b.Stmts {
			if s.Kind != mir.StmtAssign || mir.Gathers(p, f, s.Dest) < 0 {
				continue
			}
			operands := []mir.Operand{s.A}
			for _, o := range append(operands, s.Args...) {
				if o.Kind == mir.OperandCopy && (!p.Types.IsCopy(o.Type) || p.Types.NeedsDrop(o.Type)) {
					return true
				}
			}
		}
	}
	return false
}

// takesWindowByItsBits reports whether a function made for a deferred call has a window for writing by its
// bits (mir.Local.Borrow). The JSON of the MIR does not say so, and to the model the function may only read
// what it is lent there.
func takesWindowByItsBits(f mir.Func) bool {
	for _, param := range f.Params {
		if l := f.Locals[param]; l.Dependent && !l.Ref && l.Borrow == mir.BorrowWrite {
			return true
		}
	}
	return false
}

// reported returns what a form of the ownership checker reports for one function.
func reported(check func(p mir.Program, skip []bool) []diag.Diagnostic, p mir.Program, f int) []diag.Diagnostic {
	skip := make([]bool, len(p.Funcs))
	for i := range skip {
		skip[i] = i != f
	}
	return check(p, skip)
}

// codesOf returns the codes that a form of the ownership checker reports for one function.
func codesOf(check func(p mir.Program, skip []bool) []diag.Diagnostic, p mir.Program, f int) []string {
	codes := []string{}
	for _, d := range reported(check, p, f) {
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
	apart                                  []string // the functions that only the model refuses, since it knows no parts of a slice
}

// newOracleTally returns a tally of nothing yet.
func newOracleTally() *oracleTally {
	return &oracleTally{outside: map[string]int{}}
}

// add puts what the oracle found over other programs into the tally.
func (o *oracleTally) add(other *oracleTally) {
	o.funcs += other.funcs
	o.inScope += other.inScope
	o.bothAccept += other.bothAccept
	o.bothReject += other.bothReject
	for what, n := range other.outside {
		o.outside[what] += n
	}
	o.disagreements = append(o.disagreements, other.disagreements...)
	o.apart = append(o.apart, other.apart...)
}

// judgement is what the oracle finds over one program: the tally of its functions, whether
// the model judges every function that cb rejects, and whether cb rejects any. problem says
// what kept the oracle from judging it, and is "" otherwise.
type judgement struct {
	tally            *oracleTally
	inScope, rejects bool
	problem          string
}

// judgeAll gives programs to the model, and judges each of them as judge does. A program that
// cannot be judged fails the test.
func judgeAll(t *testing.T, model string, programs []loweredCase) []judgement {
	t.Helper()
	verdicts := modelVerdicts(t, model, programs)
	judged := make([]judgement, len(programs))
	sideBySide(len(programs), func(i int) {
		judged[i] = judge(programs[i].name, programs[i].program, verdicts[programs[i].name])
	})
	for _, j := range judged {
		if j.problem != "" {
			t.Fatal(j.problem)
		}
	}
	return judged
}

// judge compares cb's verdict and the model's on every function of the program p, which
// the report calls name, given the model's verdicts mv.
func judge(name string, p mir.Program, mv []modelVerdict) judgement {
	if len(mv) != len(p.Funcs) {
		return judgement{problem: fmt.Sprintf("%s: cbmodel check gave %d verdicts for %d functions", name, len(mv), len(p.Funcs))}
	}
	before := mir.JSON(p)
	o := newOracleTally()
	inScope, rejects := true, false
	for i, f := range p.Funcs {
		o.funcs++
		codes := cbVerdict(p, i)
		m := mv[i]
		if m.name != f.Name {
			return judgement{problem: fmt.Sprintf("%s: function %d is %s for cb and %s for the model", name, i, f.Name, m.name)}
		}
		if m.kind == "accept" && len(codes) == 1 && codes[0] == diag.CopyHeldApart {
			// The model has no rule for a change that a function literal does not see. A program
			// with one is as safe as any other: it does another thing than in Go.
			o.outside["a change that a function literal does not see"]++
			inScope = false
			rejects = true
			continue
		}
		if m.kind == "accept" && replacesLent(p, i) {
			o.outside["a window or a borrow that a call is lent, and that a later argument gives another place"]++
			inScope = false
			rejects = true
			continue
		}
		cb := "accepts"
		if len(codes) > 0 {
			cb = "rejects with " + strings.Join(codes, ", ")
			rejects = true
		}
		if takesWindowByItsBits(f) {
			o.outside["a window for writing that a deferred call is lent by its bits"]++
			inScope = inScope && len(codes) == 0
			continue
		}
		if gathersLent(p, f) {
			o.outside["an array of the values that a call is lent for a `...` parameter"]++
			inScope = inScope && len(codes) == 0
			continue
		}
		if holdsLead(f) {
			o.outside["a borrow for writing that is held for a call, and stays where it leads"]++
			inScope = inScope && len(codes) == 0
			continue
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
			if len(codes) == 0 && refusedAsOne(p, i, m.detail) {
				// To the model two parts of a slice are one slice, and who reads the length reads all
				// of it. Without these two rules cb refuses the statement that the model does.
				o.outside["parts of a slice or array that share nothing, or its length beside one"]++
				o.apart = append(o.apart, name+": "+f.Name)
				continue
			}
			o.inScope++
			if len(codes) == 0 {
				o.disagreements = append(o.disagreements, fmt.Sprintf("%s: %s: cb accepts, the model rejects: %s", name, f.Name, m.detail))
			} else {
				o.bothReject++
			}
		default:
			return judgement{problem: fmt.Sprintf("%s: %s: cbmodel check gave the verdict %q", name, f.Name, m.kind)}
		}
	}
	if mir.JSON(p) != before {
		return judgement{problem: name + ": the ownership checker changed the MIR it was given"}
	}
	return judgement{tally: o, inScope: inScope, rejects: rejects}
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
	_, lowered := lowerCorpus(t, corpus)
	judged := judgeAll(t, model, lowered)

	type tally struct{ cases, inScope int }
	byCode := map[string]*tally{}
	for _, code := range ownershipCodes {
		byCode[code] = &tally{}
	}
	o := newOracleTally()
	for i, c := range lowered {
		o.add(judged[i].tally)
		for _, code := range ownershipCodes {
			if c.expected != "" && strings.Contains(c.expected, "error["+code+"]") {
				byCode[code].cases++
				if judged[i].inScope {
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
	keptApart(t, o.apart)
}

// keptApart holds the functions that cb accepts and the model refuses, because the model knows no parts of a slice, to the
// list of them. A mistake in what cb says of the parts would add one, and nothing else would tell: each new one is read
// before it is written down, with -update.
func keptApart(t *testing.T, found []string) {
	t.Helper()
	const file = "proof_apart.txt"
	sort.Strings(found)
	list := strings.Join(found, "\n") + "\n"
	if *update {
		if err := os.WriteFile(file, []byte(list), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != list {
		t.Errorf("the functions that the model refuses for the parts of a slice alone are not those of %s:\n%s", file, list)
	}
}
