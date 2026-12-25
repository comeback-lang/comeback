package tests

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// The promise of a function with type parameters, tested and not trusted. Its body is
// followed once, on stand in types, and what passes there has to pass for every list of
// type arguments that the constraints admit. A finding in an instance that the first
// check missed is reported as a mistake of cb (E0305), so the promise is broken
// wherever such a report can be made to appear.
//
// TestFamilyOfTypes asks for every function with type parameters of the run cases with
// each type of a family: a number, a string, a copy struct, a move struct, a struct
// with a cleanup method, a struct that holds a cell, a slice, a map, an owning pointer,
// an optional, a shared value, a Ref and a Handle of an arena, a closed enum, a closed union, interface types, function types with and
// without `mutating`, arrays, and types made of those. A list that the constraints do
// not admit is refused where it is written, and is no finding; every other report is.
//
// The instances of one function are asked for in one program, each by a function of its
// own, and those that are refused are taken out until cb accepts the program: starting cb
// once for each of more than 16000 instances took two thirds of the golden suite. An
// instance that a report may be a finding about is asked for once more, alone, and that
// answer counts.

// familyDecls declares the types of the family that have a name.
const familyDecls = `
type FamCopy struct { n int }
type FamMove struct { s []int }
type FamClean struct { n int }
func (f inout FamClean) cleanup() {}
type FamCell struct { c unsafe.Cell[int] }
type FamEnum enum {
	_ = iota
	FamLow
	FamHigh
}
type FamUnion interface { int | []int }
type FamNamedFunc func(int) int
type FamIface interface { Fam() int }
type FamRef arena.Ref[FamMove]
type FamHandle arena.Handle[FamMove]
`

// family lists the types every type parameter is replaced by.
var family = []string{
	"int", "string", "float64", "bool", "FamCopy", "FamMove", "FamClean", "FamCell", "[]int", "map[string]int",
	"*int", "int?", "FamEnum", "FamUnion", "any", "error", "func()", "mutating func()", "[2]int", "[2]FamMove",
	"[]FamClean", "*FamClean", "FamMove?", "FamNamedFunc", "FamIface", "func(int) int", "(mutating func())?", "[]any",
	"shared FamMove", "shared FamCell?", "shared any", "FamRef", "FamRef?", "FamHandle",
}

// genericFuncs returns the functions that a file declares with type parameters, each
// with the number of its type parameters. Methods are left out: they are asked for
// through their types.
func genericFuncs(text string) ([]string, []int) {
	names, counts := []string{}, []int{}
	for _, m := range regexp.MustCompile(`(?m)^func ([A-Za-z_0-9]+)\[`).FindAllStringSubmatchIndex(text, -1) {
		depth, groups, nested := 1, 1, 0
		for i := m[1]; i < len(text) && depth > 0; i++ {
			switch text[i] {
			case '[':
				depth++
			case ']':
				depth--
			case '(', '{':
				nested++
			case ')', '}':
				nested--
			case ',':
				if depth == 1 && nested == 0 {
					groups++
				}
			}
		}
		names = append(names, text[m[2]:m[3]])
		counts = append(counts, groups)
	}
	return names, counts
}

// instance is a function of a run case with a list of type arguments.
type instance struct {
	asked string // as a program writes it: `Map[int, string]`
	what  string // with the file of the function in front, as a failure names it
}

// relatives are the instances of one function that a part of the suite asks for.
type relatives struct {
	source string // the file of the function, with the types of the family
	list   []instance
}

// familyLines is how many lines the function takes that asks for one instance.
const familyLines = 5

// program returns the program that asks for each instance of the list, and the line
// that the function which asks for the first one starts on. The others follow it.
func (r relatives) program(list []instance) (string, int) {
	var b strings.Builder
	b.WriteString(r.source)
	for i, in := range list {
		fmt.Fprintf(&b, "\nfunc famUse%d() {\n\tf := %s\n\t_ = f\n}\n", i, in.asked)
	}
	// The line after the empty one that stands in front of the first function.
	return b.String(), strings.Count(r.source, "\n") + 2
}

// verdicts counts what the instances of the family came to.
type verdicts struct {
	accepted int
	refused  int
	findings []string
}

// familyReport is what the test reads of a diagnostic: its code, and the lines it shows.
type familyReport struct {
	Code    string
	Primary familySpan
	Related []familySpan
}

type familySpan struct {
	File  string
	Start struct{ Line int }
}

// familyCheck asks cb about instances, in a file of its own.
type familyCheck struct {
	bin  string
	file string
	verdicts
}

var (
	familyFinding = regexp.MustCompile(`^(E0305|E07\d\d|E08\d\d|E13\d\d)$`)
	familyCode    = regexp.MustCompile(`(?m)^error\[(E\d+)\]`)
)

// onlyRefused reports whether an instance that cb reports these codes for is refused where
// it is written: the constraints do not admit the list, or the type it would make is none
// the language has. A method whose result borrows from its receiver is called, and is no
// value (E0828): its instances are those that the run cases call, with copy types and with
// move types.
func onlyRefused(codes []string) bool {
	for _, code := range codes {
		if code != "E0828" && familyFinding.MatchString(code) {
			return false
		}
	}
	return len(codes) > 0
}

// together judges the instances of a function, all in one program.
func (c *familyCheck) together(r relatives) error {
	left := r.list
	for len(left) > 0 {
		text, first := r.program(left)
		if err := os.WriteFile(c.file, []byte(text), 0o644); err != nil {
			return err
		}
		out, err := exec.Command(c.bin, "check", "--diagnostics=json", c.file).CombinedOutput()
		if err == nil {
			c.accepted += len(left)
			return nil
		}
		// The codes reported for each instance: a report belongs to the instance whose
		// function it points into, first or beside something else.
		codes := make([][]string, len(left))
		for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
			var d familyReport
			if json.Unmarshal([]byte(line), &d) != nil {
				// No report at all: cb ended in another way.
				return c.alone(r, left)
			}
			at := -1
			for _, span := range append([]familySpan{d.Primary}, d.Related...) {
				if i := (span.Start.Line - first) / familyLines; span.File == c.file && span.Start.Line >= first && i < len(left) {
					at = i
					break
				}
			}
			if at < 0 {
				// It speaks of the function itself, or of several instances.
				return c.alone(r, left)
			}
			codes[at] = append(codes[at], d.Code)
		}
		rest, doubtful := []instance{}, []instance{}
		for i, in := range left {
			switch {
			case len(codes[i]) == 0:
				rest = append(rest, in)
			case onlyRefused(codes[i]):
				c.refused++
			default:
				doubtful = append(doubtful, in)
			}
		}
		if err := c.alone(r, doubtful); err != nil {
			return err
		}
		left = rest
	}
	return nil
}

// alone judges each instance of the list in a program of its own.
func (c *familyCheck) alone(r relatives, list []instance) error {
	for _, in := range list {
		text, _ := r.program([]instance{in})
		if err := os.WriteFile(c.file, []byte(text), 0o644); err != nil {
			return err
		}
		out, err := exec.Command(c.bin, "check", c.file).CombinedOutput()
		codes := []string{}
		for _, m := range familyCode.FindAllSubmatch(out, -1) {
			codes = append(codes, string(m[1]))
		}
		switch {
		case err == nil:
			c.accepted++
		case onlyRefused(codes):
			c.refused++
		default:
			first := string(out)
			if at := strings.Index(first, "\n\n"); at > 0 {
				first = first[:at]
			}
			c.findings = append(c.findings, in.what+"\n"+first)
		}
	}
	return nil
}

func TestFamilyOfTypes(t *testing.T) {
	if os.Getenv("CB_GOLDEN") == "" {
		t.Skip("set CB_GOLDEN=1 and CB_BIN to run the test over the family of types")
	}
	bin := os.Getenv("CB_BIN")
	shard := part(t)
	paths, err := filepath.Glob(filepath.Join("run", "*.cb"))
	if err != nil {
		t.Fatal(err)
	}
	jobs := []relatives{}
	asked := 0
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		text := string(data)
		names, counts := genericFuncs(text)
		if len(names) == 0 {
			continue
		}
		for _, path := range []string{"unsafe", "arena"} {
			if !strings.Contains(text, `"`+path+`"`) {
				text = regexp.MustCompile(`(?m)^(package \w+\n)`).ReplaceAllString(text, "$1\nimport \""+path+"\"\n")
			}
		}
		text += familyDecls
		for i, name := range names {
			r := relatives{source: text}
			for _, member := range family {
				lists := [][]string{}
				same := []string{}
				for k := 0; k < counts[i]; k++ {
					same = append(same, member)
				}
				lists = append(lists, same)
				for k := 0; k < counts[i] && counts[i] > 1; k++ {
					for _, rest := range []string{"FamMove", "int"} {
						list := []string{}
						for j := 0; j < counts[i]; j++ {
							if j == k {
								list = append(list, member)
							} else {
								list = append(list, rest)
							}
						}
						lists = append(lists, list)
					}
				}
				for _, list := range lists {
					in := instance{asked: name + "[" + strings.Join(list, ", ") + "]"}
					in.what = filepath.Base(path) + ": " + in.asked
					// An instance is in the part that its own name picks, so the
					// instances of one function are spread over the parts.
					if shard.Has(in.what) {
						r.list = append(r.list, in)
					}
				}
			}
			if len(r.list) > 0 {
				jobs = append(jobs, r)
				asked += len(r.list)
			}
		}
	}
	dir := t.TempDir()
	var lock sync.Mutex
	total := verdicts{}
	var wait sync.WaitGroup
	next := make(chan relatives)
	for w := 0; w < runtime.NumCPU(); w++ {
		wait.Add(1)
		go func(w int) {
			defer wait.Done()
			c := familyCheck{bin: bin, file: filepath.Join(dir, "family"+strconv.Itoa(w)+".cb")}
			for r := range next {
				if err := c.together(r); err != nil {
					t.Error(err)
				}
			}
			lock.Lock()
			defer lock.Unlock()
			total.accepted += c.accepted
			total.refused += c.refused
			total.findings = append(total.findings, c.findings...)
		}(w)
	}
	for _, r := range jobs {
		next <- r
	}
	close(next)
	wait.Wait()
	for i, f := range total.findings {
		if i == 10 {
			t.Errorf("%d more findings are left out", len(total.findings)-i)
			break
		}
		t.Errorf("an instance shows what the body did not:\n%s", f)
	}
	if judged := total.accepted + total.refused + len(total.findings); judged != asked {
		t.Errorf("%d instances were asked for and %d were judged", asked, judged)
	}
	// The whole family has more than 5000 instances that are accepted; a part of it
	// has its share of them.
	if total.accepted < 5000/max(shard.Count, 1) {
		t.Errorf("only %d instances were accepted of %d that were asked for: the test does not test what it should", total.accepted, asked)
	}
	t.Logf("%d instances of %d functions asked for: %d accepted, %d refused where they are written, %d findings", asked, len(jobs), total.accepted, total.refused, len(total.findings))
}
