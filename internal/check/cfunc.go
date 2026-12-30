package check

import (
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

// This file holds `c.Func[F]`, a pointer to a function of C whose signature is the function
// type F.
//
// The name of a function that is declared with `extern` is a value of such a type. A value is
// copied, compared and given `unsafe.Null` as any raw pointer is, with no block. A call through
// one stands in an `unsafe` block, and so does a conversion that says of an address that a
// function lies there, or that a function has another signature.

// codeLater is a `c.Func[F]` that was written before every type of the program was declared.
type codeLater struct {
	node int32 // the function type F
	sig  types.Type
	file int32
}

// cFunc checks `c.Func[F]`, where arg is F.
func (c *checker) cFunc(arg int32) types.Type {
	T := &c.info.Types
	// What a function takes and returns lies elsewhere, so a struct may hold a function that
	// takes a pointer to such a struct.
	c.indirect++
	outer := c.dotsAt // of a signature that names this one
	c.dotsAt = c.strip(arg)
	sig := c.typeExpr(arg)
	c.dotsAt = outer
	c.indirect--
	if sig == types.Invalid {
		return types.Invalid
	}
	written := "`" + c.typeName(sig) + "`"
	d := diag.Diagnostic{
		Code:    diag.ExternType,
		Message: "`" + c.cName() + ".Func` takes the signature of a function, and " + written + " is none",
		Primary: diag.Label{Span: c.span(arg), Text: "a function type is expected here"},
		Notes:   []string{c.genericIs(BuiltinCFunc)},
		Help:    []string{"write what the function takes and returns, as in `" + c.cName() + ".Func[func(" + c.cName() + ".int) " + c.cName() + ".int]`"},
	}
	switch {
	case T.IsMutating(sig):
		word := pick(T.IsOnce(sig), "once", "mutating")
		d.Message = "`" + c.cName() + ".Func` takes a plain signature, and " + written + " is a `" + word + " func`"
		d.Primary.Text = "a function of C captures nothing that a call could change or use up"
		d.Help = []string{}
		if at := c.strip(arg); c.tree.Node(at).Kind == syntax.NodeFuncType {
			start := c.span(at).Start
			d.Fixes = []diag.Fix{{Span: source.Span{Start: start, End: start + len(word) + 1}, Replacement: "", Text: "remove `" + word + "`"}}
		}
	case T.Kind(sig) == types.KindFunc:
		if !c.typesDone {
			c.codeWait = append(c.codeWait, codeLater{node: arg, sig: sig, file: c.file})
		} else if !c.signatureOfC(arg, sig) {
			return types.Invalid
		}
		return T.CFunc(sig)
	case T.Kind(sig) == types.KindNamed:
		c.resolveNamed(sig)
		if T.Under(sig) == types.KindFunc {
			d.Message = "`" + c.cName() + ".Func` takes the signature itself, and " + written + " is the name of a type"
			d.Primary.Text = "this is a type of its own over `" + c.typeName(T.Underlying(sig)) + "`"
			d.Help = []string{"write the function type in its place: `" + c.cName() + ".Func[" + c.typeName(T.Underlying(sig)) + "]`"}
		}
	}
	c.report(d)
	return types.Invalid
}

// codeAsked asks what a `c.Func` may name of those that were written too early to say.
func (c *checker) codeAsked() {
	for _, w := range c.codeWait {
		c.enterFile(w.file)
		c.signatureOfC(w.node, w.sig)
	}
	c.codeWait = []codeLater{}
}

// signatureOfC reports what a function of C cannot take or return, in the function type that
// `c.Func` is given at a node, and whether there is nothing of the kind.
func (c *checker) signatureOfC(node int32, sig types.Type) bool {
	T := &c.info.Types
	const what = "`c.Func`"
	at := c.strip(node)
	written := c.tree.Node(at).Kind == syntax.NodeFuncType
	s := syntax.Node{}
	if written {
		s = c.tree.Node(c.tree.Node(at).B)
	}
	if T.Variadic(sig) {
		if written {
			c.typedDots(diag.ExternType, s.A, c.tree.ListLen(s.A)-1)
			return false
		}
		c.report(diag.Diagnostic{
			Code:    diag.ExternType,
			Message: "the `...` of a function of C has no type",
			Primary: diag.Label{Span: c.span(node), Text: "C says nothing of what these arguments are"},
			Notes:   []string{"each argument goes to the function as what it is, so a call may pass numbers and pointers of several types there"},
			Help:    []string{"write `...` alone behind the parameters, as in `" + c.cName() + ".Func[func(" + c.unsafeName() + ".Ptr[" + c.cName() + ".char], ...) " + c.cName() + ".int]`"},
		})
		return false
	}
	if T.Borrows(sig) {
		d := diag.Diagnostic{
			Code:    diag.ExternResult,
			Message: "a function of C lends nothing with `from`",
			Primary: diag.Label{Span: c.span(node), Text: "what C returns is a number or a pointer, and says nothing of where it comes from"},
			Notes:   []string{"a `from` clause says which argument a result is borrowed from, and the compiler holds the program to it: of a function of C it could not"},
		}
		clause := s.E
		if written && clause == 0 {
			for _, one := range c.clausesEach(s) {
				clause = pickNode(clause, one)
			}
		}
		if clause != 0 {
			d.Primary.Span = c.span(clause)
			d.Fixes = []diag.Fix{{Span: c.clauseSpan(clause), Replacement: "", Text: "remove the clause"}}
		}
		c.report(d)
		return false
	}
	sound := true
	at = 0
	for i := 0; i < T.Count(sig); i++ {
		// The group of the signature that the parameter is written in.
		group, typed := int32(0), node
		if written {
			for left := i; int(at) < c.tree.ListLen(s.A); at++ {
				g := c.tree.ListAt(s.A, int(at))
				left -= c.groupStart(s.A, int(at))
				if left < max(c.tree.ListLen(c.tree.Node(g).A), 1) {
					group, typed = g, c.tree.Node(g).B
					break
				}
			}
		}
		if mode := T.ParamMode(sig, i); mode != types.ModeDefault {
			word := pick(mode == types.ModeInout, "inout", "sink")
			d := diag.Diagnostic{
				Code:    diag.ExternMode,
				Message: "a parameter of " + what + " cannot be `" + word + "`",
				Primary: diag.Label{Span: c.span(typed), Text: "a function of C gets a copy of every argument"},
				Notes:   []string{"what C does through a pointer is no part of its type there, and none of the type here: two functions with the same parameters have one type"},
			}
			if group != 0 {
				if !strings.HasPrefix(c.tree.File.Slice(c.modeSpan(group)), word) {
					sound = false // the word was read as the name of a parameter, which was reported
					continue
				}
				d.Primary.Span = c.modeSpan(group)
				d.Fixes = []diag.Fix{{Span: c.modeSpan(group), Replacement: "", Text: "remove `" + word + "`"}}
			}
			c.report(d)
			sound = false
			continue
		}
		if t := T.At(sig, i); t == types.Invalid || !c.externType(typed, t, what, "a parameter") {
			sound = false
		}
	}
	results := T.Results(sig)
	switch n := T.Count(results); {
	case n == 0:
	case n > 1:
		c.report(diag.Diagnostic{
			Code:    diag.ExternResult,
			Message: "a function of C returns one value, and this signature has " + strconv.Itoa(n),
			Primary: diag.Label{Span: c.span(node), Text: "a function of C returns one value, or none"},
			Help:    []string{"a C function that gives back more than one value writes the others through pointers it is passed: name those as parameters of a raw pointer type"},
		})
		sound = false
	case T.Kind(T.At(results, 0)) == types.KindResult:
		d := diag.Diagnostic{
			Code:    diag.ExternResult,
			Message: "a function of C cannot fail with `!`",
			Primary: diag.Label{Span: c.span(node), Text: "a function of C returns one value, and no error beside it"},
			Notes:   []string{"C reports a failure through the value it returns, often -1 or a null pointer, and the number of the error is read with `c.Errno()` right after the call"},
			Help:    []string{"write the result as C has it, and check it after the call"},
		}
		if s.C != 0 {
			d.Primary.Span = c.span(s.C)
		}
		c.report(d)
		sound = false
	default:
		typed := node
		if written && c.tree.ListLen(s.B) == 1 {
			typed = c.tree.Node(c.tree.ListAt(s.B, 0)).B
		}
		if t := T.At(results, 0); t == types.Invalid || !c.externType(typed, t, what, "the result") {
			sound = false
		}
	}
	return sound
}

// groupStart returns how many parameters of a list stand before the group at a position.
func (c *checker) groupStart(list int32, at int) int {
	before := 0
	for i := 0; i < at; i++ {
		before += max(c.tree.ListLen(c.tree.Node(c.tree.ListAt(list, i)).A), 1)
	}
	return before
}

// ofC reports whether a parameter is one of a function of C: of one that is declared with
// `extern`, or of the signature of a `c.Func`.
func (c *checker) ofC(param int32) bool {
	if param == 0 {
		return false
	}
	fi := c.info.Objects[param].Func
	return fi >= 0 && (c.info.Funcs[fi].Extern || c.info.Funcs[fi].OfC)
}

// callPointer checks a call through a `c.Func`.
func (c *checker) callPointer(node int32, f operand) operand {
	T := &c.info.Types
	sig := T.CSignature(f.typ)
	fi, known := c.codeOf[sig]
	if !known {
		// The parameters are those of C, whatever function of comeback has the same ones.
		fi = c.shaped(sig)
		c.info.Funcs[fi].OfC = true
		if T.HasDots(sig) {
			c.info.Funcs[fi].Dots = int32(T.Count(sig)) + 1
		}
		c.codeOf[sig] = fi
	}
	if c.starts(node) && !c.functionStarted(c.tree.Node(node).A, f) {
		c.rest(c.tree.Node(node).B, 0)
		return invalid()
	}
	c.info.Calls[node] = Call{Kind: CallPointer, Func: fi}
	c.crossing(node, c.tree.Node(node).A, crossPointer)
	return c.arguments(node, fi)
}

// externValue turns an `extern` function that is named and not called into a value: the
// address of the function of C, a `c.Func` of the signature that it is declared with. One that
// takes a value over with its cleanup method is only called. Where the function is one that C calls, the
// signature says what C hands it for such a value: the number or the pointer under the type.
func (c *checker) externValue(x *operand, fi int32) {
	T := &c.info.Types
	f := c.info.Funcs[fi]
	x.mode = modeInvalid
	c.info.TypeOf[x.node] = types.Invalid
	if f.Sig == types.Invalid || !c.sound(fi) {
		return
	}
	sig, plain := f.Sig, true
	for _, p := range f.Params {
		o := c.info.Objects[p]
		if o.Type == types.Invalid {
			return
		}
		if o.Mode != types.ModeSink {
			continue
		}
		if f.Called {
			plain = false
			continue
		}
		name := "`" + c.text(x.node) + "`"
		c.report(diag.Diagnostic{
			Code:    diag.UnsafeFuncValue,
			Message: name + " takes over " + c.a(o.Type) + ", and cannot be used as a value",
			Primary: diag.Label{Span: c.span(x.node), Text: name + " is not called here"},
			Related: []diag.Label{{Span: c.span(o.Ident), Text: "a call of `" + f.Name + "` ends the value that is given here"}},
			Notes:   []string{"a `" + c.cName() + ".Func` is called with plain numbers and pointers, and " + c.a(o.Type) + " has a cleanup method: a call through the pointer could not end the value"},
			Help:    []string{"declare the function of C a second time under another name, with `//cb:symbol " + f.Symbol + "` above it and `" + c.writtenUnder(o.Type) + "` for the parameter, and name that one"},
		})
		return
	}
	for _, r := range f.Results {
		if c.info.Objects[r].Type == types.Invalid {
			return
		}
	}
	if !plain {
		params, modes, wholes := []types.Type{}, []types.Mode{}, []bool{}
		for i := 0; i < T.Count(f.Sig); i++ {
			params = append(params, c.givenByC(T.At(f.Sig, i)))
			modes = append(modes, types.ModeDefault)
			wholes = append(wholes, false)
		}
		sig = T.Func(params, modes, wholes, false, T.Results(f.Sig))
	}
	*x = operand{mode: modeValue, typ: T.CFunc(sig), node: x.node}
	c.info.TypeOf[x.node] = x.typ
}

// givenByC returns the type that C knows a value by which it gives away: for one of a type with a cleanup method
// that of the number or the pointer that the type is declared over, and the type itself for any other.
func (c *checker) givenByC(t types.Type) types.Type {
	T := &c.info.Types
	for !T.IsCopy(t) {
		over := c.overOnce(t)
		if over == t {
			return T.Underlying(t)
		}
		t = over
	}
	return t
}

// codeIn reports whether a type is a `c.Func`, or a type parameter that may stand for one.
func (c *checker) codeIn(t types.Type) bool {
	T := &c.info.Types
	if t == types.Invalid || T.IsCFunc(t) {
		return t != types.Invalid
	}
	if T.Under(t) != types.KindParam {
		return false
	}
	set, _ := T.StandsFor(t)
	for _, each := range set {
		if T.IsCFunc(each) {
			return true
		}
	}
	return false
}

// codeConverted records a conversion that says of an address that a function of C with a
// signature lies there, or takes the address of one as an `unsafe.Pointer`. Only an `unsafe`
// block may hold it. node is the conversion.
func (c *checker) codeConverted(node int32, from types.Type, target types.Type) {
	T := &c.info.Types
	if from == types.UntypedNull || T.Underlying(from) == T.Underlying(target) || !c.codeIn(from) && !c.codeIn(target) {
		return
	}
	c.crossing(node, c.tree.ListAt(c.tree.Node(node).B, 0), crossCode)
}

// notAFunction says of a value that something is done with which reaches what a raw pointer
// points at, or moves it, that it is a `c.Func`. It reports nothing for any other value.
func (c *checker) notAFunction(node int32, t types.Type, does string) bool {
	if !c.info.Types.IsCFunc(t) {
		return false
	}
	name := c.text(node)
	c.report(diag.Diagnostic{
		Code:    diag.UntypedDeref,
		Message: does + ", and `" + name + "` is the address of a function of C",
		Primary: diag.Label{Span: c.span(node), Text: "this is of type `" + c.typeName(t) + "`: what lies there is code, and no value"},
		Notes:   []string{"a `" + c.cName() + ".Func` is copied, compared, passed on and called; nothing is read or written through it"},
		Help:    []string{"to call the function, write `" + name + "(...)`, in an `unsafe` block"},
	})
	return true
}

// codeWanted adds, to the report of a value that does not have the type its place needs, what
// a program writes where a `c.Func` is on one side. It returns true when it had something to
// say.
func (c *checker) codeWanted(d *diag.Diagnostic, node int32, found types.Type, target types.Type) bool {
	T := &c.info.Types
	if !T.IsCFunc(found) && !T.IsCFunc(target) || found == types.UntypedInt {
		return false
	}
	text := c.text(node)
	in := func(t types.Type) string {
		return "`" + c.typeName(t) + "(" + text + ")`, in an `unsafe` block"
	}
	switch {
	case T.Under(target) == types.KindFunc:
		d.Notes = []string{"a function value of comeback may be called wherever it ends up, and a function of C only in an `unsafe` block, where the program answers for what the compiler cannot check"}
		d.Help = []string{"write a function literal that makes the call in a block" + c.callsPointer(node, found, target)}
	case T.Under(found) == types.KindFunc:
		d.Notes = []string{"a function value of comeback holds what it captured beside its code, and is called in comeback's own way: C could not call it"}
		d.Help = []string{"give it a function that is declared with `extern func`, by its name"}
	case T.IsCFunc(found) && T.IsCFunc(target):
		d.Notes = []string{"the two types say different things of what the function takes and returns, and a call passes what the type says"}
		d.Help = []string{"where the function is really called this way, say so: " + in(target)}
	case T.IsCFunc(found) && T.IsRaw(target) && !T.IsRawTyped(target):
		d.Notes = []string{"the address of a function of C is no address of a value, and becomes " + article(c.unsafeName()+".Pointer") + " only where the program says so"}
		d.Help = []string{"write " + in(target)}
	case T.IsCFunc(found) && c.calledFor(found, target) != "":
		d.Notes = []string{"a function of C that is named and not called is its address"}
		d.Help = []string{"to call the function, write " + strings.ReplaceAll(c.calledFor(found, target), "f(", text+"(") + ", in an `unsafe` block"}
	case T.IsRaw(found) && !T.IsRawTyped(found) && T.IsCFunc(target):
		d.Notes = []string{"nothing says of an address that a function lies there, or what it takes: the program does, with a conversion"}
		d.Help = []string{"write " + in(target)}
	default:
		c.codeApart(d, node, found, target)
	}
	return true
}

// codeApart says why a `c.Func` and a value that it does not convert to, or from, have nothing
// to do with each other, and which steps lead from one to the other where some do.
func (c *checker) codeApart(d *diag.Diagnostic, node int32, from types.Type, target types.Type) bool {
	T := &c.info.Types
	if !T.IsCFunc(from) && !T.IsCFunc(target) {
		return false
	}
	other, text := from, c.text(node)
	if T.IsCFunc(from) {
		other = target
	}
	d.Notes = []string{"a `" + c.cName() + ".Func` is the address of a function of C: it converts to one with another signature and to " + article(c.unsafeName()+".Pointer") + ", and from both, in an `unsafe` block"}
	d.Help = []string{}
	switch {
	case T.Under(other) == types.KindFunc && other == target:
		d.Help = []string{"for a function value, write a function literal that makes the call in a block" + c.callsPointer(node, from, target)}
	case T.Under(other) == types.KindFunc:
		d.Notes = []string{"a function value of comeback holds what it captured beside its code, and is called in comeback's own way: C could not call it"}
		d.Help = []string{"give it a function that is declared with `extern func`, by its name"}
	case T.IsRawTyped(other) || T.Under(other) == types.KindUintptr:
		d.Help = []string{"write both steps, in an `unsafe` block: `" + c.typeName(target) + "(" + c.unsafeName() + ".Pointer(" + text + "))`"}
	}
	return true
}

// calledFor returns the call of a function of C, named `f`, that gives a value of the type target, or
// nothing where no call does.
func (c *checker) calledFor(found types.Type, target types.Type) string {
	T := &c.info.Types
	sig := T.CSignature(found)
	if T.Count(T.Results(sig)) != 1 || T.Under(target) == types.KindUintptr {
		return ""
	}
	call := "f(" + pick(T.Count(sig) > 0, "...", "") + ")"
	switch result := T.At(T.Results(sig), 0); {
	case result == target:
		return "`" + call + "`"
	case T.IsNumeric(result) && T.IsNumeric(target):
		return "`" + c.typeName(target) + "(" + call + ")`"
	}
	return ""
}

// callsPointer returns the function literal that calls a function of C in a block, for a place that asks
// for a function value of the type target, with a colon before it. It says what is to be done where the two
// signatures have more between them than the kinds of their numbers.
func (c *checker) callsPointer(node int32, found types.Type, target types.Type) string {
	T := &c.info.Types
	sig, wanted, text := T.CSignature(found), T.Underlying(target), c.text(node)
	const other = ", and that brings the one signature to the other"
	if T.Count(sig) != T.Count(wanted) || T.Variadic(wanted) || T.Count(T.Results(wanted)) > 1 {
		return other
	}
	// The name of a parameter is no word of what is called.
	letter := "a"
	for i := 0; i < T.Count(sig); i++ {
		if strings.Contains(text, letter+strconv.Itoa(i+1)) {
			letter += "a"
			i = -1
		}
	}
	params, args := "", ""
	for i := 0; i < T.Count(sig); i++ {
		name := letter + strconv.Itoa(i+1)
		takes, given := T.At(sig, i), T.At(wanted, i)
		value := name
		switch {
		case T.ParamMode(wanted, i) != types.ModeDefault:
			return other
		case takes == given:
		case T.IsNumeric(takes) && T.IsNumeric(given):
			value = c.typeName(takes) + "(" + name + ")"
		default:
			return other
		}
		params += pick(i > 0, ", ", "") + name + " " + c.typeName(given)
		args += pick(i > 0, ", ", "") + value
	}
	result, call := "", text+"("+args+")"
	if T.Count(T.Results(wanted)) == 1 {
		given := T.At(T.Results(wanted), 0)
		if T.Count(T.Results(sig)) != 1 {
			return other
		}
		result = " " + c.typeName(given)
		switch gives := T.At(T.Results(sig), 0); {
		case gives == given:
		case T.IsNumeric(gives) && T.IsNumeric(given):
			call = c.typeName(given) + "(" + call + ")"
		default:
			return other
		}
		call = "return " + call
	}
	return ": `func(" + params + ")" + result + " { unsafe { " + call + " } }`"
}
