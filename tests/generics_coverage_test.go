package tests

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const (
	operations = "Generics: operations on a value of a type parameter"
	bodies     = "Generics: what ownership means in a body over a type parameter"
	reading    = "Generics: how a generic body is read"
)

// A bodyRule is one rule on the body of a function with type parameters, with the uses
// that the compiler accepts and the programs it must reject.
//
// Until instances are made, the declaration of a generic function is itself refused as
// not supported yet, so a body that is accepted cannot run: an accepted use is a line of
// a must-fail case whose expected output holds no other error than that one. When
// instances exist these become run cases.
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
		accepts: []use{{"generic_body_operators", "return U(a) + U(float64(a))"}, {"generic_body_operators", "return n + int(a)"}},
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
		later:   "a value used after it was moved is found by the ownership pass, which reads generic bodies in the stage on ownership",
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
		later:   "a variable read before it has a value is found by the ownership pass, which reads generic bodies in the stage on ownership",
	},
	{
		section: bodies, rule: "`y := x` with `y` never used is an error",
		accepts: []use{{"generic_body_ownership", "y := x\n\treturn y"}},
		fails:   []string{"generic_unused_variable_of_type_parameter"},
	},
	{
		section: bodies, rule: "A variable that a function literal captured is not assigned afterwards",
		later: "the rule is the ownership pass's, which reads generic bodies in the stage on ownership",
	},
	{
		section: bodies, rule: "A borrow of a `T` is not stored in an interface value, and a `T` is passed to a parameter of type `any`",
		accepts: []use{{"generic_body_ownership", "show(x)"}},
		fails:   []string{"generic_borrow_stored_in_interface"},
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
		section: reading, rule: "A type with a cleanup method of another package is not made or taken apart through a type parameter",
		fails:     []string{"generic_cleanup_type_of_another_package"},
		onlyFails: "what is accepted is the rule on such types, which has its cases",
	},
	{
		section: reading, rule: "A value of a type parameter is not asked whether it is there, and takes no step into another type",
		accepts: []use{{"generic_body_ownership", "return none"}, {"generic_body_ownership", "var held T? = x"}},
		fails:   []string{"generic_step_into_type_parameter"},
	},
	{
		section: reading, rule: "A switch on a type parameter that may stand for a closed enum has a `default`",
		accepts: []use{{"generic_body_operators", "switch a {\n\tcase b:\n\t\treturn 1\n\tdefault:"}, {"generic_body_operators", "switch n {\n\tcase m:"}},
		fails:   []string{"generic_switch_needs_default"},
	},
	{
		section: reading, rule: "`*T` and `! E` between the brackets of a type argument are read as types",
		fails: []string{"type_argument_read_as_operation"},
		later: "a use that is accepted needs an instance, which the stage on instances makes",
	},
}

var anyError = regexp.MustCompile(`(?m)^error\[(E\d{4})\]`)

// TestEveryRuleOnGenericBodiesHasItsCases checks the table above: each rule has what it
// accepts and what it refuses, or says why not; each accepted use stands in a case whose
// only errors are the declarations that are not supported yet; and each must-fail case
// of generic bodies belongs to a rule.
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
			text, ok := readCase(filepath.Join("fail", u.file+".cb"))
			if !ok {
				t.Errorf("%s: %s: no case %s", r.section, r.rule, u.file)
				continue
			}
			if !strings.Contains(text, u.text) {
				t.Errorf("%s: %s: the case %s no longer holds %q", r.section, r.rule, u.file, u.text)
			}
			expected, ok := readCase(filepath.Join("fail", u.file+".err"))
			if !ok {
				t.Errorf("%s: %s: the case %s has no expected output", r.section, r.rule, u.file)
				continue
			}
			for _, m := range anyError.FindAllStringSubmatch(expected, -1) {
				if m[1] != "E0199" {
					t.Errorf("%s: %s: the case %s is refused with %s, so its body is not accepted", r.section, r.rule, u.file, m[1])
					break
				}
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
	// The rule on operations names nineteen things, and the rule on bodies ten.
	if counts[operations] != 19 {
		t.Errorf("%s: %d rules, want 19", operations, counts[operations])
	}
	if counts[bodies] != 10 {
		t.Errorf("%s: %d rules, want 10", bodies, counts[bodies])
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
