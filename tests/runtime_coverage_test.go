package tests

import "testing"

const (
	goGiven = "Goroutines: what a `go` statement gives"
	goOwns  = "Goroutines: what the goroutine owns"
	goCall  = "Goroutines: the call of the statement"
	goValue = "Goroutines: the result of the call, on a channel"
	goRuns  = "Goroutines: when they run, and how the program ends"
	goWhere = "Goroutines: the threads they run on"
)

// runtimeRules has a row for each rule on goroutines, and on what they wait for.
var runtimeRules = []bodyRule{
	// ---- What is given.
	{
		section: goGiven, rule: "The function that is called, the value a method is called on and the arguments are computed where the statement stands. A value of a copied type is copied, any other is moved",
		accepts: []use{
			{"go_takes_over_what_the_call_needs", "go sum(xs, 4)"}, {"go_takes_over_what_the_call_needs", "go sum(two())"}, {"go_takes_over_what_the_call_needs", "go b.loop()"},
			{"go_given_counted_values", "go keeps(s, out)"}, {"go_given_counted_values", "go shows(p, 1, out)"}, {"go_writes_a_counted_value", "go write(unsafe.SliceData(&rows), ask, done)"},
			{"go_takes_over_what_the_call_needs", "go c.finish()"}, {"go_takes_over_what_the_call_needs", "go f()"}, {"go_takes_over_what_the_call_needs", "println(\"arguments\", next(&n), next(&n))"},
			{"go_calls_carry_values_of_two_sizes", "go rowsTo(small, Rows{rows: []int{1, 2}}, [2]int{1, 1})"}, {"go_calls_carry_values_of_two_sizes", "go tableTo(large, Table{name: \"t\", rows: []int{3, 4}}, [4]int{1, 0, 0, 1})"},
		},
		fails: []string{"go_argument_used_afterwards", "go_lends_a_parameter", "go_lends_a_part", "go_is_given_a_literal", "go_is_given_a_literal_that_borrows"},
	},
	{
		section: goGiven, rule: "Nothing is lent to a goroutine: an argument for an `inout` parameter, a borrow, a window and a view are refused",
		accepts: []use{{"go_takes_over_what_the_call_needs", "go maybes([]int{1})"}},
		fails:   []string{"go_argument_lent_for_writing", "go_lends_in_other_ways", "go_lends_a_part", "go_takes_a_view"},
	},
	{
		section: goGiven, rule: "What lies behind a shared value is reached through one more owner of it, and a package variable by its name",
		accepts: []use{{"go_takes_over_what_the_call_needs", "go conf.routes.show(2)"}, {"go_takes_over_what_the_call_needs", "go conf.run(3)"}, {"go_takes_over_what_the_call_needs", "go table[i].show(4)"}, {"go_literal_owns_what_it_captures", "go func() { println(\"shared\", len(*both)) }()"}},
		fails:   []string{"go_writes_a_package_variable"},
	},
	{
		section: goGiven, rule: "A method that changes its receiver is not started on a value that is copied: the change would be made in a copy, which nobody sees",
		accepts: []use{{"go_takes_over_what_the_call_needs", "func (s inout Server) loop() {"}, {"go_method_through_a_pointer", "go make1(40).add(7)"}, {"go_method_through_a_pointer", "go make2(50)[1].add(8)"}},
		fails:   []string{"go_method_changes_a_copy"},
	},
	{
		section: goGiven, rule: "A pointer that owns a value goes to the goroutine with it. What lies behind a raw pointer stays there: the goroutine gets a copy of the pointer, or of the value where the method only reads a value that is copied",
		accepts: []use{{"go_range_takes_over", "wg.Go(func() { work(j, out) })"}, {"go_method_through_a_pointer", "go own.add(1)"}, {"go_method_through_a_pointer", "go (*p).add(2)"}, {"go_method_through_a_pointer", "go q.each[i].add(4)"}, {"go_method_through_a_pointer", "go unsafe.Slice(first, len(cs))[i].add(6)"}, {"go_method_through_a_pointer", "go p.show(\"before the others ran\")"}},
		fails:   []string{"go_argument_used_afterwards", "go_lends_a_parameter"},
	},

	// ---- What is owned.
	{
		section: goOwns, rule: "A function literal that a goroutine runs owns what it captures, and may give it away: the goroutine calls it once",
		accepts: []use{{"go_a_held_once_func", "go g()"}, {"go_a_held_once_func", "f := job(\"called by a goroutine\")"}, {"go_literal_owns_what_it_captures", "go func() { keep(g) }()"}, {"go_literal_owns_what_it_captures", "println(\"uses\", f.name, n)"}, {"go_literal_owns_what_it_captures", "go func() { println(\"turn\", i) }()"}, {"go_literal_takes_the_whole", "f.lines = append(f.lines, \"b\")"}},
		fails:   []string{"go_literal_takes_what_is_used_afterwards", "go_literal_captures_a_borrow", "go_changes_a_copy", "go_is_given_a_literal_with_a_copy"},
	},
	{
		section: goOwns, rule: "The literal takes what it captures once the arguments of the call are computed, so an argument may read it",
		accepts:     []use{{"go_literal_captures_last", "go func(n int) { a.show(n) }(len(a.items))"}, {"go_literal_captures_last", "}(len(b.items), xs, b.items[0])"}, {"go_literal_captures_last", "println(\"changed before\", m, k) }(raise(&m))"}},
		onlyAccepts: "it is an order, which every program has",
	},
	{
		section: goOwns, rule: "What the goroutine owns dies when the call has returned, or when a panic leaves it",
		accepts:     []use{{"go_takes_over_what_the_call_needs", "println(\"cleanup\", s.name)"}, {"go_literal_owns_what_it_captures", "println(\"closed\", f.name)"}, {"go_panics_are_its_own", "println(\"cleanup of\", n.name)"}},
		onlyAccepts: "when a value is freed is the compiler's own work, and no program can ask for another time",
	},

	// ---- The call.
	{
		section: goCall, rule: "The statement has a call, not in parentheses and not a conversion. Of the builtins, `print`, `println` and `panic` are started",
		accepts: []use{{"go_takes_over_what_the_call_needs", "go println(\"a builtin\", 1+2, \"x\")"}, {"go_takes_over_what_the_call_needs", "go pair([]int{1}, 6)"}},
		fails:   []string{"go_starts_a_builtin", "go_without_a_call", "go_receives"},
	},
	{
		section: goCall, rule: "What the call returns is dropped, but an error is not: it is handled in a function literal, or discarded there in writing",
		accepts: []use{{"go_takes_over_what_the_call_needs", "go count(1, 2, len(\"abc\"))"}},
		fails:   []string{"go_error_that_nobody_sees"},
	},

	{
		section: goGiven, rule: "A value that one goroutine at a time may reach is given to a goroutine, comes back over a channel, and is the result of a `go`",
		accepts:     []use{{"go_marked_value_is_given_away", "go work(first, done)"}, {"go_marked_value_is_given_away", "c := <-go count(7) or return"}},
		onlyAccepts: "what is refused is in the table of the marker",
	},

	// ---- The result.
	{
		section: goValue, rule: "Where a value is needed, `go` and a call are a channel to receive from. The result of the call comes on it, an error or `none` as well, and then the channel is closed. The call is the call of a statement, computed in the same way, and the goroutine ends though nobody receives",
		accepts: []use{
			{"go_value_brings_the_result", "sum := go add(next(&n), next(&n))"}, {"go_value_brings_the_result", "println(\"a second\", <-r == none, <-r == none)"}, {"go_value_brings_the_result", "got := (<-go fetch(n) or return) or f {"},
			{"go_value_brings_the_result", "sure := <-go positive(5) or return"}, {"go_value_brings_the_result", "println(<-go load(\"d\", 4).title() or { \"\" })"}, {"go_value_in_other_places", "var later = go load(4)"}, {"go_value_in_other_places", "return go f()"},
			{"go_value_in_other_places", "case v := <-go load(7):"}, {"go_value_in_other_places", "for js := range go jobs(3) {"}, {"go_value_nobody_receives", "_ = go open(\"dropped at once\", ended)"},
		},
		fails: []string{"go_value_is_a_channel", "go_value_needs_a_call", "go_value_not_called", "go_value_twice", "go_value_in_parentheses", "go_value_starts_no_function", "go_value_borrows", "go_value_used_afterwards", "go_value_on_wasi", "go_value_used_as_the_result", "go_value_asked_whether_it_is_there"},
	},
	{
		section: goValue, rule: "The call returns one value, which owns what it holds or shares it. What it lends comes back where its type is copied",
		accepts: []use{{"go_value_in_other_places", "for js := range go jobs(3) {"}, {"go_value_copies_what_is_lent", "println(<-go book(\"a\").first() or { 0 })"}, {"go_value_copies_what_is_lent", "k := <-go book(\"e\").checked(3) or return"}},
		fails:   []string{"go_value_without_a_result", "go_value_result_borrows"},
	},
	{
		section: goValue, rule: "What the call was given is cleaned up before the result is sent, so whoever receives it finds that done, as after a plain call",
		accepts:     []use{{"go_value_after_the_cleanup", "println(\"size\", <-go size(page(\"a\")) or { 0 })"}, {"go_value_after_the_cleanup", "println(\"at\", <-go at(both(\"d\")) or { 0 })"}, {"go_value_after_the_cleanup", "q := <-go second(page(\"g\"), page(\"h\")) or return"}, {"go_value_after_the_cleanup", "s := <-go checked(page(\"j\"), 2) or return"}, {"go_value_after_the_cleanup", "println(\"literal\", <-go func() int { return len(p.nums) }() or { 0 })"}},
		onlyAccepts: "no form of a program is refused for it",
	},
	{
		section: goValue, rule: "A goroutine that recovers a panic returns its named results, and they come. A panic that nothing recovers ends the program, so nobody waits for a result that cannot come",
		accepts:     []use{{"go_value_after_a_panic", "println(<-a or { 0 }, <-b or { 0 })"}},
		onlyAccepts: "no form of a program is refused for it",
	},

	// ---- The runs.
	{
		section: goRuns, rule: "Goroutines take turns: one runs until it calls `runtime.Yield`, ends, starts so many others that they run first, or is asked to give its turn away. Each has a stack of its own, with what it had there when it goes on",
		accepts:     []use{{"go_runs_thousands", "go worker(i, 6, at)"}, {"go_recursion_on_several_stacks", "below := down(n-1, name)"}, {"go_starts_from_a_goroutine", "go spread(depth-1, ended)"}, {"go_yield_with_nobody_there", "runtime.Yield()"}},
		onlyAccepts: "no program can tell the scheduler what to do",
	},
	{
		section: goWhere, rule: "Goroutines run on as many threads as the program may use processors, and one may go on on another thread each time that it gave its turn away. What it owns stays its own, and a shared value is freed once, by whichever of its owners is the last",
		accepts:     []use{{"go_on_many_threads", "go func(turns int) {"}, {"go_on_many_threads", "mine := table"}, {"go_reads_the_error_of_c", "if c.Errno() != 9 {"}, {"go_error_set_for_c", "wg.Go(func() { c.SetErrno(77) })"}},
		onlyAccepts: "no program can tell on which thread it runs, and TestThreads runs each of these on several",
	},
	{
		section: goWhere, rule: "A goroutine that has run for some time is asked to give its turn away. It does so where it calls a function, and goes on there with all that it had, the number of the last error of C included",
		accepts:     []use{{"go_asked_keeps_registers", "s += all(2, x&255"}, {"go_asked_keeps_registers", "if !keepsError() {"}},
		onlyAccepts: "no program can tell when it is asked; TestTurnsOfThreads holds those to it that never call `runtime.Yield`, and TestThreads asks at nearly every call",
	},
	{
		section: goWhere, rule: "The number of the last error of C belongs to the goroutine: it is there however that one waited meanwhile, and behind a `go` statement",
		accepts:     []use{{"go_error_of_c_stays", "holds(want, \"a channel\")"}, {"go_error_of_c_stays", "holds(want, \"a lock\")"}, {"go_error_of_c_stays", "holds(12, \"the first go\")"}, {"go_error_without_c", "if c.Errno() != want {"}},
		onlyAccepts: "it is what the runtime does by itself",
	},
	{
		section: goWhere, rule: "A goroutine that calls `runtime.Pin` goes on on its thread, which runs no other one, until `runtime.Unpin` was called as often. `main` has the first thread of the program where an `init` pins it, and a thread ends with the goroutine that ends pinned to it",
		accepts: []use{
			{"go_pinned_keeps_its_thread", "// What `init` asks for holds in `main`"}, {"go_pinned_keeps_its_thread", "// To pin it once more and to undo that changes nothing."}, {"go_pinned_keeps_its_thread", "// leaves ends without Unpin"},
			{"go_pinned_wait_for_each_other", "go pass(last, next, *tally)"}, {"go_pinned_wait_for_each_other", "case v := <-left:"},
		},
		onlyAccepts: "no form of a program is refused for it; TestPinnedGoroutines holds programs to the number of threads that they may have",
	},
	{
		section: goWhere, rule: "While a function of C runs that is declared `extern blocking func`, another thread takes the place of its own among those that run goroutines, at once where a goroutine waits. The number of the last error is that of the call, on whichever thread it was. With `CB_SEED` it is a call as any other",
		accepts: []use{
			{"go_blocking_functions", "extern blocking func waits(milliseconds c.int, fails c.int) c.int"}, {"go_blocking_functions", "if waits(1, c.int(i+1)) != -1 || int(c.Errno()) != i+1 {"}, {"go_blocking_functions", "questions <- int(n)"},
		},
		onlyAccepts: "no form of a program is refused for it; TestThreadsWithC has functions of C that wait for each other",
	},
	{
		section: goWhere, rule: "A goroutine that runs a function which C has called stays on its thread until that has returned to C, also where it waits. What it pins and lets go of there counts for the program, and changes nothing about that",
		accepts:     []use{{"go_called_functions_wait_for_each_other", "p.to <- (<-p.from or { -1 }) + 1"}, {"go_called_function_and_its_pins", "if n == 3 {"}},
		onlyAccepts: "no form of a program is refused for it",
	},
	{
		section: goWhere, rule: "`runtime.Unpin` panics in a goroutine that did not call `runtime.Pin` more often",
		accepts:     []use{{"go_unpin_too_often", "println(undo())"}},
		onlyAccepts: "whether a call is one too many is known when the program runs",
	},
	{
		section: goRuns, rule: "A goroutine that is started while the program is initialized runs once `main` does",
		accepts:     []use{{"go_in_init_waits_for_main", "runtime.Yield() // does nothing yet"}},
		onlyAccepts: "no program can ask for another time",
	},
	{
		section: goRuns, rule: "The program ends when `main` returns, or fails: the other goroutines stop where they are, and what they own is not cleaned up",
		accepts:     []use{{"go_ends_with_main", "go println(\"never runs\")"}, {"go_and_an_error_of_main", "save(1) or return"}, {"go_waits_with_what_it_owns", "go hold(i, at)"}},
		onlyAccepts: "a program that waits for its goroutines says so, and none is made to",
	},
	{
		section: goRuns, rule: "A panic belongs to the goroutine in which it is raised, and is recovered there. One that nothing recovers ends the program, once the functions of its goroutine have been left",
		accepts:     []use{{"go_panics_are_its_own", "if r := recover() {"}, {"go_panic_ends_the_program", "panic(Broken{what: what})"}},
		onlyAccepts: "no form of a program is refused for it",
	},
	{
		section: goRuns, rule: "The trace of a panic ends with the `go` statement that started the goroutine, and so does each of a chain of panics that replaced one another",
		accepts:     []use{{"go_trace_ends_with_its_start", "go work(item)"}, {"go_cleanup_panics_and_ends_with_its_start", "panic(\"closing \" + f.name)"}},
		onlyAccepts: "no form of a program is refused for it",
	},
	{
		section: goRuns, rule: "One goroutine ends the program, and any other that would do so too stands still. Those that have no reason to end it run until the report is written, since the report may wait for them, and a panic that is on its way when `main` returns has time to be reported",
		accepts:     []use{{"go_error_waits_for_another", "panic(Late{ready: at})"}, {"go_panic_outlives_main", "panic(\"the data is damaged\")"}},
		onlyAccepts: "no form of a program is refused for it",
	},
	{
		section: goRuns, rule: "A module of WebAssembly has one stack and one thread: `go` is refused there, `runtime.Yield` does nothing, and `runtime.Pin` and `runtime.Unpin` only count",
		accepts: []use{{"go_yield_with_nobody_there", "runtime.Yield()"}, {"pin_without_goroutines", "defer runtime.Unpin()"}},
		fails:   []string{"go_on_wasi"},
	},
}

// TestEveryRuleOnGoroutinesHasItsCases checks the table of goroutines as the tables of generics
// are checked, with the cases named `go_`.
func TestEveryRuleOnGoroutinesHasItsCases(t *testing.T) {
	rulesHaveTheirCases(t, runtimeRules, "go_", "of goroutines")
}
