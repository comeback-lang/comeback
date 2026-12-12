package build

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/comeback-lang/comeback/internal/check"
	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/drop"
	"github.com/comeback-lang/comeback/internal/lower"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/own"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
)

// lowered returns the MIR of a must-fail case as lowering wrote it, before the
// ownership checker has looked at it.
func lowered(t *testing.T, name string) mir.Program {
	t.Helper()
	path := filepath.Join("..", "..", "tests", "fail", name+".cb")
	text, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	file := source.New(path, string(text))
	toks, diags := syntax.Lex(file)
	tree, parseDiags := syntax.Parse(file, toks)
	diags = append(diags, parseDiags...)
	info, checkDiags := check.Check(tree)
	diags = append(diags, checkDiags...)
	if len(diags) > 0 {
		t.Fatalf("%s: the front end rejects the program, so the case does not test the passes on MIR: %s", name, diags[0].Message)
	}
	program := lower.Lower(tree, info)
	if problems := mir.Verify(program); len(problems) > 0 {
		t.Fatalf("%s: the verifier rejects what lowering wrote: %v", name, problems)
	}
	return program
}

// TestFunctionValuesHaveTwoNets takes the programs that break the aliasing rule with a
// function value, a deferred call or an interface value that is lent for writing, and
// checks that two passes written apart reject each of them: the ownership checker,
// which says what is wrong with the program, and the passes that follow drop
// elaboration, which know nothing of the checker. A mistake in one of them must not
// let such a program through.
func TestFunctionValuesHaveTwoNets(t *testing.T) {
	cases := []struct {
		name string
		code string
	}{
		{"closure_grows_lent_slice", diag.UsedWhileLent},
		{"closure_grows_beside_window", diag.UsedWhileLent},
		{"closure_grows_ranged_slice", diag.HeldByLoop},
		{"closure_lent_twice", diag.OperandsOverlap},
		{"borrow_beside_writing_closure", diag.UsedWhileLent},
		{"deferred_argument_changed", diag.ChangedWhileBorrowed},
		{"deferred_calls_conflict", diag.ChangedWhileBorrowed},
		{"moved_while_deferred_call_needs_it", diag.MovedWhileBorrowed},
		{"deferred_literal_uses_turn_variable", diag.BorrowOutlives},
		{"deferred_closure_uses_turn_variable", diag.BorrowOutlives},
		{"method_value_receiver_changed", diag.ChangedWhileBorrowed},
		{"method_value_receiver_moved", diag.MovedWhileBorrowed},
		{"literal_in_init_beside_borrow", diag.ChangedWhileBorrowed},
		// Values that are lent for writing under an interface type.
		{"interface_lent_for_writing_twice", diag.OperandsOverlap},
		{"interface_lent_for_writing_and_read", diag.OperandsOverlap},
		{"interface_lent_beside_borrow", diag.ChangedWhileBorrowed},
		{"interface_lent_beside_loop_borrow", diag.ChangedWhileBorrowed},
		{"interface_inout_method_beside_borrow", diag.ChangedWhileBorrowed},
		{"seen_interface_source_changed", diag.UsedWhileLent},
		{"seen_interface_source_borrowed", diag.UsedWhileLent},
		{"seen_interface_source_moved", diag.MovedWhileBorrowed},
		// Found by the reviews at the exit of milestone 5, each a use after free that
		// both passes let through. A function value that is passed on is called.
		{"literal_captures_slice_and_its_writer", diag.UsedWhileLent},
		{"literal_passes_on_writer_in_loop", diag.UsedWhileLent},
		{"literal_captures_receiver_and_method_value", diag.UsedWhileLent},
		{"literal_lends_two_writers", diag.UsedWhileLent},
		{"deferred_call_beside_writing_literal", diag.UsedWhileLent},
		// A variable that holds a window is given another one while a function value
		// or a deferred call reaches the variable.
		{"window_rebound_while_captured", diag.ChangedWhileBorrowed},
		{"window_rebound_while_captured_for_writing", diag.UsedWhileLent},
		{"window_rebound_while_deferred_literal_reaches_it", diag.ChangedWhileBorrowed},
		{"window_rebound_while_lent_to_deferred_call", diag.UsedWhileLent},
		{"row_rebound_while_captured", diag.ChangedWhileBorrowed},
		// A deferred call that is lent a package variable for writing and names it.
		{"deferred_call_lends_package_variable_it_names", diag.LentAndNamed},
		{"deferred_method_lends_package_variable_it_names", diag.LentAndNamed},
		{"deferred_literal_lends_package_variable", diag.LentAndNamed},
		{"deferred_function_value_lends_package_variable", diag.LentAndNamed},
		{"deferred_interface_call_lends_package_variable", diag.LentAndNamed},
		{"package_variable_lent_to_function_that_calls_through_interface", diag.LentAndNamed},
		// What a deferred call is lent has to be there when the function returns.
		{"deferred_call_uses_loop_borrow_and_slice_grows", diag.BorrowOutlives},
		{"deferred_call_lent_part_of_temporary", diag.BorrowOutlives},
		{"window_of_temporary_lent_to_deferred_call", diag.BorrowOutlives},
		{"deferred_call_given_function_value_and_what_it_changes", diag.OperandsOverlap},
		// A window that is copied from a slice the caller lent for writing.
		{"window_copy_of_inout_slice_used_beside_it", diag.UsedWhileLent},
	}
	for _, c := range cases {
		program := lowered(t, c.name)
		found := own.Check(program)
		if len(found) == 0 {
			t.Errorf("%s: the ownership checker accepts the program", c.name)
		} else if found[0].Code != c.code {
			t.Errorf("%s: the ownership checker says %s, want %s", c.name, found[0].Code, c.code)
		}
		// The same program with the checker left out.
		after := drop.Elaborate(lowered(t, c.name))
		problems := mir.Verify(after)
		problems = append(problems, mir.VerifyFrees(after)...)
		problems = append(problems, mir.VerifyBorrows(after)...)
		if len(problems) == 0 {
			t.Errorf("%s: without the ownership checker, no pass on MIR rejects the program", c.name)
		}
	}
}
