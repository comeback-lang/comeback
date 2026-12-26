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
		section: onceType, rule: "`once func(...)` is the type of a parameter, in the default mode or with `sink`: the function that has the parameter calls it at most once. Nothing else has the type in this version",
		accepts: []use{
			{"once_called_and_given_on", "func on(f once func()) {"}, {"once_called_and_given_on", "func owned(f sink once func()) {"},
			{"once_called_and_given_on", "func With[T, R any](m inout Mutex[T], f once func(v inout T) R) R {"}, {"once_called_and_given_on", "inout Do(f once func(n int))"},
			{"once_called_and_given_on", "func hold(g func(f once func())) {"},
		},
		fails: []string{"once_func_elsewhere", "once_func_as_a_receiver", "once_func_is_always_there"},
	},
	{
		section: onceType, rule: "A type parameter does not stand for it: a value of a type parameter can be kept, and nothing would count the calls. A literal without the word hands on what it is given",
		accepts: []use{{"once_in_generic_code", "each(func(f sink func()) { keep(f) }, func() { println(\"one\") }, func() { println(\"two\") })"}},
		fails:   []string{"once_func_for_a_type_parameter"},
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
		accepts: []use{{"once_called_and_given_on", "run(inc)\n\tinc()"}, {"once_called_and_given_on", "run(plain)"}, {"once_called_and_given_on", "run(f.Show)"}, {"once_called_and_given_on", "hold(func(f once func()) { f() })"}},
		fails:   []string{"once_func_type_differs", "once_func_type_under_a_name", "once_func_missing_in_interface"},
	},
	{
		section: onceUse, rule: "A call uses the parameter up, and so does giving it to a function that calls it at most once. A second use on any way through the function is refused",
		accepts: []use{{"once_called_and_given_on", "if first {\n\t\tf()\n\t\treturn\n\t}"}, {"once_called_and_given_on", "run(f)"}, {"once_called_and_given_on", "return f(&m.v)"}, {"once_owned_and_lent_on", "func lent(f sink once func()) {\n\trun(f)"}, {"once_owned_and_lent_on", "r.Run(f)"}},
		fails:   []string{"once_func_called_twice", "once_func_owned_and_given_twice", "once_func_twice_in_one_call"},
	},
	{
		section: onceUse, rule: "Nothing else is done with it: it has no second name, it is not kept, and it is not given to a function that promises less",
		accepts: []use{{"once_called_and_given_on", "func ownedNot(f sink once func()) {"}},
		fails:   []string{"once_func_kept", "once_func_given_for_a_plain_one", "once_func_given_through_a_value", "once_func_in_a_refused_call"},
	},
	{
		section: onceUse, rule: "A function literal calls it only where the literal is itself called at most once, or deferred",
		accepts: []use{{"once_called_and_given_on", "run(func() {\n\t\tprintln(\"inside\")\n\t\tf()\n\t})"}, {"once_in_deferred_calls", "defer func() { f() }()"}},
		fails:   []string{"once_func_in_a_body_that_runs_again"},
	},
	{
		section: onceLiteral, rule: "A literal that is given for it may give away what it captured: a variable, a field, what an optional holds, what a pointer owns. A literal for any other parameter gives nothing away",
		accepts: []use{
			{"once_literal_gives_captures_away", "run(func() { eat(f) })"}, {"once_literal_gives_captures_away", "eat((e.file))"}, {"once_literal_gives_captures_away", "x := o or { return }"},
			{"once_literal_gives_captures_away", "run(func() { eat(*p) })"}, {"once_called_and_given_on", "m.Lock(func(v inout map[string]File) { v[\"k\"] = f })"},
			{"once_in_generic_code", "keep(func() { take(x, say) })"},
		},
		fails: []string{"once_literal_for_a_plain_func", "once_literal_gives_what_it_cannot", "once_literal_held_first"},
	},
	{
		section: onceLiteral, rule: "The literal takes over what it gives away where it is written, whether it is called or not. A use of it afterwards is a use after a move, and what was not given away stays where it is",
		accepts: []use{{"once_literal_gives_captures_away", "skip(func() { eat(g) })"}, {"once_literal_gives_captures_away", "println(len(p.right), p.tag)"}, {"once_literal_gives_captures_away", "xs = []int{5}"}},
		fails:   []string{"once_literal_took_it_over"},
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
		section: onceDefer, rule: "A deferred call of the parameter uses it up where the statement stands. What a literal took over for a deferred call waits for it until the function returns, in one place for each statement: in a loop the deferred call has to own the literal",
		accepts: []use{{"once_in_deferred_calls", "defer f()"}, {"once_in_deferred_calls", "defer run(f)"}, {"once_in_deferred_calls", "defer run(func() { eat(f) })"}, {"once_in_deferred_calls", "defer keep(func() { eat(f) })"}},
		fails:   []string{"once_literal_deferred_in_a_loop"},
	},
}

// TestEveryRuleOnOnceFuncHasItsCases checks the table of functions that are called at most once
// as the tables of generics are checked, with the cases named `once_`.
func TestEveryRuleOnOnceFuncHasItsCases(t *testing.T) {
	rulesHaveTheirCases(t, onceRules, "once_", "of `once func`")
}
