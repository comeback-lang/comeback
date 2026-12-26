package tests

import "testing"

const (
	sharedType   = "Escape hatches: the type `shared T`"
	sharedOwners = "Escape hatches: the owners of a shared value"
	sharedRead   = "Escape hatches: a shared value is read where it is"
	sharedNever  = "Escape hatches: nothing writes a shared value"
	sharedCalls  = "Escape hatches: a shared value stands for the value in calls"
	sharedIface  = "Escape hatches: a shared value behind an interface or a constraint"
)

// sharedRules has a row for each rule on values with several owners.
var sharedRules = []bodyRule{
	{
		section: sharedType, rule: "`shared T` is a type wherever a type is written, and binds as `*` does: `shared T?` is an optional of a shared value, `shared []T` shares a slice. `T` is every type that holds no borrow",
		accepts: []use{
			{"shared_in_types", "may    shared Blob?"}, {"shared_in_types", "words  shared []string"}, {"shared_in_types", "deep   shared shared int"},
			{"shared_in_types", "run    shared (func(int) int)"}, {"shared_in_types", "func parse(s string) shared Blob ! error {"},
		},
		fails: []string{"shared_cannot_hold_a_view"},
	},
	{
		section: sharedType, rule: "`shared(v)` moves `v` into storage of its own and returns the first owner. It takes one value, and is no value itself",
		accepts: []use{{"shared_freed_by_its_last_owner", "return shared(Loud{name: name})"}, {"shared_in_types", "deep: shared(shared(7))"}},
		fails:   []string{"shared_made_of_what_is_no_value", "shared_literal_without_parentheses", "shared_value_wanted", "shared_by_the_habits_of_go"},
	},
	{
		section: sharedType, rule: "The word is one of the language only in front of a type. Everywhere else it is a name: of a variable, of a parameter, or of a field, so that `shared T` alone in a struct is a field with that name and nothing is embedded",
		accepts: []use{
			{"shared_as_a_name", "shared := func(n int) int { return n + 1 }"}, {"shared_as_a_name", "func set(shared bool, n int) Cache {"},
			{"shared_as_a_name", "func both(c shared Cache, shared int) int {"}, {"shared_as_a_name", "shared []int"},
			{"shared_as_a_name", "func grow(shared inout var []int, more sink Cache) {"}, {"shared_as_a_name", "func load(n int) (int, shared Cache) {"},
			{"shared_as_a_name", "func named(n int) (doubled int, shared bool) {"},
		},
		fails: []string{"shared_is_not_embedded", "shared_as_the_name_by_mistake", "shared_before_the_name", "shared_before_the_mode", "shared_read_as_a_type"},
	},
	{
		section: sharedType, rule: "A shared value is one word, and so is an optional of one. It has no zero value: nothing is shared until a value is",
		accepts: []use{{"shared_in_types", "unsafe.Sizeof(s.may) == word"}, {"shared_config_and_tree", "left, right shared Node?"}},
		fails:   []string{"shared_without_a_value", "shared_read_before_it_has_a_value"},
	},
	{
		section: sharedType, rule: "A type can be declared as a shared one. The methods are those of the value, so it has none of its own",
		accepts: []use{{"shared_in_types", "type Handle shared Blob"}, {"shared_in_types", "b := (shared Blob)(h)"}},
		fails:   []string{"shared_type_with_methods"},
	},
	{
		section: sharedOwners, rule: "A copy is one more owner. The last owner that goes frees the value, with its cleanup method, whatever held it: a variable, a field, an element, an entry, an optional, a function value",
		accepts: []use{
			{"shared_freed_by_its_last_owner", "list := []shared Loud{a, a}"}, {"shared_freed_by_its_last_owner", "names := map[string]shared Loud{\"x\": a}"},
			{"shared_freed_by_its_last_owner", "_ = loud(\"nothing keeps it\")"}, {"shared_freed_by_its_last_owner", "f := func() { println(\"in the literal\", a.name) }"},
			{"shared_freed_by_its_last_owner", "list = shared(Link{n: i, next: list})"}, {"shared_kept_in_values", "var n Namer = two"},
		},
		onlyAccepts: "a copy of an owner is always allowed; what is refused is a borrow that outlives the owner it was taken from, which has a row of its own",
	},
	{
		section: sharedOwners, rule: "Where an owner is replaced, the place has its new value before the old one is freed: a cleanup method that reads the place finds a value there, and what the new values are read from is there until they are read",
		accepts: []use{
			{"shared_replaced_by_copy", "println(\"copied\", copy(at.all, []shared Name{name(\"c\"), name(\"d\"), name(\"e\")}))"},
			{"shared_replaced_by_copy", "println(\"copied\", copy(xs[1:], xs))"}, {"shared_replaced_by_copy", "println(\"copied\", copy(ys, ys[1:]))"},
			{"shared_copied_from_what_ends", "println(copy(xs, xs[0].kids))"}, {"shared_copied_from_what_ends", "println(copy(xs, xs[0].kids[1].kids))"},
			{"shared_result_given_its_part", "r = (*r).kids[0]"}, {"shared_result_given_its_part", "defer func() { r = r }()"},
		},
		onlyAccepts: "the order of the two steps is the compiler's own, and no program can ask for another",
	},
	{
		section: sharedOwners, rule: "A value that is given away twice is one value for two owners: it is shared once, and the owner is copied",
		accepts: []use{{"shared_freed_by_its_last_owner", "list := []shared Loud{a, a}"}},
		fails:   []string{"shared_wanted_for_two_owners", "shared_made_from_a_pointer"},
	},
	{
		section: sharedOwners, rule: "A panic frees what the owners on its way hold, once",
		accepts: []use{
			{"shared_and_panics", "return two(b, shared(Loud{name: \"b\"}), 2)"}, {"shared_and_panics", "shared(Loud{name: number(3)})"},
			{"shared_kept_in_values", "panic(c)"}, {"shared_panic_in_cleanup", "panic(\"cleaning \" + l.name)"},
		},
		onlyAccepts: "a panic is no mistake that the compiler reports",
	},
	{
		section: sharedOwners, rule: "`==` between two shared values is not defined, since it could ask about the owners or about the values. `*a == *b` compares the values",
		accepts: []use{{"shared_read_where_it_is", "println(*a == *b, *a == c.in.at)"}},
		fails:   []string{"shared_values_compared"},
	},
	{
		section: sharedOwners, rule: "`same(a, b)` says whether two shared values of one type lead to one value. Both are looked at from left to right",
		accepts: []use{
			{"shared_same_value", "println(same(a, b), same(a, clone(a)), same(a, other)"}, {"shared_same_value", "println(same(a, renewed(&a)), same(a, b), same(renewed(&b), b))"},
			{"shared_same_value", "println(same(loud(\"left\"), loud(\"right\")))"}, {"shared_same_value", "println(same(e, f), same(e, e))"},
		},
		fails: []string{"shared_asked_if_the_same"},
	},
	{
		section: sharedRead, rule: "Fields and methods are reached through a shared value as through a pointer. `*c` is the value: it is what is called, compared and computed with",
		accepts: []use{
			{"shared_read_where_it_is", "println(c.name, c.in.at.x, c.in.tags[1]"}, {"shared_read_where_it_is", "if row := &c.table[\"a\"] {"},
			{"shared_read_where_it_is", "for i, tag := range c.in.tags {"}, {"shared_read_where_it_is", "q := *a"},
			{"shared_not_held_by_a_name", "println(tool(1).add(2))"}, {"shared_not_held_by_a_name", "println((*double())(4))"},
			{"shared_not_held_by_a_name", "println(area(tool(5).square), show(tool(6).square), area(*tool(7).where))"},
		},
		fails: []string{"shared_type_with_methods", "shared_without_the_star"},
	},
	{
		section: sharedRead, rule: "`len`, `cap`, a loop, and what `copy` and `append` read are given what a shared value leads to, as a parameter is that only reads. The loop needs the owner until it ends. Nothing is written through it",
		accepts: []use{
			{"shared_read_without_the_star", "println(len(xs), cap(xs), len(s), len(m)"}, {"shared_read_without_the_star", "for _, x := range numbers() {"},
			{"shared_read_without_the_star", "for i, l := range &xs {"}, {"shared_read_without_the_star", "for i := range each {"},
			{"shared_read_without_the_star", "all = append(all, numbers()...)"}, {"shared_read_without_the_star", "copy(text, s)"},
			{"shared_read_without_the_star", "for _, x := range other {"},
		},
		fails: []string{"shared_read_and_replaced", "shared_read_by_mistake", "shared_named_as_it_is_written"},
	},
	{
		section: sharedRead, rule: "An element, a window and an entry are read through a shared value by themselves, as its fields are. A window borrows from the owner. Nothing is written through it, and nothing moves out",
		accepts: []use{
			{"shared_element_without_the_star", "println(xs[0], xs[i], a[i], a[2], s[0], s[i])"}, {"shared_element_without_the_star", "part := xs[i:]"},
			{"shared_element_without_the_star", "println(m[\"a\"] or { 0 }, m[\"z\"] or { -1 })"}, {"shared_element_without_the_star", "if l := &names[\"n\"] {"},
			{"shared_element_without_the_star", "println(louds()[1].name)"}, {"shared_element_without_the_star", "x := (some(k) or { return -1 })[1]"},
			{"shared_element_without_the_star", "func tail(xs shared []int, i int) []int from xs { return xs[i:] }"},
			{"shared_element_without_the_star", "func first[S ~[]byte | ~string](s shared S) byte { return s[0] }"},
		},
		fails: []string{"shared_element_written", "shared_window_and_its_owner"},
	},
	{
		section: sharedRead, rule: "A borrow of what is shared borrows the variable that holds the shared value, which stays the owner for as long as the borrow is in use",
		accepts: []use{
			{"shared_read_where_it_is", "in := &c.in"}, {"shared_and_what_borrows", "return p.Cell(0)"},
			{"shared_and_what_borrows", "println(string(page(\"made for the call\").Cell(1)))"},
		},
		fails: []string{"shared_borrow_outlives_its_owner", "shared_held_by_a_loop", "shared_replaced_in_a_loop", "shared_borrow_of_a_temporary", "shared_part_called_later", "shared_function_value_borrows_nothing"},
	},
	{
		section: sharedRead, rule: "A view may hold a shared value, which is an owner of its own, beside what it borrows of the value",
		accepts: []use{{"shared_and_what_borrows", "return Row{page: p, key: p.Cell(i), value: p.Cell(i + 1)}"}, {"shared_and_what_borrows", "kept := row(p, 0).page"}},
		fails:   []string{"shared_cannot_hold_a_view"},
	},
	{
		section: sharedRead, rule: "A field of a view that refers to a `T` is given what is shared as `*c`: the view borrows it, and is no owner",
		accepts: []use{{"shared_and_what_borrows", "return Place{page: *p, cell: cell}"}, {"shared_and_what_borrows", "Place{page: *page(\"in the call\"), cell: 1}.Text()"}},
		fails:   []string{"shared_given_to_a_lent_field"},
	},
	{
		section: sharedNever, rule: "What is shared is never assigned, never lent for writing, and no method that changes or consumes its receiver is called on it. `clone(*c)` is a value of one's own, which is changed and shared again",
		accepts: []use{{"shared_read_where_it_is", "mine := clone(c.in)"}, {"shared_config_and_tree", "return shared(Node{key: n.key, left: with(n.left, key), right: n.right})"}},
		fails:   []string{"shared_value_written", "shared_entry_written", "shared_written_in_a_loop", "shared_slice_grown", "raw_pointer_in_shared_value"},
	},
	{
		section: sharedNever, rule: "What is shared is never moved out: it is copied where its type is copied, borrowed, or cloned",
		accepts: []use{{"shared_read_where_it_is", "q := *a"}, {"shared_with_type_parameters", "out = append(out, clone(*x))"}},
		fails:   []string{"shared_value_moved_out", "shared_where_the_value_is_wanted"},
	},
	{
		section: sharedNever, rule: "A function value that is shared is called by any owner when it changes nothing. A `mutating func` is not",
		accepts: []use{{"shared_in_types", "println((*s.run)(4)"}},
		fails:   []string{"shared_function_that_changes"},
	},
	{
		section: sharedNever, rule: "C cannot count owners, and an atomic operation would not: a shared value is given to neither",
		accepts: []use{{"shared_in_types", "unsafe.Sizeof(a) == word"}},
		fails:   []string{"shared_for_c_and_atomics"},
	},
	{
		section: sharedCalls, rule: "Where a parameter in the default mode takes a `T`, a `shared T` is passed as it is, and the value is lent where it stands. A parameter in another mode asks for a value of its own",
		accepts: []use{
			{"shared_lent_as_the_value", "println(name(c), name(*c), both(c, config(\"d\")), c.Greets(c))"}, {"shared_lent_as_the_value", "p := parts(c)"},
			{"shared_lent_as_the_value", "println(size(t), size[string, int](t), count(shared([]string{\"a\", \"b\"})))"}, {"shared_lent_as_the_value", "n += sum(l)"},
			{"shared_beside_later_arguments", "println(call(f, 1), call(*f, 2), each(f, 7, 8, 9))"}, {"shared_beside_later_arguments", "println(add(c, other(&c)))"},
		},
		fails: []string{"shared_where_the_value_is_wanted"},
	},
	{
		section: sharedCalls, rule: "Where a `shared T` is wanted, a `T` is no answer: it is shared first, and a pointer, which owns its value alone, does not become a shared value",
		accepts: []use{{"shared_config_and_tree", "n := t or { return shared(Node{key: key}) }"}},
		fails:   []string{"shared_value_wanted"},
	},
	{
		section: sharedCalls, rule: "A method value of a shared value that is kept is one more owner of the value. One that is only called borrows the variable",
		accepts: []use{
			{"shared_method_values", "return s.Handle"}, {"shared_method_values", "return [](func(string) bool){s.routes.Has, s.main.Has, s.inner.Has, (*s).routes.Has}"},
			{"shared_method_values", "split := s.Split"}, {"shared_with_type_parameters", "return l.Lookup\n"},
		},
		fails: []string{"shared_method_value_refused", "shared_method_value_borrows"},
	},
	{
		section: sharedIface, rule: "A shared value implements an interface with the methods of the value that only read their receiver. The interface value holds one more owner, and a type assertion finds the shared type",
		accepts: []use{
			{"shared_in_interface_values", "one, two := Service{source: c}, Service{source: c}"}, {"shared_in_interface_values", "case shared Config:"},
			{"shared_in_interface_values", "return shared(Refused{why: \"refused\"})"}, {"shared_in_packages", "conf.Depth(child.Shared)"},
		},
		fails: []string{"shared_does_not_implement"},
	},
	{
		section: sharedIface, rule: "It satisfies a constraint in the same way, and a type parameter may be what is shared",
		accepts: []use{
			{"shared_with_type_parameters", "println(twice(shared(config(1)))"}, {"shared_with_type_parameters", "entries map[K]shared V"},
			{"shared_with_type_parameters", "s := shared(l)"},
		},
		fails: []string{"shared_does_not_implement"},
	},
}

// TestEveryRuleOnSharedValuesHasItsCases checks the table of shared values as the tables of
// generics are checked, with the cases named `shared_`.
func TestEveryRuleOnSharedValuesHasItsCases(t *testing.T) {
	rulesHaveTheirCases(t, sharedRules, "shared_", "of shared values")
}
