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
// One with a body is a function of comeback that C calls: it is given to C as a `c.Func`, by its name, and a
// call of it in the program is a call like any other. C knows it by a name only where the directive gives one.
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
// writes it: behind the directive `//cb:symbol`, or as the name of the function. One that has a body has
// none without the directive, and the place is that of its own name then.
func (c *checker) symbolOf(decl int32) (string, source.Span) {
	for _, d := range c.tree.DirectivesOf(decl) {
		if words, spans := d.Words(c.tree.File); d.Name == "symbol" && len(words) == 1 {
			return words[0], spans[0]
		}
	}
	name := c.tree.Node(decl).A
	if c.tree.Node(decl).C != 0 {
		return "", c.span(name)
	}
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
	if n.C != 0 {
		d.Related[0].Text = "with `extern` and a body, this is a function that C calls"
		if name == "" {
			return false
		}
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
		if n.C != 0 {
			d.Notes = []string{"the name of the function is what the program gives to C, where that wants a function to call"}
		}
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
	for _, own := range []string{"cb_passes_", "cb_address_", "cb_form_", "cb_called_", "cb_border_"} {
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
		if f.Called || o.Name == "_" || o.Name == "" || o.Ident == 0 {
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
	c.calledByC = f.Called
	if f.Called && sig.Flag&syntax.FlagVariadic != 0 {
		// The three dots stand last, behind a comma.
		list := source.Span{Start: c.span(decl.A).End, End: c.span(decl.C).Start}
		dots := list.Start + strings.LastIndex(c.tree.File.Slice(list), "...")
		c.dotsToRead(f, source.Span{Start: dots, End: dots + len("...")})
		sound = false
	}
	at := 0
	for i := 0; i < c.tree.ListLen(sig.A); i++ {
		group := c.tree.ListAt(sig.A, i)
		g := c.tree.Node(group)
		refused := false
		t := c.info.Objects[f.Params[at]].Type
		switch {
		case g.Flag&syntax.FlagVariadic != 0 && f.Called:
			c.dotsToRead(f, c.span(group))
			refused = true
		case g.Flag&syntax.FlagVariadic != 0:
			c.typedDots(diag.BadExtern, sig.A, i)
			refused = true
		case t == types.Invalid:
			refused = true
		case takesOver(T, g, t) && c.enumInside(t, 0) == types.Invalid:
			// The type has a cleanup method, and the call ends the value: C has it now, or gives it away here.
		case !c.externType(g.B, t, "the `extern` function `"+f.Name+"`", "a parameter"):
			refused = true
		case g.Flag&(syntax.FlagInout|syntax.FlagSink) != 0 && f.Called:
			word := pick(g.Flag&syntax.FlagInout != 0, "inout", "sink")
			d := diag.Diagnostic{
				Code:    diag.ExternMode,
				Message: "a parameter of `" + f.Name + "`, which C calls, cannot be `" + word + "`",
				Primary: diag.Label{Span: c.modeSpan(group), Text: "C hands over a copy of every argument"},
				Notes:   []string{pick(word == "inout", "C has no argument that a function writes back: where it wants something changed, it hands over the address", "a number or a pointer has nothing that ends with its owner, so the function has nothing to take over")},
				Fixes:   []diag.Fix{{Span: c.modeSpan(group), Replacement: "", Text: "remove `" + word + "`"}},
			}
			if word == "sink" && !T.CStruct(t) {
				d.Help = []string{"where C gives the " + pick(T.IsRaw(t), "pointer", "number") + " away for good, declare a type over `" + c.typeName(t) + "` with a `cleanup` method that ends it, and take that one as `sink`: the function owns the value then"}
			}
			c.report(d)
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
			Notes:   []string{pick(f.Called, "C learns of a failure from the value that a function returns to it, and has nothing that would take an error", "C reports a failure through the value it returns, often -1 or a null pointer, and the number of the error is read with `c.Errno()` right after the call")},
			Help:    []string{pick(f.Called, "return what the caller in C takes for a failure, often a number that is not 0, and leave the error where the program finds it once C returns: behind the pointer that C hands on, say; where C also looks for the number of the error, set it with `c.SetErrno(n)`", "declare the result as C has it, and write a function of comeback around the call that checks it and returns a result with `!`")},
		})
		sound = false
		if f.Called {
			// The body returns errors as it is written, and is read as if it could: one
			// message says that it cannot.
			c.calledByC = false
			return
		}
		f.Fails, f.Err, f.Through = false, types.Invalid, 0
	}
	if len(f.Results) > 1 {
		first, last := c.tree.ListAt(sig.B, 0), c.tree.ListAt(sig.B, c.tree.ListLen(sig.B)-1)
		c.report(diag.Diagnostic{
			Code:    diag.ExternResult,
			Message: "the `extern` function `" + f.Name + "` returns " + strconv.Itoa(len(f.Results)) + " values",
			Primary: diag.Label{Span: source.Span{Start: c.span(first).Start, End: c.span(last).End}, Text: "a function of C returns one value, or none"},
			Help:    []string{pick(f.Called, "where C asks for more than one value, it passes pointers for the others: declare those as parameters of a raw pointer type, and write the values there", "a C function that gives back more than one value writes the others through pointers it is passed: declare those as parameters of a raw pointer type")},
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
	c.calledByC = false
	params, modes, wholes := []types.Type{}, []types.Mode{}, []bool{}
	for _, p := range f.Params {
		params = append(params, c.info.Objects[p].Type)
		modes = append(modes, c.info.Objects[p].Mode)
		wholes = append(wholes, false)
	}
	f.Sig = T.Func(params, modes, wholes, false, T.Tuple(results))
	if sig.Flag&syntax.FlagVariadic != 0 && !f.Called {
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

// dotsToRead reports a `...` in the signature of a function that C calls.
func (c *checker) dotsToRead(f Func, at source.Span) {
	c.report(diag.Diagnostic{
		Code:    diag.BadExtern,
		Message: "`" + f.Name + "`, which C calls, cannot take any number of arguments",
		Primary: diag.Label{Span: at, Text: "nothing says what C passes here"},
		Notes:   []string{"a function of C reads such arguments one after another, each as the type that it takes it for; comeback has no way to read what has no type"},
		Help:    []string{"write that function in a C file of the package, and have it call this one with what it has read"},
	})
}

// takesOver reports whether a group of parameters is one that a function of C takes over, with
// the cleanup method of its type: `fd sink Fd`, for a number or a raw pointer under the type.
// The method does not run after such a call, since closing or freeing is what C does there. On a function
// that C calls it says that C gives the value away: the function owns it, and the method runs where it dies.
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
		case c.calledByC && what == "the result":
			d.Help = []string{"declare the result as `" + number + "`, and return the number of the member: `" + number + "(v)`"}
		case c.calledByC:
			d.Help = []string{"declare the parameter as `" + number + "`, and convert it in the body: `" + closed + "(n)` is checked and yields `" + closed + "?`, none for a number that is no member"}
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
		if c.calledByC {
			d.Notes = []string{"a value of a type with a cleanup method has one owner and is never copied, and the method runs where that owner dies; C knows nothing of either, so what crosses is the " + pick(T.IsRaw(t), "pointer", "number") + " under the type"}
			d.Help = []string{
				"where C gives the " + pick(T.IsRaw(t), "pointer", "number") + " away for good, as to a function that frees it, write `sink " + c.typeName(t) + "`: the function owns the value then, and the cleanup method runs where it dies",
				"where C goes on using it, declare the parameter as `" + under + "`",
			}
			if what == "the result" {
				d.Help = []string{"declare the result as `" + under + "`, and return a " + pick(T.IsRaw(t), "pointer", "number") + " that no value of type `" + c.typeName(t) + "` holds: the cleanup method of such a value runs as the function returns, before C has the " + pick(T.IsRaw(t), "pointer", "number")}
			}
		} else if what == "the result" {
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
	if c.calledByC {
		c.calledWith(&d, t, what == "the result")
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
	return passedInWords(words, inWords(result))
}

func passedInWords(words []string, result string) string {
	list := "no arguments"
	if len(words) > 0 {
		list = "(" + strings.Join(words, ", ") + ")"
	}
	return "takes " + list + " and returns " + result
}

// runtimeCalls returns the functions of C that the runtime calls, by name. They are put together once for a
// check: the package `runtime` alone declares more than a hundred.
func (c *checker) runtimeCalls() map[string]rtir.CFunction {
	if len(c.ofRuntime) == 0 {
		c.ofRuntime = rtir.CFunctions(c.on)
	}
	return c.ofRuntime
}

// externSymbol holds the declaration of an `extern` function to what the program
// already says of its symbol. A symbol is one function for the linker: a second
// declaration, in another package, passes the same values, and so does one of a
// function that the support routines of cb declare for themselves.
func (c *checker) externSymbol(fi int32) {
	f := c.info.Funcs[fi]
	if f.Support != "" || f.Called && f.Symbol == "" {
		return // a routine of cb's own, of which the package `runtime` has one declaration, or one without a name in C
	}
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
	if f.Called {
		why := rtir.OfSystem(f.Symbol)
		for _, name := range rtir.InAnyProgram(c.on) {
			if name == f.Symbol && why == "" {
				why = "a program of cb may call the `" + name + "` of the C library without a word of it in its source, and the linker would give it this one"
			}
		}
		if others := rtir.InPlaceOf(f.Symbol); why == "" && len(others) > 0 {
			why = "clang writes a call of `" + f.Symbol + "` for one of `" + others[0] + "` where it does the same, in every part of the program, and the linker would give them this one without a word"
		}
		if why != "" {
			_, at := c.symbolOf(f.Decl)
			c.report(diag.Diagnostic{
				Code:    diag.ExternReserved,
				Message: "`" + f.Name + "` cannot have the name `" + f.Symbol + "` in C, which belongs to the system",
				Primary: diag.Label{Span: at, Text: "every program has a function of this name already"},
				Notes:   []string{why},
				Help:    []string{"choose another name: in C, a name that no library has often begins with that of the program"},
			})
			return
		}
	}
	if own, known := c.runtimeCalls()[f.Symbol]; known {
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
	c.info.Funcs[fi].NoReturn = f.Called && c.neverReturns(f)
	if c.headerElsewhere(fi) || c.notCompared(fi) {
		return
	}
	earlier := c.externs[f.Symbol]
	for _, at := range earlier {
		if at == fi || c.info.Funcs[at].Pkg == f.Pkg && c.info.Funcs[at].Name == f.Name {
			// One name declared twice in a package is reported as that.
			return
		}
	}
	// Each of them counts: two that go together with a third, as a raw pointer does with everything, may differ.
	for i, at := range earlier {
		if c.twoWays(fi, at, i > 0) {
			return
		}
	}
	list := []int32{}
	list = append(list, earlier...)
	list = append(list, fi)
	c.externs[f.Symbol] = list
}

// twoWays reports two declarations of one function of C that do not go together, and says whether it did. again says
// that fi went together with another one.
func (c *checker) twoWays(fi int32, first int32, again bool) bool {
	f, other := c.info.Funcs[fi], c.info.Funcs[first]
	ofHeader := c.info.Packages[f.Pkg].Header != "" || c.info.Packages[other.Pkg].Header != ""
	if (f.Called || other.Called) && !ofHeader {
		if again && f.Called != other.Called {
			return false // a header has the function, and both go by that
		}
		c.definedHere(fi, first)
		return true
	}
	d := c.compared(fi, first)
	if d.what == "" {
		return false
	}
	c.differsFrom(fi, first, d)
	return true
}

// differsFrom reports two declarations of one function of C, of which d says what is different.
func (c *checker) differsFrom(fi int32, first int32, differ difference) {
	f, other := c.info.Funcs[fi], c.info.Funcs[first]
	what := differ.what
	if f.Called {
		c.notOfHeader(fi, first, differ)
		return
	}
	if other.Called {
		c.notOfHeader(first, fi, differ)
		return
	}
	if c.info.Packages[other.Pkg].Held {
		params, result := c.externValues(first)
		c.differsFromRuntime(fi, params, result, what)
		return
	}
	if c.info.Packages[f.Pkg].Held {
		params, result := c.externValues(fi)
		c.differsFromRuntime(first, params, result, what)
		return
	}
	decl, otherDecl := c.tree.Node(f.Decl), c.tree.Node(other.Decl)
	there := "in package `" + c.info.Packages[other.Pkg].Name + "` it "
	if other.Pkg == f.Pkg {
		there = "as `" + other.Name + "` it "
	}
	d := diag.Diagnostic{
		Code:    diag.ExternDiffers,
		Message: "the C function `" + f.Symbol + "` is declared in two ways",
		Primary: diag.Label{Span: source.Span{Start: c.span(decl.A).Start, End: c.span(decl.B).End}, Text: "here it " + c.passes(fi, differ.way)},
		Related: []diag.Label{{Span: source.Span{Start: c.span(otherDecl.A).Start, End: c.span(otherDecl.B).End}, Text: there + c.passes(first, differ.way)}},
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
		if differ.match == types.OtherBool || differ.match == types.OtherNumber {
			d.Notes = append(d.Notes, onlyTwoValues)
		}
		d.Help = []string{"a library has one of the two functions, and the other header belongs to another library, or to another version of this one: import only the header that belongs to the library that the program is linked with"}
	case by.Header != "" || with.Header != "":
		header, name := by, f.Name
		if by.Header == "" {
			header, name = with, other.Name
		}
		d.Notes = []string{"a symbol is one function for the linker, wherever the program declares it; " + what + " differs"}
		switch differ.match {
		case types.OtherBool:
			d.Notes = append(d.Notes, onlyTwoValues)
		case types.OtherNumber:
			d.Notes = append(d.Notes, copiedAsItIs)
		}
		d.Help = []string{"clang read the header `" + header.Header + "`, so its declaration is the one to go by: call `" + header.Name + "." + name + "`, and take the other declaration out"}
		if f.Blocking || other.Blocking {
			// A header does not say that a function may wait, so the program needs its own declaration.
			d.Help = []string{"clang read the header `" + header.Header + "`, so its declaration is the one to go by: give the one with `blocking` the same types"}
		}
	}
	c.report(d)
}

// headerElsewhere reports a function that the program takes from a header, and that has the name for C of one of the
// program in a package that does not import the header: nothing says that the two are to be one. It looks at each pair
// of them once, with the second of the two. One that the program does not take from the header is only compared.
func (c *checker) headerElsewhere(fi int32) bool {
	f := c.info.Funcs[fi]
	header := c.info.Packages[f.Pkg].Header != ""
	if !f.Called && !header {
		return false
	}
	others := c.namedInC[f.Symbol]
	list := []int32{}
	list = append(list, others...)
	list = append(list, fi)
	c.namedInC[f.Symbol] = list
	for _, at := range others {
		called, declared := fi, at
		if header {
			called, declared = at, fi
		}
		of, from := c.info.Funcs[called], c.info.Funcs[declared]
		if !of.Called || from.Called || c.importsHeader(of.Pkg, from.Pkg) || c.onlyGiven(from.Pkg, from.Name) {
			continue
		}
		_, name := c.symbolOf(of.Decl)
		path, pkg := c.info.Packages[from.Pkg].Header, c.info.Packages[of.Pkg].Name
		same := "where it means this one, declare the function in the package that imports the header, and have it call what it is given"
		if from := c.headerFrom(of.Pkg, from.Pkg); from != "" {
			same = "where it means this one, import `" + from + "` in the file of `" + of.Name + "` as well, which says so"
		}
		c.report(diag.Diagnostic{
			Code:    diag.ExternDiffers,
			Message: "the program calls `" + f.Symbol + "` from the header `" + path + "`, and would come to `" + of.Name + "` of the package `" + pkg + "`",
			Primary: diag.Label{Span: name, Text: "`" + of.Name + "` has this name for C"},
			Notes:   []string{"a symbol is one function for the linker, which would take this one without a word, whatever the header means by the name: the package `" + pkg + "` does not import the header"},
			Help: []string{
				"where the header means another function, one of a library, give `" + of.Name + "` another name for C",
				same,
			},
		})
		return true
	}
	return false
}

// headerFrom returns the path by which a package imports a header that lies in the folder of another one, or "" where
// it cannot: a path leads into folders, and never out of one.
func (c *checker) headerFrom(pkg int32, header int32) string {
	h := c.info.Packages[header]
	if h.Beside == 0 {
		return h.Header
	}
	folder := c.info.Packages[pkg].Path + "/"
	if !strings.HasPrefix(h.Path, folder) {
		return ""
	}
	return h.Path[len(folder):]
}

// onlyGiven reports whether the program never takes a function from a header, and has one of its own for C in its place.
func (c *checker) onlyGiven(header int32, name string) bool {
	for _, given := range c.info.Packages[header].Of.Given {
		if given == name {
			return true
		}
	}
	return false
}

// neverReturns reports whether a header declares a function, by its name for C, as one that never returns. Any package
// of the program may import the header: C code that was compiled against it calls the function by that name.
func (c *checker) neverReturns(f Func) bool {
	for _, p := range c.info.Packages {
		for _, name := range p.Of.Never {
			if name == f.Symbol {
				return true
			}
		}
	}
	return false
}

// namedByHeader reports whether a header declares a function that a package has under this name for C.
func (c *checker) namedByHeader(pkg int32, header int32) bool {
	for _, f := range c.info.Funcs {
		if f.Pkg != header || f.Symbol == "" {
			continue
		}
		for _, at := range c.namedInC[f.Symbol] {
			if of := c.info.Funcs[at]; of.Called && of.Pkg == pkg {
				return true
			}
		}
	}
	for _, r := range c.info.Packages[header].Of.Refused {
		for _, at := range c.namedInC[r.ForC] {
			if of := c.info.Funcs[at]; r.ForC != "" && of.Called && of.Pkg == pkg {
				return true
			}
		}
	}
	return false
}

// importsHeader reports whether a file of a package imports a header, which is given as its package.
func (c *checker) importsHeader(pkg int32, header int32) bool {
	for _, im := range c.imports {
		if int32(im.Package) != header {
			continue
		}
		for _, file := range c.info.Packages[pkg].Files {
			if span := c.span(c.tree.Files[file].Root); span.Start <= im.At && im.At < span.End {
				return true
			}
		}
	}
	return false
}

// definedHere reports two declarations of one function of C, of which the program defines one, or both.
func (c *checker) definedHere(one int32, two int32) {
	if !c.info.Funcs[one].Called {
		one, two = two, one
	}
	f, other := c.info.Funcs[one], c.info.Funcs[two]
	_, at := c.symbolOf(other.Decl)
	_, defined := c.symbolOf(f.Decl)
	d := diag.Diagnostic{
		Code:    diag.ExternDiffers,
		Message: "the C function `" + f.Symbol + "` is declared, and the program defines it itself",
		Primary: diag.Label{Span: at, Text: "declared here as a function that is written in C"},
		Related: []diag.Label{{Span: defined, Text: "`" + f.Name + "` has this name for C"}},
		Notes:   []string{"a symbol is one function for the linker, and this one is written in comeback: the program calls it by its own name, without an `unsafe` block"},
		Help:    []string{"call `" + f.Name + "` in place of `" + other.Name + "`, and take the declaration out"},
	}
	if other.Called {
		d.Message = "two functions have the name `" + f.Symbol + "` in C"
		d.Primary.Text = "`" + other.Name + "` has it here"
		d.Related[0].Text = "and `" + f.Name + "` here"
		d.Notes = []string{"a symbol is one function for the linker, also where the two stand in different packages"}
		d.Help = []string{"give one of the two another name; where C is given the address of a function alone, it needs none, and the directive can go"}
	}
	c.report(d)
}

// notCompared reports a function that has the name for C of something that a header declares in a way that cannot be
// compared with it: C calls it as the header says, and nothing would tell where the two differ.
func (c *checker) notCompared(fi int32) bool {
	f := c.info.Funcs[fi]
	if !f.Called {
		return false
	}
	for _, p := range c.info.Packages {
		for _, r := range p.Of.Refused {
			if r.ForC != f.Symbol {
				continue
			}
			_, at := c.symbolOf(f.Decl)
			help := []string{}
			help = append(help, r.Help...)
			help = append(help, "give `"+f.Name+"` another name for C; where C needs a function of this name, a `.c` file of the package can have it, and call `"+f.Name+"` by the other one")
			c.report(diag.Diagnostic{
				Code:    diag.ExternDiffers,
				Message: "`" + f.Name + "` cannot be compared with what the header `" + p.Header + "` declares as `" + f.Symbol + "`",
				Primary: diag.Label{Span: at, Text: "the header has this name too"},
				Notes: []string{
					"in the header " + r.Message,
					"a symbol is one function for the linker, and C calls this one as the header says: where the two differed, wrong values would cross without a word",
				},
				Help: help,
			})
			return true
		}
	}
	return false
}

// difference is what two declarations of a function of C do not have alike, with an empty what where they go together.
type difference struct {
	what string // in words: "parameter 2"
	// match says how the two lead elsewhere where they pass the same, and is types.Same where they do not.
	match types.Match
	// way leads to the first place that differs: a parameter or the result, and on from there as types.Table.Compare
	// says it. It is empty where the number of the parameters is another.
	way []int
}

// compared returns what two declarations of a function of C do not have alike.
func (c *checker) compared(one int32, two int32) difference {
	params, result := c.externValues(one)
	others, otherResult := c.externValues(two)
	if len(params) != len(others) {
		return difference{what: "the number of parameters", way: []int{}}
	}
	f, other := c.info.Funcs[one], c.info.Funcs[two]
	for i := range params {
		if params[i] == others[i] {
			continue
		}
		way := []int{i}
		if i < len(f.Params) && i < len(other.Params) {
			way = append(way, c.info.Types.Apart(c.info.Objects[f.Params[i]].Type, c.info.Objects[other.Params[i]].Type)...)
		}
		return difference{what: "parameter " + strconv.Itoa(i+1), way: way}
	}
	if result != otherResult {
		way := []int{types.OfResult}
		if len(f.Results) == 1 && len(other.Results) == 1 {
			way = append(way, c.info.Types.Apart(c.info.Objects[f.Results[0]].Type, c.info.Objects[other.Results[0]].Type)...)
		}
		return difference{what: "the result", way: way}
	}
	return c.leadsElsewhere(one, two)
}

// leadsElsewhere returns what of two declarations of a function, which pass the same, is something else for C all the
// same: see types.Match. A `bool` counts where one of the two is that of a header, which says what C reads. Without
// one, either declaration may be right. Of two headers each says it.
func (c *checker) leadsElsewhere(one int32, two int32) difference {
	first, second := c.info.Packages[c.info.Funcs[one].Pkg].Header != "", c.info.Packages[c.info.Funcs[two].Pkg].Header != ""
	if first {
		if d := c.leadsTo(two, one, true); d.what != "" || !second {
			return d
		}
	}
	return c.leadsTo(one, two, second)
}

// leadsTo is leadsElsewhere for two declarations of which held says that the second one is that of a header.
func (c *checker) leadsTo(one int32, two int32, held bool) difference {
	T := &c.info.Types
	f, other := c.info.Funcs[one], c.info.Funcs[two]
	differ := func(x types.Type, y types.Type, toC bool, what string, at int) difference {
		match, on := T.Compare(x, y, held, toC)
		if match == types.Same {
			return difference{way: []int{}}
		}
		if T.IsCFunc(x) {
			what = "what the function behind " + what + " takes or returns"
		}
		way := []int{at}
		way = append(way, on...)
		return difference{what: what, match: match, way: way}
	}
	for i := 0; i < len(f.Params) && i < len(other.Params); i++ {
		x, y := c.info.Objects[f.Params[i]].Type, c.info.Objects[other.Params[i]].Type
		if d := differ(x, y, !f.Called, "parameter "+strconv.Itoa(i+1), i); d.what != "" {
			return d
		}
	}
	if len(f.Results) == 1 && len(other.Results) == 1 {
		return differ(c.info.Objects[f.Results[0]].Type, c.info.Objects[other.Results[0]].Type, f.Called, "the result", types.OfResult)
	}
	return difference{way: []int{}}
}

// passes puts the values of a function of C into words. The one that way leads into is told down to the place where
// way ends, and all others as briefly as may be.
func (c *checker) passes(fi int32, way []int) string {
	params, result := c.externValues(fi)
	f := c.info.Funcs[fi]
	words := []string{}
	for i, value := range params {
		text := inWords(value)
		if i < len(f.Params) {
			text = c.valueInWords(c.info.Objects[f.Params[i]].Type, way, i)
		}
		words = append(words, text)
	}
	gives := inWords(result)
	if len(f.Results) == 1 {
		gives = c.valueInWords(c.info.Objects[f.Results[0]].Type, way, types.OfResult)
	}
	return passedInWords(words, gives)
}

// valueInWords says what a value of C is that stands at the place at: a field, a parameter, or the result of a function.
// Where way begins with that place, it leads on into the value.
func (c *checker) valueInWords(x types.Type, way []int, at int) string {
	T := &c.info.Types
	if len(way) == 0 || way[0] != at {
		switch {
		case T.CStruct(x):
			return "a struct"
		case T.IsCFunc(x):
			return "a function"
		case T.Under(x) == types.KindArray:
			return "an array"
		case T.Under(x) == types.KindBool:
			return "a `bool`"
		}
		return inWords(T.CText(x))
	}
	return c.ledInWords(x, way[1:])
}

// ledInWords says what a value of C is into which way leads.
func (c *checker) ledInWords(x types.Type, way []int) string {
	T := &c.info.Types
	const most, near = 6, 4 // a longer way is told from near steps before its end
	lead := ""
	for T.Under(x) == types.KindArray {
		lead += "an array of " + counted(int(T.Len(x)), "element") + ", each "
		x = T.Elem(x)
	}
	if far := len(way) - near; len(way) > most && (T.CStruct(x) || T.IsCFunc(x)) {
		of := "a function"
		if T.CStruct(x) {
			of = "a struct"
		}
		for _, at := range way[:far] {
			x = c.innerOfC(x, at)
		}
		return lead + of + " that leads, " + strconv.Itoa(far) + " steps further in, to " + c.ledInWords(x, way[far:])
	}
	switch {
	case T.CStruct(x) && len(way) == 0:
		return lead + "a struct of " + counted(T.Count(T.Underlying(x)), "field")
	case T.CStruct(x):
		field := T.Field(T.Underlying(x), way[0])
		name := "field " + strconv.Itoa(way[0]+1)
		if field.Name != "" && field.Name != "_" {
			name = "field `" + field.Name + "`"
		}
		return lead + "a struct whose " + name + " is " + c.valueInWords(field.Type, way, way[0])
	case !T.IsCFunc(x):
		return lead + c.valueInWords(x, []int{}, 0)
	}
	sig := T.CSignature(x)
	words, gives := []string{}, "nothing"
	for i := range T.Count(sig) {
		words = append(words, c.valueInWords(T.At(sig, i), way, i))
	}
	if results := T.Results(sig); T.Count(results) == 1 {
		gives = c.valueInWords(T.At(results, 0), way, types.OfResult)
	}
	return lead + "a function that " + passedInWords(words, gives)
}

// innerOfC returns the value of C that stands at a place in a struct, or in the signature of a function.
func (c *checker) innerOfC(x types.Type, at int) types.Type {
	T := &c.info.Types
	for T.Under(x) == types.KindArray {
		x = T.Elem(x)
	}
	switch sig := T.CSignature(x); {
	case T.CStruct(x):
		return T.Field(T.Underlying(x), at).Type
	case at == types.OfResult:
		return T.At(T.Results(sig), 0)
	default:
		return T.At(sig, at)
	}
}

// onlyTwoValues says why a number of 8 bits is no `bool`, though the two pass the same, and copiedAsItIs why the
// program cannot read one as a `bool` within a struct or an array.
const (
	onlyTwoValues = "C takes for granted that a `bool` is 0 or 1, and may take any other number for true and for false at once"
	copiedAsItIs  = "a struct and an array are copied as they are, and a `bool` that is neither 0 nor 1 would be true and false at once"
)

// notOfHeader reports a function that has the name for C of one that a header declares, and that takes or returns other
// values, of which differ says which.
func (c *checker) notOfHeader(fi int32, declared int32, differ difference) {
	f, header := c.info.Funcs[fi], c.info.Packages[c.info.Funcs[declared].Pkg].Header
	decl := c.tree.Node(f.Decl)
	_, at := c.symbolOf(f.Decl)
	alike := "two declarations may write a value in two ways that pass the same, as `c.int` and `int32` do, or two raw pointer types"
	switch differ.match {
	case types.OtherBool:
		alike = onlyTwoValues + ": declare a `bool` here as well"
	case types.OtherNumber:
		alike = copiedAsItIs + ": declare the number here as well"
	}
	c.report(diag.Diagnostic{
		Code:    diag.ExternDiffers,
		Message: "`" + f.Name + "` is not what the header `" + header + "` declares as `" + f.Symbol + "`",
		Primary: diag.Label{Span: source.Span{Start: c.span(decl.A).Start, End: c.span(decl.B).End}, Text: "here it " + c.passes(fi, differ.way)},
		Related: []diag.Label{{Span: at, Text: "in the header `" + f.Symbol + "` " + c.passes(declared, differ.way)}},
		Notes: []string{
			"a symbol is one function for the linker, and C calls this one as the header says: " + differ.what + " differs",
			alike,
		},
		Help: []string{"take and return what the header says, in the same order; where this is no function of that library, give it another name for C"},
	})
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
