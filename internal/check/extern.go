package check

import (
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/rtir"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

// This file holds `extern func`: the declaration of a function that is written in C.
//
// Such a function has a name, which is its symbol in C letter for letter unless the
// directive `//cb:symbol` gives another one, and a signature, and nothing else. The signature names only types that C has too: the
// types of package `c`, raw pointers, and the numbers whose width the name fixes. The
// compiler believes the declaration: nothing can check it against the C function, so a
// call is one of the operations that only an `unsafe` block may hold, and the function
// is called only, never a value.
//
// One symbol is one function for the linker, so every declaration of a symbol in the
// program passes the same values, and one of a function that the support routines of
// cb call themselves passes the values they pass.

// externWord returns where the word `extern` of a declaration is written.
func (c *checker) externWord(decl int32) source.Span {
	at := c.tree.Node(decl).Span.Start
	return source.Span{Start: at, End: at + len("extern")}
}

// symbolOf returns the name that an `extern` function has in C, and where the declaration
// writes it: behind the directive `//cb:symbol`, or as the name of the function.
func (c *checker) symbolOf(decl int32) (string, source.Span) {
	for _, d := range c.tree.DirectivesOf(decl) {
		if words, spans := d.Words(c.tree.File); d.Name == "symbol" && len(words) == 1 {
			return words[0], spans[0]
		}
	}
	name := c.tree.Node(decl).A
	return c.tree.Name(name), c.span(name)
}

// externReserved reports an `extern` declaration of a name that no program can
// declare, and says whether it did: `main`, which every program has, `init`, which is
// no name in comeback, and what the module of every program holds under a name of C.
func (c *checker) externReserved(decl int32) bool {
	n := c.tree.Node(decl)
	name, at := c.symbolOf(decl)
	if own := c.tree.Name(n.A); own == "_" || own == "init" || own == "main" {
		name, at = own, c.span(n.A)
	}
	d := diag.Diagnostic{
		Code:    diag.ExternReserved,
		Message: "`" + name + "` cannot be declared with `extern`",
		Primary: diag.Label{Span: at},
		Related: []diag.Label{{Span: c.externWord(decl), Text: "`extern` declares a function that is written in C"}},
	}
	if c.at >= 0 && c.info.Packages[c.at].Header != "" {
		d.Message = "`" + name + "` is a function of C that no program can call"
		d.Related = []diag.Label{}
	}
	switch name {
	case "main":
		d.Primary.Text = "every program has a `main` of its own under this name"
		d.Notes = []string{"the system starts a program in the C function `main`, which cb writes for every program around the `main` of comeback: a second function of that name cannot be linked"}
	case "__main_void":
		d.Primary.Text = "cb writes a function of this name where it builds for WebAssembly"
		d.Notes = []string{"a module of WebAssembly starts in the C function `__main_void`, which cb writes for every program around the `main` of comeback: a second function of that name cannot be linked, so no program declares one, whatever it is built for"}
	case "__stack_low":
		d.Primary.Text = "a module of WebAssembly has a variable of this name, which cb reads"
		d.Notes = []string{"the linker of WebAssembly gives every module the variable `__stack_low`, the low end of its stack, and the support routines of cb read it to report a stack overflow: a function under the same name cannot be linked, so no program declares one, whatever it is built for"}
	case "__executable_start", "_mh_execute_header":
		d.Primary.Text = "the linker marks a place in memory with this name, and no function"
		d.Notes = []string{"`" + name + "` is where a program starts in memory: a call of it would run what lies there, which is no function, so no program declares one, whatever it is built for"}
	case "_Unwind_RaiseException", "_Unwind_Resume", "_Unwind_Resume_or_Rethrow", "_Unwind_ForcedUnwind":
		if c.at >= 0 && c.info.Packages[c.at].Held {
			return false
		}
		d.Primary.Text = "every panic goes up the stack through this function, and nothing else does"
		d.Notes = []string{"the cleanups on the way read what the runtime of cb wrote about the panic, and one that a program raises by itself would have nothing of that"}
		d.Help = []string{"call `panic`, which a deferred function can `recover` from"}
	case "init":
		d.Primary.Text = "`init` is no name that code can call"
		d.Notes = []string{"in comeback `init` names the functions of a package that run by themselves before `main`: nothing can call one, so a C function of that name could not be called either"}
	case "_":
		d.Primary.Text = "`_` is no name that code can call"
		d.Notes = []string{"the name of an `extern` function is the name the function has in C, letter for letter, or another one below the directive `//cb:symbol`; it is what the program calls the function by"}
	default:
		if own := namedByC(name); own != "" {
			d.Primary.Text = "names that begin with `" + own + "` belong to cb"
			d.Notes = []string{"cb writes functions of C under such names, around the calls that only C can make: a second function of that name cannot be linked"}
			break
		}
		if !rtir.Reserved(name) {
			return false
		}
		d.Primary.Text = "the C library has a variable of this name, and no function"
		d.Notes = []string{"`" + name + "` is no function in C: a call of it would run what the variable holds, which is no code"}
	}
	c.report(d)
	return true
}

// namedByC returns how the names of the functions that cb writes in C begin, for one that begins so.
func namedByC(name string) string {
	for _, own := range []string{"cb_passes_", "cb_address_", "cb_form_"} {
		if strings.HasPrefix(name, own) {
			return own
		}
	}
	return ""
}

// importsUsed notes the packages that a part of a refused declaration names, so that their imports do
// not count as unused: one mistake, one message.
func (c *checker) importsUsed(node int32) {
	n := c.tree.Node(node)
	if n.Kind == syntax.NodeSelector && c.tree.Node(n.A).Kind == syntax.NodeIdent {
		c.refusedUses = append(c.refusedUses, n.A)
	}
	for _, child := range c.tree.Children(node) {
		c.importsUsed(child)
	}
}

// usedInRefused reports whether a refused declaration of the file of an import names the package.
func (c *checker) usedInRefused(spec int32, name string) bool {
	file := c.tree.File.Index(c.span(spec).Start)
	for _, use := range c.refusedUses {
		if c.tree.Name(use) == name && c.tree.File.Index(c.span(use).Start) == file {
			return true
		}
	}
	return false
}

// externSignature checks the signature of an `extern` function, after its types were
// resolved: each parameter and the one result name a type that C has, a mode stands on
// a raw pointer only, and the symbol is declared with the same values wherever the
// program declares it. A parameter or result that is refused is left with no type, so
// that a call says nothing about it a second time.
func (c *checker) externSignature(fi int32) {
	T := &c.info.Types
	f := c.info.Funcs[fi]
	decl := c.tree.Node(f.Decl)
	sig := c.tree.Node(decl.B)
	sound := true
	// An `extern` function has no body, whose scope is where the parameters of
	// another function meet: two of one name are found here.
	named := map[string]int32{}
	for _, p := range f.Params {
		o := c.info.Objects[p]
		if o.Name == "_" || o.Name == "" || o.Ident == 0 {
			continue
		}
		if first, twice := named[o.Name]; twice {
			c.report(diag.Diagnostic{
				Code:    diag.Redeclared,
				Message: "`" + o.Name + "` is declared twice",
				Primary: diag.Label{Span: c.span(o.Ident), Text: "declared again here"},
				Related: []diag.Label{{Span: c.span(c.info.Objects[first].Ident), Text: "first declared here"}},
				Notes:   []string{"the parameters of a function have a name each, also where the function is one of C and nothing reads them"},
				Help:    []string{"give one of the two a different name"},
			})
			continue
		}
		named[o.Name] = p
	}
	at := 0
	for i := 0; i < c.tree.ListLen(sig.A); i++ {
		group := c.tree.ListAt(sig.A, i)
		g := c.tree.Node(group)
		refused := false
		t := c.info.Objects[f.Params[at]].Type
		switch {
		case g.Flag&syntax.FlagVariadic != 0:
			c.typedDots(diag.BadExtern, sig.A, i)
			refused = true
		case t == types.Invalid:
			refused = true
		case takesOver(T, g, t) && c.enumInside(t, 0) == types.Invalid:
			// The type has a cleanup method, and the call ends the value: C has it now.
		case !c.externType(g.B, t, "the `extern` function `"+f.Name+"`", "a parameter"):
			refused = true
		case g.Flag&(syntax.FlagInout|syntax.FlagSink) != 0 && !T.IsRaw(t):
			word := pick(g.Flag&syntax.FlagInout != 0, "inout", "sink")
			d := diag.Diagnostic{
				Code:    diag.ExternMode,
				Message: "a parameter of type `" + c.typeName(t) + "` of the `extern` function `" + f.Name + "` cannot be `" + word + "`",
				Primary: diag.Label{Span: c.modeSpan(group), Text: "a mode stands on a raw pointer, and `sink` on a type with a cleanup method as well"},
				Notes:   []string{"a function of C gets a copy of every argument. On a raw pointer `sink` says that the function takes over what the pointer points at, and `inout` that it writes there: the word is for the reader, and the compiler checks nothing by it. On a " + pick(T.CStruct(t), "struct", "number") + " it would say nothing"},
				Fixes:   []diag.Fix{{Span: c.modeSpan(group), Replacement: "", Text: "remove `" + word + "`"}},
			}
			if word == "inout" {
				// Without the word the call would pass a copy, where C most likely takes an address.
				u := c.unsafeName()
				d.Fixes = []diag.Fix{}
				d.Help = []string{
					"where the C function writes through a pointer there, declare `" + u + ".Ptr[" + c.typeName(t) + "]`, and pass `" + u + ".Addr(&v)`",
					"where it takes the " + pick(T.CStruct(t), "struct", "number") + " itself, remove `inout`",
				}
			}
			c.report(d)
		}
		for k := 0; k < max(c.tree.ListLen(g.A), 1); k++ {
			o := c.info.Objects[f.Params[at]]
			// The argument is the pointer or the number either way, written as it is.
			o.Mode, o.Whole = types.ModeDefault, false
			if !refused && takesOver(T, g, t) {
				o.Mode = types.ModeSink
			}
			if refused {
				o.Type = types.Invalid
			}
			c.info.Objects[f.Params[at]] = o
			at++
		}
		sound = sound && !refused
	}
	if sig.C != 0 {
		c.report(diag.Diagnostic{
			Code:    diag.ExternResult,
			Message: "the `extern` function `" + f.Name + "` cannot fail with `!`",
			Primary: diag.Label{Span: c.span(sig.C), Text: "a function of C returns one value, and no error beside it"},
			Notes:   []string{"C reports a failure through the value it returns, often -1 or a null pointer, and the number of the error is read with `c.Errno()` right after the call"},
			Help:    []string{"declare the result as C has it, and write a function of comeback around the call that checks it and returns a result with `!`"},
		})
		f.Fails, f.Err, f.Through = false, types.Invalid, 0
		sound = false
	}
	if len(f.Results) > 1 {
		first, last := c.tree.ListAt(sig.B, 0), c.tree.ListAt(sig.B, c.tree.ListLen(sig.B)-1)
		c.report(diag.Diagnostic{
			Code:    diag.ExternResult,
			Message: "the `extern` function `" + f.Name + "` returns " + strconv.Itoa(len(f.Results)) + " values",
			Primary: diag.Label{Span: source.Span{Start: c.span(first).Start, End: c.span(last).End}, Text: "a function of C returns one value, or none"},
			Help:    []string{"a C function that gives back more than one value writes the others through pointers it is passed: declare those as parameters of a raw pointer type"},
		})
		sound = false
	}
	results := []types.Type{}
	for i, r := range f.Results {
		o := c.info.Objects[r]
		if len(f.Results) == 1 && o.Type != types.Invalid && sound {
			group := c.tree.Node(c.tree.ListAt(sig.B, i))
			if !c.externType(group.B, o.Type, "the `extern` function `"+f.Name+"`", "the result") {
				o.Type = types.Invalid
				sound = false
			}
		} else if len(f.Results) > 1 || !sound {
			if _, passes := T.CValueOf(o.Type); !passes && !T.CStruct(o.Type) {
				o.Type = types.Invalid
			}
		}
		c.info.Objects[r] = o
		results = append(results, o.Type)
	}
	params, modes, wholes := []types.Type{}, []types.Mode{}, []bool{}
	for _, p := range f.Params {
		params = append(params, c.info.Objects[p].Type)
		modes = append(modes, c.info.Objects[p].Mode)
		wholes = append(wholes, false)
	}
	f.Sig = T.Func(params, modes, wholes, false, T.Tuple(results))
	if sig.Flag&syntax.FlagVariadic != 0 {
		f.Dots = int32(len(params)) + 1
		f.Sig = T.WithDots(f.Sig)
	}
	c.info.Funcs[fi] = f
	o := c.info.Objects[f.Object]
	o.Type = f.Sig
	c.info.Objects[f.Object] = o
	if sound {
		c.externSymbol(fi)
	}
}

// takesOver reports whether a group of parameters is one that a function of C takes over, with
// the cleanup method of its type: `fd sink Fd`, for a number or a raw pointer under the type.
// The method does not run after such a call, since closing or freeing is what C does there.
func takesOver(T *types.Table, group syntax.Node, t types.Type) bool {
	_, passes := T.CValueOf(t)
	return passes && !T.IsCopy(t) && group.Flag&syntax.FlagSink != 0
}

// writtenUnder returns what a declared type is defined over, as its declaration writes it: `c.int`
// and not the number it is on this target.
func (c *checker) writtenUnder(t types.Type) string {
	T := &c.info.Types
	if spec := T.Decl(t); T.Kind(t) == types.KindNamed && spec != 0 && c.tree.Node(spec).Kind == syntax.NodeTypeSpec {
		return c.text(c.tree.Node(spec).B)
	}
	return c.typeName(T.Underlying(t))
}

// endsItself is the help for a cleanup method that gives its receiver away. The method is what
// ends the value, so it stays `inout`, and C is handed what lies under the type.
func (c *checker) endsItself(recv int32) []string {
	o := c.info.Objects[recv]
	if c.toExtern == 0 {
		return []string{"the cleanup method is itself the end of the value, and gives it to nobody: do the work here, or in a function that takes the value `inout`"}
	}
	f := c.info.Funcs[c.toExtern-1]
	under := c.writtenUnder(o.Type)
	return []string{
		"the cleanup method is itself the end of the value, so it passes on what lies under the type, `" + under + "(" + o.Name + ")`, to a function that is declared with a `" + under + "`",
		"where `" + f.Name + "` is used for whole values too, declare the function of C a second time under another name, with `//cb:symbol " + f.Symbol + "` above it",
	}
}

// externType checks one type of a signature of C, and reports a type that C does not have
// with what to write in its place. node is where the type is written, of names what the
// signature is of, and what says whether the type is that of "a parameter" or of "the result".
func (c *checker) externType(node int32, t types.Type, of string, what string) bool {
	T := &c.info.Types
	_, passes := T.CValueOf(t)
	// A function parameter in the default mode is a `mutating func` whatever is written:
	// the type is named here as the signature has it.
	written := "`" + c.typeName(T.Promising(t)) + "`"
	if kind := c.tree.Node(c.strip(node)); kind.Kind == syntax.NodeFuncType && kind.Flag&(syntax.FlagMutating|syntax.FlagOnce) != 0 {
		written = "`" + c.typeName(t) + "`"
	}
	if enum := c.enumInside(t, 0); enum != types.Invalid {
		// A closed enum, by value or inside a type the signature names: C keeps no
		// promise about the set.
		closed := c.typeName(enum)
		number := c.numberUnder(enum)
		d := diag.Diagnostic{
			Code:    diag.ExternType,
			Message: what + " of " + of + " cannot have the type " + written,
			Primary: diag.Label{Span: c.span(node), Text: "`" + closed + "` is a closed enum, and C can hand over any number"},
			Notes:   []string{"a closed enum has only the values of its members, and nothing checks what a function of C returns or writes: a number that is no member would be a value of `" + closed + "` that the program never made"},
		}
		switch {
		case enum != t:
			d.Primary.Text = "this names `" + closed + "`, a closed enum, and C can write any number there"
			d.Help = []string{"name the number in its place, as in `" + number + "`, and convert where a value is read: `" + closed + "(n)` is checked and yields `" + closed + "?`"}
		case what == "the result":
			d.Help = []string{"declare the result as `" + number + "`, and convert it after the call: `" + closed + "(n)` is checked and yields `" + closed + "?`, none for a number that is no member"}
		default:
			d.Help = []string{"declare the parameter as `" + number + "`, and pass the number of the member: `" + number + "(v)`"}
		}
		c.report(d)
		return false
	}
	if field, enum := c.enumInStruct(t); enum != types.Invalid {
		closed := "`" + c.typeName(enum) + "`"
		number := c.numberUnder(enum)
		d := diag.Diagnostic{
			Code:    diag.ExternType,
			Message: what + " of " + of + " cannot have the type " + written,
			Primary: diag.Label{Span: c.span(node), Text: "its field `" + field + "` names " + closed + ", a closed enum, and C can write any number there"},
			Notes:   []string{"a closed enum has only the values of its members, and nothing checks what a function of C returns or writes: a number that is no member would be a value of " + closed + " that the program never made"},
			Help:    []string{"name the number in the place of " + closed + " in the struct, as in `" + number + "`, and convert where a value is read: `" + c.typeName(enum) + "(n)` is checked and yields `" + c.typeName(enum) + "?`"},
		}
		c.report(d)
		return false
	}
	u := c.unsafeName()
	if passes && T.Mentions(t) {
		d := diag.Diagnostic{
			Code:    diag.ExternType,
			Message: what + " of " + of + " cannot have the type " + written,
			Primary: diag.Label{Span: c.span(node), Text: "this is made of a type parameter, which stands for another type in each use"},
			Notes:   []string{"a function of C has one signature, and what lies behind a pointer there is of one type"},
			Help:    []string{"write the type that the C function has"},
		}
		if T.IsRawTyped(t) {
			d.Help = []string{"where the C function takes a pointer to anything, write `" + u + ".Pointer`, and convert the pointer that is passed"}
		}
		c.report(d)
		return false
	}
	if passes && T.IsCopy(t) || c.structOfC(t) {
		return true
	}
	if passes {
		// A number or a raw pointer under a type with a cleanup method: C would be
		// handed a copy of a value that is never copied, or would hand cb a value to
		// clean up that nothing in the program made.
		under := c.writtenUnder(t)
		d := diag.Diagnostic{
			Code:    diag.ExternType,
			Message: what + " of " + of + " cannot have the type " + written,
			Primary: diag.Label{Span: c.span(node), Text: written + " has a cleanup method, and C passes a plain " + pick(T.IsRaw(t), "pointer", "number")},
			Notes:   []string{"a value of a type with a cleanup method has one owner and is never copied, and the method runs where that owner dies; C knows nothing of either, so what crosses is the " + pick(T.IsRaw(t), "pointer", "number") + " under the type, and the function of comeback around the call says who owns the value"},
		}
		if what == "the result" {
			d.Help = []string{"declare the result as `" + under + "`, and make the " + written + " from it in the function around the call, once the result is checked: `" + c.typeName(t) + "(" + pick(T.IsRaw(t), "p", "n") + ")`"}
		} else {
			d.Help = []string{
				"where the function takes the value over, as `close` and `free` do, write `sink`: the call then ends the value, and its cleanup method does not run",
				"where it only uses the value, declare the parameter as `" + under + "`, and pass the " + pick(T.IsRaw(t), "pointer", "number") + " of the value: `" + under + "(v)`",
			}
		}
		c.report(d)
		return false
	}
	d := diag.Diagnostic{
		Code:    diag.ExternType,
		Message: what + " of " + of + " cannot have the type " + written,
		Primary: diag.Label{Span: c.span(node)},
		Notes:   []string{"a signature of C names the types that C has too: the types of package `c` (`c.int`, `c.size_t`, `c.double` and the others), raw pointers, a `c.Func`, `bool`, and the numbers whose width the name fixes (`int8` to `int64`, `uint8` to `uint64`, `float32`, `float64`)"},
	}
	switch k := T.Under(t); {
	case k == types.KindInt || k == types.KindUint:
		own := pick(k == types.KindInt, "int", "uint")
		wide := pick(k == types.KindInt, "int64", "uint64")
		d.Primary.Text = "`" + own + "` has 64 bits in comeback, and `" + pick(k == types.KindInt, "int", "unsigned int") + "` has 32 in C"
		d.Help = []string{"write `c." + own + "` where the C declaration says `" + pick(k == types.KindInt, "int", "unsigned int") + "`, `c.size_t` where it says `size_t`, and `" + wide + "` where it says `" + wide + "_t`"}
	case k == types.KindUintptr:
		d.Primary.Text = "`uintptr` has 64 bits in comeback on every target, and `uintptr_t` has the width of a pointer in C"
		d.Help = []string{"write `c.uintptr_t` where the C declaration says `uintptr_t`, `c.intptr_t` and `c.ptrdiff_t` where it says those, and `uint64` where it says `uint64_t`"}
	case k == types.KindString:
		d.Primary.Text = "a string of comeback is bytes with a length, and C reads up to a byte that is 0"
		d.Help = []string{"declare `" + u + ".Ptr[" + c.cName() + ".char]`: " + c.textForC("s", types.String), c.bytesForC("s")}
		if what == "the result" {
			d.Help = []string{"declare `" + u + ".Ptr[" + c.cName() + ".char]`: " + c.textFromC("p", types.Invalid)}
		}
	case T.HoldsBorrow(t):
		d.Primary.Text = "a view refers to values of comeback, and is not passed to C"
		if !T.IsView(t) {
			d.Primary.Text = "the views in " + c.a(t) + " refer to values of comeback, and are not passed to C"
		}
		d.Help = []string{"declare the parameters that the C function takes, and pass what the fields of a view hold, one at a time"}
		if what == "the result" {
			d.Primary.Text = "a view refers to values of comeback, and C makes none"
			d.Help = []string{"declare the type that the C function returns, and make the view in the function around the call, from what that function is lent"}
		}
	case k == types.KindSlice:
		elem := c.typeName(T.Elem(t))
		d.Primary.Text = "a slice is a pointer, a length and a capacity, and C has no such value"
		d.Help = []string{"declare two parameters, `" + u + ".Ptr[" + elem + "]` and `c.size_t`, and pass `" + u + ".SliceData(&xs)` and `c.size_t(len(xs))`"}
	case k == types.KindArray:
		d.Primary.Text = "C passes an array as a pointer to its first element"
		d.Help = []string{"declare `" + u + ".Ptr[" + c.typeName(T.Elem(t)) + "]`, and pass `" + u + ".Addr(&a[0])`"}
	case T.IsCell(t):
		d.Primary.Text = "a cell is a type of comeback, which C does not have"
		d.Help = []string{"declare `" + u + ".Ptr[" + c.typeName(T.CellElem(t)) + "]`, and pass the pointer to what the cell holds: `" + u + ".CellData(&v)`"}
	case c.inC(t, "Text"):
		d.Primary.Text = "this is the value of comeback that owns the bytes, and C reads a text at an address"
		d.Help = []string{"declare `" + u + ".Ptr[" + c.cName() + ".char]`, and pass `text.Ptr()`"}
		if what == "the result" {
			d.Primary.Text = "this is a value of comeback that owns its bytes, and C returns the address of a text"
			d.Help = []string{"declare `" + u + ".Ptr[" + c.cName() + ".char]`: " + c.textFromC("p", types.Invalid)}
		}
	case k == types.KindStruct:
		c.structForC(&d, t, what == "the result")
	case k == types.KindPointer:
		d.Primary.Text = "an owning pointer frees what it owns when it dies, and C knows nothing of that"
		d.Help = []string{"declare `" + u + ".Ptr[" + c.typeName(T.Elem(t)) + "]`, and pass the address of what the pointer owns: `" + u + ".Addr(&*p)`"}
	case k == types.KindShared:
		d.Primary.Text = "a shared value counts its owners, and C knows nothing of that"
		d.Help = []string{"declare `" + u + ".Ptr[" + c.typeName(T.Elem(t)) + "]`, and pass the address of what is shared: `" + u + ".Addr(&*s)`; C must not write to it"}
	case k == types.KindChan:
		d.Primary.Text = "a channel is kept by the runtime of comeback, and C cannot send or receive on it"
		d.Help = []string{"pass the values, and let the function that is declared around the call send them"}
	case k == types.KindFunc:
		d.Primary.Text = "a function value of comeback is not a function pointer of C"
		d.Notes = append(d.Notes, "a function value holds what it captured beside its code and is called in comeback's own way: C could not call it")
		d.Help = []string{"a pointer to a function of C is of type `" + c.cName() + ".Func[" + c.typeName(T.Promising(T.Underlying(t))) + "]`: a function that is declared with `extern func` is a value of that type by its name"}
	case k == types.KindOptional || k == types.KindResult:
		d.Primary.Text = "C has no value that may be absent or hold an error"
		d.Help = []string{"declare the type C returns, which says so with a value of its own, such as -1 or a null pointer, and check it after the call"}
	case k == types.KindInterface:
		d.Primary.Text = "an interface value is a pair that only comeback can read"
	case k == types.KindMap:
		d.Primary.Text = "a map is a table that only comeback can read"
	case k == types.KindParam:
		d.Primary.Text = "a type parameter stands for types that C does not have"
		d.Help = []string{"write the signature with the types that the C function has, and take the `" + c.cName() + ".Func` itself for a type parameter where any will do, as in `func same[F comparable](f F)`"}
	default:
		d.Primary.Text = "C has no such type"
	}
	c.report(d)
	return false
}

// numberUnder returns the type of the numbers of a closed enum, as a signature of C names it.
func (c *checker) numberUnder(enum types.Type) string {
	T := &c.info.Types
	base := T.EnumBase(enum)
	if _, fixed := T.CValueOf(base); !fixed {
		return c.cName() + ".int"
	}
	return c.typeName(base)
}

// enumInStruct returns the field of a struct that holds a closed enum, or a raw pointer to what holds one, and the
// enum. Of several fields it is the one with the shortest way to an enum. A field of a struct in the struct has the
// names of both, as in `at.x`.
func (c *checker) enumInStruct(t types.Type) (string, types.Type) {
	field, enum := c.enumInField(t, enumReach)
	if enum == types.Invalid {
		return "", types.Invalid
	}
	for reach := range enumReach {
		if near, of := c.enumInField(t, reach); of != types.Invalid {
			return near, of
		}
	}
	return field, enum
}

// enumInField returns the first field of a struct with a closed enum within reach, and the enum.
func (c *checker) enumInField(t types.Type, reach int) (string, types.Type) {
	T := &c.info.Types
	if t == types.Invalid || T.Under(t) != types.KindStruct {
		return "", types.Invalid
	}
	under := T.Underlying(t)
	for i := range T.Count(under) {
		f := T.Field(under, i)
		of := f.Type
		for T.Under(of) == types.KindArray {
			of = T.Elem(T.Underlying(of))
		}
		if enum := c.enumWithin(of, 0, reach); enum != types.Invalid {
			return f.Name, enum
		}
		if within, enum := c.enumInField(of, reach); enum != types.Invalid {
			return f.Name + "." + within, enum
		}
	}
	return "", types.Invalid
}

// externValues returns the values an `extern` function passes and returns, as the
// module declares them: the parameters, then the result, `void` for none.
func (c *checker) externValues(fi int32) ([]string, string) {
	T := &c.info.Types
	f := c.info.Funcs[fi]
	params := []string{}
	for _, p := range f.Params {
		params = append(params, T.CText(c.info.Objects[p].Type))
	}
	if f.Dots > 0 {
		params = append(params, "...")
	}
	result := "void"
	if len(f.Results) == 1 {
		result = T.CText(c.info.Objects[f.Results[0]].Type)
	}
	return params, result
}

// inWords says what a value of C is, for a message: the type as LLVM writes it, in
// plain words.
func inWords(value string) string {
	ir, extend, _ := strings.Cut(value, " ")
	sign := ""
	switch extend {
	case "signext":
		sign = " with a sign"
	case "zeroext":
		sign = " without a sign"
	}
	switch {
	case value == "...":
		return "any number of further arguments"
	case strings.HasPrefix(value, "{"):
		return "a struct"
	case ir == "ptr":
		return "a pointer"
	case ir == "void":
		return "nothing"
	case ir == "float":
		return "a floating point number of 32 bits"
	case ir == "double":
		return "a floating point number of 64 bits"
	case strings.HasPrefix(ir, "i"):
		return "an integer of " + ir[1:] + " bits" + sign
	}
	return value
}

// passed puts the values of a signature into words: "(an integer of 32 bits, a
// pointer) and returns an integer of 64 bits".
func passed(params []string, result string) string {
	words := []string{}
	for _, p := range params {
		words = append(words, inWords(p))
	}
	list := "no arguments"
	if len(words) > 0 {
		list = "(" + strings.Join(words, ", ") + ")"
	}
	return "takes " + list + " and returns " + inWords(result)
}

// externSymbol holds the declaration of an `extern` function to what the program
// already says of its symbol. A symbol is one function for the linker: a second
// declaration, in another package, passes the same values, and so does one of a
// function that the support routines of cb declare for themselves.
func (c *checker) externSymbol(fi int32) {
	f := c.info.Funcs[fi]
	if f.Support != "" {
		return // a routine of cb's own, of which the package `runtime` has one declaration
	}
	decl := c.tree.Node(f.Decl)
	params, result := c.externValues(fi)
	differs := func(otherParams []string, otherResult string) (string, bool) {
		if len(otherParams) != len(params) {
			return "the number of parameters", true
		}
		for i := range params {
			if params[i] != otherParams[i] {
				return "parameter " + strconv.Itoa(i+1), true
			}
		}
		return "the result", otherResult != result
	}
	if own, known := rtir.CFunctions(c.on)[f.Symbol]; known {
		given := []string{}
		given = append(given, own.Params...)
		if own.Variadic {
			given = append(given, "...")
		}
		if what, differ := differs(given, own.Result); differ {
			c.differsFromRuntime(fi, given, own.Result, what)
			return
		}
	}
	first, seen := c.externs[f.Symbol]
	if !seen {
		c.externs[f.Symbol] = fi
		return
	}
	if first == fi || c.info.Funcs[first].Pkg == f.Pkg && c.info.Funcs[first].Name == f.Name {
		// One name declared twice in a package is reported as that.
		return
	}
	otherParams, otherResult := c.externValues(first)
	what, differ := differs(otherParams, otherResult)
	if !differ {
		return
	}
	other := c.info.Funcs[first]
	if c.info.Packages[other.Pkg].Held {
		c.differsFromRuntime(fi, otherParams, otherResult, what)
		return
	}
	if c.info.Packages[f.Pkg].Held {
		c.differsFromRuntime(first, params, result, what)
		return
	}
	otherDecl := c.tree.Node(other.Decl)
	there := "in package `" + c.info.Packages[other.Pkg].Name + "` it "
	if other.Pkg == f.Pkg {
		there = "as `" + other.Name + "` it "
	}
	d := diag.Diagnostic{
		Code:    diag.ExternDiffers,
		Message: "the C function `" + f.Symbol + "` is declared in two ways",
		Primary: diag.Label{Span: source.Span{Start: c.span(decl.A).Start, End: c.span(decl.B).End}, Text: "here it " + passed(params, result)},
		Related: []diag.Label{{Span: source.Span{Start: c.span(otherDecl.A).Start, End: c.span(otherDecl.B).End}, Text: there + passed(otherParams, otherResult)}},
		Notes: []string{
			"a symbol is one function for the linker, wherever the program declares it: both declarations name the same function of C, so both pass the same values; " + what + " differs",
			"two declarations may write a value in two ways that pass the same, as `c.int` and `int32` do, or two raw pointer types",
		},
		Help: []string{"read the declaration of `" + f.Symbol + "` in its C header, and correct the one that differs; a package that both import can declare the function once and export a function of comeback around it"},
	}
	switch by, with := c.info.Packages[f.Pkg], c.info.Packages[other.Pkg]; {
	case by.Header != "" && with.Header != "":
		one, two := with.Header, by.Header
		if one == two {
			one, two = with.Path, by.Path
		}
		d.Notes = []string{"a symbol is one function for the linker: the headers `" + one + "` and `" + two + "` declare the same function of C, and " + what + " differs"}
		d.Help = []string{"a library has one of the two functions, and the other header belongs to another library, or to another version of this one: import only the header that belongs to the library that the program is linked with"}
	case by.Header != "" || with.Header != "":
		header, name := by, f.Name
		if by.Header == "" {
			header, name = with, other.Name
		}
		d.Notes = []string{"a symbol is one function for the linker, wherever the program declares it; " + what + " differs"}
		d.Help = []string{"clang read the header `" + header.Header + "`, so its declaration is the one to go by: call `" + header.Name + "." + name + "`, and take the other declaration out"}
	}
	c.report(d)
}

// differsFromRuntime reports a declaration of a function that cb calls in every program,
// which takes the parameters and returns the result that own and gives names, and what is
// the first of them that the declaration has otherwise.
func (c *checker) differsFromRuntime(fi int32, own []string, gives string, what string) {
	f := c.info.Funcs[fi]
	decl := c.tree.Node(f.Decl)
	params, result := c.externValues(fi)
	d := diag.Diagnostic{
		Code:    diag.ExternDiffers,
		Message: "this declaration of `" + f.Symbol + "` does not pass what cb itself passes to that function",
		Primary: diag.Label{Span: source.Span{Start: c.span(decl.A).Start, End: c.span(decl.B).End}, Text: "declared here as a function that " + passed(params, result)},
		Notes: []string{
			"the support routines of cb call `" + f.Symbol + "`, as a function of C that " + passed(own, gives) + "; " + what + " differs",
			"a symbol is one function for the linker, so a program has one declaration of it: a second one that passes other values would change what the calls of the support routines mean",
		},
	}
	if c.on.Name != "" {
		d.Notes = append(d.Notes, "the types of package `c` have the widths of "+c.on.Shown()+" in this build")
	}
	d.Help = []string{"declare `" + f.Symbol + "` as the C library of the target does, with the types of package `c` where it names a type of C"}
	list := c.tree.Node(decl.B).A
	last := c.tree.ListLen(list) - 1
	if n := len(params); n > 0 && last >= 0 && len(own) == n+1 && own[n] == "..." && strings.Join(own[:n], ", ") == strings.Join(params, ", ") && gives == result {
		end := c.span(c.tree.ListAt(list, last)).End
		d.Help = []string{}
		d.Fixes = []diag.Fix{{Span: source.Span{Start: end, End: end}, Replacement: ", ...", Text: "add the `...` that `" + f.Symbol + "` has in C"}}
	}
	c.report(d)
}

// borrowForC reports `&x` written as the argument of an `extern` function. A function
// of C takes a raw pointer and never a borrow, whatever mode the declaration writes on
// the parameter. t is the type of the parameter, context names it, and decl declares
// it.
func (c *checker) borrowForC(x *operand, t types.Type, context string, decl int32) {
	T := &c.info.Types
	node := x.node
	inner := c.operandOf(node)
	amp := source.Span{Start: c.span(c.strip(node)).Start, End: c.span(inner).Start}
	u := c.unsafeName()
	d := diag.Diagnostic{
		Code:    diag.BorrowMisplaced,
		Message: "`&` lends a place of comeback, and " + context + " belongs to a function of C",
		Primary: diag.Label{Span: amp, Text: "a function of C takes a pointer, never a borrow"},
		Notes:   []string{"an `extern` function gets a copy of every argument. Where its declaration writes `inout` or `sink` on a raw pointer, the word tells the reader what C does through the pointer, and the argument is the pointer all the same"},
	}
	if decl != 0 {
		d.Related = []diag.Label{{Span: c.span(decl), Text: "declared here, of type `" + c.typeName(t) + "`"}}
	}
	switch {
	case T.IsRawTyped(t) && T.Elem(T.Underlying(t)) == x.typ:
		d.Fixes = []diag.Fix{{Span: c.span(node), Replacement: u + ".Addr(" + c.text(node) + ")", Text: "pass the address of the place"}}
	case T.IsRaw(t):
		d.Help = []string{"pass a raw pointer: `" + u + ".Addr(" + c.text(node) + ")` is the address of the place, converted where the parameter names another type"}
	default:
		d.Fixes = []diag.Fix{{Span: amp, Replacement: "", Text: "remove the `&`"}}
	}
	c.report(d)
}
