package tests

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	operations     = "Generics: operations on a value of a type parameter"
	bodies         = "Generics: what ownership means in a body over a type parameter"
	reading        = "Generics: how a generic body is read"
	instances      = "Generics: instances of functions"
	inference      = "Generics: type arguments worked out from a call"
	expected       = "Generics: what a call expects of a function that is passed"
	gentypes       = "Generics: types with type parameters and their methods"
	returnable     = "Generics: `returnable`, the constraint that admits result types"
	exitContainers = "Generics: the containers of the exit"
)

// A bodyRule is one rule on the body of a function with type parameters, with the uses
// that the compiler accepts and the programs it must reject.
//
// An accepted use is a line of a run case, whose main runs instances of the function
// that holds the line with copy types and with move types, so that the line is compiled
// and its effect is in the expected output.
type bodyRule struct {
	section string
	rule    string
	accepts []use
	fails   []string
	// onlyAccepts says why no program can break the rule, onlyFails why the rule only
	// forbids, and later which stage decides the rule, where it is not the checker.
	onlyAccepts string
	onlyFails   string
	later       string
}

// genericBodies has a row for each operation of the rule on operations, each rule on
// ownership in a generic body, and what else the checker decides about a body.
var genericBodies = []bodyRule{
	// ---- Operations, one by one.
	{
		section: operations, rule: "An operator is allowed when every type of the set allows it",
		accepts: []use{{"generic_body_operators", "return a + b*2 - 1"}, {"generic_body_operators", "return (a%b)<<2 | a&b ^ 1"}, {"generic_body_operators", "return a && !b"}, {"generic_body_operators", "if a < b {"}},
		fails:   []string{"generic_operator_not_in_every_type", "generic_division_by_zero"},
	},
	{
		section: operations, rule: "A conversion is allowed when every pair of types converts, also between two type parameters",
		accepts: []use{{"generic_body_operators", "return U(a) + U(float64(a))"}, {"generic_body_operators", "return n + int(a)"}, {"conversion_between_optionals_relabels", "return (func() int)?(x)"}, {"conversion_between_optionals_relabels", "return ([]int)?(x)"}},
		fails:   []string{"generic_conversion_not_for_every_type", "generic_conversion_same_value_or_copy"},
	},
	{
		section: operations, rule: "An untyped constant must fit every type of the set",
		accepts: []use{{"generic_body_operators", "return a + b*2 - 1"}, {"generic_body_operators", "a += 1"}},
		fails:   []string{"generic_constant_does_not_fit"},
	},
	{
		section: operations, rule: "A constant converted to a type parameter is no constant any more",
		accepts: []use{{"generic_body_operators", "return a/T(4) + T(100) + T(100)"}},
		fails:   []string{"generic_constant_of_type_parameter"},
	},
	{
		section: operations, rule: "Indexing works on one underlying type, and reads from strings, arrays and slices with one element type",
		accepts: []use{{"generic_body_structure", "return n + s[0] + len(part)"}, {"generic_body_structure", "a[0] = b[1]"}, {"generic_body_structure", "return len(b) + int(b[0])"}, {"generic_body_structure", "return r[0] + len(r) + cap(r)"}},
		fails:   []string{"generic_index_of_type_parameter", "generic_element_only_read"},
	},
	{
		section: operations, rule: "`len` and `cap` work when every type of the set has a length, or a capacity",
		accepts: []use{{"generic_body_structure", "n := len(s) + cap(s)"}, {"generic_body_structure", "return len(b) + int(b[0])"}, {"generic_body_structure", "return len(xs) + cap(xs)"}},
		fails:   []string{"generic_length_of_type_parameter"},
	},
	{
		section: operations, rule: "Slicing needs one underlying type",
		accepts: []use{{"generic_body_structure", "part := &s[1:]"}},
		fails:   []string{"generic_slice_of_type_parameter"},
	},
	{
		section: operations, rule: "`range` needs one underlying type",
		accepts: []use{{"generic_body_structure", "for i, v := range s {"}, {"generic_body_structure", "for k, v := range m {"}, {"generic_body_structure", "for i := range c {"}},
		fails:   []string{"generic_range_over_type_parameter"},
	},
	{
		section: operations, rule: "`make` needs one underlying type",
		accepts: []use{{"generic_body_structure", "a := make(S, n)"}},
		fails:   []string{"generic_make_and_literal_of_type_parameter"},
	},
	{
		section: operations, rule: "A composite literal needs one underlying type",
		accepts: []use{{"generic_body_structure", "b := S{1, 2, 3}"}, {"generic_body_structure", "return P{x: 1, y: 2}"}},
		fails:   []string{"generic_make_and_literal_of_type_parameter"},
	},
	{
		section: operations, rule: "`append` and `copy` need a slice, and keep the case of a string into bytes",
		accepts: []use{{"generic_body_structure", "a = append(a, 4)"}, {"generic_body_structure", "a = append(a, b...)"}, {"generic_body_structure", "copy(a, b)"}, {"generic_body_structure", "n := copy(dst, src)"}, {"generic_body_structure", "dst = append(dst, src...)"}},
		fails:   []string{"generic_builtin_on_type_parameter"},
	},
	{
		section: operations, rule: "`clear` takes slices and maps",
		accepts: []use{{"generic_body_structure", "clear(a)"}, {"generic_body_structure", "clear(m)"}},
		fails:   []string{"generic_builtin_on_type_parameter"},
	},
	{
		section: operations, rule: "`delete` takes maps",
		accepts: []use{{"generic_body_structure", "delete(m, \"b\")"}},
		fails:   []string{"generic_builtin_on_type_parameter"},
	},
	{
		section: operations, rule: "A call needs one signature",
		accepts: []use{{"generic_body_structure", "return f(f(n))"}},
		fails:   []string{"generic_call_of_type_parameter"},
	},
	{
		section: operations, rule: "A value is assignable to a type parameter only when it has that type, or is an untyped constant that fits",
		accepts: []use{{"generic_body_operators", "a *= a"}, {"generic_body_ownership", "dst = v"}},
		fails:   []string{"generic_value_of_another_type"},
	},
	{
		section: operations, rule: "A method is called when the constraint lists it",
		accepts: []use{{"generic_body_methods", "return x.Show()"}, {"generic_body_methods", "f := x.Show"}, {"generic_body_methods", "c.Add(2)"}, {"generic_body_methods", "return c.Close()"}, {"generic_body_methods", "return s.Len() + len(s) + s[0]"}},
		fails:   []string{"generic_method_not_in_constraint", "generic_inout_method_on_lent_parameter"},
	},
	{
		section: operations, rule: "A field is never reached through a type parameter",
		fails:     []string{"generic_field_through_type_parameter", "generic_type_parameter_embedded"},
		onlyFails: "the rule forbids every such use",
	},
	{
		section: operations, rule: "A type parameter is no term of a union",
		fails:     []string{"constraint_tilde_of_type_parameter", "constraint_literal_with_type_parameter", "generic_type_parameter_in_union"},
		onlyFails: "the rule forbids every such constraint",
	},
	{
		section: operations, rule: "A set that lists a type with a cleanup method has no one underlying type",
		fails:     []string{"generic_set_without_one_underlying_type"},
		onlyFails: "what such a set still allows, reading an element and `len`, is in the same case beside what it forbids",
	},

	// ---- Ownership in a body over a type parameter.
	{
		section: bodies, rule: "`y := x` moves, and with `copyable` it copies",
		accepts: []use{{"generic_body_ownership", "y := x\n\treturn y"}, {"generic_body_ownership", "z := x\n\treturn y, z"}},
		fails:   []string{"generic_body_value_used_after_move"},
	},
	{
		section: bodies, rule: "A loop over a `[]T` lends each element with `range &xs`",
		accepts: []use{{"generic_body_ownership", "for i, v := range &xs {"}},
		fails:   []string{"generic_range_copies_elements"},
	},
	{
		section: bodies, rule: "A parameter `x T` is lent and read only, `sink T` takes, `inout T` changes",
		accepts: []use{{"generic_body_ownership", "dst = v"}, {"generic_body_ownership", "swap(&a, &b)"}, {"generic_body_ownership", "return replace(&dst, v)"}, {"generic_body_ownership", "xs = append(xs, x)"}},
		fails:   []string{"generic_lent_parameter_given_away", "generic_inout_method_on_lent_parameter"},
	},
	{
		section: bodies, rule: "`clone(x)` needs `cloneable`",
		accepts: []use{{"generic_body_ownership", "return clone(x)"}, {"generic_body_ownership", "return clone(xs), clone(m)"}},
		fails:   []string{"generic_clone_needs_cloneable"},
	},
	{
		section: bodies, rule: "`==` needs `comparable`",
		accepts: []use{{"generic_body_operators", "return a == b || !(a != b)"}},
		fails:   []string{"generic_operator_not_in_every_type"},
	},
	{
		section: bodies, rule: "A map key needs `comparable`",
		accepts: []use{{"generic_body_ownership", "m := map[K]V{}"}},
		fails:   []string{"constraint_map_key_type_parameter"},
	},
	{
		section: bodies, rule: "A variable of type `T` is assigned before it is used",
		accepts: []use{{"generic_body_ownership", "var y T\n\ty = x"}},
		fails:   []string{"generic_body_variable_used_before_value"},
	},
	{
		section: bodies, rule: "`y := x` with `y` never used is an error",
		accepts: []use{{"generic_body_ownership", "y := x\n\treturn y"}},
		fails:   []string{"generic_unused_variable_of_type_parameter"},
	},
	{
		section: bodies, rule: "A variable that a function literal captured is not assigned afterwards",
		accepts: []use{{"generic_body_ownership", "once()\n\tv = y"}},
		fails:   []string{"generic_body_captured_variable_assigned"},
	},
	{
		section: bodies, rule: "A borrow of a `T` is not stored in an interface value, and a `T` is passed to a parameter of type `any`",
		accepts: []use{{"generic_body_ownership", "show(x)"}},
		fails:   []string{"generic_borrow_stored_in_interface"},
	},
	{
		section: bodies, rule: "What a function with type parameters does with its values is followed once, for every type its type parameters admit, whether the program calls the function or not; a mistake is one message about the body, in terms of the type parameter",
		accepts: []use{{"generic_body_ownership", "exchanged[Res](&r, &other)"}, {"generic_body_ownership", "set[[]int](&list, []int{4, 5, 6})"}, {"generic_constraint_lists_declared_types", "println(show(A{n: 1}, 2))"}, {"generic_constraint_lists_declared_types", "c := Box[B]{held: B{tag: []int{1, 2}}}"}, {"generic_constraint_lists_instances_and_cleanup", "println(show(Box[int]{held: 1}))"}, {"generic_constraint_lists_instances_and_cleanup", "println(hold(B{tag: []int{2}}))"}, {"generic_constraint_lists_instances_and_cleanup", "var s Shower = Pack[T]{v: x}"}},
		fails:   []string{"generic_body_mistake_found_once", "generic_body_followed_though_never_called", "generic_body_wrong_for_listed_declared_type"},
	},
	{
		section: bodies, rule: "A type parameter has a zero value only when every type of its set has one: a variable of it holds nothing until it is assigned",
		accepts: []use{{"gentype_arguments_in_expression", "func Zero[T ~int | ~float64]() T {"}, {"inference_constants_come_last", "var zero T"}},
		fails:   []string{"generic_body_zero_value_of_type_parameter"},
	},

	// ---- What else the checker decides about a generic body.
	{
		section: reading, rule: "No type is asked of a value of a type parameter",
		fails:     []string{"generic_type_asked_of_type_parameter"},
		onlyFails: "the rule forbids every such use",
	},
	{
		section: reading, rule: "`println` writes a value of a type parameter after a conversion",
		accepts: []use{{"generic_body_operators", "println(int64(a))"}},
		fails:   []string{"generic_println_of_type_parameter"},
	},
	{
		section: reading, rule: "A type is not declared in a function with type parameters",
		fails:     []string{"generic_type_declared_in_function"},
		onlyFails: "the rule forbids every such declaration, until one type is made for each use of the function",
	},
	{
		section: reading, rule: "A type parameter whose set has one underlying type made of slices keeps the two forms of a slice",
		accepts: []use{{"generic_body_structure", "s[i] = s[i] * 2"}, {"generic_body_structure", "s = append(s, n)"}},
		fails:   []string{"generic_window_of_lent_parameter"},
	},
	{
		section: reading, rule: "A type parameter implements an interface whose methods its constraint lists, in their modes",
		accepts: []use{{"generic_body_methods", "return told(c)"}, {"generic_body_methods", "return c\n}"}},
		fails:   []string{"generic_constraint_method_differs"},
	},
	{
		section: reading, rule: "What a value of a type parameter takes is no constant",
		accepts: []use{{"generic_body_ownership", "n := unsafe.Sizeof(x)"}, {"generic_body_ownership", "return n + unsafe.Alignof(x)"}},
		fails:   []string{"generic_size_of_type_parameter"},
	},
	{
		section: reading, rule: "A field is not moved out of a value whose type parameter may stand for a type with a cleanup method",
		fails:     []string{"generic_field_out_of_value_with_cleanup"},
		onlyFails: "what is accepted is the rule on values with a cleanup method, which has its cases",
	},
	{
		section: reading, rule: "A place is not lent with `&` through a conversion to a type parameter that may stand for a type with a cleanup method, or out of one, as that type is not, nor out of one that may stand for an optional of such a type; a value is converted",
		accepts: []use{{"conversion_between_optionals_relabels", "cc := closing[Closer](w3)"}},
		fails:   []string{"generic_place_lent_as_cleanup_type_by_conversion", "optional_in_type_parameter_set_lent_across_cleanup"},
	},
	{
		section: reading, rule: "A type with a cleanup method of another package is not made or taken apart through a type parameter",
		fails:     []string{"generic_cleanup_type_of_another_package"},
		onlyFails: "what is accepted is the rule on such types, which has its cases",
	},
	{
		section: reading, rule: "A value of a type parameter is not asked whether it is there, and meets no other type, by a step or under another name, one optional deep as well",
		accepts: []use{{"generic_body_ownership", "return none"}, {"generic_body_ownership", "var held T? = x"}},
		fails:   []string{"generic_step_into_type_parameter", "generic_step_through_optional_of_type_parameter", "optional_of_type_parameter_under_other_name"},
	},
	{
		section: reading, rule: "A switch on a type parameter that may stand for a closed enum has a `default`",
		accepts: []use{{"generic_body_operators", "switch a {\n\tcase b:\n\t\treturn 1\n\tdefault:"}, {"generic_body_operators", "switch n {\n\tcase m:"}},
		fails:   []string{"generic_switch_needs_default"},
	},
	{
		section: reading, rule: "What an interface value holds is borrowed as a type parameter only when the parameter stands for no interface type",
		accepts: []use{{"generic_held_value_borrowed_with_terms", "v := &e.(N) or {"}, {"generic_held_value_borrowed_with_terms", "v := &e.(S) or {"}},
		fails:   []string{"generic_held_value_borrowed_as_type_parameter"},
	},
	{
		section: reading, rule: "A parameter whose type is copied for some type arguments is no value the caller lent for the whole call",
		accepts: []use{{"generic_held_value_borrowed_with_terms", "q = g.cells[1:]"}},
		fails:   []string{"generic_window_of_parameter_copied_for_some_types"},
	},
	{
		section: reading, rule: "A method that a constraint lists as `inout var` is called on a value of the type parameter that is lent for writing",
		accepts:     []use{{"generic_held_value_borrowed_with_terms", "x.Push(1)"}},
		onlyAccepts: "the rule refuses nothing of its own: a value that is only read is refused as for every `inout` method",
	},
	{
		section: reading, rule: "`*T` and `! E` between the brackets of a type argument are read as types",
		accepts: []use{{"type_argument_pointer_types", "p := Id[*Plain](new(Plain))"}, {"type_argument_pointer_types", "q := Id[*Plain?](none)"}, {"type_argument_pointer_types", "r := Id[(*Plain)](new(Plain))"}},
		fails:   []string{"type_argument_read_as_operation"},
	},

	// ---- `returnable`: a type parameter that may stand for a result type.
	{
		section: returnable, rule: "`returnable` admits every type and every result type, and a type parameter with it is a type argument for `returnable` alone",
		accepts: []use{{"generic_returnable_scoped_call", "func (m inout Mutex[T]) LockGet[R returnable](f func(v inout T) R) R {"}, {"generic_returnable_scoped_call", "o := m.LockGet(func(v inout int) int? {"}, {"generic_returnable_scoped_call", "m.LockGet(func(v inout int) ! error {"}, {"generic_returnable_scoped_call", "k := names.LockGet[int ! error](func(v inout string) int ! error {"}, {"generic_returnable_stored_and_passed_on", "return first, once[R](f)"}},
		fails:   []string{"generic_returnable_as_type_argument", "generic_returnable_function_without_one_value"},
	},
	{
		section: returnable, rule: "A value of such a type parameter is moved, returned, passed on and stored, and never looked at",
		accepts: []use{{"generic_returnable_stored_and_passed_on", "first := once(f)"}, {"generic_returnable_stored_and_passed_on", "out = append(out, f())"}, {"generic_returnable_stored_and_passed_on", "c.held = x"}, {"generic_returnable_stored_and_passed_on", "swap(&a, &b)"}},
		fails:   []string{"generic_returnable_not_looked_at"},
	},
	{
		section: returnable, rule: "It is not stored in an interface value, and no interface value is asked whether it holds one",
		fails:     []string{"generic_returnable_stored_in_interface"},
		onlyFails: "the rule only forbids: what a function may do with the value is the subject of the row above",
	},
	{
		section: returnable, rule: "A call statement does not drop it, and `_ =` discards it in writing",
		accepts: []use{{"generic_returnable_stored_and_passed_on", "_ = f()"}},
		fails:   []string{"generic_returnable_dropped_by_call"},
	},
	{
		section: returnable, rule: "It is neither the value nor the error of a result type; beside another value, or in a struct, it is told apart from the error",
		accepts: []use{{"generic_returnable_stored_and_passed_on", "func checked[R returnable](n int, f func() R) (R, int) ! Bad {"}},
		fails:   []string{"generic_returnable_in_result_type", "generic_returnable_declared_later"},
	},
	{
		section: returnable, rule: "`returnable` stands alone: an interface that embeds it says nothing else, and it is no term beside others",
		accepts: []use{{"generic_returnable_stored_and_passed_on", "func relay[R Passed](x sink R) R {"}},
		fails:   []string{"generic_returnable_joined"},
	},
}

// instanceRules has a row for each rule on instances of functions: what a list of type
// arguments makes, what an instance does where its type argument decides, and what is
// checked again for each list.
var instanceRules = []bodyRule{
	{
		section: instances, rule: "A function with type parameters and a list of type arguments is a function, called or used as a value",
		accepts: []use{{"instance_as_value", "id := Id[int]"}, {"instance_as_value", "apply(Echo[int], 5)"}, {"instance_as_value", "ops := Ops{double: Twice[int], echo: Id[Res]}"}, {"instance_as_value", "return First[T]"}, {"instance_error_type_of_function_value", "PassE[int, MyErr](failing) or err {"}, {"instance_with_several_type_arguments_as_value", "k := Pair[int, string]"}},
		fails:   []string{"instance_without_type_arguments", "instance_where_type_expected"},
	},
	{
		section: instances, rule: "An instance of a function of another package is written `pkg.F[A]`, and reads what its own package holds",
		accepts: []use{{"instance_in_packages", "lists.Min[string](\"b\", \"a\")"}, {"instance_in_packages", "f := lists.Min[int]"}, {"instance_in_packages", "lists.Told[Name](\"x\")"}},
		fails:   []string{"type_argument_in_another_package"},
	},
	{
		section: instances, rule: "An instance may ask for another instance, also with a type made of its type argument; one that grows without end is refused",
		accepts: []use{{"instance_modes_and_nesting", "return One[[]T](One[T](x))"}, {"instance_as_value", "return Second[T]"}},
		fails:   []string{"instance_type_argument_grows", "instance_two_type_arguments_grow"},
	},
	{
		section: instances, rule: "A method called through a type parameter is the method of the type argument",
		accepts:     []use{{"instance_methods_through_constraint", "return x.Name()"}},
		onlyAccepts: "the call is checked once against the constraint, which has its cases among the rules on bodies; no list of type arguments can break it",
	},
	{
		section: instances, rule: "Every statement means in an instance what it means in a function written for the type",
		accepts:     []use{{"instance_statements", "defer"}, {"instance_statements", "switch"}, {"instance_statements", "Try[int](3, true) or {"}},
		onlyAccepts: "the body is checked once, by the rules on bodies; an instance adds nothing that can be refused here",
	},
	{
		section: instances, rule: "A parameter `inout T` whose type argument is a slice takes the whole slice (decision 28)",
		accepts: []use{{"instance_modes_and_nesting", "Set[[]int](&s, []int{7, 8, 9})"}},
		fails:   []string{"instance_window_for_inout_slice", "instance_window_passed_on_to_instance"},
	},
	{
		section: instances, rule: "A value of a type parameter is lent for reading in an instance, also when it is a function that may be called (decision 29); where every type of its set holds a `mutating func` of one form, it is lent to be called, as a function is",
		accepts: []use{{"type_parameter_named_before_it_is_declared", "func callEarly[G Fn[F], F Tock? | Tick?](g G, xs []F) int {"}, {"function_of_type_parameter_set_lent_to_be_called", "return apo((mutating func() int)?(h.f))"}, {"function_of_type_parameter_set_lent_to_be_called", "return apo((mutating func() int)?(x)) + apo((mutating func() int)?(x))"}, {"instance_reads_function_value", "Each[Step](steps, Look[Step])"}, {"instance_reads_function_value", "Pass[Step](steps[1], Look[Step])"}, {"instance_deferred_call_only_reads", "defer Look2[A](x, x)"}, {"instance_deferred_call_only_reads", "defer g(x, x)"}},
		fails:   []string{"instance_function_would_call", "instance_optional_function_would_be_called", "instance_asked_with_function_parameter", "function_of_type_parameter_set_called_where_only_read", "function_of_type_parameter_set_lent_twice"},
	},
	{
		section: instances, rule: "A parameter of a function type that an instance only reads is lent freely, and a function that only reads stands where one that may call is asked for",
		accepts: []use{
			{"instance_reading_parameter_lent_freely", "Two[Step](s, s)"}, {"instance_reading_parameter_lent_freely", "Pass[Step](s, Look[Step])"},
			{"instance_function_that_only_reads_stands_for_any", "var h func(Step) int = Hold[Step]"}, {"instance_function_that_only_reads_stands_for_any", "var o (func(Step))? = Look[Step]"},
			{"instance_function_that_only_reads_stands_for_any", "both := []func(Step){Look[Step], run}"},
		},
		onlyAccepts: "the rule widens what is accepted; the other direction, a function that may call where one that only reads is asked for, has its cases under decision 29",
	},
	{
		section: instances, rule: "An interface type written with a type parameter is, in an instance, the type the program writes with the type argument",
		accepts: []use{{"instance_interface_type_made_by_type_arguments", "i.Put(3, 4)"}, {"instance_interface_type_made_by_type_arguments", "x := w.Get()"}},
		fails:   []string{"instance_interface_type_made_by_type_arguments"},
	},
	{
		section: instances, rule: "Two lists of type arguments that are written alike and name different types make two functions",
		accepts:     []use{{"instance_type_arguments_written_alike", "Id[Item](Item{f: 2.5}).f"}, {"instance_type_arguments_written_alike", "Inner[mutating func()](inc)"}},
		onlyAccepts: "the rule is about which function a list names once the program is built; it refuses nothing",
	},
	{
		section: instances, rule: "`inout T` is the caller's variable for every type argument: for an interface type it is a variable of that type itself, as `inout var` says where the type is written",
		accepts: []use{{"inout_var_interface_parameter", "Set(&t, Sq{n: 5})"}, {"inout_var_interface_parameter", "Swap(&t, &u)"}, {"inout_var_interface_parameter", "Set[any](&a, \"text\")"}},
		fails:   []string{"inout_type_parameter_lent_value_under_interface", "inout_var_interface_lent_by_lender"},
	},
	{
		section: instances, rule: "A method deferred through a type parameter is never handed a panic by `recover`",
		accepts:     []use{{"instance_deferred_method_gets_no_panic", "defer x.Stop()"}},
		onlyAccepts: "the rule decides what `recover` returns when the program runs; it refuses nothing",
	},
	{
		section: instances, rule: "The types that a list of type arguments makes are checked for each list (decision 30)",
		accepts: []use{{"instance_statements", "Try[Res](Res{name: \"t\"}, false) or {"}},
		fails:   []string{"instance_type_not_formed"},
	},
	{
		section: instances, rule: "A package variable is initialized after what an instance in its value reads",
		accepts: []use{{"instance_initialization_order", "var total = Sum[int](1, 2)"}, {"instance_initialization_order", "var dropped = Drop[Res](Res{id: 1})"}, {"instance_in_packages", "var shown = shows[Marked](\"n\")"}, {"instance_initialization_order_through_union", "var first = viaParam[U](M(1))"}, {"instance_answers_what_is_asked", "three = through[int](Whole{n: 3})"}},
		fails:   []string{"instance_initialization_cycle", "instance_initialization_cycle_through_method", "instance_initialization_cycle_by_constraint"},
	},
}

// inferenceRules has a row for each rule by which a call works its type arguments out
// from its arguments, and for what stays as it is when it has.
var inferenceRules = []bodyRule{
	{
		section: inference, rule: "Each argument says what the type parameters in the type of its parameter are, for a type that is copied and for one that is moved",
		accepts: []use{{"inference_from_typed_arguments", "Max(n, m)"}, {"inference_from_typed_arguments", "Map(held, named)"}, {"inference_from_typed_arguments", "Keep(Res{name: \"kept\"})"}, {"inference_in_packages", "lists.Min(3, 2)"}, {"inference_in_packages", "lists.Above(Level(1))"}},
		fails:   []string{"inference_arguments_disagree", "inference_argument_says_nothing"},
	},
	{
		section: inference, rule: "A declared type meets the unnamed type it is declared as, whichever comes first, and the declared type is kept; inside a type nothing is converted",
		accepts: []use{{"inference_declared_and_unnamed_types", "Two(2, c)"}, {"inference_declared_and_unnamed_types", "Same([]int{4}, ints)"}, {"inference_declared_and_unnamed_types", "Last(Bytes{7, 8})"}, {"inference_declared_and_unnamed_types", "Count(ints, even)"}, {"inference_with_conversion_to_named_function_type", "other := G[int](h)"}},
		fails:   []string{"inference_arguments_disagree", "inference_two_named_function_types_of_one_form", "inference_beside_a_type_with_another_name", "inference_names_inside_a_function_type"},
	},
	{
		section: inference, rule: "A declared type that is written with type parameters meets an unnamed type by what it is declared as, so a method to range over says what the `E` of an `iter.Seq[E]` is; a type with a cleanup method meets no unnamed type",
		accepts: []use{{"inference_declared_type_with_parameters", "Count(s.All)"}, {"inference_declared_type_with_parameters", "Len([]string{\"a\", \"b\"})"}, {"container_set_sequences", "same := Collect(odd.All)"}, {"inference_with_conversion_to_named_function_type", "lent := Gen[int](f)"}},
		fails:   []string{"inference_cleanup_type_meets_no_unnamed_type", "inference_cleanup_function_type_meets_no_unnamed_function", "optional_function_into_optional_of_generic_cleanup_type", "cleanup_optional_type_to_generic_optional_parameter"},
	},
	{
		section: inference, rule: "A constant without a type decides last, as the type it has by itself, and of several numbers the widest kind decides",
		accepts: []use{{"inference_constants_come_last", "Two(1, 2.5)"}, {"inference_constants_come_last", "Two('a', 1)"}, {"inference_constants_come_last", "Two(f, 1)"}, {"inference_constants_come_last", "Opt(5)"}},
		fails:   []string{"inference_worked_out_type_not_admitted", "inference_argument_says_nothing"},
	},
	{
		section: inference, rule: "A constraint of one term that names type parameters is read as a pattern, from the type argument to its parts and back",
		accepts: []use{{"inference_through_constraints", "First(ints)"}, {"inference_through_constraints", "Size(ages)"}, {"inference_through_constraints", "Test(even, 4)"}, {"inference_through_constraints", "Make[Ints](5)"}},
		fails:   []string{"inference_not_built_as_constraint"},
	},
	{
		section: inference, rule: "A list may give the first type arguments of a call, and the arguments say the rest; a type parameter in no parameter is said by the list",
		accepts: []use{{"inference_list_given_in_part", "Convert[float64](3)"}, {"inference_list_given_in_part", "Pair[float64](1, \"one\")"}, {"inference_list_given_in_part", "Zero[int](\"x\")"}},
		fails:   []string{"inference_list_in_part_is_no_value", "inference_type_parameter_in_no_parameter"},
	},
	{
		section: inference, rule: "A type argument that the list says, or that was said where types are compared as written, stays; a declared type that comes later is converted where it is passed",
		accepts: []use{{"inference_type_arguments_that_stay", "Pass[[]int](ints, show, \"u\")"}, {"inference_type_arguments_that_stay", "Fill(&plain, ints)"}, {"inference_type_arguments_that_stay", "Filled(ints, &plain)"}, {"inference_type_arguments_that_stay", "Each(plain, ints, shown)"}},
		fails:   []string{"inference_written_type_argument_stays"},
	},
	{
		section: inference, rule: "A function passed for a parameter of the type `T` is lent when `T` is a function type, and a value that is kept when the list or an earlier argument says another type",
		accepts: []use{{"inference_function_for_a_type_that_is_no_function", "Count(opt, func() {})"}, {"inference_function_for_a_type_that_is_no_function", "Later[(func())?](func() {}, 1)"}, {"inference_function_for_a_type_that_is_no_function", "Names(nm, g)"}, {"inference_function_for_a_type_that_is_no_function", "Count(step, step)"}, {"inference_function_for_a_type_that_is_no_function", "Look(held)"}, {"inference_function_for_a_type_that_is_no_function", "Held(slots, hello)"}},
		fails:   []string{"inference_function_kept_where_type_is_no_function"},
	},
	{
		section: inference, rule: "For a parameter `T?` an optional says what it holds and any other value says its own type; `none` says nothing. An optional is not taken as the value of a parameter `T??`, and a function is not taken as a value of an optional of a type with a cleanup method: the messages offer the type arguments or the conversion. Where the parameter is no optional, an argument that is one is unwrapped first",
		accepts: []use{{"inference_optional_parameters", "Or(o, 1)"}, {"inference_optional_parameters", "Or(none, 3)"}, {"inference_optional_parameters", "Has(7)"}, {"inference_optional_parameters", "OrElse(held, Res{name: \"second\"})"}, {"inference_optional_parameters", "Has(g)"}},
		fails:   []string{"inference_argument_says_nothing", "inference_optional_argument_says_what_it_holds", "inference_cleanup_type_through_optional", "inference_argument_may_be_absent"},
	},
	{
		section: inference, rule: "`&v` for an `inout` parameter says the type of `v` with no conversion, and the call moves and lends as the call of any function. For a parameter of a function type that only calls what it is lent, `&v` says what a value would: through the step a function value may take, and under the other name of its form",
		accepts: []use{{"inference_inout_and_sink_arguments", "Set(&c, 4.5)"}, {"inference_inout_and_sink_arguments", "Set(&ints, []int{1, 2, 3})"}, {"inference_inout_and_sink_arguments", "Push(&held, Res{name: \"pushed\"})"}, {"inference_inout_and_sink_arguments", "Swap(&x, &y)"}, {"inference_from_function_lent_to_be_called", "println(call(&f), call(&c), call(&s))"}, {"inference_from_function_lent_to_be_called", "println(named(&f), named(&s))"}, {"inference_from_function_lent_to_be_called", "each(&w, &xs)"}, {"inference_from_function_lent_to_be_called", "p := both(&f, &c)"}},
		fails:   []string{"inference_inout_lends_the_place_as_it_is", "inference_ownership_holds_in_inferred_calls", "inference_functions_lent_to_be_called_disagree"},
	},
	{
		section: inference, rule: "An optional of a function says what the type parameters are through the step a function takes one optional deep, as the function itself does at the top, also where one of the two function types has a name of its own; two types with names of their own take no step, what holds functions keeps its type and says nothing through it, and a type with a cleanup method is told apart from its unnamed form there as at the top",
		accepts: []use{{"inference_through_step_one_optional_deep", "println(apo(f), apo(g), apo(h), apo[int](f))"}, {"inference_through_step_one_optional_deep", "println(apv(e, &xs), xs[0])"}, {"inference_through_step_one_optional_deep", "println(apo(k), apo(n), aps(k), apg(f))"}, {"inference_through_step_one_optional_deep", "println(apv(p, &ys), ys[0])"}, {"inference_through_step_one_optional_deep", "println(rev(Hook(one), a))"}},
		fails:   []string{"inference_functions_in_slice_differ_in_words", "inference_two_declared_function_types_one_optional_deep", "inference_type_parameter_of_caller_holds_function", "inference_optional_of_cleanup_type_as_argument"},
	},
	{
		section: inference, rule: "A function that is passed says the type parameters of a function type, with the same modes",
		accepts: []use{{"inference_function_arguments", "Each(&xs, func(x inout int) { x *= 10 })"}, {"inference_function_arguments", "Visit(steps, Look[Step])"}, {"inference_function_arguments", "Try(failing, -1)"}, {"inference_function_arguments", "Feed(Res{name: \"fed\"}, swallow)"}, {"inference_function_arguments", "Result(counter)"}},
		fails:   []string{"inference_function_modes_disagree"},
	},
	{
		section: inference, rule: "The arguments of a `...` parameter, a slice that is spread and a call that returns several values say type parameters too",
		accepts: []use{{"inference_variadic_and_tuples", "Sum(1, c, 2)"}, {"inference_variadic_and_tuples", "Sum([]int{4, 5}...)"}, {"inference_variadic_and_tuples", "Both(pair())"}, {"inference_variadic_and_tuples", "Count[int](\"empty\")"}},
		fails:   []string{"inference_arguments_disagree"},
	},
	{
		section: inference, rule: "A call inside a function with type parameters is worked out once and found again for each instance; a package variable and a deferred call work alike",
		accepts: []use{{"inference_inside_templates", "return 1 + Count(xs[1:])"}, {"inference_inside_templates", "Pair(Twice(x))"}, {"inference_inside_templates", "var total = Count([]int{1, 2, 3})"}, {"inference_inside_templates", "defer Look(r)"}},
		fails:   []string{"inference_type_argument_grows"},
	},
	{
		section: inference, rule: "A type argument that was worked out is checked against its constraint as one that was written",
		accepts: []use{{"inference_inside_templates", "Two(x, 1) + Two(x, x)"}, {"inference_constants_come_last", "Half(7.0)"}},
		fails:   []string{"inference_worked_out_type_not_admitted"},
	},
}

// expectedRules has a row for each rule on what the function type of a parameter says
// about a function that is passed for it: a function literal, which takes the types
// of its parameters from it, and a function with type parameters, which is the
// instance it asks for.
var expectedRules = []bodyRule{
	{
		section: expected, rule: "A function literal that is passed takes the type of each parameter that is written alike from the function type that is expected; a parameter that the type only reads is lent to the literal for reading only, for a type that is copied and for one that is moved",
		accepts: []use{{"expected_function_literal_reads_what_it_is_given", "Each[Step](steps, func(s Step) { println(\"one\") })"}, {"expected_function_literal_reads_what_it_is_given", "Each(steps, func(s Step) { println(Look(s)) })"}, {"expected_function_literal_reads_what_it_is_given", "Each(held, func(r Res) { println(r.name) })"}, {"expected_function_literal_reads_what_it_is_given", "Opt(s, func(x Step) { println(\"opt worked out\") })"}, {"expected_function_literal_reads_what_it_is_given", "Deep(s, func(h func(Step)) { h(counter()) })"}, {"expected_function_literal_reads_what_it_is_given", "each(steps, func(x Step) { println(\"through a value\") })"}, {"expected_in_packages", "lists.Each(steps, func(s lists.Step) { println(\"step\") })"}},
		fails:   []string{"expected_function_literal_calls_what_it_reads", "instance_function_would_call", "instance_asked_with_function_parameter", "expected_in_another_package"},
	},
	{
		section: expected, rule: "A parameter that the literal writes `f func(int)` is of the plain type where the type that is expected has the plain type; one that writes the word `mutating` stays as written",
		accepts: []use{{"expected_function_literal_plain_parameter", "Apply[func(int)](show, func(f func(int)) { f(1) })"}, {"expected_function_literal_plain_parameter", "Apply(show, func(f func(int)) { f(2) })"}, {"expected_function_literal_plain_parameter", "Maybe(show, func(f (func(int))?) {"}, {"expected_function_literal_plain_parameter", "Apply(count, func(f func(int)) { println(\"lent for reading, without the word\") })"}},
		fails:   []string{"expected_function_literal_writes_mutating"},
	},
	{
		section: expected, rule: "A function literal that comes before the argument which says a type parameter says it itself, with its parameter types as written; one that writes `f func(int)` says the plain type unless another parameter says more",
		accepts: []use{{"expected_function_literal_before_the_argument_that_says", "EachOf(func(s Step) { println(\"first\") }, steps)"}, {"expected_function_literal_before_the_argument_that_says", "With(func(f func(int)) { f(3) }, show)"}, {"expected_function_literal_before_the_argument_that_says", "With(func(x float64) { println(x / 2) }, 5)"}, {"expected_function_literal_before_the_argument_that_says", "Two(func(a func() int, b mutating func() int) { println(\"word last\") }, steps[0], steps[1])"}},
		fails:   []string{"expected_function_literal_writes_mutating", "expected_function_literal_calls_what_it_reads"},
	},
	{
		section: expected, rule: "Everything else is as written: a literal where the expected type says nothing else, a literal that is kept first, and a function that is declared",
		accepts: []use{{"expected_function_literal_elsewhere_stays", "run(func(s Step) { println(s(), s()) })"}, {"expected_function_literal_elsewhere_stays", "Each([]int{1, 2}, func(n int) { println(n) })"}, {"expected_function_literal_elsewhere_stays", "run(keep)"}},
		fails:   []string{"expected_function_kept_first_is_as_written"},
	},
	{
		section: expected, rule: "A function with type parameters that is passed as an argument is the instance that the function type of the parameter asks for, for a type that is copied and for one that is moved",
		accepts: []use{{"expected_generic_function_as_argument", "apply(Text), use(Same), opt(Same)"}, {"expected_generic_function_as_argument", "apply((Text)), Look(Same[int]), Look((Same)[int])"}, {"expected_generic_function_as_argument", "Map[int, string]([]int{1, 2}, Text)"}, {"expected_generic_function_as_argument", "b.each(Text)"}, {"expected_generic_function_as_argument", "All[int](1, Text, Text)"}, {"expected_generic_function_as_argument", "Feed[Res](Res{name: \"fed\"}, Id)"}, {"expected_in_packages", "fold([]int{3, 1, 2}, lists.Min)"}},
		fails:   []string{"expected_generic_function_never_fits", "instance_without_type_arguments", "expected_in_another_package"},
	},
	{
		section: expected, rule: "In a call that works its type arguments out, such a function waits for every other argument, constants included, and then says the rest from left to right",
		accepts: []use{{"expected_generic_function_waits_for_arguments", "Map([]int{1, 2}, Text)"}, {"expected_generic_function_waits_for_arguments", "MapFirst(Text, []int{1, 2})"}, {"expected_generic_function_waits_for_arguments", "Then(1, Text, Text)"}, {"expected_generic_function_waits_for_arguments", "Rev(Text, Double, 1)"}, {"expected_generic_function_waits_for_arguments", "Deep(counter(), TakeFn)"}, {"expected_generic_function_waits_for_arguments", "Fold([]int{1, 2}, \"s\", Later)"}, {"expected_generic_function_waits_for_arguments", "Last([]int{1}, Text, Ints{2})"}, {"expected_generic_function_waits_for_arguments", "Feed(Res{name: \"fed\"}, Id)"}, {"expected_in_packages", "lists.Fold([]Level{3, 1}, 9, lists.Min)"}},
		fails:   []string{"expected_generic_function_says_too_little"},
	},
	{
		section: expected, rule: "The type arguments that a parameter gives such a function are held to its constraints, also inside a function with type parameters",
		accepts: []use{{"expected_generic_function_constraints", "Map(cs, Double)[1] == 5.0"}, {"expected_generic_function_constraints", "return Map(Map(xs, Same), Same)"}, {"expected_generic_function_constraints", "return Map(xs, Double)"}},
		fails:   []string{"expected_generic_function_constraint_refused", "expected_in_another_package"},
	},
	{
		section: expected, rule: "A function with type parameters takes its type arguments from the function type that is expected of it wherever a type is known: a variable that is declared with its type, an assignment, a result, a field or an element of a literal, and what `append` adds",
		accepts: []use{{"expected_generic_function_in_other_places", "var f func(int) int = Id"}, {"expected_generic_function_in_other_places", "g = Twice"}, {"expected_generic_function_in_other_places", "return Id, 1"}, {"expected_generic_function_in_other_places", "t := Table{conv: Twice, hooks: []func(float64) float64{Twice, Id}, named: map[string]func(int) int{\"id\": Id}, opt: Id}"}, {"expected_generic_function_in_other_places", "fs = append(fs, Id, Twice)"}, {"expected_generic_function_in_other_places", "var global func(int) int = Twice"}},
		fails:   []string{"expected_generic_function_in_other_places"},
	},
	{
		section: expected, rule: "Where no function type is expected, a function with type parameters that is stored says which function it is with its list",
		accepts: []use{{"instance_as_value", "id := Id[int]"}, {"instance_as_value", "ops := Ops{double: Twice[int], echo: Id[Res]}"}},
		fails:   []string{"expected_generic_function_in_other_places", "instance_without_type_arguments"},
	},
	{
		section: expected, rule: "A function literal takes what the expected function type says about its parameters wherever a type is known, as it does where it is passed",
		accepts:     []use{{"expected_function_literal_in_other_places", "b := Box[Step]{visit: func(s Step) int {"}, {"expected_function_literal_in_other_places", "d.visit = func(f func(int) int) int {"}, {"expected_function_literal_in_other_places", "h.all = append(h.all, func(f func(int) int) int {"}, {"expected_function_literal_in_other_places", "h.by[\"k\"] = func(f func(int) int) int {"}, {"expected_function_literal_in_other_places", "return Box[func(int) int]{visit: func(f func(int) int) int {"}},
		onlyAccepts: "what a literal may not do with a parameter that the expected type only reads is checked as where the literal is passed, and the cases of that rule hold it",
	},
}

// typeRules has a row for each rule on a type with type parameters, on its instances
// and on its methods.
var typeRules = []bodyRule{
	{
		section: gentypes, rule: "Two instances of one type are two types, and two mentions of one instance are one type",
		accepts: []use{{"gentype_list", "var names List[string]"}, {"gentype_in_packages", "var c box.Box[int] = b"}},
		fails:   []string{"gentype_instances_are_different_types"},
	},
	{
		section: gentypes, rule: "Two instances that a type argument alone tells apart, since no part of the type names it, are not converted into each other, through a declared type and one optional deep either; the program makes the other value",
		accepts: []use{
			{"instances_told_apart_made_by_hand", "arena.RefFrom[Symbol](r.Index())"}, {"instances_told_apart_made_by_hand", "ID[Symbol]{n: id.n}"},
			{"instances_told_apart_made_by_hand", "Length[Symbol](int(feet))"}, {"instances_told_apart_made_by_hand", "Known[Node](id).n"},
		},
		fails: []string{"instances_told_apart_are_not_converted"},
	},
	{
		section: gentypes, rule: "A type with type parameters is written with all of its type arguments, as a type and in a literal",
		accepts: []use{{"gentype_arguments_in_expression", "p := Pair[string, int]{\"a\", 1}"}, {"gentype_list", "q := Pair[List[int], bool]{a: l, b: true}"}},
		fails:   []string{"gentype_without_type_arguments", "type_arguments_wrong_count"},
	},
	{
		section: gentypes, rule: "A type argument of a type is held to the constraint of its type parameter, and the methods use what the constraint gives",
		accepts: []use{{"gentype_constraints", "var s Set[string] = Set[string]{}"}, {"gentype_constraints", "for i := len(s.items) - 1; i > 0 && s.items[i] < s.items[i-1]; i-- {"}},
		fails:   []string{"type_argument_not_comparable", "type_argument_names_type_being_declared"},
	},
	{
		section: gentypes, rule: "Whether an instance is copied or moved follows from what it holds with the type arguments in place",
		accepts: []use{{"gentype_union_embedding_and_moves", "q := p"}, {"gentype_union_embedding_and_moves", "st.Push(File{name: \"a\"})"}},
		fails:   []string{"gentype_instance_moved"},
	},
	{
		section: gentypes, rule: "A type with type parameters may declare a cleanup method, and every instance then has it; the method has no type parameters of its own",
		accepts: []use{{"gentype_constraints", "func (g inout Guard[T]) cleanup() {"}, {"gentype_methods_and_interfaces", "func (b inout Box[T]) cleanup() {"}},
		fails:   []string{"gentype_cleanup_with_type_parameters"},
	},
	{
		section: gentypes, rule: "An instance has the methods of its declaration and implements an interface with them",
		accepts: []use{{"gentype_methods_and_interfaces", "show(b)"}, {"gentype_methods_and_interfaces", "var any Shower = Make(3.5, \"three\")"}},
		fails:   []string{"gentype_instances_are_different_types"},
	},
	{
		section: gentypes, rule: "A method of an instance that is reached through an interface, a constraint or a union is compiled for that instance, also where the instance is made inside a function with type parameters",
		accepts:     []use{{"gentype_shapes", "Total[int](v)"}, {"gentype_union_embedding_and_moves", "println(s.Name())"}, {"gentype_union_embedding_and_moves", "return Vec[T]{x}"}, {"gentype_constraints", "println(AsLener(\"x\").Len(), AsLener(Res{id: 9}).Len())"}},
		onlyAccepts: "which methods of an instance are compiled is the compiler's own business: no program can ask for one that is not made",
	},
	{
		section: gentypes, rule: "Whether a value is of a type that a type parameter stands in is answered for each instance; a question that can succeed for no type argument is refused, and so is one that can succeed for some of them only, but for one from an interface type to another",
		accepts: []use{{"instance_answers_what_is_asked", "if a := &u.(Adder[T]) {"}, {"instance_answers_what_is_asked", "case Adder[T]:"}, {"instance_answers_what_is_asked", "if n := &a.(interface { Add() int }) {"}, {"instance_answers_what_is_asked", "return nameOf(a)"}, {"gentype_asked_for_and_never_stored", "case Pair[T]:"}, {"gentype_asked_for_and_never_stored", "return v.(Listed[T]) != none"}},
		fails:   []string{"gentype_question_with_one_answer"},
	},
	{
		section: gentypes, rule: "An instance may be embedded in a struct, of a generic interface too; a type parameter may not",
		accepts: []use{{"gentype_interface_embedded_in_struct", "println(s.Next() or { \"\" }, s.name)"}, {"gentype_methods_and_interfaces", "w := Wrapper{Box: Box[int]{v: 7, name: \"inner\"}, extra: 1}"}, {"gentype_union_embedding_and_moves", "println(c.pushes, c.Len(), c.items[1])"}},
		fails:   []string{"generic_type_parameter_embedded"},
	},
	{
		section: gentypes, rule: "A type holds itself through an instance only behind a pointer or in a slice",
		accepts: []use{{"gentype_union_embedding_and_moves", "left  *Tree[T]?"}, {"gentype_methods_and_interfaces", "next *Node[T]?"}, {"gentype_holds_container_of_itself", "kids  List[Tree[T]]"}, {"gentype_holds_container_of_itself", "next  Link[Node[T]]"}, {"gentype_holds_container_of_itself", "named map[K]List[Folder[K]]"}, {"gentype_holds_container_of_itself", "parts []interface { Dot | Frame }"}, {"gentype_holds_container_of_itself", "type Step Then[Step]?"}},
		fails:   []string{"gentype_holds_itself", "gentype_instance_holds_itself", "gentype_key_holds_itself", "gentype_holds_itself_and_is_listed"},
	},
	{
		section: gentypes, rule: "A type that asks for larger instances of itself without end, itself or through others, is refused where it is declared, in every order of the declarations; a type argument may be at most 64 types deep and made of at most 10000, and a declaration may lead to at most 4000 instances of one type; a method whose result is a deeper instance is made only where it is called",
		accepts: []use{{"gentype_constraints", "func (l List[T]) Wrap() List[List[T]] {"}, {"gentype_constraints", "println(l.Len(), l.Wrap().Len())"}, {"gentype_places_that_change", "next  *Turn[B, C, A]?"}, {"gentype_places_that_change", "kept *Step[*A, B]?"}},
		fails:   []string{"gentype_without_end", "gentype_growth_doubles", "gentype_growth_over_several", "gentype_growth_through_each_other", "gentype_growth_of_two_circles", "gentype_growth_by_aliases", "gentype_growth_in_a_constant", "gentype_growth_through_embedding", "gentype_growth_in_an_interface_embedded", "gentype_too_large_by_a_constraint", "gentype_too_large_held_by_others", "gentype_growth_stands_at_declaration", "gentype_too_many_instances", "gentype_without_end_through_an_interface", "gentype_method_without_end", "gentype_method_signature_too_deep", "gentype_method_called_too_deep"},
	},
	{
		section: gentypes, rule: "The receiver of a method names the type parameters of its type, under any names or `_`; a name that is a type in scope is an error",
		accepts: []use{{"gentype_receiver_names", "func (b Box[Elem]) Get() Elem {"}, {"gentype_receiver_names", "func (b Box[_]) Size() int {"}, {"gentype_receiver_names", "func (p Pair[_, Right]) Second() Right? {"}},
		fails:   []string{"gentype_receiver_list", "gentype_receiver_names_in_messages"},
	},
	{
		section: gentypes, rule: "No method is declared on an alias of an instance, nor on a type with type parameters that is declared over an interface or a pointer; the alias is the instance, with its methods",
		accepts: []use{{"gentype_in_packages", "var i box.Ints = c"}},
		fails:   []string{"gentype_method_on_alias_of_instance", "gentype_in_another_package", "gentype_receiver_without_methods"},
	},
	{
		section: gentypes, rule: "An alias may have type parameters: with type arguments, each held to its constraint, it is replaced by the type it stands for, in every place where a type or a constraint is written. It is no type of its own: it has no methods, it is not its type parameter alone, and it is written with all of its type arguments",
		accepts: []use{
			{"gentype_alias", "type Table[K comparable, V any] = map[K][]V"}, {"gentype_alias", "var p Pair[int, int] = s"}, {"gentype_alias", "func parse(s string) Out[int] {"},
			{"gentype_alias", "func size[S Listed[T], T any](s S) int {"}, {"gentype_alias", "i := swapped(IntTo[string]{a: 1, b: \"x\"})"}, {"gentype_alias_in_packages", "type own[T any] = box.Box[entry[T]]"},
			{"gentype_alias_in_packages", "var ys box.List[int] = xs"},
		},
		fails: []string{"gentype_method_on_alias", "gentype_alias_of_its_type_parameter", "gentype_alias_type_arguments"},
	},
	{
		section: gentypes, rule: "What an alias stands for is read where the alias is written: types may refer to each other through one behind a pointer, a slice or a map, in any order. It is not made of itself, and what it stands for holds nothing in place that holds the alias",
		accepts: []use{{"alias_in_a_circle", "type Link = *Node?"}, {"alias_in_a_circle", "type Again = Tree"}, {"alias_in_a_circle", "type Shape = Figure"}, {"gentype_alias_in_a_circle", "type Link = Node"}, {"gentype_alias_in_a_circle", "type link[V any] = *node[V]?"}, {"gentype_alias_in_a_circle", "type handle[V any] = Handle[entry[V]]"}, {"generic_alias_whose_list_names_its_holder", "type Maybe[T Plain[T]] = (T)?"}},
		fails:   []string{"gentype_alias_of_itself", "alias_holds_itself_in_place", "alias_in_value_of_enum_member", "alias_mistakes_told_once", "alias_read_twice_told_once"},
	}, {
		section: gentypes, rule: "What type arguments make of an alias is a type of the language, as what the program writes itself is, and is at most 64 types deep and made of at most 10000",
		accepts: []use{{"gentype_alias", "func parse(s string) Out[int] {"}},
		fails:   []string{"gentype_alias_makes_no_type", "gentype_alias_in_type_makes_no_type", "gentype_alias_grows", "gentype_alias_doubles", "gentype_wrong_for_every_argument"},
	},
	{
		section: gentypes, rule: "A method may have type parameters of its own, said by the arguments, by a list, or by both; it implements no method of an interface, satisfies none of a constraint, and is no value without its list",
		accepts: []use{{"gentype_method_with_own_type_parameters", "println(c.n, c.Scale(2), c.Scale[float64](1.5))"}, {"gentype_method_with_own_type_parameters", "a, b := m.Pair[string]((\"x\"), 2.5)"}, {"gentype_method_with_own_type_parameters", "f := c.Scale[int]"}, {"gentype_receiver_names", "s := p.Swap(2.5)"}},
		fails:   []string{"gentype_method_is_no_interface_method"},
	},
	{
		section: gentypes, rule: "A method with type parameters of its own still hides a method of the same name deeper down and makes one at its depth ambiguous, for the checker and for the program that runs; it is no `Error() string` of a panic",
		accepts:     []use{{"gentype_own_method_keeps_its_name", "ask(\"Hidden\", Hidden{Box: Box[int]{v: 1}, Mid: Mid{Low: Low{k: 2}}})"}, {"gentype_own_method_keeps_its_name", "ask(\"Twice\", Twice{Box: Box[int]{v: 1}, Low: Low{k: 2}})"}, {"gentype_own_method_is_no_text_of_a_panic", "panic(a)"}},
		onlyAccepts: "what a type assertion finds is seen when the program runs; that such a method implements no interface is refused in the rule before this one",
	},
	{
		section: gentypes, rule: "The type arguments of a function are worked out through an instance in the type of a parameter",
		accepts:     []use{{"gentype_methods_and_interfaces", "s := Make(\"text\", \"two\")"}, {"gentype_shapes", "println(First(p), Count(v), Total[int](v))"}, {"gentype_in_packages", "s := box.Map(b, func(n int) string {"}},
		onlyAccepts: "what a call cannot work out is the subject of the table of inference, whose cases hold it",
	},
	{
		section: gentypes, rule: "A type with type parameters may be declared over a slice, a map, a function type, an interface and a union; an enum takes none",
		accepts: []use{{"gentype_shapes", "type Vec[T any] []T"}, {"gentype_shapes", "type Dict[K comparable, V any] map[K]V"}, {"gentype_shapes", "type Fn[A, B any] func(A) B"}, {"gentype_shapes", "type Container[T any] interface {"}, {"gentype_union_embedding_and_moves", "type Either[L, R any] interface {"}},
		fails:   []string{"type_parameters_on_enum", "type_parameters_on_local_type"},
	},
	{
		section: gentypes, rule: "A type with type parameters has a shape of its own: one declared as its type parameter alone is refused",
		accepts: []use{{"gentype_shapes", "type Vec[T any] []T"}},
		fails:   []string{"gentype_declared_as_type_parameter"},
	},
	{
		section: gentypes, rule: "An instance is a type like any other in a list of parameters or results, also where the list gives no names",
		accepts:     []use{{"gentype_in_parameter_lists", "func (l List[T]) Split() (List[T], List[T]) {"}, {"gentype_in_parameter_lists", "type Take func(List[int]) int"}, {"gentype_in_parameter_lists", "Take(List[int], Pair[int, string]) int"}},
		onlyAccepts: "the lists are read by the parser, and what is no type in one is an error of the tables of syntax",
	},
	{
		section: gentypes, rule: "What an instance is made of does not depend on the order of the declarations",
		accepts: []use{{"gentype_declared_after_its_use", "u.Grow(&xs)"}, {"gentype_instance_made_again", "b *Outer[Late]?"}, {"gentype_instance_made_again", "type Mine User[Step]"}},
		fails:   []string{"gentype_marks_do_not_depend_on_order", "gentype_marks_through_an_instance"},
	},
	{
		section: gentypes, rule: "What an interface or a constraint takes from an instance does not depend on the order of the declarations, and a constraint may name a type that is being declared",
		accepts: []use{{"gentype_interface_over_instance", "	Seq[Item]"}, {"gentype_interface_over_instance", "type Sorted[T Order[Key]] struct {"}, {"gentype_interface_over_instance", "type Group[F Many[Num]] struct {"}, {"gentype_circle_through_lists", "type Maybe[T Slot[Hook[int]] | int] T?"}, {"gentype_circle_through_lists", "type Num[T Addable[T]] struct {"}, {"generic_alias_whose_list_names_its_holder", "type Of[T Name[int] | int] interface {"}},
		fails:   []string{"gentype_interface_over_instance"},
	},
	{
		section: gentypes, rule: "A list of types that is written in place is read the same wherever the types that it names are declared. One of these may be a constraint by the name in its declaration: the list is then a constraint as well, and no value has it as its type",
		accepts: []use{{"gentype_list_names_constraint", "type Box[T interface{ Dot | Number }] struct {"}, {"gentype_list_names_constraint", "type Pair[T interface{ Number | Dot }] struct {"}},
		fails:   []string{"union_list_names_constraint"},
	},
	{
		section: gentypes, rule: "A type declared over an instance has the shape of the instance and methods of its own, wherever the types that the instance is made of are declared; one that would stand for an instance made of itself is refused, unless the type argument is a pointer to it or a slice of it",
		accepts: []use{{"gentype_declared_over_instance", "type At Cursor[Node]"}, {"gentype_declared_over_instance", "at     map[At]int"}, {"gentype_declared_over_instance", "type Ring Cursor[*Ring?]"}, {"type_declared_over_type_over_instance", "type Outer Inner"}},
		fails:   []string{"gentype_declared_over_instance_of_itself", "gentype_key_declared_over_instance"},
	},
	{
		section: gentypes, rule: "What the type arguments make of a declaration must be types of the language: a result whose value and error can be told apart, a value that is not too large, a union whose members are different types",
		accepts: []use{{"gentype_union_embedding_and_moves", "type Either[L, R any] interface {"}},
		fails:   []string{"gentype_instance_makes_no_type"},
	},
	{
		section: gentypes, rule: "Two instances are told apart by their type arguments, down to a parameter that a function type only reads; a message on two that are written alike says what sets them apart",
		accepts: []use{{"expected_function_literal_in_other_places", "h := Hooks[func(int) int]{all: {}, by: {}}"}},
		fails:   []string{"gentype_instances_told_apart_by_marks", "gentype_method_differs_by_marks", "gentype_function_type_from_type_argument"},
	},
	{
		section: gentypes, rule: "A type with type parameters of another package keeps what it does not export and takes no method from outside",
		accepts: []use{{"gentype_in_packages", "b := box.New(41)"}, {"gentype_in_packages", "n := Named{Box: box.New(\"name\"), id: 7}"}},
		fails:   []string{"gentype_in_another_package"},
	},
}

// containerRules has a row for each thing the three containers of the exit must show:
// a list on owning pointers, an ordered map with a comparator and a set that is a map,
// each used with numbers, strings, slices where they can be, values with a cleanup
// method, function values and interface values.
var containerRules = []bodyRule{
	{
		section: exitContainers, rule: "A container holds any element type, copy types and move types alike, and what it is given belongs to it",
		accepts: []use{{"container_list", "func (l inout List[T]) Push(v sink T) {"}, {"container_tree", "func (t inout Tree[K, V]) Put(key sink K, value sink V) V? {"}, {"container_set", "func (s inout Set[E]) Add(v sink E) bool {"}},
		fails:   []string{"container_value_used_after_move_into"},
	},
	{
		section: exitContainers, rule: "An element is lent where it lies, for reading and for writing, and the container is not changed meanwhile",
		accepts: []use{{"container_list", "func (l inout List[T]) Update(change func(_ inout T)) {"}, {"container_tree", "func (t Tree[K, V]) With(key K, use func(V)) bool {"}, {"container_set", "for s := range &shapes {"}},
		fails:   []string{"container_changed_while_element_is_lent"},
	},
	{
		section: exitContainers, rule: "An element leaves a container by a move, and is copied out only by a function that asks for `copyable`",
		accepts: []use{{"container_list", "func (l inout List[T]) Pop() T? {"}, {"container_tree", "func (t inout Tree[K, V]) Take(key K) V? {"}, {"container_tree", "func Get[K any, V copyable](t Tree[K, V], key K) V? {"}},
		fails:   []string{"container_element_copied_out"},
	},
	{
		section: exitContainers, rule: "What a container holds is freed with it, in order, once: a value with a cleanup method that is taken out lives on, and one that is unlinked or replaced is freed there",
		accepts:     []use{{"container_list", "kept := handles.Pop() or { Handle{name: \"none\"} }"}, {"container_tree", "before := files.Put(\"m\", Handle{name: \"m2\"})"}, {"container_set", "left := open.Difference(shut)"}},
		onlyAccepts: "freeing is not written by the program, so no program can get it wrong: the run cases print each cleanup, and the sanitizer suite runs them with its leak checker",
	},
	{
		section: exitContainers, rule: "A function over a container asks of the element type only what it uses: `comparable`, `copyable`, a type set, or both of two constraints",
		accepts: []use{{"container_list", "func Has[T comparable](l List[T], v T) bool {"}, {"container_list", "func Sum[T ~int | ~float64](l List[T]) T {"}, {"container_set", "func Of[E Kept](vs ...E) Set[E] {"}},
		fails:   []string{"container_element_copied_out"},
	},
	{
		section: exitContainers, rule: "A set is a map: `len`, `range`, `delete`, `clear` and `clone` work on it, the zero set can be written to, and an operation that makes a new set uses its receiver up",
		accepts: []use{{"container_set", "rest := clone(odd).Difference(small)"}, {"container_set", "var words Set[string]"}, {"container_set", "delete(odd, 1)"}},
		fails:   []string{"container_value_used_after_move_into"},
	},
	{
		section: exitContainers, rule: "The mistakes that a first container brings are told by what they are: a name that no type has, a function or an element that is kept though it is lent, a type that does not fit, a literal that uses what its call lends",
		accepts: []use{{"container_tree", "func NewTree[K any, V any](less sink func(K, K) bool) Tree[K, V] {"}, {"container_tree", "cur = &node.left"}},
		fails: []string{
			"container_receiver_repeats_constraints", "container_names_that_no_type_has", "container_function_and_element_kept",
			"container_types_that_do_not_fit", "container_value_of_a_type_parameter_given_away", "container_literal_uses_what_the_call_lends",
		},
	},
	{
		section: exitContainers, rule: "A method whose body makes a deeper instance of its own type is refused when the program asks for it through an interface value or as a cleanup method: the instances would have no end. A signature that names a deeper instance is accepted",
		accepts: []use{{"gentype_constraints", "func (l List[T]) Wrap() List[List[T]] {"}},
		fails:   []string{"container_instances_without_end_by_a_stored_value", "container_instances_without_end_by_a_cleanup_method", "container_instances_without_end_by_two_types"},
	},
	{
		section: exitContainers, rule: "The set has `All`, a method to range over that lends each element whatever its type, and `Collect`, which keeps a clone of what a sequence lends and so asks for elements that are `cloneable`; a sequence that gives its values away fills a set of any element type",
		accepts: []use{{"container_set_sequences", "func (s Set[E]) All(yield func(E) bool) {"}, {"container_set_sequences", "func Collect[E Kept](seq iter.Seq[E]) Set[E] {"}, {"container_set_sequences", "for s := range shapes.All {"}, {"container_set_sequences", "given := Moved(Names)"}},
		fails:   []string{"container_set_collected_of_what_is_not_cloned", "container_set_changed_in_loop_over_all", "container_set_lent_item_kept_without_clone"},
	},
}

// TestEveryRuleOnContainersHasItsCases checks the table of the containers in the same
// way as the tables above, with the cases named `container_`.
func TestEveryRuleOnContainersHasItsCases(t *testing.T) {
	rulesHaveTheirCases(t, containerRules, "container_", "of the containers")
}

// genericNamed lists the must-fail cases that the tables of generics name, and those of
// everything built later, for the tables of earlier milestones: a case on a generic body or
// on a goroutine may end in a code of one of their families.
func genericNamed() map[string]bool {
	named := map[string]bool{}
	for _, rules := range [][]bodyRule{genericBodies, instanceRules, inferenceRules, expectedRules, typeRules, containerRules, rangeFuncRules, forPresentRules, fromRules, lendingRules, arenaRules, viewRules, sharedRules, onceRules, syncRules, runtimeRules, noShareRules} {
		for _, r := range rules {
			for _, name := range r.fails {
				named[name] = true
			}
		}
	}
	return named
}

// TestEveryRuleOnInstancesHasItsCases checks the table of instances: each rule has a
// run case that still holds the use it is named for, with its expected output, and a
// must-fail case or the reason why none is possible; and every case named `instance_`
// belongs to a rule.
func TestEveryRuleOnInstancesHasItsCases(t *testing.T) {
	rulesHaveTheirCases(t, instanceRules, "instance_", "of instances")
}

// TestEveryRuleOnInferenceHasItsCases checks the table of inference in the same way,
// with the cases named `inference_`.
func TestEveryRuleOnInferenceHasItsCases(t *testing.T) {
	rulesHaveTheirCases(t, inferenceRules, "inference_", "of inference")
}

// TestEveryRuleOnExpectedFunctionsHasItsCases checks the table of what a call expects
// of a function that is passed in the same way, with the cases named `expected_`.
func TestEveryRuleOnExpectedFunctionsHasItsCases(t *testing.T) {
	rulesHaveTheirCases(t, expectedRules, "expected_", "of expected function types")
}

// TestEveryRuleOnGenericTypesHasItsCases checks the table of types with type parameters
// in the same way, with the cases named `gentype_`.
func TestEveryRuleOnGenericTypesHasItsCases(t *testing.T) {
	rulesHaveTheirCases(t, typeRules, "gentype_", "of types with type parameters")
}

// rulesHaveTheirCases checks one table: each rule has a run case that still holds the
// use it is named for, with its expected output, and a must-fail case or the reason
// why none is possible; and every case whose name starts with prefix belongs to a
// rule.
func rulesHaveTheirCases(t *testing.T, rules []bodyRule, prefix string, what string) {
	named := map[string]bool{}
	for _, r := range rules {
		if len(r.accepts) == 0 {
			t.Errorf("%s: no run case", r.rule)
		}
		if (len(r.fails) == 0) == (r.onlyAccepts == "") {
			t.Errorf("%s: a must-fail case or the reason why none is possible, and not both", r.rule)
		}
		for _, u := range r.accepts {
			named[u.file] = true
			text, ok := readCase(filepath.Join("run", u.file+".cb"))
			out := filepath.Join("run", u.file+".out")
			if !ok {
				// A case of several packages is a directory, and any of its files may hold
				// the use.
				text, ok = readCase(filepath.Join("run", u.file, "main.cb"))
				out = filepath.Join("run", u.file, "expect.out")
				packages, _ := filepath.Glob(filepath.Join("run", u.file, "*", "*.cb"))
				for _, file := range packages {
					more, _ := readCase(file)
					text += more
				}
			}
			if !ok {
				t.Errorf("%s: no run case %s", r.rule, u.file)
				continue
			}
			if !strings.Contains(text, u.text) {
				t.Errorf("%s: the case %s no longer holds %q", r.rule, u.file, u.text)
			}
			if _, ok := readCase(out); !ok {
				t.Errorf("%s: the run case %s has no expected output", r.rule, u.file)
			}
		}
		for _, name := range r.fails {
			named[name] = true
			expected, ok := readCase(filepath.Join("fail", name+".err"))
			if !ok {
				expected, ok = readCase(filepath.Join("fail", name, "expect.err"))
			}
			if !ok || !errorHeader.MatchString(expected) {
				t.Errorf("%s: the must-fail case %s has no expected diagnostic", r.rule, name)
			}
		}
	}
	for _, dir := range []string{"fail", "run"} {
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			name := strings.TrimSuffix(e.Name(), ".cb")
			if !strings.HasPrefix(e.Name(), prefix) || (name == e.Name() && !e.IsDir()) {
				continue
			}
			if !named[name] {
				t.Errorf("the case %s/%s %s belongs to no rule", dir, name, what)
			}
		}
	}
}

// TestEveryRuleOnGenericBodiesHasItsCases checks the table above: each rule has what it
// accepts and what it refuses, or says why not; each accepted use stands in a run case
// with its expected output; and each must-fail case of generic bodies belongs to a rule.
func TestEveryRuleOnGenericBodiesHasItsCases(t *testing.T) {
	named := map[string]bool{}
	counts := map[string]int{}
	for _, r := range genericBodies {
		counts[r.section]++
		switch {
		case len(r.accepts) == 0 && r.onlyFails == "" && r.later == "":
			t.Errorf("%s: %s: no accepted use, and no reason why none is possible", r.section, r.rule)
		case len(r.fails) == 0 && r.onlyAccepts == "" && r.later == "":
			t.Errorf("%s: %s: no must-fail case, and no reason why none is possible", r.section, r.rule)
		case len(r.accepts) != 0 && r.onlyFails != "", len(r.fails) != 0 && r.onlyAccepts != "":
			t.Errorf("%s: %s: a reason for a missing case beside the case", r.section, r.rule)
		}
		for _, u := range r.accepts {
			named[u.file] = true
			text, ok := readCase(filepath.Join("run", u.file+".cb"))
			if !ok {
				t.Errorf("%s: %s: no run case %s", r.section, r.rule, u.file)
				continue
			}
			if !strings.Contains(text, u.text) {
				t.Errorf("%s: %s: the case %s no longer holds %q", r.section, r.rule, u.file, u.text)
			}
			if _, ok := readCase(filepath.Join("run", u.file+".out")); !ok {
				t.Errorf("%s: %s: the run case %s has no expected output", r.section, r.rule, u.file)
			}
		}
		for _, name := range r.fails {
			named[name] = true
			if _, ok := readCase(filepath.Join("fail", name, "main.cb")); ok {
				// A case of several packages is a directory.
				expected, ok := readCase(filepath.Join("fail", name, "expect.err"))
				if !ok || !errorHeader.MatchString(expected) {
					t.Errorf("%s: %s: the must-fail case %s has no expected diagnostic", r.section, r.rule, name)
				}
				continue
			}
			if _, ok := readCase(filepath.Join("fail", name+".cb")); !ok {
				t.Errorf("%s: %s: no must-fail case %s", r.section, r.rule, name)
				continue
			}
			expected, ok := readCase(filepath.Join("fail", name+".err"))
			if !ok || !errorHeader.MatchString(expected) {
				t.Errorf("%s: %s: the must-fail case %s has no expected diagnostic", r.section, r.rule, name)
			}
		}
	}
	// The rule on operations names nineteen things, and the rule on bodies ten; two
	// more say how a body is followed: once, and with no zero value taken for granted.
	if counts[operations] != 19 {
		t.Errorf("%s: %d rules, want 19", operations, counts[operations])
	}
	if counts[bodies] != 12 {
		t.Errorf("%s: %d rules, want 12", bodies, counts[bodies])
	}
	entries, err := os.ReadDir("fail")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		name := strings.TrimSuffix(e.Name(), ".cb")
		if !strings.HasPrefix(e.Name(), "generic_") || name == e.Name() || name == "generic_type_declared_in_block" {
			continue
		}
		if !named[name] {
			t.Errorf("the case %s of generic bodies belongs to no rule", name)
		}
	}
}
