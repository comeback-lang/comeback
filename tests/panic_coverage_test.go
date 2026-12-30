package tests

import (
	"path/filepath"
	"strings"
	"testing"
)

const (
	heldRuntime   = "The package runtime"
	platformFiles = "Platform specific files"
	unwinding     = "Panics and unwinding"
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
		rule:    "Decision 8: a `//cb:build` line stands once, above the package clause, below nothing but blank lines and line comments, and holds names, `!`, `&&`, `||` and parentheses (`TestBuildLinesReadAsInGo` holds the reader to the package go/build/constraint). A `//go:build` line there is an error",
		runs:    []use{{"files_for_each_target", "host.Unix"}},
		fails:   []string{"build_line_below_block_comment", "build_line_below_package_clause", "directive_build", "build_line_twice", "build_line_misspelled", "build_line_without_condition", "build_line_ends_after_operator", "build_line_without_operator", "build_line_with_comma", "build_line_with_one_ampersand", "build_line_with_comment", "build_line_parenthesis_not_closed", "build_line_not_twice", "build_line_of_go", "build_line_of_go_beside_one_of_comeback", "build_line_of_go_below_a_block_comment", "build_line_of_go_to_ignore", "build_line_of_go_with_a_tag"},
	},
	{
		section:   platformFiles,
		rule:      "Decision 8: a name that is not found, and that a file left out for this target declares, gets a note that names the file: a function of the package, of an imported package, a method, and `main`",
		fails:     []string{"names_declared_for_other_targets", "main_declared_for_other_target"},
		onlyFails: "the rule is about a message",
	},
	{
		section:  unwinding,
		rule:     "Decisions 1 and 3: a panic leaves one function at a time; in each the deferred calls run, the last first, and then every value the function owns is freed, cleanup methods included (`TestPanicsInTurn` runs every way that the run cases have)",
		runs:     []use{{"panic_unwinds_every_frame", "defer "}, {"panic_frees_what_is_there", "cleanup()"}, {"panic_through_every_call", "("}, {"panic_in_init", "func init()"}},
		onlyRuns: "what happens when the program runs",
	},
	{
		section:  unwinding,
		rule:     "Decision 2, after the milestone: a pad with nothing to clean stays for its record, and a frame whose pad would only go on unwinding is left without entering it, where every record of its call says so; the frames with work still do it, and the trace still names every frame (`TestOnlyPadsWithNothingToDoAreMarked`, `TestTheSanitizerEntersTheFramesItMarks`, `TestTheMarksAreTheSameInTheRuntime`)",
		runs:     []use{{"panic_passes_frames_with_nothing_to_do", "func plain1("}, {"panic_passes_frames_with_nothing_to_do", "defer println"}, {"panic_passes_frames_with_nothing_to_do", "cleanup()"}},
		onlyRuns: "what happens when the program runs",
	},
	{
		section: unwinding,
		rule:    "Decision 9: `panic` takes one value of any type and moves it in, as a variable of the type `any` would",
		runs:    []use{{"panic_with_error", "panic("}, {"panic_with_number", "panic("}, {"panic_with_value_without_text", "panic("}},
		fails:   []string{"panic_with_value_the_caller_lent", "panic_with_window", "panic_with_none", "panic_without_value"},
	},
	{
		section:  unwinding,
		rule:     "Decision 10: a panic that the running program raises has a value of the package `runtime`, whose text names the length beside the index (`TestRuntimeTexts`)",
		runs:     []use{{"panic_index_slice", "["}, {"panic_divide", "/"}, {"panic_remainder", "%"}, {"panic_shift", "<<"}, {"panic_make_length", "make("}, {"panic_map_key_uncomparable", "map["}, {"panic_compare_uncomparable", "=="}},
		onlyRuns: "what the texts say",
	},
	{
		section:  unwinding,
		rule:     "Decision 11: the report prints the text of a value with a method `Error`, a string, a number or a boolean as it is, and the type of any other value, with a note; a panic in that method is a fatal error",
		runs:     []use{{"panic_with_error_number", "Error() string"}, {"panic_with_value_without_text", "panic("}, {"panic_leaves_error_method", "Error() string"}, {"panic_leaves_error_method_twice", "panic(Bad"}, {"panic_leaves_error_method_without_end", "panic(Err{"}, {"panic_leaves_cleanup_in_error_method", "panic(Err{"}},
		onlyRuns: "what the report says",
	},
	{
		section:  unwinding,
		rule:     "Decision 12: the report of a panic that nothing recovers: its value, then one line for each call that it left, the nearest first; of more than 64, the 48 nearest and the 16 farthest",
		runs:     []use{{"panic_unwinds_every_frame", "defer "}, {"panic_long_trace", "("}, {"panic_long_output", "("}},
		onlyRuns: "what the report says",
	},
	{
		section:  unwinding,
		rule:     "Decision 13: `recover` has the type `any?` and yields the value of a panic only in a function that a `defer` statement names, while the function with the statement unwinds; in every other call it yields none",
		runs:     []use{{"recover_only_where_deferred", "recover()"}, {"recover_owns_the_value", "panic(r)"}},
		onlyRuns: "what happens when the program runs",
	},
	{
		section:   unwinding,
		rule:      "Decision 14: `defer recover()` is an error, with the function literal as its fix",
		fails:     []string{"recover_deferred_by_itself"},
		onlyFails: "the literal of the fix is in every case that recovers",
	},
	{
		section: unwinding,
		rule:    "Decision 15: a function can recover when one of its `defer` statements names a function that calls `recover` itself, in any package, and then its results have names",
		runs:    []use{{"recover_keeps_the_results", "defer catch()"}, {"recover_only_where_deferred", "defer f()"}},
		fails:   []string{"recover_results_without_names", "recover_result_in_parentheses", "or_return_beside_named_whole_result", "recover_in_other_package"},
	},
	{
		section: unwinding,
		rule:    "Decision 16: after a recovery a function returns what its named results hold, as a success where it can fail, and the error that it was returning already; a result holds a value wherever a panic can pass",
		runs:    []use{{"recover_keeps_the_results", "(n int, s string, xs []int, p Res?)"}, {"recover_where_a_function_can_fail", "! error"}},
		fails:   []string{"recover_result_moved_across_call", "recover_result_without_value"},
	},
	{
		section: unwinding,
		rule:    "Decision 17: a named result whose type has no zero value may be assigned in a deferred function literal of its function: it is given a value on every way from a `recover` that yielded one, and is read only where it surely holds one; one of the type `! E` starts as success",
		runs:    []use{{"result_without_zero_value", "(resp Resp ! error)"}, {"result_handed_to_deferred_literals", "(a *Res, b *Res, count int)"}, {"recover_tested_through_variables", "panicked := recover() != none"}, {"result_in_literals_inside_deferred_literal", "out = made(\"outer again\")"}, {"result_parts_in_deferred_literal", "p := &out.list"}, {"result_starts_as_success", "(err (! error))"}, {"error_looked_at_in_place", "defer func() { &err or {"}},
		fails:   []string{"result_not_given_after_recover", "result_unsure_in_deferred_literal", "result_lent_beside_deferred_literal", "recover_tested_through_variables_wrongly", "result_moved_below_defer", "result_used_in_deferred_literal_and_not_returned", "borrow_of_result_kept_in_deferred_literal", "error_only_variable_without_value"},
	},
	{
		section: unwinding,
		rule:    "Decision 18: a `return` that names a result in its own position leaves it where it is, for the deferred calls, also beside a later value that calls a function and cannot change it",
		runs:    []use{{"result_returned_in_place", "return out"}, {"result_returned_beside_values", "return xs, len(xs)"}, {"result_returned_beside_calls", "return out, compute(n)"}},
		fails:   []string{"result_returned_out_of_place"},
	},
	{
		section: unwinding,
		rule:    "Decision 24: an argument of a copy type of a deferred call is read where the `defer` statement stands, also from what the same call is lent for writing",
		runs:    []use{{"defer_argument_read_where_it_stands", "defer s.add(s.n)"}, {"deferred_function_value_beside_copy", "defer run(t.grow, t.n, t.s)"}},
		fails:   []string{"defer_argument_lent_while_written"},
	},
	{
		section:  unwinding,
		rule:     "Decision 25: a program for a native target has debug line information, with the names of files that a panic prints and no folder of the machine (`TestLines` reads it back from every run case; the check `EveryCallHasAPlace` and `TestDroppedLinesAreAMistake` hold the compiler to what LLVM asks for)",
		runs:     []use{{"panic_replaced", "panic("}},
		onlyRuns: "what a debugger reads",
	},
	{
		section:  unwinding,
		rule:     "The exit programs: a panic raised five frames deep runs every deferred call in order and frees every owner, and the top frame recovers and prints the value; a server that turns the panic of one request into its error; an unrecovered panic with its trace; a cleanup method that panics",
		runs:     []use{{"unwind", "v := recover() or {"}, {"server", "func (s inout Server) Handle(req Request) (resp Response ! error)"}, {"unrecovered", "panic(Broken{"}, {"cleanup_fatal", "c.pending[0]"}},
		onlyRuns: "what happens when the programs run",
	},
	{
		section:  unwinding,
		rule:     "Decision 19: a panic in a deferred call leaves the function after the deferred calls that are left have run, and replaces the panic that was on its way, which the report shows first",
		runs:     []use{{"panic_in_deferred_call_at_return", "defer "}, {"panic_replaced", "defer "}, {"panic_replaced_twice", "defer "}, {"panic_deferred_itself", "defer panic("}},
		onlyRuns: "what happens when the program runs",
	},
	{
		section:  unwinding,
		rule:     "Decision 20: a panic that leaves a cleanup method is a fatal error, decided before any frame is left; the report shows the panics that were on their way after it",
		runs:     []use{{"panic_leaves_cleanup", "cleanup()"}, {"panic_leaves_cleanup_while_unwinding", "cleanup()"}, {"panic_leaves_cleanup_in_deferred_call", "recovers("}, {"panic_leaves_cleanup_after_second_search", "recover()"}, {"panic_leaves_cleanup_for_panic_without_text", "Error() string"}, {"panic_leaves_cleanup_of_its_value", "cleanup()"}},
		onlyRuns: "what happens when the program runs",
	},
	{
		section:  unwinding,
		rule:     "Decisions 21 and 22: out of memory is a fatal error with the trace of where the memory was asked for",
		runs:     []use{{"panic_out_of_memory", "make("}},
		onlyRuns: "what happens when the program runs",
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
		// A case about a loop over a function in a deferred call belongs to milestone 8.
		if name := strings.TrimSuffix(filepath.Base(path), ".err"); !named[name] && !genericNamed()[name] {
			t.Errorf("the must-fail case %s (%s) belongs to no decision of the table of milestone 7", name, m[1])
		}
	}
}
