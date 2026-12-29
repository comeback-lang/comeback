package tests

import "testing"

const (
	arenaValues = "Escape hatches: an arena owns its values"
	arenaLends  = "Escape hatches: an arena lends its values"
	arenaLogs   = "Escape hatches: Logs and Refs"
	arenaPlaces = "Escape hatches: cursors"
)

// arenaRules has a row for each thing that a program relies on in the generational arena of the
// package `arena`. The package is written in comeback, so what is refused is refused by the rules
// of the language; the must-fail cases pin what the messages say of the package.
var arenaRules = []bodyRule{
	{
		section: arenaValues, rule: "`Insert` moves a value into the arena and gives the handle that finds it, `Remove` gives the value away. The zero value of an arena is an arena without values, so there is no function that makes one",
		accepts: []use{
			{"arena_handles", "first := nodes.Insert(Node{name: \"first\"})"}, {"arena_handles", "old := nodes.Remove(first) or { return }"},
			{"arena_handles", "var nodes arena.Arena[Node]\n\tprintln(nodes.Len())"}, {"arena_loops", "items.Remove(hs[1])"},
		},
		fails: []string{"arena_owns_what_it_is_given", "arena_needs_no_new", "arena_value_moved_out", "arena_without_its_import"},
	},
	{
		section: arenaValues, rule: "A handle whose value was removed finds nothing, also where another value has taken the room. A lookup gives `T?`, so the program says what happens then",
		accepts: []use{
			{"arena_handles", "println(nodes.Remove(first) == none, nodes.At(first) == none, nodes.Len())"},
			{"arena_handles", "println(third == first, name(nodes, first), name(nodes, third), nodes.Len())"},
			{"arena_handles", "println(name(nodes, zero), nodes.Remove(zero) == none, zero == arena.Handle[Node]{})"},
			{"arena_handles", "println(nodes.Remove(other) == none, nodes.Get(other) == none, nodes.Len(), twin.Len())"},
		},
		fails: []string{"arena_lookup_not_unwrapped"},
	},
	{
		section: arenaValues, rule: "`Clear` takes every value out, in the order of the slots, and the slots are used again from the first one on. No handle that was given before finds anything from then on",
		accepts: []use{
			{"arena_cleared", "println(items.Len(), name(items, old[0]), name(items, old[1]), items.Remove(old[3]) == none)"},
			{"arena_cleared", "println(\" \", name(items, h), name(items, now[i]), h == now[i])"},
			{"arena_cleared", "println(words.Get(kept) or { \"(gone)\" }, twin.Len(), twin.Get(kept) == none)"},
		},
		fails: []string{"arena_cleared_while_lent", "arena_cleared_by_other_words"},
	},
	{
		section: arenaValues, rule: "A handle owns nothing: it is copied, compared, and the key of a map. Its type says the type of the value it finds, and what it is made of belongs to the package",
		accepts: []use{
			{"arena_handles", "seen := map[arena.Handle[Node]]int{first: 1}"}, {"arena_handles", "println(again == first, first == second)"},
			{"arena_lru_cache", "keys(c)"},
		},
		fails: []string{"arena_handle_of_another_type"},
	},
	{
		section: arenaValues, rule: "A clone of an arena has values of its own, which the same handles find",
		accepts:     []use{{"arena_handles", "twin := clone(nodes)"}},
		onlyAccepts: "`clone` takes every type whose parts can be cloned; what it refuses is in the table of ownership",
	},
	{
		section: arenaValues, rule: "An arena holds values of every type: types that are moved, function values, interface values, optionals, types without size, and arenas",
		accepts: []use{
			{"arena_of_every_kind", "var calls arena.Arena[mutating func(int) int]"}, {"arena_of_every_kind", "var maybe arena.Arena[string?]"},
			{"arena_of_every_kind", "var marks arena.Arena[empty]"}, {"arena_of_every_kind", "var rows arena.Arena[arena.Arena[string]]"},
			{"arena_of_every_kind", "var mixed arena.Arena[Either]"},
		},
		onlyAccepts: "the type parameter has the constraint `any`, which every type meets",
	},
	{
		section: arenaLends, rule: "`Get` lends a value to read it and `At` lends it to change it. The arena is lent for as long as the value is in use: nothing is added or removed meanwhile",
		accepts: []use{
			{"arena_handles", "(nodes.At(first) or { return }).next = second"}, {"arena_handles", "n := nodes.Get(first) or { return }"},
			{"arena_of_every_kind", "list := &lists.At(l) or { return }\n\tlist = append(list, 3)"},
		},
		fails: []string{"arena_changed_while_a_value_is_lent", "arena_written_through_what_only_reads", "arena_used_as_a_map", "arena_of_the_programs_own"},
	},
	{
		section: arenaLends, rule: "`All()` gives the loop each handle with its value to read it, and `Each`, which is named and not called, to change it. The order is that of the slots. What is to be removed is gathered, and removed after the loop",
		accepts: []use{
			{"arena_loops", "for h, i := range items.All() {"}, {"arena_loops", "for _, i := range items.Each {"},
			{"arena_loops", "gone = append(gone, h)"}, {"arena_loops", "return i.name"},
		},
		fails: []string{"arena_changed_in_a_loop_over_it", "arena_written_through_what_only_reads", "arena_used_as_a_map"},
	},
	{
		section: arenaLogs, rule: "`Push` moves a value into a Log and gives the Ref that finds it, and `PushAll` moves a slice of values in and gives their Span. Nothing is taken out: the values go with the Log, each freed once",
		accepts: []use{
			{"arena_log_tree", "r := f.nodes.Push(Node{name: name, kids: span})"}, {"arena_log_tree", "span := f.links.PushAll(kids)"},
			{"arena_log_of_every_kind", "l.PushAll([]Loud{})"}, {"arena_log_of_every_kind", "var none_ arena.Span[int]"},
		},
		fails: []string{"arena_log_value_kept", "arena_log_used_as_a_slice"},
	},
	{
		section: arenaLogs, rule: "`Get`, `At` and `Items` panic for a Ref or a Span that is out of range, and say the type of the Log, the Ref and the length. `Lookup` gives none for a Ref that comes from outside. `RefFrom` makes a Ref of an index, and none of the 256 largest numbers is one",
		accepts: []use{
			{"arena_log_misses", "println(try(\"Get\", func() { println(short.Get(r).name) }))"}, {"arena_log_misses", "short.Lookup(r) == none"},
			{"arena_log_misses", "arena.RefFrom[Node](4294967040)"}, {"arena_log_misses", "last.Ref(2)"},
		},
		onlyAccepts: "a Ref does not know its Log, so what is out of range is seen when the program runs",
	},
	{
		section: arenaLogs, rule: "A Ref and a Span own nothing, and their type says the type of the values that they find",
		accepts: []use{
			{"arena_log_tree", "names := map[NodeRef]string{root: \"the root\"}"}, {"arena_log_tree", "root == arena.RefFrom[Node](4)"},
		},
		fails: []string{"arena_ref_of_another_type", "instances_told_apart_are_not_converted"},
	},
	{
		section: arenaLogs, rule: "A Ref always names a value and has no zero value, so each place that would start as one is given its Ref. A `Ref[T]?` may be none, and takes 4 bytes as a Ref does: the index 0 is a value there and not none",
		accepts: []use{
			{"arena_ref_that_may_be_absent", "o = first\n\tprintln(show(o), o == none"}, {"arena_ref_that_may_be_absent", "unsafe.Sizeof(o), unsafe.Sizeof(oo), unsafe.Sizeof(m)"},
			{"arena_ref_that_may_be_absent", "seen := map[NodeRef?]string{none: \"nothing\", first: \"first\""}, {"arena_ref_that_may_be_absent", "shown.Set(b, root)"},
		},
		fails: []string{"arena_ref_without_a_value", "arena_ref_used_before_it_is_given"},
	},
	{
		section: arenaLogs, rule: "What a Log lends stays in it, and the Log is lent for as long as that is in use: nothing is added meanwhile. `All()` and `Each` give a loop each Ref with its value, in the order in which they were added",
		accepts: []use{
			{"arena_log_tree", "f.nodes.At(f.links.Get(span.Ref(i))).parent = r"}, {"arena_log_tree", "for r, n := range f.nodes.All() {"},
			{"arena_log_tree", "for r, n := range f.nodes.Each {"}, {"arena_log_of_every_kind", "list := &lists.At(r)\n\tlist = append(list, 3)"},
			{"arena_log_changed_by_its_refs", "if n := &maybe.Get(m) {"},
		},
		fails: []string{"arena_log_changed_while_a_value_is_lent", "arena_log_value_kept", "arena_element_that_is_an_optional"},
	},
	{
		section: arenaLogs, rule: "`Refs()` of a Log and of a Span gives a loop each Ref and borrows nothing, so the loop changes the Log. What it adds is not visited",
		accepts: []use{
			{"arena_log_changed_by_its_refs", "for r := range kids.Refs() {\n\t\tnodes.At(r).up = root"}, {"arena_log_changed_by_its_refs", "for r := range nodes.Refs() {"},
		},
		fails: []string{"arena_log_by_the_habits_of_go"},
	},
	{
		section: arenaLogs, rule: "A Log holds values of every type, and each value goes with the Log",
		accepts: []use{
			{"arena_log_of_every_kind", "var calls arena.Log[mutating func(int) int]"}, {"arena_log_of_every_kind", "var maybe arena.Log[string?]"},
			{"arena_log_of_every_kind", "var marks arena.Log[empty]"}, {"arena_log_of_every_kind", "var owners arena.Log[shared Loud]"},
		},
		onlyAccepts: "the type parameter has the constraint `any`, which every type meets",
	},
	{
		section: arenaLogs, rule: "A Table keeps a value for each Ref that it is given one for. `Get` and `At` give none where there is none, `Set` puts a value, `AtOr` puts one where there is none and lends the place, and `Remove` takes one out",
		accepts: []use{
			{"arena_log_tree", "size.AtOr(p, 0) += 1"}, {"arena_log_of_every_kind", "t.Set(s.Ref(2), loud(\"T\"))"},
			{"arena_log_misses", "println(notes.Get(r) == none, notes.At(r) == none)"}, {"arena_log_tree", "for r, n := range size.All() {"},
			{"arena_log_changed_by_its_refs", "if v := t.Remove(root) {"},
		},
		fails: []string{"arena_log_used_as_a_slice", "arena_log_value_kept", "arena_log_by_the_habits_of_go"},
	},
	{
		section: arenaPlaces, rule: "A cursor has the fields and the methods of the value that it is at, those that an embedded struct gives too, and nothing of its own is in the way. A field that is a Ref, a Span of the type of a Log or a Span of Refs, or an optional Ref, is read as a cursor, or as a list of cursors",
		accepts: []use{
			{"arena_cursor_reads", "println(n.name, n.line, n.Title(\"the \"), len(n.name))"}, {"arena_cursor_reads", "for i, s := range n.body.All() {\n\t\tprintln(i, s.text, s.node.name, s.node.line)"},
			{"arena_cursor_reads", "println(n.body.Len(), n.body.Get(1).text, n.args.Get(1).name)"}, {"arena_cursor_reads", "println((n.owner or return).name)"},
			{"arena_cursor_of_another_package", "arena.CursorOf"},
		},
		fails: []string{"arena_cursor_names", "arena_cursor_of_a_hidden_log"},
	},
	{
		section: arenaPlaces, rule: "`*n` is the value itself, whose links are Refs, and it is lent where a parameter asks for a value of the type. For everything else that a value does the program writes `*n`",
		accepts: []use{
			{"arena_cursor_reads", "println((*n).next == y, (*n).args.Len(), arena.RefOf(n) == z)"}, {"arena_cursor_reads", "show(*n)\n\tshow(n)"},
		},
		fails: []string{"arena_cursor_for_a_value", "arena_cursor_value_moved_out", "arena_cursor_not_as_a_value"},
	},
	{
		section: arenaPlaces, rule: "What is read through a cursor, or compared with one, is no call: the length of an array is a constant there, and a place that is found with it is the same place where it is written twice",
		accepts: []use{
			{"arena_cursor_in_a_place", "rows[(n.next or return).at] = append(rows[(n.next or return).at], 7)"}, {"arena_cursor_in_a_place", "const N = len(n.owner.marks)"},
			{"arena_cursor_in_a_place", "same[n.owner == m] = append(same[n.owner == m], 1)"}, {"arena_cursor_of_a_declared_type", "found[at.value] = append(found[at.value], 6)"},
		},
		fails: []string{"arena_cursor_in_a_place"},
	},
	{
		section: arenaPlaces, rule: "`CursorOf` makes a cursor of a Ref where the field of the Log can be named, `Follow` leads from a cursor to a Ref that it does not read itself, and `RefOf` gives the Ref back, which is what a graph keeps",
		accepts: []use{
			{"arena_cursor_reads", "println(arena.Follow(n, to).name)"}, {"arena_cursor_misses", "arena.CursorOf(g, far)"},
		},
		fails: []string{"arena_cursor_of_a_hidden_log", "arena_cursor_for_a_ref", "arena_cursor_for_a_ref_in_a_long_line", "arena_cursor_arguments"},
	},
	{
		section: arenaPlaces, rule: "A graph is a struct that has exactly one field which is a Log of the type that a cursor is at. A generic graph is held to it for all of its type arguments, and a type parameter is no graph: what is read there without following a link is read",
		accepts: []use{
			{"arena_cursor_of_a_generic_graph", "arena.CursorOf(g, "}, {"arena_cursor_of_a_generic_graph", "func keyOf[G any](v arena.Cursor[G, Vertex[bool]]) bool {"},
			{"arena_cursor_of_logs_that_differ", "type Index[K any] struct {\n\tkeys    arena.Log[K]\n\tentries arena.Log[Entry[K]]"},
			{"arena_cursor_of_logs_that_differ", "type Plot[N Number] struct {\n\tpoints arena.Log[N]\n\tlabels arena.Log[Label]"},
			{"arena_cursor_of_logs_that_differ", "type Scale[N Number] struct {\n\tstep   N\n\tlabels arena.Log[Label]"},
			{"arena_cursor_of_logs_that_differ", "type Marked[K any, Id comparable, C copyable, S Shown, P Point] struct"},
			{"arena_cursor_of_logs_that_differ", "type Apart[A interface { int }, B interface { string | []int }] struct"},
		},
		fails: []string{"arena_cursor_of_no_graph", "arena_cursor_of_two_logs", "arena_cursor_link_to_nowhere", "arena_cursor_list_to_nowhere", "arena_cursor_of_a_type_parameter"},
	},
	{
		section: arenaPlaces, rule: "Two cursors are equal when they are the same place of the same graph",
		accepts: []use{
			{"arena_cursor_compared", "for at != whole {"}, {"arena_cursor_compared", "n.parent == l, l == n.parent"},
			{"arena_cursor_compared", "arena.CursorOf(u, other) == arena.CursorOf(t, root)"},
			{"arena_cursor_of_a_lent_graph", "println(\"small:\", isAt(t, arena.CursorOf(t, r), r), isAt(u, arena.CursorOf(t, r), r))"},
		},
		fails: []string{"arena_cursor_for_a_ref"},
	},
	{
		section: arenaPlaces, rule: "A `switch` over cursors compares its value, which is computed once, with each case as `==` does; where the value may be missing, `case none` asks for that",
		accepts: []use{
			{"arena_cursor_switched", "switch n {"}, {"arena_cursor_switched", "switch n.parent {"}, {"arena_cursor_switched", "case a, b:"},
			{"arena_cursor_switched", "switch x := fetch(t, left, \"value\"); fetch(t, right, x.name) {"}, {"arena_cursor_switched", "t.nodes.Push(Node{name: \"more\"})"},
		},
		fails: []string{"arena_cursor_switched_wrongly", "arena_cursor_switched_while_changed"},
	},
	{
		section: arenaPlaces, rule: "A cursor is a view: it borrows the whole graph for reading, is kept where a view is, and what is read through it is lent from the graph and stays when the cursor is gone",
		accepts: []use{
			{"arena_cursor_kept_and_passed", "[]At{"}, {"arena_cursor_reads", "func up(n NodeAt) NodeAt? from n {"},
		},
		fails: []string{"arena_cursor_kept", "arena_cursor_graph_changed", "arena_cursor_written_through", "arena_cursor_of_a_loop_kept", "arena_cursor_of_a_loop_returned"},
	},
	{
		section: arenaPlaces, rule: "A type that is declared over a cursor reads as the cursor does and has methods of its own. What a link reads as is a cursor of the package, and a conversion puts it under the type",
		accepts:     []use{{"arena_cursor_of_a_declared_type", "type Place arena.Cursor["}, {"arena_cursor_of_a_declared_type", "type LabelAt[K any] arena.Cursor[Labels[K], Label[K]]"}, {"arena_cursor_of_a_declared_type", "arena.RefOf(p) == c, arena.Follow(q, a).value"}},
		onlyAccepts: "what the type refuses is what every declared type refuses, and what every cursor does",
	},
	{
		section: arenaPlaces, rule: "The package that declares a graph declares methods of its cursors, in the default mode, on another name for the cursor or on the cursor written out, and they are called on what a link reads as",
		accepts: []use{
			{"arena_cursor_methods", "func (n NodeAt) Text() string {"}, {"arena_cursor_methods", "func (s arena.Cursor[File, Symbol]) Used() bool { return s.uses > 0 }"},
			{"arena_cursor_methods", "func (n NodeAt) Pick[T any](x sink T, y sink T) T {"}, {"arena_cursor_methods", "s.decl.Root().Text()"}, {"arena_cursor_methods", "shown(c.Text)"},
			{"arena_program_type_checker", "program.Files[1].Top().AsFunctionDeclaration().SymbolName()"},
		},
		fails: []string{"arena_cursor_method_receivers", "arena_cursor_method_of_an_import", "arena_cursor_method_calls", "arena_cursor_method_of_a_type_of_its_own", "arena_cursor_method_changes_the_graph"},
	},
	{
		section: arenaPlaces, rule: "A method of a cursor, or of a type that is declared over one, has a name that the value does not use; one of a cursor is found from every package and hidden as any other name is, and no other package declares one",
		accepts: []use{
			{"arena_cursor_methods_of_another_package", "println(n.Path(), n.Depth(), n.Text(), deepest(n, 1))"}, {"arena_cursor_methods_of_another_package", "first.Path()"},
			{"arena_cursor_method_panics", "func (n arena.Cursor[File, Node]) Second() int { return n.First() }"},
			{"arena_cursor_methods_written_out", "func (e EdgeAt) ref() arena.Ref[ControlFlowNode] { return (*e).to }"}, {"arena_cursor_methods_named_alike", "arena.CursorOf(f, s).Text(), arena.CursorOf(f, w).Text()"},
		},
		fails: []string{"arena_cursor_method_names", "arena_cursor_names_of_a_declared_type", "arena_cursor_method_of_another_package"},
	},
	{
		section: arenaPlaces, rule: "A cursor borrows its graph and not the Ref, so a function that returns one is lent the graph",
		accepts: []use{
			{"arena_cursor_methods", "func (f File) At(r NodeRef) NodeAt from f { return arena.CursorOf(f, r) }"},
		},
		fails: []string{"arena_cursor_from_no_graph"},
	},
	{
		section: arenaPlaces, rule: "A Ref that is out of range panics where a cursor is made of it, or where the link that has it is read",
		accepts: []use{
			{"arena_cursor_misses", "says(\"a link\", func() { println(n.next == none) })"}, {"arena_cursor_misses", "n.uses.Get(1) == n"},
		},
		onlyAccepts: "a Ref does not know its Log, so what is out of range is seen when the program runs",
	},
}

// TestEveryRuleOnArenasHasItsCases checks the table of arenas as the tables of generics are
// checked, with the cases named `arena_`.
func TestEveryRuleOnArenasHasItsCases(t *testing.T) {
	rulesHaveTheirCases(t, arenaRules, "arena_", "of arenas")
}
