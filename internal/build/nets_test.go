package build

import (
	"crypto/sha256"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/drop"
	"github.com/comeback-lang/comeback/internal/load"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/own"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/target"
	"github.com/comeback-lang/comeback/internal/types"
)

// lowered returns the MIR of a must-fail case as lowering wrote it, before the
// ownership checker has looked at it.
func lowered(t *testing.T, name string) mir.Program {
	t.Helper()
	return loweredCase(t, "fail", name)
}

// loweredCase is lowered for a case of any kind: kind is the folder of `tests` that
// the case is in.
func loweredCase(t *testing.T, kind string, name string) mir.Program {
	t.Helper()
	return loweredAt(t, filepath.Join("..", "..", "tests", kind, name+".cb"))
}

// loweredAt is lowered for a program at a path: a file, or the directory of its package
// main. It is loaded as a build loads it, so it may import other packages, `runtime`
// among them.
func loweredAt(t *testing.T, path string) mir.Program {
	t.Helper()
	prog, found := load.LoadWith([]string{path}, target.Native, headerReader{opts: Options{Target: target.Native}})
	if len(found) > 0 {
		t.Fatalf("%s: the program is not loaded: %s", path, found[0].Message)
	}
	program, _, diags := front(prog, found, target.Native, true, false, []string{})
	if len(diags) > 0 {
		t.Fatalf("%s: the front end rejects the program, so the case does not test the passes on MIR: %s", path, diags[0].Message)
	}
	if problems := mir.Verify(program); len(problems) > 0 {
		t.Fatalf("%s: the verifier rejects what lowering wrote: %v", path, problems)
	}
	return program
}

// sideBySide hands each program to a function, as many at a time as there are processors,
// and returns when the last has been looked at.
func sideBySide(t *testing.T, paths []string, look func(t *testing.T, path string)) {
	t.Helper()
	t.Run("programs", func(t *testing.T) {
		for _, path := range paths {
			t.Run(filepath.Base(path), func(t *testing.T) {
				t.Parallel()
				look(t, path)
			})
		}
	})
}

// TestFunctionValuesHaveTwoNets takes the programs that break the aliasing rule with a
// function value, a deferred call or an interface value that is lent for writing, and
// checks that two passes written apart reject each of them: the ownership checker,
// which says what is wrong with the program, and the passes that follow drop
// elaboration, which know nothing of the checker. A mistake in one of them must not
// let such a program through.
func TestFunctionValuesHaveTwoNets(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		code string
	}{
		{"closure_grows_lent_slice", diag.UsedWhileLent},
		{"closure_grows_beside_window", diag.UsedWhileLent},
		{"closure_grows_ranged_slice", diag.HeldByLoop},
		{"closure_lent_twice", diag.OperandsOverlap},
		{"borrow_beside_writing_closure", diag.UsedWhileLent},
		{"borrow_beside_function_value_called_in_literal", diag.UsedWhileLent},
		{"function_value_replaced_in_literal_while_another_calls_it", diag.UsedWhileLent},
		{"deferred_argument_changed", diag.ChangedWhileBorrowed},
		{"deferred_calls_conflict", diag.ChangedWhileBorrowed},
		{"moved_while_deferred_call_needs_it", diag.MovedWhileBorrowed},
		// A value moved into a place that a borrow reaches inside it: the store
		// through the borrow follows the move.
		{"owner_moved_into_place_borrowed_from_it", diag.MovedWhileBorrowed},
		{"struct_moved_into_part_of_itself_through_borrow", diag.MovedWhileBorrowed},
		{"owner_moved_into_element_borrowed_from_it", diag.MovedWhileBorrowed},
		{"owner_assigned_to_itself_through_borrow", diag.MovedWhileBorrowed},
		{"deferred_literal_uses_turn_variable", diag.BorrowOutlives},
		{"deferred_literal_calls_function_value_of_inner_block", diag.BorrowOutlives},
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
		{"deferred_call_beside_writing_literal", diag.OperandsOverlap},
		// A variable that holds a window is given another one while a function value
		// or a deferred call reaches the variable.
		{"window_rebound_while_captured", diag.ChangedWhileBorrowed},
		{"window_rebound_while_captured_for_writing", diag.UsedWhileLent},
		{"window_rebound_while_deferred_literal_reaches_it", diag.ChangedWhileBorrowed},
		{"window_rebound_while_lent_to_deferred_call", diag.UsedWhileLent},
		// A deferred call that is lent a package variable for writing and names it.
		{"deferred_call_lends_package_variable_it_names", diag.LentAndNamed},
		{"deferred_method_lends_package_variable_it_names", diag.LentAndNamed},
		{"deferred_literal_lends_package_variable", diag.LentAndNamed},
		{"deferred_function_value_lends_package_variable", diag.LentAndNamed},
		{"deferred_interface_call_lends_package_variable", diag.LentAndNamed},
		{"package_variable_lent_to_function_that_calls_through_interface", diag.LentAndNamed},
		// A call through an interface value reaches the method of every type that
		// implements the interface, stored in one or not, and what those call.
		{"interface_call_lends_package_variable_method_names", diag.LentAndNamed},
		{"interface_call_lends_package_variable_named_by_type_never_stored", diag.LentAndNamed},
		{"package_variable_lent_to_function_that_calls_through_function_value", diag.LentAndNamed},
		// A function of C calls every function of the program that C can know.
		{"called_function_names_lent_variable", diag.LentAndNamed},
		{"called_function_named_for_c_names_lent_variable", diag.LentAndNamed},
		// What a deferred call is lent has to be there when the function returns.
		{"deferred_call_uses_loop_borrow_and_slice_grows", diag.BorrowOutlives},
		{"deferred_call_lent_part_of_temporary", diag.BorrowOutlives},
		{"window_of_temporary_lent_to_deferred_call", diag.BorrowOutlives},
		{"deferred_call_given_function_value_and_what_it_changes", diag.OperandsOverlap},
		// A window that is copied from a slice the caller lent for writing.
		{"window_copy_of_inout_slice_used_beside_it", diag.UsedWhileLent},
		// Step 5a. What is lent to an `inout var` parameter may get another slice: the
		// loop that walks it, the borrow into it and the deferred call that was lent
		// a part of it would be left with storage that is gone.
		{"inout_var_lent_inside_range_loop", diag.HeldByLoop},
		{"inout_var_lent_while_element_borrowed", diag.ChangedWhileBorrowed},
		{"inout_var_method_called_inside_range_loop", diag.HeldByLoop},
		{"inout_var_function_value_called_inside_range_loop", diag.HeldByLoop},
		{"interface_with_inout_var_method_lent_inside_range_loop", diag.HeldByLoop},
		{"interface_with_inout_var_method_lent_beside_window", diag.ChangedWhileBorrowed},
		{"deferred_inout_var_call_beside_deferred_window", diag.ChangedWhileBorrowed},
		{"deferred_inout_var_method_beside_deferred_window", diag.ChangedWhileBorrowed},
		// Step 5a. `swap` on an element and a part of that element.
		{"swap_element_with_part_of_element", diag.OperandsOverlap},
		// Step 5a. A window for writing that is copied to another variable lends on.
		{"window_lent_on_written_beside_copy", diag.UsedWhileLent},
		{"window_lent_on_written_while_copy_read", diag.ChangedWhileBorrowed},
		{"window_lent_on_borrowed_while_copy_writes", diag.UsedWhileLent},
		{"window_lent_on_twice", diag.UsedWhileLent},
		{"window_lent_on_through_two_copies", diag.UsedWhileLent},
		// Step 5a. A variable that reads a slice lent for writing leaves it to be read.
		{"window_of_inout_slice_read_while_slice_written", diag.ChangedWhileBorrowed},
		// Step 5b. A deferred call holds what it was given, or what a function literal
		// it runs uses, until the function returns: a change in between would leave it
		// with storage that is gone.
		{"place_changed_after_borrow_given_to_deferred_call_went_on", diag.UsedWhileLent},
		{"part_changed_after_borrow_given_to_deferred_call_went_on", diag.UsedWhileLent},
		{"slice_changed_after_window_given_to_deferred_call_went_on", diag.ChangedWhileBorrowed},
		{"place_changed_after_block_of_borrow_that_deferred_literal_names", diag.UsedWhileLent},
		{"place_changed_before_panic_while_deferred_literal_names_borrow", diag.ChangedWhileBorrowed},
		{"place_changed_while_deferred_call_given_borrow_uses_it", diag.UsedWhileLent},
		// The one write through `cur` comes after it was given another place: the
		// first place is borrowed for reading (ruling of 2026-12-15).
		{"place_changed_while_deferred_literal_names_borrow_made_from_another", diag.ChangedWhileBorrowed},
		{"place_changed_while_deferred_literal_names_borrow_of_it", diag.UsedWhileLent},
		{"place_changed_while_deferred_variable_with_literal_names_borrow", diag.UsedWhileLent},
		{"place_changed_while_deferred_literal_uses_borrow_unwrapped_from_optional", diag.UsedWhileLent},
		{"place_changed_while_deferred_call_uses_borrow_of_type_switch", diag.UsedWhileLent},
		{"place_changed_while_deferred_function_value_calls_literal_that_uses_borrow", diag.UsedWhileLent},
		{"borrow_changed_before_variable_with_literal_is_deferred", diag.UsedWhileLent},
		{"variable_changed_before_variable_with_literal_is_deferred", diag.UsedWhileLent},
		{"slice_grown_while_deferred_literal_names_window_of_it", diag.UsedWhileLent},
		{"deferred_call_given_held_literal_among_other_values", diag.UsedWhileLent},
		{"deferred_method_call_given_held_literal", diag.UsedWhileLent},
		{"deferred_call_grows_slice_another_deferred_call_borrows", diag.UsedWhileLent},
		{"deferred_variable_with_literal_writes_through_borrow_another_deferred_call_changes", diag.UsedWhileLent},
		{"deferred_call_borrows_same_slice_in_every_turn", diag.UsedWhileLent},
		{"deferred_calls_of_loop_take_turns_with_borrow", diag.ChangedWhileBorrowed},
		{"deferred_call_replaces_element_another_deferred_call_borrows", diag.ChangedWhileBorrowed},
		{"window_of_loop_turn_lent_to_deferred_call", diag.BorrowOutlives},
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

// TestOnceFuncHasTwoNets takes the programs that call a `once func`, or lend it on, where
// its one call may be gone, and those that use what a literal took over: the ownership
// checker says so in the words of the program, and the passes that follow drop elaboration
// find it too. The parameter does not own what it was lent, which is never moved, so both
// follow the temporary that stands for its one call.
func TestOnceFuncHasTwoNets(t *testing.T) {
	for _, name := range []string{"once_func_called_twice", "once_literal_took_it_over"} {
		program := lowered(t, name)
		found := own.Check(program)
		if len(found) == 0 {
			t.Errorf("%s: the ownership checker accepts the program", name)
		} else if found[0].Code != diag.UsedAfterMove {
			t.Errorf("%s: the ownership checker says %s, want %s", name, found[0].Code, diag.UsedAfterMove)
		}
		after := drop.Elaborate(lowered(t, name))
		problems := mir.Verify(after)
		problems = append(problems, mir.VerifyFrees(after)...)
		if len(problems) == 0 {
			t.Errorf("%s: without the ownership checker, no pass on MIR rejects the program", name)
		}
	}
}

// TestBorrowsOnTwoWaysHaveTwoNets takes programs in which borrows are given places on
// two ways through a function, and a write does reach what another borrow refers to.
// The passes that follow drop elaboration keep the ways through a function apart, and
// know a place by the borrow it was reached through, so that they accept the programs
// of `tests/run/borrows_that_never_go_together.cb`. These are the same shapes with the
// mistake in them: both nets must still reject each one, the second without the first.
//
// The last three are mistakes that the second net once let through. In two of them a
// place lies more steps down than the pass follows, and the borrow it was reached
// through tells what the steps cannot. In the third a cursor is given a place inside a
// window that was made from it, and a write through the window is no longer a write
// through what the cursor refers to.
//
// The three after those are about what the second net keeps of a borrow that may refer
// to many places. A place that is reached through several borrows is one place, however
// many borrows lead to it: eighteen ways to reach nine places, or three, do not make
// the pass give up the places. And of two ways to reach one place, the one that less is
// known of does not stand for the other: a borrow that was made from a cursor is still
// known by the cursor when it may also have been made from the owner.
//
// The four after those are about the limits themselves. A place that is known in two
// ways, followed to its end and not, counts once. When the places are too many, the
// owner with the most of them is the one whose places are given up, so that what the
// borrow refers to in another owner stays known, also when the first owner gives up
// twice. And a block with more ways in than the pass keeps apart still keeps what one
// way alone says.
//
// The last three are about what the pass knows of the ways a place is met on. A cursor
// that is given what a raw pointer points at starts anew, and one that is given a place
// again and again is known less and less: neither may make the pass take two places for
// places that are never met together when they are. Nor may a cursor that starts anew
// on one way of many that the pass keeps as one.
//
// The four after those are about what a deferred call reaches by a borrow. A write
// through the borrow, or through what was made from it, leaves the call's place as it
// is only where it is a write through the borrow as it stood when the call took it:
// not where the borrow was given another place between the two, in either order.
//
// The three after those are about how the pass follows a function. A block is followed
// again each time a way into it brings something new, also where the pass keeps several
// ways in as one.
//
// The seven after those are about a deferred call again. The pass counts only so far
// how many places back a call took a borrow: past the count, a write through what was
// made from the borrow before the call took it still may not free the call's place,
// whether the call is a literal, a call that is lent the borrow, one of a loop of them,
// or a function value that is deferred later. Two deferred calls that reach their
// places by one borrow, at two places of it, are not each other's to write. And a
// function value takes a borrow where its literal is written, not where it is deferred.
//
// The two after those are about a state that stands for several ways, on one of which
// a cursor refers to nothing the pass knows: the place the cursor is given next agrees
// with all that the state knows of the cursor, by the count and by the statements.
//
// The last five are about where a write leaves a place. What a deferred call reaches by
// a borrow is the storage of a place: a write to the place or to a part of it leaves
// it there, and a write to what owns it does not, whoever writes and whatever else
// the writer holds: a function value that was given the borrow at another time, a
// call that is given the owner beside something made from the borrow, a call in a
// loop. A window holds the elements a slice owns, which a new value of the slice
// frees. Steps that the pass followed tell also where it did not follow a place to
// its end.
func TestBorrowsOnTwoWaysHaveTwoNets(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		code string
	}{
		{"borrows_given_one_place_under_condition_then_written", diag.UsedWhileLent},
		{"cursor_stepped_under_condition_then_next_freed_while_borrowed", diag.ChangedWhileBorrowed},
		{"cursor_walked_then_kids_replaced_while_borrowed", diag.ChangedWhileBorrowed},
		{"cursor_walked_then_literal_frees_what_is_borrowed", diag.ChangedWhileBorrowed},
		{"borrow_made_from_cursor_then_cursor_writes_same_node", diag.ChangedWhileBorrowed},
		{"borrow_many_steps_from_cursor_then_kids_replaced_while_borrowed", diag.ChangedWhileBorrowed},
		{"borrow_from_cursor_many_steps_down_then_kids_replaced_while_borrowed", diag.ChangedWhileBorrowed},
		{"cursor_given_place_in_window_made_from_it_then_window_replaced", diag.ChangedWhileBorrowed},
		{"borrow_given_one_of_many_fields_through_two_borrows_then_field_replaced", diag.ChangedWhileBorrowed},
		{"borrow_given_one_of_few_fields_through_many_borrows_then_field_replaced", diag.ChangedWhileBorrowed},
		{"borrow_many_steps_down_from_cursor_or_from_owner_then_kids_replaced", diag.UsedWhileLent},
		{"borrow_followed_or_not_into_one_of_many_fields_then_field_replaced", diag.ChangedWhileBorrowed},
		{"borrow_given_places_of_two_owners_one_with_many_fields_then_other_replaced", diag.ChangedWhileBorrowed},
		{"borrow_given_places_of_two_owners_then_one_of_two_fields_replaced", diag.ChangedWhileBorrowed},
		{"window_given_one_of_many_fields_or_another_window_then_field_replaced", diag.ChangedWhileBorrowed},
		{"borrow_from_cursor_kept_while_cursor_points_raw_then_kids_replaced", diag.ChangedWhileBorrowed},
		{"borrow_from_cursor_then_cursor_given_two_more_places_then_window_replaced", diag.ChangedWhileBorrowed},
		{"borrow_from_cursor_kept_where_cursor_points_raw_on_one_of_many_ways_then_kids_replaced", diag.ChangedWhileBorrowed},
		{"deferred_literal_keeps_place_then_window_made_two_places_later_is_replaced", diag.ChangedWhileBorrowed},
		{"window_made_from_cursor_before_deferred_literal_took_it_then_replaced", diag.UsedWhileLent},
		{"window_made_from_cursor_before_deferred_function_value_took_it_then_replaced", diag.UsedWhileLent},
		{"deferred_literal_keeps_place_then_cursor_given_owner_then_kids_replaced", diag.ChangedWhileBorrowed},
		{"borrow_handed_down_row_of_borrows_in_loop_then_kids_replaced", diag.ChangedWhileBorrowed},
		{"borrow_given_place_on_ninth_way_into_block_then_field_replaced", diag.ChangedWhileBorrowed},
		{"borrow_handed_down_row_of_borrows_by_switch_in_loop_then_kids_replaced", diag.ChangedWhileBorrowed},
		{"window_made_before_deferred_literal_took_cursor_replaced_after_cursor_moved_twice", diag.UsedWhileLent},
		{"window_made_before_deferred_call_took_cursor_replaced_after_cursor_moved_twice", diag.UsedWhileLent},
		{"window_made_before_loop_of_deferred_calls_replaced_after_cursor_moved_twice", diag.UsedWhileLent},
		{"window_made_before_function_value_took_cursor_replaced_after_value_is_deferred", diag.UsedWhileLent},
		{"deferred_literal_frees_what_earlier_deferred_literal_reaches", diag.ChangedWhileBorrowed},
		{"deferred_call_frees_what_earlier_deferred_call_was_lent", diag.UsedWhileLent},
		{"borrow_given_another_place_after_conflicting_deferred_calls", diag.ChangedWhileBorrowed},
		{"deferred_calls_conflict_before_cursor_moves", diag.ChangedWhileBorrowed},
		{"function_value_keeps_place_then_cursor_given_owner_then_value_deferred", diag.UsedWhileLent},
		{"borrow_from_cursor_kept_where_cursor_points_raw_on_one_way_then_cursor_given_two_places", diag.ChangedWhileBorrowed},
		{"borrow_from_cursor_kept_where_cursor_points_raw_on_one_way_then_cursor_given_places_by_same_statements", diag.ChangedWhileBorrowed},
		{"function_value_made_before_cursor_moved_frees_what_deferred_literal_reaches_far_down", diag.UsedWhileLent},
		{"deferred_call_in_loop_replaces_slice_that_deferred_literal_has_window_of", diag.UsedWhileLent},
		{"window_made_before_deferred_literal_took_cursor_far_down_replaced_after_cursor_moved_twice", diag.UsedWhileLent},
		{"deferred_call_given_owner_and_borrow_frees_what_deferred_literal_reaches", diag.UsedWhileLent},
		{"function_value_writes_owner_and_through_borrow_while_deferred_literal_reaches_in", diag.UsedWhileLent},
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
		if problems := mir.VerifyBorrows(after); len(problems) == 0 {
			t.Errorf("%s: without the ownership checker, the verifier of borrows accepts the program", c.name)
		}
	}
}

// TestSecondNetStopsWhatItDid takes the other must-fail cases that the verifier of borrows
// rejects with the ownership checker left out. It may say nothing where it cannot tell, so
// a change that makes it quieter than it has to be shows nowhere else: every program that
// users write is still stopped by the checker. A case leaves this list only for a reason.
func TestSecondNetStopsWhatItDid(t *testing.T) {
	t.Parallel()
	names := []string{
		"append_source_grown_by_same_assignment",
		"argument_lent_for_writing_twice",
		"argument_lent_reads_what_call_writes",
		"argument_lent_twice",
		"argument_lent_while_window_passed",
		"argument_part_of_another",
		"borrow_from_two_sources",
		"borrow_of_borrow_keeps_source",
		"borrow_of_inner_block_used_by_deferred_literal",
		"borrow_of_result_kept_in_deferred_literal",
		"borrow_outlives_block",
		"borrow_used_in_next_turn",
		"borrowed_then_appended",
		"borrowed_then_moved",
		"cell_borrow_used_after_move",
		"changed_while_looked_at_in_place",
		"defer_argument_lent_while_written",
		"deferred_call_changes_what_borrow_given_to_another",
		"deferred_literal_changes_what_borrow_it_names_refers_to",
		"deferred_literal_uses_turn_window",
		"deferred_window_of_temporary_in_loop",
		"deferred_window_of_variable_of_loop_turn",
		"element_lent_for_writing_through_two_slices_changed_by_later_argument",
		"element_lent_for_writing_while_later_argument_grows_slice",
		"entry_borrowed_then_deleted",
		"entry_borrowed_then_inserted",
		"error_changed_while_looked_at",
		"field_borrowed_then_struct_assigned",
		"field_lent_for_writing_while_later_argument_replaces_pointer",
		"field_lent_for_writing_while_later_argument_replaces_pointer_in_struct",
		"from_element_assigned_in_loop",
		"from_map_changed_in_loop_over_keys",
		"from_source_appended_in_loop",
		"from_source_changed_in_loop_over_adapter",
		"from_source_read_in_loop_over_writer",
		"function_called_with_place_reached_by_several_ways",
		"interface_receiver_changed_by_argument_of_same_call",
		"lent_argument_changed_by_later_argument",
		"lent_argument_changed_by_method_in_later_argument",
		"lent_argument_changed_through_closure_by_later_argument",
		"lent_argument_moved_by_later_argument",
		"lent_argument_of_deferred_call_changed_by_later_argument",
		"lent_field_changed_through_struct_by_later_argument",
		"lent_interface_value_changed_by_later_argument",
		"lent_part_of_pointer_changed_by_later_argument",
		"literal_in_init_calls_function_that_names",
		"map_changed_while_deferred_literal_names_borrow_of_entry",
		"map_entry_deleted_after_its_borrow_given_another_place_beside_borrow_of_entry",
		"mutating_function_through_borrow_lent_to_itself",
		"owner_ends_while_deferred_call_has_local_lent_as_interface",
		"owning_borrow_given_place_that_dies_first",
		"owning_borrow_given_place_while_literal_uses_it",
		"owning_borrow_grown_by_literal_beside_window_of_it",
		"owning_borrow_grown_by_method_beside_window_of_it",
		"owning_borrow_lent_whole_after_owner_changed",
		"owning_borrow_lent_whole_as_interface_beside_window_of_it",
		"owning_borrow_lent_whole_beside_window_of_it",
		"owning_borrow_lent_whole_in_loop_over_it",
		"owning_borrow_lent_whole_twice",
		"owning_borrow_lent_whole_while_deferred_call_holds_part",
		"owning_borrow_of_map_entry_lent_whole_after_map_changed",
		"package_variable_lent_and_named",
		"package_variable_lent_through_borrow",
		"place_changed_in_loop_while_interface_local_is_used_next_turn",
		"place_changed_while_local_lent_as_interface_from_unwrapping_form",
		"place_changed_while_local_lent_as_interface_uses_it",
		"place_changed_while_local_lent_copy_type_as_interface",
		"pointee_borrowed_then_replaced",
		"range_borrow_lent_whole_beside_window_of_it",
		"range_held_through_call",
		"range_lends_then_element_assigned",
		"range_map_held_through_call",
		"range_map_lends_then_inserted",
		"range_over_inline_window_changes_slice",
		"rangefunc_body_changes_what_the_sequence_reads",
		"rangefunc_body_uses_what_the_sequence_changes",
		"rangefunc_function_assigned_in_body",
		"rangefunc_loop_inside_loop_over_same_function",
		"receiver_changed_by_argument_of_same_call",
		"receiver_changed_by_method_call_in_argument",
		"receiver_part_changed_by_argument_of_same_call",
		"result_lent_beside_deferred_literal",
		"result_moved_below_defer",
		"result_returned_out_of_place",
		"result_used_in_deferred_literal_and_not_returned",
		"sink_interface_method_while_borrowed",
		"slice_grown_while_local_lent_element_of_window_as_interface",
		"string_replaced_while_local_lent_it_as_interface",
		"swap_part_of_place",
		"swap_same_place",
		"two_elements_for_writing",
		"two_locals_lent_one_place_as_interface_values",
		"two_windows_for_writing",
		"type_switch_borrow_then_assigned",
		"union_receiver_changed_by_argument_of_same_call",
		"unsafe_addr_of_borrow_after_move",
		"unsafe_block_keeps_loans",
		"unwrapped_borrow_then_assigned",
		"value_moved_and_lent_by_one_call",
		"variable_assigned_while_local_lent_it_as_interface",
		"variable_of_cleanup_type_assigned_while_lent_to_deferred_call",
		"whole_slice_lent_to_window_parameter_changed_by_later_argument",
		"window_lent_as_interface_beside_writing",
		"window_lent_as_interface_to_deferred_call_then_changed",
		"window_lent_for_writing_changed_by_later_argument",
		"window_of_inner_block_named_by_deferred_literal",
		"window_of_move_type_written_after_its_borrow_given_another_place_beside_second_borrow",
		"window_of_window_keeps_source",
		"window_then_element_assigned",
		"window_then_lent_for_writing",
		"window_written_after_cursor_went_on_beside_second_window",
		"window_written_after_deep_borrow_given_another_place",
		"window_written_after_its_borrow_given_another_place_beside_second_window",
		"window_written_after_its_window_variable_given_another_window_beside_second_window",
	}
	for _, name := range names {
		if problems := mir.VerifyBorrows(drop.Elaborate(lowered(t, name))); len(problems) == 0 {
			t.Errorf("%s: without the ownership checker, the verifier of borrows accepts the program", name)
		}
	}
}

// TestSecondNetSeesWhatDeferredCallsRead takes a program each of whose functions changes a slice that a
// window borrows, while a deferred call reaches the window through a function value. The verifier has
// to find the mistake in every one of them.
func TestSecondNetSeesWhatDeferredCallsRead(t *testing.T) {
	t.Parallel()
	p := drop.Elaborate(lowered(t, "window_read_by_function_lent_to_deferred_call"))
	found := strings.Join(mir.VerifyBorrows(p), "\n")
	for _, name := range []string{"grown", "onceGrown", "byAnother", "byLiteral", "held", "heldInside", "heldBesideGift", "heldThenByAnother"} {
		if !strings.Contains(found, "main."+name+", ") {
			t.Errorf("without the ownership checker, the verifier of borrows accepts %s; it found: %s", name, found)
		}
	}
}

// TestSecondNetAcceptsBorrowsThatNeverGoTogether takes correct programs in which the
// verifier of borrows has to tell apart what happens on one way through a function from
// what happens on another: borrows that exchange their places under a condition, cursors
// that walk a list or a tree and write behind them, a window that is made from a cursor
// before the cursor moves on, a borrow that is made from a cursor on some turns of a
// loop and written through beside the cursor after it, a deferred call whose borrow is
// given another place, cursors that are given a place more than once before the ways
// through the function meet, two deferred calls that are given one borrow at two
// places, deferred calls that write inside what an earlier one was lent through the
// same borrow, a cursor made from a borrow that points at what a raw pointer points
// at, two borrows that are given pairs of places on more ways than the pass keeps
// apart, a function value that calls another which writes a variable it captured, a
// function value and deferred calls that write an element by a variable that holds a
// window, loops that move a cursor on several times a turn, pairs of places that calls,
// literals and deferred calls use, calls held back on some ways only, deferred
// literals that call function values, and two loops in a row that each move a cursor under a
// condition. The verifier must find nothing in them. A finding here is a correct program that cb
// refuses to compile, as a mistake of its own.
//
// The must-fail cases of TestBorrowsOnTwoWaysHaveTwoNets never get to the rules that
// say two places are not met on one way; these programs do.
func TestSecondNetAcceptsBorrowsThatNeverGoTogether(t *testing.T) {
	t.Parallel()
	for _, name := range []string{
		"borrows_that_never_go_together",
		"borrow_given_another_place",
		"tree",
		"list",
		"link_borrowed_before_key_of_its_node_is_read",
		"size_of_node_written_while_its_link_is_borrowed",
		"borrow_made_from_cursor_as_it_walks",
		"deferred_call_given_borrow_that_moves_on",
		"cursor_given_places_on_ways_that_meet",
		"deferred_calls_given_borrow_at_two_places",
		"deferred_calls_write_through_one_borrow",
		"cursor_made_from_borrow_that_points_raw_in_loop",
		"borrows_given_pairs_of_places_on_nine_ways",
		"closures_borrow",
		"window_written_by_function_value_and_deferred_calls",
		"cursors_moved_on_many_ways",
		"cursor_moved_in_two_loops",
		"borrows_given_pairs_and_used_in_turn",
		"defers_on_some_ways_beside_a_borrow",
		"borrows_met_on_no_way",
		"deferred_calls_beside_borrow_that_goes_on",
		"deferred_literals_call_function_values",
	} {
		if found := own.Check(loweredCase(t, "run", name)); len(found) > 0 {
			t.Errorf("%s: the ownership checker rejects the program: %s", name, found[0].Message)
			continue
		}
		after := drop.Elaborate(loweredCase(t, "run", name))
		if problems := mir.VerifyBorrows(after); len(problems) > 0 {
			t.Errorf("%s: the verifier of borrows rejects a correct program: %v", name, problems)
		}
	}
}

// TestReceiverThatIsFunctionIsNotCalled takes a program whose method calls its
// receiver, a function, and takes the receiver `inout` as it must. The receiver is then
// made what a receiver in the default mode is, lent for reading: the type checker
// refuses that program, and the verifier must refuse it too. A method that calls such
// a receiver is entered again while it runs, through a field of a value that is only
// read, an interface value or a package variable, and frees what an outer call uses.
func TestReceiverThatIsFunctionIsNotCalled(t *testing.T) {
	program := loweredCase(t, "run", "method_calls_receiver_that_is_function")
	found := false
	for i, f := range program.Funcs {
		if f.Name != "main.Handler.Serve" {
			continue
		}
		found = true
		recv := f.Params[0]
		program.Funcs[i].Locals[recv].Ref = false
		program.Funcs[i].Locals[recv].Dependent = true
		program.Funcs[i].Locals[recv].ReadOnly = true
	}
	if !found {
		t.Fatal("the program has no main.Handler.Serve")
	}
	want := "a function that was lent for reading"
	for _, problem := range mir.Verify(program) {
		if strings.Contains(problem, want) {
			return
		}
	}
	t.Errorf("the verifier accepts a call through a receiver that is lent for reading: %v", mir.Verify(program))
}

// TestInstanceOnlyReadsFunctionOfTypeParameter takes a program in which an instance
// is lent a `mutating func` for its type parameter and passes it on to a function
// value of type `func(A)`. It checks what lowering hands the second net: the parameter
// of the instance is lent for reading, and the type of the function value carries the
// mark "lent for reading only", without which the verifier refuses the call (see
// TestCallThroughValueThatOnlyReads in package mir).
func TestInstanceOnlyReadsFunctionOfTypeParameter(t *testing.T) {
	program := loweredCase(t, "run", "instance_reads_function_value")
	if problems := mir.Verify(program); len(problems) > 0 {
		t.Fatalf("the verifier rejects the program: %v", problems)
	}
	T := program.Types
	found := false
	for _, f := range program.Funcs {
		if f.Name != "main.Pass[Step]" {
			continue
		}
		found = true
		x, g := f.Locals[f.Params[0]], f.Locals[f.Params[1]]
		if !x.ReadOnly || x.Ref {
			t.Errorf("parameter `x` of main.Pass[Step] is not lent for reading")
		}
		if !T.ParamReads(g.Type, 0) {
			t.Errorf("parameter `g` of main.Pass[Step] is of type `%s` without the mark", T.String(g.Type))
		}
	}
	if !found {
		t.Fatal("the program has no main.Pass[Step]")
	}
}

// TestNoTypeParameterReachesMIR checks that the functions of every run case on
// generics are lowered for their type arguments, and that the verifier refuses a
// function in which a type parameter is left.
func TestNoTypeParameterReachesMIR(t *testing.T) {
	for _, name := range []string{"generic_body_methods", "generic_body_operators", "generic_body_ownership", "generic_body_structure", "instance_as_value", "instance_statements", "instance_modes_and_nesting"} {
		program := loweredCase(t, "run", name)
		T := program.Types
		for _, f := range program.Funcs {
			for i, l := range f.Locals {
				if T.Mentions(l.Type) {
					t.Errorf("%s: %s: local _%d has the type `%s`", name, f.Name, i, T.String(l.Type))
				}
			}
		}
	}
	program := loweredCase(t, "run", "instance_as_value")
	T := program.Types
	param := types.Invalid
	for x := types.Type(0); int(x) < T.NumTypes(); x++ {
		if T.Kind(x) == types.KindParam {
			param = x
			break
		}
	}
	if param == types.Invalid {
		t.Fatal("the type table of a program with instances holds no type parameter")
	}
	planted := false
	for i, f := range program.Funcs {
		if f.Name == "main.Id[int]" && len(f.Params) == 1 {
			program.Funcs[i].Locals[f.Params[0]].Type = param
			planted = true
		}
	}
	if !planted {
		t.Fatal("the program has no main.Id[int]")
	}
	for _, problem := range mir.Verify(program) {
		if strings.Contains(problem, "which holds a type parameter") {
			return
		}
	}
	t.Errorf("the verifier accepts a local of a type parameter: %v", mir.Verify(program))
}

// loweredProgram returns the MIR of a must-fail case that is a directory, a program of
// several packages, as lowering wrote it.
func loweredProgram(t *testing.T, name string) mir.Program {
	t.Helper()
	return loweredAt(t, filepath.Join("..", "..", "tests", "fail", name))
}

// TestTheNetsHoldAcrossPackages takes programs of several packages in which a rule of
// ownership is broken across a package border: the value is declared in one package
// and the function that takes, changes or names it in another. Two passes written
// apart reject each of them, as inside one package.
func TestTheNetsHoldAcrossPackages(t *testing.T) {
	cases := []struct {
		name string
		code string
	}{
		{"value_given_to_sink_parameter_of_other_package_used_after", diag.UsedAfterMove},
		{"use_after_move_in_imported_package", diag.UsedAfterMove},
		{"slice_lent_to_other_package_for_writing_while_borrowed", diag.ChangedWhileBorrowed},
		{"slice_lent_to_other_package_for_writing_and_reading", diag.OperandsOverlap},
		{"literal_calls_other_package_while_borrowed", diag.UsedWhileLent},
		{"variable_of_other_package_changed_while_borrowed", diag.ChangedWhileBorrowed},
		{"variable_of_other_package_lent_to_function_that_names_it", diag.LentAndNamed},
	}
	for _, c := range cases {
		program := loweredProgram(t, c.name)
		found := own.Check(program)
		if len(found) == 0 {
			t.Errorf("%s: the ownership checker accepts the program", c.name)
		} else if found[0].Code != c.code {
			t.Errorf("%s: the ownership checker says %s, want %s", c.name, found[0].Code, c.code)
		}
		// The same program with the checker left out.
		after := drop.Elaborate(loweredProgram(t, c.name))
		problems := mir.Verify(after)
		problems = append(problems, mir.VerifyFrees(after)...)
		problems = append(problems, mir.VerifyBorrows(after)...)
		if len(problems) == 0 {
			t.Errorf("%s: without the ownership checker, no pass on MIR rejects the program", c.name)
		}
	}
}

// TestBothNetsListTheMethodsBehindACall compares the two lists of what a call through an
// interface value can run: the one of the ownership checker and the one of the third
// pass, which are written apart. They must be the same list, for every such call of
// every run case, and no list may miss a method that the program puts behind the call:
// wherever a value of a type is stored in an interface value, the method tables that
// are emitted for the type hold its method for every interface type it fits.
func TestBothNetsListTheMethodsBehindACall(t *testing.T) {
	paths, err := filepath.Glob(filepath.Join("..", "..", "tests", "run", "*.cb"))
	if err != nil {
		t.Fatal(err)
	}
	var calls, stored atomic.Int64
	sideBySide(t, paths, func(t *testing.T, path string) {
		p := loweredAt(t, path)
		T := p.Types
		// The types whose values the program stores in interface values.
		held := []int32{}
		for _, f := range p.Funcs {
			for _, b := range f.Blocks {
				for _, s := range b.Stmts {
					if s.Kind == mir.StmtAssign && s.Rv == mir.RvInterface {
						held = append(held, int32(s.A.Type))
					}
				}
			}
		}
		for _, f := range p.Funcs {
			for _, b := range f.Blocks {
				term := b.Term
				if term.Kind != mir.TermCallMethod {
					continue
				}
				calls.Add(1)
				iface := term.Args[0].Value.Type
				first, firstKnown := own.MethodsBehind(p, iface, term.Slot).Funcs()
				second, secondKnown := mir.Implementing(p, iface, term.Slot)
				if !firstKnown || !secondKnown {
					t.Errorf("%s: %s: a call through `%s` whose methods are not listed (checker %v, third pass %v)", path, f.Name, T.String(iface), firstKnown, secondKnown)
					continue
				}
				in := func(list []int32, fn int32) bool {
					for _, have := range list {
						if have == fn {
							return true
						}
					}
					return false
				}
				for _, fn := range first {
					if !in(second, fn) {
						t.Errorf("%s: %s: the checker lists %s behind a call through `%s`, and the third pass does not", path, f.Name, p.Funcs[fn].Name, T.String(iface))
					}
				}
				for _, fn := range second {
					if !in(first, fn) {
						t.Errorf("%s: %s: the third pass lists %s behind a call through `%s`, and the checker does not", path, f.Name, p.Funcs[fn].Name, T.String(iface))
					}
				}
				asked := T.IMethod(T.Underlying(iface), int(term.Slot))
				name := asked.Name
				for _, c := range held {
					x := types.Type(c)
					if T.Implements(x, iface).Kind != types.NoFlaw {
						continue
					}
					stored.Add(1)
					sel := T.MethodOf(x, name, asked.Pkg)
					if sel.Kind != types.MethodSel || !in(first, sel.Method.Func) || !in(second, sel.Method.Func) {
						t.Errorf("%s: %s: `%s` is stored in an interface value and fits `%s`, and its method %s is missing from a list", path, f.Name, T.String(x), T.String(iface), name)
					}
				}
			}
		}
	})
	if calls.Load() < 20 || stored.Load() < 20 {
		t.Errorf("the run cases have %d calls through interface values and %d types behind them: too few for the comparison to mean anything", calls.Load(), stored.Load())
	}
}

// TestMistakeOfCbDoesNotHideMistakesOfTheProgram: when the verifier finds that cb compiled one
// function wrong, the ownership checker still runs on the others, and what is wrong
// with the program there is reported beside the internal error.
func TestMistakeOfCbDoesNotHideMistakesOfTheProgram(t *testing.T) {
	const text = `package main

func fine() {
	xs := []int{1}
	ys := xs
	println(len(ys))
}

func wrong() {
	xs := []int{1}
	ys := xs
	println(len(xs), len(ys))
}

func main() {
	fine()
	wrong()
}
`
	prog, found := load.Single(source.New("two.cb", text), target.Native, load.NoReader{})
	program, _, diags := front(prog, found, target.Native, true, false, []string{})
	if len(diags) > 0 {
		t.Fatalf("the front end rejects the program: %s", diags[0].Message)
	}
	// The mistake of cb: in `fine`, the slice is copied where it is moved.
	planted := false
	for i := range program.Funcs {
		if program.Funcs[i].Name != "main.fine" {
			continue
		}
		for b := range program.Funcs[i].Blocks {
			for s := range program.Funcs[i].Blocks[b].Stmts {
				st := program.Funcs[i].Blocks[b].Stmts[s]
				if st.Kind == mir.StmtAssign && st.Rv == mir.RvUse && st.A.Kind == mir.OperandMove && program.Types.Under(st.A.Type) == types.KindSlice {
					st.A.Kind = mir.OperandCopy
					program.Funcs[i].Blocks[b].Stmts[s] = st
					planted = true
				}
			}
		}
	}
	if !planted {
		t.Fatalf("no move of a slice was found in `fine` to plant the mistake in")
	}
	_, found = checked(program)
	if len(found) != 2 {
		t.Fatalf("want the internal error and the mistake of the program, got %d messages: %v", len(found), found)
	}
	if found[0].Code != diag.InternalError {
		t.Errorf("the first message is %s, want %s", found[0].Code, diag.InternalError)
	}
	if found[1].Code != diag.UsedAfterMove {
		t.Errorf("the second message is %s, want %s", found[1].Code, diag.UsedAfterMove)
	}
}

// TestFindingInAnInstanceIsAMistakeOfCb plants a use after a move in the function that
// is made for one list of type arguments. The body of the function with type
// parameters was followed for every type and passed, so what the ownership checker
// finds in the instance is reported as a mistake of cb: by its code, with the instance
// named and the finding kept in a note.
func TestFindingInAnInstanceIsAMistakeOfCb(t *testing.T) {
	const text = `package main

func Keep[T any](x sink T) T {
	y := x
	return y
}

func main() {
	xs := Keep([]int{1, 2})
	println(len(xs))
}
`
	prog, found := load.Single(source.New("keep.cb", text), target.Native, load.NoReader{})
	program, _, diags := front(prog, found, target.Native, true, false, []string{})
	if len(diags) > 0 {
		t.Fatalf("the front end rejects the program: %s", diags[0].Message)
	}
	planted := false
	for i := range program.Funcs {
		f := program.Funcs[i]
		if f.Inst != "Keep[[]int]" {
			continue
		}
		if !f.Stood {
			t.Fatalf("the instance is not marked as one of a function that was followed on stand in types")
		}
		for b := range f.Blocks {
			for s := range f.Blocks[b].Stmts {
				st := f.Blocks[b].Stmts[s]
				if st.Kind == mir.StmtAssign && st.Rv == mir.RvUse && st.A.Kind == mir.OperandMove && f.Locals[st.A.Place.Root].Name == "y" {
					// `return y` becomes `return x`, after `y := x`.
					st.A.Place.Root = f.Params[0]
					program.Funcs[i].Blocks[b].Stmts[s] = st
					planted = true
				}
			}
		}
	}
	if !planted {
		t.Fatalf("no move of `y` was found in the instance to plant the mistake in")
	}
	_, found = checked(program)
	if len(found) != 1 {
		t.Fatalf("want one message, got %d: %v", len(found), found)
	}
	d := found[0]
	if d.Code != diag.InternalError || !strings.Contains(d.Message, "while checking a function with type parameters") {
		t.Fatalf("want the mistake of cb, got %s: %s", d.Code, d.Message)
	}
	notes := strings.Join(d.Notes, "\n")
	if !strings.Contains(notes, "`Keep[[]int]`") || !strings.Contains(notes, "`x` is used after it was moved") {
		t.Fatalf("the notes do not name the instance and the finding:\n%s", notes)
	}
}

// TestStandInsLeaveTheProgramAsItIs builds every run case that has a function with type
// parameters twice, with the program that is followed for the stand in instances and
// without it, and compares the two: what is lowered to be followed and given up changes
// nothing in what is compiled.
func TestStandInsLeaveTheProgramAsItIs(t *testing.T) {
	paths, err := filepath.Glob(filepath.Join("..", "..", "tests", "run", "*.cb"))
	if err != nil {
		t.Fatal(err)
	}
	generic := []string{}
	for _, path := range paths {
		text, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(text), "[T ") || strings.Contains(string(text), " any]") || strings.Contains(string(text), " returnable]") {
			generic = append(generic, path)
		}
	}
	if len(generic) < 30 {
		t.Fatalf("only %d programs are compared", len(generic))
	}
	// Of each program the text is kept as it was lowered, and with its frees.
	var with, without sync.Map
	compiled := func(kept *sync.Map) func(t *testing.T, path string) {
		return func(t *testing.T, path string) {
			program := loweredAt(t, path)
			before := mir.Text(program)
			after, problems := checked(program)
			if len(problems) > 0 {
				t.Errorf("%s: the program is refused after lowering", path)
			}
			kept.Store(path, [2][32]byte{sha256.Sum256([]byte(before)), sha256.Sum256([]byte(mir.Text(after)))})
		}
	}
	sideBySide(t, generic, compiled(&with))
	noStandIns = true
	sideBySide(t, generic, compiled(&without))
	noStandIns = false
	for _, path := range generic {
		a, compiledWith := with.Load(path)
		b, compiledWithout := without.Load(path)
		if !compiledWith || !compiledWithout {
			t.Errorf("%s: the program was not compiled both times", path)
			continue
		}
		first, second := a.([2][32]byte), b.([2][32]byte)
		if first[0] != second[0] {
			t.Errorf("%s: the program differs when the stand in instances are followed first", path)
		} else if first[1] != second[1] {
			t.Errorf("%s: the program with its frees differs when the stand in instances are followed first", path)
		}
	}
}
