package tests

import (
	"path/filepath"
	"strings"
	"testing"
)

// The sections of the table of milestone 6, as the plan names its decisions.
const (
	theBlock    = "The block"
	rawPointers = "Raw pointers"
	unsafeFuncs = "Functions that only a block may call"
	cells       = "The cell"
	atomics     = "Atomics"
	cFunctions  = "C functions"
	directives  = "Directives"
	cHeaders    = "C headers"
	sinkMethods = "`sink` methods in an interface"
	exitTest    = "The exit test"
)

// unsafeRules is the exit test of milestone 6 made mechanical: every decision of its
// plan, each with the programs that run by it and the programs the compiler must
// reject. A rule is added with the stage that builds its decision.
var unsafeRules = []rule{
	{
		section: theBlock,
		rule:    "Decision 1: `unsafe { ... }` is a statement, where `unsafe` is a word only there; it is lexical, so a function literal written in a block is inside it and a function called from a block is not",
		runs:    []use{{"unsafe_blocks", "return *p"}, {"unsafe_blocks", "unsafe := 3"}, {"unsafe_blocks", "add := func(n int) {"}, {"unsafe_blocks", "defer func() {"}, {"unsafe_blocks", "break"}, {"raw_places", "*counterAt += 1"}},
		fails:   []string{"deref_in_function_called_from_block", "deref_in_literal_called_from_block", "deref_after_block"},
	},
	{
		section: theBlock,
		rule:    "Decision 2: a block switches off no check, and allows the operations that are errors outside it: a read or a write through a raw pointer, `unsafe.Read`, `unsafe.Write`, `unsafe.Slice`, a call of an `unsafe func`, a call of an `extern` function and an atomic operation",
		runs:    []use{{"atomic_operations", "return unsafe.AtomicAdd(p, d)"}, {"raw_store_only_use", "p.n = n"}, {"raw_store_only_use", "h.p.tags[i] = tag"}, {"raw_store_only_use", "*whole = T{n: 9, name: \"whole\" + \" value\", tags: []string{\"x\", \"y\"}}"}, {"raw_places", "*p = 7"}, {"raw_places", "head.val *= 10"}, {"raw_methods", "p.Push(1)"}, {"raw_places_move", "v := unsafe.Read(ps)"}, {"raw_places_move", "unsafe.Write(ps, v+\"!\")"}, {"raw_windows", "w := unsafe.Slice(unsafe.Add(d, 1), 3)"}},
		fails:   []string{"deref_outside_block", "deref_outside_block_in_declaration", "deref_outside_block_in_condition", "deref_outside_block_package_variable", "deref_outside_block_twice", "deref_outside_block_multiline_string", "field_outside_block", "method_outside_block", "unsafe_read_outside_block", "unsafe_write_outside_block", "unsafe_slice_outside_block", "atomic_outside_block", "unsafe_block_keeps_moves", "unsafe_block_keeps_loans", "raw_place_wrong_type", "deref_outside_block_in_for_post", "deref_outside_block_in_if_header", "deref_outside_block_in_switch_header"},
	},
	{
		section:  theBlock,
		rule:     "Decision 3: making a raw pointer, copying it, converting it, comparing it and computing with it need no block, and neither does the operand of `unsafe.Sizeof`, which is not evaluated",
		runs:     []use{{"raw_places", "println(unsafe.Sizeof(*p) == unsafe.Sizeof(x))"}, {"raw_places", "a.next = unsafe.Addr(&b)"}, {"raw_windows", "d := unsafe.SliceData(&xs)"}, {"raw_pointers", "unsafe.Add(unsafe.Add(px, 3), -3) == px"}},
		onlyRuns: "the rule allows; what it leaves to a block is refused under decision 2",
	},
	{
		section:   theBlock,
		rule:      "Decision 4: a block that holds none of the operations is an error, and so is a block inside a block, which allows nothing more (decision 307)",
		fails:     []string{"unsafe_block_unused", "unsafe_block_only_makes_pointer", "unsafe_block_nested", "unsafe_block_nested_in_literal"},
		onlyFails: "the rule refuses; every block of the run cases holds an operation",
	},
	{
		section: rawPointers,
		rule:    "Decision 10: `*p` is a place of type `T`, and `p.f` stands for `(*p).f`, a method included; an `unsafe.Pointer` names no type and is not dereferenced",
		runs:    []use{{"raw_places", "println(*p)"}, {"raw_places", "head.next.val++"}, {"raw_places", "**pp = 2"}, {"raw_places", "(*cells)[2] += 30"}, {"raw_places", "println(h.val, h.Value(), (*h).val)"}, {"raw_methods", "println(p.Len(), p.name, total(p.items))"}, {"raw_methods", "println(ps.Size())"}},
		fails:   []string{"deref_of_untyped_pointer", "field_of_untyped_pointer", "unsafe_read_of_untyped_pointer", "deref_of_null", "raw_pointer_to_array_indexed"},
	},
	{
		section: rawPointers,
		rule:    "Decision 10: a read copies a value of a copy type, and a string takes a count; `*p = v` frees what the place held, then stores",
		runs:    []use{{"raw_places_move", "t := *ps"}, {"raw_places_move", "*ps = \"second \" + word(2)"}, {"raw_places_move", "*pr = []int{7, 8, 9}"}, {"raw_places_move", "*pf = File{name: word(2)}"}, {"raw_places_move", "*pp = Pair{a: c.b, b: pp.a + c.a}"}},
		fails:   []string{"raw_place_wrong_type"},
	},
	{
		section: rawPointers,
		rule:    "Decision 10: `unsafe.Write(p, v)` takes `v` by `sink` and frees nothing, and `unsafe.Read(p)` yields the value and takes no count; a value of a move type leaves raw storage through `unsafe.Read` only",
		runs:    []use{{"raw_places_move", "old := unsafe.Read(pr)"}, {"raw_places_move", "unsafe.Write(pr, []int{4})"}, {"raw_places_move", "unsafe.Write(pf, File{name: word(3)})"}, {"raw_places_move", "v := unsafe.Read(unsafe.Add(src, i))"}},
		fails:   []string{"raw_place_moved_out", "raw_place_field_moved_out", "raw_place_sink_method", "raw_place_method_value_kept", "unsafe_read_not_pointer", "unsafe_read_of_owning_pointer", "unsafe_read_two_arguments", "unsafe_write_wrong_type", "unsafe_write_one_argument", "unsafe_write_moves_value", "unsafe_write_borrowed_value", "unsafe_write_used_as_value", "unsafe_function_as_value", "unsafe_write_deferred", "unsafe_read_deferred"},
	},
	{
		section:  rawPointers,
		rule:     "Decision 10: a place behind a raw pointer is lent like any other: to a call, to a local borrow, to `replace`, `swap` and `take`, and to a method value that is only called",
		runs:     []use{{"raw_places", "bump(&*p)"}, {"raw_places_move", "grow(&*pr)"}, {"raw_methods", "items := &p.items"}, {"raw_methods", "whole := &*p"}, {"raw_places_move", "taken := replace(&*pr, []int{1})"}, {"raw_places_move", "if got := take(&*pm) {"}, {"raw_methods", "set := pp.Set"}, {"raw_places_move", "for _, v := range &*pr {"}, {"raw_methods", "defer bump(&p.x)"}, {"raw_maps", "(*pm)[\"b\"] = 2"}, {"raw_maps", "f := &pr.hook"}},
		onlyRuns: "the rule allows; what is made from the place is a dependent value, refused where it leaves the function under the rules of milestone 5",
	},
	{
		section:  rawPointers,
		rule:     "Decision 11: a place behind a raw pointer has no owner the compiler knows: it conflicts with no loan, and two pointers to one place are lent to one call",
		runs:     []use{{"raw_places", "swap(&*p, &*q)"}, {"raw_places", "*q += *p"}, {"raw_places", "head.next.next = head"}},
		onlyRuns: "the rule takes a check away from raw places only; that every other place is checked as before, inside a block too, is held by `unsafe_block_keeps_loans` under decision 2",
	},
	{
		section: rawPointers,
		rule:    "Decision 12: `unsafe.Slice(p, n)` yields a window of `n` elements with no source: a local holds it and a call is lent it, it is written through, and it is not stored and not returned",
		runs:    []use{{"raw_windows_held", "s := p.xs[1:]"}, {"raw_windows_held", "w := &p.a[1:3]"}, {"raw_windows_held", "names := p.name[:1]"}, {"raw_windows_held", "raw := unsafe.Slice(unsafe.SliceData(&p.xs), 3)[1:]"}, {"raw_windows", "println(len(w), cap(w), w[0], w[2])"}, {"raw_windows", "w[0] = 20"}, {"raw_windows", "double(&w)"}, {"raw_windows", "for _, b := range unsafe.Slice(p, n) {"}, {"raw_windows", "late = unsafe.Slice(d, 5)"}, {"raw_windows", "none := unsafe.Slice(d, 0)"}},
		fails:   []string{"raw_window_returned", "raw_window_variable_returned", "raw_window_stored", "raw_window_appended", "unsafe_slice_negative_length", "unsafe_slice_length_not_integer", "unsafe_slice_of_slice", "addr_of_window"},
	},
	{
		section: unsafeFuncs,
		rule:    "Decision 13: a function or a method declared `unsafe func` is called only inside a block, in its own package and in another, where it is called now and where the call is deferred",
		runs:    []use{{"unsafe_func", "fill(p, 4, 3)"}, {"unsafe_func", "b.set(2, 10)"}, {"unsafe_func", "defer fill(p, 4, 0)"}, {"unsafe_func", "put(ph, []int{4, 5})"}, {"unsafe_func_methods", "println(w.get(), w.Cell.get())"}, {"unsafe_func_methods", "pd.bump(unsafe.Addr(&by))"}, {"unsafe_func_methods", "println(c.end())"}, {"unsafe_func_of_other_package", "mem.Fill(p, 3, 9)"}},
		fails:   []string{"unsafe_func_called_outside_block", "unsafe_func_with_type_parameter_called_outside_block", "unsafe_method_called_outside_block", "unsafe_func_called_in_declaration", "unsafe_func_deferred_outside_block", "unsafe_func_in_package_variable", "unsafe_func_called_from_literal_after_block", "unsafe_func_of_other_package"},
	},
	{
		section: unsafeFuncs,
		rule:    "Decision 13: the body of an `unsafe func` is checked like any body: what it does through a raw pointer stands in a block of its own, and so does its call of another `unsafe func`",
		runs:    []use{{"unsafe_func", "*unsafe.Add(p, i) = v"}, {"unsafe_func", "return sum(p, n) + sum(p, n)"}},
		fails:   []string{"unsafe_func_body_needs_block", "unsafe_func_calls_unsafe_func"},
	},
	{
		section: unsafeFuncs,
		rule:    "Decision 13: an `unsafe func` is called only: it is no function value and no method value, and a function literal that makes the call in a block stands where a value is wanted",
		runs:    []use{{"unsafe_func", "f := func(i int) int { unsafe { return b.get(i) } }"}, {"unsafe_func_of_other_package", "at := func(i int) int { unsafe { return s.At(i) } }"}},
		fails:   []string{"unsafe_func_as_value", "unsafe_method_as_value", "unsafe_func_as_value_unnamed", "unsafe_func_passed_as_argument", "unsafe_func_of_other_package"},
	},
	{
		section: unsafeFuncs,
		rule:    "Decision 13: a method declared `unsafe func` implements no method of an interface, for the type, for a type that embeds it and for a union that lists the type, and a program that asks at run time is told the same",
		runs:    []use{{"unsafe_func_methods", "if g := n.(Getter) {"}, {"unsafe_func_methods", "var n Named = Cell{p: unsafe.Addr(&x)}"}},
		fails:   []string{"unsafe_method_implements", "unsafe_method_promoted_implements", "unsafe_method_of_union_member"},
	},
	{
		section:   unsafeFuncs,
		rule:      "Critique, finding 6: `main`, an `init` function and a cleanup method are called with no call written in the program, so none of them is an `unsafe func`",
		fails:     []string{"unsafe_func_main", "unsafe_func_init", "unsafe_func_cleanup"},
		onlyFails: "the rule refuses; every run case has a `main` declared without the word",
	},
	{
		section: rawPointers,
		rule:    "Decision 5: `unsafe.Ptr[T]` and `unsafe.Pointer` are copy types of one word that compare with `==` and `!=`, have no other operator and no index, and whose zero value is the null pointer",
		runs:    []use{{"clone_types_with_raw_pointers", "q := clone(p)"}, {"clone_types_with_raw_pointers", "c := Line{words: clone(l.words)}"}, {"raw_pointers", "var p unsafe.Ptr[int]"}, {"raw_pointers", "seen := map[unsafe.Pointer]string{}"}, {"raw_pointers", "c := clone(px)"}, {"unsafe_sizes", "unsafe.Sizeof(p) == unsafe.Sizeof(q)"}},
		fails:   []string{"raw_pointer_plus_one", "raw_pointer_minus_raw_pointer", "raw_pointer_ordered", "raw_pointer_indexed", "raw_pointer_len", "raw_pointer_printed", "raw_pointers_of_two_types_compared", "method_on_raw_pointer", "constant_of_raw_pointer_type", "clone_move_type_with_raw_pointer", "clone_raw_pointer_of_other_package"},
	},
	{
		section: rawPointers,
		rule:    "Decision 6: the null pointer is written `unsafe.Null`, a constant that fits every raw pointer type and nothing else, and has no type of its own",
		runs:    []use{{"raw_pointers", "p == unsafe.Null"}, {"raw_pointers", "isNull(unsafe.Null)"}, {"raw_pointers", "case unsafe.Null:"}, {"raw_pointers", "h == Handle(unsafe.Null)"}},
		fails:   []string{"null_without_type", "null_assigned_to_int", "null_as_any", "null_printed", "null_converted_to_int", "sizeof_of_null", "raw_pointer_compared_with_none", "raw_pointer_compared_with_number", "raw_pointer_given_zero", "null_compared_with_null"},
	},
	{
		section: rawPointers,
		rule:    "Decision 7: type arguments are read on every type name, and accepted on `unsafe.Ptr` and `unsafe.Cell` only, each with exactly one",
		runs:    []use{{"raw_pointers", "next  unsafe.Ptr[Node]"}, {"raw_pointers", "unsafe.Ptr[int16](u)"}},
		fails:   []string{"type_arguments_not_yet", "type_arguments_on_own_type", "raw_pointer_without_type_argument", "raw_pointer_with_two_type_arguments", "raw_pointer_generic_as_value"},
	},
	{
		section: rawPointers,
		rule:    "Decision 8: an `unsafe.Ptr[T]` is assignable to `unsafe.Pointer`; every other conversion is written, and a number converts only as a `uintptr`, to `unsafe.Pointer`",
		runs:    []use{{"raw_pointers", "var q unsafe.Pointer = p"}, {"raw_pointers", "unsafe.Pointer(uintptr(u)) == u"}, {"raw_pointers", "unsafe.Ptr[Node](h)"}, {"raw_pointers", "u == d, d == u"}},
		fails:   []string{"untyped_pointer_to_typed_without_conversion", "typed_pointer_to_other_typed", "uintptr_to_typed_pointer", "int_to_pointer", "zero_to_pointer", "raw_pointer_converted_to_int", "raw_pointer_to_uintptr_without_conversion", "raw_pointer_lent_as_untyped", "owning_pointer_to_raw", "owning_pointer_converted_to_raw", "raw_pointer_named_by_import"},
	},
	{
		section: rawPointers,
		rule:    "Decision 9: `unsafe.Addr(&place)` yields the address of a place that holds a value, and lends nothing (critique, finding 5)",
		runs:    []use{{"panic_reads_what_a_raw_pointer_wrote", "p := unsafe.SliceData(&w)"}, {"raw_pointers", "px := unsafe.Addr(&x)"}, {"raw_pointers", "unsafe.Addr(&pair.b)"}, {"raw_pointers", "e := unsafe.Addr(&s[2])"}},
		fails:   []string{"addr_without_borrow", "addr_of_value", "addr_of_map_entry", "addr_of_map_entry_behind_or", "addr_of_moved", "addr_of_no_value", "unsafe_addr_of_borrow_after_move"},
	},
	{
		section: rawPointers,
		rule:    "Decision 9: `unsafe.SliceData(&s)` and `unsafe.StringData(s)` yield the pointer to the first element and to the bytes",
		runs:    []use{{"raw_pointers", "d := unsafe.SliceData(&s)"}, {"raw_pointers", "unsafe.StringData(text) != unsafe.Null"}},
		fails:   []string{"slice_data_of_string", "string_data_of_slice"},
	},
	{
		section: rawPointers,
		rule:    "Decision 9: `unsafe.Add(p, n)` moves a typed pointer by elements and an untyped one by bytes, and `n` may be negative",
		runs:    []use{{"raw_pointers", "unsafe.Add(unsafe.Add(px, 3), -3) == px"}, {"raw_pointers", "uintptr(unsafe.Add(u, 3))-uintptr(u)"}},
		fails:   []string{"add_to_number", "add_by_float"},
	},
	{
		section: rawPointers,
		rule:    "Decision 9: `unsafe.Sizeof`, `unsafe.Alignof` and `unsafe.Offsetof` are constants of type `uintptr` whose operand is not evaluated, and agree with the layout of the code",
		runs:    []use{{"unsafe_sizes", "stepMixed(pm) == unsafe.Sizeof(m)"}, {"unsafe_sizes", "println(unsafe.Sizeof(count()), calls)"}, {"unsafe_sizes", "var buf [word]byte"}, {"unsafe_sizes", "unsafe.Offsetof(m.k)"}},
		fails:   []string{"sizeof_of_type", "offsetof_not_field", "offsetof_promoted_field"},
	},
	{
		section: cells,
		rule:    "Decision 14: `unsafe.Cell[T]` holds one `T`, has its layout and its zero value, and frees what it holds; a type that holds a cell is a move type and is not cloned",
		runs:    []use{{"cell_lent_sites", "n unsafe.Cell[int64]"}, {"cell_package_variable", "var hits Counter"}, {"cell_of_move_types", "names unsafe.Cell[[]string]"}, {"cell_of_move_types", "token: unsafe.Cell[Token](Token{id: id}),"}, {"cell_of_move_types", "b = build(5)"}, {"cell_moved_and_held", "e := d"}, {"cell_moved_and_held", "println(\"swapped\", swapped.Value(), cs[0].Value())"}},
		fails:   []string{"cell_used_after_move", "cell_cloned", "cell_without_zero_value", "cell_declared_without_value", "cell_without_type_argument", "cell_as_constant", "cell_in_extern"},
	},
	{
		section: cells,
		rule:    "Decision 14: nothing reads or writes a cell but `unsafe.CellData(&c)`, which yields the `unsafe.Ptr[T]` to what it holds and needs no block; reaching through the pointer does",
		runs:    []use{{"cell_lent_sites", "p := unsafe.CellData(&c.n)"}, {"cell_package_variable", "return *unsafe.CellData(&c.n)"}, {"cell_of_move_types", "*p = append(*p, name)"}, {"cell_of_move_types", "old := unsafe.Read(p)"}},
		fails:   []string{"cell_read_as_value", "cell_assigned_value", "cell_in_arithmetic", "cell_printed", "cell_selector", "cell_literal", "cell_data_of_no_cell", "cell_data_without_borrow", "cell_data_deref_outside_block", "cell_type_as_value"},
	},
	{
		section: cells,
		rule:    "`unsafe.Cell[T](x)` and `unsafe.Room[T](x)` are a conversion where `x` is of a type that is declared over that very cell or room, and under an `&` they lend the place. `unsafe.Cell[T](x)` makes a new cell of everything else",
		runs:    []use{{"cell_and_room_converted_back", "fill(&unsafe.Room[string](k), \"in \" + name)"}, {"cell_and_room_converted_back", "r := unsafe.Room[string](k)"}, {"cell_and_room_converted_back", "u := unsafe.Cell[int](t)"}, {"cell_and_room_converted_back", "return unsafe.Cell[T](x)"}},
		fails:   []string{"room_used_after_it_was_converted_back", "room_taken_for_something_else"},
	},
	{
		section: cells,
		rule:    "`unsafe.Room[T]` is a cell that may hold nothing: it has the layout of a T, starts empty whatever T is, and is never freed by itself. The code that owns it fills it with `unsafe.Write` and empties it with `unsafe.Read`",
		runs:    []use{{"room_ring", "slots [3]unsafe.Room[T]"}, {"room_ring", "unsafe { unsafe.Write(unsafe.CellData(&r.slots[at]), v) }"}, {"room_ring", "unsafe { return unsafe.Read(unsafe.CellData(&r.slots[at])) }"}, {"room_alone", "lost = unsafe.Room[Token]()"}, {"room_alone", "var spare unsafe.Room[Token]"}, {"room_alone", "func (s Slot) fill(name string) {"}, {"room_calls_what_it_holds", "(*unsafe.CellData(&r.slots[i]))(n)"}, {"room_cleanup_method_reads_package_variable", "var one = first()"}, {"room_under_a_cleanup_method", "type Deep unsafe.Room[Pair]"}},
		fails:   []string{"room_filled_as_it_is_made", "room_read_as_value", "room_copied", "room_moved", "room_of_what_is_not_kept", "room_taken_for_something_else", "cell_type_never_cleaned_up"},
	},
	{
		section:  cells,
		rule:     "Critique, finding 1: a value whose type holds a cell is never copied while it is lent: a call, a method, a held receiver, an interface value and its method table, a deferred call, a `...` parameter and every look at the value reach it where it is (the verifier's tests hold MIR to it, and the emitter's test reads the module)",
		runs:     []use{{"cell_lent_sites", "bump(c)"}, {"cell_lent_sites", "c.Inc()"}, {"cell_lent_sites", "f := c.Inc"}, {"cell_lent_sites", "through(c)"}, {"cell_lent_sites", "twice(i)"}, {"cell_lent_sites", "defer bump(c)"}, {"cell_lent_sites", "bumpEach(cs...)"}, {"cell_lent_sites", "bumpPair(p)"}, {"cell_lent_sites", "array(arr)"}, {"cell_lent_sites", "bump(r)"}, {"cell_in_interface", "n unsafe.Cell[int64]"}, {"cell_wrapped", "println(\"promoted\", w.Value())"}, {"cell_moved_and_held", "defer c.Inc()"}, {"cell_moved_and_held", "apply(c.Inc, 3)"}, {"cell_looked_at", "_ = c"}, {"cell_looked_at", "return s.(int) != none"}, {"cell_looked_at", "println(\"optional\", o == none, o != none)"}, {"atomic_operations", "println(\"lock\", mu.TryLock(), mu.TryLock())"}},
		onlyRuns: "the rule is about the code cb makes for a program, and refuses none",
	},
	{
		section:   cells,
		rule:      "Critique, finding 3: a type that holds a cell is not compared and is no key of a map",
		fails:     []string{"cell_compared", "cell_compared_in_generic_struct", "cell_as_map_key"},
		onlyFails: "the rule refuses; the run cases tell two counters apart by what they count",
	},
	{
		section: cells,
		rule:    "Critique, finding 4: `unsafe.Cell[T](v)` is a construction that takes `v` by `sink` and yields a new value; it is no place, it is made from no borrow and no window, and nothing converts between a cell and what it holds",
		runs:    []use{{"cell_package_variable", "c := Counter{name: \"c\", n: unsafe.Cell[int64](40)}"}, {"cell_of_move_types", "names: unsafe.Cell[[]string]([]string{\"first\"}),"}},
		fails:   []string{"cell_converted_to_value", "cell_made_of_other_type", "cell_made_of_borrow", "cell_made_moves_value", "cell_data_of_value"},
	},
	{
		section: cells,
		rule:    "Critique, finding 5: `unsafe.CellData(&c)` names a place that holds a value, moves nothing and lends nothing; it is taken on a place that can only be read: a receiver in the default mode, a parameter that is lent, a package variable",
		runs:    []use{{"cell_package_variable", "hits.Inc()"}, {"cell_package_variable", "bump(hits)"}, {"cell_lent_sites", "func (c Counter) Inc() {"}, {"atomic_operations", "func (l Lock) TryLock() bool {"}},
		fails:   []string{"cell_data_of_moved", "cell_borrow_used_after_move", "cell_named_while_borrowed"},
	},
	{
		section: atomics,
		rule:    "Decision 15: the seven atomic operations are functions of package `unsafe` on an `unsafe.Ptr[T]`, each in a block and each sequentially consistent; `AtomicAdd` yields the sum, `AtomicAnd` and `AtomicOr` what was there, and `AtomicCompareAndSwap` whether it stored",
		runs:    []use{{"atomic_operations", "return unsafe.AtomicLoad(p)"}, {"atomic_operations", "unsafe.AtomicStore(p, v)"}, {"atomic_operations", "return unsafe.AtomicSwap(p, v)"}, {"atomic_operations", "return unsafe.AtomicCompareAndSwap(p, old, new)"}, {"atomic_operations", "println(\"and\", unsafe.AtomicAnd(unsafe.Addr(&f), 0b0110), f, \"or\", unsafe.AtomicOr(unsafe.Addr(&f), 0b1000_0001), f)"}, {"atomic_operations", "unsafe.AtomicAdd(unsafe.Addr(&g), 1)"}},
		fails:   []string{"atomic_outside_block", "atomic_on_no_pointer", "atomic_value_of_other_type", "atomic_load_dropped", "atomic_deferred", "atomic_as_value"},
	},
	{
		section: atomics,
		rule:    "Decision 15: `T` is an integer type of 8, 16, 32 or 64 bits that is a copy type, or a raw pointer type; the three operations that compute take integers only; a counter and a lock are built by hand from a cell and these",
		runs:    []use{{"atomic_operations", "unsafe.AtomicAdd(unsafe.Addr(&a), 1), unsafe.AtomicAdd(unsafe.Addr(&b), 2)"}, {"atomic_operations", "unsafe.AtomicSwap(at, py) == px"}, {"atomic_operations", "unsafe.AtomicStore(unsafe.Addr(&any), unsafe.Pointer(py))"}, {"atomic_operations", "return unsafe.AtomicCompareAndSwap(p, 0, 1)"}, {"atomic_operations", "var hits Counter"}},
		fails:   []string{"atomic_on_other_type", "atomic_arithmetic_on_pointer"},
	},
	{
		section: cFunctions,
		rule:    "Decision 16: `extern func` declares a C function at package level, without a receiver and type parameters",
		runs:    []use{{"extern_calls", "extern func abs(n c.int) c.int"}, {"extern_calls", "extern func free(p sink unsafe.Pointer)"}},
		fails:   []string{"extern_function_with_receiver", "extern_named_as_keyword", "extern_parameter_named_twice"},
	},
	{
		section: cFunctions,
		rule:    "Milestone 11: `extern blocking func` declares one that may wait. Its goroutine keeps the thread, and another one takes its place among those that run; a header does not say it, so the program declares such a function once more. One with a body is not declared so",
		runs:    []use{{"extern_blocking", "extern blocking func usleep(microseconds uint32) c.int"}, {"extern_blocking", "defer usleep(10)"}, {"extern_blocking", "f := usleep"}, {"go_blocking_functions", "waits(1, c.int(i+1)) != -1 || int(c.Errno()) != i+1"}, {"go_blocking_functions", "asks(answer, 100)"}, {"header_function_that_may_wait", "extern blocking func line_wait(l unsafe.Ptr[line.struct_line], most c.int) c.int"}},
		fails:   []string{"extern_blocking_without_func", "extern_blocking_function_with_a_body", "extern_blocking_in_another_place", "header_and_a_blocking_declaration"},
	},
	{
		section: cFunctions,
		rule:    "Milestone 11: a function of C that takes any number of arguments is declared with `...` alone behind its parameters, in `extern func`, in a `c.Func` and in a header. What a call passes there goes as what it is, so it has a type of C, and a constant is given one",
		runs:    []use{{"extern_any_number", "n := snprintf("}, {"extern_any_number", "var through c.Func[func(c.int, ...) c.double] = sum_of"}, {"extern_any_number", "with(through, 2, c.double(6), c.double(0.5))"}, {"header_function_that_cb_calls", "files.open(name.Ptr(), files.O_RDONLY, c.int(0))"}, {"header_structs", "shapes.joined(unsafe.Addr(&room[0]), 64, form.Ptr(), c.int(n), c.double(0.5))"}, {"header_structs", "println(shapes.total(0), shapes.total(3, c.int(1), c.int(2), int8(-7)))"}},
		fails:   []string{"extern_variadic", "extern_dots_behind_nothing", "extern_dots_with_a_name", "extern_arguments_behind_dots", "dots_without_a_type", "dots_without_a_type_in_a_literal", "dots_without_a_type_in_a_function_type", "extern_dots_with_a_type", "extern_dots_before_a_parameter", "extern_dots_twice", "dots_among_results", "extern_constants_behind_dots", "header_call_without_package_c"},
	},
	{
		section: cFunctions,
		rule:    "Milestone 11: a struct crosses by value, as an argument and as a result, where C has the same struct: it is copied, and each of its fields is of a type of C. Of a type of a header C knows the rest, also what comeback does not see",
		runs:    []use{{"extern_structs", "extern func grown(b Big, s Small, half float32) Big"}, {"extern_structs", "extern func each(n c.int, call c.Func[func(Shape, unsafe.Pointer) Shape], with unsafe.Pointer, from Shape) Shape"}, {"extern_structs", "extern func swap2(p Pair[int16]) Pair[int16]"}, {"header_structs", "println(shapes.read_odd(o, shapes.make_any(2.5)))"}, {"header_structs", "extern func of_pair(p Pair) Pair"}, {"header_structs_declared_over", "extern func next_entry(e Entry) Entry"}, {"header_structs_of_two_headers", "extern func drawn(p point.struct_point, c colour.colour, by c.double) Dot"}},
		fails:   []string{"extern_struct_that_c_does_not_have", "header_structs_that_do_not_cross", "c_function_with_another_struct", "extern_struct_with_closed_enum", "extern_enum_on_a_nearer_way", "extern_struct_that_is_written", "header_two_that_do_not_go_together", "extern_with_a_name_of_cb"},
	},
	{
		section: cFunctions,
		rule:    "Decision 16: an `extern` function is called inside a block, where it is called now and where the call is deferred; it is no function value of comeback",
		runs:    []use{{"extern_calls", "println(int(abs(-7)), int(labs(-8)), int(llabs(-9000000000)))"}, {"extern_calls", "defer free(unsafe.Pointer(p))"}, {"extern_calls", "memset(unsafe.Pointer(p), 65, 4)"}},
		fails:   []string{"extern_called_outside_block", "extern_called_in_declaration", "extern_deferred_outside_block", "extern_in_package_variable", "extern_of_other_package"},
	},
	{
		section: cFunctions,
		rule:    "`c.Func[F]` is the address of a function of C with the signature F, a raw pointer: the name of an `extern` function is a value of it, but for one that takes a value with a cleanup method over",
		runs:    []use{{"c_func", "f := abs"}, {"c_func", "table = [2]c.Func[func(c.int) c.int]{abs, toupper}"}, {"c_func", "t.next == unsafe.Null"}, {"c_func", "func first[F comparable](f sink F, g sink F) (F, bool) {"}, {"c_func", "deferred(release)"}, {"c_func", "println(small(), large())"}},
		fails:   []string{"extern_as_value", "c_func_and_function_value", "extern_passed_as_argument", "c_func_of_other_signature", "c_func_points_at_code"},
	},
	{
		section: cFunctions,
		rule:    "F is a function type that is written there, held to what a signature of C may name, with no modes, one result or none, and no `!`",
		runs:    []use{{"c_func", "seed    c.Func[func(c.uint)]"}, {"c_func", "next    c.Func[func(unsafe.Ptr[Table])]"}, {"c_func", "type Compare = c.Func[func(unsafe.Ptr[c.char], unsafe.Ptr[c.char]) c.int]"}},
		fails:   []string{"c_func_signature", "c_func_without_signature", "c_func_that_takes_any_number"},
	},
	{
		section: cFunctions,
		rule:    "A call through a `c.Func`, and a conversion that says of an address which function of C lies there, stand in an `unsafe` block",
		runs:    []use{{"c_func", "println(int(pick(true)(c.int(say(-5)))))"}, {"c_func", "defer f(p)"}, {"c_func", "defer s(-13)"}, {"c_func", "n := go f(-11)"}, {"c_func", "h := c.Func[func(unsafe.Pointer)](g)"}},
		fails:   []string{"c_func_called_outside_block", "c_func_converted_outside_block", "c_func_deferred_and_moved"},
	},
	{
		section: cFunctions,
		rule:    "Milestone 11: `extern func` with a body is a function that C calls. Its name is a value of a `c.Func`, and the program calls it as any other function, without a block. Its signature holds what a signature of C may name: no modes, no `...`, no `!` and one result or none",
		runs:    []use{{"called_by_the_c_library", "sort(&xs, downwards)"}, {"called_by_the_c_library", "return upwards(b, a)"}, {"called_by_the_c_library", "qsort(unsafe.Addr(&x[0]), 3, 4, upwards)"}, {"called_with_structs", "extern func grown(b Big, s Small, by c.int) Big {"}, {"header_called_with_what_c_hands_on", "into := unsafe.Ptr[found](data)"}, {"header_called_takes_over", "extern func keep(g sink Page, data unsafe.Pointer) c.int {"}, {"header_called_takes_over", "var f c.Func[func(c.int)] = reads"}},
		fails:   []string{"called_function_mode", "called_function_takes_dots", "called_function_results", "called_function_types", "called_function_with_receiver", "called_function_of_literal"},
	},
	{
		section: cFunctions,
		rule:    "Milestone 11: `//cb:symbol` gives a function that C calls a name for the C files of its package. One name belongs to one function, no name is one of the system, and what a header or a C file says of the function is held to what the program defines",
		runs:    []use{{"header_declares_what_another_package_has", "app \"lib/app.h\""}, {"header_called_by_its_name", "//cb:symbol app_wants"}, {"header_with_names_that_are_taken", "//cb:symbol range"}, {"header_called_with_types_c_keeps", "extern func rest(flags unsafe.Pointer, events unsafe.Pointer) c.int {"}, {"header_called_with_a_struct_in_itself", "extern func each(v h.struct_visitor) c.int {"}, {"header_called_by_its_name", "extern func each(n c.int) c.int {"}, {"header_called_by_its_name", "println(int(count.Times(3, each)))"}, {"called_with_structs", "//cb:symbol scaled"}},
		fails:   []string{"called_function_without_a_name_for_c", "called_function_that_nothing_has", "header_differs_from_a_function_of_another_file", "header_differs_from_a_function_of_another_package", "header_names_function_of_the_package_above", "called_function_named_as_the_system", "called_function_name_given_twice", "called_function_declared_too", "called_function_defined_in_c_too", "called_function_of_other_package", "header_called_function_differs", "header_called_function_differs_unseen", "header_function_that_two_headers_declare", "header_functions_that_nothing_asks_for", "header_functions_not_to_be_compared", "header_only_function_not_to_be_compared", "called_function_differs_from_c_file"},
	},
	{
		section:  cFunctions,
		rule:     "A function that C declares `_Noreturn` and the program writes ends the program where it returns, at the `return` or at its end, once its deferred calls have run. C says so in a header that the package imports, or in a C file that calls the function",
		runs:     []use{{"called_function_that_never_returns", "defer println(\"deferred\", log.name)"}, {"called_function_that_never_returns_returns_early", "return"}, {"header_called_function_never_returns", "fail(3)"}},
		onlyRuns: "right programs end such a function with a panic, or with a call that never returns, which cb does not know",
	},
	{
		section:  cFunctions,
		rule:     "A header may say the same of the function behind a pointer, wherever the pointer stands: a parameter, a field, an element of an array, what a function returns that C calls. A function that the program gives there by its name ends the program where it returns, and returns as any other does where it is given for another pointer. C has two addresses for it, which are one as a `c.Func`",
		runs:     []use{{"header_function_given_that_never_returns", "steps.steps_most(5, 2, tell, tell)"}, {"header_function_given_that_never_returns", "c.Func[func(c.int)](tell)"}, {"header_field_given_that_never_returns", "first.fail = ends"}, {"header_field_given_that_never_returns", "tell == first.fail"}, {"header_called_returns_what_never_returns", "return closes"}, {"header_ways_to_a_function_that_never_returns", "far.fail.Set(ends)"}, {"header_ways_to_a_function_that_never_returns", "*unsafe.Addr(&o.list[1]) = ends"}, {"header_ways_to_a_function_that_never_returns", "first.fail == known"}, {"header_ways_to_a_function_that_never_returns", "switch f {"}, {"header_one_function_at_two_addresses", "o == other, o != other"}, {"header_one_function_at_two_addresses", "names[o.fail]"}, {"header_one_function_at_two_addresses", "c.Func[func(c.int)](kept) == ends"}, {"header_one_function_at_two_addresses", "*unsafe.Add(unsafe.Addr(&o.list[2]), 1) = ends"}, {"header_one_function_at_two_addresses", "names[two.two_window(c.int(i))]"}, {"header_one_function_at_two_addresses", "unsafe.AtomicCompareAndSwap(at, ends, counts)"}, {"header_one_function_at_two_addresses", "replace(&o.fail, ends)"}, {"header_one_function_at_two_addresses", "extern func hand(f c.Func[func(c.int)]) c.int"}},
		onlyRuns: "right programs end such a function with a panic, or with a call that never returns, which cb does not know",
	},
	{
		section:  cFunctions,
		rule:     "Milestone 11: no panic leaves a function that C calls: the function recovers it, or the program ends (R21). C finds its thread, what it keeps for the thread, and the number of its last error as they were, also where the function waited. A number that the function sets with `c.SetErrno` is what C finds",
		runs:     []use{{"called_function_ends_by_panic", "return xs[int(n)]"}, {"called_function_recovers", "r = -10"}, {"go_called_functions_wait_for_each_other", "p.to <- (<-p.from or { -1 }) + 1"}, {"go_called_function_and_its_pins", "runtime.Unpin()"}, {"header_called_with_what_c_hands_on", "_ = close(-1)"}, {"header_error_set_for_c", "defer c.SetErrno(n + 1)"}, {"header_error_set_for_c", "unsafe { println(\"  inner\", a.asks(setsOne, n)) }"}},
		onlyRuns: "a panic is met when the program runs",
	},
	{
		section: cFunctions,
		rule:    "Milestone 11: a function of C calls whatever C can know: a package variable that such a function names is not lent for writing to a function that calls C, and one that has no value yet ends the program where C calls the function",
		runs:    []use{{"called_function_runs_a_value", "weighed = Sum(3, func(n int) int { return weights[n] })"}, {"called_function_runs_a_value", "return c.int(v.each(int(n)))"}, {"called_function_once_the_values_are_there", "seen += ask(3)"}, {"called_function_before_the_values", "var early = ask(5)"}, {"called_function_before_the_values", "var late = ask(200)"}},
		fails:   []string{"called_function_names_lent_variable", "called_function_named_for_c_names_lent_variable"},
	},
	{
		section: cFunctions,
		rule:    "Decision 16: the name is the C symbol, and export by its first letter applies as written: a package declares the functions it calls and exports functions of comeback around them",
		runs:    []use{{"extern_in_package", "libc.Atoi(\"42\")"}, {"extern_calls", "func Len(s string) int {"}},
		fails:   []string{"extern_of_other_package"},
	},
	{
		section: cFunctions,
		rule:    "Decision 16: a mode on a parameter is written on a raw pointer only and checks nothing: the argument is the pointer, written without `&`",
		runs:    []use{{"extern_calls", "extern func realloc(p sink unsafe.Pointer, n c.size_t) unsafe.Pointer"}, {"extern_calls", "extern func memcpy(dst inout unsafe.Pointer, src unsafe.Pointer, n c.size_t) unsafe.Pointer"}, {"extern_calls", "free(unsafe.Pointer(grown))"}},
		fails:   []string{"extern_mode_on_number", "extern_argument_borrowed", "extern_argument_borrowed_for_number"},
	},
	{
		section: cFunctions,
		rule:    "Decision 17: the types of C are package `c`, held by cb as `unsafe` is; each is a defined type of its own at the width the target's C gives it",
		runs:    []use{{"c_pointer_types", "var a c.intptr_t = -4"}, {"c_pointer_types", "type Offset c.ptrdiff_t"}, {"c_strings", "back := []c.char(\"hey\")"}, {"c_strings", "string(cs), string(bs), string(ss), string(us)"}, {"c_types", "var n c.int = 21"}, {"c_types", "unsafe.Sizeof(c.long(0)) == unsafe.Sizeof(p)"}, {"c_types", "int(c.ushort(s))"}},
		fails:   []string{"c_type_mixed_with_int", "c_types_mixed", "c_name_not_in_package", "c_name_misspelt", "c_method", "unsafe_name_not_in_package", "unsafe_import_not_used", "string_of_c_numbers"},
	},
	{
		section: cFunctions,
		rule:    "Decision 18: an `extern` signature names the types of package `c`, raw pointers, `bool` (milestone 11, choice 16) and the numbers whose width the name fixes, a defined type over one of them included, with one result or none; everything else is an error that says what to write",
		runs:    []use{{"extern_bool", "extern func both(a bool, b Flag) bool"}, {"extern_calls", "extern func llabs(n c.longlong) c.longlong"}, {"extern_calls", "extern func htons(n c.ushort) c.ushort"}, {"extern_calls", "extern func sqrt(x float64) float64"}, {"extern_calls", "extern func floorf(x c.float) c.float"}, {"extern_calls", "extern func strtol(s unsafe.Ptr[c.char], end unsafe.Ptr[unsafe.Ptr[c.char]], base c.int) c.long"}, {"extern_calls", "extern func close(fd Fd) c.int"}},
		fails:   []string{"extern_parameter_int", "extern_parameter_uint", "extern_parameter_string", "extern_parameter_slice", "extern_parameter_array", "extern_parameter_owning_pointer", "extern_parameter_function", "extern_parameter_interface", "extern_parameter_map", "extern_result_optional", "extern_result_fails", "extern_two_results", "extern_argument_of_other_type", "extern_parameter_uintptr"},
	},
	{
		section: cFunctions,
		rule:    "Milestone 11: a type with a cleanup method, over a number or a raw pointer, is a `sink` parameter of an `extern` function: the call ends the value, and the method does not run. In any other mode, and as a result, the signature names the type under it",
		runs:    []use{{"extern_takes_over", "extern func free(p sink Block)"}, {"extern_takes_over", "extern func abs(n sink Number) c.int"}, {"extern_takes_over", "defer free(b)"}, {"extern_takes_over", "b = Block(realloc(b, 100))"}, {"extern_takes_over", "//cb:symbol free"}},
		fails:   []string{"extern_closed_enum_taken_over", "extern_borrow_of_what_is_taken_over", "extern_parameter_with_cleanup", "extern_result_with_cleanup", "extern_value_used_after_taken", "extern_takes_over_in_cleanup"},
	},
	{
		section: cFunctions,
		rule:    "Decision 19: two declarations of one symbol pass the same values, in whatever types they write them; `main` and the names cb keeps for itself are not declared; a declaration that no call uses asks the linker for nothing (a symbol the linker does not find is E0308, held by the tests of the build driver)",
		runs:    []use{{"extern_in_package", "extern func strlen(s unsafe.Pointer) c.ulong"}, {"extern_calls", "extern func a_function_that_no_library_has(n c.int) c.int"}},
		fails:   []string{"extern_declared_in_two_ways", "extern_declared_twice", "extern_main", "extern_main_void", "extern_init", "extern_environ", "extern_stdout", "extern_stack_low", "extern_executable_start"},
	},
	{
		section: cFunctions,
		rule:    "Decision 19 and critique, finding 8: a program may declare a function that the support routines of cb call, with the values they pass; the module then holds one declaration, the one of the routines",
		runs:    []use{{"extern_calls", "extern func write(fd c.int, p unsafe.Ptr[byte], n c.size_t) c.ssize_t"}, {"extern_calls", "extern func free(p sink unsafe.Pointer)"}},
		fails:   []string{"extern_differs_from_runtime", "extern_flush_differs_from_runtime", "extern_differs_from_package_runtime", "extern_variadic_in_runtime"},
	},
	{
		section: cFunctions,
		rule:    "Milestone 11: `c.NewText(s)` copies a string for C, with a zero byte behind it, and returns an error for a string with one inside; the `c.Text` owns the copy, and `Ptr` gives its address. `c.String(p)` copies the text at a `char *`, needs a block, and is none for a null pointer. A message about a string and a raw pointer names them",
		runs:    []use{{"c_text", "text := c.NewText(s) or return"}, {"c_text", "println(\"zero byte at\", err.At, \"of\", len(s))"}, {"c_text", "return c.String(found)"}, {"c_text", "c.String(nothing) == none"}, {"c_text", "kept := entries[1].name.Ptr()"}, {"c_text", "(c.NewText(\"a\") or { return }).Ptr()"}},
		fails:   []string{"c_string_outside_block", "c_text_by_conversion", "c_text_for_its_address", "c_text_in_signature", "c_name_from_cgo", "c_habits_from_cgo", "c_addresses_of_what_has_none", "import_of_cgo", "import_of_cgo_in_a_module", "variable_named_c_not_declared", "c_function_of_package_c", "extern_argument_string", "extern_result_string", "raw_pointer_to_string", "import_of_c_missing"},
	},
	{
		section: cFunctions,
		rule:    "Decision 20: `c.Errno()` yields the number of the last error of C as a `c.int`, takes no argument, is called only and needs no block",
		runs:    []use{{"c_errno", "return Errno{code: c.Errno()}"}, {"c_errno", "bad := c.Errno()"}, {"c_errno", "println(c.Errno() == bad)"}},
		fails:   []string{"c_errno_with_argument", "c_errno_as_value", "c_errno_assigned_to_int"},
	},
	{
		section:  cFunctions,
		rule:     "Decision 21: a struct of C types is laid out as C lays out the same declaration, so that a pointer to one is given to C",
		runs:     []use{{"c_types", "unsafe.Offsetof(h.flags), unsafe.Offsetof(h.size)"}, {"c_struct_layout", "println(int(unsafe.Offsetof(m.tag)), int(unsafe.Offsetof(m.count)), int(unsafe.Offsetof(m.flag)), int(unsafe.Offsetof(m.weight)), int(unsafe.Offsetof(m.last)))"}, {"c_struct_layout", "println(int(writev(1, unsafe.Addr(&pieces[0]), 2)))"}, {"c_struct_layout", "memcpy(unsafe.Pointer(unsafe.Addr(&to)), unsafe.Pointer(unsafe.Addr(&from)), c.size_t(unsafe.Sizeof(from)))"}},
		onlyRuns: "a layout is a fact about every struct, and no program is refused by it",
	},
	{
		section:   directives,
		rule:      "Decision 22: a directive is a `//cb:` comment directly above a declaration, after its doc comment; one that is unknown, misplaced or misused is an error; `//cb:nopreempt` is for the packages that come with cb, and no program may write it",
		fails:     []string{"directive_unknown", "directive_unknown_far", "directive_inside_function", "directive_behind_a_statement", "directive_for_the_packages_of_cb", "directive_build", "directive_near_one_not_built"},
		onlyFails: "the directives that a program writes, `//cb:build`, `//cb:link` and `//cb:symbol`, are rules of their own",
	},
	{
		section: directives,
		rule:    "Milestone 11, decision 18: `//cb:link` above the import of `c` or of a header, also inside of a group, names the libraries of C that the program is linked with: names only, and no flag and no path (a library that the linker does not find is E0310, held by TestLibraries)",
		runs:    []use{{"link_library", "//cb:link m"}},
		fails:   []string{"directive_link_misused", "directive_link_misspelled"},
	},
	{
		section: directives,
		rule:    "Milestone 11, decision 19: `//cb:symbol` above an `extern` function says which function of C it is, so that one whose name is a keyword can be declared, and one function may have several names; the rules of a symbol hold for the one that is given",
		runs:    []use{{"link_library", "//cb:symbol select"}, {"link_library", "extern func Magnitude(n c.int) c.int"}, {"link_library", "extern func distance(n int32) int32"}, {"link_library_other_types", "//cb:link m"}},
		fails:   []string{"directive_symbol_misused", "extern_named_as_keyword", "extern_keyword_below_symbol", "extern_symbol_reserved", "extern_symbol_in_two_ways"},
	},
	{
		section: directives,
		rule:    "Milestone 11, decision 17: the `.c` files in the directory of a package are compiled with it, those for the system and the processor of the target; they read the files of the program and the headers of the system, hold no assembly and no option for the linker, define no name that the rest of the program has, and what they define is compared with its declaration",
		runs:    []use{{"c_files_beside_the_system", "println(parser.Parse())"}, {"c_file_with_weak_function", "println(int(größe(20)), int(fallback()))"}, {"c_files_in_packages", "extern func mixed(a c.schar, b c.uchar, s c.short, u c.ushort, l c.long, x c.longlong, f c.float, d c.double) c.double"}, {"c_files_in_packages", "println(calc.Area(6, 7), calc.Calls(), calc.System())"}},
		fails: []string{"c_file_with_mistakes", "c_file_with_header_that_is_not_there", "c_file_reads_elsewhere", "c_file_holds_assembly", "c_symbol_defined_twice", "c_symbol_in_a_file_that_both_include", "extern_differs_from_c_file", "c_file_in_package_without_extern", "c_file_with_a_name_that_is_refused",
			"c_file_reads_by_macro", "c_file_with_line_directive", "c_symbol_of_the_system", "c_symbol_taken_from_the_system", "c_function_called_in_another_way",
			"c_file_embeds_a_missing_file", "c_symbol_with_a_version", "c_symbol_of_the_compiler", "c_symbol_that_clang_calls"},
	},
	{
		section: cHeaders,
		rule:    "Milestone 11, decisions 1 and 2: an import whose path ends in `.h` is a header of C, under a name that the program gives it; its members are written as C writes them, those of a struct, a union or an enum with the word before them, and a word of comeback with a `_` behind it; they are used as what a program declares by hand",
		runs:    []use{{"header_c_library", "str \"string.h\""}, {"header_c_library", "var when time.struct_tm"}, {"header_with_names_of_comeback", "names.select_(unsafe.Addr(&m))"}, {"header_with_names_of_comeback", "m.type__ = 5"}},
		fails:   []string{"header_without_name", "header_not_used", "header_name_misspelt", "header_function_outside_block", "header_function_without_library", "header_inline_function_without_file", "header_name_that_is_a_keyword", "header_holds_the_function", "header_defines_a_variable"},
	},
	{
		section: cHeaders,
		rule:    "Milestone 11, decision 3: a header is one of the system, or one below the folder of the package, written as a path from there; it reads the files of the program and the headers of the system, and clang has to understand it",
		runs:    []use{{"header_of_a_package", "import visitor \"visitor.h\""}, {"header_that_counts_a_text", "h \"app.h\""}, {"header_c_library", "errno \"errno.h\""}},
		fails:   []string{"header_with_wrong_path", "header_not_found", "header_in_other_case", "header_that_clang_refuses", "header_left_open", "header_reads_elsewhere"},
	},
	{
		section: cHeaders,
		rule:    "Milestone 11, decision 4: each declaration of C becomes one of comeback with the size and the places that it has in C; a type that only C can make stands behind a raw pointer; what comeback has no way to write is refused where it is used, and all else in the header can be used",
		runs:    []use{{"header_layouts", "nested.p.a, nested.b.c, nested.q[2].b, nested.in.n = 1, 2, 3.5, 4"}, {"header_layouts", "println(int(f.n), int(*lay.data_of(f)))"}, {"header_of_a_package", "at unsafe.Ptr[shapes.book]"}, {"header_of_a_package", "println(int(shapes.twice(21)), float64(shapes.half(3)))"}, {"header_with_names_of_comeback", "println(int(next(41)))"}, {"header_that_takes_names", "println(int(taken.joined(unsafe.Addr(&halves))))"}},
		fails:   []string{"header_names_that_do_not_cross", "header_names_that_change_with_their_place", "header_type_that_only_c_makes", "header_types_in_a_higher_place", "header_types_mixed"},
	},
	{
		section: cHeaders,
		rule:    "Milestone 11: a field that C has at any address, as in a packed struct, is read and written whole by its name, with the methods `Get` and `Set` of a type that holds its bytes; it is never lent as the value",
		runs:    []use{{"header_packed_fields", "(*r).count.Set((*r).count.Get() + 1)"}, {"header_packed_fields", "inner := (*r).inner.Get()"}, {"header_packed_fields", "twice := (*r).twice.Get()"}, {"header_layouts", "rows.number[2].Set(0x01010101)"}},
		fails:   []string{"header_packed_fields_misused", "header_packed_fields_in_expressions"},
	},
	{
		section: cHeaders,
		rule:    "Milestone 11: another name that C has for `void` is a type of its own, which stands behind a raw pointer only, unless the name says `void` itself; a function that returns such a name returns nothing",
		runs:    []use{{"header_types_that_stand_for_void", "type Handle unsafe.Ptr[q.Easy]"}, {"header_types_that_stand_for_void", "var s unsafe.Ptr[q.Simple] = again"}, {"header_types_that_stand_for_void", "var p unsafe.Pointer = both"}},
		fails:   []string{"header_types_that_stand_for_void_misused"},
	},
	{
		section: cHeaders,
		rule:    "Milestone 11: what comeback does not see of a type of C is never passed over in silence; a type with such a part, and a union, has no `==` and is no key of a map, and a type that only C makes is no type argument, since a function that is written for every type may make a value of it",
		runs:    []use{{"header_layouts", "bits.c, bits.d = 3, 4"}, {"header_layouts", "var number lay.union_u8"}},
		fails:   []string{"header_types_without_equality", "header_type_argument_that_only_c_makes"},
	},
	{
		section: cHeaders,
		rule:    "Milestone 11, decision 5: a macro that stands for a number or for a text is a constant without a type, and so is a member of an enum without a name; a macro that names something else is that. One that stands for an address which C writes as a number is a value of the type that C gives it, and is no place; one that means something else wherever or whenever it is read is none",
		runs:    []use{{"header_macros_of_addresses", "if p == store.MAP_FAILED {"}, {"header_macros_of_addresses", "var usual = store.STORE_TRANSIENT"}, {"header_c_library", "println(limits.INT_MAX, limits.CHAR_BIT, errno.ENOENT > 0, stdlib.EXIT_FAILURE, math.M_PI)"}, {"header_with_names_of_comeback", "println(names.TEXT)"}},
		fails:   []string{"header_names_that_do_not_cross", "header_macro_of_an_address_misused"},
	},
	{
		section: cHeaders,
		rule:    "Milestone 11, choice 11: a type that two headers have in the same way is one type, also in two packages; two functions of one name are one function, which all headers and declarations have to have in the same way",
		runs:    []use{{"headers_that_share_types", "println(int(more.node_use(unsafe.Addr(&p), n)), int(more.wide_sum(unsafe.Addr(&w))))"}},
		fails:   []string{"header_types_mixed", "header_and_other_declarations"},
	},
	{
		section: sinkMethods,
		rule:    "Decision 23: an interface lists a method as `sink M()`, and a type implements it with any receiver mode, since `sink` grants the most; a method that asks for more than an interface grants does not fit it, between two interfaces too, and a method with a `sink` receiver that an embedded field has is not a method of the outer type",
		runs:    []use{{"sink_interface_receivers", "func (f sink File) Close() {"}, {"sink_interface_receivers", "func (p Pipe) Close() {"}, {"sink_interface_receivers", "func (s inout Sock) Close() {"}, {"sink_interface_receivers", "var h Closer = Wrapped{"}, {"sink_interface_forms", "var w Closer = u"}},
		fails:   []string{"sink_receiver_where_interface_reads", "sink_receiver_where_interface_changes", "sink_interface_stored_in_one_that_reads", "sink_interface_narrowed_to_inout", "sink_interface_method_from_embedded_field", "sink_method_from_embedded_field_where_interface_reads", "sink_receiver_in_named_union"},
	},
	{
		section: sinkMethods,
		rule:    "Decision 23: a call consumes the interface value, and is allowed where the value may be moved from, by the test of a `sink` method of a struct: a whole local or a `sink` parameter, a field of one, what a pointer owns, in `defer` and in a function literal that owns the value; never through a value that is only lent, borrowed, or held by a slice, a loop or a package",
		runs:    []use{{"sink_interface_receivers", "c.Close()"}, {"sink_interface_forms", "defer a.Shut()"}, {"sink_interface_forms", "shut := func(s sink Shutter) {"}, {"sink_interface_forms", "Closer(File{tok: Token{id: 8}, name: \"t\", data: []int{1, 2}}).Close(8)"}, {"sink_interface_places", "b.second.Close()"}, {"sink_interface_places", "p.Close()"}, {"sink_interface_method_in_deferred_literal", "defer func() { c.Close() or { println(\"failed\") } }()"}},
		fails:   []string{"sink_interface_method_on_lent_value", "sink_interface_method_on_inout_parameter", "sink_interface_method_on_element", "sink_interface_method_on_loop_variable", "sink_interface_method_in_literal", "sink_interface_method_on_package_variable", "sink_interface_method_in_loop", "sink_interface_method_while_borrowed", "sink_union_method_on_lent_value"},
	},
	{
		section: sinkMethods,
		rule:    "Decision 23: nothing holds the value after the call, on any way through the function: a use of it is a use after a move, and what was not consumed on a way is freed there",
		runs:    []use{{"sink_interface_places", "pick(false)"}, {"sink_interface_receivers", "println(k.Name())"}},
		fails:   []string{"sink_interface_value_used_after_call", "sink_interface_value_used_in_argument", "sink_interface_value_used_after_branch", "sink_interface_field_used_after_call", "sink_union_value_used_after_call", "sink_interface_value_used_after_defer"},
	},
	{
		section: sinkMethods,
		rule:    "Decision 23: such a method has no method value, which could be called twice, and a `defer` of it gets no way to drop its error",
		runs:    []use{{"sink_interface_forms", "a.Close(next(&n)) or return"}, {"sink_interface_forms", "defer b.Shut()"}},
		fails:   []string{"sink_interface_method_as_value", "sink_interface_method_deferred_with_error"},
	},
	{
		section:  sinkMethods,
		rule:     "Finding 2: the entry of a method listed as `sink` in a method table always consumes the value: it moves it into a `sink` receiver, and for any other receiver it calls and then frees the whole value, the outer one for a method of an embedded field; the caller frees the box and nothing else; for a copy type and a move type, held in the word and in a box, and on a union by the method of the member it holds",
		runs:     []use{{"sink_interface_receivers", "var d Closer = Small{tok: Token{id: 4}}"}, {"sink_interface_receivers", "var e Closer = Tiny{tok: Token{id: 5}}"}, {"sink_interface_receivers", "var f Closer = Code(6)"}, {"sink_interface_receivers", "var g Closer = Label{"}, {"sink_interface_forms", "var h Handle = File{"}, {"sink_interface_forms", "var p Handle = Pipe{"}, {"sink_interface_forms", "defer c.Shut()"}},
		onlyRuns: "the rule is about what a correct program does, under the sanitizer with its leak check; the verifier holds the form of the call (`TestVerifyHoldsAConsumingCallToItsForm`, `TestAConsumedValueIsGone`) and `TestAMethodListedAsSinkConsumesTheValue` reads the entries in the module",
	},
	{
		section:  exitTest,
		rule:     "The exit programs: a growable vector of a move type and a doubly linked list, each a package on `malloc` and `free` whose user writes no block; a safe `Write` over the `write` of C, with its error; and a counter made from a cell and the atomic operations, held in a package variable",
		runs:     []use{{"unsafe_vector", "v.Update(3, func(r inout vec.Record) {"}, {"unsafe_vector", "v.Push(vec.Record{Name: names[i], Tags: tags(i)})"}, {"unsafe_list", "if gone := l.Remove(\"c\") {"}, {"unsafe_list", "l.EachBack(func(e list.Entry) {"}, {"unsafe_stdout", "func Write(fd int, p []byte) int ! Errno {"}, {"unsafe_stdout", "return Errno(c.Errno())"}, {"unsafe_counter", "return unsafe.AtomicAdd(p, d)"}, {"unsafe_counter", "var requests = Counter{name: \"requests\"}"}},
		onlyRuns: "the programs are what the milestone is for, and each rule they lean on has its must-fail cases under its decision; `TestTheExitProgramsKeepTheirBlocksInside` holds that the packages do the unsafe work and that `main` does none",
	},
}

// pending lists the must-fail cases of forms that a later stage of milestone 6 brings
// to life: each is a gate that the stage replaces with the cases of its decision.
var pending = []string{}

// unsafeNamed returns the must-fail cases that the table of milestone 6 names. The
// tables of the earlier milestones leave them to it: a case such as a raw pointer
// compared with `none` has a code of an earlier family and is about this milestone.
func unsafeNamed() map[string]bool {
	named := map[string]bool{}
	for _, r := range unsafeRules {
		for _, name := range r.fails {
			named[name] = true
		}
	}
	for _, name := range pending {
		named[name] = true
	}
	return named
}

// TestEveryDecisionOfMilestone6HasItsCases holds the table to the tree: every decision
// has a program that runs by it and one that must fail, or says why not, and every
// must-fail case of the families E10xx (`unsafe`) and E11xx (`extern`, package `c`,
// directives) belongs to a decision.
func TestEveryDecisionOfMilestone6HasItsCases(t *testing.T) {
	named, _ := checkRules(t, unsafeRules)
	for _, name := range pending {
		named[name] = true
	}
	paths, err := filepath.Glob("fail/*.err")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range paths {
		expected, _ := readCase(path)
		m := errorHeader.FindStringSubmatch(expected)
		if m == nil || m[1] < "E1000" || m[1] >= "E1200" {
			continue
		}
		name := strings.TrimSuffix(filepath.Base(path), ".err")
		// A case about a `//cb:build` line belongs to milestone 7, and one about an
		// unsafe operation in the header of a loop of milestone 8 to that milestone.
		if !named[name] && !enumNamed()[name] && !panicNamed()[name] && !genericNamed()[name] {
			t.Errorf("the must-fail case %s (%s) belongs to no decision of the table of milestone 6", name, m[1])
		}
	}
}

// TestTheExitProgramsKeepTheirBlocksInside holds the point of the vector and of the
// list: all that the compiler cannot check is inside the package, behind functions
// that are safe to call, so the program that uses the package names `unsafe` nowhere.
// It also holds the packages to the forms the plan asks of them, so that a later
// rewrite cannot turn either into a program that no longer tests raw storage.
func TestTheExitProgramsKeepTheirBlocksInside(t *testing.T) {
	cases := []struct {
		main, pkg string
		forms     []string
	}{
		{"run/unsafe_vector/main.cb", "run/unsafe_vector/vec/vec.cb", []string{"extern func malloc(", "extern func realloc(", "extern func free(", "unsafe.Write(unsafe.Add(to, i), unsafe.Read(unsafe.Add(v.data, i)))", "func (v inout Vector) cleanup() {", "func (v inout Vector) Pop() Record? {", "func (v Vector) At(i int, do func(r Record)) {"}},
		{"run/unsafe_list/main.cb", "run/unsafe_list/list/list.cb", []string{"extern func malloc(", "extern func free(", "prev: prev, next: next", "whole := unsafe.Read(n)", "func (l inout List) cleanup() {", "func (l inout List) Remove(key string) Entry? {", "func (l List) EachBack(do func(e Entry)) {"}},
	}
	for _, tc := range cases {
		main, ok := readCase(tc.main)
		if !ok {
			t.Errorf("no exit program %s", tc.main)
			continue
		}
		if strings.Contains(main, "unsafe") {
			t.Errorf("%s names `unsafe`: the program that uses the package must need no block", tc.main)
		}
		pkg, ok := readCase(tc.pkg)
		if !ok {
			t.Errorf("no package %s", tc.pkg)
			continue
		}
		for _, form := range tc.forms {
			if !strings.Contains(pkg, form) {
				t.Errorf("%s no longer holds %q", tc.pkg, form)
			}
		}
	}
}
