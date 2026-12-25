package tests

import "testing"

const (
	lendClause = "Results that borrow: the `from` clause"
	lendInside = "Results that borrow: inside the function"
	lendCalls  = "Results that borrow: the call is a place"
	lendHeld   = "Results that borrow: how long the source stays lent"
	lendValues = "Results that borrow: function types and function values"
)

// lendingRules has a row for each thing that a function which lends its caller a place is held
// to: what may be lent, what the function may return, what the caller does with the place, and
// how long the source stays lent. The results that are function values and borrow have a table of
// their own.
var lendingRules = []bodyRule{
	{
		section: lendClause, rule: "A declared function or method with one result that has no name may end its signature with `from p`. The result is then a place in what `p` names: `p` itself, a field, an element, an entry of a map, what a pointer owns, or a window of a slice",
		accepts: []use{
			{"lending_places", "func (d drawing) Title() string from d { return d.title }"}, {"lending_places", "func (d drawing) Best() part from d { return *d.best }"},
			{"lending_places", "func (d drawing) Self() drawing from d { return d }"}, {"lending_places", "func (d inout drawing) RestRef() []int from d { return d.rest[1:3] }"},
			{"lending_optional_places", "func (t inout table) NamedRef(name string) entry? from t { return t.names[name] }"},
		},
		fails: []string{"from_on_named_result", "from_on_several_results", "from_clause_in_the_wrong_place", "lending_clause_refused_is_told_once", "lending_pointer_and_place", "from_on_function_type", "from_on_function_literal", "from_several_parameters"},
	},
	{
		section: lendClause, rule: "A function may lend a place or nothing, with `T?`, and a place or an error, with `T ! E`. The error is a value of its own, which the caller gets. An optional that can also fail waits for a later version",
		accepts: []use{
			{"lending_optional_places", "func firstOf(t table, name string) entry? from t {"},
			{"lending_optional_places_of_move_types", "func (t table) Link() entry? from t {"}, {"lending_or_failing", "func (s inout store) Cell(i int, j int) string ! missing from s {"},
			{"lending_windows_and_loops", "func (p page) Must(i int) []int ! error from p {"},
		},
		fails: []string{"from_on_function_that_fails"},
	},
	{
		section: lendClause, rule: "The result can be written through where `p` is `inout`, and is lent for reading where `p` is in the default mode. A function that lends for writing does not hand on what was lent to it for reading",
		accepts: []use{
			{"lending_places", "d.PartRef(0).at = point{x: 100, y: 200}"}, {"lending_places", "d.SizeRef() = point{x: 31, y: 40}"},
			{"lending_places", "swap(&d.PartsRef()[0], &p2)"}, {"lending_through_conversions", "t.Row2(1)[1] = 8"},
		},
		fails: []string{"lending_written_through_a_reading_call", "lending_read_through_a_writing_call", "lending_interface_parameter"},
	},
	{
		section: lendClause, rule: "A result whose type is a type parameter is the place that holds a value of it, for every type that the parameter stands for: a slice that can grow, a function that is called and given another value. A declared slice is a window. In a body with type parameters a window is no such place",
		accepts: []use{
			{"lending_with_type_parameters", "from"}, {"lending_places_that_hold_functions", "Mut(&fs, 0) = func(n int) int { return 0 }"},
			{"lending_places_that_hold_functions", "l.Last() = func(n int) int { return n * 3 }"},
		},
		fails: []string{"lending_window_for_a_type_parameter"},
	},
	{
		section: lendInside, rule: "`return` lends a place of `p`, with no `&`. A value of the function's own, a copy of a place, and a place of another parameter are refused, and the message shows where the copy was made. An empty window is written `[]T{}`",
		accepts: []use{
			{"lending_places", "p := &d.parts[i]\n\t\treturn p"}, {"lending_windows_and_loops", "return []int{}"},
			{"lending_optional_places", "if e := &t.Find(a) {\n\t\treturn e\n\t}"},
		},
		fails: []string{"lending_no_place_of_the_parameter", "lending_what_the_function_makes", "lending_value_of_a_loop", "lending_value_made_around_a_place", "lending_place_given_after_the_return", "lending_copied_variable_that_changes"},
	},
	{
		section: lendInside, rule: "The body of a loop over a function leaves the function with `none`, with an error or by `or return`. A place is returned after the loop",
		accepts: []use{
			{"lending_and_a_loop_that_is_left", "for i := range count { if i > k { return none } }; return xs[k]"}, {"lending_and_a_loop_that_is_left", "x := may(i) or return"},
		},
		fails: []string{"lending_returned_from_a_loop_over_a_function"},
	},
	{
		section: lendInside, rule: "What the function sees through `&x.(I)`, where `I` is an interface type, is a value of its own, and so is a variable of an interface type that shows a place: neither is returned, and nothing that is reached in them. The place of a type that is no interface is asked of `x` itself, and lent",
		accepts: []use{
			{"interface_view_and_what_it_leads_to", "if r := &h.first.(small) {\n\t\treturn r\n\t}"},
			{"interface_view_and_what_it_leads_to", "if r := &x.(small) {\n\t\t\treturn r\n\t\t}"},
		},
		fails: []string{"lending_view_returned"},
	},
	{
		section: lendInside, rule: "The function is lent the caller's place itself, also where `p` has a type that is copied everywhere else. A parameter in the default mode is therefore not assigned, and a slice moves its ends and is given no other elements",
		accepts: []use{{"lending_what_is_made_for_the_call", "xs = xs[n:]\n\treturn xs"}, {"view_of_a_slice_that_moved_its_ends", "rows = rows[1:]\n\treturn Of[[]int]{x: rows[0]}"}, {"view_of_a_slice_that_moved_its_ends", "s = s[1:]\n\treturn s[0]"}},
		fails:   []string{"lending_parameter_given_another_value"},
	},
	{
		section: lendInside, rule: "A function that lends does not recover from a panic: after a recovery there would be no place to return",
		accepts: []use{{"lending_and_panics", "panic(\"no such row\")"}},
		fails:   []string{"lending_function_that_recovers"},
	},
	{
		section: lendInside, rule: "A place that is returned where the signature has no clause would be moved out of the caller's value: the message offers the clause. A function value that is kept in a field is returned as a literal that calls it",
		accepts: []use{{"lending_places_that_hold_functions", "return func(n int) int { return b.hooks[i](n) }"}},
		fails:   []string{"lending_clause_offered", "lending_handed_on_without_clause", "lending_function_kept_in_a_field"},
	},
	{
		section: lendInside, rule: "`return x or { ... }`, where the block leaves, lends what `x` holds, where it is, for every type: an entry of a map, an optional, what an interface value holds. The block may lend another place with a `return` of its own, and gives no value",
		accepts: []use{
			{"lending_behind_a_block_that_leaves", "return t.by[k] or { panic(\"no such row\") }"}, {"lending_behind_a_block_that_leaves", "return t.opt or { return t.def }"},
			{"lending_behind_a_block_that_leaves", "return t.n[k] or { return t.zero }"}, {"lending_behind_a_block_that_leaves", "return t.held.(row) or { return t.def }"},
			{"lending_behind_a_block_that_leaves", "return m[k] or { panic(\"no key\") }"},
		},
		fails: []string{"lending_or_block_that_does_not_leave", "lending_or_of_another_place", "lending_place_that_may_be_absent"},
	},
	{
		section: lendInside, rule: "A function value that borrows is returned where all that it borrows from is a place of `p`: a local borrow or a window of one, what another call lends of `p`, or a borrow that was given several of them",
		accepts: []use{
			{"lending_function_values_through_a_borrow", "return t.At(i).Show()"}, {"lending_function_values_through_a_borrow", "r := &t.rows[i]\n\treturn r.Show()"},
			{"lending_function_values_through_a_borrow", "return from(w)"},
			{"lending_function_values_through_a_borrow", "if r := t.Find(name) {\n\t\treturn r.Show()\n\t}"},
		},
		fails: []string{"lending_function_value_of_another_value"},
	},
	{
		section: lendCalls, rule: "Behind an `or` whose block leaves, what a call lends is the place, for every type and every type that a type parameter stands for. Where the block gives a value to use instead, the expression is a value, of a type that is copied",
		accepts: []use{
			{"lending_written_behind_or", "(s.At(i) or { return false }) = v"}, {"lending_written_behind_or", "(s.Mark(i) or { return false }).y += 2"},
			{"lending_written_behind_or", "(s.Must(i) or return) = v"}, {"lending_written_behind_or", "swap(&(s.At(i) or { return }), &v)"},
		},
		fails: []string{"assign_behind_or"},
	},
	{
		section: lendCalls, rule: "The call stands for the place: it is read, lent, assigned, ranged over, and never moved from",
		accepts: []use{
			{"lending_elements_in_a_loop_over_them", "at(&xs, i) = x * 2"},
			{"lending_places", "move(&d.PartRef(1), 1000)"}, {"lending_beside_other_uses", "for _, c := range &g.RowRef(0) {"},
			{"lending_beside_other_uses", "switch g.At(1, 0).name {"},
			{"lending_to_interface_parameters", "show(d.At(0))"}, {"lending_to_interface_parameters", "grow(&d.Ref(1), 2)"},
			{"lending_exchanged_and_far_away", "swap(&r.kids[0], &r.kids[1])"}, {"lending_exchanges_through_a_borrow", "k[0], k[1] = k[1]+10, k[0]+10"},
		},
		fails: []string{"lending_moved_out", "lending_called_on_by_a_consuming_method"},
	},
	{
		section: lendCalls, rule: "A declared slice that a call lends is a window: its elements are written, it does not grow and is given no other slice. A variable that is bound to it is given another window, also what a call lends whose result has the type of a type parameter",
		accepts: []use{
			{"lending_through_conversions", "t.Row2(1)[1] = 8"}, {"lending_exchanged_and_far_away", "m := &b.Nums()\n\tswap(&m[0], &m[2])"},
			{"lending_windows_given_another_place", "w := At(xs, 0)\n\tprintln(len(w))\n\tw = At(xs, 1)"}, {"lending_windows_given_another_place", "w = xs[2][1:]"},
		},
		fails: []string{"lending_window_given_another_slice", "lending_window_variable_takes_no_place", "lending_window_kept_while_its_source_changes"},
	},
	{
		section: lendCalls, rule: "A variable that is declared from the call is bound to the place: for reading, or for writing where the call has an `&` before it. A value of a copy type is copied without the `&`. The variable is given another place with `=`, and no value of its own",
		accepts: []use{
			{"lending_places", "s := d.Size()\n\td.size.x = 0"}, {"lending_places", "q := &d.PartRef(0)"},
			{"lending_to_variables_given_another_place", "cur = &cur.kid(0)"},
		},
		fails: []string{"lending_written_through_a_reading_call", "lending_reader_given_a_value"},
	},
	{
		section: lendCalls, rule: "What may be absent is taken out where the call is, with `or`, `if` or a loop. The block of an `or` leaves, unless the value is of a copy type. The optional itself is held only where the value is copied",
		accepts: []use{
			{"lending_optional_places", "r := &t.FindRef(\"two\") or { return }"}, {"lending_optional_places", "println(t.Count(\"a\") or { 0 }, t.Count(\"b\") or { 7 })"},
			{"lending_windows_and_loops", "for r := &p.NextRow() {"},
		},
		fails: []string{"lending_not_taken_out", "lending_asked_as_a_condition", "lending_with_a_second_value", "lending_optional_assigned"},
	},
	{
		section: lendCalls, rule: "A source that no variable holds, or that is made for the call, lives to the end of the statement: what is lent of it is used there, and no variable is bound to it. A slice that is spread over a `...` parameter is lent where it is",
		accepts: []use{
			{"lending_places", "println(make1().Title(), make1().Part(1).name, len(make1().Parts()))"},
			{"lending_what_is_made_for_the_call", "y := &last(xs...)"}, {"lending_what_is_made_for_the_call", "println(last(1, 2, 3))"},
		},
		fails: []string{"lending_from_a_value_without_a_name"},
	},
	{
		section: lendHeld, rule: "What the clause names stays lent, all of it, from the call to the last use of the place. It is not changed, moved or freed in that time, and it is not reached at all while the place is written through",
		accepts: []use{
			{"lending_to_variables_given_another_place", "a := &l.at(0)\n\ta = \"a new one that is long\"\n\tb := &l.at(1)"},
			{"lending_beside_other_uses", "add := func(n int) { c.kids = append(c.kids, n) }"},
			{"lending_values_copied_at_once", "s.Push(s.Top())"}, {"lending_values_copied_at_once", "s.items = append(s.items, s.Top())"},
			{"lending_exchanged_and_far_away", "a := &d.left.x.x.x.x.x.x.x.x.x.Name()\n\tb := &d.right.x.x.x.x.x.x.x.x.x.Name()"},
		},
		fails: []string{"lending_source_used_while_lent", "lending_borrow_used_after_change", "lending_grown_through_two_calls", "lending_two_arguments_that_overlap", "lending_two_places_for_one_statement", "lending_two_places_read_through_a_writing_call"},
	},
	{
		section: lendHeld, rule: "A deferred call that is lent the place keeps the source lent until the function returns, and a function literal that uses it does so until its own last use",
		accepts: []use{{"lending_beside_other_uses", "defer rename(&g.At(0, 0), \"renamed at the end\")"}, {"lending_beside_other_uses", "defer show(g.RowRef(0)[0])"}},
		fails:   []string{"lending_to_deferred_calls_and_literals", "lending_place_changed_by_a_deferred_call"},
	},
	{
		section: lendHeld, rule: "A source that is `inout`, and that a cell can be reached from, is held alone also where the place is only read, since what a cell guards changes through a borrow for reading. What a raw pointer leads to is no such cell, for no function lends a place behind one",
		accepts: []use{
			{"lending_beside_a_type_without_cells", "s := &b.at()\n\tprintln(b.n)\n\tprintln(s)"}, {"lending_beside_a_raw_pointer", "r := &name(&h)\n\tprintln(h.q)\n\tprintln(r)"},
		},
		fails: []string{"lending_beside_a_cell"},
	},
	{
		section: lendHeld, rule: "A borrow is an address that is never null, for a type without size too, and an optional of one is the address with null for `none`. A panic in the function, or while the place is lent, leaves the source whole",
		accepts:     []use{{"lending_places_without_size", "if n := &b.Find(1) {"}, {"lending_and_panics", "panic(\"while the place is lent\")"}},
		onlyAccepts: "it is about what a program does while it runs; the run suite under the address sanitizer and its leak checker sees a wild read, and a value freed twice or never",
	},
	{
		section: lendValues, rule: "A function type and a function literal may end with the clause, as a declaration may, and name the one parameter that the result borrows from. The clause is a part of the type: two function types are the same only where their results borrow from the same parameter in the same way",
		accepts: []use{
			{"lending_through_function_values", "func pick(es []Entry, f func(es []Entry, i int) Entry from es) string { return f(es, 1).name }"},
			{"lending_through_function_values", "println(pick2(es, func(es []Entry, i int) Entry from es { return es[i-1] }))"},
			{"lending_through_function_values", "pick4(es, nth2[Entry], func(e Entry) { println(e.name) })"},
			{"function_type_with_a_clause_in_a_literal", "func() {\n\t\tvar f func(b []Entry) Entry from b ="}, {"function_type_with_a_clause_in_a_literal", "for i := range two {\n\t\tvar f func(b []Entry, i int) Entry from b ="},
		},
		fails: []string{"from_on_function_type", "function_types_that_borrow_otherwise"},
	},
	{
		section: lendValues, rule: "A literal with the clause lends a place of the parameter that the clause names, by the rules on declared functions. What it captured belongs to the function around it, and is no such place",
		accepts: []use{{"lending_through_function_values", "func(es []Entry, i int) Entry from es { return es[i-1] }"}},
		fails:   []string{"function_literal_lends_no_place"},
	},
	{
		section: lendValues, rule: "A call through a function value lends as a call by name does: the result is the place itself, it is written through where the type takes the parameter with `inout`, and the argument stays lent for as long as it is used. A method is a value where its result does not borrow from the receiver",
		accepts: []use{
			{"lending_through_function_values", "f(&es, 0).hits += 4"}, {"lending_through_function_values", "if e := &f(es, \"a\") { println(e.hits) }"},
			{"lending_through_function_values", "f := c.of"}, {"from_function_values", "for x := range f(s) { println(x) }"},
		},
		fails: []string{"lending_through_a_function_value_misused", "lending_through_function_values_and_changed", "from_function_as_value"},
	},
}

// TestEveryRuleOnLendingHasItsCases checks the table of results that borrow as the tables of
// generics are checked, with the cases named `lending_`.
func TestEveryRuleOnLendingHasItsCases(t *testing.T) {
	rulesHaveTheirCases(t, lendingRules, "lending_", "of results that borrow")
}
