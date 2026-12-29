package tests

import "testing"

const (
	chanType = "Channels: the type"
	chanOwns = "Channels: whose a value is"
	chanMeet = "Channels: who waits, and for what"
	chanEnds = "Channels: closing"
	chanForm = "Channels: how a receive is written"
)

// channelRules has a row for each rule on channels.
var channelRules = []bodyRule{
	// ---- The type.
	{
		section: chanType, rule: "A `chan T` is given for a `chan<- T` or a `<-chan T`, never the other way round, and each of the two does what it says and no more",
		accepts: []use{{"chan_order_and_room", "h := Hub{in: ch, out: meet, from: meet}"}, {"chan_order_and_room", "println(same == ch, h.from == meet"}, {"chan_generic", "n := pass(in, out)"}},
		fails:   []string{"chan_used_in_the_other_direction"},
	},
	{
		section: chanType, rule: "A channel is a handle that is copied, compared, and used as the key of a map. `len` says how many values wait in it, and `cap` how many can. Nothing else is done with one",
		accepts: []use{{"chan_order_and_room", "seen := map[chan int]string{ch: \"ch\", meet: \"meet\"}"}, {"chan_order_and_room", "println(\"two\", len(ch), cap(ch))"}},
		fails:   []string{"chan_used_as_a_slice", "chan_used_as_what_it_carries", "chan_is_none"},
	},
	{
		section: chanType, rule: "A channel is made with `make`, and has no zero value: none is nil. One that may be absent is a `(chan T)?`, which is unwrapped before it is used",
		accepts: []use{{"chan_generic", "Pool[T]{free: make(chan T, room), made: 0}"}},
		fails:   []string{"chan_without_make", "chan_used_before_it_is_made", "chan_compared_with_nil", "chan_is_none"},
	},
	{
		section: chanType, rule: "The room of a channel is a whole number that is not negative: a constant is looked at by the compiler, and any other where the channel is made",
		accepts: []use{{"chan_panics", "c := make(chan int, room(-1))"}, {"chan_panics", "c := make(chan int, uint64(room(-1)))"}},
		fails:   []string{"chan_make_with_the_wrong_room"},
	},
	{
		section: chanType, rule: "A channel carries values of any type that owns what it holds, also none at all, a result, or another channel. What only borrows is not sent",
		accepts: []use{{"chan_of_once_funcs", "jobs <- func() { eat(x) }"}, {"chan_of_once_funcs", "for run := range jobs {"}, {"chan_order_and_room", "big := make(chan Big, 2)"}, {"chan_order_and_room", "done := make(chan struct{}, 2)"}, {"chan_of_results", "pages := make(chan (Page ! Broken))"}, {"chan_gives_ownership", "maybe := make(chan (File?), 2)"}, {"chan_gives_ownership", "outer := make(chan chan []int, 1)"}, {"chan_gives_ownership", "calls := make(chan func(int) int, 1)"}},
		fails:   []string{"chan_of_what_only_borrows", "chan_carries_another_type"},
	},

	// ---- What is owned.
	{
		section: chanOwns, rule: "What is sent is moved, unless its type is one that is copied: it belongs to the channel, and then to the one that receives it",
		accepts: []use{{"chan_gives_ownership", "f.lines = append(f.lines, \"counted\")"}, {"chan_order_and_room", "b.table[39] = 0 // what was sent is a copy"}},
		fails:   []string{"chan_value_used_after_it_was_sent", "chan_value_sent_that_was_lent", "chan_value_sent_while_it_is_borrowed"},
	},
	{
		section: chanOwns, rule: "What is left in a channel is freed with the last handle of it, the oldest value first",
		accepts:     []use{{"chan_frees_what_it_holds", "fill(ch, \"four\", \"five\") // around the end of the ring"}, {"chan_frees_what_it_holds", "outer <- inner"}, {"chan_frees_what_it_holds", "fill(ch, \"left in a closed one\")"}},
		onlyAccepts: "it is when something happens, which no program can ask for",
	},

	// ---- Waiting.
	{
		section: chanMeet, rule: "Values come out in the order in which they went in. A send waits while there is no room, and a receive while there is nothing: with no room at all the two meet",
		accepts:     []use{{"chan_order_and_room", "for i := range 10 { // goes around the ring"}, {"chan_by_chance", "if ordered && item.nr <= last[item.from] {"}, {"chan_order_and_room", "go fill(meet, 5)"}, {"chan_pipeline", "go filter(ch, next, prime)"}, {"chan_pipeline", "results <- total"}, {"chan_program_server", "places <- struct{}{} // waits while four are at work"}},
		onlyAccepts: "no form of a program is refused for it",
	},
	{
		section: chanMeet, rule: "Where every goroutine waits for another one the program ends with a report on them. Before `main` runs that is so as soon as the program itself waits",
		accepts:     []use{{"chan_everybody_waits", "h.in <- 3"}, {"chan_pinned_goroutines_wait", "println(<-never2 or { 0 })"}, {"chan_ended_goroutine_is_not_listed", "_ = <-never"}, {"chan_nobody_else_is_there", "ch <- 2"}, {"chan_waits_before_main", "println(<-ch or { 0 })"}, {"chan_many_wait", "go func() { <-gate }()"}},
		onlyAccepts: "it is found while the program runs",
	},
	{
		section: chanMeet, rule: "A module of WebAssembly has one stack, so nothing waits there: `make` of a channel is refused",
		accepts: []use{{"chan_order_and_room", "ch := make(chan int, 3)"}},
		fails:   []string{"chan_on_wasi"},
	},

	// ---- Closing.
	{
		section: chanEnds, rule: "Once a channel is closed, what waits in it is received, and then nothing: everybody goes on who waits to receive",
		accepts:     []use{{"chan_order_and_room", "println(\"closed\", x == none)"}, {"chan_all_go_on_at_a_close", "close(gate)"}, {"chan_closed_while_nobody_waited", "if <-done == none {"}},
		onlyAccepts: "no form of a program is refused for it",
	},
	{
		section: chanEnds, rule: "A send on a closed channel panics, also one that waited when it was closed, and frees the value. So does a second `close`",
		accepts:     []use{{"chan_panics", "ch <- File{name: \"never sent\"}"}, {"chan_panics", "func() { close(ch) }"}, {"chan_panics", "full <- File{name: \"waited\"}"}, {"chan_closed_found_by_a_panic", "fails(ch, func(ch chan int) { ch <- 1 })"}, {"chan_closed_found_by_a_panic", "fails(ch, func(ch chan int) { close(ch) })"}},
		onlyAccepts: "it is found while the program runs",
	},
	{
		section: chanEnds, rule: "`defer close(ch)` closes the channel that `ch` holds at the `defer` statement, when the function returns. A send is a statement: `defer` and `go` take it in a function literal",
		accepts: []use{{"chan_closed_by_a_deferred_call", "defer close(out)"}, {"chan_closed_by_a_deferred_call", "defer close(f.out)"}, {"chan_program_pipeline", "defer close(stop)"}},
		fails:   []string{"chan_send_that_waits", "chan_send_that_waits_after_a_call"},
	},

	// ---- The forms.
	{
		section: chanForm, rule: "`<-ch` yields an optional, which is `none` once the channel is closed and empty, and is unwrapped as any other. There is no second result",
		accepts: []use{{"chan_order_and_room", "if v := <-opt {"}, {"chan_order_and_room", "v := <-opt or { return }"}, {"chan_order_and_room", "for v := <-opt {"}, {"chan_generic", "for v := <-in {"}, {"chan_generic", "return <-p.free or { fresh() }"}},
		fails:   []string{"chan_receive_with_comma_ok", "chan_carries_another_type"},
	},
	{
		section: chanForm, rule: "What is received and not used is freed, but an error is not dropped",
		accepts: []use{{"chan_frees_what_it_holds", "<-ch // freed here"}, {"chan_of_results", "page := <-ch or { return 0 } or return"}},
		fails:   []string{"chan_result_that_nobody_sees"},
	},
	{
		section: chanForm, rule: "A `range` over a channel receives until it is closed and empty. It has one variable, and goes over the channel that was there when it began",
		accepts: []use{{"chan_range", "ch = items(0) // the loop goes on over the first one"}, {"chan_range", "for i := range items(2) { // what the call returns is held for the loop"}, {"chan_range", "for range count {"}, {"chan_range", "continue outer"}},
		fails:   []string{"chan_receive_with_comma_ok"},
	},
}

// TestEveryRuleOnChannelsHasItsCases checks the table of channels as the tables of generics are
// checked, with the cases named `chan_`.
func TestEveryRuleOnChannelsHasItsCases(t *testing.T) {
	rulesHaveTheirCases(t, channelRules, "chan_", "of channels")
}
