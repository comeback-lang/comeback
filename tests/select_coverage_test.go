package tests

import "testing"

const (
	selectTakes = "Select: which case is taken"
	selectSends = "Select: what a case sends"
	selectForm  = "Select: how a case is written"
)

// selectRules has a row for each rule on `select`.
var selectRules = []bodyRule{
	// ---- The choice.
	{
		section: selectTakes, rule: "One case that can go on is taken, by chance where several can. Where none can the `default` is, and without one the goroutine waits at all of them",
		accepts:     []use{{"select_takes_what_is_ready", "case s := <-b:"}, {"select_in_both_directions", "println(first > 500, second > 500, third > 500, first+second+third)"}, {"select_by_chance", "case a <- next:"}, {"select_generic", "case ch <- v:"}, {"select_is_taken_once", "for range 2 * n {"}},
		onlyAccepts: "no form of a program is refused for it",
	},
	{
		section: selectTakes, rule: "A channel may stand in several cases, to send and to receive: a `select` never takes what it offers itself, and two of them meet",
		accepts:     []use{{"select_in_both_directions", "go meets(ch, 10+i, out)"}, {"select_in_both_directions", "case v := <-room:"}, {"select_by_chance", "case i := <-a:"}},
		onlyAccepts: "no form of a program is refused for it",
	},
	{
		section: selectTakes, rule: "A case whose channel is `none`, or whose value to send is, is left out. Where nothing is left and there is no `default` the goroutine waits for ever, as in `select {}`",
		accepts:     []use{{"select_with_cases_that_are_off", "case out <- head:"}, {"select_with_cases_that_are_off", "in = none"}, {"select_gives_ownership", "println(\"nothing to send\")"}, {"select_waits_for_ever", "select {}"}, {"select_waits_for_ever", "case v := <-off:"}},
		onlyAccepts: "it depends on what the program holds",
	},
	{
		section: selectTakes, rule: "What a goroutine did before it sent, received or closed is done for whoever is told of it by a `select`",
		accepts:     []use{{"select_sees_what_came_before", "case v := <-closed:"}, {"select_sees_what_came_before", "case taken <- i:"}},
		onlyAccepts: "it is a promise on the order in which goroutines run",
	},
	{
		section: selectTakes, rule: "The report of a program in which every goroutine waits says who does so in a `select`",
		accepts:     []use{{"select_waits_for_ever", "case b <- \"never\":"}},
		onlyAccepts: "it is found while the program runs",
	},

	// ---- What is sent.
	{
		section: selectSends, rule: "A variable that a case sends is given away only where that case is taken. It holds its value in the other cases, and is moved in this one and after the `select`",
		accepts: []use{{"select_leaves_what_was_not_sent", "return len(job) + (v or { 100 })"}, {"select_generic", "return v"}, {"select_handle_goes_with_the_value", "case first.reply <- first:"}},
		fails:   []string{"select_value_used_after_it_was_sent", "select_sends_what_is_borrowed"},
	},
	{
		section: selectSends, rule: "An optional of what the channel carries is sent as what it holds, and its variable is `none` after that. So it is one that may be written",
		accepts: []use{{"select_gives_ownership", "println(\"sent\", job.file == none, len(files))"}, {"select_gives_ownership", "println(\"still here\", job.file != none)"}, {"select_by_chance", "var next Item? = made(all, nr)"}},
		fails:   []string{"select_empties_what_is_only_read", "select_takes_out_what_it_sends", "select_sends_an_optional_of_another_type"},
	},
	{
		section: selectSends, rule: "An optional which is itself what the channel carries is sent as it is, `none` included",
		accepts:     []use{{"select_sends_from_a_place_that_is_found_again", "println(\"sent none\")"}, {"select_sends_from_a_place_that_is_found_again", "println(\"sent the names\")"}},
		onlyAccepts: "no form of a program is refused for it",
	},
	{
		section: selectSends, rule: "What a case sends stays in its place until the choice: the cases after it may read it, and neither change it nor give the borrow that leads to it another place",
		accepts: []use{{"select_sends_from_a_place_that_is_found_again", "case a <- xs[min(i, 1)]:"}, {"select_sends_from_a_place_that_is_found_again", "n = &n.kids[0]"}, {"select_sends_from_a_place_that_is_found_again", "w = &some[:1]"}},
		fails:   []string{"select_sends_what_a_later_case_changes", "select_borrow_given_another_place", "select_or_that_goes_on"},
	},
	{
		section: selectSends, rule: "Where an `or` leaves the `select` before the choice, no case is taken and nothing is sent: its block does what any other block may",
		accepts: []use{{"select_or_that_leaves", "case v := <-off or { p = &two; println(\"closed\", i); continue }:"}, {"select_or_that_leaves", "case b <- none1 or { q = &two; continue }:"}, {"select_or_that_leaves", "case b <- none1 or { keep(f); continue }:"}},
		fails:   []string{"select_or_that_goes_on"},
	},
	{
		section: selectSends, rule: "What a case sends is worked out before the choice. So nothing may be taken out of a place for it: with every other case it would be lost",
		accepts: []use{{"select_gives_ownership", "case files <- File{name: \"d\", data: []int{4}}:"}, {"select_sends_from_a_place_that_is_found_again", "case c <- off or { b <- ys; 3 }:"}, {"select_sends_from_a_place_that_is_found_again", "case ch <- count:"}, {"select_or_that_leaves", "case b <- none1 or { if n := pop(&names) { println(\"took\", n) }; println(<-more or { 0 }); 3 }:"}},
		fails:   []string{"select_takes_out_what_it_sends", "select_or_that_goes_on"},
	},
	{
		section: selectSends, rule: "A variable that is sent as a value of another type has its value again where another case is taken. So what is made of it has to say what it was, one case alone sends it, and no borrow of it lasts over the choice",
		accepts: []use{{"select_makes_another_type", "case errs <- f:"}, {"select_makes_another_type", "case maybe <- count:"}, {"select_makes_another_type", "case names <- both.second.Error() + \" of \" + both.first.Error():"}, {"select_makes_another_type", "case calls <- f:"}, {"select_frees_what_it_made", "case any1 <- b:"}, {"select_frees_what_it_made", "case errs <- c:"}, {"select_makes_parts_apart", "case more <- b.second:"}, {"select_makes_parts_apart", "case ints <- e.count + e.lines[0]:"}, {"select_makes_parts_apart", "case once <- f:"}},
		fails:   []string{"select_value_made_into_another_type", "select_borrow_over_what_is_made"},
	},
	{
		section: selectSends, rule: "A case that sends on a closed channel panics once it is taken, and frees the value",
		accepts:     []use{{"select_gives_ownership", "case gone <- job.file:"}},
		onlyAccepts: "it is found while the program runs",
	},

	// ---- The forms.
	{
		section: selectForm, rule: "A case sends, receives, or declares or assigns what it receives, and there is one `default` at most",
		accepts: []use{{"select_takes_what_is_ready", "case a <- 5:"}, {"select_gives_ownership", "case <-done:"}, {"select_case_that_panics", "case <-jobs:"}},
		fails:   []string{"select_case_without_operation"},
	},
	{
		section: selectForm, rule: "The `or` of a receive runs once the case was taken, where the channel is closed and empty. A `break` there without a label leaves the `select` alone, and is an error",
		accepts: []use{{"select_or_in_a_case", "println(\"closed\")"}, {"select_or_leaves_the_loop", "case v := <-a or { break loop }:"}, {"select_or_leaves_the_loop", "case v := <-b or continue:"}, {"select_case_that_panics", "case n := <-stop or { panic(\"closed\") }:"}},
		fails:   []string{"select_left_by_break", "select_left_by_break_in_named_loop"},
	},
}

// TestEveryRuleOnSelectHasItsCases checks the table of `select` as the tables of generics are
// checked, with the cases named `select_`.
func TestEveryRuleOnSelectHasItsCases(t *testing.T) {
	rulesHaveTheirCases(t, selectRules, "select_", "of `select`")
}
