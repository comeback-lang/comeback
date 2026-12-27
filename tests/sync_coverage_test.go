package tests

import "testing"

const (
	syncLocks  = "Package sync: locks"
	syncGroups = "Package sync: groups"
	syncOnce   = "Package sync: what is done once"
	syncEach   = "Package sync: one call for each element"
	syncAtomic = "Package sync: atomic values"
	syncShared = "Package sync: what goroutines share"
)

// syncRules has a row for each rule on the packages `sync` and `sync/atomic`.
var syncRules = []bodyRule{
	// ---- Locks.
	{
		section: syncLocks, rule: "A lock holds what it guards. Nothing reaches that but the function that is given to a method of the lock, while the lock is held",
		accepts: []use{{"sync_mutex_holds_what_it_guards", "hits.Lock(func(m inout map[string]int) {"}, {"sync_readers_and_a_writer", "conf.Lock(func(c inout []int) {"}, {"sync_generic_lock", "t.rows.Lock(func(m inout map[K]V) { m[k] = v })"}},
		fails:   []string{"sync_lock_without_a_function", "sync_lock_used_as_what_it_holds", "sync_lock_beside_what_it_guards", "sync_mutex_has_no_readers"},
	},
	{
		section: syncLocks, rule: "The lock is given back when that function is left: by `return`, with an error, or by a panic, which leaves the value as it is then",
		accepts:     []use{{"sync_lock_is_given_back", "x := v[name] or { return Missing(name) }"}, {"sync_lock_is_given_back", "panic(\"negative\")"}, {"sync_mutex_locked_twice", "xs[to] += much"}},
		onlyAccepts: "no form of a program is refused for it",
	},
	{
		section: syncLocks, rule: "`LockGet` and `RLockGet` return what their function returns, which may be an error; the other methods take a function without a result",
		accepts: []use{{"sync_lock_is_given_back", "return m.LockGet(func(v inout map[string]int) (int ! error) {"}, {"sync_readers_and_a_writer", "conf.RLockGet(func(c []int) bool { return c[0] == c[1] })"}, {"sync_generic_lock", "return f(clone(v))"}},
		fails:   []string{"sync_lock_returns_what_its_function_does"},
	},
	{
		section: syncLocks, rule: "`Lock` lends the variable that owns the value, for writing, and `RLock` lends the value for reading, to many goroutines at a time. What is moved out of it leaves it by `pop`, `take` or `replace`, and nothing else does",
		accepts: []use{{"sync_mutex_holds_what_it_guards", "rows.Lock(func(all inout var [][]int) { all = append(all, row) })"}, {"sync_mutex_holds_what_it_guards", "return pop(&all)"}, {"sync_mutex_locked_twice", "println(r.RLockGet(func(w int) int { return v + w }))"}},
		fails:   []string{"sync_lock_lends_for_writing", "sync_lock_grows_a_window", "sync_lock_lets_nothing_out", "sync_lock_lends_nothing_out"},
	},
	{
		section: syncLocks, rule: "A goroutine that asks for a lock which it holds panics, since it would wait for itself. `TryLock` never waits: where the value is taken it does not call its function, and says so",
		accepts:     []use{{"sync_mutex_locked_twice", "println(\"now\", b.sum())"}, {"sync_mutex_locked_twice", "r.RLock(func(w int) { println(w) })"}, {"sync_mutex_holds_what_it_guards", "println(rows.TryLock(func(again inout [][]int) { println(\"never\") }))"}, {"sync_lock_tried_while_another_wakes", "println(lock.TryLock(func(v inout int) { v += 5 }))"}},
		onlyAccepts: "it is found while the program runs",
	},
	{
		section: syncLocks, rule: "A goroutine that has waited for a lock for a millisecond is given it by the one that has it, and the turn with it",
		accepts:     []use{{"sync_lock_is_handed_over", "runtime.Yield() // the other one was woken, and finds the lock taken again"}},
		onlyAccepts: "no form of a program is refused for it",
	},
	{
		section: syncLocks, rule: "The report of a program in which every goroutine waits names the type that a goroutine waits at, and the call of the program that led there",
		accepts:     []use{{"sync_everybody_waits", "b.Lock(func(y inout int) { y += x })"}, {"sync_everybody_waits", "wg.Wait()"}, {"sync_once_everybody_waits", "defer wg.Wait()"}, {"sync_once_everybody_waits", "go func() { println(value.Get()) }()"}},
		onlyAccepts: "it is found while the program runs",
	},

	// ---- Groups.
	{
		section: syncGroups, rule: "`Go` starts a goroutine that the group counts until its function has ended and what that owned is freed. The function is given to the goroutine, as with `go`",
		accepts: []use{{"sync_group_waits_for_what_was_owned", "wg.Go(func() { println(\"write\", f.name) })"}, {"sync_group_waits_for_what_was_owned", "panic(\"lost\")"}, {"sync_pool_of_jobs", "for job := range jobs {"}},
		fails:   []string{"sync_group_moved_into_a_goroutine", "sync_group_behind_a_pointer", "sync_on_wasi"},
	},
	{
		section: syncGroups, rule: "The number of a group never falls below 0: what would bring it there panics and leaves the number. `Wait` returns at 0, for all that wait, and the group is used again after that",
		accepts:     []use{{"sync_group_counts", "wg.Add(n)"}, {"sync_group_counts", "wg.Wait() // for none"}, {"sync_group_counts", "all.Wait()"}, {"sync_add_that_panics", "wg.Add(-1000)"}, {"sync_group_used_first_by_many", "wg.Add(1)"}},
		onlyAccepts: "it is found while the program runs",
	},

	// ---- What is done once.
	{
		section: syncOnce, rule: "A `Once` calls one function, one time, also where that panics, and any other call waits until it has ended. A function that asks the same `Once` panics",
		accepts:     []use{{"sync_once_and_atomics", "once.Do(func() { println(\"first\") })"}, {"sync_value_made_once", "once.Do(func() { println(\"never\") })"}, {"sync_without_goroutines", "once.Do(func() { println(\"never\") })"}},
		onlyAccepts: "no form of a program is refused for it",
	},
	{
		section: syncOnce, rule: "A `Lazy` makes its value when it is asked for the first time, and lends it. It owns the function until then. Where the function panics every call panics",
		accepts: []use{{"sync_value_made_once", "var conf = sync.NewLazy(func() Conf { return load() })"}, {"sync_value_made_once", "for i, n := range conf.Get().names {"}, {"sync_lazy_without_a_value", "return (held or { return 5 }).Get()"}, {"sync_lazy_without_a_value", "say(\"one without a function:\", func() { println(e.value.Get()) })"}, {"sync_value_made_once", "println(bad.Get())"}},
		fails:   []string{"sync_package_variable_changed"},
	},

	// ---- One call for each element.
	{
		section: syncEach, rule: "`Each` lends each element to one call of its function, and returns when all of them have. The calls run at the same time, so the function changes nothing but the element",
		accepts: []use{{"sync_each_row", "row[1] = row[0] * factor"}, {"sync_many_rounds", "sync.Each(&row, func(i int, x inout int) { x += i })"}, {"sync_each_in_each", "sync.Each(&row, func(j int, x inout int) { x = i*by + j })"}, {"sync_each_in_each", "func apply[T any](xs inout []T, f Step[T]) {"}, {"sync_program_word_count", "sync.Each(&counts, func(i int, c inout Counts) { count(texts[i], &c) })"}},
		fails:   []string{"sync_each_changes_what_it_captured", "sync_each_given_another_function", "sync_slice_filled_by_goroutines"},
	},
	{
		section: syncEach, rule: "A call that panics ends the loop: no other call is begun, those that were are waited for, and the panic goes on in the function that called `Each`",
		accepts:     []use{{"sync_each_panics", "p.step()"}, {"sync_each_begins_no_call_after_a_panic", "panic(\"the first one\")"}},
		onlyAccepts: "it is found while the program runs",
	},

	// ---- Atomic values.
	{
		section: syncAtomic, rule: "An atomic value is read and changed by its methods, each of which is one step, and by no operator",
		accepts: []use{{"sync_atomic_types", "s.seen.CompareAndSwap(7, 9)"}, {"sync_atomic_types", "s.big.Add(18446744073709551615)"}, {"sync_atomic_types", "s.down.Swap(true)"}, {"sync_once_and_atomics", "hits.Add(2)"}},
		fails:   []string{"sync_atomic_used_as_a_number"},
	},

	// ---- What goroutines share.
	{
		section: syncShared, rule: "Locks, groups and atomic values are used through a value that is only lent, so many goroutines share one through `shared`, and a package variable of such a type is used while the program runs",
		accepts: []use{{"sync_mutex_holds_what_it_guards", "hits := shared(sync.NewMutex(map[string]int{}))"}, {"sync_atomic_types", "var started atomic.Uint32"}, {"sync_program_page_cache", "cache, wrong := shared(newCache(12)), shared(atomic.Int64{})"}},
		fails:   []string{"sync_lock_moved_into_a_goroutine", "sync_method_starts_a_goroutine", "sync_value_counted_by_goroutines", "sync_package_variable_changed"},
	},
	{
		section: syncShared, rule: "A `Mutex` holds a value that one goroutine at a time may reach, and `Each` lends the elements of a slice of them, since either lends a value to one goroutine at a time",
		accepts:     []use{{"sync_marked_value_behind_a_lock", "total := shared(sync.NewMutex(Count{}))"}, {"sync_marked_value_behind_a_lock", "sync.Each(&xs, func(i int, c inout Count) {"}},
		onlyAccepts: "what is refused is in the table of the marker",
	},
	{
		section: syncShared, rule: "The packages hold the names of Go that have a use here. The message on another one says what is written in its place",
		accepts: []use{{"sync_once_and_atomics", "\"sync/atomic\""}},
		fails:   []string{"sync_names_that_only_go_has", "sync_not_imported"},
	},
}

// TestEveryRuleOnSyncHasItsCases checks the table of the packages `sync` and `sync/atomic` as the
// tables of generics are checked, with the cases named `sync_`.
func TestEveryRuleOnSyncHasItsCases(t *testing.T) {
	rulesHaveTheirCases(t, syncRules, "sync_", "of package `sync`")
}
