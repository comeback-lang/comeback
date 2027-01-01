package tests

import (
	"path/filepath"
	"strings"
	"testing"
)

const (
	yields     = "Places and borrows: what a place yields when used"
	gathered   = "Places and borrows: the values of a `...` parameter"
	unwraps    = "Places and borrows: unwrapping, temporaries, dependent locals"
	liveness   = "Places and borrows: liveness and freezing"
	chaining   = "Places and borrows: chaining"
	mayNot     = "Places and borrows: what a dependent value may not do"
	dependents = "Places and borrows: variables that hold dependent values"
	containers = "Places and borrows: slices, maps and owning pointers"
	values     = "Memory model: values, moves and frees"
	functions  = "Memory model: function values, defer and package variables"
	lending    = "Interfaces: values that are lent"
)

// ownershipRules is the exit test of milestone 5 made mechanical: every row of the
// place table, every bullet of Liveness and freezing, every item of What a dependent
// value may not do and every rule on the variables that hold dependent values, each
// with the programs that run by it and the programs the compiler must reject. The
// sections after those give every other must-fail case of ownership and borrows the
// rule it belongs to.
var ownershipRules = []rule{
	// ---- The place table, row by row; a row is two rules where its columns differ.
	{
		section: yields, rule: "`y := x` of a whole local or `sink` parameter, copy type: a copy",
		runs:     []use{{"callbacks", "n := start"}, {"windows_in_variables", "v := w"}},
		onlyRuns: "a copy leaves both values good, so the row forbids nothing",
	},
	{
		section: yields, rule: "`y := x` of a whole local or `sink` parameter, move type: a move",
		runs:  []use{{"moves_followed", "q := p"}, {"tree", "cur = next"}, {"list", "node := rest or { break }"}},
		fails: []string{"moved_then_used", "embedded_interface_moved", "result_filled_by_same_return", "interface_place_under_another_name_used_after_move", "moved_twice", "moved_in_one_branch", "moved_then_borrowed", "moved_then_assigned_from", "moved_before_fallthrough", "moved_in_or_block", "stored_in_literal_then_used", "field_moved_then_whole_used", "whole_moved_then_field_assigned", "whole_moved_then_field_used", "pointer_moved_then_used", "interface_value_moved_then_used"},
	},
	{
		section: yields, rule: "`y := place` of any other place, copy type: a copy",
		runs:     []use{{"resources", "name := c.name"}, {"tree", "if key == node.key {"}, {"records", "if c == sep {"}},
		onlyRuns: "a copy leaves the place as it was, so the row forbids nothing",
	},
	{
		section: yields, rule: "`y := place` of any other place, move type: an error that offers a borrow, `clone`, or a builtin that takes the value out",
		runs:  []use{{"clone", "d := clone(b.items)"}, {"owners_in_every_place", "old := replace(&ptr.items, []int{1})"}, {"resources", "old := replace(&s.backup, must(\"spare\"))"}},
		fails: []string{"assertion_used_where_the_value_is_held", "borrow_offered_beside_a_conversion", "move_out_of_element", "element_of_made_array_moved", "move_out_of_element_field", "move_out_of_pointee_field", "move_whole_parameter", "clone_under_a_conversion", "pointer_copied", "replace_with_borrowed_value", "move_into_literal", "move_into_append", "map_key_moved_from_slice", "new_of_borrowed_value", "move_out_of_value_with_cleanup", "field_of_made_value_with_cleanup_moved", "field_promoted_out_of_embedded_value_with_cleanup", "slice_parameter_kept", "slice_parameter_copied", "function_parameter_stored", "range_borrow_moved_out", "conversion_field_of_value_with_cleanup"},
	},
	{
		section: yields, rule: "`y := &place`: a local borrow",
		runs:  []use{{"borrows_read", "u := &users[1]"}, {"tree", "cur := &t.root"}, {"borrows_live", "first := &nums[0]"}},
		fails: []string{"borrow_of_temporary", "borrow_of_constant", "borrow_of_literal", "borrow_of_map_entry", "borrow_misplaced", "borrow_of_read_only_written", "borrow_written_given_read_only", "borrow_written_by_way_of_another_given_read_only"},
	},
	{
		section: yields, rule: "An argument to a default parameter: a read only borrow for the call",
		runs:  []use{{"tree", "walk(node.left, visit)"}, {"records", "show(all)"}, {"callbacks", "less(players[j], players[j-1])"}},
		fails: []string{"read_only_parameter", "read_only_receiver", "write_through_lent_pointer", "delete_from_read_only", "swap_of_read_only", "inout_method_on_read_only", "borrow_of_read_only_parameter", "borrow_on_default_parameter", "move_whole_parameter", "move_out_of_parameter", "help_names_hidden_builtin", "help_names_hidden_builtin_after_move", "help_names_builtin_hidden_by_import", "move_out_of_lent_pointee"},
	},
	{
		section: yields, rule: "`&place` as an argument to an `inout` parameter: a mutable borrow for the call",
		runs:  []use{{"inout_parameters", "inc(&p.y)"}, {"resources", "conditional(&pool, true)"}, {"tree", "next := takeMin(&right) or {"}},
		fails: []string{"borrow_missing", "borrow_missing_on_value", "borrow_missing_on_results", "part_of_place_asked_for", "function_value_missing_borrow", "defer_missing_borrow", "argument_lent_twice", "argument_lent_for_writing_twice", "argument_part_of_another", "move_out_of_inout_parameter"},
	},
	{
		section: yields, rule: "An argument to a `sink` parameter or the operand of `return`, copy type: a copy",
		runs:     []use{{"records", "return len(w)"}, {"callbacks", "return n"}},
		onlyRuns: "a copy leaves the place as it was, so the row forbids nothing; a send waits for channels",
	},
	{
		section: yields, rule: "An argument to a `sink` parameter or the operand of `return`, move type: a move, only from a whole local, a `sink` parameter, or a movable field of one",
		runs:  []use{{"resources", "pool.Put(c)"}, {"resources", "pool.Put(p.right)"}, {"tree", "return least"}, {"callbacks", "b.handlers = append(b.handlers, handler)"}, {"arguments_read_before_moves", "eat(d, d.n)"}, {"sink_receiver_on_a_converted_place", "Open(b).Eat()"}},
		fails: []string{"sink_receiver_on_a_converted_lent_place", "sink_receiver_on_a_converted_place_used_after", "slice_parameter_returned", "move_into_sink_argument", "move_out_of_parameter", "move_out_of_lent_pointee", "move_out_of_package_variable", "move_through_conversion", "interface_place_under_another_name_moved", "move_by_sink_receiver", "sink_receiver_then_used", "borrow_on_sink_parameter", "wrapped_for_parameter_then_used", "value_moved_inside_statement_that_lends_it", "value_moved_and_lent_by_one_call", "chan_value_sent_that_was_lent", "chan_value_used_after_it_was_sent", "select_value_used_after_it_was_sent", "once_func_called_where_it_lies", "once_func_given_away_and_called"},
	},
	{
		section: gathered, rule: "What a call passes to a `...` parameter in the default mode is lent for the call, wherever it stands: the caller keeps it, and the function neither changes nor keeps it",
		runs:  []use{{"variadic_values_stay_with_the_caller", "count(a, a, a)"}, {"variadic_values_stay_with_the_caller", "count(p.rows, p.cols[0], p.cols[1], p.next.rows)"}, {"variadic_values_stay_with_the_caller", "see(f, open(\"temporary\"), f)"}, {"variadic_values_that_are_views", "total(r, Row{cells: a, name: \"all\"}, r)"}, {"variadic_methods_and_function_values", "run(add, double, func(n int) int { return n * k })"}, {"variadic_values_out_of_another_call", "println(kinds(files()), names(files()), look(files()))"}},
		fails: []string{"variadic_parameter_is_read_only"},
	},
	{
		section: gathered, rule: "The values are computed from left to right and stay lent until the call returns, so a later one neither changes nor moves an earlier one, and a panic frees what was made for the call",
		runs:  []use{{"variadic_values_in_order", "number(i, bump(&i), i)"}, {"variadic_values_in_order", "text(s, reset(&s), s)"}, {"variadic_values_that_are_counted", "tags(t, renamed(&t), t)"}, {"variadic_values_and_a_panic", "most(n, f, open(\"a\", false), open(\"b\", fail))"}},
		fails: []string{"variadic_value_moved_in_the_same_call", "variadic_value_changed_in_the_same_call"},
	},
	{
		section: gathered, rule: "For `...any`, and for every other interface type, each value is an interface value that is lent the place of the caller",
		runs:     []use{{"variadic_values_as_interfaces", "show(1, \"x\", xs, t, p, s, join(s, s), 2.5, true)"}, {"variadic_values_as_interfaces", "sums(p, Point{x: 1, y: 1}, t, p)"}, {"variadic_values_in_generic_functions", "show(x, xs, 1, x)"}},
		onlyRuns: "what is forbidden is the same for every type of the parameter, and is in the rows around this one",
	},
	{
		section: gathered, rule: "A value is lent within an optional too, and what an `or` finds is lent where it is. An optional that cannot borrow takes the value over",
		runs:  []use{{"variadic_values_in_optionals", "have(a, none, a, []int{1})"}, {"variadic_values_in_optionals", "calls(f, none, f)"}, {"variadic_values_in_optionals", "count(m[k] or { return -1 }, []int{1})"}, {"variadic_values_in_optionals", "use([]int{1}, none)"}},
		fails: []string{"variadic_value_kept_in_an_optional"},
	},
	{
		section: gathered, rule: "The slice of the call takes over a value that holds a cell, or that may hold one since its type is a type parameter, as a write through the cell reaches one place only",
		runs:  []use{{"variadic_values_with_a_cell", "total(a, b)"}, {"variadic_values_with_a_cell", "show(f, 1, f)"}, {"variadic_values_with_a_cell", "defer use(f, File{name: \"made\"})"}, {"variadic_values_in_generic_functions", "func Given[T any](x sink T) int { return Count(x) }"}},
		fails: []string{"variadic_value_with_a_cell", "variadic_value_with_a_cell_in_a_place"},
	},
	{
		section: gathered, rule: "A function among the values is not called, so one that changes what it captured is lent as well; a `once func` is used up where it is lent, and is taken over",
		runs:  []use{{"variadic_functions_that_are_not_called", "Count(f, counter(), f)"}, {"variadic_functions_that_are_not_called", "some(f, none, f)"}, {"variadic_functions_that_are_not_called", "Count(f, f) + Count(g)"}},
		fails: []string{"variadic_value_called_once"},
	},
	{
		section: gathered, rule: "A function literal among the values borrows what it uses until the call returns, as one for any other parameter in the default mode does",
		runs:  []use{{"variadic_function_literals", "println(run(func(i int) int { return len(xs) + i }, func(i int) int { return len(xs) * 2 }), len(xs))"}, {"variadic_function_literals", "opts(func(i int) int { return len(f.name) }, none, func(i int) int { return len(xs) })"}, {"variadic_function_literals", "println(run(g, g), g(1), len(xs))"}},
		fails: []string{"variadic_function_literal_that_is_not_lent", "variadic_function_literal_outlives_a_variable"},
	},
	{
		section: gathered, rule: "What a function returns from its `...` parameter borrows the values until the statement ends, or the loop that ranges over it",
		runs:  []use{{"variadic_results_that_borrow", "range all(a, b, []int{6})"}, {"variadic_results_that_borrow", "first(f, File{name: \"made\"}).name"}},
		fails: []string{"variadic_value_changed_while_ranged_over"},
	},
	{
		section: gathered, rule: "The slice that a call makes for its `...` parameter ends with the statement, and with it whatever refers to it; a slice that is passed with `...` stays",
		runs:  []use{{"variadic_results_that_borrow", "len(lists(a, b).all[1])"}, {"variadic_results_that_borrow", "l := lists(own...)"}},
		fails: []string{"variadic_slice_outlived_by_a_result"},
	},
	{
		section: gathered, rule: "A deferred call is lent its values until the function returns, and a goroutine takes them over",
		runs:  []use{{"variadic_values_of_a_deferred_call", "defer show(n, xs, s, xs, []int{n})"}, {"variadic_values_of_a_deferred_call", "defer see(f, File{name: \"made\"}, f)"}, {"variadic_values_of_a_goroutine", "go count(out, a, b, []int{1})"}},
		fails: []string{"variadic_value_of_a_deferred_call", "variadic_value_given_to_a_goroutine"},
	},
	{
		section: gathered, rule: "A `sink` parameter with `...` takes its values over, in a slice of their own that the function may keep",
		runs:  []use{{"sink_variadic_values", "func folder(files sink ...File) Folder { return Folder{files: files} }"}, {"sink_variadic_values", "f.files = append(f.files, files...)"}},
		fails: []string{"sink_variadic_value_used_afterwards", "move_variadic_value"},
	},
	{
		section: yields, rule: "`s[a:b]`: a read only window",
		runs:  []use{{"records", "line := rest[:end]"}, {"windows_in_variables", "w := all[1:4]"}},
		fails: []string{"window_read_only_written", "window_of_read_only_written", "window_of_temporary_written", "window_of_windows_written", "borrow_given_part_of_window_written", "borrow_given_parameter_only_read_written", "window_method_changes_receiver", "window_to_write_given_read_only", "window_written_before_read_only", "window_of_temporary"},
	},
	{
		section: containers, rule: "A window written where it is used, as in `xs[0:2][0]`, is a read only window too: nothing is written through a place that goes through it",
		runs:  []use{{"range_borrows_inline_window", "println(xs[0], xs[1], xs[2], xs[3])"}},
		fails: []string{"inline_window_element_assigned", "inline_window_element_lent_for_writing", "inline_window_element_swapped", "inline_window_method_changes_receiver", "borrow_through_inline_window_written", "window_of_inline_window_written"},
	},
	{
		section: yields, rule: "`&s[a:b]`: a mutable window",
		runs:  []use{{"windows_in_variables", "tail := &all[3:]"}, {"records", "redact(&buffer[first+1:second])"}, {"inout_forms", "fill(&xs[1:], v+1)"}},
		fails: []string{"two_windows_for_writing", "window_then_lent_for_writing", "window_lent_on_written_beside_copy"},
	},
	{
		section: yields, rule: "A local borrow is read only unless the function writes through it; then it is exclusive for as long as it is live",
		runs:  []use{{"borrows_written", "u := &users[1]"}, {"tree", "node.count++"}},
		fails: []string{"written_borrow_then_read", "written_borrow_then_lent", "two_elements_for_writing", "interface_place_under_another_name_borrowed_then_changed"},
	},
	{
		section: yields, rule: "A value leaves a place that cannot be left empty through `swap`, `replace` or `take`, which leave a valid value behind",
		runs:  []use{{"tree", "least := take(&cur) or { return none }"}, {"tree", "old := replace(&t, Tree{})"}, {"callbacks", "swap(&players[j], &players[j-1])"}, {"list", "take(&l.head)"}},
		fails: []string{"swap_without_borrow", "swap_same_place", "swap_part_of_place", "replace_of_temporary", "replace_with_itself", "swap_of_windows", "move_type_elements_exchanged_by_tuple_assignment", "elements_exchanged_by_assignment", "elements_exchanged_through_borrows", "captured_move_type_elements_exchanged_by_tuple_assignment"},
	},

	{
		section: yields, rule: "The last element of a slice leaves it through `pop(&s)`, which makes the slice shorter by one and yields an optional; the place owns its slice and is no window",
		runs:  []use{{"pop_takes_last_element", "row := pop(&rows) or { return }"}, {"pop_takes_last_element", "for x := pop(&xs) {"}, {"pop_takes_last_element", "pop(&line) or { 0 }"}, {"pop_moves_cleanup_out", "return pop(&s.items)"}, {"pop_moves_cleanup_out", "rs = append(rs, Res{name: \"e\"})"}, {"pop_then_panic", "both(pop(&rs) or { return }, fails(\"both\"))"}},
		fails: []string{"last_element_moved_out", "pop_after_move", "pop_of_window", "pop_of_read_only", "pop_while_borrowed", "pop_without_borrow", "pop_of_made_value"},
	},

	// ---- Unwrapping, temporaries, and the decisions on dependent locals.
	{
		section: unwraps, rule: "Unwrapping moves out of a whole local or `sink` parameter; on any other place it needs `&` and binds a borrow",
		runs:  []use{{"list", "node := rest or { break }"}, {"tree", "node := &cur or { break }"}, {"borrows_read", "switch v := &s.(type) {"}, {"borrows_read", "a := &byName[\"ada\"] or { return }"}},
		fails: []string{"unwrap_moves_optional", "unwrap_moves_in_if", "unwrap_moves_assertion", "unwrap_moves_type_switch", "unwrap_moves_where_no_borrow_stands", "unwrap_moves_error", "unwrapped_then_used", "type_switch_takes_then_used", "move_as_or_value", "map_entry_read_move_type", "borrow_of_assertion", "borrow_with_fallback_value", "or_block_gives_what_cannot_be_borrowed", "borrow_of_temporary_unwrapped", "borrow_of_a_result_unwrapped_twice", "unwrapped_borrow_then_assigned", "type_switch_borrow_then_assigned", "unwrapped_borrow_assigned_to_owner", "unwrapped_borrow_returned", "unwrapped_borrow_passed_to_reading_parameter", "map_entry_of_cleanup_type_unwrapped_into_variable"},
	},
	{
		section: unwraps, rule: "Under `&` the block of an `or` may give another place: the borrow is of what the first place holds, or of the other one where it holds nothing. Both stay lent while the borrow is used, and it is written through where both can be",
		runs:  []use{{"borrow_with_fallback_place", "x := &o or { d }"}, {"borrow_with_fallback_place", "x := &h.first or { h.spare }"}, {"borrow_with_fallback_place", "x := &m[key] or { d }"}, {"borrow_with_fallback_place", "x := &v.(Row) or { d }"}, {"borrow_with_fallback_place", "grow(&o or { d })"}, {"borrow_with_fallback_place", "range &p or { d } {"}, {"borrow_with_fallback_place", "y := &o or { p or { d } }"}, {"borrow_with_fallback_place", "x = &o or { d }"}},
		fails: []string{"borrow_with_fallback_place_changed", "borrow_with_fallback_place_misused"},
	},
	{
		section: unwraps, rule: "As a statement `&x or { ... }` lends the error of a result to the block, or runs it where an optional holds nothing, and what `x` holds stays in `x` (rulings of 2026-12-16)",
		runs:  []use{{"error_looked_at_in_place", "defer func() { &err or {"}, {"error_written_under_borrow", "err.name += \"!\""}, {"value_looked_at_in_place", "&b.slot or {"}, {"value_looked_at_in_place", "&r or { err.name += \"!\" }"}, {"value_looked_at_in_place", "&any.(Held) or {"}, {"looked_at_in_place_in_literals", "&all[\"y\"] or {"}},
		fails: []string{"error_looked_at_in_place_wrongly", "changed_while_looked_at_in_place", "error_changed_while_looked_at", "error_taken_where_it_is_lent", "error_taken_in_deferred_literal", "error_passed_on_where_it_is_lent", "error_passed_on_from_borrowed_local", "error_looked_at_where_value_is_needed"},
	},
	{
		section: unwraps, rule: "`if _ := x` asks whether `x` holds a value and takes nothing out of it, also where `x` is only lent (2026-12-16)",
		runs:  []use{{"presence_tested_where_it_is", "if _ := rows[i] {"}, {"presence_tested_takes_nothing", "if _ := s.(Held) {"}, {"presence_tested_takes_nothing", "if _ := all[\"a\"] {"}},
		fails: []string{"presence_tested_wrongly"},
	},
	{
		section: unwraps, rule: "What a value of a type with a cleanup method holds is looked at where it is, and never unwrapped as a value (2026-12-16)",
		runs:  []use{{"presence_tested_where_it_is", "if v := &s {"}},
		fails: []string{"value_with_cleanup_unwrapped"},
	},
	{
		section: unwraps, rule: "A temporary is owned by its statement: a borrow of it may not outlive the statement",
		runs:  []use{{"part_taken_from_literal", "p: made(3, k == 2), h: fn(4, k == 3)}.x.f()"}, {"blank_name_given_part_that_stays", "var _ Sized = box(2).list"}, {"blank_name_given_part_that_stays", "if _ := box(1).opt {"}, {"windows_in_variables", "longest([][]int{{1}, {1, 2, 3}, {1, 2}})"}, {"records", "show(math)"}},
		fails: []string{"window_of_temporary", "borrow_of_temporary", "borrow_of_literal"},
	},
	{
		section: unwraps, rule: "`u = v` writes through a borrow and `u = &place` gives it another place; a window variable is a value of its own",
		runs:  []use{{"list", "cur = &node.next"}, {"tree", "cur = new(Node{key: key, count: 1, left: none, right: none})"}, {"windows_in_variables", "w = all[4:]"}, {"records", "rest = rest[cut+1:]"}},
		fails: []string{"captured_borrow_given_other_place", "captured_window_given_other_elements", "range_borrow_into_old_variable", "package_variable_written_through_borrow"},
	},
	{
		section: unwraps, rule: "a slice declared without a value owns its elements or is a window by what it is given first; a function literal, or the body of a loop over a function, may give it a slice of its own and no window",
		runs:  []use{{"literal_gives_slice_its_first_value", "out = append(out, []byte{byte('a' + i)})"}, {"literal_gives_slice_its_first_value", "none = none[:0]"}, {"literal_gives_slice_its_first_value", "for i := range upTo(6) {"}},
		fails: []string{"window_given_in_literal_to_slice_without_value", "cut_in_literal_of_slice_that_becomes_window"},
	},
	{
		section: unwraps, rule: "`&` is written on an `inout` argument, on the right of a local borrow, after `range`, before the operand of an unwrapping form, and on the arguments of `swap`, `replace` and `take`, and nowhere else",
		runs:  []use{{"inout_forms", "bump(&p.y)"}, {"range_borrows", "for _, u := range &users {"}, {"tree", "left := take(&gone.left)"}},
		fails: []string{"borrow_misplaced", "room_lent_inside_of_conversion", "clone_with_borrow", "borrow_on_default_parameter", "borrow_on_sink_parameter", "borrow_missing", "swap_without_borrow", "range_borrow_of_number", "range_borrow_of_string", "borrow_for_parameter_named_like_mode"},
	},
	{
		section: unwraps, rule: "A mode follows the name of its parameter; in a function type and in a method of an interface, a parameter that is only named `inout` or `sink` is an error",
		runs:  []use{{"interface_method_parameter_modes", "inout"}, {"callbacks", "inout"}, {"mode_of_two_names_that_are_types", "type visit func(node, parent inout node) bool"}},
		fails: []string{"mode_as_name_in_function_type", "mode_as_name_in_interface_method", "mode_read_as_name_after_type", "mode_read_as_name_before_var"},
	},
	{
		section: unwraps, rule: "Storing a value of a move type into an optional, a result or a union moves it, also where the wrapping is implicit",
		runs:  []use{{"owners_in_every_place", "opt := Bag?(none)"}, {"tree", "cur = next"}},
		fails: []string{"move_wrapped_argument", "wrapped_for_parameter_then_used", "window_wrapped_into_optional", "conversion_wraps_borrowed_value", "map_key_wrapped_and_stored_from_borrowed_place"},
	},
	{
		section: unwraps, rule: "A lookup lends its key: `m[k]`, `&m[k]`, `delete(m, k)` and the tests for a key leave it where it is, also when it is wrapped on its way to the type of the keys; the forms that store a key move it",
		runs:  []use{{"map_lookup_lends_wrapped_key", "return m[shapes[0]] or { -1 }"}, {"map_lookup_lends_wrapped_key", "n := &m[shapes[0]] or { return }"}, {"map_lookup_lends_wrapped_key", "return delete(m, frames[1]) or { \"nothing\" }"}, {"map_lookup_lends_wrapped_key", "if v := m[shapes[2]] {"}, {"map_lookup_lends_wrapped_key", "count := &byShape[frames[0]] or { return }"}, {"lookup_key_of_cleanup_type_made_from_constant", "d := delete(m, \"a\") or { return }"}},
		fails: []string{"map_key_wrapped_and_stored_from_borrowed_place", "map_key_moved_from_slice", "map_key_made_interface_and_stored_from_slice", "map_key_made_interface_and_stored_from_parameter"},
	},
	{
		section: unwraps, rule: "A move inside a loop follows the paths: one that a later turn can reach again is a use after move",
		runs:  []use{{"list", "for {\n\t\tnode := rest or { break }"}, {"cleanup_paths", "sink(r)\n\t\t\tcontinue"}},
		fails: []string{"moved_in_loop", "moved_at_end_of_loop_body", "moved_in_nested_loop", "moved_then_loop_condition"},
	},
	{
		section: unwraps, rule: "`copy` needs elements of a copy type; Go's builtins that write take no `&`, and `copy` and `swap` may be given two parts of one slice",
		runs:  []use{{"frees", "n := copy(names[1:], names)"}, {"borrows_live", "swap(&nums[1], &nums[1])"}, {"callbacks", "swap(&xs[store], &xs[last])"}},
		fails: []string{"copy_of_move_type", "append_source_grown_by_same_assignment", "swap_same_place"},
	},
	{
		section: unwraps, rule: "`append(a, b...)` copies elements of a copy type and only reads `b`; elements of a move type are moved, and `b` is given over with them",
		runs: []use{
			{"append_moves_elements", "all = append(all, more...)"},
			{"append_moves_elements", "all = append(all, clone(more)...)"},
			{"append_moves_elements", "rs = append(rs, made(\"c\", \"d\", \"e\")...)"},
			{"append_moves_elements", "a = append(a, b...)"},
			{"append_moves_elements", "t.kids = append(t.kids, u.kids...)"},
			{"append_moves_elements", "m[key] = append(m[key], more...)"},
			{"append_moves_elements_from_many_places", "all = append(all, (maybe(give) or { return -1 })...)"},
			{"append_moves_elements_from_many_places", "all = append(all, *p...)"},
			{"append_moves_elements_from_many_places", "all = append(all, []Res(b)...)"},
			{"append_moves_elements_from_many_places", "rows = append(rows, more...)"},
			{"append_moves_elements_and_panics", "rows[i] = append(rows[i], more...)"},
		},
		fails: []string{
			"append_spread_of_move_type", "append_spread_into_new_slice", "append_spread_of_window", "append_spread_of_itself", "append_spread_of_shared",
			"append_spread_out_of_places", "append_spread_out_of_cleanup_type", "append_spread_in_generic_function", "append_spread_used_afterwards",
			"append_spread_keeps_borrows",
		},
	},
	{
		section: unwraps, rule: "`swap` accepts two places that are written alike and differ only in their indices: they are one place or do not overlap; an element and a part of an element are rejected",
		runs:  []use{{"swap_parts_of_elements", "swap(&ps[0].name, &ps[2].name)"}, {"swap_parts_of_elements", "swap(&g[0][1], &g[1][2])"}, {"swap_parts_of_elements", "swap(&ps[i].tags, &ps[i].tags)"}},
		fails: []string{"swap_element_with_part_of_element"},
	},

	// ---- Liveness and freezing, bullet by bullet.
	{
		section: liveness, rule: "A dependent value is live from its creation to its last use, not to the end of its scope",
		runs:  []use{{"borrows_live", "first := &nums[0]"}, {"records", "name := rest[from:to]"}, {"tree", "node := &cur or { return false }"}},
		fails: []string{"borrowed_then_appended", "borrow_outlives_block", "borrow_used_in_next_turn"},
	},
	{
		section: liveness, rule: "While a read only dependent value is live, its source may be read and borrowed read only, but not mutated, moved or freed",
		runs:  []use{{"borrows_read", "tags := &u.tags"}, {"records", "if same(rest[:cut], tag) {"}, {"callbacks", "if p.score > players[best].score {"}},
		fails: []string{"embedded_interface_changed_while_lent", "cursor_stepped_under_condition_then_next_freed_while_borrowed", "window_filled_while_borrowed", "cursor_walked_then_kids_replaced_while_borrowed", "cursor_walked_then_literal_frees_what_is_borrowed", "borrow_made_from_cursor_then_cursor_writes_same_node", "borrow_many_steps_from_cursor_then_kids_replaced_while_borrowed", "borrow_from_cursor_many_steps_down_then_kids_replaced_while_borrowed", "cursor_given_place_in_window_made_from_it_then_window_replaced", "borrow_given_one_of_many_fields_through_two_borrows_then_field_replaced", "borrow_given_one_of_few_fields_through_many_borrows_then_field_replaced", "borrow_followed_or_not_into_one_of_many_fields_then_field_replaced", "borrow_given_places_of_two_owners_one_with_many_fields_then_other_replaced", "borrow_given_places_of_two_owners_then_one_of_two_fields_replaced", "window_given_one_of_many_fields_or_another_window_then_field_replaced", "borrow_from_cursor_kept_while_cursor_points_raw_then_kids_replaced", "borrow_from_cursor_then_cursor_given_two_more_places_then_window_replaced", "borrow_from_cursor_kept_where_cursor_points_raw_on_one_of_many_ways_then_kids_replaced", "deferred_literal_keeps_place_then_window_made_two_places_later_is_replaced", "deferred_literal_keeps_place_then_cursor_given_owner_then_kids_replaced", "borrow_handed_down_row_of_borrows_in_loop_then_kids_replaced", "borrow_given_place_on_ninth_way_into_block_then_field_replaced", "borrow_handed_down_row_of_borrows_by_switch_in_loop_then_kids_replaced", "deferred_literal_frees_what_earlier_deferred_literal_reaches", "borrow_from_cursor_kept_where_cursor_points_raw_on_one_way_then_cursor_given_two_places", "borrow_from_cursor_kept_where_cursor_points_raw_on_one_way_then_cursor_given_places_by_same_statements", "borrowed_then_appended", "window_then_element_assigned", "borrowed_then_moved", "owner_moved_into_place_borrowed_from_it", "owner_assigned_to_itself_through_borrow", "struct_moved_into_part_of_itself_through_borrow", "owner_moved_into_element_borrowed_from_it", "field_borrowed_then_struct_assigned", "pointee_borrowed_then_replaced", "entry_borrowed_then_deleted", "entry_borrowed_then_inserted", "window_then_lent_for_writing", "argument_lent_while_window_passed", "range_lends_then_element_assigned", "range_map_lends_then_inserted", "borrow_outlives_block", "chan_value_sent_while_it_is_borrowed", "select_sends_what_is_borrowed", "select_borrow_over_what_is_made", "select_sends_what_a_later_case_changes", "select_borrow_given_another_place", "once_func_that_borrows_deferred", "borrow_of_place_fourteen_fields_deep"},
	},
	{
		section: liveness, rule: "While a mutable borrow is live, its source may not be used at all",
		runs:  []use{{"borrows_written", "c := &count"}, {"list", "cur = new(Node{"}, {"tree", "cur = take(&least.right)"}},
		fails: []string{"place_changed_while_what_or_found_is_borrowed", "written_borrow_then_read", "window_made_before_deferred_literal_took_cursor_replaced_after_cursor_moved_twice", "window_made_before_deferred_call_took_cursor_replaced_after_cursor_moved_twice", "window_made_before_loop_of_deferred_calls_replaced_after_cursor_moved_twice", "window_made_before_function_value_took_cursor_replaced_after_value_is_deferred", "deferred_call_frees_what_earlier_deferred_call_was_lent", "function_value_keeps_place_then_cursor_given_owner_then_value_deferred", "window_made_from_cursor_before_deferred_literal_took_it_then_replaced", "window_made_from_cursor_before_deferred_function_value_took_it_then_replaced", "written_borrow_then_lent", "two_windows_for_writing", "two_elements_for_writing", "range_lends_for_writing_then_read", "swap_part_of_place", "borrow_beside_writing_closure", "borrows_given_one_place_under_condition_then_written", "borrow_many_steps_down_from_cursor_or_from_owner_then_kids_replaced", "function_value_made_before_cursor_moved_frees_what_deferred_literal_reaches_far_down", "deferred_call_in_loop_replaces_slice_that_deferred_literal_has_window_of", "window_made_before_deferred_literal_took_cursor_far_down_replaced_after_cursor_moved_twice", "deferred_call_given_owner_and_borrow_frees_what_deferred_literal_reaches", "function_value_writes_owner_and_through_borrow_while_deferred_literal_reaches_in", "borrow_made_from_cursor_frees_what_cursor_walked_into_on_one_of_many_ways"},
	},
	{
		section: liveness, rule: "The length and the capacity of a slice are read beside a borrow of a part of it, an element or a window, for writing as for reading; beside a borrow of the slice itself they are not, nor is the length of a map beside one of an entry. A loop that takes the indices alone reads the length alone, and one that takes the elements reads them",
		runs:  []use{{"length_read_beside_a_lent_part", "w[0] = len(xs)"}, {"length_read_beside_a_lent_part", "w[1] = cap(xs)"}, {"length_read_beside_a_lent_part", "e += len(xs)"}, {"length_read_beside_a_lent_part", "t[0] = len(r.cells) * 7"}, {"loop_counts_beside_a_lent_part", "for range xs {\n\t\tw[0]++"}, {"loop_counts_beside_a_lent_part", "for i := range rows {\n\t\tr.cells = append(r.cells, i+5)"}, {"loop_counts_beside_a_lent_part", "rows[0].cells[i] = x * 2"}},
		fails: []string{"length_read_beside_a_whole_that_is_lent", "loop_counts_beside_a_whole_that_is_lent", "loop_reads_elements_beside_a_borrow"},
	},
	{
		section: liveness, rule: "A receiver that is lent for reading stays lent while the arguments of the call are computed; one that is lent for writing is lent the variable itself, and a receiver of a copy type is copied first",
		runs:  []use{{"receiver_and_arguments_of_one_call", "st.Show(size(st))"}, {"receiver_and_arguments_of_one_call", "println(st.Push(push(&st)))"}, {"receiver_and_arguments_of_one_call", "p.Show(bump(&p))"}},
		fails: []string{"receiver_changed_by_argument_of_same_call", "receiver_changed_by_method_call_in_argument", "receiver_part_changed_by_argument_of_same_call", "interface_receiver_changed_by_argument_of_same_call", "union_receiver_changed_by_argument_of_same_call"},
	},
	{
		section: liveness, rule: "A receiver that is a part lent for writing is the part that the call names where it is written: what it is reached through stays as it is while the arguments are computed. A slice receiver declared `inout` without `var` is a window, and is held against a change of the slice, not of its elements",
		runs:  []use{{"window_lent_to_a_call_and_its_elements_change", "t.Swap(0, t.Swap(1, 0))"}, {"window_lent_to_a_call_and_its_elements_change", "t.Set(0, inc(&t[1]))"}, {"receiver_part_stays_while_arguments_run", "rows[0].Push(rows[1].Push(rows[0].Push(1)))"}, {"receiver_part_stays_while_arguments_run", "h.stack.Push(h.stack.Pop())"}, {"evaluation_order", "s.items[last].Set(s.items[0].Add(2) * 10)"}},
		fails: []string{"receiver_part_changed_while_arguments_run"},
	},
	{
		section: liveness, rule: "What an argument lends stays lent while the arguments after it are computed. A window that is lent for writing is held against a change of the slice, not of its elements, and of two parts that share nothing the later one may be written",
		runs:  []use{{"window_lent_to_a_call_and_its_elements_change", "set(&xs, 0, set(&xs, 1, 5))"}, {"window_lent_to_a_call_and_its_elements_change", "put(&fs, 0, put(&fs, 0, 5))"}, {"parts_of_one_slice_in_one_call", "sum(xs[:2], bump(&xs[2:]))"}, {"parts_of_one_slice_in_one_call", "first(rows[0], renew(&rows[1], 5))"}, {"lent_arguments_beside_later_arguments", "two(st[1:], len(st))"}, {"lent_arguments_beside_later_arguments", "two(t.head, push(&t.rows))"}, {"lent_arguments_beside_later_arguments", "whole(&st, push(&st))"}, {"lent_arguments_beside_later_arguments", "two(clone(st), push(&st))"}, {"lent_part_beside_later_arguments", "two(p.a, push(&p.b))"}, {"lent_part_beside_later_arguments", "two(Other(t).a, push(&t.b))"}, {"lent_part_beside_later_arguments", "run(g, g())"}, {"parts_lent_for_writing_beside_later_arguments", "add(&grid[0], push(&grid[1]))"}, {"parts_lent_for_writing_beside_later_arguments", "add(&p.a, push(&p.b))"}, {"parts_lent_for_writing_beside_later_arguments", "set(&t.arr[i], reset(&t.arr))"}, {"parts_lent_for_writing_beside_later_arguments", "add(&st, push(&st))"}},
		fails: []string{"window_lent_to_a_call_and_its_slice_changes", "window_lent_to_a_call_and_reached_otherwise", "parts_of_one_slice_in_one_call_overlap", "lent_argument_changed_by_later_argument", "copy_destination_changed_by_source", "lent_argument_changed_by_method_in_later_argument", "window_lent_for_writing_changed_by_later_argument", "lent_argument_of_deferred_call_changed_by_later_argument", "lent_interface_value_changed_by_later_argument", "lent_field_changed_through_struct_by_later_argument", "whole_slice_lent_to_window_parameter_changed_by_later_argument", "function_value_in_lent_struct_called_by_later_argument", "lent_argument_changed_through_closure_by_later_argument", "lent_argument_moved_by_later_argument", "lent_part_of_pointer_changed_by_later_argument", "element_lent_for_writing_while_later_argument_grows_slice", "field_lent_for_writing_while_later_argument_replaces_pointer", "element_lent_for_writing_through_two_slices_changed_by_later_argument", "field_lent_for_writing_while_later_argument_replaces_pointer_in_struct"},
	},
	{
		section: liveness, rule: "A borrow in an argument, or in front of the dot, is the place that it leads to where it is written: a later argument may change what is in that place where the call writes it too, and gives the borrow another one only where it leaves the call behind",
		runs:  []use{{"borrow_beside_a_call_that_later_arguments_change", "return cur.n"}, {"borrow_beside_a_call_that_later_arguments_change", "println(set(&cur, bump(&cur) or { 6 }), cur.n)"}, {"borrow_beside_a_call_that_later_arguments_change", "cur = Row{cells: []int{9}, n: 40}"}, {"borrow_beside_a_call_that_later_arguments_change", "println(num(cur.n, next(0) or {\n\t\tcur = &rows[1]"}},
		fails: []string{"borrow_led_elsewhere_by_a_later_argument"},
	},
	{
		section: liveness, rule: "An argument of a copy type that holds no cell, for a parameter in the default mode or a `sink` parameter, is a value: it may read a part of what the same call is lent for writing, an interface value among them",
		runs:  []use{{"argument_read_before_lend", "grow(&t.pt, t.pt.y)"}, {"argument_read_before_lend", "t.keep(t.name, t.pt)"}, {"argument_read_before_lend", "t.pt.into(&t.pt, t.pt.y)"}, {"argument_read_before_lend", "t.add(t.n)"}, {"argument_read_before_lend", "t.rename(t.name)"}, {"argument_read_before_lend", "t.fill(t.arr)"}, {"argument_read_before_lend", "bump(&xs[0], xs[2])"}, {"argument_read_before_lend", "t.unlink(t.head)"}},
		fails: []string{"argument_lent_reads_what_call_writes"},
	},
	{
		section: liveness, rule: "The operands of a `defer` statement keep that rule: an argument of a copy type is read where the statement stands, and the deferred call has a copy of its own",
		runs:  []use{{"defer_argument_read_where_it_stands", "defer s.add(s.n)"}, {"defer_argument_read_where_it_stands", "defer fill(&xs[:2], xs[2])"}, {"defer_argument_read_where_it_stands", "defer grow(&p, p.y)"}, {"defer_argument_read_where_it_stands", "defer s.keep(s.name, s.pt)"}},
		fails: []string{"defer_argument_lent_while_written"},
	},
	{
		section: liveness, rule: "Borrows of different fields of one struct do not conflict, nor do borrows of two parts of one slice or array where one ends at the number or the variable at which the other begins, for as long as the variable keeps its value; every other two parts do, and `swap` exchanges two elements",
		runs:  []use{{"parts_that_share_nothing", "a, b := &xs[0], &xs[1]"}, {"parts_that_share_nothing", "head, tail := &xs[:i], &xs[i:]"}, {"parts_of_a_slice_of_views", "rest := list[1:]\n\tlist[0].n = 7"}, {"parts_of_a_slice_of_views", "at.rows = list[1:]\n\tlist[0].key = b[1:]"}, {"parts_of_one_slice_in_one_call", "for _, v := range rows[0].cells {\n\t\trows[1].cells = append(rows[1].cells, v)"}, {"parts_sorted_in_place", "rest = &rest[size:]"}, {"inout_forms", "move(&l.from, 1)\n\tmove(&l.to, 1)"}, {"tree", "left := take(&gone.left)\n\tright := take(&gone.right)"}, {"callbacks", "swap(&xs[i], &xs[store])"}, {"borrows_beside_a_change_far_inside", "x.n.n.n.n.n.n.n.n.n.n.n.n.n.n.b = []int{}"}},
		fails: []string{"loop_over_a_part_that_changes", "two_elements_for_writing", "argument_part_of_another", "window_beside_a_literal_with_the_other", "parts_whose_bound_changes", "parts_whose_brackets_do_not_show_it", "window_of_views_and_its_own_part_changed", "view_given_another_part_through_borrow"},
	},

	// ---- Chaining.
	{
		section: chaining, rule: "A dependent value made from another has the source of the first: the owner at the root stays frozen until every value derived from it is dead",
		runs:  []use{{"windows_in_variables", "inner := v[1:]"}, {"records", "from, to := trimmed(rest[:cut])\n\tname := rest[from:to]"}, {"borrows_read", "tags := &u.tags"}, {"borrows_beside_a_change_far_inside", "y := &held.in.xs[0]"}},
		fails: []string{"window_of_window_keeps_source", "borrow_of_borrow_keeps_source", "borrow_made_through_interface_value_and_field_changed"},
	},

	// ---- What a dependent value may not do, item by item. A send on a channel waits
	// for channels.
	{
		section: mayNot, rule: "A dependent value may not be stored in a struct field",
		fails:     []string{"window_stored_in_field", "window_as_variadic_value", "new_of_window"},
		onlyFails: "the rule forbids",
	},
	{
		section: mayNot, rule: "A dependent value may not be stored in a package variable",
		fails:     []string{"window_stored_in_package_variable"},
		onlyFails: "the rule forbids",
	},
	{
		section: mayNot, rule: "A dependent value may not be stored in an owned interface value",
		fails:     []string{"window_into_interface_value"},
		onlyFails: "the rule forbids",
	},
	{
		section: mayNot, rule: "A dependent value may not be captured by a function literal that escapes",
		runs:  []use{{"callbacks", "each(players, add)"}, {"closures_borrow", "each(xs, func(x int) { add(x * 10) })"}},
		fails: []string{"literal_captures_window", "literal_captures_borrow", "closure_variable_given_other_function"},
	},
	{
		section: mayNot, rule: "A dependent value may not be passed to a `sink` parameter",
		fails:     []string{"window_into_sink_argument", "window_given_away_before_assigned", "window_converted_to_cleanup_slice_type_given_away"},
		onlyFails: "the rule forbids",
	},
	{
		section: mayNot, rule: "A dependent value may not be sent on a channel",
		fails:     []string{"chan_value_sent_that_was_lent"},
		onlyFails: "the rule forbids",
	},
	{
		section: mayNot, rule: "A dependent value may not be returned (`from` arrives with views)",
		fails:     []string{"window_returned", "window_converted"},
		onlyFails: "the rule forbids until views exist",
	},

	// ---- Variables that hold dependent values, rule by rule.
	{
		section: dependents, rule: "A local variable is an owner or a dependent value for its whole life",
		runs:  []use{{"windows_in_variables", "var head []int"}, {"records", "rest := buffer"}},
		fails: []string{"window_assigned", "window_variable_assigned_owner", "window_variable_assigned_call", "window_variable_assigned_one_of_several_values", "window_given_away_before_assigned"},
	},
	{
		section: dependents, rule: "A dependent value whose source is a parameter may not be assigned to a variable declared outside the function, nor through an `inout` parameter",
		fails:     []string{"window_stored_in_field", "window_stored_in_package_variable", "inout_slice_assigned"},
		onlyFails: "the rule forbids",
	},
	{
		section: dependents, rule: "Liveness is decided path by path: a dependent value used on one path does not freeze its source on another",
		runs:  []use{{"borrows_live", "first := &nums[0]"}, {"tree", "if node.left == none {\n\t\t\tbreak\n\t\t}\n\t\tcur = &node.left"}},
		fails: []string{"borrow_from_two_sources"},
	},
	{
		section: dependents, rule: "A dependent variable may be assigned from different sources on different paths, and each is frozen while the variable may hold it",
		runs:  []use{{"tree", "if key < node.key {\n\t\t\tcur = &node.left\n\t\t} else {\n\t\t\tcur = &node.right\n\t\t}"}, {"windows_in_variables", "best = rows[i][:]"}, {"writes_through_borrows_made_two_ways", "if i == k { kids = &top.kids[0].kids }"}, {"borrows_made_anew_in_each_turn", "y.rows = list\n\t\t\tcur = &x"}, {"writes_through_borrows_made_two_ways", "if k == 1 { top = &a; kids = &top.kids }"}},
		fails: []string{"borrow_from_two_sources", "borrow_changed_through_another_made_from_it_on_some_ways", "borrow_given_one_of_very_many_places"},
	},
	{
		section: dependents, rule: "A read only dependent value is copied like a copy type; a window that is written through is not copied: `v := w` lends it on, and it rests while the other variable is in use",
		runs:  []use{{"windows_in_variables", "v := w"}, {"records", "rest := line"}, {"windows_lent_on", "v := w\n\tv[0] = 7\n\tw[1] = 8"}, {"windows_lent_on", "vb = wa"}, {"windows_lent_on", "third := second"}},
		fails: []string{"window_lent_on_written_beside_copy", "window_lent_on_written_while_copy_read", "window_lent_on_borrowed_while_copy_writes", "window_lent_on_twice", "window_lent_on_through_two_copies"},
	},

	// ---- Slices, maps and owning pointers.
	{
		section: containers, rule: "An `inout []T` parameter is a mutable window: its elements may be written, its length may not change",
		runs:  []use{{"records", "func redact(part inout []byte) int {"}, {"callbacks", "func quick(xs inout []int, low int, high int, less func(int, int) bool) {"}, {"windows_from_inout_slices", "v := w\n\tv[0] = 0"}},
		fails: []string{"inout_slice_assigned", "window_copy_of_inout_slice_used_beside_it", "append_to_inout_slice", "append_to_inout_slice_that_takes_windows", "append_to_inout_slice_of_function_used_as_value", "inout_slice_cut_short_and_grown", "deferred_literal_grows_inout_slice", "inout_slice_cut_short_where_it_is", "append_to_inout_slice_lent_inside_range_loop", "append_to_inout_slice_kept_as_window"},
	},
	{
		section: containers, rule: "An `inout var []T` parameter is lent a place that owns its slice: the function may append to it, cut it short and assign it, and no window is lent to it",
		runs:  []use{{"inout_var_push_and_pop", "dst = append(dst, byte(65+i))"}, {"inout_var_push_and_pop", "s = s[:len(s)-1]"}, {"inout_var_push_and_pop", "dst = []byte{}"}, {"inout_var_places", "extend(&g.rows[i])"}, {"inout_var_places", "extend(&*p)"}, {"inout_var_places", "add(&h.items, \"a\")"}, {"inout_var_cut_and_replace", "s = clone(t[1:3])"}, {"function_literal_lends_inout_var_as_window", "put(&s)"}},
		fails: []string{"inout_var_given_part_of_slice", "window_given_later_in_a_body_with_type_parameters", "inout_var_given_window_variable", "inout_var_given_inout_parameter", "inout_var_given_inout_parameter_that_takes_windows", "inout_var_given_window_in_literal", "deferred_inout_var_given_part_of_slice", "inout_var_function_value_given_inout_parameter", "inout_var_on_struct_parameter", "inout_var_on_struct_receiver", "inout_var_on_map_parameter", "inout_var_on_variadic_parameter", "inout_var_moved_out", "inout_var_start_moved", "inout_var_assigned_window"},
	},
	{
		section: containers, rule: "An `inout var` parameter of an interface type is the caller's variable, of the interface type itself: the function may give it another value, and neither a variable of a type that implements the interface nor an interface value that only lends what it holds is lent to it",
		runs:  []use{{"inout_var_interface_parameter", "reset(&s)"}, {"inout_var_interface_parameter", "reset(&b.held)"}, {"inout_var_interface_parameter", "reset(&xs[1])"}, {"inout_var_interface_parameter", "return look(&s)"}, {"inout_var_interface_parameter", "f(&u)"}, {"inout_var_interface_that_names_itself", "Next(into inout var Node) int"}, {"inout_var_interface_that_names_itself", "grow(&l)"}},
		fails: []string{"inout_var_interface_lent_value_of_other_type", "inout_var_interface_lent_by_lender", "inout_interface_assigned", "inout_var_on_union_parameter", "interface_view_lent_as_variable", "interface_lender_given_one_value_of_a_call", "inout_var_on_struct_that_names_itself"},
	},
	{
		section: containers, rule: "An `inout` parameter or receiver of a function type is lent a function value to call it, and never puts another in its place: it is not assigned, changed by `swap` or `replace`, nor lent on as the variable, directly, through a local borrow or in a function literal. So it takes every function value, also one that borrows. Declared `inout var` it is the caller's variable, which the function may replace. A type parameter whose constraint has a function type as its core keeps the two forms. A function or method that takes the value by `inout` stands where `inout var` is asked for, and never the other way round",
		runs:  []use{{"inout_function_parameter_is_called", "func twice(g inout Gen) int {\n\tg()\n\treturn g()"}, {"inout_function_parameter_is_called", "return twice(&g) + g.Twice() + g()"}, {"inout_function_parameter_is_called", "func apply[F ~mutating func() int](f inout F) int {"}, {"inout_function_parameter_is_called", "println(own.Twice(), twice(&own), on(&own), under(&own))"}, {"inout_function_parameter_is_called", "println(twice(&b.g), b.g.Twice(), under(&b.g))"}, {"inout_var_function_parameter", "g = zero"}, {"inout_var_function_parameter", "return replace(&g, seven)"}, {"inout_var_function_parameter", "swap(&g, &h)"}, {"inout_var_function_parameter", "n := twice(&g) + g()\n\treset(&g)\n\told := g.Restart()"}, {"inout_var_function_parameter", "exchange(&b.g, &b.gs[0])"}, {"inout_var_function_parameter", "var edit func(g inout var Gen) int = twice"}, {"inout_var_function_parameter", "old := f.Restart()\n\tn := old() + f()\n\tf = g"}},
		fails: []string{"function_lent_to_be_called_assigned", "function_lent_to_be_called_assigned_with_narrower_caller", "function_lent_to_be_called_assigned_with_plain_literal_caller", "function_receiver_lent_to_be_called_assigned", "function_lent_to_be_called_swapped", "function_lent_to_be_called_replaced", "function_lent_to_be_called_assigned_through_borrow", "function_lent_to_be_called_assigned_in_literal", "function_lent_to_be_called_lent_as_variable", "function_lent_to_be_called_given_var_method", "function_lent_to_be_called_assigned_with_borrowing_caller", "function_of_type_parameter_lent_to_be_called_assigned", "function_of_type_parameter_lent_to_be_called_given_var_method", "function_lent_to_be_called_lent_as_interface_with_var_method", "function_receiver_lent_to_be_called_assigned_with_borrowing_caller", "function_lent_to_be_called_assigned_with_literal_caller", "function_type_with_var_method_for_constraint_that_lists_inout", "method_with_inout_var_function_parameter_for_interface_that_lists_inout", "function_with_inout_var_function_parameter_as_inout", "method_inout_var_on_function_where_interface_lists_inout", "borrow_of_function_seen_as_inout_var", "promising_variable_lent_as_mutating"},
	},
	{
		section: containers, rule: "What an interface value that is lent holds, reached as the type it has by an assertion that is written where it is used, as in `&a.(T) or { ... }`, is read, written in its parts and called, and is not exchanged, replaced or lent as a variable: it may be a window, or a function value that is only lent to be called",
		runs:  []use{{"inout_function_parameter_is_called", "return twice(&a.(Gen) or { return -1 })"}, {"inout_function_parameter_is_called", "println(under(&last), t.n)"}},
		fails: []string{"lent_function_replaced_through_assertion", "lent_function_exchanged_through_assertion", "lent_slice_grown_through_assertion"},
	},
	{
		section: containers, rule: "A local declared with `&` from a place that owns its slice, and never given a window, is that place: it is lent to an `inout var` parameter, grown with `append`, given a slice that is put there, cut short with `row = row[:n]`, changed by `swap` and `replace`, and given another such place with `&`; it has the place to itself while it lives. A borrow of a window, of a borrow, of a plain `inout` parameter or of what an interface value holds stays a window",
		runs:  []use{{"owning_borrows_lent_whole", "row := &grid[1]\n\tfill(&row, 4)"}, {"owning_borrows_lent_whole", "r := &b.data\n\tfill(&r, 2)"}, {"owning_borrows_lent_whole", "q := &*p\n\tfill(&q, 1)"}, {"owning_borrows_lent_whole", "if e := &m[\"a\"] {\n\t\tfill(&e, 3)"}, {"owning_borrows_lent_whole", "fill(&names, 1)"}, {"owning_borrows_lent_whole", "for i, each := range &grid {\n\t\tfill(&each, i+1)"}, {"owning_borrows_lent_whole", "for _, each := range &m {\n\t\tfill(&each, 30)"}, {"owning_borrows_lent_whole", "top.Push(4)\n\tfeed(&top, 5)"}, {"owning_borrows_lent_whole", "r := &s\n\tfill(&r, 2)"}, {"owning_borrows_given_places_and_values", "row = &grid[i]\n\t\tfill(&row, i*10)\n\t\trow = append(row, i)"}, {"owning_borrows_given_places_and_values", "row = xs"}, {"owning_borrows_given_places_and_values", "n, row = two()"}, {"owning_borrows_given_places_and_values", "row, n := &grid[1], 2\n\trow = append(row, n)"}, {"owning_borrows_given_places_and_values", "row, j := []int{4, 4}, 1\n\tfill(&row, j)"}, {"owning_borrows_given_places_and_values", "items = fresh(2)\n\titems = append(items, 40)"}, {"owning_borrows_given_places_and_values", "names = append(names, \"y\"+\"z\")"}, {"owning_borrows_given_places_and_values", "each(3, func(i int) {\n\t\trow = append(row, i)"}, {"owning_borrows_given_places_and_values", "row, m := append(row, 6), 3"}, {"owning_borrows_given_places_and_values", "k, row := two()"}, {"owning_borrows_given_places_and_values", "xs, n := append(xs, 1), 2"}, {"owning_borrows_changed_in_place", "swap(&row, &xs)"}, {"owning_borrows_changed_in_place", "old := replace(&row, []int{4, 4})"}, {"owning_borrows_changed_in_place", "row = row[:1]"}, {"owning_borrows_changed_in_place", "row = row[0:0]"}, {"owning_borrows_given_places_and_values", "row = &grid[i+1]\n\t\trow = append(row, 7)\n\t\tinner := func() int { return i }"}},
		fails: []string{"owning_borrow_redeclared_then_lent_whole", "owning_borrow_lent_whole_then_redeclared", "owning_borrow_redeclared_with_what_interface_holds", "owning_borrow_grown_then_given_window", "owning_borrow_cut_where_function_gives_it_window", "owning_borrow_written_then_given_window_variable", "owning_borrow_given_owned_slice_then_slice_used", "owning_borrow_given_element_without_borrow", "owning_borrow_swapped_then_given_window", "owning_borrow_of_read_only_place_swapped", "owning_borrow_replaced_then_given_window_variable", "owning_borrow_cut_short_then_given_window_variable", "owning_borrow_given_owning_borrow_without_borrow", "owning_borrow_given_place_that_dies_first", "owning_borrow_grown_then_given_read_only_place", "owning_borrow_given_borrow_of_owning_borrow", "owning_borrow_of_read_only_place_grown", "owning_borrow_of_package_variable_grown_after_initialization", "borrow_assigned_by_redeclaration_to_owner", "method_value_of_owning_borrow", "owning_borrow_lent_whole_beside_window_of_it", "owning_borrow_lent_whole_in_loop_over_it", "owning_borrow_lent_whole_while_deferred_call_holds_part", "owning_borrow_lent_whole_twice", "owning_borrow_lent_whole_after_owner_changed", "owning_borrow_of_map_entry_lent_whole_after_map_changed", "owning_borrow_grown_by_method_beside_window_of_it", "owning_borrow_lent_whole_as_interface_beside_window_of_it", "owning_borrow_grown_by_literal_beside_window_of_it", "range_borrow_lent_whole_beside_window_of_it", "owning_borrow_of_read_only_place_lent_whole", "borrow_of_owning_borrow_lent_whole", "borrow_of_inout_parameter_lent_whole", "borrow_of_what_interface_holds_lent_whole", "inout_var_given_window_variable"},
	},
	{
		section: containers, rule: "A method with an `inout var` receiver, an interface that lists a method as `inout var` and a function type with an `inout var` parameter ask for the same: the place that owns the slice",
		runs:  []use{{"inout_var_push_and_pop", "st.Push(3)"}, {"inout_var_through_interfaces", "feed(&st, 5)"}, {"inout_var_through_interfaces", "p = w"}, {"inout_var_promoted_and_through_pointer", "feed(&h, 2)"}, {"inout_var_promoted_and_through_pointer", "q.Push(5)"}, {"inout_var_places", "push := st.Push"}, {"inout_var_places", "grow := extend"}, {"window_lent_as_inout_interface", "set(&st[1:], 9)"}},
		fails: []string{"inout_var_method_called_on_window", "inout_var_method_value_of_window", "window_lent_as_interface_with_inout_var_method", "inout_var_method_for_interface_that_lists_inout", "interface_with_inout_var_method_as_interface_with_inout", "inout_var_method_called_through_type_switch", "function_with_var_for_type_without", "function_converted_to_type_that_passes_otherwise"},
	},
	{
		section: containers, rule: "A method that takes a parameter by `inout` implements a method that an interface lists with `inout var` there, for a slice and for an interface type, and never the other way round: who calls through the interface lends the variable itself",
		runs:  []use{{"method_inout_where_interface_lists_inout_var", "fill(Setter{n: 1}, &xs)"}, {"method_inout_where_interface_lists_inout_var", "edit(Bump{}, &s)"}, {"method_inout_where_interface_lists_inout_var", "func asEditor(g sink Gentle) Editor { return g }"}, {"method_inout_where_interface_lists_inout_var", "if e := a.(Editor) {"}, {"method_inout_where_interface_lists_inout_var", "func pass[G Gentle](g G, s inout var Shape) { run(g, &s) }"}, {"method_inout_where_interface_lists_inout_var", "through[Shape](Look{}, &s, Sq{n: 1})"}},
		fails: []string{"method_with_inout_var_parameter_for_interface_that_lists_inout", "interface_embeds_method_as_inout_and_inout_var"},
	},
	{
		section: containers, rule: "A call through a type parameter is made as the constraint lists the method, and a call through a closed union as the union lists it: a parameter listed as `inout var` is lent the variable itself, also where the method behind takes `inout`, so an argument written after it may change the variable",
		runs:  []use{{"method_called_as_constraint_lists", "func now[S Sink](s S, xs inout var []int) { s.Put(&xs, more(&xs)) }"}, {"method_called_as_constraint_lists", "defer s.Put(&xs, more(&xs))"}, {"method_called_as_constraint_lists", "defer e.Put(&xs, 5)"}, {"method_called_as_constraint_lists", "later[Either](b, &xs)"}},
		fails: []string{"slice_lent_to_inout_method_changed_by_later_argument"},
	},
	{
		section: containers, rule: "A function that takes a slice by `inout` stands where one that takes it by `inout var` is asked for, as a value of its own, and never the other way round: what holds such functions keeps its type, and the place of one is not lent for writing under the other type",
		runs:  []use{{"function_inout_where_inout_var_asked", "var e Editor = double"}, {"function_inout_where_inout_var_asked", "apply(lit, &xs)"}, {"function_inout_where_inout_var_asked", "f := Editor(w)"}, {"function_inout_where_inout_var_asked", "return double"}, {"function_inout_where_inout_var_asked", "var k Editor = s.Set"}, {"function_literal_lends_inout_var_as_window", "put(&s)"}, {"function_value_converted_into_cleanup_type", "var q Grows? = Grows?(p)"}},
		fails: []string{"function_with_var_for_type_without", "function_converted_to_type_that_passes_otherwise", "function_inout_var_among_parameters_for_inout", "function_inout_between_named_types", "function_inout_lent_for_writing_as_inout_var", "borrow_of_function_seen_as_inout_var", "local_borrow_of_function_seen_as_inout_var", "inout_method_on_function_seen_as_inout_var", "functions_inout_in_slice_for_inout_var", "window_lent_through_function_seen_as_inout_var", "optional_functions_of_two_named_types", "functions_in_optionals_passed_otherwise", "named_function_wrapped_into_optional_of_other_name"},
	},
	{
		section: containers, rule: "An interface value that only lends what it holds is not asked, under `&`, for an interface that lists a method as `inout var`: what it holds may be a window. One that owns what it holds may be asked",
		runs:  []use{{"owned_interface_asked_to_grow", "if p := &a.(Pusher) {"}, {"owned_interface_asked_to_grow", "case Pusher:\n\t\tx.Push(8)"}, {"owned_interface_asked_to_grow", "q := &s.(Pusher) or { return }"}},
		fails: []string{"lent_interface_asked_to_grow_in_type_switch", "lent_interface_asked_to_grow_in_assertion", "lent_interface_asked_to_grow_with_or", "lent_any_asked_to_grow", "interface_view_asked_to_grow", "interface_local_from_read_only_parameter_asked_for_growing_method"},
	},
	{
		section: containers, rule: "What a variable holds, seen as an interface type through `&x.(I)` or a case of a type switch, is a value of its own until the next one is made in its place. A borrow of it, or of what it holds itself, is not used after that. The elements of a slice, the entries of a map and what a pointer owns lie outside of it: a borrow of them stays good",
		runs:  []use{{"interface_view_and_what_it_leads_to", "w = &n[1]"}, {"interface_view_and_what_it_leads_to", "v = &*n.value"}, {"interface_view_and_what_it_leads_to", "defer t.Show()"}, {"interface_view_and_what_it_leads_to", "best = &t.n"}},
		fails: []string{"interface_view_borrowed_across_turns"},
	},
	{
		section: containers, rule: "What is lent to an `inout var` parameter is lent as a whole: no loop walks it, no borrow reaches into it and no deferred call holds a part of it",
		runs:  []use{{"inout_var_places", "defer extend(&xs)"}, {"inout_var_places", "for i := 0; i < len(g.rows); i++ {\n\t\textend(&g.rows[i])"}, {"inout_var_places", "bump := func() { xs = append(xs, 1); extend(&xs) }"}},
		fails: []string{"inout_var_lent_inside_range_loop", "inout_var_lent_while_element_borrowed", "inout_var_method_called_inside_range_loop", "inout_var_function_value_called_inside_range_loop", "interface_with_inout_var_method_lent_inside_range_loop", "interface_with_inout_var_method_lent_beside_window", "deferred_inout_var_call_beside_deferred_window", "deferred_inout_var_method_beside_deferred_window"},
	},
	// The rulings of 2026-12-15 extend two rules that are counted above, the local
	// borrow and the variable that is given a window: their cases stand here, so that
	// the counts keep following the paragraphs of the specification.
	{
		section: containers, rule: "Whether a local borrow borrows for writing is decided for each place it is given: a place is borrowed for writing when the function writes through the borrow while it holds that place, itself or through a borrow or a window made from it then, and a write that may happen on some path counts",
		runs:  []use{{"borrow_given_another_place", "x = &b\n\tx[0] = 20\n\tprintln(a[0], b[0])"}, {"borrow_given_another_place", "x = &b\n\tx[0] = new(20)\n\tprintln(*a[0], *b[0])"}, {"borrow_given_another_place", "x = &b\n\t\tx[0] = 9 + i"}, {"borrow_given_another_place", "r := &p\n\tx = &q\n\tx.first = 30"}},
		fails: []string{"borrow_written_through_before_given_another_place", "borrow_of_move_type_written_through_before_given_another_place", "borrow_written_through_on_one_path_before_given_another_place", "borrow_written_through_in_loop_before_given_another_place", "window_written_through_after_its_borrow_is_given_another_place", "borrow_read_while_borrow_made_from_it_is_written_later", "window_written_after_its_borrow_given_another_place_beside_second_window", "window_of_move_type_written_after_its_borrow_given_another_place_beside_second_borrow", "window_written_after_cursor_went_on_beside_second_window", "map_entry_deleted_after_its_borrow_given_another_place_beside_borrow_of_entry", "window_written_after_deep_borrow_given_another_place"},
	},
	{
		section: containers, rule: "Whether a variable holds a window to write through is decided for each window it is given, in the same way: what a window was cut from is lent for writing when the function writes through the variable while it holds that window, or through what is made from it then",
		runs:  []use{{"window_variable_given_another_window", "v = &xs[0:2]\n\tv[0] = 5\n\tprintln(w[0], xs[0])"}, {"window_variable_given_another_window", "v = &xs[0:2]\n\tv[0] = new(5)\n\tprintln(*w[0], *xs[0])"}, {"window_variable_given_another_window", "for v := w; len(v) > 0; v = &v[1:] {"}},
		fails: []string{"window_variable_written_through_before_given_another_window", "window_variable_of_move_type_written_through_before_given_another_window", "window_written_after_its_window_variable_given_another_window_beside_second_window"},
	},
	{
		section: containers, rule: "A variable that is given a slice lent for writing, without `&`, holds a window to write through when the function writes through it anywhere, and a read only window otherwise",
		runs:  []use{{"windows_read_from_inout_slices", "for rest := w; len(rest) > 0; rest = rest[1:] {"}, {"windows_read_from_inout_slices", "n := w[0] + v[1]"}, {"windows_read_from_inout_slices", "rest = p[1:]"}, {"windows_from_inout_slices", "v := w\n\tv[0] = 0"}, {"window_written_before_first_assignment", "v[0] = 9"}},
		fails: []string{"window_of_inout_slice_written_and_given_read_only", "window_of_inout_slice_given_read_only_then_written", "window_of_inout_slice_written_through_copy", "window_of_inout_slice_lent_and_given_read_only", "window_of_inout_slice_written_and_given_read_only_parameter", "window_of_inout_slice_read_while_slice_written"},
	},
	{
		section: containers, rule: "A slice parameter in the default mode may be given a window of itself or of any slice reached through a parameter in the default mode, and nothing else; a receiver of a slice type is the same",
		runs:  []use{{"slice_parameter_given_window_of_itself", "p = p[1:]"}, {"slice_parameter_given_window_of_itself", "b = b[:len(b)-1]"}, {"slice_parameter_given_window_of_itself", "p = rest"}, {"slice_parameter_given_window_of_itself", "p, q = p[1:], q[2:]"}, {"slice_parameter_given_window_made_later", "p = rest"}, {"slice_parameter_given_empty_window", "p = rest"}, {"window_of_many_places", "p = rest"}, {"slice_parameters_given_each_other", "a, b = b, a"}, {"slice_parameters_given_each_other", "a, b, c = b, c, a"}, {"slice_parameters_given_each_other", "p = q[1:]"}, {"slice_parameters_given_each_other", "first = rest"}, {"slice_parameters_given_each_other", "r = other"}, {"slice_parameters_given_each_other", "a = w\n\tb = a[:1]"}, {"slice_parameter_given_window_reached_through_parameter", "a = b[0][1:]"}, {"slice_parameter_given_window_reached_through_parameter", "q = t.head[1:]"}, {"slice_parameter_given_window_reached_through_parameter", "q = n.items[1:]"}, {"slice_parameter_given_window_reached_through_parameter", "best = t.rows[i][:]"}, {"slice_parameter_given_windows_of_many_parameters", "w = p16[1:]"}},
		fails: []string{"slice_parameter_given_window_of_inout_parameter", "slice_parameter_given_window_of_sink_parameter", "slice_parameter_given_window_of_part_of_inout_parameter", "slice_parameter_given_window_of_array_in_copied_parameter", "slice_parameter_given_window_of_local_on_one_path", "slice_parameter_given_borrow_of_part_of_inout_parameter", "slice_parameter_given_window_of_part_of_package_variable", "slice_parameter_given_window_of_parameter_around_literal", "slice_parameter_given_window_of_local", "slice_parameter_given_window_of_local_through_variable", "slice_parameter_given_owned_slice", "slice_parameter_given_new_slice", "slice_parameter_window_given_in_literal", "slice_parameter_given_window_then_written", "inout_slice_assigned", "slice_parameter_given_variable_that_owns_its_slice", "slice_parameter_given_window_of_conversion", "slice_parameter_given_window_of_range_borrow_of_temporary", "slice_parameter_given_window_of_shadowing_local", "slice_parameter_given_window_through_borrow_of_local", "slice_parameter_given_window_of_temporary", "slice_parameter_given_variable_that_held_raw_window"},
	},
	{
		section: containers, rule: "A loop over a slice or a map holds it: `range x` fixes the variable, `range &x` lends each element and freezes it",
		runs:  []use{{"range_borrows", "for i, u := range &users {"}, {"records", "for _, r := range &records {"}, {"map_loop_changes", "range"}, {"range_borrows_inline_window", "for _, v := range &xs[1:3] {"}, {"range_borrows_inline_window", "for i, v := range &w[1:] {"}, {"closures_write_elements_in_a_loop", "func() { xs[len(xs)-1] += v }()"}},
		fails: []string{"range_over_inline_window_changes_slice", "closures_replace_what_a_loop_walks", "slice_grown_in_loop", "owner_assigned_in_loop", "map_assigned_in_loop", "range_held_through_call", "range_map_held_through_call", "closure_grows_ranged_slice", "closure_that_captures_only_the_slice_grows_it_in_range_loop", "closure_that_captures_only_the_slice_replaces_it_in_range_loop", "range_lends_then_element_assigned", "range_map_lends_then_inserted", "range_lends_for_writing_then_read", "range_borrow_of_read_only_written"},
	},
	{
		section: containers, rule: "What a call returns and an `or` unwraps is held by the loop that ranges over it: `range &(f() or return)` lends each element of a value that no variable holds, and the loop frees the value when it is left. The elements are lent, and none is given away",
		runs:  []use{{"range_lends_what_or_gives", "range &(array(n) or return) {"}, {"range_lends_what_or_gives", "range &(slice(n) or { mk(1) }) {"}, {"range_lends_what_or_gives", "range &(shape(n).([]Buf) or { return -1 }) {"}},
		fails: []string{"range_lends_what_or_gives_misused"},
	},
	{
		section: containers, rule: "A loop that names the elements of a move type, or the keys or the values of a map, takes its operand over where `y := x` could: each turn gives one of them away, and what is left when the loop is left early is cleaned up there",
		runs:  []use{{"range_takes_over", "for i, f := range files {"}, {"range_takes_over", "for k := range m {"}, {"range_takes_over", "for _, f := range o or { return } {"}, {"range_takes_over", "for _, f := range found(false) or { return } {"}, {"range_takes_over_and_panics", "for k, f := range m {"}, {"go_range_takes_over", "for _, j := range jobs(8) {"}},
		fails: []string{"range_takes_over_and_is_used", "range_takes_over_and_borrow_does_not_fit", "range_cannot_take_over_a_part", "range_gives_an_owner_to_a_window", "range_copies_elements_of_unwrapped_call", "range_copies_move_type", "range_copies_move_type_assigned", "range_copies_map_keys", "range_copies_map_values"},
	},
	{
		section: containers, rule: "`*T` is a unique owning pointer: `v := *p` moves the value out of an owning local, and a pointee that is lent stays where it is",
		runs:  []use{{"cleanup_paths", "r := *h.inner"}, {"tree", "cur = new(Node{key: key, count: 1, left: none, right: none})"}, {"pointers", "new("}},
		fails: []string{"pointer_copied", "pointer_moved_then_used", "move_out_of_lent_pointee", "move_out_of_pointee_field", "pointee_borrowed_then_replaced", "pointer_without_value", "write_through_lent_pointer"},
	},

	// ---- Values, moves and frees.
	{
		section: values, rule: "A variable of a type with no zero value is given a value before it is used, on every path",
		runs:  []use{{"moves_followed", "var s Shape"}, {"cleanup_paths", "var r Res\n\tif first {"}, {"cleanup_type_without_zero_value", "var c Count\n\tif first {"}},
		fails: []string{"variable_used_before_value", "chan_used_before_it_is_made", "variable_without_value_on_one_path", "interface_variable_without_value", "struct_without_zero_value", "function_type_without_zero", "field_assigned_before_value", "pointer_without_value", "result_never_assigned", "result_without_value", "result_named_blank_without_value", "cleanup_type_used_before_it_has_value", "result_of_cleanup_type_never_assigned", "field_of_struct_holding_cleanup_type_assigned_before_value", "variable_of_cleanup_type_captured_before_value"},
	},
	{
		section: values, rule: "`clone` makes an owner of its own, for every type that can be copied",
		runs:  []use{{"clone", "copyOf := clone(list)"}, {"clone", "own := clone(w)"}},
		fails: []string{"clone_of_interface", "clone_of_nocopy", "clone_with_borrow", "clone_with_borrow_of_an_entry"},
	},
	{
		section: values, rule: "A type declared over a type with a cleanup method is refused: it would have none of its methods. Embedding keeps the cleanup method, and an alias is the same type (2026-12-18)",
		runs:  []use{{"cleanup_kept_by_embedding_and_alias", "l := open(\"log\")"}, {"cleanup_kept_by_embedding_and_alias", "var s Same = File{name: \"same\"}"}, {"cleanup_kept_by_embedding_and_alias", "sh := Shelf[int]{Box: Box[int]{v: 7}, label: \"ints\"}"}},
		fails: []string{"type_declared_over_cleanup_type", "type_declared_over_cleanup_type_of_other_package"},
	},
	{
		section: values, rule: "A cleanup method runs once for each value: it does not give its receiver a new value as a whole, nor lend it whole for writing, to a parameter, to a variable or to a method that may give it a new value, though it may change and lend the fields one by one, give it to a parameter that only reads, and lend a slice as a window, and no constant has a type with a cleanup method",
		runs:  []use{{"cleanup_method_changes_fields_of_receiver", "r.name += \"!\""}, {"cleanup_method_changes_fields_of_receiver", "var f Fd = std + 1"}, {"cleanup_method_changes_fields_of_receiver", "func Std() Fd { return std }"}, {"cleanup_method_lends_fields_of_receiver", "touch(&r.n)"}, {"cleanup_method_lends_fields_of_receiver", "show(r)"}, {"cleanup_method_lends_fields_of_receiver", "f(&b)"}, {"cleanup_method_calls_methods_that_keep_receiver", "r.Ping(3)"}, {"cleanup_method_calls_methods_that_keep_receiver", "o.Set(\"inner\")"}, {"cleanup_method_calls_methods_that_keep_receiver", "b.First(5)"}},
		fails: []string{"cleanup_method_gives_receiver_new_value", "cleanup_method_grows_slice_receiver", "cleanup_method_pops_from_slice_receiver", "cleanup_method_lends_receiver_whole", "cleanup_method_calls_method_that_renews_receiver", "constant_of_cleanup_type"},
	},
	{
		section: values, rule: "An owner is freed where it dies: locals in the reverse order of their declaration, a value that moved by its new owner, and a cleanup method before the fields",
		runs:     []use{{"resources", "func (c inout Conn) cleanup() {"}, {"resources", "if keep {\n\t\tpool.Put(c)\n\t}"}, {"cleanup_order", "func (f inout File) cleanup() {"}, {"cleanup_paths", "if give {\n\t\tsink(r)\n\t}"}, {"frees", "grid = grid[:2]"}, {"slice_cut_through_pointer", "*p = (*p)[:1]"}, {"cleanup_of_number_and_string_types", "fd = Fd(4)"}, {"cleanup_of_number_and_string_types", "println(width(c), width(d), width(Name(s)))"}, {"half_built_literal_cleanup", "s := []Res{Res{\"s0\"}, open(name) or { println(\"  left\"); return }, Res{\"s2\"}}"}},
		onlyRuns: "the frees are the compiler's own, and the address sanitizer with its leak checker judges them on every run case",
	},
	{
		section: values, rule: "A type with a cleanup method and its underlying type are told apart: a value goes from one to the other only where a conversion is written, and a place of the one is never lent as the other, with a conversion or without; nor as another type of the same form with a name of its own. A value that a conversion makes into the type is cleaned up as one, also as a temporary",
		runs:  []use{{"cleanup_type_converted_where_written", "show([]int(g))"}, {"cleanup_type_converted_where_written", "plain[0] = []int(h)"}, {"conversion_of_copy_to_cleanup_type", "println(look(H(raw)))"}, {"conversion_of_copy_to_cleanup_type", "hs := []H{H(raw), H(mk())}"}, {"conversion_of_copy_to_cleanup_type", "set(&H(mk()))"}, {"cleanup_of_number_and_string_types", "b := Name(s)"}, {"conversion_temporary_of_cleanup_type", "println(rw(Row(mk(3))))"}, {"conversion_temporary_of_cleanup_type", "println(give(Gen(one)))"}},
		fails: []string{"cleanup_type_passed_as_underlying_type", "cleanup_type_returned_as_underlying_type", "cleanup_type_stored_as_underlying_type", "cleanup_place_lent_as_underlying_type", "place_lent_as_cleanup_type", "cleanup_place_lent_as_underlying_type_by_conversion", "place_lent_as_cleanup_type_by_conversion", "cleanup_place_borrowed_as_underlying_type_by_conversion", "cleanup_receiver_lent_as_underlying_type_by_conversion", "value_wrapped_into_optional_of_cleanup_type", "cleanup_place_lent_under_other_name"},
	},
	{
		section: values, rule: "A function value goes into a type with a cleanup method or out of it only where a conversion is written, also where its own type could stand for the other, one optional deep as well; a place of the one is not lent as the other, also to a parameter that only calls it; a value that an expression made is lent converted into such a type, and not converted out of one",
		runs:  []use{{"function_value_converted_into_cleanup_type", "g := Gen(f)"}, {"function_value_converted_into_cleanup_type", "e := Editor(w)"}, {"function_value_converted_into_cleanup_type", "var b Editor? = Editor?(a)"}, {"function_value_converted_into_cleanup_type", "lent := (mutating func() int)(made)"}, {"function_place_converted_and_called", "println(take((func() int)(c)))"}, {"optional_function_conversions_passed_and_stored", "var y CG[int]? = (CG[int])?(x)"}, {"conversion_between_optionals_relabels", "println(take(Closer?(w)))"}, {"conversion_between_optionals_relabels", "println(look(Closer?(made())))"}, {"conversion_between_optionals_relabels", "_ = Closer?(made())"}, {"conversion_between_optionals_relabels", "println(plain((func() int)?(cl)))"}, {"conversion_between_optionals_relabels", "cc := closing[Closer](w3)"}, {"converted_temporary_lent_as_what_it_becomes", "setc(&Ck?(made()))"}, {"converted_temporary_lent_as_what_it_becomes", "set(&lent)"}, {"converted_temporary_lent_as_what_it_becomes", "setc(&mkBox().f)"}, {"converted_temporary_lent_as_what_it_becomes", "fill(&Guard(mkInts()))"}, {"converted_temporary_lent_as_what_it_becomes", "Guard(mkInts()).grow()"}, {"converted_temporary_lent_as_what_it_becomes", "setc(&Ck?((func() int)?(mk())))"}, {"converted_temporary_lent_as_what_it_becomes", "found := Ck?(held or { none })"}},
		fails: []string{"function_value_into_cleanup_type_without_conversion", "function_value_widened_into_cleanup_type", "optional_function_into_optional_cleanup_type", "function_lent_to_be_called_as_cleanup_type", "cleanup_function_lent_to_be_called_as_plain_type", "cleanup_function_passed_to_function_parameter", "holders_of_functions_into_cleanup_type", "optional_function_into_optional_of_generic_cleanup_type", "optional_of_cleanup_function_type_without_conversion", "optional_place_lent_across_cleanup_by_conversion", "generic_place_lent_as_cleanup_type_by_conversion", "temporary_converted_out_of_cleanup_type_lent"},
	},
	{
		section: values, rule: "A value of a type with a cleanup method is not duplicated: `min` and `max` do not yield one of their arguments, part of a string of such a type is taken from the string it holds, and a loop does not make them by counting",
		runs:  []use{{"cleanup_type_without_zero_value", "println(max(string(x), string(y)), min(int(p), 3))"}, {"cleanup_type_without_zero_value", "part := string(x)[1:]"}, {"cleanup_type_without_zero_value", "for i := range int(p) / 5 {"}},
		fails: []string{"min_of_cleanup_type", "max_of_string_type_with_cleanup", "part_of_string_type_with_cleanup", "range_over_number_of_cleanup_type", "max_and_min_of_one_value_of_cleanup_type"},
	},
	{
		section: values, rule: "A method that changes its receiver is not called on a conversion that copies the value of a variable, or of a part of one: the change would be made to the copy; a value that a call makes may be changed",
		runs:  []use{{"values_of_conversions", "kelvin(reading()).warm()"}, {"values_of_conversions", "v := kelvin(c)\n\tv.warm()"}},
		fails: []string{"method_changes_receiver_that_is_conversion_of_variable", "method_changes_receiver_that_is_conversion_of_field", "method_changes_receiver_that_is_conversion_of_string", "method_changes_part_of_conversion_that_copies", "method_changes_receiver_that_is_conversion_of_byte_slice", "method_changes_receiver_that_is_conversion_to_interface"},
	},
	{
		section: values, rule: "`&` before a conversion that copies the value of a variable, or of a part of one, is an error; a value that a call or a literal makes stays lendable, and a conversion of a move type is the place itself",
		runs:  []use{{"borrow_of_converted_value_that_no_variable_holds", "warm(&float64(boiling()))"}, {"borrow_of_converted_value_that_no_variable_holds", "bump(&Pt(Point{x: 3, y: 4}))"}, {"borrow_of_converted_value_that_no_variable_holds", "grow(&[]int(r))"}},
		fails: []string{"borrow_of_conversion_that_copies_variable", "borrow_of_conversion_that_copies_element", "borrow_of_conversion_between_kinds", "borrow_kept_of_conversion_that_copies", "borrow_of_conversion_of_conversion_that_copies", "conversion_to_interface_lent_copies_variable", "conversion_to_optional_lent_copies_variable", "part_of_conversion_that_copies_lent"},
	},
	{
		section: values, rule: "An `or` without an `&` copies a value of a copy type out of the variable, the part of one or the entry that holds it: neither `&` nor a method that changes its receiver is given that copy or a part of it. Where the block of the `or` gives a value, it does so under an `&` as well. A borrow, as `v := &o or { return }`, changes the value where it is, and what a call returned may be changed",
		runs:  []use{{"what_or_finds_changed_where_it_is", "v := &o or { return }\n\tinc(&v.x)"}, {"what_or_finds_changed_where_it_is", "(fetch(3) or { return }).Move()"}, {"what_or_finds_changed_where_it_is", "(at(&ps, 0) or { return }).Move()"}, {"what_or_finds_leads_on", "(raw or { return }).Move()"}},
		fails: []string{"borrow_of_part_of_what_or_copied", "method_changes_what_or_copied", "what_or_found_in_converted_optional_changed", "what_or_finds_copied_on_the_way"},
	},
	{
		section: values, rule: "On the way to the place that `&` lends, an `or` whose block leaves unwraps what it finds where it is, as `v := &o or { return }` does: the part that is lent is the one the variable, the element or the entry holds. The whole of it is lent with the part, for as long as the part is, and for writing only where the variable is",
		runs:  []use{{"what_or_finds_lent_in_place", "inc(&(o or { return }).x)"}, {"what_or_finds_lent_in_place_moved", "push(&(o or { return }).xs, 5)"}, {"what_or_finds_lent_in_place_cleaned", "add(&(o or { return }).sizes, 1)"}, {"what_or_finds_leads_on", "inc(&(links[\"a\"] or { return }).to.x)"}, {"what_or_finds_leads_on", "inc(&(all[same(c).names[0]] or { return }).n)"}},
		fails: []string{"what_or_finds_lent_twice", "what_or_finds_lent_read_only"},
	},
	{
		section: values, rule: "What an `or` finds in a variable stays there where it is only read: a field, an element, a method that reads. What is given away, and what a method changes, is taken out of the variable, which has no value afterwards. A part of what is found is not assigned",
		runs:  []use{{"or_only_read_keeps_the_variable", "println((o or { return }).name, (o or { return }).Size(), len((o or { return }).xs))"}, {"or_only_read_keeps_the_variable", "for _, x := range &(o or { return }) {"}, {"or_changed_value_is_taken_out", "(o or { return }).Grow()"}, {"or_changed_value_is_taken_out", "println((o or { return }).bump())"}, {"or_started_with_what_is_taken_out", "go (b or { return }).pages.Grow()"}, {"or_error_that_is_moved", "eat((o or { return }) or e {"}},
		fails: []string{"or_value_used_after_it_was_taken_out", "or_value_of_a_local_assigned", "or_kept_method_of_a_part"},
	},
	{
		section: values, rule: "What an `or` takes out of a variable is gone when the statement ends, so nothing is assigned in it, and no builtin writes into it. It is taken out where the block gives a value to use instead, and where the error of the result is moved. A method may be called on it, `delete` may yield an entry of it, and what a call returned may be written into",
		runs:  []use{{"or_value_taken_out_stays_usable", "println((b or { page(3) }).Close())"}, {"or_value_taken_out_stays_usable", "e := delete((c or { page(5) }).seen, \"a\") or { 0 }"}, {"or_value_taken_out_stays_usable", "(find(6) or { return }).rows[0] = 7"}},
		fails: []string{"or_value_taken_out_is_written", "assign_behind_or"},
	},
	{
		section: values, rule: "No function is lent a part of what an `or` took out of a variable for writing, and nothing is written into what a call lends of it. The write is accepted where it may be seen: the call lends of a type that holds a raw pointer, a shared value or anything else that leads out of the value",
		runs:  []use{{"or_value_taken_out_reached_by_calls", "whole(&(a or { return }))"}, {"or_value_taken_out_reached_by_calls", "(h or { return }).number() = 5"}, {"or_value_taken_out_reached_by_calls", "(k or { return }).count()++"}},
		fails: []string{"or_value_taken_out_is_lent", "or_copied_value_taken_out_with_its_error", "or_value_taken_out_through_a_call"},
	},
	{
		section: values, rule: "What a type assertion finds as an interface type, under an `&`, only lends what the value holds, also where another assertion asks it on the same way: that one's slice or function value is not lent as a variable, given a new value or asked for a method that grows",
		runs:  []use{{"what_or_finds_lent_in_place", "inc(&((h.shape.(Shape) or { return }).(Point) or { return }).x)"}},
		fails: []string{"what_or_finds_asked_again"},
	},
	{
		section: unwraps, rule: "An `or` whose block leaves, and whose value is only read, looks at the value where it is, where the value could not be taken out of its place: a field, an element, a call of a method and an argument in the default mode need no `&`. What it finds is only read, and is borrowed while it is",
		runs: []use{
			{"what_or_finds_read_in_place", "println((c.base or { return -1 }).name"}, {"what_or_finds_read_in_place", "range (c.base or { return -1 }).xs {"},
			{"what_or_finds_read_in_place", "println(look(c.base or { return -1 })"}, {"what_or_finds_read_in_place", "(c.apply or { return -6 })(1)"},
			{"what_or_finds_read_in_place", "(c.held.(Leaf) or { return -4 }).name"}, {"what_or_finds_read_in_place", "return (t.left or { return none }).Find(key)"},
			{"what_or_finds_read_in_place", "len(m[\"a\"] or { return -1 })"},
		},
		fails: []string{"what_or_finds_only_read", "what_or_finds_changed_meanwhile", "what_or_finds_taken_out", "or_read_in_place_helps", "mutating_func_called_through_window"},
	},
	{
		section: values, rule: "A place seen through a conversion between two names for one type is that place: what is read only stays read only, and what cannot be moved out stays where it is. Without the conversion a place of the one type is not lent as the other, and the message offers it where the value is of a move type",
		runs:  []use{{"converted_places", "bump(&Ref(h.ref).v)"}, {"converted_places", "fill(&Pair(h.pair)[1])"}, {"converted_places", "drop(&Maybe(h.some))"}, {"converted_places", "more := append(Names(names), \"c\")"}},
		fails: []string{"converted_place_lent_for_writing", "converted_place_moved", "function_value_under_conversion_called", "place_lent_under_other_name", "place_under_another_name_in_a_declaration"},
	},
	{
		section: values, rule: "A local variable that stands for the place it borrows a slice from is that place under a conversion as well: what may grow the slice, cut it short or give the place another one is lent it as the variable it is. A conversion around a window shows a window",
		runs: []use{
			{"renamed_borrow_lent_as_place", "more(&Nums(w))"},
			{"renamed_borrow_lent_as_place", "Nums(w).Push(4)"},
			{"renamed_borrow_lent_as_place", "through(&Nums(o))"},
			{"renamed_borrow_lent_as_place", "last := pop(&Nums(at)) or { continue }"},
			{"renamed_borrow_lent_as_place", "swap(&Nums(a), &b)"},
			{"renamed_borrow_lent_as_place", "double(&Nums(w))\n\tw = &back"},
			{"renamed_borrow_lent_as_place", "add(&Heap[T](p), v)"},
		},
		fails: []string{"renamed_window_lent_whole"},
	},
	{
		section: values, rule: "A value is out of the place it is freed from before its cleanup method runs: the method cannot come to it by the name of a package variable",
		runs:     []use{{"cleanup_reads_what_it_was_freed_from", "delete(kept.byID, 2)"}, {"cleanup_reads_what_it_was_freed_from", "kept.byID[1] = Res{id: 1, buf: []int{11, 11}}"}, {"cleanup_reads_what_it_was_freed_from", "clear(kept.byID)"}, {"cleanup_reads_what_it_was_freed_from", "kept.all = kept.all[:3]"}, {"cleanup_reads_what_it_was_freed_from", "kept.all = kept.all[:0]"}},
		onlyRuns: "the order is the compiler's own: the address sanitizer judges it, and the case prints what the method finds",
	},
	{
		section: values, rule: "The order in which package variables are initialized follows cleanup methods: what a cleanup method reads has its value before a declaration in which a value of its type may die",
		runs:  []use{{"initialization_follows_cleanup_methods", "var first = mk()"}, {"initialization_follows_cleanup_methods_of_values", "var first = mk()"}},
		fails: []string{"initialization_cycle_through_cleanup_method"},
	},

	// ---- Function values, defer and package variables.
	{
		section: functions, rule: "A function literal that is called where it is written, held in a local that is only called, lent, or called on by a method with a receiver in the default mode, or passed to a default parameter borrows what it uses; in any other position it escapes and owns it",
		runs:  []use{{"literal_in_variable_calls_methods_of_its_type", "println(long.Total(), long.With(b), long.Total())"}, {"literal_in_variable_calls_methods_of_its_type", "println(walk.Total(), walk.With(b))"}, {"callbacks", "sort(&players, func(a Player, b Player) bool {\n\t\tcalls++"}, {"callbacks", "return func() int {\n\t\tn += step\n\t\treturn n\n\t}"}, {"tree", "walk(t.root, func(key int, count int) { keys = append(keys, key) })"}, {"closures_borrow", "add := func(n int) { total += n }"}},
		fails: []string{"literal_captures_lent_parameter", "literal_held_then_stored", "literal_in_variable_changed_between_method_calls", "literal_in_literal_escapes", "literal_moves_captured", "literal_captures_borrow", "literal_captures_window", "closure_variable_given_other_function"},
	},
	{
		section: functions, rule: "A literal that escapes holds copies of the variables of copy types it uses: once one changes its copy the variable is not used again, and once one reads its copy the variable is not assigned again",
		runs:  []use{{"literal_changes_its_copy", "return func() int {\n\t\tt := n\n\t\tt++\n\t\treturn t\n\t}"}, {"literal_copies_of_variables", "return func() int {\n\t\tn++\n\t\treturn n\n\t}"}, {"literal_copies_of_variables", "fs = append(fs, func() int { return i })"}, {"literal_copies_of_variables", "b := func() int { return limit * 2 }"}, {"literal_copies_of_variables", "add := func(n int) { total += n }"}, {"literal_copies_of_variables", "return f, p.y"}, {"literal_copy_then_value_moved", "keep(r)\n\tprintln(gs[0]())"}, {"literal_copy_then_value_moved", "sizes := []func() int{w.size}"}, {"literal_copy_of_a_part_nobody_changes", "r.alt.bump()"}, {"literal_copy_then_deferred_literal_takes_over", "defer func() { keep(s) }()"}, {"literal_copy_then_deferred_literal_takes_over", "s.m = s.size()"}, {"literal_copy_then_deferred_function_value", "defer h()"}, {"literal_copy_then_deferred_function_value", "old := replace(&p.lines, []string{})"}},
		fails: []string{"literal_copy_changed_then_variable_read", "literal_copy_filled_outside", "literal_copy_changed_then_variable_assigned", "literal_copy_changed_then_second_literal", "literal_copy_changed_in_every_turn", "literal_copy_read_then_variable_assigned", "literal_copy_read_then_changed_by_second_literal", "literal_copy_read_then_value_moved_into_a_writer", "literal_copy_read_then_part_moved_into_a_writer", "literal_copy_read_then_changed_by_called_literal", "literal_copy_read_then_variable_lent_for_writing", "literal_copy_made_inside_called_literal", "literal_copy_of_loop_variable_then_assigned_in_body", "literal_copy_changed_then_read_by_deferred_call", "literal_copy_changed_in_loop_read_by_post_statement", "literal_copy_changed_then_literals_swapped", "literal_in_once_literal_changes_copy", "literal_copy_and_deferred_literal_that_takes_over", "literal_copy_and_deferred_literals_that_share_a_variable"},
	},
	{
		section: functions, rule: "A literal that escapes takes a variable of a move type over, and so do a goroutine and a method value that changes its receiver. The variable is not given another value afterwards, which the literal would see in Go. A name of its own for the first value, or a literal that is made after the last change, says what is meant",
		runs:  []use{{"taken_over_and_given_another_value", "go handle(p)\n\tp = mk(2)"}, {"taken_over_and_given_another_value", "go p.done()\n\tp = mk(2)"}, {"taken_over_and_given_another_value", "mine := p"}, {"taken_over_and_given_another_value", "run(func() { println(p.done()) })\n\tp = mk(2)"}, {"taken_over_and_given_another_value", "p.name = \"q\""}, {"taken_over_in_a_turn_of_a_loop", "for p := page(5); i < 4; p = page(i) {"}, {"taken_over_in_a_turn_of_a_loop", "p = new(page(40))"}, {"taken_over_in_a_turn_of_a_loop", "g = page(60)"}, {"literal_gives_away_before_another_value", "run(func() { f.Close() })\n\tf = open(\"b\")"}, {"literal_gives_away_before_another_value", "p.b = open(\"k\")"}, {"literal_gives_away_before_another_value", "g := f.Close\n\tf = open(\"o\")"}},
		fails: []string{"literal_took_variable_that_gets_another_value", "held_literal_took_variable_that_gets_another_value", "goroutine_took_variable_that_gets_another_value"},
	},
	{
		section: functions, rule: "A use of the variable counts when it is made through something that was given the variable before the literal was made, a borrow, a window, a function value or a deferred call; a named result is read where the function returns",
		runs:  []use{{"literals_that_behave_as_in_go", "show := func() { println(\"still\", n) }"}, {"literals_that_behave_as_in_go", "defer println(\"left with\", n)"}, {"literal_in_deferred_literal_runs_last", "once(func() { n++ })\n\t}()\n\tn = 5"}},
		fails: []string{"literal_copy_read_through_earlier_borrow", "literal_copy_read_through_earlier_window", "literal_copy_read_by_earlier_function_value", "literal_copy_read_by_earlier_deferred_call", "literal_copy_changed_by_earlier_deferred_literal", "literal_copy_changed_by_earlier_deferred_call", "literal_copy_of_named_result_returned", "literal_in_deferred_literal_changes_copy", "literal_copy_made_late_read_through_earlier_borrow"},
	},
	{
		section: functions, rule: "A function literal that is held as a value may run again with the same variables: a literal made inside it that changes a copy of one is made several times, and what a later run assigns comes after the copies of an earlier run",
		runs:  []use{{"literals_that_behave_as_in_go", "return func() int { return base + add }"}, {"literals_that_behave_as_in_go", "squares = append(squares, func() int { return i * i })"}, {"literals_that_behave_as_in_go", "func() {\n\t\tfs = append(fs, func() int {"}},
		fails: []string{"literal_in_literal_changes_copy_on_every_run", "literal_in_borrowing_literal_changes_copy_on_every_call", "literal_in_lent_literal_changes_copy_on_every_call", "literal_copy_made_before_later_run_assigns"},
	},
	{
		section: functions, rule: "A literal that escapes and uses a part of a value with a cleanup method takes the whole value, which is cleaned up with the literal",
		runs:  []use{{"closure_takes_the_whole", "println(size(a.lines), a.seen[\"x\"] or { 0 }, a.n)"}, {"closure_takes_the_whole", "call(func() { println(b.lines[1]) })"}, {"literal_takes_cleanup_value_whole", "return func() int { return f.fd }"}, {"literal_takes_cleanup_value_whole", "part := keep(func() int { return c.file.fd })\n\tprintln(c.name, part())"}, {"literal_takes_cleanup_value_whole", "h := func() int { return e.file.fd }\n\tprintln(h(), e.file.Read())"}, {"literal_takes_cleanup_value_whole", "n := name(d)\n\tprintln(n(), d.file.fd)"}, {"literal_takes_embedded_value_whole", "return func() int { return c.fd }"}, {"promoted_method_in_a_literal", "return func() int { return c.read() }"}, {"promoted_method_in_a_literal", "once(func() { currentServerSettings.primaryConnection.add(\"w\") })"}, {"literal_takes_embedded_value_whole", "println(o.name)"}},
		fails: []string{"literal_takes_cleanup_value_then_part_read", "literal_takes_cleanup_field_then_part_read", "literal_uses_part_of_cleanup_parameter", "literal_uses_part_of_inout_cleanup_parameter", "literal_in_lent_literal_uses_part_of_cleanup_value", "two_literals_use_part_of_cleanup_value", "literal_in_loop_uses_part_of_cleanup_value", "closure_takes_the_whole", "closure_took_the_whole", "literal_uses_part_of_embedded_cleanup_value", "part_of_embedded_value_read_after_literal_took_it", "literal_captures_part_of_borrow"},
	},
	{
		section: functions, rule: "A literal that escapes does not copy what an `inout` parameter or receiver stands for: the variable is the caller's, and Go's literal shares it",
		runs:  []use{{"kept_copies_that_behave_as_in_go", "mine := n\n\treturn func() int { mine++; return mine }"}, {"kept_copies_that_behave_as_in_go", "return func() int { n++; return n }"}},
		fails: []string{"literal_copies_inout_parameter", "literal_reads_copy_of_inout_parameter", "literal_copies_field_of_inout_receiver", "literal_reads_copy_of_field_of_inout_receiver", "literal_in_called_literal_copies_inout_parameter", "literal_copies_inout_parameter_of_literal", "method_value_kept_of_inout_receiver"},
	},
	{
		section: functions, rule: "A method value that is kept, of a method with an `inout` receiver of a copy type, is a literal that changes its copy of the receiver; through a borrow it is an error where it is made",
		runs:  []use{{"kept_copies_that_behave_as_in_go", "f := keep(c.Inc)"}, {"kept_copies_that_behave_as_in_go", "get := keep2(d.Get)\n\td.Inc()"}, {"kept_copies_that_behave_as_in_go", "inc := e.Inc\n\tinc()"}, {"kept_copies_that_behave_as_in_go", "gs = append(gs, c.Get)\n\t\tc.Inc()"}, {"kept_copies_that_behave_as_in_go", "more := u.Inc\n\tmore()"}},
		fails: []string{"method_value_kept_then_receiver_read", "method_value_kept_then_receiver_assigned", "method_value_kept_twice", "method_value_kept_in_loop", "method_value_kept_of_element_then_read", "method_value_kept_then_literal_reads_receiver", "method_value_kept_through_borrow", "method_value_kept_through_range_borrow"},
	},
	{
		section: functions, rule: "A borrow that a function literal uses is not given another place while the literal is still used: the literal would go on with the first place, where Go's literal sees the variable",
		runs:  []use{{"owning_borrows_changed_in_place", "read := func() int { return u.n }\n\tprintln(read())\n\tu = &c"}, {"owning_borrows_changed_in_place", "row = &grid[1]\n\tfill(&row, 4)\n\tcount := func() int { return len(row) }"}, {"owning_borrows_changed_in_place", "total += size()\n\t\teach = &grid[0]"}},
		fails: []string{"borrow_given_place_while_literal_uses_it", "borrow_given_place_while_deferred_literal_uses_it", "borrow_given_place_in_loop_while_literal_uses_it", "owning_borrow_given_place_while_literal_uses_it", "owning_borrow_given_place_by_redeclaration_while_literal_uses_it", "row_rebound_while_captured"},
	},
	{
		section: values, rule: "A place on the left of an assignment to several places is not found through a slice, a map, a pointer or a borrow that an earlier place of the statement assigns",
		runs:  []use{{"several_places_assigned_at_once", "i, a[i] = 2, 7"}, {"several_places_assigned_at_once", "p, p.n = q, 9"}, {"several_places_assigned_at_once", "arr, arr[0] = [2]int{3, 4}, 9"}, {"several_places_assigned_at_once", "u, u.n = q, 4"}, {"several_places_beside_borrows", "u.n, b.items[0] = 4, 5"}, {"several_places_beside_borrows", "*p, p.n = Box{items: []int{7}}, 5"}, {"several_places_beside_borrows", "count, w.items[0] = count+1, 8"}},
		fails: []string{"later_place_reached_through_place_of_borrow", "later_place_reached_through_field_of_borrowed_struct", "later_place_reached_through_borrow_given_another_place", "later_place_reached_through_pointer_whose_value_is_assigned", "later_place_reached_through_borrow_of_assigned_place", "element_assigned_through_slice_assigned_by_same_statement", "owning_borrow_given_place_and_written_through_by_same_statement", "borrow_given_place_and_written_through_by_same_statement", "map_entry_assigned_through_map_assigned_by_same_statement", "field_assigned_through_pointer_assigned_by_same_statement", "element_assigned_through_element_assigned_by_same_statement"},
	},
	{
		section: functions, rule: "What a borrowing function value captured is lent to it while it is live, and a call through it writes what it writes",
		runs:  []use{{"callbacks", "each(players, add)\n\tadd(0, players[0])"}, {"callbacks", "sort(&players, func(a Player, b Player) bool { return rank(a) > rank(b) })"}, {"function_value_called_in_literal_beside_borrow", "func() { twice(add) }()"}},
		fails: []string{"closure_grows_lent_slice", "closure_grows_beside_window", "closure_grows_ranged_slice", "closure_that_captures_only_the_slice_grows_it_in_range_loop", "closure_that_captures_only_the_slice_replaces_it_in_range_loop", "closure_lent_twice", "borrow_beside_writing_closure", "literal_captures_slice_and_its_writer", "literal_passes_on_writer_in_loop", "literal_captures_receiver_and_method_value", "literal_lends_two_writers", "deferred_call_beside_writing_literal", "window_rebound_while_captured", "window_rebound_while_captured_for_writing", "borrow_beside_function_value_called_in_literal", "function_value_replaced_in_literal_while_another_calls_it"},
	},
	{
		section: functions, rule: "An argument for an optional parameter in the default mode is lent, as it is for a parameter of its own type: the function sees it inside an optional that borrows it. One that such an optional cannot borrow is moved",
		runs:  []use{{"optional_argument_stays_with_the_caller", "println(both(xs, xs), both(xs[:1], xs[1:]), len(xs))"}, {"optional_argument_stays_with_the_caller", "total(rows[i], i)"}, {"optional_argument_of_an_instance_is_read", "two(h.f, h.f)"}},
		fails: []string{"optional_argument_lent_beside_a_write", "optional_argument_kept", "optional_argument_taken_over", "optional_argument_not_lent", "move_wrapped_argument"},
	},
	{
		section: functions, rule: "An optional function parameter in the default mode is lent to be called, as a function parameter is",
		runs:  []use{{"optional_callback_changes_the_caller", "walk(t, func(v int) { sum += v })"}, {"optional_callback_changes_the_caller", "next(tick, tick())"}, {"optional_callback", "if g := &visit {"}, {"optional_callback", "g := &visit or {"}, {"optional_callback", "walk(t, h.loud)"}, {"optional_callback", "walk(t, stored)"}},
		fails: []string{"optional_callback_borrow_given_another_place", "optional_callback_lent_twice_to_one_call", "optional_callback_through_read_only_place", "optional_callback_kept", "optional_callback_under_conversion", "optional_callback_lent_beside_itself"},
	},
	{
		section: functions, rule: "A call through a `mutating func` needs exclusive access to the place that holds it, and so does lending it to a call",
		runs:  []use{{"callbacks", "b.handlers[i](text)"}, {"closures_places", "b.click(b.label)"}, {"method_calls_receiver_that_is_function", "func (h inout Handler) Serve(code int) {"}, {"mutating_function_values", "func (b inout Button) Press() int { return b.click() }"}, {"mutating_function_values", "println(drain(&next, 3))"}, {"converted_places", "Run(h.run)(2)"}},
		fails: []string{"function_value_in_read_only_field", "function_value_in_package_variable_called", "function_value_in_field_lent_to_be_called", "function_value_in_package_variable_lent", "receiver_that_is_function_called", "receiver_that_is_function_lent_to_be_called", "method_that_calls_receiver_through_read_only_interface", "mutating_function_in_table_called", "mutating_parameter_called_as_interface_value", "mutating_function_lent_twice_to_one_call", "mutating_parameter_lent_twice_to_one_call", "mutating_function_called_through_borrow", "mutating_function_through_borrow_lent_to_itself", "function_called_with_place_reached_by_several_ways", "function_value_under_conversion_called"},
	},
	{
		section: functions, rule: "A `func(...)` promises that a call changes nothing the function captured: it is called through every place that can be read, and one function may be lent twice to one call",
		runs:     []use{{"function_types_that_promise", "func (r Route) accepts(code int) bool { return r.check(code) }"}, {"function_types_that_promise", "println(table[0](4), table[1](4), table[2](4))"}, {"function_types_that_promise", "println(both(inc, inc, 1))"}, {"function_types_that_promise", "func (f HandlerFunc) Serve(code int) int { return f(code) }"}},
		onlyRuns: "the row allows; what must not get such a type is in the rows after it",
	},
	{
		section: functions, rule: "A function literal that assigns, lends for writing or calls what it captured, and a method value of an `inout` method, are of a `mutating func` type and are not stored where the type promises",
		runs:  []use{{"mutating_function_values", "each(xs, func(x int) { sum += x })"}, {"mutating_function_values", "inner := func() { hits++ }"}, {"mutating_function_values", "var add mutating func(int) = keep()"}},
		fails: []string{"mutating_literal_returned_as_promising", "mutating_literal_in_promising_field", "mutating_literal_that_lends_capture", "mutating_literal_that_calls_mutating_capture", "mutating_literal_that_calls_parameter_around_it", "mutating_literal_around_literal_in_promising_field", "mutating_method_value_as_promising", "mutating_literal_converted_to_promising_type", "mutating_literal_writes_through_second_place", "mutating_literal_writes_before_second_place", "mutating_literal_calls_function_in_slice", "mutating_variable_as_promising", "mutating_literal_in_optional_of_promising", "mutating_literal_in_field_of_declared_type", "escaping_literal_writes_package_variable_through_window"},
	},
	{
		section: functions, rule: "One optional deep a declared function type and the unnamed type it is declared as are assigned, passed and returned for each other, as at the top; two types with names of their own, a type with a cleanup method, a type parameter and a second optional stay apart (ruling of 2026-12-20)",
		runs:  []use{{"optional_of_declared_function_type_meets_unnamed", "var w (func() int)? = h"}, {"optional_of_declared_function_type_meets_unnamed", "var again Hook? = w"}, {"optional_of_declared_function_type_meets_unnamed", "var m (mutating func() int)? = s"}, {"optional_of_declared_function_type_meets_unnamed", "println(calls(c), calls(c))"}, {"optional_of_declared_function_type_meets_unnamed", "println(reads(f))"}, {"optional_of_declared_function_type_meets_unnamed", "return h"}, {"optional_of_declared_function_type_meets_unnamed", "println(use(x))"}, {"optional_of_declared_function_type_meets_unnamed", "b := back(w2)"}},
		fails: []string{"optional_of_two_declared_types_assigned", "optional_of_cleanup_function_type_without_conversion", "optional_of_type_parameter_under_other_name"},
	},
	{
		section: values, rule: "A conversion between optionals shows what they hold under another type, at any depth, and gives none for none; the step of a function is such a conversion too, which leaves a place where it is and lends it for writing under neither type; a type parameter takes the step only as the form its types are built as, and one whose set lists several types only from the type that each of them is under another name; one that would make a new value is refused (ruling of 2026-12-20)",
		runs:  []use{{"conversion_between_optionals_relabels", "b := Nums?(a)"}, {"conversion_between_optionals_relabels", "c := []int?(a2)"}, {"conversion_between_optionals_relabels", "grow(&Nums?(a3))"}, {"conversion_between_optionals_relabels", "println(Nums?(e) == none)"}, {"conversion_between_optionals_relabels", "gg := Gate??(hh)"}, {"conversion_between_optionals_relabels", "q := Pair?(p)"}, {"conversion_between_optionals_relabels", "return F?(x)"}, {"conversion_between_optionals_relabels", "if v := &Nums?(a5) {"}, {"conversion_between_optionals_relabels", "println(calls((mutating func() int)??(ww)))"}, {"conversion_between_optionals_relabels", "return apo((mutating func() int)?(h)) + apo((mutating func() int)?(h))"}, {"conversion_between_optionals_relabels", "n6 := apo((mutating func() int)?(h6))"}, {"conversion_between_optionals_relabels", "return apo((mutating func() int)?((func() int)?(h))) + apt((mutating func() int)((func() int)(g)))"}, {"conversion_between_optionals_relabels", "return F?((mutating func() int)?(g))"}, {"converted_temporary_lent_as_what_it_becomes", "return apo((mutating func() int)?((func() int)?(x)))"}},
		fails: []string{"conversion_between_optionals_makes_new_value", "optional_of_other_type_assigned", "conversion_of_type_parameter_takes_no_step", "conversion_of_type_parameter_set_takes_no_step", "optional_step_two_deep_lent_for_writing"},
	},
	{
		section: functions, rule: "A function that promises stands where a `mutating func` is asked for, never the other way round; in an interface value they are two types. A variable of the one type is lent with `&` as the other to a parameter that only calls it, an `inout` parameter of a function type without `var`, and so is one whose type takes a window where the caller's variable is asked for; it is not lent to a parameter that is declared `inout var`, to an `inout T` of a generic function, as an optional, or through a conversion. A function that promises only reads what it captured, so another argument of the call may read that too",
		runs:  []use{{"function_types_that_promise", "var next mutating func(int) int = double"}, {"mutating_function_values", "if _ := a.(func() int) {"}, {"function_types_that_promise", "if _ := a.(mutating func(int) int) {"}, {"function_of_narrower_type_lent_to_be_called", "println(twice(&f), named(&f))"}, {"function_of_narrower_type_lent_to_be_called", "println(twice(&b.f), twice(&b.fs[1]), named(&b.fs[0]))"}, {"function_of_narrower_type_lent_to_be_called", "println(through(&f), c.Call(&f), Plain{}.Call(&b.f))"}, {"function_of_narrower_type_lent_to_be_called", "defer twice(&f)"}, {"function_of_narrower_type_lent_to_be_called", "each(&w, &xs)"}, {"function_of_narrower_type_lent_to_be_called", "println(beside(&size, ks), pair(&size, &first), same(&first, ks))"}, {"optional_function_conversions_passed_and_stored", "println(apo((mutating func() int)?(f)))"}},
		fails: []string{"promising_variable_lent_as_mutating", "function_of_narrower_type_lent_as_variable", "promising_optional_lent_as_mutating", "promising_function_lent_through_conversion", "promising_variable_lent_to_inout_type_parameter", "mutating_function_lent_where_promise_asked", "slice_of_promising_functions_as_mutating", "function_types_with_names_of_their_own_one_step_apart", "mutating_place_lent_as_itself_where_promise_asked", "mutating_function_with_wider_parameter_where_promise_asked"},
	},
	{
		section: functions, rule: "The place of a function is lent with `&` under the other name of its form to a parameter that only calls it, where one of the two types has no name: a `mutating func() int` to `g inout Gen` and a `Gen` to `g inout mutating func() int`. Two types with a name, a type with a cleanup method, a parameter that is declared `inout var` and a function parameter in the default mode are not",
		runs:  []use{{"function_lent_to_be_called_under_other_name", "println(named(&u), on(&u), back(&u))"}, {"function_lent_to_be_called_under_other_name", "println(plain(&g), on(&g), back(&g), g())"}, {"function_lent_to_be_called_under_other_name", "println(named(&b.u), named(&b.us[0]), plain(&b.g), under(&b.u), under(&b.g))"}, {"function_lent_to_be_called_under_other_name", "defer named(&u)"}},
		fails: []string{"function_of_other_name_lent_as_variable", "function_of_two_named_types_lent_to_be_called", "function_with_cleanup_lent_under_other_name", "function_lent_to_be_called_assigned_with_caller_of_other_name", "function_lent_to_generic_assigned_with_caller_of_other_name", "function_parameter_in_default_mode_lent_to_be_called"},
	},
	{
		section: functions, rule: "A function type written as the type of a parameter in the default mode is a `mutating func`, with the word or without it; a variadic parameter and a `sink` parameter have the type that is written, and a function literal is not written with the word",
		runs:  []use{{"mutating_function_values", "eachMarked(xs, func(x int) { sum += x })"}, {"function_types_that_promise", "println(sum(double, square, inc))"}},
		fails: []string{"mutating_literal_for_variadic_parameter", "mutating_literal_for_sink_parameter", "mutating_word_on_function_literal", "mutating_word_called_as_parameter_name", "mutating_variable_of_wrong_signature", "mutating_function_in_variadic_parameter", "declared_mutating_function_in_variadic_parameter"},
	},
	{
		section: functions, rule: "A method value holds its receiver by the rules for function literals; a method with a `sink` receiver has none",
		runs:  []use{{"callbacks", "first := players[0].Describe"}, {"method_value_of_an_element", "say := names[len(names)-1].Say"}, {"method_value_of_an_element", "run(b.at(0).Grow)"}, {"method_values_held", "defer push(2)"}},
		fails: []string{"method_value_moves_receiver", "method_value_kept_of_an_embedded_field", "embedded_interface_method_value_kept", "embedded_interface_given_to_a_goroutine", "method_value_kept_of_a_hidden_embedded_field", "method_value_of_sink_method", "method_value_receiver_changed", "method_value_receiver_moved", "method_value_of_an_element_that_changes", "interface_method_value_holds_for_writing"},
	},
	{
		section: functions, rule: "A local that is declared with an interface type from `&place` is an interface value that is lent the place, as a parameter declared `inout` with an interface type is: its methods are called on the place, it is passed on, and it is never stored, returned, given another value or given another place; a window is not held that way",
		runs:  []use{{"local_lent_place_as_interface_value", "var a Setter = &sts[0]\n\ta.Set(5)\n\tuse(&a)"}, {"local_lent_place_as_interface_value", "var a Pusher = &rows[0]\n\ta.Push(4)\n\tfill(&a, 20)"}, {"local_lent_place_as_interface_value", "var a Setter = &sts[1]\n\tprintln(a.Get())"}, {"local_lent_place_as_interface_value", "println(a.Get(), sts[0].n)"}, {"local_lent_place_as_interface_value", "defer func() { show(a) }()"}, {"local_lent_copy_type_as_interface_value", "var a Getter = &pts[0]\n\tshow(a)"}, {"local_lent_copy_type_as_interface_value", "var c Getter = &n\n\tprintln(c.Get())\n\tn = 5"}, {"blank_takes_no_value", "var _ Getter = &sts[1]"}, {"local_lent_as_interface_from_unwrapping_form", "var a Setter = &m[k] or {\n\t\tprintln(\"no entry\", k)\n\t\treturn\n\t}\n\ta.Set(a.Get() + 1)"}, {"local_lent_as_interface_from_unwrapping_form", "var a Getter = &e.(St) or {"}, {"read_only_slice_lent_as_interface_local", "var first Lener = &rows[0]\n\tvar whole Pusher = &one\n\tshow(first)"}},
		fails: []string{"local_lent_as_interface_given_value", "local_lent_as_interface_given_other_place", "local_lent_as_interface_stored", "local_lent_as_interface_returned", "local_lent_as_interface_swapped", "place_changed_while_local_lent_as_interface_uses_it", "place_read_while_local_lent_as_interface_writes_it", "local_lent_as_interface_writes_place_lent_for_reading", "local_lent_as_interface_unwrapped_as_value", "local_lent_as_interface_captured_by_literal_that_escapes", "two_locals_lent_one_place_as_interface_values", "borrow_declared_as_optional_interface_type", "window_declared_as_interface_type", "place_changed_while_local_lent_copy_type_as_interface", "variable_assigned_while_local_lent_it_as_interface", "string_replaced_while_local_lent_it_as_interface", "owner_ends_while_deferred_call_has_local_lent_as_interface", "place_changed_while_local_lent_as_interface_from_unwrapping_form", "local_lent_read_only_slice_as_interface_grows_it", "local_lent_read_only_slice_as_interface_changes_element", "slice_grown_while_local_lent_element_of_window_as_interface", "borrow_declared_as_union_type", "local_lent_as_interface_replaced", "local_lent_as_interface_given_place_of_variable_named_other", "place_changed_in_loop_while_interface_local_is_used_next_turn"},
	},
	{
		section: functions, rule: "A deferred function literal uses a borrow of the function around it when it runs, as it uses a variable: the function goes on using the borrow, which borrows until the function returns and is not given another place; a window, and a literal that a variable holds, are held from where they are written; a slice parameter is a variable, and may be given another window before the literal runs",
		runs:  []use{{"deferred_call_makes_the_literal_that_it_is_lent", "defer twice(func() { f.Add(3) })"}, {"deferred_call_reaches_borrow_where_it_is", "defer fill(&row, 4)\n\trow = append(row, 2, 3, 4, 5, 6, 7, 8)"}, {"deferred_call_reaches_borrow_where_it_is", "defer g()\n\tp.n = 7"}, {"deferred_call_reaches_borrow_where_it_is", "defer fill(&row, 4)\n\trow = &other[0]"}, {"deferred_call_reaches_borrow_where_it_is", "w[1] = 9\n\tw[0] = 8"}, {"deferred_call_reaches_borrow_where_it_is", "println(\"  in between:\", len(w), all[2], w[0])"}, {"deferred_literal_names_borrow", "fill(&row, 3)"}, {"deferred_literal_names_borrow", "old := replace(&p.q, new(Q{r: 9}))"}, {"deferred_literal_names_borrow", "names = append(names, 2)"}, {"method_value_of_an_element_deferred", "defer show(func() int { return n })"}, {"deferred_literal_names_borrow", "defer func() { p.n = p.n * 2 }()"}, {"deferred_literal_names_borrow", "defer func(k int) { p.n += k }(i)"}, {"slice_parameter_cut_while_literal_reads_it", "xs = xs[1:]"}, {"slice_parameter_cut_while_literal_reads_it", "nodes, other = other, nodes"}},
		fails: []string{"place_changed_while_deferred_literal_names_borrow_of_it", "place_read_while_deferred_literal_writes_through_borrow_of_it", "place_changed_after_block_of_borrow_that_deferred_literal_names", "map_changed_while_deferred_literal_names_borrow_of_entry", "place_changed_while_deferred_call_given_borrow_uses_it", "place_changed_after_borrow_given_to_deferred_call_went_on", "place_changed_while_deferred_variable_with_literal_names_borrow", "borrow_given_place_while_deferred_variable_with_literal_names_it", "borrow_changed_before_variable_with_literal_is_deferred", "variable_changed_before_variable_with_literal_is_deferred", "slice_grown_while_deferred_literal_names_window_of_it", "slice_read_while_deferred_literal_writes_through_window_of_it", "window_of_inner_block_named_by_deferred_literal", "borrow_given_place_while_deferred_literal_uses_it", "borrow_of_inner_block_used_by_deferred_literal", "place_changed_before_panic_while_deferred_literal_names_borrow", "deferred_literal_changes_what_borrow_it_names_refers_to", "deferred_literal_names_borrow_of_loop_turn_on_one_path", "place_changed_while_deferred_literal_names_borrow_made_from_another", "place_changed_while_deferred_literal_uses_borrow_unwrapped_from_optional", "place_changed_while_deferred_function_value_calls_literal_that_uses_borrow", "deferred_variable_with_literal_writes_through_borrow_another_deferred_call_changes", "deferred_call_given_held_literal_among_other_values", "deferred_method_call_given_held_literal", "borrow_given_place_while_deferred_call_goes_through_held_literal", "borrow_given_another_place_before_held_literal_deferred_among_values"},
	},
	{
		section: functions, rule: "A deferred function literal that only reads may name a borrow which the turn of a loop declares, in every turn: it has the place that the borrow leads to, and that stays lent until the function returns. One that writes through such a borrow may not, nor one whose borrow leads to a value of the turn",
		runs:  []use{{"deferred_literals_name_borrows_of_a_turn", "item := &items[i]\n\t\tdefer func() { println(\"name\", item.name, len(item.parts)) }()"}, {"deferred_literals_name_borrows_of_a_turn", "item = &other\n\t\t}\n\t\tdefer func()"}, {"deferred_literals_name_borrows_of_a_turn", "defer func() { row.print() }()"}, {"deferred_literals_name_borrows_of_a_turn", "item := &m[keys[i]] or { continue }"}, {"deferred_literals_name_borrows_of_a_turn_in_panics", "if i == at {\n\t\t\tpanic(\"now\")"}, {"deferred_literals_name_borrows_of_a_turn_in_panics", "own := File{name: \"own\", size: []int{i}}"}},
		fails: []string{"deferred_literal_names_borrow_of_loop_turn", "deferred_literal_names_borrow_of_loop_turn_on_one_path", "deferred_literal_reads_what_a_turn_writes"},
	},
	{
		section: functions, rule: "A deferred call that is given a method value finds the receiver as it was, where the method only reads it: nothing changes, moves or ends the receiver before the function returns. Where the method changes it, the call finds the variable as it is then",
		runs:  []use{{"method_value_of_an_element_deferred", "m := cs[1].inc\n\tdefer drive(m)\n\tm()"}, {"method_value_of_an_element_deferred", "m := p.inc\n\tdefer drive(m)\n\tm()"}, {"method_value_given_to_a_deferred_call", "c.n = 2\n\tshow := c.show\n\tdefer run(show, \"held\")"}, {"method_value_given_to_a_deferred_call", "show := then.show\n\tdefer run(show, \"then\")\n\tc.n = 5"}, {"method_value_given_to_a_deferred_call", "defer drive(bump)\n\tbump()\n\tc.n = 10"}, {"deferred_method_values_in_a_loop", "defer run(names[i].Say)"}, {"deferred_method_values_in_a_loop", "defer run(first.Say)\n\t\tfirst = &names[i]"}, {"deferred_method_values_in_a_loop", "defer run(third)"}},
		fails: []string{"method_value_given_to_a_deferred_call", "deferred_method_value_of_a_turn", "deferred_call_that_is_lent_a_value_twice"},
	},
	{
		section: functions, rule: "The function value that a deferred call goes through is lent to the call where its variable owns it, and nothing else calls the variable until the function returns. A variable that was only lent the function value has the same one for as long as it lives, and there the calls after the statement and the deferred one take turns",
		runs:  []use{{"deferred_call_of_a_lent_function", "defer h()"}, {"deferred_call_of_a_lent_function", "defer once(\"returned, deferred\", k)"}, {"panic_deferred_call_of_a_lent_function", "println(xs[h()])"}},
		fails: []string{"function_variable_called_while_deferred_call_holds_it"},
	},
	{
		section: functions, rule: "A deferred call holds what it was given until it runs, and deferred calls run last in, first out, each to its end before the next one begins, before the frees",
		runs:  []use{{"deferred_literal_beside_a_view_that_goes_on", "defer func() { show(last) }()"}, {"deferred_call_reads_one_view_of_a_list", "defer func() { println(cur.Text()) }()\n\trows[1] = Row{key: d, n: 3}"}, {"deferred_call_beside_cursor_that_goes_on", "cur = &cur.kids[0]\n\t\tit = &cur.it\n\t} else {\n\t\tdefer grow(&cur.it)"}, {"resources", "defer shut(c)"}, {"resources", "defer a.Send(\"goodbye\")"}, {"defer_forms", "defer f.Note(\"late\")"}, {"deferred_call_owns_temporary", "defer grow(&mk(8))"}, {"deferred_method_values_in_a_loop", "defer run(Loud{text: \"last\"}.Say)"}, {"deferred_calls_each_run_to_their_end", "defer func() { p.n++ }()"}, {"deferred_calls_each_run_to_their_end", "defer bump(&p.n)"}, {"deferred_calls_each_run_to_their_end", "defer set(&w, 4)"}, {"deferred_calls_each_run_to_their_end", "defer func() { println(\"read first\", p.n) }()"}, {"deferred_calls_on_some_ways", "defer keep(Loud{name: \"given\"})"}, {"deferred_calls_on_some_ways", "defer say(10 + i)"}, {"deferred_calls_that_panic_on_some_ways", "defer fail(4)"}, {"deferred_call_of_a_turn", "defer func(f sink File) { f.Flush() }(f)"}, {"deferred_call_of_a_turn", "defer clone(b).Count()"}, {"deferred_call_beside_cursor_that_goes_on", "defer grow(&cur.it)\n\tcur = &cur.kids[0]"}},
		fails: []string{"deferred_literal_beside_a_view_that_a_call_undoes", "window_read_by_function_lent_to_deferred_call", "deferred_argument_changed", "deferred_calls_conflict", "deferred_call_uses_interface_value_of_loop_turn", "rangefunc_deferred_copy_of_a_view_of_the_turn", "rangefunc_map_handle_ends_with_the_turn", "borrow_given_another_place_after_conflicting_deferred_calls", "deferred_calls_conflict_before_cursor_moves", "moved_while_deferred_call_needs_it", "deferred_closure_uses_turn_variable", "deferred_call_uses_variable_that_ends_at_several_places", "deferred_literal_uses_turn_variable", "deferred_literal_calls_function_value_of_inner_block", "deferred_literal_uses_turn_window", "defer_missing_borrow", "window_rebound_while_deferred_literal_reaches_it", "window_rebound_while_lent_to_deferred_call", "deferred_call_given_function_value_and_what_it_changes", "deferred_call_lent_part_of_temporary", "deferred_call_of_field_that_stays", "deferred_call_uses_borrow_of_loop_turn", "deferred_call_uses_loop_borrow_and_slice_grows", "window_of_temporary_lent_to_deferred_call", "deferred_call_changes_what_borrow_given_to_another", "deferred_window_of_variable_of_loop_turn", "deferred_window_of_temporary_in_loop", "deferred_calls_in_loop_through_function_variable", "function_variable_called_while_deferred_call_holds_it", "deferred_call_grows_slice_another_deferred_call_borrows", "deferred_call_reads_value_another_deferred_call_writes_through_borrow", "deferred_calls_of_loop_take_turns_with_borrow", "deferred_call_replaces_element_another_deferred_call_borrows", "part_changed_after_borrow_given_to_deferred_call_went_on", "slice_changed_after_window_given_to_deferred_call_went_on", "variable_of_cleanup_type_assigned_while_lent_to_deferred_call", "deferred_call_borrows_same_slice_in_every_turn", "window_of_loop_turn_lent_to_deferred_call", "place_changed_while_deferred_call_uses_borrow_of_type_switch", "borrow_of_outer_variable_placed_again_in_loop_after_defer", "deferred_call_changes_place_that_cursor_went_on_to", "deferred_call_changes_second_borrow_of_one_place", "view_given_what_a_deferred_call_changes"},
	},
	{
		section: functions, rule: "A deferred function literal may give away a variable of the function or a field of one, which the function has until it returns and does not give away itself: the variable has a value from the `defer` statement on, no other deferred call that names it runs later, and nothing else borrows it then. Neither a result nor a function value that borrows is given away",
		runs: []use{
			{"deferred_literal_takes_over_captured_variable", "b.Close() or {"}, {"sink_interface_method_in_deferred_literal", "defer func() { c.Close() or { println(\"failed\") } }()"},
			{"deferred_literal_takes_over_variables", "defer func() { p.a.Close() }()"}, {"deferred_literal_takes_over_variables", "defer func() { b = of(8) }()"},
			{"deferred_literal_takes_over_in_panics", "panic(\"late\")"}, {"deferred_literal_takes_over_in_literals", "defer func() { p.a.Close() }()\n\t\tshow(p.a)"},
			{"deferred_literal_takes_over_fields", "defer func() { p.a.Close() }()\n\tdefer func() { p.b.Close() }()"}, {"deferred_literal_takes_over_fields", "defer func() { p.a.Close() }()\n\teat(p.b)"},
			{"deferred_literal_takes_over_case_variable", "defer func() { eat(x.buf) }()"}, {"deferred_literal_takes_over_case_variable", "defer func() { eat(*p) }()"},
			{"deferred_literal_takes_over_on_some_ways", "return\n\t}\n\tdefer show(b)"}, {"deferred_literal_takes_over_on_some_ways", "defer func(i int) { println(\"  read\", i, b.n) }(i)"},
			{"deferred_literal_takes_over_beside_a_parameter", "defer func() { eat(v) }()\n\t\tdefer func() { eat(b) }()"}, {"deferred_literal_takes_over_all_or_leaves_the_rest", "defer func() { eatp(n.p) }()\n\t} else {\n\t\teat(n.p.a)"},
			{"deferred_literal_leaves_the_order_of_cleanup", "defer func() { eat(b) }()"}, {"deferred_literal_takes_over_view", "defer func() { end(p) }()"},
		},
		fails: []string{"deferred_literal_takes_over_then_moved", "deferred_literal_takes_over_and_a_part_moves", "deferred_literal_takes_over_before_another_runs", "deferred_literal_takes_over_what_is_borrowed", "deferred_literal_takes_over_what_it_cannot", "deferred_literal_takes_over_without_a_value", "deferred_literal_takes_over_its_argument", "deferred_literal_takes_over_fields", "deferred_literal_takes_over_what_borrows", "deferred_literal_takes_over_view"},
	},
	{
		section: functions, rule: "A deferred call that is given a variable, or a part of one, takes it over when it runs: until then the function uses the variable, and neither gives it away nor gives it another value. One that nothing needs after the statement goes to the call there, and so does one whose block may end before the function returns",
		runs: []use{
			{"deferred_call_takes_over_a_variable", "defer f.Close()\n\tf.add(2)"}, {"deferred_call_takes_over_a_variable", "defer p.a.Close()\n\tp.a.add(1)"},
			{"deferred_call_takes_over_a_variable", "defer f.Close()\n\tf = File{name: \"another\"}"}, {"deferred_call_takes_over_a_variable", "defer both(p.a, p.b)\n\tdefer func()"},
			{"deferred_call_takes_over_what_it_wraps", "defer endMaybe(f, num(\"abc\"))\n\tprintln(\"both\", f.name)"}, {"deferred_call_takes_over_each_kind", "defer p.Close()\n\tp.rows = append(p.rows, 2)"},
			{"deferred_call_takes_over_in_panics", "defer f.Close()\n\tf.add(n)\n\tif n > 1 { panic(\"work\") }"},
			{"deferred_calls_each_take_what_they_were_given", "defer eat(f)\n\tf = open(\"b\")\n\tdefer func() { eat(f) }()"}, {"deferred_panic_takes_its_value_over", "defer panic(f)\n\tprintln(f.text)"},
		},
		fails: []string{"deferred_call_takes_over_a_variable", "deferred_call_took_value_before_its_last_use", "sink_interface_value_used_after_defer", "deferred_call_variable_assigned_elsewhere"},
	},
	{
		section: functions, rule: "The function changes the variable that it has given to a deferred call only where the call ends it with a method: a variable that is an argument stays as it is until the call runs, as the copy does that Go makes at the `defer` statement. What the variable leads to, through a pointer or a map, is not a part of it",
		runs: []use{
			{"deferred_call_takes_over_a_variable", "defer f.Close()\n\tf.add(2)"}, {"deferred_call_argument_shares_what_it_leads_to", "defer "},
			{"deferred_calls_each_take_what_they_were_given", "defer eat(p.a)\n\tdefer func() { all(p) }()\n\tp.b.add(1)"},
		},
		fails: []string{"deferred_call_argument_is_changed"},
	},
	{
		section: functions, rule: "A deferred function literal that gives away a variable of a block which may end before the function returns takes it over at the `defer` statement: each turn of a loop has a call with a value of its own, and the block neither uses the variable below the statement nor gives it another value",
		runs: []use{
			{"deferred_literal_owns_variable_of_a_block", "defer func() { f.Close() }()\n\t} else {"}, {"deferred_literal_owns_variable_of_a_block", "defer func() { p.a.Close() }()\n\t\tp.n += 5"},
			{"deferred_literal_owns_variable_of_a_block", "defer func() { v.b.Close() }()"}, {"deferred_literal_owns_variable_of_a_block", "defer func() { use(x) }()"},
			{"deferred_literal_owns_variable_of_a_block", "f.Flush(fails) or err {"}, {"argument_read_before_a_literal_takes_over", "}(f.name, f.id, f.rows[1])\n\t}\n\tprintln(\"  end\")"},
		},
		fails: []string{"deferred_literal_took_variable_of_a_block", "deferred_call_took_value_before_its_last_use", "deferred_literal_took_variable_given_another_value", "deferred_literal_took_view_of_a_turn"},
	},
	{
		section: functions, rule: "A package variable is read only once the package is initialized, and one that is lent for writing during initialization is not also used by name",
		runs:  []use{{"package_variables_frozen", "listen(&config, 443)"}, {"closures_places", "bump := func() { hits++ }"}},
		fails: []string{"package_variable_assigned", "package_variable_assigned_in_main", "package_variable_grown", "package_variable_map_changed", "package_variable_method_changes", "package_variable_lent_for_writing", "package_variable_written_through_borrow", "literal_writes_package_variable", "package_variable_lent_and_named", "package_variable_lent_through_borrow", "literal_in_init_calls_function_that_names", "literal_in_init_beside_borrow", "move_out_of_package_variable", "deferred_call_lends_package_variable_it_names", "deferred_function_value_lends_package_variable", "deferred_interface_call_lends_package_variable", "deferred_literal_lends_package_variable", "deferred_method_lends_package_variable_it_names", "package_variable_lent_to_function_that_calls_through_interface", "escaping_literal_writes_package_variable_by_method", "escaping_literal_writes_package_variable_through_borrow"},
	},
	{
		section: functions, rule: "A call through an interface value reaches the method of every type that implements the interface, and what those call, and nothing else",
		runs:  []use{{"package_variable_lent_beside_interface_call", "setup(&cfg, Twice{of: Fixed{n: 4}})"}, {"package_variable_lent_beside_interface_call", "func (l Loose) Peek() int { return len(cfg.rows) }"}},
		fails: []string{"deferred_interface_call_lends_package_variable", "package_variable_lent_to_function_that_calls_through_interface", "interface_call_lends_package_variable_method_names", "interface_call_lends_package_variable_named_by_type_never_stored", "package_variable_lent_to_function_that_calls_through_function_value"},
	},

	// ---- Interface values that are lent.
	{
		section: lending, rule: "A window may be lent for reading as an interface value, to a parameter in the default mode; it is read only there, and an interface value that owns what it holds takes no window",
		runs:  []use{{"window_lent_for_reading_as_interface", "top(st[:1])"}, {"window_lent_for_reading_as_interface", "top(w)"}, {"window_lent_for_reading_as_interface", "top(p[1:])"}, {"window_lent_for_reading_as_interface", "kind(st[1:])"}, {"window_lent_for_reading_as_interface", "defer show(st[:2])"}, {"renamed_slice_lent_as_interface", "top(Stack(xs[1:]))"}, {"renamed_slice_lent_for_writing_as_interface", "set(&Stack(xs[1:]), 9)"}, {"deferred_calls_in_loop_lent_interface_values", "defer show(st[i : i+2])"}},
		fails: []string{"window_lent_as_interface_beside_writing", "window_lent_as_interface_asked_to_grow", "window_lent_as_interface_written_through_view", "window_lent_as_interface_then_lent_for_writing", "window_lent_as_interface_to_deferred_call_then_changed", "window_given_to_sink_interface_parameter", "window_passed_as_value_of_variadic_interface", "window_into_interface_value"},
	},
	{
		section: lending, rule: "An `inout` parameter of an interface type lends what the caller's variable holds, and never the variable: it is not given another value as a whole",
		runs:  []use{{"interface_lent_for_writing", "inout"}, {"interface_lent_narrowed", "inout"}, {"interface_lent_inspected", "inout"}, {"deferred_literal_assigns_captured_interface", "s = B{}"}, {"window_lent_as_inout_interface", "named(&b.st[:2], 1)"}},
		fails: []string{"inout_interface_assigned", "interface_view_exchanged_where_written", "interface_parameters_swapped", "interface_parameter_replaced_through_borrow", "interface_parameter_replaced_before_rebinding", "interface_parameter_replaced_in_default_case", "interface_lend_of_read_only_parameter", "interface_lend_of_package_variable", "interface_lent_for_writing_twice", "interface_lent_for_writing_and_read", "interface_lent_beside_borrow", "interface_lent_beside_loop_borrow", "interface_value_lent_given_by_several_results"},
	},
	{
		section: lending, rule: "A borrow of a value seen as an interface it implements lends the value in place, for writing where the function writes through it",
		runs:  []use{{"borrow_seen_as_interface_written", "&"}, {"interface_inout_methods", "inout"}},
		fails: []string{"seen_interface_given_other_value", "seen_interface_replaced_through_borrow", "seen_interface_replaced_in_literal", "seen_interface_of_read_only_parameter", "seen_interface_of_package_variable", "seen_interface_source_changed", "seen_interface_source_borrowed", "seen_interface_source_moved", "interface_inout_method_beside_borrow", "interface_inout_method_on_read_only_parameter", "interface_inout_method_on_package_variable"},
	},
	{
		section: lending, rule: "A borrow of what a value holds names a type the value is stored as, or an interface type that is a set of methods: never a union the value is no member of",
		runs:  []use{{"borrow_seen_as_interface_written", "&"}},
		fails: []string{"borrow_seen_as_union_case", "borrow_seen_as_union_assertion"},
	},
}

// TestEveryRuleOfMilestone5HasItsCases is the exit test of milestone 5: every row of the
// place table, every bullet of Liveness and freezing, every item of What a dependent
// value may not do and every rule on dependent variables has a program that runs by it
// and, where a mistake is possible, a program that must fail. The other way round,
// every must-fail case of the families E07xx (ownership and moves) and E08xx (borrows
// and the aliasing rule) belongs to a rule.
func TestEveryRuleOfMilestone5HasItsCases(t *testing.T) {
	named, counts := checkRules(t, ownershipRules)

	// The counts follow the specification. The place table has 8 rows; three of them
	// differ between a copy type and a move type and are two rules each, and the two
	// paragraphs under the table are one rule each: 14. Liveness and freezing has 11
	// rules, among them those on the arguments of one call, on its receiver, on a
	// receiver that is a part, on an argument that is a value and on lengths. What a dependent
	// value may not do lists 7 things.
	// Variables that hold dependent values has 5 rules.
	want := map[string]int{yields: 14, liveness: 11, chaining: 1, mayNot: 7, dependents: 5}
	for section, n := range want {
		if counts[section] != n {
			t.Errorf("%s: %d rules, want %d", section, counts[section], n)
		}
	}

	paths, err := filepath.Glob("fail/*.err")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range paths {
		expected, _ := readCase(path)
		m := errorHeader.FindStringSubmatch(expected)
		if m == nil || m[1] < "E0700" || m[1] >= "E0900" {
			continue
		}
		name := strings.TrimSuffix(filepath.Base(path), ".err")
		if !named[name] && !unsafeNamed()[name] && !enumNamed()[name] && !panicNamed()[name] && !genericNamed()[name] {
			t.Errorf("the must-fail case %s (%s) belongs to no rule of the ownership table", name, m[1])
		}
	}
}
