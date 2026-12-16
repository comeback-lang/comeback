package tests

import (
	"path/filepath"
	"strings"
	"testing"
)

const (
	heldRuntime   = "The package runtime"
	platformFiles = "Platform specific files"
)

// panicRules is the exit test of milestone 7 made mechanical: every decision of its plan
// that a program can keep or break, each with its cases. The table grows with the stages
// of the milestone.
var panicRules = []rule{
	{
		section: heldRuntime,
		rule:    "Decision 4: the package `runtime` comes with cb, is compiled with every program, and a program keeps what it reaches of it (`TestProgramKeepsWhatItReachesOfRuntime`); it is imported by its name, like any package, and no other package of Go's standard library comes with cb yet",
		runs:    []use{{"runtime_error", "import \"runtime\""}},
		fails:   []string{"runtime_package_below", "runtime_not_imported"},
	},
	{
		section:   heldRuntime,
		rule:      "Decision 5: the directives of the package `runtime` are unknown everywhere else",
		fails:     []string{"directive_of_the_runtime"},
		onlyFails: "no program may write one",
	},
	{
		section: heldRuntime,
		rule:    "Decision 6: the package exports one name, the interface `runtime.Error`: `Error() string` and `RuntimeError()`",
		runs:    []use{{"runtime_error", "case runtime.Error:"}, {"runtime_error", "e.RuntimeError()"}},
		fails:   []string{"runtime_has_no_such_name", "runtime_error_not_implemented"},
	},
	{
		section: platformFiles,
		rule:    "Decision 7: the names are Go's: the systems `linux`, `darwin` and `wasip1`, the processors `amd64`, `arm64` and `wasm`, and `unix` in a `//cb:build` line; every other system and processor that Go names is known and false on every target, and any other name is an error (`TestSelectionIsThatOfGo` holds the selection to the package go/build, for every target)",
		runs:    []use{{"files_for_each_target", "host.Unix == (host.System == \"linux\" || host.System == \"darwin\")"}, {"files_for_each_target", "host.Wide == (host.Processor != \"wasm\")"}},
		fails:   []string{"build_line_names_not_known", "build_line_ignore"},
	},
	{
		section: platformFiles,
		rule:    "Decision 8: a file whose name ends in a system, a processor or both, or whose `//cb:build` line does not hold, is no part of the package on that target; a package without a file for the target is an error that lists each file with its reason",
		runs:    []use{{"files_for_each_target", "host.Pair() == host.System+\"/\"+host.Processor"}},
		fails:   []string{"package_without_file_for_target", "import_of_package_without_file_for_target"},
	},
	{
		section: platformFiles,
		rule:    "Decision 8: a `//cb:build` line stands once, above the package clause, below nothing but blank lines and line comments, and holds names, `!`, `&&`, `||` and parentheses (`TestBuildLinesReadAsInGo` holds the reader to the package go/build/constraint)",
		runs:    []use{{"files_for_each_target", "host.Unix"}},
		fails:   []string{"build_line_below_block_comment", "build_line_below_package_clause", "directive_build", "build_line_twice", "build_line_misspelled", "build_line_without_condition", "build_line_ends_after_operator", "build_line_without_operator", "build_line_with_comma", "build_line_with_one_ampersand", "build_line_with_comment", "build_line_parenthesis_not_closed", "build_line_not_twice"},
	},
	{
		section:   platformFiles,
		rule:      "Decision 8: a name that is not found, and that a file left out for this target declares, gets a note that names the file: a function of the package, of an imported package, a method, and `main`",
		fails:     []string{"names_declared_for_other_targets", "main_declared_for_other_target"},
		onlyFails: "the rule is about a message",
	},
}

// panicNamed returns the must-fail cases that the table of milestone 7 names. The tables
// of the earlier milestones leave them to it, since a case has the code of the family it
// is nearest to.
func panicNamed() map[string]bool {
	named := map[string]bool{}
	for _, r := range panicRules {
		for _, name := range r.fails {
			named[name] = true
		}
	}
	return named
}

// TestEveryDecisionOfMilestone7HasItsCases holds the table to the tree: every decision
// has a program that runs by it and one that must fail, or says why not, and every
// must-fail case of the family E13xx (`panic` and `recover`) belongs to a decision.
func TestEveryDecisionOfMilestone7HasItsCases(t *testing.T) {
	named, _ := checkRules(t, panicRules)
	paths, err := filepath.Glob("fail/*.err")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range paths {
		expected, _ := readCase(path)
		m := errorHeader.FindStringSubmatch(expected)
		if m == nil || m[1] < "E1300" || m[1] >= "E1400" {
			continue
		}
		if name := strings.TrimSuffix(filepath.Base(path), ".err"); !named[name] {
			t.Errorf("the must-fail case %s (%s) belongs to no decision of the table of milestone 7", name, m[1])
		}
	}
}
