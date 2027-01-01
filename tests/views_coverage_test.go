package tests

import "testing"

const (
	viewDeclared = "Views: what a view may hold"
	viewMade     = "Views: how a view is made"
	viewUsed     = "Views: what is done with a view"
	viewReturned = "Views: functions that return a view"
	viewOwned    = "Views: fields that belong to the view"
	viewRows     = "Views: slices and arrays of views"
	viewHeld     = "Views: how long the source stays lent"
	viewCalled   = "Views: function literals, function values and loops over functions"
)

// viewRules has a row for each thing that a view is held to: what its fields are, what they are
// given, what is done with the view, what a function that returns one says of it, which part of
// what it holds is its own, how long what it refers to stays lent, and what a function value may
// do with one.
var viewRules = []bodyRule{
	{
		section: viewDeclared, rule: "`type T view struct { ... }` declares a struct whose fields refer to values that live elsewhere. A field of a copy type is a value, as in any struct; any other field is lent the value that it is given, and owns nothing of it",
		accepts: []use{
			{"view_fields_of_every_class", "type All view struct {"}, {"view_fields_of_every_class", "a.n, a.s, a.b, a.st, a.size[1], a.count = 8, \"new\", false, Idle, 40, none"},
			{"view_fields_of_every_class", "a.cat = other"}, {"view_records_of_a_page", "type Row view struct {"},
		},
		fails: []string{"view_field_holds_a_value", "view_not_compiled_yet", "view_offered_where_a_window_is_kept"},
	},
	{
		section: viewDeclared, rule: "A field whose type is a type parameter is lent its value for every type argument, also for one whose values are copied",
		accepts: []use{{"view_with_type_parameters", "o := only(n)"}, {"view_with_type_parameters", "Entry[K, V]{Key: t.keys[i], Val: t.vals[i], At: i}"}, {"view_in_packages", "for p := wire.PartAt(words, 2, i) {"}},
		fails:   []string{"view_given_a_value_without_a_name"},
	},
	{
		section: viewDeclared, rule: "A view has methods, in the default mode and with `inout`. It has no cleanup method, and neither has a declared slice, array or optional of views. It embeds nothing. Where a part of it is its own, a method with a `sink` receiver takes it over",
		accepts: []use{
			{"view_tokenizer", "func (l inout Lexer) next() Token? {"}, {"view_tokenizer", "func (t Token) is(word string) bool {"},
			{"view_method_takes_it_over", "func (r sink Request) done() {"}, {"view_method_takes_it_over", "defer r.done()"}, {"panic_view_taken_over_by_its_method", "defer r.done(\"deferred\")"}, {"view_method_takes_it_over", "func (r sink Request) with(s string) Request from r {"},
		},
		fails: []string{
			"view_declared_with_what_it_cannot_have", "view_that_owns_cannot_have", "view_rows_with_a_cleanup_method", "view_given_away_by_its_method",
			"view_used_after_its_method_took_it", "view_taken_over_where_it_is_lent", "view_given_to_a_method_value",
		},
	},
	{
		section: viewDeclared, rule: "A view is held by a variable of a function, a parameter, a result, another view, and an optional, a slice or an array of these. A struct that is no view, a map, a pointer, a package variable, an interface value, a type argument, a raw pointer and a cell could outlive what it refers to, and hold none. The message offers what the method `Own` returns, where the view has one",
		accepts: []use{
			{"view_optional_and_failing", "var held Part? = part(b, 2, 4)"}, {"view_moves_on_in_its_input", "type Both view struct {\n\ta Cursor\n\tb Cursor\n}"},
			{"view_tokenizer", "kept = append(kept, t.Own())"}, {"view_btree_scan", "row = leaf.Row(c.index).Own()"},
		},
		fails: []string{"view_kept_where_it_could_outlive", "view_kept_where_it_has_an_owned_form", "view_given_where_its_owner_is_wanted", "view_given_where_its_owner_is_lent", "view_in_an_interface_value", "view_function_as_a_value", "view_of_other_package", "view_behind_a_raw_pointer", "view_as_an_error", "view_passed_to_c"},
	},
	{
		section: viewMade, rule: "A literal and an assignment give a lent field a place with no mark, and the place stays lent. A field that borrows a slice, a map or an optional is empty where it is given nothing; one that borrows anything else always refers to a value, so a view with such a field has no zero value",
		accepts: []use{
			{"view_fields_of_every_class", "var p Plain\n\tprintln(p.n, len(p.s), len(p.xs), len(p.m), p.maybe == none, p.count == none)"},
			{"view_fields_of_every_class", "a.xs = []int{}"}, {"view_given_another_borrow", "p.right = c"},
		},
		fails: []string{"view_needs_what_it_borrows", "view_declared_without_a_value", "view_given_a_value_without_a_name"},
	},
	{
		section: viewMade, rule: "A value that no variable holds is lent to a view that is made for one call, by itself or in a slice or an array that is made for it: it is freed where the statement ends",
		accepts: []use{
			{"view_made_for_one_call", "println(size(Call{to: loud(\"a\"), opt: loud(\"bb\"),"}, {"view_made_for_one_call", "run: size2}.length())"},
			{"view_made_for_one_call", "deep(Two{a: Call{to: loud(\"h\"),"}, {"view_literals_made_for_a_call", "println(two([2]Row{{Key: bytes(1)}, {Key: bytes(2)}}))"},
			{"view_literals_made_for_a_call", "Req{lent: []Row{{Key: bytes(1)}, {Key: bytes(2)}}, own: []Row{{Key: bytes(4)}}}.size()"},
		},
		fails: []string{"view_given_a_value_without_a_name", "view_outlives_its_source", "view_lent_what_is_made_for_it", "view_made_while_a_result_is_computed", "view_over_a_number_made_for_a_call"},
	},
	{
		section: viewMade, rule: "In a view that is made for one call, what a lent field is given may be converted to the type of the field, as an argument is: an interface value refers to the value where it is, and an optional or a union takes it over. What was made is gone when the statement ends",
		accepts: []use{
			{"view_given_a_value_of_another_type", "println(area(Drawn{shape: s, at: 1}), Drawn{shape: s, at: 2}.Area())"}, {"view_given_a_value_of_another_type", "println(look(Loose{any: s, maybe: t, n: 3}))"},
			{"view_given_a_value_of_another_type", "println(kind(Kinds{of: \"text\", more: 2}))"},
		},
		fails: []string{"view_given_a_value_moved_into_another", "view_given_a_value_that_cannot_be_taken", "view_lent_what_is_made_for_it", "view_interface_value_made_for_a_field"},
	},
	{
		section: viewUsed, rule: "What a lent field refers to is read, and is not written, grown, moved or lent for writing through the view",
		accepts: []use{{"view_fields_of_every_class", "if c := &a.maybe {"}, {"view_fields_of_every_class", "a.grid[1][0], a.run(20)"}},
		fails:   []string{"view_field_written_through", "view_read_only_through_a_call", "view_exchanged_with_a_part", "view_field_as_a_loop_variable"},
	},
	{
		section: viewUsed, rule: "A function, an interface value and what a pointer points at are used through a lent field as through a parameter in the default mode. A function that may change what it captured is called only where the view owns it",
		accepts: []use{
			{"view_fields_that_are_called", "println(w.f(), id(w).at.run(), measure(id(w).box), id(w).shape.size())"}, {"view_fields_that_are_called", "for x := range turns.each {"},
			{"view_fields_that_are_called", "func made(f sink func() int) int {"},
		},
		fails: []string{"view_field_that_changes_what_it_captured", "view_given_a_function_that_leaves"},
	},
	{
		section: viewUsed, rule: "A view is copied where nothing that it owns has to be moved, and the copy refers to the same values. It is passed in every mode, assigned, exchanged and given to a deferred call. It is not compared, and `clone` is refused, since it would keep nothing",
		accepts: []use{
			{"view_given_another_borrow", "q := p"}, {"view_given_another_borrow", "p.left, p.right = p.right, p.left"}, {"view_given_another_borrow", "old := replace(&p, Pair{"},
			{"view_parameters", "func moved(r Row, by int) int {\n\tr.Key = r.Key[by:]"}, {"view_parameters", "func whole(r inout Row) {"}, {"view_deferred", "defer r.show(\"last\")"},
		},
		fails: []string{"view_compared_and_cloned", "view_equality_of_arrays"},
	},
	{
		section: viewUsed, rule: "A view that is reached through a parameter or a borrow may be given what it borrows already, and nothing else: the signature would not say it. Where a variable of the function holds the view, it may be given any borrow",
		accepts: []use{
			{"view_moves_on_in_its_input", "c.seen = c.rest[:n]\n\tc.rest = c.rest[n:]"}, {"view_moves_on_in_its_input", "e.rest = e.rest[1:]"},
			{"view_moves_on_in_its_input", "swap(&b.a, &b.b)"}, {"view_given_another_borrow", "r.right = b"},
			{"view_given_another_part_beside_changes", "cur.rows = list[:2]\n\tprintln(total(x))\n\tlist[0] = 10\n\tprintln(total(y))"},
		},
		fails: []string{"view_given_another_part_through_borrow", "view_of_the_caller_given_a_borrow", "view_rows_of_the_caller_given_a_borrow", "view_given_a_borrow_through_a_borrow", "view_given_through_a_borrow_then_read", "view_given_what_a_deferred_call_changes", "view_source_of_other_package"},
	},
	{
		section: viewUsed, rule: "A view is never given a borrow of its own storage, which moves when the view does",
		accepts: []use{{"view_lent_itself", "func (s Scanner) piece(i int) Piece from &s { return Piece{of: s.saved[i:s.size], from: i} }"}},
		fails:   []string{"view_of_its_own_storage"},
	},
	{
		section: viewReturned, rule: "A result that is a view borrows from the one parameter that it can borrow from, and the signature needs no clause then. With several such parameters `from p` names one and `from (a, b)` lists several, and with none the result has nothing to refer to",
		accepts: []use{
			{"view_records_of_a_page", "func (p Page) Row(i int) Row {"}, {"view_optional_and_failing", "func part(b []byte, from int, to int) Part? {"},
			{"view_optional_and_failing", "func must(b []byte, n int) Part ! TooShort {"}, {"view_with_type_parameters", "func (t Table[K, V]) Find(k K) Entry[K, V]? from t {"},
			{"view_moves_on_in_its_input", "func (c inout Cursor) back(was Cursor) Cursor from c {"},
			{"view_among_several_results", "func orElse(r Row, b []byte) Row from (r, b) {"}, {"view_among_several_results", "func (c Cell) text(b []byte, whole bool) []byte from (&c, b) {"},
		},
		fails: []string{"view_source_left_open", "view_of_a_copied_parameter", "view_that_refers_to_nothing"},
	},
	{
		section: viewReturned, rule: "Declarations stand in any order: a signature may return a view that is declared further on, and what the view borrows from is found as if it stood before",
		accepts: []use{
			{"view_declared_after_its_functions", "type Pick func(b []byte) Row"}, {"view_declared_after_its_functions", "pairs map[string]func(b []byte) Pair"},
			{"view_declared_after_its_functions", "find(k int) Row\n\tall() iter.Seq[Row] from receiver"},
		},
		fails: []string{"view_source_left_open"},
	},
	{
		section: viewReturned, rule: "The clause may name a field of the parameter. The view then borrows from there alone, and the rest of the value is changed while the view is used. The parameter is a struct that is no view: what a view borrows is held for the view as a whole",
		accepts: []use{
			{"view_from_a_field", "func (h head) list(from int) list from h.names { return list{of: h.names, from: from} }"}, {"view_from_a_field", "func (l inout lexer) next() token? from l.src {"},
			{"view_from_a_field", "func (r request) part(path bool) (token, int) from (r.raw, r.path) {"}, {"view_from_a_field", "func collect(h head) []token from h.raw {"},
			{"view_from_a_field", "lex.pos += 1"},
		},
		fails: []string{"view_from_a_field_held", "lending_a_field_misnamed", "view_narrower_name_in_a_list"},
	},
	{
		section: viewReturned, rule: "A view may be one of several results. Without a clause the views borrow, by the same rule, and every other result is a value that the caller comes to own; with one, each result borrows whose type is not copied. It is the same where the function can fail",
		accepts: []use{
			{"view_or_an_error_among_results", "p, n := cut(b, 2) or return"}, {"view_or_an_error_among_results", "or { Part{b: line[6:], n: 1}, 9 }"},
			{"view_among_several_results", "func cut(b []byte, sep byte) (Row, bool) {"}, {"view_among_several_results", "func (p Page) First() (Row, []int) {"},
			{"view_beside_a_function_value", "func counted(b []byte) (Row, mutating func() int) {"}, {"view_among_several_results", "func (p Page) Halves() (Row, Row) {"}, {"view_among_several_results", "func next(b []byte) (Row, []byte) from b {"},
		},
		fails: []string{"view_and_its_neighbours_returned", "view_beside_a_value_to_own", "view_beside_a_function_value_that_borrows", "view_for_a_function_beside_a_value"},
	},
	{
		section: viewReturned, rule: "A method that an interface lists may return a view. It borrows from the value that the method is called on, named `receiver`, or from a parameter, and the clause may be left out where the view can refer to one of them alone. A type implements it with a method whose view borrows from the same",
		accepts: []use{
			{"view_from_listed_methods", "type Rows interface { Row(i int) Row from receiver }"}, {"view_from_listed_methods", "type R3 interface { Row(i int) Row }"},
			{"view_from_listed_methods", "Next(n int) Row ! error from receiver"}, {"view_from_listed_methods", "if c := &as[i].(Rows) {"},
		},
		fails: []string{"view_from_listed_source_changed", "view_listed_with_unclear_source"},
	},
	{
		section: viewReturned, rule: "Every borrow in what is returned refers to what the named parameters lend: a borrow of another parameter, of a variable of the function or of a package variable is refused at the `return`",
		accepts: []use{{"view_records_of_a_page", "best = r"}, {"view_tokenizer", "ahead := l\n\treturn ahead.next()"}, {"view_of_a_slice_that_moved_its_ends", "rows = rows[1:]\n\treturn Of[[]int]{x: rows[0]}"}},
		fails:   []string{"view_from_beside_the_list", "view_from_one_of_two_ways", "view_returned_from_elsewhere", "view_returned_of_a_local_copy", "view_lends_itself_from_a_local", "view_source_of_other_package"},
	},
	{
		section: viewReturned, rule: "A parameter that is a view lends what the view refers to, so the view may change while the result is used. `from &p` lends the view as well: the result may refer to what the view holds itself, and the view then stays as it is",
		accepts: []use{
			{"view_tokenizer", "first := l.next() or { return }"}, {"view_program_parser", "v := p.operand() or return\n\tfor p.lex.Peek().Is(\"+\") {"},
			{"from_names_a_view_declared_later", "Step(r inout Row) (mutating func() int) from &r"}, {"view_lent_itself", "func (s Scanner) token() []byte from &s { return s.saved[:s.size] }"},
			{"view_lent_itself", "l := s.left()\n\ts.size = 3"}, {"view_lent_itself_or_none", "func (c Cell[T]) must(i int) int ! TooFar from &c {"}, {"view_lent_itself_or_none", "w := l.taken(3) or { return }"},
			{"view_without_a_name_lends", "k := key(rowOf(b))"}, {"view_without_a_name_lends", "h := &Seen{e: e}.hits()"}, {"view_without_a_name_lends", "return rowOf(b).rest()"},
		},
		fails: []string{"view_returned_of_its_own_storage", "view_lent_itself_and_moved", "view_clause_with_the_wrong_mark", "view_without_a_name_and_its_source", "view_without_a_name_lends_itself", "view_clause_offered_for_a_named_window"},
	},
	{
		section: viewOwned, rule: "A field that is marked `sink` takes its value over, as a parameter with that mode does. The view writes it, grows it and gives its parts away as any struct does, and it is freed with the view",
		accepts: []use{
			{"view_with_storage_of_its_own", "r.Headers = append(r.Headers, Header{Name: r.Path[:1], Value: r.Path[1:]})"}, {"view_with_storage_of_its_own", "s.log = Loud{name: \"s2\"}"},
			{"view_with_storage_of_its_own", "return replace(&r.Headers, []Header{})"}, {"view_parse_loop", "Headers   sink []Header"},
			{"view_program_parser", "p.vars = append(p.vars, Binding{Name: name.Text, Value: v})"},
		},
		fails: []string{"view_lent_what_is_given_away"},
	},
	{
		section: viewOwned, rule: "A view with an owned part whose type is moved is moved as well, with everything that it borrows. It is neither copied nor cloned",
		accepts: []use{{"view_with_storage_of_its_own", "n := done(r)"}, {"view_with_storage_of_its_own", "x := pop(&all) or { return }"}, {"view_with_storage_of_its_own", "var maybe Request? = parse(buf, \"maybe\")"}},
		fails:   []string{"view_that_owns_is_moved", "view_that_owns_used_after_a_move"},
	},
	{
		section: viewOwned, rule: "`from p` lends what the view borrows, which is there when the view is gone; what the view owns goes with the view, and is lent with `from &p`",
		accepts: []use{
			{"view_with_storage_of_its_own", "func (r Request) Header(name byte) []byte? from r {"}, {"view_with_storage_of_its_own", "func (r Request) All() []Header from &r { return r.Headers }"},
			{"view_with_storage_of_its_own", "b := r.Header('B') or { return }\n\tn := done(r)\n\tprintln(n, string(b), string(buf))"},
		},
		fails: []string{"view_lends_what_it_owns", "view_windows_of_rows_returned"},
	},
	{
		section: viewOwned, rule: "A parameter that is marked `sink` takes a view over, and a view in the default mode is a copy: the function may change it and hand it back, and what it hands back borrows only what the caller lent",
		accepts: []use{{"view_changed_by_the_function_it_goes_to", "in(&v.at, &v.marks)"}, {"view_changed_by_the_function_it_goes_to", "v = turned(turned(v))"}, {"view_taken_over_and_converted", "func three(b []byte, w sink W) W from w {\n\tw.list = append("}, {"view_taken_over_and_converted", "func two(v sink V) V from v {\n\tv.q = v.q[1:]"}},
		fails:   []string{"view_taken_over_and_given_back"},
	},
	{
		section: viewOwned, rule: "Views that are built the same way, with the same fields marked `sink`, are converted to each other. A view and an ordinary struct are not",
		accepts: []use{{"view_taken_over_and_converted", "p := P(v)"}, {"view_taken_over_and_converted", "y := X(W{q: b, list: []V{v, V(p)}})"}},
		fails:   []string{"view_converted_to_another_struct"},
	},
	{
		section: viewRows, rule: "A slice and an array own the views that they hold, and those borrow what they borrow: all of it stays lent while the slice or the array is used, also where only the number of its elements is asked for",
		accepts: []use{
			{"view_slices_and_arrays", "rows = append(rows, kept...)"}, {"view_slices_and_arrays", "swap(&rows[j], &rows[j-1])"}, {"view_slices_and_arrays", "grid[1][1], grid[0][0] = grid[0][0], grid[1][0]"},
			{"view_slices_and_arrays", "n := rows[0].n\n\tline = []byte(\"gone\")"}, {"view_in_loops", "a := [2]Row{v, Row{Key: b[i:], n: i}}"},
		},
		fails: []string{"view_rows_and_their_source"},
	},
	{
		section: viewRows, rule: "A slice of views that is cut, grown or emptied where it is goes on to hold the views that stay, and to borrow what it did. A new value for the whole slice ends that",
		accepts: []use{
			{"view_rows_cut_where_they_are", "last := open[len(open)-1]\n\t\topen = open[:len(open)-1]"}, {"view_rows_cut_where_they_are", "func (p inout Page) keep(n int) { p.rows = p.rows[:n] }"},
			{"view_rows_cut_where_they_are", "rows = []Row{}\n\tb[0] = 'x'"},
		},
		fails: []string{"view_that_owns_rows_grows_late"},
	},
	{
		section: viewRows, rule: "A view that is copied out of a window which a call lends borrows what the view there does, and not the place where it stood. The window itself, and a borrow of an element, hold that place. A window owns nothing, and is cloned where a slice of its own is asked for",
		accepts: []use{
			{"view_copied_out_of_a_window_of_several_sources", "r := both(rows, more)[0]\n\trows = append(rows, Row{}, Row{}, Row{})"}, {"view_copied_out_of_a_window_of_several_sources", "r := w[0]\n\ty[0] = 'k'"},
			{"view_copied_out_of_a_window", "for _, r := range p.All() {\n\t\tif r.Key[0] == c {\n\t\t\treturn r"}, {"view_copied_out_of_a_window", "func (p Page) key(i int) []byte from p { return p.All()[i].Key }"},
			{"view_copied_out_of_a_window", "z := tail(tail(xs))[i%2]\n\t\txs = append(xs, Row{Key: z.Key, n: z.n + 10})"},
		},
		fails: []string{"view_copied_out_of_a_window", "view_rows_where_an_owner_is_asked"},
	},
	{
		section: viewReturned, rule: "Each view among several results refers to what it was made of, also where the function can fail: to a variable that had a window or the handle of a map, where a field of a type parameter does, or to an interface value",
		accepts: []use{
			{"view_among_results_that_may_fail", "a, _ := two(xs, ys, false) or {"}, {"view_among_results_that_may_fail", "a, b := two(c.m, c.m, i == 1) or { return n }"},
		},
		fails: []string{"view_among_results_that_may_fail", "view_of_the_variable_of_a_case"},
	},
	{
		section: viewRows, rule: "A view that is taken out of a slice of views goes on when the slice is gone, and borrows what it did: a variable that had a window or the handle of a map is among that, where a field of a type parameter refers to it",
		accepts: []use{
			{"views_taken_out_of_a_slice_go_on", "return all[0]"}, {"views_taken_out_of_a_slice_go_on", "last = part[0]"},
			{"views_taken_out_of_a_slice_go_on", "func (l List) At(i int) Held[[]int] from l { return l.rows[i] }"},
			{"view_in_a_slice_kept_by_a_returned_literal", "return func(i int) int { return len(all[i].cells) }"},
		},
		fails: []string{"view_taken_out_of_a_slice_of_views", "view_in_a_slice_kept_by_a_returned_literal"},
	},
	{
		section: viewRows, rule: "A result that is a slice of views belongs to the caller, and its views borrow what the named parameter lends. With `from &rows` it is a window of `rows` itself",
		accepts: []use{
			{"view_slices_and_arrays", "func odd(rows []Row) []Row from rows {"}, {"view_slices_and_arrays", "func most(rows []Row, n int) []Row from &rows { return rows[:n] }"},
			{"view_slices_and_arrays", "func split(buf []byte, sep byte) []Row {"},
		},
		fails: []string{"view_windows_of_rows_returned", "view_window_of_a_list_returned"},
	},
	{
		section: viewHeld, rule: "A deferred call that is given a view where it is uses the view when it runs, and what the view borrows by then is left as it is by every call that runs before it. The way that leads there counts: what holds in one branch does not bind the other",
		accepts: []use{
			{"view_deferred_where_it_is", "defer fresh(&b, 'x')\n\tdefer poke(&b, 'y')\n\tr := Row{Key: b}\n\tdefer show(&r)\n\tdefer r.peek()"},
			{"view_deferred_where_it_is", "defer show(&r)\n\tdefer fresh(&c, 'z')\n\tr.Key = b[n:]"}, {"view_deferred_where_it_is", "b = append(b, 's')"}, {"view_deferred_where_it_is", "r = Row{n: 5}\n\tb[0] = 'A'"},
		},
		fails: []string{"view_deferred_beside_its_source"},
	},
	{
		section: viewHeld, rule: "A deferred call that is given a view as a value, copied or moved, holds what the view borrows until it has run: that is declared outside of any block, and is left as it is from the `defer` statement on",
		accepts: []use{
			{"view_deferred", "defer r.show(\"last\")"}, {"view_deferred_and_taken_over", "defer last(Page{src: b, rows: split(b)})"},
			{"view_deferred_and_taken_over", "defer poke(&b)\n\tdefer done(\"before\", split(b))"}, {"view_deferred_and_taken_over", "defer done(\"taken\", replace(&p.rows, []Row{}))"},
			{"view_deferred_and_taken_over", "defer look(split(b))\n\t\treturn\n\t}\n\tb = []byte(\"another\")"},
		},
		fails: []string{"view_deferred_and_taken_over"},
	},
	{
		section: viewHeld, rule: "While a view is used, everything that it refers to may be read, and is not changed, moved or freed. That holds for a copy of the view, for a view that was made from another, and for one that holds it",
		accepts: []use{
			{"view_source_read_while_held", "println(string(w.text), r.Line(), len(r.data))"}, {"view_source_read_while_held", "r.data = append(r.data, '!')"},
			{"view_given_another_borrow", "a = append(a, i)"}, {"view_parameters", "b[3] = 'X'"},
			{"view_http_connection", "start += req.Size // the last use of req: buf is free again\n\t\tconn.Write(resp.Bytes) or return"},
			{"view_http_connection", "copy(buf, buf[start:end])"},
		},
		fails: []string{"view_source_changed_while_held", "view_of_a_buffer_that_is_refilled", "view_outlives_its_source", "view_source_of_other_package", "view_kept_past_the_next_read"},
	},
	{
		section: viewHeld, rule: "A window has a start and a length of its own, in a variable or in the block that makes it. A field that is declared as a slice takes these over and refers to the elements alone. A field that is declared with a type parameter refers to the place of its value: to the variable, which stays and is given no other window while the view is used, and which a function that returns the view does not outlive",
		accepts: []use{
			{"view_window_that_stays", "r := bits(ys)\n\tys = ys[1:]"}, {"view_window_that_stays", "ys := xs[1:]\n\treturn R{x: ys}"},
			{"view_window_that_stays", "q := P[[]int]{x: xs[1:]}"}, {"view_window_that_stays", "defer show(p)"},
		},
		fails: []string{"view_window_returned", "view_window_changed_or_gone", "view_window_captured_by_a_returned_literal"},
	},
	{
		section: viewHeld, rule: "A panic leaves what a view refers to whole, and frees once what the view owns and what it borrows",
		accepts:     []use{{"view_and_panics", "x := l.rest[0]"}, {"view_and_panics_with_storage", "r = made(b, \"s\", i-1)"}},
		onlyAccepts: "what a panic frees shows when the program runs",
	},
	{
		section: viewCalled, rule: "A function literal that is called where it stands, lent to a call or deferred uses the views around it where they are, and so does the body of a loop over a function. What such a view borrows stays lent for as long as the function value is used",
		accepts: []use{
			{"view_captured_by_a_literal", "h := func() int { return r.size() + r.n }"}, {"view_captured_with_others", "change(func() { rows = append(rows, rows[0]) })"},
			{"view_captured_by_a_deferred_literal", "defer func() { println(\"end\", string(r.Key), r.n) }()\n\tr = Row{Key: c}\n\tb[0] = 'x'"},
			{"view_captured_by_the_body_of_a_loop", "for i := range count { r.n += i; if i < 3 { r.cut() } }"},
		},
		fails: []string{"view_captured_and_its_source_changed"},
	},
	{
		section: viewCalled, rule: "A function literal that is stored, returned or given away owns what it captures, and a view owns nothing of what it borrows. Such a literal captures no view, unless the function returns it under a `from` clause, and is given what it needs of the view as values of its own",
		accepts: []use{{"view_captured_with_others", "n, key := r.n, clone(r.Key)\n\tf := held(func() int { return n + len(key) })"}},
		fails:   []string{"view_captured_by_a_literal_that_escapes", "view_sequence_kept_or_without_a_clause"},
	},
	{
		section: viewCalled, rule: "A function value that is returned under `from l`, where `l` is a view, borrows what `l` refers to. The literal holds a copy of `l`, or another view that borrows from there, and the function value may be used when `l` is gone or was given another value. What it borrows stays as it is until then",
		accepts: []use{
			{"view_lends_a_sequence", "func (l Leaf) All() iter.Seq[Row] from l {"}, {"view_lends_a_sequence", "leaf := p.leaf()\n\treturn func(yield func(Row) bool) {"},
			{"view_lends_a_sequence", "func rows(l Leaf) iter.Seq[Row] from l { return l.All() }"}, {"view_lends_a_sequence", "func each3(r sink Row) iter.Seq[Row] from r {"},
			{"view_taken_over_behind_a_flag", "if len(b) > 1 {\n\t\tprintln(size(p)())"}, {"view_taken_over_behind_a_flag", "f := with(q, fresh(4))"}, {"view_taken_over_behind_a_flag", "return count(rows)"},
		},
		fails: []string{"view_sequence_source_changed", "view_sequence_from_something_else"},
	},
	{
		section: viewCalled, rule: "A function value that borrows through a view, or a field of one, borrows what that refers to. Where it is the caller's, the functions around hand the function value on, and the views on the way may end",
		accepts: []use{
			{"view_handed_on_as_a_function_value", "func inner(p Page) (func() int) from p { return size(leaf(p)) }"}, {"view_handed_on_as_a_function_value", "func handOn(b Book) (func() int) from b.last { return ofLast(b) }"},
			{"view_part_borrowed_by_a_function_value", "return size(r.Key[1:])"}, {"view_part_borrowed_by_a_function_value", "if b := &x.of[key] {\n\t\treturn size(b)"},
		},
		fails: []string{"view_part_borrowed_by_a_function_value"},
	},
	{
		section: viewCalled, rule: "Under `from &l` the function value uses the view itself where it is, which stays lent with what it refers to. One that changes an `inout` view, and one that reads what the view owns, are returned so",
		accepts: []use{
			{"view_itself_lent_to_a_function_value", "func (l inout Lexer) Words() (mutating func(yield func([]byte) bool)) from &l {"},
			{"view_itself_lent_to_a_function_value", "func (r Req) Nums() iter.Seq[int] from &r {"}, {"view_itself_lent_to_a_function_value", "func each(rows []Row) iter.Seq[Row] from &rows {"},
		},
		fails: []string{"view_sequence_with_a_copy_of_the_view", "view_sequence_source_changed"},
	},
	{
		section: viewCalled, rule: "A method of a view is a value that uses the view where it is. It is passed to a call, also for a view that no variable holds, or held in a variable that is only called or passed on, and it is not kept. The view and what it borrows stay as they are for as long as it is used",
		accepts: []use{
			{"view_method_value", "println(run(r.tail().size)-1)"}, {"view_method_value", "f, g := r.size, r.at"}, {"view_method_value", "twice(r.cut)"},
			{"view_method_value", "for x := range r.each {"},
		},
		fails: []string{"view_method_value_kept", "view_method_value_and_changes"},
	},
	{
		section: viewCalled, rule: "A deferred call that is given a function value which borrows from a view, or which uses one, holds what the view borrows until it runs. The function value may be called before that. A copy of a view leaves the view that it was copied from free",
		accepts: []use{
			{"view_copied_beside_function_values", "defer drive(cut)\n\tcut()\n\tdrive(cut)"}, {"view_copied_beside_function_values", "cut := a.cuts()\n\tb.cut()"},
			{"view_copied_beside_function_values", "cut()\n\tmore()"},
		},
		fails: []string{"view_function_value_given_to_a_deferred_call"},
	},
	{
		section: viewCalled, rule: "The body of a loop over a function returns a view from the function around the loop, as every loop does, and leaves it with `none`, with an error or by `or return`. What an item of the loop borrows is lent for one turn, and is not returned",
		accepts: []use{
			{"view_and_a_loop_that_is_left", "for i := range count { if i > n { return none } }"}, {"view_and_a_loop_that_is_left", "x := fail(i) or return"},
			{"rangefunc_body_returns_views", "return r"}, {"rangefunc_body_returns_views", "return Own{key: b[i:], errs: seen}"},
			{"rangefunc_body_returns_views", "return Row{Key: b[i:i+j], n: i}"}, {"rangefunc_body_returns_borrows_and_panics", "return Own{key: b[v:], errs: []string{\"e\"}, f: file{name: \"in\", tags: []int{v}}}"},
		},
		fails: []string{"view_returned_from_a_loop_over_a_function", "view_sequence_gathered_in_a_list", "rangefunc_body_returns_what_ends_with_the_turn"},
	},
	{
		section: viewCalled, rule: "A literal that changes a view of the function around it stores there what the view borrows already, and nothing else: that function is not told what the literal stores",
		accepts: []use{
			{"view_captured_by_a_literal", "change(func() { r.Key = r.Key[1:] })"}, {"view_captured_by_a_literal", "func next(r inout Row) { change(func() { r.Key = r.Key[1:]; r.n++ }) }"},
			{"view_captured_with_others", "change(func() { rows[0].n = 9; rows[1] = rows[2] })"},
		},
		fails: []string{"view_given_another_source_by_a_literal"},
	},
	{
		section: viewCalled, rule: "A function value is lent the views that it is passed for one call, and a loop over a function lends its body each view for one turn. Neither keeps them for longer. What they borrow stays as it is until the call has ended, and for a deferred call until the function returns",
		accepts: []use{
			{"view_lent_to_a_function_value", "with(b, func(r Row) { n = len(r.Key) })"}, {"view_lent_to_a_function_value", "change(&r, func(x inout Row) { x.Key = x.Key[1:] })"},
			{"view_in_a_sequence", "for r := range l.Rows { out = append(out, clone(r.Key)) }"}, {"view_in_a_sequence", "println(total2(l.Rows))"},
			{"view_lent_to_a_deferred_function_value", "defer f(Row{Key: b})"}, {"view_btree_scan", "out = append(out, clone(r.Key))"},
			{"view_btree_scan", "for r := range leaf.Rows {"},
		},
		fails: []string{"view_kept_by_a_literal_or_a_loop", "view_of_a_page_kept_after_the_call", "view_lent_to_a_function_value_and_changed"},
	},
	{
		section: viewCalled, rule: "A function that returns a view is a value like any other, and its type says which parameter the view borrows from: by its clause, or without one where the view can borrow from one parameter alone. The view may outlive the function value. A literal returns what its parameter lends, and never what it captured",
		accepts: []use{
			{"view_returned_by_a_function_value", "f := rowOf"}, {"view_returned_by_a_function_value", "println(each(b, func(b []byte) Row { return Row{Key: b[1:], n: 0} }))"},
			{"view_returned_by_a_function_value", "r := fs[0](b)\n\tfs = []func(b []byte) Row{}\n\tprintln(len(r.Key), len(fs))"},
			{"lending_through_function_values", "func run(b []byte, f func(b []byte) Row ! Bad) {"},
		},
		fails: []string{"view_returned_by_a_function_value_and_changed", "function_literal_returns_what_it_may_not", "function_types_that_borrow_otherwise", "view_function_as_a_value"},
	},
}

// TestEveryRuleOnViewsHasItsCases checks the table of views in the same way as the tables of
// generics, with the cases named `view_`.
func TestEveryRuleOnViewsHasItsCases(t *testing.T) {
	rulesHaveTheirCases(t, viewRules, "view_", "of views")
}
