package tests

import "testing"

const (
	onceType    = "Function literals: the type `once func`"
	onceUse     = "Function literals: what is done with a `once func`"
	onceLiteral = "Function literals: a literal that is called at most once"
	onceDefer   = "Function literals: `once func` and deferred calls"
)

// onceRules has a row for each rule on functions that are called at most once.
var onceRules = []bodyRule{
	{
		section: onceType, rule: "`once func(...)` is the type of a function that is called at most once. A parameter in the default mode is lent one, and calls it itself; with `sink` it owns the function",
		accepts: []use{
			{"once_called_and_given_on", "func on(f once func()) {"}, {"once_called_and_given_on", "func owned(f sink once func()) {"},
			{"once_called_and_given_on", "func With[T, R any](m inout Mutex[T], f once func(v inout T) R) R {"}, {"once_called_and_given_on", "inout Do(f once func(n int))"},
			{"once_called_and_given_on", "func hold(g func(f once func())) {"},
		},
		fails: []string{"once_func_elsewhere", "once_func_as_a_receiver", "once_func_is_always_there", "once_func_in_an_optional_parameter"},
	},
	{
		section: onceType, rule: "It stands wherever a type does: for a result, a variable, a field, an element, what an optional, a map or a channel holds, and under a name. Such a place owns the function, which is a move type as every other",
		accepts: []use{
			{"once_kept_in_every_place", "func job(name string) once func() {"}, {"once_kept_in_every_place", "type Task once func()"}, {"once_kept_in_every_place", "next (once func())?"},
			{"once_kept_in_every_place", "by   map[string]once func()"}, {"once_kept_in_every_place", "p.jobs = append(p.jobs, f)"}, {"once_held_by_a_variable", "a, b = b, a"},
		},
		fails: []string{"once_func_elsewhere", "once_func_called_where_it_lies"},
	},
	{
		section: onceType, rule: "A type parameter stands for it as for any other type: generic code keeps a value of it, moves it and gives it back, and never calls it. A function that calls what it is lent is no `func(T)` there",
		accepts: []use{
			{"once_in_generic_code", "each(func(f sink func()) { keep(f) }, func() { println(\"one\") }, func() { println(\"two\") })"},
			{"once_for_a_type_parameter", "q := Queue[once func()]{items: []once func(){}}"}, {"once_for_a_type_parameter", "b.look(func(f once func()) { println(\"looked\") })"},
			{"once_for_a_type_parameter", "drain(fs, func(f sink once func() int) { total += f() })"}, {"once_for_a_type_parameter", "return r.run(f)"},
		},
		fails: []string{"once_func_for_a_type_parameter"},
	},
	{
		section: onceType, rule: "An interface value holds one, and a type assertion takes it out: `v.(once func())`. It is another type than `func()`",
		accepts:     []use{{"once_in_an_interface_value", "run := v.(once func()) or { println(\"no function\"); return }"}, {"once_in_an_interface_value", "unused.(func()) != none"}},
		onlyAccepts: "an assertion is decided while the program runs",
	},
	{
		section: onceType, rule: "One word stands in front of `func`: what is called at most once may change what it captured, so `mutating` adds nothing. A function literal is written with neither",
		accepts: []use{{"once_called_and_given_on", "run(func() { n++ })"}},
		fails:   []string{"once_before_mutating", "once_after_mutating", "once_before_a_literal", "once_in_the_wrong_place"},
	},
	{
		section: onceType, rule: "The word is one of the language only in front of `func` in a type. Everywhere else it is a name",
		accepts: []use{{"once_as_a_name", "type once struct {"}, {"once_as_a_name", "func count(once once, more once) int {"}, {"once_as_a_name", "once := func(n int) int { return n * 10 }"}, {"once_as_a_name", "func list(once ...func() int) int {"}, {"once_as_a_name", "func called(once mutating func()) {"}, {"once_as_a_name", "func both() (once mutating func()) {"}},
		fails:   []string{"once_without_func", "once_named_parameter_of_go", "once_named_result_of_go", "once_type_without_a_comma", "mark_after_a_name_in_a_list_of_types"},
	},
	{
		section: onceType, rule: "Any function of the same parameters and results can be given for it: a named one, a method value, one that a variable holds. In the type of another function the word is a part of that type",
		accepts: []use{{"once_called_and_given_on", "run(inc)\n\tinc()"}, {"once_called_and_given_on", "run(plain)"}, {"once_called_and_given_on", "run(f.Show)"}, {"once_method_value_in_a_variable", "var a once func() = t.Say"}, {"once_method_value_in_a_variable", "var h once func() = file.Say"}, {"once_called_and_given_on", "hold(func(f once func()) { f() })"}},
		fails:   []string{"once_func_type_differs", "once_func_type_under_a_name", "once_func_missing_in_interface"},
	},
	{
		section: onceUse, rule: "A call uses the parameter up, and so does giving it to a function that calls it at most once. A second use on any way through the function is refused",
		accepts: []use{{"once_called_and_given_on", "if first {\n\t\tf()\n\t\treturn\n\t}"}, {"once_called_and_given_on", "run(f)"}, {"once_called_and_given_on", "return f(&m.v)"}, {"once_owned_and_lent_on", "func lent(f sink once func()) {\n\trun(f)"}, {"once_owned_and_lent_on", "r.Run(f)"}},
		fails:   []string{"once_func_called_twice", "once_func_owned_and_given_twice", "once_func_twice_in_one_call", "once_func_given_away_and_called", "once_literal_called_twice", "once_method_value_called_again", "once_method_value_receiver_changed"},
	},
	{
		section: onceUse, rule: "It is given to a function that calls it at most once from any place that can give it away, also under another name for its type. A value that it was a part of is whole again once it is given another one",
		accepts: []use{{"once_lent_from_where_it_lies", "run(j.first)"}, {"once_lent_from_where_it_lies", "w.with(j.second)"}, {"once_lent_from_where_it_lies", "defer run(k.second)"}, {"once_lent_from_where_it_lies", "run(*p)"}, {"once_lent_from_where_it_lies", "run(Task(f))"}, {"once_lent_from_where_it_lies", "set := func() { j.first = job(\"three\") }"}},
		fails:   []string{"once_func_lent_under_another_type", "once_part_used_up"},
	},
	{
		section: onceUse, rule: "One that borrows from an argument, by a `from` clause, is used up as any other, through each name it has",
		accepts:     []use{{"once_that_borrows", "println(ask(g))"}, {"once_that_borrows", "for x := range all(xs, File{name: \"left early\"}) {"}, {"once_that_borrows", "println(n.name()())"}, {"once_that_borrows", "defer ask(g)"}},
		onlyAccepts: "a second use is refused as it is for a function that owns all it holds",
	},
	{
		section: onceUse, rule: "Nothing else is done with one that is lent: it has no second name, it is not kept, and it is not given to a function that promises less",
		accepts: []use{{"once_called_and_given_on", "func ownedNot(f sink once func()) {"}},
		fails:   []string{"once_func_kept", "once_func_given_for_a_plain_one", "once_func_given_through_a_value", "once_func_in_a_refused_call"},
	},
	{
		section: onceUse, rule: "A call gives the function away. So it is called in a place that can give it away: a variable, a `sink` parameter, a field of either, what `take`, `pop` or `delete` yields. Where it only lies in a place it is taken out first",
		accepts: []use{
			{"once_kept_in_every_place", "j.run()"}, {"once_kept_in_every_place", "run := pop(&p.jobs) or { break }"}, {"once_kept_in_every_place", "if run := take(&p.next) {"},
			{"once_kept_in_every_place", "if run := delete(p.by, \"a\") {"}, {"once_kept_in_every_place", "println(choose(true)(), choose(false)())"},
		},
		fails: []string{"once_func_called_where_it_lies", "once_func_called_through_a_borrow", "once_func_that_is_shared", "once_func_returned_where_it_lies"},
	},
	{
		section: onceUse, rule: "It is given for no function type that promises less: neither for a `func`, nor for a `mutating func`",
		accepts: []use{{"once_kept_in_every_place", "p.add(func() { println(\"gives nothing away\") })"}},
		fails:   []string{"once_func_for_another_function_type", "once_func_for_an_optional_plain_one"},
	},
	{
		section: onceUse, rule: "A function literal calls it only where the literal is itself called at most once, or deferred",
		accepts: []use{{"once_called_and_given_on", "run(func() {\n\t\tprintln(\"inside\")\n\t\tf()\n\t})"}, {"once_in_deferred_calls", "defer func() { f() }()"}},
		fails:   []string{"once_func_in_a_body_that_runs_again"},
	},
	{
		section: onceLiteral, rule: "A literal that is given for it may give away what it captured: a variable, a field, what an optional holds, what a pointer owns. So may one that a variable declared with `:=` holds, which is a `once func` then. A literal for any other function type gives nothing away",
		accepts: []use{
			{"once_literal_gives_captures_away", "run(func() { eat(f) })"}, {"once_literal_gives_captures_away", "eat((e.file))"}, {"once_literal_gives_captures_away", "x := o or { return }"},
			{"once_literal_gives_captures_away", "run(func() { eat(*p) })"}, {"once_called_and_given_on", "m.Lock(func(v inout map[string]File) { v[\"k\"] = f })"},
			{"once_in_generic_code", "keep(func() { take(x, say) })"}, {"once_held_by_a_variable", "f := func() { eat(x); n++ }"}, {"once_held_by_a_variable", "outer := func() {"}, {"once_func_is_not_made_by_reading", "return (o or { return -1 })[0]"}, {"once_func_is_not_made_by_reading", "range o or { return -1 }"}, {"once_func_is_not_made_by_reading", "len(n.(Words) or { return -1 })"},
		},
		fails: []string{"once_literal_for_a_plain_func", "once_literal_gives_what_it_cannot", "once_literal_held_first"},
	},
	{
		section: onceLiteral, rule: "The method value of a method that consumes its receiver is a `once func`, also of an interface value and of a union. It takes the receiver over where it is written, from where a call of the method could. Of a copied receiver it is a function that may be called again",
		accepts: []use{
			{"once_method_values_that_consume", "run(f.Close)"}, {"once_method_values_that_consume", "defer run(f.Close)"}, {"once_method_values_that_consume", "var g once func() = f.Close"}, {"once_method_values_that_consume", "println(ask(f.Finish))"},
			{"once_method_values_that_consume", "run(open(\"h\").Close)"}, {"once_method_values_that_consume", "jobs = append(jobs, open(\"l\").Close)"}, {"once_method_values_that_consume", "g := d.Close"}, {"once_method_values_that_consume", "run(p.a.Close)"},
			{"once_method_values_that_consume", "var f func() = x.Print"}, {"once_method_values_that_consume", "println(take(b.Take).name)"}, {"once_method_value_for_a_goroutine", "go work(f.Close, done)"},
			{"once_func_for_a_type_parameter", "first := keep(a.Close)"}, {"once_func_for_a_type_parameter", "second := keep(func() { eat(d) })"},
		},
		fails: []string{"once_method_value_that_consumes", "once_method_value_owns_its_receiver"},
	},
	{
		section: onceLiteral, rule: "A literal that is called where it stands is called once, and may give away what it captured as well. An `or` of which it only reads a part takes nothing out",
		accepts: []use{{"once_literal_called_where_it_stands", "func() { func() { eat(x) }() }()"}, {"once_literal_called_where_it_stands", "ys := func() []File { return xs }()"}, {"once_literal_called_where_it_stands", "func() { println((o or { return }).n) }()"}, {"once_literal_called_where_it_stands", "func() { (o or { return }).end() }()"}, {"once_literal_gives_a_part_away", "eat((a or { return }).file)"}, {"once_literal_gives_a_part_away", "take(*(d or { return }))"}},
		fails:   []string{"once_func_that_borrows_in_a_literal"},
	},
	{
		section: onceLiteral, rule: "The literal takes over what it gives away where it is written, whether it is called or not. A use of it afterwards is a use after a move, and what was not given away stays where it is",
		accepts: []use{{"once_literal_gives_captures_away", "skip(func() { eat(g) })"}, {"once_literal_gives_captures_away", "println(len(p.right), p.tag)"}, {"once_literal_gives_captures_away", "xs = []int{5}"}},
		fails:   []string{"once_literal_took_it_over", "once_literal_fills_what_it_took"},
	},
	{
		section: onceLiteral, rule: "What it took over is freed once: by the function that it was given to, by the literal where a way through it keeps the value, or with the literal where it is never called, also where a panic leaves it",
		accepts:     []use{{"once_literal_gives_captures_away", "println(\"kept\", f.name)"}, {"once_and_panics", "panic(\"before f\")"}, {"once_called_and_given_on", "ownedNot(func() { eat(g) })"}},
		onlyAccepts: "when a value is freed is the compiler's own work, and no program can ask for another time",
	},
	{
		section: onceLiteral, rule: "A literal inside one that is called at most once is made at most once: it holds the only copy of a number that it changes",
		accepts:     []use{{"once_literal_changes_its_copy", "keep(func() {\n\t\t\tn += 2"}},
		onlyAccepts: "the program with a literal that may run again is refused with E0818, which has its cases among the closures",
	},
	{
		section: onceDefer, rule: "A deferred call of the parameter uses it up where the statement stands. What a literal took over for a deferred call belongs to that call, in a loop too, and is freed when the call has run, whether the literal was called or not",
		accepts: []use{{"once_in_deferred_calls", "defer f()"}, {"once_in_deferred_calls", "defer run(f)"}, {"once_in_deferred_calls", "defer run(func() { eat(f) })"}, {"once_in_deferred_calls", "defer keep(func() { eat(f) })"}, {"deferred_call_owns_what_its_literal_took", "defer skip(func() { f.Close() })"}, {"deferred_call_owns_what_its_literal_took", "defer s.Run(func() { g.Close() })"}, {"deferred_call_owns_what_its_literal_took", "defer both(i, func() int {"}, {"deferred_call_lent_a_literal_that_reaches_the_rest", "names = append(names, \"c\")"}},
		fails:   []string{"once_literal_deferred_in_a_loop", "once_held_literal_deferred_in_a_block", "once_func_that_borrows_deferred", "deferred_literal_took_variable_given_another_value", "deferred_call_lent_a_literal_beside_what_changes"},
	},
}

// TestEveryRuleOnOnceFuncHasItsCases checks the table of functions that are called at most once
// as the tables of generics are checked, with the cases named `once_`.
func TestEveryRuleOnOnceFuncHasItsCases(t *testing.T) {
	rulesHaveTheirCases(t, onceRules, "once_", "of `once func`")
}
