package tests

import "testing"

const noShare = "The marker unsafe.NoShare"

// noShareRules has a row for each rule on the marker `unsafe.NoShare` and on the constraint `unshared`.
var noShareRules = []bodyRule{
	{
		section: noShare, rule: "The marker is the type of a field, holds nothing and takes no space. A struct that has it is a move type, whose methods may write through a cell where they only read their receiver",
		accepts: []use{{"noshare_kept_anywhere", "func (c Cache) get(name string) int? {"}},
		fails:   []string{"noshare_outside_of_a_field", "noshare_as_a_value_that_is_copied", "noshare_cloned"},
	},
	{
		section: noShare, rule: "A type is one of these where a value of it holds one or leads to one: in a field, an element, an entry, an optional, or behind a pointer, a raw one as well. A cell, a channel and a function hide what they hold",
		accepts: []use{{"noshare_kept_anywhere", "n := Node{next: new(Node{next: none, seen: Count{}}), seen: Count{}}"}, {"noshare_kept_anywhere", "named := map[string]Count{}"}, {"noshare_kept_anywhere", "var maybe Count? = none"}},
		fails:   []string{"noshare_shared"},
	},
	{
		section: noShare, rule: "What several goroutines may reach at once does not take such a value: a shared value, a package variable, and an interface value, whose type does not say what it holds. A closed union does, and holds it",
		accepts: []use{{"noshare_kept_anywhere", "es := []Either{Count{}, c}"}},
		fails:   []string{"noshare_shared", "noshare_in_package_variable", "noshare_in_interface", "noshare_lent_as_interface", "noshare_in_error", "noshare_asked_by_methods"},
	},
	{
		section: noShare, rule: "A function literal that uses such a value it captured, and a method value of one, is a `mutating func`",
		accepts: []use{{"noshare_kept_anywhere", "calls = append(calls, func() int { d.Add(); return d.Load() })"}, {"noshare_kept_anywhere", "step := c.Add"}, {"noshare_kept_anywhere", "each(func(n int) { c.Add(); println(n, c.Load()) })"}, {"noshare_kept_anywhere", "println(run(t.key), run(func() int { return t.key() }), run(t.Tag.key))"}},
		fails:   []string{"noshare_in_literal", "noshare_read_by_many"},
	},
	{
		section: noShare, rule: "A type parameter stands for such a type where its constraint is `unshared` or embeds it, and the code that is written with it shares nothing of that type",
		accepts: []use{{"noshare_kept_anywhere", "func keep[T unshared](v sink T) T { return v }"}, {"noshare_kept_anywhere", "func twice[T Adder](v T) {"}, {"noshare_kept_anywhere", "log := arena.Log[Count]{}"}, {"noshare_kept_anywhere", "func counts(n int) iter.Seq[Count] {"}},
		fails:   []string{"noshare_as_type_argument", "noshare_against_another_constraint", "noshare_read_by_many", "noshare_shared", "noshare_in_interface"},
	},
}

// TestEveryRuleOnTheMarkerHasItsCases checks the table of the marker `unsafe.NoShare` as the tables of
// generics are checked, with the cases named `noshare_`.
func TestEveryRuleOnTheMarkerHasItsCases(t *testing.T) {
	rulesHaveTheirCases(t, noShareRules, "noshare_", "of the marker")
}
