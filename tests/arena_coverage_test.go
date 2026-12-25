package tests

import "testing"

const (
	arenaValues = "Escape hatches: an arena owns its values"
	arenaLends  = "Escape hatches: an arena lends its values"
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
}

// TestEveryRuleOnArenasHasItsCases checks the table of arenas as the tables of generics are
// checked, with the cases named `arena_`.
func TestEveryRuleOnArenasHasItsCases(t *testing.T) {
	rulesHaveTheirCases(t, arenaRules, "arena_", "of arenas")
}
