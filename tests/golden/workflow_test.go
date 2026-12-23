package golden

import (
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// TestWorkflowNamesEveryPart holds the CI workflow to the parts it cuts the suites
// into. A test knows its own part and nothing of the others: whether the jobs name
// every part between them is written in the workflow alone. A list that misses a part,
// or names one twice, would leave cases that no job runs, and every job would pass.
func TestWorkflowNamesEveryPart(t *testing.T) {
	path := "../../.github/workflows/ci.yml"
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading the CI workflow: %v", err)
	}
	text := string(data)
	lists := regexp.MustCompile(`(?m)^\s*part:\s*\[([^\]]*)\]`).FindAllStringSubmatch(text, -1)
	if len(lists) != 1 {
		t.Fatalf("%s has %d `part: [...]` matrix lines, want exactly 1", path, len(lists))
	}
	parts := []string{}
	for _, field := range strings.Split(lists[0][1], ",") {
		parts = append(parts, strings.Trim(strings.TrimSpace(field), `'"`))
	}
	listed := map[string]bool{}
	for i, written := range parts {
		shard, err := ParseShard(written)
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		// The parts of one count, each once, in their order: 1/n to n/n.
		if shard.Count != len(parts) || shard.Index != i+1 {
			t.Fatalf("%s cuts the suites into %v: want the parts 1/%d to %d/%d, each once and in order", path, parts, len(parts), len(parts), len(parts))
		}
		listed[written] = true
	}

	// An entry that takes a part out of the matrix names a part of the list: one that
	// names another would take nothing out, and a suite that is one job would run as
	// several.
	for _, m := range regexp.MustCompile(`(?m)^\s*part:\s*['"]?([0-9]+/[0-9]+)['"]?\s*$`).FindAllStringSubmatch(text, -1) {
		if !listed[m[1]] {
			t.Errorf("%s leaves out the part %s, which is not one of %v", path, m[1], parts)
		}
	}

	// Each suite that is cut is given its part: a job that forgot it would run every
	// case, and so would each of its siblings.
	for _, recipe := range []string{"golden", "sanitize", "panics"} {
		if !strings.Contains(text, "just "+recipe+" ${{ matrix.part }}") {
			t.Errorf("%s does not run `just %s ${{ matrix.part }}`", path, recipe)
		}
	}

	// A part that held no case would pass with nothing run. With the cases there are,
	// every part of this count holds some of each kind that the suites walk.
	for _, kind := range []string{"run", "fail"} {
		cases, err := Discover("../" + kind)
		if err != nil {
			t.Fatal(err)
		}
		for index := 1; index <= len(parts); index++ {
			held := 0
			for _, c := range cases {
				if (Shard{Index: index, Count: len(parts)}).Has(c.Name) {
					held++
				}
			}
			if held == 0 {
				t.Errorf("part %s holds no %s case", strconv.Itoa(index)+"/"+strconv.Itoa(len(parts)), kind)
			}
		}
	}
}
