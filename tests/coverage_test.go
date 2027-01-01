package tests

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A use is a run case that exercises a rule, with a piece of its source that shows
// the rule at work. The piece is looked for in the file, so a case that is rewritten
// and loses the form is found.
type use struct {
	file string
	text string
}

// A rule is one row of a table, or one rule, of the specification, with the cases
// that exercise it: programs that run, and programs the compiler must reject. A rule
// that a program cannot break says why in onlyRuns; a rule that only forbids says so
// in onlyFails.
type rule struct {
	section   string
	rule      string
	runs      []use
	fails     []string
	onlyRuns  string
	onlyFails string
}

const (
	absence    = "Nullability and error handling"
	sums       = "Sum types"
	interfaces = "Interfaces"
	limits     = "Limits of this version"
)

// rules is the exit test of milestone 4 made mechanical: every row of the tables in
// Nullability and error handling, every paragraph ruled under it, and every rule of
// Sum types. Interfaces and the limits of this version follow, so that each must-fail
// case of the milestone belongs to a rule.
var rules = []rule{
	// ---- The table of forms.
	{
		section: absence, rule: "`T?`: a T or nothing; must be unwrapped before use",
		runs:  []use{{"optional_basics", "int?"}, {"inventory", "price int?"}, {"optional_named_methods", "type MaybeInt int?"}, {"optional_type_with_arguments_converted", "Box[int]?(b)"}},
		fails: []string{"value_that_may_be_absent_used_in_every_turn", "missing_value_behind_a_pointer_or_in_a_map", "question_mark_in_front_of_call", "question_mark_in_parentheses_before_call", "range_over_borrowed_call_that_may_be_absent", "optional_in_arithmetic", "optional_on_the_right_of_an_ordering", "optional_beside_a_constant_in_an_ordering", "optional_field_read", "pop_used_without_test", "optional_as_argument", "optional_as_condition", "optional_as_index", "optional_in_range", "optional_changed_in_place", "interface_optional_into", "prefix_operator_before_or", "deref_of_optional_pointer", "field_of_optional_pointer", "optional_indexed_and_called_on", "optional_in_place_looked_at_late", "optional_in_place_taken_over", "optional_returned_where_value_is_promised", "optional_returned_for_value", "loop_ranges_over_one_popped_value", "optional_function_called", "optional_callback_borrowed_and_called", "optional_in_optional_borrowed", "optional_read_through_pointer_then_used", "optional_read_through_pointer_as_a_value", "optional_slice_read_through_pointer", "optional_borrowed_then_used", "optional_borrowed_through_pointer_then_used", "optional_named_by_a_test", "optional_named_by_a_type_switch", "optional_written_through", "optional_lent_by_a_call_then_written", "optional_inside_an_optional_then_used", "optional_boxed_for_an_optional_pointer", "optional_boxed_then_tested", "optional_replaced_by_another_in_any", "optional_returned_as_present_and_empty", "select_sends_an_optional_of_another_type", "optional_appended_to_for_another_variable", "optional_field_appended_to_in_place", "optional_field_lent_for_writing", "optional_lent_without_the_borrow", "optional_call_given_for_writing", "optional_lent_for_an_interface", "optional_only_read_is_lent", "optional_added_to_in_place", "optional_of_another_type_counted_up", "optional_only_read_is_written_through", "optional_part_of_a_copy_changed_by_a_method", "optional_given_to_builtins", "optional_selected_through_pointer", "optional_changed_through_pointer", "optional_borrowed_in_parentheses", "optional_that_a_call_made_is_changed", "optional_changed_by_a_part_of_it", "optional_that_a_call_lends_is_changed", "optional_behind_a_raw_pointer_is_changed", "optional_of_a_view_is_read", "optional_borrowed_in_part", "optional_shared_value_is_changed", "optional_changed_in_rarer_forms", "optional_lent_outside_a_function", "optional_appended_to_itself", "optional_converted_to_or_from_an_enum"},
	},
	{
		section: absence, rule: "`T ! E`: a T or an error of type E; errors are ordinary values",
		runs:  []use{{"result_basics", ") int ! "}, {"error_values", "int ! error"}, {"config", "int ! NotANumber"}},
		fails: []string{"result_as_value", "result_as_value_in_failing_function", "result_compared", "result_on_the_right_of_an_ordering", "prefix_operator_before_or_return", "optional_compared_with_result", "switch_case_result_on_optional", "result_into_any", "optional_result_into_any", "result_declared_then_used", "result_declared_then_used_twice", "result_declared_then_handled_and_used", "result_declared_then_reassigned", "result_boxed_by_shared", "result_boxed_by_new_then_returned", "result_used_then_returned_whole", "result_returned_by_a_function_literal", "result_assigned_an_error_then_used", "result_replaced_where_it_is_missing", "result_replaced_in_a_loop_over_a_function", "result_measured_by_len", "result_grown_by_append", "result_lent_for_writing", "result_counted_up", "result_field_assigned", "result_shifted_or_converted", "result_whose_error_stays_in_its_place", "result_borrowed_or_lent_in_part", "result_whose_part_is_borrowed"},
	},
	{
		section: absence, rule: "`! E`: success with no value, or an error",
		runs:  []use{{"result_basics", "func check(n int) ! Code"}, {"error_values", "func status(code int) ! error"}, {"main_returns_error", "func run(step string, good bool) ! error"}},
		fails: []string{"return_value_without_value_result"},
	},
	{
		section: absence, rule: "`(A, B) ! E`: several values, or an error",
		runs:  []use{{"result_several", ") ! "}, {"config", "(string, string) ! SyntaxError"}, {"error_values", "(int, string) ! error"}},
		fails: []string{"result_of_two_values_not_handled", "or_block_for_two_values"},
	},
	{
		section: absence, rule: "`x := f() or return`: propagate the error or the absence",
		runs:  []use{{"or_forms", "v := find(k) or return"}, {"config", "settings := parse(text) or return"}},
		fails: []string{"or_return_outside_function", "or_on_plain_value"},
	},
	{
		section: absence, rule: "`x := f() or { ... }`: handle it inline, leaving or ending in the fallback value",
		runs:  []use{{"or_forms", "find(b) or { -1 }"}, {"inventory", "or { return false }"}},
		fails: []string{"or_block_without_value", "or_block_value_of_wrong_type"},
	},
	{
		section: absence, rule: "`if v := opt { ... } else { ... }`: test for presence without a fallback",
		runs:  []use{{"map_lookup", "if a := ages[\"ada\"] {"}, {"error_values", "if v := find(names, \"zz\") {"}, {"presence_and_binding", "if on := setting(name) {"}, {"presence_test_blank", "if _ := parse(\"\") {"}, {"presence_test_blank", "if _, n := split(\"hello\") {"}},
		fails: []string{"presence_test_on_plain_value", "presence_test_on_number", "presence_test_without_value", "presence_test_name_unused", "presence_test_result_name_unused", "presence_test_result_without_else", "error_only_result_tested"},
	},
	{
		section: absence, rule: "`none`: the absent value, wherever a T? is expected",
		runs:  []use{{"optional_basics", "return none"}, {"inventory", "s.add(\"nut\", 100, none)"}},
		fails: []string{"none_in_plain_variable", "return_none_from_plain_function", "switch_none_on_plain_value"},
	},

	// ---- The paragraphs ruled under the table.
	{
		section: absence, rule: "The error name: `err` by default, another name with `or e { ... }`, nothing bound on a T?",
		runs:  []use{{"result_alias", "err := \"nothing to parse\""}, {"error_values", "status(500) or e {"}, {"error_values", "println(\"failed:\", err.Error())"}, {"config", "n := number(text) or e {"}},
		fails: []string{"or_name_on_optional", "err_without_a_result"},
	},
	{
		section: absence, rule: "Writing absence: none has no type of its own, a T is assignable to T?, a bare return in a T? function is an error",
		runs:  []use{{"optional_basics", "return none"}, {"inventory", "item.price = p"}, {"inventory", "lowest = price"}},
		fails: []string{"none_without_type", "interface_none_into_any", "none_converted_to_any", "return_nothing_from_optional_function"},
	},
	{
		section: absence, rule: "Comparing optionals: with none always, with each other when T is comparable; such a T? is a map key",
		runs:  []use{{"interface_optional_equality", "println(o == a, a == o, missing == a, a == missing)"}, {"optional_equality", "println(a == b, a == c, a == n, n == n)"}, {"optional_equality", "seen[none] = \"nothing\""}, {"optional_basics", "println(counter == none, local == none)"}, {"inventory", "s.value(\"gear\") == s.value(\"spring\")"}, {"inventory", "map[int?]int{}"}},
		fails: []string{"none_compared_with_plain_value", "result_compared_with_none", "optional_slice_not_comparable"},
	},
	{
		section: absence, rule: "Optionals of optionals: T?? tells a missing key from a key stored with none; the inner none is V?(none)",
		runs:     []use{{"optional_nested", "int?(none)"}, {"optional_nested", "m[\"missing\"] or { 100 } or { 200 }"}, {"inventory", "func (s Store) rule(name string) int??"}},
		onlyRuns: "a T?? is a T? whose T is an optional: every mistake with one is a mistake with a T?, and has its case there",
	},
	{
		section: absence, rule: "How the types are written: `?` applies to the whole type on its left, `!` binds loosest and does not chain",
		runs:  []use{{"result_widening", "[](int ! LoadError)"}, {"result_widening", "int? ! NotFound"}, {"optional_nested", "map[string](int?)"}},
		fails: []string{"result_type_chained", "optional_literal_type", "question_mark_passes_error", "optional_result_list"},
	},
	{
		section: absence, rule: "Where `or` attaches: to the primary expression on its left, tighter than every operator, the prefix operators included; a handler is `return`, `break`, `continue` or a block",
		runs:  []use{{"presence_and_binding", "base + parse(\"\") or { 1 }"}, {"or_forms", "total += find(k) or { continue }"}, {"or_after_prefix_operator", "-count(\"abcd\") or { 0 }"}, {"or_after_prefix_operator", "return !ready(key) or return"}, {"or_break_and_continue", "v := deep(i) or continue or { -1 }"}},
		fails: []string{"or_without_braces", "or_break_with_wrong_label", "prefix_operator_before_or", "prefix_operator_before_or_return", "or_on_pointer_to_optional_under_dereference", "value_of_type_after_or_read_as_name_of_error", "or_block_followed_by_a_part", "or_block_followed_by_a_part_that_is_written"},
	},
	{
		section: absence, rule: "How an `or` block ends: it leaves, or ends in the fallback value, or simply ends where no value is wanted; on (A, B) ! E it leaves, or ends in a list with a value for each",
		runs:  []use{{"or_forms", "or { continue outer }"}, {"or_block_gives_several_values", "or { \"localhost\", 80 }"}, {"or_block_gives_several_values", "or { parse(\"\") or { \"inner\", 1 } }"}, {"or_break_and_continue", "check(i) or break"}, {"or_break_with_label", "a := find(j) or continue outer"}, {"or_forms", "println(\"nothing there\")"}, {"panic_in_or_block", "panic("}, {"error_values", "a, b := pair(true) or { return }"}},
		fails: []string{"or_block_without_value", "or_break_outside_loop", "or_block_empty", "or_block_for_two_values", "or_block_value_of_wrong_type", "or_block_value_inside_if", "or_block_under_borrow_does_not_leave", "error_looked_at_where_value_is_needed", "or_block_values_counted", "or_block_values_unused", "or_block_values_elsewhere"},
	},
	{
		section: absence, rule: "Testing without a fallback: the name is in scope in the first block only, `err` in the else block of a result, a present false enters the first block",
		runs:  []use{{"presence_and_binding", "println(name, \"is set to\", on)"}, {"presence_and_binding", "println(\"in the else block:\", v)"}, {"presence_and_binding", "println(\"failed:\", err)"}},
		fails: []string{"presence_test_name_in_else", "presence_test_without_value"},
	},
	{
		section: absence, rule: "The error type: E may be any type; an interface value holds a value of pointer size or less inline and boxes a larger one",
		runs:     []use{{"result_basics", "! string"}, {"config", "int ! NotANumber"}, {"interface_sizes", "type Sized interface {"}, {"error_values", "type Code int"}},
		onlyRuns: "how a value is stored is not visible to a program; the unit tests of the emitter plant each mistake in the layout",
	},
	{
		section: absence, rule: "Errors from main: `func main() ! error` only; the error goes to standard error and the status is 1",
		runs:  []use{{"main_returns_error", "func main() ! error"}, {"main_returns_success", "func main() ! error"}, {"main_error_is_cleaned_up", "return Batch{"}, {"main_error_whose_text_panics", "b.rows[3] > 0"}, {"main_error_whose_cleanup_panics", "b.rows[3])"}, {"config", "first := load(good) or return"}},
		fails: []string{"main_with_error", "main_with_own_error_type", "init_with_error", "init_with_error_interface", "or_return_in_main"},
	},

	// ---- The table "Rules for or return".
	{
		section: absence, rule: "or return, `T ! E` in a function that returns `U ! E2` with E assignable to E2: propagates the error",
		runs:  []use{{"result_basics", "or return"}, {"error_values", "n := parse(text, 1) or return"}, {"result_widening", "text := get(key) or return"}, {"calc", "return eval(p.nodes, root) or return"}},
		fails: []string{"or_return_error_type", "or_return_not_an_error", "or_return_in_named_result_function"},
	},
	{
		section: absence, rule: "or return, `T ! E` in a function that returns `U?` or nothing: compile error, the error would be discarded",
		fails:     []string{"or_return_discards_error", "or_return_in_main", "or_return_in_function_literal_without_error_type"},
		onlyFails: "the row forbids",
	},
	{
		section: absence, rule: "or return, `T?` in a function that returns `U?`: propagates absence",
		runs:     []use{{"or_forms", "return 2 * (find(k) or return)"}, {"inventory", "price := item.price or return"}},
		onlyRuns: "the row allows; the neighbouring rows hold the mistakes",
	},
	{
		section: absence, rule: "or return, `T?` in a function that returns nothing: returns",
		runs:  []use{{"or_forms", "func report(k string) {\n\tv := find(k) or return"}},
		fails: []string{"or_return_absence_from_value_function"},
	},
	{
		section: absence, rule: "or return, `T?` in a function that returns `U ! E`: compile error, say which error",
		fails:     []string{"or_return_absence_from_failing_function"},
		onlyFails: "the row forbids",
	},

	// ---- Other rules.
	{
		section: absence, rule: "Adding context while propagating uses the block form",
		runs:     []use{{"config", "return BadValue{key, text, \"is not a number at position \" + digits(err.at+1)}"}},
		onlyRuns: "the block form is the `or` block, whose mistakes have their cases above",
	},
	{
		section: absence, rule: "`return expr` is a value if assignable to T and an error if assignable to E, wherever a T ! E is expected; the two types must be distinguishable",
		runs:  []use{{"result_basics", "return"}, {"result_widening", "Attempt{"}, {"config", "return SyntaxError{number, \"expected name = value\"}"}, {"result_alias", "return 1.5"}, {"result_alias", "type Parsed = int ! Bad"}},
		fails: []string{"result_any_or_error", "result_value_and_error_alike", "result_value_fits_error", "result_of_result_alike", "result_error_is_a_result", "result_told_apart_with_later_types", "result_refused_where_written", "result_fits_both_interfaces", "return_neither_value_nor_error"},
	},
	{
		section: absence, rule: "In a function that returns `! E`, a bare return is success",
		runs:  []use{{"result_basics", "\treturn\n}"}, {"result_alias", "if s == \"skip\" {\n\t\treturn\n\t}"}},
		fails: []string{"return_nothing_from_failing_function", "return_nil_for_success"},
	},
	{
		section: absence, rule: "Ignoring a `T ! E` or `! E` result is a compile error; the discard is written `_ = f()`",
		runs:  []use{{"result_basics", "_ = check(-5)"}},
		fails: []string{"ignored_error", "ignored_error_in_failing_function", "ignored_error_among_values", "ignored_error_in_optional", "chan_result_that_nobody_sees", "ignored_error_after_or", "defer_ignores_error", "defer_ignores_error_among_values", "defer_ignores_error_of_cleaned_value", "defer_ignores_error_of_sink_method"},
	},
	{
		section: absence, rule: "A function cannot return a value and an error together",
		fails:     []string{"return_value_and_error_together", "return_nil_and_error_together", "return_value_and_nil", "return_values_and_nil"},
		onlyFails: "the rule forbids",
	},
	{
		section: absence, rule: "Go's comma ok forms yield T?: map lookup and type assertion",
		runs:  []use{{"map_lookup", "delete(ages, \"zero\") or { -1 }"}, {"interface_assertions", ".(Word)"}, {"inventory", "item := s.items[name] or return"}},
		fails: []string{"map_comma_ok", "type_assertion_comma_ok", "map_entry_read"},
	},

	// ---- Sum types.
	{
		section: sums, rule: "An interface that lists types with `|` is a value type that holds exactly one of them",
		runs:  []use{{"union_basics", " | "}, {"calc", "Literal | Unary | Binary"}, {"union_constant_one_member_holds", "var m Mix = 3.5"}},
		fails: []string{"wrong_type_into_union", "ambiguous_union_member", "type_assertion_not_a_member", "type_switch_case_not_a_member", "union_field_read"},
	},
	{
		section: sums, rule: "A type switch over a closed union must cover every member or carry a default",
		runs:  []use{{"calc", "switch v := nodes[at].(type) {"}, {"calc", "default:"}, {"union_basics", ".(type)"}},
		fails: []string{"type_switch_not_exhaustive", "type_switch_not_exhaustive_returns", "type_switch_interface_case_not_exhaustive", "type_switch_duplicate_type", "type_switch_fallthrough", "type_switch_variable_unused"},
	},
	{
		section: sums, rule: "The value is stored inline as a tag plus the largest member; a union is a copy type if every member is",
		runs:     []use{{"alternatives_layout", "interface"}, {"calc", "for _, e := range nodes {"}},
		onlyRuns: "how a value is stored is not visible to a program; TestSizesAgreeWithLLVM and TestRoomIsLargeEnough check the layout, TestSecondCheckStopsAWrongAlternative plants the mistake",
	},
	{
		section: sums, rule: "A union interface may also list methods; every member must implement them",
		runs:  []use{{"union_methods", "Eval() int"}, {"calc", "DivideByZero | BadPower\n\tError() string"}},
		fails: []string{"union_member_without_method", "union_method_not_listed", "method_on_union"},
	},
	{
		section: sums, rule: "The members are types that are not interfaces, each listed once; a `~T` term has no meaning in a value type",
		runs:  []use{{"union_basics", " | "}, {"union_many_members", "[255]int8 | [256]int8"}},
		fails: []string{"union_member_twice", "union_of_a_union", "union_in_two_lists", "union_embedded_twice", "union_tilde_term", "union_contains_itself", "union_too_many_members", "union_member_result", "call_of_a_type_with_an_error"},
	},
	{
		section: sums, rule: "A union stored in another interface is stored as its member; an optional stored in any stays an optional",
		runs:  []use{{"calc", "if zero := err.(DivideByZero) {"}, {"calc", "} else if failed := err.(EvalError) {"}, {"shapes_iface", "case int?:"}, {"interface_assertions", "any"}, {"interface_optional_equality", "println(held == a, a == held)"}, {"union_into_interface_by_members", "var s Stringer = t"}, {"union_member_seen_as_interface", "if a := &e.(Adder) {"}},
		fails: []string{"type_assertion_interface_to_union", "type_assertion_union_to_interface", "union_member_lacks_method", "optional_into_optional_interface", "switch_case_ambiguous_wrap"},
	},
	{
		section: sums, rule: "`==` on interface values is Go's; comparing two values of a type that cannot be compared panics, and so does using one as a map key",
		runs:  []use{{"interface_equality", "=="}, {"interface_map_keys", "map["}, {"panic_compare_uncomparable", "=="}, {"panic_map_key_uncomparable", "map["}, {"panic_switch_uncomparable", "switch"}, {"shapes_iface", "println(p == shapes[3])"}},
		fails: []string{"interface_compared_with_slice", "union_not_comparable"},
	},
	{
		section: sums, rule: "`x.(T)` yields `T?` for a concrete T and for an interface T alike",
		runs:  []use{{"interface_assertions", ".("}, {"shapes_iface", "scaler := &s.(Scaler) or return"}, {"shapes_iface", "first := shapes[0].(Square) or { Square{0} }"}},
		fails: []string{"type_assertion_on_plain_value", "type_assertion_never_holds", "type_assertion_interfaces_disagree", "type_switch_on_plain_value", "type_switch_case_never_holds", "type_guard_outside_switch", "conversion_from_interface"},
	},
	{
		section: sums, rule: "`T?` behaves as the union of T and nothing, and `T ! E` as the union of T and E, with their own syntax",
		runs:     []use{{"alternatives_layout", "?"}, {"optional_equality", "=="}, {"union_equality", "=="}},
		onlyRuns: "the rule describes one shape for three kinds of value; tests/mir shows it, and the mistakes of each kind have their cases above",
	},

	// ---- Interfaces, which arrive with this milestone.
	{
		section: interfaces, rule: "A type implements an interface by having its methods, promoted ones included",
		runs:  []use{{"interface_values", "interface {"}, {"interface_embedding", "interface {"}, {"shapes_iface", "func (t Tagged) Name() string"}, {"interface_methods", "interface {"}},
		fails: []string{"pointer_as_interface", "interface_method_missing", "interface_method_signature", "interface_method_is_field", "interface_method_not_declared", "interface_asks_for_less", "interface_constant_does_not_implement", "interface_result_does_not_implement", "interface_unknown_method", "interface_any_method", "interface_method_through_two_paths"},
	},
	{
		section: interfaces, rule: "An interface grants each method what it may do to the value: a receiver implements a method when it asks for no more than the interface lists",
		runs:  []use{{"interface_inout_methods", "inout Step() int"}, {"union_inout_methods", "inout Step() int"}, {"interface_lent_narrowed", "inout Step() int"}},
		fails: []string{"interface_method_inout_receiver", "interface_asks_for_less_than_inout", "interface_inout_method_missing", "union_member_inout_receiver_into_interface"},
	},
	{
		section: interfaces, rule: "`inout var` asks for more than `inout`: a method with an `inout var` receiver needs an interface that lists it as `inout var`, and such an interface takes every receiver",
		runs:  []use{{"inout_var_through_interfaces", "inout var Push(v int)"}, {"inout_var_through_interfaces", "feed(&rg, 6)"}, {"inout_var_through_interfaces", "feed(&fx, 7)"}, {"inout_var_through_interfaces", "p = w"}},
		fails: []string{"inout_var_method_for_interface_that_lists_inout", "interface_with_inout_var_method_as_interface_with_inout", "method_inout_var_on_function_where_interface_lists_inout"},
	},
	{
		section: interfaces, rule: "A parameter is weighed as a receiver is: a method that takes it by `inout` implements one that is listed with `inout var` there, and a method that takes it by `inout var` does not implement one listed with `inout`",
		runs:  []use{{"method_inout_where_interface_lists_inout_var", "func (s Setter) Put(dst inout []int, v int) {"}, {"method_inout_where_interface_lists_inout_var", "func (b Bump) Edit(s inout Shape) { s.Grow() }"}, {"method_inout_where_interface_lists_inout_var", "func boxed[T Gentle](x sink T) Editor { return x }"}},
		fails: []string{"method_with_inout_var_parameter_for_interface_that_lists_inout", "interface_embeds_method_as_inout_and_inout_var", "method_with_inout_var_function_parameter_for_interface_that_lists_inout"},
	},
	{
		section: interfaces, rule: "An interface lists each method once, may embed other interfaces, and has no methods of its own declared on it",
		runs:  []use{{"interface_embedding", "interface {"}, {"shapes_iface", "type Scaler interface {\n\tShape"}, {"interface_overlap", "Wide\n\tNarrow\n\tA() int"}},
		fails: []string{"interface_method_twice", "interface_method_two_signatures", "interface_method_blank", "interface_embeds_itself", "interface_embeds_through_another", "interface_embedded_disagree", "method_on_interface", "interface_method_arguments", "error_method_arguments"},
	},
	{
		section: interfaces, rule: "A type switch over an interface tries its cases in order and needs no default; a function that ends in one still returns after it",
		runs:  []use{{"interface_type_switch", ".(type)"}, {"shapes_iface", "case Scaler:"}, {"config", "switch v := e.(type) {"}},
		fails: []string{"type_switch_on_interface_returns"},
	},
	{
		section: interfaces, rule: "`print` and `println` take no optional, result, interface value or union",
		runs:      nil,
		fails:     []string{"optional_println", "println_of_any", "println_of_error", "println_of_union", "println_of_value_with_text"},
		onlyFails: "the rule forbids",
	},
	{
		section: interfaces, rule: "The order of initialization follows calls through interfaces",
		runs:  []use{{"interface_init_order", "var "}},
		fails: []string{"initialization_cycle_through_interface"},
	},

	// ---- What waits for ownership, each with a message that says so.
	{
		// Since milestone 5 a local variable and a named result are followed to their
		// first assignment; what cannot be followed still takes its value at once.
		section: limits, rule: "A package variable, a field or an element of a type with no zero value is given a value where it is declared, and a local variable or a named result before it is used",
		runs:  []use{{"interface_values", "var "}, {"union_basics", "var "}, {"moves_followed", "var s Shape"}, {"cleanup_type_without_zero_value", "cs := make([]Count, 0, 2)"}, {"cleanup_type_without_zero_value", "if e := &m[k] {\n\t\te++\n\t} else {\n\t\tm[k] = Count(1)\n\t}"}},
		fails: []string{"variable_used_before_value", "chan_without_make", "variable_without_value_on_one_path", "interface_variable_without_value", "package_variable_without_zero_value", "result_never_assigned", "result_without_value", "result_named_blank_without_value", "field_assigned_before_value", "struct_without_zero_value", "struct_literal_without_union_field", "array_literal_without_all_elements", "make_without_zero_value", "clear_without_zero_value", "pointer_without_value", "new_of_type_without_zero", "function_type_without_zero", "make_of_cleanup_type", "clear_of_cleanup_type", "literal_leaves_out_field_of_cleanup_type", "array_literal_leaves_out_element_of_cleanup_type", "new_of_cleanup_type", "package_variable_of_cleanup_type_without_value", "map_entry_of_cleanup_type_incremented", "map_entry_of_cleanup_type_added_to", "map_entry_of_cleanup_type_grown_by_append", "clear_of_cleanup_elements_through_parameter_and_array_window"},
	},
	{
		section: limits, rule: "Interface values are move types: no copy by a loop, and `m[k]` reads copy types only",
		runs:  []use{{"interface_in_values", "for "}, {"shapes_iface", "for i := 0; i < len(shapes); i++ {"}},
		fails: []string{"range_copies_interface_values", "range_copies_elements_of_unwrapped_call", "map_entry_read_move_type", "map_entry_part_written"},
	},
	{
		section: limits, rule: "Not in this milestone: a type that holds itself through an optional",
		fails:     []string{"optional_contains_itself"},
		onlyFails: "the form is rejected until a later milestone",
	},

	// ---- A struct that embeds an interface.
	{
		section: interfaces, rule: "A struct that embeds an interface has the methods that the interface lists, and a method of its own hides one of them. `c.Write(p)` is `c.Conn.Write(p)`: as a call, as a value, put off, in a goroutine and as what a loop walks",
		runs:  []use{{"embedded_interface", "c.Write([]byte(\"hello \"))"}, {"embedded_interface", "n := c.Conn.Read(&p)"}, {"embedded_interface", "called(c.Name)"}, {"embedded_interface", "defer c.Write("}, {"embedded_interface", "mine.Write([]byte(\"sent\"))"}, {"embedded_interface_ways", "for n := range walked.All {"}, {"embedded_interface_ways", "set := w.Set"}, {"embedded_interface_ways", "p.Set(\"changed\")"}},
		fails: []string{"embedded_interface_misspelled", "embedded_interface_left_out", "embedded_interface_moved", "embedded_interface_receiver_read_once"},
	},
	{
		section: interfaces, rule: "The shallowest method of a name wins, and one that two embedded fields of the same depth have is named with its field",
		runs:  []use{{"embedded_interface_deep", "func (o Outer) Size() int"}, {"embedded_interface_deep", "println(twice.Name(), twice.Size(), twice.Both.Size(), twice.Middle.Inner.Size())"}},
		fails: []string{"embedded_interfaces_with_one_method"},
	},
	{
		section: interfaces, rule: "The struct implements an interface with the promoted methods: in an interface value, for an assertion, a type switch and a type parameter, and where it is an error",
		runs:  []use{{"embedded_interface", "var conn Conn = c"}, {"embedded_interface_stored", "func kept(k shared Kept) any { return k }"}, {"embedded_interface_stored", "if f := &all[0].(Fifther) {"}, {"embedded_interface_unasked", "if _ := v.(Either) {"}, {"embedded_interface_deep", "case Namer:"}, {"embedded_interface_generic", "rename(&d, \"z\")"}, {"embedded_interface_error", "return At{error: Broken{what: \"the page\"}, line: n}"}, {"embedded_interface_error", "panic(At{"}, {"struct_embeds_interface_of_other_package", "println(shapes.Whole(d))"}, {"embedded_interface_initialized", "dynamic = reached("}, {"embedded_interface_initialized", "member  = counted(Either("}, {"embedded_interface_of_two_functions", "var g Getter = Held{Getter: Two{s: \"two\"}}"}, {"embedded_interface_generic", "v := x.More() or err {"}, {"embedded_interface_lends_functions", "for s := range w.All() {"}, {"embedded_union_grows", "println(add(&b, 5), b.Last())"}},
		fails: []string{"embedded_interface_method_differs", "embedded_interface_method_changes", "embedded_interface_method_may_grow", "embedded_interface_method_lends", "embedded_interface_pointer", "embedded_interface_of_a_shared_value", "interface_method_that_lends_and_changes"},
	},
	{
		section: interfaces, rule: "A method that the interface lists as `sink` is not promoted",
		runs:  []use{{"embedded_interface_lends", "s.Add(\"a\")"}},
		fails: []string{"embedded_interface_sink_method", "embedded_interface_sink_method_asked_for", "embedded_interface_sink_method_stays", "embedded_interface_that_cannot_be_named"},
	},
	{
		section: interfaces, rule: "What a promoted method lends is lent from the field that embeds the interface, and the other fields stay free",
		runs:  []use{{"embedded_interface_lends", "s.n += i + 1"}, {"embedded_interface_lends", "slot := &s.Slot(1)"}, {"embedded_interface_lends", "func field(s Seen) []string from s.Store"}},
		fails: []string{"embedded_interface_changed_while_lent"},
	},
	{
		section: interfaces, rule: "A union is embedded as an interface of methods is, with the methods that it lists, and an instance of a generic interface with those of the instance",
		runs:     []use{{"embedded_interface_union", "println(grown(&t))"}, {"embedded_interface_union", "var g Growing = t"}, {"embedded_interface_generic", "return s.Source.Next()"}, {"gentype_interface_embedded_in_struct", "var from Source[int] = Named[int]{"}},
		onlyRuns: "a wrong use of such a method is one of the other rules",
	},
}

// TestEveryRuleOfMilestone4HasItsCases is the exit test of milestone 4: every form in
// Nullability and error handling and in Sum types has a program that runs and, where a
// mistake is possible, a program that must fail. It checks that each case exists, that
// each run case still holds the form it is named for, and, the other way round, that
// every must-fail case of the two new families of codes belongs to a rule.
func TestEveryRuleOfMilestone4HasItsCases(t *testing.T) {
	named, counts := checkRules(t, rules)
	// The two sections of the exit test, by the count of their rows and rules in the
	// specification: 8 forms, 10 paragraphs, 5 rows for `or return`, 6 other rules
	// (the one on Go's Read is about a library that does not exist yet, and the rule
	// on returning both takes its place in the count); 9 rules of Sum types.
	if counts[absence] != 29 {
		t.Errorf("%s: %d rules, want 29", absence, counts[absence])
	}
	if counts[sums] != 9 {
		t.Errorf("%s: %d rules, want 9", sums, counts[sums])
	}

	// Every must-fail case whose first diagnostic is of the families E05xx (absence and
	// errors) or E06xx (interfaces and unions) is named by a rule.
	paths, err := filepath.Glob("fail/*.err")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range paths {
		expected, _ := readCase(path)
		m := errorHeader.FindStringSubmatch(expected)
		if m == nil || m[1] < "E0500" || m[1] >= "E0700" {
			continue
		}
		name := strings.TrimSuffix(filepath.Base(path), ".err")
		if !named[name] && !unsafeNamed()[name] && !enumNamed()[name] && !panicNamed()[name] && !genericNamed()[name] {
			t.Errorf("the must-fail case %s (%s) belongs to no rule of the coverage table", name, m[1])
		}
	}
}

// sources keeps what the coverage tests have read.
var sources = map[string]string{}

func readCase(path string) (string, bool) {
	if text, ok := sources[path]; ok {
		return text, true
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}
	sources[path] = string(data)
	return string(data), true
}

// checkRules checks a table of rules: each has its cases or says why not, each case
// exists, each run case still holds the form it is named for, and each must-fail case
// has an expected diagnostic. It returns the must-fail cases the table names and the
// number of rules of each section.
func checkRules(t *testing.T, table []rule) (map[string]bool, map[string]int) {
	named := map[string]bool{}
	counts := map[string]int{}
	for _, r := range table {
		counts[r.section]++
		switch {
		case len(r.runs) == 0 && r.onlyFails == "":
			t.Errorf("%s: %s: no run case, and no reason why none is possible", r.section, r.rule)
		case len(r.fails) == 0 && r.onlyRuns == "":
			t.Errorf("%s: %s: no must-fail case, and no reason why none is possible", r.section, r.rule)
		case len(r.runs) != 0 && r.onlyFails != "", len(r.fails) != 0 && r.onlyRuns != "":
			t.Errorf("%s: %s: a reason for a missing case beside the case", r.section, r.rule)
		}
		for _, u := range r.runs {
			// A case is a file, or a directory with a `main.cb`: a program of several
			// packages, whose form the rule names in that file.
			text, ok := readCase(filepath.Join("run", u.file+".cb"))
			out := filepath.Join("run", u.file+".out")
			if !ok {
				text, ok = readCase(filepath.Join("run", u.file, "main.cb"))
				out = filepath.Join("run", u.file, "expect.out")
			}
			if !ok {
				t.Errorf("%s: %s: no run case %s", r.section, r.rule, u.file)
				continue
			}
			if _, ok := readCase(out); !ok {
				t.Errorf("%s: %s: the run case %s has no expected output", r.section, r.rule, u.file)
			}
			if !strings.Contains(text, u.text) {
				t.Errorf("%s: %s: the run case %s no longer holds %q", r.section, r.rule, u.file, u.text)
			}
		}
		for _, name := range r.fails {
			named[name] = true
			err := filepath.Join("fail", name+".err")
			if _, ok := readCase(filepath.Join("fail", name+".cb")); !ok {
				if _, ok := readCase(filepath.Join("fail", name, "expect.err")); !ok {
					t.Errorf("%s: %s: no must-fail case %s", r.section, r.rule, name)
					continue
				}
				err = filepath.Join("fail", name, "expect.err")
			}
			expected, ok := readCase(err)
			if !ok || !errorHeader.MatchString(expected) {
				t.Errorf("%s: %s: the must-fail case %s has no expected diagnostic", r.section, r.rule, name)
			}
		}
	}
	return named, counts
}
