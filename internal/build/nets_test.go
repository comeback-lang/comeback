package build

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/check"
	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/drop"
	"github.com/comeback-lang/comeback/internal/load"
	"github.com/comeback-lang/comeback/internal/lower"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/own"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/target"
	"github.com/comeback-lang/comeback/internal/types"
)

// lowered returns the MIR of a must-fail case as lowering wrote it, before the
// ownership checker has looked at it.
func lowered(t *testing.T, name string) mir.Program {
	t.Helper()
	path := filepath.Join("..", "..", "tests", "fail", name+".cb")
	text, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	file := source.New(path, string(text))
	toks, diags := syntax.Lex(file)
	tree, parseDiags := syntax.Parse(file, toks)
	diags = append(diags, parseDiags...)
	info, checkDiags := check.Check(tree)
	diags = append(diags, checkDiags...)
	if len(diags) > 0 {
		t.Fatalf("%s: the front end rejects the program, so the case does not test the passes on MIR: %s", name, diags[0].Message)
	}
	program := lower.Lower(tree, info)
	if problems := mir.Verify(program); len(problems) > 0 {
		t.Fatalf("%s: the verifier rejects what lowering wrote: %v", name, problems)
	}
	return program
}

// TestFunctionValuesHaveTwoNets takes the programs that break the aliasing rule with a
// function value, a deferred call or an interface value that is lent for writing, and
// checks that two passes written apart reject each of them: the ownership checker,
// which says what is wrong with the program, and the passes that follow drop
// elaboration, which know nothing of the checker. A mistake in one of them must not
// let such a program through.
func TestFunctionValuesHaveTwoNets(t *testing.T) {
	cases := []struct {
		name string
		code string
	}{
		{"closure_grows_lent_slice", diag.UsedWhileLent},
		{"closure_grows_beside_window", diag.UsedWhileLent},
		{"closure_grows_ranged_slice", diag.HeldByLoop},
		{"closure_lent_twice", diag.OperandsOverlap},
		{"borrow_beside_writing_closure", diag.UsedWhileLent},
		{"deferred_argument_changed", diag.ChangedWhileBorrowed},
		{"deferred_calls_conflict", diag.ChangedWhileBorrowed},
		{"moved_while_deferred_call_needs_it", diag.MovedWhileBorrowed},
		// A value moved into a place that a borrow reaches inside it: the store
		// through the borrow follows the move.
		{"owner_moved_into_place_borrowed_from_it", diag.MovedWhileBorrowed},
		{"struct_moved_into_part_of_itself_through_borrow", diag.MovedWhileBorrowed},
		{"owner_moved_into_element_borrowed_from_it", diag.MovedWhileBorrowed},
		{"owner_assigned_to_itself_through_borrow", diag.MovedWhileBorrowed},
		{"deferred_literal_uses_turn_variable", diag.BorrowOutlives},
		{"deferred_closure_uses_turn_variable", diag.BorrowOutlives},
		{"method_value_receiver_changed", diag.ChangedWhileBorrowed},
		{"method_value_receiver_moved", diag.MovedWhileBorrowed},
		{"literal_in_init_beside_borrow", diag.ChangedWhileBorrowed},
		// Values that are lent for writing under an interface type.
		{"interface_lent_for_writing_twice", diag.OperandsOverlap},
		{"interface_lent_for_writing_and_read", diag.OperandsOverlap},
		{"interface_lent_beside_borrow", diag.ChangedWhileBorrowed},
		{"interface_lent_beside_loop_borrow", diag.ChangedWhileBorrowed},
		{"interface_inout_method_beside_borrow", diag.ChangedWhileBorrowed},
		{"seen_interface_source_changed", diag.UsedWhileLent},
		{"seen_interface_source_borrowed", diag.UsedWhileLent},
		{"seen_interface_source_moved", diag.MovedWhileBorrowed},
		// Found by the reviews at the exit of milestone 5, each a use after free that
		// both passes let through. A function value that is passed on is called.
		{"literal_captures_slice_and_its_writer", diag.UsedWhileLent},
		{"literal_passes_on_writer_in_loop", diag.UsedWhileLent},
		{"literal_captures_receiver_and_method_value", diag.UsedWhileLent},
		{"literal_lends_two_writers", diag.UsedWhileLent},
		{"deferred_call_beside_writing_literal", diag.UsedWhileLent},
		// A variable that holds a window is given another one while a function value
		// or a deferred call reaches the variable.
		{"window_rebound_while_captured", diag.ChangedWhileBorrowed},
		{"window_rebound_while_captured_for_writing", diag.UsedWhileLent},
		{"window_rebound_while_deferred_literal_reaches_it", diag.ChangedWhileBorrowed},
		{"window_rebound_while_lent_to_deferred_call", diag.UsedWhileLent},
		// A deferred call that is lent a package variable for writing and names it.
		{"deferred_call_lends_package_variable_it_names", diag.LentAndNamed},
		{"deferred_method_lends_package_variable_it_names", diag.LentAndNamed},
		{"deferred_literal_lends_package_variable", diag.LentAndNamed},
		{"deferred_function_value_lends_package_variable", diag.LentAndNamed},
		{"deferred_interface_call_lends_package_variable", diag.LentAndNamed},
		{"package_variable_lent_to_function_that_calls_through_interface", diag.LentAndNamed},
		// A call through an interface value reaches the method of every type that
		// implements the interface, stored in one or not, and what those call.
		{"interface_call_lends_package_variable_method_names", diag.LentAndNamed},
		{"interface_call_lends_package_variable_named_by_type_never_stored", diag.LentAndNamed},
		{"package_variable_lent_to_function_that_calls_through_function_value", diag.LentAndNamed},
		// What a deferred call is lent has to be there when the function returns.
		{"deferred_call_uses_loop_borrow_and_slice_grows", diag.BorrowOutlives},
		{"deferred_call_lent_part_of_temporary", diag.BorrowOutlives},
		{"window_of_temporary_lent_to_deferred_call", diag.BorrowOutlives},
		{"deferred_call_given_function_value_and_what_it_changes", diag.OperandsOverlap},
		// A window that is copied from a slice the caller lent for writing.
		{"window_copy_of_inout_slice_used_beside_it", diag.UsedWhileLent},
		// Step 5a. What is lent to an `inout var` parameter may get another slice: the
		// loop that walks it, the borrow into it and the deferred call that was lent
		// a part of it would be left with storage that is gone.
		{"inout_var_lent_inside_range_loop", diag.HeldByLoop},
		{"inout_var_lent_while_element_borrowed", diag.ChangedWhileBorrowed},
		{"inout_var_method_called_inside_range_loop", diag.HeldByLoop},
		{"inout_var_function_value_called_inside_range_loop", diag.HeldByLoop},
		{"interface_with_inout_var_method_lent_inside_range_loop", diag.HeldByLoop},
		{"interface_with_inout_var_method_lent_beside_window", diag.ChangedWhileBorrowed},
		{"deferred_inout_var_call_beside_deferred_window", diag.ChangedWhileBorrowed},
		{"deferred_inout_var_method_beside_deferred_window", diag.ChangedWhileBorrowed},
		// Step 5a. `swap` on an element and a part of that element.
		{"swap_element_with_part_of_element", diag.OperandsOverlap},
		// Step 5a. A window for writing that is copied to another variable lends on.
		{"window_lent_on_written_beside_copy", diag.UsedWhileLent},
		{"window_lent_on_written_while_copy_read", diag.ChangedWhileBorrowed},
		{"window_lent_on_borrowed_while_copy_writes", diag.UsedWhileLent},
		{"window_lent_on_twice", diag.UsedWhileLent},
		{"window_lent_on_through_two_copies", diag.UsedWhileLent},
		// Step 5a. A variable that reads a slice lent for writing leaves it to be read.
		{"window_of_inout_slice_read_while_slice_written", diag.ChangedWhileBorrowed},
		// Step 5b. A deferred call holds what it was given, or what a function literal
		// it runs uses, until the function returns: a change in between would leave it
		// with storage that is gone.
		{"place_changed_after_borrow_given_to_deferred_call_went_on", diag.UsedWhileLent},
		{"part_changed_after_borrow_given_to_deferred_call_went_on", diag.UsedWhileLent},
		{"slice_changed_after_window_given_to_deferred_call_went_on", diag.ChangedWhileBorrowed},
		{"place_changed_after_block_of_borrow_that_deferred_literal_names", diag.UsedWhileLent},
		{"place_changed_before_panic_while_deferred_literal_names_borrow", diag.ChangedWhileBorrowed},
		{"place_changed_while_deferred_call_given_borrow_uses_it", diag.UsedWhileLent},
		// The one write through `cur` comes after it was given another place: the
		// first place is borrowed for reading (ruling of 2026-12-15).
		{"place_changed_while_deferred_literal_names_borrow_made_from_another", diag.ChangedWhileBorrowed},
		{"place_changed_while_deferred_literal_names_borrow_of_it", diag.UsedWhileLent},
		{"place_changed_while_deferred_variable_with_literal_names_borrow", diag.UsedWhileLent},
		{"place_changed_while_deferred_literal_uses_borrow_unwrapped_from_optional", diag.UsedWhileLent},
		{"place_changed_while_deferred_call_uses_borrow_of_type_switch", diag.UsedWhileLent},
		{"place_changed_while_deferred_function_value_calls_literal_that_uses_borrow", diag.UsedWhileLent},
		{"borrow_changed_before_variable_with_literal_is_deferred", diag.UsedWhileLent},
		{"variable_changed_before_variable_with_literal_is_deferred", diag.UsedWhileLent},
		{"slice_grown_while_deferred_literal_names_window_of_it", diag.UsedWhileLent},
		{"deferred_call_given_held_literal_among_other_values", diag.UsedWhileLent},
		{"deferred_method_call_given_held_literal", diag.UsedWhileLent},
		{"deferred_call_grows_slice_another_deferred_call_borrows", diag.UsedWhileLent},
		{"deferred_variable_with_literal_writes_through_borrow_another_deferred_call_changes", diag.UsedWhileLent},
		{"deferred_call_borrows_same_slice_in_every_turn", diag.UsedWhileLent},
		{"deferred_calls_of_loop_take_turns_with_borrow", diag.ChangedWhileBorrowed},
		{"deferred_call_replaces_element_another_deferred_call_borrows", diag.ChangedWhileBorrowed},
		{"window_of_loop_turn_lent_to_deferred_call", diag.BorrowOutlives},
	}
	for _, c := range cases {
		program := lowered(t, c.name)
		found := own.Check(program)
		if len(found) == 0 {
			t.Errorf("%s: the ownership checker accepts the program", c.name)
		} else if found[0].Code != c.code {
			t.Errorf("%s: the ownership checker says %s, want %s", c.name, found[0].Code, c.code)
		}
		// The same program with the checker left out.
		after := drop.Elaborate(lowered(t, c.name))
		problems := mir.Verify(after)
		problems = append(problems, mir.VerifyFrees(after)...)
		problems = append(problems, mir.VerifyBorrows(after)...)
		if len(problems) == 0 {
			t.Errorf("%s: without the ownership checker, no pass on MIR rejects the program", c.name)
		}
	}
}

// TestReceiverThatIsFunctionIsNotCalled takes a program whose method calls its
// receiver, a function, and takes the receiver `inout` as it must. The receiver is then
// made what a receiver in the default mode is, lent for reading: the type checker
// refuses that program, and the verifier must refuse it too. A method that calls such
// a receiver is entered again while it runs, through a field of a value that is only
// read, an interface value or a package variable, and frees what an outer call uses.
func TestReceiverThatIsFunctionIsNotCalled(t *testing.T) {
	path := filepath.Join("..", "..", "tests", "run", "method_calls_receiver_that_is_function.cb")
	text, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	file := source.New(path, string(text))
	toks, diags := syntax.Lex(file)
	tree, parseDiags := syntax.Parse(file, toks)
	diags = append(diags, parseDiags...)
	info, checkDiags := check.Check(tree)
	diags = append(diags, checkDiags...)
	if len(diags) > 0 {
		t.Fatalf("the front end rejects the program: %s", diags[0].Message)
	}
	program := lower.Lower(tree, info)
	if problems := mir.Verify(program); len(problems) > 0 {
		t.Fatalf("the verifier rejects what lowering wrote: %v", problems)
	}
	found := false
	for i, f := range program.Funcs {
		if f.Name != "main.Handler.Serve" {
			continue
		}
		found = true
		recv := f.Params[0]
		program.Funcs[i].Locals[recv].Ref = false
		program.Funcs[i].Locals[recv].Dependent = true
		program.Funcs[i].Locals[recv].ReadOnly = true
	}
	if !found {
		t.Fatal("the program has no main.Handler.Serve")
	}
	want := "a function that was lent for reading"
	for _, problem := range mir.Verify(program) {
		if strings.Contains(problem, want) {
			return
		}
	}
	t.Errorf("the verifier accepts a call through a receiver that is lent for reading: %v", mir.Verify(program))
}

// loweredProgram returns the MIR of a must-fail case that is a directory, a program of
// several packages, as lowering wrote it.
func loweredProgram(t *testing.T, name string) mir.Program {
	t.Helper()
	prog, found := load.Load([]string{filepath.Join("..", "..", "tests", "fail", name)})
	if len(found) > 0 {
		t.Fatalf("%s: the program is not loaded: %s", name, found[0].Message)
	}
	toks, diags := syntax.Lex(prog.File)
	tree, parseDiags := syntax.Parse(prog.File, toks)
	diags = append(diags, parseDiags...)
	packages, imports := []check.Package{}, []check.Import{}
	for _, p := range prog.Packages {
		packages = append(packages, check.Package{Path: p.Path, Name: p.Name, Files: p.Files})
		for _, imp := range p.Imports {
			imports = append(imports, check.Import{At: imp.Span.Start, Package: imp.Package})
		}
	}
	tree, info, checkDiags := check.CheckProgram(tree, packages, imports, prog.Target, target.Native)
	diags = append(diags, checkDiags...)
	if len(diags) > 0 {
		t.Fatalf("%s: the front end rejects the program, so the case does not test the passes on MIR: %s", name, diags[0].Message)
	}
	program := lower.Lower(tree, info)
	if problems := mir.Verify(program); len(problems) > 0 {
		t.Fatalf("%s: the verifier rejects what lowering wrote: %v", name, problems)
	}
	return program
}

// TestTheNetsHoldAcrossPackages takes programs of several packages in which a rule of
// ownership is broken across a package border: the value is declared in one package
// and the function that takes, changes or names it in another. Two passes written
// apart reject each of them, as inside one package.
func TestTheNetsHoldAcrossPackages(t *testing.T) {
	cases := []struct {
		name string
		code string
	}{
		{"value_given_to_sink_parameter_of_other_package_used_after", diag.UsedAfterMove},
		{"use_after_move_in_imported_package", diag.UsedAfterMove},
		{"slice_lent_to_other_package_for_writing_while_borrowed", diag.ChangedWhileBorrowed},
		{"slice_lent_to_other_package_for_writing_and_reading", diag.OperandsOverlap},
		{"literal_calls_other_package_while_borrowed", diag.UsedWhileLent},
		{"variable_of_other_package_changed_while_borrowed", diag.ChangedWhileBorrowed},
		{"variable_of_other_package_lent_to_function_that_names_it", diag.LentAndNamed},
	}
	for _, c := range cases {
		program := loweredProgram(t, c.name)
		found := own.Check(program)
		if len(found) == 0 {
			t.Errorf("%s: the ownership checker accepts the program", c.name)
		} else if found[0].Code != c.code {
			t.Errorf("%s: the ownership checker says %s, want %s", c.name, found[0].Code, c.code)
		}
		// The same program with the checker left out.
		after := drop.Elaborate(loweredProgram(t, c.name))
		problems := mir.Verify(after)
		problems = append(problems, mir.VerifyFrees(after)...)
		problems = append(problems, mir.VerifyBorrows(after)...)
		if len(problems) == 0 {
			t.Errorf("%s: without the ownership checker, no pass on MIR rejects the program", c.name)
		}
	}
}

// TestBothNetsListTheMethodsBehindACall compares the two lists of what a call through an
// interface value can run: the one of the ownership checker and the one of the third
// pass, which are written apart. They must be the same list, for every such call of
// every run case, and no list may miss a method that the program puts behind the call:
// wherever a value of a type is stored in an interface value, the method tables that
// are emitted for the type hold its method for every interface type it fits.
func TestBothNetsListTheMethodsBehindACall(t *testing.T) {
	paths, err := filepath.Glob(filepath.Join("..", "..", "tests", "run", "*.cb"))
	if err != nil {
		t.Fatal(err)
	}
	calls, stored := 0, 0
	for _, path := range paths {
		text, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		file := source.New(path, string(text))
		toks, diags := syntax.Lex(file)
		tree, parseDiags := syntax.Parse(file, toks)
		diags = append(diags, parseDiags...)
		info, checkDiags := check.Check(tree)
		diags = append(diags, checkDiags...)
		if len(diags) > 0 {
			t.Fatalf("%s: the front end rejects a run case: %s", path, diags[0].Message)
		}
		p := lower.Lower(tree, info)
		T := p.Types
		// The types whose values the program stores in interface values.
		held := []int32{}
		for _, f := range p.Funcs {
			for _, b := range f.Blocks {
				for _, s := range b.Stmts {
					if s.Kind == mir.StmtAssign && s.Rv == mir.RvInterface {
						held = append(held, int32(s.A.Type))
					}
				}
			}
		}
		for _, f := range p.Funcs {
			for _, b := range f.Blocks {
				term := b.Term
				if term.Kind != mir.TermCallMethod {
					continue
				}
				calls++
				iface := term.Args[0].Value.Type
				first, firstKnown := own.MethodsBehind(p, iface, term.Slot).Funcs()
				second, secondKnown := mir.Implementing(p, iface, term.Slot)
				if !firstKnown || !secondKnown {
					t.Errorf("%s: %s: a call through `%s` whose methods are not listed (checker %v, third pass %v)", path, f.Name, T.String(iface), firstKnown, secondKnown)
					continue
				}
				in := func(list []int32, fn int32) bool {
					for _, have := range list {
						if have == fn {
							return true
						}
					}
					return false
				}
				for _, fn := range first {
					if !in(second, fn) {
						t.Errorf("%s: %s: the checker lists %s behind a call through `%s`, and the third pass does not", path, f.Name, p.Funcs[fn].Name, T.String(iface))
					}
				}
				for _, fn := range second {
					if !in(first, fn) {
						t.Errorf("%s: %s: the third pass lists %s behind a call through `%s`, and the checker does not", path, f.Name, p.Funcs[fn].Name, T.String(iface))
					}
				}
				name := T.IMethod(T.Underlying(iface), int(term.Slot)).Name
				for _, c := range held {
					x := types.Type(c)
					if T.Implements(x, iface).Kind != types.NoFlaw {
						continue
					}
					stored++
					sel := T.Lookup(x, name)
					if sel.Kind != types.MethodSel || !in(first, sel.Method.Func) || !in(second, sel.Method.Func) {
						t.Errorf("%s: %s: `%s` is stored in an interface value and fits `%s`, and its method %s is missing from a list", path, f.Name, T.String(x), T.String(iface), name)
					}
				}
			}
		}
	}
	if calls < 20 || stored < 20 {
		t.Errorf("the run cases have %d calls through interface values and %d types behind them: too few for the comparison to mean anything", calls, stored)
	}
}

// TestMistakeOfCbDoesNotHideMistakesOfTheProgram: when the verifier finds that cb compiled one
// function wrong, the ownership checker still runs on the others, and what is wrong
// with the program there is reported beside the internal error.
func TestMistakeOfCbDoesNotHideMistakesOfTheProgram(t *testing.T) {
	const text = `package main

func fine() {
	xs := []int{1}
	ys := xs
	println(len(ys))
}

func wrong() {
	xs := []int{1}
	ys := xs
	println(len(xs), len(ys))
}

func main() {
	fine()
	wrong()
}
`
	file := source.New("two.cb", text)
	toks, diags := syntax.Lex(file)
	tree, parseDiags := syntax.Parse(file, toks)
	diags = append(diags, parseDiags...)
	info, checkDiags := check.Check(tree)
	diags = append(diags, checkDiags...)
	if len(diags) > 0 {
		t.Fatalf("the front end rejects the program: %s", diags[0].Message)
	}
	program := lower.Lower(tree, info)
	// The mistake of cb: in `fine`, the slice is copied where it is moved.
	planted := false
	for i := range program.Funcs {
		if program.Funcs[i].Name != "main.fine" {
			continue
		}
		for b := range program.Funcs[i].Blocks {
			for s := range program.Funcs[i].Blocks[b].Stmts {
				st := program.Funcs[i].Blocks[b].Stmts[s]
				if st.Kind == mir.StmtAssign && st.Rv == mir.RvUse && st.A.Kind == mir.OperandMove && program.Types.Under(st.A.Type) == types.KindSlice {
					st.A.Kind = mir.OperandCopy
					program.Funcs[i].Blocks[b].Stmts[s] = st
					planted = true
				}
			}
		}
	}
	if !planted {
		t.Fatalf("no move of a slice was found in `fine` to plant the mistake in")
	}
	_, found := checked(program)
	if len(found) != 2 {
		t.Fatalf("want the internal error and the mistake of the program, got %d messages: %v", len(found), found)
	}
	if found[0].Code != diag.InternalError {
		t.Errorf("the first message is %s, want %s", found[0].Code, diag.InternalError)
	}
	if found[1].Code != diag.UsedAfterMove {
		t.Errorf("the second message is %s, want %s", found[1].Code, diag.UsedAfterMove)
	}
}
