package tests

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// held is a place in a run case that is a directory: a file of it, and text the file
// holds, which is the form the rule is about.
type held struct {
	dir  string
	file string
	text string
}

// packageRule is one decision on packages and imports, with the programs that run by
// it and the programs the compiler must reject.
type packageRule struct {
	rule      string
	runs      []held
	fails     []string
	onlyRuns  string
	onlyFails string
}

// packageRules is the exit test of step 5b made mechanical: every decision on packages,
// imports and the program as a whole, each with its cases. The must-fail cases are
// named as they are under tests/fail, a directory or a file.
var packageRules = []packageRule{
	{
		rule:  "A program has a `cb.mod` with two lines, `module` and `cb`; the path of a package is the module path and its directory",
		runs:  []held{{"two_packages", "cb.mod", "module example.com/app"}, {"inventory", "cmd/main.cb", "\"example.com/inventory/items\""}},
		fails: []string{"import_without_module", "mod_file_names_module_twice", "mod_file_with_go_line", "mod_file_with_later_version", "mod_file_with_module_line_of_two_paths", "mod_file_with_module_path_that_is_none", "mod_file_without_module_line", "mod_file_without_version_line", "mod_file_with_standard_library_path", "mod_file_with_unknown_line", "mod_file_with_version_that_is_none"},
	},
	{
		rule:  "A package is every file of one directory, and all of them have one package clause",
		runs:  []held{{"package_in_several_files", "words.cb", "package main"}, {"imports_belong_to_the_file", "lib/second.cb", "package lib"}, {"tests_and_hidden_files_left_out", "main.cb", "package main"}},
		fails: []string{"package_clause_differs", "directory_without_sources", "files_of_two_directories", "name_declared_in_two_files", "main_declared_in_two_files", "method_declared_in_two_files", "name_declared_in_file_not_named", "name_declared_in_test_file", "name_declared_in_hidden_file"},
	},
	{
		rule:  "An import names a package by its whole path, and the package must exist",
		runs:  []held{{"internal_package", "db/db.cb", "\"example.com/app/internal/wire\""}, {"package_path_with_dot", "main.cb", "\"example.com/app/shapes.v2\""}},
		fails: []string{"import_of_directory_without_sources", "import_of_package_far_from_any", "import_of_package_that_does_not_exist", "import_without_module_path", "import_path_empty", "import_path_from_root_of_disk", "import_path_relative", "import_path_relative_without_module", "import_path_with_empty_element", "import_path_with_space", "import_of_other_module", "import_of_directory_with_one_package_below"},
	},
	{
		rule:  "The forms of an import: plain, grouped, with a name of its own, and blank for the initialization alone; an import is known by the name in the package clause",
		runs:  []held{{"named_and_blank_imports", "main.cb", "geo \"example.com/app/geo/shapes\""}, {"named_and_blank_imports", "main.cb", "_ \"example.com/app/register\""}, {"package_path_with_dot", "main.cb", "v2.New()"}, {"inventory", "cmd/main.cb", "_ \"example.com/inventory/tools\""}},
		fails: []string{"two_imports_known_by_one_name", "package_imported_twice", "import_named_like_name_of_package", "import_named_like_name_in_other_file", "name_of_import_misspelled", "three_imports_known_by_one_name", "import_known_as_init", "import_hides_predeclared_type", "package_named_blank", "package_named_otherwise_than_its_directory", "package_known_by_other_name_in_file"},
	},
	{
		rule:      "Import paths that differ only by upper and lower case, or by the Unicode form of a letter, are an error, and so is a path that differs from the module path only by them",
		fails:     []string{"import_paths_differ_only_by_case", "import_path_differs_from_module_path_only_by_case", "import_path_case_differs_from_module_and_directory", "import_paths_differ_only_in_form", "import_path_differs_from_module_path_in_case_and_form"},
		onlyFails: "the rule refuses a program; the paths of every run case are written one way",
	},
	{
		rule:      "An import path is written as its directories are named, code point for code point, on every system",
		fails:     []string{"import_path_spelled_unlike_directory", "import_path_spelled_unlike_directory_above", "import_path_case_names_directory_with_package_below", "import_path_case_differs_from_linked_directory", "import_path_written_in_other_form_than_directory", "import_path_differs_from_directory_in_case_and_form"},
		onlyFails: "the rule refuses a program; the paths of every run case are written as their directories are named",
	},
	{
		rule:  "Outside the package that declares it, a type with a cleanup method is not made from a constant, by an operator, by a literal or by `make`; it is still compared, with a constant too",
		runs:  []held{{"cleanup_type_of_other_package_compared", "main.cb", "if b == 3 {"}, {"cleanup_type_of_other_package_compared", "main.cb", "case 3:"}, {"cleanup_type_of_other_package_compared", "main.cb", "if n == \"ab\" && n < \"b\" {"}, {"cleanup_type_of_other_package_compared", "main.cb", "x := files.Std"}},
		fails: []string{"constant_given_cleanup_type_of_other_package", "constant_given_cleanup_type_of_other_package_in_every_form", "literal_of_cleanup_type_of_other_package", "make_of_cleanup_type_of_other_package", "constant_passed_as_cleanup_type_of_other_package", "constant_in_literal_of_cleanup_type_of_other_package", "arithmetic_on_cleanup_type_of_other_package", "sum_of_values_of_cleanup_type_of_other_package", "negation_of_cleanup_type_of_other_package", "increment_of_cleanup_type_of_other_package", "compound_assignment_to_cleanup_type_of_other_package", "shift_of_cleanup_type_of_other_package", "concatenation_of_cleanup_type_of_other_package", "part_of_string_cleanup_type_of_other_package", "range_over_cleanup_type_of_other_package", "map_entry_of_cleanup_type_of_other_package_incremented"},
	},
	{
		rule:  "A conversion from or to a type with a cleanup method is written only in the package that declares the type, also where a type parameter may stand for an optional of it, where the other type has a cleanup method of its own, and at any depth; two names of an optional of it convert into each other anywhere, for no value of it is made or taken apart",
		runs:  []held{{"conversion_of_cleanup_type_in_its_package", "files/files.cb", "return File(r)"}, {"conversion_of_cleanup_type_in_its_package", "files/files.cb", "return int(f)"}, {"optional_of_other_package_cleanup_type_under_two_names", "main.cb", "o2 := OC2(o)"}, {"optional_of_other_package_cleanup_type_under_two_names", "main.cb", "x := OC?(cc)"}, {"converted_to_the_one_type_of_a_parameter", "main.cb", "return files.Size(files.Closer(x))"}},
		fails: []string{"converted_to_a_cleanup_type_from_a_parameter", "conversion_to_cleanup_type_of_other_package", "conversion_from_cleanup_type_of_other_package", "optional_function_converted_into_cleanup_type_of_other_package", "optional_converted_into_cleanup_type_of_other_package", "conversion_of_constant_to_cleanup_type_of_other_package", "conversion_of_cleanup_type_of_other_package_to_type_of_this_one", "cleanup_type_of_other_package_passed_as_underlying_type", "unnamed_struct_passed_as_cleanup_type_of_other_package", "optional_in_type_parameter_set_converted_from_other_package", "cleanup_types_of_two_packages_converted"},
	},
	{
		rule:      "The dot import is not in the language",
		fails:     []string{"dot_import"},
		onlyFails: "the form is refused, with the qualified names as the way out",
	},
	{
		rule:  "Imports belong to the file, and an import that the file does not use is an error",
		runs:  []held{{"imports_belong_to_the_file", "lib/first.cb", "num.Twice(21)"}, {"imports_belong_to_the_file", "lib/second.cb", "num := \"a local name, not the package\""}, {"named_and_blank_imports", "main.cb", "shapes := pair{Unit: 7}"}},
		fails: []string{"import_not_used", "import_not_used_in_group", "import_not_used_in_second_file", "package_not_imported_by_this_file", "package_not_imported_by_file_without_imports", "package_used_as_value", "package_imported_for_initialization_only_is_used", "receiver_named_like_import", "key_of_struct_literal_is_name_of_other_package"},
	},
	{
		rule:  "A package named `main` is a program and cannot be imported; execution starts in the `main` of the package that is built",
		runs:  []held{{"inventory", "cmd/main.cb", "func main() {"}},
		fails: []string{"import_of_program", "program_without_main_imports_package_with_main", "program_of_two_files_without_main", "main_declared_in_file_not_named"},
	},
	{
		rule:  "A package cannot import itself, directly or through others",
		runs:  []held{{"initialization_across_packages", "a/a.cb", "\"example.com/app/z\""}},
		fails: []string{"import_cycle", "import_cycle_of_three", "package_imports_itself"},
	},
	{
		rule:  "A name is exported when it starts with an upper case letter: names of the package",
		runs:  []held{{"two_packages", "main.cb", "shapes.New(shapes.Unit)"}, {"two_packages", "shapes/shapes.cb", "func square(x int) int {"}, {"types_across_packages", "main.cb", "const twice = shapes.Sides * 2"}},
		fails: []string{"name_of_other_package_not_exported", "type_of_other_package_not_exported", "name_not_in_other_package", "name_not_in_other_package_nothing_similar", "name_in_other_package_differs_by_capital_letter", "variable_of_other_package_used_as_type"},
	},
	{
		rule:  "The export rule holds for fields: a keyed literal sets exported fields only, and a literal by position needs every field exported",
		runs:  []held{{"two_packages", "main.cb", "c := shapes.Circle{Radius: 3}"}, {"types_across_packages", "main.cb", "b := Big{Circle: shapes.New(2), Name: \"big\"}"}, {"inventory", "items/items.cb", "price int"}},
		fails: []string{"field_of_other_package_not_exported", "field_not_exported_reached_through_embedded_type", "literal_sets_field_that_is_not_exported", "literal_by_position_with_field_that_is_not_exported", "literal_leaves_out_field_that_is_not_exported", "embedded_field_of_other_package_not_exported", "literal_by_position_of_alias_with_field_not_exported", "name_similar_to_field_not_exported", "type_switch_misses_member_not_exported"},
	},
	{
		rule:  "The export rule holds for methods, and an interface with a method that is not exported is implemented in its package only",
		runs:  []held{{"two_packages", "main.cb", "var s shapes.Shape = Square{Side: 5}"}, {"shapes", "extra/extra.cb", "func (t Triangle) Area() int {"}, {"same_names_in_two_packages", "main.cb", "case a.Item:"}},
		fails: []string{"method_of_other_package_not_exported", "interface_with_method_not_exported_implemented_elsewhere", "cleanup_called_on_value_of_other_package"},
	},
	{
		rule:  "A name that is not exported belongs to its package: the same spelling in two packages is two names, in selectors, in the methods a type has and in the methods an interface asks for",
		runs:  []held{{"names_not_exported_in_two_packages", "main.cb", "println(d.run())"}, {"names_not_exported_in_two_packages", "main.cb", "println(b.name, b.Name())"}, {"names_not_exported_in_two_packages", "main.cb", "println(lib.Run(o), o.run())"}, {"names_not_exported_in_two_packages", "main.cb", "println(lib.Run(t), other.Run(t), t.Name())"}},
		fails: []string{"interface_lists_method_of_two_packages_under_one_spelling", "method_of_embedded_type_of_other_package_for_interface_of_this_one", "method_of_embedded_interface_of_other_package", "unnamed_types_written_alike_in_two_packages", "conversion_between_types_written_alike_in_two_packages"},
	},
	{
		rule:  "A package named `internal` is for the packages of the tree around it",
		runs:  []held{{"internal_package", "db/db.cb", "\"example.com/app/db/internal/rows\""}, {"inventory", "cmd/main.cb", "\"example.com/inventory/internal/audit\""}},
		fails: []string{"import_of_internal_package"},
	},
	{
		rule:  "Initialization: the packages by import path, the first whose imports are initialized next; in a package the variables in the order they depend on each other, then its `init` functions in the order of the files",
		runs:  []held{{"initialization_across_packages", "main.cb", "println(\"main: init in main.cb\")"}, {"initialization_across_packages", "b/b.cb", "println(\"b: second init\")"}, {"two_packages", "shapes/shapes.cb", "var Count = start()"}, {"files_named_on_the_command_line", "zeta.cb", "package main"}, {"inventory", "parts/parts.cb", "registry.Add(&registry.Table, Kind, nut)"}},
		fails: []string{"initialization_cycle_across_files"},
	},
	{
		rule:  "A package variable is written while the program is initialized, by any `init` function that can name it, and is frozen when `main` starts",
		runs:  []held{{"package_variables_across_packages", "main.cb", "store.Limit = 3"}, {"package_variables_across_packages", "main.cb", "store.Add(&store.All, \"second\")"}, {"initialization_across_packages", "main.cb", "z.Steps += 10"}, {"inventory", "tools/tools.cb", "registry.Add(&registry.Table, \"tool\", items.New(\"hammer\", 3, 12))"}},
		fails: []string{"variable_of_other_package_written_after_initialization", "constant_of_other_package_assigned", "value_moved_out_of_variable_of_other_package", "variable_of_other_package_changed_while_borrowed", "variable_of_other_package_lent_to_function_that_names_it"},
	},
	{
		rule:  "A type of another package is written with its package, in the program and in messages, and with its path where two packages have one name",
		runs:  []held{{"types_across_packages", "main.cb", "func kind(e shapes.Either) string {"}, {"named_and_blank_imports", "main.cb", "func area(c shapes.Circle, d geo.Circle) int {"}, {"shapes", "report/report.cb", "case shape.Circle:"}, {"same_names_in_two_packages", "a/a.cb", "case struct{ n int }:"}},
		fails: []string{"two_types_of_one_name_from_two_packages", "argument_for_function_of_other_package", "value_of_wrong_type_for_function_of_other_package", "type_of_other_file_used_wrong"},
	},
	{
		rule:  "The methods of a type are declared in the package of the type; another package declares a type of its own over it",
		runs:  []held{{"types_across_packages", "main.cb", "type Round shapes.Circle"}, {"types_across_packages", "main.cb", "func (r Round) Describe() int {"}},
		fails: []string{"method_declared_on_type_of_other_package", "method_declared_through_alias_on_type_of_other_package"},
	},
	{
		rule:  "The program is checked and compiled as one: the rules of ownership hold across packages, and every message names the file of every place it shows",
		runs:  []held{{"types_across_packages", "main.cb", "shapes.Scale(&all[1], 3)"}, {"types_across_packages", "shapes/shapes.cb", "func (h inout Handle) cleanup() {"}, {"resources_in_packages", "main.cb", "conns."}, {"list_in_packages", "main.cb", "lists."}, {"tree_in_packages", "main.cb", "trees."}, {"records_in_packages", "main.cb", "records."}, {"callbacks_in_packages", "main.cb", "roster."}, {"panic_in_imported_package", "values/values.cb", "return all[i]"}},
		fails: []string{"wrong_type_in_imported_package", "use_after_move_in_imported_package", "unused_variable_in_imported_package", "use_after_move_in_second_file", "loan_conflict_in_second_file", "unused_variable_in_second_file", "syntax_mistake_in_second_file", "name_of_other_file_misspelled", "argument_for_function_of_other_file", "value_given_to_sink_parameter_of_other_package_used_after", "slice_lent_to_other_package_for_writing_while_borrowed", "slice_lent_to_other_package_for_writing_and_reading", "literal_calls_other_package_while_borrowed"},
	},
	{
		rule:     "The symbols of a package carry its import path, and those of the package that is built keep `main`: two packages may declare the same names",
		runs:     []held{{"same_names_in_two_packages", "b/b.cb", "func helper() int {"}, {"package_path_with_dot", "shapes/shapes.cb", "func (v v2) New() int {"}, {"two_packages", "main.cb", "func square(x int) int {"}},
		onlyRuns: "the names of two packages never meet in a program, so the rule forbids nothing",
	},
}

// TestEveryDecisionOfStep5bHasItsCases is the exit test of step 5b: every decision on
// packages and imports has a program that runs by it and, where a mistake is possible,
// a program that must fail. The other way round, every must-fail case of the family
// E09xx (packages and imports) belongs to a rule.
func TestEveryDecisionOfStep5bHasItsCases(t *testing.T) {
	named := map[string]bool{}
	expectation := func(name string) (string, bool) {
		if text, ok := readCase(filepath.Join("fail", name, "expect.err")); ok {
			return text, true
		}
		return readCase(filepath.Join("fail", name+".err"))
	}
	for _, r := range packageRules {
		switch {
		case len(r.runs) == 0 && r.onlyFails == "":
			t.Errorf("%s: no run case, and no reason why none is possible", r.rule)
		case len(r.fails) == 0 && r.onlyRuns == "":
			t.Errorf("%s: no must-fail case, and no reason why none is possible", r.rule)
		case len(r.runs) != 0 && r.onlyFails != "", len(r.fails) != 0 && r.onlyRuns != "":
			t.Errorf("%s: a reason for a missing case beside the case", r.rule)
		}
		for _, u := range r.runs {
			text, ok := readCase(filepath.Join("run", u.dir, u.file))
			if !ok {
				t.Errorf("%s: no file %s in the run case %s", r.rule, u.file, u.dir)
				continue
			}
			if _, ok := readCase(filepath.Join("run", u.dir, "expect.out")); !ok {
				t.Errorf("%s: the run case %s has no expected output", r.rule, u.dir)
			}
			if !strings.Contains(text, u.text) {
				t.Errorf("%s: %s of the run case %s no longer holds %q", r.rule, u.file, u.dir, u.text)
			}
		}
		for _, name := range r.fails {
			named[name] = true
			expected, ok := expectation(name)
			if !ok || !errorHeader.MatchString(expected) {
				t.Errorf("%s: the must-fail case %s has no expected diagnostic", r.rule, name)
			}
		}
	}

	entries, err := os.ReadDir("fail")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		name := strings.TrimSuffix(e.Name(), ".err")
		if !e.IsDir() && name == e.Name() {
			continue // a source file: its expectation has its own entry
		}
		expected, ok := expectation(name)
		if !ok {
			continue
		}
		m := errorHeader.FindStringSubmatch(expected)
		if m == nil || m[1] < "E0900" || m[1] >= "E1000" {
			continue // the codes of step 5b are E09xx
		}
		// A case about a package that cb holds itself belongs to milestone 6.
		// One about a file for another target belongs to milestone 7.
		if !named[name] && !unsafeNamed()[name] && !panicNamed()[name] && !genericNamed()[name] {
			t.Errorf("the must-fail case %s (%s) belongs to no decision of the table of step 5b", name, m[1])
		}
	}
}
