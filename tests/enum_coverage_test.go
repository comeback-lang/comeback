package tests

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// The bullets of the section Enums of the specification, as the table names them.
const (
	enumSpelling   = "Spelling"
	enumNames      = "Names"
	enumClosed     = "The set is closed"
	enumConversion = "Conversion"
	enumOperators  = "Operators"
	enumSwitch     = "switch"
	enumUnsafe     = "Unsafe code"
	enumAtomics    = "Atomics"
	enumGenerics   = "Generics"
	enumBoundary   = "The C boundary"
	enumZero       = "Zero value"
	enumPrinting   = "Printing"
	enumOpen       = "What stays open"
	enumModules    = "Adding a member across modules"
	enumExit       = "The exit test"
)

// enumRules is the exit test of step 6a made mechanical: every bullet of the section
// Enums, each with the programs that run by it and the programs the compiler must
// reject. Where the plan of the step decided what the section leaves to the builder,
// the rule names the decision.
var enumRules = []rule{
	{
		section: enumSpelling,
		rule:    "`type T enum U { ... }`, where `enum` is a word only there; `U` is an integer type and `int` when it is left out (decision 5: a type of package `c`, a defined integer type and `uintptr` count)",
		runs:    []use{{"enum_declarations", "type Level enum uint8 {"}, {"enum_declarations", "type State enum {"}, {"enum_declarations", "type Code enum c.int {"}, {"enum_declarations", "type Step enum Meters {"}, {"enum_declarations", "type Kind enum { Plain; Fancy }"}, {"enum_as_name", "type T enum"}, {"enum_as_name", "enum := []int{1, 2}"}},
		fails:   []string{"enum_of_float", "enum_of_string", "enum_of_enum", "enum_of_itself", "enum_of_each_other", "enum_of_other_name_of_itself", "enum_of_type_that_is_no_name", "enum_unclosed", "enum_member_without_name", "enum_member_named_by_keyword", "enum_members_end_in_commas", "enum_member_defined_with_colon", "enum_two_members_on_a_line"},
	},
	{
		section: enumSpelling,
		rule:    "A member is given a value as a constant is, also with `iota`, the number of its line; a line may declare several names, each with a value (decision 2)",
		runs:    []use{{"enum_declarations", "Low = iota + 1"}, {"enum_declarations", "Neg = iota - 1"}, {"enum_declarations", "North, South = 10, 20"}, {"enum_declarations", "Huge  = 0xFFFFFFFFFFFFFFFF"}, {"enum_counts_on", "First = iota + 1"}, {"enum_counts_on", "Sixth = iota * 2"}},
		fails:   []string{"enum_member_not_constant", "enum_member_of_wrong_type", "enum_member_out_of_range", "enum_members_and_values_differ_in_count", "enum_members_joined_by_commas"},
	},
	{
		section: enumSpelling,
		rule:    "A member that is given no value has the value of the member above it plus one, and the first has 0 (decision 3 of the plan; ruling of 2026-12-15, which replaced the repetition of the line above)",
		runs:    []use{{"enum_declarations", "println(int(Idle), int(Running), int(Stopped))"}, {"enum_zero_value", "println(s == Idle, m == Middle, c.state == Idle, a[2] == Idle, list[1] == Idle, global == Idle)"}, {"enum_counts_on", "Low = 1"}, {"enum_counts_on", "println(int(Low), int(Middle), int(High))"}, {"enum_counts_on", "Least = -128"}, {"enum_counts_on", "KB = 1 << 10"}, {"enum_counts_on", "North, South = 10, 20"}, {"enum_counts_on", "Almost = 18446744073709551614"}},
		fails:   []string{"enum_counts_on_to_taken_value", "enum_counts_past_its_type", "enum_counts_on_from_mistake", "enum_member_counts_on_from_itself", "enum_used_in_its_own_member", "enum_needed_by_type_declared_above", "enum_constant_beside_member_in_its_own_enum", "enum_operator_inside_its_own_enum"},
	},
	{
		section: enumSpelling,
		rule:    "A line named `_` leaves its value out and declares no member; the line below counts on from it, and no member is given the value it leaves out (ruling of 2026-12-15)",
		runs:    []use{{"enum_blank_line", "_ = iota"}, {"enum_blank_line", "_ = 10"}, {"enum_blank_line", "println(uint8(First), uint8(Third), uint8(Eleventh))"}, {"enum_blank_line", "r := Reading{level: High}"}, {"enum_blank_line", "if l := Level(n); l != none {"}},
		fails:   []string{"enum_of_blank_lines_only", "enum_value_left_out_by_blank", "enum_blank_line_with_mistake", "enum_member_given_value_left_out"},
	},
	{
		section: enumSpelling,
		rule:    "The members are constants of type `T`; a type written in a member is an error with a fix that removes it (decision 2)",
		runs:    []use{{"enum_declarations", "var o Other = Running"}, {"enum_operators", "s, t := Running, Stopped"}},
		fails:   []string{"enum_member_with_type"},
	},
	{
		section: enumSpelling,
		rule:    "Two members of one block may not have the same value; the fix declares the second name outside the block",
		runs:    []use{{"enum_declarations", "const Default = Idle"}, {"enum_switch", "case Default:"}},
		fails:   []string{"enum_two_members_with_one_value", "enum_member_named_after_another", "enum_counts_on_to_taken_value", "enum_same_value_at_top_of_type"},
	},
	{
		section: enumSpelling,
		rule:    "An enum with no member is an error (decision 4), and so is a defined type over a closed enum, where an alias is the enum itself (decision 6)",
		runs:    []use{{"enum_declarations", "type Other = State"}},
		fails:   []string{"enum_without_members", "enum_type_defined_over_enum"},
	},
	{
		section: enumNames,
		rule:    "Members are declared in the scope of the type: the package, or the block of a function (decision 7); a name already declared there is the error of every name declared twice",
		runs:    []use{{"enum_declarations", "type Phase enum {"}, {"enum_declarations", "println(int(Start), int(End))"}, {"enum_named_before_declared", "First = int(Last) + 1"}, {"enum_named_before_declared", "type Table [int(B) + 1]int"}},
		fails:   []string{"enum_member_declared_twice", "enum_member_written_after_type"},
	},
	{
		section: enumNames,
		rule:    "Members are exported by capitalization: `wire.Query` from another package; a member that is not exported cannot be named outside its package",
		runs:    []use{{"enum_in_packages", "case wire.Query, wire.Parse:"}, {"enum_in_packages", "q := wire.Opcode('Q')"}, {"enum_in_packages", "println(op.Name(), wire.Reserved(op), kind(op))"}},
		fails:   []string{"enum_switch_with_member_not_exported"},
	},
	{
		section: enumClosed,
		rule:    "A constant of type `T` declared outside the block must have the value of a member",
		runs:    []use{{"enum_declarations", "const Second State = 1"}, {"enum_declarations", "const Loud = High"}, {"enum_in_packages", "println(q == wire.First, x == wire.Terminate, uint8(x), q < x)"}},
		fails:   []string{"closed_enum", "enum_with_a_word_in_front", "enum_constant_that_is_no_member"},
	},
	{
		section: enumClosed,
		rule:    "An untyped constant is assignable to `T`, and compares with a `T`, only when its value is a member; the error lists the members and is the same one everywhere (decision 10)",
		runs:    []use{{"enum_operators", "println(s == 1, 2 == t, s != 0, s < 2)"}, {"enum_operators", "var u State = 2"}, {"enum_operators", "println(u == Stopped, later(1, 0) == Running)"}, {"enum_switch", "case 1:"}},
		fails:   []string{"enum_constant_that_is_no_member", "enum_constant_of_wrong_kind", "enum_case_that_is_no_member", "enum_atomic_constant_that_is_no_member", "closed_enum"},
	},
	{
		section: enumClosed,
		rule:    "A constant with no type is never taken as a member through a union: the program names the member, and beside an integer type the constant is the integer (ruling of 2026-12-15)",
		runs:    []use{{"enum_in_union", "var e Event = Running"}, {"enum_in_union", "var r Reading = 1"}, {"enum_in_union", "println(r == 1, r == Running)"}, {"enum_in_union", "e = Event(Opcode('Q'))"}, {"map_literal_keys_of_union", "events := map[Event]int{Running: 10, Sync: 20, Idle: 30, Nop: 40}"}, {"map_literal_keys_of_union", "println(which(1))"}},
		fails:   []string{"enum_constant_through_union", "enum_constant_through_union_deeper", "enum_constant_through_union_not_exported", "map_literal_duplicate_key_in_union"},
	},
	{
		section: enumClosed,
		rule:    "A value of another type is no value of `T`: an integer, and a member of another enum, are refused where a `T` is wanted, and a `T` where an integer is wanted",
		runs:    []use{{"enum_conversions", "total += int(s)"}, {"enum_operators", "println(Idle < Running, Running < Stopped, High > Low)"}},
		fails:   []string{"enum_given_integer", "enum_where_integer_is_expected", "enum_member_of_another_enum", "enum_compared_with_other_type"},
	},
	{
		section: enumConversion,
		rule:    "`T(x)` with a constant `x` is checked at compile time; a value that is no member is an error that lists the members",
		runs:    []use{{"enum_conversions", "a := State(2)"}, {"enum_conversions", "var b Opcode = Opcode('P')"}, {"enum_conversions", "println(a == Stopped, b == Parse, State(Idle) == Idle)"}},
		fails:   []string{"enum_conversion_of_constant_that_is_no_member"},
	},
	{
		section: enumConversion,
		rule:    "`T(x)` with a value known only at run time yields `T?`, none when the value is no member, and is handled with `or` or a test for presence; `x` is an integer or a value of another closed enum",
		runs:    []use{{"enum_conversions", "s := State(n) or { return \"none\" }"}, {"enum_conversions", "if op := Opcode(b) {"}, {"enum_conversions", "println(Sign(run) == Pos, Sign(stop) == none, Big(run) == Small)"}, {"enum_conversions", "same := State(run)"}, {"enum_wire_protocol", "op := Opcode(b) or {"}, {"enum_in_packages", "x := wire.Opcode(b) or { wire.Query }"}},
		fails:   []string{"enum_conversion_unhandled"},
	},
	{
		section:  enumConversion,
		rule:     "The test is on the value as it stands, before any narrowing: `Opcode(0x151)` is none though its low byte is `'Q'`, and a number below zero is no member of an enum that has no sign (decision 9)",
		runs:     []use{{"enum_conversions", "println(low == 'Q', Opcode(wide) == none, Opcode(low) == Query)"}, {"enum_conversions", "println(Big(minus) == none, State(minus) == none, Sign(minus) == Neg)"}, {"enum_conversions", "println(Big(most) == Huge, State(most) == none, Sign(most) == none)"}, {"enum_conversions", "println(Sign(i8) == Neg, Sign(u8) == none, Big(i8) == none, Big(u8) == none)"}, {"enum_wire_protocol", "if op := Opcode(wide) {"}},
		onlyRuns: "the rule is about a value known only when the program runs; the same mistake with a constant is the rule above",
	},
	{
		section: enumConversion,
		rule:    "A float is an error either way, and so is a string and every other type that is no integer (decision 9)",
		runs:    []use{{"enum_conversions", "println(float64(int(stop)) / 4)"}, {"enum_conversions", "return string(rune(uint8(op)))"}},
		fails:   []string{"enum_converted_from_float", "enum_converted_to_float", "enum_converted_with_string", "enum_converted_with_other_types"},
	},
	{
		section:  enumConversion,
		rule:     "`U(v)`, and a conversion of `v` to any other integer type, is always allowed and yields the member's value",
		runs:     []use{{"enum_conversions", "println(int(stop), uint8(run), int64(neg), int8(neg), uint16(Sync), uint64(Huge))"}, {"enum_declarations", "const Count = int(Stopped) + 1"}, {"enum_declarations", "println(c.int(Ok), c.int(Fail))"}},
		onlyRuns: "the conversion is defined for every member and every integer type; a constant member that the target cannot hold is the error of every constant conversion",
	},
	{
		section: enumOperators,
		rule:    "`==`, `!=`, `<`, `<=`, `>` and `>=` compare by value",
		runs:    []use{{"enum_operators", "println(s == Running, s != t, s < t, s <= s, t > s, t >= t)"}, {"enum_operators", "println(min(s, t) == Running, max(s, t) == Stopped, later(s, t) == Stopped)"}, {"enum_named_before_declared", "println(Half == Less, Half > Less, Half != 9223372036854775807, uint64(Highest))"}, {"enum_named_before_declared", "const Lowest = min(Odd, Even)"}},
		fails:   []string{"enum_compared_with_other_type"},
	},
	{
		section: enumOperators,
		rule:    "Arithmetic operators, Go's bitwise operators among them, and `++` and `--` are errors; the fix converts to the underlying type and back with `T(...)`, which yields `T?`",
		runs:    []use{{"enum_conversions", "s = State(int(s)+1) or { Idle }"}},
		fails:   []string{"enum_arithmetic", "enum_increment", "enum_compound_assignment", "enum_unary_operator", "enum_bitwise_operator", "enum_shifted", "enum_operator_beside_number"},
	},
	{
		section:  enumOperators,
		rule:     "A closed enum is comparable, may be the key of a map, and is a copy type",
		runs:     []use{{"enum_operators", "count := map[State]int{Idle: 1}"}, {"enum_operators", "where := map[Reading]string{a: \"first\"}"}, {"enum_operators", "println(a == b, a != Reading{Running, Low})"}, {"enum_operators", "println(s == Running, v == Idle)"}, {"enum_methods", "m[Idle] = 1"}, {"enum_methods", "println(x == y, x == z)"}, {"enum_wire_protocol", "seen  map[State]int"}},
		onlyRuns: "the rule grants what every comparable copy type has, and refuses nothing",
	},
	{
		section: enumOperators,
		rule:    "It is no integer anywhere an integer is asked for: an index, a shift count, a length, the count of a loop; the fix writes the conversion (decision 8)",
		runs:    []use{{"enum_declarations", "names[int(Stopped)] = \"stopped\""}, {"enum_declarations", "var names [Count]string"}},
		fails:   []string{"enum_as_index", "enum_as_shift_count", "enum_as_length", "enum_as_range_count", "enum_where_integer_is_expected"},
	},
	{
		section: enumSwitch,
		rule:    "A `switch` on a value of type `T` names every member in its cases or carries a `default`; the message lists the missing members, and its fix adds a case for each",
		runs:    []use{{"enum_switch", "case Idle, Stopped:"}, {"enum_switch", "default:"}, {"enum_switch", "fallthrough"}, {"enum_switch", "switch s := list[0]; s {"}, {"enum_wire_protocol", "case Query, Parse:"}},
		fails:   []string{"enum_switch_without_every_member", "enum_switch_that_ends_function_without_every_member", "enum_switch_names_member_twice", "enum_switch_with_flawed_case"},
	},
	{
		section: enumSwitch,
		rule:    "A constant declared outside the block and an untyped constant cover the member whose value they have (decision 11)",
		runs:    []use{{"enum_switch", "case Default:"}, {"enum_switch", "case 1:"}},
		fails:   []string{"enum_switch_names_member_twice", "enum_case_that_is_no_member"},
	},
	{
		section: enumSwitch,
		rule:    "A case that is not a constant makes a `default` required; a switch with no tag is not checked, and a switch on a `T?` is not checked in this step",
		runs:    []use{{"enum_switch", "case other:"}, {"enum_switch", "case s == Idle:"}, {"enum_switch", "func maybe(s State?) string {"}},
		fails:   []string{"enum_switch_with_case_that_is_no_constant"},
	},
	{
		section: enumSwitch,
		rule:    "A switch that names every member ends the function when every case does, so a function may end in one (decision 11)",
		runs:    []use{{"enum_switch", "func name(s State) string {"}, {"enum_methods", "func (s State) Next() State {"}, {"enum_conversions", "func state(n int) string {"}},
		fails:   []string{"enum_switch_that_ends_function_without_every_member"},
	},
	{
		section: enumSwitch,
		rule:    "Adding a member breaks every switch that lacks a default, which is the point",
		runs:    []use{{"enum_wire_protocol", "func (c inout Conn) dispatch(op Opcode) {"}},
		fails:   []string{"enum_switch_after_member_is_added"},
	},
	{
		section:  enumUnsafe,
		rule:     "A value of `T` that is no member can be made only in `unsafe`; a `switch` on `T` with no `default` ends in a trap for such a value, a fatal error that runs no deferred call, and a switch with a `default` runs it (decision 12)",
		runs:     []use{{"enum_switch_trap", "*unsafe.Ptr[int](unsafe.Addr(&s)) = 7"}, {"enum_switch_trap", "println(withDefault(s))"}, {"enum_switch_trap_unsigned", "defer println(\"deferred calls do not run: the error is fatal\")"}},
		onlyRuns: "the rule is about a program that runs; what safe code may not do to make such a value is under The set is closed, Conversion and Operators",
	},
	{
		section: enumAtomics,
		rule:    "`unsafe.AtomicLoad`, `unsafe.AtomicStore`, `unsafe.AtomicSwap` and `unsafe.AtomicCompareAndSwap` accept an `unsafe.Ptr[T]` whose `T` is a closed enum; `unsafe.AtomicAdd`, `unsafe.AtomicAnd` and `unsafe.AtomicOr` are errors on it (decision 16)",
		runs:    []use{{"enum_atomics", "return unsafe.AtomicLoad(p)"}, {"enum_atomics", "unsafe.AtomicStore(p, s)"}, {"enum_atomics", "return unsafe.AtomicSwap(p, s)"}, {"enum_atomics", "return unsafe.AtomicCompareAndSwap(p, from, to)"}},
		fails:   []string{"enum_atomic_arithmetic", "enum_atomic_constant_that_is_no_member"},
	},
	{
		section:   enumGenerics,
		rule:      "A closed enum satisfies no `~U` term; it satisfies `comparable`, `copyable` and `any`",
		onlyFails: "there are no generics before milestone 8, whose plan has the point as a case to write; `any` is held by the run case of methods, under Printing",
		onlyRuns:  "there are no generics before milestone 8 (decision 17)",
	},
	{
		section: enumBoundary,
		rule:    "A closed enum may not appear in an `extern` signature, by value or inside a type the signature names; the program converts where the value crosses (decision 15)",
		runs:    []use{{"enum_declarations", "type Code enum c.int {"}, {"enum_declarations", "println(c.int(Ok), c.int(Fail))"}},
		fails:   []string{"enum_in_extern"},
	},
	{
		section:  enumZero,
		rule:     "The zero value is the member whose value is 0, when there is one",
		runs:     []use{{"enum_zero_value", "var s State"}, {"enum_zero_value", "var m Shifted"}, {"enum_zero_value", "list := make([]State, 2)"}, {"enum_zero_value", "var global State"}},
		onlyRuns: "the rule grants a zero value; the type without one is the next rule",
	},
	{
		section: enumZero,
		rule:    "Otherwise `T` has no zero value and must be initialized before use, and so must a struct or an array that holds a `T`; a `T?` always has one, none (decision 13)",
		runs:    []use{{"enum_zero_value", "var first Opcode = Query"}, {"enum_zero_value", "var op Opcode"}, {"enum_zero_value", "msg := Message{op: Parse, size: 4}"}, {"enum_zero_value", "room := make([]Opcode, 0, 4)"}, {"enum_zero_value", "var maybe Opcode?"}, {"enum_zero_value", "var slot Slot"}},
		fails:   []string{"enum_without_zero_value", "enum_without_zero_value_used_before_assigned"},
	},
	{
		section: enumPrinting,
		rule:    "No method is added to the method set of `T`, which may have methods like any defined type and may be held in an interface value and listed in a union; `print` and `println` refuse a closed enum until `fmt` writes its name (decision 14)",
		runs:    []use{{"enum_methods", "func (l Level) String() string {"}, {"enum_methods", "func (s inout State) Advance() {"}, {"enum_methods", "var n Namer = s"}, {"enum_methods", "var x any = Idle"}, {"enum_methods", "State | Level | string"}, {"enum_wire_protocol", "println(c.read([]byte(\"QSPPSX\")), c.state.String())"}},
		fails:   []string{"enum_printed"},
	},
	{
		section: enumOpen,
		rule:    "Go's form, a defined integer type with a `const` block, stays open and keeps its meaning; there is no `range` over the members in this version",
		runs:    []use{{"enum_beside_open_form", "both := Read | Write"}, {"enum_beside_open_form", "from := Perm(n)"}, {"enum_beside_open_form", "for p := range Exec {"}, {"enum_as_name", "var t T = 3"}, {"constants", "Sunday Weekday = iota"}},
		fails:   []string{"enum_as_range_count"},
	},
	{
		section: enumModules,
		rule:    "A type meant to grow lists a member that is not exported, which no switch outside the package can name, so every such switch carries a `default`; the message says which members cannot be named and why, and the fix adds the `default` (decision 11)",
		runs:    []use{{"enum_in_packages", "return \"something the package keeps to itself\""}, {"enum_in_packages", "println(op.Name(), wire.Reserved(op), kind(op))"}},
		fails:   []string{"enum_switch_with_member_not_exported"},
	},
	{
		section: enumExit,
		rule:    "The exit program: bytes become `Opcode?` at run time, a switch that names every member dispatches them, and a state machine keeps its `State` in a struct and as the key of a map",
		runs:    []use{{"enum_wire_protocol", "op := Opcode(b) or {"}, {"enum_wire_protocol", "func (c inout Conn) dispatch(op Opcode) {"}, {"enum_wire_protocol", "state State"}, {"enum_wire_protocol", "c.seen[s] = (c.seen[s] or { 0 }) + 1"}},
		fails:   []string{"enum_switch_after_member_is_added"},
	},
}

// enumNamed returns the must-fail cases that the table of step 6a names. The tables of
// the earlier milestones leave them to it: a closed enum in an `extern` signature has a
// code of the family of `extern` and is about this step.
func enumNamed() map[string]bool {
	named := map[string]bool{}
	for _, r := range enumRules {
		for _, name := range r.fails {
			named[name] = true
		}
	}
	return named
}

// TestEveryRuleOfEnumsHasItsCases holds the table to the tree: every bullet of the
// section Enums has a program that runs by it and one that must fail, or says why not;
// every must-fail case of the family E12xx belongs to a rule; and so does every case
// named for an enum, whichever code it reports first.
func TestEveryRuleOfEnumsHasItsCases(t *testing.T) {
	named, counts := checkRules(t, enumRules)
	for _, section := range []string{enumSpelling, enumNames, enumClosed, enumConversion, enumOperators, enumSwitch, enumUnsafe, enumAtomics, enumGenerics, enumBoundary, enumZero, enumPrinting, enumOpen, enumModules, enumExit} {
		if counts[section] == 0 {
			t.Errorf("%s: the table has no rule of this bullet of the section Enums", section)
		}
	}
	paths, err := filepath.Glob("fail/*.err")
	if err != nil {
		t.Fatal(err)
	}
	nested, err := filepath.Glob("fail/*/expect.err")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range append(paths, nested...) {
		name := strings.TrimSuffix(filepath.Base(path), ".err")
		if filepath.Base(path) == "expect.err" {
			name = filepath.Base(filepath.Dir(path))
		}
		expected, _ := readCase(path)
		m := errorHeader.FindStringSubmatch(expected)
		family := m != nil && m[1] >= "E1200" && m[1] < "E1300"
		if (family || strings.HasPrefix(name, "enum_")) && !named[name] && !genericNamed()[name] {
			code := "no code"
			if m != nil {
				code = m[1]
			}
			t.Errorf("the must-fail case %s (%s) belongs to no rule of the table of step 6a", name, code)
		}
	}
}

// TestTheEnumExitProgramKeepsItsShape holds the exit program of step 6a to the shape
// its plan asks for, so that a later rewrite cannot turn it into a program that no
// longer tests a closed enum: no switch on an enum in it has a `default`, so each one
// breaks when a member is added, and nothing in it is `unsafe`.
func TestTheEnumExitProgramKeepsItsShape(t *testing.T) {
	text, ok := readCase("run/enum_wire_protocol.cb")
	if !ok {
		t.Fatal("no exit program run/enum_wire_protocol.cb")
	}
	for _, word := range []string{"unsafe", "default:"} {
		if strings.Contains(text, word) {
			t.Errorf("run/enum_wire_protocol.cb holds %q: its switches name every member, and it needs no block", word)
		}
	}
	if n := strings.Count(text, "\tswitch "); n < 3 {
		t.Errorf("run/enum_wire_protocol.cb has %d switches, want at least 3", n)
	}
}

// TestAddingAMemberBreaksEverySwitch is the second point of the exit of step 6a: a copy
// of the exit program with one more member fails at each switch on the enum, with the
// message that lists the member, and compiles again when the cases are added. A switch
// that can reach its end gets the case from the fix the compiler offers. A switch whose
// every case returns gets none, since no case that a tool could write would return what
// the function has to: the message says which member is missing, and the case is
// written here by hand, as a programmer would.
func TestAddingAMemberBreaksEverySwitch(t *testing.T) {
	whole(t)
	if os.Getenv("CB_GOLDEN") == "" {
		t.Skip("golden suite is off; run `just golden`")
	}
	run := runner(os.Getenv("CB_BIN"))
	data, err := os.ReadFile("run/enum_wire_protocol.cb")
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile("run/enum_wire_protocol.out")
	if err != nil {
		t.Fatal(err)
	}
	last := "\tTerminate = 'X'\n"
	if strings.Count(string(data), last) != 1 {
		t.Fatalf("the exit program no longer holds the member %q", last)
	}
	grown := strings.Replace(string(data), last, last+"\tFlush     = 'H'\n", 1)
	dir := t.TempDir()
	path := filepath.Join(dir, "grown.cb")
	if err := os.WriteFile(path, []byte(grown), 0o644); err != nil {
		t.Fatal(err)
	}
	diags, exit := jsonDiagnostics(t, run, path, filepath.Join(dir, "grown"))
	switches := strings.Count(grown, "\tswitch op {\n")
	if exit != 1 || len(diags) != switches || switches < 2 {
		t.Fatalf("the program with one more member: exit code %d and %d diagnostics for %d switches on the enum", exit, len(diags), switches)
	}
	// The fixes are applied from the end of the file to its start, so that no offset
	// moves before it is used.
	type edit struct {
		at   int
		text string
	}
	edits := []edit{}
	for _, d := range diags {
		if d.Code != "E1204" || d.Message != "this `switch` does not name every member of `Opcode`" {
			t.Errorf("the diagnostic %s: %s", d.Code, d.Message)
			continue
		}
		if len(d.Fixes) == 1 {
			if d.Fixes[0].Replacement != "\tcase Flush:\n" || d.Fixes[0].Start.Offset != d.Fixes[0].End.Offset {
				t.Errorf("the fix of the switch at line %d is %q", d.Primary.Start.Line, d.Fixes[0].Replacement)
			}
			edits = append(edits, edit{d.Fixes[0].Start.Offset, d.Fixes[0].Replacement})
			continue
		}
		// The case is written before the brace that closes the switch.
		end := strings.Index(grown[d.Primary.Start.Offset:], "\n\t}\n")
		if end < 0 {
			t.Fatalf("the switch at line %d does not close", d.Primary.Start.Line)
		}
		edits = append(edits, edit{d.Primary.Start.Offset + end + 1, "\tcase Flush:\n\t\treturn \"flush\"\n"})
	}
	if len(edits) != switches {
		t.Fatalf("%d of the %d switches were dealt with", len(edits), switches)
	}
	offered := 0
	for _, e := range edits {
		if e.text == "\tcase Flush:\n" {
			offered++
		}
	}
	if offered == 0 {
		t.Errorf("no switch of the exit program got its case from a fix of the compiler")
	}
	sort.Slice(edits, func(i int, j int) bool { return edits[i].at > edits[j].at })
	fixed := grown
	for _, e := range edits {
		fixed = fixed[:e.at] + e.text + fixed[e.at:]
	}
	again := filepath.Join(dir, "fixed.cb")
	if err := os.WriteFile(again, []byte(fixed), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := run([]string{"run", again})
	if err != nil {
		t.Fatal(err)
	}
	if res.Exit != 0 || res.Stderr != "" || res.Stdout != string(want) {
		t.Errorf("the program with the cases added: exit code %d\nstdout:\n%s\nstderr:\n%s\nthe program:\n%s", res.Exit, res.Stdout, res.Stderr, fixed)
	}
}
