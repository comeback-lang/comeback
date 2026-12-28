package check

import (
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/constant"
	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/types"
)

// This file holds what a function of C takes behind `...`, as `printf` does: any number of arguments,
// of which its declaration says nothing. What is passed is what the arguments are, so each has a type
// that C has too, and the function of C reads it as what it takes it for.
//
// A call is checked against a function that the checker makes for the types of its arguments, with a
// parameter for each: the declared function with these parameters behind its own.
//
// It also holds which structs go to a function of C by value.

// dotted returns the function that a call of fi with some arguments is checked against, where fi is a
// function of C that ends in `...`. args are the arguments of the call.
func (c *checker) dotted(fi int32, name string, args []operand) int32 {
	T := &c.info.Types
	f := c.info.Funcs[fi]
	fixed := len(f.Params)
	if len(args) <= fixed {
		return fi
	}
	taken := []types.Type{}
	key := strconv.Itoa(int(fi))
	for i := fixed; i < len(args); i++ {
		t := c.behindDots(&args[i], "argument "+strconv.Itoa(i+1)+" of `"+name+"`")
		taken = append(taken, t)
		key += " " + strconv.Itoa(int(t))
	}
	if made, known := c.dotsFor[key]; known {
		return made
	}
	list, params, modes, wholes := []int32{}, []types.Type{}, []types.Mode{}, []bool{}
	list = append(list, f.Params...)
	made := int32(len(c.info.Funcs))
	for _, t := range taken {
		list = append(list, c.add(Object{Kind: ObjVar, Type: t, Func: made, Param: true, state: resolved}))
	}
	for _, p := range list {
		params = append(params, c.info.Objects[p].Type)
		modes = append(modes, c.info.Objects[p].Mode)
		wholes = append(wholes, false)
	}
	g := f
	g.Params, g.Dots = list, int32(fixed)+1
	g.Sig = T.Func(params, modes, wholes, false, T.Results(f.Sig))
	g.Object = c.add(Object{Kind: ObjFunc, Name: f.Name, Func: made, Type: g.Sig, state: resolved})
	c.info.Funcs = append(c.info.Funcs, g)
	c.dotsFor[key] = made
	return made
}

// behindDots returns the type with which an argument goes behind the `...` of a function of C, and reports one
// that C has no value for. context names the argument.
func (c *checker) behindDots(x *operand, context string) types.Type {
	T := &c.info.Types
	if x.mode == modeInvalid {
		return types.Invalid
	}
	if x.amp {
		c.borrowForC(x, T.Raw(x.typ), context, 0)
		x.mode = modeInvalid
		return types.Invalid
	}
	if c.single(x); x.mode == modeInvalid {
		return types.Invalid
	}
	text := c.text(x.node)
	d := diag.Diagnostic{
		Code:    diag.ExternType,
		Message: context + " is " + c.describe(*x) + ", which C does not have",
		Primary: diag.Label{Span: c.span(x.node)},
		Notes:   []string{"behind `...` C does not say what a function takes: the argument goes there as what it is, and the function reads it as what it takes it for"},
	}
	number := c.numberOfC("int")
	switch t := x.typ; {
	case t == types.UntypedNull:
		return T.Raw(types.Invalid)
	case t == types.UntypedBool:
		return types.Bool
	case t == types.UntypedString:
		d.Message = context + " is a string of comeback"
		d.Primary.Text = "C reads a text at an address, up to a byte that is 0"
		d.Help = []string{c.textForC(text, t)}
	case T.IsUntyped(t):
		d.Message = context + " is a constant without a type"
		d.Primary.Text = "nothing says how many bytes of it C is to read"
		c.constantForC(&d, *x, text)
	case c.enumInside(t, 0) != types.Invalid && c.enumInside(t, 0) != t:
		enum := c.enumInside(t, 0)
		closed := c.typeName(enum)
		d.Message = context + " is of type `" + c.typeName(t) + "`, and leads to a closed enum"
		d.Primary.Text = "C can write any number where this names `" + closed + "`"
		d.Notes = []string{"a closed enum has only the values of its members, and nothing checks what a function of C writes: a number that is no member would be a value of `" + closed + "` that the program never made"}
		d.Help = []string{"let the function write into a variable of type `" + c.numberUnder(enum) + "`, and convert what stands there: `" + closed + "(n)` is checked and yields `" + closed + "?`"}
		if T.Elem(T.Underlying(t)) != enum {
			d.Help = []string{"name the number in the place of `" + closed + "` in what the pointer leads to, as in `" + c.numberUnder(enum) + "`, and convert where a value is read: `" + closed + "(n)` is checked and yields `" + closed + "?`"}
		}
	case c.enumInside(t, 0) == t:
		d.Message = context + " is of the closed enum `" + c.typeName(t) + "`"
		d.Primary.Text = "C has no type with only these values"
		if _, passes := T.CValueOf(T.EnumBase(t)); passes {
			number = c.typeName(T.EnumBase(t))
		}
		d.Fixes = []diag.Fix{{Span: c.span(x.node), Replacement: number + "(" + text + ")", Text: "pass the number of the member"}}
	case T.Mentions(t):
		d.Primary.Text = "this is made of a type parameter, which stands for another type in each use"
		d.Help = []string{"convert it to the type that the function reads there"}
		if T.IsRawTyped(t) {
			d.Help = []string{}
			d.Fixes = []diag.Fix{{Span: c.span(x.node), Replacement: c.unsafeName() + ".Pointer(" + text + ")", Text: "pass it as the address of anything"}}
		}
	default:
		_, passes := T.CValueOf(t)
		if passes && T.IsCopy(t) {
			return t
		}
		if passes {
			d.Message = context + " is of type `" + c.typeName(t) + "`, which has a cleanup method"
			d.Primary.Text = "C passes a plain " + pick(T.IsRaw(t), "pointer", "number") + ", and nothing says that the function takes the value over"
			d.Help = []string{"pass what lies under the type: `" + c.writtenUnder(t) + "(" + text + ")`"}
		} else {
			c.notBehindDots(&d, t, text)
		}
	}
	c.report(d)
	x.mode = modeInvalid
	return types.Invalid
}

// numberOfC returns a type of numbers by its name in C, as the file being checked may write it: the types of package
// `c` need its import, and the numbers whose width the name fixes do not.
func (c *checker) numberOfC(name string) string {
	own := c.cName()
	if q := c.lookup(own); q != 0 && c.info.Objects[q].Kind == ObjPackage && c.info.Packages[c.info.Objects[q].Imported].Path == "c" {
		return own + "." + name
	}
	switch name {
	case "int":
		return "int32"
	case "uint":
		return "uint32"
	case "longlong":
		return "int64"
	case "ulonglong":
		return "uint64"
	case "double":
		return "float64"
	}
	return own + "." + name
}

// constantForC says with which type a constant goes behind the `...` of a function of C: with that of a constant in C,
// which is an `int` where the value fits, and otherwise the next one that holds it on every target.
func (c *checker) constantForC(d *diag.Diagnostic, x operand, text string) {
	as := func(name string) string {
		return "`" + c.numberOfC(name) + "(" + text + ")` for " + article(spelledInC(name))
	}
	name := "double"
	if x.val.Kind == constant.Integer && x.typ != types.UntypedFloat {
		switch v := x.val.I; {
		case v.Fits(32, true):
			name = "int"
			d.Help = []string{"where the function takes a wider number, name that: " + as("long") + pick(v.Sign() < 0, "", ", "+as("size_t"))}
		case v.Fits(32, false):
			name = "uint"
			d.Help = []string{"where the function takes a wider number, name that: " + as("ulong") + ", " + as("size_t")}
		case v.Fits(64, true):
			name = "longlong"
		case v.Fits(64, false):
			name = "ulonglong"
		default:
			d.Primary.Text = "no number of C holds this value"
			d.Help = []string{"the widest is `" + c.numberOfC("ulonglong") + "`, of 64 bits"}
			return
		}
	}
	d.Fixes = []diag.Fix{{Span: c.span(x.node), Replacement: c.numberOfC(name) + "(" + text + ")", Text: "pass it as " + article(spelledInC(name)) + " of C"}}
}

// spelledInC returns how C writes a type of numbers of package `c`.
func spelledInC(name string) string {
	switch name {
	case "uint":
		return "unsigned int"
	case "ulong":
		return "unsigned long"
	case "longlong":
		return "long long"
	case "ulonglong":
		return "unsigned long long"
	}
	return name
}

// notBehindDots says what is written in the place of a value of comeback that C does not have.
func (c *checker) notBehindDots(d *diag.Diagnostic, t types.Type, text string) {
	T := &c.info.Types
	own := c.cName()
	switch k := T.Under(t); k {
	case types.KindInt, types.KindUint, types.KindUintptr:
		signed := k == types.KindInt
		d.Primary.Text = "this has 64 bits, and an `int` of C has 32"
		d.Help = []string{"convert it to what the function reads: `" + own + "." + pick(signed, "int", "uint") + "(" + text + ")` for " + article(pick(signed, "int", "unsigned int")) + ", `" + own + "." + pick(signed, "long", "ulong") + "(" + text + ")` for " + article(pick(signed, "long", "unsigned long")) + ", `" + own + ".size_t(" + text + ")` for a `size_t`"}
	case types.KindString:
		d.Primary.Text = "C reads a text at an address, up to a byte that is 0"
		d.Help = []string{c.textForC(text, t)}
	case types.KindSlice:
		d.Primary.Text = "a slice is a pointer, a length and a capacity"
		d.Help = []string{"pass the address of the first element, `" + c.unsafeName() + ".SliceData(&" + text + ")`, and the length as an argument of its own where the function takes one"}
	case types.KindStruct:
		if c.inC(t, "Text") {
			d.Primary.Text = "this is the value of comeback that owns the bytes, and C reads a text at an address"
			d.Fixes = []diag.Fix{{Span: d.Primary.Span, Replacement: text + ".Ptr()", Text: "pass the address of the text"}}
			return
		}
		d.Message = strings.TrimSuffix(d.Message, ", which C does not have") + ", a struct"
		d.Primary.Text = "only numbers and pointers stand behind `...`"
		d.Help = []string{"for a function that takes a struct there, write a function of C with a parameter for it, in a `.c` file of the package, and call that one"}
	case types.KindFunc:
		d.Primary.Text = "a function value of comeback is not a function pointer of C"
		d.Help = []string{"a function that is declared with `extern func` is a pointer to it by its name"}
	default:
		d.Primary.Text = "only numbers and pointers stand behind `...`"
	}
}

// spreadBehindDots reports `f(xs...)` for a function of C: nothing in C takes a slice apart.
func (c *checker) spreadBehindDots(node int32, name string) {
	n := c.tree.Node(node)
	last := c.tree.ListAt(n.B, c.tree.ListLen(n.B)-1)
	c.report(diag.Diagnostic{
		Code:    diag.InvalidVariadic,
		Message: "a slice cannot be spread into the arguments of `" + name + "`, a function of C",
		Primary: diag.Label{Span: c.span(last), Text: "how many arguments that is, only the running program knows"},
		Notes:   []string{"a call of a function of C passes a number of arguments that is known where the call is written"},
		Help:    []string{"many libraries have a function beside it that takes a list, as `execv` is beside `execl`; otherwise write a function of C that takes the address and the length"},
	})
}

// dotsElsewhere reports a function type that ends in `...` alone and is no signature of a `c.Func`.
func (c *checker) dotsElsewhere(node int32) {
	c.report(diag.Diagnostic{
		Code:    diag.InvalidVariadic,
		Message: "`...` without a type belongs to a function of C, and this is a function type of comeback",
		Primary: diag.Label{Span: c.span(node), Text: "a function of this type could not read the arguments"},
		Help: []string{
			"for a pointer to a function of C, write `" + c.cName() + ".Func[" + c.text(node) + "]`",
			"for a function of comeback, name the type of the arguments, as in `func(...int)`: they arrive as a slice",
		},
	})
}

// partsBehindDots reports a call of a function of C whose arguments are the results of another call, where some of them
// would go behind its `...`.
func (c *checker) partsBehindDots(node int32, name string, count int) {
	text := c.text(node)
	c.report(diag.Diagnostic{
		Code:    diag.WrongArgumentCount,
		Message: "the results of `" + text + "` cannot go behind the `...` of `" + name + "`, a function of C",
		Primary: diag.Label{Span: c.span(node), Text: "this gives " + strconv.Itoa(count) + " values"},
		Notes:   []string{"behind `...` each argument goes to C as what it is, so a call writes each of them"},
		Help:    []string{"store the results in variables first, and pass these"},
	})
}

// typedDots reports a `...` with a type behind it in the signature of a function of C, at a place in the list of the
// parameters.
func (c *checker) typedDots(code string, params int32, at int) {
	group := c.tree.ListAt(params, at)
	span := c.span(group)
	// The span of a parameter without a name is that of its type.
	if c.tree.ListLen(c.tree.Node(group).A) == 0 {
		if dots := strings.LastIndex(c.tree.File.Text[:span.Start], "..."); dots >= 0 {
			span.Start = dots
		}
	}
	d := diag.Diagnostic{
		Code:    code,
		Message: "the `...` of a function of C has no type",
		Primary: diag.Label{Span: span, Text: "C says nothing of what these arguments are"},
		Notes:   []string{"each argument goes to the function as what it is, so a call may pass numbers and pointers of several types there"},
	}
	switch {
	case at < c.tree.ListLen(params)-1:
		d.Notes = append(d.Notes, "it stands behind the parameters that the function names, since a call may write any number of arguments there")
		d.Help = []string{"write `...` alone, as C does, and as the last of the parameters"}
	case at > 0:
		d.Fixes = []diag.Fix{{Span: span, Replacement: "...", Text: "write `...` alone, as C does"}}
	default:
		d.Help = []string{"write the parameters that the C function names, and `...` alone behind them, as in `(n " + c.cName() + ".int, ...)`"}
	}
	c.report(d)
}

// structForC says why a struct is not passed to a function of C by value, or taken from one.
func (c *checker) structForC(d *diag.Diagnostic, t types.Type, result bool) {
	T := &c.info.Types
	u := c.unsafeName()
	d.Notes = []string{"a struct goes to a function of C by value where C has the same struct: each field is a type of package `c`, a raw pointer, a `bool`, a number whose width its name fixes, an array of these, or such a struct"}
	d.Help = []string{"where the C function takes a pointer to the struct, declare `" + u + ".Ptr[" + c.typeName(t) + "]` and pass `" + u + ".Addr(&v)`"}
	if result {
		d.Help = []string{"where the C function returns a pointer to the struct, declare `" + u + ".Ptr[" + c.typeName(t) + "]`"}
	}
	path, of := c.fieldNotOfC(t)
	switch {
	case T.Mentions(t):
		d.Primary.Text = "this is made of a type parameter, which stands for another type in each use"
	case T.Count(T.Underlying(t)) == 0:
		d.Primary.Text = "a struct of C has at least one field"
	case c.at >= 0 && c.info.Packages[c.at].Header != "":
		// A struct of a header goes as clang has it, whatever is in it, but for this.
		d.Primary.Text = "in its field `" + path + "` lies a struct without fields, which only some compilers of C have"
		d.Notes = []string{"standard C has no struct without fields, and what a function takes for one is not said anywhere: cb calls no function that takes or returns one by value"}
		d.Help = []string{"write a function of C that takes the address of the struct and calls this one, in a `.c` file of the package, and declare that one"}
		if result {
			d.Help = []string{"write a function of C that takes an address, calls this one and stores the struct there, in a `.c` file of the package, and declare that one"}
		}
	case of != types.Invalid:
		d.Primary.Text = "C has no type for its field `" + path + "`, which is of type `" + c.typeName(of) + "`"
		if T.Under(of) == types.KindArray && T.Len(of) == 0 {
			d.Primary.Text = "C has no array without elements, and its field `" + path + "` is of type `" + c.typeName(of) + "`"
		}
		for T.Under(of) == types.KindArray {
			of = T.Elem(T.Underlying(of))
		}
		help := []string{}
		switch k := T.Under(of); k {
		case types.KindInt, types.KindUint:
			own := c.cName() + "." + pick(k == types.KindInt, "int", "uint")
			help = append(help, "where C has "+article(pick(k == types.KindInt, "int", "unsigned int"))+" there, of 32 bits, declare the field with `"+own+"`: `"+c.typeName(of)+"` has 64 bits in comeback")
		case types.KindUintptr:
			help = append(help, "where C has a `uintptr_t` there, declare the field with `"+c.cName()+".uintptr_t`: `"+c.typeName(of)+"` has 64 bits in comeback on every target")
		}
		help = append(help, d.Help...)
		d.Help = help
	case !T.IsCopy(t) && result:
		d.Primary.Text = "a value of this type is cleaned up by its owner, and C hands over plain fields"
		d.Notes = []string{"a value of a type with a cleanup method is made by the program, and the method runs where its owner dies: of a value that C returned nothing would say that it is one to clean up"}
		help := []string{"declare a struct with the same fields and without the method for what C returns, and make the `" + c.typeName(t) + "` from it in the function around the call, once the result is checked"}
		help = append(help, d.Help...)
		d.Help = help
	case !T.IsCopy(t):
		d.Primary.Text = "a value of this type has one owner, and C gets a copy of every argument"
		d.Notes = []string{"a value of a type with a cleanup method is never copied, and the method runs where its owner dies; C knows nothing of either"}
	}
}

// structOfC reports whether a struct goes to a function of C by value. How it goes depends on all that C has
// in it. One of a header goes as the header has it, and so does a type that is declared over one.
func (c *checker) structOfC(t types.Type) bool {
	T := &c.info.Types
	if !T.CStruct(t) {
		return false
	}
	for of := t; of != types.Invalid; of = T.DeclaredOver(of) {
		if c.ofHeader(of) >= 0 {
			return true
		}
	}
	_, of := c.fieldNotOfC(t)
	return !T.IsPartial(t) && of == types.Invalid
}

// fieldNotOfC returns the first field of a struct that C does not have, or that says less of itself than C has to know,
// and its type, which is types.Invalid where there is none. Where the field is one of a struct in the struct, it has the
// names of both, as in `at.x`.
func (c *checker) fieldNotOfC(t types.Type) (string, types.Type) {
	T := &c.info.Types
	under := T.Underlying(t)
	for i := range T.Count(under) {
		f := T.Field(under, i)
		of, none := f.Type, false
		for T.Under(of) == types.KindArray {
			none = none || T.Len(of) == 0
			of = T.Elem(T.Underlying(of))
		}
		if _, passes := T.CValueOf(of); !none && (passes || c.structOfC(of)) {
			continue
		}
		if !none && T.Under(of) == types.KindStruct && T.IsCopy(of) && !T.Mentions(of) {
			if path, inner := c.fieldNotOfC(of); inner != types.Invalid {
				return f.Name + "." + path, inner
			}
		}
		return f.Name, f.Type
	}
	return "", types.Invalid
}
