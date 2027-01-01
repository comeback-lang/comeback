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
		section: lendClause, rule: "A declared function or method whose results have no names may end its signature with `from p`. A result is then a place in what `p` names: `p` itself, a field, an element, an entry of a map, what a pointer owns, or a window of a slice",
		accepts: []use{
			{"lending_places", "func (d drawing) Title() string from d { return d.title }"}, {"lending_places", "func (d drawing) Best() part from d { return *d.best }"},
			{"lending_places", "func (d drawing) Self() drawing from d { return d }"}, {"lending_places", "func (d inout drawing) RestRef() []int from d { return d.rest[1:3] }"},
			{"lending_optional_places", "func (t inout table) NamedRef(name string) entry? from t { return t.names[name] }"},
		},
		fails: []string{"from_on_named_result", "from_on_several_results", "from_clause_in_the_wrong_place", "lending_clause_refused_is_told_once", "from_without_its_result", "lending_pointer_and_place", "from_on_function_type", "from_on_function_literal", "from_several_parameters"},
	},
	{
		section: lendClause, rule: "Among several results, one whose type is copied is a value of the caller's own, a view borrows, and each other is a place of its own; one of them at least borrows. An error may stand behind the list, as `(A, B) ! E`. An optional and a function value do not stand among them yet",
		accepts: []use{
			{"lending_several_results", "func (t inout Tree) Sides() (Node, Node) from t { return t.left, t.right }"}, {"lending_several_results", "func (t Tree) Look() (Node, int, []byte) from t { return t.right, t.count, t.bytes[1:] }"},
			{"lending_several_results", "func (p inout Pair[A, B]) Parts() (A, B) from p { return p.a, p.b }"}, {"lending_several_results", "inout Sides() (Node, Node) from receiver"},
			{"view_among_several_results", "func next(b []byte) (Row, []byte) from b {"},
			{"lending_one_of_several_results_that_may_fail", "a, b := cut(r.cells, xs) or { return xs }"},
		},
		fails: []string{"from_on_several_results", "lending_several_results_misused", "lending_several_results_told_once"},
	},
	{
		section: lendClause, rule: "`from (a, b)` lists parameters that a result may borrow from. The order of the names says nothing, each stands there once, and a function value that is taken over stands alone. A result is lent for writing where every one of them is `inout`",
		accepts: []use{
			{"lending_from_several_parameters", "func longer(a []int, b []int) []int from (a, b) {"}, {"lending_from_several_parameters", "func busier(a inout Entry, b inout Entry) Entry from (a, b) {"},
			{"lending_from_several_parameters", "func (e Entry) among(others []Entry, name string) Entry ! Missing from (e, others) {"},
			{"lending_from_several_parameters", "func zip(a []int, b []int) (iter.Seq2[int, int]) from (a, b) {"}, {"lending_from_several_parameters", "Choose(other Entry) Entry from (receiver, other)"},
			{"lending_from_several_parameters", "type Pick func(a []int, b []int) []int from (a, b)"},
			{"lending_from_several_parameters", "func inOrder(a inout []int, b inout []int) ([]int, []int) from (a, b) {"},
			{"lending_lists_with_type_parameters", "func parts[T any](x Box[T], y []T) ([]T, T, int) from (x.list, x.a, y) {"}, {"lending_lists_with_type_parameters", "list(a []T, b []T) ([]T, []T) from (a, b)"},
		},
		fails: []string{"from_several_parameters", "lending_beside_the_list", "lending_from_another_variable", "from_clause_written_wrong", "lending_lists_with_type_parameters_held"},
	},
	{
		section: lendClause, rule: "A string is lent from where a string lies, as an element of `[]string`. None refers to the bytes that it is made from, so a clause for a string is refused where nothing that it names holds one: a string is copied freely, and nothing would keep the bytes lent for as long",
		accepts: []use{{"lending_a_field", "func (r inout reader) line(i int) string from r.log { return r.log[i] }"}},
		fails:   []string{"lending_a_string_made_of_bytes"},
	},
	{
		section: lendClause, rule: "A name in the clause may lead to a field: `from r.buf`. The fields on the way are fields of structs, with no pointer, index or call between them. Inside, what is returned comes from that field; at the call that field alone stays lent. The path is a part of the type of the function. Where the clause names the whole and everything that is returned lies in one field, a change beside it is told with that field",
		accepts: []use{
			{"lending_a_field", "func (r reader) pending() []byte from r.buf { return r.buf[r.r:r.w] }"}, {"lending_a_field", "func (r inout reader) free() []byte from r.buf { return r.buf[r.w:] }"},
			{"lending_a_field", "func (r reader) both() ([]byte, []string) from (r.buf, r.log) { return r.pending(), r.log[:] }"}, {"lending_a_field", "func pick(r reader, b []byte, own bool) []byte from (r.buf, b) {"},
			{"lending_a_field", "func (c conn) head() []byte from c.buf { return c.pending() }"}, {"lending_a_field", "func (s server) head() []byte from s.first.buf { return s.first.head() }"},
			{"lending_a_field", "rest(r reader) []byte from r.buf\n}"}, {"lending_a_field", "func through(c rested, f func(r reader) []byte from r.buf) {"},
			{"lending_a_field", "fill(&r.r, r.pending())"},
		},
		fails: []string{"lending_a_field_returned", "from_a_field_through_a_borrow", "lending_a_field_held", "lending_the_whole_beside_a_changed_field", "lending_the_whole_where_it_is_needed", "lending_a_field_misnamed", "lending_a_field_and_a_parameter", "lending_a_field_and_interfaces", "lending_a_field_of_another_package", "from_field_written_wrong"},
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
		section: lendClause, rule: "The place may be reached through an `or` whose block leaves, which unwraps where the place is, as on the way to a place under `&`. Where the block gives a value, or gets an error that is moved, what is found is taken out, and is no place of `p`",
		accepts: []use{
			{"lending_through_or", "func (c Conn) Buf() Buf from c { return (c.base or { panic(\"no base\") }).buf }"}, {"lending_through_or", "func (c Conn) Entry(k string) Buf? from c { return (c.many[k] or { return none }).buf }"}, {"lending_through_or_written", "c.LX(0) += 100"},
		},
		fails: []string{"lending_through_or_misused", "lending_through_or_without_clause", "lending_through_or_explained", "lending_through_or_read_too_late"},
	},
	{
		section: lendClause, rule: "The result can be written through where `p` is `inout`, and is lent for reading where `p` is in the default mode. A function that lends for writing does not hand on what was lent to it for reading",
		accepts: []use{
			{"lending_places", "d.PartRef(0).at = point{x: 100, y: 200}"}, {"lending_places", "d.SizeRef() = point{x: 31, y: 40}"},
			{"lending_places", "swap(&d.PartsRef()[0], &p2)"}, {"lending_through_conversions", "t.Row2(1)[1] = 8"},
		},
		fails: []string{"lending_written_through_a_reading_call", "window_given_what_a_call_lends_to_read", "lending_read_through_a_writing_call", "lending_interface_parameter", "lending_for_reading_from_a_lent_receiver"},
	},
	{
		section: lendClause, rule: "A result whose type is a type parameter is the place that holds a value of it, for every type that the parameter stands for: a slice that can grow, a function that is called and given another value. A declared slice is a window. In a body with type parameters a window is no such place",
		accepts: []use{
			{"lending_with_type_parameters", "from"}, {"lending_places_that_hold_functions", "Mut(&fs, 0) = func(n int) int { return 0 }"},
			{"lending_places_that_hold_functions", "l.Last() = func(n int) int { return n * 3 }"},
			{"lending_several_results_of_instances", "f = two[Entry]"}, {"lending_several_results_of_instances", "if _ := &x.(Windows) {"},
		},
		fails: []string{"lending_window_for_a_type_parameter", "lending_several_results_of_another_type"},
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
		section: lendInside, rule: "The places that one `return` lends for writing share nothing, since the caller holds them all at once. Two elements and two windows of one slice are taken to overlap, whatever their indices are; places that are only read may overlap. A value that the same `return` computes from what it has lent for writing is computed before it",
		accepts: []use{
			{"lending_several_results", "return r, l"}, {"lending_several_results", "return t.Sides()"}, {"view_among_several_results", "b[min(end+1, len(b)):]"},
		},
		fails: []string{"lending_several_results_held", "lending_value_made_after_a_place"},
	},
	{
		section: lendInside, rule: "Nothing says what a place belongs to that is reached through a raw pointer. A `return` in an `unsafe` block lends such a place, and the author answers for it that it is part of what the clause names. A variable that stands for the place is not returned",
		accepts: []use{
			{"lending_several_results", "unsafe { return unsafe.Slice(p, i), unsafe.Slice(unsafe.Add(p, i), n-i) }"}, {"lending_several_results", "unsafe { return *a, *b }"},
		},
		fails: []string{"lending_behind_a_raw_pointer"},
	},
	{
		section: lendInside, rule: "The body of a loop over a function returns a place from the function around the loop, as every loop does, and leaves it with `none`, with an error or by `or return`. An item of the loop is no place of what the function was lent",
		accepts: []use{
			{"lending_and_a_loop_that_is_left", "for i := range count { if i > k { return none } }; return xs[k]"}, {"lending_and_a_loop_that_is_left", "x := may(i) or return"},
			{"rangefunc_body_returns_places", "s.At(\"b\").name = \"changed\""}, {"rangefunc_body_returns_places", "return rows[i][j]"}, {"rangefunc_body_returns_places", "return xs[i:]"},
			{"rangefunc_body_returns_several", "return xs[v], v, seen"}, {"rangefunc_body_returns_several", "return xs[:v], xs[v:]"},
		},
		fails: []string{"lending_returned_from_a_loop_over_a_function", "rangefunc_body_returns_no_place_of_the_parameter", "rangefunc_body_returns_a_place_beside_another_use"},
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
		fails:   []string{"lending_clause_offered", "lending_handed_on_without_clause", "lending_function_kept_in_a_field", "lending_clause_missing_is_told_once"},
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
		section: lendCalls, rule: "A map that a call lends for reading is found in a view as well as in a place that owns it: it is read, ranged over, lent and returned, and what it was found in stays as it is meanwhile",
		accepts: []use{
			{"lending_map_found_in_a_view", "func (r Row) Tags() map[string]int from r { return r.tags }"}, {"lending_map_found_in_a_view", "for k, v := range r.Tags() {"},
			{"lending_map_found_in_a_view", "last = row(itself(r.Tags()))"}, {"lending_map_found_in_a_view", "return r.Tags()"},
		},
		fails: []string{"lending_map_changed_or_gone"},
	},
	{
		section: lendCalls, rule: "A variable that is bound to such a map has the handle of it, and is given another map in a branch, in a loop and in the body of a loop over a function, which another function may have lent. What was made of the map before goes on with it. A view that refers to the variable itself ends with it, and a method value and a deferred call that reach the variable keep it as it is",
		accepts: []use{
			{"lending_map_variable_given_another", "best = b.Tags()"}, {"lending_map_variable_given_another", "last = r.Tags()"},
			{"lending_map_variable_given_another", "return maybe(m, there) or { k }"}, {"lending_map_variable_given_another", "x, y = &y, &x"},
			{"lending_map_variable_given_another", "for k := range x {\n\t\tx = a.Tags()"},
			{"lending_map_by_its_handle_goes_on", "x := same(best)\n\tbest = b.Tags()"}, {"lending_map_by_its_handle_goes_on", "x := &r.tags\n\tr = Row{tags: b}"},
			{"lending_map_by_its_handle_goes_on", "x := l.At(i) or { p.Tags() }"}, {"lending_map_by_its_handle_goes_on", "y := l.Get(i) or { p.Tags() }"},
		},
		fails: []string{"lending_map_variable_given_another", "lending_map_variable_to_a_method_value"},
	},
	{
		section: lendCalls, rule: "A map that is lent to be written through is the place that has it, whether the result is declared with the type of the map or with a type parameter. One that is lent to be read is the handle with the first and the place with the second, and the two functions are of two types",
		accepts: []use{
			{"lending_map_to_write_for_a_type_parameter", "put(&p, k)"}, {"lending_map_to_write_for_a_type_parameter", "grown(&p.tags, itself, add)"},
			{"lending_map_by_its_handle_goes_on", "func as[M ~map[string]int](m map[string]int) M from m { return M(m) }"},
		},
		fails: []string{"lending_map_where_a_place_is_asked", "lending_map_handle_returned_as_a_place"},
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
		section: lendCalls, rule: "Several variables are declared from one call: each is bound to the place that it is given, for reading, or for writing where the call has an `&` before it. `_` takes what is not needed, and a call may pass what it is lent straight on to parameters that only read",
		accepts: []use{
			{"lending_several_results", "n, count, b := t.Look()"}, {"lending_several_results", "l, r := &t.Sides()"}, {"lending_several_results", "_, count, _ = t.Look()"},
			{"lending_several_results", "l, r = &t.SidesOf(true)"}, {"lending_several_results", "show(t.Look())"}, {"lending_several_results", "first, rest = firstRest(rest)"},
			{"view_among_several_results", "if r, ok := cut(text, '='); ok {"},
		},
		fails: []string{"lending_several_results_misused"},
	},
	{
		section: lendCalls, rule: "What may be absent is taken out where the call is, with `or`, `if` or a loop. The block of an `or` leaves, or gives another place, which stays lent as the first would: a place that can be written where the name is written through, and one for each value of a call that lends several. Where the value is copied, the block may give a value. The optional itself is held only where the value is copied",
		accepts: []use{
			{"or_block_gives_a_place", "r := at(rows, 1) or { other }"}, {"or_block_gives_a_place", "w := &mut(&rows, 7) or { other }"}, {"or_block_gives_a_place", "k, v := field(line) or { line[:0], line[:0] }"},
			{"or_block_gives_a_place_of_any_kind", "r, n := &pairs(&rows, 7) or { other[1], 100 }"}, {"or_block_gives_a_place_of_any_kind", "k, v := field(two, '=') or { field(two, ':') or { line[:0], line[:0] } }"},
			{"panic_place_of_an_or_block", "x, y := &p.sides(ok) or {"},
			{"lending_optional_places", "r := &t.FindRef(\"two\") or { return }"}, {"lending_optional_places", "println(t.Count(\"a\") or { 0 }, t.Count(\"b\") or { 7 })"},
			{"lending_windows_and_loops", "for r := &p.NextRow() {"},
		},
		fails: []string{"lending_not_taken_out", "lending_asked_as_a_condition", "lending_with_a_second_value", "lending_optional_assigned", "or_block_gives_no_place", "or_block_values_not_to_give", "or_block_place_only_read", "or_block_place_borrowed", "or_block_place_returned"},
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
		section: lendHeld, rule: "Of several places that one call lends, the last one that is used says how long the source stays lent. Where the clause lists several parameters, each of them stays lent, for writing where the result can be written through, and none is lent twice to one call",
		accepts: []use{
			{"lending_several_results", "first, rest := firstRest(xs)"}, {"lending_from_several_parameters", "x = append(x, 9)"}, {"lending_from_several_parameters", "best = longer(best, rows[i])"},
			{"lending_from_several_parameters", "busier(&a, &b).hits[0] = 5"},
		},
		fails: []string{"lending_several_results_held", "lending_from_several_parameters_held", "overlapping_windows_in_one_call"},
	},
	{
		section: lendHeld, rule: "A deferred call that is lent the place keeps the source lent until the function returns, and a function literal that uses it does so until its own last use",
		accepts: []use{{"lending_beside_other_uses", "defer rename(&g.At(0, 0), \"renamed at the end\")"}, {"lending_beside_other_uses", "defer show(g.RowRef(0)[0])"}},
		fails:   []string{"lending_to_deferred_calls_and_literals", "lending_place_changed_by_a_deferred_call"},
	},
	{
		section: lendHeld, rule: "A source that is `inout`, and that a cell can be reached from, is held alone also where the place is only read, by itself or beside other sources, since what a cell guards changes through a borrow for reading. What a raw pointer leads to is no such cell: who lends a place behind one answers for it",
		accepts: []use{
			{"lending_beside_a_type_without_cells", "s := &b.at()\n\tprintln(b.n)\n\tprintln(s)"}, {"lending_beside_a_raw_pointer", "r := &name(&h)\n\tprintln(h.q)\n\tprintln(r)"},
		},
		fails: []string{"lending_beside_a_cell", "lending_beside_a_cell_and_another"},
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
