package tests

import "testing"

const (
	rangeFuncs = "Loops: range over functions"
	forPresent = "Loops: the loop that runs while an optional holds a value"
)

// rangeFuncRules has a row for each thing that a loop over a function is held to: the
// shape of the function, what the statements in the body mean, the modes of the loop
// variables, what the body may do with the variables around it, the checks made while
// the program runs, and the package `iter`.
var rangeFuncRules = []bodyRule{
	{
		section: rangeFuncs, rule: "A loop ranges over a function that takes `yield` and returns nothing: the function is called once, the body of the loop is its `yield`, and the loop variables are the parameters of `yield`, none, one or two",
		accepts: []use{{"rangefunc_as_in_go", "for v := range upTo {"}, {"rangefunc_as_in_go", "for k, name := range pairs {"}, {"rangefunc_as_in_go", "for range upTo {"}, {"rangefunc_as_in_go", "for last = range count(4) {"}},
		fails: []string{
			"rangefunc_shape_of_the_function", "rangefunc_shape_of_yield", "loop_over_a_yield_with_a_clause", "rangefunc_method_that_returns_the_function",
			"rangefunc_more_variables_than_values", "rangefunc_borrowed_operand", "rangefunc_variable_never_used",
			"rangefunc_function_that_fails",
		},
	},
	{
		section: rangeFuncs, rule: "`break`, `continue` and `return` in the body mean what they mean in every loop: they reach the loops around the loop, also by a label, and a `return` returns from the function around the loop with its values, its error, or its results as they stand",
		accepts:     []use{{"rangefunc_as_in_go", "continue outer"}, {"rangefunc_as_in_go", "break loop"}, {"rangefunc_as_in_go", "return a + b, \"found\""}, {"rangefunc_results_and_type_parameters", "n += parse(w) or return"}, {"rangefunc_results_and_type_parameters", "return 7, clone(w)"}, {"rangefunc_return_kept_when_panic_follows", "return i * 10, \"returned\""}, {"rangefunc_return_kept_owned_values", "return Failed{why: \"the body returned an error\"}"}, {"rangefunc_return_from_failing_function", "return Buf{v}, v, []Buf{Buf{v + 10}, Buf{v + 20}}"}, {"rangefunc_return_seen_by_deferred_calls", "println(\"deferred reads\", n, s)"}, {"rangefunc_return_kept_result_set_on_some_ways", "return Guard{name: \"returned and lost to the panic\"}"}, {"rangefunc_return_by_name", "return out, last"}, {"rangefunc_return_by_name", "return (out)"}},
		onlyAccepts: "they are the statements of every loop, and each is refused where every loop refuses it; Go is the oracle of the cases `rangefunc_as_in_go`, `rangefunc_return_kept_when_panic_follows` and `rangefunc_return_seen_by_deferred_calls`",
	},
	{
		section: rangeFuncs, rule: "The loop variables are the parameters of `yield` with their modes: the default mode lends the value for the turn, `inout` lends it to be changed where it is, and `sink` gives it to the loop",
		accepts: []use{
			{"rangefunc_methods_and_modes", "best = clone(s)"}, {"rangefunc_methods_and_modes", "for s := range l.Each {"}, {"rangefunc_methods_and_modes", "out = append(out, xs)"},
			{"rangefunc_body_scope", "s = 0"}, {"rangefunc_body_scope", "row = append(row, 9)"},
		},
		fails: []string{
			"rangefunc_item_given_away", "rangefunc_item_written", "rangefunc_item_assigned_to_variable", "rangefunc_given_item_given_away_twice",
			"rangefunc_window_given_another_value",
		},
	},
	{
		section: rangeFuncs, rule: "The body is a function that does not escape: it uses the variables of the function around the loop where they are, reads them and changes them",
		accepts: []use{{"rangefunc_methods_and_modes", "long = append(long, s)"}, {"rangefunc_through_other_functions", "total += g(v)"}, {"rangefunc_body_scope", "e += j"}, {"rangefunc_element_changed_inside_plain_loop", "xs[i] += j"}, {"rangefunc_element_changed_inside_plain_loop", "m[k] = j"}},
		fails: []string{
			"rangefunc_variable_without_value_in_body",
			"rangefunc_result_first_assigned_in_body", "rangefunc_result_assigned_in_deferred_body", "rangefunc_body_replaces_what_a_plain_loop_walks",
		},
	},
	{
		section: rangeFuncs, rule: "The body may give a variable of the function around the loop away where it leaves the loop, or where the variable has a new value before the turn ends. The loop has the variable while it runs: what borrows from it is used for the last time before the loop, its address was not taken, and where the body uses the whole of which it gives a part away, all of it goes with the loop",
		accepts: []use{
			{"rangefunc_body_gives_away", "eat(f)"}, {"rangefunc_body_gives_away", "if v == 2 { return out }"}, {"rangefunc_body_gives_away", "f = open(\"second\")"}, {"rangefunc_body_gives_away", "break outer"},
			{"rangefunc_body_gives_away", "println(\"b is still\", p.b.name)"}, {"rangefunc_body_gives_away_to_others", "func named() (out []int) {"}, {"rangefunc_body_gives_away_to_others", "once(func() { eat(f) })"},
			{"rangefunc_body_gives_away_to_others", "r = use(a, bs)"}, {"rangefunc_body_gives_away_and_panics", "for v := range angry(n) {"}, {"rangefunc_body_gives_away_beside_an_address", "if v == 1 { return eat(*n) + v }"},
			{"rangefunc_body_gives_away_and_returns", "continue rounds"},
		},
		fails: []string{
			"rangefunc_body_gives_away_variable_around", "rangefunc_literal_in_body_takes_variable_around", "rangefunc_variable_given_away_used_after_loop",
			"rangefunc_body_gives_away_what_is_borrowed", "rangefunc_body_gives_away_what_has_an_address",
			"rangefunc_body_fills_what_was_empty",
		},
	},
	{
		section: rangeFuncs, rule: "The body gives a borrow or a window of the function around the loop another place, as the body of every loop does: a place that is still there when the turn ends. The loop is handed the borrow where it begins and hands it back at the end of each turn, so that of a borrow and one that is made from it, one of them for writing, only one goes on; a function literal, in the body or around the loop, gives it no other place, and one that has the borrow was called for the last time before the body gives it another",
		accepts: []use{
			{"rangefunc_body_leads_borrows", "cur = &*cur.next or { break }"}, {"rangefunc_body_leads_borrows", "xs = xs[1:]"}, {"rangefunc_body_leads_borrows", "a, b = ends(ns, i+1)"},
			{"rangefunc_body_leads_borrows", "e = &m[key] or { break }"}, {"rangefunc_body_leads_borrows_to_write", "p = &at(&xs, i+1)"}, {"rangefunc_body_leads_borrows_to_write", "v.n += v.rest[0]"},
			{"rangefunc_body_leads_borrows_and_panics", "return \"stopped at \" + p.name"}, {"rangefunc_borrow_led_by_the_last_turn", "w = &p.list[:]"},
			{"rangefunc_borrow_led_by_the_last_turn", "p = &q"}, {"rangefunc_borrow_led_before_the_loop", "last = &xs[1]"},
			{"rangefunc_borrow_led_on_past_a_literal", "show()\n\t\tif v == 1 {\n\t\t\tp = &b\n\t\t\tbreak"},
		},
		fails: []string{
			"rangefunc_borrow_around_given_another_place_in_body", "rangefunc_borrow_led_to_what_is_changed", "rangefunc_two_borrows_go_past_a_turn",
			"rangefunc_borrow_led_in_literal_in_body", "rangefunc_borrow_led_that_deferred_call_uses", "rangefunc_borrow_led_while_a_literal_has_it", "rangefunc_borrow_led_before_a_literal_is_done", "rangefunc_borrow_led_past_a_writing_literal", "rangefunc_borrows_led_together_beside_a_deferred_literal", "rangefunc_borrow_led_to_a_package_variable", "rangefunc_borrow_for_writing_led_to_what_is_read",
			"rangefunc_borrows_change_places",
		},
	},
	{
		section: rangeFuncs, rule: "The body gives a view of the function around the loop another value, a whole one or a field, and returns a view or a place from that function: what these borrow is there when the turn ends, and stays lent from then on. What the body does behind the last turn, or in one that does not return, finds nothing lent by a value that was not returned",
		accepts: []use{
			{"rangefunc_many_leads_of_one_turn", "cur3, one3 = &list4[v%2], list3[1]"},
			{"rangefunc_loop_that_only_reads_a_view", "t.b.n = 7"}, {"rangefunc_loop_that_only_reads_a_view", "eat(h.it)"}, {"rangefunc_loop_that_only_reads_a_view", "t.a.key = t.a.key[v:]"}, {"rangefunc_index_that_leads_elsewhere", "p = &xs[v]"},
			{"rangefunc_index_that_leads_elsewhere", "for p := &xs[0]; len(p.list) < 3; grow(&p) {"}, {"rangefunc_view_behind_a_borrow", "w[v].at = old"}, {"rangefunc_view_behind_a_borrow", "w = &more[:]"},
			{"rangefunc_borrow_of_a_view_led_on", "cur.key = cur.rows[1-v].key"}, {"rangefunc_borrow_of_a_view_led_on", "cur = &own.it"}, {"rangefunc_borrow_of_a_view_led_on", "p = &rows[v%2]"},
			{"rangefunc_given_back_to_a_led_view", "cur.key = cur.key[v+1:]"}, {"rangefunc_given_back_to_a_led_view", "cur.key = k[v:]"}, {"rangefunc_given_back_to_a_led_view", "here := cur"},
			{"rangefunc_loops_in_each_other_lead_views", "most = best.n"}, {"rangefunc_loops_in_each_other_lead_views", "all[0] = Page{rows: part, key: b[v:]}"}, {"rangefunc_loops_in_each_other_lead_views", "cur = &other"},
			{"rangefunc_given_behind_a_led_borrow", "w[0].key = b[2:]"}, {"rangefunc_given_behind_a_led_borrow", "cur.rows = rows[1:]"}, {"rangefunc_given_behind_a_led_borrow", "cur.kids = low"},
			{"rangefunc_given_behind_a_led_borrow", "low = append(low, Twig{kids: none, key: b[v:]})"},
			{"rangefunc_body_leads_views", "last = Row{Key: last.Key[1:], n: v}"}, {"rangefunc_body_leads_views", "p.first = b[v:]"}, {"rangefunc_body_leads_views", "at = row(b, v)"},
			{"rangefunc_body_leads_views", "p = Pick{at: xs[v], seen: v}"}, {"rangefunc_body_returns_views", "return last"}, {"rangefunc_body_returns_places", "return best"},
			{"rangefunc_body_returns_places", "return at"}, {"rangefunc_body_returns_places", "return xs[j]"},
			{"rangefunc_body_returns_places", "xs[i].name += \"!\""}, {"rangefunc_body_returns_several", "return xs[v], Row{Key: b[v:], n: v}"}, {"rangefunc_body_returns_borrows_and_panics", "panic(\"after the last turn\")"},
			{"rangefunc_view_follows_another", "old = last"}, {"rangefunc_view_follows_another", "all.rows = append(all.rows, Row{Key: b[v:], n: v})"}, {"rangefunc_borrow_led_by_the_last_turn", "last = Pick{at: q, n: v}"},
			{"rangefunc_borrow_led_before_the_loop", "b = a"}, {"rangefunc_view_led_on_as_the_loop_ends", "last = Row{key: d, n: v}\n\t\t\treturn"},
		},
		fails: []string{
			"rangefunc_led_into_a_view_of_the_turn", "rangefunc_given_behind_a_led_borrow", "rangefunc_list_of_its_own_type_behind_a_led_borrow",
			"rangefunc_view_led_to_what_ends_with_the_turn", "rangefunc_view_given_a_window_of_the_turn", "rangefunc_map_handle_ends_with_the_turn", "rangefunc_deferred_copy_of_a_view_of_the_turn", "rangefunc_view_given_through_a_borrow", "rangefunc_list_of_a_view_changed", "rangefunc_taken_from_behind_a_led_borrow", "rangefunc_leaves_with_what_a_led_view_borrows", "rangefunc_view_led_to_what_is_changed", "rangefunc_view_led_while_a_function_value_has_it",
			"rangefunc_body_returns_what_ends_with_the_turn", "rangefunc_body_returns_no_place_of_the_parameter", "rangefunc_body_returns_a_place_beside_another_use",
			"rangefunc_view_follows_one_of_what_is_changed", "rangefunc_view_written_through_a_led_borrow",
		},
	},
	{
		section: rangeFuncs, rule: "A `defer` statement in the body puts its call off until the function around the loop returns, with those of that function, the last one first. What the call uses is still there then: a value that it takes over, what an argument copied, and what lies in a variable of the function; nothing that the turn declares or that the loop lends for it",
		accepts: []use{
			{"rangefunc_body_defers", "defer println(\"inner\", v, w)"}, {"rangefunc_body_defers", "break outer"}, {"rangefunc_body_defers", "names = append(names, name)"},
			{"rangefunc_body_defers", "defer f.Close()"}, {"rangefunc_body_defers", "defer rows(\"window\", xs[v:])"}, {"rangefunc_body_defers", "note += \".\""},
			{"rangefunc_body_defers", "defer func(one sink T, k int) { println(\"own\", k) }(one, k)"}, {"rangefunc_body_defers_and_panics", "if v == 0 && recover() != none {"},
			{"rangefunc_body_defers_and_panics", "panic(\"in a call\")"}, {"rangefunc_body_defers_in_a_loop_of_its_own", "defer say(\"deferred\", v*10+i)"},
			{"rangefunc_body_defers_in_a_loop_of_its_own", "defer say(\"before the panic\", v*10+i)"}, {"rangefunc_body_defers_and_the_loop_panics", "defer say(\"in the body\", len(xs[v:]))"},
			{"rangefunc_body_defers_and_the_loop_panics", "defer say(\"behind a break\", len(xs[v:]))"},
			{"rangefunc_deferred_call_leaves_the_loop", "defer show(b)"}, {"rangefunc_deferred_call_leaves_the_loop", "break outer"},
			{"rangefunc_deferred_call_leaves_the_loop", "defer sizes(some, 10*i+j)"}, {"rangefunc_deferred_call_uses_led_borrow", "defer mark(&p, 10*i+v)"},
			{"rangefunc_code_never_reached", "defer func() { p.list = []int{v} }()"}, {"rangefunc_code_never_reached", "more(&xs[1])"}, {"rangefunc_code_never_reached", "defer func() { _ = recover() }()"}, {"rangefunc_code_never_reached", "println(\"on and on\")"},
			{"rangefunc_deferred_call_in_the_last_turn", "defer grow(&p)"}, {"rangefunc_deferred_call_in_the_last_turn", "defer grow(&q.a)"}, {"rangefunc_window_of_an_outer_turn", "defer set(&w, 70)"},
			{"rangefunc_gives_away_views_beside_calls", "defer done(rows)"}, {"rangefunc_defers_a_window_of_the_turn", "defer show(tail(same(cells[i:])))"}, {"rangefunc_defers_a_call_with_a_found_interface_value", "defer plain(all[0].held)"}, {"rangefunc_defers_a_call_with_a_found_interface_value", "defer b.Show2()"}, {"rangefunc_defers_a_window_of_the_turn", "defer show(same(r.cells))"}, {"lending_map_by_its_handle_goes_on", "defer show(\"deferred\", tags)"}, {"rangefunc_map_and_view_go_on_past_the_turn", "defer show(same(v.m))"}, {"rangefunc_map_and_view_go_on_past_the_turn", "defer b.show()"}, {"rangefunc_map_and_view_go_on_past_the_turn", "last = counts(same(v.m))"},
		},
		fails: []string{
			"rangefunc_deferred_call_uses_the_turn", "rangefunc_deferred_call_holds_what_is_changed", "rangefunc_deferred_call_takes_variable_over",
			"rangefunc_deferred_call_beside_one_that_takes_over", "rangefunc_deferred_call_on_the_way_of_a_panic", "rangefunc_deferred_call_changes_what_is_returned",
			"rangefunc_deferred_call_undoes_a_led_borrow", "rangefunc_deferred_calls_take_turns", "rangefunc_deferred_literal_takes_over_in_body", "rangefunc_deferred_literal_gives_result_away",
			"rangefunc_deferred_call_of_an_earlier_turn", "rangefunc_defers_a_view_of_a_variable", "rangefunc_defers_a_view_of_a_found_interface_value",
		},
	},
	{
		section: rangeFuncs, rule: "What the loop ranges over is computed once and held for the loop: the receiver of `s.All` stays lent until the loop has ended, so the body does not change it, a `mutating func` is called by the loop alone, and what a sequence captured is the sequence's until the loop has ended",
		accepts: []use{{"rangefunc_methods_and_modes", "for i, s := range l.All {"}, {"rangefunc_iter", "for v := range fib {"}},
		fails: []string{
			"rangefunc_body_changes_what_the_loop_lends", "rangefunc_body_changes_what_the_loop_lends_copy_items",
			"rangefunc_receiver_changed_by_method_ranged_over", "rangefunc_loop_inside_loop_over_same_function",
			"rangefunc_body_changes_what_the_sequence_reads", "rangefunc_body_uses_what_the_sequence_changes",
			"rangefunc_function_assigned_in_body",
		},
	},
	{
		section: rangeFuncs, rule: "The function is checked while the program runs: one that calls `yield` after it returned false or after the body panicked, and one that recovers a panic of the body and returns, is stopped with Go's words",
		accepts:     []use{{"rangefunc_continued_after_end", "yield(2)"}, {"rangefunc_body_panic_recovered", "panic(\"the body panics\")"}, {"rangefunc_continued_after_body_panic", "if e := r.(runtime.Error) {"}, {"rangefunc_failed_check_recovered", "recover()"}},
		onlyAccepts: "the checks are made while the program runs: each of the four run cases ends in one",
	},
	{
		section: rangeFuncs, rule: "The block of the loop is a scope of its own inside that of the loop variables, and the body is a function that the function ranged over calls: a loop variable may be declared again in the block, and `recover`, which would yield none in the body, is reported there",
		accepts: []use{{"rangefunc_body_scope", "v := v * 10"}},
		fails:   []string{"rangefunc_recover_in_body"},
	},
	{
		section: rangeFuncs, rule: "What the function that is ranged over holds is freed, and its deferred calls run, when the loop is left: by its end, by `break`, by a `return` in the body or by a panic in the body",
		accepts:     []use{{"rangefunc_through_other_functions", "defer println(\"  deferred in the sequence\")"}, {"rangefunc_through_other_functions", "panic(\"in the body\")"}, {"rangefunc_return_from_failing_function", "return Err{Buf{v + 100}}"}},
		onlyAccepts: "freeing is not written by the program, so no program can get it wrong: the run case prints each cleanup, and the sanitizer suite runs it with its leak checker",
	},
	{
		section: rangeFuncs, rule: "In a function with type parameters a loop ranges over a function type written with them, and over a type parameter whose core type is such a function type; a function with type parameters is ranged over with its type arguments written",
		accepts: []use{{"rangefunc_results_and_type_parameters", "func Sum[T int | float64](seq func(yield func(T) bool)) T {"}, {"rangefunc_results_and_type_parameters", "func Has[T comparable, F ~func(yield func(T) bool)](seq F, want T) bool {"}},
		fails:   []string{"rangefunc_function_with_type_parameters"},
	},
	{
		section: rangeFuncs, rule: "The package `iter` comes with cb and names the two types of sequences, `iter.Seq[V]` and `iter.Seq2[K, V]`, each a `mutating func`: a sequence may have a state of its own, and sequences are made of sequences; `iter.Pull` waits for a later version",
		accepts: []use{{"rangefunc_iter", "func Fib() iter.Seq[int] {"}, {"rangefunc_iter", "func Enumerate(words sink []string) iter.Seq2[int, string] {"}, {"rangefunc_through_other_functions", "func Filter[V any](seq sink iter.Seq[V], keep sink func(V) bool) iter.Seq[V] from seq {"}},
		fails:   []string{"rangefunc_iter_names"},
	},
	{
		section: rangeFuncs, rule: "A function to range over is named, not called: a call of it without arguments, as Go writes for a method that returns the function, is answered with the name alone as the fix, where a loop ranges over it and where it is passed as a sequence",
		accepts: []use{{"container_set_sequences", "for n := range odd.All {"}, {"container_set_sequences", "same := Collect(odd.All)"}},
		fails:   []string{"rangefunc_method_called_where_ranged_over", "rangefunc_method_called_where_passed"},
	},
}

// forPresentRules has a row for each thing that `for v := x { ... }` is held to.
var forPresentRules = []bodyRule{
	{
		section: forPresent, rule: "`for v := x { ... }` runs while an optional holds a value: x is computed before each turn, `v` is what it holds, and the loop ends at the first turn that finds nothing; x is any expression of an optional type, and `break`, `continue` and labels work as in every loop",
		accepts: []use{{"forpresent_loop", "for v := c.Next() {"}, {"forpresent_loop", "for w := pop(&words) {"}, {"forpresent_loop", "for k := left {"}, {"forpresent_loop", "for v := m[\"a\"] {"}},
		fails: []string{
			"forpresent_operand_always_there", "forpresent_type_parameter", "forpresent_count_of_values",
			"forpresent_assigned_not_declared", "forpresent_literal_in_header", "forpresent_variable_never_used",
			"forpresent_unsafe_in_header", "forpresent_unsafe_in_header_of_many_lines", "forpresent_not_a_loop_with_three_clauses",
		},
	},
	{
		section: forPresent, rule: "The value is taken out of a variable of a move type, so each turn leaves in it what the next turn finds; `_` only asks, and `&` borrows what the optional holds for the turn",
		accepts: []use{{"forpresent_loop", "cur = take(&n.next)"}, {"forpresent_loop", "for _ := head {"}, {"forpresent_borrowed", "for n := &head {"}},
		fails: []string{
			"forpresent_moved_in_earlier_turn", "forpresent_operand_used_after_loop", "forpresent_borrow_changed_in_body",
			"forpresent_cleanup_kept_whole", "forpresent_borrow_of_no_place",
		},
	},
	{
		section: forPresent, rule: "A result is no operand of the loop, which would end at the first error and drop it: the error is handled with `or`, in the header where the value is an optional, and in the body of a loop without a header where it is not",
		accepts: []use{{"forpresent_or_in_header", "for v := maybe(&n) or return {"}, {"forpresent_or_in_header", "for v := maybe(&n) or { break } {"}, {"forpresent_or_in_header", "v := next(&n) or { break }"}},
		fails:   []string{"forpresent_on_result"},
	},
}

// TestEveryRuleOnRangeOverFunctionsHasItsCases checks the table of loops over
// functions as the tables of generics are checked, with the cases named `rangefunc_`.
func TestEveryRuleOnRangeOverFunctionsHasItsCases(t *testing.T) {
	rulesHaveTheirCases(t, rangeFuncRules, "rangefunc_", "of loops over functions")
}

// TestEveryRuleOnTheLoopOverAnOptionalHasItsCases checks the table of the loop that
// runs while an optional holds a value, with the cases named `forpresent_`.
func TestEveryRuleOnTheLoopOverAnOptionalHasItsCases(t *testing.T) {
	rulesHaveTheirCases(t, forPresentRules, "forpresent_", "of the loop over an optional")
}
