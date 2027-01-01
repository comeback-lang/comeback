package tests

import "testing"

const (
	fromClause = "Iteration: the `from` clause"
	fromInside = "Iteration: inside a function with `from`"
	fromCalls  = "Iteration: a value that borrows, where the function is called"
	fromListed = "Interfaces: methods whose result borrows"
)

// fromRules has a row for each thing that a function with a `from` clause, and the
// function value it returns, are held to: what the clause may say, what the function
// may return, what the caller may do with the value, how long the source stays lent, and
// what an interface that lists such a method lends.
var fromRules = []bodyRule{
	{
		section: fromClause, rule: "A declared function or method whose one result is a function value may end its signature with `from p`, where `p` is its receiver or one of its parameters: after the result, and after the parentheses of a result that is a function type written out. `from (a, b)` lists several",
		accepts: []use{
			{"from_constructors_and_adapters", "func (s Set[E]) All() iter.Seq[E] from s {"},
			{"from_constructors_and_adapters", "func Keys[V any](m map[string]V) iter.Seq[string] from m {"},
			{"from_plain_function_type_entered_twice", "func (s Set) All() (func(yield func([]int) bool)) from s {"},
			{"from_set_with_all_as_in_go", "func (s Set[E]) All() iter.Seq[E] from s {"}, {"from_set_with_all_as_in_go", "same := Collect(odd.All())"},
			{"lending_from_several_parameters", "func (e inout Entry) adder(by []int) (mutating func()) from (e, by) {"},
		},
		fails: []string{
			"from_names_no_parameter", "from_names_no_parameter_of_one", "from_names_receiver_without_name", "from_names_result",
			"from_several_parameters", "from_without_result", "from_clause_taken_by_result_type",
		},
	},
	{
		section: fromClause, rule: "The clause may name a field, as `from s.items`, and several. The function value then borrows the fields that it uses and nothing else of `s`, and the caller changes the rest meanwhile. A field of a type that is copied, which the literal only reads, is copied into it",
		accepts: []use{
			{"from_a_field", "func (s set) All() iter.Seq[int] from s.items {"}, {"from_a_field", "func (s inout set) setter() (mutating func(i, v int)) from s.items {"},
			{"from_a_field", "return func() int { return s.hits + len(s.items) }"}, {"from_a_field", "func (s inout set) mover() (mutating func()) from (s.items, s.spare) {"},
			{"from_a_field", "func (t tree) All() iter.Seq[int] from t.left.items { return t.left.All() }"}, {"from_a_field", "func use(f func(s set) (func() int) from s.items) {"},
			{"from_a_field", "s.hits += v"},
		},
		fails: []string{"from_a_field_returned", "from_a_field_through_a_borrow", "from_a_field_held", "from_field_written_wrong"},
	},
	{
		section: fromClause, rule: "The clause stands on a declaration with one result of a function type and without a name, or on a function type or a function literal of that form. On a function value of a function that can fail, and on a result that has a name, it waits for a later version, and the message says what is accepted today. A result that is no function value is a place, by the rules on results that borrow",
		accepts: []use{{"from_constructors_and_adapters", "func Backward[E any](xs []E) iter.Seq2[int, E] from xs {"}},
		fails: []string{
			"from_on_function_type", "from_on_function_literal", "from_on_function_that_fails",
			"from_on_named_result", "from_on_several_results", "from_clause_in_the_wrong_place", "from_clause_written_wrong", "from_without_its_result",
		},
	},
	{
		section: lendClause, rule: "A function with several results and a clause may fail: `(A, B) ! E from p`. The values are taken out with `or` where the call is, and each is lent by itself then: what is written through one of them leaves the others readable, and one that is not used any more keeps nothing lent. Such a call is handed on as it is, with `or return`, or with a block that gives places in what the clause names",
		accepts: []use{
			{"from_several_or_an_error", "func cut(b []byte, at int) (Part, []byte) ! Missing from b {"}, {"from_several_or_an_error", "p, rest := cut(line, 5) or return"},
			{"from_several_or_an_error_written", "x, y := &g.get(true) or { return }"}, {"from_several_or_an_error_written", "a, b := &ends(&xs, true) or e {"},
			{"from_several_or_an_error_passed_on", "func passed(b []byte) ([]byte, []byte) ! Missing from b { return field(b[1:], '=') }"},
			{"from_several_or_an_error_passed_on", "return field(b, '=') or return }"}, {"from_several_or_an_error_passed_on", "return field(b, '=') or { return b[:0], b[:0] }"},
			{"from_several_or_an_error_of_methods", "At(i int) (string, []int) ! Missing from receiver"}, {"from_several_or_an_error_of_methods", "func two[T any](xs []T, i int, j int) (T, T) ! Missing from xs {"},
			{"from_several_or_an_error_of_methods", "func apply(t Table, f func(t Table, i int) (string, []int) ! Missing from t) {"},
		},
		fails: []string{"from_several_or_an_error_borrowed", "from_several_or_an_error_misused", "views_or_an_error_not_unwrapped"},
	},
	{
		section: lendClause, rule: "Each of several results may have a clause of its own, behind it in the list: `([]byte from a, []byte from b)`. The caller keeps what a clause names lent for as long as it uses that result. A result without a clause is a value that the caller comes to own, so a view always has one, and a result whose type is copied never does. A signature has its clauses in the list or one behind it, and not both",
		accepts: []use{
			{"from_each_result", "func ends(a, b []byte) ([]byte from a, []byte from b) {"}, {"from_each_result", "func field(a, b []byte) ([]byte from a, []byte from b) ! Short {"},
			{"from_each_result", "func counted(line []byte) ([]byte from line, []int, int) {"}, {"from_each_result", "func either(a, b []byte, first bool) ([]byte from (a, b), []byte from b) ! Short {"},
			{"from_each_result_of_views", "func (c inout Cur) next(sep []byte) (Cur from c, []byte from sep, int) ! Short {"},
			{"from_each_result_of_views", "func parse(line []byte) (Cur from line, []int) ! Short {"},
		},
		fails: []string{"from_each_result_and_behind", "from_each_result_misused", "from_each_result_changed", "view_beside_a_value_to_own"},
	},
	{
		section: lendClause, rule: "What a function returns is held to the clause of the result that it is returned as. A place that is lent for writing can be written through one result alone, and what a call lends is written through those results whose clause names what is `inout`, while the others are read",
		accepts: []use{
			{"from_each_result", "func turned(a, b []byte) ([]byte from b, []byte from a) { return ends(b, a) }"}, {"from_each_result", "one, other := &pair(&boxes, others)"},
			{"from_each_result", "func halves(a inout []Box, b inout []int) (Box from a, []int from b, Box from a) ! Short {"},
			{"from_each_result_of_views", "func trade(c, d Cur) (Cur from d, Cur from c) { return d, c }"},
		},
		fails: []string{"from_each_result_lent_elsewhere", "from_each_result_borrows_elsewhere", "from_each_result_overlaps", "from_each_result_only_read"},
	},
	{
		section: fromClause, rule: "The mode of `p` says what the function is. Lent, in the default mode or with `inout`, the result borrows `p` where it is, for reading or for writing. Given with `sink` and of a function type, the function is an adapter. A value that is copied has nothing to lend, a function value that is lent is lent to be called and to nothing else, and what is given with `sink` is the function's own",
		accepts: []use{
			{"from_constructors_and_adapters", "func Filter[V any](seq sink iter.Seq[V], keep sink func(V) bool) iter.Seq[V] from seq {"},
			{"from_constructors_and_adapters", "func (s inout Set[E]) Each() (mutating func(yield func(_ inout E) bool)) from s {"},
			{"from_environment_of_every_class", "func (l inout List) Each() iter.Seq[int] from l {"},
			{"from_environment_of_every_class", "func Each(l Lister) iter.Seq[string] from l {"},
			{"from_reader_over_source_lent_for_writing", "func mk(f inout File) (func() int) from f {"},
			{"from_reader_over_source_lent_for_writing", "h := twice(named(&f))"},
		},
		fails: []string{
			"from_names_copied_value", "clause_of_one_result_names_a_number", "from_names_string", "from_names_given_value", "function_value_borrows_from_receiver_with_type_parameter", "from_names_lent_function",
			"from_names_function_lent_for_writing", "from_names_open_type_parameter", "from_adapter_written_as_method",
		},
	},
	{
		section: fromCalls, rule: "A result of a function type that promises to change nothing only reads its source, also where the function was lent the source with `inout`: the caller may read it while the value is used, and change it after that. An element that is found by an index stays with the value alone",
		accepts: []use{
			{"from_reader_leaves_its_source_readable", "println(f.name, len(f.lines), c(), f.opens)"}, {"from_reader_leaves_its_source_readable", "f.opens = 40"},
			{"from_reader_leaves_its_source_readable", "println(\"within\", f.name, c())"}, {"from_reader_leaves_its_source_readable", "println(row.name, l(), row.opens)"},
		},
		fails: []string{"from_reader_source_changed", "from_reader_behind_an_index"},
	},
	{
		section: fromClause, rule: "In a function with type parameters the parameter that the clause names may be a copy type for one list of type arguments and a move type for another. The caller keeps the argument lent in both; the function value holds a copy of the first and reads the second where it is",
		accepts: []use{
			{"from_instances_over_copy_and_move_types", "func (b Box[E]) Len() (func() int) from b {"}, {"from_instances_over_copy_and_move_types", "b := Box[int]{v: 1, n: 2}"},
			{"from_instances_over_copy_and_move_types", "c := Box[[]int]{v: []int{1, 2, 3}, n: 7}"},
		},
		onlyAccepts: "the instances differ in what the function value holds, and in nothing that a program is refused for: a type that is always copied is refused where the clause is written, by the rule on the mode of `p`",
	},
	{
		section: fromClause, rule: "The clause is never inferred: a function without it returns a value that owns all it holds, and where it returns what borrows one lent parameter, the message offers to write the clause",
		accepts: []use{{"from_adapter_over_owner_stays_owner", "func UpTo(n int) iter.Seq[int] {"}, {"from_adapter_over_owner_stays_owner", "func Odds(n int) iter.Seq[int] {"}},
		fails:   []string{"from_literal_returned_without_clause", "from_result_returned_without_clause", "from_local_returned_without_clause", "from_result_through_raw_pointer_without_clause", "clause_offered_to_a_literal", "clause_refused_is_told_once"},
	},
	{
		section: fromClause, rule: "The clause is part of the type of the function. A function with the clause is a value of that type; a method whose clause names the receiver is called, and is no value, since the value would hold the receiver",
		accepts: []use{{"from_function_values", "f := values"}},
		fails:   []string{"from_function_as_value", "from_method_as_value_in_range", "clause_offered_to_a_type"},
	},
	{
		section: fromListed, rule: "An interface and a constraint list a method whose result borrows with the clause at its end: `from receiver` for the value that the method is called on, which has no other name there, or `from p` for a parameter. The clause takes no `&`, since no interface value holds a view, and a method that is listed as `sink` leaves nothing to borrow from",
		accepts: []use{
			{"from_listed_places", "At(i int) Entry from receiver"}, {"from_listed_places", "type Slot interface { inout Ref() int from receiver }"},
			{"from_listed_places", "type Picker interface { Pick(xs []int) int from xs }"}, {"from_listed_function_values", "All() iter.Seq[int] from receiver"},
			{"from_listed_places", "Find(name string) Entry? from receiver"}, {"from_listed_places", "Seek(name string) Entry ! error from receiver"},
			{"from_listed_places_of_every_kind", "Map(m map[string]Entry) Entry? from m"}, {"from_listed_places_of_every_kind", "of := p.Whole"},
			{"from_names_a_view_declared_later", "Step(r inout Row) (mutating func() int) from &r"},
		},
		fails: []string{"from_on_interface_method", "clause_of_a_listed_method_names_the_receiver", "clause_names_a_parameter_without_a_name"},
	},
	{
		section: fromListed, rule: "The clause is part of what is listed: a type has the method where its own names the receiver for `receiver`, and the same parameter for a parameter. What a method lends that is listed as `inout` can be written through, so the method that implements it has an `inout` receiver. A constraint asks a type argument for the same, a union each member, and an assertion the value that it finds",
		accepts: []use{
			{"from_listed_places", "var s Source = table()"}, {"from_listed_places", "func (l At2) Pick(ys []int) int from ys { return ys[l.i] }"},
			{"from_union_hands_on_views_and_fields", "both(r Row, b []byte) (func() int) from (b, r)"}, {"from_union_hands_on_views_and_fields", "add(l inout Log) (mutating func(string)) from (l.lines, l.name)"},
			{"from_listed_in_unions", "At(i int) Entry from receiver"}, {"from_listed_in_unions", "func pick[S Source](s S, i int) Entry from s { return s.At(i) }"},
			{"from_listed_assertions", "a.(Cell)"}, {"from_method_found_by_no_assertion", "if l := &a.(Lister) {"},
		},
		fails: []string{"from_method_does_not_implement", "from_method_does_not_satisfy", "clause_of_a_listed_function_type"},
	},
	{
		section: fromListed, rule: "The clause of each result is part of the type of a function and of what an interface lists. Two types say the same of every result, wherever the clauses stand",
		accepts: []use{
			{"from_each_result_in_types", "type Cutter func(a, b []byte) ([]byte from a, []byte from b)"}, {"from_each_result_in_types", "Split(sep []byte) ([]byte from receiver, []byte from sep)"},
			{"from_each_result_in_types", "inout Take(n int) ([]byte from receiver, []int) ! Short"},
			{"from_each_result_in_types", "func both[T any](g func(x, y []T) ([]T from x, []T from y), a, b []T) ([]T from a, []T from b) {"},
		},
		fails: []string{"from_each_result_in_other_types"},
	},
	{
		section: fromListed, rule: "A type that is copied has nothing to lend from its receiver. It implements a method that is listed with `from receiver`, and whose result is a function value, by one that returns a function value of its own. So does a struct that embeds a union of copied types. An interface or a constraint that lists the method without the clause does not, since the type behind it may be moved, nor does a type that is moved",
		accepts: []use{
			{"from_listed_by_copied_types", "func (d Named) All() iter.Seq[string] {"}, {"from_listed_by_copied_types", "join(Pair[string]{a: \"1\", b: \"2\"})"},
			{"from_listed_by_copied_types", "through(shared(Named"}, {"from_listed_by_copied_types", "either(d)"}, {"from_listed_by_copied_types", "if l := a.(Lister) {"},
			{"embedded_union_of_copied_types", "println(first(c), firstOf(c), c.Next()())"}, {"embedded_union_of_copied_types", "if s := &a.(Stream) {"},
		},
		fails: []string{"from_listed_by_an_interface"},
	},
	{
		section: fromListed, rule: "What the method lends is a place of what the interface value holds, or a function value that borrows from it, and the interface value stays lent for as long as that is used. A small value stands in the interface value itself, and is lent there. What an assertion shows is a value of its own, which the next one in the same place replaces",
		accepts: []use{
			{"from_listed_places", "e := &s.At(1)"}, {"from_listed_places", "p := &c.Get()"}, {"from_listed_function_values", "for x := range"},
			{"from_listed_in_unions", "e := &u.At(1)"}, {"from_listed_assertions", "p = &c.Get()"},
		},
		fails: []string{"from_listed_source_changed", "from_listed_small_value_changed", "from_listed_function_value_outlived", "from_listed_by_a_union_written"},
	},
	{
		section: fromListed, rule: "The place is written where the method is listed as `inout`, and only read otherwise. A slice is lent as a window, whose elements are written and which cannot grow. Nothing is moved out of the place or returned beyond the function that has the interface value, and an interface value without a name lends for one statement",
		accepts: []use{{"from_listed_places", "s.Ref() ="}, {"from_listed_places", "println(first(t).name, first(t).list[0])"}},
		fails:   []string{"from_listed_place_only_read", "from_listed_window_replaced", "from_listed_place_given_away", "from_listed_of_value_without_name", "embedded_interface_lends_of_an_unnamed_value"},
	},
	{
		section: fromInside, rule: "A function literal that is returned borrows `p` and owns the rest: what it uses of `p` stays the caller's, a copy type is copied, a local is moved, and another lent parameter is refused. A literal that changes `p` has a `mutating func` type, as every literal that changes what it captured",
		accepts: []use{
			{"from_constructors_and_adapters", "for i := len(xs) - 1; i >= 0; i-- {"},
			{"from_environment_of_every_class", "yield(b.Sum() + b.n)"},
			{"from_environment_of_every_class", "c.Hit()"},
			{"from_environment_of_every_class", "l.items = append(l.items, 100)"},
		},
		fails: []string{"from_literal_captures_other_parameter", "from_writer_of_a_type_without_mutating"},
	},
	{
		section: fromInside, rule: "The parameter that the clause names stands for what the caller lent there, from the first statement to the last, since that argument alone stays lent while the result is used. A slice may move its ends, and is given no window of another parameter, of a local or of a package variable, whether it is written there or held by a local. The other parameters are free to",
		accepts: []use{
			{"from_parameter_moves_its_ends", "a = a[1:]"}, {"from_parameter_moves_its_ends", "a = w"}, {"from_parameter_moves_its_ends", "b = a[:]"},
			{"from_parameter_moves_its_ends", "b = n.kids[1:]"},
			{"from_parameter_moves_its_ends", "a, b = b, a"},
			{"from_parameter_moves_its_ends", "a = best"}, {"from_parameter_moves_its_ends", "a = n.kids[:]"}, {"from_parameter_moves_its_ends", "a = v[1:]"},
		},
		fails: []string{"from_parameter_given_another", "from_parameter_given_own_value", "from_parameter_assigned_a_value"},
	},
	{
		section: fromInside, rule: "A function value that holds `p` is called, lent and returned, and nothing else: it is not stored, given away, or captured by another literal that escapes, in a constructor and in an adapter alike. `_ = p` looks at it, where it still holds its value and no loop calls it. A literal that is called where it is written, or deferred, may do all of that in the function's place",
		accepts: []use{{"from_adapter_looks_at_its_sequence", "_ = seq"}, {"blank_name_given_function_that_borrows", "var _ = seq"}, {"blank_name_given_function_that_borrows", "_, n := seq, 1"}, {"from_adapter_looks_at_its_sequence", "_ = (seq)"}, {"from_adapter_calls_literals", "func() { _ = seq }()"}, {"from_adapter_calls_literals", "defer func() { println(\"  counted\", count(seq)) }()"}, {"from_constructors_and_adapters", "println(\"  made, and counted before it is returned:\", Count(seq))"}, {"from_constructors_and_adapters", "return Map(Filter(seq, long), size)"}},
		fails: []string{
			"from_literal_returned_and_stored", "from_adapter_stores_its_sequence", "from_adapter_sequence_captured_elsewhere",
			"from_literal_called_while_source_walked", "from_adapter_looks_at_its_sequence_too_late", "from_adapter_calls_literals_too_late",
		},
	},
	{
		section: fromInside, rule: "A function with `from p` may return the result of another call whose loans are all on `p` or on a part of it, through a constructor, an adapter or a variable; and it may return a value that borrows nothing. What borrows from another parameter, from a local, or through a raw pointer is not returned, a window that was given a place of one neither; a literal that captures the raw pointer and reaches through it inside `unsafe` is",
		accepts: []use{
			{"from_constructors_and_adapters", "return Values(s.items)"}, {"from_constructors_and_adapters", "return Filter(s.All(), long)"},
			{"from_constructors_and_adapters", "return seq"}, {"from_constructors_and_adapters", "return func(yield func(string) bool) {"},
			{"from_environment_of_every_class", "return c.Tags()"},
			{"from_result_reaches_through_raw_pointer", "for v := range (*p).All() {"},
		},
		fails: []string{"from_result_of_other_parameter_returned", "from_result_of_window_local_returned", "from_result_through_raw_pointer_returned"},
	},
	{
		section: fromInside, rule: "A window that is lent for writing is lent as the value it is, with its start and its length: what borrows it refers to the function that made it, and is not returned. A window that is lent for reading is held by its elements, which are the caller's",
		accepts: []use{{"from_window_made_by_returned_literal", "f := Bump(&xs[1:])"}, {"from_window_made_by_returned_literal", "return Count(xs[1:])"}, {"lent_place_held_for_writing_returned", "return Bump(&w[0])"}},
		fails:   []string{"from_window_for_writing_returned", "lent_window_held_for_writing_returned"},
	},
	{
		section: fromInside, rule: "A map that is lent for reading is held by its handle, which leads to the entries of the caller: the function value may borrow a map that a call lends, or that a variable had which is gone. A map that is lent for writing is held where it is",
		accepts: []use{
			{"from_map_held_by_its_handle", "return keys(x.Names())"}, {"from_map_held_by_its_handle", "return keys(n.m)"},
			{"from_map_held_by_its_handle", "return counter(lent)"}, {"from_map_held_by_its_handle", "add := grow(&other)"},
		},
		fails: []string{"from_map_held_by_its_handle"},
	},
	{
		section: fromInside, rule: "Within the function that makes a window, a value that borrows it for writing is used like any other. The window stays until its block ends, also one without a name, and is given no other start or length while the value is used",
		accepts: []use{{"from_window_held_in_its_function", "f := Bump(&xs[1:])\n\tprintln(fill(1))"}, {"from_window_held_in_its_function", "defer f()"}, {"from_window_held_in_its_function", "g := Bump(&w)"}},
		fails:   []string{"from_window_gone_or_changed", "from_window_a_reader_has_by_address"},
	},
	{
		section: fromInside, rule: "What the function returns stays lent, with what it borrows from, up to the `return`. Before the value is made the function changes `p` as it likes; from there on `p` is read and not changed, moved or lent for writing, by the function and by its deferred calls, which run when the value is already made. Inside a loop over a function such a value is not returned yet",
		accepts: []use{
			{"from_result_stays_lent_up_to_the_return", "s.items = append(s.items, more)"}, {"from_result_stays_lent_up_to_the_return", "println(\"told of\", len(s.items))"},
			{"from_result_stays_lent_up_to_the_return", "println(\"the first is\", s.items[0])"}, {"from_result_stays_lent_up_to_the_return", "println(\"counted\", Count(s.All()), \"before the return\")"},
			{"from_return_that_nothing_reaches", "panic(\"too short\")\n\treturn func() int { return 0 + len(xs) }"},
		},
		fails: []string{
			"from_source_changed_before_return", "from_source_changed_by_deferred_call_at_return",
			"from_source_lent_for_writing_before_adapter_result_returned", "from_result_returned_inside_loop_over_function",
		},
	},
	{
		section: fromCalls, rule: "The result of a constructor borrows the argument of `p`, from the call to the last use of the result: an argument lent for reading is read meanwhile and not changed, moved or freed, by the body of a loop either; one lent for writing is not used at all. After the last use the argument is the caller's again",
		accepts: []use{
			{"from_constructors_and_adapters", "println(\" \", v, s.name, len(s.items))"},
			{"from_constructors_and_adapters", "s.items = append(s.items, \"eleven\")"},
			{"from_constructors_and_adapters", "row[0] += 10"},
			{"from_values_in_loops_defers_and_panics", "for b := range t.Rows() {"},
			{"from_values_in_loops_defers_and_panics", "for c := range r.Cells() {"},
			{"from_value_calls_methods_of_its_type", "a.items = append(a.items, 4)"},
		},
		fails: []string{
			"from_source_changed_while_local_borrows", "from_source_moved_while_local_borrows", "from_source_appended_in_loop",
			"from_element_assigned_in_loop", "from_map_changed_in_loop_over_keys", "from_source_changed_by_later_argument",
			"from_source_read_while_lent_for_writing", "from_source_read_in_loop_over_writer", "from_source_lent_for_writing_twice",
			"from_source_changed_by_method_called_on_value", "from_source_changed_between_method_calls_on_value",
			"from_source_read_between_calls_that_are_lent_value",
		},
	},
	{
		section: fromCalls, rule: "The value is ranged over, called, lent to a function parameter and to a method that takes its receiver in the default mode, lent with `&` to an `inout` parameter and to a method with an `inout` receiver, which call it and never replace it, dropped, and held in a new variable of its type, from which it moves to another new variable. It is not lent to a parameter or receiver that is declared `inout var`, nor to an `inout` parameter of a type parameter, and a method that takes its receiver with `sink` is not called on it. It is not stored, given away, assigned to a variable that exists, or captured by a literal that escapes, and a variable that holds it is not assigned again",
		accepts: []use{
			{"from_constructors_and_adapters", "seq := s.All()"}, {"from_constructors_and_adapters", "println(\" \", Count(seq))"},
			{"from_constructors_and_adapters", "other := seq"}, {"from_constructors_and_adapters", "_ = s.All()"},
			{"from_plain_function_type_entered_twice", "for b := range seq {"},
			{"from_arguments_that_are_calls", "c, d := s.All(), t.All()"}, {"from_arguments_that_are_calls", "n, e := 7, Filter(t.All(), pick())"},
			{"from_value_calls_methods_of_its_type", "println(x.Len(), y.Len(), a.All().Len(), names().All().Len())"},
			{"from_value_calls_methods_of_its_type", "println(y.Fold[int](10, func(acc int, v Name) int { return acc + len(v.s) }))"},
			{"from_value_calls_methods_of_its_type", "println(next.Kind(), next(), next.Kind(), next())"},
			{"from_value_calls_methods_of_its_type", "if seq.Len() == 0 {"},
			{"inout_function_parameter_is_called", "println(next.Twice(), twice(&next), on(&next), apply(&next))"},
			{"inout_function_parameter_is_called", "println(through(&next), t.Count().Twice())"},
			{"inout_function_parameter_is_called", "println(length(&all), length(&all), len(t.items))"},
			{"inout_function_parameter_is_called", "rest := t.All()\n\tprintln(length(&rest), length(&all), length(&rest))"},
			{"inout_function_parameter_is_called", "defer twice(&next)\n\tdefer next.Twice()"},
			{"inout_function_parameter_is_called", "return boom(&next)"},
		},
		fails: []string{
			"from_result_stored_in_field", "from_result_stored_in_element", "from_result_assigned_to_field", "from_result_assigned_to_variable",
			"from_result_given_to_sink_parameter", "from_local_stored_in_field", "from_local_assigned_again",
			"from_local_captured_by_literal_that_escapes", "from_local_used_after_move", "from_local_moved_twice",
			"from_source_changed_after_local_moved", "from_value_called_on_by_inout_var_method", "from_value_called_on_by_sink_method",
			"from_value_of_type_parameter_called_on_by_sink_method", "from_value_lent_as_variable", "from_value_lent_to_inout_type_parameter",
			"function_lent_to_be_called_assigned_with_borrowing_caller", "from_value_borrowed_by_local", "from_value_method_value", "from_value_method_value_of_var_method", "from_value_selector_names_no_method",
		},
	},
	{
		section: fromCalls, rule: "A source that no variable holds lives to the end of its statement, or of the loop that ranges over the result, and the result dies there too: it is ranged over and lent where it is made, and not held in a variable or returned. A value that is made for the call is such a source: the interface value or the optional that an argument is converted to, and the slice of a `...` parameter, unless a slice of the caller is spread over it, which is lent where it is. A value of a declared type that is passed as the type it is declared as is the same place",
		accepts: []use{{"from_constructors_and_adapters", "for i, v := range Backward(words()) {"}, {"from_constructors_and_adapters", "println(\" \", Count(Values(words())))"}},
		fails: []string{
			"from_temporary_source_held", "from_temporary_source_through_adapter_held", "from_source_converted_for_the_call_held",
			"from_source_converted_for_the_call_returned", "from_variadic_source_held", "from_variadic_source_gathered_held",
		},
	},
	{
		section: fromCalls, rule: "An adapter takes the sequence over, and its result has the loans that the sequence had: those of the constructor's result in `Filter(s.All(), keep)`, and none for a sequence that borrows nothing, which leaves the result free to be stored and given away",
		accepts: []use{
			{"from_constructors_and_adapters", "for n := range Map(Filter(s.All(), long), size) {"}, {"from_constructors_and_adapters", "sizes := LongSizes(s.All())"},
			{"from_adapter_over_owner_stays_owner", "b := Box{seq: Filter(UpTo(9), odd)}"}, {"from_adapter_over_owner_stays_owner", "later = Filter(Odds(6), odd)"},
			{"from_plain_function_type_entered_twice", "both := Pairs(seq)"}, {"rangefunc_through_other_functions", "from seq"},
			{"from_arguments_that_are_calls", "x := Filter(s.All(), pick())"}, {"from_arguments_that_are_calls", "b := Filter(a, pick())"},
			{"from_arguments_that_are_calls", "return Filter(seq, pick())"},
		},
		fails: []string{"from_adapter_result_stored", "from_source_changed_while_adapter_result_borrows", "from_source_changed_in_loop_over_adapter"},
	},
	{
		section: fromCalls, rule: "A deferred call that is lent such a value keeps the source lent until the function returns: the value and its source live that long, in a variable of the outermost block. An adapter lends the sequence it took over to its deferred calls in the same way, and then does not give it to its result. A deferred call of the constructor itself would use nothing",
		accepts: []use{
			{"from_values_in_loops_defers_and_panics", "defer report(\"deferred with the value:\", rows)"}, {"from_values_in_loops_defers_and_panics", "for r := range t.Rows() {"},
			{"from_adapter_lends_its_sequence_to_deferred_calls", "defer show(\"a function:\", seq)"}, {"from_adapter_lends_its_sequence_to_deferred_calls", "defer seq.Total()"},
			{"from_adapter_lends_its_sequence_to_deferred_calls", "println(\"a literal:\", n, seq.Total())"},
		},
		fails: []string{
			"from_adapter_sequence_returned_while_deferred_call_needs_it",
			"from_result_lent_to_deferred_call", "from_temporary_source_lent_to_deferred_call", "from_local_in_block_lent_to_deferred_call",
			"from_source_changed_while_deferred_call_waits", "from_constructor_deferred",
		},
	},
	{
		section: fromCalls, rule: "A panic in the body of a loop over such a value, or in the function that is ranged over, frees the value once and leaves the source whole: it is the caller's again where the panic is recovered",
		accepts:     []use{{"from_values_in_loops_defers_and_panics", "panic(\"the body gives up\")"}, {"from_values_in_loops_defers_and_panics", "panic(\"a row has no name\")"}, {"from_values_in_loops_defers_and_panics", "t.rows[len(t.rows)-1].name = \"e\""}},
		onlyAccepts: "it is about what a program does while it runs; the run suite under the address sanitizer and its leak checker sees a value freed twice or never",
	},
}

// TestEveryRuleOnFromHasItsCases checks the table of the `from` clause as the tables of
// generics are checked, with the cases named `from_`.
func TestEveryRuleOnFromHasItsCases(t *testing.T) {
	rulesHaveTheirCases(t, fromRules, "from_", "of the `from` clause")
}
