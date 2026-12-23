package tests

import (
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
// an optional, a closed enum, a closed union, interface types, function types with and
// without `mutating`, arrays, and types made of those. A list that the constraints do
// not admit is refused where it is written, and is no finding; every other report is.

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
`

// family lists the types every type parameter is replaced by.
var family = []string{
	"int", "string", "float64", "bool", "FamCopy", "FamMove", "FamClean", "FamCell", "[]int", "map[string]int",
	"*int", "int?", "FamEnum", "FamUnion", "any", "error", "func()", "mutating func()", "[2]int", "[2]FamMove",
	"[]FamClean", "*FamClean", "FamMove?", "FamNamedFunc", "FamIface", "func(int) int", "(mutating func())?", "[]any",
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
	type job struct {
		source string
		what   string
	}
	jobs := []job{}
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
		if !strings.Contains(text, `"unsafe"`) {
			text = regexp.MustCompile(`(?m)^(package \w+\n)`).ReplaceAllString(text, "$1\nimport \"unsafe\"\n")
		}
		text += familyDecls
		for i, name := range names {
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
					asked := name + "[" + strings.Join(list, ", ") + "]"
					what := filepath.Base(path) + ": " + asked
					// An instance is in the part that its own name picks, so the
					// instances of one function are spread over the parts.
					if !shard.Has(what) {
						continue
					}
					jobs = append(jobs, job{source: text + "\nfunc famUse() {\n\tf := " + asked + "\n\t_ = f\n}\n", what: what})
				}
			}
		}
	}
	dir := t.TempDir()
	var lock sync.Mutex
	accepted, refused := 0, 0
	findings := []string{}
	var wait sync.WaitGroup
	next := make(chan int)
	finding := regexp.MustCompile(`(?m)^error\[(E0305|E07\d\d|E08\d\d|E13\d\d)\]`)
	code := regexp.MustCompile(`(?m)^error\[(E\d+)\]`)
	onlyValue := func(out []byte) bool {
		all := code.FindAllSubmatch(out, -1)
		for _, m := range all {
			if string(m[1]) != "E0828" {
				return false
			}
		}
		return len(all) > 0
	}
	for w := 0; w < runtime.NumCPU(); w++ {
		wait.Add(1)
		go func(w int) {
			defer wait.Done()
			file := filepath.Join(dir, "family"+strconv.Itoa(w)+".cb")
			for i := range next {
				if err := os.WriteFile(file, []byte(jobs[i].source), 0o644); err != nil {
					t.Error(err)
					continue
				}
				out, err := exec.Command(bin, "check", file).CombinedOutput()
				lock.Lock()
				switch {
				case err == nil:
					accepted++
				case onlyValue(out):
					// A function with a `from` clause is called, and is no value: its
					// instances are those that the run cases call, with copy types
					// and with move types.
					refused++
				case finding.Match(out) || !strings.Contains(string(out), "error[E"):
					first := string(out)
					if at := strings.Index(first, "\n\n"); at > 0 {
						first = first[:at]
					}
					findings = append(findings, jobs[i].what+"\n"+first)
				default:
					// The constraints do not admit the list, or the type it would
					// make is none the language has.
					refused++
				}
				lock.Unlock()
			}
		}(w)
	}
	for i := range jobs {
		next <- i
	}
	close(next)
	wait.Wait()
	for i, f := range findings {
		if i == 10 {
			t.Errorf("%d more findings are left out", len(findings)-i)
			break
		}
		t.Errorf("an instance shows what the body did not:\n%s", f)
	}
	// The whole family has more than 5000 instances that are accepted; a part of it
	// has its share of them.
	if accepted < 5000/max(shard.Count, 1) {
		t.Errorf("only %d instances were accepted of %d that were asked for: the test does not test what it should", accepted, len(jobs))
	}
	t.Logf("%d instances asked for: %d accepted, %d refused where they are written, %d findings", len(jobs), accepted, refused, len(findings))
}
